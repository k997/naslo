/*
 * Shared panel-poll loop (naslo-j0vu; sunk here from taskCenter.ts and
 * notificationCenter.ts; naslo-tbi2 moved it from shell/ to ui/ so apps
 * can adopt it without importing shell/, and added the continueWhen
 * predicate): every adopter carried the same setTimeout chain — one
 * timer, a cadence re-read from the LIVE open state on every scheduling
 * decision, a backoff multiplier while document.hidden (the pending tick
 * skips its work and reschedules at the backed-off delay), and a
 * visibilitychange leg that refreshes immediately on re-visible.
 *
 * The parameterization is exactly what the adopters share — {open
 * cadence, closed cadence, tick body} plus the hidden-backoff multiplier
 * and the continueWhen predicate — nothing more (no new capability). A
 * panel whose cadence does not distinguish open from closed passes the
 * same value for both (the notification center does). Cadence constants
 * stay in the adopter modules verbatim (exported there for the cadence
 * tests); this module owns only the loop mechanics.
 *
 * continueWhen is read live at every continuation point — the head of a
 * fired tick (a poller whose subject ENDS, like the mediaApp admin scan
 * poll, runs no body past the terminal observation and does not
 * reschedule), the reschedule tail, and the visibilitychange leg (no
 * refresh when there is nothing left to poll). Panels that poll for the
 * lifetime of the view pass () => true (both shell panels do).
 */

export interface PanelPollOptions {
  /** Cadence while the panel is OPEN (ms). */
  readonly openMs: number;
  /** Cadence while the panel is CLOSED (ms). */
  readonly closedMs: number;
  /** Multiplier applied to the cadence while document.hidden. */
  readonly hiddenBackoffFactor: number;
  /** Whether the loop continues: read live before every tick body, after
   * it (reschedule), and on re-visible. False stops the chain — a later
   * scheduleTick() re-arms it. */
  readonly continueWhen: () => boolean;
  /** The tick body: the reads ONE tick performs. Runs only while the
   * document is visible and continueWhen() holds; the loop reschedules
   * after it settles. */
  readonly tick: () => Promise<void>;
}

export interface PanelPollHandles {
  /** (Re)schedules the next tick at the cadence for the CURRENT open
   * state — a pending timer must not outlive the state it was scheduled
   * for. Call on every open-state flip and after the initial refresh. */
  scheduleTick: () => void;
  /** Whether a tick is currently pending. Adopters whose subject can be
   * refreshed out-of-band guard against resetting a live cadence with it
   * (scheduleTick clears + reschedules). */
  isScheduled: () => boolean;
  /** Stops scheduling WITHOUT tearing down: clears the pending timer,
   * keeps the visibilitychange listener (the subject may restart). */
  stop: () => void;
  /** Clears the pending timer and the visibilitychange listener. */
  destroy: () => void;
}

/**
 * Mounts the shared polling loop for one panel. `isOpen` is read at
 * every scheduling decision, so the cadence always follows the live open
 * state; the tick body decides WHAT one visible tick reads.
 */
export function mountPanelPoll(
  isOpen: () => boolean,
  opts: PanelPollOptions,
): PanelPollHandles {
  let timer: ReturnType<typeof setTimeout> | null = null;
  /** naslo-fqoo (ported here with the shell/→ui/ move, naslo-tbi2): true
   * while a tick body is in flight. Every trigger (timer fire,
   * visibilitychange) lands in tick(); an in-flight one turns the trigger
   * into a bare reschedule — the reads are idempotent but a concurrent
   * duplicate is wasted requests (rapid tab switching used to stack
   * them). */
  let inFlight = false;

  function currentDelay(baseMs: number): number {
    return typeof document !== "undefined" && document.hidden
      ? baseMs * opts.hiddenBackoffFactor
      : baseMs;
  }

  function scheduleTick(): void {
    if (timer !== null) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      void tick();
    }, currentDelay(isOpen() ? opts.openMs : opts.closedMs));
  }

  async function tick(): Promise<void> {
    // The subject ended (or the view is disposed): no body, no
    // reschedule — scheduleTick() re-arms if it restarts.
    if (!opts.continueWhen()) return;
    // naslo-fqoo in-flight guard: a still-running body makes this trigger
    // a reschedule only. Each reschedule is a full cadence away, so there
    // is no spin; the completing body's own continuation lands last.
    if (inFlight) {
      scheduleTick();
      return;
    }
    // Backoff = no fetches while hidden (the pending tick skips its work
    // and reschedules at the backed-off delay); visibilitychange fires
    // the immediate refresh on return. An explicit open still fetches —
    // opening the panel IS the user's request.
    if (!document.hidden) {
      inFlight = true;
      try {
        await opts.tick();
      } finally {
        inFlight = false;
      }
    }
    if (opts.continueWhen()) scheduleTick();
  }

  const onVisibilityChange = (): void => {
    if (document.hidden) return;
    // Back to visible with the subject still live: refresh immediately,
    // then resume the cadence.
    if (!opts.continueWhen()) return;
    void tick();
  };
  document.addEventListener("visibilitychange", onVisibilityChange);

  return {
    scheduleTick,
    isScheduled: () => timer !== null,
    stop: () => {
      if (timer !== null) clearTimeout(timer);
      timer = null;
    },
    destroy: () => {
      if (timer !== null) clearTimeout(timer);
      timer = null;
      document.removeEventListener("visibilitychange", onVisibilityChange);
    },
  };
}
