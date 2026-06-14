import type { HTMLAttributes, ReactNode } from "react";

interface CardProps extends Omit<HTMLAttributes<HTMLElement>, "title"> {
  title?: ReactNode;
  actions?: ReactNode;
  /** flush body (tables bleed to the card edge) */
  flush?: boolean;
  children: ReactNode;
}

// Card — the console's panel surface: optional header with title +
// actions, then body.
export function Card({ title, actions, flush = false, className = "", children, ...rest }: CardProps) {
  return (
    <section className={["xs-card", className].filter(Boolean).join(" ")} {...rest}>
      {title || actions ? (
        <header className="xs-card__header">
          {title ? <h3 className="xs-card__title">{title}</h3> : <span />}
          {actions ? <div className="flex items-center gap-2">{actions}</div> : null}
        </header>
      ) : null}
      <div className={["xs-card__body", flush ? "xs-card__body--flush" : ""].filter(Boolean).join(" ")}>{children}</div>
    </section>
  );
}
