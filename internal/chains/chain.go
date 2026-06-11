// Package chains defines the chain-agnostic boundary for incoming USDT
// payments. Sub-packages (tron, bsc, ...) each implement ChainWatcher
// for a single network; nothing outside this package and its
// sub-packages may know about chain-specific decimals, RPC quirks, or
// API keys.
//
// Hard rule: the bot, orders, and watcher supervisor deal exclusively
// in micro-USDT (1 USDT = 1_000_000). Each ChainWatcher normalises its
// raw chain values to micro-USDT before returning them.
//
// Adding a new network = create internal/chains/<name>/, implement
// ChainWatcher, and call Register("<CODE>", factory) in init(). NO
// other code changes.
package chains

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"
)

// Payment is a normalised, chain-agnostic incoming transfer. The
// AmountMicro field is ALREADY in micro-USDT — the watcher has done
// the decimal conversion (TRC-20: divide by 1, BEP-20: divide by 10^12).
type Payment struct {
	TxHash        string
	ToAddress     string
	AmountMicro   int64
	Confirmations int
	BlockTime     int64 // unix seconds
}

// NetworkConfig is the row from the payment_networks table reshaped
// for the watcher. Decimals is informational here — the watcher uses
// it internally for normalisation; orders never sees it.
type NetworkConfig struct {
	Code            string
	WalletAddress   string
	ContractAddress string
	RPCURL          string
	APIKey          string
	Decimals        int
	RequiredConfs   int
	PollSeconds     int
}

// ChainWatcher is implemented once per network. The supervisor calls
// FetchIncoming on a poll loop; the implementation handles its own
// pagination, rate limits, and decimal normalisation.
type ChainWatcher interface {
	// Code returns the stable machine key for this network ("TRC20",
	// "BEP20", ...). Must match the payment_networks.code column.
	Code() string

	// FetchIncoming returns transfers of this network's configured
	// token TO `wallet`, observed since `sinceBlockTs` (unix seconds).
	// Amounts are already normalised to micro-USDT. The implementation
	// MUST filter to confirmed transfers (or report Confirmations so the
	// supervisor can enforce RequiredConfs).
	FetchIncoming(ctx context.Context, wallet string, sinceBlockTs int64) ([]Payment, error)

	// ValidateConfig sanity-checks the wallet/contract/RPC/api-key so
	// the dashboard "Test" button can flag a misconfiguration before
	// the watcher starts polling.
	ValidateConfig(ctx context.Context, cfg NetworkConfig) error
}

// Factory builds a ChainWatcher from a NetworkConfig row. Sub-packages
// register one factory each in their init() function.
type Factory func(NetworkConfig) (ChainWatcher, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
)

// Register makes a network type available to New. Call once from each
// chain sub-package's init(). Re-registering the same code panics —
// duplicate registrations always indicate a build mistake.
func Register(code string, f Factory) {
	if code == "" {
		panic("chains.Register: empty code")
	}
	if f == nil {
		panic("chains.Register: nil factory for " + code)
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, dup := registry[code]; dup {
		panic("chains.Register: duplicate code " + code)
	}
	registry[code] = f
}

// New constructs a ChainWatcher for the given code, using the
// network's row config. Returns ErrUnknownCode if the network was
// never registered (e.g. operator enabled "BEP20" before the bsc
// package was built in).
func New(code string, cfg NetworkConfig) (ChainWatcher, error) {
	registryMu.RLock()
	f, ok := registry[code]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownCode, code)
	}
	return f(cfg)
}

// RegisteredCodes returns the sorted set of network codes the binary
// supports. Used by the dashboard "Add network" picker.
func RegisteredCodes() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]string, 0, len(registry))
	for code := range registry {
		out = append(out, code)
	}
	// Stable order helps tests; sort by string keeps output deterministic.
	sortStrings(out)
	return out
}

// sortStrings is a tiny inlined bubble sort to avoid pulling sort just
// for this helper. The set is at most a handful of items.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

// ErrUnknownCode is returned by New when a network code isn't registered.
// Wrapped with fmt.Errorf("%w: %q", ErrUnknownCode, code) at the call site.
var ErrUnknownCode = errors.New("unknown network code")

// NormalizeToMicro converts a raw integer base-unit value (a decimal
// string with `decimals` fractional digits) into micro-USDT (6
// fractional digits). This is the ONLY normalization path watchers may
// use: math/big is mandatory because 18-decimal chains overflow int64
// above ~9.22 tokens (1e19 > MaxInt64) — a strconv.ParseInt
// implementation would silently drop large payments as "malformed".
// Sub-micro precision truncates; results that don't fit int64 are
// rejected explicitly.
func NormalizeToMicro(raw string, decimals int) (int64, error) {
	if raw == "" {
		return 0, errors.New("empty value")
	}
	v, ok := new(big.Int).SetString(raw, 10)
	if !ok {
		return 0, fmt.Errorf("parse value %q", raw)
	}
	if v.Sign() < 0 {
		return 0, errors.New("negative value")
	}
	switch {
	case decimals > 6:
		v.Quo(v, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals-6)), nil))
	case decimals < 6:
		v.Mul(v, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(6-decimals)), nil))
	}
	if !v.IsInt64() {
		return 0, fmt.Errorf("amount %s micro-USDT overflows int64", v.String())
	}
	return v.Int64(), nil
}
