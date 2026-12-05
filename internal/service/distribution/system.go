package distribution

import (
	"context"
	"strconv"

	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/ent"
)

var _ distributionv1.SystemServiceHTTPServer = (*Service)(nil)

func (s *Service) GetSystemSettings(context.Context, *distributionv1.GetSystemSettingsRequest) (*distributionv1.GetSystemSettingsResponse, error) {
	return s.settings, nil
}

func (s *Service) GetSystemOverview(ctx context.Context, _ *distributionv1.GetSystemOverviewRequest) (*distributionv1.GetSystemOverviewResponse, error) {
	overview, err := s.uc.GetOverview(ctx)
	if err != nil {
		return nil, distributionv1.BuildError_BUILD_ERROR_STORAGE_FAILURE.Join(err)
	}
	builds := make([]*ent.Build, 0, len(overview.RecentBuilds))
	for _, item := range overview.RecentBuilds {
		builds = append(builds, item.Build)
	}
	tokenNames := s.tokenNamesForBuilds(ctx, builds...)
	recent := make([]*distributionv1.RecentBuild, 0, len(overview.RecentBuilds))
	for _, item := range overview.RecentBuilds {
		view, installURL := s.toBuild(item.Build, tokenNames)
		recent = append(recent, &distributionv1.RecentBuild{
			ProjectId:   strconv.FormatInt(item.Project.ID, 10),
			ProjectName: item.Project.Name,
			ProjectSlug: distribution.ProjectSlug(item.Project),
			Build:       view,
			InstallUrl:  installURL,
		})
	}
	return &distributionv1.GetSystemOverviewResponse{
		ProjectCount:      overview.ProjectCount,
		BuildCount:        overview.BuildCount,
		ReadyBuildCount:   overview.ReadyBuildCount,
		PendingBuildCount: overview.PendingBuildCount,
		TotalFileSize:     overview.TotalFileSize,
		TotalDownloads:    overview.TotalDownloads,
		RecentBuilds:      recent,
	}, nil
}

func (s *Service) TriggerSystemSweep(ctx context.Context, _ *distributionv1.TriggerSystemSweepRequest) (*distributionv1.TriggerSystemSweepResponse, error) {
	res := s.uc.Sweep(ctx)
	return &distributionv1.TriggerSystemSweepResponse{
		RemovedPendingBuilds:   res.RemovedPendingBuilds,
		RemovedExpiredSessions: res.RemovedExpiredSessions,
	}, nil
}

func systemSettings(conf config.Distribution) *distributionv1.GetSystemSettingsResponse {
	return &distributionv1.GetSystemSettingsResponse{
		Version:                       config.BuildVersion,
		Administrator:                 conf.Admin.Username,
		InstallPageTitle:              conf.InstallPage.Title,
		PublicBaseUrl:                 conf.PublicBaseURL,
		UploadBaseUrl:                 conf.FileServer.PutBase,
		DownloadBaseUrl:               conf.FileServer.GetBase,
		MaxUploadBytes:                conf.Upload.MaxBytes,
		UploadGrantSeconds:            int64(conf.FileServer.KeyTTLSeconds),
		PendingCleanupEnabled:         conf.Sweep.Enabled,
		PendingCleanupIntervalSeconds: int64(conf.Sweep.IntervalSeconds),
		PendingUploadTtlSeconds:       int64(conf.Sweep.PendingTTLSeconds),
	}
}
