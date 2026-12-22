/*
 * Photos nine-state presentation pins (issue naslo-6xx.10, README §9:223-239).
 * Photos-product twin of apps/mediaApp/errorStates.test.ts — same shape,
 * its own tables and DOM. For EVERY state word an envelope is constructed
 * offline (a typed ApiError carrying details.photosError) and the rendered
 * surface is asserted: the verbatim refusal stays, the state's actionable
 * reason renders, and the recovery entry exists exactly for states that
 * have an honest one. operation_uncertain keeps its table route but hides
 * the button unless an explicit observer can prove the unresolved result.
 * Plus one view-level leg: a timeline envelope renders the actionable
 * surface in the app and its retry refetches.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, type ApiErrorCode } from "../../api/client.ts";
import { INTEGRATED_APP_STATES } from "../../api/integratedApps.ts";
import { languageStore, t, translate, en } from "../../i18n.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import * as notifyModule from "../../ui/notify.ts";
import {
  photosFailureOf,
  photosFailureOrRefusal,
  photosStateRecovery,
  type PhotosFailureRecovery,
} from "./errorStates.ts";
/* naslo-bn2w: static imports. The timeline leg used to import its three
 * modules INSIDE the test body; vitest's testTimeout (5s) counts from the
 * test callback, so under CPU contention (parallel workers, loaded CI
 * runner) the in-test transform + module-graph load alone could burn the
 * whole 5s budget and the test was killed as "timed out" before its first
 * assertion — the flaky. Module loading belongs to the collect phase,
 * which testTimeout does not cover; the test body now measures only the
 * behavior under test. */
import { renderPhotosApp } from "./photosApp.ts";
import { ensureBuiltInAppsRegistered } from "../builtins.ts";
import { windowManager } from "../../wm/windowManager.ts";

function photosEnvelope(state: string, code: string, message: string): ApiError {
  return new ApiError(404, { code: code as ApiErrorCode, message, details: { photosError: state } });
}

it("explains an album hidden by unmapped members without implying the viewer lacks a mapping", () => {
  languageStore.getState().setLocale("en");
  const err = new ApiError(404, {
    code: "NOT_FOUND",
    message: "album is hidden because it contains members without stable Naslo user mappings",
    details: { photosError: "mapping_missing", reason: "album_unmapped_members", unmappedMemberCount: "2" },
  });
  const node = photosFailureOrRefusal(err, "album-unmapped", { retry: () => undefined });
  expect(node.querySelector('[data-testid="photos-state-mapping_missing-album-unmapped"]')?.textContent)
    .toBe(t("photos.album.unmappedMembers"));
  expect(node.textContent).toContain("unmappedMemberCount");
  expect(node.textContent).toContain("2");
});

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
const recovery: PhotosFailureRecovery = {
  retry: () => void CALLS.push("retry"),
  openLibraries: () => void CALLS.push("openLibraries"),
  openSettings: () => void CALLS.push("openSettings"),
};

function mountPoint(suffix: string): HTMLDivElement {
  const node = document.createElement("div");
  node.setAttribute("data-testid", `mount-${suffix}`);
  document.body.append(node);
  return node;
}

beforeEach(() => {
  document.body.replaceChildren();
  CALLS.length = 0;
  languageStore.getState().setLocale("en");
});

