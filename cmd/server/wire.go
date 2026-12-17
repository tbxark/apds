//go:build wireinject

package main

import (
	"github.com/go-sphere/sphere/core/boot"
	"github.com/google/wire"
	"github.com/tbxark/apds/internal"
	"github.com/tbxark/apds/internal/config"
)

func NewApplication(conf *config.Config) (*boot.Application, error) {
	wire.Build(internal.ProviderSet, wire.NewSet(newApplication))
	return &boot.Application{}, nil
}
