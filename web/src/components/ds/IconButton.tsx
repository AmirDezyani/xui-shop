import type { ButtonHTMLAttributes } from "react";
import { Icon, type IconName } from "./Icon";

interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  icon: IconName;
  /** accessible name (aria-label + title) */
  label: string;
  bordered?: boolean;
  size?: number;
  /** extra classes on the ICON (e.g. rtl:-scale-x-100 / rotation) */
  iconClassName?: string;
}

// IconButton — square, icon-only control for table row actions and toolbars.
export function IconButton({ icon, bordered = false, label, size = 16, className = "", iconClassName = "", type = "button", ...rest }: IconButtonProps) {
  const cls = ["xs-iconbtn", bordered ? "xs-iconbtn--bordered" : "", className].filter(Boolean).join(" ");
  return (
    <button type={type} className={cls} aria-label={label} title={label} {...rest}>
      <Icon name={icon} size={size} className={iconClassName} />
    </button>
  );
}