describe("photos nine-state surface", () => {
  it("renders reason + the honest recovery entry for EVERY state word", () => {
    for (const state of INTEGRATED_APP_STATES) {
      const node = photosFailureOrRefusal(
        photosEnvelope(state, "NOT_FOUND", `photos: upstream refused (${state})`),
        "sfx",
        recovery,
      );
      mountPoint(`state-${state}`).append(node);

      // The surface keeps the established refusal testid (the generic
      // box's anchor) — but it is NOT the generic content: the verbatim
      // refusal stays AND the state reason rides along.
      expect(node.getAttribute("data-testid"), `anchor kept for ${state}`).toBe("photos-refusal-sfx");
      const refusal = node.querySelector('[data-testid="photos-state-refusal-sfx"]');
      expect(refusal?.textContent, `refusal kept for ${state}`).toBe(
        formatRefusal("NOT_FOUND", `photos: upstream refused (${state})`),
      );

      const reason = node.querySelector(`[data-testid="photos-state-${state}-sfx"]`);
      expect(reason, `reason present for ${state}`).not.toBeNull();
      expect(reason?.textContent, `reason copy for ${state}`).toBe(
        translate("en", `photos.state.${state}` as Parameters<typeof t>[0]),
      );

      const btn = node.querySelector<HTMLButtonElement>('[data-testid="photos-state-recovery-sfx"]');
      const expected = EXPECTED_RECOVERY[state];
      const displayed = state === "operation_uncertain" ? null : expected;
      if (displayed === null) {
        expect(btn, `no recovery button for ${state}`).toBeNull();
      } else {
        expect(btn, `recovery button for ${state}`).not.toBeNull();
        expect(btn?.getAttribute("data-recovery"), `recovery kind for ${state}`).toBe(displayed);
        expect(btn?.textContent, `recovery copy for ${state}`).toBe(
          translate("en", `photos.state.action.${displayed}` as Parameters<typeof t>[0]),
        );
      }
      expect(node.classList.contains("naslo-refusal"), `shared shell for ${state}`).toBe(true);
      expect(node.getAttribute("data-uncertain"), `uncertainty marker for ${state}`)
        .toBe(state === "operation_uncertain" ? "true" : null);
      expect(photosStateRecovery(state), `table agrees for ${state}`).toBe(expected);
    }
  });

  it("warns on operation_uncertain (data-uncertain) — never a failed completion", () => {
    const node = photosFailureOrRefusal(
      photosEnvelope("operation_uncertain", "OPERATION_UNCERTAIN", "photos: outcome unproven"),
      "sfx",
      recovery,
    );
    expect(node.getAttribute("data-uncertain")).toBe("true");
    expect(node.querySelector('[data-testid="photos-state-operation_uncertain-sfx"]')?.textContent).toContain(
      "cannot confirm",
    );
    expect(node.querySelector('[data-testid="photos-state-recovery-sfx"]')).toBeNull();
  });

  it("wires each recovery button to its callback; absent entries render text only", () => {
    for (const [state, kind] of Object.entries(EXPECTED_RECOVERY)) {
      if (kind === null || state === "operation_uncertain") continue;
      const full = photosFailureOrRefusal(photosEnvelope(state, "NOT_FOUND", "x"), "sfx", recovery);
      mountPoint(`click-${state}`).append(full);
      full.querySelector<HTMLButtonElement>('[data-testid="photos-state-recovery-sfx"]')?.click();
      expect(CALLS, `click fires ${kind} for ${state}`).toEqual([kind]);
      CALLS.length = 0;

      // Without the navigation entries those states render guidance text
      // only — never a dead button.
      const partial = photosFailureOrRefusal(photosEnvelope(state, "NOT_FOUND", "x"), "sfx", {
        retry: recovery.retry,
      });
      if (kind !== "retry" || state === "operation_uncertain") {
        expect(partial.querySelector('[data-testid="photos-state-recovery-sfx"]'), `text-only for ${state}`).toBeNull();
      }
    }
  });

  it("shows operation_uncertain recovery only for explicit observation, never retry", () => {
    const calls: string[] = [];
    const node = photosFailureOrRefusal(
      photosEnvelope("operation_uncertain", "OPERATION_UNCERTAIN", "photos: outcome unproven"),
      "uncertain-reobserve",
      {
        ...recovery,
        retry: () => calls.push("side-effect-retry"),
        reobserve: () => calls.push("reobserve"),
      },
    );
    node.querySelector<HTMLButtonElement>('[data-testid="photos-state-recovery-uncertain-reobserve"]')?.click();
    expect(calls).toEqual(["reobserve"]);
  });

  it("keeps operation_uncertain warning and hides recovery without an observer", () => {
    const retry = vi.fn();
    const node = photosFailureOrRefusal(
      photosEnvelope("operation_uncertain", "OPERATION_UNCERTAIN", "photos: outcome unproven"),
      "no-observer",
      { ...recovery, retry },
    );
    expect(node.getAttribute("data-uncertain")).toBe("true");
    expect(node.querySelector('[data-testid="photos-refusal-no-observer-details-entry"]')?.textContent)
      .toBe("photosError: operation_uncertain");
    expect(node.querySelector('[data-testid="photos-state-recovery-no-observer"]')).toBeNull();
    expect(retry).not.toHaveBeenCalled();
  });

  it("keeps configuration_drift observations in the collapsed details fold", () => {
    const node = photosFailureOrRefusal(
      new ApiError(409, {
        code: "DEPENDENCY_BLOCKED",
        message: "photos: configuration drift",
        details: {
          photosError: "configuration_drift",
          observedConfigHash: "observed-7",
          expectedConfigHash: "expected-6",
        },
      }),
      "configuration-drift",
      recovery,
    );
    const fold = node.querySelector<HTMLDetailsElement>("details");
    expect(fold?.open).toBe(false);
    const entries = [...(fold?.querySelectorAll<HTMLElement>('[data-testid="photos-refusal-configuration-drift-details-entry"]') ?? [])]
      .map((entry) => entry.textContent);
    expect(entries).toEqual([
      "photosError: configuration_drift",
      "observedConfigHash: observed-7",
      "expectedConfigHash: expected-6",
    ]);
  });

  it("does not toast an in-place photos read failure", () => {
    const notify = vi.spyOn(notifyModule, "notify");
    photosFailureOrRefusal(
      photosEnvelope("backend_unavailable", "DEPENDENCY_BLOCKED", "photos: unavailable"),
      "read-no-toast",
      recovery,
    );
    expect(notify).not.toHaveBeenCalled();
    notify.mockRestore();
  });

  it("zh mirrors every state and action key with distinct copy", () => {
    for (const state of INTEGRATED_APP_STATES) {
      const key = `photos.state.${state}` as Parameters<typeof t>[0];
      expect(translate("zh", key), `zh ${key}`).toBeTypeOf("string");
      expect(translate("zh", key), `zh ${key} differs from en`).not.toBe(en[key]);
    }
    for (const key of ["photos.state.action.retry", "photos.state.action.openLibraries", "photos.state.action.openSettings"] as const) {
      expect(translate("zh", key)).toBeTypeOf("string");
      expect(translate("zh", key)).not.toBe(en[key]);
    }
  });
});

