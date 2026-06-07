// Package watcher supervises the per-network polling goroutines that
// turn confirmed on-chain transfers into provisioned configs.
//
// One goroutine per enabled payment network polls its ChainWatcher,
// matches incoming Payments against pending orders, marks them paid,
// and hands them to the Provisioner. A separate sweeper goroutine
// expires pending orders past their payment window.
//
// The supervisor is chain-agnostic — only chains/<network> packages
// know how to talk to a specific blockchain.
package watcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/chains"
	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
)

// Provisioner is the subset of orders.Provisioner the watcher needs.
// Defined as an interface here so tests can drop in a fake.
type Provisioner interface {
	Provision(ctx context.Context, orderID int64) error
}

// Supervisor owns the watcher goroutines.
type Supervisor struct {
	Orders      *orders.Repo
	Settings    *settings.Store
	Provisioner Provisioner

	// SweepInterval controls how often we expire pending orders.
	// Defaults to 1 minute if zero.
	SweepInterval time.Duration

	// NowFunc lets tests inject a clock. Defaults to time.Now.
	NowFunc func() time.Time

	// TriggerCh, when non-nil, is signalled by the bot's "I've paid"
	// button to nudge a specific network's polling goroutine into an
	// immediate fetch. Capacity-1 channels so excess nudges drop.
	triggers map[int64]chan struct{}
	tmu      sync.RWMutex
}

// New constructs a Supervisor. Required fields must be non-nil.
func New(orderRepo *orders.Repo, settingsStore *settings.Store, prov Provisioner) *Supervisor {
	return &Supervisor{
		Orders:      orderRepo,
		Settings:    settingsStore,
		Provisioner: prov,
		triggers:    map[int64]chan struct{}{},
	}
}

// Run starts one polling goroutine per enabled network plus the
// expiry sweeper, and blocks until ctx is cancelled. Returns nil on
// clean shutdown, or an error if the enabled-network list could not
// be loaded.
func (s *Supervisor) Run(ctx context.Context) error {
	if s.SweepInterval <= 0 {
		s.SweepInterval = time.Minute
	}
	if s.NowFunc == nil {
		s.NowFunc = time.Now
	}

	nets, err := s.Settings.ListEnabledNetworks(ctx)
	if err != nil {
		return fmt.Errorf("list enabled networks: %w", err)
	}
	if len(nets) == 0 {
		slog.Warn("no enabled payment networks; watcher idle except for sweeper")
	}

	var wg sync.WaitGroup
	for _, n := range nets {
		w, err := buildWatcher(n)
		if err != nil {
			// Don't block startup on one bad network; the others may be fine.
			slog.Error("build chain watcher failed", "code", n.Code, "err", err)
			continue
		}
		trig := make(chan struct{}, 1)
		s.tmu.Lock()
		s.triggers[n.ID] = trig
		s.tmu.Unlock()
		wg.Add(1)
		go func(net settings.PaymentNetwork, cw chains.ChainWatcher, trig chan struct{}) {
			defer wg.Done()
			s.pollLoop(ctx, net, cw, trig)
		}(n, w, trig)
		slog.Info("chain watcher started", "code", n.Code, "wallet", n.WalletAddress, "interval_s", n.PollSeconds)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		s.sweepLoop(ctx)
	}()

	<-ctx.Done()
	wg.Wait()
	return nil
}

// Trigger nudges the network's polling goroutine to run immediately.
// Safe to call from any goroutine; drops if the channel is already
// signalled. Returns false when the network has no running watcher
// (e.g. operator hadn't configured it before boot).
func (s *Supervisor) Trigger(networkID int64) bool {
	s.tmu.RLock()
	ch, ok := s.triggers[networkID]
	s.tmu.RUnlock()
	if !ok {
		return false
	}
	select {
	case ch <- struct{}{}:
	default:
		// already pending — that's fine
	}
	return true
}

// pollLoop is one network's polling goroutine. It alternates between a
// timer tick (every n.PollSeconds) and a trigger nudge, calling
// fetchAndMatch each time.
func (s *Supervisor) pollLoop(ctx context.Context, n settings.PaymentNetwork, cw chains.ChainWatcher, trig <-chan struct{}) {
	interval := time.Duration(n.PollSeconds) * time.Second
	if interval <= 0 {
		interval = 20 * time.Second
	}
	// Initial fetch on startup so we catch up immediately rather than
	// waiting one interval.
	s.fetchAndMatch(ctx, n, cw)

	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-trig:
		}
		s.fetchAndMatch(ctx, n, cw)
	}
}

