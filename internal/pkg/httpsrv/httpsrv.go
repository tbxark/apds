package httpsrv

import (
	"errors"
	"net/http"
	"strings"

	"buf.build/go/protovalidate"
	"github.com/go-sphere/httpx"
	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/server/httpz"
	"github.com/go-sphere/sphere/server/middleware/cors"
	"github.com/go-sphere/sphere/server/middleware/logger"
	"github.com/go-sphere/sphere/server/middleware/requestid"
)

func init() {
	httpz.SetDefaultErrorParser(func(err error) (int32, int32, string) {
		if ve, ok := errors.AsType[*protovalidate.ValidationError](err); ok {
			msgs := make([]string, 0, len(ve.Violations))
			for _, v := range ve.Violations {
				msgs = append(msgs, v.Proto.GetMessage())
			}
			return 0, http.StatusBadRequest, strings.Join(msgs, ",")
		}
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return 0, http.StatusRequestEntityTooLarge, http.StatusText(http.StatusRequestEntityTooLarge)
		}
		// httpz.ParseError, not httpx.ParseError: it also classifies the
		// storage sentinels (ErrNotFound, ErrDestExists, ErrFileNameInvalid),
		// which carry no status of their own and would render as 500.
		return httpz.ParseError(err)
	})
}

// UseCORS attaches CORS middleware when origins is non-empty. Like the access
// log it is registered on the engine: a preflight for an unmatched path still
// needs the headers.
func UseCORS(engine httpx.Engine, origins []string) error {
	if len(origins) == 0 {
		return nil
	}
	mw, err := cors.NewCORS(cors.WithAllowOrigins(origins...))
	if err != nil {
		return err
	}
	engine.Use(mw)
	return nil
}

// NewServer initializes and returns a new HTTP server engine configured with the specified address and middlewares.
//
// opts sets the timeouts, request body cap and trusted proxies; see Options.
// NewServer panics on an invalid trusted proxy, which Options.Validate reports.
//
// The engine-level middleware adds a request ID, access log and panic recovery, so every
// response carries X-Request-ID and the log entries carry request_id. The ID
// is generated per request unless Options.TrustRequestID keeps a well-formed
// one sent by the caller.
//
// The engine is the stdx adapter over plain net/http: it owns the *http.Server
// and implements httpx.TestRequester directly, so no wrapper is needed for
// in-process tests or for Stop. Engine.Stop drains with Shutdown and
// force-closes when the caller's context expires (httpx.Close, the same
// sequence httpz.StopServer performs).
func NewServer(name, addr string, opts Options) httpx.Engine {
	engine, _ := newEngine(addr, opts)
	lg := log.With(log.WithAttrs(map[string]any{"module": name}), log.DisableCaller())
	// Engine scope rather than a group's: engine middleware also covers the
	// paths no route matched, and the access log and panic recovery must cover
	// 404s too.
	var requestIDOpts []requestid.Option
	if !opts.TrustRequestID {
		requestIDOpts = append(requestIDOpts, requestid.WithAlwaysGenerate())
	}
	engine.Use(requestid.New(requestIDOpts...), accessLog(lg), logger.RecoveryLog(lg, true))
	return engine
}

type requestContext = httpx.Context

type credentialLogContext struct {
	requestContext
	path string
}

func (c credentialLogContext) Path() string   { return c.path }
func (credentialLogContext) RawQuery() string { return "" }

func accessLog(lg log.BaseLogger) httpx.Middleware {
	logRequest := logger.Log(lg)
	return func(next httpx.Handler) httpx.Handler {
		// Mask URL credentials for logging while routing the original request.
		logged := logRequest(func(ctx httpx.Context) error {
			if masked, ok := ctx.(credentialLogContext); ok {
				return next(masked.requestContext)
			}
			return next(ctx)
		})
		return func(ctx httpx.Context) error {
			path := ctx.Path()
			switch {
			case strings.HasPrefix(path, "/uploads/"):
				return logged(credentialLogContext{ctx, "/uploads/:key"})
			case strings.HasPrefix(path, "/udid/result/"):
				return logged(credentialLogContext{ctx, "/udid/result/:token"})
			case strings.HasPrefix(path, "/get/"), strings.HasPrefix(path, "/files/"):
				return logged(credentialLogContext{ctx, path})
			}
			return logged(ctx)
		}
	}
}
