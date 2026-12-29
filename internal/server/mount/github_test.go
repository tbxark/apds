package mount

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sphere/httpx"
	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
)

var testGitHub = config.GitHubConfig{ClientID: "client", ClientSecret: "secret", AllowedUsers: []string{"Octo"}}

// fakeGitHub answers requests for GitHub. It turns the code "<login>" into an
// access token for that login, whose account ID is id.
type fakeGitHub struct {
	handler http.Handler
	id      int64
}

func newFakeGitHub() *fakeGitHub {
	f := &fakeGitHub{id: 4}
	mux := http.NewServeMux()
	mux.HandleFunc("POST github.com/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		code := r.FormValue("code")
		if r.FormValue("client_secret") != "secret" || r.FormValue("code_verifier") == "" || code == "bad" {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok-" + code, "token_type": "bearer"})
	})
	mux.HandleFunc("GET api.github.com/user", func(w http.ResponseWriter, r *http.Request) {
		login, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer tok-")
		_ = json.NewEncoder(w).Encode(map[string]any{"login": login, "id": f.id})
	})
	f.handler = mux
	return f
}

func (f *fakeGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func newGitHubTestServer(t *testing.T, github http.RoundTripper) http.Handler {
	t.Helper()
	dir := t.TempDir()
	conf := config.Distribution{
		PublicBaseURL: "https://app.test/",
		Database:      config.DatabaseConfig{Path: filepath.Join(dir, "apds.db"), AutoMigrate: true, WorkerID: 1},
		Storage:       config.StorageConfig{RootDir: dir},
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
	auth, err := newGitHubAuth(testGitHub, conf.PublicBaseURL, github)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		uc: biz.NewUsecase(db, store, files, conf), files: files, conf: conf,
		admin: adminAuth{github: auth},
		limit: func(next httpx.Handler) httpx.Handler { return next },
	}
	engine := httpsrv.NewServer("test", "", httpsrv.Options{})
	app.mountAdmin(engine.Group("/"))
	return engine.(http.Handler)
}

func getWith(server http.Handler, target string, cookies []*http.Cookie) *http.Response {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	return rec.Result()
}

func TestGitHubSignIn(t *testing.T) {
	github := newFakeGitHub()
	server := newGitHubTestServer(t, github)

	// signIn returns the callback's response for a user who approves as code.
	signIn := func(code string, sameBrowser bool) *http.Response {
		t.Helper()
		login := getWith(server, "/auth/github/login", nil)
		location, err := url.Parse(login.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		query := location.Query()
		if location.Host != "github.com" || query.Get("client_id") != "client" || query.Get("allow_signup") != "false" ||
			query.Get("redirect_uri") != "https://app.test/auth/callback/github" {
			t.Fatalf("authorize URL = %v", location)
		}
		cookies := login.Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
			t.Fatalf("login cookies = %v", cookies)
		}
		if !strings.HasPrefix("/auth/callback/github", cookies[0].Path+"/") {
			t.Fatalf("the callback does not get a cookie with path %s", cookies[0].Path)
		}
		if !sameBrowser {
			cookies = nil
		}
		return getWith(server, "/auth/callback/github?"+url.Values{"code": {code}, "state": {query.Get("state")}}.Encode(), cookies)
	}

	done := signIn("octo", true)
	if got := done.Header.Get("Location"); got != "/" {
		t.Fatalf("sign-in ends at %q, want /", got)
	}
	if session := getWith(server, "/auth/session", done.Cookies()); session.StatusCode != http.StatusNoContent {
		t.Fatalf("session status = %d after sign-in", session.StatusCode)
	}

	for name, tc := range map[string]struct {
		code        string
		sameBrowser bool
		accountID   int64
		want        string
	}{
		"rejected code":                {"bad", true, 4, "github_failed"},
		"callback of another browser":  {"octo", false, 4, "github_failed"},
		"user not listed":              {"mallory", true, 5, "github_forbidden"},
		"listed name, another account": {"octo", true, 6, "github_forbidden"},
	} {
		t.Run(name, func(t *testing.T) {
			github.id = tc.accountID
			resp := signIn(tc.code, tc.sameBrowser)
			if got := resp.Header.Get("Location"); got != "/?login_error="+tc.want {
				t.Errorf("ends at %q, want login_error=%s", got, tc.want)
			}
			for _, cookie := range resp.Cookies() {
				if cookie.Name == adminCookie {
					t.Error("a failed sign-in set a session cookie")
				}
			}
		})
	}
}

func TestRetryTransportRepeatsStalledRequests(t *testing.T) {
	var calls atomic.Int32
	stall := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			// Stall in the middle of the response.
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
			select {
			case <-stall:
			case <-r.Context().Done():
			}
			return
		}
		_, _ = io.WriteString(w, r.FormValue("code"))
	}))
	defer server.Close()
	defer close(stall)

	client := &http.Client{Transport: retryTransport{next: http.DefaultTransport, timeout: 100 * time.Millisecond}}
	resp, err := client.PostForm(server.URL, url.Values{"code": {"octo"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "octo" || calls.Load() != 2 {
		t.Fatalf("body = %q, %v after %d requests; want the form again in the second", body, err, calls.Load())
	}
}

func TestAdminAuthAcceptsOnlyConfiguredIdentities(t *testing.T) {
	both, err := newAdminAuth(config.AdminConfig{Username: "admin", PasswordHash: "hash", GitHub: testGitHub}, "https://app.test")
	if err != nil {
		t.Fatal(err)
	}
	for name, hash := range map[string]string{"password": both.passwordHash, "github user": githubIdentity("OCTO")} {
		if !both.accepts(hash) {
			t.Errorf("%s session rejected", name)
		}
	}
	for name, hash := range map[string]string{"unlisted user": githubIdentity("mallory"), "empty": "", "junk": "x"} {
		if both.accepts(hash) {
			t.Errorf("%s session accepted", name)
		}
	}

	githubOnly, err := newAdminAuth(config.AdminConfig{GitHub: testGitHub}, "https://app.test")
	if err != nil {
		t.Fatal(err)
	}
	if githubOnly.passwordHash != "" || githubOnly.accepts("") {
		t.Fatal("without a password hash, no password session may be accepted")
	}
}
