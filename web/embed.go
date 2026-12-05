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
	serveIndex := func(ctx httpx.Context) error {
		ctx.SetHeader("Cache-Control", "no-cache")
		return ctx.Bytes(http.StatusOK, index, "text/html; charset=utf-8")
	}
	routes.GET("/", serveIndex)
	routes.HEAD("/", serveIndex)
}
