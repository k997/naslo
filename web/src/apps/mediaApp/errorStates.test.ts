/*
 * Media nine-state presentation pins (issue naslo-6xx.10, README §9:223-239).
 * For EVERY state word an envelope is constructed offline (a typed ApiError
 * carrying details.mediaError — the wire shape pinned in
 * api/integratedApps.test.ts) and the rendered surface is asserted: the
 * verbatim refusal stays, the state's actionable reason renders, and the
 * recovery entry exists exactly for states that have an honest one.
 * operation_uncertain keeps its table entry but hides the button unless
 * an explicit observer can prove the unresolved result; a no-word
 * envelope takes the shared fallback.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, type ApiErrorCode } from "../../api/client.ts";
import { INTEGRATED_APP_STATES } from "../../api/integratedApps.ts";
import { languageStore, t, translate, en } from "../../i18n.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import * as notifyModule from "../../ui/notify.ts";
import {
  mediaFailureOf,
  showMediaFailureOrRefusal,
  type MediaFailureRecovery,
} from "./errorStates.ts";

/** An offline envelope carrying the word in details.mediaError (the wire
 * shape pinned in api/integratedApps.test.ts). */
function mediaEnvelope(state: string, code: string, message: string): ApiError {
  return new ApiError(409, { code: code as ApiErrorCode, message, details: { mediaError: state } });
}

/** The honest recovery entry per state (mirrors errorStates.ts; kept
 * explicit here so a table drift turns red on both sides). */
const EXPECTED_RECOVERY: Record<string, string | null> = {
  backend_unavailable: "retry",
  backend_auth_invalid: null,
  mapping_missing: "openSettings",
  permission_denied: null,
  library_unavailable: "openLibraries",
  backend_contract_mismatch: null,
  operation_uncertain: "retry",
  resource_expired: "retry",
  configuration_drift: null,
};

const CALLS: string[] = [];
const recovery: MediaFailureRecovery = {
  retry: () => void CALLS.push("retry"),
  openLibraries: () => void CALLS.push("openLibraries"),
  openSettings: () => void CALLS.push("openSettings"),
};

function box(suffix: string): HTMLDivElement {
  const node = document.createElement("div");
  node.setAttribute("data-testid", `box-${suffix}`);
  document.body.append(node);
  return node;
}

beforeEach(() => {
  document.body.replaceChildren();
  CALLS.length = 0;
  languageStore.getState().setLocale("en");
});

