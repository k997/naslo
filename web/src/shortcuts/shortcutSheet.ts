/*
 * Shortcut cheat sheet (naslo-btdnk): the user-visible reference for the
 * unified shortcut registry. The sheet renders FROM the registry —
 * listShortcutRegistrations() at open time — never from a hand-copied
 * list, so the keys shown are by construction the keys that fire
 * (anti-drift is the whole point). Two display-side mappings are
 * unavoidable and live here: a catalog label per registration id (handlers
 * carry no display text), and the keycap rendering. An id without a label
 * mapping renders its RAW id — a visible drift marker for a newly added
 * registration whose label was forgotten, never a silently missing row.
 *
 * Opening takes a registry snapshot and mounts a document-level overlay
 * (role=dialog aria-modal) into document.body. Escape closes through the
 * registry itself at the MODAL layer (registered at open, unregistered at
 * close — the same lifecycle the confirm dialog uses; within the modal
 * layer the most recent registration wins, so an open sheet yields
 * Escape to nothing below it). "?" toggles: registered once at install
 * (global layer, NOT allowInInput — typing a question mark into a field
 * must never flash a dialog).
 */
import "./../styles/shortcutSheet.css";
import { t, type CatalogKey } from "../i18n.ts";
import { el } from "../ui/dom.ts";
import { functionalIcon } from "../ui/icons/index.ts";
import {
  listShortcutRegistrations,
  registerShortcut,
  SHORTCUT_LAYERS,
  type ShortcutBinding,
} from "./shortcuts.ts";

/** Display text for one KeyboardEvent.key (the small set of keys whose
 * event name is not what the keycap says). */
const KEY_DISPLAY: Readonly<Record<string, string>> = {
  "ArrowLeft": "←",
  "ArrowRight": "→",
  "ArrowUp": "↑",
  "ArrowDown": "↓",
  "Escape": "Esc",
  " ": "Space",
  "ContextMenu": "Menu",
};

/** One binding recipe → its keycap text ("Ctrl+K", "⌘K", "Shift+F10",
 * "Esc"). Modifiers render in a fixed order; ⌘ attaches directly (the Mac
 * glyph convention), the others join with "+"; a mapped key keeps its
 * display spelling, a bare single-character key uppercases (the registry
 * compares case-insensitively anyway). */
export function formatBinding(binding: ShortcutBinding): string {
  const mapped = KEY_DISPLAY[binding.key];
  const key = mapped ?? (binding.key.length === 1 ? binding.key.toUpperCase() : binding.key);
  const parts: string[] = [];
  if (binding.ctrl) parts.push("Ctrl");
  if (binding.alt) parts.push("Alt");
  if (binding.shift) parts.push("Shift");
  const rest = parts.length > 0 ? `${parts.join("+")}+${key}` : key;
  return binding.meta ? `⌘${rest}` : rest;
}

/** Catalog label per registration id. An unmapped id renders verbatim —
 * the visible drift marker (see header). */
const LABEL_KEYS: Readonly<Record<string, CatalogKey>> = {
  "desktop.search.focus": "shortcuts.label.desktop.search",
  "desktop.dock.windowmenu.escape": "shortcuts.label.desktop.dockMenu",
  "files.preview.escape": "shortcuts.label.files.previewEscape",
  "files.doc.escape": "shortcuts.label.files.docEscape",
  "files.select.all": "shortcuts.label.files.selectAll",
  "files.clipboard.copy": "shortcuts.label.files.clipboardCopy",
  "files.clipboard.cut": "shortcuts.label.files.clipboardCut",
  "files.clipboard.paste": "shortcuts.label.files.clipboardPaste",
  "files.nav.parent": "shortcuts.label.files.parentDir",
  "files.filter.focus": "shortcuts.label.files.filterFocus",
  "files.preview.gallery.prev": "shortcuts.label.files.galleryPrev",
  "files.preview.gallery.next": "shortcuts.label.files.galleryNext",
  "files.contextmenu.escape": "shortcuts.label.files.contextMenuEscape",
  "photos.viewer.escape": "shortcuts.label.photos.viewerEscape",
  "photos.viewer.prev": "shortcuts.label.photos.prev",
  "photos.viewer.next": "shortcuts.label.photos.next",
  "ui.confirm.escape": "shortcuts.label.ui.confirmEscape",
  "ui.prompt.escape": "shortcuts.label.ui.promptEscape",
  "ui.formdialog.escape": "shortcuts.label.ui.formDialogEscape",
};

const LAYER_TITLE_KEYS: Readonly<Record<number, CatalogKey>> = {
  [SHORTCUT_LAYERS.global]: "shortcuts.layer.global",
  [SHORTCUT_LAYERS.overlay]: "shortcuts.layer.overlay",
  [SHORTCUT_LAYERS.modal]: "shortcuts.layer.modal",
};

