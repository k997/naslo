/*
 * Global keyboard shortcut registry (issue naslo-53j.5).
 *
 * Contract (qna/06 §Q51, 02-requirements §17, architecture.md §11.1):
 * 「少量统一快捷键,并允许用户全部关闭」. One centralized registration
 * surface instead of scattered document keydown listeners; every consumer
 * registers here, and the user can disable ALL of them from Settings —
 * the switch takes effect immediately (dispatch consults the store at
 * event time; no remount, no refresh).
 *
 * Dispatch rules (deterministic conflict handling):
 *  1. Master switch off → nothing fires.
 *  2. A binding matches when key AND every declared modifier equal the
 *     event's state; single-character keys compare case-insensitively.
 *  3. Registrations whose active() returns false are skipped.
 *  4. While focus sits in an editable field (input/textarea/select/
 *     contentEditable) nothing fires — EXCEPT registrations that opted in
 *     with allowInInput. The only opt-in is the confirm dialog's Escape:
 *     the modal owns Escape (no text-entry meaning) and its strong tier
 *     auto-focuses a text input, so gating it there would silently kill
 *     the dialog's existing dismiss key (behavior from naslo-53j.3).
 *  5. One keydown → exactly ONE handler: the highest layer wins; within
 *     a layer the MOST RECENT registration wins (the innermost overlay
 *     registered last). The winner's event is preventDefault()ed.
 *
 * Layers: global (desktop-wide, e.g. search focus) < overlay (in-window
 * panes/viewers) < modal (document-level dialogs).
 *
 * Persistence mirrors the established user-preference precedent
 * (naslo.theme / naslo.locale / naslo.wm.openApps): a zustand vanilla
 * store over localStorage, synced server-side since naslo-6sw6 —
 * store/prefs.ts applies the GET /api/v1/account/preferences value on
 * load and PUTs changes on write (the applying flag there breaks the
 * echo loop; this module stays storage-shaped and prefs-unaware).
 */
import { createStore } from "zustand/vanilla";

export const SHORTCUTS_ENABLED_STORAGE_KEY = "naslo.shortcuts.enabled";

/** Pure initial-value parse: the stored literal must be exactly "false"
 * to disable; absent or anything malformed falls back to ENABLED (the
 * safe default is the feature working, mirroring theme/locale). */
export function parseShortcutsEnabled(raw: string | null): boolean {
  return raw !== "false";
}

export interface ShortcutsEnabledState {
  enabled: boolean;
  setEnabled: (enabled: boolean) => void;
}

/** Storage-unavailable (jsdom/private mode) falls back to the default,
 * mirroring theme.ts: persistence is a courtesy, never an authority. */
function initialEnabled(): boolean {
  try {
    return parseShortcutsEnabled(localStorage.getItem(SHORTCUTS_ENABLED_STORAGE_KEY));
  } catch {
    return true;
  }
}

export const shortcutsEnabledStore = createStore<ShortcutsEnabledState>((set) => ({
  enabled: initialEnabled(),
  setEnabled: (enabled) => {
    try {
      localStorage.setItem(SHORTCUTS_ENABLED_STORAGE_KEY, enabled ? "true" : "false");
    } catch {
      // persistence failure never blocks the switch itself.
    }
    set({ enabled });
  },
}));

// --- registry ------------------------------------------------------------

/** Named layers (bigger wins). Keeps call sites readable and greppable. */
export const SHORTCUT_LAYERS = {
  /** Desktop-wide bindings (search focus). */
  global: 0,
  /** In-window panes and viewers (files preview, photos viewer). */
  overlay: 10,
  /** Document-level modals (confirm dialog). */
  modal: 20,
} as const;

/** One key recipe: the event must have EXACTLY these modifiers. */
export interface ShortcutBinding {
  /** KeyboardEvent.key to match ("Escape", "ArrowLeft", "k", …). */
  key: string;
  ctrl?: boolean;
  meta?: boolean;
  alt?: boolean;
  shift?: boolean;
}

export interface ShortcutRegistration {
  /** Stable id for tests and the registration inventory (never copy). */
  id: string;
  /** Any of these recipes fires the handler (e.g. Ctrl+K or ⌘K). */
  bindings: readonly ShortcutBinding[];
  /** Layer; defaults to global. */
  layer?: number;
  /** Opt-in to fire while an editable field has focus (see header). */
  allowInInput?: boolean;
  /** Gate: registration only participates while this returns true
   * (e.g. "the viewer is open"). Absent = always active. */
  active?: () => boolean;
  handler: (ev: KeyboardEvent) => void;
}

