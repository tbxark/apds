package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/go-sphere/protent/ent/dialect"
	entsql "github.com/go-sphere/protent/ent/dialect/sql"
	"github.com/go-sphere/sphere/infra/sqlite"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/db"
	"github.com/tbxark/apds/internal/pkg/database/db/systemkv"
	"github.com/tbxark/apds/internal/pkg/database/id"
)

// Handle owns the database client and its underlying SQL connection.
type Handle struct {
	Client *db.Client
	db     *sql.DB
}

// SchemaVersion is the database layout this build reads and writes. Raise it
// with every schema change; TestSchemaVersionMatchesSchema fails until you do.
// The database records the version of the newest server that migrated it, and
// a server refuses a database newer than itself, which is what an older binary
// finds after a rollback that kept the upgraded database.
const SchemaVersion = 3

const schemaVersionKey = "schema_version"

func (h *Handle) Close() error {
	return h.Client.Close()
}

var registerDriver sync.Once

// Open opens the SQLite database and migrates its schema when configured.
func Open(conf config.Distribution) (*Handle, error) {
	handle, err := openSQLite(conf.Database, "rwc")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrateSchema(ctx, handle, conf.Database.AutoMigrate); err != nil {
		_ = handle.Close()
		return nil, err
	}
	return handle, nil
}

func migrateSchema(ctx context.Context, handle *Handle, auto bool) error {
	stored, err := storedSchemaVersion(ctx, handle.db)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if stored > SchemaVersion {
		return fmt.Errorf("database schema version %d is newer than this server's %d: run the newer server, or restore the backup taken before upgrading", stored, SchemaVersion)
	}
	if !auto {
		return nil
	}
	if err := handle.Client.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if stored == SchemaVersion {
		return nil
	}
	value := strconv.Itoa(SchemaVersion)
	n, err := handle.Client.SystemKV.Update().Where(systemkv.KeyEQ(schemaVersionKey)).SetValue(value).Save(ctx)
	if err == nil && n == 0 {
		_, err = handle.Client.SystemKV.Create().SetKey(schemaVersionKey).SetValue(value).Save(ctx)
	}
	if err != nil {
		return fmt.Errorf("record schema version: %w", err)
	}
	return nil
}

// storedSchemaVersion is the version recorded in the database: 0 for a new
// database, or one created before versions were recorded.
func storedSchemaVersion(ctx context.Context, db *sql.DB) (int, error) {
	var tables int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", systemkv.Table).Scan(&tables); err != nil {
		return 0, err
	}
	if tables == 0 {
		return 0, nil
	}
	var value string
	err := db.QueryRowContext(ctx, "SELECT value FROM "+systemkv.Table+" WHERE key = ?", schemaVersionKey).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	version, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("invalid schema version %q", value)
	}
	return version, nil
}

func openSQLite(conf config.DatabaseConfig, mode string) (*Handle, error) {
	registerDriver.Do(func() { sqlite.Register("apds-sqlite") })
	path, err := filepath.Abs(conf.Path)
	if err != nil {
		return nil, err
	}
	options := url.Values{
		"mode":    {mode},
		"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)"},
	}
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: options.Encode()}
	pool, err := sql.Open("apds-sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	// One connection serializes all access, which suits SQLite's single writer.
	// Rule: inside a transaction use only the tx client. A query on the plain
	// client waits for the connection the transaction holds and hangs forever.
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	client := db.NewClient(entsql.OpenDB(dialect.SQLite, pool))
	id.SetWorkerID(uint16(conf.WorkerID))
	return &Handle{Client: client, db: pool}, nil
}
