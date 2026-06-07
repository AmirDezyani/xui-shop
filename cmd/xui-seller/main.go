// xui-seller is the single binary that runs the bot, API, and watcher.
//
// Phase 1 wires the bot subsystem; the API and watcher are still stubs
// (Phases 2–3). Mode flag selects which subsystems run.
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

	"github.com/AmirDezyani/xui-seller/internal/bot"
	"github.com/AmirDezyani/xui-seller/internal/config"
	"github.com/AmirDezyani/xui-seller/internal/db"
	"github.com/AmirDezyani/xui-seller/internal/logging"
	"github.com/AmirDezyani/xui-seller/internal/xui"
)

func main() {
	if err := run(); err != nil {
		// logging may not be initialised yet; write plainly to stderr.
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

	var wg sync.WaitGroup
	errCh := make(chan error, 4)

	switch config.Mode(*mode) {
	case config.ModeBot, config.ModeAll:
		xuiClient, err := buildXUI(cfg)
		if err != nil {
			return fmt.Errorf("build xui client: %w", err)
		}
		if err := xuiClient.Ping(ctx); err != nil {
			return fmt.Errorf("xui ping: %w (check XUI_BASE_URL / credentials)", err)
		}
		slog.Info("xui panel reachable", "base_url", cfg.XUIBaseURL)

		botSvc, err := bot.New(bot.Deps{
			DB:  database,
			XUI: xuiClient,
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
			},
		})
		if err != nil {
			return fmt.Errorf("init bot: %w", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := botSvc.Run(ctx); err != nil {
				errCh <- fmt.Errorf("bot: %w", err)
			}
		}()
		slog.Info("ready", "mode", "bot")

	case config.ModeAPI:
		slog.Info("ready", "mode", "api", "listen", cfg.ListenAddr, "note", "API handlers wired in Phase 3")
	case config.ModeWatcher:
		slog.Info("ready", "mode", "watcher", "note", "ChainWatcher supervisor wired in Phase 2")
	}

	// Wait for either ctx cancellation (signal) or a subsystem error.
	select {
	case <-ctx.Done():
	case err := <-errCh:
		slog.Error("subsystem failed", "err", err)
		stop() // cascade shutdown to others
	}
	slog.Info("shutting down")
	wg.Wait()

	// Drain any remaining errors so they get logged before exit.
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
