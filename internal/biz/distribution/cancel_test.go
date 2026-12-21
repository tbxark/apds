package distribution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/token"
)

func (s *auditSite) tokenBuild(t *testing.T, p *ent.Project, tokenID int64, id, status string) {
	t.Helper()
	if _, err := s.uc.db.Build.Create().SetUploadID(id).SetProjectID(p.ID).SetUploadTokenID(tokenID).SetPlatform("ios").
		SetStatus(build.Status(status)).SetStorageKey(key(id, "app.ipa")).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	s.put(t, key(id, "app.ipa"), time.Hour)
}

func TestUploadTokenCancelsOnlyItsOwnPendingUploads(t *testing.T) {
	s, p := newDeleteSite(t)
	mine, _, err := database.IssueToken(s.ctx, s.uc.db.Token, p.ID, "mine")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := database.IssueToken(s.ctx, s.uc.db.Token, p.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	s.tokenBuild(t, p, mine.ID, idKept, "pending")
	s.tokenBuild(t, p, other.ID, idStray, "pending")
	s.tokenBuild(t, p, mine.ID, idFresh, "ready")
	asMine := WithUploadActor(context.Background(), UploadActor{TokenID: mine.ID, ProjectID: p.ID})

	if err := s.uc.CancelUpload(asMine, idKept); err != nil || s.exists(key(idKept, "app.ipa")) {
		t.Fatalf("cancel own pending upload = %v, file kept = %v", err, s.exists(key(idKept, "app.ipa")))
	}
	if err := s.uc.CancelUpload(asMine, idKept); err != nil {
		t.Fatalf("cancel an upload that is gone = %v, want success", err)
	}
	for _, id := range []string{idStray, idFresh} {
		if err := s.uc.CancelUpload(asMine, id); !errors.Is(err, ErrForbidden) || !s.exists(key(id, "app.ipa")) {
			t.Fatalf("cancel %s = %v, file kept = %v; want ErrForbidden and the file kept", id, err, s.exists(key(id, "app.ipa")))
		}
	}
}

// A delete that fails after revoking the project's tokens must give them
// back: the project is still there and its CI should keep working.
func TestFailedProjectDeleteRestoresItsTokens(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	s, p := newDeleteSite(t)
	row, _, err := database.IssueToken(s.ctx, s.uc.db.Token, p.ID, "ci")
	if err != nil {
		t.Fatal(err)
	}
	s.addBuild(t, p, idKept, "ready")
	dir := filepath.Join(s.root, "builds", idKept)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })

	if err := s.uc.DeleteProject(s.ctx, p.ID, true); err == nil {
		t.Fatal("DeleteProject succeeded although a package could not be removed")
	}
	if n, _ := s.uc.db.Project.Query().Count(s.ctx); n != 1 {
		t.Fatalf("projects left = %d, want 1", n)
	}
	active, err := s.uc.db.Token.Query().Where(token.IDEQ(row.ID), token.RevokedAtEQ(0)).Exist(s.ctx)
	if err != nil || !active {
		t.Fatalf("token active after a failed delete = %v, %v; want it restored", active, err)
	}
}
