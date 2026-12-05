package main

import (
	"cmp"
	"encoding/json"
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

func parseGlobals(args []string) (globals, []string, error) {
	var g globals
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			g.json = true
		case arg == "--server" || arg == "--token-file" || arg == "--config":
			if i+1 >= len(args) {
				return g, nil, fmt.Errorf("%s requires a value", arg)
			}
			i++
			switch arg {
			case "--server":
				g.server = args[i]
			case "--token-file":
				g.tokenFile = args[i]
			case "--config":
				g.config = args[i]
			}
		case strings.HasPrefix(arg, "--server="):
			g.server = strings.TrimPrefix(arg, "--server=")
		case strings.HasPrefix(arg, "--token-file="):
			g.tokenFile = strings.TrimPrefix(arg, "--token-file=")
		case strings.HasPrefix(arg, "--config="):
			g.config = strings.TrimPrefix(arg, "--config=")
		default:
			return g, args[i:], nil
		}
	}
	return g, nil, nil
}

func loadSettings(g globals) (settings, error) {
	path := g.config
	if path == "" {
		path = os.Getenv("APDS_CONFIG")
	}
	if path == "" {
		path = defaultConfigPath()
	}
	file, err := readFileConfig(path)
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
	if err := validateServer(server); err != nil {
		return settings{}, err
	}
	if token == "" {
		return settings{}, fmt.Errorf("token is empty")
	}
	return settings{server: strings.TrimRight(server, "/"), token: token, asJSON: g.json}, nil
}

func readFileConfig(path string) (fileConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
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
