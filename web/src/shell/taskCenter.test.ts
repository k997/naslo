/*
 * Task center tests (naslo-v7e). Bindings follow the repo test contract:
 * assertions bind data-testid, expected copy comes from the i18n fragment
 * catalog (en), wire facts come from stubbed fetch answers. The six-state
 * vocabulary is pinned VERBATIM against openapi.yaml OperationView.state.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  mountTaskCenter, openTaskCenter,
  TASK_HIDDEN_BACKOFF_FACTOR,
  TASK_POLL_CLOSED_MS,
  TASK_POLL_OPEN_MS,
} from "./taskCenter.ts";
import { OPERATION_STATES, OPERATION_CANCEL_PATH, OPERATIONS_PATH } from "../api/operations.ts";
import { mountNotificationCenter } from "./notificationCenter.ts";
import {
  NOTIFICATIONS_PATH,
  NOTIFICATIONS_UNREAD_COUNT_PATH,
} from "../api/notificationRecords.ts";
import { taskStore } from "../store/taskStore.ts";
import { capabilitiesStore } from "../store/capabilities.ts";
import { windowManager } from "../wm/windowManager.ts";
import { languageStore, translate } from "../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IDEMPOTENCY_HEADER_NAME } from "../api/client.ts";
import { CAPABILITIES_PATH } from "../api/capabilities.ts";
// The third shell-panel entry (naslo-bqag): the transfer panel hangs off
// the same task bar + overlay layer, so the mutual-exclusion pins mount it.
import {
  destroyTransferPanel,
  ensureTransferPanelMounted,
  setTransferPanelHost,
} from "../apps/filesApp/transferPanel.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function flushReal(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

/** A full OperationView fixture; absent-able fields stay absent unless
 * asked for (the wire omits them). */
function op(overrides: Record<string, unknown>): Record<string, unknown> {
  return {
    uid: "op-x",
    kind: "files.copy",
    target: "spc-main:/media/a.mkv",
    state: "running",
    danger: "NORMAL",
    confirm: "NOT_REQUIRED",
    progressDone: 3,
    progressTotal: 10,
    createdAt: "2026-10-08T00:00:00Z",
    startedAt: "2026-10-08T00:00:10Z",
    updatedAt: "2026-10-08T00:00:30Z",
    ...overrides,
  };
}

let handles: { destroy: () => void } | null = null;
let topBar: HTMLElement;
let shellRoot: HTMLElement;

function mount(): void {
  handles = mountTaskCenter(topBar, shellRoot);
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

/** Drains the Zag machines' queueMicrotask-settled state (naslo-3zgw). */
async function flushMachines(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

async function openPanel(): Promise<void> {
  byTestId("taskcenter-button").click();
  // The panel machine projects hidden/aria on the next microtask.
  await flushMachines();
}

function stubList(operations: Record<string, unknown>[], extra: { complete?: boolean; nextCursor?: string } = {}): void {
  fetchMock.mockImplementation(async (url) => {
    const u = String(url);
    if (u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH) {
      return jsonResponse(200, {
        operations,
        complete: extra.complete ?? true,
        ...(extra.nextCursor !== undefined ? { nextCursor: extra.nextCursor } : {}),
      });
    }
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `taskCenter.test: no route for ${u}` } });
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  localStorage.clear();
  languageStore.getState().setLocale("en");
  taskStore.getState().reset();
  capabilitiesStore.getState().reset();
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
  taskStore.getState().reset();
  capabilitiesStore.getState().reset();
  document.body.innerHTML = "";
});

