/*
 * Refusal presentation tests (naslo-nts). The policy surface (docs/qna/07
 * §I.2) is pinned here:
 *
 *   - the error-code map covers EVERY shared ApiErrorCode (against the
 *     wire-pin table in client.ts) and the fragment catalog keeps en/zh
 *     parity;
 *   - errorBox renders the mapped human message + suggested action, and
 *     the technical record (code/message/details, VERBATIM) inside a
 *     details fold closed by default;
 *   - an unknown code maps to the honest fallback copy while the raw code
 *     stays visible — never disguised;
 *   - formatRefusal keeps its byte-identical verbatim shape (the
 *     backward-compatible export surfaces outside this ticket still pin
 *     those bytes);
 *   - refuseOf keeps the envelope verbatim (details included) and folds
 *     transport failures under the stable INTERNAL shape.
 *
 * Assertions bind data-testid; copy expectations come from the fragment
 * catalog, not from literals.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  errorBox,
  formatRefusal,
  refuseOf,
  refusalDetailsFold,
  type Refusal,
} from "./refusal.ts";
import { ERROR_CODE_COPY, UNKNOWN_CODE_COPY, errorCodeCopy } from "./errorMessages.ts";
import { ApiError, ERROR_STATUS, type ApiErrorCode } from "../api/client.ts";
import { en, zh, languageStore } from "../i18n.ts";

beforeEach(() => {
  languageStore.setState({ locale: "en" });
  document.body.replaceChildren();
});

afterEach(() => {
  languageStore.setState({ locale: "en" });
  document.body.replaceChildren();
});

describe("error-code map coverage (naslo-nts)", () => {
  it("maps every shared ApiErrorCode declared in client.ts", () => {
    const declared = Object.keys(ERROR_STATUS) as ApiErrorCode[];
    expect(declared.length).toBeGreaterThanOrEqual(29);
    for (const code of declared) {
      const row = ERROR_CODE_COPY[code];
      expect(row, `missing copy row for ${code}`).toBeDefined();
      expect(typeof en[row.messageKey]).toBe("string");
      expect(typeof en[row.actionKey]).toBe("string");
      expect(row.messageKey).toMatch(/^errmap\./);
      expect(row.actionKey).toMatch(/^errmap\./);
    }
  });

  it("the merged catalog keeps en/zh parity (same key set, non-empty)", () => {
    const enKeys = Object.keys(en).sort();
    const zhKeys = Object.keys(zh).sort();
    expect(zhKeys).toEqual(enKeys);
    for (const key of enKeys) {
      expect(en[key as keyof typeof en].length).toBeGreaterThan(0);
      expect(zh[key as keyof typeof zh].length).toBeGreaterThan(0);
    }
  });

  it("an unknown code falls back honestly, never to an invented familiar row", () => {
    expect(errorCodeCopy("SOME_FUTURE_CODE")).toBe(UNKNOWN_CODE_COPY);
    expect(errorCodeCopy("NOT_FOUND")).toBe(ERROR_CODE_COPY.NOT_FOUND);
  });
});

describe("errorBox presentation", () => {
  const refusal: Refusal = {
    code: "RESOURCE_VERSION_CONFLICT",
    message: "storage: space moved elsewhere",
    details: { currentVersion: "4", expectedVersion: "3" },
  };

  it("leads with the mapped human message and the suggested action (en)", () => {
    const box = errorBox("x-error", refusal);
    document.body.append(box);
    expect(box.getAttribute("role")).toBe("alert");
    expect(box.querySelector('[data-testid="x-error-message"]')?.textContent)
      .toBe(en["errmap.RESOURCE_VERSION_CONFLICT.message"]);
    expect(box.querySelector('[data-testid="x-error-action"]')?.textContent)
      .toBe(en["errmap.RESOURCE_VERSION_CONFLICT.action"]);
  });

  it("retains the verbatim compatibility node on the original testid, byte for byte", () => {
    const box = errorBox("x-error", refusal);
    document.body.append(box);
    const alert = box.querySelector('[data-testid="x-error"]')!;
    expect(box.getAttribute("role")).toBe("alert");
    expect(alert.hasAttribute("role")).toBe(false);
    expect(alert.textContent).toBe(
      `${en["error.inPlace.prefix"]} RESOURCE_VERSION_CONFLICT — storage: space moved elsewhere`,
    );
  });

  it("folds the technical record by default: code/message/details verbatim", () => {
    const box = errorBox("x-error", refusal);
    document.body.append(box);
    const fold = box.querySelector('[data-testid="x-error-details"]') as HTMLDetailsElement;
    expect(fold).not.toBeNull();
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")?.textContent).toBe(
      en["errmap.details.summary"],
    );
    expect(fold.querySelector('[data-testid="x-error-details-code"]')?.textContent)
      .toContain("RESOURCE_VERSION_CONFLICT");
    expect(fold.querySelector('[data-testid="x-error-details-message"]')?.textContent)
      .toContain("storage: space moved elsewhere");
    const entries = fold.querySelectorAll('[data-testid="x-error-details-entry"]');
    expect(entries).toHaveLength(2);
    expect(entries[0]!.textContent).toBe("currentVersion: 4");
    expect(entries[1]!.textContent).toBe("expectedVersion: 3");
    // Opening the fold is the user's explicit choice; content stays intact.
    fold.open = true;
    expect(fold.open).toBe(true);
  });

  it("an unknown code renders the fallback copy and keeps the raw code visible", () => {
    const box = errorBox("y-error", { code: "SOME_FUTURE_CODE", message: "wire drift" });
    document.body.append(box);
    expect(box.querySelector('[data-testid="y-error-message"]')?.textContent)
      .toBe(en["errmap.fallback.message"]);
    expect(box.querySelector('[data-testid="y-error-action"]')?.textContent)
      .toBe(en["errmap.fallback.action"]);
    expect(box.querySelector('[data-testid="y-error-details-code"]')?.textContent)
      .toContain("SOME_FUTURE_CODE");
    expect(box.querySelector('[data-testid="y-error"]')?.textContent).toContain("SOME_FUTURE_CODE");
  });

  it("a refusal without details renders no extra block", () => {
    const fold = refusalDetailsFold("z-error", { code: "NOT_FOUND", message: "gone" });
    expect(fold.querySelector('[data-testid="z-error-details-extra"]')).toBeNull();
    expect(fold.querySelectorAll('[data-testid="z-error-details-entry"]')).toHaveLength(0);
  });

  it("re-renders into the viewer's locale (zh)", () => {
    languageStore.setState({ locale: "zh" });
    const box = errorBox("l-error", refusal);
    document.body.append(box);
    expect(box.querySelector('[data-testid="l-error-message"]')?.textContent)
      .toBe(zh["errmap.RESOURCE_VERSION_CONFLICT.message"]);
    expect(box.querySelector('[data-testid="l-error-details-summary"]')?.textContent)
      .toBe(zh["errmap.details.summary"]);
  });

  it("lets a product keep its reason and recovery slot inside the shared shell", () => {
    const action = document.createElement("button");
    action.setAttribute("data-testid", "media-state-recovery-sfx");
    const box = errorBox("media-state-refusal-sfx", refusal, {
      rootClass: "media-error",
      rootRole: "alert",
      uncertain: true,
      messageKey: "media.state.operation_uncertain",
      messageTestid: "media-state-operation_uncertain-sfx",
      messageClass: "media-error-reason",
      rawTestid: "media-state-refusal-sfx",
      rawClass: "media-error-refusal",
      rawRole: null,
      actionSlot: action,
    });
    document.body.append(box);

    expect(box.classList.contains("naslo-refusal")).toBe(true);
    expect(box.classList.contains("media-error")).toBe(true);
    expect(box.getAttribute("role")).toBe("alert");
    expect(box.getAttribute("data-uncertain")).toBe("true");
    expect(box.querySelector('[data-testid="media-state-operation_uncertain-sfx"]')?.textContent)
      .toBe(en["media.state.operation_uncertain"]);
    expect(box.querySelector('[data-testid="media-state-recovery-sfx"]')).toBe(action);
    expect(box.querySelector('[data-testid="media-state-refusal-sfx"]')?.getAttribute("role")).toBeNull();
    expect(box.querySelector('[data-testid="media-state-refusal-sfx"]')?.textContent)
      .toBe(`${en["error.inPlace.prefix"]} RESOURCE_VERSION_CONFLICT — storage: space moved elsewhere`);
    expect(box.querySelector('[data-testid="media-state-refusal-sfx-details-entry"]')?.textContent)
      .toBe("currentVersion: 4");
  });
});

describe("refuseOf extraction", () => {
  it("keeps the ApiError envelope verbatim, details included", () => {
    const err = new ApiError(409, {
      code: "RESOURCE_VERSION_CONFLICT",
      message: "moved elsewhere",
      details: { currentVersion: "4" },
    });
    expect(refuseOf(err)).toEqual({
      code: "RESOURCE_VERSION_CONFLICT",
      message: "moved elsewhere",
      details: { currentVersion: "4" },
    });
  });

  it("renders a transport failure under the stable INTERNAL shape", () => {
    expect(refuseOf(new Error("boom"))).toEqual({ code: "INTERNAL", message: "Error: boom" });
    expect(refuseOf("flat")).toEqual({ code: "INTERNAL", message: "flat" });
  });
});

describe("formatRefusal backward compatibility", () => {
  it("keeps the byte-identical verbatim shape", () => {
    expect(formatRefusal("NOT_FOUND", "no such row")).toBe("Refused: NOT_FOUND — no such row");
  });
});
