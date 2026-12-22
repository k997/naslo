/*
 * Shell-level notification center (naslo-2mq, qna/06 Q42/Q48 +
 * architecture.md §11.3): the ONE unified inbox for persistent
 * notifications — icon + server unread badge on the desktop top bar, a
 * panel with the record list, severity presentation, and the read act.
 * NOT a system tray; notifications NEVER mix with operations (the task
 * center is the separate surface for those — 通知/任务严格分家).
 *
 * Wire contract (api/notificationRecords.ts over internal/api/notify.go):
 * list (state/severity passthrough + keyset cursor), unread-count
 * (read_at-absent rows), mark-read (idempotent per-row POST), requeue
 * (naslo-bw2s3: the admin-only redelivery POST for FAILED/EXPIRED rows).
 * There is no bulk endpoint — "mark all read" composes the single-row
 * idempotent verb over the unread rows this mirror knows, then re-reads
 * the server's answer as the authority.
 *
 * Freshness (naslo-sitv): `notify.changed` arrival hints arrive over SSE
 * (api/sse.ts — one EventSource per mount on the shared events URL,
 * established at mount, closed on destroy). The hint payload is ALWAYS {}
 * (§11.3 keeps notification text off the SSE face), so an arrival is an
 * INVALIDATION: re-read the unread-count — the list too while the panel
 * is open — never merge payload data; the hub's terminal `resync` frame
 * (the stream was cut: re-read state) lands on the same path. Polling
 * stays as the FALLBACK for SSE-less environments and missed frames:
 * unread-count every 30s, the list on panel open and alongside each
 * unread tick while open, ×5 backoff while document.hidden (the
 * visibility listener refreshes immediately on re-visible).
 *
 * Presentation discipline:
 *  - severity/delivery-state are FROZEN vocabularies (§I.3): known words
 *    get localized labels, any other wire word renders verbatim — no
 *    masking; read/unread is the SEPARATE readAt fact.
 *  - refusals render per qna/07 §I.2 — localized message by stable code,
 *    raw code/message/details folded into a "view details" region, unknown
 *    codes shown verbatim; a refused refresh keeps the last known rows
 *    and badge (a failed poll is never "zero notifications").
 *  - every stable node carries a data-testid; assertions never bind copy.
 */
import "../styles/shellpanels.css";
import "../styles/notifpanel.css";
import { el } from "../ui/dom.ts";
import { languageStore, t, type CatalogKey } from "../i18n.ts";
import { isApiError } from "../api/client.ts";
import {
  NOTIFICATION_DELIVERY_STATES,
  NOTIFICATION_REQUEUEABLE_STATES,
  NOTIFICATION_SEVERITIES,
  getUnreadNotificationCount,
  listNotificationRecords,
  markNotificationRead,
  requeueNotification,
  type NotificationRecord,
} from "../api/notificationRecords.ts";
import { notificationsStore, type WireRefusal } from "../store/notificationsStore.ts";
// The requeue act is admin-only on the wire (notify.go:185 g.admin); the
// button follows the session's server-projected role fact — "" and "USER"
// stay non-admin (fail-closed, session.ts discipline). The backend
// re-gates every POST regardless of what the UI showed.
import { sessionStore } from "../store/session.ts";
// notify.changed arrival hints (naslo-sitv): the shared SSE client owns
// the wire (one EventSource per subscriber on GET /api/v1/events); this
// component only decides what an arrival MEANS (a re-read, never a merge).
import { subscribeNotificationsChanged, type EventSourceFactory } from "../api/sse.ts";
import { functionalIcon } from "../ui/icons/index.ts";
import { skeleton } from "../ui/skeleton.ts";
// Shared shell-panel mutual exclusion and Zag popover assembly.
import { mountShellPopover } from "./shellPanels.ts";
// Shared panel polling loop (naslo-j0vu, ui/ since naslo-tbi2): the
// setTimeout chain below.
import { mountPanelPoll } from "../ui/panelPoll.ts";

/** Unread-count / list refresh cadence while visible (ms). */
export const NOTIF_POLL_MS = 30000;
/** Multiplier applied to the cadence while document.hidden. */
export const NOTIF_HIDDEN_BACKOFF_FACTOR = 5;
/** Page size for the list read (bounded window; older records via the
 * keyset "load more", never an unbounded replay). */
