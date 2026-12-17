package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"

	"github.com/go-sphere/sphere/infra/sqlite"
)

// openReadOnly opens the database file at path without the ability to change
// it. It does not switch the journal mode, so it is safe beside a running server.
func openReadOnly(path string) (*sql.DB, error) {
	registerDriver.Do(func() { sqlite.Register("apds-sqlite") })
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	options := url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), RawQuery: options.Encode()}
	db, err := sql.Open("apds-sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// Snapshot writes a transactionally consistent copy of the database at path to
// dest, which must not exist. It reads through a read-only connection, so the
// server can keep running, and checks the copy before returning.
func Snapshot(ctx context.Context, path, dest string) error {
	db, err := openReadOnly(path)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		return fmt.Errorf("snapshot %s: %w", path, err)
	}
	copied, err := openReadOnly(dest)
	if err != nil {
		return err
	}
	defer func() { _ = copied.Close() }()
	var verdict string
	if err := copied.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&verdict); err != nil {
		return fmt.Errorf("check snapshot: %w", err)
	}
	if verdict != "ok" {
		return fmt.Errorf("snapshot failed its integrity check: %s", verdict)
	}
	return nil
}

// StoredKeys lists the storage keys that published builds in the database at
// path rely on: each ready build's package and, when it has one, its icon.
func StoredKeys(ctx context.Context, path string) ([]string, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, "SELECT storage_key, icon_key FROM builds WHERE status = 'ready'")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var pkg, icon string
		if err := rows.Scan(&pkg, &icon); err != nil {
			return nil, err
		}
		keys = append(keys, pkg)
		if icon != "" {
			keys = append(keys, icon)
		}
	}
	return keys, rows.Err()
}
