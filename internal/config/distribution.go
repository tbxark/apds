package config

import (
	"cmp"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tbxark/apds/internal/pkg/access"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
)

const (
	defaultMaxUploadBytes int64 = 512 << 20
	minSigningSecretBytes       = 32
)

// Distribution is the app-distribution service configuration.
type Distribution struct {
	Database DatabaseConfig `json:"database" yaml:"database"`
	Storage  StorageConfig  `json:"storage" yaml:"storage"`
	// FileServer is the old home of upload.grant_ttl_seconds, still read so
	// configs written for earlier versions keep starting.
	FileServer    LegacyFileServerConfig `json:"fileserver" yaml:"fileserver"`
	Upload        UploadConfig           `json:"upload" yaml:"upload"`
	PublicBaseURL string                 `json:"public_base_url" yaml:"public_base_url"`
	// DownloadBaseURLs are extra origins for the install pages, package
	// downloads and update checks. A request whose Host matches one of them
	// gets links on that origin; everything else uses PublicBaseURL.
	DownloadBaseURLs []string          `json:"download_base_urls" yaml:"download_base_urls"`
	SigningSecret    string            `json:"signing_secret" yaml:"signing_secret"`
	Admin            AdminConfig       `json:"admin" yaml:"admin"`
	InstallPage      InstallPageConfig `json:"install_page" yaml:"install_page"`
	Sweep            SweepConfig       `json:"sweep" yaml:"sweep"`
	Webhook          WebhookConfig     `json:"webhook" yaml:"webhook"`
	Backup           BackupConfig      `json:"backup" yaml:"backup"`
}

// BackupConfig schedules backups from the running server. It is off while Dir
// is empty.
type BackupConfig struct {
	// Dir holds one subdirectory per backup. Put it on another disk, or copy
	// it off the host: a backup on the data disk does not survive the disk.
	Dir           string `json:"dir" yaml:"dir"`
	IntervalHours int    `json:"interval_hours" yaml:"interval_hours"`
	Keep          int    `json:"keep" yaml:"keep"`
}

func (b BackupConfig) Enabled() bool { return b.Dir != "" }

// WebhookConfig controls where project webhooks may be sent.
type WebhookConfig struct {
	// AllowPrivate lets webhooks reach loopback, private, and link-local
	// addresses. It is off by default so a console administrator cannot use
	// the server to reach services only it can see.
	AllowPrivate bool `json:"allow_private" yaml:"allow_private"`
}

// BaseURLFor returns the configured origin whose host is host: public_base_url
// or one of download_base_urls. Any other host, including an empty one, gets
// public_base_url, so a forged Host header cannot put another domain into a link.
func (d Distribution) BaseURLFor(host string) string {
	primary := strings.TrimRight(d.PublicBaseURL, "/")
	if host == "" {
		return primary
	}
	for _, raw := range append([]string{d.PublicBaseURL}, d.DownloadBaseURLs...) {
		if u, err := url.Parse(raw); err == nil && strings.EqualFold(u.Host, host) {
			return strings.TrimRight(raw, "/")
		}
	}
	return primary
}

// UDIDURL is the UDID tool under public_base_url.
func (d Distribution) UDIDURL() string { return d.UDIDURLAt(d.PublicBaseURL) }

// UDIDURLAt is the UDID tool under base. It is empty when the device cannot
// send its identifier over HTTPS.
func (d Distribution) UDIDURLAt(base string) string {
	if !strings.HasPrefix(base, "https://") {
		return ""
	}
	return strings.TrimRight(base, "/") + "/udid"
}

// AdminConfig configures console sign-in. Password sign-in is enabled by a
// non-empty password_hash (a bcrypt hash from `apds hash-password`), GitHub
// sign-in by a non-empty github.client_id. At least one must be configured.
type AdminConfig struct {
	Username     string       `json:"username" yaml:"username"`
	PasswordHash string       `json:"password_hash" yaml:"password_hash"`
	GitHub       GitHubConfig `json:"github" yaml:"github"`
}

