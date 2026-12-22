/*
 * FTP/SFTP(SFTPGo) plane component tests (naslo-mn89, naslo-mu545). The
 * assertions bind data-testid only; expected copy comes from the en
 * catalog; product data (axis words, usernames, display tokens, server
 * refusal text) is asserted VERBATIM. The wire itself is pinned in
 * api/ftpsftp.test.ts; this file covers the RENDERING and the write
 * loops:
 *
 *  - 实例内部化 (naslo-mu545): the plane resolves the provider's
 *    registered backend itself and observes it ON MOUNT — no instance
 *    input, no datalist, no Observe button, no "instances looked up in
 *    this window" table. The rendered text never contains `pin-`,
 *    `NASCreated`, `Confirmed` or `Disputed`;
 *  - several registered backends render ONE minimal "Backend N" select
 *    (labels are ordinals only; the uid stays an internal option value)
 *    and switching observes that backend;
 *  - the observation renders every axis word through the localized
 *    vocabulary (wire word kept on data-word), Unknown stays Unknown;
 *  - the users face renders the dump projection + the pending list (the
 *    two fact sources stay separate; a mappable=false row renders the
 *    custom-word presentation, never a product word);
 *  - supply credentials: PUT fires with the typed body, success
 *    re-observes (写后必观察), and the Apply receipt carries the
 *    restartPending honesty note (no hot reload — the restart lives in
 *    the host service domain, this face has no process verb);
 *  - withdraw: confirm → DELETE → re-observe;
 *  - capability absence (naslo-ipkw7.5): a 404 whose body is NOT a naslo
 *    envelope means the route is not wired in this deployment, so the
 *    plane renders the empty state instead of a form that can only fail;
 *    a typed NOT_FOUND envelope stays on the refusal path.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderFtpsftpPlane } from "./ftpsftpPlane.ts";
import { applyI18n, en, zh } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../../api/client.ts";
import { managerPath } from "../../api/managerPlane.ts";

// Credential supply/withdrawal are step-up gated (naslo-ipkw7.1): the plane
// opens the reauth prompt and then replays the verb with a body ticket. This
// mock answers the prompt headlessly; the ticket issuance itself is covered
// by api/reauth.test.ts.
vi.mock("../../ui/prompt.ts", () => ({
  promptDialog: vi.fn().mockResolvedValue("reauth-password"),
  promptDialogWithAlternative: vi.fn().mockResolvedValue({ kind: "submit", value: "reauth-password" }),
}));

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

/** A step-up gated verb awaits a prompt before it issues its request; the
 *  module-level fetch slot must still be this test's mock at that point.
 *  Vitest restores stubs on `unstubAllGlobals`, and a previous test's
 *  teardown can leave the global pointing at the network fetch — rebind
 *  before every gated verb so the assertion measures the verb, not teardown
 *  ordering. */
function rebindFetch(): void {
  vi.stubGlobal("fetch", fetchMock);
}

function bodyOf(call: FetchCall): unknown {
  if (call.init.body === undefined || call.init.body === null) return undefined;
  return JSON.parse(String(call.init.body));
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  (globalThis as any).__fm = fetchMock;
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;

});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

const UID = "pin-ftpsftp-0001";
const OBS_URL = managerPath(`/api/v1/sharing/ftpsftp/${UID}/observation`);
const USERS_URL = managerPath(`/api/v1/sharing/ftpsftp/${UID}/users`);
const REGISTRY_URL = managerPath("/api/v1/sharing/instances");
const REGISTRY_ROW = {
  instanceUid: UID, provider: "sftpgo",
  creation: "NASCreated", identityState: "Confirmed",
  creationMarker: "/var/lib/naslo/sharing/sftpgo.json",
  createdAt: "2026-11-11T00:00:00.000000000Z", updatedAt: "2026-11-11T00:00:00.000000000Z",
};

