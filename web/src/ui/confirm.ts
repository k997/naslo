/*
 * Tiered confirmation dialogs (issue naslo-53j.3, Zag-backed per
 * naslo-3zgw): a modal over document.body resolving a boolean Promise.
 *
 *  - "normal" tier: title + message + Confirm/Cancel.
 *  - "strong" tier: for destructive operations. The dialog shows the
 *    resource name VERBATIM (product data, never catalog copy) and the
 *    confirm button stays disabled until the user types that exact name
 *    (byte equality). Esc, Cancel and an outside interaction all resolve
 *    false.
 *
 * Mechanism (naslo-3zgw): the open/close interaction is a @zag-js/dialog
 * machine (VanillaMachine, official vanilla adapter) whose props are
 * spread onto the same DOM the product always rendered — same classes,
 * same data-testids, zero CSS changes. The machine owns what the hand
 *rolled version lacked (focus containment, focus restore, body scroll
 * lock, aria-hidden below, layer arbitration); the product keeps what it
 * already pinned:
 *  - Escape still rides the unified shortcut registry (naslo-53j.5,
 *    allowInInput so the strong tier's input keeps its dismiss key; the
 *    master switch governs it) — the machine's own Escape handling is
 *    switched off (closeOnEscape: false).
 *  - The initial focus stays the dialog's own affordance: the strong
 *    tier's retyped-name input (normal tier: Confirm). The trap's
 *    initial-focus pick is disabled (initialFocusEl: () => false) — jsdom
 *    has no layout so a trap-picked focus is not deterministic there;
 *    the explicit path is deterministic in both.
 *  - Overlay/outside dismissal is the machine's interact-outside
 *    (pointerdown outside the content element = the scrim area); clicks
 *    inside never dismiss. The machine-initiated close resolves false
 *    through onOpenChange.
 *
 * NOTE (scope of this slice): the API surface has no destructive endpoint
 * yet (no deletion), so this lands as mechanism + unit tests only; the
 * first real consumer arrives with the deletion endpoint (naslo-d9x.6).
 * A strong-tier dialog without a resourceName is a programming error and
 * rejects up front (fail fast, no silent downgrade to normal tier).
 */
import * as dialog from "@zag-js/dialog";
import { normalizeProps, VanillaMachine, spreadProps } from "@zag-js/vanilla";
import { t, type CatalogKey } from "../i18n.ts";
import { registerShortcut, SHORTCUT_LAYERS } from "../shortcuts/shortcuts.ts";
import "./confirm.css";

export type ConfirmTier = "normal" | "strong";

export interface ConfirmOptions {
  tier: ConfirmTier;
  /** Title catalog key — bind confirm.normal.title / confirm.strong.title
   * by tier (asserted in confirm.test.ts). */
  titleKey: CatalogKey;
  /** Body message; caller-composed text, rendered verbatim. */
  message: string;
  /** Strong tier: the name the user must retype exactly. */
  resourceName?: string;
  /** naslo-9o28c (danger 变体): render the confirm action in the danger
   * style (settings.css .settings-action-danger precedent: red text on a
   * faint red border, red wash on hover). ORTHOGONAL to the tier — tier
   * gates the interaction strength (typed confirmation), danger only
   * tints the confirm verb of an outcome-changing action. */
  danger?: boolean;
}

/** Per-instance machine/element ids: two dialogs must never share ids —
 * the layer stack and element lookups key on them (slice-pinned). */
let dialogSeq = 0;

/** Shows the dialog and resolves once with the user's decision:
 * true only via the Confirm button. Exactly one resolve; the overlay and
 * its listeners are always removed. */
