package config

import wire "github.com/wireinject/silk"

var ProviderSet = wire.NewSet(
	wire.FieldsOf(new(*Config), "Log", "API", "Distribution"),
)
