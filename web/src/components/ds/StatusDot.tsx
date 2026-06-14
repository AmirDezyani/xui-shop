import type { ReactNode } from "react";

export type DotState = "running" | "not_configured" | "disabled" | "error" | "ok" | "warn" | "bad";

const STATE_COLOR: Record<DotState, string> = {
  running: "var(--ok)",
  not_configured: "var(--warn)",
  disabled: "var(--text-ghost)",
  error: "var(--bad)",
  ok: "var(--ok)",
  warn: "var(--warn)",
  bad: "var(--bad)",
};

interface StatusDotProps {
  state?: DotState;
  label?: ReactNode;
  /** defaults to pulsing only for "running"/"ok" */
  pulse?: boolean;
  className?: string;
}

// StatusDot — a small LED + label for live subsystem state.
export function StatusDot({ state = "running", label, pulse, className = "" }: StatusDotProps) {
  const color = STATE_COLOR[state] ?? "var(--text-ghost)";
  const shouldPulse = pulse ?? (state === "running" || state === "ok");
  return (
    <span className={["xs-statusdot", className].filter(Boolean).join(" ")}>
      <span
        className={["xs-statusdot__led", shouldPulse ? "xs-statusdot__led--pulse" : ""].filter(Boolean).join(" ")}
        style={{ background: color }}
      />
      {label ? <span>{label}</span> : null}
    </span>
  );
}
