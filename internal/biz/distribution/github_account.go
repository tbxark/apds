package distribution

import (
	"context"
	"strconv"
	"strings"

	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/systemkv"
)

const githubAccountKVPrefix = "github_account:"

// PinGitHubAccount binds a GitHub login to the numeric account ID that first
// signs in with it. GitHub frees a login when its owner renames, so a later
// sign-in under the same login from another account returns ErrForbidden
// instead of inheriting the console. Logins are case-insensitive.
func (u *Usecase) PinGitHubAccount(ctx context.Context, login string, accountID int64) error {
	if accountID <= 0 {
		return ErrForbidden
	}
	key := githubAccountKVPrefix + strings.ToLower(login)
	want := strconv.FormatInt(accountID, 10)
	row, err := u.db.SystemKV.Query().Where(systemkv.KeyEQ(key)).Only(ctx)
	if ent.IsNotFound(err) {
		_, err = u.db.SystemKV.Create().SetKey(key).SetValue(want).Save(ctx)
		if !ent.IsConstraintError(err) {
			return err
		}
		// Another sign-in pinned the login first; compare against it.
		row, err = u.db.SystemKV.Query().Where(systemkv.KeyEQ(key)).Only(ctx)
	}
	if err != nil {
		return err
	}
	if row.Value != want {
		return ErrForbidden
	}
	return nil
}
