package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/go-sphere/sphere/utils/secure"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/pkg/database/db"
)

// HashToken produces the digest used to store and look up a bearer token.
func HashToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// IssueToken inserts a new token and returns its plaintext once.
func IssueToken(ctx context.Context, tokens *db.TokenClient, projectID int64, name string) (*databasev1.Token, string, error) {
	secret := secure.RandString(40)
	row, err := tokens.Create().
		SetProjectId(projectID).
		SetName(name).
		SetPrefix(secret[:8]).
		SetTokenHash(HashToken(secret)).
		Save(ctx)
	if err != nil {
		return nil, "", err
	}
	return row, secret, nil
}
