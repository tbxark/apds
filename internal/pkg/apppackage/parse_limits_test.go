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
