package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/sphere/server/httpz"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
)

// startTestWeb assembles and starts the server exactly as the app does —
// NewWebServer then Start on a real loopback listener — and returns its base
// URL. Start registers the routes and then blocks in ListenAndServe, so the
// test waits for the port to accept connections instead of touching the engine
// while Start is still mounting routes on it.
func startTestWeb(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	web := NewWebServer(Config{HTTP: HTTPConfig{Address: address}}, Lifecycle{
		Start: func(engine httpx.Engine) {
			engine.Group("/").POST("/echo", httpz.WithJson(func(ctx httpx.Context) (string, error) {
				var body struct {
					Name string `json:"name"`
				}
				if err := ctx.BindJSON(&body); err != nil {
					return "", err
				}
				return body.Name, nil
			}))
		},
	})
	startErr := make(chan error, 1)
	go func() { startErr <- web.Start(context.Background()) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = web.Stop(ctx)
		select {
		case err := <-startErr:
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				t.Errorf("server start: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("server did not stop")
		}
	})

	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return "http://" + address
		}
		select {
		case err := <-startErr:
			t.Fatalf("server start: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not accept connections: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type envelope struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

var client = &http.Client{Timeout: 2 * time.Second}

func do(t *testing.T, baseURL, method, path, body string) (int, envelope) {
	t.Helper()
	req, err := http.NewRequest(method, baseURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("%s %s: body is not JSON: %v; body=%q", method, path, err, raw)
	}
	return resp.StatusCode, env
}

func TestRouteContract(t *testing.T) {
	baseURL := startTestWeb(t)
	if status, env := do(t, baseURL, http.MethodPost, "/echo", `{"name":"Ada"}`); status != http.StatusOK || !env.Success || string(env.Data) != `"Ada"` {
		t.Fatalf("echo status = %d, response = %+v", status, env)
	}
	if status, _ := do(t, baseURL, http.MethodGet, "/echo", ""); status != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", status)
	}
	if status, _ := do(t, baseURL, http.MethodPost, "/missing", `{}`); status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
}

func TestOversizedBodyIsRejectedWith413(t *testing.T) {
	baseURL := startTestWeb(t)
	body := `{"name":"` + strings.Repeat("a", int(httpsrv.DefaultMaxBodyBytes)) + `"}`
	req, err := http.NewRequest(http.MethodPost, baseURL+"/echo", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	// The server answers 413 from the declared Content-Length without reading
	// the body, then closes the connection. Waiting for that answer
	// (Expect: 100-continue) keeps the client from streaming a body the server
	// will not read, which would race the close and fail as a connection reset.
	req.Header.Set("Expect", "100-continue")
	transport := &http.Transport{ExpectContinueTimeout: time.Second}
	defer transport.CloseIdleConnections()
	resp, err := (&http.Client{Timeout: 2 * time.Second, Transport: transport}).Do(req)
	if err != nil {
		t.Fatalf("POST /echo: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("body is not JSON: %v; body=%q", err, raw)
	}
	if resp.StatusCode != http.StatusRequestEntityTooLarge || env.Success {
		t.Fatalf("status = %d success = %v, want 413 false; message=%q", resp.StatusCode, env.Success, env.Message)
	}
}
