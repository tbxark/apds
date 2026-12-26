package distribution

import (
	"testing"
	"time"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

func TestDeletingBuildsKeepsDownloadTotals(t *testing.T) {
	s := newAuditSite(t)
	p, err := s.uc.db.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform(databasev1.Platform_PLATFORM_IOS).SetBundleId("com.example.demo").Save(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{idKept, idStray, idFresh} {
		if _, err := s.uc.db.Build.Create().SetUploadId(id).SetProjectId(p.Id).SetPlatform(databasev1.Platform_PLATFORM_IOS).
			SetStatus(databasev1.BuildStatus_BUILD_STATUS_READY).SetStorageKey(key(id, "app.ipa")).SetBundleId("com.example.demo").
			SetDownloadCount(int64(10 * (i + 1))).Save(s.ctx); err != nil {
			t.Fatal(err)
		}
		s.put(t, key(id, "app.ipa"), time.Hour)
	}
	total := func() (project, system int64) {
		t.Helper()
		row, err := s.uc.Project(s.ctx, p.Id)
		if err != nil {
			t.Fatal(err)
		}
		sums, err := s.uc.ProjectSummaries(s.ctx, []*databasev1.Project{row})
		if err != nil {
			t.Fatal(err)
		}
		overview, err := s.uc.GetOverview(s.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return sums[p.Id].TotalDownloads, overview.TotalDownloads
	}
	if got, sys := total(); got != 60 || sys != 60 {
		t.Fatalf("before cleanup: project=%d system=%d, want 60", got, sys)
	}
	if removed, err := s.uc.CleanupBuilds(s.ctx, p.Id, 1); err != nil || removed != 2 {
		t.Fatalf("CleanupBuilds = %d, %v", removed, err)
	}
	if got, sys := total(); got != 60 || sys != 60 {
		t.Fatalf("after cleanup: project=%d system=%d, want 60", got, sys)
	}
	if err := s.uc.Delete(s.ctx, idFresh); err != nil {
		t.Fatal(err)
	}
	if got, sys := total(); got != 60 || sys != 60 {
		t.Fatalf("after deleting the last build: project=%d system=%d, want 60", got, sys)
	}
}