const OBSERVATION = {
  instanceUid: UID,
  availability: "Unknown",
  bindings: [
    { protocol: "SFTP", address: "0.0.0.0", port: 22, outcome: "Served" },
    { protocol: "FTP", address: "0.0.0.0", port: 21, outcome: "Unknown", detail: "implicit-TLS silence" },
  ],
  config: { outcome: "Valid" },
  users: { outcome: "Valid" },
  renderedConfig: { outcome: "Match", expectedDigest: "aaa", observedDigest: "aaa" },
  renderedUsers: { outcome: "Drift", diagnosis: "users dump rewritten outside NAS" },
};

const USERS = {
  instanceUid: UID,
  users: [
    { username: "alice", status: "enabled", display: "RW", mappable: true },
    { username: "tuned", status: "disabled", display: "", mappable: false },
  ],
  pending: ["bob"],
};

const EDIT_VIEW = {
  user: { username: "bob", status: "enabled", display: "RO", mappable: true },
  apply: { state: "applied", configDigest: "aaa", usersDigest: "ddd", restartPending: true },
};

/** Mounts the plane over a routed mock; the mount auto-observes the first
 * registered backend (naslo-mu545 — no operator input). */
async function openObserved(
  route?: (url: string, method: string) => Response | undefined,
  registry: unknown[] = [REGISTRY_ROW],
): Promise<HTMLDivElement> {
  const root = document.createElement("div");
  document.body.append(root);
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    // Step-up issuance (naslo-ipkw7.1): the plane opens the prompt, then the
    // client mints a ticket before replaying the verb with a body ticket.
    if (String(input) === "/api/v1/account/reauth" && (init?.method ?? "GET") === "POST") {
      return jsonResponse(200, { ticket: "a".repeat(64), expiresAt: "2026-11-11T00:05:00Z" });
    }
    if (route !== undefined) {
      const res = route(String(input), init?.method ?? "GET");
      if (res !== undefined) return res;
    }
    const url = String(input);
    if (url === OBS_URL) return jsonResponse(200, OBSERVATION);
    if (url === USERS_URL) return jsonResponse(200, USERS);
    if (url === REGISTRY_URL) return jsonResponse(200, { instances: registry });
    // The account verbs: supply (PUT) and withdraw (DELETE) land on the
    // per-username path and answer the read-back + receipt.
    if (url.startsWith(managerPath(`/api/v1/sharing/ftpsftp/${UID}/users/`))) return jsonResponse(200, EDIT_VIEW);
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
  });
  renderFtpsftpPlane(root);
  await until(() => root.querySelector('[data-testid="ftpsftp-observation"]') !== null, "observation");
  return root;
}

