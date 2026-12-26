package distribution

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-sphere/protent"
	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/storage"
	"github.com/go-sphere/sphere/storage/storageerr"
	"github.com/google/uuid"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/pkg/database/db"
	"github.com/tbxark/apds/internal/pkg/database/db/enums"
	"github.com/tbxark/apds/internal/pkg/database/db/project"
	"github.com/tbxark/apds/internal/pkg/database/db/stagedupload"
)

// QuickCreateProjectOptions specifies minimal project settings when publishing
// a staged upload that does not match an existing project.
type QuickCreateProjectOptions struct {
	Name     string
	Slug     string
	Password string
}

// FinalizeOptions controls build confirmation for both project-bound and staged uploads.
type FinalizeOptions struct {
	ReleaseNotes     string
	CreateProject    *QuickCreateProjectOptions
	ExpectNewProject bool
}

// FinalizeResult contains the published build and its owning project.
type FinalizeResult struct {
	Build          *databasev1.Build
	Project        *databasev1.Project
	ProjectCreated bool
}

// InspectResult holds the parsed metadata preview and matching project for a staged upload.
type InspectResult struct {
	UploadID       string
	Platform       databasev1.Platform
	AppTitle       string
	BundleID       string
	BundleVersion  string
	BuildNumber    string
	FileSize       int64
	IconDataURL    string
	Provision      *databasev1.Provision
	MatchedProject *databasev1.Project
	SuggestedSlug  string
}

func (u *Usecase) createStagedUpload(ctx context.Context, fileName string) (UploadGrant, error) {
	ext := strings.ToLower(filepath.Ext(fileName))
	var platform databasev1.Platform
	switch ext {
	case ".ipa":
		platform = databasev1.Platform_PLATFORM_IOS
	case ".apk":
		platform = databasev1.Platform_PLATFORM_ANDROID
	default:
		return UploadGrant{}, ErrInvalidFileType
	}
	u.pendingMu.Lock()
	defer u.pendingMu.Unlock()
	if err := u.checkPendingQuota(ctx, 0); err != nil {
		return UploadGrant{}, err
	}
	uploadID := uuid.NewString()
	key := "builds/" + uploadID + "/app" + ext
	ttl := u.conf.Upload.GrantTTL()
	expiresAt := time.Now().Add(ttl).UTC()
	auth, err := u.files.GenerateUploadAuth(ctx, storage.UploadAuthRequest{
		FileName: "app" + ext,
		Dir:      uploadID,
	})
	if err != nil {
		return UploadGrant{}, err
	}
	if auth.File.Key != key {
		return UploadGrant{}, fmt.Errorf("unexpected storage key %q", auth.File.Key)
	}
	if _, err := u.db.StagedUpload.Create().
		SetUploadId(uploadID).
		SetPlatform(platform).
		SetStorageKey(key).
		Save(ctx); err != nil {
		return UploadGrant{}, err
	}
	log.Info("staged upload authorized", log.String("upload_id", uploadID), log.String("platform", enums.Platform.String(platform)))
	return UploadGrant{
		UploadID:     uploadID,
		UploadURL:    auth.Authorization.Value,
		UploadMethod: auth.Authorization.Method,
		ExpiresAt:    expiresAt,
		MaxBytes:     u.conf.Upload.MaxBytes,
	}, nil
}

// InspectStagedUpload parses an uploaded quick-upload artifact and resolves whether
// a project with the same platform and bundle ID already exists.
func (u *Usecase) InspectStagedUpload(ctx context.Context, uploadID string) (InspectResult, error) {
	actor := RequestUploadActor(ctx)
	if !actor.Admin {
		return InspectResult{}, ErrForbidden
	}

	defer u.store.lock(uploadID)()

	row, err := u.stagedByUploadID(ctx, uploadID)
	if err != nil {
		return InspectResult{}, err
	}
	row, iconPNG, err := u.ensureStagedParsedLocked(ctx, row)
	if err != nil {
		return InspectResult{}, err
	}

	matched, err := u.projectByPlatformBundle(ctx, row.Platform, row.BundleId)
	if err != nil {
		return InspectResult{}, err
	}

	suggestedSlug := ""
	if matched == nil {
		defaultName := defaultProjectName(row.AppTitle, row.BundleId)
		suggestedSlug, err = u.allocateSlug(ctx, "", defaultName, row.BundleId, row.Platform, 0)
		if err != nil {
			return InspectResult{}, err
		}
	}

	iconDataURL := ""
	if len(iconPNG) > 0 {
		iconDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(iconPNG)
	}

	return InspectResult{
		UploadID:       row.UploadId,
		Platform:       row.Platform,
		AppTitle:       row.AppTitle,
		BundleID:       row.BundleId,
		BundleVersion:  row.BundleVersion,
		BuildNumber:    row.BuildNumber,
		FileSize:       row.FileSize,
		IconDataURL:    iconDataURL,
		Provision:      row.Provision,
		MatchedProject: matched,
		SuggestedSlug:  suggestedSlug,
	}, nil
}