func (a *AdminConfig) validate() error {
	if a.PasswordHash != "" {
		if strings.TrimSpace(a.Username) == "" {
			return fmt.Errorf("username must not be empty")
		}
		if err := access.ValidAdminHash(a.PasswordHash); err != nil {
			return fmt.Errorf("password_hash: %w", err)
		}
	}
	if err := a.GitHub.validate(); err != nil {
		return fmt.Errorf("github: %w", err)
	}
	return nil
}

// GitHubConfig is a GitHub OAuth app. Only the listed GitHub users may sign in.
type GitHubConfig struct {
	ClientID     string   `json:"client_id" yaml:"client_id"`
	ClientSecret string   `json:"client_secret" yaml:"client_secret"`
	AllowedUsers []string `json:"allowed_users" yaml:"allowed_users"`
}

func (g GitHubConfig) Enabled() bool { return g.ClientID != "" }

var githubLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

func (g *GitHubConfig) validate() error {
	g.ClientID = strings.TrimSpace(g.ClientID)
	if !g.Enabled() {
		return nil
	}
	if strings.TrimSpace(g.ClientSecret) == "" {
		return fmt.Errorf("client_secret is required with client_id")
	}
	if len(g.AllowedUsers) == 0 {
		return fmt.Errorf("allowed_users must list at least one GitHub username")
	}
	for i, user := range g.AllowedUsers {
		user = strings.TrimPrefix(strings.TrimSpace(user), "@")
		if !githubLogin.MatchString(user) {
			return fmt.Errorf("allowed_users[%d]: %q is not a GitHub username", i, g.AllowedUsers[i])
		}
		g.AllowedUsers[i] = user
	}
	return nil
}

type DatabaseConfig struct {
	Path        string `json:"path" yaml:"path"`
	AutoMigrate bool   `json:"auto_migrate" yaml:"auto_migrate"`
	WorkerID    int    `json:"worker_id" yaml:"worker_id"`
}

type StorageConfig struct {
	RootDir string `json:"root_dir" yaml:"root_dir"`
}

// LegacyFileServerConfig holds fileserver.key_ttl_seconds, the old name of
// upload.grant_ttl_seconds.
type LegacyFileServerConfig struct {
	KeyTTLSeconds int `json:"key_ttl_seconds" yaml:"key_ttl_seconds"`
}

// UploadBaseURL is where the console and the CLI upload packages.
func (d Distribution) UploadBaseURL() string {
	return strings.TrimRight(d.PublicBaseURL, "/") + "/uploads"
}

// DownloadBaseURL is where installing devices download packages.
func (d Distribution) DownloadBaseURL() string {
	return strings.TrimRight(d.PublicBaseURL, "/") + "/files"
}

type UploadConfig struct {
	MaxBytes int64 `json:"max_bytes" yaml:"max_bytes"`
	// MaxPendingPerToken and MaxPendingTotal bound the uploads that were
	// authorized but not yet finalized. Each can hold up to MaxBytes on disk
	// until the sweep removes it, so they cap the space a leaked upload token,
	// or all of them together, can fill. Zero selects the default.
	MaxPendingPerToken int `json:"max_pending_per_token" yaml:"max_pending_per_token"`
	MaxPendingTotal    int `json:"max_pending_total" yaml:"max_pending_total"`
	// GrantTTLSeconds is how long an upload URL stays valid after it is
	// issued. Zero selects the default.
	GrantTTLSeconds int `json:"grant_ttl_seconds" yaml:"grant_ttl_seconds"`
}

const (
	defaultMaxPendingPerToken = 16
	defaultMaxPendingTotal    = 64
	defaultGrantTTLSeconds    = 300
)

// GrantTTL returns the effective lifetime of an upload URL.
func (u UploadConfig) GrantTTL() time.Duration {
	return time.Duration(cmp.Or(u.GrantTTLSeconds, defaultGrantTTLSeconds)) * time.Second
}

// PendingPerToken returns the effective per-token limit on unfinalized uploads.
func (u UploadConfig) PendingPerToken() int {
	if u.MaxPendingPerToken > 0 {
		return u.MaxPendingPerToken
	}
	return defaultMaxPendingPerToken
}

