package distribution

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-sphere/protent"
	"github.com/go-sphere/sphere/cache/memory"
	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/storage"
	"github.com/go-sphere/sphere/storage/fileserver"
	"github.com/go-sphere/sphere/storage/storageerr"
	"github.com/google/uuid"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/apppackage"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/db"
	"github.com/tbxark/apds/internal/pkg/database/db/adminsession"
	"github.com/tbxark/apds/internal/pkg/database/db/build"
	"github.com/tbxark/apds/internal/pkg/database/db/enums"
	"github.com/tbxark/apds/internal/pkg/database/db/project"
	"github.com/tbxark/apds/internal/pkg/database/db/systemkv"
	"github.com/tbxark/apds/internal/pkg/database/db/token"
)

const (
	uploadGrace       = 60 * time.Second
	maxPackageParsers = 2
	signingKeyKVName  = "signing_key"
)

// Usecase owns build, project, token, and system workflows.
type Usecase struct {
	db         *db.Client
	store      *ArtifactStore
	files      *fileserver.FileServer
	conf       config.Distribution
	parseSlots chan struct{}
	// webhookClient delivers project webhooks.
	webhookClient *http.Client
	// pendingMu makes the pending-upload quota check and the insert that
	// consumes it one step.
	pendingMu sync.Mutex
}

func NewUsecase(db *database.Handle, store *ArtifactStore, files *fileserver.FileServer, conf config.Distribution) *Usecase {
	return &Usecase{
		db:         db.Client,
		store:      store,
		files:      files,
		conf:       conf,
		parseSlots: make(chan struct{}, maxPackageParsers),

		webhookClient: newWebhookClient(conf.Webhook.AllowPrivate),
	}
}

