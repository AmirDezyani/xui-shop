// xui-seller is the single binary that runs the bot, API, and watcher.
//
// From Phase 3 the DB settings row (dashboard-edited) is the source of
// truth for bot/xui config; env vars seed it once on the first boot
// (settings.SeedFromEnv) and are ignored afterwards. A fresh install
// boots with nothing but a DSN: the API + dashboard come up, the bot
// and watcher are skipped with a status-board note until the operator
// configures them and restarts. In --mode=all the subsystems share one
// process so the bot's "I've paid" button can nudge the watcher
// (Supervisor.Trigger) and dashboard network edits can nudge a
// reconcile (Supervisor.Reconcile).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/api"
	"github.com/AmirDezyani/xui-seller/internal/bot"
	_ "github.com/AmirDezyani/xui-seller/internal/chains/bsc"  // self-registers BEP20
	_ "github.com/AmirDezyani/xui-seller/internal/chains/tron" // self-registers TRC20
	"github.com/AmirDezyani/xui-seller/internal/config"
	"github.com/AmirDezyani/xui-seller/internal/db"
	"github.com/AmirDezyani/xui-seller/internal/logging"
	"github.com/AmirDezyani/xui-seller/internal/notify"
	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
	"github.com/AmirDezyani/xui-seller/internal/watcher"
	"github.com/AmirDezyani/xui-seller/internal/xui"
	"github.com/AmirDezyani/xui-seller/web"
)

