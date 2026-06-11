// Package bsc implements the BEP-20 USDT ChainWatcher backed by the
// Etherscan V2 multichain API (chainid=56). Self-registered as "BEP20"
// via init().
//
// Endpoint:
//
//	GET {base}?chainid=56&module=account&action=tokentx
//	    &contractaddress={contract}&address={wallet}
//	    &page=1&offset=50&sort=desc&apikey={key}
//
// USDT BEP-20: contract 0x55d398326f99059fF775485246999027B3197955,
// 18 decimals — raw values overflow int64 above ~9.22 USDT, which is
// why normalization goes through chains.NormalizeToMicro (math/big).
// Unlike TronGrid, Etherscan returns a real numeric confirmations
// count per transfer, so the supervisor's RequiredConfs gate works
// numerically with no mapping tricks.
//
// Etherscan quirks handled here:
//   - status:"0" is overloaded: an empty inbox ("No transactions
//     found"), rate limiting, and real errors (bad API key) all use it
//     — triaged by message/result text.
//   - `result` is polymorphic: an array on success, a bare string on
//     errors. Decoded lazily via json.RawMessage.
//   - The API key rides the query string, so request URLs must never
//     appear in errors or logs.
//   - tokentx has no min-timestamp parameter; we fetch the newest 50
//     (sort=desc) and filter client-side. More than 50 transfers
//     between polls would drop the older ones — same exposure as
//     tron's limit=50, acceptable at single-operator volume.
package bsc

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
	chains.Register("BEP20", New)
}

const (
	// chainID pins the Etherscan V2 multichain API to BSC mainnet —
	// chain-specific knowledge stays inside this package.
	chainID     = "56"
	defaultBase = "https://api.etherscan.io/v2/api"
	pageSize    = "50"
)

// BSC is the BEP-20 ChainWatcher.
type BSC struct {
	cfg    chains.NetworkConfig
	base   string // Etherscan V2 endpoint, no trailing slash
	apiKey string
	http   *http.Client
}

