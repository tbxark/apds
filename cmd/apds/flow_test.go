package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/access"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
	"github.com/tbxark/apds/internal/pkg/installpage"
	"github.com/tbxark/apds/internal/server/api"
	"github.com/tbxark/apds/internal/server/mount"
	distsvc "github.com/tbxark/apds/internal/service/distribution"
)

const adminLogin = `{"username":"admin","password":"test-admin-password"}`

func TestUsageErrors(t *testing.T) {
	if code := run([]string{"upload", "notes.txt"}, io.Discard, io.Discard); code != exitUsage {
		t.Fatalf("bad extension exit = %d, want %d", code, exitUsage)
	}
	if code := run(nil, io.Discard, io.Discard); code != exitUsage {
		t.Fatalf("no command exit = %d, want %d", code, exitUsage)
	}
	if code := run([]string{"--server", "http://127.0.0.1:1", "upload"}, io.Discard, io.Discard); code != exitUsage {
		t.Fatalf("missing token exit = %d, want %d", code, exitUsage)
	}
}

func TestProjectUploadPermissions(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	anonymous := browser(t)
	assertHTTP(t, anonymous, "GET", base+"/v1/projects", "", 401)
	assertHTTP(t, anonymous, "GET", base+"/v1/system/settings", "", 401)
	assertHTTP(t, anonymous, "GET", base+"/auth/session", "", 401)
	assertHTTP(t, anonymous, "POST", base+"/auth/login", `{"username":"admin","password":"invalid"}`, 401)
	admin := browser(t)
	header, _ := request(t, admin, "POST", base+"/auth/login", adminLogin, 403, map[string]string{"Sec-Fetch-Site": "cross-site"})
	if header.Get("Set-Cookie") != "" {
		t.Fatal("cross-site login set a cookie")
	}
	header, _ = request(t, admin, "POST", base+"/auth/login", adminLogin, 204, nil)
	if !strings.Contains(header.Get("Set-Cookie"), "HttpOnly") {
		t.Fatal("administrator cookie must be HttpOnly")
	}
	assertHTTP(t, admin, "GET", base+"/auth/session", "", 204)

	project := createProject(t, admin, base, "Demo iOS", 1, "com.example.demo", "")
	android := createProject(t, admin, base, "Demo Android", 2, "com.example.helloworld", "")
	assertHTTP(t, admin, "POST", base+"/v1/projects", `{"name":"Duplicate","platform":1,"bundle_id":"com.example.demo"}`, 409)
	_, listed := request(t, admin, "GET", base+"/v1/projects", "", 200, nil)
	if !bytes.Contains(listed, []byte(project)) || !bytes.Contains(listed, []byte(android)) {
		t.Fatalf("registered projects missing: %s", listed)
	}

	id, token := issueToken(t, admin, base, project, "release")
	_, otherToken := issueToken(t, admin, base, project, "developer")
	bearer := map[string]string{"Authorization": "Bearer " + token}
	for _, path := range []string{"/v1/projects", "/v1/system/settings", "/v1/projects/" + project + "/tokens", "/v1/projects/" + project + "/builds"} {
		request(t, anonymous, "GET", base+path, "", 403, bearer)
	}
	request(t, anonymous, "DELETE", base+"/v1/tokens/"+id, "", 403, bearer)
	request(t, anonymous, "POST", base+"/v1/builds/uploads", `{"file_name":"demo.apk"}`, 400, bearer)
	request(t, anonymous, "POST", base+"/v1/builds/uploads", jsonBody(t, map[string]string{"file_name": "demo.ipa", "project_id": android}), 403, bearer)
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads", `{"file_name":"demo.ipa","project_id":"0"}`, 400)

	ipa := filepath.Join(t.TempDir(), "Demo.IPA")
	writeIPA(t, ipa)
	install := cliUpload(t, base, token, ipa, exitOK)
	assertHTTP(t, anonymous, "GET", install, "", 200)
	buildID := filepath.Base(install)
	request(t, anonymous, "GET", base+"/v1/builds/"+buildID, "", 403, bearer)
	request(t, anonymous, "DELETE", base+"/v1/builds/"+buildID, "", 403, bearer)
	_, versions := request(t, admin, "GET", base+"/v1/projects/"+project+"/builds?page_size=1", "", 200, nil)
	version := dataOf[struct {
		Builds []struct {
			InstallURL string `json:"install_url"`
		}
	}](t, versions)
	if len(version.Builds) != 1 || version.Builds[0].InstallURL != install {
		t.Fatalf("project builds = %+v, want %s", version.Builds, install)
	}
	assertHTTP(t, admin, "DELETE", base+"/v1/projects/"+project, "", 409)

	mismatched := filepath.Join(t.TempDir(), "Other.ipa")
	writeIPAWithPlist(t, mismatched, strings.Replace(samplePlist, "com.example.demo", "com.example.other", 1))
	if output := cliUpload(t, base, token, mismatched, exitFail); !strings.Contains(output, "IDENTIFIER_MISMATCH") &&
		!strings.Contains(output, "identifier does not match") {
		t.Fatalf("mismatch error: %s", output)
	}
	_, versions = request(t, admin, "GET", base+"/v1/projects/"+project+"/builds", "", 200, nil)
	count := dataOf[struct{ Builds []json.RawMessage }](t, versions)
	if len(count.Builds) != 1 {
		t.Fatalf("mismatched artifact left a build: %s", versions)
	}

	pending := createUpload(t, anonymous, base, "", "demo.ipa", bearer)
	finalize := base + "/v1/builds/uploads/" + pending.ID + "/finalize"
	request(t, anonymous, "POST", finalize, "", 403, map[string]string{"Authorization": "Bearer " + otherToken})
	assertHTTP(t, admin, "POST", finalize, "", 403)
	request(t, anonymous, "POST", finalize, "", 409, bearer)
	assertHTTP(t, admin, "DELETE", base+"/v1/tokens/"+id, "", 200)
	request(t, anonymous, "POST", finalize, "", 401, bearer)
	request(t, anonymous, "PUT", pending.URL, "discard", 403, map[string]string{"Content-Type": "application/octet-stream"})
	cliUpload(t, base, token, ipa, exitAuth)

	assertHTTP(t, admin, "DELETE", base+"/v1/builds/"+pending.ID, "", 200)
	assertHTTP(t, admin, "DELETE", base+"/v1/builds/"+buildID, "", 200)
	assertHTTP(t, admin, "DELETE", base+"/v1/projects/"+project, "", 200)
	assertHTTP(t, anonymous, "GET", install, "", 404)
	request(t, anonymous, "POST", base+"/v1/builds/uploads", `{"file_name":"demo.ipa"}`, 401, map[string]string{"Authorization": "Bearer " + otherToken})
	cookie, _ := url.Parse(base)
	previous := admin.Jar.Cookies(cookie)
	assertHTTP(t, admin, "POST", base+"/auth/logout", "", 204)
	admin.Jar.SetCookies(cookie, previous)
	assertHTTP(t, admin, "GET", base+"/v1/projects", "", 401)
}

