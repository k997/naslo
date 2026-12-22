/*
 * Session capability snapshot (naslo-rpjx Phase 3): the server-projected
 * module list from GET /api/v1/capabilities (api/capabilities.ts), pulled
 * once per established session — the same boot-probe moment the router
 * records the role fact (naslo-8rqx).
 *
 * Fail-closed discipline (§5): a 404 (a deployment without the
 * endpoint), any typed refusal, or a transport failure folds to an
 * EMPTY module map
 * — every consumer treats a missing module row as absent (the manager
 * entry never shows, the manager chunk never loads). Absence is honest;
 * a guessed list is not. `loaded` distinguishes "the read completed"
 * (even into the fail-closed empty shape) from "not yet read".
 *
 * The axes decide PRESENTATION only (launcher visibility, dynamic load of
 * the manager UI chunk). Authorization stays on the server — the UI is
 * never the security boundary (architecture.md §11.1 visibility leg).
 */
import { createStore } from "zustand/vanilla";
import { getCapabilities, type CapabilityModule } from "../api/capabilities.ts";

export interface CapabilitiesState {
  /** Module rows keyed by id; {} until a read completes (fail-closed). */
  modules: Record<string, CapabilityModule>;
  /** True once a read completed (success OR fail-closed failure). */
  loaded: boolean;
  /** Reads the face once per call; concurrent callers share one flight. */
  refresh: () => Promise<void>;
  /** Test helper: restore the never-read state. */
  reset: () => void;
}

/** One module row viewed fail-closed: absent rows answer an all-false
 * row (the shape mirrors the wire row; no undefined branch at consumers). */
export function moduleAxes(
  state: Pick<CapabilitiesState, "modules">,
  id: string,
): CapabilityModule {
  return state.modules[id] ?? { id, installed: false, enabled: false, available: false, permitted: false };
}

export const capabilitiesStore = createStore<CapabilitiesState>((set) => {
  let inflight: Promise<void> | null = null;
  return {
    modules: {},
    loaded: false,
    refresh: () => {
      if (inflight !== null) return inflight;
      inflight = (async () => {
        try {
          const res = await getCapabilities();
          const modules: Record<string, CapabilityModule> = {};
          for (const row of res.modules) modules[row.id] = row;
          set({ modules, loaded: true });
        } catch {
          // 404 (older binary without the endpoint) or any refusal:
          // the fail-closed empty map — absence, never a guess.
          set({ modules: {}, loaded: true });
        } finally {
          inflight = null;
        }
      })();
      return inflight;
    },
    reset: () => set({ modules: {}, loaded: false }),
  };
});

/** The manager module's axes, fail-closed for an absent row. */
export function managerAxes(state: Pick<CapabilitiesState, "modules">): CapabilityModule {
  return moduleAxes(state, "manager");
}
