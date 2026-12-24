package internal

import (
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/server"
	"github.com/tbxark/apds/internal/service"
	wire "github.com/wireinject/silk"
)

var ProviderSet = wire.NewSet(
	// Internal application components
	wire.NewSet(
		server.ProviderSet,
		service.ProviderSet,
		config.ProviderSet,
	),
)
