package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// EnsureOperator bootstraps the single operator account on first run:
// if the operator table is empty, hash the env-provided password and
// insert the row. Once a row exists the env credentials are ignored
// forever — password changes go through the dashboard. Returns an
// actionable error when there is no account AND no env to seed one
// (the dashboard would be a brick).
func EnsureOperator(ctx context.Context, db *sql.DB, username, password string) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM operator`).Scan(&n); err != nil {
		return fmt.Errorf("count operators: %w", err)
	}
	if n > 0 {
		return nil
	}
	if username == "" || password == "" {
		return errors.New("no operator account exists and OPERATOR_USERNAME/OPERATOR_PASSWORD are unset; set both in .env for the first boot")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash operator password: %w", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO operator (username, password_hash) VALUES (?, ?)`,
		username, string(hash)); err != nil {
		return fmt.Errorf("insert operator: %w", err)
	}
	return nil
}

type operatorRow struct {
	ID           int64
	Username     string
	PasswordHash string
}

// errOperatorNotFound distinguishes "unknown username" from DB errors.
// Login treats it identically to a bad password (no username oracle).
var errOperatorNotFound = errors.New("api: operator not found")

func getOperatorByUsername(ctx context.Context, db *sql.DB, username string) (*operatorRow, error) {
	var o operatorRow
	err := db.QueryRowContext(ctx,
		`SELECT id, username, password_hash FROM operator WHERE username = ?`,
		username,
	).Scan(&o.ID, &o.Username, &o.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errOperatorNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read operator: %w", err)
	}
	return &o, nil
}

func getOperatorByID(ctx context.Context, db *sql.DB, id int64) (*operatorRow, error) {
	var o operatorRow
	err := db.QueryRowContext(ctx,
		`SELECT id, username, password_hash FROM operator WHERE id = ?`,
		id,
	).Scan(&o.ID, &o.Username, &o.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errOperatorNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read operator: %w", err)
	}
	return &o, nil
}

func updateOperatorPassword(ctx context.Context, db *sql.DB, id int64, newHash string) error {
	if _, err := db.ExecContext(ctx,
		`UPDATE operator SET password_hash = ? WHERE id = ?`, newHash, id); err != nil {
		return fmt.Errorf("update operator password: %w", err)
	}
	return nil
}
