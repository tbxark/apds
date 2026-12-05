package config

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"

	"github.com/go-sphere/sphere/log/zapx"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
	"github.com/tbxark/apds/internal/server/api"
)

var BuildVersion = "dev"

type Config struct {
	Log          zapx.Config  `json:"log" yaml:"log"`
	API          api.Config   `json:"api" yaml:"api"`
	Distribution Distribution `json:"distribution" yaml:"distribution"`
}

func NewEmptyConfig() *Config {
	return &Config{
		Log: zapx.Config{
			File: zapx.FileConfig{
				FileName:   "./var/log/sphere.log",
				MaxSize:    10,
				MaxBackups: 10,
				MaxAge:     10,
			},
			Console: zapx.ConsoleConfig{},
			Level:   "info",
		},
		API: api.Config{
			HTTP: api.HTTPConfig{
				Address: "0.0.0.0:8899",
				Options: httpsrv.Options{
					MaxBodyBytes:       defaultMaxUploadBytes,
					ReadTimeoutSeconds: defaultReadTimeout,
				},
			},
		},
		Distribution: defaultDistribution(),
	}
}

func NewConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	config := NewEmptyConfig()
	config.API.HTTP.MaxBodyBytes = 0
	if err := json.Unmarshal(raw, config); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	config.Distribution.Admin.Password = cmp.Or(os.Getenv("APDS_ADMIN_PASSWORD"), config.Distribution.Admin.Password)
	config.Distribution.SigningSecret = cmp.Or(os.Getenv("APDS_SIGNING_SECRET"), config.Distribution.SigningSecret)
	config.Log.Level = cmp.Or(config.Log.Level, "info")
	if err := config.API.HTTP.Validate(); err != nil {
		return nil, fmt.Errorf("api http: %w", err)
	}
	config.API.HTTP.MaxBodyBytes = cmp.Or(config.API.HTTP.MaxBodyBytes, config.Distribution.Upload.MaxBytes)
	config.API.HTTP.ReadTimeoutSeconds = cmp.Or(config.API.HTTP.ReadTimeoutSeconds, defaultReadTimeout)
	if err := config.Distribution.validate(config.API.HTTP.Options); err != nil {
		return nil, fmt.Errorf("distribution: %w", err)
	}
	return config, nil
}
