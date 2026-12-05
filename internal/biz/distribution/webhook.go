package distribution

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-sphere/sphere/log"
	"github.com/tbxark/apds/internal/pkg/database/ent"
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

var webhookHTTPClient = &http.Client{
	Timeout: webhookTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (u *Usecase) dispatchBuildWebhook(p *ent.Project, row *ent.Build, uploadSource string) {
	if p == nil || strings.TrimSpace(p.WebhookURL) == "" {
		return
	}
	targetURL := p.WebhookURL
	secret := p.WebhookSecret
	payload := u.buildWebhookPayload("build.published", p, row, uploadSource)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), webhookTimeout)
		defer cancel()
		res, err := sendWebhook(ctx, targetURL, secret, payload)
		if err != nil {
			log.Warn("webhook delivery failed",
				log.Int64("project_id", p.ID),
				log.String("upload_id", row.UploadID),
				log.Err(err),
			)
			return
		}
		log.Info("webhook delivered",
			log.Int64("project_id", p.ID),
			log.String("upload_id", row.UploadID),
			log.Int("status_code", int(res.StatusCode)),
			log.Int64("duration_ms", res.DurationMs),
		)
	}()
}

func (u *Usecase) TestProjectWebhook(ctx context.Context, projectID int64, overrideURL, overrideSecret string) (WebhookResult, error) {
	p, err := u.Project(ctx, projectID)
	if err != nil {
		return WebhookResult{}, err
	}
	targetURL := strings.TrimSpace(overrideURL)
	if targetURL == "" {
		targetURL = strings.TrimSpace(p.WebhookURL)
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
	payload := u.buildWebhookPayload("webhook.test", p, nil, "admin")
	res, err := sendWebhook(ctx, targetURL, secret, payload)
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrWebhookFailed, err)
	}
	return res, nil
}

func (u *Usecase) buildWebhookPayload(event string, p *ent.Project, row *ent.Build, uploadSource string) WebhookPayload {
	slug := ProjectSlug(p)
	payload := WebhookPayload{
		Event:     event,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Project: WebhookProject{
			ID:         strconv.FormatInt(p.ID, 10),
			Name:       p.Name,
			Slug:       slug,
			Platform:   string(p.Platform),
			BundleID:   p.BundleID,
			ProjectURL: u.ProjectURL(slug),
		},
	}
	if row != nil {
		wb := &WebhookBuild{
			UploadID:      row.UploadID,
			AppTitle:      row.AppTitle,
			BundleID:      row.BundleID,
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

func sendWebhook(ctx context.Context, targetURL, secret string, payload WebhookPayload) (WebhookResult, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return WebhookResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return WebhookResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "APDS-Webhook/1.0")
	req.Header.Set("X-APDS-Event", payload.Event)
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(body)
		req.Header.Set("X-APDS-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	start := time.Now()
	resp, err := webhookHTTPClient.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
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
	return res, nil
}
