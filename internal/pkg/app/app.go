package app

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/go-sphere/sphere/core/boot"
	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/log/zapx"
	"github.com/tbxark/apds/internal/config"
)

func Execute(app func(*config.Config) (*boot.Application, error)) {
	conf := boot.DefaultConfigParser(config.BuildVersion, config.LoadServerConfig)
	backend := zapx.NewBackend(conf.Log, log.WithAttrs(map[string]any{
		"version": config.BuildVersion,
	}))
	err := boot.Run(conf, app,
		boot.WithLoggerBackend(backend),
		boot.AddAfterStop(func(context.Context) error { return backend.Close() }),
		// In-flight uploads, downloads and finalize steps get this long to
		// finish on a restart. Container stop timeouts must exceed it.
		boot.WithShutdownTimeout(30*time.Second),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Boot error: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Boot done")
}