describe("photos generic path (no state word)", () => {
  it("uses the shared fallback while retaining the raw refusal", () => {
    const node = photosFailureOrRefusal(
      new ApiError(422, { code: "SCHEMA_INVALID", message: "photos: search needs at least one criterion" }),
      "sfx",
      recovery,
    );
    expect(node.querySelector('[data-testid="photos-refusal-sfx"]')?.textContent)
      .toBe(formatRefusal("SCHEMA_INVALID", "photos: search needs at least one criterion"));
    expect(node.querySelector('[data-testid="photos-refusal-sfx-message"]')?.textContent)
      .toBe(en["errmap.SCHEMA_INVALID.message"]);
    expect(node.querySelector('[data-testid^="photos-state-"]')).toBeNull();
    expect(node.getAttribute("data-uncertain")).toBeNull();
  });

  it("presents an unmounted Photos service as a calm status with a Settings action", () => {
    const node = photosFailureOrRefusal(
      new ApiError(404, { code: "NOT_FOUND", message: "naslo: no route is mounted under /api/photos" }),
      "absent",
      recovery,
    );
    expect(node.classList.contains("photos-capability-unavailable")).toBe(true);
    expect(node.getAttribute("role")).toBe("status");
    expect(node.querySelector('[data-testid="photos-refusal-absent-message"]')?.textContent)
      .toBe(en["photos.capability.absent"]);
    expect(node.querySelector('[data-testid="photos-refusal-absent-message"]')?.textContent)
      .not.toContain("NOT_FOUND");
    expect((node.querySelector('[data-testid="photos-refusal-absent-details"]') as HTMLDetailsElement).open)
      .toBe(false);
    expect(node.querySelector('[data-testid="photos-capability-manage-absent"]')?.textContent)
      .toBe(en["photos.capability.manage"]);
    expect(node.querySelector('[data-testid="photos-refusal-absent-retry"]')).toBeNull();
    node.querySelector<HTMLElement>('[data-testid="photos-capability-manage-absent"]')?.click();
    expect(CALLS).toEqual(["openSettings"]);
  });

  it("an unknown word is wire drift, not a state: generic verbatim path", () => {
    const node = photosFailureOrRefusal(
      new ApiError(404, { code: "NOT_FOUND", message: "photos: upstream refused", details: { photosError: "something_else" } }),
      "sfx",
      recovery,
    );
    // The verbatim answer stays on the raw line; the unknown state is
    // visible in the details fold. No state word may appear —
    // wire drift never folds into a nine-state surface.
    expect(node.querySelector('[data-testid="photos-refusal-sfx"]')?.textContent).toBe(
      formatRefusal("NOT_FOUND", "photos: upstream refused"),
    );
    expect(node.querySelector('[data-testid^="photos-state-"]')).toBeNull();
    expect(node.querySelector('[data-testid="photos-refusal-sfx-details-entry"]')?.textContent)
      .toBe("photosError: something_else");
  });

  it("photosFailureOf parses the failure view-model; non-ApiError has none", () => {
    const failure = photosFailureOf(photosEnvelope("resource_expired", "NOT_FOUND", "resource unavailable"));
    expect(failure).not.toBeNull();
    expect(failure?.state).toBe("resource_expired");
    expect(photosFailureOf(new Error("transport down"))).toBeNull();
  });
});

