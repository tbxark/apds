package mount

import "testing"

func TestOnlyWholeDownloadsAreCounted(t *testing.T) {
	for header, want := range map[string]bool{
		"":             true,
		"bytes=0-":     true,
		" bytes=0- ":   true,
		"bytes=0-0":    false, // probe
		"bytes=0-1023": false, // first chunk of a segmented download
		"bytes=1024-":  false, // resume
		"bytes=-500":   false, // suffix
		"bytes=0-,5-9": false,
	} {
		if got := startsWholeDownload(header); got != want {
			t.Errorf("startsWholeDownload(%q) = %v, want %v", header, got, want)
		}
	}
}
