package chains

import (
	"context"
	"errors"
	"testing"
)

// fakeWatcher is a minimal ChainWatcher used only by tests.
type fakeWatcher struct{ code string }

func (f *fakeWatcher) Code() string { return f.code }
func (f *fakeWatcher) FetchIncoming(context.Context, string, int64) ([]Payment, error) {
	return nil, nil
}
func (f *fakeWatcher) ValidateConfig(context.Context, NetworkConfig) error { return nil }

func newFakeFactory(code string) Factory {
	return func(NetworkConfig) (ChainWatcher, error) {
		return &fakeWatcher{code: code}, nil
	}
}

// withFreshRegistry runs fn against a temporarily-empty registry, then
// restores the original. Keeps tests isolated from real init()s in
// chains/tron etc. when they get pulled in.
func withFreshRegistry(t *testing.T, fn func()) {
	t.Helper()
	registryMu.Lock()
	saved := registry
	registry = map[string]Factory{}
	registryMu.Unlock()
	t.Cleanup(func() {
		registryMu.Lock()
		registry = saved
		registryMu.Unlock()
	})
	fn()
}

func TestRegisterAndNew(t *testing.T) {
	withFreshRegistry(t, func() {
		Register("FOO", newFakeFactory("FOO"))
		w, err := New("FOO", NetworkConfig{Code: "FOO"})
		if err != nil {
			t.Fatalf("New(FOO): %v", err)
		}
		if w.Code() != "FOO" {
			t.Errorf("Code() = %q, want FOO", w.Code())
		}
	})
}

func TestNew_UnknownCode(t *testing.T) {
	withFreshRegistry(t, func() {
		_, err := New("NOPE", NetworkConfig{})
		if !errors.Is(err, ErrUnknownCode) {
			t.Errorf("want ErrUnknownCode, got %v", err)
		}
	})
}

func TestRegister_DuplicatePanics(t *testing.T) {
	withFreshRegistry(t, func() {
		Register("BAR", newFakeFactory("BAR"))
		defer func() {
			if recover() == nil {
				t.Error("expected panic on duplicate Register")
			}
		}()
		Register("BAR", newFakeFactory("BAR"))
	})
}

func TestRegister_EmptyCodePanics(t *testing.T) {
	withFreshRegistry(t, func() {
		defer func() {
			if recover() == nil {
				t.Error("expected panic on empty code")
			}
		}()
		Register("", newFakeFactory("X"))
	})
}

// TestNormalizeToMicro covers every decimal layout watchers feed in.
// The first five cases are the original tron-package table, verbatim;
// the big-value cases are the reason this helper uses math/big — a
// strconv.ParseInt implementation rejects raw 18-decimal values above
// ~9.22 tokens (1e19 > MaxInt64), silently dropping large payments
// (verified against the old implementation before the refactor).
func TestNormalizeToMicro(t *testing.T) {
	cases := []struct {
		raw      string
		decimals int
		want     int64
	}{
		{"1000000", 6, 1_000_000},              // 1 USDT TRC-20
		{"123456", 6, 123_456},
		{"1000000000000000000", 18, 1_000_000}, // 1 USDT BEP-20 → 1 micro-USDT
		{"1234567890123456789", 18, 1_234_567}, // truncate sub-micro
		{"100", 4, 10_000},                     // scale up if decimals < 6

		// Above MaxInt64 in raw form — the latent-bug territory.
		{"100000000000000000000", 18, 100_000_000},      // 100 USDT BEP-20 (1e20 raw)
		{"2500000000000000000", 18, 2_500_000},          // 2.5 USDT
		{"9223372036854775807000000000000", 18, 9223372036854775807}, // result == exactly MaxInt64
	}
	for _, tc := range cases {
		got, err := NormalizeToMicro(tc.raw, tc.decimals)
		if err != nil {
			t.Errorf("NormalizeToMicro(%q, %d): %v", tc.raw, tc.decimals, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeToMicro(%q, %d) = %d, want %d", tc.raw, tc.decimals, got, tc.want)
		}
	}
}

func TestNormalizeToMicro_Errors(t *testing.T) {
	cases := []struct {
		raw      string
		decimals int
	}{
		{"", 6},
		{"abc", 6},
		{"-100", 6},
		{"1.5", 6}, // non-integer string
		{"9223372036854775808000000000000", 18}, // result MaxInt64+1 — overflow rejection
	}
	for _, tc := range cases {
		if _, err := NormalizeToMicro(tc.raw, tc.decimals); err == nil {
			t.Errorf("expected error for raw=%q decimals=%d", tc.raw, tc.decimals)
		}
	}
}

func TestRegisteredCodes_Sorted(t *testing.T) {
	withFreshRegistry(t, func() {
		Register("ZZZ", newFakeFactory("ZZZ"))
		Register("AAA", newFakeFactory("AAA"))
		Register("MMM", newFakeFactory("MMM"))
		got := RegisteredCodes()
		want := []string{"AAA", "MMM", "ZZZ"}
		if len(got) != len(want) {
			t.Fatalf("len = %d, want %d (%v)", len(got), len(want), got)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("RegisteredCodes()[%d] = %q, want %q", i, got[i], want[i])
			}
		}
	})
}
