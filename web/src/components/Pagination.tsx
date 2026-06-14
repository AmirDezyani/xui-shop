import { useT } from "../i18n";
import { Button } from "./ds/Button";

interface PaginationProps {
  page: number;
  perPage: number;
  total: number;
  onPage: (p: number) => void;
}

export function Pagination({ page, perPage, total, onPage }: PaginationProps) {
  const t = useT();
  const pages = Math.max(1, Math.ceil(total / perPage));
  if (pages <= 1) return null;
  return (
    <div className="kit-between" style={{ marginTop: "var(--space-3)" }}>
      <span className="kit-faint">{t("common.page_of", { page, pages })}</span>
      <div className="kit-row" style={{ gap: "var(--space-2)" }}>
        <Button variant="secondary" size="sm" disabled={page <= 1} onClick={() => onPage(page - 1)}>
          {t("common.prev")}
        </Button>
        <Button variant="secondary" size="sm" disabled={page >= pages} onClick={() => onPage(page + 1)}>
          {t("common.next")}
        </Button>
      </div>
    </div>
  );
}
