/*
 * viewPrefs unit pins (naslo-btdnk): tolerant parses (only the exact
 * canonical literal is honored), graceful storage-failure degradation, and
 * the versioned key contract (naslo.files.*.v1 — the transferStore/
 * theme/locale key shape).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  FILES_SHOW_HIDDEN_STORAGE_KEY,
  FILES_VIEW_MODE_STORAGE_KEY,
  loadShowHidden,
  loadViewMode,
  parseShowHidden,
  parseViewMode,
  saveShowHidden,
  saveViewMode,
} from "./viewPrefs.ts";

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  localStorage.clear();
  vi.restoreAllMocks();
});

describe("keys", () => {
  it("uses the versioned naslo.files.*.v1 shape", () => {
    expect(FILES_VIEW_MODE_STORAGE_KEY).toBe("naslo.files.viewMode.v1");
    expect(FILES_SHOW_HIDDEN_STORAGE_KEY).toBe("naslo.files.showHidden.v1");
  });
});

describe("viewMode", () => {
  it("parses only the exact canonical literals; everything else is list", () => {
    expect(parseViewMode(null)).toBe("list");
    expect(parseViewMode("list")).toBe("list");
    expect(parseViewMode("grid")).toBe("grid");
    expect(parseViewMode("GRID")).toBe("list");
    expect(parseViewMode("compact")).toBe("list");
    expect(parseViewMode("")).toBe("list");
  });

  it("loads what was saved", () => {
    expect(loadViewMode()).toBe("list"); // default before any write
    saveViewMode("grid");
    expect(localStorage.getItem(FILES_VIEW_MODE_STORAGE_KEY)).toBe("grid");
    expect(loadViewMode()).toBe("grid");
  });

  it("a malformed stored literal degrades to the default", () => {
    localStorage.setItem(FILES_VIEW_MODE_STORAGE_KEY, "garbage");
    expect(loadViewMode()).toBe("list");
  });

  it("storage failure never throws — the session keeps the in-memory value", () => {
    const original = Storage.prototype.setItem;
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("quota");
    });
    expect(() => saveViewMode("grid")).not.toThrow();
    Storage.prototype.setItem = original;
  });

  it("a throw on load degrades to the default", () => {
    const original = Storage.prototype.getItem;
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("unavailable");
    });
    expect(loadViewMode()).toBe("list");
    expect(loadShowHidden()).toBe(false);
    Storage.prototype.getItem = original;
  });
});

describe("showHidden", () => {
  it("parses only the exact literal; absent/malformed is false (dotfiles hidden)", () => {
    expect(parseShowHidden(null)).toBe(false);
    expect(parseShowHidden("true")).toBe(true);
    expect(parseShowHidden("false")).toBe(false);
    expect(parseShowHidden("1")).toBe(false);
    expect(parseShowHidden("TRUE")).toBe(false);
  });

  it("loads what was saved", () => {
    expect(loadShowHidden()).toBe(false);
    saveShowHidden(true);
    expect(localStorage.getItem(FILES_SHOW_HIDDEN_STORAGE_KEY)).toBe("true");
    expect(loadShowHidden()).toBe(true);
    saveShowHidden(false);
    expect(localStorage.getItem(FILES_SHOW_HIDDEN_STORAGE_KEY)).toBe("false");
    expect(loadShowHidden()).toBe(false);
  });

  it("storage failure never throws", () => {
    const original = Storage.prototype.setItem;
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("quota");
    });
    expect(() => saveShowHidden(true)).not.toThrow();
    Storage.prototype.setItem = original;
  });
});
