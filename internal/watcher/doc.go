// Package watcher supervises one ChainWatcher goroutine per enabled
// payment network, matches incoming payments to pending orders, and
// hands matched orders to the shared (chain-agnostic) provisioning
// routine. Implemented in Phase 2.
package watcher