// CancelUpload discards an upload that was never published, with its stored
// files. The administrator cancels console (staged) uploads; an upload token
// cancels its own pending uploads, so a CI job can clean up after a failed
// attempt instead of holding one of its pending slots until the sweep. An
// upload that is already gone cancels successfully; a published build is never
// touched.
func (u *Usecase) CancelUpload(ctx context.Context, uploadID string) error {
	actor := RequestUploadActor(ctx)
	if !actor.Admin && actor.TokenID == 0 {
		return ErrForbidden
	}

	defer u.store.lock(uploadID)()

	if !actor.Admin {
		row, err := u.byUploadID(ctx, uploadID)
		if errors.Is(err, ErrBuildNotFound) {
			// A console upload is the administrator's, not gone.
			if _, stagedErr := u.stagedByUploadID(ctx, uploadID); stagedErr == nil {
				return ErrForbidden
			}
			return nil
		}
		if err != nil {
			return err
		}
		if row.UploadTokenId != actor.TokenID || row.ProjectId != actor.ProjectID || row.Status != databasev1.BuildStatus_BUILD_STATUS_PENDING {
			return ErrForbidden
		}
		return u.deleteBuild(ctx, row)
	}

	row, err := u.stagedByUploadID(ctx, uploadID)
	if errors.Is(err, ErrBuildNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return u.deleteStagedUpload(ctx, row)
}

func (u *Usecase) finalizeStagedLocked(ctx context.Context, row *databasev1.StagedUpload, notes string, opts FinalizeOptions) (*databasev1.Build, *databasev1.Project, bool, error) {
	actor := RequestUploadActor(ctx)
	if !actor.Admin {
		return nil, nil, false, ErrForbidden
	}

	parsedRow, _, err := u.ensureStagedParsedLocked(ctx, row)
	if err != nil {
		return nil, nil, false, err
	}

	exists, err := u.store.IsFileExists(ctx, parsedRow.StorageKey)
	if err != nil {
		return nil, nil, false, err
	}
	if !exists {
		if time.Since(time.Unix(parsedRow.CreatedAt, 0)) > u.conf.Upload.GrantTTL()+uploadGrace {
			return nil, nil, false, ErrUploadExpired
		}
		return nil, nil, false, ErrUploadNotReady
	}

	matched, err := u.projectByPlatformBundle(ctx, parsedRow.Platform, parsedRow.BundleId)
	if err != nil {
		return nil, nil, false, err
	}

	if matched != nil {
		if opts.ExpectNewProject {
			return nil, nil, false, ErrDuplicateProject
		}
		saved, err := u.commitStagedBuild(ctx, parsedRow, matched, notes)
		if err != nil {
			return nil, nil, false, err
		}
		return saved, matched, false, nil
	}

	createOpts := QuickCreateProjectOptions{}
	if opts.CreateProject != nil {
		createOpts = *opts.CreateProject
	}
	name := strings.TrimSpace(createOpts.Name)
	if name == "" {
		name = defaultProjectName(parsedRow.AppTitle, parsedRow.BundleId)
	}
	if hasControl(name, "") {
		return nil, nil, false, ErrInvalidParameter
	}
	hash, err := projectPassword(createOpts.Password)
	if err != nil {
		return nil, nil, false, err
	}
	slug, err := u.allocateSlug(ctx, createOpts.Slug, name, parsedRow.BundleId, parsedRow.Platform, 0)
	if err != nil {
		return nil, nil, false, err
	}

	saved, createdProj, err := u.commitStagedProjectAndBuild(ctx, parsedRow, name, slug, hash, notes)
	if err != nil {
		return nil, nil, false, err
	}
	return saved, createdProj, true, nil
}

func (u *Usecase) ensureStagedParsedLocked(ctx context.Context, row *databasev1.StagedUpload) (*databasev1.StagedUpload, []byte, error) {
	if row.Status == databasev1.StagedUploadStatus_STAGED_UPLOAD_STATUS_PARSED {
		var iconPNG []byte
		if row.IconKey != "" {
			if iconFile, err := u.store.OpenIcon(ctx, row.IconKey); err == nil {
				if iconFile.Reader != nil {
					iconPNG, _ = io.ReadAll(io.LimitReader(iconFile.Reader, 2<<20))
					_ = iconFile.Reader.Close()
				}
			}
		}
		return row, iconPNG, nil
	}

	file, err := u.store.Client.DownloadFile(ctx, row.StorageKey)
	if errors.Is(err, storageerr.ErrNotFound) {
		if time.Since(time.Unix(row.CreatedAt, 0)) > u.conf.Upload.GrantTTL()+uploadGrace {
			return nil, nil, ErrUploadExpired
		}
		return nil, nil, ErrUploadNotReady
	}
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if file.Reader != nil {
			_ = file.Reader.Close()
		}
	}()
	if file.Size > u.conf.Upload.MaxBytes {
		_ = file.Reader.Close()
		file.Reader = nil
		_ = u.deleteStagedUpload(ctx, row)
		return nil, nil, ErrTooLarge
	}
	reader, ok := file.Reader.(io.ReaderAt)
	if !ok {
		return nil, nil, errors.New("local package reader does not support random access")
	}
	parsed, err := u.parsePackage(ctx, reader, file.Size, row.Platform)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		log.Warn("staged package parse failed", log.String("upload_id", row.UploadId), log.String("platform", enums.Platform.String(row.Platform)), log.Err(err))
		_ = file.Reader.Close()
		file.Reader = nil
		_ = u.deleteStagedUpload(ctx, row)
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}

	iconKey := ""
	if len(parsed.IconPNG) > 0 {
		candidate := "builds/" + row.UploadId + "/icon.png"
		if err := u.store.SaveIcon(ctx, candidate, parsed.IconPNG); err != nil {
			log.Warn("staged icon save failed", log.String("upload_id", row.UploadId), log.Err(err))
		} else {
			iconKey = candidate
		}
	}

	saved, err := u.db.StagedUpload.UpdateOneID(row.Id).
		SetStatus(databasev1.StagedUploadStatus_STAGED_UPLOAD_STATUS_PARSED).
		SetAppTitle(parsed.AppTitle).
		SetBundleId(parsed.BundleID).
		SetBundleVersion(parsed.BundleVersion).
		SetBuildNumber(parsed.BuildNumber).
		SetIconKey(iconKey).
		SetProvision(provisionRow(parsed.Provision)).
		SetFileSize(file.Size).
		Save(ctx)
	if err != nil {
		return nil, nil, err
	}
	return saved, parsed.IconPNG, nil
}

