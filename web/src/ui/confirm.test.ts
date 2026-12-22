/*
 * Confirmation dialog tests (naslo-53j.3, Zag-backed per naslo-3zgw):
 * tier titles bind the catalog, resource names are product data shown
 * verbatim, the strong tier unlocks Confirm ONLY on a byte-exact retyped
 * name, and every dismissal path resolves exactly once. The interaction
 * mechanics now come from the @zag-js/dialog machine: Escape still rides
 * the unified shortcut registry (closeOnEscape=false on the machine),
 * the scrim dismissal is the machine's interact-outside (a pointerdown
 * outside the content element), and the library adds what the hand-rolled
 * version lacked — modal aria, body scroll lock, focus containment and
 * focus restore (pinned with real timers; the trap activates a frame
 * after open, which fake timers do not model).
 *
 * (Scope note: the first real consumer arrives with the deletion
 * endpoint, naslo-d9x.6 — this slice pins the mechanism.)
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { confirmDialog } from "./confirm.ts";
import { translate } from "../i18n.ts";
import { SHORTCUTS_ENABLED_STORAGE_KEY, shortcutsEnabledStore } from "../shortcuts/shortcuts.ts";

/** Fake timers INCLUDING rAF: the machine's dismiss handler runs on an
 * animation frame, so determinism here needs both faked. */
function useAllFakeTimers(): void {
  vi.useFakeTimers({
    toFake: [
      "setTimeout",
      "clearTimeout",
      "setInterval",
      "clearInterval",
      "setImmediate",
      "clearImmediate",
      "Date",
      "requestAnimationFrame",
      "cancelAnimationFrame",
    ],
  });
}

/** Real-timer settle: one macrotask + one frame — the machine's raf-
 * deferred work (trap activation, outside-close handler) lands. */
async function settle(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 0));
  await new Promise((resolve) => requestAnimationFrame(() => resolve(null)));
  await Promise.resolve();
}

beforeEach(() => {
  useAllFakeTimers();
  document.body.innerHTML = "";
});

afterEach(() => {
  if (vi.isFakeTimers()) vi.runAllTimers();
  vi.useRealTimers();
});

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function flushTimers(): void {
  vi.runAllTimers();
}

/** Full machine settle under fake timers: the dismissable setup is
 * microtask-deferred and ITS arming timer follows it, so both clock
 * layers must be flushed around a microtask drain. */
async function flushMachine(): Promise<void> {
  vi.runAllTimers();
  await Promise.resolve();
  vi.runAllTimers();
  await Promise.resolve();
}

/** A pointerdown clearly outside the dialog content (the scrim /
 * interact-outside dismissal). Coordinates keep the jsdom empty-rect
 * heuristic honest; jsdom does no hit testing, the machine reads the
 * target. */
function pointerDownOutside(): void {
  byTestId("confirm-overlay").dispatchEvent(
    new MouseEvent("pointerdown", { bubbles: true, composed: true, clientX: 5000, clientY: 5000 }),
  );
}

