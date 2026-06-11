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
	"github.com/AmirDezyani/xui-seller/internal/notify"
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

	// Notifier receives operator alerts for confirmed payments that
	// match no pending order (under/overpayment, stray transfer, or a
	// late payment for an expired order). Defaults to notify.Noop;
	// main.go swaps in the bot-backed notifier when one exists. Alerts
	// fire only on a tx's FIRST sighting — seen_tx dedupes replays.
	Notifier notify.Notifier

	// SweepInterval controls how often we expire pending orders.
	// Defaults to 1 minute if zero.
	SweepInterval time.Duration

	// Retry knobs for orders stuck in 'paid' after a provisioning
	// failure. The retry pass runs every RetryEvery-th sweep tick
	// (default 5 ≈ every 5 minutes) — Provision alerts the operator on
	// every failure, so retrying each tick during a panel outage would
	// DM them ~60×/hour per stuck order; the damping caps the noise
	// while a recovered panel still drains the queue within minutes.
	// RetryGrace (default 2m) keeps the sweeper off orders whose
	// inline provision attempt (3 panel retries with backoff) may still
	// be running — Provision's idempotency is read-then-act, so
	// concurrent calls are avoided by construction. RetryBatch
	// (default 10) bounds panel load per pass.
	RetryEvery int
	RetryGrace time.Duration
	RetryBatch int

	// ReconcileInterval controls how often the supervisor re-reads the
	// enabled payment_networks rows and diffs them against the running
	// poll goroutines, so dashboard edits apply without a restart.
	// Defaults to 30 seconds if zero.
	ReconcileInterval time.Duration

	// NowFunc lets tests inject a clock. Defaults to time.Now.
	NowFunc func() time.Time

	// triggers is signalled by the bot's "I've paid" button to nudge a
	// specific network's polling goroutine into an immediate fetch.
	// Capacity-1 channels so excess nudges drop.
	triggers map[int64]chan struct{}
	tmu      sync.RWMutex

	// running tracks one entry per active polling goroutine, keyed by
	// network id. Touched ONLY by the Run goroutine (the ticker and the
	// Reconcile nudge serialize through one select), so it needs no
	// lock of its own.
	running map[int64]*runningNet

	// reconcileCh nudges Run into an immediate reconcile (dashboard
	// network mutations). Capacity-1; excess nudges drop.
	reconcileCh chan struct{}

	wg sync.WaitGroup
}

// runningNet is the supervisor's handle on one network's poll
// goroutine: its cancel func, its done signal, and the exact row it
// was built from (struct compare detects any edit).
type runningNet struct {
	cancel context.CancelFunc
	done   chan struct{}
	row    settings.PaymentNetwork
}

// New constructs a Supervisor. Required fields must be non-nil.
func New(orderRepo *orders.Repo, settingsStore *settings.Store, prov Provisioner) *Supervisor {
	return &Supervisor{
		Orders:      orderRepo,
		Settings:    settingsStore,
		Provisioner: prov,
		Notifier:    notify.Noop{},
		RetryEvery:  5,
		RetryGrace:  2 * time.Minute,
		RetryBatch:  10,
		triggers:    map[int64]chan struct{}{},
		running:     map[int64]*runningNet{},
		reconcileCh: make(chan struct{}, 1),
	}
}

// Run supervises the per-network polling goroutines plus the expiry
// sweeper, and blocks until ctx is cancelled. The set of running
// networks follows the enabled payment_networks rows: a reconcile
// pass (every ReconcileInterval, or on a Reconcile() nudge) starts
// new networks, stops disabled/deleted ones, and restarts any whose
// row changed. A failed row listing logs and keeps the current set —
// the next tick retries.
func (s *Supervisor) Run(ctx context.Context) error {
	if s.SweepInterval <= 0 {
		s.SweepInterval = time.Minute
	}
	if s.ReconcileInterval <= 0 {
		s.ReconcileInterval = 30 * time.Second
	}
	if s.NowFunc == nil {
		s.NowFunc = time.Now
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.sweepLoop(ctx)
	}()

	s.reconcile(ctx)

	t := time.NewTicker(s.ReconcileInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			// Children inherit ctx — they are already winding down.
			s.wg.Wait()
			return nil
		case <-t.C:
		case <-s.reconcileCh:
		}
		s.reconcile(ctx)
	}
}

// Reconcile nudges Run into an immediate reconcile pass. Safe from any
// goroutine; drops when one is already pending. The dashboard calls
// this after network mutations.
func (s *Supervisor) Reconcile() {
	select {
	case s.reconcileCh <- struct{}{}:
	default:
	}
}

// reconcile diffs the enabled rows against the running set. Runs only
// on the Run goroutine.
func (s *Supervisor) reconcile(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	rows, err := s.Settings.ListEnabledNetworks(ctx)
	if err != nil {
		slog.Error("reconcile: list enabled networks", "err", err)
		return
	}
	desired := make(map[int64]settings.PaymentNetwork, len(rows))
	for _, n := range rows {
		desired[n.ID] = n
	}

	// Stop networks that vanished, were disabled, or whose row changed
	// (changed rows restart below with the fresh config).
	for id, r := range s.running {
		if d, ok := desired[id]; !ok || d != r.row {
			s.stopNetwork(id)
		}
	}
	for _, row := range rows {
		if _, ok := s.running[row.ID]; ok {
			continue
		}
		s.startNetwork(ctx, row)
	}
}

