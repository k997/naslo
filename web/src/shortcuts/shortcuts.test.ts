/*
 * Unified shortcut registry tests (naslo-53j.5). These pin the dispatch
 * contract the migrated consumers rely on:
 *   - registration/unregistration and trigger behavior;
 *   - the master switch takes effect IMMEDIATELY (dispatch reads the
 *     store at event time — no re-registration, no remount);
 *   - editable-focus stand-down (input/textarea/select/contentEditable)
 *     with the single allowInInput opt-in;
 *   - deterministic conflict handling: layer precedence, then most
 *     recent registration, exactly one handler per keydown;
 *   - the localStorage persistence of the switch.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  parseShortcutsEnabled,
  registerShortcut,
  resetShortcutsForTests,
  SHORTCUTS_ENABLED_STORAGE_KEY,
  SHORTCUT_LAYERS,
  shortcutsEnabledStore,
} from "./shortcuts.ts";

beforeEach(() => {
  resetShortcutsForTests();
  localStorage.clear();
  shortcutsEnabledStore.getState().setEnabled(true);
});

afterEach(() => {
  resetShortcutsForTests();
  localStorage.clear();
  shortcutsEnabledStore.getState().setEnabled(true);
});

function press(init: KeyboardEventInit, target: EventTarget = document): boolean {
  // cancelable: the dispatcher calls preventDefault(); jsdom events are
  // non-cancelable unless asked, and defaultPrevented is the trigger signal.
  const ev = new KeyboardEvent("keydown", { cancelable: true, bubbles: true, ...init });
  target.dispatchEvent(ev);
  return ev.defaultPrevented;
}

describe("registration and trigger", () => {
  it("fires the handler for a matching key and prevents the default", () => {
    const handler = vi.fn();
    registerShortcut({ id: "t.a", bindings: [{ key: "F9" }], handler });
    expect(press({ key: "F9" })).toBe(true);
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("no match → no handler, no preventDefault", () => {
    const handler = vi.fn();
    registerShortcut({ id: "t.a", bindings: [{ key: "F9" }], handler });
    expect(press({ key: "F10" })).toBe(false);
    expect(handler).not.toHaveBeenCalled();
  });

  it("unregistering stops delivery", () => {
    const handler = vi.fn();
    const unregister = registerShortcut({ id: "t.a", bindings: [{ key: "F9" }], handler });
    unregister();
    expect(press({ key: "F9" })).toBe(false);
    expect(handler).not.toHaveBeenCalled();
  });

  it("modifier recipes: Ctrl+K and ⌘K fire, plain K and Ctrl+J do not", () => {
    const handler = vi.fn();
    registerShortcut({
      id: "t.accel",
      bindings: [
        { key: "k", ctrl: true },
        { key: "k", meta: true },
      ],
      handler,
    });
    expect(press({ key: "k", ctrlKey: true })).toBe(true);
    expect(press({ key: "k", metaKey: true })).toBe(true);
    expect(press({ key: "k" })).toBe(false);
    expect(press({ key: "j", ctrlKey: true })).toBe(false);
    // A declared-off modifier breaks the match (Shift+K ≠ Ctrl+K recipe).
    expect(press({ key: "k", ctrlKey: true, shiftKey: true })).toBe(false);
    expect(handler).toHaveBeenCalledTimes(2);
  });

  it("single-character keys compare case-insensitively", () => {
    const handler = vi.fn();
    registerShortcut({ id: "t.a", bindings: [{ key: "k" }], handler });
    expect(press({ key: "K" })).toBe(true);
    expect(handler).toHaveBeenCalledTimes(1);
  });
});

describe("master switch (设置页可全部禁用,即时生效)", () => {
  it("setEnabled(false) stops delivery on the NEXT event — no re-registration", () => {
    const handler = vi.fn();
    registerShortcut({ id: "t.a", bindings: [{ key: "F9" }], handler });
    expect(press({ key: "F9" })).toBe(true);

    shortcutsEnabledStore.getState().setEnabled(false);
    expect(press({ key: "F9" })).toBe(false);
    expect(handler).toHaveBeenCalledTimes(1); // immediacy: nothing remounted

    shortcutsEnabledStore.getState().setEnabled(true);
    expect(press({ key: "F9" })).toBe(true);
    expect(handler).toHaveBeenCalledTimes(2);
  });

  it("persists the switch to localStorage like theme/locale", () => {
    shortcutsEnabledStore.getState().setEnabled(false);
    expect(localStorage.getItem(SHORTCUTS_ENABLED_STORAGE_KEY)).toBe("false");
    shortcutsEnabledStore.getState().setEnabled(true);
    expect(localStorage.getItem(SHORTCUTS_ENABLED_STORAGE_KEY)).toBe("true");
  });

  it("parseShortcutsEnabled: only the exact \"false\" disables; absent/malformed → enabled", () => {
    expect(parseShortcutsEnabled(null)).toBe(true);
    expect(parseShortcutsEnabled("true")).toBe(true);
    expect(parseShortcutsEnabled("false")).toBe(false);
    expect(parseShortcutsEnabled("0")).toBe(true);
    expect(parseShortcutsEnabled("garbage")).toBe(true);
  });

  it("storage failure never blocks the switch (courtesy persistence)", () => {
    const original = Storage.prototype.setItem;
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("quota");
    });
    try {
      expect(() => shortcutsEnabledStore.getState().setEnabled(false)).not.toThrow();
      expect(shortcutsEnabledStore.getState().enabled).toBe(false);
    } finally {
      Storage.prototype.setItem = original;
      vi.restoreAllMocks();
      shortcutsEnabledStore.getState().setEnabled(true);
    }
  });
});

describe("editable-focus stand-down (不拦截输入框焦点)", () => {
  it("does not fire while an input, textarea or contenteditable has focus", () => {
    const handler = vi.fn();
    registerShortcut({ id: "t.a", bindings: [{ key: "Escape" }], handler });

    const input = document.createElement("input");
    document.body.append(input);
    expect(press({ key: "Escape" }, input)).toBe(false);

    const textarea = document.createElement("textarea");
    document.body.append(textarea);
    expect(press({ key: "Escape" }, textarea)).toBe(false);

    const editable = document.createElement("div");
    editable.setAttribute("contenteditable", "true");
    document.body.append(editable);
    expect(press({ key: "Escape" }, editable)).toBe(false);

    const select = document.createElement("select");
    document.body.append(select);
    expect(press({ key: "Escape" }, select)).toBe(false);

    expect(handler).not.toHaveBeenCalled();
    for (const node of [input, textarea, editable, select]) node.remove();
  });

  it("allowInInput opt-in fires inside an editable (the modal-dialog Escape)", () => {
    const handler = vi.fn();
    registerShortcut({
      id: "t.modal",
      bindings: [{ key: "Escape" }],
      allowInInput: true,
      handler,
    });
    const input = document.createElement("input");
    document.body.append(input);
    expect(press({ key: "Escape" }, input)).toBe(true);
    expect(handler).toHaveBeenCalledTimes(1);
    input.remove();
  });

  it("an editable-target event does not starve a non-editable registration elsewhere", () => {
    // The gate is per-EVENT (target-based), not a global latch: keys on
    // the document still dispatch while some input merely exists.
    const handler = vi.fn();
    registerShortcut({ id: "t.a", bindings: [{ key: "Escape" }], handler });
    const input = document.createElement("input");
    document.body.append(input);
    expect(press({ key: "Escape" }, document)).toBe(true);
    input.remove();
  });
});

describe("conflict handling: layers, recency, one handler", () => {
  it("higher layer wins; after it unregisters the lower layer receives the key", () => {
    const overlay = vi.fn();
    const modal = vi.fn();
    registerShortcut({ id: "t.overlay", bindings: [{ key: "Escape" }], layer: SHORTCUT_LAYERS.overlay, handler: overlay });
    const unregisterModal = registerShortcut({ id: "t.modal", bindings: [{ key: "Escape" }], layer: SHORTCUT_LAYERS.modal, handler: modal });

    expect(press({ key: "Escape" })).toBe(true);
    expect(modal).toHaveBeenCalledTimes(1);
    expect(overlay).not.toHaveBeenCalled();

    unregisterModal();
    expect(press({ key: "Escape" })).toBe(true);
    expect(overlay).toHaveBeenCalledTimes(1);
  });

  it("same layer: the most recent registration wins (innermost overlay last)", () => {
    const first = vi.fn();
    const second = vi.fn();
    registerShortcut({ id: "t.first", bindings: [{ key: "ArrowRight" }], handler: first });
    registerShortcut({ id: "t.second", bindings: [{ key: "ArrowRight" }], handler: second });
    expect(press({ key: "ArrowRight" })).toBe(true);
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
  });

  it("active() gate: an inactive registration yields to the next eligible one", () => {
    const viewer = vi.fn();
    let open = false;
    registerShortcut({
      id: "t.viewer",
      bindings: [{ key: "Escape" }],
      layer: SHORTCUT_LAYERS.overlay,
      active: () => open,
      handler: viewer,
    });
    expect(press({ key: "Escape" })).toBe(false); // closed viewer swallows nothing
    open = true;
    expect(press({ key: "Escape" })).toBe(true);
    expect(viewer).toHaveBeenCalledTimes(1);
  });

  it("exactly one handler runs per keydown even with several matches", () => {
    const a = vi.fn();
    const b = vi.fn();
    registerShortcut({ id: "t.a", bindings: [{ key: "Escape" }], layer: SHORTCUT_LAYERS.overlay, handler: a });
    registerShortcut({ id: "t.b", bindings: [{ key: "Escape" }], layer: SHORTCUT_LAYERS.global, handler: b });
    expect(press({ key: "Escape" })).toBe(true);
    expect(a).toHaveBeenCalledTimes(1);
    expect(b).not.toHaveBeenCalled();
  });
});
