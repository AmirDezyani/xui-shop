import { Fragment, type ReactNode } from "react";
import { useT } from "../i18n";
import { Spinner } from "./Spinner";

export interface Column<T> {
  key: string;
  header: ReactNode;
  render: (row: T) => ReactNode;
  /** extra classes on the cell, e.g. "font-mono" */
  className?: string;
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

export function DataTable<T>({ columns, rows, rowKey, loading, renderExpanded, expandedKey }: DataTableProps<T>) {
  const t = useT();
  return (
    <div className="overflow-x-auto rounded-lg border border-edge">
      <table className="w-full border-collapse text-sm">
        <thead>
          <tr className="border-b border-edge bg-panel text-start">
            {columns.map((c) => (
              <th key={c.key} className="px-3 py-2 text-start font-bold text-ink-dim whitespace-nowrap">
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {loading && rows.length === 0 && (
            <tr>
              <td colSpan={columns.length} className="px-3 py-8 text-center text-ink-dim">
                <Spinner className="me-2" /> {t("common.loading")}
              </td>
            </tr>
          )}
          {!loading && rows.length === 0 && (
            <tr>
              <td colSpan={columns.length} className="px-3 py-8 text-center text-ink-dim">
                {t("common.empty")}
              </td>
            </tr>
          )}
          {rows.map((row) => {
            const key = rowKey(row);
            return (
              <Fragment key={key}>
                <tr className="border-b border-edge/50 last:border-0 hover:bg-panel/60">
                  {columns.map((c) => (
                    <td key={c.key} className={`px-3 py-2 align-middle ${c.className ?? ""}`}>
                      {c.render(row)}
                    </td>
                  ))}
                </tr>
                {renderExpanded && expandedKey === key && (
                  <tr className="border-b border-edge/50 bg-surface/60">
                    <td colSpan={columns.length} className="px-4 py-3">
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
// inside an RTL layout.
export function LTRCell({ children, mono = true }: { children: ReactNode; mono?: boolean }) {
  return (
    <span dir="ltr" className={`inline-block ${mono ? "font-mono text-xs" : ""}`}>
      {children}
    </span>
  );
}
