package api

import (
	"context"
	"errors"
	"sync"

	"github.com/go-sphere/httpx"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
)

// Lifecycle starts and stops optional routes on the API engine.
type Lifecycle struct {
	Start func(httpx.Engine)
	Stop  func() error
}

type Web struct {
	config  Config
	server  httpx.Engine
	life    Lifecycle
	mu      sync.Mutex
	started bool
	stopped bool
}

func NewWebServer(conf Config, life Lifecycle) *Web {
	return &Web{
		config: conf,
		server: httpsrv.NewServer("api", conf.HTTP.Address, conf.HTTP.Options),
		life:   life,
	}
}

func (w *Web) Identifier() string {
	return "api"
}

func (w *Web) Start(context.Context) error {
	if err := w.mount(); err != nil {
		return err
	}
	return w.server.Start()
}

func (w *Web) mount() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return httpx.ErrEngineClosed
	}
	if w.started {
		return errors.New("API server already started")
	}
	w.started = true
	if err := httpsrv.UseCORS(w.server, w.config.HTTP.Cors); err != nil {
		return err
	}
	if w.life.Start != nil {
		w.life.Start(w.server)
	}
	return nil
}

func (w *Web) Stop(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return nil
	}
	w.stopped = true
	err := w.server.Stop(ctx)
	if w.life.Stop != nil {
		return errors.Join(err, w.life.Stop())
	}
	return err
}
