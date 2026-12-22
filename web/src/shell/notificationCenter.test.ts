/*
 * Notification center tests (naslo-2mq). Bindings follow the repo test
 * contract: assertions bind data-testid, expected copy comes from the
 * i18n fragment catalog (en), wire facts come from stubbed fetch answers.
 * Every stubbed-but-unrouted call answers 404 — a silent route is a test
 * bug, not pass-through.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountNotificationCenter, NOTIF_HIDDEN_BACKOFF_FACTOR, NOTIF_POLL_MS } from "./notificationCenter.ts";
import { notificationsStore } from "../store/notificationsStore.ts";
import { sessionStore } from "../store/session.ts";
import { languageStore, translate } from "../i18n.ts";
import {
  NOTIFICATION_READ_PATH,
  NOTIFICATION_REQUEUE_PATH,
  NOTIFICATION_REQUEUEABLE_STATES,
  NOTIFICATIONS_PATH,
  NOTIFICATIONS_UNREAD_COUNT_PATH,
} from "../api/notificationRecords.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IDEMPOTENCY_HEADER_NAME } from "../api/client.ts";
import type { EventSourceLike } from "../api/sse.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

type Handler = (url: string, init: RequestInit) => Response | null;

/** Routes by predicate; the default leg answers 404 (an unrouted call is
 * a test bug, never silence). */
function stubRoutes(...handlers: Handler[]): void {
  fetchMock.mockImplementation(async (url, init) => {
    const u = String(url);
    for (const handler of handlers) {
      const res = handler(u, (init ?? {}) as RequestInit);
      if (res !== null) return res;
    }
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `notificationCenter.test: no route for ${u}` } });
  });
}

const routeUnread = (unread: number): Handler => (url) =>
  url === NOTIFICATIONS_UNREAD_COUNT_PATH ? jsonResponse(200, { unread }) : null;

const routeList = (body: unknown): Handler => (url) =>
  url.startsWith(`${NOTIFICATIONS_PATH}?`) ? jsonResponse(200, body) : null;

/** The read POSTs routeRead answered (path per call). */
const readCalls: string[] = [];

const routeRead = (uid: string): Handler => (url, init) => {
  const path = NOTIFICATION_READ_PATH.replace("{uid}", uid);
  if (url !== path) return null;
  if (init.method !== "POST") return null;
  readCalls.push(path);
  return new Response(null, { status: 204 });
};

function flushReal(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

const unreadCallCount = (): number =>
  fetchMock.mock.calls.filter((c) => String(c[0]) === NOTIFICATIONS_UNREAD_COUNT_PATH).length;
const listCallCount = (): number =>
  fetchMock.mock.calls.filter((c) => String(c[0]).startsWith(`${NOTIFICATIONS_PATH}?`)).length;

/** Fake EventSource factory (sse.test.ts shape): records every source it
 * creates so tests can emit frames at the mount's subscription. */
class FakeEventSource implements EventSourceLike {
  readonly listeners = new Map<string, Array<(ev: MessageEvent) => void>>();
  closed = false;

  addEventListener(type: string, cb: (ev: MessageEvent) => void): void {
    const list = this.listeners.get(type) ?? [];
    list.push(cb);
    this.listeners.set(type, list);
  }

  close(): void {
    this.closed = true;
  }

  emit(type: string, data?: string): void {
    for (const cb of this.listeners.get(type) ?? []) {
      cb(new MessageEvent(type, { data }));
    }
  }
}

const sseCreated: FakeEventSource[] = [];
const sseFactoryCalls: string[] = [];

function fakeSseFactory(url: string): EventSourceLike {
  sseFactoryCalls.push(url);
  const es = new FakeEventSource();
  sseCreated.push(es);
  return es;
}

function lastSource(): FakeEventSource {
  const es = sseCreated[sseCreated.length - 1];
  if (es === undefined) throw new Error("no EventSource created");
  return es;
}

let handles: { destroy: () => void } | null = null;
let topBar: HTMLElement;
let shellRoot: HTMLElement;

function mount(): void {
  handles = mountNotificationCenter(topBar, shellRoot);
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function openPanel(): void {
  byTestId("notifcenter-button").click();
}

const RECORD_BASE = {
  kind: "ALERT",
  body: "sda1 SMART check failed",
  state: "SENT",
  attempts: 1,
  occurrences: 1,
  createdAt: "2026-10-08T00:00:00Z",
  updatedAt: "2026-10-08T00:00:00Z",
};

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  readCalls.length = 0;
  sessionStore.getState().reset();
  sseCreated.length = 0;
  sseFactoryCalls.length = 0;
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  localStorage.clear();
  languageStore.getState().setLocale("en");
  notificationsStore.getState().reset();
  document.body.innerHTML = "";
  topBar = document.createElement("header");
  shellRoot = document.createElement("div");
  document.body.append(topBar, shellRoot);
});

