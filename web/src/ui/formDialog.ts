/*
 * Form dialog (naslo-ffnxs follow-up, user ruling 2026-11-11): config
 * forms open as MODALS instead of ever-growing inline panels — the
 * settings host's connect surfaces were stacking three forms per tab and
 * the page kept scrolling ("要一直下拉,不考虑做个弹窗吗").
 *
 * Mechanism: the confirm dialog's Zag machine (confirm.ts 同款 — focus
 * containment, restore, body scroll lock, layer arbitration; Escape via
 * the unified shortcut registry, machine Escape off). The shell classes
 * are confirm.css's (overlay/dialog/title/actions) so the product keeps
 * one dialog visual language; this file adds only the form-rows block.
 *
 * Contract: onSubmit resolves → the dialog closes; it throws → the
 * dialog STAYS open with the refusal rendered verbatim in the error slot
 * (UIP — the caller's refusal words, never rewritten). Cancel/Escape/
 * outside all close without calling onSubmit. Fields are caller-built
 * inputs; values are read/written by the caller's own listeners, so a
 * reopened dialog restores what the operator typed (storageView 纪律).
 */
import * as dialog from "@zag-js/dialog";
import { normalizeProps, VanillaMachine, spreadProps } from "@zag-js/vanilla";
import { t, type CatalogKey } from "../i18n.ts";
import { errorBox, type Refusal } from "./refusal.ts";
import { registerShortcut, SHORTCUT_LAYERS } from "../shortcuts/shortcuts.ts";
import "./confirm.css";

export interface FormDialogField {
  /** Label catalog key — rendered above the input (settings-form 语言). */
  labelKey: CatalogKey;
  input: HTMLInputElement;
  testid?: string;
}

export interface FormDialogOptions {
  titleKey: CatalogKey;
  /** Optional scope note under the title (verbatim catalog copy). */
  noteKey?: CatalogKey;
  fields: FormDialogField[];
  /** Extra content appended after the field rows (e.g. a mount picker) —
   * caller-built, caller-owned state; untouched by the working state. */
  appendNodes?: HTMLElement[];
  submitTestid: string;
  /** Submit label catalog key; the pending state swaps to pendingKey. */
  submitKey: CatalogKey;
  pendingKey?: CatalogKey;
  onSubmit: () => Promise<void>;
}

let dialogSeq = 0;

/** The open dialogs' finish hooks (test teardown + view teardown close
 * strays so a leaked overlay never eats the next test's clicks). */
const openFinishes = new Set<() => void>();

/** Closes every open form dialog (cancel semantics: onSubmit never
 * runs). Idempotent; empty set is a no-op. */
export function closeOpenFormDialogs(): void {
  for (const finish of [...openFinishes]) finish();
}

/** Opens the dialog. Resolves once the dialog is fully closed (by any
 * path); the only way to run onSubmit is the submit button. */
