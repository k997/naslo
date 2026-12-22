/*
 * Shell-panel mutual exclusion registry tests (naslo-3ec7, sunk to this
 * module by naslo-bqag): the registry is the ONE mechanism through which
 * the task center, notification center and transfer panel stay mutually
 * exclusive on the shared top-bar anchor. The panel-level behavior is
 * pinned in taskCenter.test.ts; these tests pin the registry's own
 * contract (exclude-self, unregister, re-registration replaces).
 */
import { describe, expect, it, vi } from "vitest";
import { closeOtherShellPanels, registerShellPanelClose } from "./shellPanels.ts";

describe("shell-panel mutual exclusion registry", () => {
  it("closeOtherShellPanels closes every OTHER registered panel, never self", () => {
    const a = vi.fn();
    const b = vi.fn();
    const c = vi.fn();
    registerShellPanelClose("a", a);
    registerShellPanelClose("b", b);
    registerShellPanelClose("c", c);
    closeOtherShellPanels("b");
    expect(a).toHaveBeenCalledTimes(1);
    expect(b).not.toHaveBeenCalled();
    expect(c).toHaveBeenCalledTimes(1);
    registerShellPanelClose("a", null);
    registerShellPanelClose("b", null);
    registerShellPanelClose("c", null);
  });

  it("register(key, null) unregisters: a destroyed panel's close path never runs again", () => {
    const close = vi.fn();
    registerShellPanelClose("ephemeral", close);
    registerShellPanelClose("ephemeral", null);
    closeOtherShellPanels("unrelated");
    expect(close).not.toHaveBeenCalled();
  });

  it("a re-registration under a live key replaces the close path (the old one never runs)", () => {
    const stale = vi.fn();
    const fresh = vi.fn();
    registerShellPanelClose("replaced", stale);
    registerShellPanelClose("replaced", fresh);
    closeOtherShellPanels("other");
    expect(stale).not.toHaveBeenCalled();
    expect(fresh).toHaveBeenCalledTimes(1);
    registerShellPanelClose("replaced", null);
    closeOtherShellPanels("other");
    expect(fresh).toHaveBeenCalledTimes(1);
  });
});
