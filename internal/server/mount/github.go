package mount

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/sphere/log"
	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
)

const (
	githubStateCookie = "apds_oauth_state"
	githubCookiePath  = "/auth/github"
	githubStateTTL    = 10 * time.Minute
	githubMaxBody     = 1 << 20

	githubAttempts       = 3
	githubAttemptTimeout = 6 * time.Second
)

// githubAuth signs in GitHub users through the OAuth web flow. Only the login
// name and account ID are read; the access token is discarded as soon as it has been used.
type githubAuth struct {
	clientID     string
	clientSecret string
	redirectURI  string
	hashes       map[string]struct{} // identity hashes of allowed users
	authorizeURL string
	tokenURL     string
	userURL      string
	client       *http.Client
	timeout      time.Duration // per attempt
}

func newGitHubAuth(conf config.GitHubConfig, publicBaseURL string) *githubAuth {
	g := &githubAuth{
		clientID:     conf.ClientID,
		clientSecret: conf.ClientSecret,
		redirectURI:  strings.TrimRight(publicBaseURL, "/") + githubCookiePath + "/callback",
		hashes:       make(map[string]struct{}, len(conf.AllowedUsers)),
		authorizeURL: "https://github.com/login/oauth/authorize",
		tokenURL:     "https://github.com/login/oauth/access_token",
		userURL:      "https://api.github.com/user",
		timeout:      githubAttemptTimeout,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
	for _, user := range conf.AllowedUsers {
		g.hashes[githubIdentity(user)] = struct{}{}
	}
	return g
}

// githubIdentity is the value stored in a session for a GitHub user. GitHub
// logins are case-insensitive.
func githubIdentity(login string) string {
	sum := sha256.Sum256([]byte("github\x00" + strings.ToLower(login)))
	return hex.EncodeToString(sum[:])
}

func (g *githubAuth) accepts(adminHash string) bool {
	_, ok := g.hashes[adminHash]
	return ok
}

func (g *githubAuth) authorizeLocation(state string) string {
	return g.authorizeURL + "?" + url.Values{
		"client_id":    {g.clientID},
		"redirect_uri": {g.redirectURI},
		"state":        {state},
		"allow_signup": {"false"},
	}.Encode()
}

// githubUser is the part of a GitHub profile APDS reads.
type githubUser struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
}

// login exchanges an authorization code for the GitHub user's profile.
func (g *githubAuth) login(ctx context.Context, code string) (githubUser, error) {
	var token struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	form := url.Values{
		"client_id":     {g.clientID},
		"client_secret": {g.clientSecret},
		"code":          {code},
		"redirect_uri":  {g.redirectURI},
	}
	exchange := func(ctx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.tokenURL, strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req, nil
	}
	if err := g.do(ctx, exchange, &token); err != nil {
		return githubUser{}, fmt.Errorf("exchange code: %w", err)
	}
	if token.AccessToken == "" {
		return githubUser{}, fmt.Errorf("exchange code: rejected (%s)", token.Error)
	}
	var user githubUser
	profile := func(ctx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.userURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token.AccessToken)
		return req, nil
	}
	if err := g.do(ctx, profile, &user); err != nil {
		return githubUser{}, fmt.Errorf("read user: %w", err)
	}
	if user.Login == "" || user.ID <= 0 {
		return githubUser{}, errors.New("read user: empty login or account ID")
	}
	return user, nil
}

// do sends the request newReq builds. The route to GitHub can stall, so a
// request that fails at the network level is retried on a fresh connection;
// any HTTP response, including an error status, is final.
func (g *githubAuth) do(ctx context.Context, newReq func(context.Context) (*http.Request, error), out any) error {
	var err error
	for range githubAttempts {
		if err = g.try(ctx, newReq, out); !isNetworkError(err) || ctx.Err() != nil {
			return err
		}
	}
	return err
}

type networkError struct{ error }

func isNetworkError(err error) bool {
	_, ok := err.(networkError)
	return ok
}

func (g *githubAuth) try(ctx context.Context, newReq func(context.Context) (*http.Request, error), out any) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	req, err := newReq(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "apds")
	resp, err := g.client.Do(req)
	if err != nil {
		return networkError{err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, githubMaxBody)).Decode(out); err != nil {
		return networkError{err}
	}
	return nil
}

func (a *App) githubLogin(ctx httpx.Context) error {
	noStore(ctx)
	state := rand.Text()
	ctx.SetCookie(a.cookie(ctx, githubStateCookie, state, githubCookiePath, int(githubStateTTL.Seconds())))
	return ctx.Redirect(http.StatusFound, a.admin.github.authorizeLocation(state))
}

func (a *App) githubCallback(ctx httpx.Context) error {
	noStore(ctx)
	expected, _ := ctx.Cookie(githubStateCookie)
	ctx.SetCookie(a.cookie(ctx, githubStateCookie, "", githubCookiePath, -1))
	state, code := ctx.Query("state"), ctx.Query("code")
	if expected == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(state)) != 1 || code == "" {
		return loginFailed(ctx, "github_failed")
	}
	user, err := a.admin.github.login(ctx.Context(), code)
	if err != nil {
		log.Warn("github sign-in failed: " + err.Error())
		return loginFailed(ctx, "github_failed")
	}
	identity := githubIdentity(user.Login)
	if !a.admin.github.accepts(identity) {
		log.Warn("github sign-in rejected: user is not in distribution.admin.github.allowed_users")
		return loginFailed(ctx, "github_forbidden")
	}
	if err := a.uc.PinGitHubAccount(ctx.Context(), user.Login, user.ID); errors.Is(err, biz.ErrForbidden) {
		log.Warn("github sign-in rejected: the login now belongs to a different GitHub account than the one that first signed in",
			log.String("login", user.Login))
		return loginFailed(ctx, "github_forbidden")
	} else if err != nil {
		return err
	}
	if err := a.startAdminSession(ctx, identity); err != nil {
		return err
	}
	return ctx.Redirect(http.StatusFound, "/")
}

// loginFailed returns the browser to the console, which shows the reason.
func loginFailed(ctx httpx.Context, reason string) error {
	return ctx.Redirect(http.StatusFound, "/?login_error="+reason)
}
