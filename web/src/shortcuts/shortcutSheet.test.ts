/*
 * Shortcut cheat sheet pins (naslo-btdnk): the sheet renders FROM the
 * registry snapshot (one row per registration, keys by construction the
 * keys that fire), the label map covers the known ids with a raw-id
 * fallback for drift, and the open/close/toggle lifecycle rides the
 * registry itself (modal-layer Escape, "?" toggle outside inputs only).
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  formatBinding,
  installShortcutSheet,
  isShortcutSheetOpen,
  openShortcutSheet,
  resetShortcutSheetForTest,
} from "./shortcutSheet.ts";
import {
  listShortcutRegistrations,
  registerShortcut,
  resetShortcutsForTests,
  SHORTCUT_LAYERS,
} from "./shortcuts.ts";

function press(init: KeyboardEventInit, target: EventTarget = document): boolean {
  const ev = new KeyboardEvent("keydown", { cancelable: true, bubbles: true, ...init });
  target.dispatchEvent(ev);
  return ev.defaultPrevented;
}

beforeEach(() => {
  resetShortcutsForTests();
  resetShortcutSheetForTest();
  document.body.innerHTML = "";
});

afterEach(() => {
  resetShortcutSheetForTest();
  resetShortcutsForTests();
  document.body.innerHTML = "";
});

describe("formatBinding (keycap rendering)", () => {
  it("renders modifiers in a fixed order and uppercases single keys", () => {
    expect(formatBinding({ key: "k", ctrl: true })).toBe("Ctrl+K");
    expect(formatBinding({ key: "k", meta: true })).toBe("⌘K");
    expect(formatBinding({ key: "F10", shift: true })).toBe("Shift+F10");
    expect(formatBinding({ key: "a", ctrl: true, shift: true })).toBe("Ctrl+Shift+A");
  });

  it("maps the named keys to what the keycap says", () => {
    expect(formatBinding({ key: "Escape" })).toBe("Esc");
    expect(formatBinding({ key: "ArrowLeft" })).toBe("←");
    expect(formatBinding({ key: "ArrowRight" })).toBe("→");
    expect(formatBinding({ key: " " })).toBe("Space");
  });
});

describe("the sheet renders from the registry snapshot", () => {
  it("one row per registration with the mapped label and keycaps; grouped by layer", () => {
    registerShortcut({ id: "desktop.search.focus", bindings: [{ key: "k", ctrl: true }], handler: () => {} });
    registerShortcut({
      id: "files.preview.gallery.next",
      bindings: [{ key: "ArrowRight" }],
      layer: SHORTCUT_LAYERS.overlay,
      handler: () => {},
    });
    // The snapshot the sheet renders is the one AT OPEN TIME — the sheet's
    // own Escape registration arms after the rows build, so the expected
    // count must be captured before opening.
    const expectedRows = listShortcutRegistrations().length;
    openShortcutSheet();

    const rows = document.querySelectorAll('[data-testid^="shortcut-sheet-row-"]');
    expect(rows).toHaveLength(expectedRows);
    // The global row first (layer order), mapped label, rendered keycap.
    const globalRow = document.querySelector('[data-testid="shortcut-sheet-row-desktop.search.focus"]');
    expect(globalRow?.querySelector(".shortcut-sheet-label")?.textContent).toBe("Focus global search");
    expect(globalRow?.querySelector(".shortcut-sheet-kbd")?.textContent).toBe("Ctrl+K");
    const overlayRow = document.querySelector('[data-testid="shortcut-sheet-row-files.preview.gallery.next"]');
    expect(overlayRow?.querySelector(".shortcut-sheet-label")?.textContent).toBe("Next image");
    expect(overlayRow?.querySelector(".shortcut-sheet-kbd")?.textContent).toBe("→");
    // Layer headings exist for both layers in the snapshot.
    expect(document.querySelector('[data-testid="shortcut-sheet-layer-0"]')?.textContent).toBe("Global");
    expect(document.querySelector('[data-testid="shortcut-sheet-layer-10"]')?.textContent).toBe(
      "In windows and panes",
    );
  });

  it("an unmapped registration id renders VERBATIM (the drift marker), never dropped", () => {
    registerShortcut({ id: "brand.new.verb", bindings: [{ key: "F9" }], handler: () => {} });
    openShortcutSheet();
    const row = document.querySelector('[data-testid="shortcut-sheet-row-brand.new.verb"]');
    expect(row?.querySelector(".shortcut-sheet-label")?.textContent).toBe("brand.new.verb");
    expect(row?.querySelector(".shortcut-sheet-kbd")?.textContent).toBe("F9");
  });

  it("the snapshot is taken at OPEN time: a registration added while closed shows up", () => {
    openShortcutSheet();
    expect(document.querySelectorAll('[data-testid^="shortcut-sheet-row-"]')).toHaveLength(0);
    document.querySelector('[data-testid="shortcut-sheet-close"]')?.dispatchEvent(new MouseEvent("click"));
    expect(isShortcutSheetOpen()).toBe(false);

    registerShortcut({ id: "late.arrival", bindings: [{ key: "F1" }], handler: () => {} });
    openShortcutSheet();
    expect(document.querySelectorAll('[data-testid^="shortcut-sheet-row-"]')).toHaveLength(1);
  });
});

describe("open/close lifecycle through the registry", () => {
  it("« ? » toggles; Escape closes at the modal layer", () => {
    installShortcutSheet();
    expect(press({ key: "?", shiftKey: true })).toBe(true);
    expect(isShortcutSheetOpen()).toBe(true);

    // The sheet's own Escape registration (modal layer) takes the key.
    expect(press({ key: "Escape" })).toBe(true);
    expect(isShortcutSheetOpen()).toBe(false);

    // Toggle re-opens and the second press closes.
    expect(press({ key: "?", shiftKey: false })).toBe(true);
    expect(isShortcutSheetOpen()).toBe(true);
    expect(press({ key: "?", shiftKey: true })).toBe(true);
    expect(isShortcutSheetOpen()).toBe(false);
  });

  it("a question mark typed into an input never toggles (not allowInInput)", () => {
    installShortcutSheet();
    const input = document.createElement("input");
    document.body.append(input);
    expect(press({ key: "?", shiftKey: true }, input)).toBe(false);
    expect(isShortcutSheetOpen()).toBe(false);
    input.remove();
  });

  it("the close button and the backdrop click both close", () => {
    openShortcutSheet();
    const close = document.querySelector<HTMLElement>('[data-testid="shortcut-sheet-close"]');
    close?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(isShortcutSheetOpen()).toBe(false);

    openShortcutSheet();
    const backdrop = document.querySelector<HTMLElement>(".shortcut-sheet-backdrop");
    backdrop?.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(isShortcutSheetOpen()).toBe(false);

    // A mousedown INSIDE the panel is not a backdrop dismissal.
    openShortcutSheet();
    const panel = document.querySelector<HTMLElement>('[data-testid="shortcut-sheet"]');
    panel?.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(isShortcutSheetOpen()).toBe(true);
  });

  it("an open sheet does not double-open; openShortcutSheet is idempotent", () => {
    openShortcutSheet();
    openShortcutSheet();
    expect(document.querySelectorAll('[data-testid="shortcut-sheet"]')).toHaveLength(1);
  });
});
