// Package logging configures the process-wide slog logger and installs
// a handler that redacts known-secret attribute keys before they are
// written. Use slog.Default() everywhere after Init().
package logging

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
)

// secretKeys are attribute keys whose values must never appear in logs.
// Matching is case-insensitive and substring-based so "tg_bot_token"
// and "xui_password" are both caught.
var secretKeys = []string{
	"token",
	"password",
	"api_key",
	"apikey",
	"secret",
	"authorization",
}

const redacted = "[REDACTED]"

// Init resolves level + format and installs the default logger. Returns
// an error only if the level string is malformed.
func Init(level, format string) error {
	lvl, err := parseLevel(level)
	if err != nil {
		return err
	}
	var h slog.Handler
	opts := &slog.HandlerOptions{Level: lvl}
	switch strings.ToLower(format) {
	case "text":
		h = slog.NewTextHandler(os.Stderr, opts)
	default:
		h = slog.NewJSONHandler(os.Stderr, opts)
	}
	slog.SetDefault(slog.New(&redactHandler{inner: h}))
	return nil
}

// NewForTest returns a logger writing to w (useful in unit tests).
func NewForTest(w io.Writer) *slog.Logger {
	return slog.New(&redactHandler{
		inner: slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}),
	})
}

// redactHandler wraps any slog.Handler and replaces values for attribute
// keys matching secretKeys with "[REDACTED]". This is a defense in depth
// — the rule is still "don't log secrets in the first place".
type redactHandler struct {
	inner slog.Handler
}

func (h *redactHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.inner.Enabled(ctx, l)
}

func (h *redactHandler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(redactAttr(a))
		return true
	})
	return h.inner.Handle(ctx, out)
}

func (h *redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	red := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		red[i] = redactAttr(a)
	}
	return &redactHandler{inner: h.inner.WithAttrs(red)}
}

func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{inner: h.inner.WithGroup(name)}
}

func redactAttr(a slog.Attr) slog.Attr {
	if isSecretKey(a.Key) && a.Value.Kind() != slog.KindGroup {
		return slog.String(a.Key, redacted)
	}
	if a.Value.Kind() == slog.KindGroup {
		grp := a.Value.Group()
		out := make([]slog.Attr, len(grp))
		for i, g := range grp {
			out[i] = redactAttr(g)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(out...)}
	}
	return a
}

func isSecretKey(k string) bool {
	lk := strings.ToLower(k)
	for _, s := range secretKeys {
		if strings.Contains(lk, s) {
			return true
		}
	}
	return false
}

func parseLevel(s string) (slog.Level, error) {
	var l slog.Level
	if s == "" {
		return slog.LevelInfo, nil
	}
	return l, l.UnmarshalText([]byte(strings.ToUpper(s)))
}
