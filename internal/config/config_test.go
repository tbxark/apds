package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if got := config.API.HTTP.ReadTimeoutSeconds; got != 300 {
		t.Errorf("ReadTimeoutSeconds = %d, want 300", got)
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

func TestNewConfigRejectsInvalidWorkerID(t *testing.T) {
	_, err := NewConfig(writeConfig(t, `{"distribution":{"database":{"worker_id":64}}}`))
	if err == nil || !strings.Contains(err.Error(), "database.worker_id") {
		t.Fatalf("NewConfig() error = %v, want worker ID validation", err)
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

func TestNewConfigRejectsInvalidTrustedProxy(t *testing.T) {
	_, err := NewConfig(writeConfig(t, `{"api":{"http":{"trusted_proxies":["proxy.internal"]}}}`))
	if err == nil || !strings.Contains(err.Error(), "api http: trusted_proxies") {
		t.Fatalf("NewConfig() error = %v, want a api http trusted_proxies error", err)
	}
}
