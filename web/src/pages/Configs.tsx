import { useState } from "react";
import { ApiError } from "../api/client";
import { useConfigs, useRevokeConfig } from "../api/queries";
import type { ConfigItem } from "../api/types";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { CopyValue } from "../components/CopyValue";
import { Badge } from "../components/ds/Badge";
import { Button } from "../components/ds/Button";
import { Card } from "../components/ds/Card";
import { DataTable, type Column } from "../components/DataTable";
import { Pagination } from "../components/Pagination";
import { StatusBadge } from "../components/StatusBadge";
import { useToast } from "../components/Toast";
import { useI18n, useT } from "../i18n";
import { formatDate } from "../lib/format";

export function Configs() {
  const t = useT();
  const { lang } = useI18n();
  const toast = useToast();
  const [page, setPage] = useState(1);
  const configs = useConfigs({ page });
  const revoke = useRevokeConfig();
  const [revoking, setRevoking] = useState<ConfigItem | null>(null);

  const columns: Column<ConfigItem>[] = [
    {
      key: "kind",
      header: t("configs.col_kind"),
      render: (c) => <StatusBadge kind={c.kind} label={t(c.kind === "trial" ? "configs.kind.trial" : "configs.kind.paid")} />,
    },
    {
      key: "user",
      header: t("configs.col_user"),
      render: (c) => (c.tg_username ? <span dir="ltr">@{c.tg_username}</span> : <span dir="ltr">{c.tg_id}</span>),
    },
    {
      key: "email",
      header: t("configs.col_email"),
      // Shows the identifier; COPIES the vless/subscription link — the
      // operator's actual hand-out artifact.
      render: (c) => <CopyValue value={c.vless_link} display={c.xui_email} copyText={c.vless_link} />,
    },
    {
      key: "expiry",
      header: t("configs.col_expiry"),
      render: (c) => (c.expiry_time === 0 ? t("common.never") : formatDate(c.expiry_time, lang)),
    },
    {
      key: "data",
      header: t("configs.col_data"),
      render: (c) => (c.total_gb === 0 ? t("common.unlimited") : t("common.gb", { n: c.total_gb })),
    },
    { key: "created", header: t("configs.col_created"), render: (c) => formatDate(c.created_at, lang) },
    {
      key: "status",
      header: t("configs.col_status"),
      render: (c) =>
        c.revoked_at ? (
          <Badge tone="bad" dot>
            {t("configs.revoked")}
          </Badge>
        ) : (
          <Badge tone="ok" dot>
            {t("configs.active")}
          </Badge>
        ),
    },
    {
      key: "actions",
      header: "",
      align: "end",
      render: (c) =>
        c.revoked_at ? (
          <span className="kit-faint">—</span>
        ) : (
          <Button variant="danger" size="sm" icon="trash" onClick={() => setRevoking(c)}>
            {t("configs.revoke")}
          </Button>
        ),
    },
  ];

  return (
    <>
      <Card title={t("configs.title")} flush>
        <DataTable columns={columns} rows={configs.data?.items ?? []} rowKey={(c) => c.id} loading={configs.isPending} />
      </Card>
      <Pagination
        page={configs.data?.page ?? page}
        perPage={configs.data?.per_page ?? 50}
        total={configs.data?.total ?? 0}
        onPage={setPage}
      />

      <ConfirmDialog
        open={revoking !== null}
        title={t("configs.revoke")}
        message={t("configs.revoke_confirm")}
        busy={revoke.isPending}
        danger
        onCancel={() => setRevoking(null)}
        onConfirm={async () => {
          if (!revoking) return;
          try {
            await revoke.mutateAsync(revoking.id);
            setRevoking(null);
          } catch (err) {
            setRevoking(null);
            toast("error", t("common.error", { msg: err instanceof ApiError ? err.message : String(err) }));
          }
        }}
      />
    </>
  );
}
