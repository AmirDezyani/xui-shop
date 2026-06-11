import { describe, expect, it } from "vitest";
import { microToUsdt, usdtToMicro } from "./money";

describe("microToUsdt", () => {
  it("renders whole numbers bare", () => {
    expect(microToUsdt(1_000_000)).toBe("1");
    expect(microToUsdt(0)).toBe("0");
    expect(microToUsdt(25_000_000)).toBe("25");
  });
  it("trims trailing zeros but keeps significant fractions", () => {
    expect(microToUsdt(1_500_000)).toBe("1.5");
    expect(microToUsdt(2_500_004)).toBe("2.500004");
    expect(microToUsdt(999)).toBe("0.000999");
  });
  it("handles negatives (display-only)", () => {
    expect(microToUsdt(-1_500_000)).toBe("-1.5");
  });
});

describe("usdtToMicro", () => {
  it("parses plain and fractional values", () => {
    expect(usdtToMicro("1")).toBe(1_000_000);
    expect(usdtToMicro("2.5")).toBe(2_500_000);
    expect(usdtToMicro("2.500004")).toBe(2_500_004);
    expect(usdtToMicro("0.000001")).toBe(1);
    expect(usdtToMicro("10.")).toBe(10_000_000);
  });
  it("normalizes Persian digits and separator", () => {
    expect(usdtToMicro("۲٫۵")).toBe(2_500_000);
    expect(usdtToMicro("۱۰")).toBe(10_000_000);
  });
  it("rejects garbage", () => {
    expect(usdtToMicro("")).toBeNull();
    expect(usdtToMicro("abc")).toBeNull();
    expect(usdtToMicro("-1")).toBeNull();
    expect(usdtToMicro("1.2345678")).toBeNull(); // >6 decimals
    expect(usdtToMicro("1,5")).toBeNull();
  });
  it("round-trips with microToUsdt", () => {
    for (const v of [1, 999, 1_000_000, 2_500_004, 123_456_789]) {
      expect(usdtToMicro(microToUsdt(v))).toBe(v);
    }
  });
});
