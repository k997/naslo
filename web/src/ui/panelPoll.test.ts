/*
 * Shared panel-poll loop tests (naslo-tbi2): the loop mechanics are the
 * ONE implementation for the shell panels (taskCenter, notificationCenter)
 * and the mediaApp admin scan poll — same setTimeout chain, same
 * hidden-backoff, same visibilitychange refresh. The predicate parameter
 * (naslo-tbi2) lets a poller whose subject ENDS (a scan running → idle)
 * stop the chain; the shell panels pass () => true and are pinned through
 * taskCenter.test.ts / notificationCenter tests, not here.
 *
 * Cadence constants live in the caller modules; this file pins only the
 * loop mechanics and the predicate semantics. The in-flight-guard
 * describe (naslo-fqoo) moved here together with the module (shell/→ui/,
 * naslo-tbi2 rebase resolution): a tick body still pending makes any new
 * trigger a RESCHEDULE, never a concurrent second body.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountPanelPoll } from "./panelPoll.ts";

describe("panelPoll loop mechanics (naslo-tbi2)", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  function deferred<T>(): { promise: Promise<T>; resolve: (v: T) => void } {
    let resolve!: (v: T) => void;
    const promise = new Promise<T>((res) => {
      resolve = res;
    });
    return { promise, resolve };
  }

  it("re-reads the open state on every scheduling decision: open cadence while open, closed cadence while closed", async () => {
    let open = true;
    let ticks = 0;
    const poll = mountPanelPoll(() => open, {
      openMs: 5000,
      closedMs: 30000,
      hiddenBackoffFactor: 5,
      continueWhen: () => true,
      tick: async () => {
        ticks++;
      },
    });
    poll.scheduleTick();
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(1);
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(2);
    // The cadence is chosen at the scheduling decision RIGHT AFTER a
    // tick, so the flip below takes hold from the NEXT reschedule: the
    // tick already scheduled while open fires on the open cadence.
    open = false;
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(3); // scheduled before the flip → still open cadence
    await vi.advanceTimersByTimeAsync(25000); // 25s into the closed cadence
    expect(ticks).toBe(3);
    await vi.advanceTimersByTimeAsync(5000); // 30s total
    expect(ticks).toBe(4);
    poll.destroy();
  });

  it("hidden ticks skip their body and reschedule at the backed-off delay; re-visible refreshes immediately then resumes the cadence", async () => {
    let ticks = 0;
    const poll = mountPanelPoll(
      () => true,
      {
        openMs: 5000,
        closedMs: 5000,
        hiddenBackoffFactor: 5,
        continueWhen: () => true,
        tick: async () => {
          ticks++;
        },
      },
    );
    poll.scheduleTick();
    const hiddenSpy = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(0); // hidden tick skipped its body
    await vi.advanceTimersByTimeAsync(20000);
    expect(ticks).toBe(0); // still the backed-off pending tick (25s total)
    await vi.advanceTimersByTimeAsync(5000); // 25s elapsed → backed-off tick fires
    expect(ticks).toBe(0); // skipped again, rescheduled at 25s
    hiddenSpy.mockRestore();
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(ticks).toBe(1); // re-visible: immediate refresh
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(2); // visible cadence resumed
    poll.destroy();
  });

  it("destroy clears the pending timer and the visibilitychange listener", async () => {
    let ticks = 0;
    const poll = mountPanelPoll(
      () => true,
      {
        openMs: 5000,
        closedMs: 5000,
        hiddenBackoffFactor: 5,
        continueWhen: () => true,
        tick: async () => {
          ticks++;
        },
      },
    );
    poll.scheduleTick();
    poll.destroy();
    await vi.advanceTimersByTimeAsync(60000);
    expect(ticks).toBe(0);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(ticks).toBe(0);
  });

  it("continueWhen=false stops the chain: the pending tick does no work and does not reschedule", async () => {
    // The adminView shape: the subject is a scan that transitions
    // running → idle; polling must stop at the terminal observation, and
    // a later restart re-arms the loop.
    let running = true;
    let ticks = 0;
    const poll = mountPanelPoll(
      () => running,
      {
        openMs: 5000,
        closedMs: 5000,
        hiddenBackoffFactor: 5,
        continueWhen: () => running,
        tick: async () => {
          ticks++;
          running = false; // the scan reaches idle during this tick
        },
      },
    );
    poll.scheduleTick();
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(1);
    await vi.advanceTimersByTimeAsync(60000);
    expect(ticks).toBe(1); // no reschedule past the terminal tick
    // Restart (a new scan starts): scheduleTick re-arms the loop.
    running = true;
    poll.scheduleTick();
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(2);
    poll.destroy();
  });

  it("continueWhen read at the tick gate skips the body entirely (the disposed/ended poller fetches nothing)", async () => {
    let running = false;
    let bodyRan = false;
    const poll = mountPanelPoll(
      () => running,
      {
        openMs: 5000,
        closedMs: 5000,
        hiddenBackoffFactor: 5,
        continueWhen: () => running,
        tick: async () => {
          bodyRan = true;
        },
      },
    );
    // Re-visible with no running scan: the visibilitychange leg must NOT
    // fetch (current adminView: refresh only while the scan runs).
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(bodyRan).toBe(false);
    // A stray pending tick with the subject already ended: no body run,
    // no reschedule.
    poll.scheduleTick();
    await vi.advanceTimersByTimeAsync(60000);
    expect(bodyRan).toBe(false);
    poll.destroy();
  });

  it("an in-flight tick that outlives destroy() does not resurrect the loop when continueWhen turns false", async () => {
    let disposed = false;
    const gate = deferred<void>();
    let ticks = 0;
    const poll = mountPanelPoll(
      () => !disposed,
      {
        openMs: 5000,
        closedMs: 5000,
        hiddenBackoffFactor: 5,
        continueWhen: () => !disposed,
        tick: async () => {
          ticks++;
          await gate.promise;
        },
      },
    );
    poll.scheduleTick();
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(1);
    disposed = true; // teardown while the tick body is still in flight
    poll.destroy();
    gate.resolve();
    await vi.advanceTimersByTimeAsync(60000);
    expect(ticks).toBe(1); // no resurrection after teardown
  });

  it("exposes whether a tick is currently scheduled so adopters can avoid resetting a live cadence", async () => {
    let ticks = 0;
    const poll = mountPanelPoll(
      () => true,
      {
        openMs: 5000,
        closedMs: 5000,
        hiddenBackoffFactor: 5,
        continueWhen: () => true,
        tick: async () => {
          ticks++;
        },
      },
    );
    expect(poll.isScheduled()).toBe(false);
    poll.scheduleTick();
    expect(poll.isScheduled()).toBe(true);
    await vi.advanceTimersByTimeAsync(5000);
    expect(ticks).toBe(1);
    // The fired tick reschedules (continueWhen) — the schedule state is
    // live again once the tick settles.
    for (let i = 0; i < 12; i++) await Promise.resolve();
    expect(poll.isScheduled()).toBe(true);
    poll.destroy();
    expect(poll.isScheduled()).toBe(false);
  });
});

describe("panelPoll in-flight guard (naslo-fqoo)", () => {
  let destroy: (() => void) | null = null;

  beforeEach(() => {
    vi.useFakeTimers();
    vi.spyOn(document, "hidden", "get").mockReturnValue(false);
  });

  afterEach(() => {
    destroy?.();
    destroy = null;
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("two rapid visibilitychange events during a pending first tick start no second body (fetch count stays 1)", async () => {
    let tickCount = 0;
    const gate: { release?: () => void } = {};
    const handles = mountPanelPoll(
      () => false,
      {
        openMs: 1000,
        closedMs: 1000,
        hiddenBackoffFactor: 10,
        continueWhen: () => true,
        tick: () =>
          new Promise<void>((resolve) => {
            tickCount += 1;
            gate.release = resolve;
          }),
      },
    );
    destroy = () => handles.destroy();

    // The initial scheduled tick fires; its body is now PENDING.
    handles.scheduleTick();
    await vi.advanceTimersByTimeAsync(1000);
    expect(tickCount).toBe(1);

    // Two rapid visibilitychange events while the first body is still in
    // flight (slow network — the panel re-gains visibility twice): without
    // the guard each leg runs the body concurrently (3 bodies total).
    document.dispatchEvent(new Event("visibilitychange"));
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(tickCount).toBe(1);

    // The pending body settles: the loop resumes its cadence — exactly one
    // fresh body at the next cadence, no catch-up double.
    gate.release?.();
    await vi.advanceTimersByTimeAsync(0);
    expect(tickCount).toBe(1);
    await vi.advanceTimersByTimeAsync(1000);
    expect(tickCount).toBe(2);
  });

  it("a timer firing while a body is in flight reschedules instead of running a second body", async () => {
    let tickCount = 0;
    const gates: Array<() => void> = [];
    const handles = mountPanelPoll(
      () => false,
      {
        openMs: 1000,
        closedMs: 1000,
        hiddenBackoffFactor: 10,
        continueWhen: () => true,
        tick: () =>
          new Promise<void>((resolve) => {
            tickCount += 1;
            gates.push(resolve);
          }),
      },
    );
    destroy = () => handles.destroy();

    handles.scheduleTick();
    await vi.advanceTimersByTimeAsync(1000);
    expect(tickCount).toBe(1);
    // scheduleTick called while the body is in flight (open-state flip):
    // the new timer fires into the guard and must not double-run.
    handles.scheduleTick();
    await vi.advanceTimersByTimeAsync(1000);
    expect(tickCount).toBe(1);
    // The in-flight body settles; the loop stays alive and ticks again at
    // the next cadence.
    gates[0]?.();
    await vi.advanceTimersByTimeAsync(1000);
    expect(tickCount).toBe(2);
    gates[1]?.();
  });
});
