/*
 * Manager UI loader (naslo-rpjx Phase 3, single-build ruling): the
 * capability-gated seam over which the management plane's lazy chunk
 * enters the shell. ONE build, ONE dist: the manager module lives at
 * web/src/apps/managerApp/, and this loader reaches it through a
 * build-time dynamic import of the registration entry
 * (apps/managerApp/register.ts) — Vite emits that module graph as lazy
 * chunks of the same dist. Core-only sessions (and ordinary users, in
 * every deployment) never fetch those chunks: the import executes only
 * after GET /api/v1/capabilities reports the manager module installed &&
 * permitted && available AND the session's server-projected role is
 * ADMIN.
 *
 * Failure paths stay honest (no white screens, no invented state):
 *   - manager installed+permitted but available=false → phase
 *     "unavailable": manager entries stay hidden (the capability axis in
 *     apps/registry.ts listVisibleApps prunes them), the top bar shows a
 *     persistent notice (mountManagerStatus) — content apps unaffected;
 *   - dynamic import fails/times out → phase "failed": same notice with
 *     the load-failure copy; a mid-session retry is NOT automatic (the
 *     axes ARE re-read mid-session — the task center's tick, naslo-lgrh
 *     — but the phase machine moves at most once per session; the loader
 *     re-runs only on a fresh desktop mount).
 */
import { t, languageStore, type CatalogKey } from "../i18n.ts";
import { capabilitiesStore, managerAxes } from "../store/capabilities.ts";
import { sessionStore } from "../store/session.ts";
import { el } from "../ui/dom.ts";
import { createStore } from "zustand/vanilla";
import "../styles/managerStatus.css";

/** Load budget for the manager chunk: same-origin static asset; the
 * bound only catches a hung connection, it is not a product timeout.
 * Sized against the e2e evidence of scheduler long-tails on loaded
 * hosts (playwright.config.ts naslo-j95q: CDP round-trips observed at
 * 13-38s) — the import itself is local and fast; the budget only has to
 * outlive the noise, not race it. */
const MANAGER_LOAD_TIMEOUT_MS = 60_000;

/** The manager-UI load state machine (mountManagerStatus renders the
 * non-idle failure shapes; "loaded" renders nothing). A zustand vanilla
 * store like the shell's other facts — the phase moves at most once per
 * session (ensureManagerUI is idempotent) and the chip subscribes. */
export type ManagerUIPhase = "idle" | "loaded" | "unavailable" | "failed" | "skipped";

export interface ManagerUIState {
  phase: ManagerUIPhase;
  /** Test helper: rewind the machine (isolated cycles). */
  reset: () => void;
}

export const managerUIStore = createStore<ManagerUIState>((set) => ({
  phase: "idle",
  reset: () => set({ phase: "idle" }),
}));

/** The session's manager-UI load phase. */
export function managerUIPhase(): ManagerUIPhase {
  return managerUIStore.getState().phase;
}

/** Loads the manager module when — and only when — the deployment
 * reports the manager module usable by THIS principal. Idempotent: the
 * first call decides the session's phase; a later desktop mount (F5
 * aside, this is once per login) never re-imports. */
export async function ensureManagerUI(): Promise<void> {
  if (managerUIStore.getState().phase !== "idle") return;
  // Ordinary users never load the manager chunk (§5): the capability
  // axes gate first, the role fact second — both must hold.
  const role = sessionStore.getState().role;
  if (role !== "ADMIN") {
    managerUIStore.setState({ phase: "skipped" });
    return;
  }
  await capabilitiesStore.getState().refresh();
  if (managerUIStore.getState().phase !== "idle") return;
  const axes = managerAxes(capabilitiesStore.getState());
  if (!axes.installed || !axes.permitted) {
    managerUIStore.setState({ phase: "skipped" });
    return;
  }
  if (!axes.available) {
    managerUIStore.setState({ phase: "unavailable" });
    return;
  }
  try {
    await importWithTimeout(
      () => import("../apps/managerApp/register.ts"),
      MANAGER_LOAD_TIMEOUT_MS,
    );
    // Registration happened inside the chunk (register.ts).
    managerUIStore.setState({ phase: "loaded" });
  } catch {
    managerUIStore.setState({ phase: "failed" });
  }
}

/** Dynamic import with a hung-connection bound. The literal module path
 * is what makes Vite split the manager graph into a lazy chunk of the
 * single build — keep it a static specifier (no computed URLs). */
async function importWithTimeout(load: () => Promise<unknown>, ms: number): Promise<void> {
  await Promise.race([
    load(),
    new Promise<void>((_, reject) => {
      setTimeout(() => reject(new Error(`manager chunk load exceeded ${String(ms)}ms`)), ms);
    }),
  ]);
}

/** Top-bar status notice (naslo-rpjx §5 failure paths): a persistent,
 * non-modal chip an ADMIN sees when the manager plane is installed but
 * not answering ("unavailable") or its chunk failed to load ("failed").
 * Every other phase renders nothing — content apps are unaffected and
 * carry no manager vocabulary. */
export interface ManagerStatusHandle {
  destroy: () => void;
}

export function mountManagerStatus(topBar: HTMLElement): ManagerStatusHandle {
  const root = el("div", { class: "manager-status", "data-testid": "manager-status" });
  let shownPhase: ManagerUIPhase | null = null;

  function sync(): void {
    const phase = managerUIStore.getState().phase;
    if (phase === shownPhase) return;
    shownPhase = phase;
    if (phase !== "unavailable" && phase !== "failed") {
      root.replaceChildren();
      root.hidden = true;
      return;
    }
    root.hidden = false;
    const key: CatalogKey = phase === "unavailable" ? "manager.status.unavailable" : "manager.status.loadFailed";
    root.replaceChildren(el("span", {
      class: "manager-status-text",
      "data-testid": "manager-status-notice",
      "data-i18n": key,
      role: "status",
    }, t(key)));
  }

  sync();
  topBar.append(root);
  const unsubPhase = managerUIStore.subscribe(() => sync());
  const unsubLocale = languageStore.subscribe(() => sync());
  return {
    destroy: () => {
      unsubPhase();
      unsubLocale();
      root.remove();
    },
  };
}
