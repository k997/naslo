import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  NETWORK_APPLY_PATH,
  NETWORK_CONFIRM_PATH,
  NETWORK_OBSERVE_PATH,
  NETWORK_PENDING_PATH,
  NETWORK_PREVIEW_PATH,
  applyNetworkChanges,
  confirmNetworkChange,
  getPendingNetworkChange,
  observeNetwork,
  previewNetworkChanges,
  type NetworkIntent,
} from "./network.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";
import { managerPath } from "./managerPlane.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): { url: string; init: RequestInit } {
  const last = fetchMock.mock.calls.at(-1);
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: (last[1] ?? {}) as RequestInit };
}

function bodyOf(init: RequestInit): unknown {
  return init.body === undefined ? undefined : JSON.parse(String(init.body));
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-network`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("network API wire pins", () => {
  it("reads the observation field-for-field, including coverage gaps", async () => {
    const observation = {
      links: [{
        index: 2,
        name: "enp1s0",
        flags: ["UP", "LOWER_UP"],
        state: "UP",
        mtu: 1500,
        mac: "02:00:00:00:00:01",
        addresses: [{ family: "inet", cidr: "192.0.2.10/24", scope: "global", dynamic: true }],
      }],
      routes: [{ default: true, via: "192.0.2.1", dev: "enp1s0", metric: 100 }],
      coverage: "PARTIAL",
      sourceErrs: { route: "ip route: unavailable" },
      observedAt: "2026-10-08T09:00:00Z",
      haveLinkDetail: false,
      haveNetworkd: true,
    };
    fetchMock.mockResolvedValue(jsonResponse(200, { observation }));
    const result = await observeNetwork();
    expect(lastCall().url).toBe(managerPath(NETWORK_OBSERVE_PATH));
    expect(lastCall().init.method).toBe("GET");
    expect(result.observation).toEqual(observation);
  });

  it("reads pending rollback as an honest null or exact host projection", async () => {
    const pending = {
      state: "scheduled",
      planDigest: "digest-1",
      deadline: "2026-10-08T09:05:00Z",
      secondsRemaining: 300,
      timerPending: true,
      timerUnit: "naslo-network-rollback.timer",
      scriptPath: "/run/naslo/rollback.sh",
    };
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { pending }));
    expect(await getPendingNetworkChange()).toEqual({ pending });
    expect(lastCall().url).toBe(managerPath(NETWORK_PENDING_PATH));
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { pending: null }));
    expect(await getPendingNetworkChange()).toEqual({ pending: null });
  });

  it("previews the exact intent batch without adding client fields", async () => {
    const intents: NetworkIntent[] = [
      { kind: "static-address", link: "enp1s0", addr: "192.0.2.11/24" },
      { kind: "mtu-set", link: "enp1s0", mtu: 1400 },
    ];
    const preview = {
      intents: [
        { index: 0, kind: "static-address", status: "ALLOW" },
        { index: 1, kind: "mtu-set", status: "ALLOW" },
      ],
      blocked: false,
      refusals: 0,
      survives: true,
      survivingPaths: [{ link: "enp1s0", addr: "192.0.2.11" }],
    };
    fetchMock.mockResolvedValue(jsonResponse(200, { preview }));
    expect(await previewNetworkChanges(intents)).toEqual({ preview });
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(NETWORK_PREVIEW_PATH));
    expect(init.method).toBe("POST");
    expect(bodyOf(init)).toEqual({ intents });
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-network");
  });

  it("applies only through the explicit confirm=true wire gate", async () => {
    const intents: NetworkIntent[] = [{ kind: "dhcp-disable", link: "enp1s0" }];
    const result = {
      planDigest: "digest-2",
      appliedAt: "2026-10-08T09:01:00Z",
      rollback: {
        planDigest: "digest-2",
        deadline: "2026-10-08T09:06:00Z",
        delaySeconds: 300,
        timerUnit: "naslo-network-rollback.timer",
        scriptPath: "/run/naslo/rollback.sh",
      },
    };
    fetchMock.mockResolvedValue(jsonResponse(200, { result }));
    expect(await applyNetworkChanges(intents)).toEqual({ result });
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(NETWORK_APPLY_PATH));
    expect(init.method).toBe("POST");
    expect(bodyOf(init)).toEqual({ intents, confirm: true });
  });

  it("confirms by the pending plan digest", async () => {
    const result = { planDigest: "digest-2", outcome: "rollback-cancelled", at: "2026-10-08T09:02:00Z" };
    fetchMock.mockResolvedValue(jsonResponse(200, { result }));
    expect(await confirmNetworkChange("digest-2")).toEqual({ result });
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(NETWORK_CONFIRM_PATH));
    expect(init.method).toBe("POST");
    expect(bodyOf(init)).toEqual({ planDigest: "digest-2" });
  });
});