func NewFileServer(conf config.Distribution, store *ArtifactStore) (*fileserver.FileServer, error) {
	return fileserver.NewCDNAdapter(fileserver.Config{
		PutBase:      conf.UploadBaseURL(),
		GetBase:      conf.DownloadBaseURL(),
		KeyTTL:       conf.Upload.GrantTTL(),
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
	Project *databasev1.Project
	Build   *databasev1.Build
}

type SystemOverview struct {
	ProjectCount      int64
	BuildCount        int64
	ReadyBuildCount   int64
	PendingBuildCount int64
	TotalFileSize     int64
	TotalDownloads    int64
	RecentBuilds      []RecentBuildItem
	// Disk is the storage disk's space; HasDisk is false when it is unknown.
	Disk    DiskSpace
	HasDisk bool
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
	u.pendingMu.Lock()
	defer u.pendingMu.Unlock()
	if err := u.checkPendingQuota(ctx, actor.TokenID); err != nil {
		return UploadGrant{}, err
	}
	p, err := u.Project(ctx, projectID)
	if err != nil {
		return UploadGrant{}, err
	}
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
	if platform != p.Platform {
		return UploadGrant{}, ErrPlatformMismatch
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
	// Only persist the row after creating the grant. If the insert fails,
	// the undisclosed grant expires in the in-memory cache.
	if _, err := u.db.Build.Create().
		SetUploadId(uploadID).
		SetProjectId(p.Id).
		SetUploadTokenId(actor.TokenID).
		SetPlatform(platform).
		SetStorageKey(key).
		Save(ctx); err != nil {
		return UploadGrant{}, err
	}
	log.Info("upload authorized", log.String("upload_id", uploadID), log.String("platform", enums.Platform.String(platform)))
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

	saved, proj, justReady, projectCreated, err := u.finalizeUnderLock(ctx, uploadID, notes, opts)
	if err != nil {
		return FinalizeResult{}, err
	}
	if proj == nil && saved != nil {
		proj, _ = u.Project(ctx, saved.ProjectId)
	}

	if justReady && proj != nil {
		if proj.MaxBuilds > 0 {
			u.EnforceProjectRetention(ctx, proj.Id, int(proj.MaxBuilds))
		}
		if proj.WebhookUrl != "" {
			names, _ := u.ResolveTokenNames(ctx, []int64{saved.UploadTokenId})
			u.dispatchBuildWebhook(proj, saved, UploadSource(saved, names))
		}
	}
	return FinalizeResult{
		Build:          saved,
		Project:        proj,
		ProjectCreated: projectCreated,
	}, nil
}

// finalizeUnderLock holds the upload's lock for the whole finalize step, so a
// panic while parsing cannot leave it held and wedge later requests.
func (u *Usecase) finalizeUnderLock(ctx context.Context, uploadID, notes string, opts FinalizeOptions) (saved *databasev1.Build, proj *databasev1.Project, justReady, projectCreated bool, err error) {
	defer u.store.lock(uploadID)()
	saved, proj, justReady, err = u.finalizeLocked(ctx, uploadID, notes)
	if !errors.Is(err, ErrBuildNotFound) {
		return saved, proj, justReady, false, err
	}
	staged, err := u.stagedByUploadID(ctx, uploadID)
	if err != nil {
		return nil, nil, false, false, err
	}
	saved, proj, projectCreated, err = u.finalizeStagedLocked(ctx, staged, notes, opts)
	return saved, proj, err == nil, projectCreated, err
}

func (u *Usecase) finalizeLocked(ctx context.Context, uploadID, notes string) (*databasev1.Build, *databasev1.Project, bool, error) {
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return nil, nil, false, err
	}
	actor := RequestUploadActor(ctx)
	if actor.Admin {
		if row.UploadTokenId != 0 {
			return nil, nil, false, ErrForbidden
		}
	} else if actor.TokenID == 0 || actor.TokenID != row.UploadTokenId || actor.ProjectID != row.ProjectId {
		return nil, nil, false, ErrForbidden
	}
	if row.Status == databasev1.BuildStatus_BUILD_STATUS_READY {
		return row, nil, false, nil
	}
	file, err := u.store.Client.DownloadFile(ctx, row.StorageKey)
	if errors.Is(err, storageerr.ErrNotFound) {
		if time.Since(time.Unix(row.CreatedAt, 0)) > u.conf.Upload.GrantTTL()+uploadGrace {
			return nil, nil, false, ErrUploadExpired
		}
		return nil, nil, false, ErrUploadNotReady
	}
	if err != nil {
		return nil, nil, false, err
	}
	defer func() {
		if file.Reader != nil {
			_ = file.Reader.Close()
		}
	}()
	// discard removes an upload that can never be published, as the staged
	// path does, so it does not hold a pending slot until the sweep.
	discard := func(cause error) (*databasev1.Build, *databasev1.Project, bool, error) {
		_ = file.Reader.Close()
		file.Reader = nil
		if err := u.deleteBuild(ctx, row); err != nil {
			return nil, nil, false, err
		}
		return nil, nil, false, cause
	}
	if file.Size > u.conf.Upload.MaxBytes {
		return discard(ErrTooLarge)
	}
	reader, ok := file.Reader.(io.ReaderAt)
	if !ok {
		return nil, nil, false, errors.New("local package reader does not support random access")
	}
	parsed, err := u.parsePackage(ctx, reader, file.Size, row.Platform)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, false, ctx.Err()
		}
		log.Warn("package parse failed", log.String("upload_id", uploadID), log.String("platform", enums.Platform.String(row.Platform)), log.Err(err))
		return discard(fmt.Errorf("%w: %v", ErrInvalidPackage, err))
	}
	p, err := u.Project(ctx, row.ProjectId)
	if err != nil {
		return nil, nil, false, err
	}
	if parsed.BundleID != p.BundleId {
		return discard(ErrIdentifierMismatch)
	}
	iconKey := ""
	if len(parsed.IconPNG) > 0 {
		candidate := "builds/" + row.UploadId + "/icon.png"
		if err := u.store.SaveIcon(ctx, candidate, parsed.IconPNG); err != nil {
			log.Warn("icon save failed", log.String("upload_id", uploadID), log.Err(err))
		} else {
			iconKey = candidate
		}
	}
	update := u.db.Build.UpdateOneID(row.Id)
	if row.UploadTokenId != 0 {
		update.Where(build.HasProjectIdWith(project.HasTokenByProjectIdWith(token.IdEQ(row.UploadTokenId), token.RevokedAtEQ(0))))
	}
	saved, err := update.
		SetStatus(databasev1.BuildStatus_BUILD_STATUS_READY).
		SetAppTitle(parsed.AppTitle).
		SetBundleId(parsed.BundleID).
		SetBundleVersion(parsed.BundleVersion).
		SetBuildNumber(parsed.BuildNumber).
		SetReleaseNotes(notes).
		SetIconKey(iconKey).
		SetProvision(provisionRow(parsed.Provision)).
		SetFileSize(file.Size).
		SetReadyAt(time.Now().Unix()).
		Save(ctx)
	if protent.IsNotFound(err) {
		return nil, nil, false, ErrForbidden
	}
	if err != nil {
		return nil, nil, false, err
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

func (u *Usecase) UpdateBuild(ctx context.Context, uploadID, releaseNotes string) (*databasev1.Build, error) {
	notes, err := sanitizeReleaseNotes(releaseNotes)
	if err != nil {
		return nil, err
	}
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	saved, err := u.db.Build.UpdateOneID(row.Id).SetReleaseNotes(notes).Save(ctx)
	if protent.IsValidationError(err) {
		return nil, ErrInvalidParameter
	}
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func (u *Usecase) BatchDelete(ctx context.Context, uploadIDs []string) ([]string, error) {
	deleted := make([]string, 0, len(uploadIDs))
	var errs []error
	for _, id := range uploadIDs {
		if err := u.Delete(ctx, id); err != nil {
			if !errors.Is(err, ErrBuildNotFound) {
				errs = append(errs, err)
			}
			continue
		}
		deleted = append(deleted, id)
	}
	return deleted, errors.Join(errs...)
}

func (u *Usecase) parsePackage(ctx context.Context, reader io.ReaderAt, size int64, platform databasev1.Platform) (apppackage.Info, error) {
	select {
	case <-ctx.Done():
		return apppackage.Info{}, ctx.Err()
	case u.parseSlots <- struct{}{}:
		defer func() { <-u.parseSlots }()
	}
	if err := ctx.Err(); err != nil {
		return apppackage.Info{}, err
	}
	return apppackage.ParseReader(reader, size, enums.Platform.String(platform))
}

func (u *Usecase) Get(ctx context.Context, uploadID string) (*databasev1.Build, error) {
	return u.byUploadID(ctx, uploadID)
}

// Provision returns the provisioning profile stored with a ready build. Its type
// is empty, or the profile nil, when the package has none.
// It exposes device UDIDs, so it is restricted to administrators.
func (u *Usecase) Provision(ctx context.Context, uploadID string) (*databasev1.Provision, error) {
	if !RequestUploadActor(ctx).Admin {
		return nil, ErrForbidden
	}
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	return row.Provision, nil
}

func (u *Usecase) GetInstallable(ctx context.Context, uploadID string) (*databasev1.Build, error) {
	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	if row.Status != databasev1.BuildStatus_BUILD_STATUS_READY {
		return nil, ErrBuildNotFound
	}
	exists, err := u.store.IsFileExists(ctx, row.StorageKey)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrBuildNotFound
	}
	return row, nil
}

// GetDownloadable resolves the canonical storage key to a published build and its access policy.
func (u *Usecase) GetDownloadable(ctx context.Context, key string) (*databasev1.Build, *databasev1.Project, error) {
	row, err := u.db.Build.Query().Where(build.StorageKeyEQ(key), build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_READY)).
		Only(ctx)
	if protent.IsNotFound(err) {
		return nil, nil, ErrBuildNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	p, err := u.Project(ctx, row.ProjectId)
	return row, p, err
}

func (u *Usecase) GetIcon(ctx context.Context, uploadID string) (*databasev1.Build, *databasev1.Project, storage.DownloadResult, error) {
	row, err := u.db.Build.Query().
		Where(build.UploadIdEQ(uploadID), build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_READY)).
		Only(ctx)
	if protent.IsNotFound(err) {
		return nil, nil, storage.DownloadResult{}, ErrBuildNotFound
	}
	if err != nil {
		return nil, nil, storage.DownloadResult{}, err
	}
	if row.IconKey == "" {
		return nil, nil, storage.DownloadResult{}, ErrBuildNotFound
	}
	p, err := u.Project(ctx, row.ProjectId)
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
	defer u.store.lock(uploadID)()

	row, err := u.byUploadID(ctx, uploadID)
	if err != nil {
		return err
	}
	return u.deleteBuild(ctx, row)
}

func (u *Usecase) deleteBuild(ctx context.Context, row *databasev1.Build) error {
	if err := u.store.DeleteFile(ctx, row.StorageKey); err != nil {
		return err
	}
	if row.IconKey != "" {
		if err := u.store.DeleteIcon(ctx, row.IconKey); err != nil && !errors.Is(err, storageerr.ErrNotFound) {
			log.Warn("icon delete failed", log.String("upload_id", row.UploadId), log.Err(err))
		}
	}
	// Once the file is gone, finish deleting its row even if the caller left.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := u.deleteBuildRow(cleanup, row); err != nil {
		log.Error("build row delete failed after artifact removal", log.String("upload_id", row.UploadId), log.Err(err))
		return err
	}
	log.Info("build deleted", log.String("upload_id", row.UploadId))
	return nil
}

