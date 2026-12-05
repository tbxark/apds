package distribution

import (
	"context"
	"time"

	"github.com/go-sphere/sphere/log"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/adminsession"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/stagedupload"
)

type SweepResult struct {
	RemovedPendingBuilds   int64
	RemovedExpiredSessions int64
}

// Sweep removes pending builds older than the configured TTL and expired admin sessions.
func (u *Usecase) Sweep(ctx context.Context) SweepResult {
	var result SweepResult
	cutoff := time.Now().Add(-time.Duration(u.conf.Sweep.PendingTTLSeconds) * time.Second).Unix()
	var lastID int64
	for ctx.Err() == nil {
		rows, err := u.db.Build.Query().
			Where(build.StatusEQ(build.StatusPending), build.CreatedAtLT(cutoff), build.IDGT(lastID)).
			Order(build.ByID()).
			Limit(100).
			Select(build.FieldID, build.FieldUploadID).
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
				log.Warn("pending build cleanup failed", log.String("upload_id", row.UploadID), log.Err(err))
				continue
			}
			if removed {
				result.RemovedPendingBuilds++
			}
		}
		lastID = rows[len(rows)-1].ID
	}
	var lastStagedID int64
	for ctx.Err() == nil {
		rows, err := u.db.StagedUpload.Query().
			Where(stagedupload.CreatedAtLT(cutoff), stagedupload.IDGT(lastStagedID)).
			Order(stagedupload.ByID()).
			Limit(100).
			Select(stagedupload.FieldID, stagedupload.FieldUploadID).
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
				log.Warn("staged upload cleanup failed", log.String("upload_id", row.UploadID), log.Err(err))
				continue
			}
			if removed {
				result.RemovedPendingBuilds++
			}
		}
		lastStagedID = rows[len(rows)-1].ID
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

func (u *Usecase) sweepBuild(ctx context.Context, candidate *ent.Build, cutoff int64) (bool, error) {
	lock := u.store.lock(candidate.UploadID)
	lock.Lock()
	defer lock.Unlock()

	row, err := u.db.Build.Query().
		Where(build.IDEQ(candidate.ID), build.StatusEQ(build.StatusPending), build.CreatedAtLT(cutoff)).
		Only(ctx)
	if ent.IsNotFound(err) {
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

func (u *Usecase) sweepStagedUpload(ctx context.Context, candidate *ent.StagedUpload, cutoff int64) (bool, error) {
	lock := u.store.lock(candidate.UploadID)
	lock.Lock()
	defer lock.Unlock()

	row, err := u.db.StagedUpload.Query().
		Where(stagedupload.IDEQ(candidate.ID), stagedupload.CreatedAtLT(cutoff)).
		Only(ctx)
	if ent.IsNotFound(err) {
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