export const NOTIF_PAGE_LIMIT = 50;

/** §I.2: stable error codes plausible on this face map to a localized
 * message + suggested action; anything else falls to the verbatim
 * fallback (and always keeps the raw answer in the folded details). */
const ERROR_MESSAGE_KEYS: Record<string, CatalogKey> = {
  PERMISSION_DENIED: "notifpanel.error.PERMISSION_DENIED",
  UNAUTHORIZED: "notifpanel.error.UNAUTHORIZED",
  NOT_FOUND: "notifpanel.error.NOT_FOUND",
  SCHEMA_INVALID: "notifpanel.error.SCHEMA_INVALID",
  SERVER_BUSY: "notifpanel.error.SERVER_BUSY",
  TIMEOUT: "notifpanel.error.TIMEOUT",
};

function refusalFromError(err: unknown): WireRefusal {
  if (isApiError(err)) {
    return {
      code: err.code,
      message: err.wire.message,
      ...(err.wire.details !== undefined ? { details: err.wire.details } : {}),
    };
  }
  // Transport-level failure: the documented client-side INTERNAL
  // convention (never a fabricated server answer).
  return { code: "INTERNAL", message: err instanceof Error ? err.message : String(err) };
}

/** Frozen-vocabulary label with verbatim fallback (§I.3). */
function frozenLabel(word: string, known: readonly string[], prefix: "notifpanel.severity." | "notifpanel.state."): string {
  return known.includes(word) ? t(`${prefix}${word}` as CatalogKey) : word;
}

/** naslo-9o28c (通知时间本地化): the record's arrival moment in the
 * user's locale/zone — the raw RFC3339 wire word is a protocol fact, not
 * a presentation face (dashboardApp.ts formatCollectedAt's same approach,
 * kept local here: no cross-app import). An unparseable wire value stays
 * verbatim (honest fallback, never a fabricated date). */
function formatCreatedAt(iso: string): string {
  const timestamp = Date.parse(iso);
  if (!Number.isFinite(timestamp)) return iso;
  const locale = languageStore.getState().locale === "zh" ? "zh-CN" : "en-US";
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
}

export interface NotificationCenterHandles {
  destroy: () => void;
}

export interface NotificationCenterOptions {
  /** Test seam: injectable EventSource factory (sse.test.ts shape).
   * Omitted → the shared defaultEventSourceFactory; in an EventSource-less
   * environment (old jsdom) that degrades to a no-op subscription and the
   * polling fallback below carries freshness alone. */
  eventSourceFactory?: EventSourceFactory;
}

/**
 * Mounts the notification center: the shell button (with the server's
 * unread badge) into `topBar`, the panel into `shellRoot` (the positioned
 * desktop root). Returns the destroy hook.
 */