export function confirmDialog(opts: ConfirmOptions): Promise<boolean> {
  if (opts.tier === "strong" && (opts.resourceName === undefined || opts.resourceName === "")) {
    return Promise.reject(new RangeError("confirm: strong tier requires a resourceName to type"));
  }
  return new Promise<boolean>((resolve) => {
    let settled = false;

    const finish = (ok: boolean): void => {
      if (settled) return;
      settled = true;
      // (unregisterEscape is assigned below, before any handler can run.)
      unregisterEscape();
      machine.stop();
      overlay.remove();
      resolve(ok);
    };

    const n = ++dialogSeq;
    const contentId = `naslo-confirm-content-${n}`;
    const backdropId = `naslo-confirm-backdrop-${n}`;
    // Focus restore target: the element that held focus when the dialog
    // opened (the caller's affordance). The trap's own capture happens a
    // frame after open — after this dialog's focus timer has already
    // moved focus onto its primary control — so the target is pinned
    // here instead (deterministic in browsers and jsdom alike).
    const restoreEl = document.activeElement;

    // Same DOM as before: overlay scrim + centered dialog card.
    const overlay = document.createElement("div");
    overlay.className = "confirm-overlay";
    overlay.setAttribute("data-testid", "confirm-overlay");
    overlay.id = backdropId;

    const dialogEl = document.createElement("div");
    dialogEl.className = "confirm-dialog";
    dialogEl.setAttribute("data-testid", "confirm-dialog");
    dialogEl.id = contentId;

    const title = document.createElement("h2");
    title.className = "confirm-title";
    title.setAttribute("data-testid", "confirm-title");
    title.setAttribute("data-i18n", opts.titleKey);
    title.textContent = t(opts.titleKey);

    const message = document.createElement("p");
    message.className = "confirm-message";
    message.setAttribute("data-testid", "confirm-message");
    message.textContent = opts.message;

    dialogEl.append(title, message);

    const ok = document.createElement("button");
    ok.type = "button";
    ok.className = "confirm-ok";
    ok.setAttribute("data-testid", "confirm-ok");
    ok.setAttribute("data-i18n", "confirm.ok");
    // Danger variant drives the red confirm face (confirm.css, data-
    // attribute selector so the base .confirm-ok rule stays untouched).
    if (opts.danger === true) ok.setAttribute("data-variant", "danger");
    ok.textContent = t("confirm.ok");

    const cancel = document.createElement("button");
    cancel.type = "button";
    cancel.className = "confirm-cancel";
    cancel.setAttribute("data-testid", "confirm-cancel");
    cancel.setAttribute("data-i18n", "confirm.cancel");
    cancel.textContent = t("confirm.cancel");

    const strong = opts.tier === "strong" ? opts.resourceName : undefined;
    let input: HTMLInputElement | null = null;
    if (strong !== undefined) {
      const prompt = document.createElement("p");
      prompt.className = "confirm-strong-prompt";
      prompt.setAttribute("data-testid", "confirm-strong-prompt");
      prompt.setAttribute("data-i18n", "confirm.strong.prompt");
      prompt.textContent = t("confirm.strong.prompt");

      const resource = document.createElement("code");
      resource.className = "confirm-resource-name";
      resource.setAttribute("data-testid", "confirm-resource-name");
      // Product data: rendered byte-for-byte, never through the catalog.
      resource.textContent = strong;

      input = document.createElement("input");
      input.type = "text";
      input.className = "confirm-input";
      input.setAttribute("data-testid", "confirm-input");
      input.setAttribute("autocomplete", "off");
      input.setAttribute("spellcheck", "false");

      ok.disabled = true;
      const onInput = (): void => {
        // Byte-exact match against the verbatim resource name.
        ok.disabled = input !== null && input.value !== strong;
      };
      input.addEventListener("input", onInput);

      dialogEl.append(prompt, resource, input);
    }

    const actions = document.createElement("div");
    actions.className = "confirm-actions";
    actions.append(cancel, ok);
    dialogEl.append(actions);
    overlay.append(dialogEl);
    document.body.append(overlay);

    // The dialog machine: open from birth (one-shot), modal (trapFocus +
    // preventScroll + restoreFocus are the modal defaults). Escape stays
    // with the shortcut registry; the scrim click is the machine's
    // interact-outside and lands here as onOpenChange(false).
    const machine = new VanillaMachine(dialog.machine, {
      id: `naslo-confirm-${n}`,
      ids: { content: contentId, backdrop: backdropId },
      defaultOpen: true,
      "aria-label": t(opts.titleKey),
      closeOnEscape: false,
      initialFocusEl: () => false,
      finalFocusEl: () => (restoreEl instanceof HTMLElement ? restoreEl : null),
      onOpenChange(details) {
        if (!details.open) finish(false);
      },
    });
    const apply = (): void => {
      const api = dialog.connect(machine.service, normalizeProps);
      spreadProps(overlay, api.getBackdropProps());
      spreadProps(dialogEl, api.getContentProps());
      spreadProps(title, api.getTitleProps());
    };
    apply();
    machine.start();
    machine.subscribe(apply);

    // Escape dismisses — through the unified shortcut registry
    // (naslo-53j.5): the dialog is a document modal (topmost layer), and
    // allowInInput keeps the pre-existing dismiss working while the
    // strong tier's retyped-name input holds focus (Escape carries no
    // text-entry meaning). The registry's master switch governs it too.
    const unregisterEscape = registerShortcut({
      id: "ui.confirm.escape",
      bindings: [{ key: "Escape" }],
      layer: SHORTCUT_LAYERS.modal,
      allowInInput: true,
      handler: (ev) => {
        ev.preventDefault();
        finish(false);
      },
    });

    ok.addEventListener("click", () => finish(true));
    cancel.addEventListener("click", () => finish(false));

    // The typed confirmation is the primary affordance of strong tier.
    const focusTimer = setTimeout(() => {
      (input ?? ok).focus();
    }, 0);
    void focusTimer;
  });
}
