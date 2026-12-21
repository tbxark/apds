package distribution

import (
	"testing"

	"github.com/tbxark/apds/internal/pkg/access"
)

func TestFirstRunAdminPasswordIsCreatedOnceAndShownOnce(t *testing.T) {
	s := newAuditSite(t)
	hash, password, err := s.uc.LoadOrCreateFirstRunAdmin(s.ctx)
	if err != nil || password == "" || !access.CheckAdminPassword(hash, password) {
		t.Fatalf("first start = %q, %q, %v; want a new password and its hash", hash, password, err)
	}
	again, shown, err := s.uc.LoadOrCreateFirstRunAdmin(s.ctx)
	if err != nil || again != hash || shown != "" {
		t.Fatalf("second start = %q, %q, %v; want the same hash and no password", again, shown, err)
	}
}
