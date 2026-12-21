package mount

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/httpx/stdx"
	"github.com/go-sphere/sphere/storage/storageerr"
	"github.com/go-sphere/sphere/storage/urlhandler"
	biz "github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/pkg/access"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/project"
	"github.com/tbxark/apds/internal/pkg/installpage"
)

const (
	unlockLifetime = 30 * time.Minute
	// downloadGrantLifetime is how long the manifest and package links on a
	// password-protected install page work. It outlasts a slow download and
	// its resumes, and a password change still revokes them at once.
	downloadGrantLifetime = time.Hour
	downloadGrantParam    = "grant"
	projectHistoryLimit   = 10
)

func (a *App) mountDownloads(engine httpx.Engine, root httpx.Router) {
	files := engine.Group("/files")
	files.Use(a.authorizeFile)
	files.Handle(http.MethodGet, "/*filename", a.serveFile)
	files.Handle(http.MethodHead, "/*filename", a.serveFile)
	root.GET("/get/:upload_id", a.installPage)
	root.POST("/get/:upload_id", a.limit(a.unlockProject))
	root.GET("/get/:upload_id/app.plist", a.installPlist)
	root.GET("/p/:slug", a.projectInstallPage)
	root.POST("/p/:slug", a.limit(a.unlockProjectBySlug))
	root.GET("/icons/:upload_id", a.serveIcon)
}

// serveFile serves a stored package. The file server's own handler answers
// only GET and always sends the whole file; iOS asks HEAD for a download's
// size and uses Range to fetch and resume it, so this one handles both.
func (a *App) serveFile(ctx httpx.Context) error {
	key := strings.TrimLeft(ctx.Param("filename"), "/")
	if key == "" {
		return httpx.NewNotFoundError("filename is required")
	}
	result, err := a.files.DownloadFile(ctx.Context(), key)
	if err != nil {
		switch {
		case errors.Is(err, storageerr.ErrNotFound):
			return httpx.NotFoundError(err)
		case errors.Is(err, storageerr.ErrFileNameInvalid):
			return httpx.BadRequestError(err)
		}
		return httpx.InternalServerError(err)
	}
	defer func() { _ = result.Reader.Close() }()
	contentType := result.MIME
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	// User-uploaded bytes: nosniff and an attachment disposition keep a
	// browser from rendering them on this origin.
	ctx.SetHeader("X-Content-Type-Options", "nosniff")
	ctx.SetHeader("Content-Disposition", attachmentDisposition(key))
	native, isNative := httpx.AsNativeContext[*stdx.Native](ctx)
	seeker, seekable := result.Reader.(io.ReadSeeker)
	if !isNative || !seekable {
		return ctx.DataFromReader(http.StatusOK, contentType, result.Reader, result.Size)
	}
	ctx.SetHeader("Content-Type", contentType)
	http.ServeContent(native.ResponseWriter(), native.Request(), "", time.Time{}, seeker)
	return nil
}

func attachmentDisposition(key string) string {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(key)}); v != "" {
		return v
	}
	return "attachment"
}

func (a *App) installPage(ctx httpx.Context) error {
	row, p, err := a.installable(ctx)
	if err != nil {
		return installError(ctx, err)
	}
	lang := preferLang(ctx)
	grant, locked := a.resolveDownloadGrant(ctx, row, p)
	if locked {
		return a.passwordPage(ctx, p, false, lang)
	}
	base := a.baseURL(ctx)
	shareURL := a.uc.InstallURLAt(base, row)
	manifestURL := shareURL + "/app.plist"
	if grant != "" {
		manifestURL += "?" + url.Values{downloadGrantParam: {grant}}.Encode()
	}
	body, err := a.pages.Render(installpage.RenderOptions{
		Row:         row,
		ProjectName: p.Name,
		ShareURL:    shareURL,
		ManifestURL: manifestURL,
		PackageURL:  a.packageURL(base, row, grant),
		IconURL:     a.iconURL(row, grant),
		ProjectURL:  a.uc.ProjectURLAt(base, p.Slug),
		UDIDURL:     a.conf.UDIDURLAt(base),
		Lang:        lang,
	})
	if err != nil {
		return err
	}
	return html(ctx, http.StatusOK, body)
}

