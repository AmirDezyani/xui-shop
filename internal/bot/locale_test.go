package bot

import (
	"strings"
	"testing"
)

func TestLoadLocale_FA(t *testing.T) {
	l, err := LoadLocale("fa")
	if err != nil {
		t.Fatalf("LoadLocale(fa): %v", err)
	}
	if l.Lang() != "fa" {
		t.Errorf("Lang = %q", l.Lang())
	}
	// A few keys must exist.
	for _, key := range []string{"welcome", "menu.trial", "trial.success", "errors.generic"} {
		if v := l.T(key); strings.HasPrefix(v, "[") {
			t.Errorf("missing key %q", key)
		}
	}
}

func TestLoadLocale_EN_FormatsWithArgs(t *testing.T) {
	l, err := LoadLocale("en")
	if err != nil {
		t.Fatalf("LoadLocale(en): %v", err)
	}
	got := l.T("unit.gb", 5)
	if got != "5 GB" {
		t.Errorf("formatting failed: %q", got)
	}
}

func TestLoadLocale_UnknownFallsBack(t *testing.T) {
	l, err := LoadLocale("klingon")
	if err != nil {
		t.Fatalf("expected fa fallback, got err: %v", err)
	}
	if l.Lang() != "fa" {
		t.Errorf("expected fallback to fa, got %q", l.Lang())
	}
}

func TestLocale_MissingKey(t *testing.T) {
	l, _ := LoadLocale("fa")
	if got := l.T("no.such.key"); got != "[no.such.key]" {
		t.Errorf("missing-key marker wrong: %q", got)
	}
}