func TestSystemSettings(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)

	header, body := request(t, admin, "GET", base+"/v1/system/settings", "", 200, nil)
	got := dataOf[struct {
		Administrator  string
		PublicBaseURL  string `json:"public_base_url"`
		MaxUploadBytes int64  `json:"max_upload_bytes"`
	}](t, body)
	if got.Administrator != "admin" || got.PublicBaseURL != base || got.MaxUploadBytes != 32<<20 {
		t.Fatalf("settings = %+v", got)
	}
	if bytes.Contains(body, []byte("test-admin-password")) || header.Get("Cache-Control") != "no-store" {
		t.Fatal("deployment settings must omit credentials and disable caching")
	}
}

func TestProjectDownloadAccess(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	project := createProject(t, admin, base, "Demo iOS", 1, "com.example.demo", "project-password")
	android := createProject(t, admin, base, "Demo Android", 2, "com.example.helloworld", "android-password")
	_, token := issueToken(t, admin, base, project, "release")
	ipa := filepath.Join(t.TempDir(), "demo.ipa")
	writeIPA(t, ipa)
	first := cliUpload(t, base, token, ipa, exitOK)
	second := cliUpload(t, base, token, ipa, exitOK)
	androidInstall := adminUpload(t, admin, base, android, filepath.Join("..", "..", "internal", "pkg", "apppackage", "testdata", "helloworld.apk"))

	anonymous, unlocked := browser(t), browser(t)
	filePath := base + "/files/builds/" + filepath.Base(first) + "/app.ipa"
	assertHTTP(t, anonymous, "GET", first+"/app.plist", "", 403)
	assertHTTP(t, anonymous, "GET", filePath, "", 403)
	header, locked := request(t, anonymous, "GET", first, "", 200, nil)
	if !bytes.Contains(locked, []byte("Download password")) || bytes.Contains(locked, []byte("itms-services:")) || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("locked page leaked details or cacheable: %s", locked)
	}
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	request(t, unlocked, "POST", first, "password=incorrect", 401, form)
	request(t, unlocked, "POST", first, "password=project-password", 303, form)
	_, page := request(t, unlocked, "GET", first, "", 200, nil)
	manifest := manifestLink(t, page)
	_, secondPage := request(t, unlocked, "GET", second, "", 200, nil)
	manifestLink(t, secondPage)
	_, otherPage := request(t, unlocked, "GET", androidInstall, "", 200, nil)
	if !bytes.Contains(otherPage, []byte("Download password")) {
		t.Fatal("unlock carried over to another project")
	}

	_, plist := request(t, anonymous, "GET", manifest, "", 200, nil)
	download := html.UnescapeString(between(t, plist, "<key>url</key><string>", "</string>"))
	_, data := request(t, anonymous, "GET", download, "", 200, nil)
	expected, err := os.ReadFile(ipa)
	if err != nil || !bytes.Equal(data, expected) {
		t.Fatalf("downloaded IPA differs from original: %v", err)
	}
	grantURL, err := url.Parse(download)
	if err != nil || grantURL.RawQuery == "" {
		t.Fatalf("download missing grant: %v", err)
	}
	assertHTTP(t, anonymous, "GET", base+"/files/builds/"+filepath.Base(second)+"/app.ipa?"+grantURL.RawQuery, "", 403)

	assertHTTP(t, admin, "PUT", base+"/v1/projects/"+project+"/access", `{"password":"replacement-password"}`, 200)
	assertHTTP(t, anonymous, "GET", manifest, "", 403)
	assertHTTP(t, anonymous, "GET", download, "", 403)
	_, lockedAgain := request(t, unlocked, "GET", second, "", 200, nil)
	if !bytes.Contains(lockedAgain, []byte("Download password")) {
		t.Fatal("browser unlock survived password rotation")
	}
	request(t, unlocked, "POST", second, "password=replacement-password", 303, form)
	_, readyAgain := request(t, unlocked, "GET", first, "", 200, nil)
	rotatedManifest := manifestLink(t, readyAgain)

	assertHTTP(t, admin, "PUT", base+"/v1/projects/"+project+"/access", `{}`, 200)
	assertHTTP(t, anonymous, "GET", first+"/app.plist", "", 200)
	assertHTTP(t, anonymous, "GET", filePath, "", 200)
	assertHTTP(t, anonymous, "GET", rotatedManifest, "", 403)
	assertHTTP(t, admin, "PUT", base+"/v1/projects/"+project+"/access", `{"password":"final-password"}`, 200)
	assertHTTP(t, anonymous, "GET", filePath, "", 403)

	androidFile := base + "/files/builds/" + filepath.Base(androidInstall) + "/app.apk"
	assertHTTP(t, anonymous, "GET", androidFile, "", 403)
	request(t, unlocked, "POST", androidInstall, "password=android-password", 303, form)
	_, androidPage := request(t, unlocked, "GET", androidInstall, "", 200, nil)
	apkLink := html.UnescapeString(between(t, androidPage, `class="install" href="`, `"`))
	if !strings.HasPrefix(apkLink, androidFile+"?grant=") {
		t.Fatalf("unexpected APK URL: %q", apkLink)
	}
	assertHTTP(t, anonymous, "GET", apkLink, "", 200)
}