func (a *App) projectInstallPage(ctx httpx.Context) error {
	p, err := a.uc.ProjectBySlug(ctx.Context(), ctx.Param("slug"))
	if err != nil {
		return installError(ctx, err)
	}
	lang := preferLang(ctx)
	now := time.Now()
	var unlockExpires time.Time
	if p.PasswordHash != "" {
		subject := strconv.FormatInt(p.ID, 10)
		cookie, _ := ctx.Cookie(unlockCookieName(subject))
		unlockExpires = a.grants.Expiry(cookie, "unlock", subject, p.AccessVersion, now)
		if unlockExpires.IsZero() {
			return a.passwordPage(ctx, p, false, lang)
		}
	}
	builds, err := a.uc.ListRecentReadyBuildsByProject(ctx.Context(), p.ID, projectHistoryLimit)
	if err != nil {
		return installError(ctx, err)
	}
	if len(builds) == 0 {
		body, renderErr := a.pages.EmptyProject(p.Name, platformLabel(p.Platform), p.BundleID, lang)
		if renderErr != nil {
			return renderErr
		}
		return html(ctx, http.StatusOK, body)
	}
	latest := builds[0]
	grant := ""
	if p.PasswordHash != "" {
		grant = a.grants.Issue("download", latest.UploadID, p.AccessVersion, now.Add(downloadGrantLifetime))
	}
	base := a.baseURL(ctx)
	shareURL := a.uc.ProjectURLAt(base, p.Slug)
	manifestURL := a.uc.InstallURLAt(base, latest) + "/app.plist"
	if grant != "" {
		manifestURL += "?" + url.Values{downloadGrantParam: {grant}}.Encode()
	}
	var history []installpage.HistoryItem
	if len(builds) > 1 {
		history = make([]installpage.HistoryItem, 0, len(builds))
		for idx, item := range builds {
			history = append(history, installpage.HistoryItem{
				Version:      item.BundleVersion,
				BuildNumber:  item.BuildNumber,
				Size:         installpage.HumanSize(item.FileSize),
				When:         installpage.PublishedAt(item).Format(time.RFC3339),
				ReleaseNotes: item.ReleaseNotes,
				URL:          "/get/" + item.UploadID,
				Current:      idx == 0,
			})
		}
	}
	body, err := a.pages.Render(installpage.RenderOptions{
		Row:         latest,
		ProjectName: p.Name,
		ShareURL:    shareURL,
		ManifestURL: manifestURL,
		PackageURL:  a.packageURL(base, latest, grant),
		IconURL:     a.iconURL(latest, grant),
		History:     history,
		UDIDURL:     a.conf.UDIDURLAt(base),
		Lang:        lang,
	})
	if err != nil {
		return err
	}
	return html(ctx, http.StatusOK, body)
}

func (a *App) unlockProject(ctx httpx.Context) error {
	noStore(ctx)
	if err := sameOrigin(ctx); err != nil {
		return err
	}
	row, p, err := a.installable(ctx)
	if err != nil {
		return installError(ctx, err)
	}
	return a.handleUnlockSubmit(ctx, p, "/get/"+row.UploadID)
}

func (a *App) unlockProjectBySlug(ctx httpx.Context) error {
	noStore(ctx)
	if err := sameOrigin(ctx); err != nil {
		return err
	}
	p, err := a.uc.ProjectBySlug(ctx.Context(), ctx.Param("slug"))
	if err != nil {
		return installError(ctx, err)
	}
	return a.handleUnlockSubmit(ctx, p, "/p/"+p.Slug)
}