function layerTitleKey(layer: number): CatalogKey {
  return LAYER_TITLE_KEYS[layer] ?? "shortcuts.layer.overlay";
}

let sheetEl: HTMLElement | null = null;
let unregisterEscape: (() => void) | null = null;
let installed = false;

export function isShortcutSheetOpen(): boolean {
  return sheetEl !== null;
}

export function openShortcutSheet(): void {
  if (sheetEl !== null) return;
  const backdrop = el("div", { class: "shortcut-sheet-backdrop" });
  const sheet = el("section", {
    class: "shortcut-sheet",
    "data-testid": "shortcut-sheet",
    role: "dialog",
    "aria-modal": "true",
    "aria-label": t("shortcuts.sheet.title"),
  });
  const head = el("header", { class: "shortcut-sheet-head" });
  const closeBtn = el("button", {
    type: "button",
    class: "shortcut-sheet-close",
    "data-testid": "shortcut-sheet-close",
    "data-i18n-aria": "shortcuts.sheet.close",
    "aria-label": t("shortcuts.sheet.close"),
    title: t("shortcuts.sheet.close"),
  }, functionalIcon("close"));
  head.append(
    el("h2", { class: "shortcut-sheet-title", "data-i18n": "shortcuts.sheet.title" }, t("shortcuts.sheet.title")),
    closeBtn,
  );
  sheet.append(head);

  // The registry snapshot at OPEN time — one row per registration,
  // grouped by layer, in registration order within a layer.
  const listings = listShortcutRegistrations();
  const body = el("div", { class: "shortcut-sheet-body", "data-testid": "shortcut-sheet-body" });
  let lastLayer = -1;
  for (const item of listings) {
    if (item.layer !== lastLayer) {
      lastLayer = item.layer;
      body.append(el("p", {
        class: "shortcut-sheet-layer",
        "data-testid": `shortcut-sheet-layer-${String(lastLayer)}`,
        "data-i18n": layerTitleKey(lastLayer),
      }, t(layerTitleKey(lastLayer))));
    }
    const row = el("div", { class: "shortcut-sheet-row", "data-testid": `shortcut-sheet-row-${item.id}` });
    const labelKey = LABEL_KEYS[item.id];
    const label = labelKey !== undefined
      ? t(labelKey)
      : item.id; // the raw id: a visible "label missing" marker, never a dropped row
    row.append(el("span", { class: "shortcut-sheet-label" }, label));
    const keys = el("span", { class: "shortcut-sheet-keys" });
    for (const binding of item.bindings) {
      keys.append(el("kbd", { class: "shortcut-sheet-kbd" }, formatBinding(binding)));
    }
    row.append(keys);
    body.append(row);
  }
  if (listings.length === 0) {
    body.append(el("p", { class: "shortcut-sheet-empty" }, t("shortcuts.sheet.empty")));
  }
  sheet.append(body);
  backdrop.append(sheet);
  document.body.append(backdrop);
  sheetEl = backdrop;

  const close = (): void => closeShortcutSheet();
  closeBtn.addEventListener("click", close);
  // Backdrop click closes; a click INSIDE the panel is the panel's.
  backdrop.addEventListener("mousedown", (ev: MouseEvent) => {
    if (ev.target instanceof Node && sheet.contains(ev.target)) return;
    close();
  });
  // Escape closes at the MODAL layer (allowInInput: the sheet owns
  // Escape with no text-entry meaning, the confirm-dialog precedent).
  unregisterEscape = registerShortcut({
    id: "shortcuts.sheet.escape",
    bindings: [{ key: "Escape" }],
    layer: SHORTCUT_LAYERS.modal,
    allowInInput: true,
    active: () => sheetEl !== null,
    handler: () => close(),
  });
  closeBtn.focus();
}

export function closeShortcutSheet(): void {
  if (sheetEl === null) return;
  const backdrop = sheetEl;
  sheetEl = null;
  unregisterEscape?.();
  unregisterEscape = null;
  backdrop.remove();
}

/** "?" toggles the sheet. Two recipes cover the layouts that produce "?"
 * with and without Shift. NOT allowInInput: a question mark typed into a
 * field is text, never a dialog trigger. */
let unregisterToggle: (() => void) | null = null;

export function installShortcutSheet(): void {
  if (installed) return;
  installed = true;
  unregisterToggle = registerShortcut({
    id: "shortcuts.sheet.toggle",
    bindings: [
      { key: "?", shift: true },
      { key: "?", shift: false },
    ],
    layer: SHORTCUT_LAYERS.global,
    handler: () => {
      if (sheetEl === null) openShortcutSheet();
      else closeShortcutSheet();
    },
  });
}

/** Test isolation: closes the sheet and drops the toggle registration
 * (install keeps its unregister — a leaked toggle registration would add
 * a phantom row to every later snapshot). */
export function resetShortcutSheetForTest(): void {
  closeShortcutSheet();
  unregisterToggle?.();
  unregisterToggle = null;
  installed = false;
}
