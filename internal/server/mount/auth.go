package mount

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/httpx/stdx"
	"github.com/go-sphere/sphere/server/middleware/ratelimiter"
	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/access"
	"golang.org/x/time/rate"
)

const (
	adminCookie  = "apds_admin"
	adminSession = 24 * time.Hour
	maxFormBytes = 4096
)

var originProtection http.CrossOriginProtection

// adminAuth holds the enabled sign-in methods. A session records the identity
// hash it was issued for, so removing a user or changing the password ends
// that identity's sessions.
type adminAuth struct {
	username     [sha256.Size]byte
	bcryptHash   string
	passwordHash string // session identity; empty when password sign-in is disabled
	github       *githubAuth
}

func newAdminAuth(conf config.AdminConfig, publicBaseURL string) (adminAuth, error) {
	auth := adminAuth{}
	if conf.PasswordHash != "" {
		fp := sha256.Sum256([]byte(conf.Username + "\x00" + conf.PasswordHash))
		auth.username = sha256.Sum256([]byte(conf.Username))
		auth.bcryptHash = conf.PasswordHash
		auth.passwordHash = hex.EncodeToString(fp[:])
	}
	if conf.GitHub.Enabled() {
		github, err := newGitHubAuth(conf.GitHub, publicBaseURL, http.DefaultTransport)
		if err != nil {
			return adminAuth{}, err
		}
		auth.github = github
	}
	return auth, nil
}

func (a adminAuth) accepts(adminHash string) bool {
	if a.passwordHash != "" && adminHash == a.passwordHash {
		return true
	}
	return a.github != nil && a.github.accepts(adminHash)
}

func noStore(ctx httpx.Context) {
	ctx.SetHeader("Cache-Control", "no-store")
	ctx.SetHeader("Referrer-Policy", "no-referrer")
}

func sameOrigin(ctx httpx.Context) error {
	native, ok := httpx.AsNativeContext[*stdx.Native](ctx)
	if !ok || originProtection.Check(native.Request()) != nil {
		return distributionv1.CommonError_COMMON_ERROR_FORBIDDEN
	}
	return nil
}

func credentialRateLimit() httpx.Middleware {
	return ratelimiter.NewRateLimiter(func(ctx httpx.Context) string {
		return rateLimitKey(ctx.ClientIP())
	}, func(httpx.Context) (*rate.Limiter, time.Duration) {
		return rate.NewLimiter(rate.Every(5*time.Second), 8), 5 * time.Minute
	})
}

// rateLimitKey groups clients for the credential rate limit. An IPv6 client
// usually holds a whole /64 and can pick any address in it, so the /64 is one
// client; an IPv4 address, including one mapped into IPv6, is its own.
func rateLimitKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	prefix, err := addr.WithZone("").Prefix(64)
	if err != nil {
		return ip
	}
	return prefix.String()
}

func (a *App) mountAdmin(root httpx.Router) {
	limit := a.limit
	root.GET("/auth/providers", a.providers)
	root.POST("/auth/login", limit(a.login))
	if a.admin.github != nil {
		root.GET("/auth/github/login", limit(a.githubLogin))
		root.GET(oauthCallbackPath+"/github", limit(a.githubCallback))
	}
	root.GET("/auth/session", a.session)
	root.POST("/auth/logout", a.logout)
}

func (a *App) providers(ctx httpx.Context) error {
	noStore(ctx)
	return ctx.JSON(http.StatusOK, map[string]bool{
		"password": a.admin.passwordHash != "",
		"github":   a.admin.github != nil,
	})
}

