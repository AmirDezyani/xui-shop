// xui-seller is the single binary that runs the bot, API, and watcher.
//
// Phase 2 wires bot + watcher. The API (Phase 3) is still a stub.
// Mode flag selects which subsystems run. ModeAll runs bot + watcher
// in the same process so the bot's "I've paid" button can nudge the
// watcher's polling goroutine via a shared Supervisor.Trigger.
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

	"github.com/AmirDezyani/xui-seller/internal/bot"
	_ "github.com/AmirDezyani/xui-seller/internal/chains/tron" // self-registers TRC20
	"github.com/AmirDezyani/xui-seller/internal/config"
	"github.com/AmirDezyani/xui-seller/internal/db"
	"github.com/AmirDezyani/xui-seller/internal/logging"
	"github.com/AmirDezyani/xui-seller/internal/notify"
	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
	"github.com/AmirDezyani/xui-seller/internal/watcher"
	"github.com/AmirDezyani/xui-seller/internal/xui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "all", "subsystem to run: all | bot | api | watcher")
	flag.Parse()

	cfg, err := config.Load(config.Mode(*mode))
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if err := logging.Init(cfg.LogLevel, cfg.LogFormat); err != nil {
		return fmt.Errorf("init logging: %w", err)
	}
	slog.Info("starting", "mode", *mode, "driver", cfg.DatabaseDriver)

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

	// Shared per-mode dependencies.
	settingsStore := settings.New(database)
	orderRepo := orders.New(database)

	var wg sync.WaitGroup
	errCh := make(chan error, 4)

	m := config.Mode(*mode)
	switch m {
	case config.ModeBot, config.ModeAll, config.ModeWatcher:
		xuiClient, err := buildXUI(cfg)
		if err != nil {
			return fmt.Errorf("build xui client: %w", err)
		}

		// Notifier: bot's outgoing API in bot/all mode; Noop in
		// watcher-only mode (operator alerts go to logs).
		var notifier notify.Notifier = notify.Noop{}

		// Provisioner is shared by bot's notifier wiring and the
		// watcher's payment-match callback.
		prov := &orders.Provisioner{
			Repo:        orderRepo,
			DB:          database,
			XUI:         xuiClient,
			Settings:    settingsStore,
			DisplayName: "xui-seller",
		}

		// Build watcher supervisor early so the bot can reference its
		// Trigger func. Sup may end up running in this process or not,
		// depending on mode.
		sup := watcher.New(orderRepo, settingsStore, prov)
		sup.SweepInterval = time.Minute
		trigger := bot.TriggerFunc(sup.Trigger)

		if m == config.ModeBot || m == config.ModeAll {
			if err := xuiClient.Ping(ctx); err != nil {
				return fmt.Errorf("xui ping: %w (check XUI_BASE_URL / credentials)", err)
			}
			slog.Info("xui panel reachable", "base_url", cfg.XUIBaseURL)

			botSvc, err := bot.New(bot.Deps{
				DB:       database,
				XUI:      xuiClient,
				Settings: settingsStore,
				Orders:   orderRepo,
				Trigger:  trigger,
				Config: bot.Config{
					Token:            cfg.BotToken,
					Username:         cfg.BotUsername,
					Proxy:            cfg.TelegramProxy,
					InboundID:        cfg.XUIInboundID,
					DisplayName:      "xui-seller",
					TrialEnabled:     cfg.TrialEnabled,
					TrialDays:        cfg.TrialDays,
					TrialGB:          cfg.TrialGB,
					TrialOncePerUser: cfg.TrialOncePerUser,
					PaymentWindow:    30 * time.Minute,
				},
			})
			if err != nil {
				return fmt.Errorf("init bot: %w", err)
			}
			notifier = botSvc.AsNotifier()
			prov.Notifier = notifier

			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := botSvc.Run(ctx); err != nil {
					errCh <- fmt.Errorf("bot: %w", err)
				}
			}()
			slog.Info("ready", "subsystem", "bot")
		}

		// In bot-only mode, no watcher runs in this process; the bot's
		// trigger no-ops are fine (the recheck button just falls through
		// to "not yet" until the next external watcher tick lands).
		if m == config.ModeWatcher || m == config.ModeAll {
			// Watcher-only mode: still need notifier to be non-nil; Noop
			// is the assigned default.
			prov.Notifier = notifier

			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := sup.Run(ctx); err != nil {
					errCh <- fmt.Errorf("watcher: %w", err)
				}
			}()
			slog.Info("ready", "subsystem", "watcher")
		}

	case config.ModeAPI:
		slog.Info("ready", "mode", "api", "listen", cfg.ListenAddr, "note", "API handlers wired in Phase 3")

	default:
		return fmt.Errorf("unknown mode %q", *mode)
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

func buildXUI(cfg *config.Config) (*xui.Client, error) {
	return xui.New(xui.Config{
		BaseURL:  cfg.XUIBaseURL,
		SubURL:   cfg.XUISubURL,
		Username: cfg.XUIUsername,
		Password: cfg.XUIPassword,
	})
}
