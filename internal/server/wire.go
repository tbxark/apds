package server

import (
	"github.com/google/wire"
	"github.com/tbxark/apds/internal/server/api"
	"github.com/tbxark/apds/internal/server/mount"
)

var ProviderSet = wire.NewSet(
	mount.NewLifecycle,
	api.NewWebServer,
)
