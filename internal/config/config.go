// Package config loads operator settings from environment variables and
// validates them per run mode. No third-party dependency: a single
// process reads .env once at boot, so os.Getenv + small helpers suffice.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Mode selects which subsystems the binary runs.
type Mode string

const (
	ModeAll     Mode = "all"
	ModeBot     Mode = "bot"
	ModeAPI     Mode = "api"
	ModeWatcher Mode = "watcher"
)

func (m Mode) Valid() bool {
	switch m {
	case ModeAll, ModeBot, ModeAPI, ModeWatcher:
		return true
	}
	return false
}

// Config is the resolved configuration. Field names mirror the env vars
// so log output and code stay searchable.
type Config struct {
	DatabaseDriver   string // "sqlite" | "postgres"
	DatabaseDSN      string
	ListenAddr       string
	OperatorUsername string
	OperatorPassword string
	LogLevel         string
	LogFormat        string // "json" | "text"
	TelegramProxy    string // optional SOCKS5 URL
}

// Load reads the environment (optionally seeded from .env) and returns a
// validated Config for the given mode.
func Load(mode Mode) (*Config, error) {
	if !mode.Valid() {
		return nil, fmt.Errorf("invalid mode %q", mode)
	}
	if err := loadDotenv(".env"); err != nil {
		return nil, fmt.Errorf("read .env: %w", err)
	}
	c := &Config{
		DatabaseDriver:   getenv("DATABASE_DRIVER", "sqlite"),
		DatabaseDSN:      os.Getenv("DATABASE_DSN"),
		ListenAddr:       getenv("LISTEN_ADDR", "127.0.0.1:8080"),
		OperatorUsername: os.Getenv("OPERATOR_USERNAME"),
		OperatorPassword: os.Getenv("OPERATOR_PASSWORD"),
		LogLevel:         getenv("LOG_LEVEL", "info"),
		LogFormat:        getenv("LOG_FORMAT", "json"),
		TelegramProxy:    os.Getenv("TELEGRAM_PROXY"),
	}
	if err := c.validate(mode); err != nil {
		return nil, err
	}
	return c, nil
}

// validate enforces per-mode required fields. Phase 0 requires only the
// DB; later phases will add their own checks (bot token from settings
// table, etc.). Operator credentials are required everywhere so the
// first-run bootstrap can seed the operator row.
func (c *Config) validate(mode Mode) error {
	var missing []string
	if c.DatabaseDSN == "" {
		missing = append(missing, "DATABASE_DSN")
	}
	switch c.DatabaseDriver {
	case "sqlite", "postgres":
	default:
		return fmt.Errorf("DATABASE_DRIVER must be 'sqlite' or 'postgres', got %q", c.DatabaseDriver)
	}
	if c.OperatorUsername == "" {
		missing = append(missing, "OPERATOR_USERNAME")
	}
	if c.OperatorPassword == "" {
		missing = append(missing, "OPERATOR_PASSWORD")
	}
	if mode == ModeAPI || mode == ModeAll {
		if c.ListenAddr == "" {
			missing = append(missing, "LISTEN_ADDR")
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required env vars: %s", strings.Join(missing, ", "))
	}
	return nil
}

// loadDotenv parses a simple KEY=VALUE file into the process environment.
// Existing env vars take precedence so deployment overrides .env. Lines
// starting with '#' and blank lines are ignored. Missing file is not an
// error — the env is expected to be set in production.
func loadDotenv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if _, exists := os.LookupEnv(k); exists {
			continue
		}
		_ = os.Setenv(k, v)
	}
	return scanner.Err()
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
