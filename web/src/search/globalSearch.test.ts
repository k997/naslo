/*
 * Global search tests (issue naslo-53j.2): the index is apps + registered
 * resource names, matching is case-insensitive substring, results carry
 * ONLY open targets (no operation semantics), apps rank before resources,
 * and the rendered result list is capped. App labels resolve through the
 * i18n catalog (locale argument), resource labels are product data.
 *
 * resourceKeys use the Files window's rooted shape "rootId:path" (e.g.
 * "main:/photos"): a colon-less label would not open a Files window —
 * the no-colon compat reading was removed (naslo-3gf).
 */
import { beforeEach, describe, expect, it } from "vitest";
import { searchGlobal, registerResource, clearResources, builtInEntries, MAX_RESULTS } from "./globalSearch.ts";
import { resetApps, registerApp } from "../apps/registry.ts";
import { ensureBuiltInAppsRegistered, resetBuiltInRegistrationFlag } from "../apps/builtins.ts";
import { translate } from "../i18n.ts";
import type { AppDescriptor } from "../apps/registry.ts";
import { sessionStore } from "../store/session.ts";

beforeEach(() => {
  // naslo-qom4: full app index (incl. the admin-only Network entry) is the
  // ADMIN view; role pruning of the enumeration is pinned in registry tests.
  sessionStore.getState().setRole("ADMIN");
  resetApps();
  resetBuiltInRegistrationFlag();
  ensureBuiltInAppsRegistered();
  clearResources();
});

describe("index = apps + registered resources", () => {
  it("indexes the registered apps with localized labels", () => {
    const enEntries = builtInEntries("en");
    // Registration order (network left the core built-ins in the Phase 3
    // split — the manager bundle registers it over the bridge,
    // naslo-rpjx).
    expect(enEntries.map((e) => e.appId)).toEqual(["dashboard", "files", "settings", "media", "photos", "dupefind"]);
    const files = enEntries.find((e) => e.appId === "files");
    expect(files?.label).toBe(translate("en", "app.files.title"));
    expect(builtInEntries("zh").find((e) => e.appId === "files")?.label).toBe(
      translate("zh", "app.files.title"),
    );
  });

  it("registered resources join the index and unregister cleanly", () => {
    const unregister = registerResource({
      id: "share-photos",
      label: "Team Photos",
      appId: "files",
      resourceKey: "main:vault/photos",
    });
    const resourceHits = (q: string): number =>
      searchGlobal(q, "en").filter((h) => h.kind === "resource").length;
    // The "photos" query ALSO matches the Photos app now that it exists —
    // this test is about RESOURCE indexing, so scope to resource hits.
    expect(resourceHits("photos")).toBe(1);
    expect(searchGlobal("photos", "en")).toMatchObject([
      { kind: "app", appId: "photos" },
      { kind: "resource", appId: "files", resourceKey: "main:vault/photos" },
    ]);
    unregister();
    expect(resourceHits("photos")).toBe(0);
  });
});

describe("query semantics (discovery + open only)", () => {
  it("empty and whitespace queries return nothing", () => {
    expect(searchGlobal("", "en")).toEqual([]);
    expect(searchGlobal("   ", "en")).toEqual([]);
  });

  it("matches apps by localized label, case-insensitive substring", () => {
    const hits = searchGlobal("set", "en");
    expect(hits.map((h) => h.appId)).toContain("settings");
    const zhHits = searchGlobal("文件", "zh");
    // naslo-z5cpk: 重复文件 also contains 文件 — the dupefind app joins
    // the zh hit list (label substring match over the whole index).
    expect(zhHits.map((h) => h.appId)).toEqual(["files", "dupefind"]);
    expect(searchGlobal("nonexistent", "en")).toHaveLength(0);
  });

  it("apps rank before resources; results are capped", () => {
    registerApp({
      id: "albums",
      titleKey: "app.files.title",
      icon: "◉",
      policy: "per-resource",
      component: () => document.createElement("div"),
    } satisfies AppDescriptor);
    for (let i = 0; i < 20; i += 1) {
      registerResource({
        id: `r-${String(i)}`,
        label: `Photos 25 archive ${String(i)}`,
        appId: "albums",
        resourceKey: `main:photos/${String(i)}`,
      });
    }
    const hits = searchGlobal("25", "en");
    expect(hits.length).toBeLessThanOrEqual(MAX_RESULTS);
    // No app label contains "25", so every hit is a resource result here.
    expect(hits.every((h) => h.kind === "resource")).toBe(true);
    // An app-matching query keeps apps first.
    registerResource({ id: "sf", label: "set-top folder", appId: "files", resourceKey: "main:settop" });
    const setHits = searchGlobal("set", "en");
    expect(setHits[0]?.kind).toBe("app");
    expect(setHits[0]?.appId).toBe("settings");
  });

  it("results only ever carry an open target (appId + resourceKey), never actions", () => {
    registerResource({ id: "docs", label: "Docs", appId: "files", resourceKey: "main:vault/docs" });
    const hit = searchGlobal("docs", "en")[0];
    expect(Object.keys(hit ?? {}).sort()).toEqual(["appId", "id", "kind", "label", "resourceKey"]);
    expect(hit?.appId).toBe("files");
  });
});
