package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestRedactsKnownSecretKeys(t *testing.T) {
	var buf bytes.Buffer
	logger := NewForTest(&buf)
	logger.Info("hello",
		"bot_token", "tg-12345:secret",
		"xui_password", "p4ssword",
		"trongrid_api_key", "abcdef",
		"username", "alice",
	)
	got := buf.String()
	for _, leak := range []string{"tg-12345:secret", "p4ssword", "abcdef"} {
		if strings.Contains(got, leak) {
			t.Errorf("secret leaked into log: %q\noutput: %s", leak, got)
		}
	}
	if !strings.Contains(got, "alice") {
		t.Errorf("non-secret value should pass through; output: %s", got)
	}
	if !strings.Contains(got, redacted) {
		t.Errorf("expected redaction marker in output: %s", got)
	}
}
