import type { ButtonHTMLAttributes, ReactNode } from "react";
import { Icon, type IconName } from "./Icon";

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: "primary" | "secondary" | "ghost" | "danger";
  size?: "sm" | "md" | "lg";
  icon?: IconName;
  iconEnd?: IconName;
  block?: boolean;
  children?: ReactNode;
}

// Button — the console's primary action element. Sentence-case labels,
// teal primary with a soft glow; secondary, ghost, and danger variants.
export function Button({
  variant = "secondary",
  size = "md",
  icon,
  iconEnd,
  block = false,
  className = "",
  children,
  type = "button",
  ...rest
}: ButtonProps) {
  const cls = [
    "xs-btn",
    `xs-btn--${variant}`,
    size !== "md" ? `xs-btn--${size}` : "",
    block ? "xs-btn--block" : "",
    className,
  ]
    .filter(Boolean)
    .join(" ");
  const iconSize = size === "sm" ? 14 : 16;
  return (
    <button type={type} className={cls} {...rest}>
      {icon ? <Icon name={icon} size={iconSize} /> : null}
      {children ? <span>{children}</span> : null}
      {iconEnd ? <Icon name={iconEnd} size={iconSize} /> : null}
    </button>
  );
}
