// Persian (۰-۹) and Arabic-Indic (٠-٩) digits — and the Persian
// decimal separator ٫ — normalized to ASCII so numeric input from fa
// keyboards parses. All numeric parsing in the app goes through this.
const FA_ZERO = "۰".charCodeAt(0);
const AR_ZERO = "٠".charCodeAt(0);

export function normalizeDigits(s: string): string {
  let out = "";
  for (const ch of s) {
    const c = ch.charCodeAt(0);
    if (c >= FA_ZERO && c <= FA_ZERO + 9) {
      out += String(c - FA_ZERO);
    } else if (c >= AR_ZERO && c <= AR_ZERO + 9) {
      out += String(c - AR_ZERO);
    } else if (ch === "٫") {
      out += ".";
    } else {
      out += ch;
    }
  }
  return out;
}
