package config

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/caarlos0/env/v11"
)

var ErrTokenWithOAuth = errors.New("NIGHTSCOUT_TOKEN and NOCTURNE_OAUTH cannot both be set")

func Load() (*Config, error) {
	conf, err := env.ParseAs[Config]()
	if err != nil {
		return nil, err
	}

	if conf.NocturneOAuth != nil && *conf.NocturneOAuth && conf.NightscoutToken != "" {
		return nil, ErrTokenWithOAuth
	}

	if conf.DataDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		conf.DataDir = filepath.Join(dir, "trmnl-nightscout")
	}

	return &conf, nil
}
