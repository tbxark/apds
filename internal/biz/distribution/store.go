package distribution

import (
	"bytes"
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-sphere/protent"
	"github.com/go-sphere/sphere/storage"
	"github.com/go-sphere/sphere/storage/local"
	"github.com/go-sphere/sphere/storage/storageerr"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/db"
	"github.com/tbxark/apds/internal/pkg/database/db/build"
	"github.com/tbxark/apds/internal/pkg/database/db/stagedupload"
	"github.com/tbxark/apds/internal/pkg/database/db/token"
)

type ArtifactStore struct {
	*local.Client
	root  string
	db    *db.Client
	locks keyedLocks
}

// keyedLocks hands out one mutex per key and forgets it once nobody holds or
// awaits it, so operations on different uploads never wait for each other.
type keyedLocks struct {
	mu   sync.Mutex
	held map[string]*keyedLock
}

type keyedLock struct {
	sync.Mutex
	refs int
}

// lock blocks until key is free and returns the function that releases it.
func (k *keyedLocks) lock(key string) (unlock func()) {
	k.mu.Lock()
	l := k.held[key]
	if l == nil {
		if k.held == nil {
			k.held = make(map[string]*keyedLock)
		}
		l = &keyedLock{}
		k.held[key] = l
	}
	l.refs++
	k.mu.Unlock()

	l.Lock()
	return func() {
		l.Unlock()
		k.mu.Lock()
		if l.refs--; l.refs == 0 {
			delete(k.held, key)
		}
		k.mu.Unlock()
	}
}

func NewStore(conf config.Distribution, db *database.Handle) (*ArtifactStore, error) {
	client, err := local.NewClient(local.Config{RootDir: conf.Storage.RootDir})
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(conf.Storage.RootDir)
	if err != nil {
		return nil, err
	}
	return &ArtifactStore{Client: client, root: root, db: db.Client}, nil
}

// DeleteFile removes the file and then its builds/<upload id>/ directory once
// it is empty; the package and its icon share one directory.
func (s *ArtifactStore) DeleteFile(ctx context.Context, key string) error {
	if err := s.Client.DeleteFile(ctx, key); err != nil {
		return err
	}
	if dir := path.Dir(path.Clean(key)); dir != "." && dir != "/" && !strings.HasPrefix(dir, "..") {
		_ = os.Remove(filepath.Join(s.root, filepath.FromSlash(dir))) // fails harmlessly while files remain
	}
	return nil
}

// Upload, finalization and deletion share a lock for each upload ID. This
// keeps an in-flight PUT from publishing a file after its row was removed.
func (s *ArtifactStore) lock(uploadID string) (unlock func()) {
	return s.locks.lock(uploadID)
}

func (s *ArtifactStore) UploadFile(ctx context.Context, reader io.Reader, key string) (string, error) {
	defer s.lock(path.Base(path.Dir(key)))()

	row, err := s.db.Build.Query().
		Where(build.StorageKeyEQ(key), build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_PENDING)).
		Only(ctx)
	if protent.IsNotFound(err) {
		staged, stagedErr := s.db.StagedUpload.Query().
			Where(stagedupload.StorageKeyEQ(key), stagedupload.StatusEQ(databasev1.StagedUploadStatus_STAGED_UPLOAD_STATUS_PENDING)).
			Exist(ctx)
		if stagedErr != nil {
			return "", stagedErr
		}
		if !staged {
			return "", ErrUploadExpired
		}
		return s.Client.UploadFile(ctx, reader, key)
	}
	if err != nil {
		return "", err
	}
	if row.UploadTokenId != 0 {
		active, err := s.db.Token.Query().Where(token.IdEQ(row.UploadTokenId), token.RevokedAtEQ(0)).Exist(ctx)
		if err != nil {
			return "", err
		}
		if !active {
			return "", ErrForbidden
		}
	}
	return s.Client.UploadFile(ctx, reader, key)
}

func (s *ArtifactStore) DownloadFile(ctx context.Context, key string) (storage.DownloadResult, error) {
	ready, err := s.db.Build.Query().
		Where(build.StorageKeyEQ(key), build.StatusEQ(databasev1.BuildStatus_BUILD_STATUS_READY)).
		Exist(ctx)
	if err != nil {
		return storage.DownloadResult{}, err
	}
	if !ready {
		return storage.DownloadResult{}, storageerr.ErrNotFound
	}
	return s.Client.DownloadFile(ctx, key)
}

func (s *ArtifactStore) SaveIcon(ctx context.Context, key string, data []byte) error {
	_, err := s.Client.UploadFile(ctx, bytes.NewReader(data), key)
	return err
}

func (s *ArtifactStore) OpenIcon(ctx context.Context, key string) (storage.DownloadResult, error) {
	return s.Client.DownloadFile(ctx, key)
}

func (s *ArtifactStore) DeleteIcon(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	return s.DeleteFile(ctx, key)
}
