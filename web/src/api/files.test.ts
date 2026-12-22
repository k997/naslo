/*
 * Files read-plane wire-pin tests (issue naslo-53j.3). Every assertion
 * pins ONE wire fact against internal/api/files.go:
 *
 *  - routes: POST /api/v1/files/list|stat|read (files.go:239-241);
 *  - list body {rootId, path?, limit?, cursor?} — path/cursor omitted
 *    when empty (omitempty on the Go side); the cursor is echoed back
 *    VERBATIM (opaque signed string, NX-0388);
 *  - response {entries:[{name,isDir,size,modTime,objectToken?}],
 *    nextCursor?, complete} decoded field-for-field;
 *  - the 410 RESCAN_REQUIRED family: files.go:53-68 declares codes the
 *    client.ts union predates → the envelope arrives through the
 *    wire-drift collapse (INTERNAL + details.unexpectedCode/serverMessage);
 *    fileErrorCode/fileErrorMessage surface the SERVER's verbatim answer,
 *    and isFilesRescanRequired keys off the fixed status 410;
 *  - read = requestRaw: the Response comes back UNREAD (stream untouched).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  FILE_LIST_PATH,
  FILE_READ_PATH,
  FILE_ROOTS_PATH,
  FILE_STAT_PATH,
  fileErrorCode,
  fileErrorMessage,
  isFilesRescanRequired,
  listFileRoots,
  listFiles,
  readFile,
  statFile,
} from "./files.ts";
import { ApiError, CSRF_HEADER_NAME, isApiError } from "./client.ts";
import { CSRF_COOKIE_NAME } from "./client.ts";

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

describe("files/roots wire pin (naslo-oivm.2)", () => {
  it("GETs the route literal and decodes {roots, virtualRootId} field-for-field", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        roots: [{ id: "spc-1", name: "Media", nestedUnder: "spc-0" }],
        virtualRootId: "vroot:aggregate",
      }),
    );
    const out = await listFileRoots();
    const call = lastCall();
    expect(call.url).toBe("/api/v1/files/roots");
    expect(call.init.method).toBe("GET");
    expect(call.init.body).toBeUndefined();
    expect(out.roots).toEqual([{ id: "spc-1", name: "Media", nestedUnder: "spc-0" }]);
    expect(out.virtualRootId).toBe("vroot:aggregate");
    expect(FILE_ROOTS_PATH).toBe("/api/v1/files/roots");
  });

  it("hands the empty-roots honest answer through untouched (no default root fabrication)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { roots: [], virtualRootId: "vroot:aggregate" }),
    );
    const out = await listFileRoots();
    expect(out.roots).toEqual([]);
  });
});

describe("files/list wire pin", () => {
  it("POSTs the route literal with rootId only at the root", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { entries: [], complete: true }),
    );
    await listFiles({ rootId: "main" });
    const { url, init } = lastCall();
    expect(url).toBe(FILE_LIST_PATH);
    expect(url).toBe("/api/v1/files/list"); // files.go route literal
    expect(init.method).toBe("POST");
    expect(headersOf(init)["Content-Type"]).toBe("application/json");
    // Double-submit CSRF rides every unsafe method (client.ts contract).
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(init.body))).toEqual({ rootId: "main" });
  });

  it("sends the wire path verbatim and decodes the page field-for-field", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        entries: [
          { name: "docs", isDir: true, size: 0, modTime: "2026-10-05T00:00:00Z" },
          { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-1" },
        ],
        nextCursor: "signed-opaque-cursor",
        complete: false,
      }),
    );
    const page = await listFiles({ rootId: "main", path: "docs", limit: 100 });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      rootId: "main",
      path: "docs",
      limit: 100,
    });
    expect(page.entries).toHaveLength(2);
    expect(page.entries[0]?.name).toBe("docs");
    expect(page.entries[0]?.isDir).toBe(true);
    expect(page.entries[1]?.size).toBe(12);
    expect(page.entries[1]?.objectToken).toBe("tok-1");
    expect(page.nextCursor).toBe("signed-opaque-cursor");
    expect(page.complete).toBe(false);
  });

  it("echoes the cursor verbatim (opaque signed string, never parsed)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { entries: [], complete: true }));
    const signed = 'sig:v1:eyJhZnRlciI6ImQiLCJyb290IjoibWFpbiJ9';
    await listFiles({ rootId: "main", path: "docs", cursor: signed });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      rootId: "main",
      path: "docs",
      cursor: signed,
    });
  });

  it("maps the 410 RESCAN_REQUIRED envelope to the server's verbatim answer", async () => {
    // files.go rescanRequired(): uniform wire code RESCAN_REQUIRED, 410.
    // The code IS in the client union (integration: client.ts declares the
    // files read-surface codes), so the envelope decodes typed — no
    // wire-drift collapse, and the surfacing helpers pass the server's
    // answer through unchanged.
    fetchMock.mockImplementation(async () =>
      jsonResponse(410, {
        error: { code: "RESCAN_REQUIRED", message: "files: the paged directory was replaced mid-walk" },
      }),
    );
    const err = await listFiles({ rootId: "main", cursor: "stale" }).catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(410);
    expect(apiErr.code).toBe("RESCAN_REQUIRED");
    expect(apiErr.message).toBe("files: the paged directory was replaced mid-walk");
    expect(fileErrorCode(err)).toBe("RESCAN_REQUIRED");
    expect(fileErrorMessage(err)).toBe("files: the paged directory was replaced mid-walk");
    expect(isFilesRescanRequired(err)).toBe(true);
  });

  it("passes typed codes through and keeps 410 the only rescan trigger", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "files: no access" } }),
    );
    const err = await listFiles({ rootId: "private-root" }).catch((e: unknown) => e);
    expect(fileErrorCode(err)).toBe("PERMISSION_DENIED");
    expect(fileErrorMessage(err)).toBe("files: no access");
    expect(isFilesRescanRequired(err)).toBe(false);
  });
});

describe("files/stat wire pin", () => {
  it("POSTs {rootId, path?, objectToken?} and decodes the stat view", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        name: "notes.txt",
        path: "docs/notes.txt",
        isDir: false,
        size: 12,
        modTime: "2026-10-05T01:00:00Z",
        objectToken: "tok-9",
      }),
    );
    const stat = await statFile({ rootId: "main", path: "docs/notes.txt", objectToken: "tok-9" });
    const { url, init } = lastCall();
    expect(url).toBe(FILE_STAT_PATH);
    expect(url).toBe("/api/v1/files/stat");
    expect(JSON.parse(String(init.body))).toEqual({
      rootId: "main",
      path: "docs/notes.txt",
      objectToken: "tok-9",
    });
    expect(stat.name).toBe("notes.txt");
    expect(stat.path).toBe("docs/notes.txt");
    expect(stat.isDir).toBe(false);
    expect(stat.size).toBe(12);
    expect(stat.objectToken).toBe("tok-9");
  });
});

describe("files/read wire pin (download escape hatch)", () => {
  it("POSTs through requestRaw and hands back the UNREAD byte stream", async () => {
    const payload = new TextEncoder().encode("file-bytes-here");
    fetchMock.mockImplementation(async () =>
      new Response(payload, {
        status: 200,
        headers: { "Content-Type": "application/octet-stream", "Content-Length": String(payload.byteLength) },
      }),
    );
    const res = await readFile({ rootId: "main", path: "docs/notes.txt", objectToken: "tok-1" });
    const { url, init } = lastCall();
    expect(url).toBe(FILE_READ_PATH);
    expect(url).toBe("/api/v1/files/read");
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toEqual({
      rootId: "main",
      path: "docs/notes.txt",
      objectToken: "tok-1",
    });
    // Stream is handed back unread: the caller decides how to consume it.
    expect(res.status).toBe(200);
    expect(res.headers.get("Content-Type")).toBe("application/octet-stream");
    expect(res.body).not.toBeNull();
  });

  it("decodes the refusal envelope on the raw path (same typed ApiError)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "files: root is not registered" } }),
    );
    const err = await readFile({ rootId: "ghost", path: "x" }).catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).code).toBe("NOT_FOUND");
    expect((err as ApiError).status).toBe(404);
  });

  it("surfaces OBJECT_GONE (410 family) verbatim through the collapse", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(410, { error: { code: "OBJECT_GONE", message: "files: object is gone" } }),
    );
    const err = await readFile({ rootId: "main", path: "x" }).catch((e: unknown) => e);
    expect(fileErrorCode(err)).toBe("OBJECT_GONE");
    expect(fileErrorMessage(err)).toBe("files: object is gone");
    expect(isFilesRescanRequired(err)).toBe(true);
  });
});

/* --------------------------------------------------------------------- */
/* naslo-d9x.8 preview/thumbnail face (internal/api/files_preview.go)     */
/* --------------------------------------------------------------------- */

