/*
 * Transfer panel tests (naslo-53j.3): rendering binds testids; state words
 * come from the catalog; the badge counts queued+active only; progress is
 * the authoritative `sent` (server frontier for uploads); "uncertain"
 * renders hint + verbatim refusal and NEVER as success; the action buttons
 * dispatch to the runner's real control surface.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  destroyTransferPanel,
  ensureTransferPanelMounted,
  setTransferPanelHost,
} from "./transferPanel.ts";
import { transferStore } from "./transferStore.ts";
import { en, translate, languageStore } from "../../i18n.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  transferStore.setState({ transfers: [] });
  languageStore.getState().setLocale("en");
  document.body.innerHTML = "";
});

afterEach(() => {
  destroyTransferPanel();
  setTransferPanelHost(null);
  vi.unstubAllGlobals();
});

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

/** Enqueues a record directly (execution is runner-tested). */
function push(overrides: {
  kind?: "upload" | "download" | "move" | "copy";
  state?: "queued" | "active" | "committed" | "uncertain" | "failed" | "aborted";
  fileName?: string;
  path?: string;
  sent?: number;
  totalSize?: number;
  operationUid?: string;
}): string {
  return transferStore.getState().enqueue({
    kind: overrides.kind ?? "upload",
    rootId: "main",
    path: overrides.path ?? "/docs/notes.txt",
    fileName: overrides.fileName ?? "notes.txt",
    totalSize: overrides.totalSize ?? 100,
    sent: overrides.sent ?? 0,
    state: overrides.state ?? "queued",
    ...(overrides.operationUid !== undefined ? { operationUid: overrides.operationUid } : {}),
  });
}

/** Drains the Zag machine's queueMicrotask-settled state (naslo-3zgw):
 * hidden/aria are the machine's projection and land one microtask after
 * the interaction. */
