package distribution

import (
	"bytes"
	"context"
	"hash/maphash"
	"io"
	"path"
	"sync"

	"github.com/go-sphere/sphere/storage"
	"github.com/go-sphere/sphere/storage/local"
	"github.com/go-sphere/sphere/storage/storageerr"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/stagedupload"
	"github.com/tbxark/apds/internal/pkg/database/ent/token"
)

type ArtifactStore struct {
	*local.Client
	db    *ent.Client
	seed  maphash.Seed
	locks [256]sync.Mutex
}

func NewStore(conf config.Distribution, db *database.Handle) (*ArtifactStore, error) {
	client, err := local.NewClient(local.Config{RootDir: conf.Storage.RootDir})
	if err != nil {
		return nil, err
	}
	return &ArtifactStore{Client: client, db: db.Client, seed: maphash.MakeSeed()}, nil
}

// Upload, finalization and deletion share a lock for each upload ID. This
// keeps an in-flight PUT from publishing a file after its row was removed.
func (s *ArtifactStore) lock(uploadID string) *sync.Mutex {
	return &s.locks[maphash.String(s.seed, uploadID)%uint64(len(s.locks))]
}

func (s *ArtifactStore) UploadFile(ctx context.Context, reader io.Reader, key string) (string, error) {
	lock := s.lock(path.Base(path.Dir(key)))
	lock.Lock()
	defer lock.Unlock()

	row, err := s.db.Build.Query().
		Where(build.StorageKeyEQ(key), build.StatusEQ(build.StatusPending)).
		Only(ctx)
	if ent.IsNotFound(err) {
		staged, stagedErr := s.db.StagedUpload.Query().
			Where(stagedupload.StorageKeyEQ(key), stagedupload.StatusEQ(stagedupload.StatusPending)).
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
	if row.UploadTokenID != 0 {
		active, err := s.db.Token.Query().Where(token.IDEQ(row.UploadTokenID), token.RevokedAtEQ(0)).Exist(ctx)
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
		Where(build.StorageKeyEQ(key), build.StatusEQ(build.StatusReady)).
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