import {
  FILE_PREVIEW_PATH,
  FILE_PREVIEW_CAPABILITIES_PATH,
  FILE_THUMBNAIL_PATH,
  fetchPreview,
  fetchThumbnail,
  previewCapabilities,
} from "./files.ts";

describe("files/preview wire pin", () => {
  it("POSTs the route literal with {rootId, path, objectToken?}", async () => {
    fetchMock.mockImplementation(async () => new Response("img-bytes", { status: 200 }));
    await fetchPreview({ rootId: "main", path: "pics/a.png", objectToken: "tok-9" });
    const { url, init } = lastCall();
    expect(url).toBe(FILE_PREVIEW_PATH);
    expect(url).toBe("/api/v1/files/preview"); // files_preview.go route literal
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(init.body))).toEqual({ rootId: "main", path: "pics/a.png", objectToken: "tok-9" });
    // Empty tokens are omitted (omitempty on the Go side).
    await fetchPreview({ rootId: "main", path: "pics/a.png" });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ rootId: "main", path: "pics/a.png" });
  });

  it("hands the preview Response back UNREAD (caller picks img/pre)", async () => {
    fetchMock.mockImplementation(async () =>
      new Response("raw-bytes", { status: 200, headers: { "Content-Type": "image/png" } }),
    );
    const res = await fetchPreview({ rootId: "main", path: "pics/a.png" });
    expect(res.status).toBe(200);
    expect(res.headers.get("Content-Type")).toBe("image/png");
    expect(await res.text()).toBe("raw-bytes");
  });

  it("decodes the preview refusal envelope verbatim (PAYLOAD_TOO_LARGE 413)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(413, { error: { code: "PAYLOAD_TOO_LARGE", message: "files: the object exceeds the preview size budget" } }),
    );
    const err = await fetchPreview({ rootId: "main", path: "big.bin" }).catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).code).toBe("PAYLOAD_TOO_LARGE");
    expect((err as ApiError).status).toBe(413);
    expect(fileErrorCode(err)).toBe("PAYLOAD_TOO_LARGE");
  });
});