func (s *Supervisor) startNetwork(ctx context.Context, row settings.PaymentNetwork) {
	cw, err := buildWatcher(row)
	if err != nil {
		// e.g. code not registered in this binary; retried next pass.
		slog.Error("build chain watcher failed", "code", row.Code, "err", err)
		return
	}
	netCtx, cancel := context.WithCancel(ctx)
	trig := make(chan struct{}, 1)
	done := make(chan struct{})
	s.tmu.Lock()
	s.triggers[row.ID] = trig
	s.tmu.Unlock()
	s.running[row.ID] = &runningNet{cancel: cancel, done: done, row: row}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer close(done)
		s.pollLoop(netCtx, row, cw, trig)
	}()
	slog.Info("chain watcher started", "code", row.Code, "wallet", row.WalletAddress, "interval_s", row.PollSeconds)
}

func (s *Supervisor) stopNetwork(id int64) {
	r, ok := s.running[id]
	if !ok {
		return
	}
	r.cancel()
	<-r.done
	delete(s.running, id)
	s.tmu.Lock()
	delete(s.triggers, id)
	s.tmu.Unlock()
	slog.Info("chain watcher stopped", "code", r.row.Code)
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
		// don't link it to an order. Alert the operator only when the
		// insert succeeds — ErrAlreadySeen means a replay we already
		// alerted on.
		switch err := s.Orders.MarkPaidWithSeenTx(ctx, n.ID, p.TxHash, p.ToAddress, p.AmountMicro, p.BlockTime, 0); {
		case err == nil:
			s.alertUnmatched(ctx, n, p)
		case errors.Is(err, orders.ErrAlreadySeen):
			// replay — nothing to do
		default:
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
		// Order stays in 'paid'; the retry sweeper (retryStuckPaid)
		// picks it up after RetryGrace.
	}
}

// alertUnmatched notifies the operator about a confirmed transfer that
// matched no pending order: either a late payment for an expired order
// (exact amount match — actionable, includes the order id) or an
// unknown amount (under/overpayment or stray transfer). Strict policy:
// nothing is auto-provisioned from here; the operator reviews via the
// dashboard.
func (s *Supervisor) alertUnmatched(ctx context.Context, n settings.PaymentNetwork, p chains.Payment) {
	late, err := s.Orders.FindExpiredByAmount(ctx, n.ID, p.AmountMicro)
	switch {
	case err == nil:
		slog.Warn("late payment for expired order",
			"order_id", late.ID, "code", n.Code, "amount_micro", p.AmountMicro, "tx", p.TxHash)
		s.notifyOperator(ctx, fmt.Sprintf(
			"late payment: tx %s (%s USDT) on %s matches EXPIRED order #%d — review manually",
			p.TxHash, orders.FormatMicroUSDT(p.AmountMicro), n.Code, late.ID))
	case errors.Is(err, orders.ErrNoMatch):
		slog.Warn("unmatched payment",
			"code", n.Code, "amount_micro", p.AmountMicro, "tx", p.TxHash)
		s.notifyOperator(ctx, fmt.Sprintf(
			"unmatched payment: tx %s (%s USDT) on %s to %s — possible under/overpayment, review manually",
			p.TxHash, orders.FormatMicroUSDT(p.AmountMicro), n.Code, p.ToAddress))
	default:
		slog.Error("find expired by amount", "code", n.Code, "err", err)
	}
}

// notifyOperator forwards an alert, tolerating a nil Notifier (tests
// constructing Supervisor literals) and logging delivery failures —
// an alert must never break the poll loop.
func (s *Supervisor) notifyOperator(ctx context.Context, msg string) {
	if s.Notifier == nil {
		return
	}
	if err := s.Notifier.NotifyOperator(ctx, msg); err != nil {
		slog.Error("notify operator", "err", err)
	}
}

// sweepLoop drives the periodic maintenance passes.
func (s *Supervisor) sweepLoop(ctx context.Context) {
	t := time.NewTicker(s.SweepInterval)
	defer t.Stop()
	tick := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		tick++
		s.sweepOnce(ctx, tick)
	}
}

// sweepOnce runs one maintenance pass: expire overdue pending orders
// every tick, and retry stuck-paid orders on the damped cadence.
func (s *Supervisor) sweepOnce(ctx context.Context, tick int) {
	n, err := s.Orders.ExpirePending(ctx)
	if err != nil {
		slog.Error("expire pending sweep", "err", err)
	} else if n > 0 {
		slog.Info("expired pending orders", "count", n)
	}

	if s.RetryEvery > 0 && tick%s.RetryEvery == 0 {
		s.retryStuckPaid(ctx)
	}
}

// retryStuckPaid re-runs provisioning for orders whose payment
// confirmed but whose config never materialised. Provision is
// idempotent: an existing configs row just gets its link re-sent and
// the order flipped to provisioned.
func (s *Supervisor) retryStuckPaid(ctx context.Context) {
	ids, err := s.Orders.ListStuckPaid(ctx, s.RetryGrace, s.RetryBatch)
	if err != nil {
		slog.Error("list stuck paid", "err", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		slog.Info("retrying stuck paid order", "order_id", id)
		if err := s.Provisioner.Provision(ctx, id); err != nil {
			slog.Error("retry provision", "order_id", id, "err", err)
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
