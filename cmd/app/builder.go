package main

import (
	"github.com/go-sphere/sphere/core/boot"
	"github.com/tbxark/apds/internal/server/api"
)

func newApplication(api *api.Web) *boot.Application {
	return boot.NewApplication(
		api,
	)
}