func (a *App) handleUnlockSubmit(ctx httpx.Context, p *ent.Project, redirectTo string) error {
	lang := preferLang(ctx)
	if p.PasswordHash == "" {
		return ctx.Redirect(http.StatusSeeOther, redirectTo)
	}
	raw, err := io.ReadAll(io.LimitReader(ctx.BodyReader(), maxFormBytes+1))
	if err != nil || len(raw) > maxFormBytes {
		return a.passwordPage(ctx, p, true, lang)
	}
	form, err := url.ParseQuery(string(raw))
	if err != nil || !access.CheckPassword(p.PasswordHash, form.Get("password")) {
		return a.passwordPage(ctx, p, true, lang)
	}
	subject := strconv.FormatInt(p.ID, 10)
	unlock := a.grants.Issue("unlock", subject, p.AccessVersion, time.Now().Add(unlockLifetime))
	ctx.SetCookie(a.cookie(ctx, unlockCookieName(subject), unlock, "/", int(unlockLifetime.Seconds())))
	return ctx.Redirect(http.StatusSeeOther, redirectTo)
}

func (a *App) installPlist(ctx httpx.Context) error {
	noStore(ctx)
	row, p, err := a.installable(ctx)
	if err != nil {
		return installError(ctx, err)
	}
	if row.Platform != build.PlatformIos {
		return installError(ctx, biz.ErrBuildNotFound)
	}
	grant := ctx.Query(downloadGrantParam)
	if !a.canDownload(row, p, grant) {
		return ctx.Text(http.StatusForbidden, "Open the installation page to unlock this download.")
	}
	body, err := a.pages.Plist(row, a.packageURL(a.baseURL(ctx), row, grant))
	if err != nil {
		return err
	}
	ctx.SetHeader("X-Content-Type-Options", "nosniff")
	return ctx.Bytes(http.StatusOK, body, "application/xml")
}

func (a *App) serveIcon(ctx httpx.Context) error {
	row, p, file, err := a.uc.GetIcon(ctx.Context(), ctx.Param("upload_id"))
	if err != nil {
		if errors.Is(err, biz.ErrBuildNotFound) {
			return ctx.NoContent(http.StatusNotFound)
		}
		return err
	}
	defer func() {
		if file.Reader != nil {
			_ = file.Reader.Close()
		}
	}()
	if !a.canViewIcon(ctx, row, p) {
		return ctx.NoContent(http.StatusForbidden)
	}
	data, err := io.ReadAll(io.LimitReader(file.Reader, 2<<20+1))
	if err != nil {
		return err
	}
	ctx.SetHeader("X-Content-Type-Options", "nosniff")
	if p.PasswordHash == "" {
		ctx.SetHeader("Cache-Control", "public, max-age=3600")
	} else {
		noStore(ctx)
	}
	return ctx.Bytes(http.StatusOK, data, "image/png")
}

func (a *App) canViewIcon(ctx httpx.Context, row *ent.Build, p *ent.Project) bool {
	if p.PasswordHash == "" {
		return true
	}
	if a.canDownload(row, p, ctx.Query(downloadGrantParam)) {
		return true
	}
	if a.isAdminSession(ctx) {
		return true
	}
	subject := strconv.FormatInt(p.ID, 10)
	cookie, _ := ctx.Cookie(unlockCookieName(subject))
	return !a.grants.Expiry(cookie, "unlock", subject, p.AccessVersion, time.Now()).IsZero()
}

func (a *App) authorizeFile(next httpx.Handler) httpx.Handler {
	return func(ctx httpx.Context) error {
		noStore(ctx)
		row, p, err := a.uc.GetDownloadable(ctx.Context(), strings.TrimPrefix(ctx.Param("filename"), "/"))
		if err != nil {
			return installError(ctx, err)
		}
		if !a.canDownload(row, p, ctx.Query(downloadGrantParam)) {
			return ctx.Text(http.StatusForbidden, "Open the installation page to unlock this download.")
		}
		if err := next(ctx); err != nil {
			return err
		}
		if ctx.Method() == http.MethodGet && startsWholeDownload(ctx.Header("Range")) {
			a.uc.IncrementDownloadCount(ctx.Context(), row.ID)
		}
		return nil
	}
}

// startsWholeDownload reports whether a GET begins a download of the whole
// package: no Range header, or an open-ended range from the first byte. A
// bounded range such as bytes=0-1 is a probe, and resuming ranges continue a
// download that was already counted.
func startsWholeDownload(rangeHeader string) bool {
	rng := strings.ReplaceAll(strings.TrimSpace(rangeHeader), " ", "")
	return rng == "" || rng == "bytes=0-"
}

