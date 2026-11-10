package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	"github.com/andreyvit/jsonfix"
	"github.com/andreyvit/ynabexpenseform"
)

//go:embed config.json
var configJSON []byte

type Config struct {
	HTTPAddress                 string
	HTTPSAddress                string
	ACMEEmail                   string
	ACMEDirectoryURL            string
	ACMECachePath               string
	ConfigOverridesPath         string
	ConfigOverridesPathRequired bool
	SecretKeyringPath           string
	StaticSites                 map[string]string
	Redirects                   map[string]string
	ExpenseHost                 string
	ExpenseUsername             string
	ExpensePasswordHash         string
	ExpenseConfig               ynabexpenseform.AppConfig
}

var EnvGroups = map[string][]string{
	"production":  {"all", "all-production-like"},
	"staging":     {"all", "all-production-like"},
	"testing":     {"all", "all-local"},
	"development": {"all", "all-local"},
}

func loadConfig(env string) (Config, error) {
	return loadConfigJSON(configJSON, env)
}

func loadConfigJSON(data []byte, env string) (Config, error) {
	var cfg Config
	groups, ok := EnvGroups[env]
	if !ok {
		return cfg, fmt.Errorf("unknown environment %q", env)
	}
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(jsonfix.Bytes(data), &sections); err != nil {
		return cfg, fmt.Errorf("parse embedded configuration: %w", err)
	}
	for _, name := range append(append([]string(nil), groups...), env) {
		section, ok := sections[name]
		if !ok {
			continue
		}
		if err := json.Unmarshal(section, &cfg); err != nil {
			return cfg, fmt.Errorf("parse configuration section %q: %w", name, err)
		}
	}
	if cfg.ConfigOverridesPath == "" {
		if cfg.ConfigOverridesPathRequired {
			return cfg, fmt.Errorf("ConfigOverridesPath is required")
		}
		return cfg, nil
	}
	data, err := os.ReadFile(cfg.ConfigOverridesPath)
	if os.IsNotExist(err) && !cfg.ConfigOverridesPathRequired {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("read configuration overrides: %w", err)
	}
	if err := json.Unmarshal(jsonfix.Bytes(data), &cfg); err != nil {
		return cfg, fmt.Errorf("parse configuration overrides: %w", err)
	}
	return cfg, nil
}
