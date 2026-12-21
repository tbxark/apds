// Package backup copies an APDS data directory: a consistent SQLite snapshot
// and the stored packages, in a form the server can be restored from.
package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tbxark/apds/internal/pkg/database"
)

const (
	// DatabaseFile and UploadsDir are the names inside a backup directory.
	DatabaseFile = "apds.db"
	UploadsDir   = "uploads"
	// ManifestFile marks a directory as an APDS backup, so that a later run
	// may reuse it and an unrelated directory is never written into.
	ManifestFile = "apds-backup.json"
)

// Options says what to back up and where to put it.
type Options struct {
	DatabasePath string
	StorageRoot  string
	Dest         string
	Version      string // recorded in the manifest
	// LinkFrom is an earlier backup directory. A package that is there with
	// the same size is hard-linked instead of copied: packages never change
	// once stored, so snapshots can share them and each stays complete.
	LinkFrom string
}

// Result summarizes one run.
type Result struct {
	DatabaseBytes int64
	FilesCopied   int
	FilesSkipped  int // already in Dest with the same size
	FilesLinked   int // hard-linked from LinkFrom
	BytesCopied   int64
	ReadyKeys     int // files the snapshot's published builds need
}

// Manifest is the content of ManifestFile.
type Manifest struct {
	CreatedAt string `json:"created_at"`
	Version   string `json:"version"`
	Complete  bool   `json:"complete"`
}

// MissingError reports files that published builds in the snapshot need but
// that are not in the backup, so restoring it would leave those builds broken.
type MissingError struct {
	Keys []string
}

func (e *MissingError) Error() string {
	shown := e.Keys
	if len(shown) > 5 {
		shown = shown[:5]
	}
	more := ""
	if len(e.Keys) > len(shown) {
		more = fmt.Sprintf(" and %d more", len(e.Keys)-len(shown))
	}
	return fmt.Sprintf("%d file(s) of published builds are missing from the backup: %s%s", len(e.Keys), strings.Join(shown, ", "), more)
}

// Run takes the snapshot first and then copies the files, so a build that
// finishes during the copy is at worst an extra file and never a row without
// one. A build deleted during the run can still leave a gap; Run checks for
// that last and returns *MissingError. Packages never change once stored, so
// running again into the same Dest copies only what is new.
//
// The new snapshot replaces Dest's database only after every file it needs is
// in place. A run that fails into an earlier backup therefore leaves that
// backup's database, and the files it needs, as they were.
func Run(ctx context.Context, opts Options) (Result, error) {
	var result Result
	dbPath, root, dest, err := resolve(opts)
	if err != nil {
		return result, err
	}
	if err := prepare(dest); err != nil {
		return result, err
	}
	// A new directory gets an incomplete manifest at once, so a rerun after a
	// failure recognizes it. An earlier backup keeps its manifest until this
	// run has replaced its database.
	if _, err := os.Stat(filepath.Join(dest, ManifestFile)); errors.Is(err, fs.ErrNotExist) {
		if err := writeManifest(dest, Manifest{CreatedAt: time.Now().UTC().Format(time.RFC3339), Version: opts.Version}); err != nil {
			return result, err
		}
	}

	snapshot := filepath.Join(dest, DatabaseFile)
	staging := snapshot + ".partial"
	_ = os.Remove(staging)
	defer func() { _ = os.Remove(staging) }() // a no-op once renamed
	if err := database.Snapshot(ctx, dbPath, staging); err != nil {
		return result, err
	}
	// VACUUM INTO creates the file with the default mode; the database holds
	// password hashes and webhook secrets.
	if err := os.Chmod(staging, 0o600); err != nil {
		return result, err
	}
	if info, err := os.Stat(staging); err == nil {
		result.DatabaseBytes = info.Size()
	}

	linkFrom := ""
	if opts.LinkFrom != "" {
		linkFrom = filepath.Join(opts.LinkFrom, UploadsDir)
	}
	if err := copyFiles(ctx, root, filepath.Join(dest, UploadsDir), linkFrom, &result); err != nil {
		return result, err
	}

	keys, err := database.StoredKeys(ctx, staging)
	if err != nil {
		return result, err
	}
	result.ReadyKeys = len(keys)
	var missing []string
	for _, key := range keys {
		if _, err := os.Stat(filepath.Join(dest, UploadsDir, filepath.FromSlash(key))); err != nil {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return result, &MissingError{Keys: missing}
	}
	if err := os.Rename(staging, snapshot); err != nil {
		return result, err
	}
	return result, writeManifest(dest, Manifest{CreatedAt: time.Now().UTC().Format(time.RFC3339), Version: opts.Version, Complete: true})
}

func resolve(opts Options) (dbPath, root, dest string, err error) {
	if opts.DatabasePath == "" || opts.StorageRoot == "" || opts.Dest == "" {
		return "", "", "", errors.New("database path, storage root and destination are all required")
	}
	if dbPath, err = filepath.Abs(opts.DatabasePath); err != nil {
		return
	}
	if root, err = filepath.Abs(opts.StorageRoot); err != nil {
		return
	}
	if dest, err = filepath.Abs(opts.Dest); err != nil {
		return
	}
	if _, statErr := os.Stat(dbPath); statErr != nil {
		return "", "", "", fmt.Errorf("database: %w", statErr)
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		return "", "", "", fmt.Errorf("storage root %s is not a directory", root)
	}
	if within(root, dest) || within(dest, root) {
		return "", "", "", fmt.Errorf("destination %s and the storage root %s must not contain one another", dest, root)
	}
	if within(dest, dbPath) {
		return "", "", "", fmt.Errorf("destination %s must not contain the database %s", dest, dbPath)
	}
	return dbPath, root, dest, nil
}

// within reports whether path is dir or lies below it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// prepare creates dest, or accepts an existing one only if it is empty or an
// earlier backup.
func prepare(dest string) error {
	entries, err := os.ReadDir(dest)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.MkdirAll(dest, 0o700)
	case err != nil:
		return err
	case len(entries) == 0:
		return nil
	}
	if _, err := os.Stat(filepath.Join(dest, ManifestFile)); err != nil {
		return fmt.Errorf("%s is not empty and is not an APDS backup; choose a new directory", dest)
	}
	return nil
}

func writeManifest(dest string, m Manifest) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dest, ManifestFile), append(raw, '\n'))
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".partial"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func copyFiles(ctx context.Context, from, to, linkFrom string, result *Result) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil // deleted while we walk
			}
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return nil // symlinks and devices are never part of the store
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if existing, err := os.Stat(target); err == nil && existing.Size() == info.Size() {
			result.FilesSkipped++
			return nil
		}
		if linkFrom != "" {
			// Falls back to a copy when the link fails, for example across
			// file systems.
			earlier := filepath.Join(linkFrom, rel)
			if prev, err := os.Stat(earlier); err == nil && prev.Size() == info.Size() && os.Link(earlier, target) == nil {
				result.FilesLinked++
				return nil
			}
		}
		n, err := copyFile(path, target)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		result.FilesCopied++
		result.BytesCopied += n
		return nil
	})
}

func copyFile(from, to string) (int64, error) {
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer func() { _ = in.Close() }()
	tmp := to + ".partial"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	return n, os.Rename(tmp, to)
}
