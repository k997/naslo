/*
 * Storage view — space topology rendering pins (naslo-d3z.6, architecture.md
 * §3.1 nested spaces / one-disk-many-spaces). Assertions bind data-testid;
 * expected copy comes from the en catalog; product data (space names,
 * fsUuids, deduped byte totals, relation kind tokens) is asserted VERBATIM.
 *
 *   - deduplicated aggregate: the total renders exactly what the server's
 *     deduped projection sent (1000, NOT the re-summed 2000) — the view
 *     never re-aggregates client-side (容量不重复累加, one truth);
 *   - group lines: members listed together with the group's ONE capacity;
 *     an unobserved group renders the unobserved label, never a byte count;
 *   - row relation badges: kind label + other space's name, one badge per
 *     relation;
 *   - destructive-operation warning: list warning lines + detail warning
 *     for the selected space (format/destroy/remove blast radius);
 *   - unwired face (404): honest unavailable note, no fabricated numbers,
 *     spaces/disks sections unaffected.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderStorageView, formatSize } from "./storageView.ts";
import { languageStore, en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME } from "../../api/client.ts";
import { managerPath } from "../../api/managerPlane.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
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

const SPACE_A = {
  uid: "spc-a",
  name: "archive",
  management: "External",
  availability: "Available",
  confirmedRevision: 0,
  observedRevision: 0,
  entityVersion: 1,
  drift: false,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

const SPACE_B = {
  uid: "spc-b",
  name: "vault",
  management: "External",
  availability: "Available",
  confirmedRevision: 0,
  observedRevision: 0,
  entityVersion: 1,
  drift: false,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

// Backend fixture: b's bound path nests under a's, same fsUuid (capacity
// re-carried). The aggregate counts the filesystem ONCE.
const TOPOLOGY = {
  spaces: [
    {
      spaceUid: "spc-a",
      relations: [
        { otherSpaceUid: "spc-b", kind: "CARRIES" },
        { otherSpaceUid: "spc-b", kind: "SHARED_BACKEND_FS" },
      ],
    },
    {
      spaceUid: "spc-b",
      relations: [
        { otherSpaceUid: "spc-a", kind: "NESTED_UNDER" },
        { otherSpaceUid: "spc-a", kind: "SHARED_BACKEND_FS" },
      ],
    },
  ],
  aggregate: {
    backendFsCount: 1,
    groups: [
      { fsUuid: "uuid-x", spaceUids: ["spc-a", "spc-b"], bytesTotal: 1000, observed: true },
    ],
    totalBytes: 1000,
    unobservedFs: 0,
    unboundSpaces: 0,
  },
};

function routeTopology(topology: unknown): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE_A, SPACE_B] });
    if (url === managerPath("/api/v1/storage/spaces/spc-a")) {
      return jsonResponse(200, { ...SPACE_A, binding: null });
    }
    if (url === managerPath("/api/v1/storage/spaces/spc-b")) {
      return jsonResponse(200, { ...SPACE_B, binding: null });
    }
    if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
    if (url === managerPath("/api/v1/storage/topology")) {
      if (typeof topology === "number") return new Response("404 page not found", { status: topology });
      return jsonResponse(200, topology);
    }
    throw new Error(`unexpected fetch ${url}`);
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  languageStore.getState().setLocale("en");
  for (const node of [...document.body.children]) node.remove();
});

function mount(): HTMLElement {
  const root = document.createElement("div");
  document.body.append(root);
  renderStorageView(root);
  return root;
}

describe("storage view space topology", () => {
  it("renders the deduplicated aggregate verbatim — total is the server's, not a re-sum", async () => {
    routeTopology(TOPOLOGY);
    const root = mount();
    await until(() => root.querySelector('[data-testid="storage-topology-summary"]') !== null, "topology summary");

    // §3.1 容量不重复累加: two spaces on one fs — the total is 1000 (the
    // server's deduped fact), never 2000 (a client-side re-sum).
    const total = root.querySelector('[data-testid="storage-topology-total"]');
    expect(total?.textContent).toBe(formatSize(1000));
    expect(root.querySelector('[data-testid="storage-topology-fscount"]')?.textContent).toBe("1");
    expect(root.querySelector('[data-testid="storage-topology-unobserved"]')?.textContent).toBe("0");
    expect(root.querySelector('[data-testid="storage-topology-unbound"]')?.textContent).toBe("0");

    // Group line: members listed together with the group's ONE capacity
    // and the counted-once label.
    const group = root.querySelector('[data-testid="storage-topology-group"]');
    expect(group?.textContent).toContain("uuid-x");
    expect(group?.textContent).toContain("archive, vault");
    expect(group?.textContent).toContain(en["storage.topology.countedOnce"]);
    expect(root.querySelector('[data-testid="storage-topology-group-bytes"]')?.textContent)
      .toBe(formatSize(1000));
  });

  it("renders an unobserved group as unobserved, never as a byte count", async () => {
    routeTopology({
      spaces: [{ spaceUid: "spc-a", relations: [] }],
      aggregate: {
        backendFsCount: 1,
        groups: [
          { fsUuid: "uuid-z", spaceUids: ["spc-a"], bytesTotal: 0, observed: false },
        ],
        totalBytes: 0,
        unobservedFs: 1,
        unboundSpaces: 0,
      },
    });
    const root = mount();
    await until(() => root.querySelector('[data-testid="storage-topology-group-unobserved"]') !== null,
      "unobserved group");
    expect(root.querySelector('[data-testid="storage-topology-group-unobserved"]')?.textContent)
      .toBe(en["storage.topology.groupUnobserved"]);
    expect(root.querySelector('[data-testid="storage-topology-group-bytes"]')).toBeNull();
    expect(root.querySelector('[data-testid="storage-topology-unobserved"]')?.textContent).toBe("1");
  });

  it("badges related spaces on rows and warns about destructive operations", async () => {
    routeTopology(TOPOLOGY);
    const root = mount();
    await until(() => root.querySelector('[data-testid="storage-topology-warning"]') !== null, "topology warning");

    // Row badges: one per relation, kind + other space's name.
    const badges = root.querySelectorAll('[data-testid="storage-space-relations-spc-b"] [data-relation-kind]');
    expect(badges).toHaveLength(2);
    const nested = root.querySelector<HTMLElement>(
      '[data-testid="storage-space-relations-spc-b"] [data-relation-kind="NESTED_UNDER"]');
    expect(nested?.textContent).toBe(`${en["storage.topology.kind.NESTED_UNDER"]} archive`);
    const shared = root.querySelector<HTMLElement>(
      '[data-testid="storage-space-relations-spc-b"] [data-relation-kind="SHARED_BACKEND_FS"]');
    expect(shared?.textContent).toBe(`${en["storage.topology.kind.SHARED_BACKEND_FS"]} archive`);

    // Destructive-operation warning: both related spaces listed.
    const warn = root.querySelector('[data-testid="storage-topology-warning"]');
    expect(warn?.textContent).toContain(en["storage.topology.warning"]);
    const lines = root.querySelectorAll('[data-testid="storage-topology-warning-line"]');
    expect(lines).toHaveLength(2);
  });

  it("warns on the detail view of a nested space", async () => {
    routeTopology(TOPOLOGY);
    const root = mount();
    await until(() => root.querySelectorAll('[data-testid="storage-space-row"]').length === 2, "rows");
    const rowB = root.querySelector<HTMLElement>('[data-space-uid="spc-b"]');
    rowB?.click();
    await until(() => root.querySelector('[data-testid="storage-detail-relations-warning"]') !== null,
      "detail warning");
    const warn = root.querySelector('[data-testid="storage-detail-relations-warning"]');
    expect(warn?.textContent).toContain(en["storage.topology.detailWarning"]);
    const nested = warn?.querySelector('[data-relation-kind="NESTED_UNDER"]');
    expect(nested?.textContent).toBe(`${en["storage.topology.kind.NESTED_UNDER"]} archive`);
  });

  it("renders the unwired face (404) as an honest unavailable note — no fabricated numbers", async () => {
    routeTopology(404);
    const root = mount();
    await until(() => root.querySelector('[data-testid="storage-topology-unavailable"]') !== null,
      "unavailable note");
    const note = root.querySelector('[data-testid="storage-topology-unavailable"]');
    expect(note?.textContent).toContain(en["storage.topology.unavailable"]);
    expect(note?.textContent).not.toContain("NOT_FOUND");
    expect(root.querySelector('[data-testid="storage-topology-error-details"]')?.hasAttribute("open")).toBe(false);
    expect(root.querySelector('[data-testid="storage-topology-error-details-code"]')?.textContent).toContain("INTERNAL");
    // No aggregate, no warning, no invented relations.
    expect(root.querySelector('[data-testid="storage-topology-summary"]')).toBeNull();
    expect(root.querySelector('[data-testid="storage-topology-warning"]')).toBeNull();
    expect(root.querySelector('[data-testid="storage-space-relations-spc-a"]')).toBeNull();
    // The rest of the view is unaffected.
    expect(root.querySelector('[data-testid="storage-spaces-list"]')).not.toBeNull();
  });

  it("renders a malformed 200 payload as unavailable — wire drift never crashes the view", async () => {
    // settingsApp.test.ts's catch-all stubs answer unknown URLs with a
    // 200 space-detail body: a truthy response WITHOUT the promised shape.
    // The view must land on the honest unavailable note (typed INTERNAL),
    // not throw (修前红: relationsOf crashed on topology.spaces undefined).
    routeTopology({ uid: "spc-a", drift: false, binding: null });
    const root = mount();
    await until(() => root.querySelector('[data-testid="storage-topology-unavailable"]') !== null,
      "unavailable note");
    const note = root.querySelector('[data-testid="storage-topology-unavailable"]');
    expect(note?.textContent).toContain(en["storage.topology.unavailable"]);
    expect(note?.textContent).not.toContain("malformed topology payload");
    expect(root.querySelector('[data-testid="storage-topology-error-details-message"]')?.textContent)
      .toContain("malformed topology payload");
    expect(root.querySelector('[data-testid="storage-topology-summary"]')).toBeNull();
    expect(root.querySelector('[data-testid="storage-spaces-list"]')).not.toBeNull();
  });
});
