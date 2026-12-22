/*
 * DLNA(Gerbera) plane component tests (naslo-mn89). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product
 * data (axis words, container facts, receipts, refusal text) is asserted
 * VERBATIM. The wire itself is pinned in api/gerbera.test.ts; this file
 * covers the RENDERING and the write loops:
 *
 *  - the observation renders every axis verbatim (face probe / L2 files
 *    / L3 bytes / container / occupancy) and the pre-first-landing shape
 *    (planPersisted=false) renders the honest absence, not invented axes;
 *  - VERB CONDITIONAL RENDERING: Deploy exists only when a plan
 *    generation is persisted; Stop exists only when the container is
 *    present (removal of an absent container is the server's idempotent
 *    fact, not a button this face invents for every state);
 *  - plan submit: PUT with the typed body (ExpectedDigest baseline seam;
 *    sources as folderUid+name — no host paths), success re-observes,
 *    the receipt carries the restartPending honesty note and the NEW
 *    baseline digest;
 *  - capability absence (naslo-ipkw7.5): a 404 whose body is NOT a naslo
 *    envelope means the route is not wired in this deployment, so the
 *    plane renders the empty state instead of a form that can only fail;
 *    a typed NOT_FOUND envelope stays on the refusal path (a mounted face
 *    said "no such backend");
 *  - 实例内部化 (naslo-mu545): the plane resolves the provider's
 *    registered backend itself and observes it ON MOUNT — no instance
 *    input/datalist/Observe button/instance table; the rendered text never
 *    contains `pin-`, `NASCreated`, `Confirmed` or `Disputed`; several
 *    backends render one minimal "Backend N" select;
 *  - deploy/stop receipts: state words verbatim; the unknown state says
 *    re-observe (never a blind re-issue); stop states the files-stay
 *    fact (stopping management is not destruction);
 *  - a typed 403 AUTHORIZATION_REQUIRED renders its impact face
 *    VERBATIM with the console pointer.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderGerberaPlane } from "./gerberaPlane.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME } from "../../api/client.ts";
import { managerPath } from "../../api/managerPlane.ts";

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

function callsTo(path: string): FetchCall[] {
  return calls().filter((c) => c.url === path);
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

function bodyOf(call: FetchCall): unknown {
  if (call.init.body === undefined || call.init.body === null) return undefined;
  return JSON.parse(String(call.init.body));
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

const UID = "pin-gerbera-000001";
const OBS_URL = managerPath(`/api/v1/sharing/gerbera/instances/${UID}/observation`);
const REGISTRY_URL = managerPath("/api/v1/sharing/instances");
const REGISTRY_ROW = {
  instanceUid: UID, provider: "gerbera",
  creation: "NASCreated", identityState: "Confirmed",
  creationMarker: "/var/lib/naslo/sharing/gerbera/plan.json",
  createdAt: "2026-11-11T00:00:00.000000000Z", updatedAt: "2026-11-11T00:00:00.000000000Z",
};
const PLAN_URL = managerPath(`/api/v1/sharing/gerbera/instances/${UID}/plan`);
// naslo-bag6p: content sources are PICKED from the shared folders this NAS
// serves — the plane reads the roots and their folders.
const ROOTS_URL = "/api/v1/roots";
const ROOT_FOLDERS_URL = "/api/v1/roots/root-1/folders";
const ROOTS = { roots: [{ uid: "root-1", name: "primary", path: "/srv/nas", provider: "core",
  status: "REGISTERED", availability: "Available", createdAt: "2026-11-11T00:00:00Z" }] };
const FOLDERS = { folders: [{ uid: "shf-1", rootUid: "root-1", name: "media", path: "/srv/nas/media",
  readOnly: false, protocolHidden: false, uiHidden: false, entityVersion: 1,
  createdAt: "2026-11-11T00:00:00Z", updatedAt: "2026-11-11T00:00:00Z" }] };
const DEPLOY_URL = managerPath(`/api/v1/sharing/gerbera/instances/${UID}/deploy`);
const STOP_URL = managerPath(`/api/v1/sharing/gerbera/instances/${UID}/stop`);

const OBSERVATION = {
  instanceUid: UID,
  planPersisted: true,
  planDigest: "eee555",
  availability: "Unknown",
  face: { outcome: "Served", observedFriendlyName: "naslo", observedUDN: "uuid:1234" },
  plan: { outcome: "Valid" },
  config: { outcome: "Valid" },
  renderedPlan: { outcome: "Match", expectedDigest: "eee555", observedDigest: "eee555" },
  renderedConfig: { outcome: "Drift", diagnosis: "config.xml rewritten outside NAS" },
  container: { present: true, running: true, status: "Up 2 hours" },
  occupancy: { udpOccupied: true, udpHolders: ["gerbera"], tcpOccupied: false },
};

/** The pre-first-landing shape: no plan, no container, no axes. */
const OBSERVATION_FRESH = {
  instanceUid: UID,
  planPersisted: false,
  detail: "no plan persisted yet (first landing pending)",
};

