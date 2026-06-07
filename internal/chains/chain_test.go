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
