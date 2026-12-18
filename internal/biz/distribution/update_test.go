package distribution

import (
	"testing"
	"time"

	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
)

func newUpdateSite(t *testing.T) (*auditSite, *ent.Project) {
	t.Helper()
	s := newAuditSite(t)
	p, err := s.uc.db.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform("ios").SetBundleID("com.example.demo").Save(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func (s *auditSite) publishUpdateBuild(t *testing.T, p *ent.Project, id, version, number string, readyAt int64) {
	t.Helper()
	if _, err := s.uc.db.Build.Create().
		SetUploadID(id).SetProjectID(p.ID).SetPlatform("ios").SetStatus("ready").
		SetStorageKey(key(id, "app.ipa")).SetBundleID("com.example.demo").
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

	got, err := s.uc.CheckUpdate(s.ctx, build.PlatformIos, "com.example.demo", "1.0.0", "4", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Latest == nil || got.Latest.UploadID != idKept || !got.UpdateAvailable {
		t.Fatalf("CheckUpdate = %+v, want latest %s and update available", got, idKept)
	}

	same, err := s.uc.CheckUpdate(s.ctx, build.PlatformIos, "com.example.demo", "1.3.0", "50", "")
	if err != nil {
		t.Fatal(err)
	}
	if same.Latest == nil || same.UpdateAvailable {
		t.Fatalf("CheckUpdate for current build = %+v, want no update", same)
	}

	byUpload, err := s.uc.CheckUpdate(s.ctx, build.PlatformIos, "com.example.demo", "", "", idKept)
	if err != nil || byUpload.UpdateAvailable {
		t.Fatalf("CheckUpdate by matching upload id = %+v, %v; want no update", byUpload, err)
	}
	byUpload, err = s.uc.CheckUpdate(s.ctx, build.PlatformIos, "com.example.demo", "", "", idStray)
	if err != nil || !byUpload.UpdateAvailable {
		t.Fatalf("CheckUpdate by other upload id = %+v, %v; want update", byUpload, err)
	}
}

func TestCheckUpdatePicksNewestPublishedBuild(t *testing.T) {
	s, p := newUpdateSite(t)
	now := time.Now().Unix()
	s.publishUpdateBuild(t, p, idStray, "1.2.0", "40", now-60)
	s.publishUpdateBuild(t, p, idKept, "1.3.0", "50", now)

	got, err := s.uc.CheckUpdate(s.ctx, build.PlatformIos, "com.example.demo", "1.2.0", "40", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Latest == nil || got.Latest.UploadID != idKept || !got.UpdateAvailable {
		t.Fatalf("CheckUpdate = %+v, want latest %s", got, idKept)
	}
}

func TestCheckUpdateWithoutMatchIsNotAnError(t *testing.T) {
	s, p := newUpdateSite(t)
	// A pending upload is not installable.
	if _, err := s.uc.db.Build.Create().
		SetUploadID(idKept).SetProjectID(p.ID).SetPlatform("ios").
		SetStorageKey(key(idKept, "app.ipa")).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		platform build.Platform
		bundleID string
	}{
		{"unknown bundle", build.PlatformIos, "com.example.other"},
		{"unknown platform", build.PlatformAndroid, "com.example.demo"},
		{"pending only", build.PlatformIos, "com.example.demo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.uc.CheckUpdate(s.ctx, tc.platform, tc.bundleID, "1.0.0", "1", "")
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
	if _, err := s.uc.db.Project.UpdateOneID(p.ID).SetPasswordHash("hash").Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	s.publishUpdateBuild(t, p, idKept, "1.3.0", "50", time.Now().Unix())

	got, err := s.uc.CheckUpdate(s.ctx, build.PlatformIos, "com.example.demo", "1.0.0", "4", "")
	if err != nil {
		t.Fatalf("CheckUpdate = %v", err)
	}
	if got.Latest != nil || got.UpdateAvailable {
		t.Fatalf("CheckUpdate = %+v, want empty result for password-protected project", got)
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
