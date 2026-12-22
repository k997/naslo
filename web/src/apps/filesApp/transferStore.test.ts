/*
 * Transfer store persistence tests (naslo-kri7): aborted/uncertain upload
 * records survive a page reload as METADATA (localStorage) and come back
 * marked `restored` — handle not recoverable, server-side session fact
 * kept visible. The reload itself is simulated for real: vi.resetModules
 * + dynamic import rebuild the module graph (a fresh store singleton
 * whose module-load rehydrate runs against the persisted payload).
 *
 * Pins:
 *  - restorable set: uploads with an uploadUid in aborted/uncertain ONLY;
 *    the persisted payload carries metadata keys ONLY (no File handle —
 *    a handle cannot cross a reload and must never be faked);
 *  - reload rebuild: record visible again, `restored: true`, same facts;
 *  - a restored row's resume attempt refuses honestly (no handle) through
 *    the fresh runner module;
 *  - dismiss drops the record from storage; corrupt payload is refused
 *    whole — no invented rows.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { transferStore, rehydrateTransfers, type TransferInit } from "./transferStore.ts";

const PERSIST_KEY = "naslo.transferRecords.v1";

beforeEach(() => {
  localStorage.clear();
  transferStore.setState({ transfers: [] });
});

afterEach(() => {
  vi.resetModules();
  vi.unstubAllGlobals();
});

function uploadInit(overrides?: Partial<TransferInit>): TransferInit {
  return {
    kind: "upload",
    rootId: "spc-files-test",
    path: "/docs/notes.txt",
    fileName: "notes.txt",
    totalSize: 100,
    sent: 40,
    state: "aborted",
    uploadUid: "u1",
    ...overrides,
  };
}

function persistedPayload(): { v: number; records: Array<Record<string, unknown>> } {
  const raw = localStorage.getItem(PERSIST_KEY);
  if (raw === null) throw new Error("missing persisted payload");
  return JSON.parse(raw) as { v: number; records: Array<Record<string, unknown>> };
}

/** The real reload: rebuild the module graph so a FRESH store singleton
 * loads (its module-load rehydrate runs against the payload left by the
 * "previous page"). Returns the fresh modules' handles. */
async function reloadPage(): Promise<{
  store: typeof transferStore;
  runner: typeof import("./transferRunner.ts");
  panel: typeof import("./transferPanel.ts");
}> {
  vi.resetModules();
  const storeMod = await import("./transferStore.ts");
  const runnerMod = await import("./transferRunner.ts");
  const panelMod = await import("./transferPanel.ts");
  return { store: storeMod.transferStore, runner: runnerMod, panel: panelMod };
}

describe("restorable set (what persists)", () => {
  it("persists aborted/uncertain uploads with a session address and metadata ONLY", () => {
    transferStore.getState().enqueue(uploadInit({ state: "aborted", sent: 40 }));
    transferStore.getState().enqueue(
      uploadInit({ state: "uncertain", sent: 100, uploadUid: "u2", errorCode: "OPERATION_UNCERTAIN", errorMessage: "COMMIT_UNCERTAIN" }),
    );

    const payload = persistedPayload();
    expect(payload.v).toBe(1);
    expect(payload.records).toHaveLength(2);
    const first = payload.records[0] as Record<string, unknown>;
    // Metadata keys ONLY — a File handle cannot be persisted and a
    // placeholder must not pretend otherwise.
    expect(Object.keys(first).sort()).toEqual(
      ["fileName", "id", "path", "rootId", "sent", "state", "totalSize", "uploadUid", "kind"].sort(),
    );
    expect(first["uploadUid"]).toBe("u1");
    expect(first["state"]).toBe("aborted");
    expect(first["sent"]).toBe(40);
  });

  it("never persists queued/active/committed/failed rows, handle-less rows, or downloads", () => {
    transferStore.getState().enqueue(uploadInit({ state: "queued" }));
    transferStore.getState().enqueue(uploadInit({ state: "active", sent: 10 }));
    transferStore.getState().enqueue(uploadInit({ state: "committed", sent: 100 }));
    transferStore.getState().enqueue(uploadInit({ state: "failed", uploadUid: undefined }));
    transferStore.getState().enqueue(uploadInit({ state: "aborted", uploadUid: undefined }));
    transferStore.getState().enqueue(
      uploadInit({ kind: "download", state: "aborted", uploadUid: undefined, fileName: "dl.bin", path: "/dl.bin" }),
    );

    expect(persistedPayload().records).toHaveLength(0);
  });
});