export function openFormDialog(opts: FormDialogOptions): Promise<void> {
  return new Promise<void>((resolve) => {
    let settled = false;
    let working = false;

    const finish = (): void => {
      if (settled) return;
      settled = true;
      openFinishes.delete(finish);
      unregisterEscape();
      machine.stop();
      overlay.remove();
      resolve();
    };

    const n = ++dialogSeq;
    const contentId = `naslo-formdialog-content-${n}`;
    const backdropId = `naslo-formdialog-backdrop-${n}`;
    const restoreEl = document.activeElement;

    const overlay = document.createElement("div");
    overlay.className = "confirm-overlay";
    overlay.setAttribute("data-testid", "formdialog-overlay");
    overlay.id = backdropId;

    const dialogEl = document.createElement("div");
    dialogEl.className = "confirm-dialog formdialog";
    dialogEl.setAttribute("data-testid", "formdialog-dialog");
    dialogEl.id = contentId;

    const title = document.createElement("h2");
    title.className = "confirm-title";
    title.setAttribute("data-testid", "formdialog-title");
    title.setAttribute("data-i18n", opts.titleKey);
    title.textContent = t(opts.titleKey);
    dialogEl.append(title);

    if (opts.noteKey !== undefined) {
      const note = document.createElement("p");
      note.className = "confirm-message";
      note.setAttribute("data-testid", "formdialog-note");
      note.setAttribute("data-i18n", opts.noteKey);
      note.textContent = t(opts.noteKey);
      dialogEl.append(note);
    }

    const rows = document.createElement("div");
    rows.className = "formdialog-rows";
    for (const field of opts.fields) {
      const label = document.createElement("span");
      label.className = "formdialog-label";
      label.setAttribute("data-i18n", field.labelKey);
      label.textContent = t(field.labelKey);
      if (field.testid !== undefined) label.setAttribute("data-testid", `${field.testid}-label`);
      field.input.addEventListener("input", () => {
        // A fresh keystroke is a new attempt: the previous refusal leaves
        // the slot (the submit below re-renders it if the server refuses
        // again — the caller throws with the fresh refusal).
        errorSlot.replaceChildren();
      });
      rows.append(label, field.input);
    }
    dialogEl.append(rows);
    if (opts.appendNodes !== undefined) {
      for (const node of opts.appendNodes) dialogEl.append(node);
    }

    const errorSlot = document.createElement("div");
    errorSlot.setAttribute("data-testid", "formdialog-error-slot");
    dialogEl.append(errorSlot);

    const submit = document.createElement("button");
    submit.type = "button";
    submit.className = "confirm-ok";
    submit.setAttribute("data-testid", opts.submitTestid);
    submit.setAttribute("data-i18n", opts.submitKey);
    submit.textContent = t(opts.submitKey);

    const cancel = document.createElement("button");
    cancel.type = "button";
    cancel.className = "confirm-cancel";
    cancel.setAttribute("data-testid", "formdialog-cancel");
    cancel.setAttribute("data-i18n", "confirm.cancel");
    cancel.textContent = t("confirm.cancel");

    const actions = document.createElement("div");
    actions.className = "confirm-actions";
    actions.append(cancel, submit);
    dialogEl.append(actions);
    overlay.append(dialogEl);
    document.body.append(overlay);
    openFinishes.add(finish);

    const paintWorking = (): void => {
      submit.disabled = working;
      const key = working && opts.pendingKey !== undefined ? opts.pendingKey : opts.submitKey;
      submit.textContent = t(key);
      submit.setAttribute("data-i18n", key);
      for (const field of opts.fields) field.input.disabled = working;
      cancel.disabled = working;
    };

    submit.addEventListener("click", () => {
      if (working) return;
      working = true;
      errorSlot.replaceChildren();
      paintWorking();
      void opts
        .onSubmit()
        .then(() => {
          working = false;
          finish();
        })
        .catch((e: unknown) => {
          // The refusal stays in the dialog, verbatim (UIP); the operator
          // edits and resubmits or cancels.
          working = false;
          paintWorking();
          errorSlot.replaceChildren(errorBox("formdialog-error", e as Refusal));
        });
    });
    cancel.addEventListener("click", () => finish());

    const machine = new VanillaMachine(dialog.machine, {
      id: `naslo-formdialog-${n}`,
      ids: { content: contentId, backdrop: backdropId },
      defaultOpen: true,
      "aria-label": t(opts.titleKey),
      closeOnEscape: false,
      initialFocusEl: () => false,
      finalFocusEl: () => (restoreEl instanceof HTMLElement ? restoreEl : null),
      onOpenChange(details) {
        if (!details.open) finish();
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

    const unregisterEscape = registerShortcut({
      id: "ui.formdialog.escape",
      bindings: [{ key: "Escape" }],
      layer: SHORTCUT_LAYERS.modal,
      allowInInput: true,
      handler: (ev) => {
        ev.preventDefault();
        finish();
      },
    });

    const focusTimer = setTimeout(() => {
      (opts.fields[0]?.input ?? submit).focus();
    }, 0);
    void focusTimer;
  });
}
