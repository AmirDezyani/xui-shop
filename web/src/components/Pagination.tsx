import { useT } from "../i18n";
import { GhostButton } from "./fields";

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
    <div className="flex items-center justify-between gap-3 text-sm text-ink-dim">
      <span>{t("common.page_of", { page, pages })}</span>
      <div className="flex gap-2">
        <GhostButton disabled={page <= 1} onClick={() => onPage(page - 1)}>
          {t("common.prev")}
        </GhostButton>
        <GhostButton disabled={page >= pages} onClick={() => onPage(page + 1)}>
          {t("common.next")}
        </GhostButton>
      </div>
    </div>
  );
}
