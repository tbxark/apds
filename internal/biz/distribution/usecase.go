package distribution

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql"
	"github.com/go-sphere/sphere/cache/memory"
	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/storage"
	"github.com/go-sphere/sphere/storage/fileserver"
	"github.com/go-sphere/sphere/storage/storageerr"
	"github.com/google/uuid"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/apppackage"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/adminsession"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/project"
	"github.com/tbxark/apds/internal/pkg/database/ent/stagedupload"
	"github.com/tbxark/apds/internal/pkg/database/ent/systemkv"
	"github.com/tbxark/apds/internal/pkg/database/ent/token"
)

const (
	uploadGrace       = 60 * time.Second
	maxPackageParsers = 2
	signingKeyKVName  = "signing_key"
)

// Usecase owns build, project, token, and system workflows.
type Usecase struct {
	db         *ent.Client
	store      *ArtifactStore
	files      *fileserver.FileServer
	conf       config.Distribution
	parseSlots chan struct{}
}

func NewUsecase(db *database.Handle, store *ArtifactStore, files *fileserver.FileServer, conf config.Distribution) *Usecase {
	return &Usecase{
		db:         db.Client,
		store:      store,
		files:      files,
		conf:       conf,
		parseSlots: make(chan struct{}, maxPackageParsers),
	}
}

func NewFileServer(conf config.Distribution, store *ArtifactStore) (*fileserver.FileServer, error) {
	return fileserver.NewCDNAdapter(fileserver.Config{
		PutBase:      conf.FileServer.PutBase,
		GetBase:      conf.FileServer.GetBase,
		KeyTTL:       time.Duration(conf.FileServer.KeyTTLSeconds) * time.Second,
		Dir:          "builds",
		UploadNaming: storage.UploadNamingStrategyOriginal,
	}, memory.NewByteCache(), store,
		fileserver.WithOwnedCache(),
		fileserver.WithMaxUploadSize(conf.Upload.MaxBytes),
	)
}

// UploadGrant is a one-time authorization to PUT a package.
type UploadGrant struct {
	UploadID     string
	UploadURL    string
	UploadMethod string
	ExpiresAt    time.Time
	MaxBytes     int64
}

type RecentBuildItem struct {
	Project *ent.Project
	Build   *ent.Build
}

type SystemOverview struct {
	ProjectCount      int64
	BuildCount        int64
	ReadyBuildCount   int64
	PendingBuildCount int64
	TotalFileSize     int64
	TotalDownloads    int64
	RecentBuilds      []RecentBuildItem
}

