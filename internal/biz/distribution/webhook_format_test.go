package distribution

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

var formatPayload = WebhookPayload{
	Event:   "build.published",
	Project: WebhookProject{Name: "Demo", Platform: "android", ProjectURL: "https://apps.example.com/p/demo"},
	Build: &WebhookBuild{
		AppTitle: "Demo App", BundleVersion: "1.2.0", BuildNumber: "42",
		ReleaseNotes: "Fix login\nFaster sync", InstallURL: "https://apps.example.com/get/abc",
	},
}

// messageText joins every key and string value of a JSON body, so tests read
// the message as the bot shows it rather than its JSON escapes.
func messageText(t *testing.T, body []byte) string {
	t.Helper()
	var decoded any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	var b strings.Builder
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, inner := range v {
				b.WriteString(k + "=")
				walk(inner)
				b.WriteString("\n")
			}
		case string:
			b.WriteString(v)
		}
	}
	walk(decoded)
	return b.String()
}

func TestChatWebhookMessagesCarryTheRelease(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for format, want := range map[string][]string{
		WebhookFormatSlack:    {"*Demo App* 1.2.0 (42) was published for Android", "<https://apps.example.com/get/abc|Install>", ">Fix login\n>Faster sync"},
		WebhookFormatWeCom:    {"msgtype=markdown", "Demo App 1.2.0 (42) 已发布", "平台：Android", "[点击安装](https://apps.example.com/get/abc)"},
		WebhookFormatDingTalk: {"msgtype=markdown", "title=Demo App 1.2.0 (42) 已发布", "Fix login"},
		WebhookFormatFeishu:   {"msg_type=text", "📦 Demo App 1.2.0 (42) 已发布", "安装：https://apps.example.com/get/abc"},
		WebhookFormatJSON:     {"event=build.published", "install_url=https://apps.example.com/get/abc"},
	} {
		msg, err := renderWebhook(format, "https://hooks.example.com/x", "", formatPayload, now)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		text := messageText(t, msg.body)
		for _, part := range want {
			if !strings.Contains(text, part) {
				t.Errorf("%s message %q lacks %q", format, text, part)
			}
		}
	}
	if _, err := renderWebhook("teams", "https://hooks.example.com/x", "", formatPayload, now); err == nil {
		t.Error("an unknown format must fail")
	}
}

func TestFeishuAndDingTalkMessagesAreSignedTheirWay(t *testing.T) {
	now := time.Unix(1_700_000_000, 123_000_000)
	const secret = "SEC-bot-secret"

	msg, err := renderWebhook(WebhookFormatFeishu, "https://open.feishu.cn/hook/x", secret, formatPayload, now)
	if err != nil {
		t.Fatal(err)
	}
	var feishu struct{ Timestamp, Sign string }
	if err := json.Unmarshal(msg.body, &feishu); err != nil {
		t.Fatal(err)
	}
	key := hmac.New(sha256.New, []byte("1700000000\n"+secret))
	if feishu.Timestamp != "1700000000" || feishu.Sign != base64.StdEncoding.EncodeToString(key.Sum(nil)) {
		t.Errorf("feishu signature = %+v", feishu)
	}

	msg, err = renderWebhook(WebhookFormatDingTalk, "https://oapi.dingtalk.com/robot/send?access_token=t", secret, formatPayload, now)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := url.Parse(msg.url)
	if err != nil {
		t.Fatal(err)
	}
	q := signed.Query()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("1700000000123\n" + secret))
	if q.Get("access_token") != "t" || q.Get("timestamp") != "1700000000123" || q.Get("sign") != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Errorf("dingtalk URL = %s", msg.url)
	}
}

func TestChatBotRejectionIsAFailedDelivery(t *testing.T) {
	var reply, signature string
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signature = r.Header.Get("X-APDS-Signature")
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()
	s := newAuditSite(t)
	s.uc.webhookClient = newWebhookClient(true)

	reply = `{"errcode":310000,"errmsg":"sign not match"}`
	if _, err := s.uc.sendWebhook(s.ctx, server.URL, "s", WebhookFormatDingTalk, formatPayload); err == nil || !strings.Contains(err.Error(), "sign not match") {
		t.Fatalf("dingtalk rejection = %v, want the bot's reason", err)
	}
	if signature != "" {
		t.Errorf("a chat format sent X-APDS-Signature %q", signature)
	}
	reply = `{"code":19021,"msg":"sign match fail"}`
	if _, err := s.uc.sendWebhook(s.ctx, server.URL, "s", WebhookFormatFeishu, formatPayload); err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("feishu rejection = %v", err)
	}
	reply = `{"errcode":0,"errmsg":"ok"}`
	if _, err := s.uc.sendWebhook(s.ctx, server.URL, "", WebhookFormatWeCom, formatPayload); err != nil {
		t.Fatalf("wecom success = %v", err)
	}
	if !strings.Contains(messageText(t, body), "msgtype=markdown") {
		t.Errorf("wecom body = %s", body)
	}
	// The JSON format keeps its own signature, and a code field in the reply
	// is the receiver's business, not a failure.
	reply = `{"code":1}`
	if _, err := s.uc.sendWebhook(s.ctx, server.URL, "s", WebhookFormatJSON, formatPayload); err != nil || !strings.HasPrefix(signature, "sha256=") {
		t.Fatalf("json delivery = %v, signature %q", err, signature)
	}
}
