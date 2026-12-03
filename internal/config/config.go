package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"

	"github.com/spf13/viper"
)

const (
	httpAddrEnv     = "PENNYOS_HTTP_ADDR"
	defaultHTTPAddr = "127.0.0.1:8080"
)

// Config contains the API's startup settings.
type Config struct {
	HTTPAddr string
}

// Load reads the process environment and an optional .env in the working directory.
func Load() (Config, error) {
	settings := viper.New()
	settings.SetConfigFile(".env")
	settings.SetConfigType("env")
	settings.AllowEmptyEnv(true)
	if err := settings.BindEnv(httpAddrEnv); err != nil {
		return Config{}, fmt.Errorf("bind %s: %w", httpAddrEnv, err)
	}
	if err := settings.ReadInConfig(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// Parser errors can contain the original line, including secrets.
		return Config{}, errors.New("could not read or parse .env")
	}

	addr := settings.GetString(httpAddrEnv)
	if addr == "" {
		addr = defaultHTTPAddr
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Config{}, fmt.Errorf("%s must be a host:port address", httpAddrEnv)
	}

	return Config{HTTPAddr: addr}, nil
}
