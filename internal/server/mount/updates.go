package mount

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-sphere/httpx"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
)

// updateLatestBuild is the JSON shape of the latest installable build returned
// by GET /updates.
type updateLatestBuild struct {
	UploadID      string `json:"upload_id"`
	BundleVersion string `json:"bundle_version"`
	BuildNumber   string `json:"build_number"`
	ReleaseNotes  string `json:"release_notes"`
	FileSize      int64  `json:"file_size"`
	InstallURL    string `json:"install_url"`
	IconURL       string `json:"icon_url"`
	ReadyAt       string `json:"ready_at"`
}

type updateResponse struct {
	UpdateAvailable bool               `json:"update_available"`
	Latest          *updateLatestBuild `json:"latest"`
}

func (a *App) mountUpdates(root httpx.Router) {
	root.GET("/updates", a.checkUpdate)
}

// checkUpdate reports whether the most recently published build of the project
// for platform and bundle_id is newer than the version the client reports. The
// client sends bundle_version, build_number or both. Unknown projects and
// projects without a ready build return 200 with no update.
func (a *App) checkUpdate(ctx httpx.Context) error {
	noStore(ctx)
	platform, ok := parseUpdatePlatform(ctx.Query("platform"))
	bundleID := strings.TrimSpace(ctx.Query("bundle_id"))
	bundleVersion := strings.TrimSpace(ctx.Query("bundle_version"))
	buildNumber := strings.TrimSpace(ctx.Query("build_number"))
	if !ok || bundleID == "" || len(bundleID) > 256 || len(bundleVersion) > 64 || len(buildNumber) > 64 || bundleVersion == "" && buildNumber == "" {
		return distributionv1.CommonError_COMMON_ERROR_INVALID_PARAMETER
	}
	check, err := a.uc.CheckUpdate(ctx.Context(), platform, bundleID, bundleVersion, buildNumber)
	if err != nil {
		return err
	}
	resp := updateResponse{}
	if check.Latest != nil {
		resp.UpdateAvailable = check.UpdateAvailable
		resp.Latest = a.updateLatestBuild(a.baseURL(ctx), check.Latest)
	}
	return ctx.JSON(http.StatusOK, resp)
}

func (a *App) updateLatestBuild(base string, row *databasev1.Build) *updateLatestBuild {
	return &updateLatestBuild{
		UploadID:      row.UploadId,
		BundleVersion: row.BundleVersion,
		BuildNumber:   row.BuildNumber,
		ReleaseNotes:  row.ReleaseNotes,
		FileSize:      row.FileSize,
		InstallURL:    a.uc.InstallURLAt(base, row),
		IconURL:       a.uc.FullIconURLAt(base, row),
		ReadyAt:       formatReadyAt(row),
	}
}

func formatReadyAt(row *databasev1.Build) string {
	ts := row.ReadyAt
	if ts == 0 {
		ts = row.CreatedAt
	}
	if ts == 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

func parseUpdatePlatform(raw string) (databasev1.Platform, bool) {
	switch raw {
	case "ios":
		return databasev1.Platform_PLATFORM_IOS, true
	case "android":
		return databasev1.Platform_PLATFORM_ANDROID, true
	default:
		return databasev1.Platform_PLATFORM_UNSPECIFIED, false
	}
}
