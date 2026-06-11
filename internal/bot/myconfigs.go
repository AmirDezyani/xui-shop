// «اشتراک‌های من» — the My-configs listing: the user's active configs
// from the DB enriched with live usage from the panel's ClientStats.
// Everything except the Telegram send is pure/testable.

package bot

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	cxui "github.com/dimasmir03/client3xui"
)

// myConfigsLimit caps the listing at the newest active configs.
// Telegram messages top out at 4096 UTF-16 units; raw Reality vless://
// links run 300–600 chars plus ~120 chars of labels per item, so five
// items stay well under the cap. Older links remain in chat history.
const myConfigsLimit = 5

// configRow is the subset of a `configs` row the listing needs.
type configRow struct {
	Kind       string
	XUIEmail   string
	VlessLink  string
	ExpiryTime int64 // ms epoch; 0 = never
	TotalGB    int64 // 0 = unlimited
}

// listActiveConfigs returns the user's non-revoked configs, newest
// first. Callers pass limit+1 so the builder can detect truncation
// without a COUNT query.
func listActiveConfigs(ctx context.Context, db *sql.DB, userID int64, limit int) ([]configRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT kind, xui_email, vless_link, COALESCE(expiry_time, 0), COALESCE(total_gb, 0)
		FROM configs
		WHERE user_id = ? AND revoked_at IS NULL
		ORDER BY created_at DESC, id DESC
		LIMIT ?`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list configs: %w", err)
	}
	defer rows.Close()

	var out []configRow
	for rows.Next() {
		var c configRow
		if err := rows.Scan(&c.Kind, &c.XUIEmail, &c.VlessLink, &c.ExpiryTime, &c.TotalGB); err != nil {
			return nil, fmt.Errorf("scan config: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// usageByEmail indexes the panel's per-client traffic by email.
// ClientStat's counters are Go ints — 64-bit on every deployment
// target (linux/amd64, arm64); the explicit int64 conversion documents
// the boundary.
func usageByEmail(stats []cxui.ClientStat) map[string]int64 {
	out := make(map[string]int64, len(stats))
	for _, cs := range stats {
		out[cs.Email] = int64(cs.Up) + int64(cs.Down)
	}
	return out
}

// formatBytesGB renders bytes as GB with one decimal, Latin digits
// (project convention: numbers stay ASCII even in Persian text).
// Integer math with half-up rounding — no floats.
func formatBytesGB(b int64) string {
	const giB = int64(1) << 30
	tenths := (b*10 + giB/2) / giB
	return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
}

// buildConfigsSummary renders the My-configs message (HTML parse mode).
//
//   - usage == nil means the panel was unreachable: usage lines are
//     omitted entirely and a single offline footer is appended.
//   - an email absent from a non-nil usage map (config on an older
//     inbound) silently loses just its usage line.
//   - data totals come from the DB row, not the panel — panel totals
//     depend on the TotalBytesAsGB quirk and aren't authoritative.
//   - more rows than limit → render the newest `limit` plus a
//     countless "older configs are in chat history" line.
func buildConfigsSummary(rows []configRow, usage map[string]int64, nowMillis int64, loc *Locale, limit int) string {
	var sb strings.Builder
	sb.WriteString(loc.T("my_configs.header"))
	sb.WriteString("\n")

	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}

	for _, c := range rows {
		sb.WriteString("\n")
		if c.Kind == "trial" {
			sb.WriteString(loc.T("my_configs.kind.trial"))
		} else {
			sb.WriteString(loc.T("my_configs.kind.paid"))
		}
		sb.WriteString("\n")

		if usage != nil {
			if used, ok := usage[c.XUIEmail]; ok {
				if c.TotalGB > 0 {
					sb.WriteString(loc.T("my_configs.usage", formatBytesGB(used), c.TotalGB))
				} else {
					sb.WriteString(loc.T("my_configs.usage_unlimited", formatBytesGB(used)))
				}
				sb.WriteString("\n")
			}
		}

		switch {
		case c.ExpiryTime == 0:
			sb.WriteString(loc.T("my_configs.no_expiry"))
		case c.ExpiryTime <= nowMillis:
			sb.WriteString(loc.T("my_configs.expired"))
		default:
			days := (c.ExpiryTime - nowMillis + 86_400_000 - 1) / 86_400_000 // ceil, min 1
			sb.WriteString(loc.T("my_configs.expiry_days", days))
		}
		sb.WriteString("\n<code>")
		sb.WriteString(escapeHTML(c.VlessLink))
		sb.WriteString("</code>\n")
	}

	if truncated {
		sb.WriteString("\n")
		sb.WriteString(loc.T("my_configs.more"))
		sb.WriteString("\n")
	}
	if usage == nil {
		sb.WriteString("\n")
		sb.WriteString(loc.T("my_configs.panel_offline"))
	}
	return strings.TrimRight(sb.String(), "\n")
}