describe("photos timeline integration (naslo-6xx.10)", () => {
  it("a backend_unavailable timeline refusal renders reason + retry that refetches", async () => {
    const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();
    vi.stubGlobal("fetch", fetchMock);
    try {
      ensureBuiltInAppsRegistered();
      localStorage.clear();
      windowManager.getState().closeAll();
      let bucketCalls = 0;
      fetchMock.mockImplementation(async (input) => {
        const url = String(input);
        if (url === "/api/photos/timeline/buckets") {
          bucketCalls += 1;
          return new Response(
            JSON.stringify({ error: { code: "DEPENDENCY_BLOCKED", message: "photos upstream is unreachable", details: { photosError: "backend_unavailable" } } }),
            { status: 409, headers: { "Content-Type": "application/json" } },
          );
        }
        return new Response(JSON.stringify({ error: { code: "INTERNAL", message: "unexpected" } }), {
          status: 500,
          headers: { "Content-Type": "application/json" },
        });
      });

      const winId = windowManager.getState().open("photos") ?? "";
      if (winId === "") throw new Error("photos window not opened");
      const record = windowManager.getState().windows.find((w) => w.id === winId);
      if (record === undefined) throw new Error("record missing");
      const box = renderPhotosApp(record);
      document.body.append(box);
      try {
        await vi.waitFor(() => {
          if (box.querySelector('[data-testid^="photos-state-backend_unavailable-"]') !== null) return;
          throw new Error("reason not rendered yet");
        });
        const before = bucketCalls;
        const retryBtn = box.querySelector<HTMLButtonElement>('[data-testid^="photos-state-recovery-"]');
        expect(retryBtn?.getAttribute("data-recovery")).toBe("retry");
        retryBtn?.click();
        await vi.waitFor(() => {
          if (bucketCalls <= before) throw new Error("retry did not refetch");
        });
      } finally {
        windowManager.getState().close(winId);
        box.remove();
      }
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
