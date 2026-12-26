package distribution

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-sphere/sphere/log"
	databasev1 "github.com/tbxark/apds/api/database/v1"
	"github.com/tbxark/apds/internal/pkg/database/db/enums"
)

const webhookTimeout = 10 * time.Second

type WebhookPayload struct {
	Event     string         `json:"event"`
	Timestamp string         `json:"timestamp"`
	Project   WebhookProject `json:"project"`
	Build     *WebhookBuild  `json:"build,omitempty"`
}

type WebhookProject struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Platform   string `json:"platform"`
	BundleID   string `json:"bundle_id"`
	ProjectURL string `json:"project_url"`
}

type WebhookBuild struct {
	UploadID      string `json:"upload_id"`
	AppTitle      string `json:"app_title"`
	BundleID      string `json:"bundle_id"`
	BundleVersion string `json:"bundle_version"`
	BuildNumber   string `json:"build_number,omitempty"`
	ReleaseNotes  string `json:"release_notes,omitempty"`
	FileSize      int64  `json:"file_size"`
	InstallURL    string `json:"install_url"`
	IconURL       string `json:"icon_url,omitempty"`
	UploadSource  string `json:"upload_source"`
	CreatedAt     string `json:"created_at"`
	ReadyAt       string `json:"ready_at,omitempty"`
}

type WebhookResult struct {
	StatusCode      int32
	ResponseSnippet string
	DurationMs      int64
}

// webhookRetryDelays is the wait before each retry of a failed delivery.
var webhookRetryDelays = []time.Duration{time.Second, 5 * time.Second}

var errWebhookAddress = errors.New("webhook target resolves to a private or loopback address; set distribution.webhook.allow_private to allow it")

// newWebhookClient builds the client that delivers webhooks. Unless private
// addresses are allowed it checks the address it is about to connect to, after
// DNS resolution, so a host name cannot be pointed at an internal service
// later. It ignores proxy settings in that case, since the check would then
// see the proxy instead of the target.
func newWebhookClient(allowPrivate bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if !allowPrivate {
		transport.Proxy = nil
		dialer := &net.Dialer{
			Timeout: 10 * time.Second,
			Control: func(_, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return err
				}
				if blockedWebhookIP(host) {
					return errWebhookAddress
				}
				return nil
			},
		}
		transport.DialContext = dialer.DialContext
	}
	return &http.Client{
		Timeout:   webhookTimeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// cgnat is the carrier-grade NAT range, which netip does not treat as private.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func blockedWebhookIP(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return true
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() || cgnat.Contains(addr)
}

// retryableWebhook reports whether a failed delivery is worth repeating: the
// request never got an answer, or the receiver was overloaded or broken.
func retryableWebhook(res WebhookResult, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errWebhookAddress) {
		return false
	}
	code := res.StatusCode
	return code == 0 || code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500
}

func (u *Usecase) dispatchBuildWebhook(p *databasev1.Project, row *databasev1.Build, uploadSource string) {
	if p == nil || strings.TrimSpace(p.WebhookUrl) == "" {
		return
	}
	targetURL := p.WebhookUrl
	secret := p.WebhookSecret
	format := enums.WebhookFormat.String(p.WebhookFormat)
	payload := u.buildWebhookPayload("build.published", p, row, uploadSource)
	go func() {
		for attempt := 0; ; attempt++ {
			ctx, cancel := context.WithTimeout(context.Background(), webhookTimeout)
			res, err := u.sendWebhook(ctx, targetURL, secret, format, payload)
			cancel()
			if err == nil {
				log.Info("webhook delivered",
					log.Int64("project_id", p.Id),
					log.String("upload_id", row.UploadId),
					log.Int("attempt", attempt+1),
					log.Int("status_code", int(res.StatusCode)),
					log.Int64("duration_ms", res.DurationMs),
				)
				return
			}
			if attempt >= len(webhookRetryDelays) || !retryableWebhook(res, err) {
				log.Warn("webhook delivery failed",
					log.Int64("project_id", p.Id),
					log.String("upload_id", row.UploadId),
					log.Int("attempts", attempt+1),
					log.Err(err),
				)
				return
			}
			time.Sleep(webhookRetryDelays[attempt])
		}
	}()
}