const PLAN_RECEIPT = {
  state: "applied",
  planDigest: "fff666",
  configDigest: "aaa111",
  restartPending: true,
};

const DEPLOY_RECEIPT = {
  state: "deployed",
  container: { present: true, running: true },
  face: { outcome: "Served", observedFriendlyName: "naslo", observedUDN: "uuid:1234" },
};

const STOP_RECEIPT = {
  state: "stopped",
  container: { present: false, running: false },
};

/** Mounts the plane over a routed mock; the mount auto-observes the first
 * registered backend (naslo-mu545 — no operator input). */
async function openObserved(
  observation: unknown = OBSERVATION,
  route?: (url: string, method: string) => Response | undefined,
  registry: unknown[] = [REGISTRY_ROW],
): Promise<HTMLDivElement> {
  const root = document.createElement("div");
  document.body.append(root);
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    if (route !== undefined) {
      const res = route(String(input), init?.method ?? "GET");
      if (res !== undefined) return res;
    }
    const url = String(input);
    if (url === OBS_URL) return jsonResponse(200, observation);
    if (url === REGISTRY_URL) return jsonResponse(200, { instances: registry });
    if (url === ROOTS_URL) return jsonResponse(200, ROOTS);
    if (url === ROOT_FOLDERS_URL) return jsonResponse(200, FOLDERS);
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
  });
  renderGerberaPlane(root);
  await until(() => root.querySelector('[data-testid="gerbera-observation"]') !== null, "observation");
  return root;
}

