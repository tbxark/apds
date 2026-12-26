package distribution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database"
)

const (
	idKept    = "11111111-1111-4111-8111-111111111111"
	idStray   = "22222222-2222-4222-8222-222222222222"
	idStaged  = "33333333-3333-4333-8333-333333333333"
	idMissing = "44444444-4444-4444-8444-444444444444"
	idFresh   = "55555555-5555-4555-8555-555555555555"
)

type auditSite struct {
	uc   *Usecase
	root string
	ctx  context.Context
}

func newAuditSite(t *testing.T) *auditSite {
	t.Helper()
	dir := t.TempDir()
	conf := config.Distribution{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "apds.db"), AutoMigrate: true, WorkerID: 1},
		Storage:  config.StorageConfig{RootDir: filepath.Join(dir, "uploads")},
	}
	if err := os.MkdirAll(conf.Storage.RootDir, 0o750); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewStore(conf, db)
	if err != nil {
		t.Fatal(err)
	}
	return &auditSite{
		uc:   NewUsecase(db, store, nil, conf),
		root: conf.Storage.RootDir,
		ctx:  WithUploadActor(context.Background(), UploadActor{Admin: true}),
	}
}

// put writes a file of age old into the store.
func (s *auditSite) put(t *testing.T, key string, age time.Duration) {
	t.Helper()
	path := filepath.Join(s.root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func (s *auditSite) exists(key string) bool {
	_, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(key)))
	return err == nil
}

func key(id, name string) string { return "builds/" + id + "/" + name }

// populate builds the situations the audit tells apart.
func (s *auditSite) populate(t *testing.T) {
	t.Helper()
	p, err := s.uc.db.Project.Create().SetName("Demo").SetSlug("demo").SetPlatform(databasev1.Platform_PLATFORM_IOS).SetBundleId("com.example.demo").Save(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	ready := func(id, icon string) {
		create := s.uc.db.Build.Create().SetUploadId(id).SetProjectId(p.Id).SetPlatform(databasev1.Platform_PLATFORM_IOS).
			SetStatus(databasev1.BuildStatus_BUILD_STATUS_READY).SetStorageKey(key(id, "app.ipa")).SetBundleId("com.example.demo")
		if icon != "" {
			create.SetIconKey(icon)
		}
		if _, err := create.Save(s.ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A published build with its package and icon.
	ready(idKept, key(idKept, "icon.png"))
	s.put(t, key(idKept, "app.ipa"), 48*time.Hour)
	s.put(t, key(idKept, "icon.png"), 48*time.Hour)
	// A published build whose package is gone.
	ready(idMissing, "")
	// A staged upload still waiting for its package to be inspected.
	if _, err := s.uc.db.StagedUpload.Create().SetUploadId(idStaged).SetPlatform(databasev1.Platform_PLATFORM_IOS).SetStorageKey(key(idStaged, "app.ipa")).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	s.put(t, key(idStaged, "app.ipa"), 48*time.Hour)
	// Leftovers no row names: an old icon, an old temporary file, and a fresh one.
	s.put(t, key(idStray, "icon.png"), 48*time.Hour)
	s.put(t, key(idStray, ".tmp-123"), 48*time.Hour)
	s.put(t, key(idFresh, "app.ipa"), time.Minute)
	// Something that is not APDS's layout at all.
	s.put(t, "notes/readme.txt", 48*time.Hour)
}

func TestAuditStorageTellsOrphansFromTheRest(t *testing.T) {
	s := newAuditSite(t)
	s.populate(t)
	audit, err := s.uc.AuditStorage(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var orphans []string
	for _, f := range audit.Orphans {
		orphans = append(orphans, f.Key)
	}
	slices.Sort(orphans)
	if want := []string{key(idStray, ".tmp-123"), key(idStray, "icon.png")}; !slices.Equal(orphans, want) {
		t.Fatalf("orphans = %v, want %v", orphans, want)
	}
	if audit.OrphanBytes != 8 || audit.Unrecognized != 1 || audit.ScannedFiles != 7 {
		t.Fatalf("audit = %+v", audit)
	}
	if audit.MissingTotal != 1 || !slices.Equal(audit.Missing, []string{idMissing}) {
		t.Fatalf("missing = %v (%d)", audit.Missing, audit.MissingTotal)
	}
	if audit.Clean() {
		t.Fatal("audit with findings reported clean")
	}
}

func TestRemoveOrphansKeepsEverythingElse(t *testing.T) {
	s := newAuditSite(t)
	s.populate(t)
	files, bytes, err := s.uc.RemoveOrphans(s.ctx)
	if err != nil || files != 2 || bytes != 8 {
		t.Fatalf("removed %d files, %d bytes, %v", files, bytes, err)
	}
	for _, kept := range []string{key(idKept, "app.ipa"), key(idKept, "icon.png"), key(idStaged, "app.ipa"), key(idFresh, "app.ipa"), "notes/readme.txt"} {
		if !s.exists(kept) {
			t.Errorf("%s was removed", kept)
		}
	}
	for _, gone := range []string{key(idStray, "icon.png"), key(idStray, ".tmp-123")} {
		if s.exists(gone) {
			t.Errorf("%s is still there", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(s.root, "builds", idStray)); err == nil {
		t.Error("the emptied upload directory is still there")
	}
	again, err := s.uc.AuditStorage(s.ctx)
	if err != nil || len(again.Orphans) != 0 {
		t.Fatalf("second audit = %+v, %v", again, err)
	}
}

func TestRemoveOrphanSpareFileThatGainedARow(t *testing.T) {
	s := newAuditSite(t)
	s.populate(t)
	// The audit saw this file unreferenced; before it is removed a row names it.
	orphan := StoredFile{Key: key(idStray, "icon.png"), Size: 4}
	if _, err := s.uc.db.StagedUpload.Create().SetUploadId(idStray).SetPlatform(databasev1.Platform_PLATFORM_IOS).
		SetStorageKey(key(idStray, "app.ipa")).SetIconKey(orphan.Key).Save(s.ctx); err != nil {
		t.Fatal(err)
	}
	removed, err := s.uc.removeOrphan(s.ctx, orphan)
	if err != nil || removed || !s.exists(orphan.Key) {
		t.Fatalf("removed = %v, %v, exists = %v", removed, err, s.exists(orphan.Key))
	}
}

func TestStorageAuditIsForAdministrators(t *testing.T) {
	s := newAuditSite(t)
	s.populate(t)
	for name, ctx := range map[string]context.Context{
		"anonymous": context.Background(),
		"token":     WithUploadActor(context.Background(), UploadActor{TokenID: 1, ProjectID: 1}),
	} {
		if _, err := s.uc.AuditStorage(ctx); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s audit: %v", name, err)
		}
		if _, _, err := s.uc.RemoveOrphans(ctx); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s removal: %v", name, err)
		}
	}
	if !s.exists(key(idStray, "icon.png")) {
		t.Fatal("a refused removal deleted a file")
	}
}

func TestCleanStorageReportsNothing(t *testing.T) {
	s := newAuditSite(t)
	audit, err := s.uc.AuditStorage(s.ctx)
	if err != nil || !audit.Clean() {
		t.Fatalf("empty store: %+v, %v", audit, err)
	}
}
