import { useMemo, useState } from "react";
import { ApiError } from "../api/client";
import {
  useDeleteNetwork,
  useNetworkCodes,
  useNetworks,
  useSaveNetwork,
  useTestNetwork,
} from "../api/queries";
import type { Network, NetworkUpsert } from "../api/types";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { DataTable, LTRCell, type Column } from "../components/DataTable";
import {
  GhostButton,
  NumField,
  PrimaryButton,
  SecretField,
  SelectField,
  TextField,
  Toggle,
} from "../components/fields";
import { PageTitle } from "../components/Layout";
import { Modal } from "../components/Modal";
import { useToast } from "../components/Toast";
import { CopyButton } from "../components/CopyButton";
import { useT } from "../i18n";
import { truncateMiddle } from "../lib/format";

const emptyForm: NetworkUpsert = {
  code: "",
  display_name: "",
  asset: "USDT",
  wallet_address: "",
  contract_address: "",
  decimals: 6,
  required_confs: 19,
  rpc_url: "",
  poll_seconds: 20,
  enabled: false,
  sort_order: 0,
  api_key: "",
};

export function Networks() {
  const t = useT();
  const toast = useToast();
  const networks = useNetworks();
  const codes = useNetworkCodes();
  const saveNetwork = useSaveNetwork();
  const deleteNetwork = useDeleteNetwork();
  const testNetwork = useTestNetwork();

  const [editing, setEditing] = useState<Network | null>(null);
  const [adding, setAdding] = useState(false);
  const [deleting, setDeleting] = useState<Network | null>(null);
  const [testState, setTestState] = useState<Record<number, { ok: boolean; detail: string } | "pending">>({});

  const rows = networks.data ?? [];
  const addableCodes = useMemo(() => {
    const existing = new Set(rows.map((n) => n.code));
    return (codes.data?.codes ?? []).filter((c) => !existing.has(c));
  }, [rows, codes.data]);

  async function runTest(n: Network) {
    setTestState((s) => ({ ...s, [n.id]: "pending" }));
    try {
      const res = await testNetwork.mutateAsync(n.id);
      setTestState((s) => ({ ...s, [n.id]: { ok: res.ok, detail: res.detail ?? "" } }));
    } catch (err) {
      setTestState((s) => ({ ...s, [n.id]: { ok: false, detail: err instanceof Error ? err.message : "?" } }));
    }
  }

  async function toggleEnabled(n: Network, enabled: boolean) {
    try {
      await saveNetwork.mutateAsync({
        id: n.id,
        body: {
          code: n.code,
          display_name: n.display_name,
          asset: n.asset,
          wallet_address: n.wallet_address,
          contract_address: n.contract_address,
          decimals: n.decimals,
          required_confs: n.required_confs,
          rpc_url: n.rpc_url,
          poll_seconds: n.poll_seconds,
          enabled,
          sort_order: n.sort_order,
          api_key: "",
        },
      });
    } catch (err) {
      toast("error", t("common.error", { msg: err instanceof Error ? err.message : String(err) }));
    }
  }

  const columns: Column<Network>[] = [
    { key: "code", header: t("networks.col_code"), render: (n) => <LTRCell>{n.code}</LTRCell> },
    { key: "name", header: t("networks.col_name"), render: (n) => n.display_name },
    {
      key: "wallet",
      header: t("networks.col_wallet"),
      render: (n) =>
        n.wallet_address ? (
          <span className="inline-flex items-center gap-1.5">
            <LTRCell>{truncateMiddle(n.wallet_address)}</LTRCell>
            <CopyButton text={n.wallet_address} />
          </span>
        ) : (
          <span className="text-ink-dim">—</span>
        ),
    },
    { key: "confs", header: t("networks.col_confs"), render: (n) => <LTRCell>{n.required_confs}</LTRCell> },
    { key: "poll", header: t("networks.col_poll"), render: (n) => <LTRCell>{n.poll_seconds}</LTRCell> },
    {
      key: "enabled",
      header: t("networks.col_enabled"),
      render: (n) => (
        <Toggle label="" checked={n.enabled} onChange={(v) => void toggleEnabled(n, v)} />
      ),
    },
    {
      key: "actions",
      header: t("networks.col_actions"),
      render: (n) => {
        const ts = testState[n.id];
        return (
          <div className="flex items-center gap-2">
            <GhostButton onClick={() => void runTest(n)} disabled={ts === "pending"}>
              {ts === "pending" ? t("common.testing") : t("common.test")}
            </GhostButton>
            {ts && ts !== "pending" && (
              <span className={`text-xs ${ts.ok ? "text-ok" : "text-bad"}`} dir="ltr">
                {ts.ok ? t("networks.test_ok") : ts.detail}
              </span>
            )}
            <GhostButton onClick={() => setEditing(n)}>{t("common.edit")}</GhostButton>
            <GhostButton danger onClick={() => setDeleting(n)}>
              {t("common.delete")}
            </GhostButton>
          </div>
        );
      },
    },
  ];

  return (
    <div>
      <div className="mb-5 flex items-center justify-between">
        <PageTitle>{t("networks.title")}</PageTitle>
        <div className="flex items-center gap-3">
          {addableCodes.length === 0 && codes.isSuccess && (
            <span className="text-xs text-ink-dim">{t("networks.all_supported_added")}</span>
          )}
          <PrimaryButton onClick={() => setAdding(true)} disabled={addableCodes.length === 0}>
            {t("networks.add")}
          </PrimaryButton>
        </div>
      </div>

      <DataTable columns={columns} rows={rows} rowKey={(n) => n.id} loading={networks.isPending} />

      {(adding || editing) && (
        <NetworkForm
          existing={editing}
          addableCodes={addableCodes}
          onClose={() => {
            setAdding(false);
            setEditing(null);
          }}
        />
      )}

      <ConfirmDialog
        open={deleting !== null}
        title={t("common.delete")}
        message={t("networks.delete_confirm", { code: deleting?.code ?? "" })}
        busy={deleteNetwork.isPending}
        onCancel={() => setDeleting(null)}
        onConfirm={async () => {
          if (!deleting) return;
          try {
            await deleteNetwork.mutateAsync(deleting.id);
            setDeleting(null);
          } catch (err) {
            setDeleting(null);
            const msg = err instanceof ApiError ? err.message : String(err);
            toast("error", t("common.error", { msg }));
          }
        }}
      />
    </div>
  );
}