describe("gerbera plane rendering", () => {
  it("renders the plane with the protocol-only title and the backend product in the annotation (naslo-no43o)", async () => {
    const root = await openObserved();
    expect(root.querySelector('[data-testid="gerbera-title"]')?.textContent).toBe("DLNA media");
    expect(root.querySelector('[data-testid="gerbera-title"]')?.textContent).not.toContain("Gerbera");
    expect(root.querySelector('[data-testid="gerbera-source"]')?.textContent).toBe(
      en["protocols.gerbera.source"],
    );
    // naslo-gn1de: the provider select is always visible; with one provider
    // it is disabled and carries the short "only provider" note.
    const single = root.querySelector<HTMLSelectElement>('[data-testid="gerbera-backend"]')!;
    expect(single).not.toBeNull();
    expect(single.disabled).toBe(true);
    expect([...single.options].map((o) => o.textContent)).toEqual(["Gerbera"]);
    expect(root.querySelector('[data-testid="gerbera-backend-note"]')?.textContent).toBe(
      en["protocols.plane.singleBackend"],
    );
  });

  it("observes the registered backend on mount with ZERO operator input — no instance vocabulary renders (naslo-mu545)", async () => {
    const root = await openObserved();
    expect(callsTo(REGISTRY_URL).length).toBe(1);
    expect(callsTo(OBS_URL).length).toBe(1);
    expect(root.querySelector('[data-testid="gerbera-uid-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-uid"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-uid-datalist"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-observe"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-instances-note"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-instances"]')).toBeNull();
    // A single provider keeps its select visible but disabled (naslo-gn1de).
    expect(root.querySelector<HTMLSelectElement>('[data-testid="gerbera-backend"]')?.disabled).toBe(true);
    for (const word of ["pin-", "NASCreated", "Confirmed", "Disputed"]) {
      expect(root.textContent ?? "").not.toContain(word);
    }
  });

  it("renders ONE minimal select with product-name options when several backends are registered", async () => {
    const second = { ...REGISTRY_ROW, instanceUid: "pin-gerbera-000002", creation: "External", identityState: "Disputed" };
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW, second] });
      if (url === OBS_URL) return jsonResponse(200, OBSERVATION);
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
    });
    renderGerberaPlane(root);
    await until(() => root.querySelector('[data-testid="gerbera-observation"]') !== null, "observation");
    const select = root.querySelector<HTMLSelectElement>('[data-testid="gerbera-backend"]')!;
    expect(select).not.toBeNull();
    expect([...select.options].map((o) => o.textContent)).toEqual(["Gerbera", "Gerbera 2"]);

    expect(root.textContent).not.toContain("pin-");
    expect(root.textContent).not.toContain("Disputed");
    expect(callsTo(OBS_URL).length).toBe(1);
  });

  it("observes the switched backend when the backend select changes", async () => {
    const secondUid = "pin-gerbera-000002";
    const secondObs = managerPath(`/api/v1/sharing/gerbera/instances/${secondUid}/observation`);
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === REGISTRY_URL) {
        return jsonResponse(200, { instances: [REGISTRY_ROW, { ...REGISTRY_ROW, instanceUid: secondUid }] });
      }
      if (url === OBS_URL) return jsonResponse(200, OBSERVATION);
      if (url === secondObs) return jsonResponse(200, { ...OBSERVATION, instanceUid: secondUid });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
    });
    renderGerberaPlane(root);
    await until(() => root.querySelector('[data-testid="gerbera-observation"]') !== null, "observation");
    const select = root.querySelector<HTMLSelectElement>('[data-testid="gerbera-backend"]')!;
    expect(select.value).toBe(UID);
    select.selectedIndex = [...select.options].findIndex((o) => o.value === secondUid);
    select.dispatchEvent(new Event("change"));
    await until(() => callsTo(secondObs).length === 1, "second backend observation");
    expect(root.querySelector('[data-testid="gerbera-observation"]')).not.toBeNull();
  });

  it("renders every axis verbatim, including the container and occupancy facts", async () => {
    const root = await openObserved();
    expect(root.querySelector('[data-testid="gerbera-availability"]')?.textContent).toBe(
      en["storage.status.availability.unknown"],
    );
    expect(root.querySelector('[data-testid="gerbera-availability"]')?.getAttribute("data-word")).toBe("Unknown");
    expect(root.querySelector('[data-testid="gerbera-face"]')?.getAttribute("data-word")).toBe("Served");
    expect(root.querySelector('[data-testid="gerbera-axis-plan"]')?.getAttribute("data-word")).toBe("Valid");
    expect(root.querySelector('[data-testid="gerbera-axis-renderedPlan"]')?.getAttribute("data-word")).toBe("Match");
    expect(root.querySelector('[data-testid="gerbera-axis-renderedConfig"]')?.getAttribute("data-word")).toBe("Drift");
    const container = root.querySelector('[data-testid="gerbera-container"]');
    expect(container!.getAttribute("data-present")).toBe("true");
    expect(container!.getAttribute("data-running")).toBe("true");
    expect(root.querySelector('[data-testid="gerbera-container-status"]')?.textContent).toBe("Up 2 hours");
  });

  it("lays the observation out as a vertical fact stack: each axis is its own row (naslo-no43o)", async () => {
    const root = await openObserved();
    const panel = root.querySelector('[data-testid="gerbera-observation"]')!;
    expect(panel.classList.contains("settings-field")).toBe(false);
    expect(panel.classList.contains("settings-factlist")).toBe(true);
    const axes = [
      "gerbera-availability-row",
      "gerbera-face-panel",
      "gerbera-axis-plan",
      "gerbera-axis-config",
      "gerbera-axis-renderedPlan",
      "gerbera-axis-renderedConfig",
      "gerbera-container",
      "gerbera-occupancy",
    ] as const;
    for (const id of axes) {
      const row = panel.querySelector(`[data-testid="${id}"]`)!;
      expect(row.parentElement, `${id} parent`).toBe(panel);
      expect(row.classList.contains("settings-factrow")).toBe(true);
      expect(row.querySelectorAll(":scope > .settings-fieldlabel")).toHaveLength(1);
      expect(row.querySelectorAll(":scope > .settings-value")).toHaveLength(1);
    }
  });

  it("renders the pre-first-landing shape as the honest absence (no invented axes)", async () => {
    const root = await openObserved(OBSERVATION_FRESH);
    expect(root.querySelector('[data-testid="gerbera-notpersisted"]')?.textContent).toBe(
      "no plan persisted yet (first landing pending)",
    );
    expect(root.querySelector('[data-testid="gerbera-face"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-container"]')).toBeNull();
  });

  it("renders Deploy only when a plan generation is persisted, Stop only when the container is present", async () => {
    const root = await openObserved();
    expect(root.querySelector('[data-testid="gerbera-deploy"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="gerbera-stop"]')).not.toBeNull();

    const fresh = await openObserved(OBSERVATION_FRESH);
    expect(fresh.querySelector('[data-testid="gerbera-deploy"]')).toBeNull();
    expect(fresh.querySelector('[data-testid="gerbera-stop"]')).toBeNull();
  });
});