// createReadyBuild publishes a staged upload as a ready build of projectID and
// removes the staged row, all inside tx.
func createReadyBuild(ctx context.Context, tx *db.Tx, staged *databasev1.StagedUpload, projectID int64, notes string) (*databasev1.Build, error) {
	saved, err := tx.Build.Create().
		SetUploadId(staged.UploadId).
		SetProjectId(projectID).
		SetUploadTokenId(0).
		SetPlatform(staged.Platform).
		SetStatus(databasev1.BuildStatus_BUILD_STATUS_READY).
		SetStorageKey(staged.StorageKey).
		SetAppTitle(staged.AppTitle).
		SetBundleId(staged.BundleId).
		SetBundleVersion(staged.BundleVersion).
		SetBuildNumber(staged.BuildNumber).
		SetReleaseNotes(notes).
		SetIconKey(staged.IconKey).
		SetProvision(staged.Provision).
		SetFileSize(staged.FileSize).
		SetReadyAt(time.Now().Unix()).
		Save(ctx)
	if err != nil {
		if protent.IsValidationError(err) {
			return nil, ErrInvalidParameter
		}
		return nil, err
	}
	if err := tx.StagedUpload.DeleteOneID(staged.Id).Exec(ctx); err != nil {
		return nil, err
	}
	return saved, nil
}