export function mountNotificationCenter(
  topBar: HTMLElement,
  shellRoot: HTMLElement,
  opts: NotificationCenterOptions = {},
): NotificationCenterHandles {
  /** Bumped on destroy; async continuations from earlier generations are
   * dropped instead of rendering into a dead panel. */
  let generation = 0;
  const mountedGeneration = generation;
  const button = el("button", {
    type: "button",
    class: "notifpanel-button",
    "data-testid": "notifcenter-button",
  });
  button.append(functionalIcon("bell"));
  const badge = el("span", {
    class: "notifpanel-badge",
    "data-testid": "notifcenter-unread-badge",
    hidden: "",
  });

  const panel = el("section", {
    class: "notifpanel-panel",
    "data-testid": "notifcenter-panel",
    hidden: "",
  });
  shellRoot.append(panel);
  button.append(badge);
  topBar.append(button);

  const header = el("header", { class: "notifpanel-header" });
  const title = el("h2", { class: "notifpanel-title", "data-testid": "notifcenter-title" });
  const markAllButton = el("button", {
    type: "button",
    class: "notifpanel-tool",
    "data-testid": "notifcenter-mark-all-read",
  });
  const reloadButton = el("button", {
    type: "button",
    class: "notifpanel-tool",
    "data-testid": "notifcenter-reload",
  });
  reloadButton.replaceChildren(functionalIcon("refresh"));
  const closeButton = el("button", {
    type: "button",
    class: "notifpanel-tool",
    "data-testid": "notifcenter-close",
  });
  header.append(title, markAllButton, reloadButton, closeButton);

  const body = el("div", { class: "notifpanel-body", "data-testid": "notifcenter-body" });
  panel.append(header, body);

  let open = false;
  /** True once the first list read has ANSWERED (success or refusal) —
   * an empty list before that renders "loading", never a premature
   * "no notifications". */
  let loadedOnce = false;
  /** How many keyset pages the mirror currently holds (1 = the fresh
   * page only). A poll replaces the FIRST page and keeps anything the
   * "load more" appended — a routine refresh never wipes loaded rows. */
  let pagesLoaded = 1;
  /** Record uids with a mark-read POST in flight (button disabled). */
  const markingPending = new Set<string>();
  /** Record uids with a requeue POST in flight (button disabled,
   * naslo-bw2s3). */
  const requeuePending = new Set<string>();
  /** The last requeue refusal, verbatim (naslo-bw2s3). Component-closure
   * state, NOT the store's list refusal: the store slot belongs to the
   * LIST read and is cleared by its next success (notificationsStore
   * setPage) — an action's refusal must survive the follow-up re-read it
   * itself triggers, or it would be swallowed the moment it renders.
   * Cleared by the next requeue attempt or a successful one. */
  let requeueRefusal: WireRefusal | null = null;
  /** True while the mark-all composition loop runs. */
  let markAllPending = false;

  function setButtonAria(): void {
    button.setAttribute("aria-label", t("notifpanel.button.aria"));
    button.setAttribute("title", t("notifpanel.button.aria"));
  }

  function setOpen(next: boolean): void {
    open = next;
    // The shared popover owns hidden/aria state; this callback owns the
    // notification center's open-state side effects.
    if (open) {
      void refreshList();
    }
    // The cadence follows the open state NOW — a pending timer must not
    // outlive the state it was scheduled for.
    poll.scheduleTick();
  }

  // --- shared shell-panel popover (naslo-s896) ---------------------------
  const shellPopover = mountShellPopover({
    key: "notifcenter",
    trigger: button,
    panel,
    onOpenChange: setOpen,
  });

  async function refreshUnread(): Promise<void> {
    try {
      const { unread } = await getUnreadNotificationCount();
      if (generation !== mountedGeneration) return;
      notificationsStore.getState().setUnread(unread);
    } catch {
      // A refused count keeps the SERVER's last number (the store never
      // guesses); the badge honestly shows that last known fact.
    }
  }

  async function refreshList(): Promise<void> {
    try {
      const page = await listNotificationRecords({ limit: NOTIF_PAGE_LIMIT });
      if (generation !== mountedGeneration) return;
      const store = notificationsStore.getState();
      if (pagesLoaded > 1) {
        // Keep the older records "load more" brought in: the fresh page
        // is the newest window; anything it does not carry is older
        // (wire order newest → oldest).
        const fresh = new Set(page.notifications.map((r) => r.uid));
        const kept = store.records.filter((r) => !fresh.has(r.uid));
        // naslo-myma (taskCenter naslo-b5u8's twin fix): the merged
        // mirror's pagination state belongs to the DEEPEST loaded page,
        // not to the fresh first window. The fresh page's cursor points
        // after the newest 50 — once the head has moved (a notification
        // arrived; SSE notify.changed → refreshList), that boundary sits
        // INSIDE the already-held region, so reusing it would make the
        // next "load more" re-fetch held rows (and appendPage's dedupe
        // would move them to the tail, scrambling the newest→oldest
        // order). The held cursor/complete are the deepest page's own
        // keyset answer; over the notify ledger (INSERT-only, keyset on
        // seq) they stay valid across refreshes.
        store.setPage({
          notifications: [...page.notifications, ...kept],
          complete: store.listComplete,
          ...(store.nextCursor !== null ? { nextCursor: store.nextCursor } : {}),
        });
      } else {
        store.setPage(page);
      }
    } catch (err) {
      if (generation !== mountedGeneration) return;
      notificationsStore.getState().setRefusal(refusalFromError(err));
    }
    if (generation !== mountedGeneration) return;
    loadedOnce = true;
    render();
  }

  async function loadOlder(): Promise<void> {
    const cursor = notificationsStore.getState().nextCursor;
    if (cursor === null) return;
    try {
      const page = await listNotificationRecords({ limit: NOTIF_PAGE_LIMIT, cursor });
      if (generation !== mountedGeneration) return;
      notificationsStore.getState().appendPage(page);
      pagesLoaded += 1;
    } catch (err) {
      if (generation !== mountedGeneration) return;
      notificationsStore.getState().setRefusal(refusalFromError(err));
    }
    if (generation !== mountedGeneration) return;
    render();
  }

  /** The idempotent read act for ONE record; the server's answer (the
   * follow-up list+unread read) is the authority — no local readAt
   * fabrication. */
  async function markRead(uid: string): Promise<void> {
    markingPending.add(uid);
    render();
    try {
      await markNotificationRead(uid);
      if (generation !== mountedGeneration) return;
      notificationsStore.getState().setRefusal(null);
    } catch (err) {
      if (generation !== mountedGeneration) return;
      notificationsStore.getState().setRefusal(refusalFromError(err));
    } finally {
      markingPending.delete(uid);
    }
    if (generation !== mountedGeneration) return;
    await Promise.all([refreshUnread(), refreshList()]);
  }

  /** "Mark all read" = the composed act over the unread rows this mirror
   * knows, sequential and stop-on-first-refusal, then a server re-read.
   * No bulk endpoint exists and none is invented. */
  async function markAllRead(): Promise<void> {
    if (markAllPending) return;
    markAllPending = true;
    render();
    const unread = notificationsStore
      .getState()
      .records.filter((r) => r.readAt === undefined);
    for (const record of unread) {
      try {
        await markNotificationRead(record.uid);
      } catch (err) {
        if (generation !== mountedGeneration) return;
        notificationsStore.getState().setRefusal(refusalFromError(err));
        break;
      }
    }
    markAllPending = false;
    if (generation !== mountedGeneration) return;
    await Promise.all([refreshUnread(), refreshList()]);
  }

  /** The explicit redelivery act for a FAILED/EXPIRED record (naslo-bw2s3,
   * verb naslo-n6fcc): POST requeue, then the server's list re-read is the
   * authority — the row's next state word comes off the wire, never from
   * local fabrication. Every refusal renders VERBATIM in place through the
   * panel's refusal view (a LIFECYCLE_CONFLICT — the row re-delivered or
   * moved on in the meantime — is evidence, not something to swallow), and
   * no refusal is retried blindly. */
  async function requeue(uid: string): Promise<void> {
    requeuePending.add(uid);
    requeueRefusal = null;
    render();
    try {
      await requeueNotification(uid);
      if (generation !== mountedGeneration) return;
      requeueRefusal = null;
    } catch (err) {
      if (generation !== mountedGeneration) return;
      requeueRefusal = refusalFromError(err);
    } finally {
      requeuePending.delete(uid);
    }
    if (generation !== mountedGeneration) return;
    await refreshList();
  }

  function buildRefusalView(refusal: WireRefusal, testid: string): HTMLElement {
    const box = el("details", { class: "notifpanel-refusal", "data-testid": testid });
    const known = ERROR_MESSAGE_KEYS[refusal.code];
    const line = known !== undefined
      ? t(known)
      : `${t("notifpanel.error.prefix")} ${refusal.code} — ${refusal.message}`;
    box.append(el("span", { class: "notifpanel-refusal-line", "data-testid": `${testid}-line` }, line));
    const details = el("div", { class: "notifpanel-refusal-details", "data-testid": `${testid}-details` });
    details.append(
      el("code", {}, `code: ${refusal.code}`),
      el("code", {}, `message: ${refusal.message}`),
    );
    if (refusal.details !== undefined) {
      details.append(el("code", {}, `details: ${JSON.stringify(refusal.details)}`));
    }
    box.append(details, el("summary", {}, t("notifpanel.error.details")));
    return box;
  }

  function buildRow(record: NotificationRecord): HTMLElement {
    const unread = record.readAt === undefined;
    const li = el("li", {
      class: "notifpanel-row",
      "data-testid": `notif-row-${record.uid}`,
      "data-severity": record.severity,
      // data-read="true" ⟺ the record carries a readAt (the read fact);
      // "false" = unread.
      "data-read": String(!unread),
    });

    const main = el("div", { class: "notifpanel-row-main" });
    main.append(
      el("span", {
        class: "notifpanel-severity-chip",
        "data-testid": `notif-row-severity-${record.uid}`,
        "data-severity": record.severity,
      }, frozenLabel(record.severity, NOTIFICATION_SEVERITIES, "notifpanel.severity.")),
      el("span", {
        class: "notifpanel-row-title",
        "data-testid": `notif-row-title-${record.uid}`,
      }, record.title),
    );
    li.append(main);

    li.append(el("p", {
      class: "notifpanel-row-body",
      "data-testid": `notif-row-body-${record.uid}`,
    }, record.body));

    const meta = el("div", { class: "notifpanel-row-meta" });
    meta.append(
      el("span", {
        class: "notifpanel-row-created",
        "data-testid": `notif-row-created-${record.uid}`,
      }, formatCreatedAt(record.createdAt)),
      el("span", {
        class: "notifpanel-row-state",
        "data-testid": `notif-row-state-${record.uid}`,
      }, frozenLabel(record.state, NOTIFICATION_DELIVERY_STATES, "notifpanel.state.")),
    );
    if (record.occurrences > 1) {
      // The server's merge-window count, verbatim ({n} filled with it).
      meta.append(el("span", {
        class: "notifpanel-row-occurrences",
        "data-testid": `notif-row-occurrences-${record.uid}`,
      }, t("notifpanel.occurrences").replace("{n}", String(record.occurrences))));
    }
    if (record.lastError !== undefined && record.lastError !== "") {
      meta.append(el("span", {
        class: "notifpanel-row-error",
        "data-testid": `notif-row-lasterror-${record.uid}`,
      }, `${t("notifpanel.channelError.label")} ${record.lastError}`));
    }
    li.append(meta);

    // The actions row composes the two single-row acts this panel owns:
    // the idempotent read act (unread rows) and the admin-only redelivery
    // act (FAILED/EXPIRED rows, naslo-bw2s3). The role fact is read at
    // render time from the session store; "" (not established) and "USER"
    // stay non-admin (fail-closed, session.ts discipline) — the server
    // re-gates every POST regardless of what the UI offered.
    const canRequeue =
      sessionStore.getState().role === "ADMIN" &&
      (NOTIFICATION_REQUEUEABLE_STATES as readonly string[]).includes(record.state);
    if (unread || canRequeue) {
      const actions = el("div", { class: "notifpanel-row-actions" });
      if (unread) {
        const mark = el("button", {
          type: "button",
          class: "notifpanel-mark-read",
          "data-testid": `notif-row-mark-read-${record.uid}`,
        }, t("notifpanel.markRead"));
        mark.disabled = markingPending.has(record.uid) || markAllPending;
        mark.addEventListener("click", () => {
          void markRead(record.uid);
        });
        actions.append(mark);
      }
      if (canRequeue) {
        const redeliver = el("button", {
          type: "button",
          class: "notifpanel-row-requeue",
          "data-testid": `notif-row-requeue-${record.uid}`,
        }, t("notifpanel.requeue"));
        redeliver.disabled = requeuePending.has(record.uid);
        redeliver.addEventListener("click", () => {
          void requeue(record.uid);
        });
        actions.append(redeliver);
      }
      li.append(actions);
    }
    return li;
  }

  function render(): void {
    title.textContent = t("notifpanel.title");
    panel.setAttribute("aria-label", t("notifpanel.title"));
    reloadButton.setAttribute("aria-label", t("notifpanel.reload.aria"));
    closeButton.replaceChildren(functionalIcon("close"));
    closeButton.setAttribute("aria-label", t("notifpanel.close.aria"));
    markAllButton.textContent = t("notifpanel.markAllRead");
    markAllButton.disabled = markAllPending;
    markAllButton.setAttribute("aria-label", t("notifpanel.markAllRead"));
    setButtonAria();

    const state = notificationsStore.getState();
    // The badge is the SERVER's count: hidden until the first answer and
    // whenever it is zero — never a guessed placeholder.
    if (state.unreadKnown && state.unread > 0) {
      badge.textContent = String(state.unread);
      badge.setAttribute("aria-label", `${String(state.unread)} ${t("notifpanel.unread.badge.aria")}`);
      badge.hidden = false;
    } else {
      badge.textContent = "";
      badge.hidden = true;
    }

    const children: HTMLElement[] = [];
    if (state.refusal !== null) {
      children.push(buildRefusalView(state.refusal, "notifcenter-refusal"));
    }
    // The requeue act's own refusal (naslo-bw2s3): rendered alongside the
    // list refusal, same §I.2 verbatim discipline.
    if (requeueRefusal !== null) {
      children.push(buildRefusalView(requeueRefusal, "notifcenter-requeue-refusal"));
    }

    if (state.records.length === 0) {
      if (!loadedOnce && state.refusal === null) {
        // naslo-9o28c (面板首屏骨架): the shared skeleton primitive on the
        // first screen (3 bars over the panel's row rhythm); the catalog
        // word stays as the skeleton's caption/aria fallback, the empty
        // word keeps its own paragraph after the answer lands.
        children.push(skeleton("notifcenter-empty", { rows: 3, labelKey: "notifpanel.loading" }));
      } else {
        children.push(el("p", {
          class: "notifpanel-status",
          "data-testid": "notifcenter-empty",
        }, t("notifpanel.empty")));
      }
    } else {
      const ul = el("ul", { class: "notifpanel-rows", "data-testid": "notifcenter-list" });
      for (const record of state.records) ul.append(buildRow(record));
      children.push(ul);
      if (!state.listComplete && state.nextCursor !== null) {
        const more = el("button", {
          type: "button",
          class: "notifpanel-tool",
          "data-testid": "notifcenter-load-more",
        }, t("notifpanel.loadMore"));
        more.addEventListener("click", () => {
          void loadOlder();
        });
        children.push(more);
      }
    }
    body.replaceChildren(...children);
  }

  // --- polling (shared loop, naslo-j0vu) --------------------------------
  // Polling is the FALLBACK for SSE-less environments and missed frames
  // (the freshness contract in the header). ONE cadence for the
  // unread-count, open or closed alike (openMs = closedMs — this panel
  // does not distinguish); the list rides along on the same tick while
  // open.
  const poll = mountPanelPoll(() => open, {
    openMs: NOTIF_POLL_MS,
    closedMs: NOTIF_POLL_MS,
    hiddenBackoffFactor: NOTIF_HIDDEN_BACKOFF_FACTOR,
    // The panel polls for its whole lifetime; only teardown ends it.
    continueWhen: () => true,
    tick: async () => {
      await refreshUnread();
      if (open) await refreshList();
    },
  });

  // --- SSE arrival hints (naslo-sitv) ------------------------------------
  // notify.changed is an always-{} arrival hint: the badge and the open
  // panel follow by RE-READING the records API, never by merging payload
  // data (§11.3); the hub's terminal `resync` (post-cut re-read) is the
  // same path. Additive to the poll above — the 30s fallback cadence and
  // the ×5 hidden backoff are untouched. The subscription lives for the
  // mount (established here, closed in destroy) — the same shape as the
  // Files window's files.changed subscription.
  const onNotifyHint = (): void => {
    void refreshUnread();
    if (open) void refreshList();
  };
  const stopNotifySse = subscribeNotificationsChanged(
    { onChanged: onNotifyHint, onResync: onNotifyHint },
    opts.eventSourceFactory !== undefined ? { factory: opts.eventSourceFactory } : {},
  );

  const unsubscribeLanguage = languageStore.subscribe(() => {
    render();
  });
  const unsubscribeNotifications = notificationsStore.subscribe(() => {
    render();
  });

  reloadButton.addEventListener("click", () => {
    void refreshList();
  });
  markAllButton.addEventListener("click", () => {
    void markAllRead();
  });
  closeButton.addEventListener("click", () => shellPopover.setOpen(false));

  // Initial paint + first unread read (the badge waits for the server's
  // answer — never a guessed zero).
  render();
  void refreshUnread().then(() => {
    if (generation !== mountedGeneration) return;
    poll.scheduleTick();
  });

  return {
    destroy: () => {
      shellPopover.destroy();
      generation += 1;
      poll.destroy();
      stopNotifySse();
      unsubscribeLanguage();
      unsubscribeNotifications();
      markingPending.clear();
      requeuePending.clear();
      panel.remove();
      button.remove();
    },
  };
}
