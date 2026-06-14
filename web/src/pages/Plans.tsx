import { useState } from "react";
import { ApiError } from "../api/client";
import { useDeletePlan, usePlans, useSavePlan } from "../api/queries";
import type { Plan, PlanUpsert } from "../api/types";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { Badge } from "../components/ds/Badge";
import { Button } from "../components/ds/Button";
import { Card } from "../components/ds/Card";
import { IconButton } from "../components/ds/IconButton";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import { Field, NumField, TextField, Toggle } from "../components/fields";
import { Modal } from "../components/Modal";
import { useToast } from "../components/Toast";
import { useT } from "../i18n";
import { microToUsdt, usdtToMicro } from "../lib/money";

export function Plans() {
  const t = useT();
  const toast = useToast();
  const plans = usePlans();
  const deletePlan = useDeletePlan();
  const [editing, setEditing] = useState<Plan | null>(null);
  const [adding, setAdding] = useState(false);
  const [deleting, setDeleting] = useState<Plan | null>(null);

  const columns: Column<Plan>[] = [
    {
      key: "name",
      header: t("plans.col_name"),
      render: (p) => <span style={{ fontWeight: 600, color: "var(--text-strong)" }}>{p.name}</span>,
    },
    {
      key: "duration",
      header: t("plans.col_duration"),
      render: (p) => (p.days === 0 ? t("common.never") : t("common.days", { n: p.days })),
    },
    {
      key: "data",
      header: t("plans.col_data"),
      render: (p) => (p.gb === 0 ? t("common.unlimited") : t("common.gb", { n: p.gb })),
    },
    { key: "devices", header: t("plans.col_devices"), align: "end", render: (p) => <LTRCell>{p.device_limit}</LTRCell> },
    {
      key: "price",
      header: t("plans.col_price"),
      align: "end",
      render: (p) => (
        <LTRCell>
          <span style={{ color: "var(--accent-text)", fontWeight: 600 }}>{microToUsdt(p.price_micro_usdt)} USDT</span>
        </LTRCell>
      ),
    },
    {
      key: "enabled",
      header: t("plans.col_enabled"),
      render: (p) => (
        <Badge tone={p.enabled ? "ok" : "neutral"} dot>
          {p.enabled ? t("common.enabled") : t("common.disabled")}
        </Badge>
      ),
    },
    {
      key: "actions",
      header: "",
      align: "end",
      width: "84px",
      render: (p) => (
        <div className="kit-row" style={{ justifyContent: "flex-end", gap: "var(--space-1)" }}>
          <IconButton icon="edit" label={t("common.edit")} onClick={() => setEditing(p)} />
          <IconButton icon="trash" label={t("common.delete")} onClick={() => setDeleting(p)} />
        </div>
      ),
    },
  ];

  return (
    <>
      <Card
        title={t("plans.title")}
        flush
        actions={
          <Button variant="primary" icon="plus" onClick={() => setAdding(true)}>
            {t("plans.add")}
          </Button>
        }
      >
        <DataTable columns={columns} rows={plans.data ?? []} rowKey={(p) => p.id} loading={plans.isPending} />
      </Card>

      {(adding || editing) && (
        <PlanForm
          existing={editing}
          onClose={() => {
            setAdding(false);
            setEditing(null);
          }}
        />
      )}

      <ConfirmDialog
        open={deleting !== null}
        title={t("common.delete")}
        message={t("plans.delete_confirm", { name: deleting?.name ?? "" })}
        busy={deletePlan.isPending}
        danger
        onCancel={() => setDeleting(null)}
        onConfirm={async () => {
          if (!deleting) return;
          try {
            await deletePlan.mutateAsync(deleting.id);
            setDeleting(null);
          } catch (err) {
            setDeleting(null);
            toast("error", t("common.error", { msg: err instanceof ApiError ? err.message : String(err) }));
          }
        }}
      />
    </>
  );
}

function PlanForm({ existing, onClose }: { existing: Plan | null; onClose: () => void }) {
  const t = useT();
  const toast = useToast();
  const savePlan = useSavePlan();

  const [form, setForm] = useState<Omit<PlanUpsert, "price_micro_usdt">>(
    existing
      ? {
          name: existing.name,
          days: existing.days,
          gb: existing.gb,
          device_limit: existing.device_limit,
          sort_order: existing.sort_order,
          enabled: existing.enabled,
        }
      : { name: "", days: 30, gb: 50, device_limit: 1, sort_order: 0, enabled: true },
  );
  // Price stays a STRING until submit (no floats; fa digits normalized
  // inside usdtToMicro).
  const [price, setPrice] = useState(existing ? microToUsdt(existing.price_micro_usdt) : "");
  const priceMicro = usdtToMicro(price);
  const priceInvalid = price !== "" && priceMicro === null;

  const set = <K extends keyof typeof form>(k: K, v: (typeof form)[K]) => setForm((f) => ({ ...f, [k]: v }));

  async function submit() {
    if (priceMicro === null || priceMicro <= 0) return;
    try {
      await savePlan.mutateAsync({ id: existing?.id, body: { ...form, price_micro_usdt: priceMicro } });
      onClose();
    } catch (err) {
      toast("error", t("common.error", { msg: err instanceof Error ? err.message : String(err) }));
    }
  }

  return (
    <Modal open title={existing ? t("plans.form_title_edit") : t("plans.form_title_add")} onClose={onClose}>
      <div className="flex flex-col gap-3">
        <TextField label={t("plans.name")} value={form.name} onChange={(v) => set("name", v)} />
        <NumField label={t("plans.days")} value={form.days} onChange={(v) => set("days", v)} />
        <NumField label={t("plans.gb")} value={form.gb} onChange={(v) => set("gb", v)} />
        <NumField label={t("plans.device_limit")} value={form.device_limit} onChange={(v) => set("device_limit", v)} min={1} />
        <Field label={t("plans.price")} error={priceInvalid ? t("plans.price_invalid") : undefined}>
          {(id) => (
            <input
              id={id}
              inputMode="decimal"
              dir="ltr"
              className={["xs-input", "xs-input--mono", priceInvalid ? "xs-input--invalid" : ""].filter(Boolean).join(" ")}
              value={price}
              onChange={(e) => setPrice(e.target.value)}
              placeholder="2.5"
            />
          )}
        </Field>
        <NumField label={t("networks.sort_order")} value={form.sort_order} onChange={(v) => set("sort_order", v)} />
        <Toggle label={t("common.enabled")} checked={form.enabled} onChange={(v) => set("enabled", v)} />
      </div>
      <footer className="xs-dialog__footer" style={{ paddingInline: 0, paddingBottom: 0 }}>
        <Button variant="ghost" onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button variant="primary" onClick={submit} disabled={savePlan.isPending || !form.name || priceMicro === null || priceMicro <= 0}>
          {t("common.save")}
        </Button>
      </footer>
    </Modal>
  );
}