describe("media nine-state surface", () => {
  it("renders reason + the honest recovery entry for EVERY state word", () => {
    for (const state of INTEGRATED_APP_STATES) {
      const target = box(`state-${state}`);
      showMediaFailureOrRefusal(
        mediaEnvelope(state, "DEPENDENCY_BLOCKED", `media: upstream refused (${state})`),
        target,
        "sfx",
        recovery,
      );

      // The verbatim refusal stays (UIP) — never collapsed to a generic
      // "operation failed".
      const refusal = target.querySelector('[data-testid="media-state-refusal-sfx"]');
      expect(refusal?.textContent, `refusal kept for ${state}`).toBe(
        formatRefusal("DEPENDENCY_BLOCKED", `media: upstream refused (${state})`),
      );

      // The state's actionable reason renders with its catalog copy.
      const reason = target.querySelector(`[data-testid="media-state-${state}-sfx"]`);
      expect(reason, `reason present for ${state}`).not.toBeNull();
      expect(reason?.textContent, `reason copy for ${state}`).toBe(
        translate("en", `media.state.${state}` as Parameters<typeof t>[0]),
      );

      // The operation_uncertain table route remains retry, but it is not
      // actionable without an explicit observation callback.
      const btn = target.querySelector<HTMLButtonElement>('[data-testid="media-state-recovery-sfx"]');
      const expected = EXPECTED_RECOVERY[state];
      const displayed = state === "operation_uncertain" ? null : expected;
      if (displayed === null) {
        expect(btn, `no recovery button for ${state}`).toBeNull();
      } else {
        expect(btn, `recovery button for ${state}`).not.toBeNull();
        expect(btn?.getAttribute("data-recovery"), `recovery kind for ${state}`).toBe(displayed);
        expect(btn?.textContent, `recovery copy for ${state}`).toBe(
          translate("en", `media.state.action.${displayed}` as Parameters<typeof t>[0]),
        );
      }
      expect(target.classList.contains("naslo-refusal"), `shared shell for ${state}`).toBe(true);
      expect(target.getAttribute("data-uncertain"), `uncertainty marker for ${state}`)
        .toBe(state === "operation_uncertain" ? "true" : null);
    }
  });

  it("warns on operation_uncertain (data-uncertain) — never a failed completion", () => {
    const target = box("uncertain");
    showMediaFailureOrRefusal(
      mediaEnvelope("operation_uncertain", "OPERATION_UNCERTAIN", "media: outcome unproven"),
      target,
      "sfx",
      recovery,
    );
    expect(target.getAttribute("data-uncertain")).toBe("true");
    expect(target.querySelector('[data-testid="media-state-operation_uncertain-sfx"]')?.textContent).toContain(
      "cannot confirm",
    );
    expect(target.querySelector('[data-testid="media-state-recovery-sfx"]')).toBeNull();
    // A later generic refusal on the same box clears the warning marker.
    showMediaFailureOrRefusal(
      new ApiError(403, { code: "PERMISSION_DENIED", message: "denied" }),
      target,
      "sfx",
      recovery,
    );
    expect(target.getAttribute("data-uncertain")).toBeNull();
  });

  it("wires each recovery button to its callback", () => {
    for (const [state, kind] of Object.entries(EXPECTED_RECOVERY)) {
      if (kind === null || state === "operation_uncertain") continue;
      const target = box(`click-${state}`);
      showMediaFailureOrRefusal(mediaEnvelope(state, "NOT_FOUND", "x"), target, "sfx", recovery);
      target.querySelector<HTMLButtonElement>('[data-testid="media-state-recovery-sfx"]')?.click();
      expect(CALLS, `click fires ${kind} for ${state}`).toEqual([kind]);
      CALLS.length = 0;
    }
  });

  it("shows operation_uncertain recovery only for explicit observation, never retry", () => {
    const target = box("uncertain-reobserve");
    const calls: string[] = [];
    showMediaFailureOrRefusal(
      mediaEnvelope("operation_uncertain", "OPERATION_UNCERTAIN", "media: outcome unproven"),
      target,
      "sfx",
      {
        ...recovery,
        retry: () => calls.push("side-effect-retry"),
        reobserve: () => calls.push("reobserve"),
      },
    );
    target.querySelector<HTMLButtonElement>('[data-testid="media-state-recovery-sfx"]')?.click();
    expect(calls).toEqual(["reobserve"]);
  });

  it("keeps operation_uncertain warning and hides recovery without an observer", () => {
    const target = box("uncertain-no-observer");
    const retry = vi.fn();
    showMediaFailureOrRefusal(
      mediaEnvelope("operation_uncertain", "OPERATION_UNCERTAIN", "media: outcome unproven"),
      target,
      "no-observer",
      { ...recovery, retry },
    );
    expect(target.getAttribute("data-uncertain")).toBe("true");
    expect(target.querySelector('[data-testid="media-state-refusal-no-observer-details-entry"]')?.textContent)
      .toBe("mediaError: operation_uncertain");
    expect(target.querySelector('[data-testid="media-state-recovery-no-observer"]')).toBeNull();
    expect(retry).not.toHaveBeenCalled();
  });

  it("keeps all configuration_drift details available in the collapsed fold", () => {
    const target = box("configuration-drift");
    showMediaFailureOrRefusal(
      new ApiError(409, {
        code: "DEPENDENCY_BLOCKED",
        message: "media: configuration drift",
        details: {
          mediaError: "configuration_drift",
          observedConfigHash: "observed-7",
          expectedConfigHash: "expected-6",
        },
      }),
      target,
      "drift",
      recovery,
    );
    const fold = target.querySelector<HTMLDetailsElement>("details");
    expect(fold?.open).toBe(false);
    const entries = [...(fold?.querySelectorAll<HTMLElement>('[data-testid="media-state-refusal-drift-details-entry"]') ?? [])]
      .map((entry) => entry.textContent);
    expect(entries).toEqual([
      "mediaError: configuration_drift",
      "observedConfigHash: observed-7",
      "expectedConfigHash: expected-6",
    ]);
  });

  it("keeps read failures in place without a toast and preserves opt-in write feedback", () => {
    const notify = vi.spyOn(notifyModule, "notify");
    const readTarget = box("read-no-toast");
    showMediaFailureOrRefusal(
      mediaEnvelope("backend_unavailable", "DEPENDENCY_BLOCKED", "media: unavailable"),
      readTarget,
      "read",
      recovery,
    );
    expect(notify).not.toHaveBeenCalled();

    const writeTarget = box("write-toast");
    showMediaFailureOrRefusal(
      mediaEnvelope("backend_unavailable", "DEPENDENCY_BLOCKED", "media: unavailable"),
      writeTarget,
      "write",
      recovery,
      { notifyFailure: true },
    );
    expect(notify).toHaveBeenCalledOnce();
    notify.mockRestore();
  });

  it("zh mirrors every state and action key with distinct copy", () => {
    for (const state of INTEGRATED_APP_STATES) {
      const key = `media.state.${state}` as Parameters<typeof t>[0];
      expect(translate("zh", key), `zh ${key}`).toBeTypeOf("string");
      expect(translate("zh", key), `zh ${key} differs from en`).not.toBe(en[key]);
    }
    for (const key of ["media.state.action.retry", "media.state.action.openLibraries", "media.state.action.openSettings"] as const) {
      expect(translate("zh", key)).toBeTypeOf("string");
      expect(translate("zh", key)).not.toBe(en[key]);
    }
  });
});

