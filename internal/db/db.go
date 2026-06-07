// Package db opens the operator's database and exposes a *sql.DB. SQLite
// is the default driver (pure-Go modernc.org/sqlite, no CGO); Postgres
// becomes a single-line swap once we add pgx and a parallel migration
// file.
package db

import (
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

// Open opens the database identified by driver + dsn. For SQLite we
// also apply session-level pragmas that are required for safe
// concurrent access from the bot, watcher, and API.
func Open(driver, dsn string) (*sql.DB, error) {
	switch driver {
	case "sqlite":
		return openSQLite(dsn)
	case "postgres":
		return nil, errors.New("postgres driver not wired in Phase 0; use sqlite")
	default:
		return nil, fmt.Errorf("unknown DATABASE_DRIVER %q", driver)
	}
}

func openSQLite(dsn string) (*sql.DB, error) {
	// modernc.org/sqlite registers itself as "sqlite".
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sql.Open sqlite: %w", err)
	}
	// SQLite is single-writer. Letting database/sql open many connections
	// causes "database is locked" under concurrent writes from the bot,
	// watcher, and API. Cap it; raise readers later if a real bottleneck
	// shows up.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err := db.Exec(`
		PRAGMA journal_mode = WAL;
		PRAGMA synchronous = NORMAL;
		PRAGMA foreign_keys = ON;
		PRAGMA busy_timeout = 5000;
	`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite pragmas: %w", err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite ping: %w", err)
	}
	return db, nil
}
