package distribution

import (
	"context"
	"strconv"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/config"
)

var _ distributionv1.SystemServiceHTTPServer = (*Service)(nil)

func (s *Service) GetSystemSettings(context.Context, *distributionv1.GetSystemSettingsRequest) (*distributionv1.GetSystemSettingsResponse, error) {
	return s.settings, nil
}

func (s *Service) GetSystemOverview(ctx context.Context, _ *distributionv1.GetSystemOverviewRequest) (*distributionv1.GetSystemOverviewResponse, error) {
	overview, err := s.uc.GetOverview(ctx)
	if err != nil {
		return nil, distributionv1.CommonError_COMMON_ERROR_STORAGE_FAILURE.Join(err)
	}
	builds := make([]*databasev1.Build, 0, len(overview.RecentBuilds))
	for _, item := range overview.RecentBuilds {
		builds = append(builds, item.Build)
	}
	tokenNames := s.tokenNamesForBuilds(ctx, builds...)
	recent := make([]*distributionv1.RecentBuild, 0, len(overview.RecentBuilds))
	for _, item := range overview.RecentBuilds {
		view, installURL := s.toBuild(item.Build, tokenNames)
		recent = append(recent, &distributionv1.RecentBuild{
			ProjectId:   strconv.FormatInt(item.Project.Id, 10),
			ProjectName: item.Project.Name,
			ProjectSlug: item.Project.Slug,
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
		DiskFreeBytes:     overview.Disk.FreeBytes,
		DiskTotalBytes:    overview.Disk.TotalBytes,
		DiskLow:           overview.Disk.Low,
	}, nil
}

func (s *Service) TriggerSystemSweep(ctx context.Context, _ *distributionv1.TriggerSystemSweepRequest) (*distributionv1.TriggerSystemSweepResponse, error) {
	res := s.uc.Sweep(ctx)
	return &distributionv1.TriggerSystemSweepResponse{
		RemovedPendingBuilds:   res.RemovedPendingBuilds,
		RemovedExpiredSessions: res.RemovedExpiredSessions,
	}, nil
}

func (s *Service) GetStorageAudit(ctx context.Context, _ *distributionv1.GetStorageAuditRequest) (*distributionv1.GetStorageAuditResponse, error) {
	audit, err := s.uc.AuditStorage(ctx)
	if err != nil {
		return nil, mapBuild(err)
	}
	return &distributionv1.GetStorageAuditResponse{
		ScannedFiles:      audit.ScannedFiles,
		ScannedBytes:      audit.ScannedBytes,
		OrphanFiles:       int64(len(audit.Orphans)),
		OrphanBytes:       audit.OrphanBytes,
		UnrecognizedFiles: audit.Unrecognized,
		MissingBuilds:     audit.MissingTotal,
		MissingUploadIds:  audit.Missing,
	}, nil
}

func (s *Service) CleanupStorageOrphans(ctx context.Context, _ *distributionv1.CleanupStorageOrphansRequest) (*distributionv1.CleanupStorageOrphansResponse, error) {
	files, bytes, err := s.uc.RemoveOrphans(ctx)
	if err != nil {
		return nil, mapBuild(err)
	}
	return &distributionv1.CleanupStorageOrphansResponse{RemovedFiles: files, RemovedBytes: bytes}, nil
}

func systemSettings(conf config.Distribution) *distributionv1.GetSystemSettingsResponse {
	return &distributionv1.GetSystemSettingsResponse{
		Version:                       config.BuildVersion,
		Administrator:                 conf.Admin.Username,
		InstallPageTitle:              conf.InstallPage.Title,
		PublicBaseUrl:                 conf.PublicBaseURL,
		UploadBaseUrl:                 conf.UploadBaseURL(),
		DownloadBaseUrl:               conf.DownloadBaseURL(),
		MaxUploadBytes:                conf.Upload.MaxBytes,
		UploadGrantSeconds:            int64(conf.Upload.GrantTTL().Seconds()),
		PendingCleanupEnabled:         conf.Sweep.Enabled,
		PendingCleanupIntervalSeconds: int64(conf.Sweep.IntervalSeconds),
		PendingUploadTtlSeconds:       int64(conf.Sweep.PendingTTLSeconds),
	}
}