func (u *Usecase) CreateUpload(ctx context.Context, projectID int64, fileName string) (UploadGrant, error) {
	actor := RequestUploadActor(ctx)
	if !actor.Admin {
		if actor.TokenID == 0 || (projectID != 0 && projectID != actor.ProjectID) {
			return UploadGrant{}, ErrForbidden
		}
		projectID = actor.ProjectID
	} else if projectID == 0 {
		return u.createStagedUpload(ctx, fileName)
	}
	p, err := u.Project(ctx, projectID)
	if err != nil {
		return UploadGrant{}, err
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	var platform build.Platform
	switch ext {
	case ".ipa":
		platform = build.PlatformIos
	case ".apk":
		platform = build.PlatformAndroid
	default:
		return UploadGrant{}, ErrInvalidFileType
	}
	if string(platform) != string(p.Platform) {
		return UploadGrant{}, ErrPlatformMismatch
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
	// Only persist the row after creating the grant. If the insert fails,
	// the undisclosed grant expires in the in-memory cache.
	if _, err := u.db.Build.Create().
		SetUploadID(uploadID).
		SetProjectID(p.ID).
		SetUploadTokenID(actor.TokenID).
		SetPlatform(platform).
		SetStorageKey(key).
		Save(ctx); err != nil {
		return UploadGrant{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("upload authorized", log.String("upload_id", uploadID), log.String("platform", string(platform)))
	return UploadGrant{
		UploadID:     uploadID,
		UploadURL:    auth.Authorization.Value,
		UploadMethod: auth.Authorization.Method,
		ExpiresAt:    expiresAt,
		MaxBytes:     u.conf.Upload.MaxBytes,
	}, nil
}

func (u *Usecase) Finalize(ctx context.Context, uploadID string, opts FinalizeOptions) (FinalizeResult, error) {
	notes, err := sanitizeReleaseNotes(opts.ReleaseNotes)
	if err != nil {
		return FinalizeResult{}, err
	}

	lock := u.store.lock(uploadID)
	lock.Lock()
	var (
		saved          *ent.Build
		proj           *ent.Project
		justReady      bool
		projectCreated bool
		uploadSource   string
	)
	saved, proj, justReady, err = u.finalizeLocked(ctx, uploadID, notes)
	if errors.Is(err, ErrBuildNotFound) {
		var staged *ent.StagedUpload
		staged, err = u.stagedByUploadID(ctx, uploadID)
		if err == nil {
			saved, proj, projectCreated, err = u.finalizeStagedLocked(ctx, staged, notes, opts)
			if err == nil {
				justReady = true
			}
		}
	}
	lock.Unlock()
	if err != nil {
		return FinalizeResult{}, err
	}
	if proj == nil && saved != nil {
		proj, _ = u.Project(ctx, saved.ProjectID)
	}

	if justReady && proj != nil {
		if proj.MaxBuilds > 0 {
			u.EnforceProjectRetention(ctx, proj.ID, proj.MaxBuilds)
		}
		if proj.WebhookURL != "" {
			if saved.UploadTokenID == 0 {
				uploadSource = "admin"
			} else {
				names, _ := u.ResolveTokenNames(ctx, []int64{saved.UploadTokenID})
				uploadSource = UploadSource(saved, names)
			}
			u.dispatchBuildWebhook(proj, saved, uploadSource)
		}
	}
	return FinalizeResult{
		Build:          saved,
		Project:        proj,
		ProjectCreated: projectCreated,
	}, nil
}

func (u *Usecase) finalizeLocked(ctx context.Context, uploadID, notes string) (*ent.Build, *ent.Project, bool, error) {
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return nil, nil, false, err
	}
	actor := RequestUploadActor(ctx)
	if actor.Admin {
		if row.UploadTokenID != 0 {
			return nil, nil, false, ErrForbidden
		}
	} else if actor.TokenID == 0 || actor.TokenID != row.UploadTokenID || actor.ProjectID != row.ProjectID {
		return nil, nil, false, ErrForbidden
	}
	if row.Status == build.StatusReady {
		return row, nil, false, nil
	}
	file, err := u.store.Client.DownloadFile(ctx, row.StorageKey)
	if errors.Is(err, storageerr.ErrNotFound) {
		if time.Since(time.Unix(row.CreatedAt, 0)) > time.Duration(u.conf.FileServer.KeyTTLSeconds)*time.Second+uploadGrace {
			return nil, nil, false, ErrUploadExpired
		}
		return nil, nil, false, ErrUploadNotReady
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer func() {
		if file.Reader != nil {
			_ = file.Reader.Close()
		}
	}()
	if file.Size > u.conf.Upload.MaxBytes {
		return nil, nil, false, ErrTooLarge
	}
	reader, ok := file.Reader.(io.ReaderAt)
	if !ok {
		return nil, nil, false, fmt.Errorf("%w: local package reader does not support random access", ErrStorage)
	}
	parsed, err := u.parsePackage(ctx, reader, file.Size, row.Platform)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, false, ctx.Err()
		}
		log.Warn("package parse failed", log.String("upload_id", uploadID), log.String("platform", string(row.Platform)), log.Err(err))
		return nil, nil, false, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	p, err := u.Project(ctx, row.ProjectID)
	if err != nil {
		return nil, nil, false, err
	}
	if parsed.BundleID != p.BundleID {
		_ = file.Reader.Close()
		file.Reader = nil
		if err := u.deleteBuild(ctx, row); err != nil {
			return nil, nil, false, err
		}
		return nil, nil, false, ErrIdentifierMismatch
	}
	iconKey := ""
	if len(parsed.IconPNG) > 0 {
		candidate := "builds/" + row.UploadID + "/icon.png"
		if err := u.store.SaveIcon(ctx, candidate, parsed.IconPNG); err != nil {
			log.Warn("icon save failed", log.String("upload_id", uploadID), log.Err(err))
		} else {
			iconKey = candidate
		}
	}
	update := u.db.Build.UpdateOneID(row.ID)
	if row.UploadTokenID != 0 {
		update.Where(build.HasProjectWith(project.HasTokensWith(token.IDEQ(row.UploadTokenID), token.RevokedAtEQ(0))))
	}
	saved, err := update.
		SetStatus(build.StatusReady).
		SetAppTitle(parsed.AppTitle).
		SetBundleID(parsed.BundleID).
		SetBundleVersion(parsed.BundleVersion).
		SetBuildNumber(parsed.BuildNumber).
		SetReleaseNotes(notes).
		SetIconKey(iconKey).
		SetProvision(parsed.Provision).
		SetFileSize(file.Size).
		SetReadyAt(time.Now().Unix()).
		Save(ctx)
	if ent.IsNotFound(err) {
		return nil, nil, false, ErrForbidden
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("upload finalized",
		log.String("upload_id", uploadID),
		log.String("bundle_id", parsed.BundleID),
		log.String("version", parsed.BundleVersion),
		log.String("build_number", parsed.BuildNumber),
		log.Int64("file_size", file.Size),
	)
	return saved, p, true, nil
}

func (u *Usecase) UpdateBuild(ctx context.Context, uploadID, releaseNotes string) (*ent.Build, error) {
	notes, err := sanitizeReleaseNotes(releaseNotes)
	if err != nil {
		return nil, err
	}
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	saved, err := u.db.Build.UpdateOneID(row.ID).SetReleaseNotes(notes).Save(ctx)
	if ent.IsValidationError(err) {
		return nil, ErrInvalidParameter
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return saved, nil
}

func (u *Usecase) BatchDelete(ctx context.Context, uploadIDs []string) ([]string, error) {
	deleted := make([]string, 0, len(uploadIDs))
	for _, id := range uploadIDs {
		if err := u.Delete(ctx, id); err != nil {
			if errors.Is(err, ErrBuildNotFound) {
				continue
			}
			return deleted, err
		}
		deleted = append(deleted, id)
	}
	return deleted, nil
}

func (u *Usecase) parsePackage(ctx context.Context, reader io.ReaderAt, size int64, platform build.Platform) (apppackage.Info, error) {
	select {
	case <-ctx.Done():
		return apppackage.Info{}, ctx.Err()
	case u.parseSlots <- struct{}{}:
		defer func() { <-u.parseSlots }()
	}
	if err := ctx.Err(); err != nil {
		return apppackage.Info{}, err
	}
	return apppackage.ParseReader(reader, size, string(platform))
}

func (u *Usecase) Get(ctx context.Context, uploadID string) (*ent.Build, error) {
	return u.byUploadID(ctx, uploadID)
}

// Provision returns the provisioning profile stored with a ready build.
// It exposes device UDIDs, so it is restricted to administrators.
func (u *Usecase) Provision(ctx context.Context, uploadID string) (apppackage.Provision, error) {
	if !RequestUploadActor(ctx).Admin {
		return apppackage.Provision{}, ErrForbidden
	}
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return apppackage.Provision{}, err
	}
	return row.Provision, nil
}

func (u *Usecase) GetInstallable(ctx context.Context, uploadID string) (*ent.Build, error) {
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	if row.Status != build.StatusReady {
		return nil, ErrBuildNotFound
	}
	exists, err := u.store.IsFileExists(ctx, row.StorageKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if !exists {
		return nil, ErrBuildNotFound
	}
	return row, nil
}

// GetDownloadable resolves the canonical storage key to a published build and its access policy.
func (u *Usecase) GetDownloadable(ctx context.Context, key string) (*ent.Build, *ent.Project, error) {
	row, err := u.db.Build.Query().Where(build.StorageKeyEQ(key), build.StatusEQ(build.StatusReady)).
		WithProject().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil, ErrBuildNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	p, err := row.Edges.ProjectOrErr()
	return row, p, err
}

func (u *Usecase) GetIcon(ctx context.Context, uploadID string) (*ent.Build, *ent.Project, storage.DownloadResult, error) {
	row, err := u.db.Build.Query().
		Where(build.UploadIDEQ(uploadID), build.StatusEQ(build.StatusReady)).
		WithProject().
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil, storage.DownloadResult{}, ErrBuildNotFound
	}
	if err != nil {
		return nil, nil, storage.DownloadResult{}, err
	}
	if row.IconKey == "" {
		return nil, nil, storage.DownloadResult{}, ErrBuildNotFound
	}
	p, err := row.Edges.ProjectOrErr()
	if err != nil {
		return nil, nil, storage.DownloadResult{}, err
	}
	file, err := u.store.OpenIcon(ctx, row.IconKey)
	if errors.Is(err, storageerr.ErrNotFound) {
		return nil, nil, storage.DownloadResult{}, ErrBuildNotFound
	}
	if err != nil {
		return nil, nil, storage.DownloadResult{}, err
	}
	return row, p, file, nil
}

func (u *Usecase) IncrementDownloadCount(ctx context.Context, buildID int64) {
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := u.db.Build.UpdateOneID(buildID).AddDownloadCount(1).Exec(bg); err != nil {
		log.Warn("download count update failed", log.Int64("build_id", buildID), log.Err(err))
	}
}

func (u *Usecase) Delete(ctx context.Context, uploadID string) error {
	lock := u.store.lock(uploadID)
	lock.Lock()
	defer lock.Unlock()

	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return err
	}
	return u.deleteBuild(ctx, row)
}

func (u *Usecase) deleteBuild(ctx context.Context, row *ent.Build) error {
	if err := u.store.DeleteFile(ctx, row.StorageKey); err != nil {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if row.IconKey != "" {
		if err := u.store.DeleteIcon(ctx, row.IconKey); err != nil && !errors.Is(err, storageerr.ErrNotFound) {
			log.Warn("icon delete failed", log.String("upload_id", row.UploadID), log.Err(err))
		}
	}
	// Once the file is gone, finish deleting its row even if the caller left.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := u.db.Build.DeleteOneID(row.ID).Exec(cleanup); err != nil {
		log.Error("build row delete failed after artifact removal", log.String("upload_id", row.UploadID), log.Err(err))
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("build deleted", log.String("upload_id", row.UploadID))
	return nil
}

func (u *Usecase) Latest(ctx context.Context, bundleID string, platform build.Platform) (*ent.Build, error) {
	const batchSize = 32
	query := u.db.Build.Query().
		Where(build.BundleIDEQ(bundleID), build.PlatformEQ(platform), build.StatusEQ(build.StatusReady)).
		Order(build.ByCreatedAt(sql.OrderDesc()), build.ByID(sql.OrderDesc())).
		Limit(batchSize)
	var last *ent.Build
	for {
		batch := query.Clone()
		if last != nil {
			batch.Where(build.Or(
				build.CreatedAtLT(last.CreatedAt),
				build.And(build.CreatedAtEQ(last.CreatedAt), build.IDLT(last.ID)),
			))
		}
		rows, err := batch.All(ctx)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrStorage, err)
		}
		for _, row := range rows {
			exists, err := u.store.IsFileExists(ctx, row.StorageKey)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrStorage, err)
			}
			if exists {
				return row, nil
			}
		}
		if len(rows) < batchSize {
			return nil, ErrBundleNotFound
		}
		last = rows[len(rows)-1]
	}
}

