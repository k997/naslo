/*
 * Transfer guard pins (naslo-btdnk): the beforeunload confirm and the
 * Screen Wake Lock lifecycle around the ACTIVE transfer set — the unload
 * decision reads the store at EVENT time, the lock is held exactly while
 * transfers are queued/active, re-acquired on visible, released on drain,
 * and every lock failure degrades silently (courtesy, never authority).
 * All environment seams are injected fakes — no real window/navigator.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  activeTransferCount,
  installTransferGuard,
  isTransferActive,
  resetTransferGuardForTest,
  type TransferGuardDeps,
} from "./transferGuard.ts";
import { transferStore, type TransferRecord } from "./transferStore.ts";

interface FakeTarget {
  listeners: Map<string, Array<(ev: Event) => void>>;
  addEventListener: (type: string, listener: (ev: Event) => void) => void;
  removeEventListener: (type: string, listener: (ev: Event) => void) => void;
  emit: (type: string) => Event;
}

function fakeTarget(): FakeTarget {
  const listeners = new Map<string, Array<(ev: Event) => void>>();
  return {
    listeners,
    addEventListener: (type, listener) => {
      const list = listeners.get(type) ?? [];
      list.push(listener);
      listeners.set(type, list);
    },
    removeEventListener: (type, listener) => {
      const list = listeners.get(type) ?? [];
      const idx = list.indexOf(listener);
      if (idx !== -1) list.splice(idx, 1);
      if (list.length === 0) listeners.delete(type);
    },
    emit: (type) => {
      const ev = new Event(type, { cancelable: true });
      for (const listener of listeners.get(type) ?? []) listener(ev);
      return ev;
    },
  };
}

interface FakeWakeLock {
  readonly requests: number;
  readonly releases: number;
  failNext: boolean;
  /** Simulates the browser auto-releasing the sentinel on page hide. */
  setAutoReleased: (v: boolean) => void;
  toLock: () => NonNullable<TransferGuardDeps["wakeLock"]>;
}

function fakeWakeLock(): FakeWakeLock {
  const state = { requests: 0, releases: 0, failNext: false, autoReleased: false };
  return {
    get requests() {
      return state.requests;
    },
    get releases() {
      return state.releases;
    },
    set failNext(v: boolean) {
      state.failNext = v;
    },
    setAutoReleased: (v: boolean) => {
      state.autoReleased = v;
    },
    toLock: () => ({
      request: async () => {
        if (state.failNext) throw new DOMException("denied", "NotAllowedError");
        state.requests += 1;
        return {
          get released() {
            return state.autoReleased;
          },
          release: async () => {
            state.releases += 1;
          },
        };
      },
    }),
  };
}

function makeDeps(records: TransferRecord[]) {
  const listeners: Array<() => void> = [];
  let current = records;
  const store = {
    getState: () => ({ list: () => current }),
    subscribe: (listener: () => void) => {
      listeners.push(listener);
      return () => {
        const idx = listeners.indexOf(listener);
        if (idx !== -1) listeners.splice(idx, 1);
      };
    },
  };
  const target = fakeTarget();
  const lock = fakeWakeLock();
  let visibility: "visible" | "hidden" = "visible";
  const deps: TransferGuardDeps = {
    store,
    target,
    wakeLock: lock.toLock(),
    visibility: () => visibility,
  };
  return {
    deps,
    target,
    lock,
    setRecords(next: TransferRecord[]) {
      current = next;
      for (const listener of [...listeners]) listener();
    },
    setVisible(next: "visible" | "hidden") {
      visibility = next;
    },
  };
}

function record(state: TransferRecord["state"], kind: TransferRecord["kind"] = "upload"): TransferRecord {
  return {
    id: `t-${String(Math.random()).slice(2)}`,
    kind,
    rootId: "main",
    path: "a.txt",
    fileName: "a.txt",
    totalSize: 1,
    sent: 0,
    state,
  };
}

beforeEach(() => {
  resetTransferGuardForTest();
  transferStore.setState({ transfers: [] });
});

afterEach(() => {
  resetTransferGuardForTest();
  transferStore.setState({ transfers: [] });
  vi.restoreAllMocks();
});

describe("isTransferActive / activeTransferCount (pure)", () => {
  it("queued and active count; every terminal state does not", () => {
    expect(isTransferActive(record("queued"))).toBe(true);
    expect(isTransferActive(record("active"))).toBe(true);
    for (const state of ["committed", "uncertain", "failed", "aborted"] as const) {
      expect(isTransferActive(record(state))).toBe(false);
    }
    const records = [record("queued"), record("active"), record("committed"), record("failed")];
    expect(activeTransferCount(records)).toBe(2);
    expect(activeTransferCount([])).toBe(0);
  });
});

