package distribution

import (
	"context"

	"github.com/tbxark/apds/internal/pkg/access"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/systemkv"
)

const firstRunAdminKVName = "first_run_admin_password_hash"

// LoadOrCreateFirstRunAdmin returns the bcrypt hash of the administrator
// password the server generated for itself, for a server with no sign-in
// method configured. The first call creates it; only then is password set,
// so the caller can show it once.
func (u *Usecase) LoadOrCreateFirstRunAdmin(ctx context.Context) (hash, password string, err error) {
	row, err := u.db.SystemKV.Query().Where(systemkv.KeyEQ(firstRunAdminKVName)).Only(ctx)
	if err == nil {
		return row.Value, "", nil
	}
	if !ent.IsNotFound(err) {
		return "", "", err
	}
	password = access.GeneratePassword()
	if hash, err = access.HashAdminPassword(password); err != nil {
		return "", "", err
	}
	if _, err = u.db.SystemKV.Create().SetKey(firstRunAdminKVName).SetValue(hash).Save(ctx); err != nil {
		if !ent.IsConstraintError(err) {
			return "", "", err
		}
		// Another start created it first: use that one.
		row, err := u.db.SystemKV.Query().Where(systemkv.KeyEQ(firstRunAdminKVName)).Only(ctx)
		if err != nil {
			return "", "", err
		}
		return row.Value, "", nil
	}
	return hash, password, nil
}
