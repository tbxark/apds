package mount

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
)

// fakeGitHub accepts the code "<login>" and answers as that GitHub user.
func fakeGitHub(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_id") != "client" || r.FormValue("client_secret") != "secret" || r.FormValue("code") == "" {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok-" + r.FormValue("code")})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		login, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer tok-")
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"login": login})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func githubApp(t *testing.T, password string) (*App, *http.Client, string) {
	t.Helper()
	dir := t.TempDir()
	conf := config.Distribution{
		Database:      config.DatabaseConfig{Path: filepath.Join(dir, "apds.db"), AutoMigrate: true, WorkerID: 1},
		Storage:       config.StorageConfig{RootDir: filepath.Join(dir, "uploads")},
		FileServer:    config.FileServerConfig{PutBase: "http://app.test/uploads", GetBase: "http://app.test/files", KeyTTLSeconds: 300},
		PublicBaseURL: "http://app.test",
		Admin: config.AdminConfig{
			Username: "admin",
			Password: password,
			GitHub:   config.GitHubConfig{ClientID: "client", ClientSecret: "secret", AllowedUsers: []string{"Octo"}},
		},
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
	files, err := biz.NewFileServer(conf, store)
	if err != nil {
		t.Fatal(err)
	}
	github := fakeGitHub(t)
	app := &App{uc: biz.NewUsecase(db, store, files, conf), conf: conf, admin: newAdminAuth(conf.Admin, conf.PublicBaseURL)}
	app.admin.github.authorizeURL = github.URL + "/authorize"
	app.admin.github.tokenURL = github.URL + "/token"
	app.admin.github.userURL = github.URL + "/user"

	engine := httpsrv.NewServer("test", "", httpsrv.Options{})
	engine.Use(app.authenticate)
	app.mountAdmin(engine.Group("/"))
	server := httptest.NewServer(engine.(http.Handler))
	t.Cleanup(server.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return app, client, server.URL
}

func get(t *testing.T, client *http.Client, target string) *http.Response {
	t.Helper()
	resp, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp
}

func beginGitHub(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	resp := get(t, client, base+"/auth/github/login")
	location, err := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || err != nil || !strings.HasSuffix(location.Path, "/authorize") {
		t.Fatalf("login redirect: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	query := location.Query()
	if query.Get("client_id") != "client" || query.Get("redirect_uri") != "http://app.test/auth/github/callback" || query.Get("state") == "" {
		t.Fatalf("authorize query: %v", query)
	}
	return query.Get("state")
}

func TestGitHubSignIn(t *testing.T) {
	app, client, base := githubApp(t, "")

	providers, err := client.Get(base + "/auth/providers")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]bool
	_ = json.NewDecoder(providers.Body).Decode(&got)
	_ = providers.Body.Close()
	if got["password"] || !got["github"] {
		t.Fatalf("providers: %v", got)
	}

	state := beginGitHub(t, client, base)
	resp := get(t, client, base+"/auth/github/callback?code=octo&state="+state)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		t.Fatalf("callback: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if status := get(t, client, base+"/auth/session").StatusCode; status != http.StatusNoContent {
		t.Fatalf("session after sign-in: %d", status)
	}

	// Removing the user from allowed_users ends the session.
	app.admin.github.hashes = map[string]struct{}{}
	if status := get(t, client, base+"/auth/session").StatusCode; status != http.StatusUnauthorized {
		t.Fatalf("session after removal: %d", status)
	}
}

func TestGitHubSignInRejects(t *testing.T) {
	_, client, base := githubApp(t, "")

	state := beginGitHub(t, client, base)
	resp := get(t, client, base+"/auth/github/callback?code=mallory&state="+state)
	if resp.Header.Get("Location") != "/?login_error=github_forbidden" {
		t.Fatalf("unlisted user: %q", resp.Header.Get("Location"))
	}

	beginGitHub(t, client, base)
	resp = get(t, client, base+"/auth/github/callback?code=octo&state=forged")
	if resp.Header.Get("Location") != "/?login_error=github_failed" {
		t.Fatalf("forged state: %q", resp.Header.Get("Location"))
	}

	fresh := beginGitHub(t, client, base)
	get(t, client, base+"/auth/github/callback?code=octo&state="+fresh) // consumes the state
	resp = get(t, client, base+"/auth/github/callback?code=octo&state="+fresh)
	if resp.Header.Get("Location") != "/?login_error=github_failed" {
		t.Fatalf("replayed state: %q", resp.Header.Get("Location"))
	}
	if status := get(t, client, base+"/auth/session").StatusCode; status != http.StatusNoContent {
		t.Fatalf("the first callback should have signed in: %d", status)
	}
}

func TestGitHubRetriesStalledRequests(t *testing.T) {
	var calls atomic.Int32
	stall := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			select {
			case <-stall:
			case <-r.Context().Done():
			}
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok-octo"})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"login": "octo"})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	defer close(stall)

	g := newGitHubAuth(config.GitHubConfig{ClientID: "client", ClientSecret: "secret", AllowedUsers: []string{"octo"}}, "http://app.test")
	g.tokenURL, g.userURL = server.URL+"/token", server.URL+"/user"
	g.timeout = 200 * time.Millisecond
	login, err := g.login(t.Context(), "code")
	if err != nil || login != "octo" || calls.Load() != 2 {
		t.Fatalf("login = %q, %v after %d token requests; want octo after 2", login, err, calls.Load())
	}
}

func TestPasswordSignInDisabledWithoutPassword(t *testing.T) {
	_, client, base := githubApp(t, "")
	resp, err := client.Post(base+"/auth/login", "application/json", strings.NewReader(`{"username":"","password":""}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("empty credentials: %d", resp.StatusCode)
	}
}

func TestBothSignInMethods(t *testing.T) {
	_, client, base := githubApp(t, "correct-horse")
	resp, err := client.Post(base+"/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"correct-horse"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("password sign-in: %d", resp.StatusCode)
	}
	state := beginGitHub(t, client, base)
	get(t, client, base+"/auth/github/callback?code=octo&state="+state)
	if status := get(t, client, base+"/auth/session").StatusCode; status != http.StatusNoContent {
		t.Fatalf("session after GitHub sign-in: %d", status)
	}
}