async function flushMachine(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

describe("panel mount and chrome", () => {
  it("mounts idempotently with toggle, badge and closed panel", () => {
    ensureTransferPanelMounted();
    ensureTransferPanelMounted();
    expect(document.querySelectorAll('[data-testid="transfer-panel-root"]')).toHaveLength(1);
    expect(byTestId("transfer-panel-toggle")).toBeInstanceOf(HTMLButtonElement);
    expect(byTestId("transfer-panel").hidden).toBe(true);
    expect(byTestId("transfer-panel-empty").textContent).toBe(translate("en", "transfer.empty"));
    // Badge hidden while nothing runs.
    expect(byTestId("transfer-panel-count").hidden).toBe(true);
  });

  it("toggle opens the panel; close button closes it", async () => {
    ensureTransferPanelMounted();
    byTestId("transfer-panel-toggle").click();
    await flushMachine();
    expect(byTestId("transfer-panel").hidden).toBe(false);
    byTestId("transfer-panel-close").click();
    await flushMachine();
    expect(byTestId("transfer-panel").hidden).toBe(true);
  });

  it("mounts the toggle into the task bar and the panel onto the shell root (naslo-9o28c)", async () => {
    const shellRoot = document.createElement("section");
    document.body.append(shellRoot);
    const taskbar = document.createElement("header");
    shellRoot.append(taskbar);
    setTransferPanelHost(taskbar);
    ensureTransferPanelMounted();
    // The toggle lives IN the task bar (same container as the task center /
    // notification buttons); the PANEL hangs from the shell root — the
    // topbar is a z 20 stacking context, so a topbar-mounted panel's z
    // 5000 never competed with the windows' inline z (any window covered
    // the open panel after ~20 focus actions, desktop-shell 实测). The
    // shell-root anchor puts it in the same stacking family as the other
    // two panels.
    expect(taskbar.querySelector('[data-testid="transfer-panel-root"]')).not.toBeNull();
    expect(taskbar.contains(byTestId("transfer-panel-toggle"))).toBe(true);
    expect(shellRoot.contains(byTestId("transfer-panel"))).toBe(true);
    // Panel chrome unchanged: closed until toggled.
    expect(byTestId("transfer-panel").hidden).toBe(true);
    byTestId("transfer-panel-toggle").click();
    await flushMachine();
    expect(byTestId("transfer-panel").hidden).toBe(false);
  });

  it("without a registered host the entry falls back to document.body", () => {
    ensureTransferPanelMounted();
    expect(byTestId("transfer-panel-root").parentElement).toBe(document.body);
  });
});

describe("panel rows and badge", () => {
  it("badge counts only queued+active transfers", () => {
    ensureTransferPanelMounted();
    const active = push({ state: "active", sent: 10 });
    push({ state: "committed" });
    push({ state: "failed" });
    expect(byTestId("transfer-panel-count").textContent).toBe("1");
    transferStore.getState().patch(active, { state: "aborted" });
    expect(byTestId("transfer-panel-count").hidden).toBe(true);
  });

  it("renders name verbatim, state word from the catalog, and honest progress", () => {
    ensureTransferPanelMounted();
    const id = push({ state: "active", sent: 25 });
    expect(byTestId(`transfer-item-${id}`).getAttribute("data-state")).toBe("active");
    expect(byTestId(`transfer-name-${id}`).textContent).toBe("notes.txt"); // product data, verbatim
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.active"));
    expect(byTestId(`transfer-state-${id}`).getAttribute("data-i18n")).toBe("transfer.state.active");
    const progress = byTestId(`transfer-progress-${id}`);
    expect(progress.getAttribute("aria-valuenow")).toBe("25");
    expect(progress.style.width).toBe("25%");
    // Active rows: cancel available, no resume, no dismiss.
    expect(byTestId(`files-transfer-cancel-${id}`)).toBeDefined();
    expect(document.querySelector(`[data-testid="files-transfer-resume-${id}"]`)).toBeNull();
    expect(document.querySelector(`[data-testid="files-transfer-dismiss-${id}"]`)).toBeNull();
  });

  it("transfer progress rides the progressbar pattern, never a live announcement (naslo-ndr9.c)", async () => {
    ensureTransferPanelMounted();
    const id = push({ state: "active", sent: 25 });
    const row = byTestId(`transfer-item-${id}`);
    const progress = byTestId(`transfer-progress-${id}`);
    // Continuous transfer values are exposed as a progressbar
    // (min/max/now): the row carries NO aria-live surface, so a screen
    // reader never re-announces the row as bytes advance — only state
    // changes and failures announce (failures via role=alert, pinned in
    // the refusal legs below).
    expect(progress.getAttribute("role")).toBe("progressbar");
    expect(progress.getAttribute("aria-valuemin")).toBe("0");
    expect(progress.getAttribute("aria-valuemax")).toBe("100");
    expect(progress.getAttribute("aria-valuenow")).toBe("25");
    expect(row.getAttribute("aria-live")).toBeNull();
    expect(row.querySelector("[aria-live]")).toBeNull();
    // The frontier moves → valuenow tracks the authoritative `sent`
    // without any announcement surface appearing.
    transferStore.getState().patch(id, { sent: 80 });
    await flushMachine();
    expect(byTestId(`transfer-progress-${id}`).getAttribute("aria-valuenow")).toBe("80");
    expect(byTestId(`transfer-item-${id}`).querySelector("[aria-live]")).toBeNull();
  });

  it("an ACTIVE download reads Downloading, not Uploading (direction-aware state word)", () => {
    ensureTransferPanelMounted();
    const id = push({ kind: "download", state: "active", sent: 40, fileName: "dl.bin", path: "/dl.bin" });
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.downloading"));
    expect(byTestId(`transfer-state-${id}`).getAttribute("data-i18n")).toBe("transfer.state.downloading");
  });

  it("ACTIVE move/copy rows state their own verb; item counters drive the progressbar (naslo-s5747)", () => {
    ensureTransferPanelMounted();
    const moveId = push({ kind: "move", state: "active", sent: 2, totalSize: 5, fileName: "notes.txt", path: "/archive" });
    const copyId = push({ kind: "copy", state: "active", sent: 1, totalSize: 3, fileName: "2 items", path: "/backup" });
    expect(byTestId(`transfer-state-${moveId}`).textContent).toBe(translate("en", "transfer.state.moving"));
    expect(byTestId(`transfer-state-${moveId}`).getAttribute("data-i18n")).toBe("transfer.state.moving");
    expect(byTestId(`transfer-state-${copyId}`).textContent).toBe(translate("en", "transfer.state.copying"));
    // Progress is the Operation's own done/total counters — no fabricated
    // percentage beyond them.
    expect(byTestId(`transfer-progress-${moveId}`).getAttribute("aria-valuenow")).toBe("40");
    expect(byTestId(`transfer-progress-${copyId}`).getAttribute("aria-valuenow")).toBe("33");
  });

  it("aborted uploads get Resume; aborted downloads do not", () => {    ensureTransferPanelMounted();
    const up = push({ state: "aborted" });
    transferStore.getState().patch(up, { uploadUid: "u1" });
    const down = push({ kind: "download", state: "aborted", fileName: "dl.bin", path: "/dl.bin" });
    expect(byTestId(`files-transfer-resume-${up}`).textContent).toBe(translate("en", "transfer.action.resume"));
    expect(document.querySelector(`[data-testid="files-transfer-resume-${down}"]`)).toBeNull();
    expect(byTestId(`files-transfer-dismiss-${up}`).textContent).toBe(translate("en", "transfer.action.dismiss"));
  });

  it("failed uploads with a session address get Resume too (naslo-ku1q); failures without one do not", () => {
    ensureTransferPanelMounted();
    const withUid = push({ state: "failed", fileName: "net.txt", path: "/net.txt" });
    transferStore.getState().patch(withUid, {
      uploadUid: "u1",
      errorCode: "INTERNAL",
      errorMessage: "tus: failed to upload chunk at offset 0",
    });
    const noUid = push({ state: "failed", fileName: "occupied.txt", path: "/occupied.txt" });
    transferStore.getState().patch(noUid, {
      errorCode: "TARGET_OCCUPIED",
      errorMessage: "files: target already exists",
    });

    // The session address is the resumption authority — a failed row that
    // still has one keeps the verb; a creation-refused row (no session)
    // keeps dismiss only.
    expect(byTestId(`files-transfer-resume-${withUid}`).textContent).toBe(translate("en", "transfer.action.resume"));
    expect(document.querySelector(`[data-testid="files-transfer-resume-${noUid}"]`)).toBeNull();
    // The failed presentation itself is unchanged: refusal box + dismiss.
    expect(byTestId(`transfer-error-${withUid}`).getAttribute("role")).toBe("alert");
    expect(byTestId(`files-transfer-dismiss-${withUid}`)).toBeDefined();
  });

  it("failed rows show the verbatim refusal; terminal rows get dismiss only", () => {
    ensureTransferPanelMounted();
    const id = push({ state: "failed" });
    transferStore.getState().patch(id, { errorCode: "QUOTA_EXCEEDED", errorMessage: "files: quota exceeded" });
    const errBox = byTestId(`transfer-error-${id}`);
    expect(errBox.getAttribute("role")).toBe("alert");
    expect(errBox.textContent).toBe(
      `${translate("en", "error.inPlace.prefix")} QUOTA_EXCEEDED — files: quota exceeded`,
    );
    expect(byTestId(`files-transfer-dismiss-${id}`)).toBeDefined();
    expect(document.querySelector(`[data-testid="files-transfer-cancel-${id}"]`)).toBeNull();
  });

  it("uncertain rows render hint + refusal and are never success", () => {
    ensureTransferPanelMounted();
    const id = push({ state: "uncertain" });
    transferStore.getState().patch(id, {
      errorCode: "OPERATION_UNCERTAIN",
      errorMessage: "files: publish visibility window unproven",
    });
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.uncertain"));
    const errBox = byTestId(`transfer-error-${id}`);
    const hint = errBox.querySelector('[data-i18n="transfer.uncertain.hint"]');
    expect(hint?.textContent).toBe(en["transfer.uncertain.hint"]);
    expect(errBox.textContent).toContain("OPERATION_UNCERTAIN — files: publish visibility window unproven");
    // The error surface itself never carries buttons; this row has no
    // uploadUid (creation outcome lost), so no adjudication verb renders
    // anywhere either — uid-bearing rows get their verbs pinned below.
    expect(errBox.querySelectorAll("button")).toHaveLength(0);
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${id}"]`)).toBeNull();
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-abandon-${id}"]`)).toBeNull();
  });

  it("dismiss button removes the record through the runner", () => {
    ensureTransferPanelMounted();
    const id = push({ state: "committed" });
    byTestId(`files-transfer-dismiss-${id}`).click();
    expect(transferStore.getState().list().some((r) => r.id === id)).toBe(false);
    expect(document.querySelector(`[data-testid="transfer-item-${id}"]`)).toBeNull();
  });

  it("cancel button stops an active record (stop = stop, honest)", () => {
    ensureTransferPanelMounted();
    const id = push({ state: "active", sent: 40 });
    byTestId(`files-transfer-cancel-${id}`).click();
    const rec = transferStore.getState().list().find((r) => r.id === id);
    expect(rec?.state).toBe("aborted");
    expect(rec?.sent).toBe(40); // acknowledged progress preserved, never faked
  });
});

describe("rename-retry verb (naslo-w8r0v: TARGET_OCCUPIED rows)", () => {
  it("renders only for a failed upload carrying TARGET_OCCUPIED; other shapes get no verb", () => {
    ensureTransferPanelMounted();
    const occupied = push({ state: "failed", fileName: "occupied.txt", path: "/occupied.txt" });
    transferStore.getState().patch(occupied, {
      errorCode: "TARGET_OCCUPIED",
      errorMessage: "files: target already exists",
    });
    expect(byTestId(`files-transfer-rename-retry-${occupied}`).textContent).toBe(
      translate("en", "transfer.action.renameRetry"),
    );

    // A different failure code is not "occupied" — the verb would lie.
    const quota = push({ state: "failed", fileName: "quota.bin", path: "/quota.bin" });
    transferStore.getState().patch(quota, { errorCode: "QUOTA_EXCEEDED", errorMessage: "quota" });
    expect(document.querySelector(`[data-testid="files-transfer-rename-retry-${quota}"]`)).toBeNull();
    // Downloads have no rename dimension.
    const download = push({ kind: "download", state: "failed", fileName: "dl.bin", path: "/dl.bin" });
    transferStore.getState().patch(download, { errorCode: "TARGET_OCCUPIED", errorMessage: "x" });
    expect(document.querySelector(`[data-testid="files-transfer-rename-retry-${download}"]`)).toBeNull();
  });

  it("clicking dispatches the runner verb (a handle-less row lands its honest refusal)", async () => {
    ensureTransferPanelMounted();
    const id = push({ state: "failed", fileName: "occupied.txt", path: "/occupied.txt" });
    transferStore.getState().patch(id, {
      errorCode: "TARGET_OCCUPIED",
      errorMessage: "files: target already exists",
    });

    byTestId(`files-transfer-rename-retry-${id}`).click();
    await vi.waitFor(() => {
      expect(transferStore.getState().list().find((r) => r.id === id)?.errorCode).toBe("INTERNAL");
    });
    // No File handle in this panel-level flow: the runner's honest client
    // refusal replaces the row's answer (never a fake re-run).
    const rec = transferStore.getState().list().find((r) => r.id === id);
    expect(rec?.errorMessage).toContain("no longer available in this browser session");
  });
});

describe("restored-record note (naslo-kri7)", () => {
  it("renders the handle-lost note only on restored rows; leaving the restored state clears it", () => {
    ensureTransferPanelMounted();
    const id = push({ state: "aborted", sent: 40 });
    transferStore.getState().patch(id, { uploadUid: "u1", restored: true });

    const note = document.querySelector<HTMLElement>(`[data-testid="transfer-handle-note-${id}"]`);
    if (note === null) throw new Error("missing handle-lost note");
    expect(note.textContent).toBe(translate("en", "transfer.restored.note"));
    expect(note.getAttribute("data-i18n")).toBe("transfer.restored.note");
    // Exactly one note in the panel — non-restored rows carry none.
    expect(document.querySelectorAll('[data-testid^="transfer-handle-note-"]')).toHaveLength(1);

    // Leaving the restored presentation (e.g. a resume attempt) drops the
    // note with it — the row then renders its own honest answer.
    transferStore.getState().patch(id, { state: "failed", restored: undefined });
    expect(document.querySelector(`[data-testid="transfer-handle-note-${id}"]`)).toBeNull();
  });
});

describe("adjudication verbs (naslo-1a86)", () => {
  function jsonResponse(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }

  /** The only shape that carries the verbs: uncertain upload + uploadUid. */
  function uncertainUpload(): string {
    const id = push({ state: "uncertain", sent: 100 });
    transferStore.getState().patch(id, {
      uploadUid: "u1",
      errorCode: "OPERATION_UNCERTAIN",
      errorMessage: "COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/u1/adjudicate",
    });
    return id;
  }

  it("renders both verbs only for an uncertain upload with a session address", () => {
    ensureTransferPanelMounted();
    const id = uncertainUpload();
    expect(byTestId(`files-transfer-adjudicate-confirm-${id}`).textContent)
      .toBe(translate("en", "transfer.action.adjudicateConfirm"));
    expect(byTestId(`files-transfer-adjudicate-abandon-${id}`).textContent)
      .toBe(translate("en", "transfer.action.adjudicateAbandon"));
    // Non-uncertain / non-upload shapes carry no verbs.
    const failed = push({ state: "failed" });
    const abortedDown = push({ kind: "download", state: "aborted", fileName: "dl.bin", path: "/dl.bin" });
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${failed}"]`)).toBeNull();
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-abandon-${failed}"]`)).toBeNull();
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${abortedDown}"]`)).toBeNull();
  });

  it("clicking CONFIRM settles the row in place: committed state word, refusal box gone", async () => {
    ensureTransferPanelMounted();
    const id = uncertainUpload();
    let request: { url: string; method: string | undefined; body: string | undefined } | null = null;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      request = { url: String(input), method: init?.method, body: String(init?.body ?? "") };
      return jsonResponse(200, {
        uid: "u1", path: "docs/notes.txt", totalSize: 100,
        state: "COMMITTED", frontier: 100, revision: 3,
      });
    });

    byTestId(`files-transfer-adjudicate-confirm-${id}`).click();
    await vi.waitFor(() => {
      expect(transferStore.getState().list().find((r) => r.id === id)?.state).toBe("committed");
    });

    // The panel button dispatched the runner verb over the real wire shape.
    expect(request).toEqual({
      url: "/api/v1/uploads/u1/adjudicate",
      method: "POST",
      body: '{"decision":"CONFIRM"}',
    });
    // 结算成功 renders as the ordinary committed row: catalog state word,
    // no refusal box, verbs gone.
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.committed"));
    expect(document.querySelector(`[data-testid="transfer-error-${id}"]`)).toBeNull();
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${id}"]`)).toBeNull();
  });

  it("clicking ABANDON settles aborted and drops the resume verb", async () => {
    ensureTransferPanelMounted();
    const id = uncertainUpload();
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: "u1", path: "docs/notes.txt", totalSize: 100,
        state: "ABORTED", frontier: 100, revision: 4,
      }),
    );

    byTestId(`files-transfer-adjudicate-abandon-${id}`).click();
    await vi.waitFor(() => {
      expect(transferStore.getState().list().find((r) => r.id === id)?.state).toBe("aborted");
    });

    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.aborted"));
    // The server session is terminal: no resume, no adjudication verbs.
    expect(document.querySelector(`[data-testid="files-transfer-resume-${id}"]`)).toBeNull();
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${id}"]`)).toBeNull();
  });

  it("a refused CONFIRM keeps the row uncertain with the new verbatim answer (仍不确定)", async () => {
    ensureTransferPanelMounted();
    const id = uncertainUpload();
    fetchMock.mockImplementation(async () =>
      jsonResponse(503, {
        error: {
          code: "OPERATION_UNCERTAIN",
          message: "upload: the published effect cannot be re-derived; the session stays COMMIT_UNCERTAIN",
        },
      }),
    );

    byTestId(`files-transfer-adjudicate-confirm-${id}`).click();
    await vi.waitFor(() => {
      expect(byTestId(`transfer-error-${id}`).textContent)
        .toContain("upload: the published effect cannot be re-derived; the session stays COMMIT_UNCERTAIN");
    });

    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.uncertain"));
    // Verbs re-armed: the user may re-decide (e.g. ABANDON).
    expect((byTestId(`files-transfer-adjudicate-confirm-${id}`) as HTMLButtonElement).disabled).toBe(false);
  });
});

