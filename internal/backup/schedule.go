package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/go-sphere/sphere/log"
)

const (
	snapshotPrefix = "apds-"
	snapshotLayout = "20060102T150405Z"
	// firstRunDelay leaves the server time to start before an overdue backup.
	firstRunDelay = time.Minute
)

// Schedule takes a backup into a new directory under Dir every Interval and
// keeps the newest Keep complete ones. Each snapshot is a full backup that
// "server backup" could have written, so restoring one needs nothing else.
type Schedule struct {
	Dir          string
	Interval     time.Duration
	Keep         int
	DatabasePath string
	StorageRoot  string
	Version      string
	Now          func() time.Time // for tests; time.Now when nil
}

type snapshot struct {
	path     string
	at       time.Time
	complete bool
}

func (s Schedule) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// snapshots lists the snapshot directories under Dir, oldest first.
func (s Schedule) snapshots() ([]snapshot, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []snapshot
	for _, entry := range entries {
		stamp, ok := strings.CutPrefix(entry.Name(), snapshotPrefix)
		if !entry.IsDir() || !ok {
			continue
		}
		at, err := time.Parse(snapshotLayout, stamp)
		if err != nil {
			continue
		}
		path := filepath.Join(s.Dir, entry.Name())
		out = append(out, snapshot{path: path, at: at, complete: isComplete(path)})
	}
	slices.SortFunc(out, func(a, b snapshot) int { return a.at.Compare(b.at) })
	return out, nil
}

func isComplete(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return false
	}
	var m Manifest
	return json.Unmarshal(raw, &m) == nil && m.Complete
}

func newestComplete(snaps []snapshot) (snapshot, bool) {
	for i := len(snaps) - 1; i >= 0; i-- {
		if snaps[i].complete {
			return snaps[i], true
		}
	}
	return snapshot{}, false
}

// RunOnce takes a new snapshot, hard-linking packages the newest complete
// snapshot already holds, and then prunes. It returns the new directory.
func (s Schedule) RunOnce(ctx context.Context) (string, Result, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", Result{}, err
	}
	snaps, err := s.snapshots()
	if err != nil {
		return "", Result{}, err
	}
	opts := Options{
		DatabasePath: s.DatabasePath,
		StorageRoot:  s.StorageRoot,
		Dest:         filepath.Join(s.Dir, snapshotPrefix+s.now().Format(snapshotLayout)),
		Version:      s.Version,
	}
	if prev, ok := newestComplete(snaps); ok && prev.path != opts.Dest {
		opts.LinkFrom = prev.path
	}
	result, err := Run(ctx, opts)
	if err != nil {
		return opts.Dest, result, err
	}
	return opts.Dest, result, s.prune()
}

// prune keeps the newest Keep complete snapshots. It also removes incomplete
// ones older than the newest complete snapshot: they are failed runs that a
// later run has superseded.
func (s Schedule) prune() error {
	snaps, err := s.snapshots()
	if err != nil {
		return err
	}
	newest, ok := newestComplete(snaps)
	if !ok {
		return nil
	}
	kept := 0
	var errs []error
	for i := len(snaps) - 1; i >= 0; i-- {
		snap := snaps[i]
		remove := false
		if snap.complete {
			kept++
			remove = kept > s.Keep
		} else {
			remove = snap.at.Before(newest.at)
		}
		if remove {
			errs = append(errs, os.RemoveAll(snap.path))
		}
	}
	return errors.Join(errs...)
}

// wait is how long to wait before the next run: an Interval after the newest
// complete snapshot, but at least firstRunDelay.
func (s Schedule) wait() time.Duration {
	snaps, err := s.snapshots()
	if err != nil {
		return firstRunDelay
	}
	newest, ok := newestComplete(snaps)
	if !ok {
		return firstRunDelay
	}
	return max(newest.at.Add(s.Interval).Sub(s.now()), firstRunDelay)
}

// Loop runs the schedule until ctx is done, logging each run.
func (s Schedule) Loop(ctx context.Context) {
	for {
		timer := time.NewTimer(s.wait())
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		started := time.Now()
		dest, result, err := s.RunOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Error("scheduled backup failed", log.String("dir", dest), log.Err(err))
			// Retry after a full interval rather than in a tight loop.
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.Interval):
			}
			continue
		}
		log.Info("scheduled backup complete", log.String("dir", dest),
			log.Int("copied", result.FilesCopied), log.Int("linked", result.FilesLinked),
			log.Int64("bytes_copied", result.BytesCopied), log.Duration("took", time.Since(started)))
	}
}