func (u *Usecase) commitStagedBuild(ctx context.Context, staged *databasev1.StagedUpload, p *databasev1.Project, notes string) (*databasev1.Build, error) {
	tx, err := u.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	saved, err := createReadyBuild(ctx, tx, staged, p.Id, notes)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	log.Info("staged upload finalized",
		log.String("upload_id", saved.UploadId),
		log.Int64("project_id", p.Id),
		log.String("bundle_id", saved.BundleId),
		log.String("version", saved.BundleVersion),
	)
	return saved, nil
}

func (u *Usecase) commitStagedProjectAndBuild(ctx context.Context, staged *databasev1.StagedUpload, name, slug, passwordHash, notes string) (*databasev1.Build, *databasev1.Project, error) {
	tx, err := u.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	p, err := tx.Project.Create().
		SetName(name).
		SetDescription("").
		SetSlug(slug).
		SetPlatform(staged.Platform).
		SetBundleId(staged.BundleId).
		SetPasswordHash(passwordHash).
		SetMaxBuilds(0).
		Save(ctx)
	if protent.IsValidationError(err) {
		return nil, nil, ErrInvalidParameter
	}
	if protent.IsConstraintError(err) {
		dupBundle, _ := tx.Project.Query().
			Where(project.PlatformEQ(staged.Platform), project.BundleIdEQ(staged.BundleId)).
			Exist(ctx)
		if dupBundle {
			return nil, nil, ErrDuplicateProject
		}
		return nil, nil, ErrDuplicateSlug
	}
	if err != nil {
		return nil, nil, err
	}

	saved, err := createReadyBuild(ctx, tx, staged, p.Id, notes)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	log.Info("staged upload created project and finalized",
		log.String("upload_id", saved.UploadId),
		log.Int64("project_id", p.Id),
		log.String("slug", slug),
		log.String("bundle_id", saved.BundleId),
	)
	return saved, p, nil
}

func (u *Usecase) projectByPlatformBundle(ctx context.Context, platform databasev1.Platform, bundleID string) (*databasev1.Project, error) {
	p, err := u.db.Project.Query().
		Where(project.PlatformEQ(platform), project.BundleIdEQ(bundleID)).
		Only(ctx)
	if protent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (u *Usecase) stagedByUploadID(ctx context.Context, uploadID string) (*databasev1.StagedUpload, error) {
	row, err := u.db.StagedUpload.Query().Where(stagedupload.UploadIdEQ(uploadID)).Only(ctx)
	if protent.IsNotFound(err) {
		return nil, ErrBuildNotFound
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (u *Usecase) deleteStagedUpload(ctx context.Context, row *databasev1.StagedUpload) error {
	if err := u.store.DeleteFile(ctx, row.StorageKey); err != nil && !errors.Is(err, storageerr.ErrNotFound) {
		return err
	}
	if row.IconKey != "" {
		if err := u.store.DeleteIcon(ctx, row.IconKey); err != nil && !errors.Is(err, storageerr.ErrNotFound) {
			log.Warn("staged icon delete failed", log.String("upload_id", row.UploadId), log.Err(err))
		}
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := u.db.StagedUpload.DeleteOneID(row.Id).Exec(cleanup); err != nil && !protent.IsNotFound(err) {
		log.Error("staged upload row delete failed after artifact removal", log.String("upload_id", row.UploadId), log.Err(err))
		return err
	}
	log.Info("staged upload deleted", log.String("upload_id", row.UploadId))
	return nil
}

func defaultProjectName(appTitle, bundleID string) string {
	candidate := strings.TrimSpace(appTitle)
	if candidate == "" {
		candidate = strings.TrimSpace(bundleID)
	}
	if candidate == "" {
		return "App"
	}
	runes := []rune(candidate)
	if len(runes) > 100 {
		candidate = strings.TrimSpace(string(runes[:100]))
	}
	if candidate == "" {
		return "App"
	}
	return candidate
}
