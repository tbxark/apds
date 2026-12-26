package distribution

import (
	"context"
	"time"

	"github.com/go-sphere/protent"
	"github.com/go-sphere/sphere/log"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/pkg/database/db/adminsession"
	"github.com/tbxark/apds/internal/pkg/database/db/build"
	"github.com/tbxark/apds/internal/pkg/database/db/stagedupload"
)

type SweepResult struct {
	RemovedPendingBuilds   int64
	RemovedExpiredSessions int64
}

// Sweep removes pending builds older than the configured TTL and expired admin sessions.
func (u *Usecase) Sweep(ctx context.Context) SweepResult {
	u.warnIfDiskLow()
	var result SweepResult
	cutoff := time.Now().Add(-time.Duration(u.conf.Sweep.PendingTTLSeconds) * time.Second).Unix()
	var lastID int64
	for ctx.Err() == nil {
		rows, err := u.db.Build.Query().
			Where(build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_PENDING), build.CreatedAtLT(cutoff), build.IdGT(lastID)).
			Order(build.ById()).
			Limit(100).
			Select(build.FieldId, build.FieldUploadId).
			All(ctx)
		if err != nil {
			log.Error("pending sweep query failed", log.Err(err))
			break
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			if ctx.Err() != nil {
				break
			}
			removed, err := u.sweepBuild(ctx, row, cutoff)
			if err != nil {
				log.Warn("pending build cleanup failed", log.String("upload_id", row.UploadId), log.Err(err))
				continue
			}
			if removed {
				result.RemovedPendingBuilds++
			}
		}
		lastID = rows[len(rows)-1].Id
	}
	var lastStagedID int64
	for ctx.Err() == nil {
		rows, err := u.db.StagedUpload.Query().
			Where(stagedupload.CreatedAtLT(cutoff), stagedupload.IdGT(lastStagedID)).
			Order(stagedupload.ById()).
			Limit(100).
			Select(stagedupload.FieldId, stagedupload.FieldUploadId).
			All(ctx)
		if err != nil {
			log.Error("staged upload sweep query failed", log.Err(err))
			break
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			if ctx.Err() != nil {
				break
			}
			removed, err := u.sweepStagedUpload(ctx, row, cutoff)
			if err != nil {
				log.Warn("staged upload cleanup failed", log.String("upload_id", row.UploadId), log.Err(err))
				continue
			}
			if removed {
				result.RemovedPendingBuilds++
			}
		}
		lastStagedID = rows[len(rows)-1].Id
	}
	if ctx.Err() == nil {
		deleted, err := u.db.AdminSession.Delete().
			Where(adminsession.ExpiresAtLTE(time.Now().Unix())).
			Exec(ctx)
		if err != nil {
			log.Warn("expired admin session cleanup failed", log.Err(err))
		} else {
			result.RemovedExpiredSessions = int64(deleted)
		}
	}
	return result
}

func (u *Usecase) sweepBuild(ctx context.Context, candidate *databasev1.Build, cutoff int64) (bool, error) {
	defer u.store.lock(candidate.UploadId)()

	row, err := u.db.Build.Query().
		Where(build.IdEQ(candidate.Id), build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_PENDING), build.CreatedAtLT(cutoff)).
		Only(ctx)
	if protent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := u.deleteBuild(ctx, row); err != nil {
		return false, err
	}
	return true, nil
}

func (u *Usecase) sweepStagedUpload(ctx context.Context, candidate *databasev1.StagedUpload, cutoff int64) (bool, error) {
	defer u.store.lock(candidate.UploadId)()

	row, err := u.db.StagedUpload.Query().
		Where(stagedupload.IdEQ(candidate.Id), stagedupload.CreatedAtLT(cutoff)).
		Only(ctx)
	if protent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := u.deleteStagedUpload(ctx, row); err != nil {
		return false, err
	}
	return true, nil
}
