/*
 * Notification center store (naslo-2mq): a plain presentation mirror of
 * the delivery-record face, same discipline as store/session.ts — zustand
 * vanilla, framework-agnostic, data only. The fetch orchestration (poll
 * cadence, when the panel refreshes) lives in the panel component's
 * closures; this store never talks to the network itself.
 *
 * Honesty rules carried here:
 *  - a refused refresh KEEPS the last known records and unread count —
 *    a failed poll is never rendered as "zero notifications";
 *  - unread stays the SERVER's last number, never decremented locally in
 *    advance of the server's answer.
 */
import { createStore } from "zustand/vanilla";
import type { NotificationRecord } from "../api/notificationRecords.ts";

/** One decoded server refusal (ApiError.wire), kept verbatim for the §I.2
 * presentation (localized mapping + raw code/message/details folded in a
 * detail view). */
export interface WireRefusal {
  code: string;
  message: string;
  details?: Record<string, string>;
}

export interface NotificationsPage {
  notifications: NotificationRecord[];
  nextCursor?: string;
  complete: boolean;
}

export interface NotificationsState {
  /** Server's last known unread count (rows without read_at). Starts at 0
   * ONLY as the pre-first-poll render state — the badge stays hidden until
   * the first server answer, so a poll failure never masquerades as
   * "nothing unread". */
  unread: number;
  unreadKnown: boolean;
  records: NotificationRecord[];
  listComplete: boolean;
  nextCursor: string | null;
  /** Latest list refusal, verbatim; cleared on the next successful read. */
  refusal: WireRefusal | null;
  setUnread: (unread: number) => void;
  setRefusal: (refusal: WireRefusal | null) => void;
  setPage: (page: NotificationsPage) => void;
  /** Appends an older page (keyset "load more"); dedup by uid keeps the
   * newest row when a refresh raced the append. */
  appendPage: (page: NotificationsPage) => void;
  /** Clears the mirror (panel unmount / test isolation). The server's
   * records are the authority — the store only ever mirrors them. */
  reset: () => void;
}

export const notificationsStore = createStore<NotificationsState>((set) => ({
  unread: 0,
  unreadKnown: false,
  records: [],
  listComplete: true,
  nextCursor: null,
  refusal: null,
  setUnread: (unread) => set({ unread, unreadKnown: true }),
  setRefusal: (refusal) => set({ refusal }),
  setPage: (page) =>
    set({
      records: page.notifications,
      listComplete: page.complete,
      nextCursor: page.nextCursor ?? null,
      refusal: null,
    }),
  appendPage: (page) =>
    set((state) => {
      const seen = new Set(page.notifications.map((r) => r.uid));
      // Mirror order is newest → oldest: the loaded page is strictly
      // OLDER rows, so it lands after the rows already held.
      const merged = [...state.records.filter((r) => !seen.has(r.uid)), ...page.notifications];
      return {
        records: merged,
        listComplete: page.complete,
        nextCursor: page.nextCursor ?? null,
        refusal: null,
      };
    }),
  reset: () =>
    set({
      unread: 0,
      unreadKnown: false,
      records: [],
      listComplete: true,
      nextCursor: null,
      refusal: null,
    }),
}));
