package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageAuditAndOrphanCleanup(t *testing.T) {
	dir := t.TempDir()
	base, stop := startServer(t, dir)
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	project := createProject(t, admin, base, "Demo", 1, "com.example.demo", "")
	ipa := filepath.Join(t.TempDir(), "demo.ipa")
	writeIPA(t, ipa)
	adminUpload(t, admin, base, project, ipa)

	// A leftover no build refers to, old enough to be past the grace period.
	stray := filepath.Join(dir, "uploads", "builds", "99999999-9999-4999-8999-999999999999", "icon.png")
	if err := os.MkdirAll(filepath.Dir(stray), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, []byte("leftover"), 0o640); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(stray, old, old); err != nil {
		t.Fatal(err)
	}

	type audit struct {
		ScannedFiles  int64 `json:"scanned_files"`
		OrphanFiles   int64 `json:"orphan_files"`
		OrphanBytes   int64 `json:"orphan_bytes"`
		MissingBuilds int64 `json:"missing_builds"`
	}
	_, body := request(t, admin, "GET", base+"/v1/system/storage", "", 200, nil)
	if got := dataOf[audit](t, body); got.OrphanFiles != 1 || got.OrphanBytes != 8 || got.MissingBuilds != 0 || got.ScannedFiles < 2 {
		t.Fatalf("audit = %+v (%s)", got, body)
	}

	// Neither anonymous callers nor upload tokens may look or remove.
	_, token := issueToken(t, admin, base, project, "ci")
	bearer := map[string]string{"Authorization": "Bearer " + token}
	assertHTTP(t, browser(t), "GET", base+"/v1/system/storage", "", 401)
	request(t, http.DefaultClient, "GET", base+"/v1/system/storage", "", 403, bearer)
	request(t, http.DefaultClient, "POST", base+"/v1/system/storage/cleanup", "", 403, bearer)
	if _, err := os.Stat(stray); err != nil {
		t.Fatal("a refused request removed the file")
	}

	_, body = request(t, admin, "POST", base+"/v1/system/storage/cleanup", "", 200, nil)
	type removal struct {
		Files int64 `json:"removed_files"`
		Bytes int64 `json:"removed_bytes"`
	}
	if removed := dataOf[removal](t, body); removed.Files != 1 || removed.Bytes != 8 {
		t.Fatalf("removed = %+v (%s)", removed, body)
	}
	if _, err := os.Stat(stray); err == nil {
		t.Fatal("orphan was not removed")
	}
	_, body = request(t, admin, "GET", base+"/v1/system/storage", "", 200, nil)
	if got := dataOf[audit](t, body); got.OrphanFiles != 0 {
		t.Fatalf("audit after cleanup = %+v", got)
	}
}
