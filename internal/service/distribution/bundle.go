package distribution

import (
	"context"
	"errors"

	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
)

var _ distributionv1.BundleServiceHTTPServer = (*Service)(nil)

func (s *Service) GetLatestBuildByBundle(ctx context.Context, req *distributionv1.GetLatestBuildByBundleRequest) (*distributionv1.GetLatestBuildByBundleResponse, error) {
	row, err := s.uc.Latest(ctx, req.GetBundleId(), build.Platform(req.GetPlatform()))
	if errors.Is(err, distribution.ErrBundleNotFound) {
		return nil, distributionv1.BundleError_BUNDLE_ERROR_NOT_FOUND
	}
	if err != nil {
		return nil, distributionv1.BundleError_BUNDLE_ERROR_UNSPECIFIED.Join(err)
	}
	view, installURL := s.toBuild(row, s.tokenNamesForBuilds(ctx, row))
	return &distributionv1.GetLatestBuildByBundleResponse{Build: view, InstallUrl: installURL}, nil
}
