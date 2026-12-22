/*
 * Transfer page-life guard (naslo-btdnk): while transfers are ACTIVE, the
 * page defends the session against accidental loss —
 *   - beforeunload confirmation: closing/reloading the tab with active
 *     transfers asks the browser's standard confirm (preventDefault +
 *     returnValue — the only mechanism the unload lifecycle allows);
 *   - Screen Wake Lock ("screen"): a dimmed/slept screen kills long
 *     uploads on battery devices. Held while ANY transfer is
 *     queued/active, re-acquired on visibilitychange→visible (the browser
 *     auto-releases the lock when the page hides — that release is not
 *     ours to fight), released when the queue drains.
 *
 * Wire honesty: the guard READS the store at event time (the beforeunload
 * decision re-reads transferStore — a transfer that finished between the
 * last store change and the unload never shows a stale confirm, and a
 * transfer that started after the last render still guards). Every Wake
 * Lock touch is try/catch-wrapped: the API is Chromium-only and can
 * refuse per-policy — an absent/refused lock degrades to the plain
 * beforeunload guard, never an error surface (a courtesy like the
 * localStorage persistence, never an authority).
 *
 * Installed once from ensureTransferPanelMounted (module singleton) — the
 * panel is the global transfer face, and transfers outlive their windows.
 */

import { transferStore, type TransferRecord, type TransferStatus } from "./transferStore.ts";

/** The ACTIVE transfer vocabulary: queued or in-flight, any kind (a
 * running download deserves the same protection as an upload). */
export function isTransferActive(record: TransferRecord): boolean {
  const state: TransferStatus = record.state;
  return state === "queued" || state === "active";
}

export function activeTransferCount(records: readonly TransferRecord[]): number {
  return records.filter(isTransferActive).length;
}

/* --- environment seams (jsdom injects fakes; production uses the real
 * window/navigator) ------------------------------------------------------- */

export interface WakeLockSentinelLike {
  /** The engine's word on whether the sentinel was auto-released (a page
   * hide releases the lock; the flag tells a refresh apart from a hold). */
  readonly released: boolean;
  release: () => Promise<void>;
}

export interface WakeLockLike {
  /** The "screen" lock request; undefined on engines without the API. */
  request?: (type: "screen") => Promise<WakeLockSentinelLike>;
}

export interface TransferGuardDeps {
  store: {
    getState: () => { list: () => TransferRecord[] };
    subscribe: (listener: () => void) => () => void;
  };
  /** The EventTarget that carries beforeunload/visibilitychange. */
  target: {
    addEventListener: (type: string, listener: (ev: Event) => void) => void;
    removeEventListener: (type: string, listener: (ev: Event) => void) => void;
  };
  wakeLock: WakeLockLike | null;
  visibility: () => "visible" | "hidden" | "prerender" | "unloaded";
}

function defaultDeps(): TransferGuardDeps {
  const nav = navigator as Navigator & { wakeLock?: WakeLockLike };
  return {
    store: transferStore,
    target: window,
    wakeLock: typeof nav.wakeLock?.request === "function" ? nav.wakeLock : null,
    visibility: () => document.visibilityState,
  };
}

/* --- module-singleton state ----------------------------------------------- */

let installed = false;
let unbindStore: (() => void) | null = null;
let guardArmed = false;
let visibilityArmed = false;
let lockSentinel: WakeLockSentinelLike | null = null;
let lockRequestInFlight = false;
let deps: TransferGuardDeps | null = null;

/** Event handlers kept by reference so the disarm path removes the same
 * functions it added. */
const onBeforeUnload = (ev: Event): void => {
  // EVENT-TIME store read: the decision is made from the current records,
  // never from the last subscription tick (写后必观察 — the guard's own
  // evidence must be fresh at the moment it claims to speak).
  if (activeTransferCount(deps!.store.getState().list()) === 0) return;
  ev.preventDefault();
  // Legacy engines read the returnValue string; modern browsers show
  // their own generic confirm either way. Setting it on a modern engine
  // is harmless; omitting it on a legacy one loses the guard.
  (ev as BeforeUnloadEvent).returnValue = "";
};

