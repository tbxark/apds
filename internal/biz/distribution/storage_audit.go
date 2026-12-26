package distribution

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/go-sphere/sphere/log"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/pkg/database/db/build"
	"github.com/tbxark/apds/internal/pkg/database/db/stagedupload"
)

const (
	// orphanGrace keeps recent files out of the audit. A package or icon is
	// written before the row that names it is updated, and a temporary file
	// exists while an upload is still arriving; both are younger than this.
	orphanGrace = time.Hour
	// maxReportedMissing caps the upload IDs returned for builds without a file.
	maxReportedMissing = 100
)

// storedFileKey matches the files APDS itself writes: builds/<upload id>/<name>.
var storedFileKey = regexp.MustCompile(`^builds/([0-9A-Fa-f-]{36})/[^/]+$`)

// StoredFile is a file in the package store.
type StoredFile struct {
	Key  string
	Size int64
}

// StorageAudit compares the package store with the database.
type StorageAudit struct {
	ScannedFiles int64
	ScannedBytes int64
	// Orphans are files under builds/<upload id>/ that no build or staged
	// upload refers to and that are older than orphanGrace.
	Orphans     []StoredFile
	OrphanBytes int64
	// Unrecognized counts files outside that layout. They are reported, never removed.
	Unrecognized int64
	// Missing are published builds whose package file is gone; MissingTotal
	// counts all of them and Missing lists the first maxReportedMissing.
	Missing      []string
	MissingTotal int64
}

// Clean reports whether the audit found nothing to act on.
func (a StorageAudit) Clean() bool {
	return len(a.Orphans) == 0 && a.MissingTotal == 0
}

// AuditStorage scans the package store and compares it with the database. It
// changes nothing. Administrators only.
func (u *Usecase) AuditStorage(ctx context.Context) (StorageAudit, error) {
	if !RequestUploadActor(ctx).Admin {
		return StorageAudit{}, ErrForbidden
	}
	return u.auditStorage(ctx)
}

// RemoveOrphans deletes the files AuditStorage lists as orphans, and the empty
// upload directories they leave, and returns how many files and bytes went.
// Each file is checked again under its upload's lock, so a file that gained a
// row since the scan is kept. Administrators only.
func (u *Usecase) RemoveOrphans(ctx context.Context) (files, bytes int64, err error) {
	if !RequestUploadActor(ctx).Admin {
		return 0, 0, ErrForbidden
	}
	audit, err := u.auditStorage(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, orphan := range audit.Orphans {
		if err := ctx.Err(); err != nil {
			return files, bytes, err
		}
		removed, err := u.removeOrphan(ctx, orphan)
		if err != nil {
			log.Warn("orphan file removal failed", log.String("key", orphan.Key), log.Err(err))
			continue
		}
		if removed {
			files++
			bytes += orphan.Size
		}
	}
	u.removeEmptyUploadDirs()
	log.Info("orphan files removed", log.Int64("files", files), log.Int64("bytes", bytes))
	return files, bytes, nil
}

// ReportStorage logs a warning when the store and the database disagree. The
// periodic sweep calls it; nothing is removed.
func (u *Usecase) ReportStorage(ctx context.Context) {
	audit, err := u.auditStorage(ctx)
	if err != nil {
		log.Warn("storage audit failed", log.Err(err))
		return
	}
	if audit.Clean() {
		return
	}
	log.Warn("storage and database disagree; review it in the console settings",
		log.Int("orphan_files", len(audit.Orphans)),
		log.Int64("orphan_bytes", audit.OrphanBytes),
		log.Int64("missing_builds", audit.MissingTotal),
	)
}

func (u *Usecase) auditStorage(ctx context.Context) (StorageAudit, error) {
	var audit StorageAudit
	referenced, err := u.referencedKeys(ctx)
	if err != nil {
		return audit, err
	}
	cutoff := time.Now().Add(-orphanGrace)
	err = filepath.WalkDir(u.store.root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(u.store.root, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		audit.ScannedFiles++
		audit.ScannedBytes += info.Size()
		switch {
		case !storedFileKey.MatchString(key):
			audit.Unrecognized++
		case !referenced[key] && info.ModTime().Before(cutoff):
			audit.Orphans = append(audit.Orphans, StoredFile{Key: key, Size: info.Size()})
			audit.OrphanBytes += info.Size()
		}
		return nil
	})
	if err != nil {
		return audit, err
	}

	ready, err := u.db.Build.Query().Where(build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_READY)).
		Select(build.FieldUploadId, build.FieldStorageKey).All(ctx)
	if err != nil {
		return audit, err
	}
	for _, row := range ready {
		if _, err := os.Stat(filepath.Join(u.store.root, filepath.FromSlash(row.StorageKey))); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		audit.MissingTotal++
		if len(audit.Missing) < maxReportedMissing {
			audit.Missing = append(audit.Missing, row.UploadId)
		}
	}
	return audit, nil
}

// referencedKeys returns every storage and icon key a build or staged upload names.
func (u *Usecase) referencedKeys(ctx context.Context) (map[string]bool, error) {
	keys := make(map[string]bool)
	builds, err := u.db.Build.Query().Select(build.FieldStorageKey, build.FieldIconKey).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range builds {
		keys[row.StorageKey] = true
		if row.IconKey != "" {
			keys[row.IconKey] = true
		}
	}
	staged, err := u.db.StagedUpload.Query().Select(stagedupload.FieldStorageKey, stagedupload.FieldIconKey).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range staged {
		keys[row.StorageKey] = true
		if row.IconKey != "" {
			keys[row.IconKey] = true
		}
	}
	return keys, nil
}

func (u *Usecase) removeOrphan(ctx context.Context, orphan StoredFile) (bool, error) {
	match := storedFileKey.FindStringSubmatch(orphan.Key)
	if match == nil {
		return false, nil
	}
	defer u.store.lock(match[1])()

	referenced, err := u.keyReferenced(ctx, orphan.Key)
	if err != nil || referenced {
		return false, err
	}
	info, err := os.Stat(filepath.Join(u.store.root, filepath.FromSlash(orphan.Key)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.ModTime().After(time.Now().Add(-orphanGrace)) {
		return false, nil
	}
	if err := u.store.DeleteFile(ctx, orphan.Key); err != nil {
		return false, err
	}
	return true, nil
}

func (u *Usecase) keyReferenced(ctx context.Context, key string) (bool, error) {
	inBuilds, err := u.db.Build.Query().Where(build.Or(build.StorageKeyEQ(key), build.IconKeyEQ(key))).Exist(ctx)
	if err != nil || inBuilds {
		return inBuilds, err
	}
	return u.db.StagedUpload.Query().Where(stagedupload.Or(stagedupload.StorageKeyEQ(key), stagedupload.IconKeyEQ(key))).Exist(ctx)
}

// removeEmptyUploadDirs removes builds/<upload id>/ directories with nothing in
// them, which os.Remove refuses to do for a directory that has content.
func (u *Usecase) removeEmptyUploadDirs() {
	parent := filepath.Join(u.store.root, "builds")
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-orphanGrace)
	for _, entry := range entries {
		if !entry.IsDir() || !storedFileKey.MatchString("builds/"+entry.Name()+"/x") {
			continue
		}
		if info, err := entry.Info(); err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(parent, entry.Name()))
	}
}
