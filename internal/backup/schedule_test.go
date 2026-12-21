package backup_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tbxark/apds/internal/backup"
)

func (s *site) schedule(keep int, clock *time.Time) backup.Schedule {
	return backup.Schedule{
		Dir:          filepath.Join(s.root, "scheduled"),
		Interval:     24 * time.Hour,
		Keep:         keep,
		DatabasePath: s.conf.Database.Path,
		StorageRoot:  s.conf.Storage.RootDir,
		Version:      "test",
		Now:          func() time.Time { return *clock },
	}
}

func TestScheduledBackupsShareUnchangedPackagesAndKeepTheNewest(t *testing.T) {
	s := newSite(t)
	p := s.project(t)
	s.build(t, p, "11111111-1111-4111-8111-111111111111", "")
	clock := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	schedule := s.schedule(2, &clock)

	first, result, err := schedule.RunOnce(t.Context())
	if err != nil || result.FilesCopied != 1 || result.FilesLinked != 0 {
		t.Fatalf("first run = %+v, %v; want one file copied", result, err)
	}

	clock = clock.Add(24 * time.Hour)
	s.build(t, p, "22222222-2222-4222-8222-222222222222", "")
	second, result, err := schedule.RunOnce(t.Context())
	if err != nil || result.FilesLinked != 1 || result.FilesCopied != 1 {
		t.Fatalf("second run = %+v, %v; want the old package linked and the new one copied", result, err)
	}
	key := filepath.Join(backup.UploadsDir, "builds", "11111111-1111-4111-8111-111111111111", "app.ipa")
	a, errA := os.Stat(filepath.Join(first, key))
	b, errB := os.Stat(filepath.Join(second, key))
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Fatalf("the unchanged package is not shared: %v, %v", errA, errB)
	}

	clock = clock.Add(24 * time.Hour)
	third, _, err := schedule.RunOnce(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatalf("the oldest snapshot beyond keep=2 still exists: %v", err)
	}
	for _, dir := range []string{second, third} {
		if _, err := os.Stat(filepath.Join(dir, key)); err != nil {
			t.Fatalf("pruning removed a package a kept snapshot needs: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, backup.DatabaseFile)); err != nil {
			t.Fatalf("kept snapshot %s has no database: %v", dir, err)
		}
	}
}

func TestScheduledBackupRemovesFailedRunsOnceOneSucceeds(t *testing.T) {
	s := newSite(t)
	clock := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	schedule := s.schedule(3, &clock)
	failed := filepath.Join(schedule.Dir, "apds-20251231T030000Z")
	if err := os.MkdirAll(failed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(failed, backup.ManifestFile), []byte(`{"complete":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(schedule.Dir, "notes")
	if err := os.MkdirAll(unrelated, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := schedule.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(failed); !os.IsNotExist(err) {
		t.Fatalf("the superseded failed snapshot still exists: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("a directory that is not a snapshot was touched: %v", err)
	}
}
