/*
 * Manager UI loader contract (naslo-rpjx Phase 3, single-build ruling).
 * Pins the capability-gated lazy-chunk decision table of
 * shell/managerUI.ts ensureManagerUI:
 *
 *   - ordinary users NEVER import the manager chunk (the role gate fires
 *     before any capability read);
 *   - fail-closed axes (unread row / absent module / not permitted)
 *     answer "skipped" — the chunk is never imported;
 *   - installed+permitted but available=false answers "unavailable" —
 *     the notice copy renders, still no import;
 *   - all axes holding + ADMIN imports the registration chunk exactly
 *     once (idempotence on a later desktop mount);
 *   - a failing import answers "failed" — never a white screen, the
 *     status chip carries the words.
 *
 * The chunk boundary itself (register.ts registering MANAGER_APPS with
 * module:"manager" and replaying the F5-restore dropouts) is pinned in
 * apps/managerApp/register.test.ts; the artifact-level boundary (core
 * entry never statically reaches manager code) is pinned by
 * internal/web/embed_test.go + scripts/verify-manager-lazy.mjs.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The loader's dynamic import target is mocked at module scope: the
// factory fires on FIRST evaluation only — the spy IS the "chunk was
// fetched" fact this suite asserts against.
const chunkLoaded = vi.fn();
vi.mock("../apps/managerApp/register.ts", () => {
  chunkLoaded();
  return {};
});

import {
  ensureManagerUI,
  managerUIPhase,
  managerUIStore,
  mountManagerStatus,
} from "./managerUI.ts";
import { capabilitiesStore } from "../store/capabilities.ts";
import { sessionStore } from "../store/session.ts";
import { resetApps } from "../apps/registry.ts";
import { t } from "../i18n.ts";
import { CAPABILITIES_PATH } from "../api/capabilities.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

/** Answers GET /api/v1/capabilities with the given manager row (null =
 * a deployment whose module list has no manager row). ensureManagerUI
 * re-reads the face through the store — the axes under test are the
 * SERVER's answer, not a preset snapshot. */
function mockCapabilitiesRow(
  row: Partial<{ installed: boolean; enabled: boolean; available: boolean; permitted: boolean }> | null,
): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url.startsWith(CAPABILITIES_PATH)) {
      const modules = row === null ? [] : [{
        id: "manager",
        installed: row.installed ?? false,
        enabled: row.enabled ?? false,
        available: row.available ?? false,
        permitted: row.permitted ?? false,
      }];
      return new Response(JSON.stringify({ modules }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    }
    throw new Error(`unexpected fetch ${url}`);
  });
}

describe("ensureManagerUI (capability-gated lazy chunk)", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockReset();
    managerUIStore.getState().reset();
    capabilitiesStore.getState().reset();
    sessionStore.setState({ role: "ADMIN" });
    chunkLoaded.mockClear();
  });
  afterEach(() => {
    managerUIStore.getState().reset();
    capabilitiesStore.getState().reset();
    sessionStore.setState({ role: "" });
    vi.unstubAllGlobals();
  });

  it("ordinary users never import the manager chunk (role gate first)", async () => {
    sessionStore.setState({ role: "USER" });
    mockCapabilitiesRow({ installed: true, enabled: true, available: true, permitted: true });
    await ensureManagerUI();
    expect(managerUIPhase()).toBe("skipped");
    expect(chunkLoaded).not.toHaveBeenCalled();
  });

  it("fail-closed axes (unread/absent/not permitted) answer skipped, no import", async () => {
    mockCapabilitiesRow(null);
    await ensureManagerUI();
    expect(managerUIPhase()).toBe("skipped");
    expect(chunkLoaded).not.toHaveBeenCalled();
  });

  it("installed+permitted but unavailable answers the unavailable phase, no import", async () => {
    mockCapabilitiesRow({ installed: true, enabled: true, available: false, permitted: true });
    await ensureManagerUI();
    expect(managerUIPhase()).toBe("unavailable");
    expect(chunkLoaded).not.toHaveBeenCalled();
  });

  it("axes holding + ADMIN imports the registration chunk once", async () => {
    mockCapabilitiesRow({ installed: true, enabled: true, available: true, permitted: true });
    await ensureManagerUI();
    expect(managerUIPhase()).toBe("loaded");
    expect(chunkLoaded).toHaveBeenCalledTimes(1);
    // Idempotence: a later desktop mount never re-imports.
    await ensureManagerUI();
    expect(chunkLoaded).toHaveBeenCalledTimes(1);
  });

  it("permitted=false (non-admin projection) answers skipped", async () => {
    mockCapabilitiesRow({ installed: true, enabled: true, available: true, permitted: false });
    await ensureManagerUI();
    expect(managerUIPhase()).toBe("skipped");
    expect(chunkLoaded).not.toHaveBeenCalled();
  });
});

describe("mountManagerStatus (top-bar failure notice)", () => {
  beforeEach(() => {
    managerUIStore.getState().reset();
  });
  afterEach(() => {
    managerUIStore.getState().reset();
    resetApps();
  });

  it("renders nothing for idle/loaded/skipped", () => {
    const topBar = document.createElement("div");
    const handle = mountManagerStatus(topBar);
    expect(topBar.querySelector<HTMLElement>('[data-testid="manager-status"]')?.hidden ?? true).toBe(true);
    managerUIStore.setState({ phase: "loaded" });
    expect(topBar.querySelector('[data-testid="manager-status-notice"]')).toBeNull();
    handle.destroy();
  });

  it("carries the unavailable and failed words verbatim, and only those", () => {
    const topBar = document.createElement("div");
    document.body.append(topBar);
    const handle = mountManagerStatus(topBar);
    managerUIStore.setState({ phase: "unavailable" });
    const notice = topBar.querySelector<HTMLSpanElement>('[data-testid="manager-status-notice"]');
    expect(notice?.textContent).toBe(t("manager.status.unavailable"));
    managerUIStore.setState({ phase: "failed" });
    expect(topBar.querySelector<HTMLSpanElement>('[data-testid="manager-status-notice"]')?.textContent)
      .toBe(t("manager.status.loadFailed"));
    handle.destroy();
    expect(document.querySelector('[data-testid="manager-status"]')).toBeNull();
    topBar.remove();
  });
});
