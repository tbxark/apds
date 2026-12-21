package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScheduleWaitsAnIntervalAfterTheNewestCompleteBackup(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	s := Schedule{Dir: t.TempDir(), Interval: 24 * time.Hour, Now: func() time.Time { return now }}
	if got := s.wait(); got != firstRunDelay {
		t.Fatalf("wait without backups = %v, want %v", got, firstRunDelay)
	}
	mk := func(stamp string, complete bool) {
		dir := filepath.Join(s.Dir, snapshotPrefix+stamp)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeManifest(dir, Manifest{Complete: complete}); err != nil {
			t.Fatal(err)
		}
	}
	mk("20260102T060000Z", true)
	if got := s.wait(); got != 18*time.Hour {
		t.Fatalf("wait = %v, want 18h after a backup 6h ago", got)
	}
	mk("20260102T110000Z", false) // a failed run does not reset the schedule
	if got := s.wait(); got != 18*time.Hour {
		t.Fatalf("wait after a failed run = %v, want 18h", got)
	}
	now = now.Add(30 * time.Hour)
	if got := s.wait(); got != firstRunDelay {
		t.Fatalf("overdue wait = %v, want %v", got, firstRunDelay)
	}
}
