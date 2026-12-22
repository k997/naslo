/*
 * Native-services verb-face component tests (naslo-mn89) over
 * api/services.ts (internal/api/nativesvc.go — the wire contract, pinned
 * there; this file covers the RENDERING and the write loops):
 *
 *  - the registry rows render the live active/enabled state words; the
 *    uid folds into the row's advanced disclosure and a disputed identity
 *    surfaces a plain-language note (naslo-mu545 实例内部化: the uid,
 *    creation word and identity state are internal facts — no column);
 *    an unobserved word renders the honest "not observed" instead of a
 *    fabricated state;
 *  - register: POST {unit, binary?}; success re-reads the list (写后必
 *    观察); the admin gate's typed 403 PERMISSION_DENIED renders
 *    verbatim — a non-admin sees the refusal honestly, never a hidden
 *    control pretending success;
 *  - the confirmation flow per row: impact pre-check (GET, no side
 *    effects) → the panel renders affected resources → start/stop POST
 *    with no body → the THREE-STATE receipt
 *    renders verbatim (Succeeded/Failed/Unknown + the re-observed
 *    activeWord) → the list re-reads; an AUTHORIZATION_REQUIRED refusal
 *    from the verb renders its impact face VERBATIM;
 *  - retire: confirm → DELETE → the receipt facts render verbatim
 *    (rowExisted/recordRemoved — the host unit is NOT touched) and the
 *    list re-reads; the admin gate's 403 renders verbatim.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderNativeServicesView } from "./nativeServicesView.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../../api/client.ts";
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

const UID = "pin-natsvc-000001";
const LIST_URL = managerPath("/api/v1/services");
const STATE_URL = managerPath(`/api/v1/services/${UID}`);
const IMPACT_URL = `${STATE_URL}/impact?action=process.start`;

const ROW = {
  uid: UID,
  unit: "smbd.service",
  binary: "/usr/sbin/smbd",
  identityState: "Confirmed",
  creation: "External",
  active: { word: "active", known: true },
  enabled: { word: "enabled", known: true },
  createdAt: "2026-10-06T08:00:00Z",
  updatedAt: "2026-10-06T08:00:00Z",
};

const ROW_UNOBSERVED = {
  uid: "pin-natsvc-000002",
  unit: "naslo-helper.service",
  identityState: "Disputed",
  disputeReason: "unit predates NAS management",
  creation: "External",
  createdAt: "2026-10-06T08:01:00Z",
  updatedAt: "2026-10-06T08:01:00Z",
};

const REGISTERED = { ...ROW, uid: "pin-natsvc-000003", unit: "minio.service", binary: undefined };

const IMPACT = {
  instanceUid: UID,
  provider: "nativesvc",
  action: "process.start",
  affected: ["smbd.service process"],
  reason: "starts the registered host unit",
};

const CONTROL = {
  uid: UID,
  unit: "smbd.service",
  verb: "start",
  state: "Succeeded",
  activeWord: "active",
  activeKnown: true,
};

const RETIRE = { uid: UID, unit: "smbd.service", rowExisted: true, recordRemoved: true };

/** Mounts the view over a routed mock. */
async function openView(route?: (url: string, method: string) => Response | undefined): Promise<HTMLDivElement> {
  const root = document.createElement("div");
  document.body.append(root);
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    if (route !== undefined) {
      const res = route(String(input), init?.method ?? "GET");
      if (res !== undefined) return res;
    }
    const url = String(input);
    if (url === LIST_URL) return jsonResponse(200, [ROW, ROW_UNOBSERVED]);
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
  });
  renderNativeServicesView(root);
  await until(() => root.querySelectorAll('[data-testid="services-row"]').length === 2, "rows");
  return root;
}

/** Selects the smbd row (opens the console). */
async function openConsole(root: HTMLDivElement): Promise<void> {
  (root.querySelector('[data-testid="services-row"]') as HTMLElement).click();
  await until(() => root.querySelector('[data-testid="services-console"]') !== null, "console");
}

