package distribution

import (
	"testing"
	"time"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

// A slow upload is authorized first, so it has the smaller ID, but it is
// published last. It is the newest build: the project's latest build and its
// history must lead with it, and retention must keep it and drop the older one.
func TestNewestBuildIsTheLastPublishedNotTheLastAuthorized(t *testing.T) {
	s := newAuditSite(t)
	p, err := s.uc.db.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform(databasev1.Platform_PLATFORM_IOS).SetBundleId("com.example.demo").SetMaxBuilds(1).Save(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	publish := func(id string, readyAt int64) {
		t.Helper()
		if _, err := s.uc.db.Build.Create().SetUploadId(id).SetProjectId(p.Id).SetPlatform(databasev1.Platform_PLATFORM_IOS).
			SetStatus(databasev1.BuildStatus_BUILD_STATUS_READY).SetStorageKey(key(id, "app.ipa")).SetBundleId("com.example.demo").SetReadyAt(readyAt).Save(s.ctx); err != nil {
			t.Fatal(err)
		}
		s.put(t, key(id, "app.ipa"), time.Hour)
	}
	publish(idKept, now)     // authorized first, published last
	publish(idStray, now-60) // authorized second, published first

	sums, err := s.uc.ProjectSummaries(s.ctx, []*databasev1.Project{p})
	if err != nil {
		t.Fatal(err)
	}
	if got := sums[p.Id].LatestBuild; got == nil || got.UploadId != idKept {
		t.Fatalf("latest build = %v, want %s", got, idKept)
	}
	recent, err := s.uc.ListRecentReadyBuildsByProject(s.ctx, p.Id, 10)
	if err != nil || len(recent) != 2 || recent[0].UploadId != idKept {
		t.Fatalf("recent = %v, %v; want %s first", recent, err, idKept)
	}
	overview, err := s.uc.GetOverview(s.ctx)
	if err != nil || len(overview.RecentBuilds) != 2 || overview.RecentBuilds[0].Build.UploadId != idKept {
		t.Fatalf("overview recent = %v, %v; want %s first", overview.RecentBuilds, err, idKept)
	}
	s.uc.EnforceProjectRetention(s.ctx, p.Id, 1)
	left, err := s.uc.db.Build.Query().All(s.ctx)
	if err != nil || len(left) != 1 || left[0].UploadId != idKept {
		t.Fatalf("after retention left %v, %v; want only %s", left, err, idKept)
	}
}
