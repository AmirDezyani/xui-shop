// Package bot hosts the Telegram bot: command/callback handlers, locale
// strings, and the trial-claim flow. Wires up against go-telegram/bot
// in long-polling mode (default) — webhook can be added later, but
// long-polling needs no inbound port and is censorship-resilient.
package bot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	tgbot "github.com/go-telegram/bot"
	xproxy "golang.org/x/net/proxy"

	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
	"github.com/AmirDezyani/xui-seller/internal/xui"
)

// Config is the subset of operator config the bot cares about. Built
// from internal/config at boot.
type Config struct {
	Token        string
	Username     string
	Proxy        string // optional SOCKS5 URL
	InboundID    uint
	DisplayName  string // remark used in vless link "#display" — e.g. operator brand

	// Trial settings
	TrialEnabled     bool
	TrialDays        int
	TrialGB          int
	TrialOncePerUser bool

	// Subscription URL path picked from PanelSettings (Phase 1 reads it
	// once at boot via xui.GetPanelSettings; or leave empty to always
	// build raw vless links).
	SubPath string

	// PaymentWindow caps how long a buy invoice stays payable before
	// it auto-expires. The watcher sweeper enforces it server-side too.
	PaymentWindow time.Duration
}

// TriggerFunc nudges the watcher's polling goroutine for a network so
// the bot's "I've paid" button gets an instant re-check rather than
// waiting for the next interval. nil is acceptable (the recheck still
// works on the next normal poll).
type TriggerFunc func(networkID int64) bool

// Deps bundles external collaborators. Lets tests inject fakes.
type Deps struct {
	DB       *sql.DB
	XUI      *xui.Client
	Settings *settings.Store
	Orders   *orders.Repo
	Trigger  TriggerFunc
	Config   Config
}

// Bot is the Telegram bot. Construct via New, then Run.
type Bot struct {
	deps Deps
	tg   *tgbot.Bot
	loc  *Locale
}

// New builds a Bot. Returns an error if the token is empty, the proxy
// URL is malformed, or Telegram's /getMe fails (which is how we detect
// a bad token early).
func New(deps Deps) (*Bot, error) {
	if deps.Config.Token == "" {
		return nil, errors.New("bot token is empty")
	}
	loc, err := LoadLocale("fa")
	if err != nil {
		return nil, fmt.Errorf("load locale: %w", err)
	}

	httpClient, err := buildHTTPClient(deps.Config.Proxy)
	if err != nil {
		return nil, fmt.Errorf("bot http client: %w", err)
	}

	b := &Bot{deps: deps, loc: loc}
	opts := []tgbot.Option{
		tgbot.WithHTTPClient(60*time.Second, httpClient),
		tgbot.WithErrorsHandler(func(err error) {
			slog.Error("telegram error", "err", err)
		}),
		tgbot.WithDefaultHandler(b.handleDefault),
	}

	tg, err := tgbot.New(deps.Config.Token, opts...)
	if err != nil {
		return nil, fmt.Errorf("new telegram bot: %w", err)
	}
	b.tg = tg

	b.registerHandlers()
	return b, nil
}

// Run starts long-polling and blocks until ctx is cancelled. The
// underlying library treats ctx cancellation as the shutdown signal.
func (b *Bot) Run(ctx context.Context) error {
	slog.Info("telegram bot starting", "username", b.deps.Config.Username, "mode", "long-poll")
	b.tg.Start(ctx)
	slog.Info("telegram bot stopped")
	return nil
}

// registerHandlers wires command + callback patterns to method handlers.
// Patterns are matched in registration order; specific matches first.
func (b *Bot) registerHandlers() {
	b.tg.RegisterHandler(tgbot.HandlerTypeMessageText, "/start", tgbot.MatchTypePrefix, b.handleStart)

	// Callback prefixes are short and stable so we can swap implementations
	// without invalidating outstanding inline keyboards.
	b.tg.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "menu:trial", tgbot.MatchTypeExact, b.handleTrial)
	b.tg.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "menu:buy", tgbot.MatchTypeExact, b.handleBuy)
	b.tg.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "menu:configs", tgbot.MatchTypeExact, b.handleMyConfigs)
	b.tg.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "menu:support", tgbot.MatchTypeExact, b.handleSupport)

	// Buy flow callbacks (prefix match: "buy:p:<plan>", "buy:pn:<plan>:<net>", "buy:r:<order>")
	b.tg.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "buy:p:", tgbot.MatchTypePrefix, b.handleBuyPickPlan)
	b.tg.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "buy:pn:", tgbot.MatchTypePrefix, b.handleBuyPickNetwork)
	b.tg.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "buy:r:", tgbot.MatchTypePrefix, b.handleBuyRecheck)
}

// buildHTTPClient mirrors xui.buildHTTPClient — separate copy because the
// bot's timeout and proxy can differ from xui's, and to keep the package
// self-contained. Returns http.DefaultClient with extra timeout if no
// proxy is configured.
func buildHTTPClient(proxyURL string) (*http.Client, error) {
	transport := &http.Transport{
		ForceAttemptHTTP2: true,
		MaxIdleConns:      10,
		IdleConnTimeout:   90 * time.Second,
	}
	if proxyURL != "" {
		u, err := url.Parse(proxyURL)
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
		Transport: transport,
		Timeout:   65 * time.Second, // > long-poll timeout of 60s
	}, nil
}
