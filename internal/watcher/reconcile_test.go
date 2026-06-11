package watcher

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/chains"
	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
)

// reconChain instances record their construction wallet and count
// FetchIncoming calls so the test can observe start/stop/restart.
type reconChain struct {
	wallet string
	calls  atomic.Int64
}

func (c *reconChain) Code() string { return "RECONX" }
func (c *reconChain) FetchIncoming(context.Context, string, int64) ([]chains.Payment, error) {
	c.calls.Add(1)
	return nil, nil
}
func (c *reconChain) ValidateConfig(context.Context, chains.NetworkConfig) error { return nil }

var (
	reconOnce      sync.Once
	reconMu        sync.Mutex
	reconInstances []*reconChain
)

// registerReconChain registers the RECONX factory exactly once per
// test binary (the chains registry panics on duplicates).
func registerReconChain() {
	reconOnce.Do(func() {
		chains.Register("RECONX", func(cfg chains.NetworkConfig) (chains.ChainWatcher, error) {
			c := &reconChain{wallet: cfg.WalletAddress}
			reconMu.Lock()
			reconInstances = append(reconInstances, c)
			reconMu.Unlock()
			return c, nil
		})
	})
}

func reconCount() int {
	reconMu.Lock()
	defer reconMu.Unlock()
	return len(reconInstances)
}

func reconAt(i int) *reconChain {
	reconMu.Lock()
	defer reconMu.Unlock()
	return reconInstances[i]
}

// eventually polls cond until it holds or the deadline passes.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition never held: %s", what)
}

// TestRun_ReconcilesNetworkLifecycle drives the full enable → disable
// → re-enable-with-edit → live-edit cycle against a running supervisor
// and verifies goroutines start, stop, and restart with fresh config.
func TestRun_ReconcilesNetworkLifecycle(t *testing.T) {
	registerReconChain()
	startInstances := reconCount()

	conn := newTestDB(t)
	res, err := conn.Exec(`
		INSERT INTO payment_networks (code, display_name, asset, wallet_address, contract_address, decimals, required_confs, poll_seconds, enabled, sort_order)
		VALUES ('RECONX', 'Recon test', 'USDT', 'wallet-v1', 'contract', 6, 1, 60, 1, 0)`)
	if err != nil {
		t.Fatal(err)
	}
	netID, _ := res.LastInsertId()

	sup := New(orders.New(conn), settings.New(conn), &fakeProv{})
	sup.ReconcileInterval = 20 * time.Millisecond
	sup.SweepInterval = time.Hour

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = sup.Run(ctx)
	}()
	defer func() {
		cancel()
		select {
		case <-runDone:
		case <-time.After(3 * time.Second):
			t.Error("Run did not return after ctx cancel")
		}
	}()

	// Started: one instance, polled at least once, trigger registered.
	eventually(t, "network starts", func() bool {
		return reconCount() == startInstances+1 &&
			reconAt(startInstances).calls.Load() >= 1 &&
			sup.Trigger(netID)
	})

	// Disable → goroutine stops, trigger unregistered.
	if _, err := conn.Exec(`UPDATE payment_networks SET enabled = 0 WHERE id = ?`, netID); err != nil {
		t.Fatal(err)
	}
	sup.Reconcile()
	eventually(t, "network stops on disable", func() bool { return !sup.Trigger(netID) })

	// Re-enable with an edited wallet → a NEW watcher instance built
	// from the fresh row.
	if _, err := conn.Exec(`UPDATE payment_networks SET enabled = 1, wallet_address = 'wallet-v2' WHERE id = ?`, netID); err != nil {
		t.Fatal(err)
	}
	sup.Reconcile()
	eventually(t, "network restarts with new config", func() bool {
		return reconCount() == startInstances+2 &&
			reconAt(startInstances+1).wallet == "wallet-v2" &&
			sup.Trigger(netID)
	})

	// Edit while running (poll_seconds) → restart again.
	if _, err := conn.Exec(`UPDATE payment_networks SET poll_seconds = 45 WHERE id = ?`, netID); err != nil {
		t.Fatal(err)
	}
	sup.Reconcile()
	eventually(t, "live edit restarts the watcher", func() bool {
		return reconCount() == startInstances+3
	})
}