// PendingTotal returns the effective limit on unfinalized uploads overall.
func (u UploadConfig) PendingTotal() int {
	if u.MaxPendingTotal > 0 {
		return u.MaxPendingTotal
	}
	return defaultMaxPendingTotal
}

type InstallPageConfig struct {
	Title   string `json:"title" yaml:"title"`
	LogoURL string `json:"logo_url" yaml:"logo_url"`
}

type SweepConfig struct {
	Enabled           bool `json:"enabled" yaml:"enabled"`
	IntervalSeconds   int  `json:"interval_seconds" yaml:"interval_seconds"`
	PendingTTLSeconds int  `json:"pending_ttl_seconds" yaml:"pending_ttl_seconds"`
}

func defaultDistribution() Distribution {
	return Distribution{
		Database: DatabaseConfig{
			Path:        "./var/apds.db",
			AutoMigrate: true,
			WorkerID:    1,
		},
		Storage:       StorageConfig{RootDir: "./var/uploads"},
		Admin:         AdminConfig{Username: "admin"},
		Upload:        UploadConfig{MaxBytes: defaultMaxUploadBytes, MaxPendingPerToken: defaultMaxPendingPerToken, MaxPendingTotal: defaultMaxPendingTotal},
		PublicBaseURL: "http://localhost:8899",
		InstallPage:   InstallPageConfig{Title: "App Distribution"},
		Sweep: SweepConfig{
			Enabled:           true,
			IntervalSeconds:   3600,
			PendingTTLSeconds: 86400,
		},
		Backup: BackupConfig{IntervalHours: 24, Keep: 7},
	}
}

func (d *Distribution) validateBackup() error {
	if !d.Backup.Enabled() {
		return nil
	}
	if h := d.Backup.IntervalHours; h < 1 || h > 24*30 {
		return fmt.Errorf("interval_hours: %d is outside 1..720", h)
	}
	if k := d.Backup.Keep; k < 1 || k > 1000 {
		return fmt.Errorf("keep: %d is outside 1..1000", k)
	}
	dir, err := filepath.Abs(d.Backup.Dir)
	if err != nil {
		return fmt.Errorf("dir: %w", err)
	}
	root, err := filepath.Abs(d.Storage.RootDir)
	if err != nil {
		return fmt.Errorf("storage.root_dir: %w", err)
	}
	db, err := filepath.Abs(d.Database.Path)
	if err != nil {
		return fmt.Errorf("database.path: %w", err)
	}
	if pathWithin(root, dir) || pathWithin(dir, root) || pathWithin(dir, db) {
		return fmt.Errorf("dir: %s must not contain, or lie inside, storage.root_dir or the database", dir)
	}
	return nil
}

