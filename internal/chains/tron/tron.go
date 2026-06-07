// Package tron implements the TRC-20 USDT ChainWatcher backed by the
// TronGrid HTTP API. Self-registered as "TRC20" via init().
//
// TronGrid endpoint:
//
//	GET https://api.trongrid.io/v1/accounts/{wallet}/transactions/trc20?only_confirmed=true&contract_address={contract}&limit=50
//	Header: TRON-PRO-API-KEY: <key>   (free key strongly recommended; unauthenticated calls are heavily rate-limited)
//
// USDT TRC-20: contract TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t, 6 decimals.
// Because micro-USDT is also 6 decimals, raw value == amount-micro. We
// still divide explicitly so any future asset on this chain with
// different decimals (or anyone copy-pasting this for another token)
// gets correct normalisation.
package tron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/chains"
)

func init() {
	chains.Register("TRC20", New)
}

// Tron is the TRC-20 ChainWatcher.
type Tron struct {
	cfg    chains.NetworkConfig
	base   string // TronGrid base URL, no trailing slash
	apiKey string
	http   *http.Client
}

// New constructs a Tron watcher from a NetworkConfig row. RPCURL
// defaults to TronGrid mainnet if blank — useful for fresh installs
// where the operator hasn't customised it.
func New(cfg chains.NetworkConfig) (chains.ChainWatcher, error) {
	if cfg.WalletAddress == "" {
		return nil, errors.New("tron: WalletAddress required")
	}
	if cfg.ContractAddress == "" {
		return nil, errors.New("tron: ContractAddress required")
	}
	if cfg.Decimals <= 0 {
		return nil, errors.New("tron: Decimals must be > 0")
	}
	base := strings.TrimRight(cfg.RPCURL, "/")
	if base == "" {
		base = "https://api.trongrid.io"
	}
	return &Tron{
		cfg:    cfg,
		base:   base,
		apiKey: cfg.APIKey,
		http:   &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// Code returns the registered network identifier.
func (t *Tron) Code() string { return "TRC20" }

// FetchIncoming queries TronGrid for confirmed TRC-20 transfers to
// `wallet`, filters to the configured contract, and normalises raw
// values to micro-USDT. Transfers older than sinceBlockTs (unix
// seconds; ms inside the request) are discarded.
//
// The supervisor handles per-tx idempotency and confirmation counts.
// TronGrid's only_confirmed=true already restricts to ~19 confirmations
// for most consumers, but RequiredConfs is honoured at the supervisor
// layer for chains where the API isn't this strict.
func (t *Tron) FetchIncoming(ctx context.Context, wallet string, sinceBlockTs int64) ([]chains.Payment, error) {
	q := url.Values{}
	q.Set("only_confirmed", "true")
	q.Set("limit", "50")
	q.Set("contract_address", t.cfg.ContractAddress)
	if sinceBlockTs > 0 {
		// TronGrid expects min_timestamp in MILLISECONDS.
		q.Set("min_timestamp", strconv.FormatInt(sinceBlockTs*1000, 10))
	}
	endpoint := fmt.Sprintf("%s/v1/accounts/%s/transactions/trc20?%s",
		t.base, url.PathEscape(wallet), q.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if t.apiKey != "" {
		req.Header.Set("TRON-PRO-API-KEY", t.apiKey)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := t.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tron http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, errRateLimited
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("tron http %d: %s", resp.StatusCode, string(body))
	}

	var parsed trongridResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("tron decode: %w", err)
	}
	if !parsed.Success && len(parsed.Data) == 0 && parsed.Error != "" {
		return nil, fmt.Errorf("tron api: %s", parsed.Error)
	}

	out := make([]chains.Payment, 0, len(parsed.Data))
	for _, tx := range parsed.Data {
		// Defence in depth: filter again to our contract & wallet, since
		// TronGrid's filtering has been observed returning extras during
		// reorgs / address-collision edge cases.
		if !strings.EqualFold(tx.TokenInfo.Address, t.cfg.ContractAddress) {
			continue
		}
		if !strings.EqualFold(tx.To, wallet) {
			continue
		}
		amount, err := normaliseToMicro(tx.Value, t.cfg.Decimals)
		if err != nil {
			// Skip malformed entries rather than failing the whole batch.
			continue
		}
		out = append(out, chains.Payment{
			TxHash:        tx.TransactionID,
			ToAddress:     tx.To,
			AmountMicro:   amount,
			Confirmations: confsFromConfirmed(tx),
			BlockTime:     tx.BlockTimestamp / 1000,
		})
	}
	return out, nil
}

// ValidateConfig performs the dashboard "Test" check: hits the listed
// wallet's recent-transfers endpoint with the configured contract and
// api-key. A 200 means we can reach TronGrid and parse a response; the
// wallet/contract pair is real (even with zero transfers).
func (t *Tron) ValidateConfig(ctx context.Context, cfg chains.NetworkConfig) error {
	if cfg.WalletAddress == "" {
		return errors.New("tron: WalletAddress empty")
	}
	if cfg.ContractAddress == "" {
		return errors.New("tron: ContractAddress empty")
	}
	// Use a temporary client with the to-be-tested config so we don't
	// mutate the running one.
	probe, err := New(cfg)
	if err != nil {
		return err
	}
	_, err = probe.FetchIncoming(ctx, cfg.WalletAddress, 0)
	return err
}

// errRateLimited is returned on HTTP 429 so the supervisor can back off
// without aborting the whole watcher.
var errRateLimited = errors.New("tron: rate limited (HTTP 429)")

// IsRateLimited reports whether err is the rate-limit sentinel. Used by
// tests and (eventually) the supervisor's backoff logic.
func IsRateLimited(err error) bool { return errors.Is(err, errRateLimited) }

// normaliseToMicro converts a TronGrid raw `value` string to micro-USDT.
// USDT TRC-20 is 6 decimals, micro-USDT is also 6 decimals → identity.
// We still divide by 10^(decimals-6) so the function is correct for
// tokens with other decimal counts in case the operator points it at
// something else.
func normaliseToMicro(raw string, decimals int) (int64, error) {
	if raw == "" {
		return 0, errors.New("empty value")
	}
	// `raw` is the integer base-unit value as a decimal string.
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse value: %w", err)
	}
	if v < 0 {
		return 0, errors.New("negative value")
	}
	switch {
	case decimals == 6:
		return v, nil
	case decimals > 6:
		div := int64(1)
		for i := 0; i < decimals-6; i++ {
			div *= 10
		}
		return v / div, nil // truncation OK; sub-micro precision is meaningless
	default: // decimals < 6
		mul := int64(1)
		for i := 0; i < 6-decimals; i++ {
			mul *= 10
		}
		return v * mul, nil
	}
}

// confsFromConfirmed returns a coarse confirmation count for the
// supervisor's RequiredConfs check. TronGrid's only_confirmed=true
// param already gates on ~19 confs, but the field isn't returned
// per-tx, so we report 0 for unconfirmed and a placeholder for
// confirmed. The supervisor's RequiredConfs is the real gate.
func confsFromConfirmed(tx trongridTx) int {
	// TronGrid v1 transactions/trc20 endpoint with only_confirmed=true
	// implies the network's "confirmed" definition. Treat as 1 conf for
	// the framework's per-tx counter.
	if tx.Confirmed != nil && !*tx.Confirmed {
		return 0
	}
	return 1
}

// trongridResp is the subset of the TronGrid JSON we need. Unused
// fields stay untyped to keep the surface small.
type trongridResp struct {
	Data    []trongridTx `json:"data"`
	Success bool         `json:"success"`
	Error   string       `json:"error,omitempty"`
	Meta    struct {
		At       int64 `json:"at"`
		PageSize int   `json:"page_size"`
	} `json:"meta"`
}

type trongridTx struct {
	TransactionID  string    `json:"transaction_id"`
	BlockTimestamp int64     `json:"block_timestamp"` // milliseconds
	From           string    `json:"from"`
	To             string    `json:"to"`
	Value          string    `json:"value"` // raw base units as a decimal string
	Type           string    `json:"type"`
	TokenInfo      tokenInfo `json:"token_info"`
	Confirmed      *bool     `json:"confirmed,omitempty"`
}

type tokenInfo struct {
	Symbol   string `json:"symbol"`
	Address  string `json:"address"` // the token contract
	Decimals int    `json:"decimals"`
	Name     string `json:"name"`
}
