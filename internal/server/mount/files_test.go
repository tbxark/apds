package mount

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

func TestFilesAnswerHeadAndRange(t *testing.T) {
	env := newUpdateTestEnv(t)
	const id = "11111111-1111-4111-8111-111111111111"
	env.publish(t, id, "1.3.0", "50", databasev1.BuildStatus_BUILD_STATUS_READY, 1766000000) // writes the 7-byte body "package"
	path := "/files/builds/" + id + "/app.ipa"

	do := func(method, rng string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, req)
		return rec
	}

	get := do(http.MethodGet, "")
	if get.Code != http.StatusOK || get.Body.String() != "package" || get.Header().Get("Content-Length") != "7" ||
		get.Header().Get("Accept-Ranges") != "bytes" || !strings.HasPrefix(get.Header().Get("Content-Disposition"), "attachment") ||
		get.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("GET = %d %q %v", get.Code, get.Body.String(), get.Header())
	}

	head := do(http.MethodHead, "")
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "7" {
		t.Fatalf("HEAD = %d body %q %v", head.Code, head.Body.String(), head.Header())
	}

	part := do(http.MethodGet, "bytes=2-4")
	if part.Code != http.StatusPartialContent || part.Body.String() != "cka" || part.Header().Get("Content-Range") != "bytes 2-4/7" {
		t.Fatalf("Range = %d %q %v", part.Code, part.Body.String(), part.Header())
	}

	missing := httptest.NewRecorder()
	env.handler.ServeHTTP(missing, httptest.NewRequest(http.MethodHead, "/files/builds/"+id+"/nope.ipa", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing file HEAD = %d, want 404", missing.Code)
	}
}