describe("beforeunload guard", () => {
  it("prevents unload while a transfer is active; the decision reads the store at EVENT time", () => {
    const env = makeDeps([]);
    installTransferGuard(env.deps);
    // No listeners armed with an empty set: a beforeunload passes through.
    expect(env.target.listeners.get("beforeunload")).toBeUndefined();

    env.setRecords([record("committed")]);
    // A terminal-only set arms nothing.
    expect(env.target.listeners.get("beforeunload")).toBeUndefined();

    env.setRecords([record("active")]);
    const ev = env.target.emit("beforeunload");
    expect(ev.defaultPrevented).toBe(true);

    // The transfer settles BEFORE the user actually leaves: no stale
    // confirm — the handler re-reads the store when the event fires.
    env.setRecords([record("committed")]);
    const ev2 = env.target.emit("beforeunload");
    expect(ev2.defaultPrevented).toBe(false);
  });

  it("downloads guard the page exactly like uploads", () => {
    const env = makeDeps([record("active", "download")]);
    installTransferGuard(env.deps);
    expect(env.target.emit("beforeunload").defaultPrevented).toBe(true);
  });

  it("an active set appearing AFTER install arms lazily; drain disarms", () => {
    const env = makeDeps([record("committed")]);
    installTransferGuard(env.deps);
    expect(env.target.listeners.get("beforeunload")).toBeUndefined();

    env.setRecords([record("queued"), record("active")]);
    expect(env.target.listeners.get("beforeunload")).toHaveLength(1);

    env.setRecords([record("aborted")]);
    expect(env.target.listeners.get("beforeunload")).toBeUndefined();
  });
});

describe("wake lock lifecycle", () => {
  it("requests on first activation, holds one lock, releases on drain", async () => {
    const env = makeDeps([record("active")]);
    installTransferGuard(env.deps);
    await vi.waitFor(() => expect(env.lock.requests).toBe(1));
    // Progress churn does not re-request (one sentinel held).
    env.setRecords([record("active")]);
    await new Promise((r) => setTimeout(r, 10));
    expect(env.lock.requests).toBe(1);

    env.setRecords([record("committed")]);
    await vi.waitFor(() => expect(env.lock.releases).toBe(1));
  });

  it("re-acquires on visibilitychange→visible after the browser's hide auto-release", async () => {
    const env = makeDeps([record("active")]);
    installTransferGuard(env.deps);
    await vi.waitFor(() => expect(env.lock.requests).toBe(1));

    // Hide: the engine auto-releases the sentinel (the `released` flag is
    // the engine's word); no re-acquire happens while hidden.
    env.setVisible("hidden");
    env.lock.setAutoReleased(true);
    env.target.emit("visibilitychange");
    await new Promise((r) => setTimeout(r, 10));
    expect(env.lock.requests).toBe(1);

    // Visible again: the released sentinel is dropped and re-acquired.
    env.setVisible("visible");
    env.target.emit("visibilitychange");
    await vi.waitFor(() => expect(env.lock.requests).toBe(2));

    // A still-held sentinel (no auto-release) is NOT re-requested.
    env.lock.setAutoReleased(false);
    env.target.emit("visibilitychange");
    await new Promise((r) => setTimeout(r, 10));
    expect(env.lock.requests).toBe(2);
  });

  it("a refused lock degrades silently — no throw, no error surface", async () => {
    const env = makeDeps([record("active")]);
    env.lock.failNext = true;
    expect(() => installTransferGuard(env.deps)).not.toThrow();
    await new Promise((r) => setTimeout(r, 10));
    expect(env.lock.requests).toBe(0); // the request itself threw pre-count
    // The beforeunload guard still stands.
    expect(env.target.emit("beforeunload").defaultPrevented).toBe(true);
  });

  it("an engine without the API is a plain no-op", () => {
    const env = makeDeps([record("active")]);
    installTransferGuard({ ...env.deps, wakeLock: null });
    expect(env.target.emit("beforeunload").defaultPrevented).toBe(true);
  });

  it("a request that settles after the drain releases immediately (stale sentinel)", async () => {
    const env = makeDeps([]);
    installTransferGuard(env.deps);
    env.setRecords([record("active")]);
    // The drain lands while the request is still in flight (microtask
    // race): the sentinel settles onto an empty queue and lets go at
    // once — nothing is held.
    env.setRecords([record("failed")]);
    await vi.waitFor(() => expect(env.lock.requests).toBe(1));
    await vi.waitFor(() => expect(env.lock.releases).toBe(1));
  });
});

describe("install semantics", () => {
  it("is an idempotent singleton; reset full-dismounts", () => {
    const env = makeDeps([record("active")]);
    const unbind = installTransferGuard(env.deps);
    installTransferGuard(env.deps);
    installTransferGuard(env.deps);
    // One subscription, one listener set.
    expect(env.target.listeners.get("beforeunload")).toHaveLength(1);

    unbind();
    expect(env.target.listeners.get("beforeunload")).toBeUndefined();
    // After a dismount a fresh install works.
    const unbind2 = installTransferGuard(env.deps);
    expect(env.target.listeners.get("beforeunload")).toHaveLength(1);
    unbind2();
  });
});
