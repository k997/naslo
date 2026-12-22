/*
 * Shell-panel mutual exclusion registry (naslo-3ec7; sunk here from
 * taskCenter.ts by naslo-bqag so every shell panel registers through the
 * ONE common mechanism): the shell panels hang off the SAME top-bar anchor
 * at the SAME z-index — the desktop task bar hosts the task center,
 * notification center and transfer entries side by side, and their panels
 * mount into the positioned desktop root on one overlay layer — so two
 * open panels would overlap. Only one may be open.
 *
 * Each mount registers its close path under a stable key; opening one
 * panel closes every OTHER registered panel. Cycle-free by construction:
 * this module imports NO panel component — taskCenter, notificationCenter
 * and transferPanel import it, never the reverse. Re-entrant-safe: a close
 * path runs setOpen(false), which never re-enters the registry.
 */
import * as popover from "@zag-js/popover";
import { normalizeProps, VanillaMachine, spreadProps } from "@zag-js/vanilla";

const shellPanelCloses = new Map<string, () => void>();
let shellPopoverSeq = 0;

/** Registers (close ≠ null) or unregisters (close = null) a shell panel's
 * close path under `key`. Called by mount/destroy so the registry never
 * holds a dead panel; a re-registration under a live key replaces the
 * close path (the old one is never called again). */
export function registerShellPanelClose(key: string, close: (() => void) | null): void {
  if (close === null) shellPanelCloses.delete(key);
  else shellPanelCloses.set(key, close);
}

/** Closes every registered shell panel except `self` (an opening panel's
 * one-way act; the closed panel does not close others back). */
export function closeOtherShellPanels(self: string): void {
  for (const [key, close] of shellPanelCloses) {
    if (key !== self) close();
  }
}

export interface ShellPopoverOptions {
  /** Stable shell-panel key shared with the mutual-exclusion registry. */
  key: string;
  /** Trigger and panel nodes whose ids and Zag props are owned by this mount. */
  trigger: HTMLElement;
  panel: HTMLElement;
  /** Optional id prefix when the registry key differs from its DOM name. */
  idPrefix?: string;
  /** Called when Zag reports an actual open-state transition. */
  onOpenChange: (open: boolean) => void;
}

export interface ShellPopoverHandles {
  /** Reflects the latest open state observed from the Zag machine. */
  readonly open: boolean;
  /** Requests a state change; opening queues all other panel closes first. */
  setOpen: (open: boolean) => void;
  /** Stops the machine and removes this panel's registry entry. */
  destroy: () => void;
}

/**
 * Mounts the shared Zag popover behavior for a shell panel. It owns unique
 * per-mount trigger/content/machine ids, mirrors machine changes into the
 * panel callback, overrides the trigger click for shell-panel exclusion,
 * and registers/unregisters the panel close path for its mount lifetime.
 */
export function mountShellPopover({
  key,
  trigger,
  panel,
  idPrefix = key,
  onOpenChange,
}: ShellPopoverOptions): ShellPopoverHandles {
  const panelN = ++shellPopoverSeq;
  const triggerId = `naslo-${idPrefix}-trigger-${panelN}`;
  const contentId = `naslo-${idPrefix}-content-${panelN}`;
  trigger.id = triggerId;
  panel.id = contentId;

  const machine = new VanillaMachine(popover.machine, {
    id: `naslo-${idPrefix}-${panelN}`,
    ids: { trigger: triggerId, content: contentId },
  });
  let api: ReturnType<typeof popover.connect>;
  let open = false;
  let destroyed = false;

  const setOpen = (next: boolean): void => {
    if (destroyed) return;
    if (next && !open) closeOtherShellPanels(key);
    api.setOpen(next);
  };

  const apply = (): void => {
    api = popover.connect(machine.service, normalizeProps);
    // Closing another shell panel must be queued before opening this one:
    // removing a lower dismissable layer can cascade-dismiss layers above
    // it. Keep this order at the trigger boundary as well as setOpen().
    const triggerProps = api.getTriggerProps();
    triggerProps["onClick"] = () => setOpen(!open);
    spreadProps(trigger, triggerProps);
    spreadProps(panel, api.getContentProps());
  };

  apply();
  machine.start();
  machine.subscribe(() => {
    apply();
    // Escape/outside dismissal and programmatic requests converge here.
    if (api.open !== open) {
      open = api.open;
      onOpenChange(open);
    }
  });

  registerShellPanelClose(key, () => {
    if (open) setOpen(false);
  });

  return {
    get open() {
      return open;
    },
    setOpen,
    destroy: () => {
      if (destroyed) return;
      destroyed = true;
      registerShellPanelClose(key, null);
      machine.stop();
    },
  };
}