describe("task center six-state vocabulary (openapi OperationView.state, verbatim)", () => {
  it("pins the exact six words in §9 order — interrupted is a word of its own", () => {
    expect([...OPERATION_STATES]).toEqual([
      "queued",
      "running",
      "succeeded",
      "failed",
      "cancelled",
      "interrupted",
    ]);
  });

  it("renders every state word verbatim in data-state; interrupted carries its own hint, never the failed presentation", async () => {
    stubList([
      op({ uid: "op-q", state: "queued" }),
      op({ uid: "op-r", state: "running" }),
      op({ uid: "op-s", state: "succeeded", finishedAt: "2026-10-08T00:01:40Z" }),
      op({ uid: "op-f", state: "failed", errorMessage: "disk I/O error" }),
      op({ uid: "op-c", state: "cancelled", finishedAt: "2026-10-08T00:01:00Z" }),
      op({ uid: "op-i", state: "interrupted", errorMessage: "outcome unproven" }),
    ]);
    mount();
    await flushReal();
    await openPanel();
    for (const word of OPERATION_STATES) {
      const uid = `op-${word[0]}`;
      const chip = byTestId(`task-row-state-${uid}`);
      expect(chip.getAttribute("data-state")).toBe(word);
    }
    // Known words get their localized labels; the words themselves stay
    // on the wire attribute.
    expect(byTestId("task-row-state-op-i").textContent).toBe(translate("en", "taskcenter.state.interrupted"));
    expect(byTestId("task-row-state-op-f").textContent).toBe(translate("en", "taskcenter.state.failed"));
    expect(byTestId("task-row-state-op-f").textContent)
      .not.toBe(byTestId("task-row-state-op-i").textContent);
    // interrupted: its own hint (re-observe, no retry); failed: no hint.
    expect(byTestId("task-row-hint-op-i").textContent).toBe(
      translate("en", "taskcenter.state.interrupted.hint"),
    );
    expect(document.querySelector('[data-testid="task-row-hint-op-f"]')).toBeNull();
    // errorMessage renders verbatim (原文透传) on both.
    expect(byTestId("task-row-error-op-f").textContent).toBe("disk I/O error");
    expect(byTestId("task-row-error-op-i").textContent).toBe("outcome unproven");
  });
});

describe("task center rows", () => {
  it("groups rows by their kind word (the source face) and renders target/progress/started/duration verbatim", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-10-08T00:00:40Z"));
    stubList([
      op({ uid: "op-1", kind: "files.copy", target: "spc-main:/media/a.mkv", progressDone: 3, progressTotal: 10 }),
      op({
        uid: "op-2",
        kind: "protection.backup.run",
        target: "bk-media → repo-nas",
        state: "succeeded",
        startedAt: "2026-10-08T00:00:00Z",
        finishedAt: "2026-10-08T00:01:30Z",
      }),
    ]);
    mount();
    await vi.advanceTimersByTimeAsync(0);
    await openPanel();
    expect(document.querySelectorAll('[data-testid^="task-group-rows-"]')).toHaveLength(2);
    expect(byTestId("task-group-files.copy")).not.toBeNull();
    expect(byTestId("task-group-protection.backup.run")).not.toBeNull();
    expect(byTestId("task-row-target-op-1").textContent).toBe("spc-main:/media/a.mkv");
    expect(byTestId("task-row-progress-op-1").textContent).toBe("3/10");
    // naslo-9o28c (任务时间本地化): started renders in the user's locale/
    // zone, not raw RFC3339 — the expected string is computed through the
    // same authoritative Intl shape (en-US, medium date + short time) so
    // the pin is timezone-independent.
    expect(byTestId("task-row-started-op-1").textContent).toBe(
      new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeStyle: "short" })
        .format(Date.parse("2026-10-08T00:00:10Z")),
    );
    // Terminal row: the server's own finishedAt − startedAt.
    expect(byTestId("task-row-duration-op-2").textContent).toBe("1m 30s");
    // Running row: startedAt → now (server facts, client presentation).
    expect(byTestId("task-row-duration-op-1").textContent).toBe("30s");
  });

  it("an absent startedAt stays absent — an em dash, never a fabricated zero", async () => {
    stubList([op({ uid: "op-1", startedAt: undefined })]);
    mount();
    await flushReal();
    await openPanel();
    expect(byTestId("task-row-started-op-1").textContent).toBe("—");
    expect(byTestId("task-row-duration-op-1").textContent).toBe("—");
  });
});