const onVisibilityChange = (): void => {
  if (deps!.visibility() !== "visible") return; // hide auto-released the lock
  if (activeTransferCount(deps!.store.getState().list()) > 0) void refreshLock();
};

/** Visible again with active transfers: keep a still-held sentinel; drop
 * one the browser auto-released during the hide (its `released` flag is
 * the engine's word) and re-acquire. */
async function refreshLock(): Promise<void> {
  const sentinel = lockSentinel;
  if (sentinel !== null) {
    if (!sentinel.released) return; // still held — nothing to refresh
    lockSentinel = null;
  }
  await requestLock();
}

/** One screen-lock request in flight at a time; every failure degrades
 * to the beforeunload-only guard (no error surface — see header). */
async function requestLock(): Promise<void> {
  if (lockSentinel !== null || lockRequestInFlight) return;
  const source = deps!.wakeLock;
  if (source === null || typeof source.request !== "function") return;
  lockRequestInFlight = true;
  try {
    const sentinel = await source.request("screen");
    // A drain may have happened while the request flew: settle to what
    // the store says NOW, not to what it said at request time.
    if (activeTransferCount(deps!.store.getState().list()) === 0) {
      await sentinel.release().catch(() => {});
      return;
    }
    lockSentinel = sentinel;
  } catch {
    // Refused (permissions policy, battery saver, unsupported): honest
    // degradation — the beforeunload guard still stands.
  } finally {
    lockRequestInFlight = false;
  }
}

async function releaseLock(): Promise<void> {
  const sentinel = lockSentinel;
  lockSentinel = null;
  if (sentinel === undefined || sentinel === null) return;
  try {
    await sentinel.release();
  } catch {
    // Already released (a hide auto-release racing the drain): nothing
    // to say — the lock state is what it is, and no surface pretends it.
  }
}

/** Recomputes the guard posture from the CURRENT records: arm/disarm the
 * unload confirm, hold/release the wake lock. */
function syncGuard(): void {
  const active = activeTransferCount(deps!.store.getState().list()) > 0;
  if (active && !guardArmed) {
    deps!.target.addEventListener("beforeunload", onBeforeUnload);
    guardArmed = true;
  } else if (!active && guardArmed) {
    deps!.target.removeEventListener("beforeunload", onBeforeUnload);
    guardArmed = false;
  }
  if (active && !visibilityArmed) {
    deps!.target.addEventListener("visibilitychange", onVisibilityChange);
    visibilityArmed = true;
  } else if (!active && visibilityArmed) {
    deps!.target.removeEventListener("visibilitychange", onVisibilityChange);
    visibilityArmed = false;
  }
  if (active) void requestLock();
  else void releaseLock();
}

/** Installs the guard (idempotent module singleton). Returns its own
 * dismount for completeness — production keeps it for the page's life. */
export function installTransferGuard(overrides?: Partial<TransferGuardDeps>): () => void {
  if (installed) return () => undefined;
  deps = { ...defaultDeps(), ...(overrides ?? {}) };
  installed = true;
  syncGuard();
  unbindStore = deps.store.subscribe(syncGuard);
  return () => {
    uninstallTransferGuard();
  };
}

function uninstallTransferGuard(): void {
  if (!installed) return;
  unbindStore?.();
  unbindStore = null;
  if (guardArmed) deps!.target.removeEventListener("beforeunload", onBeforeUnload);
  if (visibilityArmed) deps!.target.removeEventListener("visibilitychange", onVisibilityChange);
  guardArmed = false;
  visibilityArmed = false;
  void releaseLock();
  installed = false;
  deps = null;
}

/** Test isolation: full dismount. */
export function resetTransferGuardForTest(): void {
  uninstallTransferGuard();
}
