// Package api hosts the operator dashboard: a cookie-authenticated
// REST API (stdlib ServeMux, Go 1.22 method+path patterns) plus the
// embedded React SPA. Single operator, session rows in the DB, bcrypt
// password hash, per-IP login rate limit. Secrets (bot token, 3x-ui
// password, network API keys) are write-only over the API — responses
// carry only *_set flags and last-4 hints.
package api
