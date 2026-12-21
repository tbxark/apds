//go:build webembed

package web

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/go-sphere/httpx"
)

//go:embed dist
var dist embed.FS

func Mount(routes httpx.Router) {
	assets, err := fs.Sub(dist, "dist/assets")
	if err != nil {
		panic(err)
	}
	routes.StaticFS("/assets", assets)

	index, err := dist.ReadFile("dist/index.html")
	if err != nil {
		panic(err)
	}
	policy := ContentSecurityPolicy(index)
	serveIndex := func(ctx httpx.Context) error {
		ctx.SetHeader("Cache-Control", "no-cache")
		ctx.SetHeader("Content-Security-Policy", policy)
		ctx.SetHeader("X-Frame-Options", "DENY")
		ctx.SetHeader("X-Content-Type-Options", "nosniff")
		ctx.SetHeader("Referrer-Policy", "same-origin")
		return ctx.Bytes(http.StatusOK, index, "text/html; charset=utf-8")
	}
	routes.GET("/", serveIndex)
	routes.HEAD("/", serveIndex)
}
