package bsc

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AmirDezyani/xui-seller/internal/chains"
)

const (
	// Mixed-case (EIP-55 checksummed) config values; canned payloads use
	// lowercase like the real API, so EqualFold is exercised on every
	// happy path, not just in a dedicated test.
	testContract = "0x55d398326f99059fF775485246999027B3197955"
	testWallet   = "0xAb5801a7D398351b8bE11C439e05C5B3259aeC9B"
	testAPIKey   = "test-key"
)

func lower(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c >= 'A' && c <= 'Z' {
			out[i] = c + 32
		}
	}
	return string(out)
}

// makeServer returns an httptest server that asserts the fixed query
// contract and replies with the given body/status.
func makeServer(t *testing.T, body string, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if got := q.Get("chainid"); got != "56" {
			t.Errorf("chainid = %q, want 56", got)
		}
		if q.Get("module") != "account" || q.Get("action") != "tokentx" {
			t.Errorf("module/action = %q/%q", q.Get("module"), q.Get("action"))
		}
		if got := q.Get("contractaddress"); got != testContract {
			t.Errorf("contractaddress = %q", got)
		}
		if got := q.Get("address"); got != testWallet {
			t.Errorf("address = %q", got)
		}
		if got := q.Get("sort"); got != "desc" {
			t.Errorf("sort = %q, want desc", got)
		}
		if got := q.Get("apikey"); got != testAPIKey {
			t.Errorf("apikey = %q", got)
		}
		// tokentx has no since/min-timestamp parameter — assert we never
		// invent one.
		for _, bogus := range []string{"starttimestamp", "min_timestamp", "since"} {
			if q.Has(bogus) {
				t.Errorf("unexpected query param %q", bogus)
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func newBSC(t *testing.T, rpcURL string) chains.ChainWatcher {
	t.Helper()
	w, err := New(chains.NetworkConfig{
		Code:            "BEP20",
		WalletAddress:   testWallet,
		ContractAddress: testContract,
		RPCURL:          rpcURL,
		APIKey:          testAPIKey,
		Decimals:        18,
		RequiredConfs:   15,
		PollSeconds:     20,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return w
}

func txJSON(hash, to, value, ts, confs string) string {
	return fmt.Sprintf(`{
		"timeStamp": %q, "hash": %q, "from": "0xsender",
		"to": %q, "value": %q, "contractAddress": %q, "confirmations": %q
	}`, ts, hash, to, value, lower(testContract), confs)
}

func TestFetchIncoming_HappyPath(t *testing.T) {
	// Second transfer is 1e20 raw (100 USDT) — ABOVE MaxInt64, the case
	// a strconv-based normalization silently drops.
	body := fmt.Sprintf(`{"status":"1","message":"OK","result":[%s,%s]}`,
		txJSON("0xaaa", lower(testWallet), "2500000000000000000", "1700000100", "120"),
		txJSON("0xbbb", lower(testWallet), "100000000000000000000", "1700000000", "999"),
	)
	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	got, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	if err != nil {
		t.Fatalf("FetchIncoming: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d payments, want 2: %+v", len(got), got)
	}
	if got[0].TxHash != "0xaaa" || got[0].AmountMicro != 2_500_000 {
		t.Errorf("payment[0] wrong: %+v", got[0])
	}
	if got[1].TxHash != "0xbbb" || got[1].AmountMicro != 100_000_000 {
		t.Errorf("payment[1] (>MaxInt64 raw) wrong: %+v", got[1])
	}
	// Confirmations are REAL numeric counts passed through verbatim,
	// and timeStamp is already seconds (no /1000).
	if got[0].Confirmations != 120 || got[1].Confirmations != 999 {
		t.Errorf("confirmations passthrough wrong: %+v", got)
	}
	if got[0].BlockTime != 1_700_000_100 {
		t.Errorf("BlockTime = %d, want 1700000100", got[0].BlockTime)
	}
}

func TestFetchIncoming_FiltersForeignContractsAndWallets(t *testing.T) {
	wrongContract := `{"timeStamp":"1700000000","hash":"0xwrongc","from":"x","to":"` + lower(testWallet) + `","value":"1000000000000000000","contractAddress":"0x000000000000000000000000000000000000dead","confirmations":"50"}`
	wrongWallet := txJSON("0xwrongw", "0x000000000000000000000000000000000000beef", "1000000000000000000", "1700000000", "50")
	good := txJSON("0xgood", lower(testWallet), "1000000000000000000", "1700000000", "50")
	body := fmt.Sprintf(`{"status":"1","message":"OK","result":[%s,%s,%s]}`, wrongContract, wrongWallet, good)

	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	got, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TxHash != "0xgood" {
		t.Fatalf("filter broken; got %+v", got)
	}
}

// Operator pastes checksummed mixed case, Etherscan replies lowercase —
// and the inverse must also match.
func TestFetchIncoming_CaseInsensitiveAddresses(t *testing.T) {
	// Payload uses UPPERCASED versions; config keeps the checksummed mix.
	upper := func(s string) string {
		out := []byte(s)
		for i, c := range out {
			if c >= 'a' && c <= 'z' {
				out[i] = c - 32
			}
		}
		return string(out[:2]) + string(out[2:]) // keep 0x prefix shape
	}
	body := fmt.Sprintf(`{"status":"1","message":"OK","result":[{
		"timeStamp":"1700000000","hash":"0xcase","from":"x",
		"to":%q,"value":"1000000000000000000",
		"contractAddress":%q,"confirmations":"20"
	}]}`, upper(lower(testWallet)), upper(lower(testContract)))

	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	got, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("case-insensitive match failed: %v %+v", err, got)
	}
}

func TestFetchIncoming_NoTransactionsFound(t *testing.T) {
	for _, body := range []string{
		`{"status":"0","message":"No transactions found","result":[]}`,
		`{"status":"0","message":"No transactions found","result":""}`,
	} {
		srv := makeServer(t, body, http.StatusOK)
		got, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
		srv.Close()
		if err != nil {
			t.Errorf("empty inbox must not error (body %s): %v", body, err)
		}
		if len(got) != 0 {
			t.Errorf("want empty, got %+v", got)
		}
	}
}

func TestFetchIncoming_RateLimit(t *testing.T) {
	// Etherscan's usual form: HTTP 200 + NOTOK + string result.
	srv := makeServer(t, `{"status":"0","message":"NOTOK","result":"Max rate limit reached"}`, http.StatusOK)
	_, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	srv.Close()
	if !IsRateLimited(err) {
		t.Errorf("HTTP-200 NOTOK rate limit: want sentinel, got %v", err)
	}

	// Plain HTTP 429 too.
	srv = makeServer(t, ``, http.StatusTooManyRequests)
	_, err = newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	srv.Close()
	if !IsRateLimited(err) {
		t.Errorf("HTTP 429: want sentinel, got %v", err)
	}
}

func TestFetchIncoming_MissingAPIKeyError(t *testing.T) {
	srv := makeServer(t, `{"status":"0","message":"NOTOK","result":"Missing/Invalid API Key"}`, http.StatusOK)
	defer srv.Close()

	_, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	if err == nil || IsRateLimited(err) {
		t.Fatalf("want a descriptive non-rate-limit error, got %v", err)
	}
	if got := err.Error(); !containsFold(got, "missing/invalid api key") {
		t.Errorf("error should carry Etherscan's message, got %q", got)
	}
}

func containsFold(s, sub string) bool { return foldContains(s, sub) }

// status "0" with a string result must decode defensively, never panic.
func TestFetchIncoming_ResultIsStringNotArray(t *testing.T) {
	srv := makeServer(t, `{"status":"0","message":"NOTOK","result":"Error! Something else"}`, http.StatusOK)
	defer srv.Close()

	_, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	if err == nil {
		t.Fatal("want error for NOTOK")
	}
}

// The since filter is client-side (tokentx has no parameter for it) and
// INCLUSIVE: a same-second sibling tx must not be dropped forever —
// seen_tx absorbs the boundary replay.
func TestFetchIncoming_SinceFilterInclusive(t *testing.T) {
	body := fmt.Sprintf(`{"status":"1","message":"OK","result":[%s,%s,%s]}`,
		txJSON("0xt3000", lower(testWallet), "1000000000000000000", "3000", "50"),
		txJSON("0xt2000", lower(testWallet), "1000000000000000000", "2000", "50"),
		txJSON("0xt1000", lower(testWallet), "1000000000000000000", "1000", "50"),
	)
	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	got, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].TxHash != "0xt3000" || got[1].TxHash != "0xt2000" {
		t.Fatalf("inclusive since filter wrong: %+v", got)
	}
}

func TestFetchIncoming_SkipsMalformedEntries(t *testing.T) {
	body := fmt.Sprintf(`{"status":"1","message":"OK","result":[%s,%s,%s,%s]}`,
		txJSON("0xbadvalue", lower(testWallet), "abc", "1700000000", "50"),
		txJSON("0xbadconfs", lower(testWallet), "1000000000000000000", "1700000000", "soon"),
		txJSON("0xbadts", lower(testWallet), "1000000000000000000", "not-a-ts", "50"),
		txJSON("0xgood", lower(testWallet), "1000000000000000000", "1700000000", "50"),
	)
	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	got, err := newBSC(t, srv.URL).FetchIncoming(context.Background(), testWallet, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TxHash != "0xgood" {
		t.Fatalf("malformed entries must be skipped, not fatal: %+v", got)
	}
}

func TestRegisteredViaInit(t *testing.T) {
	found := false
	for _, c := range chains.RegisteredCodes() {
		if c == "BEP20" {
			found = true
		}
	}
	if !found {
		t.Errorf("BEP20 not registered: %v", chains.RegisteredCodes())
	}
}

func TestNew_Validation(t *testing.T) {
	bad := []chains.NetworkConfig{
		{ContractAddress: testContract, Decimals: 18},                 // no wallet
		{WalletAddress: testWallet, Decimals: 18},                     // no contract
		{WalletAddress: testWallet, ContractAddress: testContract},    // no decimals
	}
	for i, c := range bad {
		if _, err := New(c); err == nil {
			t.Errorf("case %d: expected error (%+v)", i, c)
		}
	}
	// Keyless construction must succeed — reconcile-built watchers
	// surface the key problem per-poll, not as a crash loop.
	if _, err := New(chains.NetworkConfig{
		WalletAddress: testWallet, ContractAddress: testContract, Decimals: 18,
	}); err != nil {
		t.Errorf("keyless New must succeed: %v", err)
	}
}

func TestValidateConfig_RequiresAPIKey(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"status":"1","message":"OK","result":[]}`))
	}))
	defer srv.Close()

	w := newBSC(t, srv.URL)
	err := w.ValidateConfig(context.Background(), chains.NetworkConfig{
		WalletAddress: testWallet, ContractAddress: testContract,
		RPCURL: srv.URL, Decimals: 18,
	})
	if err == nil || !containsFold(err.Error(), "api key") {
		t.Errorf("empty key: want actionable api-key error, got %v", err)
	}
	if calls != 0 {
		t.Errorf("empty key must not hit the network, got %d calls", calls)
	}
}

func TestValidateConfig_ProbesOnceWithKey(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"status":"1","message":"OK","result":[]}`))
	}))
	defer srv.Close()

	w := newBSC(t, srv.URL)
	if err := w.ValidateConfig(context.Background(), chains.NetworkConfig{
		WalletAddress: testWallet, ContractAddress: testContract,
		RPCURL: srv.URL, APIKey: testAPIKey, Decimals: 18,
	}); err != nil {
		t.Errorf("ValidateConfig: %v", err)
	}
	if calls != 1 {
		t.Errorf("ValidateConfig should probe exactly once, got %d", calls)
	}
}