describe("media generic path (no state word)", () => {
  it("uses the shared fallback while retaining the raw refusal and details", () => {
    const target = box("generic");
    showMediaFailureOrRefusal(
      new ApiError(403, { code: "PERMISSION_DENIED", message: "jellyfin denied the request" }),
      target,
      "sfx",
      recovery,
    );
    expect(target.querySelector('[data-testid="box-generic"]')?.textContent)
      .toBe(formatRefusal("PERMISSION_DENIED", "jellyfin denied the request"));
    expect(target.querySelector('[data-testid="box-generic-message"]')?.textContent)
      .toBe(en["errmap.PERMISSION_DENIED.message"]);
    expect(target.querySelector('[data-testid^="media-state-"]')).toBeNull();
    expect(target.getAttribute("data-uncertain")).toBeNull();
  });

  it("an unknown word stays visible in the shared fallback details", () => {
    const target = box("drift");
    showMediaFailureOrRefusal(
      new ApiError(409, { code: "DEPENDENCY_BLOCKED", message: "media: upstream refused", details: { mediaError: "something_else" } }),
      target,
      "sfx",
      recovery,
    );
    expect(target.querySelector('[data-testid="box-drift"]')?.textContent)
      .toBe(formatRefusal("DEPENDENCY_BLOCKED", "media: upstream refused"));
    expect(target.querySelector('[data-testid^="media-state-"]')).toBeNull();
    expect(target.querySelector('[data-testid="box-drift-details-entry"]')?.textContent)
      .toBe("mediaError: something_else");
  });

  it("mediaFailureOf parses the failure view-model; non-ApiError has none", () => {
    const failure = mediaFailureOf(mediaEnvelope("library_unavailable", "NOT_FOUND", "no such binding"));
    expect(failure).not.toBeNull();
    expect(failure?.state).toBe("library_unavailable");
    expect(failure?.code).toBe("NOT_FOUND");
    expect(mediaFailureOf(new Error("transport down"))).toBeNull();
  });
});

describe("media home view integration (naslo-6xx.10)", () => {
  it("a backend_unavailable home refusal renders reason + retry that refetches", async () => {
    // Imported late so the DOM helpers above stay the primary subject.
    const { renderHomeView } = await import("./homeView.ts");
    const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();
    vi.stubGlobal("fetch", fetchMock);
    try {
      let homeCalls = 0;
      fetchMock.mockImplementation(async (input) => {
        const url = String(input);
        if (url === "/api/media/libraries") {
          return new Response(JSON.stringify({ libraries: [] }), { status: 200, headers: { "Content-Type": "application/json" } });
        }
        if (url === "/api/media/home") {
          homeCalls += 1;
          return new Response(
            JSON.stringify({ error: { code: "DEPENDENCY_BLOCKED", message: "media upstream is unreachable", details: { mediaError: "backend_unavailable" } } }),
            { status: 409, headers: { "Content-Type": "application/json" } },
          );
        }
        throw new Error(`unexpected fetch ${url}`);
      });

      const content = document.createElement("div");
      document.body.append(content);
      const handle = renderHomeView({
        winId: "w9",
        content,
        navigate: () => {},
        back: () => {},
      adminVisible: true,
      });
      try {
        await vi.waitFor(() => {
          if (content.querySelector('[data-testid="media-state-backend_unavailable-home-w9"]') === null) {
            throw new Error("reason not rendered yet");
          }
        });
        // The actionable surface replaced the generic-only box; the retry
        // entry refetches (backend_unavailable's honest recovery).
        expect(content.querySelector('[data-testid="media-state-refusal-home-w9"]')?.textContent).toContain(
          "media upstream is unreachable",
        );
        const before = homeCalls;
        content.querySelector<HTMLButtonElement>('[data-testid="media-state-recovery-home-w9"]')?.click();
        await vi.waitFor(() => {
          if (homeCalls <= before) throw new Error("retry did not refetch");
        });
      } finally {
        handle.teardown();
      }
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
