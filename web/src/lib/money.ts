// Micro-USDT (1 USDT = 1_000_000) <-> display string, in pure
// integer/string math — never floats. The API speaks int64 micro-USDT
// as JSON numbers; realistic prices sit far below 2^53, so `number`
// is safe (documented project-wide contract).
import { normalizeDigits } from "./digits";

export const MICRO = 1_000_000;

// microToUsdt renders 1_500_000 -> "1.5", 2_500_004 -> "2.500004",
// 999 -> "0.000999". Trailing zeros trimmed; whole numbers bare.
export function microToUsdt(micro: number): string {
  const sign = micro < 0 ? "-" : "";
  const abs = Math.abs(micro);
  const whole = Math.trunc(abs / MICRO);
  const frac = abs % MICRO;
  if (frac === 0) return sign + String(whole);
  const fracStr = String(frac).padStart(6, "0").replace(/0+$/, "");
  return `${sign}${whole}.${fracStr}`;
}

// usdtToMicro parses operator input ("2.5", "۲٫۵", "10") into
// micro-USDT. Returns null for anything invalid: empty, >6 decimals,
// non-digits, negative.
export function usdtToMicro(input: string): number | null {
  const s = normalizeDigits(input.trim());
  if (s === "" || !/^\d+(\.\d*)?$/.test(s)) return null;
  const [wholeStr, fracStr = ""] = s.split(".");
  if (fracStr.length > 6) return null;
  const whole = Number(wholeStr);
  const frac = Number(fracStr.padEnd(6, "0") || "0");
  if (!Number.isSafeInteger(whole * MICRO + frac)) return null;
  return whole * MICRO + frac;
}
