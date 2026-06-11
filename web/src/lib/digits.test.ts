import { describe, expect, it } from "vitest";
import { normalizeDigits } from "./digits";

describe("normalizeDigits", () => {
  it("maps Persian digits", () => {
    expect(normalizeDigits("۰۱۲۳۴۵۶۷۸۹")).toBe("0123456789");
  });
  it("maps Arabic-Indic digits", () => {
    expect(normalizeDigits("٠١٢٣٤٥٦٧٨٩")).toBe("0123456789");
  });
  it("maps the Persian decimal separator", () => {
    expect(normalizeDigits("۲٫۵")).toBe("2.5");
  });
  it("leaves ASCII and other text alone", () => {
    expect(normalizeDigits("abc 12.5")).toBe("abc 12.5");
  });
});
