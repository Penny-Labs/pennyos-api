package config

import (
	"encoding/hex"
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
	httpAddrEnv       = "PENNYOS_HTTP_ADDR"
	databaseURLEnv    = "PENNYOS_DATABASE_URL"
	defaultHTTPAddr   = "127.0.0.1:8080"
	secretKeyEnv      = "PENNYOS_SECRET_KEY"
	authOriginEnv     = "PENNYOS_AUTH_ORIGIN"
	defaultAuthOrigin = "http://localhost:3000"
)

// Config contains the API's startup settings.
type Config struct {
	HTTPAddr   string
	Database   *pgxpool.Config
	SecretKey  []byte
	AuthOrigin string
}

// Load reads the process environment and an optional .env in the working directory.
func Load() (Config, error) {
	settings := viper.New()
	settings.SetConfigFile(".env")
	settings.SetConfigType("env")
	settings.AllowEmptyEnv(true)
	for _, key := range []string{httpAddrEnv, databaseURLEnv, secretKeyEnv, authOriginEnv} {
		if err := settings.BindEnv(key); err != nil {
			return Config{}, fmt.Errorf("bind %s: %w", key, err)
		}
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

	origin := settings.GetString(authOriginEnv)
	if origin == "" {
		origin = defaultAuthOrigin
	}
	parsedOrigin, err := url.Parse(origin)
	if err != nil || !validOrigin(parsedOrigin, origin) {
		return Config{}, errors.New(authOriginEnv + " must be an HTTPS origin or an HTTP localhost origin")
	}
	cfg := Config{HTTPAddr: addr, AuthOrigin: origin}
	if value := settings.GetString(secretKeyEnv); value != "" {
		key, err := hex.DecodeString(value)
		if err != nil || len(key) != 32 {
			return Config{}, errors.New(secretKeyEnv + " must be a 32-byte hexadecimal key")
		}
		cfg.SecretKey = key
	}
	if databaseURL := settings.GetString(databaseURLEnv); databaseURL != "" {
		var err error
		cfg.Database, err = parseDatabaseURL(databaseURL)
		if err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

func validOrigin(parsed *url.URL, origin string) bool {
	if parsed.Hostname() == "" || origin != parsed.Scheme+"://"+parsed.Host {
		return false
	}
	return parsed.Scheme == "https" || (parsed.Scheme == "http" && parsed.Hostname() == "localhost")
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