describe("normal tier", () => {
  it("renders the catalog title and resolves true on Confirm", async () => {
    const pending = confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: "Proceed with the action?",
    });
    flushTimers(); // focus timer + deferred machine work
    expect(byTestId("confirm-title").textContent).toBe(translate("en", "confirm.normal.title"));
    expect(byTestId("confirm-message").textContent).toBe("Proceed with the action?");
    expect(byTestId("confirm-ok").textContent).toBe(translate("en", "confirm.ok"));
    expect(byTestId("confirm-cancel").textContent).toBe(translate("en", "confirm.cancel"));
    expect((byTestId("confirm-ok") as HTMLButtonElement).disabled).toBe(false);
    byTestId("confirm-ok").click();
    await expect(pending).resolves.toBe(true);
    expect(document.querySelector('[data-testid="confirm-overlay"]')).toBeNull();
  });

  it("carries the modal dialog aria from the machine (role, aria-modal, catalog aria-label)", async () => {
    confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    flushTimers();
    const dialog = byTestId("confirm-dialog");
    expect(dialog.getAttribute("role")).toBe("dialog");
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    expect(dialog.getAttribute("aria-label")).toBe(translate("en", "confirm.normal.title"));
  });

  it("danger: true marks the confirm action with the danger variant; the default stays unmarked (naslo-9o28c)", async () => {
    // Default: no variant attribute (the primary blue face).
    const plain = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    flushTimers();
    expect(byTestId("confirm-ok").getAttribute("data-variant")).toBeNull();
    byTestId("confirm-cancel").click();
    await expect(plain).resolves.toBe(false);

    // danger: true → the data-variant hook the danger CSS binds
    // (confirm.css .confirm-ok[data-variant="danger"]). The tier gates
    // stay orthogonal: a normal-tier danger dialog keeps Confirm enabled.
    const danger = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m", danger: true });
    flushTimers();
    expect(byTestId("confirm-ok").getAttribute("data-variant")).toBe("danger");
    expect((byTestId("confirm-ok") as HTMLButtonElement).disabled).toBe(false);
    byTestId("confirm-ok").click();
    await expect(danger).resolves.toBe(true);
    expect(document.querySelector('[data-testid="confirm-overlay"]')).toBeNull();
  });

  it("danger composes with the strong tier (variant only tints the verb, never the gates) (naslo-9o28c)", async () => {
    const pending = confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: "m",
      resourceName: "vault/notes.txt",
      danger: true,
    });
    flushTimers();
    expect(byTestId("confirm-ok").getAttribute("data-variant")).toBe("danger");
    // The typed-confirmation gate still applies.
    expect((byTestId("confirm-ok") as HTMLButtonElement).disabled).toBe(true);
    const input = byTestId("confirm-input") as HTMLInputElement;
    input.value = "vault/notes.txt";
    input.dispatchEvent(new Event("input"));
    expect((byTestId("confirm-ok") as HTMLButtonElement).disabled).toBe(false);
    byTestId("confirm-ok").click();
    await expect(pending).resolves.toBe(true);
  });

  it("resolves false on Cancel, Esc and scrim dismissal — exactly once", async () => {
    const pending = confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: "m",
    });
    flushTimers();
    byTestId("confirm-cancel").click();
    await expect(pending).resolves.toBe(false);
    expect(document.querySelector('[data-testid="confirm-overlay"]')).toBeNull();

    const escCase = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    flushTimers();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await expect(escCase).resolves.toBe(false);

    const scrimCase = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    await flushMachine(); // arms the machine's interact-outside
    pointerDownOutside();
    await flushMachine(); // its handler rides an animation frame
    await expect(scrimCase).resolves.toBe(false);
    expect(document.querySelector('[data-testid="confirm-overlay"]')).toBeNull();

    // A pointerdown inside the dialog never dismisses.
    const dialogCase = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    flushTimers();
    byTestId("confirm-message").dispatchEvent(
      new MouseEvent("pointerdown", { bubbles: true, composed: true, clientX: 1, clientY: 1 }),
    );
    flushTimers();
    let settled = false;
    void dialogCase.then(() => { settled = true; });
    flushTimers();
    expect(settled).toBe(false);
    byTestId("confirm-cancel").click();
    await expect(dialogCase).resolves.toBe(false);
  });

  it("locks body scroll while open and restores it after", async () => {
    const pending = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    flushTimers();
    expect(document.body.style.overflow).toBe("hidden");
    byTestId("confirm-cancel").click();
    await expect(pending).resolves.toBe(false);
    expect(document.body.style.overflow).not.toBe("hidden");
  });
});