describe("task center cancel", () => {
  async function cancelFlow(fixture: Record<string, unknown>, answer: Response): Promise<void> {
    stubList([fixture]);
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH) {
        return jsonResponse(200, { operations: [fixture], complete: true });
      }
      if (u === OPERATION_CANCEL_PATH.replace("{uid}", String(fixture["uid"]))) {
        return answer;
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
    mount();
    await flushReal();
    await openPanel();
    byTestId(`task-row-cancel-${String(fixture["uid"])}`).click();
    await flushReal();
    await flushReal();
  }

  it("NOT_REQUIRED: goes straight to the endpoint (Idempotency-Key, no body); a still-running answer keeps running with the delivered note", async () => {
    const row = op({ uid: "op-1", confirm: "NOT_REQUIRED" });
    await cancelFlow(row, jsonResponse(200, row));
    const call = fetchMock.mock.calls.find((c) => String(c[0]).endsWith("/cancel"));
    expect(call, "cancel POST happened").toBeTruthy();
    expect((call?.[1] as RequestInit).method).toBe("POST");
    expect((call?.[1] as RequestInit).body).toBeUndefined();
    const headers = ((call?.[1] as RequestInit).headers ?? {}) as Record<string, string>;
    expect(headers[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headers[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    // 诚实呈现: the answer still reads running — no local upgrade, just
    // the delivered note until the server's observation settles it.
    expect(byTestId("task-row-op-1").getAttribute("data-state")).toBe("running");
    expect(byTestId("task-row-cancel-note-op-1").textContent).toBe(
      translate("en", "taskcenter.cancel.delivered"),
    );
  });

  it("PENDING: the confirm gate comes first — dismissing posts nothing, confirming proceeds", async () => {
    const row = op({ uid: "op-2", state: "queued", confirm: "PENDING", danger: "DANGEROUS" });
    stubList([row]);
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH) {
        return jsonResponse(200, { operations: [row], complete: true });
      }
      if (u === OPERATION_CANCEL_PATH.replace("{uid}", "op-2")) {
        return jsonResponse(200, { ...row, state: "cancelled" });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
    mount();
    await flushReal();
    await openPanel();
    byTestId("task-row-cancel-op-2").click();
    await flushReal();
    // The gate is up (normal-tier dialog from ui/confirm.ts).
    expect(document.querySelector('[data-testid="confirm-dialog"]')).not.toBeNull();
    byTestId("confirm-cancel").click();
    await flushReal();
    expect(fetchMock.mock.calls.some((c) => String(c[0]).endsWith("/cancel"))).toBe(false);
    // Again — this time confirm.
    byTestId("task-row-cancel-op-2").click();
    await flushReal();
    expect(document.querySelector('[data-testid="confirm-dialog"]')).not.toBeNull();
    byTestId("confirm-ok").click();
    await flushReal();
    await flushReal();
    expect(fetchMock.mock.calls.some((c) => String(c[0]).endsWith("/cancel"))).toBe(true);
    // The queued row settled cancelled per the server's answer.
    expect(byTestId("task-row-op-2").getAttribute("data-state")).toBe("cancelled");
    expect(document.querySelector('[data-testid="task-row-cancel-op-2"]')).toBeNull();
  });

  it("a refused cancel renders §I.2 in place — the DEPENDENCY_BLOCKED mapping plus the raw answer folded in details", async () => {
    const row = op({ uid: "op-3" });
    await cancelFlow(
      row,
      jsonResponse(409, { error: { code: "DEPENDENCY_BLOCKED", message: "operations: already terminal" } }),
    );
    expect(byTestId("task-row-refusal-op-3-line").textContent).toBe(
      translate("en", "taskcenter.error.DEPENDENCY_BLOCKED"),
    );
    const details = byTestId("task-row-refusal-op-3-details").textContent ?? "";
    expect(details).toContain("code: DEPENDENCY_BLOCKED");
    expect(details).toContain("message: operations: already terminal");
  });

  it("terminal rows offer no cancel, and the panel offers NO retry entry anywhere (the endpoint does not exist)", async () => {
    stubList([
      op({ uid: "op-s", state: "succeeded", finishedAt: "2026-10-08T00:01:40Z" }),
      op({ uid: "op-f", state: "failed", errorMessage: "boom" }),
      op({ uid: "op-c", state: "cancelled", finishedAt: "2026-10-08T00:01:00Z" }),
    ]);
    mount();
    await flushReal();
    await openPanel();
    // Terminal rows only — interrupted is NOT terminal on the server and
    // carries its own abandon entry (see the abandon test below, naslo-yrqc).
    for (const uid of ["op-s", "op-f", "op-c"]) {
      expect(document.querySelector(`[data-testid="task-row-cancel-${uid}"]`)).toBeNull();
    }
    // No retry affordance by testid, and no button anywhere in the panel
    // reads like a retry (en locale — a fabricated entry would say "Retry").
    expect(document.querySelectorAll('[data-testid*="retry"]').length).toBe(0);
    const panel = byTestId("taskcenter-panel");
    for (const button of panel.querySelectorAll("button")) {
      expect((button.textContent ?? "").toLowerCase()).not.toContain("retry");
    }
  });

  it("interrupted rows get an explicit ABANDON entry (naslo-yrqc): own confirm, same cancel endpoint, settles cancelled", async () => {
    const row = op({ uid: "op-i", state: "interrupted", errorMessage: "outcome unproven" });
    stubList([row]);
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH) {
        return jsonResponse(200, { operations: [row], complete: true });
      }
      if (u === OPERATION_CANCEL_PATH.replace("{uid}", "op-i")) {
        return jsonResponse(200, { ...row, state: "cancelled" });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
    mount();
    await flushReal();
    await openPanel();
    // The entry reads Abandon (releasing unproven holds is its own decision,
    // composed as a result-unknown abandonment on the server, naslo-z8y2).
    const button = byTestId("task-row-cancel-op-i");
    expect(button.textContent).toBe(translate("en", "taskcenter.abandon"));
    button.click();
    await flushReal();
    // Abandon is ALWAYS behind its own confirm — never one-click.
    expect(document.querySelector('[data-testid="confirm-dialog"]')).not.toBeNull();
    byTestId("confirm-cancel").click();
    await flushReal();
    expect(fetchMock.mock.calls.some((c) => String(c[0]).endsWith("/cancel"))).toBe(false);
    byTestId("task-row-cancel-op-i").click();
    await flushReal();
    byTestId("confirm-ok").click();
    await flushReal();
    await flushReal();
    expect(fetchMock.mock.calls.some((c) => String(c[0]).endsWith("/cancel"))).toBe(true);
    expect(byTestId("task-row-op-i").getAttribute("data-state")).toBe("cancelled");
    expect(document.querySelector('[data-testid="task-row-cancel-op-i"]')).toBeNull();
  });
});

describe("task center list behavior", () => {
  it("a refused list keeps the panel honest: §I.2 line + folded raw answer, never fabricated rows", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(500, { error: { code: "SERVER_BUSY", message: "operations: busy" } }),
    );
    mount();
    await flushReal();
    await openPanel();
    expect(byTestId("taskcenter-refusal-line").textContent).toBe(
      translate("en", "taskcenter.error.SERVER_BUSY"),
    );
    expect(byTestId("taskcenter-refusal-details").textContent).toContain("code: SERVER_BUSY");
    expect(byTestId("taskcenter-empty")).not.toBeNull();
    expect(document.querySelector('[data-testid^="task-row-"]')).toBeNull();
  });

  it("load more appends the strictly older page, and the next poll keeps the loaded rows", async () => {
    vi.useFakeTimers();
    const pageOne = [op({ uid: "op-1" })];
    const pageTwo = [op({ uid: "op-0", state: "succeeded", finishedAt: "2026-10-08T00:01:00Z" })];
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u === `${OPERATIONS_PATH}?limit=50&cursor=2026-10-08T00%3A00%3A00Z%7Cop-1`) {
        return jsonResponse(200, { operations: pageTwo, complete: true });
      }
      if (u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH) {
        return jsonResponse(200, { operations: pageOne, complete: false, nextCursor: "2026-10-08T00:00:00Z|op-1" });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
    });
    mount();
    await vi.advanceTimersByTimeAsync(0);
    await openPanel();
    expect(document.querySelector('[data-testid="task-row-op-0"]')).toBeNull();
    byTestId("taskcenter-load-more").click();
    await vi.advanceTimersByTimeAsync(0);
    expect(byTestId("task-row-op-0")).not.toBeNull();
    // Poll (open cadence) replaces the first page — loaded rows must survive.
    const callsBefore = fetchMock.mock.calls.length;
    await vi.advanceTimersByTimeAsync(TASK_POLL_OPEN_MS);
    expect(fetchMock.mock.calls.length).toBeGreaterThan(callsBefore);
    expect(byTestId("task-row-op-0")).not.toBeNull();
    expect(byTestId("task-row-op-1")).not.toBeNull();
  });

  it("load more after a poll merge continues from the DEEPEST loaded page: uid order stays newest→oldest and no cursor is fetched twice (naslo-b5u8)", async () => {
    vi.useFakeTimers();
    const row = (n: number): Record<string, unknown> =>
      op({
        uid: `op-${n}`,
        createdAt: `2026-10-08T00:0${n}:00Z`,
        state: "succeeded",
        finishedAt: `2026-10-08T00:0${n}:30Z`,
      });
    const pageOne = [row(5), row(4), row(3)];
    const pageTwo = [row(2), row(1)];
    const pageThree = [row(0)];
    // What a keyset server answers AFTER the head moved (op-6 arrived):
    // the fresh first window and its cursor, which points INSIDE the
    // region the mirror already holds.
    const freshWindow = [row(6), row(5), row(4)];
    const refetchedWindow = [row(3), row(2), row(1)];
    const pageOlder = [
      op({
        uid: "op-older",
        createdAt: "2026-10-07T23:59:00Z",
        state: "succeeded",
        finishedAt: "2026-10-07T23:59:30Z",
      }),
    ];
    let headMoved = false;
    const cursorFetches: string[] = [];
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (!(u === OPERATIONS_PATH || u.startsWith(`${OPERATIONS_PATH}?`))) {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${u}` } });
      }
      if (u.includes("cursor=cur-1")) {
        cursorFetches.push("cur-1");
        return jsonResponse(200, { operations: pageTwo, complete: false, nextCursor: "cur-2" });
      }
      if (u.includes("cursor=cur-2")) {
        cursorFetches.push("cur-2");
        return jsonResponse(200, { operations: pageThree, complete: false, nextCursor: "cur-3" });
      }
      if (u.includes("cursor=cur-3")) {
        cursorFetches.push("cur-3");
        return jsonResponse(200, { operations: pageOlder, complete: true });
      }
      if (u.includes("cursor=cur-fresh")) {
        cursorFetches.push("cur-fresh");
        return jsonResponse(200, { operations: refetchedWindow, complete: false, nextCursor: "cur-2" });
      }
      return jsonResponse(200, {
        operations: headMoved ? freshWindow : pageOne,
        complete: false,
        nextCursor: headMoved ? "cur-fresh" : "cur-1",
      });
    });

    mount();
    await vi.advanceTimersByTimeAsync(0);
    await openPanel();
    // Two load-mores: the mirror holds op-5..op-0; the DEEPEST page's own
    // answer (complete:false, nextCursor "cur-3") is the pagination fact.
    byTestId("taskcenter-load-more").click();
    await vi.advanceTimersByTimeAsync(0);
    byTestId("taskcenter-load-more").click();
    await vi.advanceTimersByTimeAsync(0);

    // The head moves server-side; the poll merges the fresh window over
    // the loaded rows. The next load more must resume from cur-3 — the
    // deepest loaded page's cursor — and land strictly older rows.
    headMoved = true;
    await vi.advanceTimersByTimeAsync(TASK_POLL_OPEN_MS);
    byTestId("taskcenter-load-more").click();
    await vi.advanceTimersByTimeAsync(0);

    const uids = [...document.querySelectorAll<HTMLElement>("li[data-testid^='task-row-']")]
      .map((li) => li.dataset["testid"]?.slice("task-row-".length) ?? "");
    expect(uids).toEqual([
      "op-6", "op-5", "op-4", "op-3", "op-2", "op-1", "op-0", "op-older",
    ]);
    // The stale fresh-window cursor must never be requested: "cur-fresh"
    // would re-serve rows the mirror already holds.
    expect(cursorFetches).toEqual(["cur-1", "cur-2", "cur-3"]);
  });

  it("polling: 5s while open, 30s while closed, hidden ticks skip their work and re-visible refreshes", async () => {
    stubList([]);
    vi.useFakeTimers();
    mount();
    await vi.advanceTimersByTimeAsync(0);
    const listCalls = (): number =>
      fetchMock.mock.calls.filter((c) => {
        const u = String(c[0]);
        return u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH;
      }).length;
    expect(listCalls()).toBe(1);
    // Closed cadence: 30s.
    await vi.advanceTimersByTimeAsync(TASK_POLL_OPEN_MS * 2);
    expect(listCalls()).toBe(1);
    await vi.advanceTimersByTimeAsync(TASK_POLL_CLOSED_MS);
    expect(listCalls()).toBe(2);
    // Hidden: the explicit open still fetches once, but backed-off ticks
    // skip their work — one open cadence and one backoff period bring
    // nothing beyond that explicit read.
    vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    await openPanel();
    await vi.advanceTimersByTimeAsync(0);
    const afterOpen = listCalls();
    await vi.advanceTimersByTimeAsync(TASK_POLL_OPEN_MS * 2);
    expect(listCalls()).toBe(afterOpen);
    await vi.advanceTimersByTimeAsync(TASK_POLL_OPEN_MS * TASK_HIDDEN_BACKOFF_FACTOR);
    expect(listCalls()).toBe(afterOpen);
    // Re-visible: the visibilitychange leg refreshes immediately.
    vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(listCalls()).toBe(afterOpen + 1);
  });
});

describe("mid-session capability re-discovery rides the tick (naslo-lgrh)", () => {
  const capCalls = (): number =>
    fetchMock.mock.calls.filter((c) => String(c[0]) === CAPABILITIES_PATH).length;
  const listCalls = (): number =>
    fetchMock.mock.calls.filter((c) => {
      const u = String(c[0]);
      return u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH;
    }).length;

  /** Answers both faces: the operations list (empty) and the capability
   * face with one manager row whose availability the test flips. */
  function stubListAndCapabilities(managerAvailable: boolean): void {
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u === CAPABILITIES_PATH) {
        return jsonResponse(200, {
          modules: [
            { id: "manager", installed: true, enabled: true, available: managerAvailable, permitted: true },
          ],
        });
      }
      if (u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH) {
        return jsonResponse(200, { operations: [], complete: true });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `taskCenter.test: no route for ${u}` } });
    });
  }

  it("the closed-cadence tick re-reads /api/v1/capabilities — the later read the registry comment promises", async () => {
    stubListAndCapabilities(true);
    vi.useFakeTimers();
    mount();
    await vi.advanceTimersByTimeAsync(0);
    // The mount-time read belongs to the router's boot probe — the panel
    // adds no second boot read of its own.
    expect(capCalls()).toBe(0);
    await vi.advanceTimersByTimeAsync(TASK_POLL_CLOSED_MS);
    expect(capCalls()).toBe(1);
    expect(capabilitiesStore.getState().modules["manager"]?.available).toBe(true);
    // The open cadence (5s) never multiplies capability reads: the
    // re-discovery floor stays the closed cadence.
    await openPanel();
    await vi.advanceTimersByTimeAsync(TASK_POLL_OPEN_MS * 2);
    expect(capCalls()).toBe(1);
    await vi.advanceTimersByTimeAsync(TASK_POLL_CLOSED_MS);
    expect(capCalls()).toBe(2);
  });

  it("a refused capability read stays silent and never breaks the list poll", async () => {
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u === CAPABILITIES_PATH) {
        return jsonResponse(500, { error: { code: "SERVER_BUSY", message: "capabilities: busy" } });
      }
      if (u.startsWith(`${OPERATIONS_PATH}?`) || u === OPERATIONS_PATH) {
        return jsonResponse(200, { operations: [], complete: true });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `taskCenter.test: no route for ${u}` } });
    });
    vi.useFakeTimers();
    mount();
    await vi.advanceTimersByTimeAsync(0);
    const before = listCalls();
    await vi.advanceTimersByTimeAsync(TASK_POLL_CLOSED_MS);
    // The tick tried the face AND still read the list on the same tick —
    // a refused face is folded fail-closed inside the store, never thrown
    // into the poll loop.
    expect(capCalls()).toBe(1);
    expect(listCalls()).toBe(before + 1);
    expect(capabilitiesStore.getState().modules).toEqual({});
    expect(capabilitiesStore.getState().loaded).toBe(true);
  });
});

describe("task center reverse jump (naslo-7m82 ②)", () => {
  it("a mapped kind group's title IS the jump control: files.* → Files, protection.* → Settings; click opens the App window", async () => {
    stubList([
      op({ uid: "op-1", kind: "files.copy" }),
      op({ uid: "op-2", kind: "protection.backup.run" }),
    ]);
    mount();
    await openPanel();
    await flushReal();
    const filesTitle = byTestId("task-group-title-files.copy");
    expect(filesTitle.tagName).toBe("BUTTON");
    expect(filesTitle.getAttribute("data-group-jump")).toBe("files");
    const protectionTitle = byTestId("task-group-title-protection.backup.run");
    expect(protectionTitle.getAttribute("data-group-jump")).toBe("settings");
    const openSpy = vi.spyOn(windowManager.getState(), "open").mockReturnValue(null);
    filesTitle.click();
    expect(openSpy).toHaveBeenCalledTimes(1);
    expect(openSpy).toHaveBeenCalledWith("files");
    protectionTitle.click();
    expect(openSpy).toHaveBeenLastCalledWith("settings");
    openSpy.mockRestore();
  });

  it("an unmapped kind keeps a plain verbatim title — no jump control is fabricated", async () => {
    stubList([op({ uid: "op-3", kind: "custom.thing" })]);
    mount();
    await openPanel();
    await flushReal();
    const title = byTestId("task-group-title-custom.thing");
    expect(title.tagName).toBe("H3");
    expect(title.hasAttribute("data-group-jump")).toBe(false);
  });

  it("openTaskCenter(): no-op without the shell panel, opens it when mounted, no-op again after destroy", async () => {
    expect(() => openTaskCenter()).not.toThrow();
    stubList([]);
    mount();
    openTaskCenter();
    await flushMachines();
    expect(byTestId("taskcenter-panel").getAttribute("hidden")).toBe(null);
    handles!.destroy();
    expect(() => openTaskCenter()).not.toThrow();
  });
});

describe("shell-panel mutual exclusion (naslo-3ec7)", () => {
  /** Routes BOTH surfaces; anything else answers 404 (a silent route is a
   * test bug, never pass-through). */
  function stubBothSurfaces(): void {
    fetchMock.mockImplementation(async (url) => {
      const u = String(url);
      if (u.startsWith(OPERATIONS_PATH)) {
        return jsonResponse(200, { operations: [], complete: true });
      }
      if (u === NOTIFICATIONS_UNREAD_COUNT_PATH) {
        return jsonResponse(200, { unread: 0 });
      }
      if (u.startsWith(NOTIFICATIONS_PATH)) {
        return jsonResponse(200, { notifications: [], complete: true });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `taskCenter.test: no route for ${u}` } });
    });
  }

  it("opening one shell panel closes the other — both directions, no overlap on the shared anchor", async () => {
    stubBothSurfaces();
    const taskCenter = mountTaskCenter(topBar, shellRoot);
    const notifCenter = mountNotificationCenter(topBar, shellRoot);
    try {
      byTestId("taskcenter-button").click();
      await flushMachines();
      expect(byTestId("taskcenter-panel").hidden).toBe(false);
      expect(byTestId("notifcenter-panel").hidden).toBe(true);

      // Opening the notification panel closes the task center panel.
      byTestId("notifcenter-button").click();
      await flushMachines();
      expect(byTestId("notifcenter-panel").hidden).toBe(false);
      expect(byTestId("taskcenter-panel").hidden).toBe(true);

      // And back: the exclusion is symmetric, not "last mounted wins".
      byTestId("taskcenter-button").click();
      await flushMachines();
      expect(byTestId("taskcenter-panel").hidden).toBe(false);
      expect(byTestId("notifcenter-panel").hidden).toBe(true);

      // Closing the open panel does not reopen the other one.
      byTestId("taskcenter-close").click();
      await flushMachines();
      expect(byTestId("taskcenter-panel").hidden).toBe(true);
      expect(byTestId("notifcenter-panel").hidden).toBe(true);
    } finally {
      taskCenter.destroy();
      notifCenter.destroy();
    }
  });

  it("the transfer panel joins the registry (naslo-bqag): opening it closes the task center, and the reverse", async () => {
    stubBothSurfaces();
    // The transfer toggle lives in the same task bar as the shell entries
    // (naslo-ipv9); its panel hangs off the same anchor + overlay layer.
    setTransferPanelHost(topBar);
    ensureTransferPanelMounted();
    const taskCenter = mountTaskCenter(topBar, shellRoot);
    try {
      byTestId("taskcenter-button").click();
      await flushMachines();
      expect(byTestId("taskcenter-panel").hidden).toBe(false);
      expect(byTestId("transfer-panel").hidden).toBe(true);

      // Opening the transfer panel closes the task center panel.
      byTestId("transfer-panel-toggle").click();
      await flushMachines();
      expect(byTestId("transfer-panel").hidden).toBe(false);
      expect(byTestId("taskcenter-panel").hidden).toBe(true);

      // And back: opening the task center closes the transfer panel.
      byTestId("taskcenter-button").click();
      await flushMachines();
      expect(byTestId("taskcenter-panel").hidden).toBe(false);
      expect(byTestId("transfer-panel").hidden).toBe(true);

      // Closing the open panel does not reopen the other one.
      byTestId("taskcenter-close").click();
      await flushMachines();
      expect(byTestId("taskcenter-panel").hidden).toBe(true);
      expect(byTestId("transfer-panel").hidden).toBe(true);
    } finally {
      taskCenter.destroy();
      destroyTransferPanel();
      setTransferPanelHost(null);
    }
  });

  it("the registry never outlives a mount: destroy clears the close path", async () => {
    stubBothSurfaces();
    const taskCenter = mountTaskCenter(topBar, shellRoot);
    taskCenter.destroy();
    // A destroyed panel's registration is gone: opening the notification
    // panel with no task center mounted must not throw against a dead close.
    const notifCenter = mountNotificationCenter(topBar, shellRoot);
    try {
      expect(() => byTestId("notifcenter-button").click()).not.toThrow();
      await flushMachines(); // hidden is the machine's projection now
      expect(byTestId("notifcenter-panel").hidden).toBe(false);
    } finally {
      notifCenter.destroy();
    }
  });
});
