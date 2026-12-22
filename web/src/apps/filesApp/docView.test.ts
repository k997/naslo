/*
 * Document surface save-flow tests (naslo-ajyh + naslo-98xy contract).
 * The viewer leg is a mock (the CodeMirror/pdf/xlsx libraries have their
 * own concerns; what is pinned here is the SURFACE's conditional-save
 * orchestration):
 *   - load: stat → read → viewer mount, save disabled until dirty;
 *   - save success: base token + bytes posted, fresh evidence adopted,
 *     onSaved fired;
 *   - 409 conflict: the in-place panel with three actions; 覆盖保存
 *     re-observes and posts against the fresh version;
 *   - OBJECT_TOKEN_EXPIRED: re-observe → same modTime → one silent retry
 *     with the fresh token; moved mtime → the conflict panel, no retry;
 *   - 404 gone: the copy path routes the buffer into a TUS upload;
 *   - close: dirty edits ask first; a clean surface closes straight.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../../api/client.ts";
import { resetPreviewCapabilitiesForTest } from "./preview.ts";

const statFile = vi.hoisted(() => vi.fn());
const readFileRaw = vi.hoisted(() => vi.fn());
const updateFileContent = vi.hoisted(() => vi.fn());
const enqueueUpload = vi.hoisted(() => vi.fn());
const viewerGetContent = vi.hoisted(() => vi.fn<() => Uint8Array>());
const viewerDestroy = vi.hoisted(() => vi.fn());
const onChangeRef = vi.hoisted(() => ({ fire: () => {} }));
const notifyFn = vi.hoisted(() => vi.fn());
const confirmRef = vi.hoisted(() => ({ value: true }));
const promptRef = vi.hoisted(() => ({ value: null as string | null }));

vi.mock("../../api/files.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/files.ts")>();
  return {
    ...actual,
    statFile: statFile,
    readFile: readFileRaw,
    updateFileContent: updateFileContent,
  };
});
vi.mock("./transferRunner.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./transferRunner.ts")>();
  return { ...actual, enqueueUpload: enqueueUpload };
});
vi.mock("../../ui/confirm.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../ui/confirm.ts")>();
  return { ...actual, confirmDialog: () => Promise.resolve(confirmRef.value) };
});
vi.mock("../../ui/prompt.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../ui/prompt.ts")>();
  return { ...actual, promptDialog: () => Promise.resolve(promptRef.value) };
});
vi.mock("../../ui/notify.ts", () => ({ notify: notifyFn }));
const officeSessionFn = vi.hoisted(() => vi.fn());
const officeDestroy = vi.hoisted(() => vi.fn());
const officeIsDirty = vi.hoisted(() => vi.fn(() => false));
const officeStatusCb = vi.hoisted(() => ({ fire: (_text: string, _isError: boolean) => {} }));
const officeMountRef = vi.hoisted(() => ({ rejectWith: null as unknown }));
vi.mock("../../api/office.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/office.ts")>();
  return { ...actual, createOfficeSession: officeSessionFn };
});
vi.mock("./viewers/officeViewer.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./viewers/officeViewer.ts")>();
  return {
    ...actual,
    mountOfficeViewer: async (
      container: HTMLElement,
      o: { winId: string; onStatus: (text: string, isError: boolean) => void },
    ) => {
      if (officeMountRef.rejectWith !== null) throw officeMountRef.rejectWith;
      // 真实适配器挂 DS 宿主;mock 挂同 testid 形状的锚点(mount 断言
      // 有节点可寻)。
      const d = document.createElement("div");
      d.className = "files-doc-office";
      d.dataset["testid"] = `files-doc-office-${o.winId}`;
      container.replaceChildren(d);
      officeStatusCb.fire = o.onStatus;
      return { destroy: officeDestroy, isDirty: officeIsDirty };
    },
  };
});
vi.mock("./viewers/textViewer.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./viewers/textViewer.ts")>();
  return {
    ...actual,
    mountTextViewer: async (container: HTMLElement, o: { winId: string; onChange: () => void }) => {
      onChangeRef.fire = o.onChange;
      // The real viewer appends the editor surface; the mock renders the
      // same testid anchor so the mount assertion has a node to find.
      const d = document.createElement("div");
      d.className = "files-doc-editor";
      d.dataset["testid"] = `files-doc-editor-${o.winId}`;
      container.replaceChildren(d);
      return { destroy: viewerDestroy, getContent: viewerGetContent };
    },
  };
});

import { renderDocView, type DocContext, type DocController } from "./docView.ts";

function apiError(status: number, code: string, message = "refused"): ApiError {
  return new ApiError(status, { code: code as never, message });
}

function makeCtx(overrides: Partial<DocContext> = {}): DocContext {
  return {
    winId: "w1",
    rootId: "sp1",
    displayPath: "/docs/note.txt",
    wirePath: "docs/note.txt",
    name: "note.txt",
    size: 5,
    viewer: "text",
    editable: true,
    onSaved: vi.fn(),
    onDownload: vi.fn(),
    onClose: vi.fn(),
    ...overrides,
  };
}

async function mount(ctx: DocContext = makeCtx()): Promise<{ ctl: DocController; host: HTMLElement; ctx: DocContext }> {
  const host = document.createElement("div");
  document.body.append(host);
  const ctl = renderDocView(host, ctx);
  // Let the load chain (stat → read → viewer mount) settle.
  await vi.waitFor(() => {
    if (host.querySelector(".files-doc-editor") === null) throw new Error("not mounted");
  });
  return { ctl, host, ctx };
}

/** Marks the editor buffer dirty exactly like a real CodeMirror edit. */
function type(): void {
  onChangeRef.fire();
}

