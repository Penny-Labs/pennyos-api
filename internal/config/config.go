package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/viper"
)

const (
	httpAddrEnv     = "PENNYOS_HTTP_ADDR"
	databaseURLEnv  = "PENNYOS_DATABASE_URL"
	defaultHTTPAddr = "127.0.0.1:8080"
)

// Config contains the API's startup settings.
type Config struct {
	HTTPAddr string
	Database *pgxpool.Config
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
	if err := settings.BindEnv(databaseURLEnv); err != nil {
		return Config{}, fmt.Errorf("bind %s: %w", databaseURLEnv, err)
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

	cfg := Config{HTTPAddr: addr}
	if databaseURL := settings.GetString(databaseURLEnv); databaseURL != "" {
		var err error
		cfg.Database, err = parseDatabaseURL(databaseURL)
		if err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

func parseDatabaseURL(value string) (*pgxpool.Config, error) {
	invalidURL := errors.New(databaseURLEnv + " must be a valid PostgreSQL URL with a host and database")
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") ||
		parsed.Hostname() == "" || parsed.Path == "" || parsed.Path == "/" || parsed.Fragment != "" {
		return nil, invalidURL
	}
	pool, err := pgxpool.ParseConfig(value)
	if err != nil || pool.ConnConfig.Database == "" {
		// pgx parse errors can contain connection credentials.
		return nil, invalidURL
	}
	if pool.ConnConfig.ConnectTimeout == 0 {
		pool.ConnConfig.ConnectTimeout = 5 * time.Second
	}
	return pool, nil
}
