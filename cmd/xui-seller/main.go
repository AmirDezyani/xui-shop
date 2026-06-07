// xui-seller is the single binary that runs the bot, API, and watcher.
//
// Phase 0 wires only: config load → logging → DB open → migrations →
// wait for signal → shutdown. Subsystem startup is stubbed and will be
// filled in Phases 1–3.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AmirDezyani/xui-seller/internal/config"
	"github.com/AmirDezyani/xui-seller/internal/db"
	"github.com/AmirDezyani/xui-seller/internal/logging"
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

	// Phase 0: subsystems are stubs. Each phase fills its slot.
	switch config.Mode(*mode) {
	case config.ModeAll:
		slog.Info("ready", "mode", "all", "note", "bot/api/watcher stubs — fill in Phases 1–3")
	case config.ModeBot:
		slog.Info("ready", "mode", "bot", "note", "Telegram handlers wired in Phase 1")
	case config.ModeAPI:
		slog.Info("ready", "mode", "api", "listen", cfg.ListenAddr, "note", "API handlers wired in Phase 3")
	case config.ModeWatcher:
		slog.Info("ready", "mode", "watcher", "note", "ChainWatcher supervisor wired in Phase 2")
	}

	<-ctx.Done()
	slog.Info("shutting down")
	return nil
}
