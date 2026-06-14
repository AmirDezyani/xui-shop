// Payment networks — one kit-netcard per chain (the design replaces
// the old table). Enable toggle, per-row Test with inline result, and
// the wrong-network warning stay fully functional.
import { useMemo, useState } from "react";
import { ApiError } from "../api/client";
import { useDeleteNetwork, useNetworkCodes, useNetworks, useSaveNetwork, useTestNetwork } from "../api/queries";
import type { Network, NetworkUpsert } from "../api/types";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { CopyValue } from "../components/CopyValue";
import { Badge, type BadgeTone } from "../components/ds/Badge";
import { Button } from "../components/ds/Button";
import { Card } from "../components/ds/Card";
import { Icon } from "../components/ds/Icon";
import { Switch } from "../components/ds/Switch";
import { NumField, SecretField, SelectField, TextField, Toggle } from "../components/fields";
import { Modal } from "../components/Modal";
import { Spinner } from "../components/Spinner";
import { useToast } from "../components/Toast";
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

const CHIP_TONE: Record<string, BadgeTone> = { TRC20: "ok", BEP20: "warn" };
const CHIP_TEXT: Record<string, string> = { TRC20: "TRX", BEP20: "BSC" };

type TestState = "pending" | { ok: boolean; detail: string };

