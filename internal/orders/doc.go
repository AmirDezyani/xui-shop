// Package orders owns the order lifecycle: create (with unique
// expected_micro_usdt), expire, mark paid, provision (idempotent),
// notify. Chain-agnostic — operates only on micro-USDT + network_id.
// Implemented in Phase 2.
package orders