func TestUploadPublicationAndExpiredGrant(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	project := createProject(t, admin, base, "Demo", 1, "com.example.demo", "")
	ipa := filepath.Join(t.TempDir(), "demo.ipa")
	writeIPA(t, ipa)
	body, err := os.ReadFile(ipa)
	if err != nil {
		t.Fatal(err)
	}

	pending := createUpload(t, admin, base, project, "demo.ipa", nil)
	request(t, http.DefaultClient, "PUT", pending.URL, string(body), 200, map[string]string{"Content-Type": "application/octet-stream"})
	request(t, http.DefaultClient, "PUT", pending.URL, string(body), 400, map[string]string{"Content-Type": "application/octet-stream"})
	download := base + "/files/builds/" + pending.ID + "/app.ipa"
	assertHTTP(t, http.DefaultClient, "GET", download, "", 404)
	assertHTTP(t, http.DefaultClient, "GET", base+"/get/"+pending.ID, "", 404)
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+pending.ID+"/finalize", "", 200)
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+pending.ID+"/finalize", "", 200)
	assertHTTP(t, http.DefaultClient, "GET", download, "", 200)

	deleted := createUpload(t, admin, base, project, "demo.ipa", nil)
	assertHTTP(t, admin, "DELETE", base+"/v1/builds/"+deleted.ID, "", 200)
	request(t, http.DefaultClient, "PUT", deleted.URL, string(body), 410, map[string]string{"Content-Type": "application/octet-stream"})
}

