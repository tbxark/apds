package httpsrv

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-sphere/httpx"
)

func TestLimitBodyExceptTightensEverythingButUploads(t *testing.T) {
	engine, srv := newEngine("", Options{MaxBodyBytes: 1000})
	engine.Use(LimitBodyExcept(64, "/uploads/"))
	read := func(ctx httpx.Context) error {
		if _, err := io.Copy(io.Discard, ctx.BodyReader()); err != nil {
			return err
		}
		return ctx.NoContent(http.StatusNoContent)
	}
	engine.Group("").POST("/echo", read)
	engine.Group("").PUT("/uploads/:key", read)
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	do := func(method, path string, size int, chunked bool) int {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(strings.Repeat("a", size)))
		if err != nil {
			t.Fatal(err)
		}
		if chunked {
			req.ContentLength = 0
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for _, tc := range []struct {
		name    string
		method  string
		path    string
		size    int
		chunked bool
		want    int
	}{
		{"small body", "POST", "/echo", 64, false, http.StatusNoContent},
		{"declared length over the limit", "POST", "/echo", 65, false, http.StatusRequestEntityTooLarge},
		{"chunked body over the limit", "POST", "/echo", 65, true, http.StatusRequestEntityTooLarge},
		{"uploads keep the engine cap", "PUT", "/uploads/k", 900, false, http.StatusNoContent},
		{"uploads still stop at the engine cap", "PUT", "/uploads/k", 1001, false, http.StatusRequestEntityTooLarge},
	} {
		if got := do(tc.method, tc.path, tc.size, tc.chunked); got != tc.want {
			t.Errorf("%s: status = %d, want %d", tc.name, got, tc.want)
		}
	}
}
