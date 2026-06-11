import type { Lang } from "../i18n";

// Dates localize per language — fa gets the native Jalali calendar
// with LATIN digits (operators cross-reference explorers/exchanges
// that use ASCII; Persian-digit copy/paste corrupts payment tooling).
const formatters: Record<Lang, Intl.DateTimeFormat> = {
  fa: new Intl.DateTimeFormat("fa-IR-u-nu-latn", { dateStyle: "short", timeStyle: "short" }),
  en: new Intl.DateTimeFormat("en-GB", { dateStyle: "short", timeStyle: "short" }),
};

// formatDate accepts an RFC3339 string (Go time.Time JSON) or a
// ms-epoch number (configs.expiry_time). Returns "" for empty input;
// callers render 0 / null with their own "never" label.
export function formatDate(v: string | number | null | undefined, lang: Lang): string {
  if (v === null || v === undefined || v === "" || v === 0) return "";
  const d = typeof v === "number" ? new Date(v) : new Date(v);
  if (Number.isNaN(d.getTime())) return "";
  return formatters[lang].format(d);
}

// truncateMiddle shortens hashes/wallets in JS (not CSS ellipsis — the
// ellipsis side flips in RTL and bidi mangles mixed runs).
export function truncateMiddle(s: string, keep = 8): string {
  if (s.length <= keep * 2 + 1) return s;
  return `${s.slice(0, keep)}…${s.slice(-keep)}`;
}
