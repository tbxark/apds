package distribution

import (
	"testing"
	"time"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

func newUpdateSite(t *testing.T) (*auditSite, *databasev1.Project) {
	t.Helper()
	s := newAuditSite(t)
	p, err := s.uc.db.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform(databasev1.Platform_PLATFORM_IOS).SetBundleId("com.example.demo").Save(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func (s *auditSite) publishUpdateBuild(t *testing.T, p *databasev1.Project, id, version, number string, readyAt int64) {
	t.Helper()
	if _, err := s.uc.db.Build.Create().
		SetUploadId(id).SetProjectId(p.Id).SetPlatform(databasev1.Platform_PLATFORM_IOS).SetStatus(databasev1.BuildStatus_BUILD_STATUS_READY).
		SetStorageKey(key(id, "app.ipa")).SetBundleId("com.example.demo").
		SetBundleVersion(version).SetBuildNumber(number).SetReadyAt(readyAt).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	s.put(t, key(id, "app.ipa"), time.Hour)
}

func TestCheckUpdateReturnsLatestWhenClientVersionIsGone(t *testing.T) {
	s, p := newUpdateSite(t)
	now := time.Now().Unix()
	// Only the newest build exists; the client's old build was cleaned up.
	s.publishUpdateBuild(t, p, idKept, "1.3.0", "50", now)

	got, err := s.uc.CheckUpdate(s.ctx, databasev1.Platform_PLATFORM_IOS, "com.example.demo", "1.0.0", "4")
	if err != nil {
		t.Fatal(err)
	}
	if got.Latest == nil || got.Latest.UploadId != idKept || !got.UpdateAvailable {
		t.Fatalf("CheckUpdate = %+v, want latest %s and update available", got, idKept)
	}

	same, err := s.uc.CheckUpdate(s.ctx, databasev1.Platform_PLATFORM_IOS, "com.example.demo", "1.3.0", "50")
	if err != nil {
		t.Fatal(err)
	}
	if same.Latest == nil || same.UpdateAvailable {
		t.Fatalf("CheckUpdate for current build = %+v, want no update", same)
	}

	// After the newest build is deleted, a client still on it must not be
	// offered the older build that is now latest.
	newer, err := s.uc.CheckUpdate(s.ctx, databasev1.Platform_PLATFORM_IOS, "com.example.demo", "1.4.0", "60")
	if err != nil || newer.Latest == nil || newer.UpdateAvailable {
		t.Fatalf("CheckUpdate for a client newer than latest = %+v, %v; want latest and no update", newer, err)
	}
}

func TestCheckUpdatePicksNewestPublishedBuild(t *testing.T) {
	s, p := newUpdateSite(t)
	now := time.Now().Unix()
	s.publishUpdateBuild(t, p, idStray, "1.2.0", "40", now-60)
	s.publishUpdateBuild(t, p, idKept, "1.3.0", "50", now)

	got, err := s.uc.CheckUpdate(s.ctx, databasev1.Platform_PLATFORM_IOS, "com.example.demo", "1.2.0", "40")
	if err != nil {
		t.Fatal(err)
	}
	if got.Latest == nil || got.Latest.UploadId != idKept || !got.UpdateAvailable {
		t.Fatalf("CheckUpdate = %+v, want latest %s", got, idKept)
	}
}

func TestCheckUpdateWithoutMatchIsNotAnError(t *testing.T) {
	s, p := newUpdateSite(t)
	// A pending upload is not installable.
	if _, err := s.uc.db.Build.Create().
		SetUploadId(idKept).SetProjectId(p.Id).SetPlatform(databasev1.Platform_PLATFORM_IOS).
		SetStorageKey(key(idKept, "app.ipa")).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		platform databasev1.Platform
		bundleID string
	}{
		{"unknown bundle", databasev1.Platform_PLATFORM_IOS, "com.example.other"},
		{"unknown platform", databasev1.Platform_PLATFORM_ANDROID, "com.example.demo"},
		{"pending only", databasev1.Platform_PLATFORM_IOS, "com.example.demo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.uc.CheckUpdate(s.ctx, tc.platform, tc.bundleID, "1.0.0", "1")
			if err != nil {
				t.Fatalf("CheckUpdate = %v", err)
			}
			if got.Latest != nil || got.UpdateAvailable {
				t.Fatalf("CheckUpdate = %+v, want empty result", got)
			}
		})
	}
}

func TestCheckUpdateHidesPasswordProtectedProjects(t *testing.T) {
	s, p := newUpdateSite(t)
	if _, err := s.uc.db.Project.UpdateOneID(p.Id).SetPasswordHash("hash").Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	s.publishUpdateBuild(t, p, idKept, "1.3.0", "50", time.Now().Unix())

	got, err := s.uc.CheckUpdate(s.ctx, databasev1.Platform_PLATFORM_IOS, "com.example.demo", "1.0.0", "4")
	if err != nil {
		t.Fatalf("CheckUpdate = %v", err)
	}
	if got.Latest != nil || got.UpdateAvailable {
		t.Fatalf("CheckUpdate = %+v, want empty result for password-protected project", got)
	}
}

func TestLatestIsNewerFollowsPlatformOrder(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		platform                   databasev1.Platform
		latestVersion, latestBuild string
		clientVersion, clientBuild string
		want                       bool
	}{
		{"ios newer version", databasev1.Platform_PLATFORM_IOS, "1.3.0", "1", "1.2.0", "7", true},
		{"ios build restarts with a version", databasev1.Platform_PLATFORM_IOS, "1.3.0", "1", "1.2.0", "9", true},
		{"ios same version newer build", databasev1.Platform_PLATFORM_IOS, "1.3.0", "8", "1.3.0", "7", true},
		{"ios latest is older", databasev1.Platform_PLATFORM_IOS, "1.2.0", "9", "1.3.0", "1", false},
		{"ios same build", databasev1.Platform_PLATFORM_IOS, "1.3.0", "8", "1.3.0", "8", false},
		{"ios client sends only the build", databasev1.Platform_PLATFORM_IOS, "1.3.0", "8", "", "7", true},
		{"android newer version code", databasev1.Platform_PLATFORM_ANDROID, "1.0.0-dev", "6", "1.0.0-dev", "5", true},
		{"android version code wins over name", databasev1.Platform_PLATFORM_ANDROID, "1.0.0", "6", "1.1.0", "5", true},
		{"android latest is older", databasev1.Platform_PLATFORM_ANDROID, "1.1.0", "5", "1.0.0", "6", false},
		{"android client sends only the name", databasev1.Platform_PLATFORM_ANDROID, "1.1.0", "6", "1.0.0", "", true},
		{"nothing comparable", databasev1.Platform_PLATFORM_ANDROID, "beta", "", "alpha", "", false},
		{"suffix on the client", databasev1.Platform_PLATFORM_IOS, "1.3.0", "", "1.2.0-beta", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			latest := &databasev1.Build{BundleVersion: tc.latestVersion, BuildNumber: tc.latestBuild}
			if got := latestIsNewer(tc.platform, latest, tc.clientVersion, tc.clientBuild); got != tc.want {
				t.Fatalf("latestIsNewer = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCompareDottedVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
		ok   bool
	}{
		{"50", "4", 1, true},
		{"4", "50", -1, true},
		{"10", "10", 0, true},
		{"1.02", "1.2", 0, true},
		{"1.2.3", "1.2", 1, true},
		{"1.2", "1.2.0", 0, true},
		{" 42 ", "42", 0, true},
		{"1.0.0-dev", "1.0.0", 0, false},
		{"", "1", 0, false},
		{"1..2", "1.2", 0, false},
	} {
		got, ok := compareDottedVersions(tc.a, tc.b)
		if got != tc.want || ok != tc.ok {
			t.Errorf("compareDottedVersions(%q, %q) = %d, %v; want %d, %v", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}
