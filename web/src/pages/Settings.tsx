import { useState, type ReactNode } from "react";
import { useChangePassword, useSaveSettings, useSettings, useTestXUI } from "../api/queries";
import type { InboundInfo, SettingsResponse, SettingsUpdate } from "../api/types";
import {
  Field,
  GhostButton,
  NumField,
  PrimaryButton,
  SecretField,
  TextField,
  Toggle,
} from "../components/fields";
import { PageTitle } from "../components/Layout";
import { Spinner } from "../components/Spinner";
import { useToast } from "../components/Toast";
import { useT } from "../i18n";

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="rounded-xl border border-edge bg-panel/40 p-5">
      <h2 className="mb-4 text-base font-bold">{title}</h2>
      <div className="flex flex-col gap-4">{children}</div>
    </section>
  );
}

export function Settings() {
  const t = useT();
  const settings = useSettings();

  if (settings.isPending) {
    return (
      <div className="grid place-items-center py-20">
        <Spinner className="size-6" />
      </div>
    );
  }
  if (settings.isError || !settings.data) {
    return <p className="text-bad">{t("common.error", { msg: settings.error?.message ?? "?" })}</p>;
  }
  // Remount on every fresh server payload → trivial form-state init.
  return <SettingsForm key={settings.dataUpdatedAt} initial={settings.data} />;
}

function SettingsForm({ initial }: { initial: SettingsResponse }) {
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

  const set = <K extends keyof SettingsUpdate>(k: K, v: SettingsUpdate[K]) =>
    setForm((f) => ({ ...f, [k]: v }));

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

  async function submit() {
    try {
      await save.mutateAsync(form);
      toast("ok", t("common.saved"));
    } catch (err) {
      toast("error", t("common.error", { msg: err instanceof Error ? err.message : String(err) }));
    }
  }

  return (
    <div className="max-w-2xl">
      <PageTitle>{t("settings.title")}</PageTitle>
      <div className="flex flex-col gap-5">
        <Section title={t("settings.section_bot")}>
          <SecretField
            label={t("settings.bot_token")}
            value={form.bot_token}
            onChange={(v) => set("bot_token", v)}
            isSet={initial.bot_token_set}
            setPlaceholder={
              initial.bot_token_hint
                ? `…${initial.bot_token_hint} — ${t("common.secret_set")}`
                : t("common.secret_set")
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
        </Section>

        <Section title={t("settings.section_xui")}>
          <TextField label={t("settings.xui_base_url")} value={form.xui_base_url} onChange={(v) => set("xui_base_url", v)} ltr placeholder="https://panel.example.com:54321" />
          <TextField label={t("settings.xui_username")} value={form.xui_username} onChange={(v) => set("xui_username", v)} ltr />
          <SecretField
            label={t("settings.xui_password")}
            value={form.xui_password}
            onChange={(v) => set("xui_password", v)}
            isSet={initial.xui_password_set}
            setPlaceholder={t("common.secret_set")}
            unsetPlaceholder={t("common.secret_unset")}
          />
          <div className="flex items-center gap-3">
            <GhostButton onClick={runTest} disabled={testXUI.isPending || !form.xui_base_url || !form.xui_username}>
              {testXUI.isPending ? t("common.testing") : t("common.test")}
            </GhostButton>
            {inbounds && <span className="text-sm text-ok">{t("settings.test_ok")}</span>}
            {testDetail && (
              <span className="text-sm text-bad" dir="ltr">
                {testDetail}
              </span>
            )}
          </div>
          {inbounds ? (
            <Field label={t("settings.xui_inbound")}>
              {(id) => (
                <select
                  id={id}
                  className="rounded-md border border-edge bg-surface px-3 py-2 text-sm outline-none focus:border-accent"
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
            <Field label={t("settings.xui_inbound")}>
              {() => <p className="text-sm text-ink-dim">{t("settings.press_test", { id: form.xui_inbound_id })}</p>}
            </Field>
          )}
        </Section>

        <Section title={t("settings.section_sub")}>
          <TextField
            label={t("settings.sub_url")}
            value={form.xui_sub_url}
            onChange={(v) => set("xui_sub_url", v)}
            ltr
            placeholder="https://example.com:2096"
            help={t("settings.sub_url_help")}
          />
          <TextField label={t("settings.sub_path")} value={form.xui_sub_path} onChange={(v) => set("xui_sub_path", v)} ltr />
        </Section>

        <Section title={t("settings.section_trial")}>
          <Toggle label={t("settings.trial_enabled")} checked={form.trial_enabled} onChange={(v) => set("trial_enabled", v)} />
          <NumField label={t("settings.trial_gb")} value={form.trial_gb} onChange={(v) => set("trial_gb", v)} />
          <NumField label={t("settings.trial_days")} value={form.trial_days} onChange={(v) => set("trial_days", v)} />
          <Toggle label={t("settings.trial_once")} checked={form.trial_once_per_user} onChange={(v) => set("trial_once_per_user", v)} />
        </Section>

        <Section title={t("settings.section_payment")}>
          <NumField label={t("settings.payment_window")} value={form.payment_window_min} onChange={(v) => set("payment_window_min", v)} min={1} />
          <TextField label={t("settings.currency_label")} value={form.currency_label} onChange={(v) => set("currency_label", v)} ltr />
        </Section>

        <div className="flex justify-end">
          <PrimaryButton onClick={submit} disabled={save.isPending}>
            {t("common.save")}
          </PrimaryButton>
        </div>

        <PasswordSection />
      </div>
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
    <Section title={t("settings.section_password")}>
      <TextField label={t("settings.current_password")} value={current} onChange={setCurrent} ltr type="password" />
      <TextField label={t("settings.new_password")} value={next} onChange={setNext} ltr type="password" />
      <div className="flex justify-end">
        <GhostButton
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
        </GhostButton>
      </div>
    </Section>
  );
}
