/*
 * Admin view tests (naslo-6xx.6.1, §5.10 管理界面). Wire pins live in
 * api/media.test.ts + api/sharingAdmin.test.ts (the sharing plane's one
 * client since naslo-ccg.f); these pin the ADMIN flows:
 *
 *   - the library list renders the server's fields verbatim (name, type,
 *     mount path, sources, principals, refresh status, drift);
 *   - the ACL save PATCHes {allowedPrincipals} and re-renders from the
 *     server's read-back row (写后必观察, never the request intent);
 *   - scan polls the real instance-wide task state, retains it across row
 *     redraws, and does not queue another scan while running (§5.5);
 *   - delete goes through the strong-tier confirm (name retyped
 *     byte-exactly) before DELETE;
 *   - create offers only Active shared folders, prefills the §5.5 curated
 *     mount mapping (/naslo/media/<uid>, editable), applies ONE principal
 *     set to every picked folder (§5.5.1) and renders the created row
 *     from the server's response;
 *   - a create missing name/folders issues no request (the server's 422s
 *     are pre-echoed locally as SCHEMA_INVALID);
 *   - every refusal renders in place verbatim.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderAdminView, defaultMountPath } from "./adminView.ts";
import { t } from "../../i18n.ts";
import { managerPath } from "../../api/managerPlane.ts";
import { formatRefusal } from "../../ui/refusal.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };
function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }));
}
function bodies(url: string, method?: string): Array<Record<string, unknown>> {
  return calls()
    .filter((c) => c.url === url && (method === undefined || c.init.method === method))
    .map((c) => JSON.parse(String(c.init.body)) as Record<string, unknown>);
}

function byTestId(id: string): HTMLElement {
  const node = document.querySelector(`[data-testid="${id}"]`);
  if (node === null) throw new Error(`no [data-testid="${id}"]`);
  return node as HTMLElement;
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

const LIBS = {
  libraries: [
    {
      libraryUid: "lib1", name: "Movies", collectionType: "movies", mountPath: "/naslo/media/sf_movies",
      sharedFolders: ["sf_movies"], allowedPrincipals: ["p1"], refreshStatus: "Idle",
      drift: "paths edited upstream",
    },
  ],
};
const FOLDERS = {
  folders: [
    { uid: "sf_movies", name: "movies", spaceUid: "sp1", path: "movies", readOnly: true, status: "Active", entityVersion: 2, createdAt: "2026-10-05T00:00:00Z", updatedAt: "2026-10-05T00:00:00Z" },
    { uid: "sf_dead", name: "gone", spaceUid: "sp1", path: "gone", readOnly: false, status: "Deleted", entityVersion: 9, createdAt: "2026-10-05T00:00:00Z", updatedAt: "2026-10-05T00:00:00Z" },
  ],
};
const CREATED = {
  libraryUid: "lib9", name: "New Lib", collectionType: "tvshows", mountPath: "/naslo/media/sf_movies",
  sharedFolders: ["sf_movies"], allowedPrincipals: ["p2"], refreshStatus: "Idle",
};

let content: HTMLElement;
let teardown: (() => void) | null = null;

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.body.innerHTML = '<div id="app"></div>';
  const app = document.getElementById("app");
  if (app === null) throw new Error("no #app");
  content = document.createElement("div");
  app.append(content);
  teardown = null;
});

afterEach(() => {
  teardown?.();
  teardown = null;
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function mountAdmin(): void {
  const handle = renderAdminView({ winId: "w1", content, navigate: () => {}, back: () => {}, adminVisible: true });
  teardown = handle.teardown;
}

function routeStandard(): void {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    if (url === "/api/media/libraries" && method === "GET") return jsonResponse(200, LIBS);
    if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
    throw new Error(`unexpected fetch ${url} ${method}`);
  });
}

describe("library list", () => {
  it("renders the server's fields verbatim, drift included", async () => {
    routeStandard();
    mountAdmin();
    await until(() => byTestId("media-admin-row-w1-lib1") !== null, "library row");
    expect(byTestId("media-admin-name-w1-lib1").textContent).toBe("Movies");
    expect(byTestId("media-admin-facts-w1-lib1").textContent).toBe(
      "movies · /naslo/media/sf_movies · sf_movies · " + t("media.admin.drift") + ": paths edited upstream",
    );
    expect(byTestId("media-admin-refresh-w1-lib1").textContent).toBe(
      t("media.admin.refreshStatus") + ": Idle",
    );
  });

  it("renders the empty state when no libraries exist", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/libraries") return jsonResponse(200, { libraries: [] });
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
      throw new Error(`unexpected fetch ${url}`);
    });
    mountAdmin();
    await until(() => byTestId("media-admin-empty-w1").hidden === false, "empty state");
    expect(byTestId("media-admin-empty-w1").textContent).toBe(t("media.admin.empty"));
  });
});

describe("ACL", () => {
  it("PATCHes {allowedPrincipals} and re-renders from the server's read-back", async () => {
    routeStandard();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/media/libraries/lib1" && method === "PATCH") {
        return jsonResponse(200, { ...LIBS.libraries[0], allowedPrincipals: ["p2", "p3"] });
      }
      if (url === "/api/media/libraries" && method === "GET") return jsonResponse(200, LIBS);
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    mountAdmin();
    await until(() => byTestId("media-admin-acl-input-w1-lib1") !== null, "acl input");
    const input = byTestId("media-admin-acl-input-w1-lib1") as HTMLInputElement;
    expect(input.value).toBe("p1");
    input.value = "p2, p3,";
    byTestId("media-admin-acl-save-w1-lib1").click();
    await until(() => (byTestId("media-admin-acl-input-w1-lib1") as HTMLInputElement).value === "p2, p3", "read-back render");
    expect(bodies("/api/media/libraries/lib1", "PATCH")).toEqual([{ allowedPrincipals: ["p2", "p3"] }]);
  });
});

describe("scan", () => {
  it("polls the global task to idle, keeps state across row redraws, and avoids duplicate starts", async () => {
    let statusReads = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/media/libraries/lib1/scan" && method === "POST") {
        return jsonResponse(200, { running: true, progressPercentage: 42.5 });
      }
      if (url === "/api/media/scan" && method === "GET") {
        statusReads++;
        return jsonResponse(200, { running: false });
      }
      if (url === "/api/media/libraries/lib1" && method === "PATCH") {
        return jsonResponse(200, { ...LIBS.libraries[0], allowedPrincipals: ["p2"] });
      }
      if (url === "/api/media/libraries" && method === "GET") return jsonResponse(200, LIBS);
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    mountAdmin();
    await until(() => byTestId("media-admin-scan-w1-lib1") !== null, "scan button");
    vi.useFakeTimers();
    byTestId("media-admin-scan-w1-lib1").click();
    byTestId("media-admin-scan-w1-lib1").dispatchEvent(new MouseEvent("click", { bubbles: true }));
    for (let i = 0; i < 12; i++) await Promise.resolve();
    expect(byTestId("media-admin-scanstate-w1-lib1").textContent).toBe("Scanning 42.5%");
    expect((byTestId("media-admin-scan-w1-lib1") as HTMLButtonElement).disabled).toBe(true);

    // A running scan survives renderRows() after an ACL read-back.
    (byTestId("media-admin-acl-input-w1-lib1") as HTMLInputElement).value = "p2";
    byTestId("media-admin-acl-save-w1-lib1").click();
    for (let i = 0; i < 12; i++) await Promise.resolve();
    expect(byTestId("media-admin-scanstate-w1-lib1").textContent).toBe("Scanning 42.5%");

    // The first click posts once; the in-flight repeated click was ignored.
    expect(bodies("/api/media/libraries/lib1/scan", "POST")).toEqual([{}]);

    await vi.advanceTimersByTimeAsync(5000);
    expect(statusReads).toBe(1);
    expect(byTestId("media-admin-scanstate-w1-lib1").textContent).toBe("Not running.");
    expect((byTestId("media-admin-scan-w1-lib1") as HTMLButtonElement).disabled).toBe(false);
    await vi.advanceTimersByTimeAsync(10000);
    expect(statusReads).toBe(1);

    // A later request can start after the terminal observation. Teardown
    // then cancels that scan's polling timer.
    byTestId("media-admin-scan-w1-lib1").click();
    for (let i = 0; i < 12; i++) await Promise.resolve();
    expect(bodies("/api/media/libraries/lib1/scan", "POST")).toHaveLength(2);
    teardown?.();
    teardown = null;
    await vi.advanceTimersByTimeAsync(5000);
    expect(statusReads).toBe(1);
  });
});

describe("scan polling hidden backoff (naslo-3vfv ④)", () => {
  it("skips poll fetches while document.hidden and refreshes immediately on re-visible", async () => {
    let statusReads = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/media/libraries/lib1/scan" && method === "POST") {
        return jsonResponse(200, { running: true, progressPercentage: 10 });
      }
      if (url === "/api/media/scan" && method === "GET") {
        statusReads++;
        return jsonResponse(200, { running: true, progressPercentage: 10 });
      }
      if (url === "/api/media/libraries" && method === "GET") return jsonResponse(200, LIBS);
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    mountAdmin();
    await until(() => byTestId("media-admin-scan-w1-lib1") !== null, "scan button");
    vi.useFakeTimers();
    byTestId("media-admin-scan-w1-lib1").click();
    for (let i = 0; i < 12; i++) await Promise.resolve();
    expect(byTestId("media-admin-scanstate-w1-lib1").textContent).toBe("Scanning 10%");
    expect(statusReads).toBe(0);

    // Hidden: nothing fetches — not at the visible cadence, not at the
    // backed-off cadence (taskCenter.ts precedent: hidden ticks skip
    // their work).
    const hiddenSpy = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(5000);
    expect(statusReads).toBe(0);
    await vi.advanceTimersByTimeAsync(30000);
    expect(statusReads).toBe(0);

    // Re-visible: the visibilitychange leg refreshes immediately, then
    // the visible cadence resumes.
    hiddenSpy.mockRestore();
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(statusReads).toBe(1);
    await vi.advanceTimersByTimeAsync(5000);
    expect(statusReads).toBe(2);
  });
});

describe("delete", () => {
  it("requires the strong confirm (exact name) then DELETEs and re-renders", async () => {
    routeStandard();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/media/libraries/lib1" && method === "DELETE") return new Response(null, { status: 204 });
      if (url === "/api/media/libraries" && method === "GET") return jsonResponse(200, LIBS);
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    mountAdmin();
    await until(() => byTestId("media-admin-delete-w1-lib1") !== null, "delete button");

    // Leg 1: the confirm button stays DISABLED until the name is retyped
    // byte-exactly; cancel closes without any DELETE.
    byTestId("media-admin-delete-w1-lib1").click();
    await until(() => byTestId("confirm-dialog") !== null, "confirm dialog");
    expect(byTestId("confirm-resource-name").textContent).toBe("Movies"); // product data, verbatim
    const okBtn = byTestId("confirm-ok") as HTMLButtonElement;
    expect(okBtn.disabled).toBe(true);
    (byTestId("confirm-input") as HTMLInputElement).value = "movies";
    (byTestId("confirm-input") as HTMLInputElement).dispatchEvent(new Event("input"));
    expect(okBtn.disabled).toBe(true); // case-sensitive byte equality
    byTestId("confirm-cancel").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
    expect(calls().some((c) => c.url === "/api/media/libraries/lib1" && c.init.method === "DELETE")).toBe(false);

    // Leg 2: exact name arms the confirm; DELETE runs and the row leaves.
    byTestId("media-admin-delete-w1-lib1").click();
    await until(() => byTestId("confirm-dialog") !== null, "confirm dialog again");
    const okBtn2 = byTestId("confirm-ok") as HTMLButtonElement;
    const input2 = byTestId("confirm-input") as HTMLInputElement;
    input2.value = "Movies";
    input2.dispatchEvent(new Event("input"));
    await until(() => okBtn2.disabled === false, "confirm armed");
    okBtn2.click();
    await until(() => document.querySelector('[data-testid="media-admin-row-w1-lib1"]') === null, "row gone");
    expect(calls().some((c) => c.url === "/api/media/libraries/lib1" && c.init.method === "DELETE")).toBe(true);
    await until(() => byTestId("media-admin-empty-w1").hidden === false, "empty state");
  });
});

describe("create", () => {
  it("offers Active folders only, prefills the §5.5 mount mapping, POSTs the pinned body", async () => {
    routeStandard();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/media/libraries" && method === "POST") return jsonResponse(201, CREATED);
      if (url === "/api/media/libraries" && method === "GET") return jsonResponse(200, LIBS);
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    mountAdmin();
    const cb = (await new Promise<HTMLInputElement>((resolve) => {
      const check = (): void => {
        const node = document.querySelector<HTMLInputElement>('[data-testid="media-admin-folder-w1-sf_movies"]');
        if (node !== null) resolve(node);
        else setTimeout(check, 5);
      };
      check();
    }));
    // Tombstoned folder is not offered.
    expect(document.querySelector('[data-testid="media-admin-folder-w1-sf_dead"]')).toBeNull();
    cb.checked = true;
    cb.dispatchEvent(new Event("change"));
    expect((byTestId("media-admin-mount-w1-sf_movies") as HTMLInputElement).value).toBe(defaultMountPath("sf_movies"));
    expect(defaultMountPath("sf_movies")).toBe("/naslo/media/sf_movies");

    (byTestId("media-admin-create-name-w1") as HTMLInputElement).value = "New Lib";
    (byTestId("media-admin-create-type-w1") as HTMLInputElement).value = "tvshows";
    (byTestId("media-admin-create-principals-w1") as HTMLInputElement).value = "p2";
    byTestId("media-admin-create-submit-w1").click();
    await until(() => document.querySelector('[data-testid="media-admin-row-w1-lib9"]') !== null, "created row");
    expect(bodies("/api/media/libraries", "POST")).toEqual([
      {
        name: "New Lib",
        collectionType: "tvshows",
        folders: [{ id: "sf_movies", mountPath: "/naslo/media/sf_movies", allowedPrincipals: ["p2"] }],
      },
    ]);
    expect(byTestId("media-admin-name-w1-lib9").textContent).toBe("New Lib");
  });

  it("issues no request when name or folders are missing (pre-echoed SCHEMA_INVALID)", async () => {
    routeStandard();
    mountAdmin();
    await until(() => byTestId("media-admin-create-submit-w1") !== null, "create form");
    byTestId("media-admin-create-submit-w1").click();
    const expected = formatRefusal("SCHEMA_INVALID", t("media.admin.create.missing"));
    await until(() => byTestId("media-admin-error-w1").textContent === expected, "local refusal");
    // The pre-echo rides the layered face too (naslo-lcmj): mapped lead +
    // folded technical record around the verbatim alert line.
    expect(byTestId("media-admin-error-w1-message").textContent).toBe(t("errmap.SCHEMA_INVALID.message"));
    expect(byTestId("media-admin-error-w1-action").textContent).toBe(t("errmap.SCHEMA_INVALID.action"));
    expect((byTestId("media-admin-error-w1-details") as HTMLDetailsElement).open).toBe(false);
    expect(calls().some((c) => c.url === "/api/media/libraries" && c.init.method === "POST")).toBe(false);
  });
});

describe("refusals", () => {
  it("renders a libraries refusal verbatim in place", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/libraries") {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } });
      }
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, FOLDERS);
      throw new Error(`unexpected fetch ${url}`);
    });
    mountAdmin();
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    await until(() => byTestId("media-admin-error-w1").textContent === expected, "verbatim refusal");
    // Layered face (naslo-lcmj): mapped human message + suggested action
    // lead, the verbatim line in the middle, the technical record folded away,
    // and the box's own re-observe entry. The wrapper owns the alert role.
    expect(byTestId("media-admin-error-w1-message").textContent).toBe(t("errmap.PERMISSION_DENIED.message"));
    expect(byTestId("media-admin-error-w1-action").textContent).toBe(t("errmap.PERMISSION_DENIED.action"));
    expect(byTestId("media-admin-error-w1").closest(".naslo-refusal")?.getAttribute("role")).toBe("alert");
    expect(byTestId("media-admin-error-w1").getAttribute("role")).toBeNull();
    expect((byTestId("media-admin-error-w1-details") as HTMLDetailsElement).open).toBe(false);
    byTestId("media-admin-error-w1-retry").click();
    await until(() =>
      calls().filter((c) => c.url === "/api/media/libraries" && (c.init.method ?? "GET") === "GET").length >= 2,
    "relist on retry");
  });
});
