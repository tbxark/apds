package internal

import (
	"github.com/google/wire"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/server"
	"github.com/tbxark/apds/internal/service"
)

var ProviderSet = wire.NewSet(
	// Internal application components
	wire.NewSet(
		server.ProviderSet,
		service.ProviderSet,
		config.ProviderSet,
	),
)