function NetCard({
  n,
  test,
  onTest,
  onToggle,
  onEdit,
  onDelete,
}: {
  n: Network;
  test: TestState | undefined;
  onTest: () => void;
  onToggle: (v: boolean) => void;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const t = useT();
  const tone = CHIP_TONE[n.code] ?? "neutral";
  const chipVars: Record<BadgeTone, { bg: string; fg: string; bd: string }> = {
    ok: { bg: "var(--ok-soft)", fg: "var(--ok-text)", bd: "var(--ok-border)" },
    warn: { bg: "var(--warn-soft)", fg: "var(--warn-text)", bd: "var(--warn-border)" },
    bad: { bg: "var(--bad-soft)", fg: "var(--bad-text)", bd: "var(--bad-border)" },
    info: { bg: "var(--info-soft)", fg: "var(--info-text)", bd: "var(--info-border)" },
    accent: { bg: "var(--accent-soft)", fg: "var(--accent-text)", bd: "var(--ok-border)" },
    neutral: { bg: "var(--neutral-soft)", fg: "var(--neutral-text)", bd: "var(--neutral-border)" },
  };
  const chip = chipVars[tone];

  return (
    <Card>
      <div className="kit-netcard">
        <div className="kit-between flex-wrap gap-3">
          <div className="kit-netcard__head">
            <div className="kit-netcard__chip" style={{ background: chip.bg, color: chip.fg, border: `1px solid ${chip.bd}` }} dir="ltr">
              {CHIP_TEXT[n.code] ?? n.code.slice(0, 3)}
            </div>
            <div>
              <div style={{ fontWeight: 700, color: "var(--text-strong)", fontSize: "var(--text-h3)" }}>{n.display_name}</div>
              <div className="kit-faint" dir="ltr">
                {n.asset} · {n.decimals} decimals
              </div>
            </div>
          </div>
          <div className="kit-row flex-wrap">
            <Switch checked={n.enabled} onChange={onToggle} label={n.enabled ? t("common.enabled") : t("common.disabled")} />
            <Button variant="secondary" size="sm" icon="zap" onClick={onTest} disabled={test === "pending"}>
              {test === "pending" ? t("common.testing") : t("common.test")}
            </Button>
            {test && test !== "pending" ? (
              test.ok ? (
                <Badge tone="ok" dot>
                  {t("networks.test_ok")}
                </Badge>
              ) : (
                <span className="xs-field__error" dir="ltr">
                  {test.detail}
                </span>
              )
            ) : null}
            <Button variant="ghost" size="sm" icon="edit" onClick={onEdit}>
              {t("common.edit")}
            </Button>
            <Button variant="danger" size="sm" icon="trash" onClick={onDelete}>
              {t("common.delete")}
            </Button>
          </div>
        </div>

        <div className="kit-kv">
          <span className="kit-kv__k">{t("networks.wallet")}</span>
          {n.wallet_address ? (
            <CopyValue value={n.wallet_address} display={truncateMiddle(n.wallet_address, 14)} truncate style={{ maxWidth: 420 }} />
          ) : (
            <span className="kit-faint">—</span>
          )}
        </div>

        <div className="kit-netgrid">
          <div className="kit-kv">
            <span className="kit-kv__k">{t("networks.confirmations")}</span>
            <span className="kit-kv__v mono" dir="ltr">
              {n.required_confs}
            </span>
          </div>
          <div className="kit-kv">
            <span className="kit-kv__k">{t("networks.poll_interval")}</span>
            <span className="kit-kv__v mono" dir="ltr">
              {n.poll_seconds}s
            </span>
          </div>
          <div className="kit-kv">
            <span className="kit-kv__k">{t("networks.api_key")}</span>
            <span className="kit-kv__v">
              {n.api_key_set ? (
                <Badge tone="ok" dot>
                  {t("networks.key_set")}
                </Badge>
              ) : (
                <Badge tone="warn">{t("networks.key_unset")}</Badge>
              )}
            </span>
          </div>
          <div className="kit-kv">
            <span className="kit-kv__k">{t("networks.kv_contract")}</span>
            <span className="kit-kv__v mono" dir="ltr" title={n.contract_address}>
              {truncateMiddle(n.contract_address, 6)}
            </span>
          </div>
        </div>

        <div
          className="flex items-center gap-2"
          style={{
            background: "var(--bad-soft)",
            border: "1px solid var(--bad-border)",
            borderRadius: "var(--radius-md)",
            padding: "var(--space-2) var(--space-3)",
            color: "var(--bad-text)",
            fontSize: "var(--text-xs)",
          }}
        >
          <Icon name="alert-triangle" size={14} />
          <span>{t("networks.wallet_warning", { code: n.code })}</span>
        </div>
      </div>
    </Card>
  );
}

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
  const [testState, setTestState] = useState<Record<number, TestState>>({});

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

  return (
    <div className="kit-stack">
      <div className="kit-between flex-wrap gap-3">
        <p className="kit-muted m-0">{t("networks.subtitle")}</p>
        <div className="kit-row">
          {addableCodes.length === 0 && codes.isSuccess && <span className="kit-faint">{t("networks.all_supported_added")}</span>}
          <Button variant="primary" icon="plus" onClick={() => setAdding(true)} disabled={addableCodes.length === 0}>
            {t("networks.add")}
          </Button>
        </div>
      </div>

      {networks.isPending && (
        <div className="grid place-items-center py-20">
          <Spinner large />
        </div>
      )}
      {rows.map((n) => (
        <NetCard
          key={n.id}
          n={n}
          test={testState[n.id]}
          onTest={() => void runTest(n)}
          onToggle={(v) => void toggleEnabled(n, v)}
          onEdit={() => setEditing(n)}
          onDelete={() => setDeleting(n)}
        />
      ))}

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
        danger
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

function NetworkForm({ existing, addableCodes, onClose }: { existing: Network | null; addableCodes: string[]; onClose: () => void }) {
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

  const set = <K extends keyof NetworkUpsert>(k: K, v: NetworkUpsert[K]) => setForm((f) => ({ ...f, [k]: v }));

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
      <div className="flex max-h-[60vh] flex-col gap-3 overflow-y-auto pe-1">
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
          setPlaceholder={existing?.api_key_hint ? `…${existing.api_key_hint} — ${t("common.secret_set")}` : t("common.secret_set")}
          unsetPlaceholder={t("common.secret_unset")}
        />
        <NumField label={t("networks.poll_seconds")} value={form.poll_seconds} onChange={(v) => set("poll_seconds", v)} min={5} />
        <NumField label={t("networks.sort_order")} value={form.sort_order} onChange={(v) => set("sort_order", v)} />
        <Toggle label={t("common.enabled")} checked={form.enabled} onChange={(v) => set("enabled", v)} />
        {existing && <p className="kit-faint m-0">{t("networks.save_first")}</p>}
      </div>
      <footer className="xs-dialog__footer" style={{ paddingInline: 0, paddingBottom: 0 }}>
        <Button variant="ghost" onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button variant="primary" onClick={submit} disabled={saveNetwork.isPending || !form.display_name || !form.contract_address}>
          {t("common.save")}
        </Button>
      </footer>
    </Modal>
  );
}
