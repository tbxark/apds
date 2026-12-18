package mount

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
	"github.com/tbxark/apds/internal/pkg/installpage"
)

type updateTestEnv struct {
	handler   http.Handler
	db        *database.Handle
	root      string
	projectID int64
}

func newUpdateTestEnv(t *testing.T) *updateTestEnv {
	t.Helper()
	dir := t.TempDir()
	conf := config.Distribution{
		PublicBaseURL:    "https://dist.example.com",
		DownloadBaseURLs: []string{"https://get.example.net"},
		FileServer:       config.FileServerConfig{KeyTTLSeconds: 300},
		Upload:           config.UploadConfig{MaxBytes: 1 << 20},
		Database:         config.DatabaseConfig{Path: filepath.Join(dir, "apds.db"), AutoMigrate: true, WorkerID: 1},
		Storage:          config.StorageConfig{RootDir: filepath.Join(dir, "uploads")},
	}
	if err := os.MkdirAll(conf.Storage.RootDir, 0o750); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := biz.NewStore(conf, db)
	if err != nil {
		t.Fatal(err)
	}
	p, err := db.Client.Project.Create().
		SetName("Demo").SetSlug("demo").SetPlatform("ios").SetBundleID("com.example.demo").Save(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	files, err := biz.NewFileServer(conf, store)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{uc: biz.NewUsecase(db, store, files, conf), files: files, conf: conf, pages: installpage.New(conf), limit: credentialRateLimit()}
	engine := httpsrv.NewServer("test", "", httpsrv.Options{})
	engine.Use(app.authenticate)
	root := engine.Group("/")
	app.mountUpdates(root)
	app.mountUDID(root)
	app.mountDownloads(engine, root)
	return &updateTestEnv{handler: engine.(http.Handler), db: db, root: conf.Storage.RootDir, projectID: p.ID}
}

func (e *updateTestEnv) publish(t *testing.T, uploadID, version, number, status string, readyAt int64) {
	t.Helper()
	if _, err := e.db.Client.Build.Create().
		SetUploadID(uploadID).SetProjectID(e.projectID).SetPlatform("ios").SetStatus(build.Status(status)).
		SetStorageKey("builds/" + uploadID + "/app.ipa").SetBundleID("com.example.demo").
		SetBundleVersion(version).SetBuildNumber(number).SetReleaseNotes("fix bugs").
		SetFileSize(12345678).SetIconKey("builds/" + uploadID + "/icon.png").
		SetReadyAt(readyAt).SetCreatedAt(readyAt).Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.root, "builds", uploadID, "app.ipa")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package"), 0o640); err != nil {
		t.Fatal(err)
	}
}

func (e *updateTestEnv) get(t *testing.T, query string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/updates?"+query, nil)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (e *updateTestEnv) getAt(t *testing.T, host, path string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s on %s: status = %d, body = %s", path, host, rec.Code, rec.Body.Bytes())
	}
	return rec.Body.String()
}

type updateTestResponse struct {
	UpdateAvailable bool            `json:"update_available"`
	Latest          json.RawMessage `json:"latest"`
}

type updateLatestPayload struct {
	UploadID      string `json:"upload_id"`
	BundleVersion string `json:"bundle_version"`
	BuildNumber   string `json:"build_number"`
	ReleaseNotes  string `json:"release_notes"`
	FileSize      int64  `json:"file_size"`
	InstallURL    string `json:"install_url"`
	IconURL       string `json:"icon_url"`
	ReadyAt       string `json:"ready_at"`
}

func TestUpdateEndpointReturnsLatestForCleanedUpClientVersion(t *testing.T) {
	env := newUpdateTestEnv(t)
	const latestID = "11111111-1111-4111-8111-111111111111"
	env.publish(t, latestID, "1.3.0", "50", "ready", 1766000000)

	status, body := env.get(t, "platform=ios&bundle_id=com.example.demo&bundle_version=1.0.0&build_number=4")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	var got updateTestResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if !got.UpdateAvailable {
		t.Fatalf("update_available = false, body = %s", body)
	}
	var latest updateLatestPayload
	if err := json.Unmarshal(got.Latest, &latest); err != nil {
		t.Fatal(err)
	}
	want := updateLatestPayload{
		UploadID:      latestID,
		BundleVersion: "1.3.0",
		BuildNumber:   "50",
		ReleaseNotes:  "fix bugs",
		FileSize:      12345678,
		InstallURL:    "https://dist.example.com/get/" + latestID,
		IconURL:       "https://dist.example.com/icons/" + latestID,
		ReadyAt:       time.Unix(1766000000, 0).UTC().Format(time.RFC3339),
	}
	if latest != want {
		t.Fatalf("latest = %+v, want %+v", latest, want)
	}

	status, body = env.get(t, "platform=ios&bundle_id=com.example.demo&bundle_version=1.3.0&build_number=50")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.UpdateAvailable || string(got.Latest) == "null" {
		t.Fatalf("current build response = %s, want no update with latest metadata", body)
	}

	status, body = env.get(t, "platform=ios&bundle_id=com.example.demo&upload_id="+latestID)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.UpdateAvailable {
		t.Fatalf("matching upload_id response = %s, want no update", body)
	}
}

func TestUpdateEndpointWithoutMatchOrBuilds(t *testing.T) {
	env := newUpdateTestEnv(t)
	const pendingID = "33333333-3333-4333-8333-333333333333"
	env.publish(t, pendingID, "1.0.0", "1", "pending", 0)

	for _, query := range []string{
		"platform=ios&bundle_id=com.example.unknown&bundle_version=1.0.0&build_number=1",
		"platform=android&bundle_id=com.example.demo&bundle_version=1.0.0&build_number=1",
		"platform=ios&bundle_id=com.example.demo&bundle_version=1.0.0&build_number=1",
	} {
		status, body := env.get(t, query)
		if status != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", query, status, body)
		}
		var got updateTestResponse
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if got.UpdateAvailable || string(got.Latest) != "null" {
			t.Fatalf("%s: response = %s, want no update and null latest", query, body)
		}
	}
}

func TestUpdateEndpointRejectsInvalidQuery(t *testing.T) {
	env := newUpdateTestEnv(t)
	for _, query := range []string{
		"bundle_id=com.example.demo&build_number=1",
		"platform=windows&bundle_id=com.example.demo&build_number=1",
		"platform=ios&build_number=1",
	} {
		status, body := env.get(t, query)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, body = %s", query, status, body)
		}
	}
}
