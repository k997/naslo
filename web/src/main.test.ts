/*
 * Boot wiring test: the persisted theme must reach <html data-theme>
 * when main.ts mounts the app — not only after a manual switch on the
 * login page (the desktop mounts directly and never re-applies it there).
 * The router is mocked out: routing itself is pinned in router.test.ts;
 * this file pins ONLY the boot side effects on the document element.
 * The storage key literal "naslo.theme" is pinned on purpose (same
 * wire-pin discipline as the locale key in login.test.ts).
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import indexHtml from "../index.html?raw";

const mountApp = vi.fn(() => ({ destroy(): void {} }));
vi.mock("./router.ts", () => ({ mountApp }));

beforeEach(() => {
  document.body.innerHTML = '<div id="app"></div>';
  localStorage.clear();
  mountApp.mockClear();
});

/** Re-evaluates the entry module (side effects re-run against the
 * current localStorage), like a fresh page load. */
async function boot(): Promise<void> {
  vi.resetModules();
  await import("./main.ts");
}

describe("boot applies the persisted theme", () => {
  it("dark persisted → documentElement.dataset.theme is dark at boot", async () => {
    localStorage.setItem("naslo.theme", "dark");
    await boot();
    expect(mountApp).toHaveBeenCalledTimes(1);
    expect(document.documentElement.dataset["theme"]).toBe("dark");
  });

  it("nothing persisted → light stands at boot", async () => {
    await boot();
    expect(document.documentElement.dataset["theme"]).toBe("light");
  });

  it("live store changes keep syncing after boot", async () => {
    localStorage.setItem("naslo.theme", "dark");
    await boot();
    const { themeStore } = await import("./theme.ts");
    themeStore.getState().setTheme("light");
    expect(document.documentElement.dataset["theme"]).toBe("light");
    expect(localStorage.getItem("naslo.theme")).toBe("light");
  });

  it("unknown persisted id → light base renders, the durable id is KEPT", async () => {
    // A theme synced from another device that this build does not know:
    // renders the light base honestly, but the stored id survives until
    // a build that registers it (removal never overwrites preference).
    localStorage.setItem("naslo.theme", "ocean-dark");
    await boot();
    expect(document.documentElement.dataset["theme"]).toBe("light");
    expect(localStorage.getItem("naslo.theme")).toBe("ocean-dark");
  });
});

describe("index.html pre-paint bootstrap", () => {
  // The bootstrap is plain inline JS — pin its WIRE facts: it reads the
  // same storage key theme.ts persists, sets data-theme synchronously,
  // and runs BEFORE the module script (first styled paint must already
  // carry the stored base).
  const html = indexHtml;

  it("reads the naslo.theme key and writes data-theme from it", () => {
    expect(html).toContain('localStorage.getItem("naslo.theme")');
    expect(html).toContain("document.documentElement.dataset.theme");
    expect(html).toContain('id === "dark" ? "dark" : "light"');
  });

  it("runs before the app module script", () => {
    const bootstrap = html.indexOf('localStorage.getItem("naslo.theme")');
    const app = html.indexOf('<script type="module"');
    expect(bootstrap).toBeGreaterThan(-1);
    expect(app).toBeGreaterThan(-1);
    expect(bootstrap).toBeLessThan(app);
  });
});
