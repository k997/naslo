/*
 * Status wire-pin tests (naslo-53j.6). Every assertion pins ONE wire
 * fact against internal/api/status.go (naslo-0t4.2) — the Go file is
 * the contract; if either side drifts these go red by construction:
 *
 *  - route (status.go Handler): GET /api/v1/status, session-gated;
 *  - the snapshot decodes field-for-field (api.StatusView:
 *    collectedAt/cpuPercent?/mem?/temps[]/ups?/notes?) with the domain's
 *    absence vocabulary intact — cpuPercent/mem ABSENT stay absent (no
 *    zero folding), temps arrives as [] when nothing is readable, ups
 *    absent stays absent;
 *  - GET is safe: no CSRF header, no Idempotency-Key, no request body;
 *  - typed refusals pass through verbatim and are never retried here:
 *    409 OBSERVATION_STALE is the face's "unknown observation" state
 *    (status.go: polling again is the legal path, a fabricated zero is
 *    not).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { STATUS_PATH, getStatus } from "./status.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): FetchCall {
  const calls = fetchMock.mock.calls;
  const last = calls[calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

function headersOf(init: RequestInit): Record<string, string> {
  return (init.headers ?? {}) as Record<string, string>;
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

// Full api.StatusView fixture: every wire field, exactly as the Go test
// (statusFixedView) projects them.
const FULL_SNAPSHOT: Record<string, unknown> = {
  collectedAt: "2026-10-05T08:00:00Z",
  cpuPercent: 12.5,
  mem: { totalBytes: 1000, availableBytes: 250, usedBytes: 750 },
  temps: [{ name: "thermal_zone0", type: "x86_pkg_temp", celsius: 45.5 }],
  disks: [
    { device: "/dev/sda", temperatureCelsius: 0, healthPassed: true },
    { device: "/dev/sdb", detail: "smartctl exited 2: … Permission denied" },
  ],
  ups: { condition: "ON_BATTERY", onBattery: true, upsName: "ups-1" },
  notes: ["cpu: first sample, no baseline yet"],
};

describe("status wire pin", () => {
  it("GETs /api/v1/status and decodes the snapshot field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, FULL_SNAPSHOT));
    const res = await getStatus();
    const { url, init } = lastCall();
    expect(STATUS_PATH).toBe("/api/v1/status"); // route literal
    expect(url).toBe(STATUS_PATH);
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(headersOf(init)["Idempotency-Key"]).toBeUndefined();
    expect(init.body).toBeUndefined();
    // Every field survives verbatim, including the UPS absence of reason
    // (KNOWN condition carries none) and the diagnostics note.
    expect(res).toEqual(FULL_SNAPSHOT);
  });

  it("keeps the absence vocabulary: cpuPercent/mem/ups absent stay absent, temps stays []", async () => {
    // A host with no CPU baseline yet, no thermal zones, no UPS source —
    // exactly the legal absence forms status.go names.
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { collectedAt: "2026-10-05T08:00:00Z", temps: [] }),
    );
    const res = await getStatus();
    expect(res.collectedAt).toBe("2026-10-05T08:00:00Z");
    expect(res.cpuPercent).toBeUndefined();
    expect(res.mem).toBeUndefined();
    expect(res.ups).toBeUndefined();
    expect(res.notes).toBeUndefined();
    expect(res.temps).toEqual([]);
  });

  it("keeps a negative Celsius reading verbatim (zero-below is legal) and an UNKNOWN UPS reason", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        collectedAt: "2026-10-05T08:00:00Z",
        temps: [{ name: "acpitz", celsius: -2.5 }],
        ups: { condition: "UNKNOWN", onBattery: false, reason: "no communication with the UPS" },
      }),
    );
    const res = await getStatus();
    expect(res.temps[0]?.celsius).toBe(-2.5);
    expect(res.temps[0]?.type).toBeUndefined(); // type omitempty stays absent
    expect(res.ups?.condition).toBe("UNKNOWN");
    expect(res.ups?.reason).toBe("no communication with the UPS");
  });

  it("surfaces the typed OBSERVATION_STALE refusal verbatim (unknown observation, not zero)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "OBSERVATION_STALE",
          message:
            "status: no fresh health observation is available yet; poll again shortly",
        },
      }),
    );
    const err = await getStatus().then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("OBSERVATION_STALE");
    expect(apiErr.wire.message).toBe(
      "status: no fresh health observation is available yet; poll again shortly",
    );
  });
});