func (a *App) login(ctx httpx.Context) error {
	noStore(ctx)
	if err := sameOrigin(ctx); err != nil {
		return err
	}
	if a.admin.passwordHash == "" {
		return distributionv1.CommonError_COMMON_ERROR_UNAUTHORIZED
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	raw, err := io.ReadAll(io.LimitReader(ctx.BodyReader(), maxFormBytes+1))
	if err != nil || len(raw) > maxFormBytes || json.Unmarshal(raw, &body) != nil {
		return distributionv1.CommonError_COMMON_ERROR_INVALID_PARAMETER
	}
	username := sha256.Sum256([]byte(body.Username))
	userOK := subtle.ConstantTimeCompare(username[:], a.admin.username[:]) == 1
	passwordOK := access.CheckAdminPassword(a.admin.bcryptHash, body.Password) // always run, so timing does not reveal the username
	if !userOK || !passwordOK {
		return distributionv1.CommonError_COMMON_ERROR_UNAUTHORIZED
	}
	if err := a.startAdminSession(ctx, a.admin.passwordHash); err != nil {
		return err
	}
	return ctx.NoContent(http.StatusNoContent)
}

func (a *App) startAdminSession(ctx httpx.Context, adminHash string) error {
	if err := a.clearAdminSession(ctx); err != nil {
		return err
	}
	session := rand.Text()
	if err := a.uc.CreateAdminSession(ctx.Context(), session, adminHash, adminSession); err != nil {
		return err
	}
	ctx.SetCookie(a.cookie(ctx, adminCookie, session, "/", int(adminSession.Seconds())))
	return nil
}

func (a *App) session(ctx httpx.Context) error {
	noStore(ctx)
	if err := a.requireAdmin(ctx); err != nil {
		return err
	}
	return ctx.NoContent(http.StatusNoContent)
}

func (a *App) logout(ctx httpx.Context) error {
	noStore(ctx)
	if err := sameOrigin(ctx); err != nil {
		return err
	}
	if err := a.clearAdminSession(ctx); err != nil {
		return err
	}
	ctx.SetCookie(a.cookie(ctx, adminCookie, "", "/", -1))
	return ctx.NoContent(http.StatusNoContent)
}

func (a *App) clearAdminSession(ctx httpx.Context) error {
	session, err := ctx.Cookie(adminCookie)
	if err != nil || session == "" {
		return nil
	}
	return a.uc.DeleteAdminSession(ctx.Context(), session)
}

func (a *App) requireAdmin(ctx httpx.Context) error {
	session, err := ctx.Cookie(adminCookie)
	if err != nil || session == "" {
		return distributionv1.CommonError_COMMON_ERROR_UNAUTHORIZED
	}
	valid, err := a.uc.ValidateAdminSession(ctx.Context(), session, a.admin.accepts)
	if err != nil {
		return err
	}
	if !valid {
		return distributionv1.CommonError_COMMON_ERROR_UNAUTHORIZED
	}
	return nil
}

func (a *App) isAdminSession(ctx httpx.Context) bool {
	return a.requireAdmin(ctx) == nil
}

func (a *App) cookie(ctx httpx.Context, name, value, path string, maxAge int) *http.Cookie {
	secure := strings.HasPrefix(a.conf.PublicBaseURL, "https://")
	if native, ok := httpx.AsNativeContext[*stdx.Native](ctx); ok {
		secure = secure || native.Request().TLS != nil
	}
	return &http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: maxAge,
		Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

func (a *App) authenticate(next httpx.Handler) httpx.Handler {
	return func(ctx httpx.Context) error {
		if !strings.HasPrefix(ctx.FullPath(), "/v1/") {
			return next(ctx)
		}
		noStore(ctx)
		actor, err := a.apiActor(ctx)
		if err != nil {
			return err
		}
		ctx.SetContext(biz.WithUploadActor(ctx.Context(), actor))
		return next(ctx)
	}
}

func (a *App) apiActor(ctx httpx.Context) (biz.UploadActor, error) {
	authorization := ctx.Header("Authorization")
	if authorization == "" {
		if err := sameOrigin(ctx); err != nil {
			return biz.UploadActor{}, err
		}
		return biz.UploadActor{Admin: true}, a.requireAdmin(ctx)
	}
	scheme, secret, ok := strings.Cut(authorization, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(secret) != 40 || strings.ContainsAny(secret, " \t") {
		return biz.UploadActor{}, distributionv1.CommonError_COMMON_ERROR_UNAUTHORIZED
	}
	row, err := a.uc.Authenticate(ctx.Context(), secret)
	if errors.Is(err, biz.ErrUnauthorized) {
		return biz.UploadActor{}, distributionv1.CommonError_COMMON_ERROR_UNAUTHORIZED
	}
	if err != nil {
		return biz.UploadActor{}, err
	}
	route := ctx.FullPath()
	if ctx.Method() != http.MethodPost || (route != "/v1/builds/uploads" && route != "/v1/builds/uploads/:upload_id/finalize" && route != "/v1/builds/uploads/:upload_id/cancel") {
		return biz.UploadActor{}, distributionv1.CommonError_COMMON_ERROR_FORBIDDEN
	}
	return biz.UploadActor{TokenID: row.Id, ProjectID: row.ProjectId}, nil
}
