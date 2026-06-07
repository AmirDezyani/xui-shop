package xui

import (
	"net/url"
	"strings"
	"testing"

	cxui "github.com/dimasmir03/client3xui"
)

// makeClient builds a Client without an HTTP client (we never call out
// in these tests). Constructor returns error only on bad proxy parsing,
// so this won't fail.
func makeClient(t *testing.T, cfg Config) *Client {
	t.Helper()
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://panel.example.com:54321"
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestVLESSLink_RealityTCP(t *testing.T) {
	c := makeClient(t, Config{})
	inbound := cxui.Inbound{
		ID:       1,
		Port:     443,
		Protocol: "vless",
		StreamSettings: `{
			"network": "tcp",
			"security": "reality",
			"realitySettings": {
				"serverName": "www.cloudflare.com",
				"fingerprint": "chrome",
				"publicKey": "PUBKEY123",
				"shortIds": ["abcd", "ef"],
				"spiderX": "/"
			}
		}`,
		Settings: `{"clients":[{"id":"11111111-2222-3333-4444-555555555555","flow":"xtls-rprx-vision"}]}`,
	}
	link, err := c.VLESSLink(inbound, "11111111-2222-3333-4444-555555555555", "Trial-1")
	if err != nil {
		t.Fatalf("VLESSLink: %v", err)
	}
	if !strings.HasPrefix(link, "vless://11111111-2222-3333-4444-555555555555@www.cloudflare.com:443?") {
		t.Errorf("unexpected prefix: %s", link)
	}
	got, fragment := splitFragment(link)
	if fragment != "Trial-1" {
		t.Errorf("fragment = %q, want Trial-1", fragment)
	}
	q := parseQuery(t, got)
	for k, want := range map[string]string{
		"type":     "tcp",
		"security": "reality",
		"sni":      "www.cloudflare.com",
		"pbk":      "PUBKEY123",
		"fp":       "chrome",
		"sid":      "abcd",
		"spx":      "/",
		"flow":     "xtls-rprx-vision",
	} {
		if got := q.Get(k); got != want {
			t.Errorf("query %q = %q, want %q (link: %s)", k, got, want, link)
		}
	}
}

func TestVLESSLink_WSTLS(t *testing.T) {
	c := makeClient(t, Config{})
	inbound := cxui.Inbound{
		ID:       2,
		Port:     8443,
		Protocol: "vless",
		Listen:   "203.0.113.5", // public IP; TLS without SNI → use Listen
		StreamSettings: `{
			"network": "ws",
			"security": "tls",
			"wsSettings": {"path": "/ws", "headers": {"Host": "cdn.example.com"}},
			"tlsSettings": {"serverName": "cdn.example.com", "alpn": ["h2","http/1.1"], "fingerprint": "firefox"}
		}`,
		Settings: `{"clients":[{"id":"abc","flow":""}]}`,
	}
	link, err := c.VLESSLink(inbound, "abc", "WS-Config")
	if err != nil {
		t.Fatalf("VLESSLink: %v", err)
	}
	// SNI wins over Listen for the host part.
	if !strings.Contains(link, "@cdn.example.com:8443?") {
		t.Errorf("host should be cdn.example.com: %s", link)
	}
	body, _ := splitFragment(link)
	q := parseQuery(t, body)
	for k, want := range map[string]string{
		"type":     "ws",
		"security": "tls",
		"path":     "/ws",
		"host":     "cdn.example.com",
		"sni":      "cdn.example.com",
		"alpn":     "h2,http/1.1",
		"fp":       "firefox",
	} {
		if got := q.Get(k); got != want {
			t.Errorf("query %q = %q, want %q", k, got, want)
		}
	}
	if q.Has("flow") {
		t.Errorf("flow should be omitted when empty, got %q", q.Get("flow"))
	}
}

func TestVLESSLink_GRPC(t *testing.T) {
	c := makeClient(t, Config{})
	inbound := cxui.Inbound{
		ID:       3,
		Port:     2096,
		Protocol: "vless",
		Listen:   "::",
		StreamSettings: `{
			"network": "grpc",
			"security": "none",
			"grpcSettings": {"serviceName": "myservice", "multiMode": true}
		}`,
		Settings: `{"clients":[{"id":"u1"}]}`,
	}
	link, err := c.VLESSLink(inbound, "u1", "grpc")
	if err != nil {
		t.Fatalf("VLESSLink: %v", err)
	}
	if !strings.Contains(link, "@HOST_NOT_CONFIGURED:2096?") {
		t.Errorf("expected placeholder host: %s", link)
	}
	body, _ := splitFragment(link)
	q := parseQuery(t, body)
	if q.Get("type") != "grpc" || q.Get("serviceName") != "myservice" || q.Get("mode") != "multi" {
		t.Errorf("grpc params wrong: %s", link)
	}
}

func TestVLESSLink_WrongProtocol(t *testing.T) {
	c := makeClient(t, Config{})
	in := cxui.Inbound{Protocol: "trojan"}
	if _, err := c.VLESSLink(in, "uuid", "x"); err == nil {
		t.Fatal("expected error for non-vless inbound")
	}
}

func TestSubscriptionLink(t *testing.T) {
	c := makeClient(t, Config{
		BaseURL: "https://panel.example.com:54321",
		SubURL:  "https://example.com:2096",
	})
	got := c.SubscriptionLink("/user/", "abc123")
	want := "https://example.com:2096/user/abc123"
	if got != want {
		t.Errorf("SubscriptionLink = %q, want %q", got, want)
	}
	if c.SubscriptionLink("/user/", "") != "" {
		t.Errorf("empty subID should yield empty link")
	}

	// Falls back to BaseURL if SubURL not set.
	c2 := makeClient(t, Config{BaseURL: "https://panel.example.com:54321"})
	got2 := c2.SubscriptionLink("sub", "xyz")
	want2 := "https://panel.example.com:54321/sub/xyz"
	if got2 != want2 {
		t.Errorf("fallback SubscriptionLink = %q, want %q", got2, want2)
	}
}

func TestBytesToGB_RoundsUp(t *testing.T) {
	cases := []struct {
		in   uint64
		want uint64
	}{
		{0, 0},
		{1, 1},                          // any nonzero → at least 1
		{1 << 30, 1},                    // exactly 1 GiB
		{(1 << 30) + 1, 2},              // 1 GiB + 1 byte → 2
		{5 * (1 << 30), 5},
	}
	for _, tc := range cases {
		if got := bytesToGB(tc.in); got != tc.want {
			t.Errorf("bytesToGB(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestNewIdentifiers(t *testing.T) {
	email, err := NewEmail(12345)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(email, "tg12345_") || len(email) != len("tg12345_")+8 {
		t.Errorf("unexpected email %q", email)
	}
	uuid, err := NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if len(uuid) != 36 || strings.Count(uuid, "-") != 4 {
		t.Errorf("unexpected uuid %q", uuid)
	}
	// Version 4 nibble.
	if uuid[14] != '4' {
		t.Errorf("uuid version nibble = %c, want 4 (uuid: %s)", uuid[14], uuid)
	}
	sub, err := NewSubID()
	if err != nil {
		t.Fatal(err)
	}
	if len(sub) != 16 {
		t.Errorf("unexpected subID len: %d (%s)", len(sub), sub)
	}
}

func TestQRPNG(t *testing.T) {
	png, err := QRPNG("vless://abc@example.com:443?type=tcp&security=none#x", 0)
	if err != nil {
		t.Fatalf("QRPNG: %v", err)
	}
	if len(png) < 100 {
		t.Errorf("PNG too small: %d bytes", len(png))
	}
	// PNG magic number.
	if string(png[:4]) != "\x89PNG" {
		t.Errorf("not a PNG: %x", png[:4])
	}
}

func splitFragment(link string) (string, string) {
	if i := strings.Index(link, "#"); i >= 0 {
		return link[:i], link[i+1:]
	}
	return link, ""
}

func parseQuery(t *testing.T, link string) url.Values {
	t.Helper()
	i := strings.Index(link, "?")
	if i < 0 {
		return url.Values{}
	}
	v, err := url.ParseQuery(link[i+1:])
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	return v
}
