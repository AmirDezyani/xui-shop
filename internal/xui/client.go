// Package xui wraps github.com/dimasmir03/client3xui with the retry-and-verify
// semantics that BUILD_SPEC §6 demands:
//
//   - addClient occasionally returns an empty body on success (3x-ui issues
//     #3052, #3236). We retry then verify by re-listing the inbound's
//     ClientStats and looking up the email we just submitted.
//   - Some panel versions take totalGB as bytes, others as GB. The wrapper
//     accepts TotalBytes from callers and the operator's panel version
//     determines what we send (see Convention below). Test empirically.
//   - expiryTime is milliseconds since epoch; 0 = never.
//
// Convention: callers always pass bytes. If your panel turns out to want GB,
// flip TotalBytesAsGB to true in Config — that's the only place to touch.
package xui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	cxui "github.com/dimasmir03/client3xui"
	xproxy "golang.org/x/net/proxy"
)

// Config configures the xui Client.
type Config struct {
	BaseURL     string // panel base URL, e.g. https://panel.example.com:54321 (may include a base path)
	SubURL      string // optional subscription service URL, e.g. https://example.com:2096
	Host        string // optional Host header override
	Username    string
	Password    string
	HTTPProxy   string // optional SOCKS5 proxy (socks5://user:pass@host:port). Applied to BOTH login + API calls.
	Timeout     time.Duration
	UserAgent   string

	// TotalBytesAsGB controls how Provision sends the data cap. Some
	// older 3x-ui versions take totalGB as a GB value rather than bytes.
	// Default false (bytes). Flip to true if your panel reports the
	// wrong number after provisioning.
	TotalBytesAsGB bool
}

// Client is the high-level wrapper used by the bot, orders, and provisioning code.
type Client struct {
	cfg Config
	raw *cxui.Client
}

// New builds a Client. Returns an error only if HTTPProxy is malformed.
func New(cfg Config) (*Client, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "xui-seller/0.1"
	}
	httpClient, err := buildHTTPClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("xui http client: %w", err)
	}
	raw := cxui.New(cxui.Config{
		Url:      strings.TrimRight(cfg.BaseURL, "/"),
		SubUrl:   strings.TrimRight(cfg.SubURL, "/"),
		Host:     cfg.Host,
		Username: cfg.Username,
		Password: cfg.Password,
		Client:   httpClient,
	})
	return &Client{cfg: cfg, raw: raw}, nil
}

// Ping verifies the panel is reachable and credentials work by listing
// inbounds (which forces a login). Call at boot for fast-fail.
func (c *Client) Ping(ctx context.Context) error {
	if _, err := c.raw.GetInbounds(ctx); err != nil {
		return fmt.Errorf("xui ping: %w", err)
	}
	return nil
}

// GetInbound returns the configured inbound (settings, streamSettings,
// clientStats). Used both to verify provisioning and to construct VLESS links.
func (c *Client) GetInbound(ctx context.Context, inboundID uint) (cxui.Inbound, error) {
	resp, err := c.raw.GetInbound(ctx, inboundID)
	if err != nil {
		return cxui.Inbound{}, fmt.Errorf("get inbound %d: %w", inboundID, err)
	}
	return resp.Obj, nil
}

// ListInbounds returns every inbound on the panel. The dashboard uses
// it for the inbound picker after a successful connection test.
func (c *Client) ListInbounds(ctx context.Context) ([]cxui.Inbound, error) {
	resp, err := c.raw.GetInbounds(ctx)
	if err != nil {
		return nil, fmt.Errorf("list inbounds: %w", err)
	}
	return resp.Obj, nil
}

// GetPanelSettings returns the panel-wide settings (used to detect
// whether the subscription service is enabled, what port/path it uses).
func (c *Client) GetPanelSettings(ctx context.Context) (*cxui.PanelSettings, error) {
	resp, err := c.raw.GetPanelSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("get panel settings: %w", err)
	}
	return resp.Obj, nil
}

// DeleteClient removes a client from an inbound by its UUID. Admin use.
// client3xui's Do never inspects the panel's success flag, so we do —
// a 200 with success=false (e.g. unknown client) must not read as a
// silent success to callers that care.
func (c *Client) DeleteClient(ctx context.Context, inboundID uint, uuid string) error {
	resp, err := c.raw.DeleteClient(ctx, inboundID, uuid)
	if err != nil {
		return fmt.Errorf("delete client %s: %w", uuid, err)
	}
	if resp != nil && !resp.Success {
		return fmt.Errorf("delete client %s: panel: %s", uuid, resp.Msg)
	}
	return nil
}

// NewEmail generates a per-client identifier of the form tg<tgID>_<8hex>.
// Per BUILD_SPEC §6, email must be unique across all clients on the panel.
func NewEmail(tgID int64) (string, error) {
	b := make([]byte, 4)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return fmt.Sprintf("tg%d_%s", tgID, hex.EncodeToString(b)), nil
}

// NewUUID generates a v4-shaped UUID. We don't import a UUID library because
// 3x-ui only needs a 36-char string of the right format; standard crypto/rand
// covers that.
func NewUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// NewSubID generates a short opaque ID used by 3x-ui's subscription service.
func NewSubID() (string, error) {
	b := make([]byte, 8)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// buildHTTPClient wires the optional SOCKS5 proxy and timeout. The
// client3xui library reuses cookies between calls, so a single client
// is correct.
func buildHTTPClient(cfg Config) (*http.Client, error) {
	transport := &http.Transport{
		ForceAttemptHTTP2: true,
		MaxIdleConns:      10,
		IdleConnTimeout:   90 * time.Second,
	}
	if cfg.HTTPProxy != "" {
		u, err := url.Parse(cfg.HTTPProxy)
		if err != nil {
			return nil, fmt.Errorf("parse proxy: %w", err)
		}
		if u.Scheme != "socks5" && u.Scheme != "socks5h" {
			return nil, fmt.Errorf("unsupported proxy scheme %q (use socks5://...)", u.Scheme)
		}
		var auth *xproxy.Auth
		if u.User != nil {
			pw, _ := u.User.Password()
			auth = &xproxy.Auth{User: u.User.Username(), Password: pw}
		}
		dialer, err := xproxy.SOCKS5("tcp", u.Host, auth, xproxy.Direct)
		if err != nil {
			return nil, fmt.Errorf("socks5 dialer: %w", err)
		}
		ctxDialer, ok := dialer.(xproxy.ContextDialer)
		if !ok {
			return nil, errors.New("socks5 dialer does not support ContextDialer")
		}
		transport.DialContext = ctxDialer.DialContext
	}
	return &http.Client{
		Transport: roundTripperWithUA(transport, cfg.UserAgent),
		Timeout:   cfg.Timeout,
	}, nil
}

type uaTransport struct {
	rt http.RoundTripper
	ua string
}

func (t *uaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", t.ua)
	}
	return t.rt.RoundTrip(r)
}

func roundTripperWithUA(rt http.RoundTripper, ua string) http.RoundTripper {
	return &uaTransport{rt: rt, ua: ua}
}
