package installpage

import (
	"bytes"
	"encoding/xml"
	"io"
	"testing"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/config"
)

func TestPlistRendersWellFormedXML(t *testing.T) {
	r := New(config.Distribution{InstallPage: config.InstallPageConfig{Title: "App Distribution"}})
	out, err := r.Plist(&databasev1.Build{
		AppTitle:      "KUMIY & Friends",
		BundleId:      "com.zdmaker.kumiy",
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

func TestDownloadFootersLinkToRepository(t *testing.T) {
	r := New(config.Distribution{InstallPage: config.InstallPageConfig{Title: "Example Apps"}})
	check := func(page []byte, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		_, rest, _ := bytes.Cut(page, []byte("<footer"))
		footer, _, ok := bytes.Cut(rest, []byte("</footer>"))
		if !ok || !bytes.Contains(footer, []byte("Example Apps")) ||
			!bytes.Contains(footer, []byte(`href="https://github.com/tbxark/apds"`)) {
			t.Errorf("expected brand and repository link in footer, got %q", footer)
		}
	}
	check(r.Render(RenderOptions{Row: &databasev1.Build{Platform: databasev1.Platform_PLATFORM_ANDROID}}))
	check(r.EmptyProject("Demo", "Android", "org.example.demo", "zh"))
	check(r.Password("Demo", "Android", false, "en"))
}

func TestUDIDPageQuotesSessionLifetimes(t *testing.T) {
	r := New(config.Distribution{PublicBaseURL: "https://apps.example.org"})
	for lang, want := range map[string]string{"en": "Within 8 minutes", "zh": "在 8 分钟内"} {
		html, err := r.UDID(lang, "https://apps.example.org/udid", UDIDView{})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(html, []byte(want)) {
			t.Errorf("%s page missing %q", lang, want)
		}
	}
}

func TestUDIDLinkOnIOSDownloads(t *testing.T) {
	for _, tc := range []struct {
		platform databasev1.Platform
		base     string
		want     bool
	}{
		{databasev1.Platform_PLATFORM_IOS, "https://apps.example.org/demo/", true},
		{databasev1.Platform_PLATFORM_ANDROID, "https://apps.example.org/demo/", false},
		{databasev1.Platform_PLATFORM_IOS, "http://localhost:8899", false},
	} {
		r := New(config.Distribution{PublicBaseURL: tc.base})
		html, err := r.Render(RenderOptions{Row: &databasev1.Build{Platform: tc.platform}, UDIDURL: config.Distribution{PublicBaseURL: tc.base}.UDIDURL(), Lang: "zh"})
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(html, []byte("/udid")) != tc.want ||
			(tc.want && !bytes.Contains(html, []byte(`href="https://apps.example.org/demo/udid"`))) {
			t.Errorf("UDID link on %s at %s, want present = %t", tc.platform, tc.base, tc.want)
		}
	}
}
