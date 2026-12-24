package server

import (
	"github.com/tbxark/apds/internal/server/api"
	"github.com/tbxark/apds/internal/server/mount"
	wire "github.com/wireinject/silk"
)

var ProviderSet = wire.NewSet(
	mount.NewLifecycle,
	api.NewWebServer,
)
