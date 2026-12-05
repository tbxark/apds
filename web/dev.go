//go:build !webembed

package web

import "github.com/go-sphere/httpx"

func Mount(httpx.Router) {}
