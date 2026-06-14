import { useStats, useStatus } from "../api/queries";
import type { RecentOrder } from "../api/types";
import { Badge } from "../components/ds/Badge";
import { Card } from "../components/ds/Card";
import { StatCard } from "../components/ds/StatCard";
import { StatusDot, type DotState } from "../components/ds/StatusDot";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { Spinner } from "../components/Spinner";
import { useI18n, useT, type MsgKey } from "../i18n";
import { formatDate } from "../lib/format";
import { microToUsdt } from "../lib/money";

const STATE_KEYS: Record<string, MsgKey> = {
  running: "status.state.running",
  not_configured: "status.state.not_configured",
  disabled: "status.state.disabled",
  error: "status.state.error",
};

const SUBSYS_KEYS: Record<string, MsgKey> = {
  bot: "status.subsys.bot",
  watcher: "status.subsys.watcher",
  api: "status.subsys.api",
};

export function Overview() {
  const t = useT();
  const { lang } = useI18n();
  const stats = useStats();
  const status = useStatus();

  if (stats.isPending) {
    return (
      <div className="grid place-items-center py-20">
        <Spinner large />
      </div>
    );
  }
  if (stats.isError || !stats.data) {
    return <p className="xs-field__error">{t("common.error", { msg: stats.error?.message ?? "?" })}</p>;
  }
  const s = stats.data;

  const conversion = s.trial_claimed_count > 0 ? `${Math.round((s.trial_converted_count / s.trial_claimed_count) * 100)}%` : "—";

  const columns: Column<RecentOrder>[] = [
    { key: "time", header: t("overview.col_time"), render: (r) => formatDate(r.paid_at, lang) },
    {
      key: "user",
      header: t("overview.col_user"),
      render: (r) => (r.tg_username ? <LTRCell mono={false}>@{r.tg_username}</LTRCell> : <LTRCell>{r.tg_id}</LTRCell>),
    },
    { key: "plan", header: t("overview.col_plan"), render: (r) => r.plan_name },
    {
      key: "network",
      header: t("overview.col_network"),
      render: (r) => <Badge tone={r.network_code === "TRC20" ? "ok" : "info"}>{r.network_code}</Badge>,
    },
    {
      key: "amount",
      header: t("overview.col_amount"),
      align: "end",
      render: (r) => <LTRCell>{microToUsdt(r.price_micro_usdt)} USDT</LTRCell>,
    },
  ];

  const subs = Object.entries(status.data?.subsystems ?? {});

  return (
    <div className="kit-stack">
      <div className="kit-kpis">
        <StatCard label={t("overview.revenue_today")} value={microToUsdt(s.revenue_today_micro_usdt)} unit="USDT" icon="dollar-sign" accent />
        <StatCard label={t("overview.revenue_7d")} value={microToUsdt(s.revenue_7d_micro_usdt)} unit="USDT" icon="trending-up" accent />
        <StatCard label={t("overview.revenue_30d")} value={microToUsdt(s.revenue_30d_micro_usdt)} unit="USDT" icon="wallet" accent />
        <StatCard label={t("overview.active_configs")} value={s.configs_active} icon="shield-check" />
      </div>
      <div className="kit-kpis">
        <StatCard label={t("overview.pending_orders")} value={s.orders_pending} icon="clock" />
        <StatCard label={t("overview.users")} value={s.users_total} icon="users" />
        <StatCard label={t("overview.trials_claimed")} value={s.trial_claimed_count} icon="zap" />
        <StatCard
          label={t("overview.conversion")}
          value={conversion}
          icon="trending-up"
          foot={
            <span dir="ltr" className="tnum">
              {s.trial_converted_count}/{s.trial_claimed_count}
            </span>
          }
        />
      </div>

      <div className="kit-grid-2">
        <Card title={t("overview.recent_sales")} flush>
          <DataTable columns={columns} rows={s.recent_orders} rowKey={(r) => r.id} />
        </Card>

        <Card title={t("overview.system_status")}>
          <div className="kit-subsys">
            {subs.length === 0 && <span className="kit-faint">{t("common.empty")}</span>}
            {subs.map(([name, st]) => (
              <div className="kit-subsys__row" key={name}>
                <span className="kit-subsys__name">{SUBSYS_KEYS[name] ? t(SUBSYS_KEYS[name]) : name}</span>
                <div className="min-w-0 flex-1">
                  <StatusDot state={st.state as DotState} label={STATE_KEYS[st.state] ? t(STATE_KEYS[st.state]) : st.state} />
                  {st.detail ? (
                    <div className="kit-subsys__detail truncate" dir="ltr" title={st.detail}>
                      {st.detail}
                    </div>
                  ) : null}
                </div>
              </div>
            ))}
          </div>
        </Card>
      </div>
    </div>
  );
}
