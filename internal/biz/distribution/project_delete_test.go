package distribution

import (
	"errors"
	"testing"
	"time"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/db/token"
)

func newDeleteSite(t *testing.T) (*auditSite, *databasev1.Project) {
	t.Helper()
	s := newAuditSite(t)
	p, err := s.uc.db.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform(databasev1.Platform_PLATFORM_IOS).SetBundleId("com.example.demo").Save(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func (s *auditSite) addBuild(t *testing.T, p *databasev1.Project, id string, status databasev1.BuildStatus) {
	t.Helper()
	if _, err := s.uc.db.Build.Create().SetUploadId(id).SetProjectId(p.Id).SetPlatform(databasev1.Platform_PLATFORM_IOS).
		SetStatus(status).SetStorageKey(key(id, "app.ipa")).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	s.put(t, key(id, "app.ipa"), time.Hour)
}

func TestProjectWithOnlyPendingUploadsCanBeDeleted(t *testing.T) {
	s, p := newDeleteSite(t)
	s.addBuild(t, p, idKept, databasev1.BuildStatus_BUILD_STATUS_PENDING)
	if err := s.uc.DeleteProject(s.ctx, p.Id, false); err != nil {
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
	s.addBuild(t, p, idKept, databasev1.BuildStatus_BUILD_STATUS_READY)
	s.addBuild(t, p, idStray, databasev1.BuildStatus_BUILD_STATUS_PENDING)
	row, _, err := database.IssueToken(s.ctx, s.uc.db.Token, p.Id, "ci")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.uc.DeleteProject(s.ctx, p.Id, false); !errors.Is(err, ErrProjectHasBuilds) {
		t.Fatalf("DeleteProject = %v, want ErrProjectHasBuilds", err)
	}
	// A refused delete must not cost anything: the token still works and the
	// pending upload is still there.
	active, _ := s.uc.db.Token.Query().Where(token.IdEQ(row.Id), token.RevokedAtEQ(0)).Exist(s.ctx)
	if !active || !s.exists(key(idStray, "app.ipa")) {
		t.Fatalf("a refused delete changed things: token active=%v, pending file kept=%v", active, s.exists(key(idStray, "app.ipa")))
	}
}

func TestForcedDeleteRemovesEveryBuild(t *testing.T) {
	s, p := newDeleteSite(t)
	s.addBuild(t, p, idKept, databasev1.BuildStatus_BUILD_STATUS_READY)
	s.addBuild(t, p, idStray, databasev1.BuildStatus_BUILD_STATUS_PENDING)
	if err := s.uc.DeleteProject(s.ctx, p.Id, true); err != nil {
		t.Fatalf("DeleteProject = %v", err)
	}
	if s.exists(key(idKept, "app.ipa")) || s.exists(key(idStray, "app.ipa")) {
		t.Fatal("package files were left behind")
	}
}
