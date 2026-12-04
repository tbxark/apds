package server

import (
	"github.com/google/wire"
	"github.com/tbxark/apds/internal/server/api"
)

var ProviderSet = wire.NewSet(
	api.NewWebServer,
)