type uploadGrant struct {
	ID  string `json:"upload_id"`
	URL string `json:"upload_url"`
}

func createUpload(t *testing.T, client *http.Client, base, project, file string, headers map[string]string) uploadGrant {
	t.Helper()
	fields := map[string]string{"file_name": file}
	if project != "" {
		fields["project_id"] = project
	}
	_, response := request(t, client, "POST", base+"/v1/builds/uploads", jsonBody(t, fields), 200, headers)
	return dataOf[uploadGrant](t, response)
}

func adminUpload(t *testing.T, client *http.Client, base, project, file string) string {
	t.Helper()
	grant := createUpload(t, client, base, project, filepath.Base(file), nil)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	request(t, http.DefaultClient, "PUT", grant.URL, string(raw), 200, map[string]string{"Content-Type": "application/octet-stream"})
	_, response := request(t, client, "POST", base+"/v1/builds/uploads/"+grant.ID+"/finalize", "", 200, nil)
	return dataOf[buildResponse](t, response).InstallURL
}

func createProject(t *testing.T, client *http.Client, base, name string, platform int, bundle, password string) string {
	t.Helper()
	body := jsonBody(t, map[string]any{"name": name, "platform": platform, "bundle_id": bundle, "password": password})
	_, response := request(t, client, "POST", base+"/v1/projects", body, 200, nil)
	return dataOf[struct{ Project struct{ ID string } }](t, response).Project.ID
}

func issueToken(t *testing.T, client *http.Client, base, project, name string) (string, string) {
	t.Helper()
	_, response := request(t, client, "POST", base+"/v1/projects/"+project+"/tokens", jsonBody(t, map[string]string{"name": name}), 200, nil)
	out := dataOf[struct {
		Token  struct{ ID string }
		Secret string
	}](t, response)
	if out.Token.ID == "" || len(out.Secret) != 40 {
		t.Fatalf("missing token ID or secret")
	}
	_, listed := request(t, client, "GET", base+"/v1/projects/"+project+"/tokens", "", 200, nil)
	if !bytes.Contains(listed, []byte(out.Token.ID)) || bytes.Contains(listed, []byte(out.Secret)) {
		t.Fatal("token listing must identify the token and omit its secret")
	}
	return out.Token.ID, out.Secret
}

func cliUpload(t *testing.T, base, token, file string, want int) string {
	t.Helper()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"--server", base, "--token-file", tokenFile, "upload", file}, &stdout, &stderr)
	if code != want {
		t.Fatalf("upload exit = %d, want %d: %s", code, want, stderr.String())
	}
	if want == exitOK {
		return strings.TrimSpace(stdout.String())
	}
	return stderr.String()
}

func dataOf[T any](t *testing.T, body []byte) T {
	t.Helper()
	var response struct {
		Data    T
		Success bool
	}
	if err := json.Unmarshal(body, &response); err != nil || !response.Success {
		t.Fatalf("invalid success response: %s (%v)", body, err)
	}
	return response.Data
}

func jsonBody(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func browser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func assertHTTP(t *testing.T, client *http.Client, method, target, body string, status int) {
	t.Helper()
	request(t, client, method, target, body, status, nil)
}

func request(t *testing.T, client *http.Client, method, target, body string, status int, headers map[string]string) (http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s returned %d, want %d: %.400s", method, target, res.StatusCode, status, data)
	}
	return res.Header, data
}