// version is stamped by the release build:
//
//	go build -ldflags "-X main.version=<tag>"
//
// (deploy/Dockerfile passes it as a build arg). "dev" for plain builds.
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "all", "subsystem to run: all | bot | api | watcher")
	flag.Parse()
	m := config.Mode(*mode)

	cfg, err := config.Load(m)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := logging.Init(cfg.LogLevel, cfg.LogFormat); err != nil {
		return fmt.Errorf("init logging: %w", err)
	}
	slog.Info("starting", "mode", *mode, "driver", cfg.DatabaseDriver, "version", version, "supervised", cfg.Supervised)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(cfg.DatabaseDriver, cfg.DatabaseDSN)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer database.Close()

	n, err := db.Migrate(ctx, database)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	slog.Info("migrations applied", "count", n)

	// One-shot env -> DB seed; afterwards the dashboard is authoritative.
	if _, err := settings.SeedFromEnv(ctx, database, settings.SeedInput{
		BotToken:         cfg.BotToken,
		BotUsername:      cfg.BotUsername,
		XUIBaseURL:       cfg.XUIBaseURL,
		XUISubURL:        cfg.XUISubURL,
		XUIUsername:      cfg.XUIUsername,
		XUIPassword:      cfg.XUIPassword,
		XUIInboundID:     int(cfg.XUIInboundID),
		TrialEnabled:     cfg.TrialEnabled,
		TrialGB:          cfg.TrialGB,
		TrialDays:        cfg.TrialDays,
		TrialOncePerUser: cfg.TrialOncePerUser,
	}); err != nil {
		return fmt.Errorf("seed settings: %w", err)
	}

	settingsStore := settings.New(database)
	orderRepo := orders.New(database)

	// Effective config: the DB row, post-seed.
	eff, err := settingsStore.Get(ctx)
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	botConfigured := eff.BotToken != ""
	xuiConfigured := eff.XUIBaseURL != "" && eff.XUIUsername != "" && eff.XUIPassword != ""

	const configureHint = "configure it in the dashboard (run --mode=all or --mode=api) or via env on the first boot, then restart"

	status := api.NewStatusBoard(*mode)
	var wg sync.WaitGroup
	errCh := make(chan error, 4)

	// Bot/watcher stack — everything that talks to 3x-ui. Built only
	// when the panel connection is configured.
	var (
		sup         *watcher.Supervisor
		reconcileFn func()
		trigger     bot.TriggerFunc
		notifier    notify.Notifier = notify.Noop{}
		subPath     string
	)
	needsStack := m == config.ModeBot || m == config.ModeWatcher || m == config.ModeAll
	if needsStack && xuiConfigured {
		// Subscription links are used only when the operator configured
		// the sub service base URL; otherwise raw vless:// links.
		if eff.XUISubURL != "" {
			subPath = eff.XUISubPath
		}
		xuiClient, err := xui.New(xui.Config{
			BaseURL:  eff.XUIBaseURL,
			SubURL:   eff.XUISubURL,
			Username: eff.XUIUsername,
			Password: eff.XUIPassword,
		})
		if err != nil {
			return fmt.Errorf("build xui client: %w", err)
		}
		// Warn-only: a panel that is momentarily down must not
		// crash-loop the whole product; provisioning retries per-op.
		pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := xuiClient.Ping(pingCtx); err != nil {
			slog.Warn("3x-ui panel not reachable at boot; continuing", "base_url", eff.XUIBaseURL, "err", err)
		} else {
			slog.Info("xui panel reachable", "base_url", eff.XUIBaseURL)
		}
		cancel()

		prov := &orders.Provisioner{
			Repo:        orderRepo,
			DB:          database,
			XUI:         xuiClient,
			Settings:    settingsStore,
			Notifier:    notifier,
			DisplayName: "xui-seller",
			SubPath:     subPath,
		}
		sup = watcher.New(orderRepo, settingsStore, prov)
		sup.SweepInterval = time.Minute
		reconcileFn = sup.Reconcile
		trigger = bot.TriggerFunc(sup.Trigger)

		// Bot subsystem (bot/all modes).
		if m == config.ModeBot || m == config.ModeAll {
			if !botConfigured {
				if m == config.ModeBot {
					return errors.New("bot mode: bot token not set; " + configureHint)
				}
				status.Set("bot", api.StateNotConfigured, "bot token not set; "+configureHint)
				slog.Warn("bot skipped: token not set")
			} else {
				botSvc, err := bot.New(bot.Deps{
					DB:       database,
					XUI:      xuiClient,
					Settings: settingsStore,
					Orders:   orderRepo,
					Trigger:  trigger,
					Config: bot.Config{
						Token:       eff.BotToken,
						Username:    eff.BotUsername,
						Proxy:       cfg.TelegramProxy,
						DisplayName: "xui-seller",
						SubPath:     subPath,
					},
				})
				if err != nil {
					// A bad token must not take the dashboard down in all
					// mode — the operator needs the dashboard to fix it.
					if m == config.ModeBot {
						return fmt.Errorf("init bot: %w", err)
					}
					status.Set("bot", api.StateError, "init failed: "+err.Error())
					slog.Error("bot init failed; continuing without bot", "err", err)
				} else {
					notifier = botSvc.AsNotifier()
					prov.Notifier = notifier
					sup.Notifier = notifier
					wg.Add(1)
					go func() {
						defer wg.Done()
						if err := botSvc.Run(ctx); err != nil {
							errCh <- fmt.Errorf("bot: %w", err)
						}
					}()
					status.Set("bot", api.StateRunning, "")
					slog.Info("ready", "subsystem", "bot")
				}
			}
		}

		// Watcher subsystem (watcher/all modes).
		if m == config.ModeWatcher || m == config.ModeAll {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := sup.Run(ctx); err != nil {
					errCh <- fmt.Errorf("watcher: %w", err)
				}
			}()
			status.Set("watcher", api.StateRunning, "")
			slog.Info("ready", "subsystem", "watcher")
		}
	} else if needsStack {
		detail := "3x-ui connection not configured; " + configureHint
		switch m {
		case config.ModeBot, config.ModeWatcher:
			return errors.New(string(m) + " mode: " + detail)
		default: // all
			status.Set("bot", api.StateNotConfigured, detail)
			status.Set("watcher", api.StateNotConfigured, detail)
			slog.Warn("bot + watcher skipped: 3x-ui connection not configured")
		}
	}

	// API subsystem (api/all modes) — always runs in these modes so a
	// fresh install can be configured from the browser.
	if m == config.ModeAPI || m == config.ModeAll {
		if err := api.EnsureOperator(ctx, database, cfg.OperatorUsername, cfg.OperatorPassword); err != nil {
			return fmt.Errorf("ensure operator: %w", err)
		}
		if m == config.ModeAPI {
			status.Set("bot", api.StateDisabled, "runs in a separate process (mode=api)")
			status.Set("watcher", api.StateDisabled, "runs in a separate process (mode=api)")
		}
		srv := api.New(api.Deps{
			DB:           database,
			Settings:     settingsStore,
			Orders:       orderRepo,
			BootSettings: eff,
			Reconcile:    reconcileFn,
			Status:       status,
			SPA:          web.Dist(),
			ListenAddr:   cfg.ListenAddr,
			Supervised:   cfg.Supervised,
			// Cancelling the signal context unwinds run() normally →
			// exit code 0 → the supervisor restarts us with the
			// current DB settings. That IS the dashboard Restart.
			RequestShutdown: stop,
		})
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := srv.Run(ctx); err != nil {
				errCh <- fmt.Errorf("api: %w", err)
			}
		}()
		status.Set("api", api.StateRunning, "")
		slog.Info("ready", "subsystem", "api", "listen", cfg.ListenAddr)
	}

	select {
	case <-ctx.Done():
	case err := <-errCh:
		slog.Error("subsystem failed", "err", err)
		stop()
	}
	slog.Info("shutting down")
	wg.Wait()
	close(errCh)
	var multi []error
	for e := range errCh {
		multi = append(multi, e)
	}
	if len(multi) > 0 {
		return errors.Join(multi...)
	}
	return nil
}
