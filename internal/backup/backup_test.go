package backup_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/backup"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database"
)

type site struct {
	root string
	conf config.Distribution
	db   *database.Handle
	opts backup.Options
}

// newSite is a server's data directory with the database open, as it is while
// the server runs.
func newSite(t *testing.T) *site {
	t.Helper()
	root := t.TempDir()
	conf := config.Distribution{
		Database: config.DatabaseConfig{Path: filepath.Join(root, "apds.db"), AutoMigrate: true, WorkerID: 1},
		Storage:  config.StorageConfig{RootDir: filepath.Join(root, "uploads")},
	}
	if err := os.MkdirAll(conf.Storage.RootDir, 0o750); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &site{root: root, conf: conf, db: db, opts: backup.Options{
		DatabasePath: conf.Database.Path,
		StorageRoot:  conf.Storage.RootDir,
		Dest:         filepath.Join(root, "backups", "one"),
		Version:      "test",
	}}
}

func (s *site) project(t *testing.T) *databasev1.Project {
	t.Helper()
	p, err := s.db.Client.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform(databasev1.Platform_PLATFORM_IOS).SetBundleId("com.example.demo").Save(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// build stores a published build and its package file.
func (s *site) build(t *testing.T, p *databasev1.Project, id, icon string) {
	t.Helper()
	key := "builds/" + id + "/app.ipa"
	create := s.db.Client.Build.Create().SetUploadId(id).SetProjectId(p.Id).SetPlatform(databasev1.Platform_PLATFORM_IOS).
		SetStatus(databasev1.BuildStatus_BUILD_STATUS_READY).SetStorageKey(key).SetBundleId("com.example.demo")
	s.write(t, key, "package "+id)
	if icon != "" {
		create.SetIconKey(icon)
		s.write(t, icon, "icon "+id)
	}
	if _, err := create.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (s *site) write(t *testing.T, key, body string) {
	t.Helper()
	path := filepath.Join(s.conf.Storage.RootDir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
}

const idA = "11111111-1111-4111-8111-111111111111"
const idB = "22222222-2222-4222-8222-222222222222"

func TestBackupCopiesDatabaseAndPackagesWhileTheServerHoldsTheDatabase(t *testing.T) {
	s := newSite(t)
	p := s.project(t)
	s.build(t, p, idA, "builds/"+idA+"/icon.png")

	result, err := backup.Run(t.Context(), s.opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.FilesCopied != 2 || result.ReadyKeys != 2 || result.DatabaseBytes == 0 {
		t.Fatalf("result = %+v", result)
	}
	for _, name := range []string{"uploads/builds/" + idA + "/app.ipa", "uploads/builds/" + idA + "/icon.png", backup.ManifestFile} {
		if _, err := os.Stat(filepath.Join(s.opts.Dest, name)); err != nil {
			t.Fatalf("backup is missing %s: %v", name, err)
		}
	}
	// The snapshot holds the project and build, readable like the original.
	keys, err := database.StoredKeys(t.Context(), filepath.Join(s.opts.Dest, backup.DatabaseFile))
	if err != nil || len(keys) != 2 {
		t.Fatalf("snapshot keys = %v, %v", keys, err)
	}
	info, err := os.Stat(filepath.Join(s.opts.Dest, backup.DatabaseFile))
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("snapshot must be private to the user: %v %v", info, err)
	}
}

func TestBackupRunAgainCopiesOnlyWhatIsNew(t *testing.T) {
	s := newSite(t)
	p := s.project(t)
	s.build(t, p, idA, "")
	if _, err := backup.Run(t.Context(), s.opts); err != nil {
		t.Fatal(err)
	}
	s.build(t, p, idB, "")
	result, err := backup.Run(t.Context(), s.opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.FilesCopied != 1 || result.FilesSkipped != 1 || result.ReadyKeys != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func TestBackupReportsPublishedBuildsWhoseFileIsGone(t *testing.T) {
	s := newSite(t)
	p := s.project(t)
	s.build(t, p, idA, "")
	s.build(t, p, idB, "")
	if err := os.Remove(filepath.Join(s.conf.Storage.RootDir, "builds", idB, "app.ipa")); err != nil {
		t.Fatal(err)
	}
	_, err := backup.Run(t.Context(), s.opts)
	var missing *backup.MissingError
	if !errors.As(err, &missing) || len(missing.Keys) != 1 || missing.Keys[0] != "builds/"+idB+"/app.ipa" {
		t.Fatalf("err = %v", err)
	}
}

func TestBackupRefusesUnsafeDestinations(t *testing.T) {
	s := newSite(t)
	s.project(t)
	stranger := filepath.Join(s.root, "stranger")
	if err := os.MkdirAll(stranger, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stranger, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, dest := range map[string]string{
		"inside the storage root": filepath.Join(s.conf.Storage.RootDir, "backup"),
		"the storage root itself": s.conf.Storage.RootDir,
		"containing the storage":  s.root,
		"a non-empty stranger":    stranger,
	} {
		opts := s.opts
		opts.Dest = dest
		if _, err := backup.Run(t.Context(), opts); err == nil {
			t.Errorf("%s: backup was accepted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(stranger, backup.DatabaseFile)); err == nil {
		t.Error("wrote into a directory that is not a backup")
	}
}

func TestBackupNeedsAnExistingDatabase(t *testing.T) {
	s := newSite(t)
	opts := s.opts
	opts.DatabasePath = filepath.Join(s.root, "missing.db")
	if _, err := backup.Run(t.Context(), opts); err == nil {
		t.Fatal("backup of a missing database succeeded")
	}
	if _, err := os.Stat(opts.Dest); err == nil {
		t.Fatal("created the destination before checking the source")
	}
}

// A refresh that fails partway must leave the earlier backup restorable: its
// database must not be replaced by a snapshot whose files were not copied.
func TestBackupFailedRefreshKeepsTheEarlierBackup(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads unreadable files")
	}
	s := newSite(t)
	p := s.project(t)
	s.build(t, p, "11111111-1111-4111-8111-111111111111", "")
	if _, err := backup.Run(context.Background(), s.opts); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(s.opts.Dest, backup.DatabaseFile)
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	// A new build whose package cannot be read makes the copy fail.
	const id = "22222222-2222-4222-8222-222222222222"
	s.build(t, p, id, "")
	unreadable := filepath.Join(s.conf.Storage.RootDir, "builds", id, "app.ipa")
	if err := os.Chmod(unreadable, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o640) })
	if _, err := backup.Run(context.Background(), s.opts); err == nil {
		t.Fatal("Run succeeded with an unreadable package")
	}

	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("a failed refresh replaced the earlier backup's database")
	}
	if _, err := os.Stat(dbPath + ".partial"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged snapshot left behind: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(s.opts.Dest, backup.ManifestFile))
	if err != nil || !strings.Contains(string(raw), `"complete": true`) {
		t.Fatalf("manifest after a failed refresh = %s, %v; want the earlier complete one", raw, err)
	}
}
