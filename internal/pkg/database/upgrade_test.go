package database

import (
	"bytes"
	_ "embed"
	"path/filepath"
	"testing"

	"github.com/go-sphere/protent"
	"google.golang.org/protobuf/proto"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/db/systemkv"
)

//go:embed testdata/v2.sql
var databaseV2 string

func TestOpenUpgradesDatabaseV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apds.db")
	conf := config.DatabaseConfig{Path: path, AutoMigrate: true}
	old, err := openSQLite(conf, "rwc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.ExecContext(t.Context(), databaseV2); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	handle, err := Open(config.Distribution{Database: conf})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Close() }()
	client := handle.Client

	projects, err := client.Project.Query().Order(protent.Asc("id")).All(t.Context())
	checkRows(t, projects, err,
		&databasev1.Project{
			Id: 101, Name: "示例 App", Description: "line 1\nline 2", Slug: "demo-ios",
			Platform: databasev1.Platform_PLATFORM_IOS, BundleId: "com.example.demo",
			PasswordHash: "hash", AccessVersion: 3, RetiredDownloads: 7, MaxBuilds: 5,
			WebhookUrl: "https://example.com/hook", WebhookSecret: "s3cret",
			WebhookFormat: databasev1.WebhookFormat_WEBHOOK_FORMAT_FEISHU,
			CreatedAt:     1700000000, UpdatedAt: 1700000001,
		},
		&databasev1.Project{
			Id: 102, Name: "Android", Slug: "demo-android",
			Platform: databasev1.Platform_PLATFORM_ANDROID, BundleId: "com.example.demo", AccessVersion: 1,
			WebhookFormat: databasev1.WebhookFormat_WEBHOOK_FORMAT_JSON,
			CreatedAt:     1700000000, UpdatedAt: 1700000001,
		},
	)
	builds, err := client.Build.Query().Order(protent.Asc("id")).All(t.Context())
	checkRows(t, builds, err,
		&databasev1.Build{
			Id: 301, ProjectId: 101, UploadTokenId: 201,
			UploadId:   "11111111-1111-4111-8111-111111111111",
			Platform:   databasev1.Platform_PLATFORM_IOS,
			Status:     databasev1.BuildStatus_BUILD_STATUS_READY,
			StorageKey: "builds/11111111-1111-4111-8111-111111111111/app.ipa",
			AppTitle:   "Demo", BundleId: "com.example.demo", BundleVersion: "1.2.3", BuildNumber: "42",
			ReleaseNotes: "notes",
			IconKey:      "builds/11111111-1111-4111-8111-111111111111/icon.png",
			Provision: &databasev1.Provision{
				Name: "Demo Ad Hoc", Type: "ad-hoc", TeamName: "Example", ExpiresAt: 1800000000,
				Devices: []string{"00008030-000A1D0E3C38802E"},
			},
			DownloadCount: 9, FileSize: 123456,
			CreatedAt: 1700000010, UpdatedAt: 1700000011, ReadyAt: 1700000012,
		},
		&databasev1.Build{
			Id: 302, ProjectId: 102,
			UploadId:   "22222222-2222-4222-8222-222222222222",
			Platform:   databasev1.Platform_PLATFORM_ANDROID,
			Status:     databasev1.BuildStatus_BUILD_STATUS_PENDING,
			StorageKey: "builds/22222222-2222-4222-8222-222222222222/app.apk",
			CreatedAt:  1700000020, UpdatedAt: 1700000021,
		},
	)
	tokens, err := client.Token.Query().All(t.Context())
	checkRows(t, tokens, err, &databasev1.Token{
		Id: 201, ProjectId: 101, Name: "ci", Prefix: "abcdefgh",
		TokenHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CreatedAt: 1700000000, LastUsedAt: 1700000005,
	})
	staged, err := client.StagedUpload.Query().All(t.Context())
	checkRows(t, staged, err, &databasev1.StagedUpload{
		Id: 401, UploadId: "33333333-3333-4333-8333-333333333333",
		Platform:   databasev1.Platform_PLATFORM_IOS,
		Status:     databasev1.StagedUploadStatus_STAGED_UPLOAD_STATUS_PARSED,
		StorageKey: "builds/33333333-3333-4333-8333-333333333333/app.ipa",
		AppTitle:   "Staged", BundleId: "com.example.staged",
		Provision: &databasev1.Provision{}, FileSize: 5,
		CreatedAt: 1700000030, UpdatedAt: 1700000031,
	})
	sessions, err := client.AdminSession.Query().All(t.Context())
	checkRows(t, sessions, err, &databasev1.AdminSession{
		Id: 501, SessionHash: "session", AdminHash: "admin", ExpiresAt: 1900000000, CreatedAt: 1700000040,
	})
	key, err := client.SystemKV.Query().Where(systemkv.KeyEQ("signing_key")).All(t.Context())
	checkRows(t, key, err, &databasev1.SystemKV{Id: 601, Key: "signing_key", Value: "00ff", UpdatedAt: 1700000050})

	// The tables are those of a new database: nothing is left to migrate.
	var pending bytes.Buffer
	if err := client.WriteMigration(t.Context(), &pending); err != nil || pending.Len() != 0 {
		t.Fatalf("statements left after the upgrade: %v\n%s", err, pending.String())
	}
	if version, err := storedSchemaVersion(t.Context(), handle.db); err != nil || version != SchemaVersion {
		t.Fatalf("schema version = %d, %v; want %d", version, err, SchemaVersion)
	}
	// A project cannot be deleted from under its builds and tokens.
	if err := client.Project.DeleteOneID(101).Exec(t.Context()); !protent.IsConstraintError(err) {
		t.Fatalf("deleting a project with builds = %v, want a constraint error", err)
	}
}

func checkRows[M proto.Message](t *testing.T, got []M, err error, want ...M) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if !proto.Equal(got[i], want[i]) {
			t.Errorf("row %d:\n got %v\nwant %v", i, got[i], want[i])
		}
	}
}