describe("ftpsftp plane rendering", () => {
  it("renders the plane with the protocol-only title and the backend product in the annotation (naslo-no43o)", async () => {
    const root = await openObserved();
    // The title names the PROTOCOL only — the backend product is not a
    // title decoration (naslo-no43o user ruling).
    expect(root.querySelector('[data-testid="ftpsftp-title"]')?.textContent).toBe("FTP / SFTP");
    expect(root.querySelector('[data-testid="ftpsftp-title"]')?.textContent).not.toContain("SFTPGo");
    expect(root.querySelector('[data-testid="ftpsftp-source"]')?.textContent).toBe(
      en["protocols.ftpsftp.source"],
    );
    // naslo-gn1de: a single provider still renders the select — DISABLED but
    // visible, so the operator can always see which software serves it.
    const single = root.querySelector<HTMLSelectElement>('[data-testid="ftpsftp-backend"]')!;
    expect(single).not.toBeNull();
    expect(single.disabled).toBe(true);
    expect([...single.options].map((o) => o.textContent)).toEqual(["SFTPGo"]);
    expect(root.querySelector('[data-testid="ftpsftp-backend-note"]')?.textContent).toBe(
      en["protocols.plane.singleBackend"],
    );
    expect(zh["protocols.ftpsftp.source"]).toContain("SFTPGo");
  });

  it("observes the registered backend on mount with ZERO operator input — no instance vocabulary renders (naslo-mu545)", async () => {
    const root = await openObserved();
    // The mount resolved the registry row and observed it directly.
    expect(callsTo(REGISTRY_URL).length).toBe(1);
    expect(callsTo(OBS_URL).length).toBe(1);
    // No instance-entry surface exists any more.
    expect(root.querySelector('[data-testid="ftpsftp-uid-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-uid"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-uid-datalist"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-observe"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-instances-note"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-instances"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-instance-row"]')).toBeNull();
    // A single provider keeps its select visible (disabled) — no choice,
    // but the provider is never hidden (naslo-gn1de).
    expect(root.querySelector<HTMLSelectElement>('[data-testid="ftpsftp-backend"]')?.disabled).toBe(true);
    // The internal carrier words never reach the rendered text.
    for (const word of ["pin-", "NASCreated", "Confirmed", "Disputed"]) {
      expect(root.textContent ?? "").not.toContain(word);
    }
  });

  it("renders every observation axis word through the localized vocabulary (wire word kept on data-word)", async () => {
    const root = await openObserved();
    const availability = root.querySelector('[data-testid="ftpsftp-availability"]');
    expect(availability?.textContent).toBe(en["storage.status.availability.unknown"]);
    expect(availability!.getAttribute("data-word")).toBe("Unknown");
    const outcomes = [...root.querySelectorAll('[data-testid="ftpsftp-binding-outcome"]')].map(
      (n) => n.textContent,
    );
    expect(outcomes).toEqual([en["protocols.word.served"], en["protocols.word.unknown"]]);
    expect(root.querySelector('[data-testid="ftpsftp-axis-config"]')?.getAttribute("data-word")).toBe("Valid");
    expect(root.querySelector('[data-testid="ftpsftp-axis-users"]')?.getAttribute("data-word")).toBe("Valid");
    expect(root.querySelector('[data-testid="ftpsftp-axis-renderedConfig"]')?.getAttribute("data-word")).toBe("Match");
    expect(root.querySelector('[data-testid="ftpsftp-axis-renderedUsers"]')?.getAttribute("data-word")).toBe("Drift");
  });

  it("lays the observation out as a vertical fact stack: each axis is its own row (naslo-no43o)", async () => {
    const root = await openObserved();
    // The panel container is a neutral fact stack, NOT the single-row
    // .settings-field that caused the nested-flex squeeze.
    const panel = root.querySelector('[data-testid="ftpsftp-observation"]')!;
    expect(panel.classList.contains("settings-field")).toBe(false);
    expect(panel.classList.contains("settings-factlist")).toBe(true);
    // Every evidence row is a first-level child of the stack and carries
    // exactly one label + one value — the one-row-per-axis shape.
    const axes = [
      "ftpsftp-availability-row",
      "ftpsftp-axis-config",
      "ftpsftp-axis-users",
      "ftpsftp-axis-renderedConfig",
      "ftpsftp-axis-renderedUsers",
    ] as const;
    for (const id of axes) {
      const row = panel.querySelector(`[data-testid="${id}"]`)!;
      expect(row.parentElement, `${id} parent`).toBe(panel);
      expect(row.classList.contains("settings-factrow")).toBe(true);
      expect(row.querySelectorAll(":scope > .settings-fieldlabel")).toHaveLength(1);
      expect(row.querySelectorAll(":scope > .settings-value")).toHaveLength(1);
      expect((row.textContent ?? "").trim().length).toBeGreaterThan(0);
    }
    // The bindings table rides a scroll wrapper so it cannot burst the panel.
    const bindings = root.querySelector('[data-testid="ftpsftp-bindings"]')!;
    expect(bindings.parentElement?.classList.contains("settings-tableflow")).toBe(true);
  });

  it("renders the users face with both fact sources and the custom-word presentation", async () => {
    const root = await openObserved();
    const rows = [...root.querySelectorAll('[data-testid="ftpsftp-user-row"]')];
    expect(rows.map((r) => r.getAttribute("data-username"))).toEqual(["alice", "tuned"]);
    expect(rows[0]!.querySelector('[data-testid="ftpsftp-user-status"]')?.textContent).toBe(
      en["protocols.word.enabled"],
    );
    expect(rows[0]!.querySelector('[data-testid="ftpsftp-user-status"]')?.getAttribute("data-word")).toBe("enabled");
    expect(rows[0]!.querySelector('[data-testid="ftpsftp-user-display"]')?.textContent).toBe("RW");
    // mappable=false → display "" renders as the custom word, never a
    // product RW/RO token (the server's own presentation ruling).
    expect(rows[1]!.querySelector('[data-testid="ftpsftp-user-display"]')?.textContent).toBe(
      en["protocols.ftpsftp.custom"],
    );
    expect(rows[1]!.querySelector('[data-testid="ftpsftp-user-display"]')!.getAttribute("data-custom")).toBe(
      "true",
    );
    expect(root.querySelector('[data-testid="ftpsftp-pending-names"]')?.textContent).toBe("bob");
  });

  // naslo-9o28c: the accounts fold's count lives in a child span — the
  // label keeps its data-i18n binding, so an applyI18n pass refreshes the
  // label WITHOUT dropping the count (the old textContent overwrite lost
  // the count on locale switches).
  it("keeps the accounts fold count in a child span that survives an applyI18n pass", async () => {
    const root = await openObserved();
    const summary = root.querySelector('[data-testid="ftpsftp-fold-accounts"] summary')!;
    const label = summary.querySelector('[data-i18n="protocols.fold.accounts"]');
    expect(label?.textContent).toBe(en["protocols.fold.accounts"]);
    const count = summary.querySelector('[data-testid="ftpsftp-fold-accounts-count"]');
    // The pending names ride the same line: 2 registered + 1 pending.
    expect(count?.textContent).toBe(" (2+1)");
    expect(count?.getAttribute("data-count")).toBe("2+1");
    // The pending names ride the same line: 2 registered + 1 pending.
    applyI18n(root);
    expect(summary.querySelector('[data-testid="ftpsftp-fold-accounts-count"]')?.textContent).toBe(" (2+1)");
  });
});

