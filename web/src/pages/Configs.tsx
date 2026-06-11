import { useState } from "react";
import { ApiError } from "../api/client";
import { useConfigs, useRevokeConfig } from "../api/queries";
import type { ConfigItem } from "../api/types";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { CopyButton } from "../components/CopyButton";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { GhostButton } from "../components/fields";
import { PageTitle } from "../components/Layout";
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
      render: (c) => (
        <StatusBadge kind={c.kind} label={t(c.kind === "trial" ? "configs.kind.trial" : "configs.kind.paid")} />
      ),
    },
    {
      key: "user",
      header: t("configs.col_user"),
      render: (c) => (c.tg_username ? `@${c.tg_username}` : <LTRCell>{c.tg_id}</LTRCell>),
    },
    {
      key: "email",
      header: t("configs.col_email"),
      render: (c) => (
        <span className="inline-flex items-center gap-1.5">
          <LTRCell>{c.xui_email}</LTRCell>
          <CopyButton text={c.vless_link} />
        </span>
      ),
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
          <StatusBadge kind="revoked" label={t("configs.revoked")} />
        ) : (
          <StatusBadge kind="active" label={t("configs.active")} />
        ),
    },
    {
      key: "actions",
      header: "",
      render: (c) =>
        c.revoked_at ? null : (
          <GhostButton danger onClick={() => setRevoking(c)}>
            {t("configs.revoke")}
          </GhostButton>
        ),
    },
  ];

  return (
    <div>
      <PageTitle>{t("configs.title")}</PageTitle>
      <DataTable columns={columns} rows={configs.data?.items ?? []} rowKey={(c) => c.id} loading={configs.isPending} />
      <div className="mt-3">
        <Pagination
          page={configs.data?.page ?? page}
          perPage={configs.data?.per_page ?? 50}
          total={configs.data?.total ?? 0}
          onPage={setPage}
        />
      </div>

      <ConfirmDialog
        open={revoking !== null}
        title={t("configs.revoke")}
        message={t("configs.revoke_confirm")}
        busy={revoke.isPending}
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
    </div>
  );
}
