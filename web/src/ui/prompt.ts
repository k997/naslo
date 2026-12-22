/*
 * Single-field prompt dialog (naslo-l0be): the in-product replacement for
 * window.prompt — a modal over document.body resolving to the entered
 * string, or null when dismissed (Esc / Cancel / outside interaction).
 * Same mechanism and classes as ui/confirm.ts (Zag dialog machine, the
 * unified Escape shortcut, focus restore) so a prompt reads as the same
 * family as a confirm.
 */
import * as dialog from "@zag-js/dialog";
import { normalizeProps, VanillaMachine, spreadProps } from "@zag-js/vanilla";
import { t, type CatalogKey } from "../i18n.ts";
import { registerShortcut, SHORTCUT_LAYERS } from "../shortcuts/shortcuts.ts";
import "./confirm.css";

export interface PromptOptions {
  /** Title catalog key. */
  titleKey: CatalogKey;
  /** Body message; caller-composed text, rendered verbatim. */
  message?: string;
  /** Field label catalog key. */
  labelKey?: CatalogKey;
  placeholder?: string;
  initialValue?: string;
  inputType?: "text" | "password";
  /** Confirm button label key (default confirm.ok). */
  okKey?: CatalogKey;
}

export type PromptChoice =
  | { kind: "submit"; value: string }
  | { kind: "alternative" }
  | { kind: "cancel" };

let dialogSeq = 0;

/** Shows the prompt and resolves once: the entered string (verbatim —
 * trimming is the caller's decision) or null when dismissed. */
export function promptDialog(opts: PromptOptions): Promise<string | null> {
  return promptDialogChoice(opts).then((choice) =>
    choice.kind === "submit" ? choice.value : null,
  );
}

/** Shows a prompt with an explicit alternate action, used when a credential
 * can be supplied by a browser authenticator instead of typed input. */
export function promptDialogWithAlternative(
  opts: PromptOptions & { alternativeKey: CatalogKey },
): Promise<PromptChoice> {
  return promptDialogChoice(opts, opts.alternativeKey);
}

function promptDialogChoice(
  opts: PromptOptions,
  alternativeKey?: CatalogKey,
): Promise<PromptChoice> {
  return new Promise<PromptChoice>((resolve) => {
    let settled = false;

    const finish = (choice: PromptChoice): void => {
      if (settled) return;
      settled = true;
      unregisterEscape();
      machine.stop();
      overlay.remove();
      resolve(choice);
    };

    const n = ++dialogSeq;
    const contentId = `naslo-prompt-content-${n}`;
    const backdropId = `naslo-prompt-backdrop-${n}`;
    const restoreEl = document.activeElement;

    const overlay = document.createElement("div");
    overlay.className = "confirm-overlay";
    overlay.setAttribute("data-testid", "prompt-overlay");
    overlay.id = backdropId;

    const dialogEl = document.createElement("div");
    dialogEl.className = "confirm-dialog";
    dialogEl.setAttribute("data-testid", "prompt-dialog");
    dialogEl.id = contentId;

    const title = document.createElement("h2");
    title.className = "confirm-title";
    title.setAttribute("data-testid", "prompt-title");
    title.setAttribute("data-i18n", opts.titleKey);
    title.textContent = t(opts.titleKey);

    dialogEl.append(title);

    if (opts.message !== undefined && opts.message !== "") {
      const message = document.createElement("p");
      message.className = "confirm-message";
      message.setAttribute("data-testid", "prompt-message");
      message.textContent = opts.message;
      dialogEl.append(message);
    }

    const input = document.createElement("input");
    input.type = opts.inputType ?? "text";
    input.className = "confirm-input";
    input.setAttribute("data-testid", "prompt-input");
    input.setAttribute("autocomplete", "off");
    input.setAttribute("spellcheck", "false");
    if (opts.placeholder !== undefined) input.placeholder = opts.placeholder;
    if (opts.initialValue !== undefined) input.value = opts.initialValue;

    if (opts.labelKey !== undefined) {
      const label = document.createElement("label");
      label.className = "confirm-fieldlabel";
      label.setAttribute("data-testid", "prompt-label");
      label.setAttribute("data-i18n", opts.labelKey);
      label.textContent = t(opts.labelKey);
      label.append(input);
      dialogEl.append(label);
    } else {
      dialogEl.append(input);
    }

    const ok = document.createElement("button");
    ok.type = "button";
    ok.className = "confirm-ok";
    ok.setAttribute("data-testid", "prompt-ok");
    ok.setAttribute("data-i18n", opts.okKey ?? "confirm.ok");
    ok.textContent = t(opts.okKey ?? "confirm.ok");

    const cancel = document.createElement("button");
    cancel.type = "button";
    cancel.className = "confirm-cancel";
    cancel.setAttribute("data-testid", "prompt-cancel");
    cancel.setAttribute("data-i18n", "confirm.cancel");
    cancel.textContent = t("confirm.cancel");

    let alternative: HTMLButtonElement | null = null;
    if (alternativeKey !== undefined) {
      alternative = document.createElement("button");
      alternative.type = "button";
      alternative.className = "confirm-cancel";
      alternative.setAttribute("data-testid", "prompt-alternative");
      alternative.setAttribute("data-i18n", alternativeKey);
      alternative.textContent = t(alternativeKey);
    }

    const actions = document.createElement("div");
    actions.className = "confirm-actions";
    actions.append(cancel);
    if (alternative !== null) actions.append(alternative);
    actions.append(ok);
    dialogEl.append(actions);
    overlay.append(dialogEl);
    document.body.append(overlay);

    const submit = (): void => finish({ kind: "submit", value: input.value });

    const machine = new VanillaMachine(dialog.machine, {
      id: `naslo-prompt-${n}`,
      ids: { content: contentId, backdrop: backdropId },
      defaultOpen: true,
      "aria-label": t(opts.titleKey),
      closeOnEscape: false,
      initialFocusEl: () => false,
      finalFocusEl: () => (restoreEl instanceof HTMLElement ? restoreEl : null),
      onOpenChange(details) {
        if (!details.open) finish({ kind: "cancel" });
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
      id: "ui.prompt.escape",
      bindings: [{ key: "Escape" }],
      layer: SHORTCUT_LAYERS.modal,
      allowInInput: true,
      handler: (ev) => {
        ev.preventDefault();
        finish({ kind: "cancel" });
      },
    });

    ok.addEventListener("click", submit);
    cancel.addEventListener("click", () => finish({ kind: "cancel" }));
    alternative?.addEventListener("click", () => finish({ kind: "alternative" }));
    // Enter submits (the one behavior window.prompt had that a bare
    // two-button dialog lacks).
    input.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter") {
        ev.preventDefault();
        submit();
      }
    });

    const focusTimer = setTimeout(() => {
      input.focus();
      input.select();
    }, 0);
    void focusTimer;
  });
}
