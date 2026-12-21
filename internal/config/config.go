package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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
				FileName:   "./var/log/apds.log",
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
					MaxBodyBytes: defaultMaxUploadBytes,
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
	return parseConfig(raw)
}

// LoadServerConfig is NewConfig for the server: a missing file means the
// defaults, so the server starts with no setup at all. Other commands keep
// requiring the file, since defaults there would act on the wrong data.
func LoadServerConfig(path string) (*Config, error) {
	config, err := NewConfig(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return config, err
	}
	_, _ = fmt.Fprintf(os.Stderr, "no config file at %s: starting with the defaults (data in ./var, listening on 0.0.0.0:8899)\n", path)
	return parseConfig([]byte("{}"))
}

func parseConfig(raw []byte) (*Config, error) {
	config := NewEmptyConfig()
	config.API.HTTP.MaxBodyBytes = 0
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(config); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	config.Distribution.SigningSecret = cmp.Or(os.Getenv("APDS_SIGNING_SECRET"), config.Distribution.SigningSecret)
	config.Distribution.PublicBaseURL = cmp.Or(os.Getenv("APDS_PUBLIC_BASE_URL"), config.Distribution.PublicBaseURL)
	config.Log.Level = cmp.Or(config.Log.Level, "info")
	if err := config.API.HTTP.Validate(); err != nil {
		return nil, fmt.Errorf("api http: %w", err)
	}
	config.API.HTTP.MaxBodyBytes = cmp.Or(config.API.HTTP.MaxBodyBytes, config.Distribution.Upload.MaxBytes)
	if err := config.Distribution.validate(config.API.HTTP.Options); err != nil {
		return nil, fmt.Errorf("distribution: %w", err)
	}
	return config, nil
}