describe("ftpsftp plane multi-backend choice (naslo-mu545, naslo-no43o)", () => {
  it("renders ONE minimal select with PRODUCT-NAME options when several backends are registered", async () => {
    const secondUid = "pin-ftpsftp-0002";
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === REGISTRY_URL) {
        return jsonResponse(200, { instances: [
          REGISTRY_ROW,
          {
            instanceUid: secondUid, provider: "sftpgo",
            creation: "External", identityState: "Disputed",
            creationMarker: "",
            createdAt: "2026-11-11T00:00:00.000000000Z", updatedAt: "2026-11-11T00:00:00.000000000Z",
          },
          {
            // Another plane's backend: never an option here.
            instanceUid: "pin-gerbera0000000000001", provider: "gerbera",
            creation: "NASCreated", identityState: "Confirmed",
            creationMarker: "/var/lib/naslo/sharing/gerbera/plan.json",
            createdAt: "2026-11-11T00:00:00.000000000Z", updatedAt: "2026-11-11T00:00:00.000000000Z",
          },
        ] });
      }
      if (url === OBS_URL) return jsonResponse(200, OBSERVATION);
      if (url === USERS_URL) return jsonResponse(200, USERS);
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
    });
    renderFtpsftpPlane(root);
    await until(() => root.querySelector('[data-testid="ftpsftp-observation"]') !== null, "observation");

    const select = root.querySelector<HTMLSelectElement>('[data-testid="ftpsftp-backend"]')!;
    expect(select).not.toBeNull();
    // The visible labels are product names (duplicates get an ordinal
    // suffix); the uid stays an internal value.
    expect([...select.options].map((o) => o.textContent)).toEqual(["SFTPGo", "SFTPGo 2"]);
    expect([...select.options].map((o) => o.value)).toEqual([UID, secondUid]);
    expect(select.textContent).not.toContain("pin-");
    // Several backends: no single-backend annotation is rendered.

    expect(root.textContent).not.toContain("NASCreated");
    expect(root.textContent).not.toContain("Disputed");
    // The FIRST backend was observed on mount.
    expect(callsTo(OBS_URL).length).toBe(1);
  });

  it("observes the switched backend when the backend select changes", async () => {
    const firstUid = "pin-ftpsftp-0001";
    const secondUid = "pin-ftpsftp-0002";
    const secondObs = managerPath(`/api/v1/sharing/ftpsftp/${secondUid}/observation`);
    const secondUsers = managerPath(`/api/v1/sharing/ftpsftp/${secondUid}/users`);
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === REGISTRY_URL) {
        return jsonResponse(200, { instances: [
          REGISTRY_ROW,
          { ...REGISTRY_ROW, instanceUid: secondUid },
        ] });
      }
      if (url === OBS_URL) return jsonResponse(200, OBSERVATION);
      if (url === USERS_URL) return jsonResponse(200, USERS);
      if (url === secondObs) return jsonResponse(200, { ...OBSERVATION, instanceUid: secondUid });
      if (url === secondUsers) return jsonResponse(200, { ...USERS, instanceUid: secondUid });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
    });
    renderFtpsftpPlane(root);
    await until(() => root.querySelector('[data-testid="ftpsftp-observation"]') !== null, "observation");
    expect(callsTo(OBS_URL).length).toBe(1);
    const select = root.querySelector<HTMLSelectElement>('[data-testid="ftpsftp-backend"]')!;
    expect(select.value).toBe(firstUid);
    // Switch by the visible product-name option (the second duplicate).
    select.selectedIndex = [...select.options].findIndex((o) => o.value === secondUid);
    select.dispatchEvent(new Event("change"));
    await until(() => callsTo(secondObs).length === 1, "second backend observation");
    expect(callsTo(secondUsers).length).toBe(1);
    expect(root.querySelector('[data-testid="ftpsftp-observation"]')).not.toBeNull();
  });
});

