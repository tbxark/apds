package mount

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/server/httpz"
	"github.com/go-sphere/sphere/storage/fileserver"
	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/access"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
	"github.com/tbxark/apds/internal/pkg/installpage"
	"github.com/tbxark/apds/internal/server/api"
	distsvc "github.com/tbxark/apds/internal/service/distribution"
	"github.com/tbxark/apds/web"
)

// App mounts distribution routes on the API engine.
type App struct {
	service   *distsvc.Service
	uc        *biz.Usecase
	files     *fileserver.FileServer
	db        *database.Handle
	pages     *installpage.Renderer
	conf      config.Distribution
	http      httpsrv.Options
	proxies   []string
	stopSweep func()
	admin     adminAuth
	grants    access.Signer
}

func NewLifecycle(service *distsvc.Service, uc *biz.Usecase, files *fileserver.FileServer, db *database.Handle, pages *installpage.Renderer, conf config.Distribution, http api.Config) (api.Lifecycle, error) {
	passwordLogin := conf.Admin.PasswordHash != ""
	if passwordLogin {
		if strings.TrimSpace(conf.Admin.Username) == "" {
			return api.Lifecycle{}, fmt.Errorf("distribution.admin.username must not be empty")
		}
		if err := access.ValidAdminHash(conf.Admin.PasswordHash); err != nil {
			return api.Lifecycle{}, fmt.Errorf("distribution.admin.password_hash: %w", err)
		}
	}
	if !passwordLogin && !conf.Admin.GitHub.Enabled() {
		return api.Lifecycle{}, fmt.Errorf("configure a sign-in method: distribution.admin.password_hash (create it with `apds hash-password`) or distribution.admin.github")
	}
	if conf.Admin.GitHub.Enabled() && (conf.Admin.GitHub.ClientSecret == "" || len(conf.Admin.GitHub.AllowedUsers) == 0) {
		return api.Lifecycle{}, fmt.Errorf("distribution.admin.github needs client_secret and a non-empty allowed_users list")
	}
	initCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := uc.EnsureProjectSlugs(initCtx); err != nil {
		return api.Lifecycle{}, fmt.Errorf("backfill project slugs: %w", err)
	}
	var signer access.Signer
	if strings.TrimSpace(conf.SigningSecret) != "" {
		signer = access.NewSignerFromSecret([]byte(conf.SigningSecret))
	} else {
		key, err := uc.LoadOrCreateSigningKey(initCtx)
		if err != nil {
			return api.Lifecycle{}, fmt.Errorf("load signing key: %w", err)
		}
		signer = access.NewSignerFromKey(key)
	}
	admin := newAdminAuth(conf.Admin, conf.PublicBaseURL)
	conf.Admin.PasswordHash = ""
	conf.Admin.GitHub.ClientSecret = ""
	conf.SigningSecret = ""
	app := &App{
		service: service,
		uc:      uc,
		files:   files,
		db:      db,
		pages:   pages,
		conf:    conf,
		http:    http.HTTP.Options,
		proxies: http.HTTP.TrustedProxies,
		admin:   admin,
		grants:  signer,
	}
	return api.Lifecycle{Start: app.start, Stop: app.stop}, nil
}

func (a *App) start(engine httpx.Engine) {
	engine.Use(a.authenticate)
	root := engine.Group("/")
	web.Mount(root)
	distributionv1.RegisterBuildServiceHTTPServer(root, a.service)
	distributionv1.RegisterBundleServiceHTTPServer(root, a.service)
	distributionv1.RegisterTokenServiceHTTPServer(root, a.service)
	distributionv1.RegisterProjectServiceHTTPServer(root, a.service)
	distributionv1.RegisterSystemServiceHTTPServer(root, a.service)
	a.mountAdmin(root)
	a.mountUploader(engine.Group("/uploads"))
	a.mountDownloads(engine, root)
	a.mountUDID(root)
	root.GET("/healthz", func(ctx httpx.Context) error {
		return ctx.Text(http.StatusOK, "OK")
	})
	if a.conf.Sweep.Enabled {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			a.sweep(ctx)
		}()
		a.stopSweep = func() {
			cancel()
			<-done
		}
	}
	a.warnDeployment()
}

type PackageUploadResponse = httpz.DataResponse[fileserver.UploadResult]

// @ID uploadPackage
// @Summary Upload raw package bytes using the one-time grant
// @Tags distribution.v1
// @Accept application/octet-stream
// @Produce json
// @Param key path string true "One-time upload key"
// @Param payload body string true "Raw IPA or APK bytes" Format(binary)
// @Success 200 {object} PackageUploadResponse
// @Failure default {object} httpz.ErrorResponse
// @Router /uploads/{key} [put]
func (a *App) mountUploader(route httpx.Router) {
	route.Use(func(next httpx.Handler) httpx.Handler {
		return func(ctx httpx.Context) error {
			err := next(ctx)
			if errors.Is(err, biz.ErrForbidden) {
				return distributionv1.TokenError_TOKEN_ERROR_FORBIDDEN
			}
			if errors.Is(err, biz.ErrUploadExpired) {
				return distributionv1.BuildError_BUILD_ERROR_UPLOAD_EXPIRED
			}
			return err
		}
	})
	a.files.RegisterFileUploader(route)
}

func (a *App) stop() error {
	if a.stopSweep != nil {
		a.stopSweep()
	}
	return errors.Join(a.files.Close(), a.db.Close())
}

func (a *App) sweep(ctx context.Context) {
	a.uc.Sweep(ctx)
	ticker := time.NewTicker(time.Duration(a.conf.Sweep.IntervalSeconds) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.uc.Sweep(ctx)
		}
	}
}

func (a *App) warnDeployment() {
	if strings.HasPrefix(a.conf.PublicBaseURL, "http://") || strings.HasPrefix(a.conf.FileServer.GetBase, "http://") {
		log.Warn("public URLs use http; iOS installation requires https")
	}
	if a.http.ReadTimeoutSeconds > 0 && a.http.ReadTimeoutSeconds < 300 {
		log.Warn("api.http.read_timeout_seconds is under 300; large uploads may time out")
	}
	if len(a.proxies) == 0 {
		log.Warn("api.http.trusted_proxies is empty; client IPs collapse to the proxy when one is used")
	}
}