describe("operation-row adjudication (naslo-s5747)", () => {
  function jsonResponse(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }

  /** An operation-backed uncertain row: the observing window closed
   * before the Operation finished (teardown's verdict). */
  function uncertainOperation(kind: "move" | "copy" = "move"): string {
    const id = push({ kind, state: "uncertain", sent: 0, totalSize: 1, fileName: "notes.txt", path: "/copies" });
    transferStore.getState().patch(id, { operationUid: "op-1" });
    return id;
  }

  it("cancel on an operation mirror row goes to the real server cancel face, behind the confirm gate (naslo-g30og)", async () => {
    ensureTransferPanelMounted();
    const id = push({ kind: "move", state: "active", sent: 2, totalSize: 5, fileName: "notes.txt", path: "/archive" });
    transferStore.getState().patch(id, { operationUid: "op-7" });
    let saw = "";
    let method = "";
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      saw = String(input);
      method = init?.method ?? "GET";
      return jsonResponse(200, {
        uid: "op-7", kind: "files.move", target: "files/move/move-7",
        state: "cancelled", danger: "NORMAL", confirm: "NOT_REQUIRED",
        progressDone: 2, progressTotal: 5,
        createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
      });
    });

    byTestId(`files-transfer-cancel-${id}`).click();
    // Mirror-row cancel is a SERVER verb — it rides the same confirm gate
    // the task center uses, never a silent local abort.
    await vi.waitFor(() => expect(byTestId("confirm-dialog")).not.toBeNull());
    byTestId("confirm-ok").click();
    await vi.waitFor(() => {
      expect(transferStore.getState().list().find((r) => r.id === id)?.state).toBe("aborted");
    });
    expect(saw).toBe("/api/v1/operations/op-7/cancel");
    expect(method).toBe("POST");
  });

  it("an uncertain operation row carries the operation hint and the operation verbs; no uid → no verbs", () => {
    ensureTransferPanelMounted();
    const id = uncertainOperation();
    const hint = document.querySelector('[data-i18n="transfer.operation.uncertain.hint"]');
    expect(hint?.textContent).toBe(translate("en", "transfer.operation.uncertain.hint"));
    expect(byTestId(`files-transfer-adjudicate-confirm-${id}`).textContent)
      .toBe(translate("en", "transfer.action.operationConfirm"));
    expect(byTestId(`files-transfer-adjudicate-abandon-${id}`).textContent)
      .toBe(translate("en", "transfer.action.operationAbandon"));
    // An uncertain operation mirror WITHOUT its address renders no verbs
    // (无能力不显示入口) — the hint + refusal stand alone.
    const noUid = push({ kind: "copy", state: "uncertain", fileName: "x.bin", path: "/x" });
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${noUid}"]`)).toBeNull();
  });

  it("CONFIRM is one operation observation that lands the server's terminal answer (succeeded → committed)", async () => {
    ensureTransferPanelMounted();
    const id = uncertainOperation("copy");
    let saw = "";
    fetchMock.mockImplementation(async (input: unknown) => {
      saw = String(input);
      return jsonResponse(200, {
        uid: "op-1", kind: "files.copy", target: "files/copy/copy-1",
        state: "succeeded", danger: "NORMAL", confirm: "NOT_REQUIRED",
        progressDone: 1, progressTotal: 1,
        createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
      });
    });

    byTestId(`files-transfer-adjudicate-confirm-${id}`).click();
    await vi.waitFor(() => {
      expect(transferStore.getState().list().find((r) => r.id === id)?.state).toBe("committed");
    });
    expect(saw).toBe("/api/v1/operations/op-1");
    // Committed counters = the full progress evidence.
    const rec = transferStore.getState().list().find((r) => r.id === id);
    expect(rec?.sent).toBe(1);
    expect(rec?.totalSize).toBe(1);
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.committed"));
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${id}"]`)).toBeNull();
  });

  it("a failed observation lands failed with the verbatim errorMessage; the row never dresses up", async () => {
    ensureTransferPanelMounted();
    const id = uncertainOperation("move");
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: "op-1", kind: "files.move", target: "files/move/move-1",
        state: "failed", danger: "NORMAL", confirm: "NOT_REQUIRED",
        progressDone: 0, progressTotal: 1,
        errorMessage: "files: the destination exists; overwrite requires a re-authorized current target version",
        createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
      }),
    );

    byTestId(`files-transfer-adjudicate-confirm-${id}`).click();
    await vi.waitFor(() => {
      expect(transferStore.getState().list().find((r) => r.id === id)?.state).toBe("failed");
    });
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.failed"));
    expect(byTestId(`transfer-error-${id}`).textContent).toContain(
      "files: the destination exists; overwrite requires a re-authorized current target version",
    );
  });

  it("an interrupted (unproven) observation stays uncertain with the evidence; verbs re-arm", async () => {
    ensureTransferPanelMounted();
    const id = uncertainOperation();
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: "op-1", kind: "files.move", target: "files/move/move-1",
        state: "interrupted", danger: "NORMAL", confirm: "NOT_REQUIRED",
        progressDone: 0, progressTotal: 1,
        errorMessage: "files: the move was interrupted; holds retained",
        createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
      }),
    );

    byTestId(`files-transfer-adjudicate-confirm-${id}`).click();
    await vi.waitFor(() => {
      expect(byTestId(`transfer-error-${id}`).textContent).toContain("the move was interrupted; holds retained");
    });
    // interrupted is NOT terminal server-side — the row stays uncertain,
    // never folded into a failure word (§9).
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.uncertain"));
    expect((byTestId(`files-transfer-adjudicate-confirm-${id}`) as HTMLButtonElement).disabled).toBe(false);
  });

  it("ABANDON stops tracking: the mirror row is removed (the Operation remains the server's fact)", async () => {
    ensureTransferPanelMounted();
    const id = uncertainOperation();
    byTestId(`files-transfer-adjudicate-abandon-${id}`).click();
    expect(transferStore.getState().list().some((r) => r.id === id)).toBe(false);
    expect(document.querySelector(`[data-testid="transfer-item-${id}"]`)).toBeNull();
  });

  it("a refused observation keeps the row uncertain with the verbatim refusal; verbs re-arm", async () => {
    ensureTransferPanelMounted();
    const id = uncertainOperation();
    fetchMock.mockImplementation(async () =>
      jsonResponse(500, { error: { code: "SERVER_BUSY", message: "operations: the reader is busy; retry" } }),
    );

    byTestId(`files-transfer-adjudicate-confirm-${id}`).click();
    await vi.waitFor(() => {
      expect(byTestId(`transfer-error-${id}`).textContent).toContain("operations: the reader is busy; retry");
    });
    expect(byTestId(`transfer-state-${id}`).textContent).toBe(translate("en", "transfer.state.uncertain"));
    expect((byTestId(`files-transfer-adjudicate-abandon-${id}`) as HTMLButtonElement).disabled).toBe(false);
  });
});
