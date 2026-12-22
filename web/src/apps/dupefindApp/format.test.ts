/*
 * dupefind byte formatter pins (naslo-z5cpk): IEC units, exact bytes below
 * 1 KiB, trailing ".0" trimmed, honest zero for non-finite/negative.
 */
import { describe, expect, it } from "vitest";
import { formatBytes } from "./format.ts";

describe("formatBytes", () => {
  it("keeps sub-KiB values exact", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(123)).toBe("123 B");
    expect(formatBytes(1023)).toBe("1023 B");
  });

  it("uses IEC units with one decimal, trimming .0", () => {
    expect(formatBytes(1024)).toBe("1 KiB");
    expect(formatBytes(1536)).toBe("1.5 KiB");
    expect(formatBytes(4096)).toBe("4 KiB");
    expect(formatBytes(1024 * 1024)).toBe("1 MiB");
    expect(formatBytes(64 * 1024 * 1024 * 1024)).toBe("64 GiB");
  });

  it("answers the honest zero for non-finite and negative input", () => {
    expect(formatBytes(-5)).toBe("0 B");
    expect(formatBytes(Number.NaN)).toBe("0 B");
  });
});
