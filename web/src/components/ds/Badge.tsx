import type { HTMLAttributes, ReactNode } from "react";

export type BadgeTone = "neutral" | "ok" | "warn" | "bad" | "info" | "accent";

interface BadgeProps extends HTMLAttributes<HTMLSpanElement> {
  tone?: BadgeTone;
  dot?: boolean;
  children: ReactNode;
}

// Badge — small pill for tags, counts, and labels. Tones map onto the
// four-hue semantic palette (+ accent and neutral).
export function Badge({ tone = "neutral", dot = false, className = "", children, ...rest }: BadgeProps) {
  const cls = ["xs-badge", tone !== "neutral" ? `xs-badge--${tone}` : "", className].filter(Boolean).join(" ");
  return (
    <span className={cls} {...rest}>
      {dot ? <span className="xs-badge__dot" /> : null}
      {children}
    </span>
  );
}
