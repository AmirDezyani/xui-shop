import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router";
import { ApiError } from "../api/client";
import { useLogin } from "../api/queries";
import { PrimaryButton } from "../components/fields";
import { useI18n, useT } from "../i18n";
import { GlobeIcon } from "../components/icons";

export function Login() {
  const t = useT();
  const { lang, setLang } = useI18n();
  const login = useLogin();
  const navigate = useNavigate();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      await login.mutateAsync({ username, password });
      void navigate("/");
    } catch (err) {
      if (err instanceof ApiError && err.status === 429) {
        setError(t("login.rate_limited", { seconds: err.retryAfterSec ?? 60 }));
      } else if (err instanceof ApiError && err.status === 401) {
        setError(t("login.invalid"));
      } else {
        setError(t("common.error", { msg: err instanceof Error ? err.message : String(err) }));
      }
    }
  }

  const inputCls =
    "rounded-md border border-edge bg-surface px-3 py-2 text-sm text-ink outline-none focus:border-accent font-mono";

  return (
    <div className="grid min-h-screen place-items-center p-4">
      <form onSubmit={submit} className="flex w-full max-w-sm flex-col gap-4 rounded-xl border border-edge bg-panel p-6">
        <div className="flex items-center justify-between">
          <h1 className="text-lg font-bold">{t("login.title")}</h1>
          <button
            type="button"
            onClick={() => setLang(lang === "fa" ? "en" : "fa")}
            className="flex items-center gap-1 text-sm text-ink-dim hover:text-ink"
          >
            <GlobeIcon />
            <span dir="ltr">{lang === "fa" ? "EN" : "فا"}</span>
          </button>
        </div>
        <label className="flex flex-col gap-1 text-sm text-ink-dim">
          {t("login.username")}
          <input dir="ltr" className={inputCls} value={username} onChange={(e) => setUsername(e.target.value)} autoFocus />
        </label>
        <label className="flex flex-col gap-1 text-sm text-ink-dim">
          {t("login.password")}
          <input dir="ltr" type="password" className={inputCls} value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        {error && <p className="text-sm text-bad">{error}</p>}
        <PrimaryButton type="submit" disabled={login.isPending || !username || !password}>
          {t("login.submit")}
        </PrimaryButton>
      </form>
    </div>
  );
}
