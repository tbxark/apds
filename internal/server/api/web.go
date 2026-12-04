package api

import (
	"context"

	"github.com/go-sphere/httpx"
	apiv1 "github.com/tbxark/apds/api/api/v1"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
	"github.com/tbxark/apds/internal/service/api"
)

type Web struct {
	config  Config
	server  httpx.Engine
	service *api.Service
}

func NewWebServer(conf Config, service *api.Service) *Web {
	return &Web{
		config:  conf,
		server:  httpsrv.NewServer("api", conf.HTTP.Address, conf.HTTP.Options),
		service: service,
	}
}

func (w *Web) Identifier() string {
	return "api"
}

func (w *Web) Start(ctx context.Context) error {
	if err := httpsrv.UseCORS(w.server, w.config.HTTP.Cors); err != nil {
		return err
	}
	route := w.server.Group("/")
	apiv1.RegisterGreetServiceHTTPServer(route, w.service)
	return w.server.Start()
}

func (w *Web) Stop(ctx context.Context) error {
	return w.server.Stop(ctx)
}
