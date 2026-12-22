import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CSRF_COOKIE_NAME } from "../../api/client.ts";
import { managerPath } from "../../api/managerPlane.ts";
import { en } from "../../i18n.ts";
import { mountNetworkView, supportedNetworkActions } from "./networkApp.ts";
import type { NetworkObservation } from "../../api/network.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  while (!cond()) {
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

const OBSERVATION: NetworkObservation = {
  links: [{
    index: 2,
    name: "enp1s0",
    flags: ["UP", "LOWER_UP"],
    state: "UP",
    mtu: 1500,
    addresses: [{ family: "inet", cidr: "192.0.2.10/24", scope: "global", dynamic: true }],
  }],
  routes: [{ default: true, via: "192.0.2.1", dev: "enp1s0", metric: 100 }],
  coverage: "FULL",
  observedAt: "2026-10-08T09:00:00Z",
  haveLinkDetail: false,
  haveNetworkd: true,
};

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-network`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  for (const node of [...document.body.children]) node.remove();
});

describe("Network management view", () => {
  it("exposes configuration families only when observation evidence is complete", () => {
    expect(supportedNetworkActions({ ...OBSERVATION, coverage: "PARTIAL" })).toEqual([]);
    const actions = supportedNetworkActions(OBSERVATION);
    expect(actions).toContain("static-address");
    expect(actions).toContain("static-route");
    expect(actions).toContain("mtu-set");
    expect(actions).toContain("dhcp-disable");
    expect(actions).not.toContain("bond-create");
    expect(supportedNetworkActions({ ...OBSERVATION, haveNetworkd: false })).not.toContain("dhcp-enable");
    expect(supportedNetworkActions({ ...OBSERVATION, haveLinkDetail: true })).toContain("vlan-create");
  });

  it("groups matching observation and pending-read failures, then recovers on one retry", async () => {
    let unavailable = true;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/network")) {
        return unavailable
          ? jsonResponse(404, { error: { code: "NOT_FOUND", message: "naslo: no route is mounted under /api/v1" } })
          : jsonResponse(200, { observation: OBSERVATION });
      }
      if (url === managerPath("/api/v1/network/changes/pending")) {
        return unavailable
          ? jsonResponse(404, { error: { code: "NOT_FOUND", message: "naslo: no route is mounted under /api/v1" } })
          : jsonResponse(200, { pending: null });
      }
      throw new Error(`unexpected fetch ${url}`);
    });

    const root = document.createElement("div");
    mountNetworkView(root);
    document.body.append(root);
    await until(
      () => root.querySelector('[data-testid="network-pending-shared-unavailable"]') !== null,
      "shared network read failure",
    );

    expect(root.querySelectorAll(".naslo-refusal")).toHaveLength(1);
    expect(root.querySelector('[data-testid="network-observation-error-message"]')?.textContent)
      .toBe(en["network.observation.unavailable"]);
    expect(root.querySelector('[data-testid="network-observation-error-message"]')?.textContent)
      .not.toContain("NOT_FOUND");
    expect(root.querySelector('[data-testid="network-observation-error-message"]')?.parentElement?.getAttribute("role"))
      .toBe("status");
    expect(root.querySelector('[data-testid="network-observation-error-message"]')?.parentElement?.classList.contains("network-unavailable"))
      .toBe(true);
    expect(root.querySelector('[data-testid="network-observation-error-details"]')?.getAttribute("open"))
      .toBeNull();
    expect(root.querySelector('[data-testid="network-observation-error-details-code"]')?.textContent)
      .toContain("NOT_FOUND");
    expect(root.querySelector('[data-testid="network-pending-shared-unavailable"]')?.textContent)
      .toBe(en["network.pending.sharedUnavailable"]);

    unavailable = false;
    (root.querySelector('[data-testid="network-observation-error-retry"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="network-links"]') !== null, "network reads recover");
    expect(root.querySelector('[data-testid="network-pending-shared-unavailable"]')).toBeNull();
    expect(root.querySelector('[data-testid="network-observation-error-details"]')).toBeNull();

    // naslo-9o28c: the observation's status words carry their semantic
    // tone (UP/FULL read as success); the words themselves stay verbatim.
    expect(root.querySelector('[data-testid="network-coverage"]')?.textContent).toBe("FULL");
    expect(root.querySelector('[data-testid="network-coverage"]')?.getAttribute("data-tone")).toBe("success");
    expect(root.querySelector('[data-testid="network-link-state"]')?.textContent).toBe("UP");
    expect(root.querySelector('[data-testid="network-link-state"]')?.getAttribute("data-tone")).toBe("success");
  });

  it("does not offer confirmation for a rollback already skipped on drift", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/network")) return jsonResponse(200, { observation: OBSERVATION });
      if (url === managerPath("/api/v1/network/changes/pending")) {
        return jsonResponse(200, { pending: {
          state: "skipped-drift",
          planDigest: "digest-network-drift",
          outcome: "skipped-drift premise=changed",
        } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });

    const root = document.createElement("div");
    mountNetworkView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="network-pending-state"]') !== null, "drift-skipped pending state");
    expect(root.querySelector('[data-testid="network-confirm"]')).toBeNull();
    expect(root.querySelector('[data-testid="network-pending-outcome"]')?.textContent).toContain("skipped-drift");
  });

  it("uses the preview → apply → pending → confirm flow and re-reads host state", async () => {
    let applied = false;
    let confirmed = false;
    const pendingScheduled = {
      state: "scheduled",
      planDigest: "digest-network-1",
      deadline: "2026-10-08T09:05:00Z",
      secondsRemaining: 300,
      timerPending: true,
      timerUnit: "naslo-network-rollback.timer",
      scriptPath: "/run/naslo/network-rollback.sh",
    };
    const pendingConfirmed = { ...pendingScheduled, state: "confirmed", secondsRemaining: 0, timerPending: false };
    const preview = {
      intents: [{ index: 0, kind: "static-address", status: "ALLOW" }],
      blocked: false,
      refusals: 0,
      survives: true,
      survivingPaths: [{ link: "enp1s0", addr: "192.0.2.11" }],
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === managerPath("/api/v1/network")) return jsonResponse(200, { observation: OBSERVATION });
      if (url === managerPath("/api/v1/network/changes/pending")) {
        return jsonResponse(200, { pending: !applied ? null : confirmed ? pendingConfirmed : pendingScheduled });
      }
      if (url === managerPath("/api/v1/network/changes/preview")) return jsonResponse(200, { preview });
      if (url === managerPath("/api/v1/network/changes/apply")) {
        applied = true;
        return jsonResponse(200, {
          result: {
            planDigest: "digest-network-1",
            appliedAt: "2026-10-08T09:00:30Z",
            rollback: {
              planDigest: "digest-network-1",
              deadline: "2026-10-08T09:05:00Z",
              delaySeconds: 300,
              timerUnit: "naslo-network-rollback.timer",
              scriptPath: "/run/naslo/network-rollback.sh",
            },
          },
        });
      }
      if (url === managerPath("/api/v1/network/changes/confirm")) {
        expect(JSON.parse(String(init?.body))).toEqual({ planDigest: "digest-network-1" });
        confirmed = true;
        return jsonResponse(200, {
          result: { planDigest: "digest-network-1", outcome: "rollback-cancelled", at: "2026-10-08T09:01:00Z" },
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });

    const root = document.createElement("div");
    const view = mountNetworkView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="network-links"]') !== null, "observation");
    expect(root.querySelector('[data-testid="network-intent-form"]')).toBeNull();

    (root.querySelector('[data-testid="network-mode-advanced"]') as HTMLButtonElement).click();
    const address = root.querySelector<HTMLInputElement>('[data-network-field="addr"]');
    expect(address).not.toBeNull();
    (address as HTMLInputElement).value = "192.0.2.11/24";
    (root.querySelector('[data-testid="network-draft-add"]') as HTMLButtonElement).click();
    // naslo-9o28c: the draft reads as an action sentence (action word +
    // object) and the exact JSON folds one click away.
    const draftRow = root.querySelector('[data-testid="network-draft-row"]')!;
    expect(draftRow.textContent).toContain("192.0.2.11/24");
    expect(root.querySelector('[data-testid="network-draft-summary"]')?.textContent).toContain(
      en["network.action.static-address"],
    );
    expect(root.querySelector('[data-testid="network-draft-summary"]')?.textContent).not.toContain('"kind"');
    expect(root.querySelector('[data-testid="network-draft-json"]')?.textContent).toBe(
      JSON.stringify({ kind: "static-address", link: "enp1s0", addr: "192.0.2.11/24" }),
    );

    (root.querySelector('[data-testid="network-preview"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="network-preview-result"]') !== null, "preview result");
    expect(root.querySelector('[data-testid="network-apply"]')).not.toBeNull();
    (root.querySelector('[data-testid="network-apply"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') !== null, "explicit apply confirmation");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="network-confirm"]') !== null, "pending rollback");
    expect(root.querySelector('[data-testid="network-apply-result"]')).not.toBeNull();

    (root.querySelector('[data-testid="network-confirm"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="network-confirm-outcome"]') !== null, "confirmation result");
    expect(root.querySelector('[data-testid="network-confirm-outcome"]')?.textContent).toBe("rollback-cancelled");
    expect(fetchMock.mock.calls.map(([input]) => String(input))).toEqual(expect.arrayContaining([
      managerPath("/api/v1/network/changes/preview"),
      managerPath("/api/v1/network/changes/apply"),
      managerPath("/api/v1/network/changes/confirm"),
    ]));
    expect(fetchMock.mock.calls.filter(([input]) => String(input) === managerPath("/api/v1/network")).length).toBeGreaterThanOrEqual(3);
    expect(root.querySelector('[data-testid="network-pending-state"]')?.textContent).toBe("confirmed");
    // naslo-9o28c: the settled (confirmed) state reads as success; the
    // scheduled wait would read as warning.
    expect(root.querySelector('[data-testid="network-pending-state"] [data-tone]')?.getAttribute("data-tone"))
      .toBe("success");
    view.render();
  });
});