// New constructs a BSC watcher from a NetworkConfig row. The API key
// is deliberately NOT required here: the supervisor builds watchers at
// reconcile time, and a keyless row must still construct and surface a
// clear per-poll error (Etherscan's NOTOK) instead of crash-looping
// construction. RPCURL defaults to the Etherscan V2 endpoint.
func New(cfg chains.NetworkConfig) (chains.ChainWatcher, error) {
	if cfg.WalletAddress == "" {
		return nil, errors.New("bsc: WalletAddress required")
	}
	if cfg.ContractAddress == "" {
		return nil, errors.New("bsc: ContractAddress required")
	}
	if cfg.Decimals <= 0 {
		return nil, errors.New("bsc: Decimals must be > 0")
	}
	base := strings.TrimRight(cfg.RPCURL, "/")
	if base == "" {
		base = defaultBase
	}
	return &BSC{
		cfg:    cfg,
		base:   base,
		apiKey: cfg.APIKey,
		http:   &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// Code returns the registered network identifier.
func (b *BSC) Code() string { return "BEP20" }

// etherscanResp is the V2 envelope. Result is decoded lazily because
// Etherscan returns an array on success but a bare string on errors.
type etherscanResp struct {
	Status  string          `json:"status"`  // "1" success; "0" empty/error/rate-limit
	Message string          `json:"message"` // "OK" | "No transactions found" | "NOTOK"
	Result  json.RawMessage `json:"result"`
}

// etherscanTx is the subset of a tokentx entry we need. Every numeric
// field arrives as a decimal string.
type etherscanTx struct {
	TimeStamp       string `json:"timeStamp"` // unix seconds
	Hash            string `json:"hash"`
	From            string `json:"from"`
	To              string `json:"to"`
	Value           string `json:"value"` // raw base units (18 decimals for USDT)
	ContractAddress string `json:"contractAddress"`
	Confirmations   string `json:"confirmations"`
}

// FetchIncoming queries Etherscan for the newest token transfers to
// `wallet`, filters to the configured contract and the since-timestamp
// (inclusive — a same-second sibling must not be dropped forever;
// seen_tx absorbs the boundary replay), and normalizes raw values to
// micro-USDT.
func (b *BSC) FetchIncoming(ctx context.Context, wallet string, sinceBlockTs int64) ([]chains.Payment, error) {
	q := url.Values{}
	q.Set("chainid", chainID)
	q.Set("module", "account")
	q.Set("action", "tokentx")
	q.Set("contractaddress", b.cfg.ContractAddress)
	q.Set("address", wallet)
	q.Set("page", "1")
	q.Set("offset", pageSize)
	q.Set("sort", "desc")
	if b.apiKey != "" {
		q.Set("apikey", b.apiKey)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base+"?"+q.Encode(), nil)
	if err != nil {
		// Sanitize: the URL embeds the API key.
		return nil, errors.New("bsc: build request failed")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := b.http.Do(req)
	if err != nil {
		// url.Error stringifies the full URL (with apikey) — keep only
		// the underlying cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, fmt.Errorf("bsc http: %w", ue.Err)
		}
		return nil, fmt.Errorf("bsc http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, errRateLimited
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("bsc http %d: %s", resp.StatusCode, string(body))
	}

	var parsed etherscanResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("bsc decode: %w", err)
	}

	if parsed.Status != "1" {
		// Errors carry result as a bare string; best-effort decode.
		var resStr string
		_ = json.Unmarshal(parsed.Result, &resStr)
		switch {
		case foldContains(parsed.Message, "no transactions found"):
			return nil, nil // empty inbox is not an error
		case foldContains(resStr, "rate limit") || foldContains(parsed.Message, "rate limit"):
			return nil, errRateLimited
		default:
			return nil, fmt.Errorf("bsc api: %s: %s", parsed.Message, resStr)
		}
	}

	var txs []etherscanTx
	if err := json.Unmarshal(parsed.Result, &txs); err != nil {
		return nil, fmt.Errorf("bsc decode result: %w", err)
	}

	out := make([]chains.Payment, 0, len(txs))
	for _, tx := range txs {
		// Defence in depth: re-filter to our contract & wallet. Etherscan
		// returns lowercase hex while operators paste EIP-55 checksummed
		// addresses — every comparison must be case-insensitive.
		if !strings.EqualFold(tx.ContractAddress, b.cfg.ContractAddress) {
			continue
		}
		if !strings.EqualFold(tx.To, wallet) {
			continue
		}
		ts, err := strconv.ParseInt(tx.TimeStamp, 10, 64)
		if err != nil {
			continue // malformed entry; skip, don't fail the batch
		}
		if sinceBlockTs > 0 && ts < sinceBlockTs {
			continue
		}
		amount, err := chains.NormalizeToMicro(tx.Value, b.cfg.Decimals)
		if err != nil {
			continue
		}
		confs, err := strconv.Atoi(tx.Confirmations)
		if err != nil {
			// Not recorded in seen_tx, so it is retried next poll.
			continue
		}
		out = append(out, chains.Payment{
			TxHash:        tx.Hash,
			ToAddress:     tx.To,
			AmountMicro:   amount,
			Confirmations: confs,
			BlockTime:     ts,
		})
	}
	return out, nil
}

// ValidateConfig backs the dashboard "Test" button. Etherscan V2
// effectively requires an API key, so an empty key fails fast with an
// actionable message instead of burning a network round-trip on a
// guaranteed NOTOK.
func (b *BSC) ValidateConfig(ctx context.Context, cfg chains.NetworkConfig) error {
	if cfg.WalletAddress == "" {
		return errors.New("bsc: WalletAddress empty")
	}
	if cfg.ContractAddress == "" {
		return errors.New("bsc: ContractAddress empty")
	}
	if cfg.APIKey == "" {
		return errors.New("bsc: APIKey empty — Etherscan V2 requires a free API key (etherscan.io/apis)")
	}
	probe, err := New(cfg)
	if err != nil {
		return err
	}
	_, err = probe.FetchIncoming(ctx, cfg.WalletAddress, 0)
	return err
}

// errRateLimited is returned on rate limiting (HTTP 429 or Etherscan's
// HTTP-200 NOTOK variant) so the supervisor can back off without
// aborting the watcher.
var errRateLimited = errors.New("bsc: rate limited")

// IsRateLimited reports whether err is the rate-limit sentinel.
func IsRateLimited(err error) bool { return errors.Is(err, errRateLimited) }

// foldContains is a case-insensitive substring check for Etherscan's
// loosely-specified error strings.
func foldContains(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), sub)
}
