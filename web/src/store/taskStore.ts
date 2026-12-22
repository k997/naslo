/*
 * Task center store (naslo-v7e): a plain presentation mirror of the
 * operation read face, same discipline as store/session.ts — zustand
 * vanilla, framework-agnostic, data only. The fetch orchestration (poll
 * cadence, panel open/close) lives in the panel component's closures; this
 * store never talks to the network itself.
 *
 * Honesty rules carried here:
 *  - a refused refresh KEEPS the last known rows — a failed poll is never
 *    rendered as "no tasks";
 *  - a cancel ANSWER replaces its row verbatim (a still-running answer
 *    stays running — the terminal state settles via the server's own
 *    observation, never a local upgrade).
 */
import { createStore } from "zustand/vanilla";
import type { OperationView } from "../api/operations.ts";

/** One decoded server refusal (ApiError.wire), kept verbatim for the §I.2
 * presentation (localized mapping + raw code/message/details folded in a
 * detail view). */
export interface WireRefusal {
  code: string;
  message: string;
  details?: Record<string, string>;
}

export interface OperationsPage {
  operations: OperationView[];
  nextCursor?: string;
  complete: boolean;
}

export interface TaskCenterState {
  operations: OperationView[];
  listComplete: boolean;
  nextCursor: string | null;
  /** Latest list refusal, verbatim; cleared on the next successful read. */
  refusal: WireRefusal | null;
  setPage: (page: OperationsPage) => void;
  /** Appends an older page (keyset "load more"); dedup by uid keeps the
   * row when a refresh raced the append. */
  appendPage: (page: OperationsPage) => void;
  /** Replaces one row (uid-keyed) — the cancel endpoint's answer lands
   * here verbatim; adds it when absent. */
  patchOperation: (op: OperationView) => void;
  setRefusal: (refusal: WireRefusal | null) => void;
  /** Clears the mirror (panel unmount / test isolation). */
  reset: () => void;
}

export const taskStore = createStore<TaskCenterState>((set) => ({
  operations: [],
  listComplete: true,
  nextCursor: null,
  refusal: null,
  setPage: (page) =>
    set({
      operations: page.operations,
      listComplete: page.complete,
      nextCursor: page.nextCursor ?? null,
      refusal: null,
    }),
  appendPage: (page) =>
    set((state) => {
      const seen = new Set(page.operations.map((op) => op.uid));
      const merged = [...state.operations.filter((op) => !seen.has(op.uid)), ...page.operations];
      return {
        operations: merged,
        listComplete: page.complete,
        nextCursor: page.nextCursor ?? null,
        refusal: null,
      };
    }),
  patchOperation: (op) =>
    set((state) => {
      const idx = state.operations.findIndex((row) => row.uid === op.uid);
      if (idx < 0) return { operations: [op, ...state.operations] };
      const operations = [...state.operations];
      operations[idx] = op;
      return { operations };
    }),
  setRefusal: (refusal) => set({ refusal }),
  reset: () =>
    set({
      operations: [],
      listComplete: true,
      nextCursor: null,
      refusal: null,
    }),
}));
