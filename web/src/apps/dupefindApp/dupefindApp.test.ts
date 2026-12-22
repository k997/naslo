/*
 * Dupefind App component tests (naslo-z5cpk). Assertions bind
 * data-testid only; expected copy comes from the main catalog (en) —
 * switching language never breaks a test; product data (root ids/names,
 * paths, server refusal envelopes) is asserted VERBATIM. Coverage:
 *
 *   - registration: the app is a CORE built-in with id "dupefind",
 *     NOT adminOnly (the ticket-A philosophy: honest presentation +
 *     per-subject data faces), hangs on NO manager module axis, and its
 *     title is a catalog-bound key resolving in BOTH locales;
 *   - fragment parity: every dupefind.* key resolves in both locales;
 *   - roots face: rows from GET /dupefind/roots (name + verbatim id),
 *     the honest empty word when the covered set is empty;
 *   - start gating: no selection → disabled; a selection enables;
 *   - submit: POST {rootIds} (no budget — server defaults), the 202 row
 *     starts the progress poll (state + count pinned), a wire-drifted
 *     kind surfaces instead of proceeding;
 *   - report: succeeded settles into the summary (groups/wasted/walked/
 *     skipped), the truncated disclosure bar renders for a truncated
 *     result (and does NOT for a full one), groups render with wasted/
 *     count/size, the keepSeq member carries the display-only badge,
 *     non-succeeded settles render the row's own words.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DUPEFIND_COPY_KEYS, renderDupefindApp } from "./dupefindApp.ts";
import { getApp, listApps, resetApps } from "../registry.ts";
import { ensureBuiltInAppsRegistered, resetBuiltInRegistrationFlag, dupefindApp } from "../builtins.ts";
import { en, translate } from "../../i18n.ts";
import type { WindowRecord } from "../../wm/types.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

interface Routed {
  prefix: string;
  respond: (init?: RequestInit) => Response | Promise<Response>;
}

let routed: Routed[] = [];

function route(prefix: string, respond: (init?: RequestInit) => Response | Promise<Response>): void {
  routed = routed.filter((r) => r.prefix !== prefix);
  routed.push({ prefix, respond });
}

function routeJson(prefix: string, status: number, body: unknown): void {
  route(prefix, () => jsonResponse(status, body));
}

const scanRow = {
  uid: "op-dpf-1",
  kind: "files.dupefind.scan",
  target: "files.dupefind/scan",
  state: "queued",
  danger: "NORMAL",
  confirm: "NOT_REQUIRED",
  progressDone: 0,
  progressTotal: 0,
  createdAt: "2026-11-17T00:00:00.000Z",
  updatedAt: "2026-11-17T00:00:00.000Z",
};

function settledRow(overrides: Record<string, unknown>): Record<string, unknown> {
  return {
    ...scanRow,
    state: "succeeded",
    finishedAt: "2026-11-17T00:01:00.000Z",
    ...overrides,
  };
}

const fullResult = {
  truncated: false,
  filesWalked: 5,
  filesSizeClustered: 4,
  filesPartiallyHashed: 4,
  filesFullyHashed: 2,
  skippedNonRegular: 1,
  groupsFound: 1,
  wastedBytes: 4096,
};

const groupsPage = {
  groups: [
    {
      seq: 1,
      digest: "ab".repeat(32),
      size: 4096,
      count: 2,
      wastedBytes: 4096,
      keepSeq: 2,
    },
  ],
  complete: true,
};

const membersPage = {
  members: [
    { seq: 1, rootId: "spc-a", relPath: "docs/a.bin", size: 4096, mtimeNs: 1700000000000000000, ino: 42 },
    { seq: 2, rootId: "spc-b", relPath: "backup/a.bin", size: 4096, mtimeNs: 1690000000000000000, ino: 43 },
  ],
  complete: true,
};

function recordFixture(): WindowRecord {
  return {
    id: "w-dpf",
    appId: "dupefind",
    resourceKey: "",
    status: "normal",
    geometry: { x: 0, y: 0, w: 960, h: 620 },
    restoreGeometry: null,
    z: 1,
  };
}

function q(root: ParentNode, testid: string): HTMLElement {
  const node = root.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false;
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

beforeEach(() => {
  document.body.replaceChildren();
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  fetchMock.mockImplementation((input: unknown) => {
    const url = String(input);
    // Longest matching prefix wins (the dashboardApp.test.ts discipline):
    // the members route must not be captured by the groups pin.
    let best: Routed | undefined;
    for (const r of routed) {
      if (url.startsWith(r.prefix) && (best === undefined || r.prefix.length > best.prefix.length)) {
        best = r;
      }
    }
    if (best !== undefined) return Promise.resolve(best.respond());
    return Promise.reject(new Error(`unrouted fetch: ${url}`));
  });
  routed = [];
  resetApps();
  resetBuiltInRegistrationFlag();
  ensureBuiltInAppsRegistered();
});

afterEach(() => {
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  resetApps();
  resetBuiltInRegistrationFlag();
});

describe("dupefind app registration", () => {
  it("registers as a core built-in with the pinned optional-tool shape", () => {
    expect(listApps().map((a) => a.id)).toContain("dupefind");
    expect(getApp("dupefind")).toBe(dupefindApp);
    // Optional tool: NOT adminOnly (roleSeesApp default visibility; the
    // per-subject authorization lives on the API faces), NO manager
    // module axis, one report workbench per session.
    expect(dupefindApp.adminOnly).toBeUndefined();
    expect(dupefindApp.module).toBeUndefined();
    expect(dupefindApp.policy).toBe("singleton");
    expect(dupefindApp.titleKey).toBe("app.dupefind.title");
  });

  it("dupefind copy keys resolve in both locales (fragment parity)", () => {
    expect(DUPEFIND_COPY_KEYS.length).toBeGreaterThan(0);
    for (const key of DUPEFIND_COPY_KEYS) {
      expect(translate("en", key)).toBeTypeOf("string");
      expect(translate("zh", key)).toBeTypeOf("string");
    }
  });

  it("keeps the en source words pinned (copy contract)", () => {
    expect(en["dupefind.action.start"]).toBe("Find duplicates");
    expect(en["dupefind.keep.badge"]).toBe("Suggested to keep");
    expect(en["dupefind.roots.empty"]).toBe("No storage spaces are available to you yet.");
  });
});

describe("dupefind app rendering", () => {
  it("renders the roots face with verbatim ids and names", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, {
      roots: [{ id: "spc-a", name: "Storage A" }, { id: "spc-b", name: "Vault B" }],
    });
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="dupefind-root-row"]').length === 2, "roots rows");
    const names = [...root.querySelectorAll('[data-testid="dupefind-root-name"]')].map((n) => n.textContent);
    expect(names).toEqual(["Storage A", "Vault B"]);
    const checks = [...root.querySelectorAll<HTMLInputElement>('input[data-testid="dupefind-root-check"]')];
    expect(checks.map((c) => c.dataset["rootId"])).toEqual(["spc-a", "spc-b"]);
  });

  it("renders the honest empty word when no space is covered", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, { roots: [] });
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="dupefind-roots-empty"]') !== null, "empty roots");
    expect(q(root, "dupefind-roots-empty").textContent).toBe(en["dupefind.roots.empty"]);
    expect((q(root, "dupefind-start") as HTMLButtonElement).disabled).toBe(true);
  });

  it("gates the start verb on a selection and submits the picked roots", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, {
      roots: [{ id: "spc-a", name: "Storage A" }],
    });
    routeJson("/api/v1/files/dupefind/scans", 202, scanRow);
    routeJson("/api/v1/operations/op-dpf-1", 200, {
      ...scanRow,
      state: "running",
      progressDone: 3,
      progressTotal: 0,
    });
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="dupefind-root-row"]').length === 1, "roots rows");
    const start = q(root, "dupefind-start") as HTMLButtonElement;
    expect(start.disabled).toBe(true);
    const check = root.querySelector<HTMLInputElement>('input[data-testid="dupefind-root-check"]');
    check?.click();
    expect(start.disabled).toBe(false);
    start.click();
    await until(() => fetchMock.mock.calls.some((c) => String(c[0]).endsWith("/api/v1/files/dupefind/scans")), "submit");
    const submitCall = fetchMock.mock.calls.find((c) => String(c[0]).endsWith("/api/v1/files/dupefind/scans"));
    expect(submitCall).toBeDefined();
    expect(String(submitCall?.[0])).toBe("/api/v1/files/dupefind/scans");
    expect(submitCall?.[1]?.method).toBe("POST");
    // No client-side budget: the server's pinned defaults apply.
    expect(JSON.parse(String(submitCall?.[1]?.body))).toEqual({ rootIds: ["spc-a"] });
    // The 202 row drives the progress face (state + count from the poll).
    await until(() => q(root, "dupefind-progress-state").textContent === "running", "progress state");
    expect(q(root, "dupefind-progress-count").textContent).toBe("3");
  });

  it("renders the report after success: summary, groups, keepSeq badge", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, { roots: [{ id: "spc-a", name: "Storage A" }] });
    routeJson("/api/v1/files/dupefind/scans", 202, scanRow);
    routeJson("/api/v1/files/dupefind/scans/op-dpf-1/groups", 200, groupsPage);
    routeJson("/api/v1/files/dupefind/scans/op-dpf-1/groups/1/members", 200, membersPage);
    routeJson("/api/v1/operations/op-dpf-1", 200, settledRow({ result: fullResult }));
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="dupefind-root-row"]').length === 1, "roots rows");
    root.querySelector<HTMLInputElement>('input[data-testid="dupefind-root-check"]')?.click();
    q(root, "dupefind-start").click();
    await until(() => root.querySelectorAll('[data-testid="dupefind-group-row"]').length === 1, "groups");
    // Summary (en source words; counts from the server's result_json).
    expect(q(root, "dupefind-summary-groups").textContent).toBe("Duplicate groups: 1");
    expect(q(root, "dupefind-summary-wasted").textContent).toBe("Wasted space: 4 KiB");
    expect(q(root, "dupefind-summary-walked").textContent).toBe("Files scanned: 5");
    expect(q(root, "dupefind-summary-skipped").textContent).toBe("Skipped links/special: 1");
    // Old-shape result rows carry no engine word — no engine span (如实缺席,不回填).
    expect(root.querySelector('[data-testid="dupefind-summary-engine"]')).toBeNull();
    // A full scan shows NO truncated bar.
    expect(q(root, "dupefind-truncated").hasAttribute("hidden")).toBe(true);
    // Group row pins.
    expect(q(root, "dupefind-group-wasted").textContent).toBe("wasted 4 KiB");
    expect(q(root, "dupefind-group-count").textContent).toBe("2 files");
    // keepSeq badge is display-only and rides the keepSeq member.
    q(root, "dupefind-group-toggle").click();
    await until(() => root.querySelectorAll('[data-testid="dupefind-member-row"]').length === 2, "members");
    const badges = [...root.querySelectorAll('[data-testid="dupefind-keep-badge"]')];
    expect(badges.length).toBe(1);
    expect(badges[0]?.textContent).toBe(en["dupefind.keep.badge"]);
    const rows = [...root.querySelectorAll('[data-testid="dupefind-member-row"]')];
    expect(rows[1]?.querySelector('[data-testid="dupefind-member-path"]')?.textContent).toBe("backup/a.bin");
  });

  it("discloses the fclones engine word and version in the summary", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, { roots: [{ id: "spc-a", name: "Storage A" }] });
    routeJson("/api/v1/files/dupefind/scans", 202, scanRow);
    routeJson("/api/v1/files/dupefind/scans/op-dpf-1/groups", 200, groupsPage);
    routeJson("/api/v1/files/dupefind/scans/op-dpf-1/groups/1/members", 200, membersPage);
    routeJson("/api/v1/operations/op-dpf-1", 200, settledRow({
      result: {
        ...fullResult,
        engine: "fclones",
        fclonesVersion: "0.35.0",
        fclonesSkipped: 2,
        filesSizeClustered: 0,
        filesPartiallyHashed: 0,
        filesFullyHashed: 0,
      },
    }));
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="dupefind-root-row"]').length === 1, "roots rows");
    root.querySelector<HTMLInputElement>('input[data-testid="dupefind-root-check"]')?.click();
    q(root, "dupefind-start").click();
    await until(() => q(root, "dupefind-summary-engine") !== null, "engine span");
    expect(q(root, "dupefind-summary-engine").textContent).toBe("Engine: fclones0.35.0");
  });

  it("shows the truncated disclosure bar for a budget-touched scan", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, { roots: [{ id: "spc-a", name: "Storage A" }] });
    routeJson("/api/v1/files/dupefind/scans", 202, scanRow);
    routeJson("/api/v1/files/dupefind/scans/op-dpf-1/groups", 200, { groups: [], complete: true });
    routeJson("/api/v1/operations/op-dpf-1", 200, settledRow({
      result: { ...fullResult, truncated: true, truncatedBy: "maxFiles", groupsFound: 0, wastedBytes: 0 },
    }));
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="dupefind-root-row"]').length === 1, "roots rows");
    root.querySelector<HTMLInputElement>('input[data-testid="dupefind-root-check"]')?.click();
    q(root, "dupefind-start").click();
    await until(() => !q(root, "dupefind-truncated").hasAttribute("hidden"), "truncated bar");
    expect(q(root, "dupefind-truncated-word").textContent).toBe(
      en["dupefind.truncated.banner"].replace("{by}", "maxFiles"),
    );
  });

  it("renders a failed settle with the row's own words, never a fabricated retry", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, { roots: [{ id: "spc-a", name: "Storage A" }] });
    routeJson("/api/v1/files/dupefind/scans", 202, scanRow);
    routeJson("/api/v1/operations/op-dpf-1", 200, {
      ...scanRow,
      state: "failed",
      errorMessage: "files: dupefind scan root is not addressable",
    });
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="dupefind-root-row"]').length === 1, "roots rows");
    root.querySelector<HTMLInputElement>('input[data-testid="dupefind-root-check"]')?.click();
    q(root, "dupefind-start").click();
    await until(() => root.querySelector('[data-testid="dupefind-settled-error"]') !== null, "settled error");
    expect(q(root, "dupefind-settled-error").textContent).toBe(
      "failed: files: dupefind scan root is not addressable",
    );
    // A new start is available again (the scan is re-runnable).
    const start = q(root, "dupefind-start") as HTMLButtonElement;
    expect(start.disabled).toBe(false);
  });

  it("surfaces a wire-drifted kind instead of proceeding", async () => {
    routeJson("/api/v1/files/dupefind/roots", 200, { roots: [{ id: "spc-a", name: "Storage A" }] });
    routeJson("/api/v1/files/dupefind/scans", 202, { ...scanRow, kind: "files.copy" });
    const root = renderDupefindApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="dupefind-root-row"]').length === 1, "roots rows");
    root.querySelector<HTMLInputElement>('input[data-testid="dupefind-root-check"]')?.click();
    q(root, "dupefind-start").click();
    await until(() => root.querySelector('[data-testid="dupefind-wire-error"]') !== null, "wire error");
    expect(q(root, "dupefind-wire-error-message") !== null).toBe(true);
  });
});
