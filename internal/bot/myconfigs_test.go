package bot

import (
	"context"
	"strings"
	"testing"

	cxui "github.com/dimasmir03/client3xui"
)

func TestFormatBytesGB(t *testing.T) {
	const giB = int64(1) << 30
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0.0"},
		{giB, "1.0"},
		{giB*2 + giB/4, "2.3"},      // 2.25 GiB rounds half-up to 2.3
		{50 * giB, "50.0"},
		{5 * 1024 * giB, "5120.0"},  // 5 TiB — no overflow in the *10 step
		{giB / 2, "0.5"},
	}
	for _, tc := range cases {
		if got := formatBytesGB(tc.in); got != tc.want {
			t.Errorf("formatBytesGB(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestListActiveConfigs(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)

	alice, err := upsertUser(ctx, conn, 100, "alice", "fa")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := upsertUser(ctx, conn, 200, "bob", "fa")
	if err != nil {
		t.Fatal(err)
	}

	must := func(userID int64, email string) {
		t.Helper()
		if err := insertConfig(ctx, conn, userID, "trial", email, "uuid-"+email, "sub", "vless://"+email, 0, 1); err != nil {
			t.Fatal(err)
		}
	}
	must(alice.ID, "a1")
	must(alice.ID, "a2")
	must(alice.ID, "a3")
	must(bob.ID, "b1")
	// Revoke a2.
	if _, err := conn.Exec(`UPDATE configs SET revoked_at = CURRENT_TIMESTAMP WHERE xui_email = 'a2'`); err != nil {
		t.Fatal(err)
	}

	rows, err := listActiveConfigs(ctx, conn, alice.ID, 10)
	if err != nil {
		t.Fatalf("listActiveConfigs: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("want 2 active configs (a2 revoked, b1 other user), got %d: %+v", len(rows), rows)
	}
	// Newest first: a3 then a1 (created_at ties broken by id DESC).
	if rows[0].XUIEmail != "a3" || rows[1].XUIEmail != "a1" {
		t.Errorf("ordering wrong: %+v", rows)
	}

	limited, err := listActiveConfigs(ctx, conn, alice.ID, 1)
	if err != nil || len(limited) != 1 || limited[0].XUIEmail != "a3" {
		t.Errorf("limit not respected: %+v %v", limited, err)
	}
}

func TestUsageByEmail(t *testing.T) {
	m := usageByEmail([]cxui.ClientStat{
		{Email: "a", Up: 100, Down: 200},
		{Email: "b", Up: 0, Down: 5},
	})
	if m["a"] != 300 || m["b"] != 5 {
		t.Errorf("usage map wrong: %v", m)
	}
}

func TestBuildConfigsSummary(t *testing.T) {
	loc, err := LoadLocale("fa")
	if err != nil {
		t.Fatal(err)
	}
	const giB = int64(1) << 30
	const day = int64(86_400_000)
	now := int64(1_700_000_000_000)

	rows := []configRow{
		{Kind: "paid", XUIEmail: "p1", VlessLink: "vless://x?a=1&b=<2>", ExpiryTime: now + 12*day, TotalGB: 50},
		{Kind: "trial", XUIEmail: "t1", VlessLink: "https://sub/abc", ExpiryTime: 0, TotalGB: 0},
		{Kind: "paid", XUIEmail: "old", VlessLink: "vless://old", ExpiryTime: now - day, TotalGB: 10},
	}
	usage := map[string]int64{
		"p1": 2*giB + giB/10, // ~2.1 GB
		"t1": giB / 2,
		// "old" deliberately absent — config on an older inbound.
	}

	got := buildConfigsSummary(rows, usage, now, loc, 5)

	// No locale key may be missing (Locale.T renders gaps as "[key]").
	if strings.Contains(got, "[my_configs") {
		t.Fatalf("missing locale key in output:\n%s", got)
	}
	// Usage from the map, total from the DB row.
	if !strings.Contains(got, "2.1") || !strings.Contains(got, "50") {
		t.Errorf("paid usage line wrong:\n%s", got)
	}
	// Unlimited variant for TotalGB == 0.
	if !strings.Contains(got, "0.5") {
		t.Errorf("trial usage line wrong:\n%s", got)
	}
	// Expiry variants: future days, never, expired.
	if !strings.Contains(got, "12") {
		t.Errorf("expiry days missing:\n%s", got)
	}
	if !strings.Contains(got, loc.T("my_configs.no_expiry")) || !strings.Contains(got, loc.T("my_configs.expired")) {
		t.Errorf("expiry variants missing:\n%s", got)
	}
	// "old" has no usage line: its segment goes straight from kind to expiry.
	if strings.Count(got, "📊") != 2 {
		t.Errorf("want exactly 2 usage lines (old has none):\n%s", got)
	}
	// Links are escaped inside <code>.
	if !strings.Contains(got, "<code>vless://x?a=1&amp;b=&lt;2&gt;</code>") {
		t.Errorf("link not HTML-escaped:\n%s", got)
	}

	// Panel offline: usage nil → no usage lines, one offline footer.
	offline := buildConfigsSummary(rows, nil, now, loc, 5)
	if strings.Contains(offline, "📊") {
		t.Errorf("offline summary must omit usage lines:\n%s", offline)
	}
	if !strings.Contains(offline, loc.T("my_configs.panel_offline")) {
		t.Errorf("offline footer missing:\n%s", offline)
	}

	// Truncation: 3 rows, limit 2 → 2 links + the "more" line.
	truncated := buildConfigsSummary(rows, usage, now, loc, 2)
	if strings.Count(truncated, "<code>") != 2 || !strings.Contains(truncated, loc.T("my_configs.more")) {
		t.Errorf("truncation wrong:\n%s", truncated)
	}
}
