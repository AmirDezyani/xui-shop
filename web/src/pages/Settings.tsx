import { useState } from "react";
import { useChangePassword, useSaveSettings, useSettings, useTestXUI } from "../api/queries";
import type { InboundInfo, SettingsResponse, SettingsUpdate } from "../api/types";
import { Badge } from "../components/ds/Badge";
import { Button } from "../components/ds/Button";
import { Card } from "../components/ds/Card";
import { Field, NumField, SecretField, TextField, Toggle } from "../components/fields";
import { Spinner } from "../components/Spinner";
import { useToast } from "../components/Toast";
import { useT, type MsgKey } from "../i18n";

type SectionID = "bot" | "xui" | "sub" | "trial" | "pay" | "pwd";

const SECTIONS: { id: SectionID; key: MsgKey }[] = [
  { id: "bot", key: "settings.section_bot" },
  { id: "xui", key: "settings.section_xui" },
  { id: "sub", key: "settings.section_sub" },
  { id: "trial", key: "settings.section_trial" },
  { id: "pay", key: "settings.section_payment" },
  { id: "pwd", key: "settings.section_password" },
];

export function Settings() {
  const t = useT();
  const settings = useSettings();
  // Pill state lives OUTSIDE the keyed form: the form remounts on every
  // fresh server payload (post-save), and the operator must stay on the
  // section they were editing.
  const [section, setSection] = useState<SectionID>("bot");

  if (settings.isPending) {
    return (
      <div className="grid place-items-center py-20">
        <Spinner large />
      </div>
    );
  }
  if (settings.isError || !settings.data) {
    return <p className="xs-field__error">{t("common.error", { msg: settings.error?.message ?? "?" })}</p>;
  }

  return (
    <div className="kit-stack">
      <div className="kit-settings-nav">
        {SECTIONS.map((s) => (
          <button
            key={s.id}
            type="button"
            className={["kit-pill", section === s.id ? "kit-pill--active" : ""].join(" ")}
            onClick={() => setSection(s.id)}
          >
            {t(s.key)}
          </button>
        ))}
      </div>
      <SettingsForm key={settings.dataUpdatedAt} initial={settings.data} section={section} />
    </div>
  );
}