function NetworkForm({
  existing,
  addableCodes,
  onClose,
}: {
  existing: Network | null;
  addableCodes: string[];
  onClose: () => void;
}) {
  const t = useT();
  const toast = useToast();
  const saveNetwork = useSaveNetwork();
  const [form, setForm] = useState<NetworkUpsert>(
    existing
      ? {
          code: existing.code,
          display_name: existing.display_name,
          asset: existing.asset,
          wallet_address: existing.wallet_address,
          contract_address: existing.contract_address,
          decimals: existing.decimals,
          required_confs: existing.required_confs,
          rpc_url: existing.rpc_url,
          poll_seconds: existing.poll_seconds,
          enabled: existing.enabled,
          sort_order: existing.sort_order,
          api_key: "",
        }
      : { ...emptyForm, code: addableCodes[0] ?? "" },
  );

  const set = <K extends keyof NetworkUpsert>(k: K, v: NetworkUpsert[K]) =>
    setForm((f) => ({ ...f, [k]: v }));

  async function submit() {
    try {
      await saveNetwork.mutateAsync({ id: existing?.id, body: form });
      onClose();
    } catch (err) {
      toast("error", t("common.error", { msg: err instanceof Error ? err.message : String(err) }));
    }
  }

  const codeForWarning = existing?.code ?? form.code;

  return (
    <Modal
      open
      title={existing ? t("networks.form_title_edit", { code: existing.code }) : t("networks.form_title_add")}
      onClose={onClose}
    >
      <div className="flex max-h-[70vh] flex-col gap-3 overflow-y-auto pe-1">
        {!existing && (
          <SelectField
            label={t("networks.col_code")}
            value={form.code}
            onChange={(v) => set("code", v)}
            options={addableCodes.map((c) => ({ value: c, label: c }))}
          />
        )}
        <TextField label={t("networks.display_name")} value={form.display_name} onChange={(v) => set("display_name", v)} />
        <TextField
          label={t("networks.wallet")}
          value={form.wallet_address}
          onChange={(v) => set("wallet_address", v)}
          ltr
          help={t("networks.wallet_warning", { code: codeForWarning })}
        />
        <TextField label={t("networks.contract")} value={form.contract_address} onChange={(v) => set("contract_address", v)} ltr />
        <NumField label={t("networks.decimals")} value={form.decimals} onChange={(v) => set("decimals", v)} min={1} />
        <NumField label={t("networks.required_confs")} value={form.required_confs} onChange={(v) => set("required_confs", v)} min={1} />
        <TextField label={t("networks.rpc_url")} value={form.rpc_url} onChange={(v) => set("rpc_url", v)} ltr />
        <SecretField
          label={t("networks.api_key")}
          value={form.api_key}
          onChange={(v) => set("api_key", v)}
          isSet={existing?.api_key_set ?? false}
          setPlaceholder={
            existing?.api_key_hint ? `…${existing.api_key_hint} — ${t("common.secret_set")}` : t("common.secret_set")
          }
          unsetPlaceholder={t("common.secret_unset")}
        />
        <NumField label={t("networks.poll_seconds")} value={form.poll_seconds} onChange={(v) => set("poll_seconds", v)} min={5} />
        <NumField label={t("networks.sort_order")} value={form.sort_order} onChange={(v) => set("sort_order", v)} />
        <Toggle label={t("common.enabled")} checked={form.enabled} onChange={(v) => set("enabled", v)} />
        {existing && <p className="text-xs text-ink-dim">{t("networks.save_first")}</p>}
      </div>
      <div className="flex justify-end gap-2">
        <GhostButton onClick={onClose}>{t("common.cancel")}</GhostButton>
        <PrimaryButton onClick={submit} disabled={saveNetwork.isPending || !form.display_name || !form.contract_address}>
          {t("common.save")}
        </PrimaryButton>
      </div>
    </Modal>
  );
}
