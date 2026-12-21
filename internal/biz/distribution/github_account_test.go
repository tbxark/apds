package distribution

import (
	"errors"
	"testing"
)

func TestGitHubLoginStaysWithItsFirstAccount(t *testing.T) {
	s := newAuditSite(t)
	if err := s.uc.PinGitHubAccount(s.ctx, "Octo", 42); err != nil {
		t.Fatalf("first sign-in: %v", err)
	}
	if err := s.uc.PinGitHubAccount(s.ctx, "octo", 42); err != nil {
		t.Fatalf("same account, other case: %v", err)
	}
	if err := s.uc.PinGitHubAccount(s.ctx, "OCTO", 7); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another account under the same login = %v, want ErrForbidden", err)
	}
	if err := s.uc.PinGitHubAccount(s.ctx, "hubot", 0); !errors.Is(err, ErrForbidden) {
		t.Fatalf("missing account ID = %v, want ErrForbidden", err)
	}
	if err := s.uc.PinGitHubAccount(s.ctx, "hubot", 7); err != nil {
		t.Fatalf("other login: %v", err)
	}
}
