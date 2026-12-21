package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tbxark/apds/internal/pkg/access"
)

func TestNewEmptyConfigProvidesUsableDefaults(t *testing.T) {
	config := NewEmptyConfig()
	if got, want := config.API.HTTP.Address, "0.0.0.0:8899"; got != want {
		t.Errorf("API address = %q, want %q", got, want)
	}
}

func TestNewConfigAppliesHTTPDefaults(t *testing.T) {
	config, err := NewConfig(writeConfig(t, `{"api":{"http":{"max_body_bytes":0,"read_timeout_seconds":0}}}`))
	if err != nil {
		t.Fatalf("NewConfig() error = %v", err)
	}
	if got, want := config.Log.Level, "info"; got != want {
		t.Errorf("Log.Level = %q, want %q", got, want)
	}
	if got := config.API.HTTP.MaxBodyBytes; got != 512<<20 {
		t.Errorf("MaxBodyBytes = %d, want 512 MiB", got)
	}
	if got := config.API.HTTP.ReadTimeoutSeconds; got != 0 {
		t.Errorf("ReadTimeoutSeconds = %d, want 0 (server default)", got)
	}
}

func TestNewConfigMergesPartialDistributionConfig(t *testing.T) {
	config, err := NewConfig(writeConfig(t, `{"distribution":{
		"database":{"worker_id":0},
		"sweep":{"enabled":false},
		"public_base_url":"https://distribution.example.com",
		"upload":{"max_bytes":1024}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !config.Distribution.Database.AutoMigrate || config.Distribution.Database.WorkerID != 0 ||
		config.Distribution.Sweep.Enabled || config.API.HTTP.MaxBodyBytes != 1024 {
		t.Fatalf("unexpected distribution settings: %+v", config.Distribution)
	}
}

func TestDistributionDerivesFileServerBases(t *testing.T) {
	d := Distribution{PublicBaseURL: "https://apps.example.com/"}
	if got := d.UploadBaseURL(); got != "https://apps.example.com/uploads" {
		t.Errorf("UploadBaseURL() = %q", got)
	}
	if got := d.DownloadBaseURL(); got != "https://apps.example.com/files" {
		t.Errorf("DownloadBaseURL() = %q", got)
	}
}

func TestNewConfigRejectsRemovedFileServerBases(t *testing.T) {
	_, err := NewConfig(writeConfig(t, `{"distribution":{"fileserver":{"put_base":"https://apps.example.com/uploads"}}}`))
	if err == nil || !strings.Contains(err.Error(), "put_base") {
		t.Fatalf("NewConfig() error = %v, want an unknown field error", err)
	}
}

func TestBaseURLForAcceptsOnlyConfiguredHosts(t *testing.T) {
	config, err := NewConfig(writeConfig(t, `{"distribution":{
		"public_base_url":"https://apps.internal.example/",
		"download_base_urls":["https://apps.example.com/"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	d := config.Distribution
	for host, want := range map[string]string{
		"apps.internal.example": "https://apps.internal.example",
		"apps.example.com":      "https://apps.example.com",
		"APPS.example.com":      "https://apps.example.com",
		"evil.example.org":      "https://apps.internal.example",
		"":                      "https://apps.internal.example",
	} {
		if got := d.BaseURLFor(host); got != want {
			t.Errorf("BaseURLFor(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestNewConfigRejectsInvalidDownloadBaseURL(t *testing.T) {
	_, err := NewConfig(writeConfig(t, `{"distribution":{"download_base_urls":["apps.example.com"]}}`))
	if err == nil || !strings.Contains(err.Error(), "download_base_urls[0]") {
		t.Fatalf("NewConfig() error = %v, want download_base_urls validation", err)
	}
}

func TestNewConfigRejectsInvalidWorkerID(t *testing.T) {
	_, err := NewConfig(writeConfig(t, `{"distribution":{"database":{"worker_id":64}}}`))
	if err == nil || !strings.Contains(err.Error(), "database.worker_id") {
		t.Fatalf("NewConfig() error = %v, want worker ID validation", err)
	}
}

func TestNewConfigValidatesGitHubSignIn(t *testing.T) {
	cases := map[string]string{
		"client_secret": `{"distribution":{"admin":{"github":{"client_id":"id","allowed_users":["octo"]}}}}`,
		"allowed_users": `{"distribution":{"admin":{"github":{"client_id":"id","client_secret":"s"}}}}`,
		"not a GitHub":  `{"distribution":{"admin":{"github":{"client_id":"id","client_secret":"s","allowed_users":["bad user"]}}}}`,
	}
	for want, content := range cases {
		if _, err := NewConfig(writeConfig(t, content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("NewConfig(%s) error = %v, want %q", content, err, want)
		}
	}

	config, err := NewConfig(writeConfig(t, `{"distribution":{"admin":{"github":{"client_id":"id","client_secret":"s","allowed_users":[" @Octo "]}}}}`))
	if err != nil {
		t.Fatalf("NewConfig() error = %v", err)
	}
	github := config.Distribution.Admin.GitHub
	if github.ClientSecret != "s" || len(github.AllowedUsers) != 1 || github.AllowedUsers[0] != "Octo" {
		t.Errorf("github = %+v, want secret and normalized user", github)
	}
}

func TestNewConfigValidatesAdminPasswordHash(t *testing.T) {
	cases := map[string]string{
		"unknown field":     `{"distribution":{"admin":{"password":"plaintext-pw"}}}`,
		"not a bcrypt hash": `{"distribution":{"admin":{"password_hash":"plaintext-pw"}}}`,
	}
	for want, content := range cases {
		if _, err := NewConfig(writeConfig(t, content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("NewConfig(%s) error = %v, want %q", content, err, want)
		}
	}
	hash, err := access.HashAdminPassword("long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewConfig(writeConfig(t, `{"distribution":{"admin":{"password_hash":"`+hash+`"}}}`)); err != nil {
		t.Fatalf("NewConfig() with a bcrypt hash: %v", err)
	}
}

// TestExampleConfigLoads keeps config.example.json in step with the config
// structs. It only needs a sign-in method filled in.
func TestExampleConfigLoads(t *testing.T) {
	raw, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewConfig(writeConfig(t, string(raw))); err != nil {
		t.Fatalf("NewConfig(example) error = %v", err)
	}
	var doc map[string]map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	hash, err := access.HashAdminPassword("long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	doc["distribution"]["admin"].(map[string]any)["password_hash"] = hash
	filled, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewConfig(writeConfig(t, string(filled))); err != nil {
		t.Fatalf("NewConfig(example with a password hash) error = %v", err)
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestNewConfigLoadsHTTPServerOptions(t *testing.T) {
	config, err := NewConfig(writeConfig(t, `{"api":{"http":{
		"trusted_proxies":["10.0.0.0/8"],"max_body_bytes":536870912,"read_timeout_seconds":300,"idle_timeout_seconds":-1}}}`))
	if err != nil {
		t.Fatalf("NewConfig() error = %v", err)
	}
	got := config.API.HTTP.Options
	if len(got.TrustedProxies) != 1 || got.TrustedProxies[0] != "10.0.0.0/8" ||
		got.MaxBodyBytes != 536870912 || got.ReadTimeoutSeconds != 300 || got.IdleTimeoutSeconds != -1 {
		t.Errorf("API.HTTP options = %+v", got)
	}
}

func TestNewConfigRejectsUnknownKeys(t *testing.T) {
	_, err := NewConfig(writeConfig(t, `{"api":{"http":{"trusted_proxy":["10.0.0.0/8"]}}}`))
	if err == nil || !strings.Contains(err.Error(), "trusted_proxy") {
		t.Fatalf("NewConfig() error = %v, want an unknown field error", err)
	}
}

func TestNewConfigRejectsInvalidTrustedProxy(t *testing.T) {
	_, err := NewConfig(writeConfig(t, `{"api":{"http":{"trusted_proxies":["proxy.internal"]}}}`))
	if err == nil || !strings.Contains(err.Error(), "api http: trusted_proxies") {
		t.Fatalf("NewConfig() error = %v, want a api http trusted_proxies error", err)
	}
}

func TestNewConfigReadsUploadGrantTTL(t *testing.T) {
	for _, tc := range []struct {
		name, distribution string
		want               time.Duration
		wantErr            string
	}{
		{"default", `{}`, 300 * time.Second, ""},
		{"upload.grant_ttl_seconds", `{"upload":{"grant_ttl_seconds":120}}`, 120 * time.Second, ""},
		{"old fileserver.key_ttl_seconds", `{"fileserver":{"key_ttl_seconds":90}}`, 90 * time.Second, ""},
		{"both names", `{"fileserver":{"key_ttl_seconds":90},"upload":{"grant_ttl_seconds":120}}`, 0, "set only upload.grant_ttl_seconds"},
		{"negative", `{"upload":{"grant_ttl_seconds":-1}}`, 0, "upload.grant_ttl_seconds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, err := NewConfig(writeConfig(t, `{"distribution":`+tc.distribution+`}`))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("NewConfig() error = %v, want one mentioning %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := config.Distribution.Upload.GrantTTL(); got != tc.want {
				t.Fatalf("GrantTTL() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNewConfigRejectsAShortSigningSecret(t *testing.T) {
	if _, err := NewConfig(writeConfig(t, `{"distribution":{"signing_secret":"changeme"}}`)); err == nil || !strings.Contains(err.Error(), "signing_secret") {
		t.Fatalf("NewConfig() with a short signing secret = %v, want an error", err)
	}
	if _, err := NewConfig(writeConfig(t, `{"distribution":{"signing_secret":"`+strings.Repeat("a", 32)+`"}}`)); err != nil {
		t.Fatalf("NewConfig() with a 32-character signing secret = %v", err)
	}
}

func TestNewConfigRejectsABaseURLWithAPath(t *testing.T) {
	for _, distribution := range []string{
		`{"public_base_url":"https://apps.example.com/apds"}`,
		`{"public_base_url":"https://apps.example.com","download_base_urls":["https://dl.example.com/x/"]}`,
	} {
		if _, err := NewConfig(writeConfig(t, `{"distribution":`+distribution+`}`)); err == nil || !strings.Contains(err.Error(), "without a path") {
			t.Errorf("NewConfig(%s) = %v, want a path error", distribution, err)
		}
	}
	if _, err := NewConfig(writeConfig(t, `{"distribution":{"public_base_url":"https://apps.example.com/"}}`)); err != nil {
		t.Errorf("NewConfig() with a trailing slash = %v", err)
	}
}

func TestNewConfigChecksTheBackupSchedule(t *testing.T) {
	conf, err := NewConfig(writeConfig(t, `{"distribution":{"backup":{"dir":"/srv/apds-backups"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if b := conf.Distribution.Backup; !b.Enabled() || b.IntervalHours != 24 || b.Keep != 7 {
		t.Fatalf("backup = %+v, want daily backups keeping 7", b)
	}
	if conf, err := NewConfig(writeConfig(t, `{}`)); err != nil || conf.Distribution.Backup.Enabled() {
		t.Fatalf("backups must be off by default: %+v, %v", conf.Distribution.Backup, err)
	}
	for _, backup := range []string{
		`{"dir":"/srv/b","interval_hours":0}`,
		`{"dir":"/srv/b","keep":0}`,
		`{"dir":"./var/uploads/backups"}`, // inside the default storage root
		`{"dir":"./var"}`,                 // contains the storage root and database
	} {
		if _, err := NewConfig(writeConfig(t, `{"distribution":{"backup":`+backup+`}}`)); err == nil || !strings.Contains(err.Error(), "backup") {
			t.Errorf("NewConfig(backup %s) = %v, want a backup error", backup, err)
		}
	}
}

func TestServerStartsWithDefaultsWithoutAConfigFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "config.json")
	if _, err := NewConfig(missing); err == nil {
		t.Fatal("NewConfig must still require the file")
	}
	t.Setenv("APDS_PUBLIC_BASE_URL", "https://apps.example.com")
	conf, err := LoadServerConfig(missing)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Distribution.PublicBaseURL != "https://apps.example.com" || conf.API.HTTP.Address != "0.0.0.0:8899" || conf.Distribution.Database.Path != "./var/apds.db" {
		t.Fatalf("defaults = %+v / %+v", conf.Distribution, conf.API.HTTP)
	}
	t.Setenv("APDS_PUBLIC_BASE_URL", "https://apps.example.com/path")
	if _, err := LoadServerConfig(missing); err == nil {
		t.Fatal("the environment override must be validated like the file")
	}
}
