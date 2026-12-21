package distribution

import (
	"context"
	"strings"

	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/project"
)

// UpdateCheck is the result of looking up the newest installable build for a
// client. Latest is nil when no project or no ready build matches.
type UpdateCheck struct {
	Latest          *ent.Build
	UpdateAvailable bool
}

// CheckUpdate finds the project for platform and bundleID and compares its
// most recently published ready build against the client's version. Lookup is
// by project rather than by the client's version, so a client whose build has
// been cleaned up still receives the current latest build.
func (u *Usecase) CheckUpdate(ctx context.Context, platform build.Platform, bundleID, bundleVersion, buildNumber string) (UpdateCheck, error) {
	p, err := u.projectByPlatformBundle(ctx, project.Platform(platform), bundleID)
	if err != nil {
		return UpdateCheck{}, err
	}
	if p == nil {
		return UpdateCheck{}, nil
	}
	// Password-protected projects are not exposed to unauthenticated update
	// checks: version metadata and install links stay behind the project
	// password. Such clients receive the same response as an unknown project.
	if p.PasswordHash != "" {
		return UpdateCheck{}, nil
	}
	builds, err := u.ListRecentReadyBuildsByProject(ctx, p.ID, 1)
	if err != nil {
		return UpdateCheck{}, err
	}
	if len(builds) == 0 {
		return UpdateCheck{}, nil
	}
	latest := builds[0]
	return UpdateCheck{
		Latest:          latest,
		UpdateAvailable: latestIsNewer(platform, latest, bundleVersion, buildNumber),
	}, nil
}

// latestIsNewer reports whether latest is newer than the client's version.
// Each platform's own order decides: Android compares the version code
// (build_number) first, since it refuses to install a lower one; iOS compares
// CFBundleShortVersionString (bundle_version) first, since CFBundleVersion
// often restarts with each version. A field that either side lacks, or that
// is not dotted numeric, is skipped; when nothing decides, there is no update,
// so a client never gets offered a build it cannot be shown to be older than.
func latestIsNewer(platform build.Platform, latest *ent.Build, bundleVersion, buildNumber string) bool {
	keys := [2][2]string{{latest.BundleVersion, bundleVersion}, {latest.BuildNumber, buildNumber}}
	if platform == build.PlatformAndroid {
		keys[0], keys[1] = keys[1], keys[0]
	}
	for _, k := range keys {
		if cmp, ok := compareDottedVersions(k[0], k[1]); ok && cmp != 0 {
			return cmp > 0
		}
	}
	return false
}

// compareDottedVersions compares two dotted numeric versions such as "42" or
// "1.2.3". Missing trailing components count as zero, leading zeros are
// ignored, and ok is false when either value is not dotted numeric.
func compareDottedVersions(a, b string) (int, bool) {
	as, ok := splitDottedVersion(a)
	if !ok {
		return 0, false
	}
	bs, ok := splitDottedVersion(b)
	if !ok {
		return 0, false
	}
	n := max(len(as), len(bs))
	for i := range n {
		x, y := "0", "0"
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		if cmp := compareNumericText(x, y); cmp != 0 {
			return cmp, true
		}
	}
	return 0, true
}

func splitDottedVersion(v string) ([]string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, false
	}
	parts := strings.Split(v, ".")
	for _, part := range parts {
		if part == "" {
			return nil, false
		}
		for i := range len(part) {
			if part[i] < '0' || part[i] > '9' {
				return nil, false
			}
		}
	}
	return parts, true
}

func compareNumericText(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}
