import { useState } from "react";
import { useNetworks, useOrders, useTransactions } from "../api/queries";
import type { OrderItem, TxItem } from "../api/types";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { CopyButton } from "../components/CopyButton";
import { PageTitle } from "../components/Layout";
import { Pagination } from "../components/Pagination";
import { StatusBadge } from "../components/StatusBadge";
import { ExternalIcon } from "../components/icons";
import { useI18n, useT } from "../i18n";
import { explorerTxUrl } from "../lib/explorers";
import { formatDate, truncateMiddle } from "../lib/format";
import { microToUsdt } from "../lib/money";

const STATUSES = ["pending", "paid", "provisioned", "expired", "failed"] as const;

function TxLink({ code, hash }: { code: string; hash: string }) {
  if (!hash) return <span className="text-ink-dim">—</span>;
  const url = explorerTxUrl(code, hash);
  const short = <LTRCell>{truncateMiddle(hash)}</LTRCell>;
  return (
    <span className="inline-flex items-center gap-1.5">
      {url ? (
        <a href={url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-accent hover:underline">
          {short}
          <ExternalIcon className="rtl:-scale-x-100" />
        </a>
      ) : (
        short
      )}
      <CopyButton text={hash} />
    </span>
  );
}

export function Orders() {
  const t = useT();
  const [tab, setTab] = useState<"orders" | "tx">("orders");

  return (
    <div>
      <PageTitle>{t("orders.title")}</PageTitle>
      <div className="mb-4 flex gap-1 rounded-lg border border-edge bg-panel/40 p-1 text-sm w-fit">
        {(
          [
            ["orders", t("orders.tab_orders")],
            ["tx", t("orders.tab_transactions")],
          ] as const
        ).map(([key, label]) => (
          <button
            key={key}
            type="button"
            onClick={() => setTab(key)}
            className={`rounded-md px-4 py-1.5 transition-colors ${
              tab === key ? "bg-accent/15 font-bold text-accent" : "text-ink-dim hover:text-ink"
            }`}
          >
            {label}
          </button>
        ))}
      </div>
      {tab === "orders" ? <OrdersTab /> : <TransactionsTab />}
    </div>
  );
}

function NetworkFilter({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  const t = useT();
  const networks = useNetworks();
  return (
    <label className="flex items-center gap-2 text-sm text-ink-dim">
      {t("orders.filter_network")}
      <select
        className="rounded-md border border-edge bg-surface px-2 py-1.5 text-sm text-ink outline-none focus:border-accent"
        value={String(value)}
        onChange={(e) => onChange(Number(e.target.value))}
      >
        <option value="0">{t("orders.filter_all")}</option>
        {(networks.data ?? []).map((n) => (
          <option key={n.id} value={String(n.id)}>
            {n.code}
          </option>
        ))}
      </select>
    </label>
  );
}

function OrdersTab() {
  const t = useT();
  const { lang } = useI18n();
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const [networkId, setNetworkId] = useState(0);
  const orders = useOrders({ page, status: status || undefined, networkId: networkId || undefined });

  const columns: Column<OrderItem>[] = [
    { key: "id", header: t("orders.col_id"), render: (o) => <LTRCell>{o.id}</LTRCell> },
    {
      key: "user",
      header: t("orders.col_user"),
      render: (o) => (o.tg_username ? `@${o.tg_username}` : <LTRCell>{o.tg_id}</LTRCell>),
    },
    { key: "plan", header: t("orders.col_plan"), render: (o) => o.plan_name },
    { key: "network", header: t("orders.col_network"), render: (o) => <LTRCell>{o.network_code}</LTRCell> },
    {
      key: "amount",
      header: t("orders.col_amount"),
      render: (o) => <LTRCell>{microToUsdt(o.expected_micro_usdt)} USDT</LTRCell>,
    },
    {
      key: "status",
      header: t("orders.col_status"),
      render: (o) => <StatusBadge kind={o.status} label={t(`orders.status.${o.status}`)} />,
    },
    { key: "tx", header: t("orders.col_tx"), render: (o) => <TxLink code={o.network_code} hash={o.tx_hash} /> },
    { key: "created", header: t("orders.col_created"), render: (o) => formatDate(o.created_at, lang) },
    { key: "paid", header: t("orders.col_paid"), render: (o) => formatDate(o.paid_at, lang) || "—" },
  ];

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-4">
        <label className="flex items-center gap-2 text-sm text-ink-dim">
          {t("orders.filter_status")}
          <select
            className="rounded-md border border-edge bg-surface px-2 py-1.5 text-sm text-ink outline-none focus:border-accent"
            value={status}
            onChange={(e) => {
              setStatus(e.target.value);
              setPage(1);
            }}
          >
            <option value="">{t("orders.filter_all")}</option>
            {STATUSES.map((s) => (
              <option key={s} value={s}>
                {t(`orders.status.${s}`)}
              </option>
            ))}
          </select>
        </label>
        <NetworkFilter
          value={networkId}
          onChange={(v) => {
            setNetworkId(v);
            setPage(1);
          }}
        />
      </div>
      <DataTable columns={columns} rows={orders.data?.items ?? []} rowKey={(o) => o.id} loading={orders.isPending} />
      <div className="mt-3">
        <Pagination
          page={orders.data?.page ?? page}
          perPage={orders.data?.per_page ?? 50}
          total={orders.data?.total ?? 0}
          onPage={setPage}
        />
      </div>
    </div>
  );
}

// TransactionsTab is the dashboard surface for the watcher's
// unmatched/late-payment alerts: every confirmed transfer the chain
// watchers saw, with its matched order when one exists.
function TransactionsTab() {
  const t = useT();
  const { lang } = useI18n();
  const [page, setPage] = useState(1);
  const [networkId, setNetworkId] = useState(0);
  const txs = useTransactions({ page, networkId: networkId || undefined });

  const columns: Column<TxItem>[] = [
    { key: "hash", header: t("tx.col_hash"), render: (x) => <TxLink code={x.network_code} hash={x.tx_hash} /> },
    { key: "network", header: t("tx.col_network"), render: (x) => <LTRCell>{x.network_code}</LTRCell> },
    {
      key: "amount",
      header: t("tx.col_amount"),
      render: (x) => <LTRCell>{microToUsdt(x.amount_micro_usdt)} USDT</LTRCell>,
    },
    {
      key: "block",
      header: t("tx.col_block_time"),
      render: (x) => formatDate(x.block_ts * 1000, lang),
    },
    {
      key: "order",
      header: t("tx.col_order"),
      render: (x) =>
        x.order_id ? (
          <span className="inline-flex items-center gap-2">
            <LTRCell>#{x.order_id}</LTRCell>
            {x.order_status && <StatusBadge kind={x.order_status} label={x.order_status} />}
          </span>
        ) : (
          <StatusBadge kind="failed" label={t("tx.unmatched")} />
        ),
    },
  ];

  return (
    <div>
      <div className="mb-3">
        <NetworkFilter
          value={networkId}
          onChange={(v) => {
            setNetworkId(v);
            setPage(1);
          }}
        />
      </div>
      <DataTable columns={columns} rows={txs.data?.items ?? []} rowKey={(x) => `${x.network_id}:${x.tx_hash}`} loading={txs.isPending} />
      <div className="mt-3">
        <Pagination
          page={txs.data?.page ?? page}
          perPage={txs.data?.per_page ?? 50}
          total={txs.data?.total ?? 0}
          onPage={setPage}
        />
      </div>
    </div>
  );
}
