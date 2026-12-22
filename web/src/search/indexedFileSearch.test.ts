/*
 * Indexed-file leg tests (naslo-rvj; anchor-fold resolution naslo-rc2 ①).
 * Pins, one fact each:
 *
 *  - the open-target mapping (naslo-oivm.2): a hit opens its CONTAINING
 *    directory in the Files app, rooted at the folder's OWN Storage space
 *    (spaceUid + ":" + folderPath + "/" + dirname(rel); a rel at the
 *    folder root opens the folder itself);
 *  - resolution order: the folder row is needed on EVERY hit (spaceUid
 *    roots the key — a folder missing from the index has no open target,
 *    dropped AND COUNTED as unmapped); anchored=true → the SERVER's
 *    folderPath is authoritative (the folder list cannot override it);
 *    anchored=false → the folder list is the path fallback;
 *  - label = basename(rel), snippet rides through verbatim (server product
 *    data, markers included);
 *  - the wire call carries the query + the menu limit (default
 *    INDEXED_QUERY_LIMIT) and NOTHING else;
 *  - deniedCount/candidatesExamined/limited pass through UNTOUCHED — this
 *    leg adds no second permission filter and never softens the counts;
 *  - an empty/whitespace query resolves locally with NO network call.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  INDEXED_QUERY_LIMIT,
  indexedHitDir,
  indexedHitLabel,
  indexedHitResourceKey,
  searchIndexedFiles,
} from "./indexedFileSearch.ts";
import { SEARCH_QUERY_PATH } from "../api/search.ts";
import { CSRF_COOKIE_NAME } from "../api/client.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function queryCalls(): { url: string; init: RequestInit }[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url === SEARCH_QUERY_PATH);
}

const FOLDERS = new Map([
  ["sf-docs", { uid: "sf-docs", path: "vault/docs", spaceUid: "spc-docs" }],
  ["sf-root", { uid: "sf-root", path: "share", spaceUid: "spc-root" }],
]);

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("open-target mapping", () => {
  it("a nested rel opens its containing directory under the folder path, rooted at its space", () => {
    expect(indexedHitResourceKey("spc-docs", "vault/docs", "notes/plan.txt")).toBe("spc-docs:vault/docs/notes");
  });

  it("a rel at the folder root opens the folder itself", () => {
    expect(indexedHitResourceKey("spc-docs", "vault/docs", "readme.txt")).toBe("spc-docs:vault/docs");
  });

  it("dir/label split: dirname and basename of the rel", () => {
    expect(indexedHitDir("notes/plan.txt")).toBe("notes");
    expect(indexedHitDir("readme.txt")).toBe("");
    expect(indexedHitLabel("notes/plan.txt")).toBe("plan.txt");
    expect(indexedHitLabel("readme.txt")).toBe("readme.txt");
  });
});

describe("searchIndexedFiles", () => {
  it("maps anchored hits via the SERVER's folderPath — the folder list cannot override it", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        hits: [
          // anchored=true wins over a STALE list entry (server authority).
          { folderUid: "sf-docs", rel: "notes/plan.txt", snippet: "launch [checklist]…", folderPath: "vault/docs-v2", anchored: true },
          // anchored=true resolves the path even for a folder the list only
          // knows by uid (the index still supplies the storage root).
          { folderUid: "sf-root", rel: "top.txt", snippet: "[top] level", folderPath: "fresh", anchored: true },
        ],
        deniedCount: 2,
        candidatesExamined: 16,
        limited: true,
      }),
    );
    const out = await searchIndexedFiles("checklist", { folders: FOLDERS });
    expect(out.results).toEqual([
      {
        id: "indexed:sf-docs:notes/plan.txt",
        label: "plan.txt",
        snippet: "launch [checklist]…",
        folderUid: "sf-docs",
        rel: "notes/plan.txt",
        appId: "files",
        resourceKey: "spc-docs:vault/docs-v2/notes",
      },
      {
        id: "indexed:sf-root:top.txt",
        label: "top.txt",
        snippet: "[top] level",
        folderUid: "sf-root",
        rel: "top.txt",
        appId: "files",
        resourceKey: "spc-root:fresh",
      },
    ]);
    expect(out.deniedCount).toBe(2);
    expect(out.candidatesExamined).toBe(16);
    expect(out.limited).toBe(true);
    expect(out.unmappedCount).toBe(0);
  });

  it("an UNANCHORED hit falls back to the folder list (pre-rc2 shape)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        hits: [{ folderUid: "sf-docs", rel: "readme.txt", snippet: "[kept]", folderPath: "", anchored: false }],
        deniedCount: 0,
        candidatesExamined: 1,
        limited: false,
      }),
    );
    const out = await searchIndexedFiles("x", { folders: FOLDERS });
    expect(out.results.map((r) => r.resourceKey)).toEqual(["spc-docs:vault/docs"]);
    expect(out.unmappedCount).toBe(0);
  });

  it("a hit whose folder left the index has NO open target (counted, not faked)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        hits: [{ folderUid: "sf-gone", rel: "top.txt", snippet: "[gone]", folderPath: "fresh", anchored: true }],
        deniedCount: 0,
        candidatesExamined: 1,
        limited: false,
      }),
    );
    const out = await searchIndexedFiles("x", { folders: FOLDERS });
    expect(out.results).toEqual([]);
    expect(out.unmappedCount).toBe(1); // the storage root is unknowable — no fabricated key
  });

  it("sends the trimmed query + the default menu limit, nothing else", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { hits: [], deniedCount: 0, candidatesExamined: 0, limited: false }),
    );
    await searchIndexedFiles("  checklist  ", { folders: FOLDERS });
    const call = queryCalls()[0];
    expect(JSON.parse(String(call?.init.body))).toEqual({ query: "checklist", limit: INDEXED_QUERY_LIMIT });
    expect(INDEXED_QUERY_LIMIT).toBe(8);
  });

  it("carries an explicit limit override", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { hits: [], deniedCount: 0, candidatesExamined: 0, limited: false }),
    );
    await searchIndexedFiles("x", { folders: FOLDERS, limit: 3 });
    expect(JSON.parse(String(queryCalls()[0]?.init.body))).toEqual({ query: "x", limit: 3 });
  });

  it("drops unanchored hits of unknown folders AND counts them (unmappedCount) — no fabricated path", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        hits: [
          { folderUid: "sf-docs", rel: "a.txt", snippet: "kept", folderPath: "vault/docs", anchored: true },
          { folderUid: "sf-stale", rel: "b.txt", snippet: "dropped", folderPath: "", anchored: false },
        ],
        deniedCount: 0,
        candidatesExamined: 2,
        limited: false,
      }),
    );
    const out = await searchIndexedFiles("x", { folders: FOLDERS });
    expect(out.results.map((r) => r.label)).toEqual(["a.txt"]);
    expect(out.unmappedCount).toBe(1);
  });

  it("an empty or whitespace query resolves locally with NO network call", async () => {
    for (const q of ["", "   "]) {
      const out = await searchIndexedFiles(q, { folders: FOLDERS });
      expect(out.results).toEqual([]);
      expect(out.query).toBe("");
    }
    expect(fetchMock.mock.calls).toHaveLength(0);
  });

  it("a typed refusal passes through verbatim (no retry, no swallow)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, { error: { code: "SCHEMA_INVALID", message: "content: query exceeds the term budget" } }),
    );
    await expect(searchIndexedFiles("x", { folders: FOLDERS })).rejects.toMatchObject({
      code: "SCHEMA_INVALID",
      message: "content: query exceeds the term budget",
    });
  });
});
