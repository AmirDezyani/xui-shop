package tron

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AmirDezyani/xui-seller/internal/chains"
)

const (
	testWallet   = "TWalletXXXXXXXXXXXXXXXXXXXXXXXXXX"
	testContract = "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"
	testAPIKey   = "test-key"
)

// makeServer returns an httptest server that hands back the given body
// for any GET request, while asserting that the API key header is
// forwarded. Useful when the test only cares about a single response.
func makeServer(t *testing.T, body string, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("TRON-PRO-API-KEY"); got != testAPIKey {
			t.Errorf("api key header missing/wrong: %q", got)
		}
		if got := r.URL.Query().Get("only_confirmed"); got != "true" {
			t.Errorf("only_confirmed should be true, got %q", got)
		}
		if got := r.URL.Query().Get("contract_address"); got != testContract {
			t.Errorf("contract_address = %q", got)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func newTron(t *testing.T, rpcURL string) chains.ChainWatcher {
	t.Helper()
	w, err := New(chains.NetworkConfig{
		Code:            "TRC20",
		WalletAddress:   testWallet,
		ContractAddress: testContract,
		RPCURL:          rpcURL,
		APIKey:          testAPIKey,
		Decimals:        6,
		RequiredConfs:   19,
		PollSeconds:     20,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return w
}

func TestFetchIncoming_HappyPath(t *testing.T) {
	body := fmt.Sprintf(`{
		"data": [
			{
				"transaction_id": "tx-aaa",
				"block_timestamp": 1700000000000,
				"from": "TSenderA",
				"to": %q,
				"value": "2500000",
				"type": "Transfer",
				"token_info": {"symbol":"USDT","address":%q,"decimals":6,"name":"Tether USD"}
			},
			{
				"transaction_id": "tx-bbb",
				"block_timestamp": 1700000100000,
				"from": "TSenderB",
				"to": %q,
				"value": "1000001",
				"type": "Transfer",
				"token_info": {"symbol":"USDT","address":%q,"decimals":6,"name":"Tether USD"}
			}
		],
		"success": true,
		"meta": {"page_size": 2}
	}`, testWallet, testContract, testWallet, testContract)

	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	w := newTron(t, srv.URL)
	got, err := w.FetchIncoming(context.Background(), testWallet, 0)
	if err != nil {
		t.Fatalf("FetchIncoming: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d payments, want 2: %+v", len(got), got)
	}
	if got[0].TxHash != "tx-aaa" || got[0].AmountMicro != 2_500_000 {
		t.Errorf("payment[0] wrong: %+v", got[0])
	}
	if got[1].TxHash != "tx-bbb" || got[1].AmountMicro != 1_000_001 {
		t.Errorf("payment[1] wrong: %+v", got[1])
	}
	if got[0].BlockTime != 1_700_000_000 {
		t.Errorf("BlockTime not converted to seconds: %d", got[0].BlockTime)
	}
	// Regression: solidified txs must satisfy the network's RequiredConfs
	// (19 here, matching the seeded TRC20 row). Reporting fewer means the
	// supervisor skips every real payment forever.
	for i, p := range got {
		if p.Confirmations < 19 {
			t.Errorf("payment[%d].Confirmations = %d, want >= RequiredConfs (19)", i, p.Confirmations)
		}
	}
}

// Explicitly-unconfirmed txs (confirmed:false in the payload) must
// report 0 confirmations so the supervisor retries them next poll.
func TestFetchIncoming_UnconfirmedReportsZero(t *testing.T) {
	body := fmt.Sprintf(`{
		"data": [
			{
				"transaction_id": "tx-pending",
				"block_timestamp": 1700000000000,
				"to": %q,
				"value": "1000000",
				"confirmed": false,
				"token_info": {"address":%q,"decimals":6}
			}
		],
		"success": true
	}`, testWallet, testContract)

	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	w := newTron(t, srv.URL)
	got, err := w.FetchIncoming(context.Background(), testWallet, 0)
	if err != nil {
		t.Fatalf("FetchIncoming: %v", err)
	}
	if len(got) != 1 || got[0].Confirmations != 0 {
		t.Fatalf("unconfirmed tx should report 0 confs: %+v", got)
	}
}

// Defence-in-depth: the watcher must drop entries whose token_info or
// destination address don't match its configured contract / wallet,
// even if TronGrid (mis-)filters.
func TestFetchIncoming_FiltersForeignContractsAndWallets(t *testing.T) {
	body := fmt.Sprintf(`{
		"data": [
			{
				"transaction_id": "tx-wrong-contract",
				"block_timestamp": 1700000000000,
				"to": %q,
				"value": "1000000",
				"token_info": {"address":"TOtherContractXXXXXXXXXXXXXXXXXXXX","decimals":6}
			},
			{
				"transaction_id": "tx-wrong-wallet",
				"block_timestamp": 1700000000000,
				"to": "TSomeoneElseXXXXXXXXXXXXXXXXXXXXXX",
				"value": "1000000",
				"token_info": {"address":%q,"decimals":6}
			},
			{
				"transaction_id": "tx-good",
				"block_timestamp": 1700000000000,
				"to": %q,
				"value": "500000",
				"token_info": {"address":%q,"decimals":6}
			}
		],
		"success": true
	}`, testWallet, testContract, testWallet, testContract)

	srv := makeServer(t, body, http.StatusOK)
	defer srv.Close()

	w := newTron(t, srv.URL)
	got, _ := w.FetchIncoming(context.Background(), testWallet, 0)
	if len(got) != 1 || got[0].TxHash != "tx-good" {
		t.Fatalf("filter broken; got %+v", got)
	}
}

func TestFetchIncoming_RateLimit(t *testing.T) {
	srv := makeServer(t, ``, http.StatusTooManyRequests)
	defer srv.Close()

	w := newTron(t, srv.URL)
	_, err := w.FetchIncoming(context.Background(), testWallet, 0)
	if !IsRateLimited(err) {
		t.Errorf("want rate-limit sentinel, got %v", err)
	}
}

func TestFetchIncoming_HTTPError(t *testing.T) {
	srv := makeServer(t, `boom`, http.StatusBadGateway)
	defer srv.Close()

	w := newTron(t, srv.URL)
	_, err := w.FetchIncoming(context.Background(), testWallet, 0)
	if err == nil {
		t.Fatal("want error")
	}
	if IsRateLimited(err) {
		t.Errorf("must not be rate-limit sentinel: %v", err)
	}
}

func TestFetchIncoming_SinceTimestampInMillis(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("min_timestamp"); got != "1700000000000" {
			t.Errorf("min_timestamp = %q, want 1700000000000 (ms)", got)
		}
		w.Write([]byte(`{"data":[],"success":true}`))
	}))
	defer srv.Close()

	w := newTron(t, srv.URL)
	if _, err := w.FetchIncoming(context.Background(), testWallet, 1_700_000_000); err != nil {
		t.Fatalf("FetchIncoming: %v", err)
	}
}

func TestRegisteredViaInit(t *testing.T) {
	codes := chains.RegisteredCodes()
	found := false
	for _, c := range codes {
		if c == "TRC20" {
			found = true
		}
	}
	if !found {
		t.Errorf("TRC20 not registered: %v", codes)
	}
}

func TestNew_MissingFields(t *testing.T) {
	cases := []chains.NetworkConfig{
		{ContractAddress: testContract, Decimals: 6}, // no wallet
		{WalletAddress: testWallet, Decimals: 6},     // no contract
		{WalletAddress: testWallet, ContractAddress: testContract}, // no decimals
	}
	for i, c := range cases {
		if _, err := New(c); err == nil {
			t.Errorf("case %d: expected error, got nil (%+v)", i, c)
		}
	}
}

func TestValidateConfig_HitsRPC(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`{"data":[],"success":true}`))
	}))
	defer srv.Close()

	w := newTron(t, srv.URL)
	if err := w.ValidateConfig(context.Background(), chains.NetworkConfig{
		WalletAddress:   testWallet,
		ContractAddress: testContract,
		RPCURL:          srv.URL,
		APIKey:          testAPIKey,
		Decimals:        6,
	}); err != nil {
		t.Errorf("ValidateConfig: %v", err)
	}
	if calls != 1 {
		t.Errorf("ValidateConfig should hit RPC once, hit %d", calls)
	}
}

// Sanity: ErrUnknownCode wrapping should still be detectable by callers.
func TestErrUnknownCode_Wrapping(t *testing.T) {
	_, err := chains.New("BOGUS", chains.NetworkConfig{})
	if !errors.Is(err, chains.ErrUnknownCode) {
		t.Errorf("want ErrUnknownCode, got %v", err)
	}
}
