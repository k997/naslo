/*
 * Theme registry + application unit tests (qna/07 §F/§J, bd naslo-2fsu).
 * Pins the theme-as-data contract: registry lookup, the unknown-id
 * light-base fallback, alias-token override apply/clear on <html>, the
 * override-name injection boundary, and the storage shape filter. The
 * storage key literal "naslo.theme" is pinned on purpose (same wire-pin
 * discipline as main.test.ts / the server DDL).
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  BUILTIN_THEMES,
  applyTheme,
  isValidThemeId,
  registerThemes,
  resetThemesForTests,
  themeDescriptor,
  themeIds,
  themeStore,
} from "./theme.ts";
import { registerIconPack, activeIconPackId, resetIconPacksForTests } from "./ui/icons/index.ts";

beforeEach(() => {
  resetThemesForTests();
  resetIconPacksForTests();
  localStorage.clear();
  document.documentElement.style.cssText = "";
  document.documentElement.dataset["theme"] = "";
});

describe("registry", () => {
  it("ships exactly the two built-ins, light base and dark base", () => {
    expect(themeIds()).toEqual(["light", "dark"]);
    expect(BUILTIN_THEMES.map((d) => d.base)).toEqual(["light", "dark"]);
    expect(themeDescriptor("light")?.labelKey).toBe("theme.option.light");
    expect(themeDescriptor("dark")?.labelKey).toBe("theme.option.dark");
    expect(themeDescriptor("light")?.iconPack).toBe("whitesur");
    expect(themeDescriptor("dark")?.iconPack).toBe("whitesur");
  });

  it("registerThemes adds descriptors; resetThemesForTests restores built-ins", () => {
    registerThemes([
      { id: "ocean-dark", base: "dark", labelKey: "theme.option.dark" },
    ]);
    expect(themeIds()).toEqual(["light", "dark", "ocean-dark"]);
    expect(themeDescriptor("ocean-dark")?.base).toBe("dark");
    resetThemesForTests();
    expect(themeDescriptor("ocean-dark")).toBeUndefined();
  });
});

describe("applyTheme", () => {
  it("built-in ids land as their own base on <html data-theme>", () => {
    applyTheme("dark");
    expect(document.documentElement.dataset["theme"]).toBe("dark");
    applyTheme("light");
    expect(document.documentElement.dataset["theme"]).toBe("light");
  });

  it("unknown id renders the light base (honest fallback, registry decides)", () => {
    applyTheme("ocean-dark");
    expect(document.documentElement.dataset["theme"]).toBe("light");
  });

  it("writes alias-token overrides inline and clears exactly them on switch", () => {
    registerThemes([
      {
        id: "ocean-dark",
        base: "dark",
        labelKey: "theme.option.dark",
        overrides: { "--naslo-color-primary": "#0a7f8f" },
      },
    ]);
    applyTheme("ocean-dark");
    expect(document.documentElement.dataset["theme"]).toBe("dark");
    expect(document.documentElement.style.getPropertyValue("--naslo-color-primary")).toBe("#0a7f8f");
    applyTheme("light");
    expect(document.documentElement.style.getPropertyValue("--naslo-color-primary")).toBe("");
  });

  it("skips override names outside the --naslo-* alias layer (injection boundary)", () => {
    registerThemes([
      {
        id: "sneaky",
        base: "light",
        labelKey: "theme.option.light",
        overrides: { "--naslo-color-primary": "ok", "--not-naslo": "no", "color": "no" },
      },
    ]);
    applyTheme("sneaky");
    expect(document.documentElement.style.getPropertyValue("--naslo-color-primary")).toBe("ok");
    expect(document.documentElement.style.getPropertyValue("--not-naslo")).toBe("");
    expect(document.documentElement.style.getPropertyValue("color")).toBe("");
  });
});

describe("themeStore", () => {
  it("persists the id under the pinned key and notifies subscribers", () => {
    const seen: string[] = [];
    const unsub = themeStore.subscribe((state) => seen.push(state.theme));
    themeStore.getState().setTheme("dark");
    expect(localStorage.getItem("naslo.theme")).toBe("dark");
    expect(themeStore.getState().theme).toBe("dark");
    expect(seen).toContain("dark");
    unsub();
  });

  it("initial value: storage id wins when shape-valid; invalid falls back to light", async () => {
    // The store seeds from storage at module evaluation — re-evaluate
    // the module fresh (main.test.ts boot() precedent).
    localStorage.setItem("naslo.theme", "ocean-dark");
    vi.resetModules();
    expect((await import("./theme.ts")).themeStore.getState().theme).toBe("ocean-dark");

    localStorage.setItem("naslo.theme", "LIGHT");
    vi.resetModules();
    const fresh = await import("./theme.ts");
    expect(fresh.themeStore.getState().theme).toBe("light");
    // The stored value is NOT rewritten on load (the durable id stays).
    expect(localStorage.getItem("naslo.theme")).toBe("LIGHT");
  });
});

describe("isValidThemeId", () => {
  it("mirrors the server shape ^[a-z][a-z0-9-]{0,31}$", () => {
    expect(isValidThemeId("light")).toBe(true);
    expect(isValidThemeId("ocean-dark")).toBe(true);
    expect(isValidThemeId("a")).toBe(true);
    expect(isValidThemeId("LIGHT")).toBe(false);
    expect(isValidThemeId("")).toBe(false);
    expect(isValidThemeId("has space")).toBe(false);
    expect(isValidThemeId("1abc")).toBe(false);
    expect(isValidThemeId("-abc")).toBe(false);
    expect(isValidThemeId("a".repeat(33))).toBe(false);
    expect(isValidThemeId("a".repeat(32))).toBe(true);
  });
});

/*
 * Theme-addressable artwork (qna/07 §J, bd naslo-g1ov): wallpaper and
 * fonts ride the override map (--naslo-wallpaper / --naslo-font-family-*),
 * icons ride the descriptor's pack reference — one descriptor is the
 * whole skin.
 */

