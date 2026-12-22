/*
 * S3 gateway plane component tests (naslo-mn89). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product
 * data (axis words, probe verdicts, receipts, refusal text) is asserted
 * VERBATIM. The wire itself is pinned in api/s3gateway.test.ts; this
 * file covers the RENDERING and the write loop:
 *
 *  - the PLAN-ONLY boundary is stated on the plane (the note renders)
 *    and pinned structurally: NO lifecycle controls exist on this plane
 *    at all — no deploy, no stop, no restart (the plan apply IS the
 *    lifecycle; the receipt answers serving/provably-dead/unknown);
 *  - the observation renders the three evidence chains verbatim
 *    (availability / reachability / face + per-bucket probes / plan
 *    bytes) and the pre-first-landing shape as the honest absence;
 *  - plan submit: PUT with the typed body (endpoint/region/metadata/
 *    tls/buckets+grants with the closed action tokens; root credentials
 *    ride THIS body only; optional empty fields stay absent), success
 *    re-observes, the receipt renders the state word + the NEW baseline;
 *  - capability absence (naslo-ipkw7.5): a 404 whose body is NOT a naslo
 *    envelope means the route is not wired in this deployment, so the
 *    plane renders the empty state instead of a form that can only fail;
 *    a typed NOT_FOUND envelope stays on the refusal path (a mounted face
 *    said "no such instance");
 *  - a typed 403 AUTHORIZATION_REQUIRED renders its impact face
 *    VERBATIM with the console pointer.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderS3GatewayPlane } from "./s3gatewayPlane.ts";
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

const UID = "pin-s3gw-000000001";
const OBS_URL = managerPath(`/api/v1/sharing/s3gateway/instances/${UID}/observation`);
const REGISTRY_URL = managerPath("/api/v1/sharing/instances");
const REGISTRY_ROW = {
  instanceUid: UID, provider: "s3gateway",
  creation: "NASCreated", identityState: "Confirmed",
  creationMarker: "/var/lib/naslo/sharing/s3gateway.json",
  createdAt: "2026-11-11T00:00:00.000000000Z", updatedAt: "2026-11-11T00:00:00.000000000Z",
};
const PLAN_URL = managerPath(`/api/v1/sharing/s3gateway/instances/${UID}/plan`);

const OBSERVATION = {
  instanceUid: UID,
  planPersisted: true,
  planDigest: "bbb222",
  evidence: {
    availability: "Unknown",
    reachability: { outcome: "Reachable" },
    face: {
      outcome: "Served",
      probes: [
        { bucket: "media", verdict: "positive", policyMatch: "equal" },
        { bucket: "vault", verdict: "undecided", policyMatch: "undecided" },
      ],
    },
    plan: { outcome: "Match", expectedDigest: "bbb222", observedDigest: "bbb222" },
  },
};

const OBSERVATION_FRESH = {
  instanceUid: UID,
  planPersisted: false,
  detail: "no plan persisted yet (first landing pending)",
};

const PLAN_RECEIPT = {
  state: "serving",
  loadKnown: true,
  addr: "http://127.0.0.1:9000",
  planDigest: "ccc333",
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
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
  });
  renderS3GatewayPlane(root);
  await until(() => root.querySelector('[data-testid="s3gateway-observation"]') !== null, "observation");
  return root;
}

describe("s3gateway plane rendering", () => {
  it("renders the plane with the protocol-only title and the backend product in the annotation", async () => {
    const root = await openObserved();
    expect(root.querySelector('[data-testid="s3gateway-title"]')?.textContent).toBe("S3 gateway");
    expect(root.querySelector('[data-testid="s3gateway-source"]')?.textContent).toBe(
      en["protocols.s3gateway.source"],
    );
    expect(root.querySelector('[data-testid="s3gateway-planonly"]')?.textContent).toBe(
      en["protocols.s3gateway.planOnly"],
    );
    // naslo-gn1de: the provider select is always visible; with one provider
    // it is disabled and carries the short "only provider" note.
    const single = root.querySelector<HTMLSelectElement>('[data-testid="s3gateway-backend"]')!;
    expect(single).not.toBeNull();
    expect(single.disabled).toBe(true);
    expect([...single.options].map((o) => o.textContent)).toEqual(["VersityGW"]);
    expect(root.querySelector('[data-testid="s3gateway-backend-note"]')?.textContent).toBe(
      en["protocols.plane.singleBackend"],
    );
  });

  it("observes the registered backend on mount with ZERO operator input — no instance vocabulary renders (naslo-mu545)", async () => {
    const root = await openObserved();
    expect(callsTo(REGISTRY_URL).length).toBe(1);
    expect(callsTo(OBS_URL).length).toBe(1);
    expect(root.querySelector('[data-testid="s3gateway-uid-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-uid"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-uid-datalist"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-observe"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-instances-note"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-instances"]')).toBeNull();
    // A single provider keeps its select visible but disabled (naslo-gn1de).
    expect(root.querySelector<HTMLSelectElement>('[data-testid="s3gateway-backend"]')?.disabled).toBe(true);
    for (const word of ["pin-", "NASCreated", "Confirmed", "Disputed"]) {
      expect(root.textContent ?? "").not.toContain(word);
    }
  });

  it("renders ONE minimal select with product-name options when several backends are registered", async () => {
    const second = { ...REGISTRY_ROW, instanceUid: "pin-s3gw-000000002", creation: "External", identityState: "Disputed" };
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW, second] });
      if (url === OBS_URL) return jsonResponse(200, OBSERVATION);
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `unexpected ${url}` } });
    });
    renderS3GatewayPlane(root);
    await until(() => root.querySelector('[data-testid="s3gateway-observation"]') !== null, "observation");
    const select = root.querySelector<HTMLSelectElement>('[data-testid="s3gateway-backend"]')!;
    expect(select).not.toBeNull();
    expect([...select.options].map((o) => o.textContent)).toEqual(["VersityGW", "VersityGW 2"]);

    expect(root.textContent).not.toContain("pin-");
    expect(root.textContent).not.toContain("Disputed");
    expect(callsTo(OBS_URL).length).toBe(1);
  });

  it("observes the switched backend when the backend select changes", async () => {
    const secondUid = "pin-s3gw-000000002";
    const secondObs = managerPath(`/api/v1/sharing/s3gateway/instances/${secondUid}/observation`);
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
    renderS3GatewayPlane(root);
    await until(() => root.querySelector('[data-testid="s3gateway-observation"]') !== null, "observation");
    const select = root.querySelector<HTMLSelectElement>('[data-testid="s3gateway-backend"]')!;
    expect(select.value).toBe(UID);
    select.selectedIndex = [...select.options].findIndex((o) => o.value === secondUid);
    select.dispatchEvent(new Event("change"));
    await until(() => callsTo(secondObs).length === 1, "second backend observation");
    expect(root.querySelector('[data-testid="s3gateway-observation"]')).not.toBeNull();
  });

  it("has NO lifecycle controls — the plan-only boundary is structural, not prose", async () => {
    const root = await openObserved();
    expect(root.querySelector('[data-testid="s3gateway-deploy"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-stop"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-restart"]')).toBeNull();
  });

  // naslo-lonbb: the card face states the boundary in one phrase; the full
  // lifecycle/permission explanation lives in the Configuration fold.
  it("keeps the plan-only phrase short and the full explanation in the fold", async () => {
    const root = await openObserved();
    const planOnly = root.querySelector('[data-testid="s3gateway-planonly"]')!.textContent ?? "";
    expect([...planOnly].length).toBeLessThanOrEqual(60);
    const source = root.querySelector('[data-testid="s3gateway-source"]')!.textContent ?? "";
    expect([...source].length).toBeLessThanOrEqual(60);
    const note = root.querySelector('[data-testid="s3gateway-lifecycle-note"]')!;
    expect(note.textContent).toBe(en["protocols.s3gateway.lifecycleNote"]);
    const config = root.querySelector('[data-testid="s3gateway-fold-config"]');
    expect(config, "the note must live inside the Configuration fold").not.toBeNull();
    expect(config!.contains(note)).toBe(true);
    expect(config!.hasAttribute("open")).toBe(false);
  });

  it("renders the three evidence chains verbatim, probes included", async () => {
    const root = await openObserved();
    expect(root.querySelector('[data-testid="s3gateway-availability"]')?.textContent).toBe(
      en["storage.status.availability.unknown"],
    );
    expect(root.querySelector('[data-testid="s3gateway-availability"]')?.getAttribute("data-word")).toBe("Unknown");
    expect(root.querySelector('[data-testid="s3gateway-reachability"]')?.getAttribute("data-word")).toBe(
      "Reachable",
    );
    expect(root.querySelector('[data-testid="s3gateway-face"]')?.getAttribute("data-word")).toBe("Served");
    const rows = [...root.querySelectorAll('[data-testid="s3gateway-probe-row"]')];
    expect(rows.map((r) => r.getAttribute("data-bucket"))).toEqual(["media", "vault"]);
    expect(rows[0]!.querySelector('[data-testid="s3gateway-probe-verdict"]')?.textContent).toBe(
      en["protocols.word.positive"],
    );
    expect(rows[0]!.querySelector('[data-testid="s3gateway-probe-policy"]')?.textContent).toBe(
      en["protocols.word.equal"],
    );
    expect(rows[1]!.querySelector('[data-testid="s3gateway-probe-verdict"]')?.textContent).toBe(
      en["protocols.word.undecided"],
    );
    expect(root.querySelector('[data-testid="s3gateway-planl3"]')?.getAttribute("data-word")).toBe("Match");
  });

  it("lays the observation out as a vertical fact stack: each axis is its own row (naslo-no43o)", async () => {
    const root = await openObserved();
    const panel = root.querySelector('[data-testid="s3gateway-observation"]')!;
    expect(panel.classList.contains("settings-field")).toBe(false);
    expect(panel.classList.contains("settings-factlist")).toBe(true);
    const axes = [
      "s3gateway-availability-row",
      "s3gateway-reachability-panel",
      "s3gateway-face-panel",
      "s3gateway-planl3",
    ] as const;
    for (const id of axes) {
      const row = panel.querySelector(`[data-testid="${id}"]`)!;
      expect(row.parentElement, `${id} parent`).toBe(panel);
      expect(row.classList.contains("settings-factrow")).toBe(true);
      expect(row.querySelectorAll(":scope > .settings-fieldlabel")).toHaveLength(1);
      expect(row.querySelectorAll(":scope > .settings-value")).toHaveLength(1);
    }
    // The probe table rides a scroll wrapper.
    const probes = root.querySelector('[data-testid="s3gateway-probes"]')!;
    expect(probes.parentElement?.classList.contains("settings-tableflow")).toBe(true);
  });

  it("renders the pre-first-landing shape as the honest absence", async () => {
    const root = await openObserved(OBSERVATION_FRESH);
    expect(root.querySelector('[data-testid="s3gateway-notpersisted"]')?.textContent).toBe(
      "no plan persisted yet (first landing pending)",
    );
    expect(root.querySelector('[data-testid="s3gateway-face"]')).toBeNull();
  });
});

describe("s3gateway plane capability absence", () => {
  it("renders the capability empty state when the route is not wired (the mount's auto-observation 404s)", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW] });
      return new Response("404 page not found", { status: 404 });
    });
    renderS3GatewayPlane(root);
    await until(() => root.querySelector('[data-testid="s3gateway-unavailable"]') !== null, "empty state");
    const empty = root.querySelector('[data-testid="s3gateway-unavailable"]')!;
    expect(empty.textContent).toContain(en["protocols.plane.unavailable"]);
    expect(empty.textContent).toContain(en["protocols.plane.unavailable.hint"]);
    expect(root.querySelector('[data-testid="s3gateway-uid-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-instances"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-obs-error"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-title"]')?.textContent).toBe(en["protocols.s3gateway.title"]);
  });

  it("renders the capability empty state when NO backend is registered", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [] });
      return new Response("404 page not found", { status: 404 });
    });
    renderS3GatewayPlane(root);
    await until(() => root.querySelector('[data-testid="s3gateway-unavailable"]') !== null, "empty state");
    expect(callsTo(OBS_URL).length).toBe(0);
  });

  it("keeps the typed NOT_FOUND envelope on the refusal path (a known face, unknown backend)", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REGISTRY_URL) return jsonResponse(200, { instances: [REGISTRY_ROW] });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "s3gateway: instance not registered: pin-x" } });
    });
    renderS3GatewayPlane(root);
    await until(() => root.querySelector('[data-testid="s3gateway-obs-error"]') !== null, "error box");
    expect(root.querySelector('[data-testid="s3gateway-unavailable"]')).toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-obs-error"]')?.textContent).toContain("NOT_FOUND");
  });
});

describe("s3gateway plane write loop", () => {
  it("submits the plan with the typed body (optional empties stay absent) and re-observes", async () => {
    let obsReads = 0;
    const root = await openObserved(OBSERVATION, (url, method) => {
      if (url === PLAN_URL && method === "PUT") return jsonResponse(200, PLAN_RECEIPT);
      if (url === OBS_URL && method === "GET") {
        obsReads += 1;
        return jsonResponse(200, OBSERVATION);
      }
      return undefined;
    });
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-plan-endpoint-address"]')!).value =
      "127.0.0.1";
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-plan-endpoint-port"]')!).value = "9000";
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-plan-region"]')!).value = "us-east-1";
    (root.querySelector<HTMLSelectElement>('[data-testid="s3gateway-plan-metadata"]')!).value = "xattr";
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-plan-accesskey"]')!).value =
      "AKIAIOSFODNN7EXAMPLE";
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-plan-secretkey"]')!).value =
      "wJalrXUtnFEMI";
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-plan-digest"]')!).value = "bbb222";
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-bucket-name"]')!).value = "media";
    (root.querySelector<HTMLInputElement>('[data-testid="s3gateway-grant-account"]')!).value =
      "EXAMPLEALICE";
    const get = root.querySelector<HTMLInputElement>(
      '[data-testid="s3gateway-grant-action"][value="s3:GetObject"]',
    )!;
    get.checked = true;
    const list = root.querySelector<HTMLInputElement>(
      '[data-testid="s3gateway-grant-action"][value="s3:ListBucket"]',
    )!;
    list.checked = true;
    (root.querySelector<HTMLButtonElement>('[data-testid="s3gateway-plan-submit"]')!).click();

    await until(() => callsTo(PLAN_URL).length === 1, "plan PUT");
    expect(bodyOf(callsTo(PLAN_URL)[0]!)).toEqual({
      expectedPlanDigest: "bbb222",
      rootAccessKey: "AKIAIOSFODNN7EXAMPLE",
      rootSecretKey: "wJalrXUtnFEMI",
      endpoint: { address: "127.0.0.1", port: 9000 },
      region: "us-east-1",
      metadata: "xattr",
      tls: {},
      buckets: [
        { name: "media", grants: [{ account: "EXAMPLEALICE", actions: ["s3:GetObject", "s3:ListBucket"] }] },
      ],
    });
    // 写后必观察: the plane re-reads the observation after the write.
    await until(() => obsReads >= 2, "re-observation");
    const receipt = root.querySelector('[data-testid="s3gateway-plan-receipt"]');
    expect(receipt!.getAttribute("data-state")).toBe("serving");
    expect(root.querySelector('[data-testid="s3gateway-plan-state"]')?.textContent).toBe("serving");
    expect(root.querySelector('[data-testid="s3gateway-plan-addr"]')?.textContent).toBe("http://127.0.0.1:9000");
    expect(root.querySelector('[data-testid="s3gateway-plan-nextdigest"]')?.textContent).toBe("ccc333");
    // The credentials never echo anywhere in the rendered tree.
    expect(root.textContent).not.toContain("wJalrXUtnFEMI");
  });


});