describe("ftpsftp plane capability absence", () => {
  it("renders the capability empty state when the route is not wired (the mount's auto-observation 404s)", async () => {
    // The Go mux fell through: 404 with a non-envelope body. That is the
    // surface being absent from this deployment, not a refusal.
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW] });
      return new Response("404 page not found", { status: 404 });
    });
    renderFtpsftpPlane(root);
    await until(() => root.querySelector('[data-testid="ftpsftp-unavailable"]') !== null, "empty state");
    const empty = root.querySelector('[data-testid="ftpsftp-unavailable"]')!;
    expect(empty.textContent).toContain(en["protocols.plane.unavailable"]);
    expect(empty.textContent).toContain(en["protocols.plane.unavailable.hint"]);
    // No form, no account panel, no refusal box.
    expect(root.querySelector('[data-testid="ftpsftp-uid-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-users"]')).toBeNull();
    expect(root.querySelector('[data-testid="ftpsftp-obs-error"]')).toBeNull();
    // The title is the protocol name (naslo-no43o: the backend product is
    // never a title decoration).
    expect(root.querySelector('[data-testid="ftpsftp-title"]')?.textContent).toBe(en["protocols.ftpsftp.title"]);
    expect(root.querySelector('[data-testid="ftpsftp-title"]')?.textContent).not.toContain("SFTPGo");
  });

  it("renders the capability empty state when NO backend is registered (nothing to observe)", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [] });
      return new Response("404 page not found", { status: 404 });
    });
    renderFtpsftpPlane(root);
    await until(() => root.querySelector('[data-testid="ftpsftp-unavailable"]') !== null, "empty state");
    // No observation was attempted — there is no backend to name.
    expect(callsTo(OBS_URL).length).toBe(0);
  });

  it("keeps a typed NOT_FOUND envelope on the refusal path (a known face, unknown backend)", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW] });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "ftpsftp: instance not registered: pin-x" } });
    });
    renderFtpsftpPlane(root);
    await until(() => root.querySelector('[data-testid="ftpsftp-obs-error"]') !== null, "error box");
    expect(root.querySelector('[data-testid="ftpsftp-unavailable"]')).toBeNull();
    // The refusal renders verbatim; the plane keeps its title and source.
    expect(root.querySelector('[data-testid="ftpsftp-obs-error"]')?.textContent).toContain("NOT_FOUND");
  });

  it("renders a typed registry refusal verbatim instead of claiming the capability is absent", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "admin role required" } });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${String(input)}` } });
    });
    renderFtpsftpPlane(root);
    await until(() => root.querySelector('[data-testid="ftpsftp-backends-error"]') !== null, "backend refusal");
    expect(root.querySelector('[data-testid="ftpsftp-backends-error"]')?.textContent).toContain("PERMISSION_DENIED");
    // No capability claim, no observation attempt.
    expect(root.querySelector('[data-testid="ftpsftp-unavailable"]')).toBeNull();
    expect(callsTo(OBS_URL).length).toBe(0);
  });
});

describe("ftpsftp plane write loops", () => {
  // naslo-lonbb: the three supply inputs had only an aria-label, so the
  // rendered form was three visually blank boxes. Each input now sits in a
  // visible <label> carrying the same catalog word (the Gerbera/S3 shape).
  it("gives all three supply inputs a VISIBLE label, not just an aria-label", async () => {
    const root = await openObserved();
    const form = root.querySelector('[data-testid="ftpsftp-supply-form"]')!;
    for (const [testid, key] of [
      ["ftpsftp-supply-username", "protocols.ftpsftp.supplyUsername"],
      ["ftpsftp-supply-password", "protocols.ftpsftp.supplyPassword"],
      ["ftpsftp-supply-keys", "protocols.ftpsftp.supplyKeys"],
    ] as const) {
      const input = form.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`)!;
      const label = input.closest("label");
      expect(label, `${testid} must be wrapped in a visible label`).not.toBeNull();
      expect(label!.classList.contains("settings-label")).toBe(true);
      expect(label!.textContent).toContain(en[key]);
      // The control keeps its accessible name too (no regression for AT).
      expect(input.getAttribute("aria-label")).toBe(en[key]);
    }
  });

  it("supplies credentials (PUT body exactly the typed set) and re-observes after success", async () => {
    const root = await openObserved();
    (root.querySelector<HTMLInputElement>('[data-testid="ftpsftp-supply-username"]')!).value = "bob";
    (root.querySelector<HTMLInputElement>('[data-testid="ftpsftp-supply-password"]')!).value =
      "correct horse battery";
    rebindFetch();
    (root.querySelector<HTMLButtonElement>('[data-testid="ftpsftp-supply-submit"]')!).click();
    // The verb awaits the step-up prompt and the ticket issuance before it
    // reaches the wire; wait for the re-observation that follows the PUT.
    await until(() => callsTo(OBS_URL).length === 2, "re-observation");
    const put = callsTo(managerPath(`/api/v1/sharing/ftpsftp/${UID}/users/bob`));
    expect(put.length).toBe(1);
    expect(put[0]!.init.method).toBe("PUT");
    expect(headersCsrf(put[0]!)).toBe("csrf-abc-123");
    // The body carries the step-up ticket alongside the credential material
    // (the Core→Manager proxy strips X-Naslo-*, so the ticket rides the body).
    expect(bodyOf(put[0]!)).toEqual({
      password: "correct horse battery",
      reauth: { ticket: "a".repeat(64) },
    });
    // The Apply receipt's restartPending fact is stated, never folded.
    const receipt = root.querySelector('[data-testid="ftpsftp-apply-receipt"]');
    expect(receipt!.getAttribute("data-state")).toBe("applied");
    expect(root.querySelector('[data-testid="ftpsftp-apply-state"]')?.textContent).toBe(en["protocols.receipt.state.applied"]);
    expect(root.querySelector('[data-testid="ftpsftp-apply-restart"]')?.textContent).toBe(
      en["protocols.ftpsftp.restartPending"],
    );
  });

  it("supplies public keys when keys are the credential material", async () => {
    const root = await openObserved();
    (root.querySelector<HTMLInputElement>('[data-testid="ftpsftp-supply-username"]')!).value = "bob";
    (root.querySelector<HTMLInputElement>('[data-testid="ftpsftp-supply-keys"]')!).value =
      "ssh-ed25519 AAAA bob@host";
    rebindFetch();
    (root.querySelector<HTMLButtonElement>('[data-testid="ftpsftp-supply-submit"]')!).click();
    await until(() => callsTo(managerPath(`/api/v1/sharing/ftpsftp/${UID}/users/bob`)).length === 1, "supply PUT");
    expect(bodyOf(callsTo(managerPath(`/api/v1/sharing/ftpsftp/${UID}/users/bob`))[0]!)).toEqual({
      publicKeys: ["ssh-ed25519 AAAA bob@host"],
      reauth: { ticket: "a".repeat(64) },
    });
  });

  it("withdraws a supply (confirm → DELETE) and re-observes", async () => {
    const root = await openObserved();
    (root.querySelector<HTMLButtonElement>('[data-testid="ftpsftp-user-withdraw"]')!).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    rebindFetch();
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo(managerPath(`/api/v1/sharing/ftpsftp/${UID}/users/alice`)).length === 1, "withdraw DELETE");
    const del = callsTo(managerPath(`/api/v1/sharing/ftpsftp/${UID}/users/alice`))[0]!;
    expect(del.init.method).toBe("DELETE");
    // Withdrawal is step-up gated too; the DELETE carries the ticket in its body.
    expect(bodyOf(del)).toEqual({ reauth: { ticket: "a".repeat(64) } });
    await until(() => callsTo(OBS_URL).length === 2, "re-observation");
  });


});