describe("native services view rendering", () => {
  it("renders the live state words and folds the internal identity facts out of the table (naslo-mu545)", async () => {
    const root = await openView();
    const rows = [...root.querySelectorAll('[data-testid="services-row"]')];
    expect(rows[0]!.getAttribute("data-uid")).toBe(UID);
    expect(rows[0]!.querySelector('[data-testid="services-cell-unit"]')?.textContent).toContain("smbd.service");
    expect(rows[0]!.querySelector('[data-testid="services-cell-active"]')?.textContent).toBe("active");
    expect(rows[0]!.querySelector('[data-testid="services-cell-enabled"]')?.textContent).toBe("enabled");
    // The internal facts have no column and no raw word anywhere.
    expect(root.querySelector('[data-testid="services-cell-identity"]')).toBeNull();
    expect(root.querySelector('[data-testid="services-cell-creation"]')).toBeNull();
    expect(rows[0]!.textContent).not.toContain("Confirmed");
    expect(rows[0]!.textContent).not.toContain("External");
    // The uid folds one click away inside the unit cell.
    const fold = rows[0]!.querySelector<HTMLDetailsElement>('[data-testid="services-cell-uid-fold"]')!;
    expect(fold).not.toBeNull();
    expect(fold.open).toBe(false);
    expect(fold.textContent).toContain(UID);
    // A disputed identity is plain language + the server's reason as
    // supporting detail — never the raw state word.
    const disputed = rows[1]!.querySelector('[data-testid="services-cell-disputed"]');
    expect(disputed?.textContent).toBe(en["overview.services.disputed"]);
    expect(disputed?.getAttribute("title")).toBeNull();
    expect(rows[1]!.textContent).not.toContain("Disputed");
    expect(rows[1]!.textContent).not.toContain("unit predates NAS management");
  });

  it("renders an unobserved word as the honest not-observed note (never a fabricated state)", async () => {
    const root = await openView();
    const rows = [...root.querySelectorAll('[data-testid="services-row"]')];
    const active = rows[1]!.querySelector('[data-testid="services-cell-active"]');
    expect(active?.textContent).toBe(en["overview.services.state.unobserved"]);
    expect(active!.getAttribute("data-word")).toBe("");
  });
});

describe("native services register", () => {
  it("registers with the typed body and re-reads the list (写后必观察)", async () => {
    let listReads = 0;
    const root = await openView((url, method) => {
      if (url === LIST_URL && method === "GET") {
        listReads += 1;
        return jsonResponse(200, listReads === 1 ? [ROW, ROW_UNOBSERVED] : [ROW, ROW_UNOBSERVED, REGISTERED]);
      }
      if (url === LIST_URL && method === "POST") return jsonResponse(200, REGISTERED);
      return undefined;
    });
    (root.querySelector<HTMLInputElement>('[data-testid="services-register-unit"]')!).value = "minio.service";
    (root.querySelector<HTMLInputElement>('[data-testid="services-register-binary"]')!).value = "/usr/bin/minio";
    (root.querySelector<HTMLButtonElement>('[data-testid="services-register-submit"]')!).click();
    await until(() => callsTo(LIST_URL).filter((c) => c.init.method === "POST").length === 1, "register POST");
    expect(bodyOf(callsTo(LIST_URL).filter((c) => c.init.method === "POST")[0]!)).toEqual({
      unit: "minio.service",
      binary: "/usr/bin/minio",
    });
    await until(() => root.querySelectorAll('[data-testid="services-row"]').length === 3, "list re-read");
  });

  it("surfaces the admin gate's typed 403 PERMISSION_DENIED verbatim — a non-admin sees the refusal", async () => {
    const root = await openView((url, method) => {
      if (url === LIST_URL && method === "POST") {
        return jsonResponse(403, {
          error: {
            code: "PERMISSION_DENIED",
            message: "native services: registering a host service requires the admin role",
          },
        });
      }
      return undefined;
    });
    (root.querySelector<HTMLInputElement>('[data-testid="services-register-unit"]')!).value = "minio.service";
    (root.querySelector<HTMLButtonElement>('[data-testid="services-register-submit"]')!).click();
    await until(() => root.querySelector('[data-testid="services-admin-refusal"]') !== null, "admin refusal");
    expect(root.querySelector('[data-testid="services-admin-message"]')?.textContent).toBe(
      "native services: registering a host service requires the admin role",
    );
  });
});

