/*
 * Media display helper pins (naslo-6xx.6.1). Ticks are the wire's time
 * unit (100ns); the labels are compact and locale-free (product data
 * formatting, like the files app's size columns).
 */
import { describe, expect, it } from "vitest";
import { formatRuntimeTicks, secondsToTicks, ticksToSeconds } from "./format.ts";

describe("tick conversions", () => {
  it("converts ticks (10^7 per second) both ways", () => {
    expect(ticksToSeconds(10_000_000)).toBe(1);
    expect(ticksToSeconds(0)).toBe(0);
    expect(secondsToTicks(1.5)).toBe(15_000_000);
    expect(secondsToTicks(ticksToSeconds(720_000_000_00))).toBe(720_000_000_00);
  });
});

describe("formatRuntimeTicks", () => {
  it("labels under an hour as M:SS", () => {
    expect(formatRuntimeTicks(31 * 60 * 10_000_000 + 5 * 10_000_000)).toBe("31:05");
    expect(formatRuntimeTicks(5 * 10_000_000)).toBe("0:05");
  });
  it("labels an hour or more as H:MM:SS", () => {
    expect(formatRuntimeTicks((3600 + 120 + 9) * 10_000_000)).toBe("1:02:09");
  });
  it("renders absent and non-positive runtimes as empty (omitempty wire)", () => {
    expect(formatRuntimeTicks(undefined)).toBe("");
    expect(formatRuntimeTicks(0)).toBe("");
    expect(formatRuntimeTicks(-5)).toBe("");
  });
});
