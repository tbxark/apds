package schema

import (
	"errors"
	"fmt"
	"regexp"
	"time"
	"unicode"
	"unicode/utf8"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tbxark/apds/internal/pkg/apppackage"
)

const uuidV4Body = `[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`

var (
	uploadIDPattern   = regexp.MustCompile(`^` + uuidV4Body + `$`)
	storageKeyPattern = regexp.MustCompile(`^builds/` + uuidV4Body + `/app\.(ipa|apk)$`)
	iconKeyPattern    = regexp.MustCompile(`^builds/` + uuidV4Body + `/icon\.png$`)
	bundleIDPattern   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,256}$`)
	slugPattern       = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`)
)

type Build struct{ ent.Schema }

func (Build) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("project_id").Positive().Immutable(),
		field.Int64("upload_token_id").Default(0).Immutable(),
		field.Int64("id").
			Unique().
			Immutable().
			DefaultFunc(nextIDFunc),
		field.String("upload_id").
			NotEmpty().
			Unique().
			Immutable().
			Validate(validateUploadID).
			Comment("Public identifier: lowercase UUIDv4. Appears in every public URL."),
		field.Enum("platform").
			Values("ios", "android").
			Immutable().
			Comment("Derived from the file extension the upload authorization was requested for."),
		field.Enum("status").
			Values("pending", "ready").
			Default("pending").
			Comment("pending: authorization issued, package not confirmed. ready: metadata parsed, public entry points live."),
		field.String("storage_key").
			NotEmpty().
			Unique().
			Immutable().
			Validate(validateStorageKey).
			Comment("Artifact key. The validator checks the shape only; the use case must keep the embedded upload id equal to upload_id."),
		field.String("app_title").
			Default("").
			Validate(validateParsedText(256)).
			Comment("Empty until the build is ready."),
		field.String("bundle_id").
			Default("").
			Validate(validateBundleID).
			Comment("Empty until the build is ready."),
		field.String("bundle_version").
			Default("").
			Validate(validateParsedText(64)).
			Comment("Empty until the build is ready."),
		field.String("build_number").
			Default("").
			Validate(validateParsedText(64)).
			Comment("iOS CFBundleVersion or Android versionCode; empty until ready."),
		field.String("release_notes").
			Default("").
			Validate(validateMultilineText(4000)).
			Comment("Optional release changelog provided at upload or edited in the console."),
		field.String("icon_key").
			Default("").
			Validate(validateIconKey).
			Comment("Optional extracted PNG icon key under storage root."),
		field.JSON("provision", apppackage.Provision{}).
			Optional().
			Comment("Provisioning profile embedded in an iOS package; zero value when absent."),
		field.Int64("download_count").
			Default(0).
			NonNegative().
			Comment("Number of authorized package downloads."),
		field.Int64("file_size").
			Default(0).
			Comment("Artifact size in bytes; 0 until the build is ready."),
		field.Int64("created_at").
			Immutable().
			DefaultFunc(func() int64 { return time.Now().Unix() }),
		field.Int64("updated_at").
			DefaultFunc(func() int64 { return time.Now().Unix() }).
			UpdateDefault(func() int64 { return time.Now().Unix() }),
		field.Int64("ready_at").
			Default(0).
			Comment("Confirmation timestamp; 0 while pending."),
	}
}

func (Build) Indexes() []ent.Index {
	return []ent.Index{
		// Latest ready build for one bundle ID and platform.
		index.Fields("bundle_id", "platform", "status", "created_at"),
		index.Fields("project_id", "id"),
		index.Fields("project_id", "status", "id"),
		// Sweep of pending builds older than the configured TTL.
		index.Fields("status", "created_at"),
	}
}

func validateUploadID(v string) error {
	if !uploadIDPattern.MatchString(v) {
		return errors.New("must be a lowercase UUIDv4")
	}
	return nil
}

func validateStorageKey(v string) error {
	if !storageKeyPattern.MatchString(v) {
		return errors.New("must be builds/<upload_id>/app.ipa or builds/<upload_id>/app.apk")
	}
	return nil
}

func validateIconKey(v string) error {
	if v == "" {
		return nil
	}
	if !iconKeyPattern.MatchString(v) {
		return errors.New("must be builds/<upload_id>/icon.png")
	}
	return nil
}

// ValidSlug reports whether s is an acceptable project short-link slug.
func ValidSlug(s string) bool { return slugPattern.MatchString(s) }

func validateSlug(v string) error {
	if !ValidSlug(v) {
		return errors.New("must be 1-64 lowercase letters, digits, or hyphens")
	}
	return nil
}

func validateMultilineText(maxRunes int) func(string) error {
	return func(v string) error {
		if v == "" {
			return nil
		}
		if utf8.RuneCountInString(v) > maxRunes {
			return fmt.Errorf("must be at most %d characters", maxRunes)
		}
		for _, r := range v {
			if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
				return errors.New("must not contain control characters")
			}
		}
		return nil
	}
}

func validateBundleID(v string) error {
	if v == "" {
		return nil
	}
	if !bundleIDPattern.MatchString(v) {
		return errors.New("must match ^[A-Za-z0-9._-]{1,256}$")
	}
	return nil
}

// validateParsedText guards metadata read out of an uploaded package. The empty
// string is accepted because a pending build has no parsed metadata yet; when
// present the value must be free of control characters and no longer than
// maxRunes runes, since it is interpolated into the install page and the iOS
// manifest.
func validateParsedText(maxRunes int) func(string) error {
	return func(v string) error {
		if v == "" {
			return nil
		}
		if utf8.RuneCountInString(v) > maxRunes {
			return fmt.Errorf("must be at most %d characters", maxRunes)
		}
		for _, r := range v {
			if unicode.IsControl(r) {
				return errors.New("must not contain control characters")
			}
		}
		return nil
	}
}

func (Build) Edges() []ent.Edge {
	return []ent.Edge{edge.From("project", Project.Type).Ref("builds").Field("project_id").Unique().Required().Immutable()}
}