// fetchAndMatch runs one poll cycle: fetch incoming transfers since
// the last seen block, match each to a pending order (if any), record
// in seen_tx, and hand matches to the Provisioner.
func (s *Supervisor) fetchAndMatch(ctx context.Context, n settings.PaymentNetwork, cw chains.ChainWatcher) {
	since, err := s.Orders.LatestSeenBlockTs(ctx, n.ID)
	if err != nil {
		slog.Error("read latest seen ts", "code", n.Code, "err", err)
		return
	}
	payments, err := cw.FetchIncoming(ctx, n.WalletAddress, since)
	if err != nil {
		slog.Error("fetch incoming", "code", n.Code, "err", err)
		return
	}
	if len(payments) == 0 {
		return
	}

	for _, p := range payments {
		if p.Confirmations < n.RequiredConfs {
			// Not confirmed enough yet — try again next poll.
			continue
		}
		s.handlePayment(ctx, n, p)
	}
}

// handlePayment matches a single confirmed payment to a pending order
// (or records the unmatched tx) and triggers provisioning.
func (s *Supervisor) handlePayment(ctx context.Context, n settings.PaymentNetwork, p chains.Payment) {
	order, err := s.Orders.FindPendingByAmount(ctx, n.ID, p.AmountMicro)
	switch {
	case err == nil:
		// match
	case errors.Is(err, orders.ErrNoMatch):
		// Record the tx so the next poll doesn't waste effort, but
		// don't link it to an order.
		if err := s.Orders.MarkPaidWithSeenTx(ctx, n.ID, p.TxHash, p.ToAddress, p.AmountMicro, p.BlockTime, 0); err != nil && !errors.Is(err, orders.ErrAlreadySeen) {
			slog.Error("record unmatched tx", "code", n.Code, "tx", p.TxHash, "err", err)
		}
		return
	default:
		slog.Error("find pending by amount", "code", n.Code, "amount_micro", p.AmountMicro, "err", err)
		return
	}

	switch err := s.Orders.MarkPaidWithSeenTx(ctx, n.ID, p.TxHash, p.ToAddress, p.AmountMicro, p.BlockTime, order.ID); {
	case err == nil:
		// continue to provision
	case errors.Is(err, orders.ErrAlreadySeen):
		// We've processed this tx before; another goroutine or restart.
		// If the order is still 'paid' (not yet provisioned), continue
		// to retry provisioning. Otherwise return.
		fresh, gerr := s.Orders.Get(ctx, order.ID)
		if gerr != nil || fresh.Status != "paid" {
			return
		}
	case errors.Is(err, orders.ErrOrderNotPending):
		// Lost the race (expired or already paid by another path).
		slog.Warn("payment for non-pending order", "order_id", order.ID, "tx", p.TxHash)
		return
	default:
		slog.Error("mark paid", "order_id", order.ID, "tx", p.TxHash, "err", err)
		return
	}

	slog.Info("payment confirmed",
		"order_id", order.ID, "code", n.Code, "amount_micro", p.AmountMicro, "tx", p.TxHash)
	if err := s.Provisioner.Provision(ctx, order.ID); err != nil {
		slog.Error("provision after payment", "order_id", order.ID, "err", err)
		// Order stays in 'paid' state; a future operator-driven retry
		// (Phase 5 sweeper) will pick it up.
	}
}

// sweepLoop runs the expiry sweeper.
func (s *Supervisor) sweepLoop(ctx context.Context) {
	t := time.NewTicker(s.SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		n, err := s.Orders.ExpirePending(ctx)
		if err != nil {
			slog.Error("expire pending sweep", "err", err)
			continue
		}
		if n > 0 {
			slog.Info("expired pending orders", "count", n)
		}
	}
}

// buildWatcher constructs the per-network ChainWatcher from a row.
func buildWatcher(n settings.PaymentNetwork) (chains.ChainWatcher, error) {
	return chains.New(n.Code, chains.NetworkConfig{
		Code:            n.Code,
		WalletAddress:   n.WalletAddress,
		ContractAddress: n.ContractAddress,
		RPCURL:          n.RPCURL,
		APIKey:          n.APIKey,
		Decimals:        n.Decimals,
		RequiredConfs:   n.RequiredConfs,
		PollSeconds:     n.PollSeconds,
	})
}
