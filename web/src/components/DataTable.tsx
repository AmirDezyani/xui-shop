import { Fragment, type ReactNode } from "react";
import { useT } from "../i18n";
import { Spinner } from "./Spinner";

export interface Column<T> {
  key: string;
  header: ReactNode;
  render: (row: T) => ReactNode;
  /** extra classes on the cell, e.g. "mono" */
  className?: string;
  align?: "start" | "end" | "center";
  width?: string;
}

interface DataTableProps<T> {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string | number;
  loading?: boolean;
  /** when set, rows render an expansion panel below themselves */
  renderExpanded?: (row: T) => ReactNode;
  expandedKey?: string | number | null;
}

// DataTable — the console's primary table (xs-table). Generic columns
// with optional cell renderers; flat i18n empty state; an optional
// per-row expansion panel (Users).
export function DataTable<T>({ columns, rows, rowKey, loading, renderExpanded, expandedKey }: DataTableProps<T>) {
  const t = useT();
  return (
    <div className="overflow-x-auto">
      <table className="xs-table">
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c.key} style={{ textAlign: c.align ?? "start", width: c.width }}>
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {loading && rows.length === 0 && (
            <tr>
              <td colSpan={columns.length} style={{ textAlign: "center", color: "var(--text-ghost)", padding: "var(--space-10)" }}>
                <Spinner className="me-2 align-middle" /> {t("common.loading")}
              </td>
            </tr>
          )}
          {!loading && rows.length === 0 && (
            <tr>
              <td colSpan={columns.length} style={{ textAlign: "center", color: "var(--text-ghost)", padding: "var(--space-10)" }}>
                {t("common.empty")}
              </td>
            </tr>
          )}
          {rows.map((row) => {
            const key = rowKey(row);
            return (
              <Fragment key={key}>
                <tr>
                  {columns.map((c) => (
                    <td key={c.key} className={c.className ?? ""} style={{ textAlign: c.align ?? "start" }}>
                      {c.render(row)}
                    </td>
                  ))}
                </tr>
                {renderExpanded && expandedKey === key && (
                  <tr style={{ background: "var(--bg-sunken)" }}>
                    <td colSpan={columns.length} style={{ padding: "var(--space-4) var(--space-5)" }}>
                      {renderExpanded(row)}
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

// LTRCell wraps numeric/hash/address content so bidi never reorders it
// inside an RTL layout. Mono by default (DS .mono = JetBrains, tabular).
export function LTRCell({ children, mono = true }: { children: ReactNode; mono?: boolean }) {
  return (
    <span dir="ltr" className={mono ? "mono inline-block text-xs" : "inline-block"}>
      {children}
    </span>
  );
}
