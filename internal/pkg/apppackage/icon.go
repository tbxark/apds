package apppackage

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"path"
	"slices"
	"strings"
)

const (
	maxIconBytes     = 2 << 20
	maxIconDimension = 2048
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// normalizeIconBytes validates and normalizes extracted icon bytes into a standard PNG.
// It supports standard PNG, Apple CgBI-crushed PNG (common in iOS .ipa files), and JPEG.
func normalizeIconBytes(raw []byte) ([]byte, bool) {
	if len(raw) < 8 || len(raw) > maxIconBytes {
		return nil, false
	}
	if bytes.HasPrefix(raw, pngSignature) {
		if isCgBIPNG(raw) {
			uncrushed, err := uncrushCgBI(raw)
			if err != nil {
				return nil, false
			}
			return uncrushed, true
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxIconDimension || cfg.Height > maxIconDimension {
			return nil, false
		}
		return raw, true
	}
	// Check the declared size first: decoding allocates the whole image.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxIconDimension || cfg.Height > maxIconDimension {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil || out.Len() > maxIconBytes {
		return nil, false
	}
	return out.Bytes(), true
}

func isCgBIPNG(raw []byte) bool {
	if len(raw) < 20 {
		return false
	}
	return string(raw[12:16]) == "CgBI"
}

// uncrushCgBI converts Apple's proprietary CgBI PNG (raw deflate + premultiplied BGRA)
// back into a standard browser-compatible RGBA PNG.
func uncrushCgBI(raw []byte) ([]byte, error) {
	if !bytes.HasPrefix(raw, pngSignature) {
		return nil, errors.New("not a png")
	}
	pos := 8
	var (
		width, height int
		bitDepth      byte
		colorType     byte
		idat          bytes.Buffer
		foundIHDR     bool
	)
	for pos+12 <= len(raw) {
		length := int(binary.BigEndian.Uint32(raw[pos : pos+4]))
		chunkType := string(raw[pos+4 : pos+8])
		dataStart := pos + 8
		dataEnd := dataStart + length
		if length < 0 || dataEnd+4 > len(raw) {
			return nil, errors.New("truncated png chunk")
		}
		chunkData := raw[dataStart:dataEnd]
		pos = dataEnd + 4

		switch chunkType {
		case "IHDR":
			if len(chunkData) < 13 {
				return nil, errors.New("invalid IHDR")
			}
			width = int(binary.BigEndian.Uint32(chunkData[0:4]))
			height = int(binary.BigEndian.Uint32(chunkData[4:8]))
			bitDepth = chunkData[8]
			colorType = chunkData[9]
			foundIHDR = true
		case "IDAT":
			idat.Write(chunkData)
		case "IEND":
			pos = len(raw)
		}
	}
	if !foundIHDR || width <= 0 || height <= 0 || width > maxIconDimension || height > maxIconDimension {
		return nil, errors.New("invalid CgBI dimensions")
	}
	if bitDepth != 8 || (colorType != 6 && colorType != 2) {
		return nil, errors.New("unsupported CgBI color format")
	}
	bpp := 4
	if colorType == 2 {
		bpp = 3
	}
	stride := width * bpp
	expectedLen := height * (stride + 1)
	if expectedLen <= 0 || expectedLen > 32<<20 {
		return nil, errors.New("unreasonable CgBI size")
	}

	fr := flate.NewReader(bytes.NewReader(idat.Bytes()))
	defer func() { _ = fr.Close() }()
	scanlines, err := io.ReadAll(io.LimitReader(fr, int64(expectedLen)+1))
	if err != nil || len(scanlines) != expectedLen {
		return nil, errors.New("failed to inflate CgBI image data")
	}

	recon := make([]byte, height*stride)
	prevRow := make([]byte, stride)
	for y := range height {
		rowStart := y * (stride + 1)
		filter := scanlines[rowStart]
		src := scanlines[rowStart+1 : rowStart+1+stride]
		dst := recon[y*stride : (y+1)*stride]
		for i := range stride {
			var a, b, c byte
			if i >= bpp {
				a = dst[i-bpp]
				c = prevRow[i-bpp]
			}
			b = prevRow[i]
			switch filter {
			case 0:
				dst[i] = src[i]
			case 1:
				dst[i] = src[i] + a
			case 2:
				dst[i] = src[i] + b
			case 3:
				dst[i] = src[i] + byte((int(a)+int(b))/2)
			case 4:
				dst[i] = src[i] + paeth(a, b, c)
			default:
				return nil, errors.New("invalid png filter")
			}
		}
		copy(prevRow, dst)
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		row := recon[y*stride : (y+1)*stride]
		for x := range width {
			off := x * bpp
			if bpp == 3 {
				img.SetNRGBA(x, y, color.NRGBA{R: row[off+2], G: row[off+1], B: row[off], A: 255})
				continue
			}
			bVal, gVal, rVal, aVal := row[off], row[off+1], row[off+2], row[off+3]
			if aVal > 0 && aVal < 255 {
				rVal = unpremultiply(rVal, aVal)
				gVal = unpremultiply(gVal, aVal)
				bVal = unpremultiply(bVal, aVal)
			}
			img.SetNRGBA(x, y, color.NRGBA{R: rVal, G: gVal, B: bVal, A: aVal})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil || out.Len() > maxIconBytes {
		return nil, errors.New("failed to encode uncrushed png")
	}
	return out.Bytes(), nil
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa := absInt(p - int(a))
	pb := absInt(p - int(b))
	pc := absInt(p - int(c))
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func unpremultiply(c, a byte) byte {
	v := (int(c)*255 + int(a)/2) / int(a)
	if v > 255 {
		return 255
	}
	return byte(v)
}

func extractIPAIcon(files []*zip.File, appDir string, preferredPrefixes []string) []byte {
	type candidate struct {
		file  *zip.File
		score int
	}
	var candidates []candidate
	for _, f := range files {
		if f.FileInfo().IsDir() || !strings.HasPrefix(f.Name, appDir) {
			continue
		}
		rel := strings.TrimPrefix(f.Name, appDir)
		if strings.Contains(rel, "/") {
			continue
		}
		lower := strings.ToLower(rel)
		if !strings.HasSuffix(lower, ".png") {
			continue
		}
		score := 0
		matched := false
		for idx, prefix := range preferredPrefixes {
			p := strings.ToLower(strings.TrimSuffix(prefix, ".png"))
			if p != "" && (strings.HasPrefix(lower, p) || lower == p+".png") {
				matched = true
				score = 200 - min(idx*5, 50)
				break
			}
		}
		if !matched && (strings.HasPrefix(lower, "appicon") || strings.HasPrefix(lower, "icon")) {
			matched = true
			score = 100
		}
		if !matched {
			continue
		}
		switch {
		case strings.Contains(lower, "@3x"):
			score += 30
		case strings.Contains(lower, "@2x"):
			score += 20
		}
		switch {
		case strings.Contains(lower, "60x60") || strings.Contains(lower, "180") || strings.Contains(lower, "120"):
			score += 25
		case strings.Contains(lower, "76x76") || strings.Contains(lower, "83.5"):
			score += 15
		}
		score += int(min(f.UncompressedSize64/1024, 50))
		candidates = append(candidates, candidate{file: f, score: score})
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return int(b.file.UncompressedSize64) - int(a.file.UncompressedSize64)
	})
	for _, c := range candidates {
		raw, err := readEntry(c.file, maxIconBytes)
		if err != nil {
			continue
		}
		if pngBytes, ok := normalizeIconBytes(raw); ok {
			return pngBytes
		}
	}
	return nil
}

func extractAPKIcon(files []*zip.File, hintedPaths []string) []byte {
	byName := make(map[string]*zip.File, len(files))
	for _, f := range files {
		if !f.FileInfo().IsDir() {
			byName[f.Name] = f
		}
	}
	for _, hint := range hintedPaths {
		hint = strings.TrimPrefix(hint, "/")
		if f, ok := byName[hint]; ok {
			if raw, err := readEntry(f, maxIconBytes); err == nil {
				if pngBytes, ok := normalizeIconBytes(raw); ok {
					return pngBytes
				}
			}
		}
	}

	type candidate struct {
		file  *zip.File
		score int
	}
	var candidates []candidate
	for _, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		lower := strings.ToLower(f.Name)
		if !strings.HasPrefix(lower, "res/") {
			continue
		}
		ext := path.Ext(lower)
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
			continue
		}
		base := path.Base(lower)
		if !strings.Contains(base, "ic_launcher") && !strings.Contains(base, "app_icon") && !strings.Contains(base, "icon") {
			continue
		}
		if strings.Contains(base, "background") || strings.Contains(base, "monochrome") {
			continue
		}
		score := 0
		if strings.HasPrefix(lower, "res/mipmap") {
			score += 100
		} else if strings.HasPrefix(lower, "res/drawable") {
			score += 60
		}
		if strings.HasPrefix(base, "ic_launcher.") || base == "ic_launcher.png" {
			score += 50
		} else if strings.Contains(base, "ic_launcher_round") {
			score += 35
		} else if strings.Contains(base, "ic_launcher") {
			score += 30
		}
		switch {
		case strings.Contains(lower, "xxxhdpi"):
			score += 45
		case strings.Contains(lower, "xxhdpi"):
			score += 40
		case strings.Contains(lower, "xhdpi"):
			score += 30
		case strings.Contains(lower, "hdpi"):
			score += 20
		case strings.Contains(lower, "mdpi"):
			score += 10
		}
		score += int(min(f.UncompressedSize64/1024, 40))
		candidates = append(candidates, candidate{file: f, score: score})
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return int(b.file.UncompressedSize64) - int(a.file.UncompressedSize64)
	})
	for _, c := range candidates {
		raw, err := readEntry(c.file, maxIconBytes)
		if err != nil {
			continue
		}
		if pngBytes, ok := normalizeIconBytes(raw); ok {
			return pngBytes
		}
	}
	return nil
}
