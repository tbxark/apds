package distribution

import (
	"os"
	"testing"
)

func TestCheckHealthNoticesAMissingStorageDirAndAClosedDatabase(t *testing.T) {
	s := newAuditSite(t)
	if err := s.uc.CheckHealth(s.ctx); err != nil {
		t.Fatalf("healthy site: %v", err)
	}
	if err := os.Rename(s.root, s.root+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := s.uc.CheckHealth(s.ctx); err == nil {
		t.Fatal("a missing storage directory must be unhealthy")
	}
	if err := os.Rename(s.root+".moved", s.root); err != nil {
		t.Fatal(err)
	}
	if err := s.uc.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.uc.CheckHealth(s.ctx); err == nil {
		t.Fatal("a closed database must be unhealthy")
	}
}
