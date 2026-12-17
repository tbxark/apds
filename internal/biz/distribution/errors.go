package distribution

import "errors"

var (
	ErrProjectNotFound    = errors.New("project not found")
	ErrDuplicateProject   = errors.New("duplicate project")
	ErrDuplicateSlug      = errors.New("duplicate project slug")
	ErrProjectHasBuilds   = errors.New("project has builds")
	ErrWebhookFailed      = errors.New("webhook delivery failed")
	ErrForbidden          = errors.New("forbidden")
	ErrPlatformMismatch   = errors.New("project platform mismatch")
	ErrIdentifierMismatch = errors.New("project identifier mismatch")
	ErrBuildNotFound      = errors.New("build not found")
	ErrTokenNotFound      = errors.New("token not found")
	ErrInvalidFileType    = errors.New("invalid file type")
	ErrInvalidPackage     = errors.New("invalid package")
	ErrUploadNotReady     = errors.New("upload not ready")
	ErrUploadExpired      = errors.New("upload expired")
	ErrTooLarge           = errors.New("upload too large")
	ErrTooManyUploads     = errors.New("too many pending uploads")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrInvalidParameter   = errors.New("invalid parameter")
)
