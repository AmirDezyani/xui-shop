import { useEffect, useState } from "react";
import { useConfigs, useOrders, useUsers } from "../api/queries";
import type { UserItem } from "../api/types";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { PageTitle } from "../components/Layout";
import { Pagination } from "../components/Pagination";
import { StatusBadge } from "../components/StatusBadge";
import { ChevronIcon } from "../components/icons";
import { useI18n, useT } from "../i18n";
import { formatDate } from "../lib/format";
import { microToUsdt } from "../lib/money";

function useDebounced(value: string, ms: number): string {
  const [v, setV] = useState(value);
  useEffect(() => {
    const id = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(id);
  }, [value, ms]);
  return v;
}

export function Users() {
  const t = useT();
  const { lang } = useI18n();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const q = useDebounced(search, 300);
  const users = useUsers({ page, q });
  const [expanded, setExpanded] = useState<number | null>(null);

  const columns: Column<UserItem>[] = [
    {
      key: "expand",
      header: "",
      render: (u) => (
        <button
          type="button"
          onClick={() => setExpanded((e) => (e === u.id ? null : u.id))}
          className="text-ink-dim hover:text-accent"
        >
          <ChevronIcon className={`transition-transform rtl:-scale-x-100 ${expanded === u.id ? "rotate-90 rtl:rotate-90" : ""}`} />
        </button>
      ),
    },
    { key: "tgid", header: t("users.col_tgid"), render: (u) => <LTRCell>{u.tg_id}</LTRCell> },
    {
      key: "username",
      header: t("users.col_username"),
      render: (u) => (u.tg_username ? <LTRCell mono={false}>@{u.tg_username}</LTRCell> : "—"),
    },
    { key: "lang", header: t("users.col_lang"), render: (u) => <LTRCell>{u.language}</LTRCell> },
    {
      key: "trial",
      header: t("users.col_trial"),
      render: (u) => (u.trial_claimed ? t("common.yes") : t("common.no")),
    },
    { key: "configs", header: t("users.col_configs"), render: (u) => <LTRCell>{u.configs_count}</LTRCell> },
    { key: "joined", header: t("users.col_joined"), render: (u) => formatDate(u.created_at, lang) },
  ];

  return (
    <div>
      <div className="mb-5 flex items-center justify-between gap-4">
        <PageTitle>{t("users.title")}</PageTitle>
        <input
          className="w-64 rounded-md border border-edge bg-surface px-3 py-2 text-sm outline-none focus:border-accent"
          placeholder={t("common.search")}
          value={search}
          onChange={(e) => {
            setSearch(e.target.value);
            setPage(1);
          }}
        />
      </div>

      <DataTable
        columns={columns}
        rows={users.data?.items ?? []}
        rowKey={(u) => u.id}
        loading={users.isPending}
        expandedKey={expanded}
        renderExpanded={(u) => <UserDetail userId={u.id} />}
      />
      <div className="mt-3">
        <Pagination
          page={users.data?.page ?? page}
          perPage={users.data?.per_page ?? 50}
          total={users.data?.total ?? 0}
          onPage={setPage}
        />
      </div>
    </div>
  );
}

// UserDetail lazy-loads the expanded user's configs + orders.
function UserDetail({ userId }: { userId: number }) {
  const t = useT();
  const { lang } = useI18n();
  const configs = useConfigs({ page: 1, userId, perPage: 20 });
  const orders = useOrders({ page: 1, userId, perPage: 20 });

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <div>
        <h3 className="mb-2 text-sm font-bold text-ink-dim">{t("users.expand_configs")}</h3>
        <ul className="flex flex-col gap-1 text-sm">
          {(configs.data?.items ?? []).map((c) => (
            <li key={c.id} className="flex items-center gap-2">
              <StatusBadge kind={c.kind} label={t(c.kind === "trial" ? "configs.kind.trial" : "configs.kind.paid")} />
              <LTRCell>{c.xui_email}</LTRCell>
              {c.revoked_at && <StatusBadge kind="revoked" label={t("configs.revoked")} />}
            </li>
          ))}
          {configs.isSuccess && configs.data.items.length === 0 && (
            <li className="text-ink-dim">{t("common.empty")}</li>
          )}
        </ul>
      </div>
      <div>
        <h3 className="mb-2 text-sm font-bold text-ink-dim">{t("users.expand_orders")}</h3>
        <ul className="flex flex-col gap-1 text-sm">
          {(orders.data?.items ?? []).map((o) => (
            <li key={o.id} className="flex items-center gap-2">
              <LTRCell>#{o.id}</LTRCell>
              <span>{o.plan_name}</span>
              <LTRCell>{microToUsdt(o.expected_micro_usdt)} USDT</LTRCell>
              <StatusBadge kind={o.status} label={t(`orders.status.${o.status}`)} />
              <span className="text-xs text-ink-dim">{formatDate(o.created_at, lang)}</span>
            </li>
          ))}
          {orders.isSuccess && orders.data.items.length === 0 && (
            <li className="text-ink-dim">{t("common.empty")}</li>
          )}
        </ul>
      </div>
    </div>
  );
}