describe("gerbera plane capability absence", () => {
  it("renders the capability empty state when the route is not wired (the mount's auto-observation 404s)", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW] });
      return new Response("404 page not found", { status: 404 });
    });
    renderGerberaPlane(root);
    await until(() => root.querySelector('[data-testid="gerbera-unavailable"]') !== null, "empty state");
    const empty = root.querySelector('[data-testid="gerbera-unavailable"]')!;
    expect(empty.textContent).toContain(en["protocols.plane.unavailable"]);
    expect(empty.textContent).toContain(en["protocols.plane.unavailable.hint"]);
    expect(root.querySelector('[data-testid="gerbera-uid-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-instances"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-obs-error"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-title"]')?.textContent).toBe("DLNA media");
    expect(root.querySelector('[data-testid="gerbera-title"]')?.textContent).not.toContain("Gerbera");
  });

  it("renders the capability empty state when NO backend is registered", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [] });
      return new Response("404 page not found", { status: 404 });
    });
    renderGerberaPlane(root);
    await until(() => root.querySelector('[data-testid="gerbera-unavailable"]') !== null, "empty state");
    expect(callsTo(OBS_URL).length).toBe(0);
  });

  it("keeps the typed NOT_FOUND envelope on the refusal path (a known face, unknown backend)", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW] });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "gerbera: instance not registered: pin-x" } });
    });
    renderGerberaPlane(root);
    await until(() => root.querySelector('[data-testid="gerbera-obs-error"]') !== null, "error box");
    expect(root.querySelector('[data-testid="gerbera-unavailable"]')).toBeNull();
    expect(root.querySelector('[data-testid="gerbera-obs-error"]')?.textContent).toContain("NOT_FOUND");
  });
});

