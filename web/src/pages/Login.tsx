import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router";
import { ApiError } from "../api/client";
import { useLogin } from "../api/queries";
import mark from "../assets/mark.svg";
import { Button } from "../components/ds/Button";
import { Icon } from "../components/ds/Icon";
import { useI18n, useT } from "../i18n";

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

  return (
    <div className="kit-login">
      <form className="kit-login__card relative" onSubmit={submit}>
        <button
          type="button"
          onClick={() => setLang(lang === "fa" ? "en" : "fa")}
          className="xs-iconbtn absolute top-3 end-3"
          title={lang === "fa" ? "English" : "فارسی"}
        >
          <Icon name="globe" size={16} />
        </button>

        <div className="kit-login__brand">
          <img src={mark} alt="" />
          <div className="kit-login__title">{t("login.title")}</div>
          <div className="kit-login__sub">{t("login.subtitle")}</div>
        </div>

        <div className="kit-stack" style={{ gap: "var(--space-4)" }}>
          <div className="xs-field">
            <label className="xs-field__label" htmlFor="login-user">
              {t("login.username")}
            </label>
            <input
              id="login-user"
              dir="ltr"
              className="xs-input xs-input--mono"
              value={username}
              autoComplete="username"
              autoFocus
              onChange={(e) => setUsername(e.target.value)}
            />
          </div>
          <div className="xs-field">
            <label className="xs-field__label" htmlFor="login-pass">
              {t("login.password")}
            </label>
            <input
              id="login-pass"
              dir="ltr"
              type="password"
              className="xs-input xs-input--mono"
              value={password}
              autoComplete="current-password"
              onChange={(e) => setPassword(e.target.value)}
            />
          </div>
          {error && <p className="xs-field__error m-0">{error}</p>}
          <Button variant="primary" block type="submit" disabled={login.isPending || !username || !password}>
            {t("login.submit")}
          </Button>
        </div>
      </form>
    </div>
  );
}
