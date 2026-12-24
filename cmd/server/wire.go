//go:build wireinject

package main

import (
	"github.com/go-sphere/sphere/core/boot"
	"github.com/tbxark/apds/internal"
	"github.com/tbxark/apds/internal/config"
	wire "github.com/wireinject/silk"
)

func NewApplication(conf *config.Config) (*boot.Application, error) {
	wire.Build(internal.ProviderSet, wire.NewSet(newApplication))
	return &boot.Application{}, nil
}