func manifestLink(t *testing.T, page []byte) string {
	t.Helper()
	raw := html.UnescapeString(between(t, page, `class="install" href="`, `"`))
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "itms-services" || target.Query().Get("url") == "" {
		t.Fatalf("invalid iOS installation link: %q", raw)
	}
	return target.Query().Get("url")
}

var adminHash = sync.OnceValues(func() (string, error) { return access.HashAdminPassword("test-admin-password") })

func testAdminHash(t *testing.T) string {
	t.Helper()
	hash, err := adminHash()
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func startServer(t *testing.T, dir string) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return startServerAt(t, dir, address)
}

// startServerTuned is startServer with a configuration tweak.
func startServerTuned(t *testing.T, dir string, tune func(*config.Distribution)) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return startServerWith(t, dir, address, tune)
}

func startServerAt(t *testing.T, dir, address string) (string, func()) {
	t.Helper()
	return startServerWith(t, dir, address, nil)
}

// startServerWith starts a server whose configuration tune may adjust.
func startServerWith(t *testing.T, dir, address string, tune func(*config.Distribution)) (string, func()) {
	t.Helper()
	base := "http://" + address
	conf := config.Distribution{
		Database:      config.DatabaseConfig{Path: filepath.Join(dir, "apds.db"), AutoMigrate: true, WorkerID: 1},
		Storage:       config.StorageConfig{RootDir: filepath.Join(dir, "uploads")},
		FileServer:    config.FileServerConfig{PutBase: base + "/uploads", GetBase: base + "/files", KeyTTLSeconds: 300},
		Upload:        config.UploadConfig{MaxBytes: 32 << 20},
		PublicBaseURL: base,
		Admin:         config.AdminConfig{Username: "admin", PasswordHash: testAdminHash(t)},
		InstallPage:   config.InstallPageConfig{Title: "Test"},
		Sweep:         config.SweepConfig{Enabled: false, IntervalSeconds: 3600, PendingTTLSeconds: 86400},
	}
	if tune != nil {
		tune(&conf)
	}
	if err := os.MkdirAll(conf.Storage.RootDir, 0o750); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(conf)
	if err != nil {
		t.Fatal(err)
	}
	store, err := distribution.NewStore(conf, db)
	if err != nil {
		t.Fatal(err)
	}
	files, err := distribution.NewFileServer(conf, store)
	if err != nil {
		t.Fatal(err)
	}
	uc := distribution.NewUsecase(db, store, files, conf)
	httpConf := api.HTTPConfig{
		Address: address,
		Options: httpsrv.Options{MaxBodyBytes: 32 << 20, ReadTimeoutSeconds: 60},
	}
	life, err := mount.NewLifecycle(distsvc.NewService(uc, conf), uc, files, db, installpage.New(conf), conf, api.Config{HTTP: httpConf})
	if err != nil {
		t.Fatal(err)
	}
	web := api.NewWebServer(api.Config{HTTP: httpConf}, life)
	errCh := make(chan error, 1)
	go func() { errCh <- web.Start(t.Context()) }()
	waitReady(t, address, errCh)
	return base, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = web.Stop(ctx)
	}
}

func waitReady(t *testing.T, address string, errCh <-chan error) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		select {
		case startErr := <-errCh:
			t.Fatal(startErr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func between(t *testing.T, raw []byte, start, end string) string {
	t.Helper()
	text := string(raw)
	from := strings.Index(text, start)
	if from < 0 {
		t.Fatalf("missing %q", start)
	}
	text = text[from+len(start):]
	to := strings.Index(text, end)
	if to < 0 {
		t.Fatalf("missing %q", end)
	}
	return text[:to]
}

func writeIPA(t *testing.T, path string) {
	t.Helper()
	writeIPAWithPlist(t, path, samplePlist)
}

func writeIPAWithPlist(t *testing.T, path, plist string) {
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
	if _, err := entry.Write([]byte(plist)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

const samplePlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.example.demo</string>
<key>CFBundleDisplayName</key><string>Demo App</string>
<key>CFBundleShortVersionString</key><string>1.2.3</string>
</dict></plist>`
