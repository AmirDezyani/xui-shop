import { useState } from "react";
import { useNetworks, useOrders, useTransactions } from "../api/queries";
import type { OrderItem, TxItem } from "../api/types";
import { CopyValue } from "../components/CopyValue";
import { Badge } from "../components/ds/Badge";
import { Card } from "../components/ds/Card";
import { Icon } from "../components/ds/Icon";
import { Tabs } from "../components/ds/Tabs";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { Pagination } from "../components/Pagination";
import { StatusBadge } from "../components/StatusBadge";
import { useI18n, useT } from "../i18n";
import { explorerTxUrl } from "../lib/explorers";
import { formatDate, truncateMiddle } from "../lib/format";
import { microToUsdt } from "../lib/money";

const STATUSES = ["pending", "paid", "provisioned", "expired", "failed"] as const;

function TxLink({ code, hash }: { code: string; hash: string }) {
  if (!hash) return <span className="kit-faint">—</span>;
  const url = explorerTxUrl(code, hash);
  return (
    <span className="inline-flex items-center gap-2">
      <CopyValue value={hash} display={truncateMiddle(hash)} />
      {url ? (
        <a href={url} target="_blank" rel="noreferrer" className="inline-flex items-center" title={url}>
          <Icon name="external-link" size={14} className="rtl:-scale-x-100" />
        </a>
      ) : null}
    </span>
  );
}

function netBadge(code: string) {
  return <Badge tone={code === "TRC20" ? "ok" : "info"}>{code}</Badge>;
}

export function Orders() {
  const t = useT();
  const [tab, setTab] = useState<"orders" | "tx">("orders");
  const orders = useOrdersState();
  const txs = useTxState();

  return (
    <Card flush>
      <div style={{ padding: "var(--space-4) var(--space-5) 0" }}>
        <div className="kit-between flex-wrap items-end gap-3">
          <Tabs
            value={tab}
            onChange={(id) => setTab(id as "orders" | "tx")}
            tabs={[
              { id: "orders", label: t("orders.tab_orders"), count: orders.total },
              { id: "tx", label: t("orders.tab_transactions"), count: txs.total },
            ]}
          />
          <div className="kit-row pb-2">{tab === "orders" ? orders.filters : txs.filters}</div>
        </div>
      </div>
      {tab === "orders" ? orders.body : txs.body}
    </Card>
  );
}

function NetworkFilter({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  const t = useT();
  const networks = useNetworks();
  return (
    <select
      className="xs-select"
      style={{ width: 150 }}
      value={String(value)}
      onChange={(e) => onChange(Number(e.target.value))}
      aria-label={t("orders.filter_network")}
    >
      <option value="0">{t("orders.filter_all")}</option>
      {(networks.data ?? []).map((n) => (
        <option key={n.id} value={String(n.id)}>
          {n.code}
        </option>
      ))}
    </select>
  );
}

function useOrdersState() {
  const t = useT();
  const { lang } = useI18n();
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const [networkId, setNetworkId] = useState(0);
  const orders = useOrders({ page, status: status || undefined, networkId: networkId || undefined });

  const columns: Column<OrderItem>[] = [
    { key: "id", header: t("orders.col_id"), width: "64px", render: (o) => <LTRCell>#{o.id}</LTRCell> },
    {
      key: "user",
      header: t("orders.col_user"),
      render: (o) => (o.tg_username ? <LTRCell mono={false}>@{o.tg_username}</LTRCell> : <LTRCell>{o.tg_id}</LTRCell>),
    },
    { key: "plan", header: t("orders.col_plan"), render: (o) => o.plan_name },
    { key: "network", header: t("orders.col_network"), render: (o) => netBadge(o.network_code) },
    {
      key: "amount",
      header: t("orders.col_amount"),
      align: "end",
      render: (o) => <LTRCell>{microToUsdt(o.expected_micro_usdt)} USDT</LTRCell>,
    },
    { key: "status", header: t("orders.col_status"), render: (o) => <StatusBadge kind={o.status} label={t(`orders.status.${o.status}`)} /> },
    { key: "tx", header: t("orders.col_tx"), render: (o) => <TxLink code={o.network_code} hash={o.tx_hash} /> },
    { key: "created", header: t("orders.col_created"), render: (o) => formatDate(o.created_at, lang) },
    { key: "paid", header: t("orders.col_paid"), render: (o) => formatDate(o.paid_at, lang) || "—" },
  ];

  return {
    total: orders.data?.total,
    filters: (
      <>
        <select
          className="xs-select"
          style={{ width: 150 }}
          value={status}
          onChange={(e) => {
            setStatus(e.target.value);
            setPage(1);
          }}
          aria-label={t("orders.filter_status")}
        >
          <option value="">{t("orders.filter_all")}</option>
          {STATUSES.map((s) => (
            <option key={s} value={s}>
              {t(`orders.status.${s}`)}
            </option>
          ))}
        </select>
        <NetworkFilter
          value={networkId}
          onChange={(v) => {
            setNetworkId(v);
            setPage(1);
          }}
        />
      </>
    ),
    body: (
      <>
        <DataTable columns={columns} rows={orders.data?.items ?? []} rowKey={(o) => o.id} loading={orders.isPending} />
        <div style={{ padding: "0 var(--space-5) var(--space-4)" }}>
          <Pagination page={orders.data?.page ?? page} perPage={orders.data?.per_page ?? 50} total={orders.data?.total ?? 0} onPage={setPage} />
        </div>
      </>
    ),
  };
}

// The Transactions tab is the dashboard surface for the watcher's
// unmatched/late-payment alerts: every confirmed transfer the chain
// watchers saw, with its matched order when one exists.
function useTxState() {
  const t = useT();
  const { lang } = useI18n();
  const [page, setPage] = useState(1);
  const [networkId, setNetworkId] = useState(0);
  const txs = useTransactions({ page, networkId: networkId || undefined });

  const columns: Column<TxItem>[] = [
    { key: "hash", header: t("tx.col_hash"), render: (x) => <TxLink code={x.network_code} hash={x.tx_hash} /> },
    { key: "network", header: t("tx.col_network"), render: (x) => netBadge(x.network_code) },
    {
      key: "amount",
      header: t("tx.col_amount"),
      align: "end",
      render: (x) => <LTRCell>{microToUsdt(x.amount_micro_usdt)} USDT</LTRCell>,
    },
    { key: "block", header: t("tx.col_block_time"), render: (x) => formatDate(x.block_ts * 1000, lang) },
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
          <Badge tone="warn" dot>
            {t("tx.unmatched")}
          </Badge>
        ),
    },
  ];

  return {
    total: txs.data?.total,
    filters: (
      <NetworkFilter
        value={networkId}
        onChange={(v) => {
          setNetworkId(v);
          setPage(1);
        }}
      />
    ),
    body: (
      <>
        <DataTable columns={columns} rows={txs.data?.items ?? []} rowKey={(x) => `${x.network_id}:${x.tx_hash}`} loading={txs.isPending} />
        <div style={{ padding: "0 var(--space-5) var(--space-4)" }}>
          <Pagination page={txs.data?.page ?? page} perPage={txs.data?.per_page ?? 50} total={txs.data?.total ?? 0} onPage={setPage} />
        </div>
      </>
    ),
  };
}
