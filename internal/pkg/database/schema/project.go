package schema

import (
	"errors"
	"net/url"
	"time"
	"unicode/utf8"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Project struct{ ent.Schema }

func (Project) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").Unique().Immutable().DefaultFunc(nextIDFunc),
		field.String("name").NotEmpty().Validate(validateParsedText(100)),
		field.String("description").Default("").Validate(validateMultilineText(500)),
		field.String("slug").Unique().Validate(validateSlug),
		field.Enum("platform").Values("ios", "android").Immutable(),
		field.String("bundle_id").NotEmpty().Immutable().Validate(validateBundleID),
		field.String("password_hash").Default("").Sensitive(),
		field.Int64("access_version").Default(1),
		field.Int64("retired_downloads").
			Default(0).
			NonNegative().
			Comment("Downloads of builds that were deleted, kept so project totals survive cleanup."),
		field.Int("max_builds").Default(0).NonNegative(),
		field.String("webhook_url").Default("").Validate(validateWebhookURL),
		field.String("webhook_secret").Default("").Sensitive().Validate(validateParsedText(256)),
		field.Enum("webhook_format").
			Values("json", "feishu", "dingtalk", "wecom", "slack").
			Default("json").
			Comment("Body of the publish webhook: APDS JSON, or a chat message for that service's bot."),
		field.Int64("created_at").Immutable().DefaultFunc(func() int64 { return time.Now().Unix() }),
		field.Int64("updated_at").DefaultFunc(func() int64 { return time.Now().Unix() }).UpdateDefault(func() int64 { return time.Now().Unix() }),
	}
}

func (Project) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("builds", Build.Type),
		edge.To("tokens", Token.Type),
	}
}

func (Project) Indexes() []ent.Index {
	return []ent.Index{index.Fields("platform", "bundle_id").Unique()}
}

func validateWebhookURL(v string) error {
	if v == "" {
		return nil
	}
	if utf8.RuneCountInString(v) > 1024 {
		return errors.New("webhook url must be at most 1024 characters")
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("webhook url must be an absolute http(s) URL without credentials")
	}
	return nil
}
