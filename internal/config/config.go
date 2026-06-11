// Package config loads operator settings from environment variables and
// validates them per run mode. No third-party dependency: a single
// process reads .env once at boot, so os.Getenv + small helpers suffice.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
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
//
// From Phase 3 the `settings` DB row (dashboard-edited) is the source
// of truth for bot/xui/trial fields; the env values here act as a
// ONE-TIME seed on the first boot against a database (see
// settings.SeedFromEnv) and are ignored afterwards. DB/listen/operator
// bootstrap and logging remain env-only.
type Config struct {
	DatabaseDriver   string // "sqlite" | "postgres"
	DatabaseDSN      string
	ListenAddr       string
	OperatorUsername string
	OperatorPassword string
	LogLevel         string
	LogFormat        string // "json" | "text"

	// Telegram bot
	BotToken      string
	BotUsername   string // optional, for deep-link generation later
	TelegramProxy string // optional SOCKS5 URL, e.g. socks5://user:pass@host:port

	// 3x-ui panel
	XUIBaseURL    string // e.g. https://panel.example.com:54321
	XUISubURL     string // optional; subscription service base (e.g. https://panel.example.com:2096)
	XUIUsername   string
	XUIPassword   string
	XUIInboundID  uint   // which inbound to provision clients in

	// Trial
	TrialEnabled     bool
	TrialDays        int  // 0 = unlimited time
	TrialGB          int  // 0 = unlimited data
	TrialOncePerUser bool

	// Supervised reports that a supervisor (Docker restart policy,
	// systemd Restart=) revives the process after exit. Set by
	// docker-compose (XUI_SUPERVISED=1); enables POST /api/restart.
	// Runtime-environment fact — never seeded into the settings DB.
	Supervised bool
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

		BotToken:      os.Getenv("BOT_TOKEN"),
		BotUsername:   os.Getenv("BOT_USERNAME"),
		TelegramProxy: os.Getenv("TELEGRAM_PROXY"),

		XUIBaseURL:   os.Getenv("XUI_BASE_URL"),
		XUISubURL:    os.Getenv("XUI_SUB_URL"),
		XUIUsername:  os.Getenv("XUI_USERNAME"),
		XUIPassword:  os.Getenv("XUI_PASSWORD"),
		XUIInboundID: getenvUint("XUI_INBOUND_ID"),

		TrialEnabled:     getenvBool("TRIAL_ENABLED", true),
		TrialDays:        getenvInt("TRIAL_DAYS", 3),
		TrialGB:          getenvInt("TRIAL_GB", 1),
		TrialOncePerUser: getenvBool("TRIAL_ONCE_PER_USER", true),

		Supervised: getenvBool("XUI_SUPERVISED", false),
	}
	if err := c.validate(mode); err != nil {
		return nil, err
	}
	return c, nil
}

// validate enforces per-mode required fields. From Phase 3 the env is
// only a first-boot seed — bot token, 3x-ui creds, and the operator
// account may equally come from the database (dashboard edits /
// existing operator row), so they are no longer hard-required here.
// main.go checks the EFFECTIVE (DB-resolved) config per mode and
// degrades gracefully or fails with a dashboard-aware message.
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

func getenvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getenvUint(key string) uint {
	v := os.Getenv(key)
	if v == "" {
		return 0
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return 0
	}
	return uint(n)
}

func getenvBool(key string, fallback bool) bool {
	v := strings.ToLower(os.Getenv(key))
	switch v {
	case "", "default":
		return fallback
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}
