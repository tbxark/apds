package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

type SystemKV struct{ ent.Schema }

func (SystemKV) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").Unique().Immutable().DefaultFunc(nextIDFunc),
		field.String("key").NotEmpty().Unique().Immutable(),
		field.String("value").Sensitive(),
		field.Int64("updated_at").DefaultFunc(func() int64 { return time.Now().Unix() }).UpdateDefault(func() int64 { return time.Now().Unix() }),
	}
}
