/*
 * Short-notice tests (naslo-53j.3): the toast is a SUPPLEMENT to in-place
 * error presentation; assertions bind testids and read copy from the
 * catalog. Timing pins: info auto-dismisses at the default 4s, error
 * never auto-dismisses (a refusal the user has not seen is not handled).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NOTIFY_DEFAULT_TIMEOUT_MS, ensureNotifyRegion, notify } from "./notify.ts";
import { translate } from "../i18n.ts";

beforeEach(() => {
  vi.useFakeTimers();
  document.body.innerHTML = "";
});

afterEach(() => {
  vi.useRealTimers();
});

function region(): HTMLElement {
  const node = document.querySelector<HTMLElement>('[data-testid="notify-region"]');
  if (node === null) throw new Error("missing notify-region");
  return node;
}

function items(): HTMLElement[] {
  return [...document.querySelectorAll<HTMLElement>('[data-testid="notify-item"]')];
}

describe("notify region", () => {
  it("mounts once on document.body, polite, labeled from the catalog", () => {
    notify("one");
    notify("two");
    expect(document.querySelectorAll('[data-testid="notify-region"]')).toHaveLength(1);
    expect(region().getAttribute("aria-live")).toBe("polite");
    expect(region().getAttribute("aria-label")).toBe(translate("en", "notify.region.label"));
    expect(region().getAttribute("role")).toBe("region");
  });

  it("ensureNotifyRegion is idempotent across wipes", () => {
    const a = ensureNotifyRegion();
    expect(ensureNotifyRegion()).toBe(a);
    document.body.innerHTML = "";
    expect(ensureNotifyRegion()).not.toBe(a);
  });
});

describe("notify items", () => {
  it("renders the message verbatim (product/server text, never catalog)", () => {
    const message = "files: /vault/notes.txt (mystery code 0xBEEF)";
    notify(message);
    expect(items()).toHaveLength(1);
    expect(items()[0]?.textContent).toContain(message);
  });

  it("info notices get role=status — the polite announcement vocabulary (naslo-ndr9.c)", () => {
    notify("copy queued");
    expect(items()[0]?.getAttribute("role")).toBe("status");
    expect(items()[0]?.getAttribute("data-kind")).toBe("info");
  });

  it("info notices auto-dismiss after the default timeout", () => {
    notify("all good");
    expect(items()).toHaveLength(1);
    vi.advanceTimersByTime(NOTIFY_DEFAULT_TIMEOUT_MS - 1);
    expect(items()).toHaveLength(1);
    vi.advanceTimersByTime(1);
    expect(items()).toHaveLength(0);
  });

  it("error notices get role=alert and never auto-dismiss", () => {
    notify("RESCAN_REQUIRED — files: cursor expired", { kind: "error" });
    expect(items()[0]?.getAttribute("role")).toBe("alert");
    expect(items()[0]?.getAttribute("data-kind")).toBe("error");
    vi.advanceTimersByTime(NOTIFY_DEFAULT_TIMEOUT_MS * 10);
    expect(items()).toHaveLength(1); // still there: refusal stays visible
  });

  it("respects a custom timeout", () => {
    notify("soon gone", { timeoutMs: 500 });
    vi.advanceTimersByTime(499);
    expect(items()).toHaveLength(1);
    vi.advanceTimersByTime(1);
    expect(items()).toHaveLength(0);
  });

  it("close button dismisses immediately (stacked items, per-item button)", () => {
    notify("first");
    notify("second", { kind: "error" });
    expect(items()).toHaveLength(2);
    const closeFirst = items()[0]?.querySelector<HTMLButtonElement>("button");
    expect(closeFirst?.getAttribute("aria-label")).toBe(translate("en", "notify.close"));
    closeFirst?.click();
    expect(items()).toHaveLength(1);
    expect(items()[0]?.textContent).toContain("second");
  });
});
