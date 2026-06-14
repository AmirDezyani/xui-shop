// The kit shell: grouped sidebar, blur topbar with live system pulse,
// restart banner, content column. Persian default, full RTL.
import { NavLink, Outlet, useLocation, useNavigate } from "react-router";
import { useI18n, useT, type MsgKey } from "../i18n";
import { useLogout, useMe, useStats, useStatus } from "../api/queries";
import mark from "../assets/mark.svg";
import { RestartBanner } from "./Banner";
import { Icon, type IconName } from "./ds/Icon";
import { StatusDot, type DotState } from "./ds/StatusDot";
import { Spinner } from "./Spinner";

interface NavItem {
  to: string;
  key: MsgKey;
  icon: IconName;
}

const NAV_GROUPS: { label: MsgKey | null; items: NavItem[] }[] = [
  { label: null, items: [{ to: "/", key: "nav.overview", icon: "dashboard" }] },
  {
    label: "nav.group_catalog",
    items: [
      { to: "/plans", key: "nav.plans", icon: "wallet" },
      { to: "/networks", key: "nav.networks", icon: "link" },
    ],
  },
  {
    label: "nav.group_activity",
    items: [
      { to: "/orders", key: "nav.orders", icon: "receipt" },
      { to: "/configs", key: "nav.configs", icon: "shield-check" },
      { to: "/users", key: "nav.users", icon: "users" },
    ],
  },
  {
    label: "nav.group_system",
    items: [{ to: "/settings", key: "nav.settings", icon: "settings" }],
  },
];

// systemPulse condenses the subsystem board into one topbar LED:
// any error → bad, else any not-configured → warn, else running.
function systemPulse(subs: Record<string, { state: string }> | undefined): { state: DotState; key: MsgKey; n: number } {
  const states = Object.values(subs ?? {}).map((s) => s.state);
  const errors = states.filter((s) => s === "error").length;
  const warns = states.filter((s) => s === "not_configured").length;
  if (errors > 0) return { state: "error", key: "status.attention", n: errors };
  if (warns > 0) return { state: "not_configured", key: "status.attention", n: warns };
  return { state: "running", key: "status.all_running", n: 0 };
}

export function Layout() {
  const t = useT();
  const { lang, setLang } = useI18n();
  const me = useMe(); // doubles as the fast auth probe — 401 bounces to /login
  const logout = useLogout();
  const navigate = useNavigate();
  const location = useLocation();
  const stats = useStats();
  const status = useStatus();

  if (me.isPending) {
    return (
      <div className="grid min-h-screen place-items-center">
        <Spinner large />
      </div>
    );
  }

  const allItems = NAV_GROUPS.flatMap((g) => g.items);
  const current = allItems.find((i) => i.to === location.pathname) ?? allItems[0];
  const pending = stats.data?.orders_pending ?? 0;
  const pulse = systemPulse(status.data?.subsystems);

  return (
    <div className="kit">
      <aside className="kit-side">
        <div className="kit-brand">
          <img src={mark} alt="" />
          <span className="kit-brand__word" dir="ltr">
            xui<span className="d">-</span>seller
          </span>
        </div>
        <nav className="kit-nav">
          {NAV_GROUPS.map((g, gi) => (
            <div key={gi} className="contents">
              {g.label ? <div className="kit-navlabel">{t(g.label)}</div> : null}
              {g.items.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.to === "/"}
                  className={({ isActive }) => ["kit-navitem", isActive ? "kit-navitem--active" : ""].join(" ")}
                >
                  <Icon name={item.icon} size={18} />
                  <span>{t(item.key)}</span>
                  {item.to === "/orders" && pending > 0 ? (
                    <span className="kit-navitem__badge" dir="ltr">
                      {pending}
                    </span>
                  ) : null}
                </NavLink>
              ))}
            </div>
          ))}
        </nav>
        <div className="kit-side__foot">
          <button type="button" className="kit-navitem" onClick={() => setLang(lang === "fa" ? "en" : "fa")}>
            <Icon name="globe" size={18} />
            <span dir="ltr">{lang === "fa" ? "English" : "فارسی"}</span>
          </button>
          <button
            type="button"
            className="kit-navitem"
            style={{ color: "var(--text-faint)" }}
            onClick={async () => {
              await logout.mutateAsync().catch(() => {});
              void navigate("/login");
            }}
          >
            <Icon name="log-out" size={18} />
            <span>
              {t("nav.logout")}
              {me.data?.username ? <span className="kit-faint"> · {me.data.username}</span> : null}
            </span>
          </button>
        </div>
      </aside>

      <div className="kit-main">
        <RestartBanner />
        <header className="kit-topbar">
          <div className="kit-topbar__title">{t(current.key)}</div>
          <div className="kit-topbar__right">
            <StatusDot state={pulse.state} label={t(pulse.key, { n: pulse.n })} />
          </div>
        </header>
        <main className="kit-content">
          <Outlet />
        </main>
      </div>
    </div>
  );
}
