package httpsrv

import (
	"io"
	"net/http"
	"time"

	"github.com/go-sphere/httpx"
	"github.com/go-sphere/httpx/stdx"
)

// IdleReadDeadline replaces the server-wide read deadline of a route with one
// that only fires when the client stops sending: the deadline is pushed back
// by idle before every read of the body. Use it on large uploads, where the
// whole-request ReadTimeout would cut off a slow but steady connection.
func IdleReadDeadline(idle time.Duration) httpx.Middleware {
	return func(next httpx.Handler) httpx.Handler {
		return func(ctx httpx.Context) error {
			if native, ok := httpx.AsNativeContext[*stdx.Native](ctx); ok {
				w, req := native.Unwrap()
				body := &idleBody{ReadCloser: req.Body, rc: http.NewResponseController(w), idle: idle}
				body.extend()
				req.Body = body
				native.SetRequest(req)
			}
			return next(ctx)
		}
	}
}

type idleBody struct {
	io.ReadCloser
	rc   *http.ResponseController
	idle time.Duration
}

func (b *idleBody) extend() { _ = b.rc.SetReadDeadline(time.Now().Add(b.idle)) }

func (b *idleBody) Read(p []byte) (int, error) {
	b.extend()
	return b.ReadCloser.Read(p)
}