describe("strong tier (typed confirmation)", () => {
  const resource = "vault/notes.txt";

  it("shows the resource name verbatim and gates Confirm on an exact retyped match", async () => {
    const pending = confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: "This cannot be undone.",
      resourceName: resource,
    });
    flushTimers();
    expect(byTestId("confirm-title").textContent).toBe(translate("en", "confirm.strong.title"));
    // Product data: byte-for-byte, not through the catalog.
    expect(byTestId("confirm-resource-name").textContent).toBe(resource);
    expect(byTestId("confirm-strong-prompt").textContent).toBe(translate("en", "confirm.strong.prompt"));

    const input = byTestId("confirm-input") as HTMLInputElement;
    const ok = byTestId("confirm-ok") as HTMLButtonElement;
    expect(ok.disabled).toBe(true);

    input.value = "vault/notes";
    input.dispatchEvent(new Event("input"));
    expect(ok.disabled).toBe(true);

    input.value = resource.toUpperCase();
    input.dispatchEvent(new Event("input"));
    expect(ok.disabled).toBe(true); // case matters: byte-exact only

    input.value = resource;
    input.dispatchEvent(new Event("input"));
    expect(ok.disabled).toBe(false);

    ok.click();
    await expect(pending).resolves.toBe(true);
    expect(document.querySelector('[data-testid="confirm-overlay"]')).toBeNull();
  });

  it("keeps the retyped-name input as the first focus (the tier's primary affordance)", async () => {
    confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: "m",
      resourceName: resource,
    });
    flushTimers(); // the dialog's own focus timer puts the input first
    expect(document.activeElement).toBe(byTestId("confirm-input"));
  });

  it("resolves false when cancelled", async () => {
    const pending = confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: "m",
      resourceName: resource,
    });
    flushTimers();
    byTestId("confirm-cancel").click();
    await expect(pending).resolves.toBe(false);
  });

  it("rejects a strong dialog without a resourceName (programming error)", async () => {
    await expect(
      confirmDialog({ tier: "strong", titleKey: "confirm.strong.title", message: "m" }),
    ).rejects.toThrow(RangeError);
  });
});

describe("shortcut registry integration (naslo-53j.5)", () => {
  afterEach(() => {
    localStorage.removeItem(SHORTCUTS_ENABLED_STORAGE_KEY);
    shortcutsEnabledStore.getState().setEnabled(true);
  });

  it("Escape dismisses while the strong-tier input holds focus (allowInInput)", async () => {
    const pending = confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: "m",
      resourceName: "vault/notes.txt",
    });
    flushTimers(); // the focus timer puts the retyped-name input first
    const input = byTestId("confirm-input");
    expect(document.activeElement).toBe(input);
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    await expect(pending).resolves.toBe(false);
  });

  it("the master switch off silences Escape; the Cancel button stays (non-keyboard path)", async () => {
    shortcutsEnabledStore.getState().setEnabled(false);
    const pending = confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: "m",
    });
    flushTimers();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    let settled = false;
    void pending.then(() => { settled = true; });
    vi.advanceTimersByTime(1000);
    expect(settled).toBe(false); // no shortcut dismissal while disabled

    // The pointer path is untouched by the switch: re-enable, then the
    // dialog still resolves through the Cancel button.
    shortcutsEnabledStore.getState().setEnabled(true);
    byTestId("confirm-cancel").click();
    await expect(pending).resolves.toBe(false);
  });
});

describe("Zag-provided mechanics (naslo-3zgw; real timers — the trap activates a frame after open)", () => {
  beforeEach(() => {
    vi.useRealTimers();
  });

  it("restores focus to the pre-dialog element after dismissal", async () => {
    const opener = document.createElement("button");
    document.body.append(opener);
    opener.focus();

    const pending = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    await settle();
    byTestId("confirm-cancel").click();
    await expect(pending).resolves.toBe(false);
    await settle();
    expect(document.activeElement).toBe(opener);
  });

  it("mounts the focus-containment anchor (the content carries tabIndex=-1)", async () => {
    const pending = confirmDialog({ tier: "normal", titleKey: "confirm.normal.title", message: "m" });
    await settle();
    expect(byTestId("confirm-dialog").getAttribute("tabindex")).toBe("-1");
    byTestId("confirm-cancel").click();
    await expect(pending).resolves.toBe(false);
  });
});
