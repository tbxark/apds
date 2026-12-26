package distribution

import (
	"context"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/pkg/database/db/build"
)

// checkPendingQuota refuses a new upload authorization while too many are
// waiting to be finalized: tokenID's own uploads against the per-token limit
// (skipped for the administrator, whose tokenID is 0) and every pending build
// and staged upload against the total. Callers hold u.pendingMu from this
// check until the new row is inserted.
func (u *Usecase) checkPendingQuota(ctx context.Context, tokenID int64) error {
	limits := u.conf.Upload
	if tokenID != 0 {
		own, err := u.db.Build.Query().
			Where(build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_PENDING), build.UploadTokenIdEQ(tokenID)).
			Count(ctx)
		if err != nil {
			return err
		}
		if own >= limits.PendingPerToken() {
			return ErrTooManyUploads
		}
	}
	builds, err := u.db.Build.Query().Where(build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_PENDING)).Count(ctx)
	if err != nil {
		return err
	}
	staged, err := u.db.StagedUpload.Query().Count(ctx)
	if err != nil {
		return err
	}
	if builds+staged >= limits.PendingTotal() {
		return ErrTooManyUploads
	}
	return nil
}
