package mount

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tbxark/apds/internal/backup"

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

// uploadIdleTimeout is how long an upload may go without sending a byte. Uploads
// are exempt from the whole-request read timeout, so slow links can finish.
const uploadIdleTimeout = time.Minute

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
	// stopBackup ends the backup schedule; nil when backups are off.
	stopBackup func()
	admin      adminAuth
	grants     access.Signer
	limit      httpx.Middleware // one per-IP budget shared by every credential-taking route
}

func NewLifecycle(service *distsvc.Service, uc *biz.Usecase, files *fileserver.FileServer, db *database.Handle, pages *installpage.Renderer, conf config.Distribution, http api.Config) (api.Lifecycle, error) {
	initCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if conf.Admin.PasswordHash == "" && !conf.Admin.GitHub.Enabled() {
		hash, password, err := uc.LoadOrCreateFirstRunAdmin(initCtx)
		if err != nil {
			return api.Lifecycle{}, fmt.Errorf("create the first-run administrator password: %w", err)
		}
		conf.Admin.PasswordHash = hash
		announceFirstRunAdmin(conf.Admin.Username, password)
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
	admin, err := newAdminAuth(conf.Admin, conf.PublicBaseURL)
	if err != nil {
		return api.Lifecycle{}, err
	}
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
		limit:   credentialRateLimit(),
	}
	return api.Lifecycle{Start: app.start, Stop: app.stop}, nil
}

// maxRequestBody bounds every request body except uploads, which are bounded by
// the engine-wide limit (upload.max_bytes). Real requests are small JSON or forms.
const maxRequestBody = 1 << 20

func (a *App) start(engine httpx.Engine) {
	engine.Use(httpsrv.LimitBodyExcept(maxRequestBody, "/uploads/"), a.authenticate)
	root := engine.Group("/")
	web.Mount(root)
	distributionv1.RegisterBuildServiceHTTPServer(root, a.service)
	distributionv1.RegisterTokenServiceHTTPServer(root, a.service)
	distributionv1.RegisterProjectServiceHTTPServer(root, a.service)
	distributionv1.RegisterSystemServiceHTTPServer(root, a.service)
	a.mountAdmin(root)
	a.mountUploader(engine.Group("/uploads"))
	a.mountDownloads(engine, root)
	a.mountUpdates(root)
	a.mountUDID(root)
	root.GET("/healthz", a.healthz)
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
	if a.conf.Backup.Enabled() {
		a.stopBackup = a.startBackups()
	}
	a.warnDeployment()
}

// startBackups runs the configured backup schedule and returns its stop func.
func (a *App) startBackups() func() {
	schedule := backup.Schedule{
		Dir:          a.conf.Backup.Dir,
		Interval:     time.Duration(a.conf.Backup.IntervalHours) * time.Hour,
		Keep:         a.conf.Backup.Keep,
		DatabasePath: a.conf.Database.Path,
		StorageRoot:  a.conf.Storage.RootDir,
		Version:      config.BuildVersion,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		schedule.Loop(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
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
	route.Use(httpsrv.IdleReadDeadline(uploadIdleTimeout), func(next httpx.Handler) httpx.Handler {
		return func(ctx httpx.Context) error {
			err := next(ctx)
			if errors.Is(err, biz.ErrForbidden) {
				return distributionv1.CommonError_COMMON_ERROR_FORBIDDEN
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
	if a.stopBackup != nil {
		a.stopBackup()
	}
	return errors.Join(a.files.Close(), a.db.Close())
}

func (a *App) sweep(ctx context.Context) {
	a.cleanup(ctx)
	ticker := time.NewTicker(time.Duration(a.conf.Sweep.IntervalSeconds) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.cleanup(ctx)
		}
	}
}

// cleanup removes expired pending uploads and sessions, then reports, without
// removing, files the database does not account for.
func (a *App) cleanup(ctx context.Context) {
	a.uc.Sweep(ctx)
	a.uc.ReportStorage(ctx)
}

func (a *App) warnDeployment() {
	if strings.HasPrefix(a.conf.PublicBaseURL, "http://") || strings.HasPrefix(a.conf.DownloadBaseURL(), "http://") {
		log.Warn("public URLs use http; iOS installation requires https")
	}
	if len(a.proxies) == 0 {
		log.Warn("api.http.trusted_proxies is empty; client IPs collapse to the proxy when one is used")
	}
}

// healthz answers 200 when the server can read its database and storage, and
// 503 otherwise. The cause goes to the log, not to the unauthenticated caller.
func (a *App) healthz(ctx httpx.Context) error {
	noStore(ctx)
	if err := a.uc.CheckHealth(ctx.Context()); err != nil {
		log.Warn("health check failed", log.Err(err))
		return ctx.Text(http.StatusServiceUnavailable, "unavailable")
	}
	return ctx.Text(http.StatusOK, "OK")
}

// announceFirstRunAdmin says how to sign in to a server with no sign-in method
// configured. The password goes to stderr only, once, so it is not kept in the
// log file.
func announceFirstRunAdmin(username, password string) {
	log.Warn("no sign-in method is configured; using the administrator password the server generated on first start. Set distribution.admin.password_hash or distribution.admin.github to replace it.")
	if password != "" {
		_, _ = fmt.Fprintf(os.Stderr, "\n  APDS first start: sign in as %q with password %s\n  It is shown only now. Set distribution.admin.password_hash to choose your own.\n\n", username, password)
	}
}
