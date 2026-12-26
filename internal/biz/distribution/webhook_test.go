package distribution

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

func TestWebhookClientRefusesPrivateAddressesByDefault(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
	}))
	defer server.Close() // listens on 127.0.0.1

	s := newAuditSite(t)
	payload := WebhookPayload{Event: "webhook.test"}

	s.uc.webhookClient = newWebhookClient(false)
	if _, err := s.uc.sendWebhook(s.ctx, server.URL, "", "", payload); err == nil {
		t.Fatal("a loopback target was reached with allow_private off")
	}
	if hits.Load() != 0 {
		t.Fatalf("the loopback server was contacted %d times", hits.Load())
	}

	s.uc.webhookClient = newWebhookClient(true)
	if _, err := s.uc.sendWebhook(s.ctx, server.URL, "", "", payload); err != nil {
		t.Fatalf("allow_private on: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
}

func TestBlockedWebhookAddresses(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1":       true,
		"::1":             true,
		"10.1.2.3":        true,
		"172.16.0.1":      true,
		"192.168.1.1":     true,
		"169.254.169.254": true, // cloud metadata
		"100.64.0.1":      true, // carrier-grade NAT
		"0.0.0.0":         true,
		"::ffff:10.0.0.1": true, // IPv4-mapped
		"fd00::1":         true,
		"8.8.8.8":         false,
		"2606:4700::1111": false,
	} {
		if got := blockedWebhookIP(host); got != want {
			t.Errorf("blockedWebhookIP(%q) = %v, want %v", host, got, want)
		}
	}
}

// deliver publishes one build webhook to a server that answers with statuses
// in turn, and returns how many requests arrived once delivery settled.
func deliver(t *testing.T, statuses ...int) int32 {
	t.Helper()
	old := webhookRetryDelays
	webhookRetryDelays = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}
	t.Cleanup(func() { webhookRetryDelays = old })

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(hits.Add(1))
		w.WriteHeader(statuses[min(n, len(statuses))-1])
	}))
	defer server.Close()

	s := newAuditSite(t)
	s.uc.webhookClient = newWebhookClient(true)
	p := &databasev1.Project{Id: 1, Slug: "demo", WebhookUrl: server.URL}
	s.uc.dispatchBuildWebhook(p, &databasev1.Build{UploadId: idKept}, "ci")
	time.Sleep(300 * time.Millisecond)
	return hits.Load()
}

func TestWebhookRetriesServerErrorsUntilItSucceeds(t *testing.T) {
	if got := deliver(t, 500, 503, 200); got != 3 {
		t.Fatalf("requests = %d, want 3", got)
	}
}

func TestWebhookGivesUpAfterTheRetriesRunOut(t *testing.T) {
	if got := deliver(t, 502); got != 3 {
		t.Fatalf("requests = %d, want 3 (one try and two retries)", got)
	}
}

func TestWebhookDoesNotRetryAClientError(t *testing.T) {
	if got := deliver(t, 400, 200); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

// Chat webhooks carry their credentials in the URL; a failed delivery must
// not copy it into the error shown in the console or written to the log.
func TestWebhookFailureDoesNotRevealTheURL(t *testing.T) {
	s, p := newDeleteSite(t)
	_, err := s.uc.TestProjectWebhook(s.ctx, p.Id, "http://127.0.0.1:1/robot/send?access_token=s3cr3t-token", "", "")
	if err == nil {
		t.Fatal("delivery to a refused address succeeded")
	}
	if strings.Contains(err.Error(), "s3cr3t-token") || strings.Contains(err.Error(), "/robot/send") {
		t.Fatalf("webhook error reveals the URL: %v", err)
	}
}
