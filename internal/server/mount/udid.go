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
	base := a.conf.UDIDURL()

	page := func(ctx httpx.Context, status int, view installpage.UDIDView) error {
		body, err := a.pages.UDID(preferLang(ctx), view)
		if err != nil {
			return err
		}
		return html(ctx, status, body)
	}
	root.GET("/udid", func(ctx httpx.Context) error {
		return page(ctx, http.StatusOK, installpage.UDIDView{Expired: base != "" && ctx.Query("expired") == "1"})
	})
	if base == "" {
		return
	}

	root.GET("/udid/profile.mobileconfig", a.limit(func(ctx httpx.Context) error {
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
	}))

	root.POST("/udid/callback", a.limit(func(ctx httpx.Context) error {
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
	}))

	// Profile Service can GET the redirect before handing it to Safari.
	// Only the browser's form submission may consume the one-time result.
	root.GET("/udid/result/:token", func(ctx httpx.Context) error {
		if ctx.Method() == http.MethodHead {
			noStore(ctx)
			return ctx.NoContent(http.StatusOK)
		}
		return page(ctx, http.StatusOK, installpage.UDIDView{Handoff: true})
	})
	root.POST("/udid/result/:token", func(ctx httpx.Context) error {
		if err := sameOrigin(ctx); err != nil {
			return err
		}
		id := sessions.Take(ctx.Param("token"))
		if id == "" {
			return page(ctx, http.StatusGone, installpage.UDIDView{Expired: true})
		}
		return page(ctx, http.StatusOK, installpage.UDIDView{ID: id})
	})
}