describe("native services management flow (impact → start/stop)", () => {
  it("checks impact and renders the confirmation panel with the closed action vocabulary", async () => {
    const root = await openView((url, method) => {
      if (url === IMPACT_URL && method === "GET") return jsonResponse(200, IMPACT);
      return undefined;
    });
    await openConsole(root);
    const options = [...root.querySelectorAll<HTMLSelectElement>('[data-testid="services-state-select"]')![0]!.options];
    expect(options.map((o) => o.value)).toEqual(["process.start", "process.stop"]);
    (root.querySelector<HTMLButtonElement>('[data-testid="services-impact-check"]')!).click();
    await until(() => root.querySelector('[data-testid="services-impact-panel"]') !== null, "impact panel");
    expect(root.querySelector('[data-testid="services-impact-affected"]')?.textContent).toBe("smbd.service process");
  });



  it("starts the service after checking impact and renders the three-state receipt verbatim + list re-read", async () => {
    let listReads = 0;
    const root = await openView((url, method) => {
      if (url === LIST_URL && method === "GET") {
        listReads += 1;
        return jsonResponse(200, [ROW, ROW_UNOBSERVED]);
      }
      if (url === IMPACT_URL && method === "GET") return jsonResponse(200, IMPACT);
      if (url === `${STATE_URL}/start` && method === "POST") return jsonResponse(200, CONTROL);
      return undefined;
    });
    await openConsole(root);
    (root.querySelector<HTMLButtonElement>('[data-testid="services-impact-check"]')!).click();
    await until(() => root.querySelector('[data-testid="services-impact-panel"]') !== null, "impact panel");
    // The impact confirmation contains affected resources; no grant UI remains.
    const listReadsBefore = listReads;
    (root.querySelector<HTMLButtonElement>('[data-testid="services-start"]')!).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo(`${STATE_URL}/start`).length === 1, "start POST");
    const start = callsTo(`${STATE_URL}/start`)[0]!;
    expect(start.init.method).toBe("POST");
    expect(start.init.body).toBeUndefined();
    expect(((start.init.headers ?? {}) as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    await until(() => root.querySelector('[data-testid="services-receipt"]') !== null, "receipt");
    expect(root.querySelector('[data-testid="services-receipt"]')!.getAttribute("data-state")).toBe("Succeeded");
    expect(root.querySelector('[data-testid="services-receipt-state"]')?.textContent).toBe("Succeeded");
    expect(root.querySelector('[data-testid="services-receipt-activeword"]')?.textContent).toBe("active");
    await until(() => listReads > listReadsBefore, "list re-read");
  });




});

describe("native services retire", () => {
  it("retires with a confirm, renders the receipt facts verbatim, and re-reads the list", async () => {
    let listReads = 0;
    const root = await openView((url, method) => {
      if (url === LIST_URL && method === "GET") {
        listReads += 1;
        return jsonResponse(200, listReads === 1 ? [ROW, ROW_UNOBSERVED] : [ROW_UNOBSERVED]);
      }
      if (url === STATE_URL && method === "DELETE") return jsonResponse(200, RETIRE);
      return undefined;
    });
    await openConsole(root);
    const listReadsBefore = listReads;
    (root.querySelector<HTMLButtonElement>('[data-testid="services-retire"]')!).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo(STATE_URL).some((c) => c.init.method === "DELETE"), "retire DELETE");
    await until(() => root.querySelector('[data-testid="services-retire-receipt"]') !== null, "retire receipt");
    expect(root.querySelector('[data-testid="services-retire-rowexisted"]')?.textContent).toBe("true");
    expect(root.querySelector('[data-testid="services-retire-removerecord"]')?.textContent).toBe("true");
    expect(root.querySelector('[data-testid="services-retire-note"]')?.textContent).toBe(
      en["services.retireNote"],
    );
    await until(() => listReads > listReadsBefore, "list re-read");
  });

  it("surfaces the admin gate's typed 403 PERMISSION_DENIED verbatim (naslo-qi8u)", async () => {
    const root = await openView((url, method) => {
      if (url === STATE_URL && method === "DELETE") {
        return jsonResponse(403, {
          error: {
            code: "PERMISSION_DENIED",
            message: "native services: retiring a registration requires the admin role",
          },
        });
      }
      return undefined;
    });
    await openConsole(root);
    (root.querySelector<HTMLButtonElement>('[data-testid="services-retire"]')!).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="services-admin-refusal"]') !== null, "admin refusal");
    expect(root.querySelector('[data-testid="services-admin-message"]')?.textContent).toBe(
      "native services: retiring a registration requires the admin role",
    );
  });
});
