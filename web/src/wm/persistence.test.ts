/*
 * Refresh-restore tests (issue naslo-53j.2 acceptance: "F5 恢复打开的 App
 * 不恢复几何"). The localStorage contract is the executable spec: only
 * {app, resourceKey} entries are stored — never geometry, never window
 * status — and a rebuilt store re-opens the recorded app set at the
 * default cascade geometry.
 */
import { beforeEach, describe, expect, it } from "vitest";
import { createWindowManager } from "./windowManager.ts";
import { OPEN_APPS_STORAGE_KEY, serializeOpenApps, parseOpenApps } from "./persistence.ts";
import { cascadeGeometry } from "./types.ts";
import { resetApps, registerApp, getApp } from "../apps/registry.ts";
import { ensureBuiltInAppsRegistered, resetBuiltInRegistrationFlag } from "../apps/builtins.ts";
import type { WindowRecord } from "./types.ts";

beforeEach(() => {
  resetApps();
  resetBuiltInRegistrationFlag();
  ensureBuiltInAppsRegistered();
  localStorage.clear();
});

describe("serialize/parse (storage contract)", () => {
  it("stores only app id + resourceKey, never geometry or status", () => {
    const windows: WindowRecord[] = [
      {
        id: "w1",
        appId: "files",
        resourceKey: "vault",
        status: "maximized",
        geometry: { x: 100, y: 200, w: 300, h: 400 },
        restoreGeometry: null,
        z: 5,
      },
      {
        id: "w2",
        appId: "settings",
        resourceKey: "",
        status: "minimized",
        geometry: { x: 1, y: 2, w: 3, h: 4 },
        restoreGeometry: null,
        z: 6,
      },
    ];
    const raw = serializeOpenApps(windows);
    expect(JSON.parse(raw)).toEqual([{ app: "files", resourceKey: "vault" }, { app: "settings" }]);
    const parsed = parseOpenApps(raw);
    expect(parsed).toEqual([
      { app: "files", resourceKey: "vault" },
      { app: "settings", resourceKey: "" },
    ]);
  });

  it("drops malformed entries instead of guessing", () => {
    const raw = JSON.stringify([
      { app: "files" },
      { app: 42 },
      { app: "" },
      "junk",
      null,
      {},
      7,
      { resourceKey: "x" },
    ]);
    expect(parseOpenApps(raw)).toEqual([{ app: "files", resourceKey: "" }]);
    expect(parseOpenApps("not json")).toEqual([]);
    expect(parseOpenApps(null)).toEqual([]);
    expect(parseOpenApps('{"app":"files"}')).toEqual([]);
  });
});

describe("F5 restore model", () => {
  it("a clean store opens a clean desktop (no persisted windows)", () => {
    const store = createWindowManager();
    expect(store.getState().windows).toHaveLength(0);
    expect(store.getState().focusedWindowId).toBeNull();
  });

  it("restores the recorded app set at default geometry, not the last geometry", () => {
    localStorage.setItem(
      OPEN_APPS_STORAGE_KEY,
      JSON.stringify([{ app: "files" }, { app: "files", resourceKey: "vault" }, { app: "settings" }]),
    );
    const store = createWindowManager({ restore: true });
    const windows = store.getState().windows;
    expect(windows).toHaveLength(3);
    expect(windows.map((w) => w.appId)).toEqual(["files", "files", "settings"]);
    expect(windows.map((w) => w.resourceKey)).toEqual(["", "vault", ""]);
    // Geometry is NOT restored: every window sits on the default cascade,
    // sized by its descriptor's defaultGeometry (the restore path opens
    // through the same descriptor contract as a launcher open).
    const filesSize = getApp("files")?.defaultGeometry;
    const settingsSize = getApp("settings")?.defaultGeometry;
    expect(windows[0]?.geometry).toEqual(cascadeGeometry(0, filesSize));
    expect(windows[1]?.geometry).toEqual(cascadeGeometry(1, filesSize));
    expect(windows[2]?.geometry).toEqual(cascadeGeometry(2, settingsSize));
    for (const w of windows) {
      expect(w.status).toBe("normal");
    }
    // The last restored window ends up focused and on top.
    expect(store.getState().focusedWindowId).toBe(windows[2]?.id);
  });

  it("the live store never writes geometry keys into localStorage", () => {
    const store = createWindowManager({ persist: true });
    const id = store.getState().open("dashboard");
    if (id === null) throw new Error("dashboard should be registered");
    store.getState().move(id, 400, 300);
    store.getState().resize(id, 1234, 777);
    store.getState().maximize(id);
    const raw = localStorage.getItem(OPEN_APPS_STORAGE_KEY);
    if (raw === null) throw new Error("open list should be persisted");
    expect(raw).toContain("dashboard");
    // The stored entries carry exactly the discovery keys.
    for (const entry of JSON.parse(raw) as { [key: string]: unknown }[]) {
      expect(Object.keys(entry).sort()).toEqual(["app"]);
    }
  });

  it("closing every window clears the stored list", () => {
    const store = createWindowManager({ persist: true });
    const id = store.getState().open("files");
    if (id === null) throw new Error("files should be registered");
    expect(localStorage.getItem(OPEN_APPS_STORAGE_KEY)).toContain("files");
    store.getState().closeAll();
    expect(localStorage.getItem(OPEN_APPS_STORAGE_KEY)).toBe("[]");
  });

  it("restore drops apps that are not in the registry and normalizes storage", () => {
    localStorage.setItem(
      OPEN_APPS_STORAGE_KEY,
      JSON.stringify([{ app: "ghost-app" }, { app: "dashboard" }, { app: "files", resourceKey: "team" }]),
    );
    const store = createWindowManager({ restore: true, persist: true });
    expect(store.getState().windows.map((w) => w.appId)).toEqual(["dashboard", "files"]);
    // The persist subscription normalizes the stale entry away.
    const raw = localStorage.getItem(OPEN_APPS_STORAGE_KEY);
    expect(raw).not.toContain("ghost-app");
  });

  it("entries for unregistered apps are dropped, and the drop is durable", () => {
    // The registry is the authority at restore time: an app id with no
    // descriptor today is cleaned out of the open-app list, and a later
    // registration does not resurrect the entry.
    // "photos" became a real built-in (naslo-6xx.5.1.1); the unregistered
    // example is "ghost-app" again.
    localStorage.setItem(OPEN_APPS_STORAGE_KEY, JSON.stringify([{ app: "ghost-app", resourceKey: "2026" }]));
    const before = createWindowManager({ restore: true });
    expect(before.getState().windows).toHaveLength(0);
    expect(localStorage.getItem(OPEN_APPS_STORAGE_KEY)).toBe("[]");
    registerApp({
      id: "ghost-app",
      titleKey: "app.files.title",
      icon: "◉",
      policy: "per-resource",
      component: () => document.createElement("div"),
    });
    const after = createWindowManager({ restore: true });
    expect(after.getState().windows).toHaveLength(0);
  });

  it("registered apps with resource keys restore with their binding intact", () => {
    localStorage.setItem(OPEN_APPS_STORAGE_KEY, JSON.stringify([{ app: "files", resourceKey: "vault" }]));
    const store = createWindowManager({ restore: true });
    const windows = store.getState().windows;
    expect(windows).toHaveLength(1);
    expect(windows[0]?.appId).toBe("files");
    expect(windows[0]?.resourceKey).toBe("vault");
    expect(windows[0]?.geometry).toEqual(cascadeGeometry(0, getApp("files")?.defaultGeometry));
  });
});
