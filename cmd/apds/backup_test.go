package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/apds/internal/backup"
)

// A backup taken while the server runs restores into a working server.
func TestBackupRestoresIntoWorkingServer(t *testing.T) {
	live := t.TempDir()
	base, stop := startServer(t, live)
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	project := createProject(t, admin, base, "Demo", 1, "com.example.demo", "")
	ipa := filepath.Join(t.TempDir(), "demo.ipa")
	writeIPA(t, ipa)
	installURL := adminUpload(t, admin, base, project, ipa)
	id := installURL[strings.LastIndex(installURL, "/")+1:]

	dest := filepath.Join(t.TempDir(), "backup")
	if _, err := backup.Run(context.Background(), backup.Options{
		DatabasePath: filepath.Join(live, "apds.db"),
		StorageRoot:  filepath.Join(live, "uploads"),
		Dest:         dest,
	}); err != nil {
		t.Fatal(err)
	}
	stop()

	// Restore: the snapshot becomes the database and the copied packages the store.
	restored := t.TempDir()
	if err := os.Rename(filepath.Join(dest, backup.DatabaseFile), filepath.Join(restored, "apds.db")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dest, backup.UploadsDir), filepath.Join(restored, "uploads")); err != nil {
		t.Fatal(err)
	}
	base, stop = startServer(t, restored)
	defer stop()
	assertHTTP(t, http.DefaultClient, "GET", base+"/get/"+id, "", 200)
	assertHTTP(t, http.DefaultClient, "GET", base+"/files/builds/"+id+"/app.ipa", "", 200)
	admin = browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	_, listed := request(t, admin, "GET", base+"/v1/projects", "", 200, nil)
	if !strings.Contains(string(listed), project) {
		t.Fatalf("restored server lost the project: %s", listed)
	}
}
