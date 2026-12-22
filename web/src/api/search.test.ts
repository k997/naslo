/*
 * Content-search client wire-pin tests (naslo-rvj). Every assertion pins
 * ONE wire fact against internal/api/search.go (naslo-d9x.7) — the Go file
 * is the contract; if either side drifts these go red by construction:
 *
 *  - route (search.go Handler): POST /api/v1/search/query ONLY (the
 *    policy/reindex legs are Settings-surface verbs, not this client);
 *  - body is EXACTLY searchQueryRequest (query + omitempty folderUids/limit
 *    — unset axes stay ABSENT from the body, never null, never []);
 *  - POST is unsafe: CSRF double-submit header + Idempotency-Key (client.ts
 *    contract; the route itself is a pure read and ignores the key —
 *    search.go "纯读,无幂等键");
 *  - the answer decodes field-for-field (hits{folderUid,rel,snippet,
 *    folderPath,anchored} / deniedCount / candidatesExamined / limited)
 *    with an empty hit list arriving as [] (never null);
 *  - typed refusals pass through verbatim, never retried here: 422
 *    SCHEMA_INVALID (domain query parse / unknown folder uid), 401
 *    UNAUTHORIZED without a session.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SEARCH_QUERY_PATH, searchContent } from "./search.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IDEMPOTENCY_HEADER_NAME } from "./client.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function callsTo(path: string): FetchCall[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url === path);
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

// Full api.SearchResultView fixture (search.go projection; hits carry the
// server-side anchor fold — naslo-rc2 ①).
const RESULT: Record<string, unknown> = {
  hits: [
    {
      folderUid: "sf-1",
      rel: "docs/notes.txt",
      snippet: "plain [text] search… terms",
      folderPath: "vault/docs",
      anchored: true,
    },
    { folderUid: "sf-2", rel: "media/album.md", snippet: "another [hit]", folderPath: "", anchored: false },
  ],
  deniedCount: 3,
  candidatesExamined: 24,
  limited: true,
};

describe("content search wire pin (naslo-rvj)", () => {
  it("POSTs /api/v1/search/query (route literal) with CSRF + Idempotency-Key", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, RESULT));
    await searchContent({ query: "needle" });
    const call = callsTo(SEARCH_QUERY_PATH)[0];
    expect(SEARCH_QUERY_PATH).toBe("/api/v1/search/query"); // route literal
    expect(call?.init.method).toBe("POST");
    expect(headersOf(call?.init as RequestInit)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(call?.init as RequestInit)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
  });

  it("sends the query EXACTLY; omitempty folderUids/limit stay absent", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, RESULT));
    await searchContent({ query: "needle" });
    expect(JSON.parse(String(callsTo(SEARCH_QUERY_PATH)[0]?.init.body))).toEqual({ query: "needle" });
  });

  it("carries folderUids and limit verbatim when set", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, RESULT));
    await searchContent({ query: "needle", folderUids: ["sf-1", "sf-2"], limit: 8 });
    expect(JSON.parse(String(callsTo(SEARCH_QUERY_PATH)[0]?.init.body))).toEqual({
      query: "needle",
      folderUids: ["sf-1", "sf-2"],
      limit: 8,
    });
  });

  it("decodes SearchResultView field-for-field (hits/deniedCount/candidatesExamined/limited)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, RESULT));
    const res = await searchContent({ query: "needle" });
    expect(res).toEqual(RESULT); // every field survives, snippets verbatim
  });

  it("decodes the anchor fold verbatim: anchored=true carries folderPath, anchored=false carries NO usable path", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, RESULT));
    const res = await searchContent({ query: "needle" });
    expect(res.hits[0]?.folderPath).toBe("vault/docs");
    expect(res.hits[0]?.anchored).toBe(true);
    expect(res.hits[1]?.anchored).toBe(false);
    expect(res.hits[1]?.folderPath).toBe(""); // absence of the fold, never a guessed path
  });

  it("decodes an honest empty answer: hits arrive as [] (never null)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { hits: [], deniedCount: 0, candidatesExamined: 0, limited: false }),
    );
    const res = await searchContent({ query: "zzz" });
    expect(res.hits).toEqual([]);
    expect(res.deniedCount).toBe(0);
    expect(res.limited).toBe(false);
  });

  it("surfaces the domain SCHEMA_INVALID refusal verbatim (query parse / unknown folder uid)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: `content: folder uid has no enabled policy`,
          details: { field: "folderUids" },
        },
      }),
    );
    const err = await searchContent({ query: "x", folderUids: ["sf-gone"] }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("SCHEMA_INVALID");
    expect((err as ApiError).wire.message).toBe(`content: folder uid has no enabled policy`);
  });

  it("surfaces the session refusal verbatim (UNAUTHORIZED without a session)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "search: session required" } }),
    );
    const err = await searchContent({ query: "x" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
    expect((err as ApiError).wire.message).toBe("search: session required");
  });
});
