package httpsrv

import (
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/go-sphere/httpx"
)

// slowPut serves PUT /up with a 1s whole-request read timeout and sends a body
// of chunks, pausing gap before each one. It reports whether the upload was
// accepted.
func slowPut(t *testing.T, idle time.Duration, chunks int, gap time.Duration) bool {
	t.Helper()
	engine, srv := newEngine("", Options{ReadTimeoutSeconds: 1})
	route := engine.Group("")
	if idle > 0 {
		route.Use(IdleReadDeadline(idle))
	}
	route.PUT("/up", func(ctx httpx.Context) error {
		if _, err := io.Copy(io.Discard, ctx.BodyReader()); err != nil {
			return err
		}
		return ctx.NoContent(http.StatusNoContent)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	pr, pw := io.Pipe()
	go func() {
		for range chunks {
			time.Sleep(gap)
			if _, err := pw.Write([]byte("x")); err != nil {
				return
			}
		}
		_ = pw.Close()
	}()
	req, err := http.NewRequest(http.MethodPut, "http://"+ln.Addr().String()+"/up", pr)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusNoContent
}

func TestIdleReadDeadlineOutlivesReadTimeoutWhileBytesKeepArriving(t *testing.T) {
	// 6 chunks 400ms apart take 2.4s, more than the 1s read timeout.
	if !slowPut(t, 2*time.Second, 6, 400*time.Millisecond) {
		t.Fatal("a steady slow upload was cut off")
	}
	if slowPut(t, 0, 6, 400*time.Millisecond) {
		t.Fatal("without IdleReadDeadline the read timeout should cut the upload off")
	}
}

func TestIdleReadDeadlineStopsStalledUploads(t *testing.T) {
	if slowPut(t, 300*time.Millisecond, 2, 800*time.Millisecond) {
		t.Fatal("a stalled upload was accepted")
	}
}