describe("gerbera plane write loops", () => {
  it("submits the plan with the typed body (baseline seam + folderUid sources) and re-observes", async () => {
    let obsReads = 0;
    const root = await openObserved(OBSERVATION, (url, method) => {
      if (url === PLAN_URL && method === "PUT") return jsonResponse(200, PLAN_RECEIPT);
      if (url === OBS_URL && method === "GET") {
        obsReads += 1;
        return jsonResponse(200, OBSERVATION);
      }
      return undefined;
    });
    (root.querySelector<HTMLInputElement>('[data-testid="gerbera-plan-friendly"]')!).value = "naslo";
    (root.querySelector<HTMLInputElement>('[data-testid="gerbera-plan-port"]')!).value = "49152";
    (root.querySelector<HTMLInputElement>('[data-testid="gerbera-plan-image"]')!).value =
      `gerbera/gerbera@sha256:${"a".repeat(64)}`;
    (root.querySelector<HTMLInputElement>('[data-testid="gerbera-plan-digest"]')!).value = "eee555";
    await until(
      () => root.querySelectorAll('[data-testid="gerbera-source-folder"] option').length > 1,
      "shared folder options",
    );
    const folderSelect = root.querySelector<HTMLSelectElement>('[data-testid="gerbera-source-folder"]')!;
    // Picked BY NAME: the option text is the folder name, the uid is internal.
    expect([...folderSelect.options].map((o) => o.textContent)).toContain("media");
    folderSelect.value = "shf-1";
    (root.querySelector<HTMLInputElement>('[data-testid="gerbera-source-name"]')!).value = "media";
    (root.querySelector<HTMLButtonElement>('[data-testid="gerbera-plan-submit"]')!).click();

    await until(() => callsTo(PLAN_URL).length === 1, "plan PUT");
    expect(bodyOf(callsTo(PLAN_URL)[0]!)).toEqual({
      expectedPlanDigest: "eee555",
      friendlyName: "naslo",
      port: 49152,
      image: `gerbera/gerbera@sha256:${"a".repeat(64)}`,
      sources: [{ folderUid: "shf-1", name: "media" }],
    });
    // 写后必观察: the plane re-reads the observation after the write.
    await until(() => obsReads >= 2, "re-observation");
    // The receipt renders verbatim with the honesty note and the NEW baseline.
    const receipt = root.querySelector('[data-testid="gerbera-plan-receipt"]');
    expect(receipt!.getAttribute("data-state")).toBe("applied");
    expect(root.querySelector('[data-testid="gerbera-plan-state"]')?.textContent).toBe(en["protocols.receipt.state.applied"]);
    expect(root.querySelector('[data-testid="gerbera-plan-nextdigest"]')?.textContent).toBe("fff666");
    expect(root.querySelector('[data-testid="gerbera-plan-restart"]')?.textContent).toBe(
      en["protocols.gerbera.restartPending"],
    );
  });

  it("deploys with a normal-tier confirm and renders the receipt state verbatim + re-observes", async () => {
    let obsReads = 0;
    const root = await openObserved(OBSERVATION, (url, method) => {
      if (url === DEPLOY_URL && method === "POST") return jsonResponse(200, DEPLOY_RECEIPT);
      if (url === OBS_URL && method === "GET") {
        obsReads += 1;
        return jsonResponse(200, OBSERVATION);
      }
      return undefined;
    });
    (root.querySelector<HTMLButtonElement>('[data-testid="gerbera-deploy"]')!).click();
    // normal-tier confirm dialog.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo(DEPLOY_URL).length === 1, "deploy POST");
    expect(callsTo(DEPLOY_URL)[0]!.init.body).toBeUndefined();
    await until(() => root.querySelector('[data-testid="gerbera-lifecycle-receipt"]') !== null, "receipt");
    expect(root.querySelector('[data-testid="gerbera-lifecycle-receipt"]')!.getAttribute("data-state")).toBe(
      "deployed",
    );
    // naslo-g30og: the receipt state reads localized; raw on data-word.
    expect(root.querySelector('[data-testid="gerbera-lifecycle-state"]')?.textContent).toBe(en["protocols.receipt.state.deployed"]);
    await until(() => obsReads >= 2, "re-observation");
  });

  it("stops with a confirm, renders the stopped receipt + the files-stay note, and re-observes", async () => {
    const root = await openObserved(OBSERVATION, (url, method) => {
      if (url === STOP_URL && method === "POST") return jsonResponse(200, STOP_RECEIPT);
      if (url === OBS_URL && method === "GET") return jsonResponse(200, OBSERVATION);
      return undefined;
    });
    (root.querySelector<HTMLButtonElement>('[data-testid="gerbera-stop"]')!).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo(STOP_URL).length === 1, "stop POST");
    await until(() => root.querySelector('[data-testid="gerbera-lifecycle-receipt"]') !== null, "receipt");
    expect(root.querySelector('[data-testid="gerbera-lifecycle-state"]')?.textContent).toBe("stopped");
    expect(root.querySelector('[data-testid="gerbera-lifecycle-note"]')?.textContent).toBe(
      en["protocols.gerbera.stopNote"],
    );
  });


});

