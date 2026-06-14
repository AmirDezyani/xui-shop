import { useEffect, useState } from "react";
import { useConfigs, useOrders, useUsers } from "../api/queries";
import type { UserItem } from "../api/types";
import { Badge } from "../components/ds/Badge";
import { Card } from "../components/ds/Card";
import { Icon } from "../components/ds/Icon";
import { IconButton } from "../components/ds/IconButton";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { Pagination } from "../components/Pagination";
import { StatusBadge } from "../components/StatusBadge";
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
      width: "40px",
      render: (u) => (
        <IconButton
          icon="chevron-right"
          label={t("users.expand_configs")}
          iconClassName={`transition-transform rtl:-scale-x-100 ${expanded === u.id ? "rotate-90 rtl:rotate-90" : ""}`}
          onClick={() => setExpanded((e) => (e === u.id ? null : u.id))}
        />
      ),
    },
    { key: "tgid", header: t("users.col_tgid"), render: (u) => <LTRCell>{u.tg_id}</LTRCell> },
    {
      key: "username",
      header: t("users.col_username"),
      render: (u) =>
        u.tg_username ? (
          <LTRCell mono={false}>
            <span style={{ color: "var(--text-strong)", fontWeight: 600 }}>@{u.tg_username}</span>
          </LTRCell>
        ) : (
          "—"
        ),
    },
    {
      key: "lang",
      header: t("users.col_lang"),
      render: (u) => <Badge tone={u.language === "fa" ? "info" : "neutral"}>{u.language.toUpperCase()}</Badge>,
    },
    {
      key: "trial",
      header: t("users.col_trial"),
      render: (u) =>
        u.trial_claimed ? (
          <Badge tone="ok" dot>
            {t("users.trial_used")}
          </Badge>
        ) : (
          <Badge tone="neutral">{t("users.trial_unused")}</Badge>
        ),
    },
    { key: "configs", header: t("users.col_configs"), align: "end", render: (u) => <LTRCell>{u.configs_count}</LTRCell> },
    { key: "joined", header: t("users.col_joined"), render: (u) => formatDate(u.created_at, lang) },
  ];

  return (
    <>
      <Card
        title={t("users.title")}
        flush
        actions={
          <div className="xs-inputgroup" style={{ width: 230 }}>
            <input
              className="xs-input"
              placeholder={t("common.search")}
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
            />
            <span className="xs-inputgroup__affix xs-inputgroup__affix--suffix">
              <Icon name="search" size={15} />
            </span>
          </div>
        }
      >
        <DataTable
          columns={columns}
          rows={users.data?.items ?? []}
          rowKey={(u) => u.id}
          loading={users.isPending}
          expandedKey={expanded}
          renderExpanded={(u) => <UserDetail userId={u.id} />}
        />
      </Card>
      <Pagination page={users.data?.page ?? page} perPage={users.data?.per_page ?? 50} total={users.data?.total ?? 0} onPage={setPage} />
    </>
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
        <h3 className="kit-section-title">{t("users.expand_configs")}</h3>
        <ul className="m-0 flex list-none flex-col gap-2 p-0 text-sm">
          {(configs.data?.items ?? []).map((c) => (
            <li key={c.id} className="kit-row">
              <StatusBadge kind={c.kind} label={t(c.kind === "trial" ? "configs.kind.trial" : "configs.kind.paid")} />
              <LTRCell>{c.xui_email}</LTRCell>
              {c.revoked_at && <StatusBadge kind="revoked" label={t("configs.revoked")} />}
            </li>
          ))}
          {configs.isSuccess && configs.data.items.length === 0 && <li className="kit-faint">{t("common.empty")}</li>}
        </ul>
      </div>
      <div>
        <h3 className="kit-section-title">{t("users.expand_orders")}</h3>
        <ul className="m-0 flex list-none flex-col gap-2 p-0 text-sm">
          {(orders.data?.items ?? []).map((o) => (
            <li key={o.id} className="kit-row">
              <LTRCell>#{o.id}</LTRCell>
              <span>{o.plan_name}</span>
              <LTRCell>{microToUsdt(o.expected_micro_usdt)} USDT</LTRCell>
              <StatusBadge kind={o.status} label={t(`orders.status.${o.status}`)} />
              <span className="kit-faint">{formatDate(o.created_at, lang)}</span>
            </li>
          ))}
          {orders.isSuccess && orders.data.items.length === 0 && <li className="kit-faint">{t("common.empty")}</li>}
        </ul>
      </div>
    </div>
  );
}
