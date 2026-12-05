package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type AdminSession struct{ ent.Schema }

func (AdminSession) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").Unique().Immutable().DefaultFunc(nextIDFunc),
		field.String("session_hash").NotEmpty().Unique().Immutable(),
		field.String("admin_hash").NotEmpty().Immutable(),
		field.Int64("expires_at"),
		field.Int64("created_at").Immutable().DefaultFunc(func() int64 { return time.Now().Unix() }),
	}
}

func (AdminSession) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("expires_at"),
	}
}