describe("theme-addressable artwork", () => {
  it("a descriptor swaps wallpaper/fonts via overrides and icons via its pack", () => {
    registerIconPack({
      id: "duotone",
      icons: {
        files: {
          plate: { from: "#111111", to: "#333333" },
          body: () => '<rect data-pk="duotone" x="6" y="6" width="52" height="52"/>',
        },
      },
    });
    registerThemes([
      {
        id: "ocean",
        base: "dark",
        labelKey: "theme.option.dark",
        iconPack: "duotone",
        overrides: {
          "--naslo-wallpaper": "linear-gradient(#000000, #111111)",
          "--naslo-font-family-ui": "Georgia, serif",
        },
      },
    ]);

    applyTheme("ocean");
    expect(document.documentElement.dataset["theme"]).toBe("dark");
    expect(document.documentElement.style.getPropertyValue("--naslo-wallpaper")).toBe(
      "linear-gradient(#000000, #111111)",
    );
    expect(document.documentElement.style.getPropertyValue("--naslo-font-family-ui")).toBe(
      "Georgia, serif",
    );
    expect(activeIconPackId()).toBe("duotone");

    // Switching away clears artwork overrides and restores the shipped pack.
    applyTheme("light");
    expect(document.documentElement.style.getPropertyValue("--naslo-wallpaper")).toBe("");
    expect(document.documentElement.style.getPropertyValue("--naslo-font-family-ui")).toBe("");
    expect(activeIconPackId()).toBe("whitesur");
  });

  it("an unknown icon pack falls back to the built-in suite (preference kept)", () => {
    registerThemes([{ id: "ghost", base: "light", labelKey: "theme.option.light", iconPack: "missing" }]);
    applyTheme("ghost");
    expect(activeIconPackId()).toBe("default");
    // The stored theme id is untouched — applyTheme never writes storage.
    expect(localStorage.getItem("naslo.theme")).toBeNull();
  });
});
