package mount

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/server/auth/oauth"
	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
)

const (
	oauthSecretCookie = "apds_oauth"
	oauthCookiePath   = "/auth" // covers the login and the callback route
	oauthCallbackPath = "/auth/callback"
	oauthTTL          = 10 * time.Minute

	githubMaxBody        = 1 << 20
	githubAttempts       = 3
	githubAttemptTimeout = 6 * time.Second
)

// githubAuth signs in GitHub users through the OAuth web flow. Only the login
// name and account ID are used.
type githubAuth struct {
	oauth  *oauth.Client
	hashes map[string]struct{} // identity hashes of allowed users
}

func newGitHubAuth(conf config.GitHubConfig, publicBaseURL string, transport http.RoundTripper) (*githubAuth, error) {
	client, err := oauth.New(strings.TrimRight(publicBaseURL, "/")+oauthCallbackPath,
		oauth.NewGitHub(conf.ClientID, conf.ClientSecret, oauth.WithHTTPClient(&http.Client{
			Transport: retryTransport{next: transport, timeout: githubAttemptTimeout},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		})))
	if err != nil {
		return nil, fmt.Errorf("github sign-in: %w", err)
	}
	g := &githubAuth{oauth: client, hashes: make(map[string]struct{}, len(conf.AllowedUsers))}
	for _, user := range conf.AllowedUsers {
		g.hashes[githubIdentity(user)] = struct{}{}
	}
	return g, nil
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

// retryTransport repeats a request that fails at the network level on a fresh
// connection, because the route to GitHub can stall. Any complete HTTP
// response, including an error status, is final. Each attempt covers the body.
type retryTransport struct {
	next    http.RoundTripper
	timeout time.Duration // per attempt
}

func (t retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for attempt := 1; ; attempt++ {
		resp, err := t.try(req)
		if err == nil || attempt == githubAttempts || req.Context().Err() != nil {
			return resp, err
		}
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req = req.Clone(req.Context())
			req.Body = body
		}
	}
}

func (t retryTransport) try(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), t.timeout)
	defer cancel()
	resp, err := t.next.RoundTrip(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, githubMaxBody))
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

func (a *App) githubLogin(ctx httpx.Context) error {
	noStore(ctx)
	attempt, err := a.admin.github.oauth.Begin("github")
	if err != nil {
		return err
	}
	ctx.SetCookie(a.cookie(ctx, oauthSecretCookie, attempt.Secret, oauthCookiePath, int(oauthTTL.Seconds())))
	return ctx.Redirect(http.StatusFound, attempt.URL+"&allow_signup=false")
}

func (a *App) githubCallback(ctx httpx.Context) error {
	noStore(ctx)
	secret, _ := ctx.Cookie(oauthSecretCookie) // without it, Complete fails
	ctx.SetCookie(a.cookie(ctx, oauthSecretCookie, "", oauthCookiePath, -1))
	user, err := a.admin.github.oauth.Complete(ctx.Context(), "github", secret, oauth.Callback{
		Code: ctx.Query("code"), State: ctx.Query("state"), Error: ctx.Query("error"),
	})
	if err != nil {
		log.Warn("github sign-in failed: " + err.Error())
		return loginFailed(ctx, "github_failed")
	}
	identity := githubIdentity(user.Username)
	if !a.admin.github.accepts(identity) {
		log.Warn("github sign-in rejected: user is not in distribution.admin.github.allowed_users")
		return loginFailed(ctx, "github_forbidden")
	}
	accountID, err := strconv.ParseInt(user.Subject, 10, 64)
	if err != nil {
		return err
	}
	if err := a.uc.PinGitHubAccount(ctx.Context(), user.Username, accountID); errors.Is(err, biz.ErrForbidden) {
		log.Warn("github sign-in rejected: the login now belongs to a different GitHub account than the one that first signed in",
			log.String("login", user.Username))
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
