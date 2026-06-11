import { NavLink, Outlet, useNavigate } from "react-router";
import { useI18n, useT, type MsgKey } from "../i18n";
import { useLogout, useMe } from "../api/queries";
import { RestartBanner } from "./Banner";
import { GlobeIcon } from "./icons";
import { Spinner } from "./Spinner";

const navItems: { to: string; key: MsgKey }[] = [
  { to: "/", key: "nav.overview" },
  { to: "/settings", key: "nav.settings" },
  { to: "/networks", key: "nav.networks" },
  { to: "/plans", key: "nav.plans" },
  { to: "/users", key: "nav.users" },
  { to: "/orders", key: "nav.orders" },
  { to: "/configs", key: "nav.configs" },
];

export function Layout() {
  const t = useT();
  const { lang, setLang } = useI18n();
  const me = useMe(); // doubles as the fast auth probe — 401 bounces to /login
  const logout = useLogout();
  const navigate = useNavigate();

  if (me.isPending) {
    return (
      <div className="grid min-h-screen place-items-center">
        <Spinner className="size-6" />
      </div>
    );
  }

  return (
    <div className="flex min-h-screen">
      <aside className="flex w-56 shrink-0 flex-col border-e border-edge bg-panel/50">
        <div className="px-4 py-5 text-lg font-bold text-accent" dir="ltr">
          {t("app.title")}
        </div>
        <nav className="flex flex-1 flex-col gap-1 px-2">
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === "/"}
              className={({ isActive }) =>
                `rounded-md px-3 py-2 text-sm transition-colors ${
                  isActive ? "bg-accent/15 font-bold text-accent" : "text-ink-dim hover:bg-panel hover:text-ink"
                }`
              }
            >
              {t(item.key)}
            </NavLink>
          ))}
        </nav>
        <div className="flex flex-col gap-2 border-t border-edge p-3 text-sm">
          <button
            type="button"
            onClick={() => setLang(lang === "fa" ? "en" : "fa")}
            className="flex items-center gap-2 rounded-md px-2 py-1.5 text-ink-dim hover:text-ink"
          >
            <GlobeIcon />
            <span dir="ltr">{lang === "fa" ? "English" : "فارسی"}</span>
          </button>
          <button
            type="button"
            onClick={async () => {
              await logout.mutateAsync().catch(() => {});
              void navigate("/login");
            }}
            className="rounded-md px-2 py-1.5 text-start text-ink-dim hover:text-bad"
          >
            {t("nav.logout")}
            {me.data?.username ? <span className="text-xs text-ink-dim/70"> — {me.data.username}</span> : null}
          </button>
        </div>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <RestartBanner />
        <main className="flex-1 p-6">
          <Outlet />
        </main>
      </div>
    </div>
  );
}

export function PageTitle({ children }: { children: React.ReactNode }) {
  return <h1 className="mb-5 text-xl font-bold">{children}</h1>;
}
