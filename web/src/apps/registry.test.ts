/*
 * App registry contract (issue naslo-53j.2; Phase 3 split naslo-rpjx):
 * built-in CORE apps with pinned policies, registration order, lookup,
 * reset, the i18n key discipline for titles (keys typed as CatalogKey,
 * copy read from the catalog — never from literals in assertions), and
 * the manager-module capability axis (listVisibleApps prunes
 * module:"manager" apps unless the deployment reports the manager
 * module installed && permitted && available).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  registerApp,
  getApp,
  listApps,
  listVisibleApps,
  resetApps,
  subscribeRegistry,
} from "./registry.ts";
import {
  dashboardApp,
  filesApp,
  settingsApp,
  ensureBuiltInAppsRegistered,
  resetBuiltInRegistrationFlag,
  BUILT_IN_COPY_KEYS,
} from "./builtins.ts";
import { translate, en } from "../i18n.ts";
import { capabilitiesStore } from "../store/capabilities.ts";
import type { CapabilityModule } from "../api/capabilities.ts";

function setManagerAxes(axes: Partial<CapabilityModule>): void {
  capabilitiesStore.setState({
    modules: {
      manager: {
        id: "manager",
        installed: false,
        enabled: false,
        available: false,
        permitted: false,
        ...axes,
      },
    },
    loaded: true,
  });
}

/** A minimal manager-module descriptor fixture (the real one lives in
 * the manager bundle, apps/managerApp/managerApps.ts). */
const managerFixture = {
  ...filesApp,
  id: "manager-fixture",
  titleKey: "app.network.title" as const,
  adminOnly: true,
  module: "manager" as const,
};

