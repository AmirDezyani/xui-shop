package xui

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	cxui "github.com/dimasmir03/client3xui"
)

// SubscriptionLink returns the subscription URL that 3x-ui serves
// per-client when its subscription service is enabled. Build the URL
// from the SubURL provided at Config time (or fall back to BaseURL) +
// /<subPath>/<subID>. Caller passes the subPath from PanelSettings
// (typically "/sub/" or "/user/"). Returns "" if SubID is empty.
func (c *Client) SubscriptionLink(subPath, subID string) string {
	if subID == "" {
		return ""
	}
	base := c.cfg.SubURL
	if base == "" {
		base = c.cfg.BaseURL
	}
	base = strings.TrimRight(base, "/")
	subPath = "/" + strings.Trim(subPath, "/")
	return base + subPath + "/" + subID
}

// VLESSLink builds a raw vless:// URL from the inbound's stream + protocol
// settings and the client UUID. The remark (the # fragment) becomes the
// config's display name in the user's VPN client. Returns an error if the
// inbound is not a vless inbound or the stream settings can't be parsed.
//
// Supported networks: tcp, ws, grpc, http (h2), httpupgrade.
// Supported securities: none, tls, reality.
//
// This intentionally does NOT pull in a third-party VLESS-URL builder —
// the format is short and the structure is stable; reproducing it here
// avoids an extra dep and keeps the truth in one place.
func (c *Client) VLESSLink(inbound cxui.Inbound, uuid, remark string) (string, error) {
	if !strings.EqualFold(inbound.Protocol, "vless") {
		return "", fmt.Errorf("inbound %d is %q, not vless", inbound.ID, inbound.Protocol)
	}
	ss, err := parseStreamSettings(inbound.StreamSettings)
	if err != nil {
		return "", fmt.Errorf("parse stream settings: %w", err)
	}
	settings, err := parseVLESSSettings(inbound.Settings)
	if err != nil {
		return "", fmt.Errorf("parse vless settings: %w", err)
	}

	host := pickHost(inbound, ss)
	port := inbound.Port

	q := url.Values{}
	q.Set("type", ss.Network)
	q.Set("security", ss.Security)

	// Flow comes from the per-client settings; fall back to the inbound default.
	flow := settings.flowFor(uuid)
	if flow != "" {
		q.Set("flow", flow)
	}

	// Per-transport params.
	switch ss.Network {
	case "tcp":
		if ss.TCPSettings.Header.Type != "" {
			q.Set("headerType", ss.TCPSettings.Header.Type)
		}
	case "ws":
		if ss.WSSettings.Path != "" {
			q.Set("path", ss.WSSettings.Path)
		}
		if h := ss.WSSettings.Headers.Host; h != "" {
			q.Set("host", h)
		}
	case "grpc":
		if ss.GRPCSettings.ServiceName != "" {
			q.Set("serviceName", ss.GRPCSettings.ServiceName)
		}
		if ss.GRPCSettings.MultiMode {
			q.Set("mode", "multi")
		}
	case "http", "h2":
		if ss.HTTPSettings.Path != "" {
			q.Set("path", ss.HTTPSettings.Path)
		}
		if len(ss.HTTPSettings.Host) > 0 {
			q.Set("host", strings.Join(ss.HTTPSettings.Host, ","))
		}
	case "httpupgrade":
		if ss.HTTPUpgradeSettings.Path != "" {
			q.Set("path", ss.HTTPUpgradeSettings.Path)
		}
		if h := ss.HTTPUpgradeSettings.Host; h != "" {
			q.Set("host", h)
		}
	}

	// Per-security params.
	switch ss.Security {
	case "tls":
		if ss.TLSSettings.ServerName != "" {
			q.Set("sni", ss.TLSSettings.ServerName)
		}
		if len(ss.TLSSettings.ALPN) > 0 {
			q.Set("alpn", strings.Join(ss.TLSSettings.ALPN, ","))
		}
		if ss.TLSSettings.Fingerprint != "" {
			q.Set("fp", ss.TLSSettings.Fingerprint)
		}
	case "reality":
		if ss.RealitySettings.ServerName != "" {
			q.Set("sni", ss.RealitySettings.ServerName)
		}
		if ss.RealitySettings.PublicKey != "" {
			q.Set("pbk", ss.RealitySettings.PublicKey)
		}
		if ss.RealitySettings.Fingerprint != "" {
			q.Set("fp", ss.RealitySettings.Fingerprint)
		}
		// shortIds is an array; the first is picked by the client.
		if len(ss.RealitySettings.ShortIDs) > 0 {
			q.Set("sid", ss.RealitySettings.ShortIDs[0])
		}
		if ss.RealitySettings.SpiderX != "" {
			q.Set("spx", ss.RealitySettings.SpiderX)
		}
	}

	frag := url.PathEscape(remark)
	return fmt.Sprintf("vless://%s@%s:%d?%s#%s",
		uuid, host, port, q.Encode(), frag), nil
}