function saveButton(host: HTMLElement): HTMLButtonElement {
  const btn = host.querySelector<HTMLButtonElement>('[data-testid="files-doc-save-w1"]');
  if (btn === null) throw new Error("save button missing");
  return btn;
}

beforeEach(() => {
  vi.clearAllMocks();
  confirmRef.value = true;
  promptRef.value = null;
  statFile.mockResolvedValue({
    name: "note.txt", path: "docs/note.txt", isDir: false, size: 5,
    modTime: "2026-10-25T08:00:00Z", objectToken: "tok-base",
  });
  readFileRaw.mockResolvedValue(new Response("hello", { status: 200 }));
  updateFileContent.mockResolvedValue({
    rootId: "sp1", path: "docs/note.txt", size: 9,
    objectToken: "tok-new", etag: '"f-1"', modTime: "2026-10-25T09:00:00Z",
  });
  viewerGetContent.mockReturnValue(new TextEncoder().encode("hello edit"));
  resetPreviewCapabilitiesForTest();
});

afterEach(() => {
  for (const node of Array.from(document.body.children)) node.remove();
});

describe("docView save flow", () => {
  it("stats first, reads with the fresh token, mounts the editor; save is disabled until dirty", async () => {
    const { host } = await mount();
    expect(statFile).toHaveBeenCalledWith({ rootId: "sp1", path: "docs/note.txt" }, expect.anything());
    expect(readFileRaw).toHaveBeenCalledWith(
      { rootId: "sp1", path: "docs/note.txt", objectToken: "tok-base" },
      expect.anything(),
    );
    const save = saveButton(host);
    expect(save.disabled).toBe(true);
    expect(save.hidden).toBe(false);
  });

  it("posts the editor bytes with the base token and adopts the fresh evidence on success", async () => {
    const { host, ctx } = await mount();
    type();
    expect(saveButton(host).disabled).toBe(false);
    saveButton(host).click();
    await vi.waitFor(() => expect(updateFileContent).toHaveBeenCalledTimes(1));
    expect(updateFileContent).toHaveBeenCalledWith(
      {
        rootId: "sp1",
        path: "docs/note.txt",
        objectToken: "tok-base",
        content: new TextEncoder().encode("hello edit"),
      },
      expect.anything(),
    );
    await vi.waitFor(() => {
      // The status renders LOCAL clock time (product presentation).
      const local = new Date("2026-10-25T09:00:00Z");
      const hh = String(local.getHours()).padStart(2, "0");
      const mm = String(local.getMinutes()).padStart(2, "0");
      expect(host.querySelector('[data-testid="files-doc-status-w1"]')!.textContent).toContain(`${hh}:${mm}`);
    });
    expect(ctx.onSaved).toHaveBeenCalledWith(expect.objectContaining({ objectToken: "tok-new", size: 9 }));
    expect(saveButton(host).disabled).toBe(true);
  });

  it("opens the conflict panel on 409; overwrite re-observes and posts the fresh token", async () => {
    updateFileContent.mockRejectedValueOnce(apiError(409, "RESOURCE_VERSION_CONFLICT"));
    const { host } = await mount();
    type();
    saveButton(host).click();
    await vi.waitFor(() => {
      expect(host.querySelector('[data-testid="files-doc-conflict-w1"]')).not.toBeNull();
    });
    expect(host.querySelector('[data-testid="files-doc-conflict-reload-w1"]')).not.toBeNull();
    expect(host.querySelector('[data-testid="files-doc-conflict-copy-w1"]')).not.toBeNull();
    expect(host.querySelector('[data-testid="files-doc-conflict-overwrite-w1"]')).not.toBeNull();
    // 覆盖保存 = re-observe, then update against the fresh version.
    statFile.mockResolvedValueOnce({
      name: "note.txt", path: "docs/note.txt", isDir: false, size: 100,
      modTime: "2026-10-25T10:00:00Z", objectToken: "tok-fresh",
    });
    host.querySelector<HTMLButtonElement>('[data-testid="files-doc-conflict-overwrite-w1"]')!.click();
    await vi.waitFor(() => expect(updateFileContent).toHaveBeenCalledTimes(2));
    expect(updateFileContent).toHaveBeenLastCalledWith(
      expect.objectContaining({ objectToken: "tok-fresh" }),
      expect.anything(),
    );
    await vi.waitFor(() => {
      expect(host.querySelector('[data-testid="files-doc-conflict-w1"]')).toBeNull();
    });
  });

  it("retries once with a refreshed token when only the token expired; conflicts when the mtime moved", async () => {
    updateFileContent.mockRejectedValueOnce(apiError(410, "OBJECT_TOKEN_EXPIRED"));
    const { host } = await mount();
    type();
    saveButton(host).click();
    // Same modTime = untouched: one silent retry with the fresh token.
    statFile.mockResolvedValueOnce({
      name: "note.txt", path: "docs/note.txt", isDir: false, size: 5,
      modTime: "2026-10-25T08:00:00Z", objectToken: "tok-refreshed",
    });
    await vi.waitFor(() => expect(updateFileContent).toHaveBeenCalledTimes(2));
    expect(updateFileContent).toHaveBeenLastCalledWith(
      expect.objectContaining({ objectToken: "tok-refreshed" }),
      expect.anything(),
    );
    expect(host.querySelector('[data-testid="files-doc-conflict-w1"]')).toBeNull();

    // A moved mtime is a real change: the honest conflict panel, no retry.
    updateFileContent.mockRejectedValueOnce(apiError(410, "OBJECT_TOKEN_EXPIRED"));
    statFile.mockResolvedValueOnce({
      name: "note.txt", path: "docs/note.txt", isDir: false, size: 100,
      modTime: "2026-10-25T11:00:00Z", objectToken: "tok-other",
    });
    type();
    saveButton(host).click();
    await vi.waitFor(() => {
      expect(host.querySelector('[data-testid="files-doc-conflict-w1"]')).not.toBeNull();
    });
    expect(updateFileContent).toHaveBeenCalledTimes(3);
    expect(host.querySelector('[data-testid="files-doc-status-w1"]')!.textContent).not.toContain("Saved");
  });

  it("offers the copy upload when the file is gone; the copy lands as a TUS transfer", async () => {
    updateFileContent.mockRejectedValueOnce(apiError(404, "NOT_FOUND"));
    const { host } = await mount();
    type();
    saveButton(host).click();
    await vi.waitFor(() => {
      expect(host.querySelector('[data-testid="files-doc-gone-w1"]')).not.toBeNull();
    });
    // The pre-check stats the candidate first; NOT_FOUND = the name is free.
    statFile.mockRejectedValueOnce(apiError(404, "NOT_FOUND"));
    promptRef.value = "note (copy).txt";
    host.querySelector<HTMLButtonElement>('[data-testid="files-doc-gone-copy-w1"]')!.click();
    await vi.waitFor(() => expect(enqueueUpload).toHaveBeenCalledTimes(1));
    const [file, rootId, dir] = enqueueUpload.mock.calls[0] as [File, string, string];
    expect(file.name).toBe("note (copy).txt");
    expect(rootId).toBe("sp1");
    expect(dir).toBe("/docs");
    expect(notifyFn).toHaveBeenCalled();
    expect(host.querySelector('[data-testid="files-doc-gone-w1"]')).toBeNull();
  });

  it("pre-checks the copy name: an existing target refuses before any transfer", async () => {
    updateFileContent.mockRejectedValueOnce(apiError(404, "NOT_FOUND"));
    const { host } = await mount();
    type();
    saveButton(host).click();
    await vi.waitFor(() => {
      expect(host.querySelector('[data-testid="files-doc-gone-w1"]')).not.toBeNull();
    });
    // The default stat mock resolves = the candidate name is taken.
    promptRef.value = "note.txt";
    host.querySelector<HTMLButtonElement>('[data-testid="files-doc-gone-copy-w1"]')!.click();
    await vi.waitFor(() => expect(notifyFn).toHaveBeenCalled());
    expect(String(notifyFn.mock.calls[0]?.[0])).toContain("note.txt");
    expect(enqueueUpload).not.toHaveBeenCalled();
    // The gone panel stays open: the buffer is still saveable as a copy.
    expect(host.querySelector('[data-testid="files-doc-gone-w1"]')).not.toBeNull();
  });

  it("proceeds to the copy upload when the pre-checked name is free", async () => {
    updateFileContent.mockRejectedValueOnce(apiError(404, "NOT_FOUND"));
    const { host } = await mount();
    type();
    saveButton(host).click();
    await vi.waitFor(() => {
      expect(host.querySelector('[data-testid="files-doc-gone-w1"]')).not.toBeNull();
    });
    statFile.mockRejectedValueOnce(apiError(404, "NOT_FOUND")); // candidate name is free
    promptRef.value = "note (copy).txt";
    host.querySelector<HTMLButtonElement>('[data-testid="files-doc-gone-copy-w1"]')!.click();
    await vi.waitFor(() => expect(enqueueUpload).toHaveBeenCalledTimes(1));
    const [file] = enqueueUpload.mock.calls[0] as [File, string, string];
    expect(file.name).toBe("note (copy).txt");
  });

  it("asks before discarding dirty edits on close; closes straight when clean", async () => {
    const { ctl, ctx } = await mount();
    ctl.handleClose();
    await vi.waitFor(() => expect(ctx.onClose).toHaveBeenCalledTimes(1));

    // Dirty close routes through the confirm; declining keeps the surface.
    type();
    confirmRef.value = false;
    ctl.handleClose();
    await vi.waitFor(() => expect(confirmRef.value).toBe(false));
    expect(ctx.onClose).toHaveBeenCalledTimes(1);
    confirmRef.value = true;
    ctl.handleClose();
    await vi.waitFor(() => expect(ctx.onClose).toHaveBeenCalledTimes(2));
  });
});

