// Package chains defines the chain-agnostic ChainWatcher interface and
// registry that the watcher supervisor uses to poll each enabled network.
// Sub-packages implement a single network each (tron, bsc, ...).
//
// Hard rule: bot/orders/provisioning code is chain-agnostic and deals
// only in micro-USDT. All chain-specific logic — decimals, RPC quirks,
// API keys — stays behind ChainWatcher.
//
// Phase 2: ChainWatcher interface + registry + Tron impl.
// Phase 5: BSC impl.
package chains
