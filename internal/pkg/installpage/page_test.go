package installpage

import (
	"bytes"
	"encoding/xml"
	"io"
	"testing"

	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/ent"
)

func TestPlistRendersWellFormedXML(t *testing.T) {
	r := New(config.Distribution{InstallPage: config.InstallPageConfig{Title: "App Distribution"}})
	out, err := r.Plist(&ent.Build{
		AppTitle:      "KUMIY & Friends",
		BundleID:      "com.zdmaker.kumiy",
		BundleVersion: "1.0.0",
	}, "https://example.com/files/builds/1/app.ipa?a=1&b=2")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("<?xml")) {
		t.Fatalf("plist does not start with XML declaration: %q", out[:min(len(out), 40)])
	}
	decoder := xml.NewDecoder(bytes.NewReader(out))
	for {
		_, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("plist is not well-formed XML: %v\n%s", err, out)
		}
	}
	if !bytes.Contains(out, []byte("KUMIY &amp; Friends")) {
		t.Fatalf("title is not XML-escaped:\n%s", out)
	}
	if !bytes.Contains(out, []byte("a=1&amp;b=2")) {
		t.Fatalf("URL is not XML-escaped:\n%s", out)
	}
}
