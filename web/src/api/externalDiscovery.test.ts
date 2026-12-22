/*
 * External backup discovery wire-pin tests (naslo-6yco). Every assertion
 * pins ONE wire fact against internal/api/externaldiscovery.go +
 * docs/api/openapi.yaml (externalDiscoveriesScan / externalDiscoveryImport;
 * ExternalBackupDiscoveryView / ExternalDiscoveryChannelView /
 * ExternalDiscoveryImportRequest / BackupTaskView) — the Go file is the
 * contract; if either side drifts these go red by construction:
 *
 *  - route: GET /api/v1/protection/external/discoveries (safe method — no
 *    CSRF header, client.ts convention); POST
 *    /api/v1/protection/external/discoveries/{discoveryUid}/import with a
 *    {name}-only body (additionalProperties:false — source/target/schedule/
 *    retention are the server's re-derivation from the live row, the
 *    client carries ZERO of them) + CSRF echo + Idempotency-Key;
 *  - vocabulary verbatim: the dpt.9 verdict words and the six channel
 *    reason words pass through untouched (DISCOVERY_IMPORTABLE /
 *    DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT / … and AVAILABLE /
 *    BINARY_ABSENT / NO_FILES / PARSER_UNPINNED / SCAN_FAILED / TRUNCATED
 *    — the pin table below IS the openapi enum, no translation layer);
 *  - envelope: the unwired surface answers 409 EXTERNAL_UNSUPPORTED with
 *    details.reason EXTERNAL_DISCOVERY_NOT_WIRED and BOTH words must
 *    survive byte-for-byte (naslo-gc83: the face rides client.ts
 *    request() and EXTERNAL_UNSUPPORTED is in the client's declared code
 *    union, so the SHARED decoder keeps the code and its details
 *    verbatim — the old face-private decode existed only because the
 *    union lagged);
 *  - import refusals: a verdict-word 409 (non-importable row judged
 *    server-side at import time) passes through verbatim and is NOT the
 *    not-wired state;
 *  - success: 201 decodes BackupTaskView field-for-field, schedule "{}" /
 *    retention "{}" verbatim (dpt.9: import is always a manual task).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  DISCOVERY_CHANNEL_REASONS,
  DISCOVERY_IMPORT_VERDICTS,
  DISCOVERY_NOT_WIRED_CODE,
  DISCOVERY_NOT_WIRED_REASON,
  EXTERNAL_DISCOVERIES_PATH,
  discoveryNotWired,
  externalDiscoveryImport,
  externalDiscoveriesScan,
  isDiscoveryApiError,
} from "./externalDiscovery.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, on401 } from "./client.ts";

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

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("external discovery scan wire pin", () => {
  it("GETs /api/v1/protection/external/discoveries and decodes rows + channels field-for-field, verbatim", async () => {
    const view = {
      discoveries: [
        {
          uid: "xbk-a1",
          channel: "crontab",
          origin: "/etc/crontab",
          line: "17 3 * * * root restic backup --repo /mnt/repo /srv/photos",
          engine: "restic",
          subCommand: "backup",
          state: "PARSED",
          sources: ["/srv/photos"],
          target: "/mnt/repo",
          scheduleWord: "17 3 * * *",
          importable: true,
          importVerdict: "DISCOVERY_IMPORTABLE",
          observedAt: "2026-10-09T01:02:03Z",
        },
        {
          uid: "xbk-b2",
          channel: "crontab",
          origin: "/var/spool/cron/root",
          line: "0 4 * * * rsync -a /srv/docs /mnt/mirror",
          state: "PARSED",
          importable: false,
          importVerdict: "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT",
          observedAt: "2026-10-09T01:02:03Z",
        },
        {
          uid: "xbk-c3",
          channel: "script-paths",
          origin: "/usr/local/sbin/backup.sh",
          line: "tar -czf /mnt/disk.tgz /srv",
          state: "OPAQUE",
          importable: false,
          importVerdict: "DISCOVERY_NOT_UNDERSTOOD",
          observedAt: "2026-10-09T01:02:03Z",
        },
      ],
      channels: [
        { channel: "crontab", available: true, reason: "AVAILABLE", linesSeen: 3, rowsEmitted: 2, unrecognized: 1 },
        {
          channel: "rclone-config",
          available: false,
          reason: "BINARY_ABSENT",
          detail: "rclone not found on PATH",
          linesSeen: 0,
          rowsEmitted: 0,
          unrecognized: 0,
        },
        { channel: "systemd-timer", available: false, reason: "SCAN_FAILED", linesSeen: 0, rowsEmitted: 0, unrecognized: 0 },
        { channel: "script-paths", available: false, reason: "TRUNCATED", linesSeen: 500, rowsEmitted: 1, unrecognized: 7 },
      ],
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, view));
    const res = await externalDiscoveriesScan();
    const { url, init } = lastCall();
    expect(EXTERNAL_DISCOVERIES_PATH).toBe("/api/v1/protection/external/discoveries");
    expect(url).toBe("/api/v1/protection/external/discoveries"); // externaldiscovery.go literal
    expect(init.method).toBe("GET");
    expect(init.credentials).toBe("same-origin");
    // Safe method: no CSRF echo, no Idempotency-Key (client.ts convention).
    expect((init.headers as Record<string, string>)["X-CSRF-Token"]).toBeUndefined();

    // 发现行字段逐字段透传(uid/channel/origin/line/state/importable/
    // importVerdict/observedAt + 可选 engine/subCommand/sources/target/
    // scheduleWord)——发现行只有 importable/importVerdict 标注,客户端不
    // 发明任何「已验证」事实。
    const row1 = res.discoveries[0]!;
    expect(row1.uid).toBe("xbk-a1");
    expect(row1.channel).toBe("crontab");
    expect(row1.origin).toBe("/etc/crontab");
    expect(row1.line).toBe("17 3 * * * root restic backup --repo /mnt/repo /srv/photos");
    expect(row1.engine).toBe("restic");
    expect(row1.subCommand).toBe("backup");
    expect(row1.state).toBe("PARSED");
    expect(row1.sources).toEqual(["/srv/photos"]);
    expect(row1.target).toBe("/mnt/repo");
    expect(row1.scheduleWord).toBe("17 3 * * *"); // 宿主本地时间词原样,不换算
    expect(row1.importable).toBe(true);
    expect(row1.importVerdict).toBe("DISCOVERY_IMPORTABLE");
    expect(row1.observedAt).toBe("2026-10-09T01:02:03Z");
    expect(res.discoveries[1]!.importVerdict).toBe("DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT");
    expect(res.discoveries[1]!.engine).toBeUndefined(); // optional stays absent
    expect(res.discoveries[2]!.state).toBe("OPAQUE");
    expect(res.discoveries[2]!.target).toBeUndefined();

    // 通道盘点行逐字(降级词上屏,计数透传,detail 人读细节透传)。
    const ch0 = res.channels[0]!;
    expect(ch0.channel).toBe("crontab");
    expect(ch0.available).toBe(true);
    expect(ch0.reason).toBe("AVAILABLE");
    expect(ch0.linesSeen).toBe(3);
    expect(ch0.rowsEmitted).toBe(2);
    expect(ch0.unrecognized).toBe(1);
    expect(res.channels[1]!.reason).toBe("BINARY_ABSENT");
    expect(res.channels[1]!.detail).toBe("rclone not found on PATH");
    expect(res.channels[2]!.reason).toBe("SCAN_FAILED");
    expect(res.channels[3]!.reason).toBe("TRUNCATED");
    expect(res.channels[3]!.unrecognized).toBe(7);
  });

  it("decodes an empty answer as ordinary [] sets (zero rows is a normal answer)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { discoveries: [], channels: [] }),
    );
    const res = await externalDiscoveriesScan();
    expect(res.discoveries).toEqual([]);
    expect(res.channels).toEqual([]);
  });
});

describe("external discovery import wire pin", () => {
  it("POSTs {name}-only to /discoveries/{uid}/import with CSRF + Idempotency-Key and decodes the 201 task", async () => {
    const task = {
      uid: "bkt-new",
      name: "photos nightly",
      source: "/srv/photos",
      target: "/mnt/repo",
      schedule: "{}",
      retention: "{}",
      enabled: false,
      createdAt: "2026-10-09T01:02:03Z",
      updatedAt: "2026-10-09T01:02:03Z",
    };
    fetchMock.mockImplementation(async () => jsonResponse(201, task));
    const res = await externalDiscoveryImport("xbk-a1", "photos nightly");
    const { url, init } = lastCall();
    expect(url).toBe("/api/v1/protection/external/discoveries/xbk-a1/import");
    expect(init.method).toBe("POST");
    // additionalProperties:false — 客户端零携带,源/目标/日程/保留全部
    // 由服务端现场重推导。
    expect(JSON.parse(String(init.body))).toEqual({ name: "photos nightly" });
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect((init.headers as Record<string, string>)["Idempotency-Key"]).toBeTruthy();
    // dpt.9 导入裁决逐字:手动日程 + 保留关闭。
    expect(res.uid).toBe("bkt-new");
    expect(res.name).toBe("photos nightly");
    expect(res.schedule).toBe("{}");
    expect(res.retention).toBe("{}");
    expect(res.enabled).toBe(false);
  });
});

describe("external discovery refusal envelope pin", () => {
  it("passes the 409 not-wired envelope through verbatim: code + details.reason survive", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "EXTERNAL_UNSUPPORTED",
          message: "external backup discovery is not available: no channels are wired",
          details: { reason: "EXTERNAL_DISCOVERY_NOT_WIRED" },
        },
      }),
    );
    const err = await externalDiscoveriesScan().catch((e) => e);
    expect(isDiscoveryApiError(err)).toBe(true);
    expect(err.status).toBe(409);
    expect(err.wire.code).toBe("EXTERNAL_UNSUPPORTED"); // 逐字
    expect(err.wire.message).toBe(
      "external backup discovery is not available: no channels are wired",
    );
    expect(err.wire.details?.["reason"]).toBe("EXTERNAL_DISCOVERY_NOT_WIRED"); // 逐字
    expect(discoveryNotWired(err)).toBe(true); // the honest-absence state
  });

  it("passes a verdict-word import 409 through verbatim and it is NOT the not-wired state", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "EXTERNAL_UNSUPPORTED",
          message: "external discovery: row is not importable (re-judged live)",
          details: { reason: "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT", uid: "xbk-b2" },
        },
      }),
    );
    const err = await externalDiscoveryImport("xbk-b2", "x").catch((e) => e);
    expect(err.status).toBe(409);
    expect(err.wire.code).toBe("EXTERNAL_UNSUPPORTED");
    expect(err.wire.details?.["reason"]).toBe("DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT");
    expect(discoveryNotWired(err)).toBe(false); // a different 409 is not absence
  });

  it("collapses a non-envelope refusal to the honest INTERNAL shape (never an invented reason)", async () => {
    fetchMock.mockImplementation(async () =>
      new Response("<html>gateway</html>", {
        status: 502,
        headers: { "Content-Type": "text/html" },
      }),
    );
    const err = await externalDiscoveriesScan().catch((e) => e);
    expect(err.status).toBe(502);
    expect(err.wire.code).toBe("INTERNAL");
    expect(err.wire.message).toBe("request failed with HTTP 502");
    expect(discoveryNotWired(err)).toBe(false);
  });

  it("a 401 on this face IS session death: the shared transport raises the global 401 event (naslo-gc83)", async () => {
    // The old face-private fetch never raised it — a dead session only
    // refused in place and the shell stayed half-alive until some other
    // request happened to refuse. Single-boundary transport restores the
    // teardown-on-401 contract.
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, {
        error: { code: "UNAUTHORIZED", message: "api: session required" },
      }),
    );
    const err = await externalDiscoveriesScan().catch((e) => e);
    expect(isDiscoveryApiError(err)).toBe(true);
    expect(err.status).toBe(401);
    expect(events).toEqual([401]);
    off();
  });
});

describe("external discovery vocabulary pin (openapi enum, closed)", () => {
  it("pins the dpt.9 verdict words word-for-word", () => {
    expect([...DISCOVERY_IMPORT_VERDICTS]).toEqual([
      "DISCOVERY_IMPORTABLE",
      "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT",
      "DISCOVERY_NOT_A_BACKUP_TASK",
      "DISCOVERY_REPO_FORM_ABSENT",
      "DISCOVERY_SOURCE_SHAPE_UNSUPPORTED",
      "DISCOVERY_SOURCE_OUTSIDE_TASK_VOCABULARY",
      "DISCOVERY_TARGET_OUTSIDE_TASK_VOCABULARY",
      "DISCOVERY_RCLONE_CHANNEL_UNPINNED",
      "DISCOVERY_NOT_UNDERSTOOD",
    ]);
  });

  it("pins the six channel availability words word-for-word", () => {
    expect([...DISCOVERY_CHANNEL_REASONS]).toEqual([
      "AVAILABLE",
      "BINARY_ABSENT",
      "NO_FILES",
      "PARSER_UNPINNED",
      "SCAN_FAILED",
      "TRUNCATED",
    ]);
  });

  it("pins the not-wired code + reason pair", () => {
    expect(DISCOVERY_NOT_WIRED_CODE).toBe("EXTERNAL_UNSUPPORTED");
    expect(DISCOVERY_NOT_WIRED_REASON).toBe("EXTERNAL_DISCOVERY_NOT_WIRED");
  });
});
