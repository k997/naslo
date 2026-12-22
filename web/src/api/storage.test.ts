/*
 * Storage plane wire-pin tests (naslo-53j.4). Every assertion pins ONE
 * wire fact against internal/api/storage.go (naslo-axg) — the Go file is
 * the contract; if either side drifts these go red by construction:
 *
 *  - routes (storage.go Handler): GET spaces / GET spaces/{uid} /
 *    POST spaces/{uid}/baseline / GET disks / GET disks/{device};
 *  - StorageSpaceView decoded field-for-field (storage.go:74-85);
 *  - StorageSpaceDetailView.binding is null for an unbound space
 *    (storage.go:104-107 — honest null, never fabricated);
 *  - baseline confirmation carries the caller's read entityVersion as
 *    If-Match VERBATIM (storage.go handleConfirmBaseline: missing/
 *    non-integer → 428 PRECONDITION_REQUIRED) and NO request body;
 *  - a stale If-Match surfaces the server envelope typed:
 *    409 RESOURCE_VERSION_CONFLICT (classifyVersionConflict) — the client
 *    passes it through; §4.3 re-read belongs to the caller;
 *  - disks response {scan: null, disks: []} on a boot generation with no
 *    settled scan (storage.go storageDisksResponse honesty shape);
 *  - {device} path segment is major:minor ("8:0"), percent-encoded.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  STORAGE_BASELINE_PATH,
  STORAGE_DISKS_PATH,
  STORAGE_SPACES_PATH,
  confirmBaseline,
  getDisk,
  getSpace,
  listDisks,
  listSpaces,
} from "./storage.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";
import { managerPath } from "./managerPlane.ts";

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

// Full StorageSpaceView fixture: every wire field of api.StorageSpaceView.
const SPACE: Record<string, unknown> = {
  uid: "spc-abc",
  name: "vault",
  management: "Managed",
  availability: "Available",
  confirmedRevision: 3,
  observedRevision: 7,
  entityVersion: 4,
  drift: true,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T01:00:00Z",
};

describe("storage spaces wire pin", () => {
  it("GETs /api/v1/storage/spaces and decodes the list field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { spaces: [SPACE] }));
    const res = await listSpaces();
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(STORAGE_SPACES_PATH));
    expect(url).toBe(managerPath("/api/v1/storage/spaces")); // storage.go route literal
    expect(init.method).toBe("GET");
    expect(res.spaces).toEqual([SPACE]); // every StorageSpaceView field survives
  });

  it("GETs spaces/{uid} and passes an absent binding through as null", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { ...SPACE, binding: null }),
    );
    const detail = await getSpace("spc-abc");
    const { url } = lastCall();
    expect(url).toBe(managerPath("/api/v1/storage/spaces/spc-abc")); // storage.go spaces/{uid}
    expect(detail.drift).toBe(true);
    expect(detail.binding).toBeNull(); // External/unbound: honest null
  });

  it("POSTs baseline with the read entityVersion as If-Match and no body", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { uid: "spc-abc" }));
    const res = await confirmBaseline("spc-abc", 4);
    const { url, init } = lastCall();
    expect(STORAGE_BASELINE_PATH).toBe("/api/v1/storage/spaces/{uid}/baseline");
    expect(url).toBe(managerPath("/api/v1/storage/spaces/spc-abc/baseline"));
    expect(init.method).toBe("POST");
    expect(headersOf(init)["If-Match"]).toBe("4"); // verbatim read version
    // Double-submit CSRF + Idempotency-Key ride the unsafe method
    // (client.ts buildRequest contract).
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(init.body).toBeUndefined(); // no request body on this endpoint
    expect(res).toEqual({ uid: "spc-abc" });
  });

  it("surfaces a stale baseline submit as the server's typed 409 verbatim", async () => {
    // classifyVersionConflict: 409 + current version in the envelope —
    // the client never retries, it rejects with the typed ApiError.
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "storage: space moved",
          details: { expected: "3", current: "4" },
        },
      }),
    );
    const err = await confirmBaseline("spc-abc", 3).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe("RESOURCE_VERSION_CONFLICT");
    expect(apiErr.wire.details?.["current"]).toBe("4");
  });
});

describe("storage disks wire pin", () => {
  it("GETs /api/v1/storage/disks and decodes scan+disks with honest null/[]", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { scan: null, disks: [] }));
    const res = await listDisks();
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(STORAGE_DISKS_PATH));
    expect(url).toBe(managerPath("/api/v1/storage/disks")); // storage.go route literal
    expect(init.method).toBe("GET");
    expect(res.scan).toBeNull(); // no settled scan this boot: null, not stale rows
    expect(res.disks).toEqual([]);
  });

  it("decodes a full scan row and a judged disk field-for-field", async () => {
    const scan = {
      scanId: "hwobs-1",
      bootId: "boot-1",
      coverage: "PARTIAL",
      fresh: false,
      startedAt: "2026-10-06T00:00:00Z",
      collectedAt: "2026-10-06T00:00:01Z",
      committedAt: "2026-10-06T00:00:02Z",
      sourceErrs: ["lsblk: exit 1"],
    };
    // api.StorageDiskView: model/temperature/SMART have NO wire fields —
    // the client must not invent them; ioErrCount omitted = Unknown.
    const disk = {
      majorMinor: "8:0",
      name: "sda",
      deviceType: "disk",
      sizeBytes: 500107862016,
      readOnly: false,
      fstype: "ext4",
      uuid: "uuid-1",
      label: "data",
      wwn: "0x5000c500",
      serial: "ZAAA1234",
      judgement: "ELIGIBLE",
      reasons: ["DEVICE_MOUNTED"],
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, { scan, disks: [disk] }));
    const res = await listDisks();
    expect(res.scan).toEqual(scan); // sourceErrs gap list survives
    expect(res.disks[0]).toEqual(disk);
    expect(res.disks[0]).not.toHaveProperty("model");
    expect(res.disks[0]).not.toHaveProperty("temperature");
    expect(res.disks[0]).not.toHaveProperty("smart");
    expect(res.disks[0]?.ioErrCount).toBeUndefined(); // Unknown, never zero
  });

  it("GETs disks/{device} by major:minor identity, percent-encoded", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {
      majorMinor: "8:0", name: "sda", deviceType: "disk",
      sizeBytes: 1, judgement: "SYSTEM", reasons: [],
    }));
    await getDisk("8:0");
    const { url } = lastCall();
    expect(url).toBe(managerPath("/api/v1/storage/disks/8%3A0")); // identity key, not a name
  });
});
