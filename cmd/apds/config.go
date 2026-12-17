package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type globals struct {
	server    string
	tokenFile string
	config    string
	json      bool
}

type settings struct {
	server string
	token  string
	asJSON bool
}

type fileConfig struct {
	Server string `json:"server"`
	Token  string `json:"token"`
}

func loadSettings(g globals) (settings, error) {
	path := cmp.Or(g.config, os.Getenv("APDS_CONFIG"))
	explicit := path != ""
	if !explicit {
		path = defaultConfigPath()
	}
	file, err := readFileConfig(path, explicit)
	if err != nil {
		return settings{}, err
	}
	server := cmp.Or(strings.TrimSpace(g.server), strings.TrimSpace(os.Getenv("APDS_SERVER")), strings.TrimSpace(file.Server))
	token := ""
	switch {
	case g.tokenFile != "":
		raw, err := os.ReadFile(g.tokenFile)
		if err != nil {
			return settings{}, fmt.Errorf("token file: %w", err)
		}
		token = strings.TrimSpace(string(raw))
	case os.Getenv("APDS_TOKEN") != "":
		token = strings.TrimSpace(os.Getenv("APDS_TOKEN"))
	default:
		token = strings.TrimSpace(file.Token)
	}
	if server == "" {
		return settings{}, fmt.Errorf("server is not set: pass --server, set APDS_SERVER, or add \"server\" to the config file (%s)", path)
	}
	if err := validateServer(server); err != nil {
		return settings{}, err
	}
	if token == "" {
		return settings{}, errors.New("token is not set: pass --token-file, set APDS_TOKEN, or add \"token\" to the config file (" + path + ")")
	}
	return settings{server: strings.TrimRight(server, "/"), token: token, asJSON: g.json}, nil
}

// readFileConfig reads the CLI config file. A missing file is fine for the
// default location but an error for a path the user named.
func readFileConfig(path string, explicit bool) (fileConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && !explicit {
			return fileConfig{}, nil
		}
		return fileConfig{}, fmt.Errorf("config: %w", err)
	}
	var file fileConfig
	if err := json.Unmarshal(raw, &file); err != nil {
		return fileConfig{}, fmt.Errorf("config: %w", err)
	}
	return file, nil
}

func defaultConfigPath() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "apds", "config.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "apds", "config.json")
}

func validateServer(server string) error {
	u, err := url.Parse(server)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(server, "#") {
		return fmt.Errorf("server must be an absolute http(s) URL without user information, query, or fragment")
	}
	return nil
}
