package distribution

import (
	"cmp"
	"context"
	"errors"
	"strconv"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/pkg/database/db/enums"
)

var _ distributionv1.ProjectServiceHTTPServer = (*Service)(nil)

func (s *Service) CreateProject(ctx context.Context, req *distributionv1.CreateProjectRequest) (*distributionv1.CreateProjectResponse, error) {
	var platform databasev1.Platform
	switch req.GetPlatform() {
	case distributionv1.Platform_PLATFORM_IOS:
		platform = databasev1.Platform_PLATFORM_IOS
	case distributionv1.Platform_PLATFORM_ANDROID:
		platform = databasev1.Platform_PLATFORM_ANDROID
	default:
		return nil, distributionv1.CommonError_COMMON_ERROR_INVALID_PARAMETER
	}
	row, err := s.uc.CreateProject(ctx, distribution.CreateProjectInput{
		Name:        req.GetName(),
		Description: req.GetDescription(),
		Slug:        req.GetSlug(),
		Platform:    platform,
		BundleID:    req.GetBundleId(),
		Password:    req.GetPassword(),
		MaxBuilds:   int(req.GetMaxBuilds()),
	})
	if err != nil {
		return nil, mapProject(err)
	}
	return &distributionv1.CreateProjectResponse{Project: s.toProject(row, distribution.ProjectSummary{}, nil)}, nil
}

func (s *Service) ListProjects(ctx context.Context, _ *distributionv1.ListProjectsRequest) (*distributionv1.ListProjectsResponse, error) {
	rows, err := s.uc.ListProjects(ctx)
	if err != nil {
		return nil, mapProject(err)
	}
	summaries, err := s.uc.ProjectSummaries(ctx, rows)
	if err != nil {
		return nil, mapProject(err)
	}
	latestBuilds := make([]*databasev1.Build, 0, len(rows))
	for _, row := range rows {
		if b := summaries[row.Id].LatestBuild; b != nil {
			latestBuilds = append(latestBuilds, b)
		}
	}
	tokenNames := s.tokenNamesForBuilds(ctx, latestBuilds...)
	projects := make([]*distributionv1.Project, 0, len(rows))
	for _, row := range rows {
		projects = append(projects, s.toProject(row, summaries[row.Id], tokenNames))
	}
	return &distributionv1.ListProjectsResponse{Projects: projects}, nil
}

func (s *Service) UpdateProject(ctx context.Context, req *distributionv1.UpdateProjectRequest) (*distributionv1.UpdateProjectResponse, error) {
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	row, err := s.uc.UpdateProject(ctx, distribution.UpdateProjectInput{
		ID:                 id,
		Name:               req.GetName(),
		Description:        req.GetDescription(),
		Slug:               req.GetSlug(),
		MaxBuilds:          int(req.GetMaxBuilds()),
		WebhookURL:         req.GetWebhookUrl(),
		WebhookSecret:      req.GetWebhookSecret(),
		ClearWebhookSecret: req.GetClearWebhookSecret(),
		WebhookFormat:      req.GetWebhookFormat(),
	})
	if err != nil {
		return nil, mapProject(err)
	}
	return &distributionv1.UpdateProjectResponse{Project: s.projectWithSummary(ctx, row)}, nil
}

func (s *Service) UpdateProjectAccess(ctx context.Context, req *distributionv1.UpdateProjectAccessRequest) (*distributionv1.UpdateProjectAccessResponse, error) {
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	row, err := s.uc.UpdateProjectAccess(ctx, id, req.GetPassword())
	if err != nil {
		return nil, mapProject(err)
	}
	return &distributionv1.UpdateProjectAccessResponse{Project: s.projectWithSummary(ctx, row)}, nil
}

func (s *Service) TestProjectWebhook(ctx context.Context, req *distributionv1.TestProjectWebhookRequest) (*distributionv1.TestProjectWebhookResponse, error) {
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	res, err := s.uc.TestProjectWebhook(ctx, id, req.GetWebhookUrl(), req.GetWebhookSecret(), req.GetWebhookFormat())
	if err != nil {
		if errors.Is(err, distribution.ErrWebhookFailed) {
			return nil, distributionv1.ProjectError_PROJECT_ERROR_WEBHOOK_FAILED.JoinWithMessage(err.Error(), err)
		}
		return nil, mapProject(err)
	}
	return &distributionv1.TestProjectWebhookResponse{
		StatusCode:      res.StatusCode,
		ResponseSnippet: res.ResponseSnippet,
		DurationMs:      res.DurationMs,
	}, nil
}