// pickHost picks the address that goes into vless://uuid@HOST:port.
// Priority: TLS/Reality SNI > inbound's listen address (if non-empty
// and not :: / 0.0.0.0) > placeholder. The operator's real public host
// usually comes from the SNI in production setups.
func pickHost(in cxui.Inbound, ss streamSettings) string {
	if ss.Security == "reality" && ss.RealitySettings.ServerName != "" {
		return ss.RealitySettings.ServerName
	}
	if ss.Security == "tls" && ss.TLSSettings.ServerName != "" {
		return ss.TLSSettings.ServerName
	}
	listen := strings.TrimSpace(in.Listen)
	if listen != "" && listen != "::" && listen != "0.0.0.0" {
		return listen
	}
	// Operator is expected to set a public hostname via TLS SNI / Reality
	// ServerName. If neither is set we emit a placeholder so the broken
	// link is obvious instead of silently shipping "0.0.0.0".
	return "HOST_NOT_CONFIGURED"
}

// streamSettings is the subset of 3x-ui's streamSettings JSON we need
// to construct a VLESS link. Anything we don't read stays untyped.
type streamSettings struct {
	Network             string              `json:"network"`
	Security            string              `json:"security"`
	TCPSettings         tcpSettings         `json:"tcpSettings"`
	WSSettings          wsSettings          `json:"wsSettings"`
	GRPCSettings        grpcSettings        `json:"grpcSettings"`
	HTTPSettings        httpSettings        `json:"httpSettings"`
	HTTPUpgradeSettings httpUpgradeSettings `json:"httpupgradeSettings"`
	TLSSettings         tlsSettings         `json:"tlsSettings"`
	RealitySettings     realitySettings     `json:"realitySettings"`
}

type tcpSettings struct {
	Header struct {
		Type string `json:"type"`
	} `json:"header"`
}

type wsSettings struct {
	Path    string `json:"path"`
	Headers struct {
		Host string `json:"Host"`
	} `json:"headers"`
}

type grpcSettings struct {
	ServiceName string `json:"serviceName"`
	MultiMode   bool   `json:"multiMode"`
}

type httpSettings struct {
	Path string   `json:"path"`
	Host []string `json:"host"`
}

type httpUpgradeSettings struct {
	Path string `json:"path"`
	Host string `json:"host"`
}

type tlsSettings struct {
	ServerName  string   `json:"serverName"`
	ALPN        []string `json:"alpn"`
	Fingerprint string   `json:"fingerprint"`
}

type realitySettings struct {
	ServerName  string   `json:"serverName"`
	Fingerprint string   `json:"fingerprint"`
	PublicKey   string   `json:"publicKey"`
	ShortIDs    []string `json:"shortIds"`
	SpiderX     string   `json:"spiderX"`
	// XTLS Reality variants nest settings under "settings" in some
	// 3x-ui versions; if your panel does this and links come out wrong,
	// extend the struct.
}

func parseStreamSettings(raw string) (streamSettings, error) {
	var ss streamSettings
	if raw == "" {
		return ss, nil
	}
	if err := json.Unmarshal([]byte(raw), &ss); err != nil {
		return ss, err
	}
	if ss.Network == "" {
		ss.Network = "tcp"
	}
	if ss.Security == "" {
		ss.Security = "none"
	}
	return ss, nil
}

// vlessSettings is the subset of the inbound's `settings` JSON we need:
// per-client overrides (especially Flow). 3x-ui stores it as a JSON
// string; we decode it once.
type vlessSettings struct {
	Clients []struct {
		ID   string `json:"id"`
		Flow string `json:"flow"`
	} `json:"clients"`
}

// flowFor returns the per-client flow override for `uuid`, falling back
// to the first client's flow if our specific UUID isn't in the list yet
// (which can happen if we're building a link before the panel re-fetch
// catches up). Returns "" if no clients are configured.
func (s vlessSettings) flowFor(uuid string) string {
	for _, cl := range s.Clients {
		if cl.ID == uuid {
			return cl.Flow
		}
	}
	if len(s.Clients) > 0 {
		return s.Clients[0].Flow
	}
	return ""
}

func parseVLESSSettings(raw string) (vlessSettings, error) {
	var s vlessSettings
	if raw == "" {
		return s, nil
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return s, err
	}
	return s, nil
}
