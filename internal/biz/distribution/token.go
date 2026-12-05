package distribution

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-sphere/sphere/log"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/token"
)

// Authenticate checks a bearer secret. A failed last-used update does not
// reject the request.
func (u *Usecase) Authenticate(ctx context.Context, secret string) (*ent.Token, error) {
	if secret == "" {
		return nil, ErrInvalidParameter
	}
	row, err := u.db.Token.Query().Where(token.TokenHashEQ(database.HashToken(secret))).Only(ctx)
	if ent.IsNotFound(err) || (err == nil && row.RevokedAt != 0) {
		return nil, ErrInvalidParameter
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if time.Since(time.Unix(row.LastUsedAt, 0)) >= time.Minute {
		if _, err := u.db.Token.UpdateOneID(row.ID).SetLastUsedAt(time.Now().Unix()).Save(ctx); err != nil {
			log.Warn("token last_used update failed", log.Int64("token_id", row.ID), log.Err(err))
		}
	}
	return row, nil
}

func (u *Usecase) CreateToken(ctx context.Context, projectID int64, name string) (*ent.Token, string, error) {
	if _, err := u.Project(ctx, projectID); err != nil {
		return nil, "", err
	}
	row, secret, err := database.IssueToken(ctx, u.db.Token, projectID, name)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("token created", log.Int64("token_id", row.ID), log.String("name", name), log.String("prefix", row.Prefix))
	return row, secret, nil
}

func (u *Usecase) ListTokens(ctx context.Context, projectID, page int64, pageSize int) ([]*ent.Token, int, error) {
	if _, err := u.Project(ctx, projectID); err != nil {
		return nil, 0, err
	}
	query := u.db.Token.Query().Where(token.ProjectIDEQ(projectID), token.RevokedAtEQ(0))
	count, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if count == 0 || page > int64((count-1)/pageSize) {
		return nil, count, nil
	}
	rows, err := query.
		Order(token.ByID(sql.OrderDesc())).
		Limit(pageSize).
		Offset(int(page) * pageSize).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return rows, count, nil
}

func (u *Usecase) RevokeToken(ctx context.Context, id int64) error {
	row, err := u.db.Token.Get(ctx, id)
	if ent.IsNotFound(err) {
		return ErrTokenNotFound
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if row.RevokedAt != 0 {
		return nil
	}
	if _, err := u.db.Token.UpdateOneID(id).SetRevokedAt(time.Now().Unix()).Save(ctx); err != nil {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	log.Info("token revoked", log.Int64("token_id", id), log.String("name", row.Name))
	return nil
}
