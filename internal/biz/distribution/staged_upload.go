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

	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/storage"
	"github.com/go-sphere/sphere/storage/storageerr"
	"github.com/google/uuid"
	"github.com/tbxark/apds/internal/pkg/apppackage"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/project"
	"github.com/tbxark/apds/internal/pkg/database/ent/stagedupload"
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
	Build          *ent.Build
	Project        *ent.Project
	ProjectCreated bool
}

// InspectResult holds the parsed metadata preview and matching project for a staged upload.
type InspectResult struct {
	UploadID       string
	Platform       stagedupload.Platform
	AppTitle       string
	BundleID       string
	BundleVersion  string
	BuildNumber    string
	FileSize       int64
	IconDataURL    string
	Provision      apppackage.Provision
	MatchedProject *ent.Project
	SuggestedSlug  string
}

func (u *Usecase) createStagedUpload(ctx context.Context, fileName string) (UploadGrant, error) {
	ext := strings.ToLower(filepath.Ext(fileName))
	var platform stagedupload.Platform
	switch ext {
	case ".ipa":
		platform = stagedupload.PlatformIos
	case ".apk":
		platform = stagedupload.PlatformAndroid
	default:
		return UploadGrant{}, ErrInvalidFileType
	}
	uploadID := uuid.NewString()
	key := "builds/" + uploadID + "/app" + ext
	ttl := time.Duration(u.conf.FileServer.KeyTTLSeconds) * time.Second
	expiresAt := time.Now().Add(ttl).UTC()
	auth, err := u.files.GenerateUploadAuth(ctx, storage.UploadAuthRequest{
		FileName: "app" + ext,
		Dir:      uploadID,
	})
	if err != nil {
		return UploadGrant{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if auth.File.Key != key {
		return UploadGrant{}, fmt.Errorf("%w: storage key %q", ErrStorage, auth.File.Key)
	}
	if _, err := u.db.StagedUpload.Create().
		SetUploadID(uploadID).
		SetPlatform(platform).
		SetStorageKey(key).
		Save(ctx); err != nil {
		return UploadGrant{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("staged upload authorized", log.String("upload_id", uploadID), log.String("platform", string(platform)))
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

	lock := u.store.lock(uploadID)
	lock.Lock()
	defer lock.Unlock()

	row, err := u.stagedByUploadID(ctx, uploadID)
	if err != nil {
		return InspectResult{}, err
	}
	row, iconPNG, err := u.ensureStagedParsedLocked(ctx, row)
	if err != nil {
		return InspectResult{}, err
	}

	matched, err := u.projectByPlatformBundle(ctx, project.Platform(row.Platform), row.BundleID)
	if err != nil {
		return InspectResult{}, err
	}

	suggestedSlug := ""
	if matched == nil {
		defaultName := defaultProjectName(row.AppTitle, row.BundleID)
		suggestedSlug, err = u.allocateSlug(ctx, "", defaultName, row.BundleID, string(row.Platform), 0)
		if err != nil {
			return InspectResult{}, err
		}
	}

	iconDataURL := ""
	if len(iconPNG) > 0 {
		iconDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(iconPNG)
	}

	return InspectResult{
		UploadID:       row.UploadID,
		Platform:       row.Platform,
		AppTitle:       row.AppTitle,
		BundleID:       row.BundleID,
		BundleVersion:  row.BundleVersion,
		BuildNumber:    row.BuildNumber,
		FileSize:       row.FileSize,
		IconDataURL:    iconDataURL,
		Provision:      row.Provision,
		MatchedProject: matched,
		SuggestedSlug:  suggestedSlug,
	}, nil
}

// CancelStagedUpload deletes an unfinalized staged upload and its stored files.
func (u *Usecase) CancelStagedUpload(ctx context.Context, uploadID string) error {
	actor := RequestUploadActor(ctx)
	if !actor.Admin {
		return ErrForbidden
	}

	lock := u.store.lock(uploadID)
	lock.Lock()
	defer lock.Unlock()

	row, err := u.stagedByUploadID(ctx, uploadID)
	if errors.Is(err, ErrBuildNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return u.deleteStagedUpload(ctx, row)
}

func (u *Usecase) finalizeStagedLocked(ctx context.Context, row *ent.StagedUpload, notes string, opts FinalizeOptions) (*ent.Build, *ent.Project, bool, error) {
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
		return nil, nil, false, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if !exists {
		if time.Since(time.Unix(parsedRow.CreatedAt, 0)) > time.Duration(u.conf.FileServer.KeyTTLSeconds)*time.Second+uploadGrace {
			return nil, nil, false, ErrUploadExpired
		}
		return nil, nil, false, ErrUploadNotReady
	}

	projPlatform := project.Platform(parsedRow.Platform)
	matched, err := u.projectByPlatformBundle(ctx, projPlatform, parsedRow.BundleID)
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
		name = defaultProjectName(parsedRow.AppTitle, parsedRow.BundleID)
	}
	hash, err := projectPassword(createOpts.Password)
	if err != nil {
		return nil, nil, false, err
	}
	slug, err := u.allocateSlug(ctx, createOpts.Slug, name, parsedRow.BundleID, string(parsedRow.Platform), 0)
	if err != nil {
		return nil, nil, false, err
	}

	saved, createdProj, err := u.commitStagedProjectAndBuild(ctx, parsedRow, name, slug, hash, notes)
	if err != nil {
		return nil, nil, false, err
	}
	return saved, createdProj, true, nil
}

func (u *Usecase) ensureStagedParsedLocked(ctx context.Context, row *ent.StagedUpload) (*ent.StagedUpload, []byte, error) {
	if row.Status == stagedupload.StatusParsed {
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
		if time.Since(time.Unix(row.CreatedAt, 0)) > time.Duration(u.conf.FileServer.KeyTTLSeconds)*time.Second+uploadGrace {
			return nil, nil, ErrUploadExpired
		}
		return nil, nil, ErrUploadNotReady
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrStorage, err)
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
		return nil, nil, fmt.Errorf("%w: local package reader does not support random access", ErrStorage)
	}
	parsed, err := u.parsePackage(ctx, reader, file.Size, build.Platform(row.Platform))
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		log.Warn("staged package parse failed", log.String("upload_id", row.UploadID), log.String("platform", string(row.Platform)), log.Err(err))
		_ = file.Reader.Close()
		file.Reader = nil
		_ = u.deleteStagedUpload(ctx, row)
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}

	iconKey := ""
	if len(parsed.IconPNG) > 0 {
		candidate := "builds/" + row.UploadID + "/icon.png"
		if err := u.store.SaveIcon(ctx, candidate, parsed.IconPNG); err != nil {
			log.Warn("staged icon save failed", log.String("upload_id", row.UploadID), log.Err(err))
		} else {
			iconKey = candidate
		}
	}

	saved, err := u.db.StagedUpload.UpdateOneID(row.ID).
		SetStatus(stagedupload.StatusParsed).
		SetAppTitle(parsed.AppTitle).
		SetBundleID(parsed.BundleID).
		SetBundleVersion(parsed.BundleVersion).
		SetBuildNumber(parsed.BuildNumber).
		SetIconKey(iconKey).
		SetProvision(parsed.Provision).
		SetFileSize(file.Size).
		Save(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return saved, parsed.IconPNG, nil
}

func (u *Usecase) commitStagedBuild(ctx context.Context, staged *ent.StagedUpload, p *ent.Project, notes string) (*ent.Build, error) {
	tx, err := u.db.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer func() { _ = tx.Rollback() }()

	saved, err := tx.Build.Create().
		SetUploadID(staged.UploadID).
		SetProjectID(p.ID).
		SetUploadTokenID(0).
		SetPlatform(build.Platform(staged.Platform)).
		SetStatus(build.StatusReady).
		SetStorageKey(staged.StorageKey).
		SetAppTitle(staged.AppTitle).
		SetBundleID(staged.BundleID).
		SetBundleVersion(staged.BundleVersion).
		SetBuildNumber(staged.BuildNumber).
		SetReleaseNotes(notes).
		SetIconKey(staged.IconKey).
		SetProvision(staged.Provision).
		SetFileSize(staged.FileSize).
		SetReadyAt(time.Now().Unix()).
		Save(ctx)
	if err != nil {
		if ent.IsValidationError(err) {
			return nil, ErrInvalidParameter
		}
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if err := tx.StagedUpload.DeleteOneID(staged.ID).Exec(ctx); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("staged upload finalized",
		log.String("upload_id", saved.UploadID),
		log.Int64("project_id", p.ID),
		log.String("bundle_id", saved.BundleID),
		log.String("version", saved.BundleVersion),
	)
	return saved, nil
}

func (u *Usecase) commitStagedProjectAndBuild(ctx context.Context, staged *ent.StagedUpload, name, slug, passwordHash, notes string) (*ent.Build, *ent.Project, error) {
	tx, err := u.db.Tx(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer func() { _ = tx.Rollback() }()

	p, err := tx.Project.Create().
		SetName(name).
		SetDescription("").
		SetSlug(slug).
		SetPlatform(project.Platform(staged.Platform)).
		SetBundleID(staged.BundleID).
		SetPasswordHash(passwordHash).
		SetMaxBuilds(0).
		Save(ctx)
	if ent.IsValidationError(err) {
		return nil, nil, ErrInvalidParameter
	}
	if ent.IsConstraintError(err) {
		dupBundle, _ := u.db.Project.Query().
			Where(project.PlatformEQ(project.Platform(staged.Platform)), project.BundleIDEQ(staged.BundleID)).
			Exist(ctx)
		if dupBundle {
			return nil, nil, ErrDuplicateProject
		}
		return nil, nil, ErrDuplicateSlug
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}

	saved, err := tx.Build.Create().
		SetUploadID(staged.UploadID).
		SetProjectID(p.ID).
		SetUploadTokenID(0).
		SetPlatform(build.Platform(staged.Platform)).
		SetStatus(build.StatusReady).
		SetStorageKey(staged.StorageKey).
		SetAppTitle(staged.AppTitle).
		SetBundleID(staged.BundleID).
		SetBundleVersion(staged.BundleVersion).
		SetBuildNumber(staged.BuildNumber).
		SetReleaseNotes(notes).
		SetIconKey(staged.IconKey).
		SetProvision(staged.Provision).
		SetFileSize(staged.FileSize).
		SetReadyAt(time.Now().Unix()).
		Save(ctx)
	if err != nil {
		if ent.IsValidationError(err) {
			return nil, nil, ErrInvalidParameter
		}
		return nil, nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if err := tx.StagedUpload.DeleteOneID(staged.ID).Exec(ctx); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("staged upload created project and finalized",
		log.String("upload_id", saved.UploadID),
		log.Int64("project_id", p.ID),
		log.String("slug", slug),
		log.String("bundle_id", saved.BundleID),
	)
	return saved, p, nil
}

func (u *Usecase) projectByPlatformBundle(ctx context.Context, platform project.Platform, bundleID string) (*ent.Project, error) {
	p, err := u.db.Project.Query().
		Where(project.PlatformEQ(platform), project.BundleIDEQ(bundleID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return p, nil
}

func (u *Usecase) stagedByUploadID(ctx context.Context, uploadID string) (*ent.StagedUpload, error) {
	row, err := u.db.StagedUpload.Query().Where(stagedupload.UploadIDEQ(uploadID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrBuildNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return row, nil
}

func (u *Usecase) deleteStagedUpload(ctx context.Context, row *ent.StagedUpload) error {
	if err := u.store.DeleteFile(ctx, row.StorageKey); err != nil && !errors.Is(err, storageerr.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if row.IconKey != "" {
		if err := u.store.DeleteIcon(ctx, row.IconKey); err != nil && !errors.Is(err, storageerr.ErrNotFound) {
			log.Warn("staged icon delete failed", log.String("upload_id", row.UploadID), log.Err(err))
		}
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := u.db.StagedUpload.DeleteOneID(row.ID).Exec(cleanup); err != nil && !ent.IsNotFound(err) {
		log.Error("staged upload row delete failed after artifact removal", log.String("upload_id", row.UploadID), log.Err(err))
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("staged upload deleted", log.String("upload_id", row.UploadID))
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