func (u *Usecase) InstallURL(row *ent.Build) string {
	if row == nil || row.Status != build.StatusReady {
		return ""
	}
	return strings.TrimRight(u.conf.PublicBaseURL, "/") + "/get/" + row.UploadID
}

func (u *Usecase) IconURL(row *ent.Build) string {
	if row == nil || row.Status != build.StatusReady || row.IconKey == "" {
		return ""
	}
	return "/icons/" + row.UploadID
}

func (u *Usecase) FullIconURL(row *ent.Build) string {
	if row == nil || row.Status != build.StatusReady || row.IconKey == "" {
		return ""
	}
	return strings.TrimRight(u.conf.PublicBaseURL, "/") + "/icons/" + row.UploadID
}

func (u *Usecase) ResolveTokenNames(ctx context.Context, tokenIDs []int64) (map[int64]string, error) {
	uniq := make([]int64, 0, len(tokenIDs))
	seen := make(map[int64]struct{}, len(tokenIDs))
	for _, id := range tokenIDs {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	names := make(map[int64]string, len(uniq))
	if len(uniq) == 0 {
		return names, nil
	}
	rows, err := u.db.Token.Query().Where(token.IDIn(uniq...)).Select(token.FieldID, token.FieldName).All(ctx)
	if err != nil {
		return names, err
	}
	for _, row := range rows {
		names[row.ID] = row.Name
	}
	return names, nil
}

func UploadSource(row *ent.Build, tokenNames map[int64]string) string {
	if row == nil || row.UploadTokenID == 0 {
		return "admin"
	}
	if name, ok := tokenNames[row.UploadTokenID]; ok && name != "" {
		return name
	}
	return "token"
}

func (u *Usecase) GetOverview(ctx context.Context) (SystemOverview, error) {
	var out SystemOverview
	projectCount, err := u.db.Project.Query().Count(ctx)
	if err != nil {
		return out, err
	}
	out.ProjectCount = int64(projectCount)

	allBuilds, err := u.db.Build.Query().Select(
		build.FieldStatus,
		build.FieldFileSize,
		build.FieldDownloadCount,
	).All(ctx)
	if err != nil {
		return out, err
	}
	out.BuildCount = int64(len(allBuilds))
	for _, row := range allBuilds {
		if row.Status == build.StatusReady {
			out.ReadyBuildCount++
			out.TotalFileSize += row.FileSize
			out.TotalDownloads += row.DownloadCount
		} else {
			out.PendingBuildCount++
		}
	}
	if stagedCount, err := u.db.StagedUpload.Query().Where(stagedupload.IDGT(0)).Count(ctx); err == nil {
		out.PendingBuildCount += int64(stagedCount)
	}

	recentRows, err := u.db.Build.Query().
		Where(build.StatusEQ(build.StatusReady)).
		WithProject().
		Order(build.ByID(sql.OrderDesc())).
		Limit(8).
		All(ctx)
	if err != nil {
		return out, err
	}
	out.RecentBuilds = make([]RecentBuildItem, 0, len(recentRows))
	for _, row := range recentRows {
		if row.Edges.Project == nil {
			continue
		}
		out.RecentBuilds = append(out.RecentBuilds, RecentBuildItem{
			Project: row.Edges.Project,
			Build:   row,
		})
	}
	return out, nil
}

func (u *Usecase) LoadOrCreateSigningKey(ctx context.Context) ([32]byte, error) {
	var key [32]byte
	row, err := u.db.SystemKV.Query().Where(systemkv.KeyEQ(signingKeyKVName)).Only(ctx)
	if err == nil {
		raw, decodeErr := hex.DecodeString(row.Value)
		if decodeErr == nil && len(raw) == 32 {
			copy(key[:], raw)
			return key, nil
		}
	} else if !ent.IsNotFound(err) {
		return key, err
	}
	if _, err := rand.Read(key[:]); err != nil {
		return key, err
	}
	encoded := hex.EncodeToString(key[:])
	if _, err := u.db.SystemKV.Create().SetKey(signingKeyKVName).SetValue(encoded).Save(ctx); err != nil {
		// Handle concurrent creation gracefully by re-reading.
		if ent.IsConstraintError(err) {
			row, readErr := u.db.SystemKV.Query().Where(systemkv.KeyEQ(signingKeyKVName)).Only(ctx)
			if readErr == nil {
				raw, decodeErr := hex.DecodeString(row.Value)
				if decodeErr == nil && len(raw) == 32 {
					copy(key[:], raw)
					return key, nil
				}
			}
		}
		return key, err
	}
	return key, nil
}

func (u *Usecase) CreateAdminSession(ctx context.Context, sessionToken, adminHash string, ttl time.Duration) error {
	now := time.Now()
	_, err := u.db.AdminSession.Create().
		SetSessionHash(hashSessionToken(sessionToken)).
		SetAdminHash(adminHash).
		SetExpiresAt(now.Add(ttl).Unix()).
		Save(ctx)
	return err
}

// ValidateAdminSession reports whether the session exists, is unexpired, and
// was issued to an identity that accepted still approves.
func (u *Usecase) ValidateAdminSession(ctx context.Context, sessionToken string, accepted func(adminHash string) bool) (bool, error) {
	row, err := u.db.AdminSession.Query().
		Where(adminsession.SessionHashEQ(hashSessionToken(sessionToken))).
		Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !accepted(row.AdminHash) || time.Now().Unix() >= row.ExpiresAt {
		_ = u.db.AdminSession.DeleteOneID(row.ID).Exec(ctx)
		return false, nil
	}
	return true, nil
}

func (u *Usecase) DeleteAdminSession(ctx context.Context, sessionToken string) error {
	_, err := u.db.AdminSession.Delete().
		Where(adminsession.SessionHashEQ(hashSessionToken(sessionToken))).
		Exec(ctx)
	return err
}

func hashSessionToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func sanitizeReleaseNotes(raw string) (string, error) {
	notes := strings.TrimSpace(raw)
	if notes == "" {
		return "", nil
	}
	if utf8.RuneCountInString(notes) > 4000 {
		return "", ErrInvalidParameter
	}
	for _, r := range notes {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return "", ErrInvalidParameter
		}
	}
	return notes, nil
}

func (u *Usecase) byUploadID(ctx context.Context, uploadID string) (*ent.Build, error) {
	row, err := u.db.Build.Query().Where(build.UploadIDEQ(uploadID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrBuildNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return row, nil
}
