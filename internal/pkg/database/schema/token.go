package schema

import (
	"errors"
	"regexp"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

var (
	tokenNamePattern   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	tokenPrefixPattern = regexp.MustCompile(`^[0-9A-Za-z]{8}$`)
	tokenHashPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Token struct{ ent.Schema }

func (Token) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("project_id").Positive().Immutable(),
		field.Int64("id").
			Unique().
			Immutable().
			DefaultFunc(nextIDFunc),
		field.String("name").
			NotEmpty().
			Validate(validateTokenName).
			Comment("Human-readable label; not unique."),
		field.String("prefix").
			NotEmpty().
			Immutable().
			Validate(validateTokenPrefix).
			Comment("First 8 characters of the secret, for display only."),
		field.String("token_hash").
			NotEmpty().
			Unique().
			Immutable().
			Validate(validateTokenHash).
			Comment("Hex SHA-256 of the secret. The secret itself is never stored."),
		field.Int64("created_at").
			Immutable().
			DefaultFunc(func() int64 { return time.Now().Unix() }),
		field.Int64("last_used_at").
			Default(0).
			Comment("Last successful authentication; 0 when never used."),
		field.Int64("revoked_at").
			Default(0).
			Comment("Revocation timestamp; 0 while the token is active."),
	}
}

func validateTokenName(v string) error {
	if !tokenNamePattern.MatchString(v) {
		return errors.New("must match ^[A-Za-z0-9._-]{1,64}$")
	}
	return nil
}

func validateTokenPrefix(v string) error {
	if !tokenPrefixPattern.MatchString(v) {
		return errors.New("must be 8 alphanumeric characters")
	}
	return nil
}

func validateTokenHash(v string) error {
	if !tokenHashPattern.MatchString(v) {
		return errors.New("must be 64 lowercase hexadecimal characters")
	}
	return nil
}

func (Token) Indexes() []ent.Index {
	return []ent.Index{index.Fields("project_id", "revoked_at", "id")}
}

func (Token) Edges() []ent.Edge {
	return []ent.Edge{edge.From("project", Project.Type).Ref("tokens").Field("project_id").Unique().Required().Immutable()}
}