function SettingsForm({ initial, section }: { initial: SettingsResponse; section: SectionID }) {
  const t = useT();
  const toast = useToast();
  const save = useSaveSettings();
  const testXUI = useTestXUI();

  const [form, setForm] = useState<SettingsUpdate>({
    bot_username: initial.bot_username,
    xui_base_url: initial.xui_base_url,
    xui_username: initial.xui_username,
    xui_inbound_id: initial.xui_inbound_id,
    xui_sub_url: initial.xui_sub_url,
    xui_sub_path: initial.xui_sub_path,
    trial_enabled: initial.trial_enabled,
    trial_gb: initial.trial_gb,
    trial_days: initial.trial_days,
    trial_once_per_user: initial.trial_once_per_user,
    currency_label: initial.currency_label,
    payment_window_min: initial.payment_window_min,
    support_contact: initial.support_contact,
    admin_tg_id: initial.admin_tg_id,
    bot_token: "",
    xui_password: "",
  });
  const [inbounds, setInbounds] = useState<InboundInfo[] | null>(null);
  const [testDetail, setTestDetail] = useState("");

  const set = <K extends keyof SettingsUpdate>(k: K, v: SettingsUpdate[K]) => setForm((f) => ({ ...f, [k]: v }));

  async function runTest() {
    setTestDetail("");
    setInbounds(null);
    const res = await testXUI.mutateAsync({
      base_url: form.xui_base_url,
      username: form.xui_username,
      password: form.xui_password, // empty → server uses stored
    });
    if (res.ok) {
      setInbounds(res.inbounds ?? []);
    } else {
      setTestDetail(res.detail ?? "?");
    }
  }

  // Sections share ONE form state; any section's Save persists the
  // whole settings row (the API is a single PUT).
  async function submit() {
    try {
      await save.mutateAsync(form);
      toast("ok", t("common.saved"));
    } catch (err) {
      toast("error", t("common.error", { msg: err instanceof Error ? err.message : String(err) }));
    }
  }

  const saveButton = (
    <Button variant="primary" icon="check" onClick={submit} disabled={save.isPending}>
      {t("common.save")}
    </Button>
  );

  return (
    <div className="kit-stack">
      {section === "bot" && (
        <Card title={t("settings.section_bot")} actions={saveButton}>
          <div className="kit-form-grid">
            <SecretField
              label={t("settings.bot_token")}
              value={form.bot_token}
              onChange={(v) => set("bot_token", v)}
              isSet={initial.bot_token_set}
              setPlaceholder={
                initial.bot_token_hint ? `…${initial.bot_token_hint} — ${t("common.secret_set")}` : t("common.secret_set")
              }
              unsetPlaceholder={t("common.secret_unset")}
            />
            <TextField label={t("settings.bot_username")} value={form.bot_username} onChange={(v) => set("bot_username", v)} ltr />
            <TextField
              label={t("settings.support_contact")}
              value={form.support_contact}
              onChange={(v) => set("support_contact", v)}
              help={t("settings.support_contact_help")}
            />
            <NumField
              label={t("settings.admin_tg_id")}
              value={form.admin_tg_id}
              onChange={(v) => set("admin_tg_id", v)}
              help={t("settings.admin_tg_id_help")}
            />
          </div>
        </Card>
      )}

      {section === "xui" && (
        <Card
          title={t("settings.section_xui")}
          actions={
            <>
              <Button variant="secondary" icon="zap" onClick={runTest} disabled={testXUI.isPending || !form.xui_base_url || !form.xui_username}>
                {testXUI.isPending ? t("common.testing") : t("common.test")}
              </Button>
              {saveButton}
            </>
          }
        >
          <div className="kit-form-grid">
            <TextField
              label={t("settings.xui_base_url")}
              value={form.xui_base_url}
              onChange={(v) => set("xui_base_url", v)}
              ltr
              placeholder="https://panel.example.com:54321"
            />
            <TextField label={t("settings.xui_username")} value={form.xui_username} onChange={(v) => set("xui_username", v)} ltr />
            <SecretField
              label={t("settings.xui_password")}
              value={form.xui_password}
              onChange={(v) => set("xui_password", v)}
              isSet={initial.xui_password_set}
              setPlaceholder={t("common.secret_set")}
              unsetPlaceholder={t("common.secret_unset")}
            />
            {inbounds ? (
              <Field label={t("settings.xui_inbound")} help={t("settings.test_ok")}>
                {(id) => (
                  <select
                    id={id}
                    className="xs-select"
                    value={String(form.xui_inbound_id)}
                    onChange={(e) => set("xui_inbound_id", Number(e.target.value))}
                  >
                    <option value="0">—</option>
                    {inbounds.map((ib) => (
                      <option key={ib.id} value={String(ib.id)}>
                        {t("settings.inbound_option", { id: ib.id, remark: ib.remark || "-", protocol: ib.protocol, port: ib.port })}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
            ) : (
              <Field label={t("settings.xui_inbound")} error={testDetail ? testDetail : undefined}>
                {() => (
                  <p className="kit-muted m-0" dir={testDetail ? "ltr" : undefined}>
                    {testDetail || t("settings.press_test", { id: form.xui_inbound_id })}
                  </p>
                )}
              </Field>
            )}
          </div>
        </Card>
      )}

      {section === "sub" && (
        <Card title={t("settings.section_sub")} actions={saveButton}>
          <div className="kit-form-grid">
            <TextField
              label={t("settings.sub_url")}
              value={form.xui_sub_url}
              onChange={(v) => set("xui_sub_url", v)}
              ltr
              placeholder="https://example.com:2096"
              help={t("settings.sub_url_help")}
            />
            <TextField label={t("settings.sub_path")} value={form.xui_sub_path} onChange={(v) => set("xui_sub_path", v)} ltr />
          </div>
        </Card>
      )}

      {section === "trial" && (
        <Card title={t("settings.section_trial")} actions={saveButton}>
          <div className="kit-form-grid">
            <div className="flex flex-col justify-center gap-3">
              <Toggle label={t("settings.trial_enabled")} checked={form.trial_enabled} onChange={(v) => set("trial_enabled", v)} />
              <Toggle label={t("settings.trial_once")} checked={form.trial_once_per_user} onChange={(v) => set("trial_once_per_user", v)} />
            </div>
            <div />
            <NumField label={t("settings.trial_gb")} value={form.trial_gb} onChange={(v) => set("trial_gb", v)} />
            <NumField label={t("settings.trial_days")} value={form.trial_days} onChange={(v) => set("trial_days", v)} />
          </div>
        </Card>
      )}

      {section === "pay" && (
        <Card title={t("settings.section_payment")} actions={saveButton}>
          <div className="kit-form-grid">
            <NumField label={t("settings.payment_window")} value={form.payment_window_min} onChange={(v) => set("payment_window_min", v)} min={1} />
            <TextField label={t("settings.currency_label")} value={form.currency_label} onChange={(v) => set("currency_label", v)} ltr />
          </div>
          <p className="kit-faint flex items-center gap-2" style={{ marginTop: "var(--space-4)", marginBottom: 0 }}>
            <Badge tone="info">{t("settings.strict_matching")}</Badge>
            <span>{t("settings.strict_matching_note")}</span>
          </p>
        </Card>
      )}

      {section === "pwd" && <PasswordSection />}
    </div>
  );
}

function PasswordSection() {
  const t = useT();
  const toast = useToast();
  const change = useChangePassword();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");

  return (
    <Card
      title={t("settings.section_password")}
      actions={
        <Button
          variant="primary"
          icon="check"
          disabled={change.isPending || !current || next.length < 8}
          onClick={async () => {
            try {
              await change.mutateAsync({ current_password: current, new_password: next });
              setCurrent("");
              setNext("");
              toast("ok", t("settings.password_changed"));
            } catch (err) {
              toast("error", t("common.error", { msg: err instanceof Error ? err.message : String(err) }));
            }
          }}
        >
          {t("settings.change_password")}
        </Button>
      }
    >
      <div className="kit-form-grid">
        <TextField label={t("settings.current_password")} value={current} onChange={setCurrent} ltr type="password" />
        <div />
        <TextField label={t("settings.new_password")} value={next} onChange={setNext} ltr type="password" />
      </div>
    </Card>
  );
}
