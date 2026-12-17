package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/go-sphere/sphere/infra/sqlite"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/schema"
)

// Handle owns the ent client and its underlying SQL connection.
type Handle struct {
	Client *ent.Client
}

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
	if conf.Database.AutoMigrate {
		if err := handle.Client.Schema.Create(ctx); err != nil {
			_ = handle.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	return handle, nil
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
	db, err := sql.Open("apds-sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	// One connection serializes all access, which suits SQLite's single writer.
	// Rule: inside a transaction use only the tx client. A query on the plain
	// client waits for the connection the transaction holds and hangs forever.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	schema.SetWorkerID(uint16(conf.WorkerID))
	return &Handle{Client: client}, nil
}
