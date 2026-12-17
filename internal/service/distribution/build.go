package distribution

import (
	"context"

	"github.com/go-sphere/sphere/log"
	"google.golang.org/protobuf/types/known/timestamppb"

	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/pkg/apppackage"
)

var _ distributionv1.BuildServiceHTTPServer = (*Service)(nil)

func (s *Service) CreateBuildUpload(ctx context.Context, req *distributionv1.CreateBuildUploadRequest) (*distributionv1.CreateBuildUploadResponse, error) {
	var id int64
	if req.GetProjectId() != "" {
		var err error
		id, err = projectID(req.GetProjectId())
		if err != nil {
			return nil, distributionv1.BuildError_BUILD_ERROR_INVALID_PARAMETER
		}
	}
	grant, err := s.uc.CreateUpload(ctx, id, req.GetFileName())
	if err != nil {
		return nil, mapBuild(err)
	}
	return &distributionv1.CreateBuildUploadResponse{
		UploadId:     grant.UploadID,
		UploadUrl:    grant.UploadURL,
		UploadMethod: grant.UploadMethod,
		ExpiresAt:    timestamppb.New(grant.ExpiresAt),
		MaxBytes:     grant.MaxBytes,
	}, nil
}

func (s *Service) InspectBuildUpload(ctx context.Context, req *distributionv1.InspectBuildUploadRequest) (*distributionv1.InspectBuildUploadResponse, error) {
	res, err := s.uc.InspectStagedUpload(ctx, req.GetUploadId())
	if err != nil {
		return nil, mapBuild(err)
	}
	return &distributionv1.InspectBuildUploadResponse{
		UploadId: res.UploadID,
		Package: &distributionv1.PackagePreview{
			Platform:      platformOf(buildPlatformFromStaged(res.Platform)),
			AppTitle:      res.AppTitle,
			BundleId:      res.BundleID,
			BundleVersion: res.BundleVersion,
			BuildNumber:   res.BuildNumber,
			FileSize:      res.FileSize,
			IconDataUrl:   res.IconDataURL,
			Provision:     toProvision(res.Provision),
		},
		MatchedProject: s.toUploadProject(res.MatchedProject),
		SuggestedSlug:  res.SuggestedSlug,
	}, nil
}

func (s *Service) FinalizeBuildUpload(ctx context.Context, req *distributionv1.FinalizeBuildUploadRequest) (*distributionv1.FinalizeBuildUploadResponse, error) {
	opts := distribution.FinalizeOptions{
		ReleaseNotes:     req.GetReleaseNotes(),
		ExpectNewProject: req.GetExpectNewProject(),
	}
	if cp := req.GetCreateProject(); cp != nil {
		opts.CreateProject = &distribution.QuickCreateProjectOptions{
			Name:     cp.GetName(),
			Slug:     cp.GetSlug(),
			Password: cp.GetPassword(),
		}
	}
	res, err := s.uc.Finalize(ctx, req.GetUploadId(), opts)
	if err != nil {
		return nil, mapBuild(err)
	}
	view, installURL := s.toBuild(res.Build, s.tokenNamesForBuilds(ctx, res.Build))
	return &distributionv1.FinalizeBuildUploadResponse{
		Build:          view,
		InstallUrl:     installURL,
		Project:        s.toUploadProject(res.Project),
		ProjectCreated: res.ProjectCreated,
	}, nil
}

func (s *Service) CancelBuildUpload(ctx context.Context, req *distributionv1.CancelBuildUploadRequest) (*distributionv1.CancelBuildUploadResponse, error) {
	if err := s.uc.CancelStagedUpload(ctx, req.GetUploadId()); err != nil {
		return nil, mapBuild(err)
	}
	return &distributionv1.CancelBuildUploadResponse{UploadId: req.GetUploadId()}, nil
}

func (s *Service) GetBuild(ctx context.Context, req *distributionv1.GetBuildRequest) (*distributionv1.GetBuildResponse, error) {
	row, err := s.uc.Get(ctx, req.GetUploadId())
	if err != nil {
		return nil, mapBuild(err)
	}
	view, installURL := s.toBuild(row, s.tokenNamesForBuilds(ctx, row))
	return &distributionv1.GetBuildResponse{Build: view, InstallUrl: installURL}, nil
}

func (s *Service) GetBuildProvision(ctx context.Context, req *distributionv1.GetBuildProvisionRequest) (*distributionv1.GetBuildProvisionResponse, error) {
	provision, err := s.uc.Provision(ctx, req.GetUploadId())
	if err != nil {
		return nil, mapBuild(err)
	}
	return &distributionv1.GetBuildProvisionResponse{Provision: toProvision(provision)}, nil
}

func toProvision(p apppackage.Provision) *distributionv1.ProvisionProfile {
	if !p.Present() {
		return nil
	}
	return &distributionv1.ProvisionProfile{
		Name:      p.Name,
		Type:      p.Type,
		TeamName:  p.TeamName,
		ExpiresAt: unixTS(p.ExpiresAt),
		Devices:   p.Devices,
	}
}

func (s *Service) UpdateBuild(ctx context.Context, req *distributionv1.UpdateBuildRequest) (*distributionv1.UpdateBuildResponse, error) {
	row, err := s.uc.UpdateBuild(ctx, req.GetUploadId(), req.GetReleaseNotes())
	if err != nil {
		return nil, mapBuild(err)
	}
	view, installURL := s.toBuild(row, s.tokenNamesForBuilds(ctx, row))
	return &distributionv1.UpdateBuildResponse{Build: view, InstallUrl: installURL}, nil
}

func (s *Service) DeleteBuild(ctx context.Context, req *distributionv1.DeleteBuildRequest) (*distributionv1.DeleteBuildResponse, error) {
	if err := s.uc.Delete(ctx, req.GetUploadId()); err != nil {
		return nil, mapBuild(err)
	}
	return &distributionv1.DeleteBuildResponse{UploadId: req.GetUploadId()}, nil
}

func (s *Service) BatchDeleteBuilds(ctx context.Context, req *distributionv1.BatchDeleteBuildsRequest) (*distributionv1.BatchDeleteBuildsResponse, error) {
	deleted, err := s.uc.BatchDelete(ctx, req.GetUploadIds())
	if err != nil {
		if len(deleted) == 0 {
			return nil, mapBuild(err)
		}
		// Report the builds that were removed; the caller compares against its request.
		log.Warn("batch delete partially failed", log.Int("deleted", len(deleted)), log.Err(err))
	}
	return &distributionv1.BatchDeleteBuildsResponse{DeletedUploadIds: deleted}, nil
}
