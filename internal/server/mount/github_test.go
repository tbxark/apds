package mount

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tbxark/apds/internal/config"
)

var testGitHub = config.GitHubConfig{ClientID: "client", ClientSecret: "secret", AllowedUsers: []string{"Octo"}}

// fakeGitHub turns the code "<login>" into an access token for that login.
func fakeGitHub(t *testing.T, g *githubAuth) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		code := r.FormValue("code")
		if r.FormValue("client_secret") != "secret" || code == "" || code == "bad" {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok-" + code})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		login, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer tok-")
		_ = json.NewEncoder(w).Encode(map[string]any{"login": login, "id": len(login)})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	g.tokenURL, g.userURL = server.URL+"/token", server.URL+"/user"
}

func TestGitHubLoginReturnsUserName(t *testing.T) {
	g := newGitHubAuth(testGitHub, "https://app.test/")
	fakeGitHub(t, g)
	if user, err := g.login(t.Context(), "octo"); err != nil || user.Login != "octo" || user.ID != 4 {
		t.Fatalf("login = %+v, %v; want octo with ID 4", user, err)
	}
	if _, err := g.login(t.Context(), "bad"); err == nil {
		t.Fatal("a rejected code must fail")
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
		_ = json.NewEncoder(w).Encode(map[string]any{"login": "octo", "id": 1})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	defer close(stall)

	g := newGitHubAuth(testGitHub, "https://app.test")
	g.tokenURL, g.userURL = server.URL+"/token", server.URL+"/user"
	g.timeout = 100 * time.Millisecond
	if user, err := g.login(t.Context(), "code"); err != nil || user.Login != "octo" || calls.Load() != 2 {
		t.Fatalf("login = %+v, %v after %d token requests; want octo after 2", user, err, calls.Load())
	}
}

func TestGitHubAuthorizeLocation(t *testing.T) {
	g := newGitHubAuth(testGitHub, "https://app.test/")
	location, err := url.Parse(g.authorizeLocation("abc"))
	if err != nil {
		t.Fatal(err)
	}
	query := location.Query()
	if query.Get("client_id") != "client" || query.Get("state") != "abc" || query.Get("redirect_uri") != "https://app.test/auth/github/callback" {
		t.Fatalf("authorize query = %v", query)
	}
}

func TestAdminAuthAcceptsOnlyConfiguredIdentities(t *testing.T) {
	both := newAdminAuth(config.AdminConfig{Username: "admin", PasswordHash: "hash", GitHub: testGitHub}, "https://app.test")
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

	githubOnly := newAdminAuth(config.AdminConfig{GitHub: testGitHub}, "https://app.test")
	if githubOnly.passwordHash != "" || githubOnly.accepts("") {
		t.Fatal("without a password hash, no password session may be accepted")
	}
}
