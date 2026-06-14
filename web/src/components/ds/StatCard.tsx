import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon";

interface StatCardProps {
  label: string;
  value: ReactNode;
  unit?: string;
  icon?: IconName;
  /** teal value — revenue / "good" KPIs */
  accent?: boolean;
  /** optional footer line (real data only — no fabricated deltas) */
  foot?: ReactNode;
}

// StatCard — a KPI tile: eyebrow label, big tabular number (optionally
// accent-teal), unit, an icon, and an optional footer.
export function StatCard({ label, value, unit, icon, accent = false, foot }: StatCardProps) {
  return (
    <div className="xs-stat">
      <div className="xs-stat__head">
        <span className="xs-stat__label">{label}</span>
        {icon ? (
          <span className="xs-stat__icon">
            <Icon name={icon} size={18} />
          </span>
        ) : null}
      </div>
      <div className={["xs-stat__value", accent ? "xs-stat__value--accent" : ""].filter(Boolean).join(" ")} dir="ltr">
        {value}
        {unit ? <span className="xs-stat__unit">{unit}</span> : null}
      </div>
      {foot ? <div className="xs-stat__foot">{foot}</div> : null}
    </div>
  );
}