beforeEach(() => {
  resetApps();
  resetBuiltInRegistrationFlag();
  capabilitiesStore.getState().reset();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("registry basics", () => {
  it("starts empty, registers in insertion order, and looks up by id", () => {
    expect(listApps()).toHaveLength(0);
    ensureBuiltInAppsRegistered();
    expect(listApps().map((a) => a.id)).toEqual(["dashboard", "files", "settings", "media", "photos", "dupefind"]);
    expect(getApp("files")).toBe(filesApp);
    expect(getApp("missing")).toBeUndefined();
  });

  it("ensureBuiltInAppsRegistered is idempotent", () => {
    ensureBuiltInAppsRegistered();
    ensureBuiltInAppsRegistered();
    expect(listApps()).toHaveLength(6);
  });

  it("built-in descriptors carry the pinned policies and catalog-bound titles", () => {
    expect(dashboardApp.policy).toBe("singleton");
    expect(filesApp.policy).toBe("multi");
    expect(settingsApp.policy).toBe("singleton");
    expect(dashboardApp.titleKey).toBe("app.dashboard.title");
    expect(filesApp.titleKey).toBe("app.files.title");
    expect(settingsApp.titleKey).toBe("app.settings.title");
    // The Network app is NOT a core built-in since the Phase 3 split
    // (manager bundle registers it over the bridge).
    expect(getApp("network")).toBeUndefined();
  });

  it("built-in copy keys all resolve in both locales (no literal copy)", () => {
    for (const key of BUILT_IN_COPY_KEYS) {
      expect(translate("en", key)).toBeTypeOf("string");
      expect(translate("zh", key)).toBeTypeOf("string");
      expect(translate("zh", key)).not.toBe(en[key]);
    }
  });

  it("components render DOM bound to data-testid", () => {
    ensureBuiltInAppsRegistered();
    const record = {
      id: "w1",
      appId: "files",
      // resourceKey is "rootId:path" (naslo-3gf): the key's path portion
      // is product data and renders verbatim.
      resourceKey: "main:vault/docs",
      status: "normal" as const,
      geometry: { x: 0, y: 0, w: 100, h: 100 },
      restoreGeometry: null,
      z: 1,
    };
    const box = filesApp.component(record);
    expect(box.getAttribute("data-testid")).toBe("app-files-w1");
    const path = box.querySelector<HTMLElement>('[data-testid="app-files-path-w1"]');
    expect(path?.textContent).toBe("vault/docs");
    expect(dashboardApp.component(record).getAttribute("data-testid")).toBe("app-dashboard-w1");
    expect(settingsApp.component(record).getAttribute("data-testid")).toBe("app-settings-w1");
  });

  it("registerApp replaces a same-id descriptor and keeps its slot in order", () => {
    ensureBuiltInAppsRegistered();
    registerApp({ ...filesApp, policy: "per-resource" });
    expect(listApps().map((a) => a.id)).toEqual(["dashboard", "files", "settings", "media", "photos", "dupefind"]);
    expect(getApp("files")?.policy).toBe("per-resource");
  });
});

describe("manager-module capability axis (naslo-rpjx)", () => {
  it("hides manager apps while the module axes are absent (fail-closed)", () => {
    ensureBuiltInAppsRegistered();
    registerApp(managerFixture);
    // No capability read at all ({} modules): absent = fail-closed.
    expect(listVisibleApps("ADMIN").map((a) => a.id)).not.toContain("manager-fixture");
    setManagerAxes({ installed: true, enabled: true, available: true, permitted: false });
    expect(listVisibleApps("ADMIN").map((a) => a.id)).not.toContain("manager-fixture");
    setManagerAxes({ installed: true, enabled: true, available: false, permitted: true });
    expect(listVisibleApps("ADMIN").map((a) => a.id)).not.toContain("manager-fixture");
    setManagerAxes({ installed: false, enabled: true, available: true, permitted: true });
    expect(listVisibleApps("ADMIN").map((a) => a.id)).not.toContain("manager-fixture");
  });

  it("shows manager apps only with installed && permitted && available", () => {
    ensureBuiltInAppsRegistered();
    registerApp(managerFixture);
    setManagerAxes({ installed: true, enabled: true, available: true, permitted: true });
    expect(listVisibleApps("ADMIN").map((a) => a.id)).toContain("manager-fixture");
    // adminOnly still prunes for non-admins on top of the module axis.
    expect(listVisibleApps("USER").map((a) => a.id)).not.toContain("manager-fixture");
    // Core apps stay visible regardless of the manager axes.
    expect(listVisibleApps("USER").map((a) => a.id)).toContain("files");
  });

  it("naslo-lgrh: a LATER READ through refresh() flips the entries both ways — the comment's promise, now real", async () => {
    const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();
    const answer = (available: boolean): void => {
      fetchMock.mockImplementation(async () =>
        new Response(JSON.stringify({
          modules: [
            { id: "manager", installed: true, enabled: true, available, permitted: true },
          ],
        }), { status: 200, headers: { "Content-Type": "application/json" } }),
      );
    };
    vi.stubGlobal("fetch", fetchMock);
    ensureBuiltInAppsRegistered();
    registerApp(managerFixture);
    // Manager answering: the entry is enumerable.
    answer(true);
    await capabilitiesStore.getState().refresh();
    expect(listVisibleApps("ADMIN").map((a) => a.id)).toContain("manager-fixture");
    // Manager stops answering mid-session: the later read (the task
    // center's tick re-reads the face, naslo-lgrh) hides the entry.
    answer(false);
    await capabilitiesStore.getState().refresh();
    expect(listVisibleApps("ADMIN").map((a) => a.id)).not.toContain("manager-fixture");
    // And the recovery direction — a Core-only session that gains a
    // Manager mid-session sees the entry without a reload.
    answer(true);
    await capabilitiesStore.getState().refresh();
    expect(listVisibleApps("ADMIN").map((a) => a.id)).toContain("manager-fixture");
  });

  it("registerApp notifies registry subscribers (desktop rebuild seam)", () => {
    ensureBuiltInAppsRegistered();
    let notified = 0;
    const unsub = subscribeRegistry(() => {
      notified += 1;
    });
    registerApp(managerFixture);
    expect(notified).toBe(1);
    unsub();
    registerApp({ ...managerFixture, icon: "x" });
    expect(notified).toBe(1); // unsubscribed: silent
  });
});
