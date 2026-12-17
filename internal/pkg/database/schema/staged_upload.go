package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tbxark/apds/internal/pkg/apppackage"
)

// StagedUpload stores an administrator quick-upload artifact before it is bound
// to an existing or newly created project.
type StagedUpload struct{ ent.Schema }

func (StagedUpload) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").
			Unique().
			Immutable().
			DefaultFunc(nextIDFunc),
		field.String("upload_id").
			NotEmpty().
			Unique().
			Immutable().
			Validate(validateUploadID),
		field.Enum("platform").
			Values("ios", "android").
			Immutable(),
		field.Enum("status").
			Values("pending", "parsed").
			Default("pending"),
		field.String("storage_key").
			NotEmpty().
			Unique().
			Immutable().
			Validate(validateStorageKey),
		field.String("icon_key").
			Default("").
			Validate(validateIconKey),
		field.String("app_title").
			Default("").
			Validate(validateParsedText(256)),
		field.String("bundle_id").
			Default("").
			Validate(validateBundleID),
		field.String("bundle_version").
			Default("").
			Validate(validateParsedText(64)),
		field.String("build_number").
			Default("").
			Validate(validateParsedText(64)),
		field.JSON("provision", apppackage.Provision{}).
			Optional(),
		field.Int64("file_size").
			Default(0),
		field.Int64("created_at").
			Immutable().
			DefaultFunc(func() int64 { return time.Now().Unix() }),
		field.Int64("updated_at").
			DefaultFunc(func() int64 { return time.Now().Unix() }).
			UpdateDefault(func() int64 { return time.Now().Unix() }),
	}
}

func (StagedUpload) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("created_at"),
	}
}