interface StampedRegistration extends ShortcutRegistration {
  seq: number;
}

const registrations: StampedRegistration[] = [];
let seq = 0;
let armed = false;

function bindingMatches(binding: ShortcutBinding, ev: KeyboardEvent): boolean {
  if (Boolean(binding.ctrl) !== ev.ctrlKey) return false;
  if (Boolean(binding.meta) !== ev.metaKey) return false;
  if (Boolean(binding.alt) !== ev.altKey) return false;
  if (Boolean(binding.shift) !== ev.shiftKey) return false;
  if (binding.key === ev.key) return true;
  // Single-character keys compare case-insensitively ("k" matches "K";
  // a real Shift+K still fails the modifier check above).
  return binding.key.length === 1 && ev.key.length === 1
    && binding.key.toLowerCase() === ev.key.toLowerCase();
}

/** Focus sits in a text-entry surface → shortcuts stand down (acceptance:
 * 不拦截输入框焦点). SELECT counts: arrows there mean option cycling.
 * The contenteditable attribute check mirrors isContentEditable for
 * engines that do not compute it (jsdom); in browsers both agree. */
function eventTargetsEditable(ev: Event): boolean {
  const target = ev.target;
  if (!(target instanceof HTMLElement)) return false;
  return target.tagName === "INPUT"
    || target.tagName === "TEXTAREA"
    || target.tagName === "SELECT"
    || target.getAttribute("contenteditable") === "true"
    || target.isContentEditable;
}

function onKeydown(ev: KeyboardEvent): void {
  if (!shortcutsEnabledStore.getState().enabled) return;

  const editable = eventTargetsEditable(ev);
  let best: StampedRegistration | undefined;
  for (const reg of registrations) {
    if (editable && reg.allowInInput !== true) continue;
    if (reg.active !== undefined && !reg.active()) continue;
    if (!reg.bindings.some((b) => bindingMatches(b, ev))) continue;
    // Highest layer first; within a layer the latest registration wins.
    if (best === undefined
      || (reg.layer ?? SHORTCUT_LAYERS.global) > (best.layer ?? SHORTCUT_LAYERS.global)
      || ((reg.layer ?? SHORTCUT_LAYERS.global) === (best.layer ?? SHORTCUT_LAYERS.global) && reg.seq > best.seq)) {
      best = reg;
    }
  }
  if (best === undefined) return;
  ev.preventDefault();
  best.handler(ev);
}

function arm(): void {
  if (armed) return;
  armed = true;
  document.addEventListener("keydown", onKeydown);
}

/** Registers one shortcut; returns its unregister function (call-site
 * lifecycle discipline: the owner unregisters on teardown/destroy). */
export function registerShortcut(reg: ShortcutRegistration): () => void {
  const stamped: StampedRegistration = { ...reg, seq: ++seq };
  registrations.push(stamped);
  arm();
  return () => {
    const idx = registrations.indexOf(stamped);
    if (idx !== -1) registrations.splice(idx, 1);
  };
}

/** Test isolation: drops every registration. The document listener and
 * the enabled store survive (cheap no-ops without registrations). */
export function resetShortcutsForTests(): void {
  registrations.length = 0;
}

/** One row of the registration inventory (naslo-btdnk): everything the
 * cheat sheet renders, and nothing it doesn't — handlers are NOT exposed
 * (the sheet displays, never dispatches). */
export interface ShortcutListing {
  id: string;
  bindings: readonly ShortcutBinding[];
  /** Effective layer (the global default filled in). */
  layer: number;
  allowInInput: boolean;
}

/** A snapshot of the CURRENT registrations, sorted by layer (registration
 * order within a layer — sort is stable) — the cheat sheet renders from
 * this, never from a hand-copied list (the keys shown are by construction
 * the keys that actually fire). */
export function listShortcutRegistrations(): ShortcutListing[] {
  return registrations
    .map((reg) => ({
      id: reg.id,
      bindings: reg.bindings,
      layer: reg.layer ?? SHORTCUT_LAYERS.global,
      allowInInput: reg.allowInInput === true,
    }))
    .sort((a, b) => a.layer - b.layer);
}
