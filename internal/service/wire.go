package service

import (
	"github.com/google/wire"
	"github.com/tbxark/apds/internal/service/api"
)

var ProviderSet = wire.NewSet(
	api.NewService,
)