function headersCsrf(call: FetchCall): string {
  return ((call.init.headers ?? {}) as Record<string, string>)[CSRF_HEADER_NAME] ?? "";
}

/*
 * 用户可见文案门禁(naslo-lv9gv 的用户反馈直落)。
 *
 * 这一组断言的是「人看到什么」,而不是「元素存不存在」。前几轮单元测试
 * 全绿而实机页面不可读,正是因为它们只查 testid。这里的 fixture 逐字
 * 复刻用户实机截图里的 payload(首次未生成 / 空文件 / 带哈希的未知态),
 * 断言渲染后的可见文本不含:
 *   - wire 字段名(config/users/renderedConfig/renderedUsers);
 *   - 后端英文诊断原文(never been rendered / file bytes are empty / ...);
 *   - expected= / observed= 与 64 位哈希;
 *   - 产品名重复出现。
 * 英文原文与哈希允许存在于「技术详情」折叠区(默认收起):取证不丢,
 * 但不得进常规视图。
 */
const USER_SCREENSHOT_OBSERVATION = {
  instanceUid: UID,
  availability: "Unknown",
  bindings: [],
  config: {
    outcome: "StructUnknown",
    detail: "the managed file has never been rendered (first landing); no structural evidence exists yet",
  },
  users: {
    outcome: "StructUnknown",
    detail: "the managed file has never been rendered (first landing); no structural evidence exists yet",
  },
  renderedConfig: {
    outcome: "StructUnknown",
    diagnosis: "file bytes are empty: nothing was read back",
    expectedDigest: "f2805ed79a2eb4df7aa38cee3a609c5a9a10291357209ecc2ce1f2c5a874494b",
    observedDigest: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
  },
  renderedUsers: {
    outcome: "StructUnknown",
    diagnosis: "file bytes are empty: nothing was read back",
    expectedDigest: "16b64965302d6fb6b152d6a8024512fd62f34081c5378a6374d379bb166ad988",
    observedDigest: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
  },
};

