import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { en } from "../../i18n.ts";
import { OFFICIAL_WALLPAPERS, resetWallpaperForTests, wallpaperStore } from "../../wallpaper.ts";
import { renderDesktopAppearanceView } from "./desktopAppearanceView.ts";

describe("desktop wallpaper settings", () => {
  beforeEach(() => {
    localStorage.clear();
    resetWallpaperForTests();
  });

  afterEach(() => {
    resetWallpaperForTests();
    document.body.innerHTML = "";
  });

  it("offers the official presets with one selected choice and persists a new choice", () => {
    const root = document.createElement("div");
    document.body.append(root);
    renderDesktopAppearanceView(root);

    expect(root.querySelectorAll("[data-testid^='wallpaper-preset-']")).toHaveLength(OFFICIAL_WALLPAPERS.length);
    expect(root.querySelector('[data-testid="wallpaper-preset-aurora"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(root.querySelector('[data-testid="wallpaper-current"]')?.textContent).toBe(en["wallpaper.option.aurora"]);

    (root.querySelector('[data-testid="wallpaper-preset-dusk"]') as HTMLButtonElement).click();

    expect(wallpaperStore.getState().selection).toEqual({ kind: "official", id: "dusk" });
    expect(JSON.parse(localStorage.getItem("naslo.desktop-wallpaper") ?? "null")).toEqual({
      version: 1,
      kind: "official",
      id: "dusk",
    });
    expect(root.querySelector('[data-testid="wallpaper-preset-dusk"]')?.getAttribute("aria-pressed")).toBe("true");
  });

  it("limits custom upload selection to supported raster formats", () => {
    const root = document.createElement("div");
    renderDesktopAppearanceView(root);
    const input = root.querySelector<HTMLInputElement>('[data-testid="wallpaper-file-input"]');
    expect(input?.accept).toBe("image/png,image/jpeg,image/webp");
    expect(root.querySelector('[data-testid="wallpaper-upload"]')?.textContent).toBe(en["wallpaper.upload"]);
  });

  // naslo-9o28c: personal preferences (language/theme/shortcuts) lead the
  // tab; the wallpaper picker renders after them.
  it("renders the embedded preferences block before the wallpaper section", () => {
    const root = document.createElement("div");
    document.body.append(root);
    const preferences = document.createElement("section");
    preferences.setAttribute("data-testid", "settings-preferences");
    renderDesktopAppearanceView(root, preferences);
    expect(root.children[0]?.getAttribute("data-testid")).toBe("settings-preferences");
    expect(root.children[1]?.getAttribute("data-testid")).toBe("wallpaper-settings");
  });
});
