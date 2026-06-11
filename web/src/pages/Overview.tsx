import { useStats } from "../api/queries";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { PageTitle } from "../components/Layout";
import { Spinner } from "../components/Spinner";
import { useI18n, useT } from "../i18n";
import { formatDate } from "../lib/format";
import { microToUsdt } from "../lib/money";
import type { RecentOrder } from "../api/types";

function StatCard({ label, value, sub }: { label: string; value: string; sub?: string }) {
  return (
    <div className="rounded-xl border border-edge bg-panel/60 p-4">
      <div className="text-xs text-ink-dim">{label}</div>
      <div className="mt-1 text-2xl font-bold" dir="ltr">
        {value}
      </div>
      {sub && <div className="mt-1 text-xs text-ink-dim">{sub}</div>}
    </div>
  );
}

export function Overview() {
  const t = useT();
  const { lang } = useI18n();
  const stats = useStats();

  if (stats.isPending) {
    return (
      <div className="grid place-items-center py-20">
        <Spinner className="size-6" />
      </div>
    );
  }
  if (stats.isError || !stats.data) {
    return <p className="text-bad">{t("common.error", { msg: stats.error?.message ?? "?" })}</p>;
  }
  const s = stats.data;

  const conversion =
    s.trial_claimed_count > 0
      ? `${Math.round((s.trial_converted_count / s.trial_claimed_count) * 100)}%`
      : "—";

  const columns: Column<RecentOrder>[] = [
    { key: "time", header: t("overview.col_time"), render: (r) => formatDate(r.paid_at, lang) },
    {
      key: "user",
      header: t("overview.col_user"),
      render: (r) => (r.tg_username ? `@${r.tg_username}` : <LTRCell>{r.tg_id}</LTRCell>),
    },
    { key: "plan", header: t("overview.col_plan"), render: (r) => r.plan_name },
    { key: "network", header: t("overview.col_network"), render: (r) => <LTRCell>{r.network_code}</LTRCell> },
    {
      key: "amount",
      header: t("overview.col_amount"),
      render: (r) => <LTRCell>{microToUsdt(r.price_micro_usdt)} USDT</LTRCell>,
    },
  ];

  return (
    <div>
      <PageTitle>{t("nav.overview")}</PageTitle>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard label={t("overview.revenue_today")} value={`${microToUsdt(s.revenue_today_micro_usdt)} USDT`} />
        <StatCard label={t("overview.revenue_7d")} value={`${microToUsdt(s.revenue_7d_micro_usdt)} USDT`} />
        <StatCard label={t("overview.revenue_30d")} value={`${microToUsdt(s.revenue_30d_micro_usdt)} USDT`} />
        <StatCard label={t("overview.active_configs")} value={String(s.configs_active)} />
      </div>
      <div className="mt-3 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard label={t("overview.pending_orders")} value={String(s.orders_pending)} />
        <StatCard label={t("overview.users")} value={String(s.users_total)} />
        <StatCard
          label={t("overview.conversion")}
          value={conversion}
          sub={`${s.trial_converted_count}/${s.trial_claimed_count}`}
        />
      </div>
      <h2 className="mt-8 mb-3 text-base font-bold">{t("overview.recent_sales")}</h2>
      <DataTable columns={columns} rows={s.recent_orders} rowKey={(r) => r.id} />
    </div>
  );
}