afterEach(() => {
  handles?.destroy();
  handles = null;
  vi.useRealTimers();
  vi.unstubAllGlobals();
  notificationsStore.getState().reset();
  sessionStore.getState().reset();
  document.body.innerHTML = "";
});

describe("notification center (naslo-2mq)", () => {
  it("the badge waits for the server's answer and then carries the server's count verbatim", async () => {
    stubRoutes(routeUnread(7), routeList({ notifications: [], complete: true }));
    mount();
    // Before the answer lands the badge is honestly hidden (no guessed zero).
    expect((byTestId("notifcenter-unread-badge") as HTMLElement).hidden).toBe(true);
    await flushReal();
    const badge = byTestId("notifcenter-unread-badge");
    expect(badge.hidden).toBe(false);
    expect(badge.textContent).toBe("7");
  });

  it("a refused unread-count keeps the server's last known number — a failed poll is never zero", async () => {
    stubRoutes(routeUnread(2), routeList({ notifications: [], complete: true }));
    mount();
    await flushReal();
    expect(byTestId("notifcenter-unread-badge").textContent).toBe("2");
    // Next tick refuses; the badge must keep the last SERVER number.
    fetchMock.mockImplementation(async (url) => {
      if (String(url) === NOTIFICATIONS_UNREAD_COUNT_PATH) {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } });
      }
      return jsonResponse(200, { notifications: [], complete: true });
    });
    vi.useFakeTimers();
    await vi.advanceTimersByTimeAsync(NOTIF_POLL_MS);
    expect(byTestId("notifcenter-unread-badge").textContent).toBe("2");
  });

  it("opening the panel reads the list; product facts render verbatim, frozen vocabularies get labels with verbatim fallback", async () => {
    stubRoutes(
      routeUnread(0),
      routeList({
        notifications: [
          { ...RECORD_BASE, uid: "n1", title: "Disk health", severity: "CRITICAL", state: "SENT" },
          { ...RECORD_BASE, uid: "n2", title: "Odd one", severity: "URGENT", state: "WEIRD", occurrences: 3 },
          { ...RECORD_BASE, uid: "n3", title: "Read already", severity: "INFO", readAt: "2026-10-08T01:00:00Z" },
        ],
        complete: true,
      }),
    );
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    expect(byTestId("notifcenter-panel").hidden).toBe(false);

    // Frozen severity word → localized label; data-severity keeps the wire word.
    expect(byTestId("notif-row-severity-n1").textContent).toBe(translate("en", "notifpanel.severity.CRITICAL"));
    expect(byTestId("notif-row-severity-n1").getAttribute("data-severity")).toBe("CRITICAL");
    // Out-of-vocabulary words render VERBATIM (§I.3, no masking).
    expect(byTestId("notif-row-severity-n2").textContent).toBe("URGENT");
    expect(byTestId("notif-row-state-n2").textContent).toBe("WEIRD");
    // Product facts verbatim.
    expect(byTestId("notif-row-title-n1").textContent).toBe("Disk health");
    expect(byTestId("notif-row-body-n1").textContent).toBe("sda1 SMART check failed");
    // naslo-9o28c (通知时间本地化): createdAt renders in the user's locale/
    // zone, not raw RFC3339 — expected computed through the same
    // authoritative Intl shape (en-US, medium date + short time), so the
    // pin is timezone-independent.
    expect(byTestId("notif-row-created-n1").textContent).toBe(
      new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeStyle: "short" })
        .format(Date.parse(RECORD_BASE.createdAt)),
    );
    // The merge-window count is the server's number ({n} filled with it).
    expect(byTestId("notif-row-occurrences-n2").textContent).toBe(
      translate("en", "notifpanel.occurrences").replace("{n}", "3"),
    );
    // Read/unread is the readAt fact: no mark button on a read row.
    expect(document.querySelector('[data-testid="notif-row-mark-read-n3"]')).toBeNull();
    expect(document.querySelector('[data-testid="notif-row-mark-read-n1"]')).not.toBeNull();
  });

  it("mark read POSTs the idempotent per-row act (CSRF + Idempotency, no body); the server's re-read is the authority", async () => {
    stubRoutes(
      routeUnread(1),
      routeList({ notifications: [{ ...RECORD_BASE, uid: "n1", title: "Disk health", severity: "ERROR" }], complete: true }),
      routeRead("n1"),
    );
    // After the read act, the follow-up re-read answers the READ state.
    let afterRead = false;
    fetchMock.mockImplementation(async (url, init) => {
      const u = String(url);
      if (u === NOTIFICATIONS_UNREAD_COUNT_PATH) return jsonResponse(200, { unread: afterRead ? 0 : 1 });
      if (u.startsWith(`${NOTIFICATIONS_PATH}?`)) {
        return jsonResponse(200, {
          notifications: [
            { ...RECORD_BASE, uid: "n1", title: "Disk health", severity: "ERROR", ...(afterRead ? { readAt: "2026-10-08T02:00:00Z" } : {}) },
          ],
          complete: true,
        });
      }
      if (u === NOTIFICATION_READ_PATH.replace("{uid}", "n1")) {
        afterRead = true;
        expect((init as RequestInit).method).toBe("POST");
        expect((init as RequestInit).body).toBeUndefined();
        const headers = ((init as RequestInit).headers ?? {}) as Record<string, string>;
        expect(headers[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
        expect(headers[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
        return new Response(null, { status: 204 });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    byTestId("notif-row-mark-read-n1").click();
    for (let i = 0; i < 4; i += 1) await flushReal();
    // The row follows the server's re-read, not a local fabrication.
    expect(byTestId("notif-row-n1").getAttribute("data-read")).toBe("true");
    expect(document.querySelector('[data-testid="notif-row-mark-read-n1"]')).toBeNull();
    expect((byTestId("notifcenter-unread-badge") as HTMLElement).hidden).toBe(true);
  });

  it("mark all read composes the single-row verb over the unread rows it knows — no bulk endpoint is invented", async () => {
    stubRoutes(
      routeUnread(2),
      routeList({
        notifications: [
          { ...RECORD_BASE, uid: "n1", title: "a", severity: "ERROR" },
          { ...RECORD_BASE, uid: "n2", title: "b", severity: "WARNING" },
          { ...RECORD_BASE, uid: "n3", title: "c", severity: "INFO", readAt: "2026-10-08T01:00:00Z" },
        ],
        complete: true,
      }),
      routeRead("n1"),
      routeRead("n2"),
    );
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    byTestId("notifcenter-mark-all-read").click();
    for (let i = 0; i < 5; i += 1) await flushReal();
    // Exactly the two unread rows got the per-row act; the read row did not.
    expect([...readCalls].sort()).toEqual([
      NOTIFICATION_READ_PATH.replace("{uid}", "n1"),
      NOTIFICATION_READ_PATH.replace("{uid}", "n2"),
    ]);
  });

  it("load more appends the strictly older keyset page via the server's cursor", async () => {
    stubRoutes(
      (url) => {
        // The cursor leg MUST be tried before the generic page-1 route.
        if (url === `${NOTIFICATIONS_PATH}?limit=50&cursor=42`) {
          return jsonResponse(200, {
            notifications: [{ ...RECORD_BASE, uid: "n0", title: "older", severity: "INFO" }],
            complete: true,
          });
        }
        return null;
      },
      routeUnread(0),
      routeList({
        notifications: [{ ...RECORD_BASE, uid: "n1", title: "newest", severity: "INFO" }],
        complete: false,
        nextCursor: "42",
      }),
    );
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    expect(document.querySelector('[data-testid="notif-row-n0"]')).toBeNull();
    byTestId("notifcenter-load-more").click();
    await flushReal();
    await flushReal();
    expect(byTestId("notif-row-n0").textContent).toContain("older");
    // Newest → oldest order stands.
    const rows = document.querySelectorAll('[data-testid^="notif-row-"][data-read]');
    expect(rows[0]?.getAttribute("data-testid")).toBe("notif-row-n1");
    expect(rows[1]?.getAttribute("data-testid")).toBe("notif-row-n0");
  });

  it("load more after a refresh merge continues from the DEEPEST loaded page: uid order stays newest→oldest and no cursor is fetched twice (naslo-myma)", async () => {
    const row = (n: number): Record<string, unknown> => ({
      ...RECORD_BASE,
      uid: `n-${n}`,
      title: `row ${n}`,
      severity: "INFO",
      createdAt: `2026-10-08T00:0${n}:00Z`,
    });
    const pageOne = [row(5), row(4), row(3)];
    const pageTwo = [row(2), row(1)];
    // What a keyset server answers AFTER the head moved (n-6 arrived):
    // the fresh first window and its cursor, which points INSIDE the
    // region the mirror already holds.
    const freshWindow = [row(6), row(5), row(4)];
    const refetchedWindow = [row(3), row(2), row(1)];
    const pageOlder = [row(0)];
    let headMoved = false;
    const cursorFetches: string[] = [];
    stubRoutes(
      (url) => {
        if (url.includes("cursor=cur-1")) {
          cursorFetches.push("cur-1");
          return jsonResponse(200, { notifications: pageTwo, complete: false, nextCursor: "cur-2" });
        }
        return null;
      },
      (url) => {
        if (url.includes("cursor=cur-2")) {
          cursorFetches.push("cur-2");
          return jsonResponse(200, { notifications: pageOlder, complete: true });
        }
        return null;
      },
      (url) => {
        if (url.includes("cursor=cur-fresh")) {
          cursorFetches.push("cur-fresh");
          return jsonResponse(200, { notifications: refetchedWindow, complete: false, nextCursor: "cur-2" });
        }
        return null;
      },
      routeUnread(0),
      (url) =>
        url.startsWith(`${NOTIFICATIONS_PATH}?`)
          ? jsonResponse(200, headMoved
            ? { notifications: freshWindow, complete: false, nextCursor: "cur-fresh" }
            : { notifications: pageOne, complete: false, nextCursor: "cur-1" })
          : null,
    );
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    // One load-more: the mirror holds n-5..n-1; the DEEPEST page's own
    // answer (complete:false, nextCursor "cur-2") is the pagination fact.
    byTestId("notifcenter-load-more").click();
    await flushReal();
    await flushReal();

    // The head moves server-side; a refresh (SSE notify.changed / reload
    // / poll — same refreshList) merges the fresh window over the loaded
    // rows. The next load more must resume from cur-2 — the deepest
    // loaded page's cursor — and land strictly older rows.
    headMoved = true;
    byTestId("notifcenter-reload").click();
    await flushReal();
    await flushReal();
    byTestId("notifcenter-load-more").click();
    await flushReal();
    await flushReal();

    const uids = [...document.querySelectorAll<HTMLElement>("li[data-testid^='notif-row-']")]
      .map((li) => li.dataset["testid"]?.slice("notif-row-".length) ?? "");
    expect(uids).toEqual(["n-6", "n-5", "n-4", "n-3", "n-2", "n-1", "n-0"]);
    // The stale fresh-window cursor must never be requested: "cur-fresh"
    // would re-serve rows the mirror already holds (and appendPage's
    // dedupe would scramble the order).
    expect(cursorFetches).toEqual(["cur-1", "cur-2"]);
  });

  it("a refused list renders the §I.2 mapping with the raw answer folded into details", async () => {
    fetchMock.mockImplementation(async (url) => {
      if (String(url) === NOTIFICATIONS_UNREAD_COUNT_PATH) return jsonResponse(200, { unread: 0 });
      return jsonResponse(403, {
        error: { code: "PERMISSION_DENIED", message: "notify: session not allowed", details: { why: "test" } },
      });
    });
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    const refusal = byTestId("notifcenter-refusal");
    expect(refusal.getAttribute("data-testid")).toBe("notifcenter-refusal");
    const line = byTestId("notifcenter-refusal-line").textContent ?? "";
    expect(line).toBe(translate("en", "notifpanel.error.PERMISSION_DENIED"));
    const details = (byTestId("notifcenter-refusal-details").textContent ?? "");
    expect(details).toContain("code: PERMISSION_DENIED");
    expect(details).toContain("message: notify: session not allowed");
    expect(details).toContain("details:");
    // The refused read never fabricated rows.
    expect(byTestId("notifcenter-empty").textContent).toBe(translate("en", "notifpanel.empty"));
  });

  it("an undeclared wire code surfaces as the client's INTERNAL drift shape with the raw code kept in details", async () => {
    fetchMock.mockImplementation(async (url) => {
      if (String(url) === NOTIFICATIONS_UNREAD_COUNT_PATH) return jsonResponse(200, { unread: 0 });
      return jsonResponse(500, { error: { code: "SOME_FUTURE_CODE", message: "server says what happened" } });
    });
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    // client.ts's documented drift handling: an undeclared code arrives
    // as INTERNAL with the raw code/message preserved in details — the
    // panel shows that answer verbatim, never a fabricated familiar one.
    expect(byTestId("notifcenter-refusal-line").textContent).toBe(
      `${translate("en", "notifpanel.error.prefix")} INTERNAL — request failed with HTTP 500`,
    );
    const details = byTestId("notifcenter-refusal-details").textContent ?? "";
    expect(details).toContain("unexpectedCode");
    expect(details).toContain("SOME_FUTURE_CODE");
    expect(details).toContain("server says what happened");
  });

  it("polling: unread-count every 30s, list alongside while open, hidden ticks skip their work and re-visible refreshes", async () => {
    stubRoutes(routeUnread(0), routeList({ notifications: [], complete: true }));
    vi.useFakeTimers();
    mount();
    await vi.advanceTimersByTimeAsync(0);
    const unreadCalls = (): number =>
      fetchMock.mock.calls.filter((c) => String(c[0]) === NOTIFICATIONS_UNREAD_COUNT_PATH).length;
    const listCalls = (): number =>
      fetchMock.mock.calls.filter((c) => String(c[0]).startsWith(`${NOTIFICATIONS_PATH}?`)).length;
    expect(unreadCalls()).toBe(1);
    // Hidden: backed-off ticks skip their work — nothing at 30s, nothing
    // at 30s × backoff.
    vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    await vi.advanceTimersByTimeAsync(NOTIF_POLL_MS);
    expect(unreadCalls()).toBe(1);
    await vi.advanceTimersByTimeAsync(NOTIF_POLL_MS * NOTIF_HIDDEN_BACKOFF_FACTOR);
    expect(unreadCalls()).toBe(1);
    // Re-visible: the visibilitychange leg refreshes immediately.
    vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(unreadCalls()).toBe(2);
    // Open: the list rides along on the same cadence.
    openPanel();
    await vi.advanceTimersByTimeAsync(0);
    const unreadBefore = unreadCalls();
    const listBefore = listCalls();
    await vi.advanceTimersByTimeAsync(NOTIF_POLL_MS);
    expect(unreadCalls()).toBe(unreadBefore + 1);
    expect(listCalls()).toBe(listBefore + 1);
  });

  it("notifications and tasks stay strictly separate — no operation surface inside the panel", async () => {
    stubRoutes(
      routeUnread(0),
      routeList({ notifications: [{ ...RECORD_BASE, uid: "n1", title: "a", severity: "INFO" }], complete: true }),
    );
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    expect(document.querySelector('[data-testid^="task-row-"]')).toBeNull();
    expect(document.querySelector('[data-testid="taskcenter-panel"]')).toBeNull();
    expect(byTestId("notif-row-n1")).not.toBeNull();
  });
});

describe("notification center requeue (naslo-bw2s3)", () => {
  it("an admin's panel offers the redelivery act on FAILED/EXPIRED rows only", async () => {
    sessionStore.getState().setRole("ADMIN");
    stubRoutes(
      routeUnread(0),
      routeList({
        notifications: [
          { ...RECORD_BASE, uid: "f1", title: "failed", severity: "ERROR", state: "FAILED", lastError: "smtp timeout" },
          { ...RECORD_BASE, uid: "e1", title: "expired", severity: "WARNING", state: "EXPIRED" },
          { ...RECORD_BASE, uid: "s1", title: "sent", severity: "INFO", state: "SENT" },
          { ...RECORD_BASE, uid: "p1", title: "pending", severity: "INFO", state: "PENDING" },
        ],
        complete: true,
      }),
    );
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    expect(byTestId("notif-row-requeue-f1")).not.toBeNull();
    expect(byTestId("notif-row-requeue-e1")).not.toBeNull();
    // SENT/PENDING rows carry no redelivery act — the verb answers them a
    // typed 409 on the wire, and the panel does not offer what the wire
    // refuses.
    expect(document.querySelector('[data-testid="notif-row-requeue-s1"]')).toBeNull();
    expect(document.querySelector('[data-testid="notif-row-requeue-p1"]')).toBeNull();
    // The set is the wire fact (openapi notificationRequeue), not a local copy.
    expect([...NOTIFICATION_REQUEUEABLE_STATES]).toEqual(["FAILED", "EXPIRED"]);
  });

  it("the redelivery act is admin-only: USER and unestablished roles see no button (fail-closed)", async () => {
    stubRoutes(
      routeUnread(0),
      routeList({
        notifications: [
          { ...RECORD_BASE, uid: "f1", title: "failed", severity: "ERROR", state: "FAILED" },
        ],
        complete: true,
      }),
    );
    // role "" — the fact was never established for THIS session.
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    expect(document.querySelector('[data-testid="notif-row-requeue-f1"]')).toBeNull();
    // role USER — same fail-closed answer.
    handles?.destroy();
    document.body.innerHTML = "";
    topBar = document.createElement("header");
    shellRoot = document.createElement("div");
    document.body.append(topBar, shellRoot);
    sessionStore.getState().setRole("USER");
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    expect(document.querySelector('[data-testid="notif-row-requeue-f1"]')).toBeNull();
    // The read face is every principal's — the row itself still renders.
    expect(byTestId("notif-row-f1")).not.toBeNull();
  });

  it("requeue POSTs the admin act (CSRF, no body); the follow-up re-read answers PENDING — the state word comes off the wire", async () => {
    sessionStore.getState().setRole("ADMIN");
    let requeued = false;
    fetchMock.mockImplementation(async (url, init) => {
      const u = String(url);
      if (u === NOTIFICATIONS_UNREAD_COUNT_PATH) return jsonResponse(200, { unread: 1 });
      if (u.startsWith(`${NOTIFICATIONS_PATH}?`)) {
        return jsonResponse(200, {
          notifications: [
            { ...RECORD_BASE, uid: "f1", title: "Disk health", severity: "ERROR", state: requeued ? "PENDING" : "FAILED" },
          ],
          complete: true,
        });
      }
      if (u === NOTIFICATION_REQUEUE_PATH.replace("{uid}", "f1")) {
        requeued = true;
        expect((init as RequestInit).method).toBe("POST");
        expect((init as RequestInit).body).toBeUndefined(); // no request body — the act is in the path
        const headers = ((init as RequestInit).headers ?? {}) as Record<string, string>;
        expect(headers[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
        return new Response(null, { status: 204 });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    byTestId("notif-row-requeue-f1").click();
    for (let i = 0; i < 4; i += 1) await flushReal();
    // The row's next state word is the re-read's answer, not a local
    // fabrication — 204 成功后 refreshList.
    expect(byTestId("notif-row-state-f1").textContent).toBe(translate("en", "notifpanel.state.PENDING"));
    const requeuePath = NOTIFICATION_REQUEUE_PATH.replace("{uid}", "f1");
    expect(fetchMock.mock.calls.filter((c) => String(c[0]) === requeuePath).length).toBe(1); // exactly one submission
  });

  it("a LIFECYCLE_CONFLICT refusal renders verbatim — evidence, never swallowed or retried", async () => {
    sessionStore.getState().setRole("ADMIN");
    const failedRow = { ...RECORD_BASE, uid: "f1", title: "Disk health", severity: "ERROR", state: "FAILED" };
    const requeuePath = NOTIFICATION_REQUEUE_PATH.replace("{uid}", "f1");
    let attempted = false;
    fetchMock.mockImplementation(async (url, init) => {
      const u = String(url);
      if (u === NOTIFICATIONS_UNREAD_COUNT_PATH) return jsonResponse(200, { unread: 1 });
      if (u.startsWith(`${NOTIFICATIONS_PATH}?`)) {
        return jsonResponse(200, { notifications: [failedRow], complete: true });
      }
      if (u === requeuePath && (init as RequestInit).method === "POST") {
        attempted = true;
        return jsonResponse(409, {
          error: {
            code: "LIFECYCLE_CONFLICT",
            message: "notifications: record is SENDING; requeue applies to FAILED/EXPIRED only",
            details: { state: "SENDING" },
          },
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
    mount();
    await flushReal();
    openPanel();
    await flushReal();
    byTestId("notif-row-requeue-f1").click();
    for (let i = 0; i < 4; i += 1) await flushReal();
    expect(attempted).toBe(true);
    // The raw code and message stay on the face verbatim (§I.2 unknown-code
    // fallback — no masking, no swallowing). The refusal SURVIVES the
    // follow-up list re-read the act itself triggered (the store's list
    // refusal slot is the list read's, not this one's).
    expect(byTestId("notifcenter-requeue-refusal-line").textContent).toContain("LIFECYCLE_CONFLICT");
    expect(byTestId("notifcenter-requeue-refusal-line").textContent).toContain(
      "notifications: record is SENDING; requeue applies to FAILED/EXPIRED only",
    );
    expect(byTestId("notifcenter-requeue-refusal-details").textContent).toContain("code: LIFECYCLE_CONFLICT");
    expect(byTestId("notifcenter-requeue-refusal-details").textContent).toContain("details: {\"state\":\"SENDING\"}");
    // The row keeps its act — the user re-decides on the evidence; no
    // auto-retry was fired.
    expect(byTestId("notif-row-requeue-f1")).not.toBeNull();
    expect(fetchMock.mock.calls.filter((c) => String(c[0]) === requeuePath).length).toBe(1);
  });
});

describe("notification center × notify.changed SSE (naslo-sitv)", () => {
  /** Routes the two read legs against mutable state; everything else 404s. */
  function routeDynamic(unreadNow: () => number): void {
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u === NOTIFICATIONS_UNREAD_COUNT_PATH) return jsonResponse(200, { unread: unreadNow() });
      if (u.startsWith(`${NOTIFICATIONS_PATH}?`)) return jsonResponse(200, { notifications: [], complete: true });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
  }

  it("a notify.changed arrival re-reads the badge — the hint is an invalidation, its payload never merged", async () => {
    let unreadNow = 1;
    routeDynamic(() => unreadNow);
    handles = mountNotificationCenter(topBar, shellRoot, { eventSourceFactory: fakeSseFactory });
    await flushReal();
    expect(byTestId("notifcenter-unread-badge").textContent).toBe("1");
    // One EventSource per mount, on the shared events URL, listening for
    // the arrival hint + the resync terminal frame.
    expect(sseFactoryCalls).toEqual(["/api/v1/events"]);
    expect(lastSource().listeners.has("notify.changed")).toBe(true);
    expect(lastSource().listeners.has("resync")).toBe(true);

    // Arrival: the badge follows a RE-READ of the server's count.
    const unreadBefore = unreadCallCount();
    unreadNow = 4;
    lastSource().emit("notify.changed", "{}");
    await flushReal();
    await flushReal();
    expect(byTestId("notifcenter-unread-badge").textContent).toBe("4");
    expect(unreadCallCount()).toBe(unreadBefore + 1);

    // A payload is NEVER merged — even one carrying data cannot move the
    // badge; only the re-read's answer does.
    unreadNow = 5;
    lastSource().emit("notify.changed", JSON.stringify({ unread: 999 }));
    await flushReal();
    await flushReal();
    expect(byTestId("notifcenter-unread-badge").textContent).toBe("5");
  });

  it("resync (the hub's post-cut re-read) refreshes unread — the list too while the panel is open", async () => {
    let unreadNow = 2;
    routeDynamic(() => unreadNow);
    handles = mountNotificationCenter(topBar, shellRoot, { eventSourceFactory: fakeSseFactory });
    await flushReal();
    openPanel();
    await flushReal();
    const unreadBefore = unreadCallCount();
    const listBefore = listCallCount();
    unreadNow = 9;
    lastSource().emit("resync", JSON.stringify({ reason: "history-gap" }));
    await flushReal();
    await flushReal();
    expect(byTestId("notifcenter-unread-badge").textContent).toBe("9");
    expect(unreadCallCount()).toBe(unreadBefore + 1);
    expect(listCallCount()).toBe(listBefore + 1);
  });

  it("destroy closes the subscription — frames after it land nowhere", async () => {
    routeDynamic(() => 1);
    handles = mountNotificationCenter(topBar, shellRoot, { eventSourceFactory: fakeSseFactory });
    await flushReal();
    const es = lastSource();
    expect(es.closed).toBe(false);
    handles.destroy();
    handles = null;
    expect(es.closed).toBe(true);
    const unreadBefore = unreadCallCount();
    es.emit("notify.changed", "{}");
    await flushReal();
    expect(unreadCallCount()).toBe(unreadBefore);
  });

  it("with SSE unavailable the 30s fallback cadence is unchanged (honest degradation, not silence)", async () => {
    vi.stubGlobal("EventSource", undefined);
    stubRoutes(routeUnread(0), routeList({ notifications: [], complete: true }));
    vi.useFakeTimers();
    mount(); // no injected factory: the default factory degrades to a no-op
    await vi.advanceTimersByTimeAsync(0);
    expect(sseCreated).toHaveLength(0);
    expect(unreadCallCount()).toBe(1);
    await vi.advanceTimersByTimeAsync(NOTIF_POLL_MS);
    expect(unreadCallCount()).toBe(2);
  });
});
