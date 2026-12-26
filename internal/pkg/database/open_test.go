package database

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/db/migrate"
	"github.com/tbxark/apds/internal/pkg/database/db/systemkv"
)

// schemaDigest fingerprints the tables at SchemaVersion. When the schema
// changes, raise SchemaVersion and replace this with the digest the test prints.
const schemaDigest = "3ac7170fb7c88c2d922c691b7b6b45371e9adc8c6969e715f8900b828366294d"

func TestSchemaVersionMatchesSchema(t *testing.T) {
	var b strings.Builder
	for _, table := range migrate.Tables {
		fmt.Fprintf(&b, "table %s\n", table.Name)
		for _, c := range table.Columns {
			fmt.Fprintf(&b, " column %s %v size=%d unique=%v null=%v enums=%v default=%v\n", c.Name, c.Type, c.Size, c.Unique, c.Nullable, c.Enums, c.Default)
		}
		for _, idx := range table.Indexes {
			cols := make([]string, 0, len(idx.Columns))
			for _, c := range idx.Columns {
				cols = append(cols, c.Name)
			}
			fmt.Fprintf(&b, " index %s unique=%v %v\n", idx.Name, idx.Unique, cols)
		}
		for _, fk := range table.ForeignKeys {
			cols := make([]string, 0, len(fk.Columns))
			for _, c := range fk.Columns {
				cols = append(cols, c.Name)
			}
			fmt.Fprintf(&b, " fk %s %v -> %s %s\n", fk.Symbol, cols, fk.RefTable.Name, fk.OnDelete)
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	if got := hex.EncodeToString(sum[:]); got != schemaDigest {
		t.Fatalf("the database schema changed (digest %s) but SchemaVersion is still %d: raise SchemaVersion and set schemaDigest to the new digest", got, SchemaVersion)
	}
}

func TestOpenRecordsSchemaVersionAndRefusesNewerDatabases(t *testing.T) {
	conf := config.Distribution{Database: config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "apds.db"), AutoMigrate: true}}
	handle, err := Open(conf)
	if err != nil {
		t.Fatal(err)
	}
	row, err := handle.Client.SystemKV.Query().Where(systemkv.KeyEQ(schemaVersionKey)).Only(t.Context())
	if err != nil || row.Value != fmt.Sprint(SchemaVersion) {
		t.Fatalf("recorded schema version = %+v, %v; want %d", row, err, SchemaVersion)
	}

	// Opening again keeps working and keeps one record.
	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	if handle, err = Open(conf); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if n, err := handle.Client.SystemKV.Query().Where(systemkv.KeyEQ(schemaVersionKey)).Count(t.Context()); err != nil || n != 1 {
		t.Fatalf("schema version records = %d, %v; want 1", n, err)
	}

	// A newer server migrated this database: refuse it, with or without
	// auto-migration.
	if _, err := handle.Client.SystemKV.Update().Where(systemkv.KeyEQ(schemaVersionKey)).SetValue(fmt.Sprint(SchemaVersion + 1)).Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	for _, auto := range []bool{true, false} {
		conf.Database.AutoMigrate = auto
		if _, err := Open(conf); err == nil || !strings.Contains(err.Error(), "newer than this server") {
			t.Fatalf("Open(auto_migrate=%v) on a newer database = %v, want a refusal", auto, err)
		}
	}
}