func (u *Usecase) TestProjectWebhook(ctx context.Context, projectID int64, overrideURL, overrideSecret, overrideFormat string) (WebhookResult, error) {
	p, err := u.Project(ctx, projectID)
	if err != nil {
		return WebhookResult{}, err
	}
	targetURL := strings.TrimSpace(overrideURL)
	if targetURL == "" {
		targetURL = strings.TrimSpace(p.WebhookUrl)
	}
	if targetURL == "" {
		return WebhookResult{}, ErrInvalidParameter
	}
	if err := validateWebhookTarget(targetURL); err != nil {
		return WebhookResult{}, ErrInvalidParameter
	}
	secret := overrideSecret
	if secret == "" {
		secret = p.WebhookSecret
	}
	format := overrideFormat
	if format == "" {
		format = enums.WebhookFormat.String(p.WebhookFormat)
	}
	if !validWebhookFormat(format) {
		return WebhookResult{}, ErrInvalidParameter
	}
	payload := u.buildWebhookPayload("webhook.test", p, nil, "admin")
	res, err := u.sendWebhook(ctx, targetURL, secret, format, payload)
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrWebhookFailed, err)
	}
	return res, nil
}

func (u *Usecase) buildWebhookPayload(event string, p *databasev1.Project, row *databasev1.Build, uploadSource string) WebhookPayload {
	slug := p.Slug
	payload := WebhookPayload{
		Event:     event,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Project: WebhookProject{
			ID:         strconv.FormatInt(p.Id, 10),
			Name:       p.Name,
			Slug:       slug,
			Platform:   enums.Platform.String(p.Platform),
			BundleID:   p.BundleId,
			ProjectURL: u.ProjectURL(slug),
		},
	}
	if row != nil {
		wb := &WebhookBuild{
			UploadID:      row.UploadId,
			AppTitle:      row.AppTitle,
			BundleID:      row.BundleId,
			BundleVersion: row.BundleVersion,
			BuildNumber:   row.BuildNumber,
			ReleaseNotes:  row.ReleaseNotes,
			FileSize:      row.FileSize,
			InstallURL:    u.InstallURL(row),
			UploadSource:  uploadSource,
			CreatedAt:     time.Unix(row.CreatedAt, 0).UTC().Format(time.RFC3339),
		}
		if row.IconKey != "" {
			wb.IconURL = u.FullIconURL(row)
		}
		if row.ReadyAt != 0 {
			wb.ReadyAt = time.Unix(row.ReadyAt, 0).UTC().Format(time.RFC3339)
		}
		payload.Build = wb
	}
	return payload
}

func (u *Usecase) sendWebhook(ctx context.Context, targetURL, secret, format string, payload WebhookPayload) (WebhookResult, error) {
	msg, err := renderWebhook(format, targetURL, secret, payload, time.Now())
	if err != nil {
		return WebhookResult{}, err
	}
	body := msg.body
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, msg.url, bytes.NewReader(body))
	if err != nil {
		return WebhookResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "APDS-Webhook/1.0")
	req.Header.Set("X-APDS-Event", payload.Event)
	if secret != "" && (format == "" || format == WebhookFormatJSON) {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(body)
		req.Header.Set("X-APDS-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	start := time.Now()
	resp, err := u.webhookClient.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		// *url.Error quotes the whole URL, and chat webhooks keep their
		// credentials in its path or query. Keep only the cause, which
		// names at most the host, out of logs and API errors.
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return WebhookResult{DurationMs: elapsed}, err
	}
	defer func() { _ = resp.Body.Close() }()
	snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	snippet := strings.TrimSpace(string(snippetBytes))
	res := WebhookResult{
		StatusCode:      int32(resp.StatusCode),
		ResponseSnippet: snippet,
		DurationMs:      elapsed,
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return res, fmt.Errorf("endpoint returned HTTP %d", resp.StatusCode)
	}
	return res, chatBodyError(format, snippet)
}
