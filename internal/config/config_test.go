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

func TestLoad_MissingRequired(t *testing.T) {
	// Defensive: clear DATABASE_DSN so the test fails even if the host has
	// it set. We restore the original env at the end.
	withClean(t, []string{
		"DATABASE_DSN", "DATABASE_DRIVER",
		"OPERATOR_USERNAME", "OPERATOR_PASSWORD",
	}, func() {
		_, err := Load(ModeAll)
		if err == nil {
			t.Fatal("expected error for missing required env vars, got nil")
		}
		if !strings.Contains(err.Error(), "DATABASE_DSN") {
			t.Errorf("error should mention DATABASE_DSN, got: %v", err)
		}
	})
}

func TestLoad_OK(t *testing.T) {
	withClean(t, []string{
		"DATABASE_DSN", "DATABASE_DRIVER",
		"OPERATOR_USERNAME", "OPERATOR_PASSWORD",
		"LISTEN_ADDR",
	}, func() {
		os.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
		os.Setenv("OPERATOR_USERNAME", "admin")
		os.Setenv("OPERATOR_PASSWORD", "x")
		os.Setenv("LISTEN_ADDR", "127.0.0.1:8080")
		c, err := Load(ModeAll)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.DatabaseDriver != "sqlite" {
			t.Errorf("default driver = %q, want sqlite", c.DatabaseDriver)
		}
		if c.OperatorUsername != "admin" {
			t.Errorf("OperatorUsername = %q, want admin", c.OperatorUsername)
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
	withClean(t, []string{
		"DATABASE_DSN", "DATABASE_DRIVER",
		"OPERATOR_USERNAME", "OPERATOR_PASSWORD",
	}, func() {
		os.Setenv("DATABASE_DSN", "x")
		os.Setenv("DATABASE_DRIVER", "mongo")
		os.Setenv("OPERATOR_USERNAME", "admin")
		os.Setenv("OPERATOR_PASSWORD", "x")
		_, err := Load(ModeAll)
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
