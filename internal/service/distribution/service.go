package distribution

import (
	"context"
	"errors"
	"strconv"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/stagedupload"
)

// Service implements the generated distribution HTTP servers.
type Service struct {
	uc       *distribution.Usecase
	settings *distributionv1.GetSystemSettingsResponse
}

func NewService(uc *distribution.Usecase, conf config.Distribution) *Service {
	return &Service{uc: uc, settings: systemSettings(conf)}
}

func (s *Service) toBuild(row *ent.Build, tokenNames map[int64]string) (*distributionv1.Build, string) {
	if row == nil {
		return nil, ""
	}
	return &distributionv1.Build{
		UploadId:      row.UploadID,
		Platform:      platformOf(row.Platform),
		Status:        statusOf(row.Status),
		AppTitle:      row.AppTitle,
		BundleId:      row.BundleID,
		BundleVersion: row.BundleVersion,
		BuildNumber:   row.BuildNumber,
		ReleaseNotes:  row.ReleaseNotes,
		IconUrl:       s.uc.IconURL(row),
		DownloadCount: row.DownloadCount,
		UploadSource:  distribution.UploadSource(row, tokenNames),
		ProjectId:     strconv.FormatInt(row.ProjectID, 10),
		FileSize:      row.FileSize,
		CreatedAt:     timestamppb.New(time.Unix(row.CreatedAt, 0).UTC()),
		ReadyAt:       unixTS(row.ReadyAt),
	}, s.uc.InstallURL(row)
}

func (s *Service) tokenNamesForBuilds(ctx context.Context, rows ...*ent.Build) map[int64]string {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row != nil && row.UploadTokenID != 0 {
			ids = append(ids, row.UploadTokenID)
		}
	}
	names, err := s.uc.ResolveTokenNames(ctx, ids)
	if err != nil {
		return nil
	}
	return names
}

func buildPlatformFromStaged(platform stagedupload.Platform) build.Platform {
	return build.Platform(platform)
}

func (s *Service) toUploadProject(row *ent.Project) *distributionv1.UploadProject {
	if row == nil {
		return nil
	}
	slug := row.Slug
	return &distributionv1.UploadProject{
		Id:                strconv.FormatInt(row.ID, 10),
		Name:              row.Name,
		Platform:          platformOf(build.Platform(row.Platform)),
		BundleId:          row.BundleID,
		Slug:              slug,
		ProjectUrl:        s.uc.ProjectURL(slug),
		PasswordProtected: row.PasswordHash != "",
	}
}

func platformOf(platform build.Platform) distributionv1.Platform {
	switch platform {
	case build.PlatformIos:
		return distributionv1.Platform_PLATFORM_IOS
	case build.PlatformAndroid:
		return distributionv1.Platform_PLATFORM_ANDROID
	default:
		return distributionv1.Platform_PLATFORM_UNSPECIFIED
	}
}

func statusOf(status build.Status) distributionv1.BuildStatus {
	switch status {
	case build.StatusPending:
		return distributionv1.BuildStatus_BUILD_STATUS_PENDING
	case build.StatusReady:
		return distributionv1.BuildStatus_BUILD_STATUS_READY
	default:
		return distributionv1.BuildStatus_BUILD_STATUS_UNSPECIFIED
	}
}

func unixTS(sec int64) *timestamppb.Timestamp {
	if sec == 0 {
		return nil
	}
	return timestamppb.New(time.Unix(sec, 0).UTC())
}

func mapBuild(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, distribution.ErrBuildNotFound):
		return distributionv1.BuildError_BUILD_ERROR_NOT_FOUND
	case errors.Is(err, distribution.ErrForbidden):
		return distributionv1.BuildError_BUILD_ERROR_FORBIDDEN
	case errors.Is(err, distribution.ErrProjectNotFound):
		return distributionv1.BuildError_BUILD_ERROR_PROJECT_NOT_FOUND
	case errors.Is(err, distribution.ErrPlatformMismatch):
		return distributionv1.BuildError_BUILD_ERROR_PLATFORM_MISMATCH
	case errors.Is(err, distribution.ErrIdentifierMismatch):
		return distributionv1.BuildError_BUILD_ERROR_IDENTIFIER_MISMATCH
	case errors.Is(err, distribution.ErrDuplicateProject):
		return distributionv1.BuildError_BUILD_ERROR_PROJECT_ALREADY_EXISTS
	case errors.Is(err, distribution.ErrDuplicateSlug):
		return distributionv1.BuildError_BUILD_ERROR_DUPLICATE_SLUG
	case errors.Is(err, distribution.ErrInvalidFileType):
		return distributionv1.BuildError_BUILD_ERROR_INVALID_FILE_TYPE
	case errors.Is(err, distribution.ErrInvalidParameter):
		return distributionv1.BuildError_BUILD_ERROR_INVALID_PARAMETER
	case errors.Is(err, distribution.ErrInvalidPackage):
		return distributionv1.BuildError_BUILD_ERROR_INVALID_PACKAGE.Join(err)
	case errors.Is(err, distribution.ErrUploadNotReady):
		return distributionv1.BuildError_BUILD_ERROR_UPLOAD_NOT_READY
	case errors.Is(err, distribution.ErrUploadExpired):
		return distributionv1.BuildError_BUILD_ERROR_UPLOAD_EXPIRED
	case errors.Is(err, distribution.ErrTooLarge):
		return distributionv1.BuildError_BUILD_ERROR_TOO_LARGE
	case errors.Is(err, distribution.ErrTooManyUploads):
		return distributionv1.BuildError_BUILD_ERROR_TOO_MANY_UPLOADS
	default:
		return distributionv1.BuildError_BUILD_ERROR_STORAGE_FAILURE.Join(err)
	}
}
