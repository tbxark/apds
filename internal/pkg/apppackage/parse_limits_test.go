package apppackage

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
)

func zipBytes(t *testing.T, build func(add func(name string, body []byte))) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	build(func(name string, body []byte) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	})
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func parseIPABytes(t *testing.T, data []byte) error {
	t.Helper()
	_, err := ParseReader(bytes.NewReader(data), int64(len(data)), "ios")
	return err
}

func TestParseReaderRejectsHugeCentralDirectory(t *testing.T) {
	// Each empty entry costs about 78 bytes of package but over 200 bytes of
	// heap once zip.NewReader materializes it. Past maxDirectoryBytes the
	// reader must give up before allocating them all.
	const entries = maxDirectoryBytes/47 + 10000
	data := zipBytes(t, func(add func(string, []byte)) {
		for range entries {
			add("a", nil)
		}
	})
	err := parseIPABytes(t, data)
	if !errors.Is(err, errDirectoryTooLarge) {
		t.Fatalf("err = %v, want errDirectoryTooLarge", err)
	}
}

func TestParseReaderRejectsTooManyEntries(t *testing.T) {
	data := zipBytes(t, func(add func(string, []byte)) {
		for range maxEntries + 1 {
			add("a", nil)
		}
	})
	err := parseIPABytes(t, data)
	if err == nil || !strings.Contains(err.Error(), "too many entries") {
		t.Fatalf("err = %v, want too many entries", err)
	}
}

func TestParseReaderReadsEntriesAfterDirectory(t *testing.T) {
	// The directory budget must not cap reading the entries themselves.
	big := bytes.Repeat([]byte("x"), maxDirectoryBytes/2)
	data := zipBytes(t, func(add func(string, []byte)) {
		add("Payload/A.app/Info.plist", []byte("not a plist"))
		for range 3 {
			add("Payload/A.app/filler", big)
		}
	})
	err := parseIPABytes(t, data)
	if err == nil || !strings.Contains(err.Error(), "parse Info.plist") {
		t.Fatalf("err = %v, want a parse Info.plist error", err)
	}
}

func TestParseIPARejectsOversizedInfoPlist(t *testing.T) {
	// 1.1 million nested arrays: 7.7 MB, under the old 8 MiB limit, and enough
	// to overflow the stack of the plist decoder.
	const depth = 1_100_000
	xmlBomb := "<?xml version=\"1.0\"?><plist version=\"1.0\">" + strings.Repeat("<array>", depth) + strings.Repeat("</array>", depth) + "</plist>"
	data := zipBytes(t, func(add func(string, []byte)) {
		add("Payload/A.app/Info.plist", []byte(xmlBomb))
	})
	err := parseIPABytes(t, data)
	if err == nil || !strings.Contains(err.Error(), "exceeds the metadata size limit") {
		t.Fatalf("err = %v, want size limit error", err)
	}
}

func TestParseIPARejectsDeepBinaryPlistQuickly(t *testing.T) {
	// The binary decoder is quadratic in nesting depth: this 900 KB document
	// takes about two seconds, and one near the old limit takes minutes.
	data := zipBytes(t, func(add func(string, []byte)) {
		add("Payload/A.app/Info.plist", deepBinaryPlist(100_000))
	})
	start := time.Now()
	err := parseIPABytes(t, data)
	if err == nil || !strings.Contains(err.Error(), "exceeds the metadata size limit") {
		t.Fatalf("err = %v, want size limit error", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("rejection took %v", elapsed)
	}
}

// deepBinaryPlist returns a binary plist of depth arrays, each holding the next.
func deepBinaryPlist(depth int) []byte {
	b := []byte("bplist00")
	offsets := make([]uint32, 0, depth+1)
	for i := range depth {
		offsets = append(offsets, uint32(len(b)))
		b = append(b, 0xA1)
		b = binary.BigEndian.AppendUint32(b, uint32(i+1))
	}
	offsets = append(offsets, uint32(len(b)))
	b = append(b, 0xA0)
	tableOffset := len(b)
	for _, off := range offsets {
		b = binary.BigEndian.AppendUint32(b, off)
	}
	trailer := make([]byte, 32)
	trailer[6], trailer[7] = 4, 4 // offset size, object reference size
	binary.BigEndian.PutUint64(trailer[8:], uint64(depth+1))
	binary.BigEndian.PutUint64(trailer[24:], uint64(tableOffset))
	return append(b, trailer...)
}

// mutateAPK copies testdata/helloworld.apk with one entry changed by mutate.
func mutateAPK(t *testing.T, name string, mutate func(raw []byte)) []byte {
	t.Helper()
	src, err := zip.OpenReader("testdata/helloworld.apk")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	return zipBytes(t, func(add func(name string, body []byte)) {
		for _, f := range src.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			var body bytes.Buffer
			if _, err := body.ReadFrom(rc); err != nil {
				t.Fatal(err)
			}
			_ = rc.Close()
			raw := body.Bytes()
			if f.Name == name {
				mutate(raw)
			}
			add(f.Name, raw)
		}
	})
}

// androidbinary trusts the sizes it reads: these packages made it panic,
// allocate gigabytes, or loop forever. Each must fail promptly instead.
func TestParseAPKRejectsMalformedBinaryResources(t *testing.T) {
	const (
		manifestPool = 8  // ResXMLTree_header, then the string pool chunk
		tablePool    = 12 // ResTable_header, then the global string pool chunk
	)
	for _, tc := range []struct {
		name, entry string
		// guarded is false for the one case only the recover in
		// ParseReader catches: references are checked when resolved.
		guarded bool
		mutate  func(t *testing.T, raw []byte)
	}{
		{"string reference past the pool", "resources.arsc", false, func(t *testing.T, raw []byte) {
			binary.LittleEndian.PutUint32(raw[tablePool+8:], 1) // stringCount
		}},
		{"huge manifest string count", "AndroidManifest.xml", true, func(t *testing.T, raw []byte) {
			binary.LittleEndian.PutUint32(raw[manifestPool+8:], 0x7fffffff)
		}},
		{"huge table string count", "resources.arsc", true, func(t *testing.T, raw []byte) {
			binary.LittleEndian.PutUint32(raw[tablePool+8:], 0x7fffffff)
		}},
		{"zero-sized table chunk", "resources.arsc", true, func(t *testing.T, raw []byte) {
			binary.LittleEndian.PutUint32(raw[tablePool+4:], 0) // pool chunk size
		}},
		{"huge UTF-16 string length", "AndroidManifest.xml", true, func(t *testing.T, raw []byte) {
			pool := raw[manifestPool:]
			if binary.LittleEndian.Uint32(pool[16:])&0x100 != 0 {
				t.Skip("manifest string pool is UTF-8")
			}
			at := binary.LittleEndian.Uint32(pool[20:]) + binary.LittleEndian.Uint32(pool[28:])
			binary.LittleEndian.PutUint32(pool[at:], 0xffffffff)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := mutateAPK(t, tc.entry, func(raw []byte) { tc.mutate(t, raw) })
			done := make(chan error, 1)
			go func() {
				_, err := ParseReader(bytes.NewReader(data), int64(len(data)), "android")
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("ParseReader accepted a malformed package")
				}
				if tc.guarded && !errors.Is(err, errMalformedResource) {
					t.Fatalf("ParseReader = %v, want the resource check to reject it", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("ParseReader did not return")
			}
		})
	}
}