// pathWithin reports whether path is dir or lies below it.
func pathWithin(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (d *Distribution) validate(http httpsrv.Options) error {
	if d.Database.Path == "" || d.Storage.RootDir == "" {
		return fmt.Errorf("database.path and storage.root_dir must be non-empty")
	}
	if d.Database.WorkerID < 0 || d.Database.WorkerID > 63 {
		return fmt.Errorf("database.worker_id: %d is outside 0..63", d.Database.WorkerID)
	}
	if err := validateBaseURL(d.PublicBaseURL, ""); err != nil {
		return fmt.Errorf("public_base_url: %w", err)
	}
	for i, raw := range d.DownloadBaseURLs {
		if err := validateBaseURL(raw, ""); err != nil {
			return fmt.Errorf("download_base_urls[%d]: %w", i, err)
		}
		d.DownloadBaseURLs[i] = strings.TrimRight(raw, "/")
	}
	if d.Upload.MaxBytes <= 0 {
		return fmt.Errorf("upload.max_bytes: must be > 0")
	}
	if d.Upload.MaxPendingPerToken < 0 || d.Upload.MaxPendingTotal < 0 {
		return fmt.Errorf("upload.max_pending_per_token and upload.max_pending_total must not be negative")
	}
	if body := http.MaxBodyBytes; body >= 0 && body < d.Upload.MaxBytes {
		return fmt.Errorf("upload.max_bytes: %d exceeds effective api.http.max_body_bytes %d", d.Upload.MaxBytes, body)
	}
	const maxDurationSeconds = int64(1<<63-1) / int64(time.Second)
	// 0 selects the server default and a negative value disables the limit.
	// Uploads are not bound by it; they only need to keep sending.
	if read := int64(http.ReadTimeoutSeconds); read > 0 && (read < 5 || read > maxDurationSeconds) {
		return fmt.Errorf("api.http.read_timeout_seconds: %d is outside 5..%d", read, maxDurationSeconds)
	}
	if legacy := d.FileServer.KeyTTLSeconds; legacy != 0 {
		if d.Upload.GrantTTLSeconds != 0 {
			return fmt.Errorf("fileserver.key_ttl_seconds is the old name of upload.grant_ttl_seconds: set only upload.grant_ttl_seconds")
		}
		d.Upload.GrantTTLSeconds = legacy
	}
	if ttl := int64(d.Upload.GrantTTLSeconds); ttl < 0 || ttl > maxDurationSeconds-60 {
		return fmt.Errorf("upload.grant_ttl_seconds: must be between 1 and %d, or 0 for the default", maxDurationSeconds-60)
	}
	// The TTL also bounds the manual sweep, so it is checked even when the
	// periodic sweep is off.
	// A pending upload must outlive its grant, or a still-valid grant could be swept.
	minPending := int64(d.Upload.GrantTTL()/time.Second) + 60
	if ttl := int64(d.Sweep.PendingTTLSeconds); ttl < minPending || ttl > maxDurationSeconds {
		return fmt.Errorf("sweep.pending_ttl_seconds: must be between upload.grant_ttl_seconds + 60 (%d) and %d", minPending, maxDurationSeconds)
	}
	if d.Sweep.Enabled {
		if interval := int64(d.Sweep.IntervalSeconds); interval <= 0 || interval > maxDurationSeconds {
			return fmt.Errorf("sweep.interval_seconds: must be between 1 and %d", maxDurationSeconds)
		}
	}
	// The secret keys the HMAC on unlock cookies and download links; a short
	// one can be guessed offline from any link it signed.
	if s := strings.TrimSpace(d.SigningSecret); s != "" && len(s) < minSigningSecretBytes {
		return fmt.Errorf("signing_secret: must be at least %d characters (for example from openssl rand -hex 32), or empty to use the random key kept in the database", minSigningSecretBytes)
	}
	if err := d.Admin.validate(); err != nil {
		return fmt.Errorf("admin: %w", err)
	}
	if err := d.validateBackup(); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	d.InstallPage.Title = strings.TrimSpace(d.InstallPage.Title)
	if n := utf8.RuneCountInString(d.InstallPage.Title); n < 1 || n > 200 {
		return fmt.Errorf("install_page.title: must be 1..200 characters")
	}
	if logo := d.InstallPage.LogoURL; logo != "" {
		if _, err := parseHTTPURL(logo); err != nil {
			return fmt.Errorf("install_page.logo_url: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(d.Database.Path), 0o750); err != nil {
		return fmt.Errorf("database.path: %w", err)
	}
	if err := os.MkdirAll(d.Storage.RootDir, 0o750); err != nil {
		return fmt.Errorf("storage.root_dir: %w", err)
	}
	return nil
}

func parseHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, fmt.Errorf("must be an absolute http(s) URL without user information")
	}
	return u, nil
}

func validateBaseURL(raw, route string) error {
	u, err := parseHTTPURL(raw)
	if err != nil {
		return err
	}
	if u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return fmt.Errorf("must not contain a query or fragment")
	}
	// The console, its API and the install routes are served from the root of
	// the origin, so a path prefix would break them.
	if route == "" && strings.Trim(u.EscapedPath(), "/") != "" {
		return fmt.Errorf("must be an origin without a path, such as https://apps.example.com")
	}
	if route != "" && !strings.HasSuffix(strings.TrimRight(u.EscapedPath(), "/"), route) {
		return fmt.Errorf("path must end in %s", route)
	}
	return nil
}