/*
 * 用户可见文案门禁(naslo-lv9gv):常规视图不得出现 wire 字段名、后端英文
 * 诊断原文、expected=/observed= 与哈希;原文与哈希必须仍在技术详情折叠区。
 */
describe("gerbera plane 用户可见文案门禁", () => {
  /** 常规视图文本:剔除所有 details 折叠区。 */
  function regularText(root: HTMLElement): string {
    const clone = root.cloneNode(true) as HTMLElement;
    for (const fold of [...clone.querySelectorAll("details")]) fold.remove();
    return (clone.textContent ?? "").replace(/\s+/g, " ").trim();
  }

  it("常规视图无 wire 字段名 / 英文原文 / 哈希", async () => {
    const root = await openObserved();
    const text = regularText(root);
    for (const wire of ["renderedPlan", "renderedConfig", "occupancy", "reachability"]) {
      expect(text.includes(wire), `wire field name leaked: ${wire}`).toBe(false);
    }
    for (const phrase of ["rewritten outside NAS", "first landing", "no plan persisted yet"]) {
      expect(text.includes(phrase), `backend prose leaked: ${phrase}`).toBe(false);
    }
    expect(/expected=|observed=/.test(text), "digest pair leaked").toBe(false);
    expect(/[0-9a-f]{32,}/.test(text), "digest leaked").toBe(false);
  });

  it("英文原文与哈希保留在技术详情折叠区", async () => {
    const root = await openObserved();
    const foldText = [...root.querySelectorAll("details")]
      .map((d) => (d.textContent ?? "").replace(/\s+/g, " ")).join(" ");
    expect(foldText.includes("rewritten outside NAS") || foldText.includes("expected=")).toBe(true);
  });

  // naslo-lonbb: the long scope details (access limit + Docker) moved off
  // the card face into the Configuration fold — the default view keeps the
  // one-phrase source line only.
  it("把访问范围与 Docker 说明放进配置折叠区,默认视图只留短语 (naslo-lonbb)", async () => {
    const root = await openObserved();
    const note = root.querySelector('[data-testid="gerbera-scope-note"]')!;
    expect(note.textContent).toBe(en["protocols.gerbera.scopeNote"]);
    const config = root.querySelector('[data-testid="gerbera-fold-config"]');
    expect(config, "the note must live inside the Configuration fold").not.toBeNull();
    expect(config!.contains(note)).toBe(true);
    expect(config!.hasAttribute("open")).toBe(false);
    const source = root.querySelector('[data-testid="gerbera-source"]')!.textContent ?? "";
    expect([...source].length).toBeLessThanOrEqual(60);
  });
});
