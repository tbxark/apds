package mount

import (
	"io"
	"net/http"

	"github.com/go-sphere/httpx"
	"github.com/tbxark/apds/internal/pkg/installpage"
	"github.com/tbxark/apds/internal/pkg/udid"
)

func (a *App) mountUDID(root httpx.Router) {
	var sessions udid.Sessions

	// udidBase is the UDID tool's URL on the origin this request arrived on,
	// the same one the download pages use. It is empty when that origin is not
	// HTTPS, because a device only sends its identifier over HTTPS.
	udidBase := func(ctx httpx.Context) string { return a.conf.UDIDURLAt(a.baseURL(ctx)) }
	// secure serves a route only on an HTTPS origin.
	secure := func(h func(ctx httpx.Context, base string) error) httpx.Handler {
		return func(ctx httpx.Context) error {
			base := udidBase(ctx)
			if base == "" {
				return ctx.NoContent(http.StatusNotFound)
			}
			return h(ctx, base)
		}
	}
	page := func(ctx httpx.Context, base string, status int, view installpage.UDIDView) error {
		body, err := a.pages.UDID(preferLang(ctx), base, view)
		if err != nil {
			return err
		}
		return html(ctx, status, body)
	}
	root.GET("/udid", func(ctx httpx.Context) error {
		base := udidBase(ctx)
		return page(ctx, base, http.StatusOK, installpage.UDIDView{Expired: base != "" && ctx.Query("expired") == "1"})
	})

	root.GET("/udid/profile.mobileconfig", a.limit(secure(func(ctx httpx.Context, base string) error {
		noStore(ctx)
		challenge := sessions.Begin()
		if challenge == "" {
			return ctx.NoContent(http.StatusServiceUnavailable)
		}
		body, err := udid.Profile(base+"/callback", challenge, a.conf.InstallPage.Title, preferLang(ctx))
		if err != nil {
			return err
		}
		ctx.SetHeader("Content-Disposition", `attachment; filename="APDS.mobileconfig"`)
		ctx.SetHeader("X-Content-Type-Options", "nosniff")
		return ctx.Bytes(http.StatusOK, body, "application/x-apple-aspen-config")
	})))

	root.POST("/udid/callback", a.limit(secure(func(ctx httpx.Context, base string) error {
		noStore(ctx)
		const maxBytes = 32 << 10
		raw, err := io.ReadAll(io.LimitReader(ctx.BodyReader(), maxBytes+1))
		if err != nil {
			return ctx.NoContent(http.StatusBadRequest)
		}
		if len(raw) > maxBytes {
			return ctx.NoContent(http.StatusRequestEntityTooLarge)
		}
		challenge, id, ok := udid.Parse(raw)
		if !ok {
			return ctx.NoContent(http.StatusBadRequest)
		}
		token := sessions.Complete(challenge, id)
		if token == "" {
			// A non-redirect leaves the user in Settings with only an HTTP error.
			return ctx.Redirect(http.StatusMovedPermanently, base+"?expired=1")
		}
		// Profile Service hands the absolute redirect back to Safari.
		return ctx.Redirect(http.StatusMovedPermanently, base+"/result/"+token)
	})))

	// Profile Service can GET the redirect before handing it to Safari.
	// Only the browser's form submission may consume the one-time result.
	root.GET("/udid/result/:token", secure(func(ctx httpx.Context, base string) error {
		if ctx.Method() == http.MethodHead {
			noStore(ctx)
			return ctx.NoContent(http.StatusOK)
		}
		return page(ctx, base, http.StatusOK, installpage.UDIDView{Handoff: true})
	}))
	root.POST("/udid/result/:token", secure(func(ctx httpx.Context, base string) error {
		if err := sameOrigin(ctx); err != nil {
			return err
		}
		id := sessions.Take(ctx.Param("token"))
		if id == "" {
			return page(ctx, base, http.StatusGone, installpage.UDIDView{Expired: true})
		}
		return page(ctx, base, http.StatusOK, installpage.UDIDView{ID: id})
	}))
}
