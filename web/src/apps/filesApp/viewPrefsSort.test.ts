/*
 * Listing sort preference pins (naslo-nub6p): the versioned key contract
 * (naslo.files.sort.v1), field-wise tolerant parses (only the exact
 * canonical words are honored — unknown words degrade to that field's
 * default), whole-value fallback for malformed/non-object payloads, and
 * graceful storage-failure degradation (persistence is a courtesy, never
 * an authority — the viewPrefs posture).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  FILES_SORT_STORAGE_KEY,
  loadSortPrefs,
  parseSortKey,
  parseSortOrder,
  parseSortPrefs,
  saveSortPrefs,
} from "./viewPrefs.ts";

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  localStorage.clear();
  vi.restoreAllMocks();
});

describe("sort prefs keys", () => {
  it("uses the versioned naslo.files.sort.v1 shape", () => {
    expect(FILES_SORT_STORAGE_KEY).toBe("naslo.files.sort.v1");
  });
});

describe("sort field parses", () => {
  it("parseSortKey honors only the exact canonical words; everything else is name", () => {
    expect(parseSortKey("name")).toBe("name");
    expect(parseSortKey("size")).toBe("size");
    expect(parseSortKey("mtime")).toBe("mtime");
    expect(parseSortKey("SIZE")).toBe("name");
    expect(parseSortKey("bytes")).toBe("name");
    expect(parseSortKey(undefined)).toBe("name");
    expect(parseSortKey(42)).toBe("name");
    expect(parseSortKey(null)).toBe("name");
  });

  it("parseSortOrder honors only desc; everything else is asc", () => {
    expect(parseSortOrder("asc")).toBe("asc");
    expect(parseSortOrder("desc")).toBe("desc");
    expect(parseSortOrder("DESC")).toBe("asc");
    expect(parseSortOrder("")).toBe("asc");
    expect(parseSortOrder(undefined)).toBe("asc");
  });
});

describe("parseSortPrefs", () => {
  it("absent storage answers the default (name asc)", () => {
    expect(parseSortPrefs(null)).toEqual({ key: "name", order: "asc" });
  });

  it("malformed JSON degrades to the default as a WHOLE", () => {
    expect(parseSortPrefs("not-json{")).toEqual({ key: "name", order: "asc" });
  });

  it("non-object payloads degrade to the default as a WHOLE", () => {
    expect(parseSortPrefs('"size"')).toEqual({ key: "name", order: "asc" });
    expect(parseSortPrefs("[1,2]")).toEqual({ key: "name", order: "asc" });
    expect(parseSortPrefs("42")).toEqual({ key: "name", order: "asc" });
  });

  it("a parsed object degrades FIELD-WISE: an unknown word falls to that field's default", () => {
    expect(parseSortPrefs(JSON.stringify({ key: "size", order: "desc" })))
      .toEqual({ key: "size", order: "desc" });
    expect(parseSortPrefs(JSON.stringify({ key: "mtime" })))
      .toEqual({ key: "mtime", order: "asc" });
    expect(parseSortPrefs(JSON.stringify({ key: "garbage", order: "sideways" })))
      .toEqual({ key: "name", order: "asc" });
  });
});

describe("load/save round-trip", () => {
  it("loads what was saved (canonical two-field shape)", () => {
    expect(loadSortPrefs()).toEqual({ key: "name", order: "asc" }); // default before any write
    saveSortPrefs({ key: "mtime", order: "desc" });
    expect(localStorage.getItem(FILES_SORT_STORAGE_KEY)).toBe(JSON.stringify({ key: "mtime", order: "desc" }));
    expect(loadSortPrefs()).toEqual({ key: "mtime", order: "desc" });
  });

  it("storage failure never throws — the in-memory state keeps running", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("quota");
    });
    expect(() => saveSortPrefs({ key: "size", order: "asc" })).not.toThrow();
  });

  it("read failure (storage unavailable) degrades to the default", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("private mode");
    });
    expect(loadSortPrefs()).toEqual({ key: "name", order: "asc" });
  });
});
