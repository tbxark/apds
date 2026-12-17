package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/apds/internal/backup"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/access"
	"github.com/tbxark/apds/internal/pkg/database"
)

func TestRunBackupUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"--config", "x.json"}, {"--to", "dir"}, {"--config", "x.json", "--to", "d", "extra"}, {"--nope"}} {
		var stdout, stderr bytes.Buffer
		if code := runBackup(args, &stdout, &stderr); code != 2 {
			t.Errorf("runBackup(%v) = %d, want 2", args, code)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := runBackup([]string{"--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stderr.String(), "server backup --config") {
		t.Errorf("--help = %d, %q", code, stderr.String())
	}
}

func TestRunBackupFromConfigFile(t *testing.T) {
	dir := t.TempDir()
	hash, err := access.HashAdminPassword("test-admin-password")
	if err != nil {
		t.Fatal(err)
	}
	conf := map[string]any{"distribution": map[string]any{
		"database": map[string]any{"path": filepath.Join(dir, "apds.db"), "auto_migrate": true, "worker_id": 1},
		"storage":  map[string]any{"root_dir": filepath.Join(dir, "uploads")},
		"admin":    map[string]any{"password_hash": hash},
	}}
	raw, err := json.Marshal(conf)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.NewConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(loaded.Distribution)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	dest := filepath.Join(dir, "out")
	var stdout, stderr bytes.Buffer
	if code := runBackup([]string{"--config", configPath, "--to", dest}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "backup complete") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(dest, backup.DatabaseFile)); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runBackup([]string{"--config", filepath.Join(dir, "missing.json"), "--to", dest}, &stdout, &stderr); code != 1 {
		t.Fatalf("missing config: exit %d", code)
	}
}
