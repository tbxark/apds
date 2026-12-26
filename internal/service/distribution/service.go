package distribution

import (
	"context"
	"errors"
	"strconv"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/config"
)

// Service implements the generated distribution HTTP servers.
type Service struct {
	uc       *distribution.Usecase
	settings *distributionv1.GetSystemSettingsResponse
}

func NewService(uc *distribution.Usecase, conf config.Distribution) *Service {
	return &Service{uc: uc, settings: systemSettings(conf)}
}

func (s *Service) toBuild(row *databasev1.Build, tokenNames map[int64]string) (*distributionv1.Build, string) {
	if row == nil {
		return nil, ""
	}
	return &distributionv1.Build{
		UploadId:      row.UploadId,
		Platform:      platformOf(row.Platform),
		Status:        statusOf(row.Status),
		AppTitle:      row.AppTitle,
		BundleId:      row.BundleId,
		BundleVersion: row.BundleVersion,
		BuildNumber:   row.BuildNumber,
		ReleaseNotes:  row.ReleaseNotes,
		IconUrl:       s.uc.IconURL(row),
		DownloadCount: row.DownloadCount,
		UploadSource:  distribution.UploadSource(row, tokenNames),
		ProjectId:     strconv.FormatInt(row.ProjectId, 10),
		FileSize:      row.FileSize,
		CreatedAt:     timestamppb.New(time.Unix(row.CreatedAt, 0).UTC()),
		ReadyAt:       unixTS(row.ReadyAt),
	}, s.uc.InstallURL(row)
}

func (s *Service) tokenNamesForBuilds(ctx context.Context, rows ...*databasev1.Build) map[int64]string {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row != nil && row.UploadTokenId != 0 {
			ids = append(ids, row.UploadTokenId)
		}
	}
	names, err := s.uc.ResolveTokenNames(ctx, ids)
	if err != nil {
		return nil
	}
	return names
}

func (s *Service) toUploadProject(row *databasev1.Project) *distributionv1.UploadProject {
	if row == nil {
		return nil
	}
	slug := row.Slug
	return &distributionv1.UploadProject{
		Id:                strconv.FormatInt(row.Id, 10),
		Name:              row.Name,
		Platform:          platformOf(row.Platform),
		BundleId:          row.BundleId,
		Slug:              slug,
		ProjectUrl:        s.uc.ProjectURL(slug),
		PasswordProtected: row.PasswordHash != "",
	}
}

func platformOf(platform databasev1.Platform) distributionv1.Platform {
	switch platform {
	case databasev1.Platform_PLATFORM_IOS:
		return distributionv1.Platform_PLATFORM_IOS
	case databasev1.Platform_PLATFORM_ANDROID:
		return distributionv1.Platform_PLATFORM_ANDROID
	default:
		return distributionv1.Platform_PLATFORM_UNSPECIFIED
	}
}

func statusOf(status databasev1.BuildStatus) distributionv1.BuildStatus {
	switch status {
	case databasev1.BuildStatus_BUILD_STATUS_PENDING:
		return distributionv1.BuildStatus_BUILD_STATUS_PENDING
	case databasev1.BuildStatus_BUILD_STATUS_READY:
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
		return distributionv1.CommonError_COMMON_ERROR_FORBIDDEN
	case errors.Is(err, distribution.ErrProjectNotFound):
		return distributionv1.ProjectError_PROJECT_ERROR_NOT_FOUND
	case errors.Is(err, distribution.ErrPlatformMismatch):
		return distributionv1.BuildError_BUILD_ERROR_PLATFORM_MISMATCH
	case errors.Is(err, distribution.ErrIdentifierMismatch):
		return distributionv1.BuildError_BUILD_ERROR_IDENTIFIER_MISMATCH
	case errors.Is(err, distribution.ErrDuplicateProject):
		return distributionv1.ProjectError_PROJECT_ERROR_DUPLICATE
	case errors.Is(err, distribution.ErrDuplicateSlug):
		return distributionv1.ProjectError_PROJECT_ERROR_DUPLICATE_SLUG
	case errors.Is(err, distribution.ErrInvalidFileType):
		return distributionv1.BuildError_BUILD_ERROR_INVALID_FILE_TYPE
	case errors.Is(err, distribution.ErrInvalidParameter):
		return distributionv1.CommonError_COMMON_ERROR_INVALID_PARAMETER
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
		return distributionv1.CommonError_COMMON_ERROR_STORAGE_FAILURE.Join(err)
	}
}