// deleteBuildRow removes the row and folds its download count into the project,
// so deleting old builds does not lower the project's download total.
func (u *Usecase) deleteBuildRow(ctx context.Context, row *databasev1.Build) error {
	tx, err := u.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Read the live count: downloads may have landed after row was loaded.
	current, err := tx.Build.Get(ctx, row.Id)
	if err != nil {
		return err
	}
	if current.DownloadCount > 0 {
		if err := tx.Project.UpdateOneID(current.ProjectId).AddRetiredDownloads(current.DownloadCount).Exec(ctx); err != nil {
			return err
		}
	}
	if err := tx.Build.DeleteOneID(row.Id).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (u *Usecase) InstallURL(row *databasev1.Build) string {
	return u.InstallURLAt(u.conf.PublicBaseURL, row)
}

// InstallURLAt is InstallURL on the given origin; see config.Distribution.BaseURLFor.
func (u *Usecase) InstallURLAt(base string, row *databasev1.Build) string {
	if row == nil || row.Status != databasev1.BuildStatus_BUILD_STATUS_READY {
		return ""
	}
	return strings.TrimRight(base, "/") + "/get/" + row.UploadId
}

func (u *Usecase) IconURL(row *databasev1.Build) string {
	if row == nil || row.Status != databasev1.BuildStatus_BUILD_STATUS_READY || row.IconKey == "" {
		return ""
	}
	return "/icons/" + row.UploadId
}

func (u *Usecase) FullIconURL(row *databasev1.Build) string {
	return u.FullIconURLAt(u.conf.PublicBaseURL, row)
}

// FullIconURLAt is FullIconURL on the given origin.
func (u *Usecase) FullIconURLAt(base string, row *databasev1.Build) string {
	if row == nil || row.Status != databasev1.BuildStatus_BUILD_STATUS_READY || row.IconKey == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/icons/" + row.UploadId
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
	rows, err := u.db.Token.Query().Where(token.IdIn(uniq...)).Select(token.FieldId, token.FieldName).All(ctx)
	if err != nil {
		return names, err
	}
	for _, row := range rows {
		names[row.Id] = row.Name
	}
	return names, nil
}

func UploadSource(row *databasev1.Build, tokenNames map[int64]string) string {
	if row == nil || row.UploadTokenId == 0 {
		return "admin"
	}
	if name, ok := tokenNames[row.UploadTokenId]; ok && name != "" {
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
	out.Disk, out.HasDisk = u.StorageDisk()

	var byStatus []struct {
		Status    string `json:"status"`
		Count     int64  `json:"n"`
		Size      int64  `json:"size"`
		Downloads int64  `json:"downloads"`
	}
	if err := u.db.Build.Query().GroupBy(build.FieldStatus).Aggregate(
		protent.As(protent.Count(), "n"),
		protent.As(protent.Sum(build.FieldFileSize), "size"),
		protent.As(protent.Sum(build.FieldDownloadCount), "downloads"),
	).Scan(ctx, &byStatus); err != nil {
		return out, err
	}
	for _, row := range byStatus {
		out.BuildCount += row.Count
		if row.Status == enums.BuildStatus.String(databasev1.BuildStatus_BUILD_STATUS_READY) {
			out.ReadyBuildCount += row.Count
			out.TotalFileSize += row.Size
			out.TotalDownloads += row.Downloads
		} else {
			out.PendingBuildCount += row.Count
		}
	}
	// Downloads of deleted builds are kept on their project.
	retired, err := u.db.Project.Query().Aggregate(protent.Sum(project.FieldRetiredDownloads)).Int(ctx)
	if err != nil {
		return out, err
	}
	out.TotalDownloads += int64(retired)
	// Staged uploads are pending uploads that have no build row yet.
	stagedCount, err := u.db.StagedUpload.Query().Count(ctx)
	if err != nil {
		return out, err
	}
	out.PendingBuildCount += int64(stagedCount)

	recentRows, err := u.db.Build.Query().
		Where(build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_READY)).
		Order(newestReadyFirst...).
		Limit(8).
		All(ctx)
	if err != nil {
		return out, err
	}
	projects, err := u.db.Build.LoadProjectId(ctx, recentRows...)
	if err != nil {
		return out, err
	}
	out.RecentBuilds = make([]RecentBuildItem, 0, len(recentRows))
	for _, row := range recentRows {
		p := projects[row.ProjectId]
		if p == nil {
			continue // deleted since the builds were read
		}
		out.RecentBuilds = append(out.RecentBuilds, RecentBuildItem{Project: p, Build: row})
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
	} else if !protent.IsNotFound(err) {
		return key, err
	}
	if _, err := rand.Read(key[:]); err != nil {
		return key, err
	}
	encoded := hex.EncodeToString(key[:])
	if _, err := u.db.SystemKV.Create().SetKey(signingKeyKVName).SetValue(encoded).Save(ctx); err != nil {
		// Handle concurrent creation gracefully by re-reading.
		if protent.IsConstraintError(err) {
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
	if protent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !accepted(row.AdminHash) || time.Now().Unix() >= row.ExpiresAt {
		_ = u.db.AdminSession.DeleteOneID(row.Id).Exec(ctx)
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
	if hasControl(notes, lineControls) {
		return "", ErrInvalidParameter
	}
	return notes, nil
}

// lineControls are the control characters that text of several lines may have.
const lineControls = "\n\r\t"

// hasControl reports whether s has a control character other than those of allowed.
func hasControl(s, allowed string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && !strings.ContainsRune(allowed, r)
	})
}

// provisionRow converts the profile of a package to the form it is stored in,
// nil when the package has none.
func provisionRow(p apppackage.Provision) *databasev1.Provision {
	if !p.Present() {
		return nil
	}
	return &databasev1.Provision{
		Name:      p.Name,
		Type:      p.Type,
		TeamName:  p.TeamName,
		ExpiresAt: p.ExpiresAt,
		Devices:   p.Devices,
	}
}

func (u *Usecase) byUploadID(ctx context.Context, uploadID string) (*databasev1.Build, error) {
	row, err := u.db.Build.Query().Where(build.UploadIdEQ(uploadID)).Only(ctx)
	if protent.IsNotFound(err) {
		return nil, ErrBuildNotFound
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}