describe("reload rebuild (naslo-kri7 acceptance)", () => {
  it("中止 → reload（store 重建）→ 记录可见且标注句柄不可恢复", async () => {
    const id = transferStore.getState().enqueue(uploadInit({ state: "aborted", sent: 40, uploadUid: "u1" }));
    expect(localStorage.getItem(PERSIST_KEY)).not.toBeNull();

    const { store } = await reloadPage();

    const records = store.getState().list();
    expect(records).toHaveLength(1);
    const rec = records[0] as typeof records[number];
    expect(rec.id).toBe(id);
    expect(rec.restored).toBe(true);
    // The facts survived: same session address, path, honest frontier.
    expect(rec.uploadUid).toBe("u1");
    expect(rec.path).toBe("/docs/notes.txt");
    expect(rec.sent).toBe(40);
    expect(rec.state).toBe("aborted");
    // The restored flag is runtime-only — the persisted payload never
    // carries it back out.
    expect(persistedPayload().records).toHaveLength(1);
    expect(Object.hasOwn(persistedPayload().records[0] as object, "restored")).toBe(false);
  });

  it("restored panel row renders the handle-lost note with the server-session fact", async () => {
    transferStore.getState().enqueue(uploadInit({ state: "aborted", sent: 40, uploadUid: "u1" }));
    document.body.innerHTML = "";

    const { store, panel } = await reloadPage();
    panel.ensureTransferPanelMounted();

    const [rec] = store.getState().list();
    const note = document.querySelector<HTMLElement>(`[data-testid="transfer-handle-note-${rec?.id}"]`);
    if (note === null) throw new Error("missing handle-lost note");
    const { translate } = await import("../../i18n.ts");
    expect(note.textContent).toBe(translate("en", "transfer.restored.note"));
    // Non-restored rows carry no note (the sibling fresh store has exactly
    // the restored record — the note count is exactly one).
    expect(document.querySelectorAll('[data-testid^="transfer-handle-note-"]')).toHaveLength(1);

    panel.destroyTransferPanel();
  });

  it("a restored row's resume attempt refuses honestly — no handle, no invented server reason", async () => {
    transferStore.getState().enqueue(uploadInit({ state: "aborted", sent: 40, uploadUid: "u1" }));

    const { store, runner } = await reloadPage();
    const [rec] = store.getState().list();
    if (rec === undefined) throw new Error("missing restored record");
    runner.resumeTransfer(rec.id);

    await vi.waitFor(() => {
      expect(store.getState().list().find((r) => r.id === rec.id)?.state).toBe("failed");
    });
    const failed = store.getState().list().find((r) => r.id === rec.id);
    expect(failed?.errorCode).toBe("INTERNAL");
    expect(failed?.errorMessage).toBe("the source file is no longer available in this browser session");
    // Leaving the restored presentation: the note is gone with it.
    expect(failed?.restored).toBeUndefined();
  });

  it("a restored UNCERTAIN row keeps its adjudication verbs (adjudication needs no handle)", async () => {
    transferStore.getState().enqueue(
      uploadInit({ state: "uncertain", sent: 100, uploadUid: "u1", errorCode: "OPERATION_UNCERTAIN", errorMessage: "COMMIT_UNCERTAIN" }),
    );

    const { store, panel } = await reloadPage();
    panel.ensureTransferPanelMounted();
    const [rec] = store.getState().list();
    expect(rec?.state).toBe("uncertain");
    expect(rec?.restored).toBe(true);
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${rec?.id}"]`)).not.toBeNull();

    panel.destroyTransferPanel();
  });
});

describe("lifecycle and honest degradation", () => {
  it("dismiss removes the record from storage too", async () => {
    const id = transferStore.getState().enqueue(uploadInit({ state: "aborted", sent: 40 }));
    expect(persistedPayload().records).toHaveLength(1);

    const { runner } = await reloadPage();
    // Dismiss through the (fresh) runner's real control surface.
    const [rec] = await import("./transferStore.ts").then((m) => m.transferStore.getState().list());
    runner.dismissTransfer(rec?.id ?? id);

    const payload = persistedPayload().records;
    expect(payload).toHaveLength(0);
  });

  it("a corrupt payload is refused whole — no invented rows", async () => {
    localStorage.setItem(PERSIST_KEY, "{not json");
    expect(rehydrateTransfers()).toBe(0);
    expect(transferStore.getState().list()).toHaveLength(0);

    // Valid envelope, invalid record (state outside the vocabulary):
    // still refused whole, never partially guessed.
    localStorage.setItem(PERSIST_KEY, JSON.stringify({
      v: 1,
      records: [
        uploadInit({ state: "aborted" }),
        { ...uploadInit({ state: "active" }), id: "evil" },
      ],
    }));
    expect(rehydrateTransfers()).toBe(0);
    expect(transferStore.getState().list()).toHaveLength(0);

    // Unknown version: refused.
    localStorage.setItem(PERSIST_KEY, JSON.stringify({ v: 2, records: [uploadInit({ state: "aborted" })] }));
    expect(rehydrateTransfers()).toBe(0);
  });

  it("re-entrant rehydrate never duplicates records (id merge)", () => {
    transferStore.getState().enqueue(uploadInit({ state: "aborted" }));
    expect(rehydrateTransfers()).toBe(0); // id already present
    expect(transferStore.getState().list()).toHaveLength(1);
  });

  it("teardown clear drops the persisted key but keeps the in-memory rows (naslo-sw06)", async () => {
    const id = transferStore.getState().enqueue(uploadInit({ state: "aborted", sent: 40 }));
    expect(localStorage.getItem(PERSIST_KEY)).not.toBeNull();

    // The shell's logout/401 teardown: clear the storage, rows survive.
    const { clearTransferPersistence } = await import("./transferStore.ts");
    clearTransferPersistence();
    expect(localStorage.getItem(PERSIST_KEY)).toBeNull();
    expect(transferStore.getState().list()).toHaveLength(1);

    // A later page load rehydrates NOTHING — the next login on a shared
    // browser starts without the previous user's upload facts.
    const { store } = await reloadPage();
    expect(store.getState().list()).toHaveLength(0);

    // The unchanged restorable set stays skipped: an unrelated patch on
    // this page must not quietly re-record the cleared payload.
    transferStore.getState().patch(id, { sent: 40 });
    expect(localStorage.getItem(PERSIST_KEY)).toBeNull();
  });
});
