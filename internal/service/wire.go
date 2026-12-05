package service

import (
	"github.com/google/wire"
	"github.com/tbxark/apds/internal/biz/distribution"
	"github.com/tbxark/apds/internal/pkg/database"
	"github.com/tbxark/apds/internal/pkg/installpage"
	distsvc "github.com/tbxark/apds/internal/service/distribution"
)

var ProviderSet = wire.NewSet(
	database.Open,
	distribution.NewStore,
	distribution.NewFileServer,
	distribution.NewUsecase,
	distsvc.NewService,
	installpage.New,
)
