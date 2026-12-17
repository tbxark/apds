package distribution

import (
	"errors"
	"testing"
	"time"

	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/token"
)

func newDeleteSite(t *testing.T) (*auditSite, *ent.Project) {
	t.Helper()
	s := newAuditSite(t)
	p, err := s.uc.db.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform("ios").SetBundleID("com.example.demo").Save(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func (s *auditSite) addBuild(t *testing.T, p *ent.Project, id, status string) {
	t.Helper()
	if _, err := s.uc.db.Build.Create().SetUploadID(id).SetProjectID(p.ID).SetPlatform("ios").
		SetStatus(build.Status(status)).SetStorageKey(key(id, "app.ipa")).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	s.put(t, key(id, "app.ipa"), time.Hour)
}

func TestProjectWithOnlyPendingUploadsCanBeDeleted(t *testing.T) {
	s, p := newDeleteSite(t)
	s.addBuild(t, p, idKept, "pending")
	if err := s.uc.DeleteProject(s.ctx, p.ID, false); err != nil {
		t.Fatalf("DeleteProject = %v", err)
	}
	if s.exists(key(idKept, "app.ipa")) {
		t.Fatal("the pending upload's file was left behind")
	}
	if n, _ := s.uc.db.Project.Query().Count(s.ctx); n != 0 {
		t.Fatalf("projects left = %d", n)
	}
}

func TestProjectWithAPublishedBuildIsRefusedAndLeftAlone(t *testing.T) {
	s, p := newDeleteSite(t)
	s.addBuild(t, p, idKept, "ready")
	s.addBuild(t, p, idStray, "pending")
	row, _, err := database.IssueToken(s.ctx, s.uc.db.Token, p.ID, "ci")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.uc.DeleteProject(s.ctx, p.ID, false); !errors.Is(err, ErrProjectHasBuilds) {
		t.Fatalf("DeleteProject = %v, want ErrProjectHasBuilds", err)
	}
	// A refused delete must not cost anything: the token still works and the
	// pending upload is still there.
	active, _ := s.uc.db.Token.Query().Where(token.IDEQ(row.ID), token.RevokedAtEQ(0)).Exist(s.ctx)
	if !active || !s.exists(key(idStray, "app.ipa")) {
		t.Fatalf("a refused delete changed things: token active=%v, pending file kept=%v", active, s.exists(key(idStray, "app.ipa")))
	}
}

func TestForcedDeleteRemovesEveryBuild(t *testing.T) {
	s, p := newDeleteSite(t)
	s.addBuild(t, p, idKept, "ready")
	s.addBuild(t, p, idStray, "pending")
	if err := s.uc.DeleteProject(s.ctx, p.ID, true); err != nil {
		t.Fatalf("DeleteProject = %v", err)
	}
	if s.exists(key(idKept, "app.ipa")) || s.exists(key(idStray, "app.ipa")) {
		t.Fatal("package files were left behind")
	}
}