func (a *App) resolveDownloadGrant(ctx httpx.Context, row *ent.Build, p *ent.Project) (grant string, locked bool) {
	if p.PasswordHash == "" {
		return "", false
	}
	subject := strconv.FormatInt(p.ID, 10)
	cookie, _ := ctx.Cookie(unlockCookieName(subject))
	now := time.Now()
	expires := a.grants.Expiry(cookie, "unlock", subject, p.AccessVersion, now)
	if expires.IsZero() {
		return "", true
	}
	return a.grants.Issue("download", row.UploadID, p.AccessVersion, now.Add(downloadGrantLifetime)), false
}

func (a *App) canDownload(row *ent.Build, p *ent.Project, grant string) bool {
	if grant == "" {
		return p.PasswordHash == ""
	}
	return !a.grants.Expiry(grant, "download", row.UploadID, p.AccessVersion, time.Now()).IsZero()
}

func (a *App) installable(ctx httpx.Context) (*ent.Build, *ent.Project, error) {
	row, err := a.uc.GetInstallable(ctx.Context(), ctx.Param("upload_id"))
	if err != nil {
		return nil, nil, err
	}
	p, err := a.uc.Project(ctx.Context(), row.ProjectID)
	return row, p, err
}

// baseURL is the origin the request arrived on when it is a configured one,
// and public_base_url otherwise. It reads Host, not X-Forwarded-Host, so a
// reverse proxy must pass the public Host through.
func (a *App) baseURL(ctx httpx.Context) string {
	if native, ok := httpx.AsNativeContext[*stdx.Native](ctx); ok {
		return a.conf.BaseURLFor(native.Request().Host)
	}
	return a.conf.BaseURLFor("")
}

// packageURL is the download URL of the build's package under base.
func (a *App) packageURL(base string, row *ent.Build, grant string) string {
	handler, err := urlhandler.NewHandler(base + "/files")
	if err != nil {
		return ""
	}
	link := handler.GenerateURL(row.StorageKey)
	if grant == "" {
		return link
	}
	return link + "?" + url.Values{downloadGrantParam: {grant}}.Encode()
}

func (a *App) iconURL(row *ent.Build, grant string) string {
	base := a.uc.IconURL(row)
	if base == "" {
		return ""
	}
	if grant == "" {
		return base
	}
	return base + "?" + url.Values{downloadGrantParam: {grant}}.Encode()
}

func (a *App) passwordPage(ctx httpx.Context, p *ent.Project, failed bool, lang string) error {
	body, err := a.pages.Password(p.Name, platformLabel(p.Platform), failed, lang)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if failed {
		status = http.StatusUnauthorized
	}
	return html(ctx, status, body)
}

func platformLabel(p project.Platform) string {
	if p == project.PlatformIos {
		return "iOS"
	}
	return "Android"
}

func preferLang(ctx httpx.Context) string {
	accept := strings.ToLower(ctx.Header("Accept-Language"))
	if accept == "" {
		return "en"
	}
	first, _, _ := strings.Cut(accept, ",")
	if strings.HasPrefix(strings.TrimSpace(first), "zh") {
		return "zh"
	}
	return "en"
}

func unlockCookieName(projectID string) string {
	return "apds_unlock_" + projectID
}

func installError(ctx httpx.Context, err error) error {
	if errors.Is(err, biz.ErrBuildNotFound) || errors.Is(err, biz.ErrProjectNotFound) {
		return html(ctx, http.StatusNotFound, []byte("<!doctype html><title>Not found</title><h1>Not found</h1>"))
	}
	return err
}

func html(ctx httpx.Context, status int, body []byte) error {
	noStore(ctx)
	ctx.SetHeader("X-Content-Type-Options", "nosniff")
	ctx.SetHeader("X-Frame-Options", "DENY")
	return ctx.Bytes(status, body, "text/html; charset=utf-8")
}