/* --- office engine leg (naslo-wsgw7) ---------------------------------------- */

// (会话请求经适配器内部发生,createOfficeSession 由 officeViewer.test
// 钉;此处 mock 掉适配器本身。)

describe("doc surface office leg", () => {
  beforeEach(() => {
    officeMountRef.rejectWith = null;
  });

  function makeOfficeCtx(): DocContext {
    return makeCtx({
      viewer: "office",
      editable: true,
      name: "report.docx",
      displayPath: "/docs/report.docx",
      wirePath: "docs/report.docx",
      size: 12,
    });
  }

  async function mountOffice(): Promise<{ ctl: DocController; host: HTMLElement; ctx: DocContext }> {
    const ctx = makeOfficeCtx();
    const host = document.createElement("div");
    document.body.append(host);
    const ctl = renderDocView(host, ctx);
    await vi.waitFor(() => {
      if (host.querySelector(".files-doc-office") === null) throw new Error("office leg not settled");
    });
    return { ctl, host, ctx };
  }

  it("opens the engine session directly — no stat/read prelude, no buffer save", async () => {
    officeSessionFn.mockResolvedValue({
      apiScriptUrl: "http://ds.invalid/web-apps/apps/api/documents/api.js",
      editor: { documentType: "word", document: { key: "k" }, editorConfig: {} },
      token: "tok",
      documentServerVersion: "10.0.0.169",
    });
    const { host } = await mountOffice();
    // 会话即观察:轻量面的 stat/read 两跳不再走(engine 会话自己带
    // 版本钉);缓冲保存面整个退出工具栏。
    expect(statFile).not.toHaveBeenCalled();
    expect(readFileRaw).not.toHaveBeenCalled();
    const save = host.querySelector<HTMLButtonElement>('[data-testid="files-doc-save-w1"]');
    const mode = host.querySelector<HTMLButtonElement>('[data-testid="files-doc-mode-w1"]');
    expect(save?.hidden).toBe(true);
    expect(mode?.hidden).toBe(true);
  });

  it("renders a session refusal verbatim and offers retry", async () => {
    // 拒绝经适配器(会话请求是适配器内部事实)——typed 应答逐字呈现。
    officeMountRef.rejectWith = apiError(409, "DEPENDENCY_BLOCKED",
      "office: no document server is connected; connect one in Settings");
    const host = document.createElement("div");
    document.body.append(host);
    renderDocView(host, makeOfficeCtx());
    await vi.waitFor(() => {
      const box = host.querySelector('[data-testid="files-doc-load-error-w1"]');
      if (box === null) throw new Error("refusal not rendered");
    });
    expect(host.textContent).toContain("office: no document server is connected; connect one in Settings");
    expect(host.textContent).toContain("DEPENDENCY_BLOCKED");
    officeMountRef.rejectWith = null;
  });

  it("DS status events land in the status line verbatim", async () => {
    officeSessionFn.mockResolvedValue({
      apiScriptUrl: "http://ds.invalid/web-apps/apps/api/documents/api.js",
      editor: { documentType: "word", document: { key: "k" }, editorConfig: {} },
      token: "tok",
      documentServerVersion: "10.0.0.169",
    });
    await mountOffice();
    officeStatusCb.fire("the document could not be saved", true);
    const status = document.querySelector('[data-testid="files-doc-status-w1"]');
    expect(status?.textContent).toBe("the document could not be saved");
    expect(status?.getAttribute("data-kind")).toBe("error");
  });

  it("closes without the dirty confirm — DS lands the save callback server-side", async () => {
    officeSessionFn.mockResolvedValue({
      apiScriptUrl: "http://ds.invalid/web-apps/apps/api/documents/api.js",
      editor: { documentType: "word", document: { key: "k" }, editorConfig: {} },
      token: "tok",
      documentServerVersion: "10.0.0.169",
    });
    const { ctl, ctx } = await mountOffice();
    officeIsDirty.mockReturnValue(true); // DS 报告有未保存更改
    const consumed = ctl.handleClose();
    expect(consumed).toBe(true);
    // 关闭不问缓冲确认(DS 的 destroyEditor 会触发服务端保存回调,
    // 实测钉死);宿主随后拆面时适配器收到 destroy 且 onClose 生效。
    ctl.destroy();
    expect(officeDestroy).toHaveBeenCalled();
    expect(ctx.onClose).toHaveBeenCalledTimes(1);
  });
});
