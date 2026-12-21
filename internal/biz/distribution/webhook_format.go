package distribution

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Webhook formats. JSON is the APDS payload; the others are messages for the
// incoming-webhook bots of chat services.
const (
	WebhookFormatJSON     = "json"
	WebhookFormatFeishu   = "feishu"
	WebhookFormatDingTalk = "dingtalk"
	WebhookFormatWeCom    = "wecom"
	WebhookFormatSlack    = "slack"
)

func validWebhookFormat(format string) bool {
	switch format {
	case WebhookFormatJSON, WebhookFormatFeishu, WebhookFormatDingTalk, WebhookFormatWeCom, WebhookFormatSlack:
		return true
	}
	return false
}

// webhookNotesLimit bounds the release notes quoted in a chat message.
const webhookNotesLimit = 500

// webhookMessage is what a delivery sends: the URL, which DingTalk signing
// extends, and the body.
type webhookMessage struct {
	url  string
	body []byte
}

// renderWebhook builds the delivery for format. For Feishu and DingTalk a
// secret is the bot's signing secret and is applied their way; the JSON format
// signs with the X-APDS-Signature header instead, in sendWebhook.
func renderWebhook(format, targetURL, secret string, payload WebhookPayload, now time.Time) (webhookMessage, error) {
	var body any
	switch format {
	case "", WebhookFormatJSON:
		body = payload
	case WebhookFormatSlack:
		body = map[string]any{"text": slackText(payload)}
	case WebhookFormatWeCom:
		body = map[string]any{"msgtype": "markdown", "markdown": map[string]string{"content": chatMarkdown(payload)}}
	case WebhookFormatDingTalk:
		body = map[string]any{"msgtype": "markdown", "markdown": map[string]string{"title": chatTitle(payload), "text": chatMarkdown(payload)}}
		if secret != "" {
			targetURL = dingTalkSignedURL(targetURL, secret, now)
		}
	case WebhookFormatFeishu:
		msg := map[string]any{"msg_type": "text", "content": map[string]string{"text": chatText(payload)}}
		if secret != "" {
			stamp := strconv.FormatInt(now.Unix(), 10)
			msg["timestamp"] = stamp
			msg["sign"] = feishuSign(stamp, secret)
		}
		body = msg
	default:
		return webhookMessage{}, fmt.Errorf("unknown webhook format %q", format)
	}
	raw, err := json.Marshal(body)
	return webhookMessage{url: targetURL, body: raw}, err
}

// feishuSign is the signature of a Feishu custom bot: HMAC-SHA256 keyed with
// "timestamp\nsecret" over an empty message, base64-encoded.
func feishuSign(stamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(stamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// dingTalkSignedURL adds the timestamp and sign query parameters of a DingTalk
// custom bot: HMAC-SHA256 keyed with the secret over "timestamp\nsecret".
func dingTalkSignedURL(target, secret string, now time.Time) string {
	stamp := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(stamp + "\n" + secret))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	return target + sep + "timestamp=" + stamp + "&sign=" + url.QueryEscape(sign)
}

// chatBodyError reads the result code chat bots put in a 200 response. They
// answer 200 even when they reject a message, for example on a bad signature.
func chatBodyError(format, snippet string) error {
	if format == "" || format == WebhookFormatJSON || format == WebhookFormatSlack {
		return nil
	}
	var reply struct {
		Code    *int   `json:"code"`
		Msg     string `json:"msg"`
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if json.Unmarshal([]byte(snippet), &reply) != nil {
		return nil
	}
	switch {
	case reply.ErrCode != nil && *reply.ErrCode != 0:
		return fmt.Errorf("the bot rejected the message: %s (errcode %d)", reply.ErrMsg, *reply.ErrCode)
	case reply.Code != nil && *reply.Code != 0:
		return fmt.Errorf("the bot rejected the message: %s (code %d)", reply.Msg, *reply.Code)
	}
	return nil
}

func platformLabel(platform string) string {
	if platform == "android" {
		return "Android"
	}
	return "iOS"
}

func versionLabel(b *WebhookBuild) string {
	if b.BuildNumber == "" {
		return b.BundleVersion
	}
	return b.BundleVersion + " (" + b.BuildNumber + ")"
}

func appName(p WebhookPayload) string {
	if p.Build != nil && p.Build.AppTitle != "" {
		return p.Build.AppTitle
	}
	return p.Project.Name
}

func clipNotes(notes string) string {
	notes = strings.TrimSpace(notes)
	if utf8.RuneCountInString(notes) <= webhookNotesLimit {
		return notes
	}
	return string([]rune(notes)[:webhookNotesLimit]) + "…"
}

// Messages for Feishu, DingTalk and WeCom are in Chinese, the language of
// those services' users; Slack gets English.

func chatTitle(p WebhookPayload) string {
	if p.Build == nil {
		return "APDS 通知测试"
	}
	return appName(p) + " " + versionLabel(p.Build) + " 已发布"
}

func chatText(p WebhookPayload) string {
	if p.Build == nil {
		return "APDS 通知测试：项目「" + p.Project.Name + "」的发布通知已配置成功。\n" + p.Project.ProjectURL
	}
	lines := []string{
		"📦 " + chatTitle(p),
		"平台：" + platformLabel(p.Project.Platform),
		"项目：" + p.Project.Name,
	}
	if notes := clipNotes(p.Build.ReleaseNotes); notes != "" {
		lines = append(lines, "更新说明：\n"+notes)
	}
	lines = append(lines, "安装："+p.Build.InstallURL)
	return strings.Join(lines, "\n")
}

func chatMarkdown(p WebhookPayload) string {
	if p.Build == nil {
		return "### APDS 通知测试\n\n项目「" + p.Project.Name + "」的发布通知已配置成功。\n\n[打开项目](" + p.Project.ProjectURL + ")"
	}
	var b strings.Builder
	b.WriteString("### 📦 " + chatTitle(p) + "\n\n")
	b.WriteString("- 平台：" + platformLabel(p.Project.Platform) + "\n")
	b.WriteString("- 项目：" + p.Project.Name + "\n")
	if notes := clipNotes(p.Build.ReleaseNotes); notes != "" {
		b.WriteString("\n" + notes + "\n")
	}
	b.WriteString("\n[点击安装](" + p.Build.InstallURL + ")")
	return b.String()
}

func slackText(p WebhookPayload) string {
	if p.Build == nil {
		return "APDS test: publish notifications for *" + p.Project.Name + "* are set up. <" + p.Project.ProjectURL + "|Open the project>"
	}
	text := "📦 *" + appName(p) + "* " + versionLabel(p.Build) + " was published for " + platformLabel(p.Project.Platform) +
		". <" + p.Build.InstallURL + "|Install>"
	if notes := clipNotes(p.Build.ReleaseNotes); notes != "" {
		text += "\n>" + strings.ReplaceAll(notes, "\n", "\n>")
	}
	return text
}