describe("ftpsftp plane 用户可见文案门禁(实机截图 payload)", () => {
  async function openWithScreenshotPayload(): Promise<HTMLElement> {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW] });
      if (url === OBS_URL) return jsonResponse(200, USER_SCREENSHOT_OBSERVATION);
      if (url === USERS_URL) return jsonResponse(200, { instanceUid: UID, users: [], pending: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderFtpsftpPlane(root);
    await until(() => root.querySelector('[data-testid="ftpsftp-observation"]') !== null, "observation");
    return root;
  }

  /** 常规视图可见文本:排除所有 <details> 折叠区的内容(技术详情)。 */
  function regularText(root: HTMLElement): string {
    const clone = root.cloneNode(true) as HTMLElement;
    for (const fold of [...clone.querySelectorAll("details")]) fold.remove();
    return (clone.textContent ?? "").replace(/\s+/g, " ").trim();
  }

  it("常规视图不出现 wire 字段名作为标签", async () => {
    const root = await openWithScreenshotPayload();
    const text = regularText(root);
    for (const wire of ["renderedConfig", "renderedUsers", "reachability", "occupancy"]) {
      expect(text.includes(wire), `wire field name leaked: ${wire}`).toBe(false);
    }
    // 轴的标签元素本身也不得是 config/users 这两个 wire 词。
    const labels = [...root.querySelectorAll('[data-testid^="ftpsftp-axis-"] .settings-fieldlabel')]
      .map((n) => (n.textContent ?? "").trim());
    for (const label of labels) {
      expect(["config", "users", "renderedConfig", "renderedUsers"].includes(label),
        `axis label is a raw wire word: ${label}`).toBe(false);
    }
  });

  it("常规视图不出现后端英文诊断原文", async () => {
    const root = await openWithScreenshotPayload();
    const text = regularText(root);
    for (const phrase of [
      "never been rendered",
      "file bytes are empty",
      "no structural evidence",
      "nothing was read back",
      "first landing",
    ]) {
      expect(text.includes(phrase), `backend diagnostic prose leaked: ${phrase}`).toBe(false);
    }
  });

  it("常规视图不出现 expected=/observed= 或 64 位哈希", async () => {
    const root = await openWithScreenshotPayload();
    const text = regularText(root);
    expect(/expected=|observed=/.test(text), "expected=/observed= leaked").toBe(false);
    expect(/[0-9a-f]{32,}/.test(text), "a digest leaked into the regular view").toBe(false);
  });

  it("英文原文与哈希仍保留在技术详情折叠区(取证不丢)", async () => {
    const root = await openWithScreenshotPayload();
    const foldText = [...root.querySelectorAll("details")]
      .map((d) => (d.textContent ?? "").replace(/\s+/g, " "))
      .join(" ");
    expect(foldText.includes("never been rendered")).toBe(true);
    expect(/f2805ed79a2eb4df7aa38cee3a609c5a9a10291357209ecc2ce1f2c5a874494b/.test(foldText)).toBe(true);
  });

  it("产品名在整页可见文本里出现不超过两次", async () => {
    const root = await openWithScreenshotPayload();
    const text = (root.textContent ?? "").replace(/\s+/g, " ");
    const occurrences = text.split("SFTPGo").length - 1;
    expect(occurrences, `SFTPGo repeated ${occurrences}×`).toBeLessThanOrEqual(2);
  });
});
