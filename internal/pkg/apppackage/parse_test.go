package apppackage

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Parse reads an iOS or Android package at path. platform is "ios" or "android".
func Parse(path, platform string) (Info, error) {
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = file.Close() }()
	stat, err := file.Stat()
	if err != nil {
		return Info{}, err
	}
	return ParseReader(file, stat.Size(), platform)
}

func TestNormalizeIconRejectsOversizedJPEG(t *testing.T) {
	// A JPEG header declaring 60000x60000 must be refused before any decode.
	raw := []byte{0xff, 0xd8, 0xff, 0xc0, 0x00, 0x11, 0x08, 0xea, 0x60, 0xea, 0x60, 0x03,
		0x01, 0x22, 0x00, 0x02, 0x11, 0x01, 0x03, 0x11, 0x01, 0xff, 0xd9}
	if out, ok := normalizeIconBytes(raw); ok {
		t.Fatalf("normalizeIconBytes accepted an oversized JPEG: %d bytes", len(out))
	}
}

func TestParseIPA(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.ipa")
	writeIPA(t, path)
	info, err := Parse(path, "ios")
	if err != nil {
		t.Fatal(err)
	}
	if info.BundleID != "com.example.demo" || info.BundleVersion != "1.2.3" || info.BuildNumber != "42" || info.AppTitle != "Demo App" {
		t.Fatalf("info = %+v", info)
	}
	if len(info.IconPNG) == 0 {
		t.Fatal("expected extracted PNG icon from IPA")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(info.IconPNG))
	if err != nil || cfg.Width != 4 || cfg.Height != 4 {
		t.Fatalf("decoded icon config = %+v, err = %v", cfg, err)
	}
}

func TestUncrushCgBIPNG(t *testing.T) {
	raw := makeSyntheticCgBIPNG(t, 2, 2, color.NRGBA{R: 200, G: 100, B: 40, A: 255})
	out, ok := normalizeIconBytes(raw)
	if !ok {
		t.Fatal("expected CgBI PNG to be normalized")
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode normalized PNG: %v", err)
	}
	r, g, b, a := img.At(0, 0).RGBA()
	if uint8(r>>8) != 200 || uint8(g>>8) != 100 || uint8(b>>8) != 40 || uint8(a>>8) != 255 {
		t.Fatalf("pixel = (%d,%d,%d,%d), want (200,100,40,255)", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestParseAPK(t *testing.T) {
	info, err := Parse("testdata/helloworld.apk", "android")
	if err != nil {
		t.Fatal(err)
	}
	if info.BundleID != "com.example.helloworld" || info.AppTitle == "" || info.BundleVersion == "" {
		t.Fatalf("info = %+v", info)
	}
}

func TestParseRejectsNonZip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.ipa")
	if err := os.WriteFile(path, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(path, "ios"); err == nil {
		t.Fatal("expected an error")
	}
}

func writeIPA(t *testing.T, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	zw := zip.NewWriter(file)
	entry, err := zw.Create("Payload/Demo.app/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(samplePlist)); err != nil {
		t.Fatal(err)
	}
	iconEntry, err := zw.Create("Payload/Demo.app/AppIcon60x60@3x.png")
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetNRGBA(x, y, color.NRGBA{R: 32, G: 128, B: 240, A: 255})
		}
	}
	if err := png.Encode(iconEntry, img); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func makeSyntheticCgBIPNG(t *testing.T, width, height int, px color.NRGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.Write(pngSignature)
	writeChunk(&buf, "CgBI", []byte{0x50, 0x00, 0x20, 0x06})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(width))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(height))
	ihdr[8] = 8
	ihdr[9] = 6
	writeChunk(&buf, "IHDR", ihdr)

	var scanlines bytes.Buffer
	for range height {
		scanlines.WriteByte(0)
		for range width {
			// Apple CgBI stores BGRA
			scanlines.Write([]byte{px.B, px.G, px.R, px.A})
		}
	}
	var compressed bytes.Buffer
	fw, err := flate.NewWriter(&compressed, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(scanlines.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	writeChunk(&buf, "IDAT", compressed.Bytes())
	writeChunk(&buf, "IEND", nil)
	return buf.Bytes()
}

func writeChunk(buf *bytes.Buffer, chunkType string, data []byte) {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(data)))
	buf.Write(hdr[:])
	buf.WriteString(chunkType)
	buf.Write(data)
	crc := crc32.NewIEEE()
	_, _ = crc.Write([]byte(chunkType))
	_, _ = crc.Write(data)
	binary.BigEndian.PutUint32(hdr[:], crc.Sum32())
	buf.Write(hdr[:])
}

const samplePlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.example.demo</string>
<key>CFBundleDisplayName</key><string>Demo App</string>
<key>CFBundleShortVersionString</key><string>1.2.3</string>
<key>CFBundleVersion</key><string>42</string>
<key>CFBundleIcons</key><dict>
  <key>CFBundlePrimaryIcon</key><dict>
    <key>CFBundleIconFiles</key><array><string>AppIcon60x60</string></array>
  </dict>
</dict>
</dict></plist>`
