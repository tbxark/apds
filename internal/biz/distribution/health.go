package distribution

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/tbxark/apds/internal/pkg/database/ent/systemkv"
)

const healthTimeout = 3 * time.Second

// CheckHealth reports whether the server can read its database and reach its
// storage directory, the two things every request depends on.
func (u *Usecase) CheckHealth(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	if _, err := u.db.SystemKV.Query().Where(systemkv.KeyEQ(signingKeyKVName)).Exist(ctx); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	info, err := os.Stat(u.conf.Storage.RootDir)
	if err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("storage: %s is not a directory", u.conf.Storage.RootDir)
	}
	return nil
}
