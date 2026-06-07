package bot

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
)

//go:embed locales/*.json
var localesFS embed.FS

// Locale is a flat string table loaded from a JSON file. Keys are dotted
// identifiers (e.g. "menu.trial") and values may include fmt verbs to be
// filled by T's variadic args. Missing keys render as "[key]" — visible
// but non-fatal, so a missing translation never breaks the flow.
type Locale struct {
	lang string
	m    map[string]string
}

// LoadLocale loads the locale file for the given language code. Falls
// back to "fa" if the requested file isn't bundled.
func LoadLocale(lang string) (*Locale, error) {
	candidate := path.Join("locales", lang+".json")
	body, err := localesFS.ReadFile(candidate)
	if err != nil {
		if lang == "fa" {
			return nil, fmt.Errorf("read fa locale: %w", err)
		}
		// Fall back to Persian default.
		return LoadLocale("fa")
	}
	var m map[string]string
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("parse %s locale: %w", lang, err)
	}
	return &Locale{lang: lang, m: m}, nil
}

// T returns the translated string for key, formatting with args if any.
// Missing keys return "[key]" so the gap is obvious in chat.
func (l *Locale) T(key string, args ...any) string {
	v, ok := l.m[key]
	if !ok {
		return "[" + key + "]"
	}
	if len(args) == 0 {
		return v
	}
	return fmt.Sprintf(v, args...)
}

// Lang returns the language code this locale represents.
func (l *Locale) Lang() string { return l.lang }
