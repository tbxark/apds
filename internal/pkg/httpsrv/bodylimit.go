package httpsrv

import (
	"net/http"
	"strings"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/httpx/stdx"
)

// LimitBodyExcept caps request bodies at n bytes on every route except those
// under the given path prefixes. The engine-wide cap (Options.MaxBodyBytes) has
// to be as large as the biggest upload, which would let any endpoint buffer that
// much JSON; this tightens everything that is not an upload.
func LimitBodyExcept(n int64, prefixes ...string) httpx.Middleware {
	return func(next httpx.Handler) httpx.Handler {
		return func(ctx httpx.Context) error {
			for _, prefix := range prefixes {
				if strings.HasPrefix(ctx.Path(), prefix) {
					return next(ctx)
				}
			}
			native, ok := httpx.AsNativeContext[*stdx.Native](ctx)
			if !ok {
				return next(ctx)
			}
			w, req := native.Unwrap()
			if req.ContentLength > n {
				return &http.MaxBytesError{Limit: n}
			}
			req.Body = http.MaxBytesReader(w, req.Body, n)
			native.SetRequest(req)
			return next(ctx)
		}
	}
}
