package config

import (
	"os"
	"strings"
	"testing"
)

func TestModeValid(t *testing.T) {
	t.Parallel()
	cases := map[Mode]bool{
		ModeAll: true, ModeBot: true, ModeAPI: true, ModeWatcher: true,
		"":     false,
		"junk": false,
	}
	for m, want := range cases {
		if got := m.Valid(); got != want {
			t.Errorf("Mode(%q).Valid() = %v, want %v", m, got, want)
		}
	}
}

// allEnvKeys lists every env var the config reads. Used by withClean
// so each test starts from a known-empty environment regardless of host.
var allEnvKeys = []string{
	"DATABASE_DSN", "DATABASE_DRIVER",
	"OPERATOR_USERNAME", "OPERATOR_PASSWORD",
	"LISTEN_ADDR", "LOG_LEVEL", "LOG_FORMAT",
	"BOT_TOKEN", "BOT_USERNAME", "TELEGRAM_PROXY",
	"XUI_BASE_URL", "XUI_SUB_URL", "XUI_USERNAME", "XUI_PASSWORD", "XUI_INBOUND_ID",
	"TRIAL_ENABLED", "TRIAL_DAYS", "TRIAL_GB", "TRIAL_ONCE_PER_USER",
}

func TestLoad_MissingRequired(t *testing.T) {
	withClean(t, allEnvKeys, func() {
		_, err := Load(ModeAll)
		if err == nil {
			t.Fatal("expected error for missing required env vars, got nil")
		}
		if !strings.Contains(err.Error(), "DATABASE_DSN") {
			t.Errorf("error should mention DATABASE_DSN, got: %v", err)
		}
	})
}

// API-mode validation should not demand bot/xui creds.
func TestLoad_APIMode_NoBotRequired(t *testing.T) {
	withClean(t, allEnvKeys, func() {
		os.Setenv("DATABASE_DSN", "file::memory:")
		os.Setenv("LISTEN_ADDR", "127.0.0.1:8080")
		c, err := Load(ModeAPI)
		if err != nil {
			t.Fatalf("Load(api): %v", err)
		}
		if c.BotToken != "" {
			t.Errorf("BotToken should be empty in api-only mode")
		}
	})
}

// From Phase 3 bot/xui creds may come from the DB settings row, so the
// env loader must accept a bare environment in every mode (main.go
// checks the EFFECTIVE config). A fresh install boots with only a DSN.
func TestLoad_BareEnvAcceptedInAllModes(t *testing.T) {
	for _, mode := range []Mode{ModeBot, ModeWatcher, ModeAll, ModeAPI} {
		withClean(t, allEnvKeys, func() {
			os.Setenv("DATABASE_DSN", "file::memory:")
			// LISTEN_ADDR has a default, so api/all pass without it too.
			c, err := Load(mode)
			if err != nil {
				t.Fatalf("Load(%s) with bare env: %v", mode, err)
			}
			if c.BotToken != "" || c.XUIBaseURL != "" {
				t.Errorf("bot/xui fields should be empty, got %+v", c)
			}
		})
	}
}

func TestLoad_OK(t *testing.T) {
	withClean(t, allEnvKeys, func() {
		os.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
		os.Setenv("OPERATOR_USERNAME", "admin")
		os.Setenv("OPERATOR_PASSWORD", "x")
		os.Setenv("LISTEN_ADDR", "127.0.0.1:8080")
		os.Setenv("BOT_TOKEN", "tg-token")
		os.Setenv("XUI_BASE_URL", "https://panel.example.com:54321")
		os.Setenv("XUI_USERNAME", "admin")
		os.Setenv("XUI_PASSWORD", "p")
		os.Setenv("XUI_INBOUND_ID", "1")
		c, err := Load(ModeAll)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.DatabaseDriver != "sqlite" {
			t.Errorf("default driver = %q, want sqlite", c.DatabaseDriver)
		}
		if c.XUIInboundID != 1 {
			t.Errorf("XUIInboundID = %d, want 1", c.XUIInboundID)
		}
		if !c.TrialEnabled {
			t.Errorf("TrialEnabled default should be true")
		}
		if c.TrialDays != 3 || c.TrialGB != 1 {
			t.Errorf("trial defaults wrong: days=%d gb=%d", c.TrialDays, c.TrialGB)
		}
	})
}

func TestLoad_BoolParsing(t *testing.T) {
	withClean(t, allEnvKeys, func() {
		os.Setenv("DATABASE_DSN", "x")
		os.Setenv("OPERATOR_USERNAME", "a")
		os.Setenv("OPERATOR_PASSWORD", "b")
		os.Setenv("LISTEN_ADDR", "x")
		os.Setenv("BOT_TOKEN", "t")
		os.Setenv("XUI_BASE_URL", "u")
		os.Setenv("XUI_USERNAME", "u")
		os.Setenv("XUI_PASSWORD", "p")
		os.Setenv("XUI_INBOUND_ID", "9")
		os.Setenv("TRIAL_ENABLED", "no")
		os.Setenv("TRIAL_ONCE_PER_USER", "off")
		c, err := Load(ModeAll)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.TrialEnabled {
			t.Errorf("TRIAL_ENABLED=no should be false")
		}
		if c.TrialOncePerUser {
			t.Errorf("TRIAL_ONCE_PER_USER=off should be false")
		}
	})
}

func TestLoad_SupervisedFlag(t *testing.T) {
	withClean(t, append([]string{"XUI_SUPERVISED"}, allEnvKeys...), func() {
		os.Setenv("DATABASE_DSN", "x")
		c, err := Load(ModeAPI)
		if err != nil {
			t.Fatal(err)
		}
		if c.Supervised {
			t.Errorf("Supervised default should be false")
		}
		os.Setenv("XUI_SUPERVISED", "1")
		c, _ = Load(ModeAPI)
		if !c.Supervised {
			t.Errorf("XUI_SUPERVISED=1 should set Supervised")
		}
	})
}

func TestLoad_InvalidMode(t *testing.T) {
	_, err := Load("nope")
	if err == nil {
		t.Fatal("expected error for invalid mode")
	}
}

func TestLoad_InvalidDriver(t *testing.T) {
	withClean(t, allEnvKeys, func() {
		os.Setenv("DATABASE_DSN", "x")
		os.Setenv("DATABASE_DRIVER", "mongo")
		os.Setenv("OPERATOR_USERNAME", "admin")
		os.Setenv("OPERATOR_PASSWORD", "x")
		_, err := Load(ModeAPI) // api mode keeps the test focused on the driver check
		if err == nil || !strings.Contains(err.Error(), "DATABASE_DRIVER") {
			t.Errorf("expected DATABASE_DRIVER error, got: %v", err)
		}
	})
}

// withClean snapshots and clears the given env vars for the duration of fn,
// then restores them. Lets each test set exactly the env it needs.
func withClean(t *testing.T, keys []string, fn func()) {
	t.Helper()
	saved := make(map[string]string, len(keys))
	for _, k := range keys {
		saved[k] = os.Getenv(k)
		os.Unsetenv(k)
	}
	t.Cleanup(func() {
		for k, v := range saved {
			if v == "" {
				os.Unsetenv(k)
			} else {
				os.Setenv(k, v)
			}
		}
	})
	fn()
}