func (s *Service) DeleteProject(ctx context.Context, req *distributionv1.DeleteProjectRequest) (*distributionv1.DeleteProjectResponse, error) {
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	if err := s.uc.DeleteProject(ctx, id, req.GetForce()); err != nil {
		return nil, mapProject(err)
	}
	return &distributionv1.DeleteProjectResponse{ProjectId: req.GetProjectId()}, nil
}

func (s *Service) ListProjectBuilds(ctx context.Context, req *distributionv1.ListProjectBuildsRequest) (*distributionv1.ListProjectBuildsResponse, error) {
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	rows, pages, totalSize, err := s.uc.ListProjectBuilds(
		ctx,
		id,
		req.GetPage(),
		int(cmp.Or(req.GetPageSize(), 20)),
		req.GetQuery(),
		req.GetStatus(),
	)
	if err != nil {
		return nil, mapProject(err)
	}
	tokenNames := s.tokenNamesForBuilds(ctx, rows...)
	builds := make([]*distributionv1.GetBuildResponse, 0, len(rows))
	for _, row := range rows {
		view, url := s.toBuild(row, tokenNames)
		builds = append(builds, &distributionv1.GetBuildResponse{Build: view, InstallUrl: url})
	}
	return &distributionv1.ListProjectBuildsResponse{
		Builds:    builds,
		TotalPage: pages,
		TotalSize: totalSize,
	}, nil
}

func (s *Service) CleanupProjectBuilds(ctx context.Context, req *distributionv1.CleanupProjectBuildsRequest) (*distributionv1.CleanupProjectBuildsResponse, error) {
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	removed, err := s.uc.CleanupBuilds(ctx, id, int(req.GetKeepLatest()))
	if err != nil {
		return nil, mapProject(err)
	}
	return &distributionv1.CleanupProjectBuildsResponse{RemovedCount: removed}, nil
}

func (s *Service) projectWithSummary(ctx context.Context, row *databasev1.Project) *distributionv1.Project {
	summaries, err := s.uc.ProjectSummaries(ctx, []*databasev1.Project{row})
	if err != nil {
		return s.toProject(row, distribution.ProjectSummary{}, nil)
	}
	summary := summaries[row.Id]
	var tokenNames map[int64]string
	if summary.LatestBuild != nil {
		tokenNames = s.tokenNamesForBuilds(ctx, summary.LatestBuild)
	}
	return s.toProject(row, summary, tokenNames)
}

func projectID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, distributionv1.CommonError_COMMON_ERROR_INVALID_PARAMETER
	}
	return id, nil
}

func (s *Service) toProject(row *databasev1.Project, summary distribution.ProjectSummary, tokenNames map[int64]string) *distributionv1.Project {
	slug := row.Slug
	latestView, latestURL := s.toBuild(summary.LatestBuild, tokenNames)
	return &distributionv1.Project{
		Id:                      strconv.FormatInt(row.Id, 10),
		Name:                    row.Name,
		Description:             row.Description,
		Slug:                    slug,
		Platform:                platformOf(row.Platform),
		BundleId:                row.BundleId,
		PasswordProtected:       row.PasswordHash != "",
		MaxBuilds:               int32(row.MaxBuilds),
		WebhookUrl:              row.WebhookUrl,
		WebhookSecretConfigured: row.WebhookSecret != "",
		WebhookFormat:           enums.WebhookFormat.String(row.WebhookFormat),
		ProjectUrl:              s.uc.ProjectURL(slug),
		BuildCount:              summary.BuildCount,
		TotalFileSize:           summary.TotalFileSize,
		TotalDownloads:          summary.TotalDownloads,
		LatestBuild:             latestView,
		LatestInstallUrl:        latestURL,
		CreatedAt:               unixTS(row.CreatedAt),
		UpdatedAt:               unixTS(row.UpdatedAt),
	}
}

func mapProject(err error) error {
	switch {
	case errors.Is(err, distribution.ErrProjectNotFound):
		return distributionv1.ProjectError_PROJECT_ERROR_NOT_FOUND
	case errors.Is(err, distribution.ErrDuplicateProject):
		return distributionv1.ProjectError_PROJECT_ERROR_DUPLICATE
	case errors.Is(err, distribution.ErrDuplicateSlug):
		return distributionv1.ProjectError_PROJECT_ERROR_DUPLICATE_SLUG
	case errors.Is(err, distribution.ErrProjectHasBuilds):
		return distributionv1.ProjectError_PROJECT_ERROR_HAS_BUILDS
	case errors.Is(err, distribution.ErrWebhookFailed):
		return distributionv1.ProjectError_PROJECT_ERROR_WEBHOOK_FAILED
	case errors.Is(err, distribution.ErrInvalidParameter):
		return distributionv1.CommonError_COMMON_ERROR_INVALID_PARAMETER
	default:
		return distributionv1.ProjectError_PROJECT_ERROR_UNSPECIFIED.Join(err)
	}
}