describe("files/thumbnail wire pin", () => {
  it("POSTs the route literal with the token carried", async () => {
    fetchMock.mockImplementation(async () => new Response(new Uint8Array([1]), { status: 200 }));
    await fetchThumbnail({ rootId: "main", path: "pics/a.png", objectToken: "tok-2" });
    const { url, init } = lastCall();
    expect(url).toBe(FILE_THUMBNAIL_PATH);
    expect(url).toBe("/api/v1/files/thumbnail"); // files_preview.go route literal
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toEqual({ rootId: "main", path: "pics/a.png", objectToken: "tok-2" });
  });

  it("surfaces generation failures with the server's code (SERVER_BUSY 503)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(503, { error: { code: "SERVER_BUSY", message: "content: budget in use" } }),
    );
    const err = await fetchThumbnail({ rootId: "main", path: "pics/a.png" }).catch((e: unknown) => e);
    expect(fileErrorCode(err)).toBe("SERVER_BUSY");
    expect(fileErrorMessage(err)).toBe("content: budget in use");
  });
});

describe("files/preview/capabilities wire pin", () => {
  it("POSTs the route literal and decodes the capability report", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        preview: { image: true, text: true, video: false },
        thumbnail: { image: true },
        limits: { maxPreviewBytes: 65536, maxTextSampleBytes: 4096, maxThumbnailSourceBytes: 65536 },
      }),
    );
    const caps = await previewCapabilities();
    const { url, init } = lastCall();
    expect(url).toBe(FILE_PREVIEW_CAPABILITIES_PATH);
    expect(url).toBe("/api/v1/files/preview/capabilities"); // files_preview.go route literal
    expect(init.method).toBe("POST");
    // video:false is product data the UI obeys (无能力不显示入口).
    expect(caps.preview.video).toBe(false);
    expect(caps.thumbnail.image).toBe(true);
    expect(caps.limits.maxPreviewBytes).toBe(65536);
  });

  it("surfaces the 401 refusal (session-gated like every files route)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "files: session required" } }),
    );
    const err = await previewCapabilities().catch((e: unknown) => e);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
  });
});

describe("files/list sort word form (naslo-nub6p)", () => {
  it("non-default sort/order ride the body; wire defaults are omitted so pre-sort requests stay byte-identical", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { entries: [], complete: true }));
    await listFiles({ rootId: "spc-1" });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ rootId: "spc-1" });
    // Explicit wire defaults normalize OUT of the body (the server treats
    // the empty word as the default — same bytes as a pre-sort client).
    await listFiles({ rootId: "spc-1", sort: "name", order: "asc" });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ rootId: "spc-1" });
    await listFiles({ rootId: "spc-1", sort: "size", order: "desc" });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ rootId: "spc-1", sort: "size", order: "desc" });
  });

  it("afterValue echoes the anchor key value — an explicit 0 survives (empty-file anchors are real)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { entries: [], complete: true }));
    await listFiles({ rootId: "spc-1", sort: "size", cursor: "fcur1.abc", afterValue: 0 });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      rootId: "spc-1",
      cursor: "fcur1.abc",
      sort: "size",
      afterValue: 0,
    });
  });

  it("decodes nextCursorValue from the response (the size/mtime anchor echo)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { entries: [], nextCursor: "fcur1.abc", nextCursorValue: 7, complete: false }),
    );
    const out = await listFiles({ rootId: "spc-1" });
    expect(out.nextCursor).toBe("fcur1.abc");
    expect(out.nextCursorValue).toBe(7);
    // A name-sort page carries none (the name is the whole anchor).
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { entries: [], nextCursor: "fcur1.def", complete: false }),
    );
    const namePage = await listFiles({ rootId: "spc-1" });
    expect(namePage.nextCursorValue).toBeUndefined();
  });
});
