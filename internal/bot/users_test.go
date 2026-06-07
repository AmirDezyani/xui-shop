package bot

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/AmirDezyani/xui-seller/internal/db"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	// Per-test DSN so each test has its own in-memory DB and parallel
	// tests don't leak state into each other.
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	conn, err := db.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestUpsertUser_CreateThenUpdate(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)

	u1, err := upsertUser(ctx, conn, 42, "alice", "fa")
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if u1.TgID != 42 || u1.Language != "fa" || u1.TrialClaimed {
		t.Errorf("first upsert wrong: %+v", u1)
	}

	// Second upsert with a new username should keep the same id and
	// refresh the username.
	u2, err := upsertUser(ctx, conn, 42, "alice_new", "fa")
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if u2.ID != u1.ID {
		t.Errorf("upsert created a duplicate row (id %d vs %d)", u2.ID, u1.ID)
	}
	var name string
	if err := conn.QueryRow(`SELECT tg_username FROM users WHERE id = ?`, u2.ID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "alice_new" {
		t.Errorf("username not refreshed: got %q", name)
	}
}

func TestClaimTrial_OnlyFirstCallerWins(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)

	u, err := upsertUser(ctx, conn, 100, "bob", "fa")
	if err != nil {
		t.Fatal(err)
	}

	// First claim succeeds.
	if err := claimTrial(ctx, conn, u.ID); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	// Second claim from the same user is rejected.
	if err := claimTrial(ctx, conn, u.ID); !errors.Is(err, ErrTrialAlreadyClaimed) {
		t.Errorf("second claim: got %v, want ErrTrialAlreadyClaimed", err)
	}
}

// Race protection: simulate 8 concurrent button taps. Only one must win.
func TestClaimTrial_ConcurrentDoubleTap(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)

	u, err := upsertUser(ctx, conn, 200, "carol", "fa")
	if err != nil {
		t.Fatal(err)
	}

	const goroutines = 8
	var wins int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := claimTrial(ctx, conn, u.ID); err == nil {
				atomic.AddInt64(&wins, 1)
			} else if !errors.Is(err, ErrTrialAlreadyClaimed) {
				t.Errorf("unexpected err: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := atomic.LoadInt64(&wins); got != 1 {
		t.Errorf("expected exactly 1 winner, got %d", got)
	}
}

func TestInsertConfig(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	u, _ := upsertUser(ctx, conn, 300, "dave", "fa")

	err := insertConfig(ctx, conn, u.ID, "trial",
		"tg300_abcd", "11111111-2222-3333-4444-555555555555", "sub1",
		"vless://...#x", 1700000000000, 1)
	if err != nil {
		t.Fatalf("insertConfig: %v", err)
	}

	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM configs WHERE user_id = ?`, u.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("expected 1 config row, got %d", n)
	}

	// Email uniqueness is enforced — second insert with same email fails.
	err = insertConfig(ctx, conn, u.ID, "trial",
		"tg300_abcd", "22222222-2222-3333-4444-555555555555", "sub2",
		"vless://...#y", 0, 0)
	if err == nil {
		t.Errorf("expected duplicate-email error, got nil")
	}
}
