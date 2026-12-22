/*
 * ONLYOFFICE adapter tests (naslo-wsgw7). The DS script and the editor
 * global are faked at the browser boundary (jsdom never loads dynamic
 * scripts; the test fires the load event and plants window.DocsAPI).
 * What is pinned: the session facts flow into DocEditor VERBATIM
 * (config + token untouched — the backend owns every field), the api.js
 * script loads once per origin, DS events drive the status callback,
 * and destroyEditor closes the session without throwing after teardown.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// mountOfficeViewer 在每个测试内动态导入(见 loadAdapter):脚本是每
// 源一次的模块级缓存,resetModules 让测试之间互不共享。
async function loadAdapter(): Promise<typeof import("./officeViewer.ts")> {
  return await import("./officeViewer.ts");
}

const createOfficeSession = vi.hoisted(() => vi.fn());

vi.mock("../../../api/office.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../../api/office.ts")>();
  return { ...actual, createOfficeSession: createOfficeSession };
});

const SESSION = {
  apiScriptUrl: "http://ds.example/web-apps/apps/api/documents/api.js",
  editor: {
    documentType: "word",
    document: {
      fileType: "docx",
      key: "k1",
      title: "test.docx",
      url: "http://naslo.invalid/api/v1/office/doc?ot=abc",
      permissions: { edit: true },
    },
    editorConfig: {
      callbackUrl: "http://naslo.invalid/api/v1/office/callback?ot=abc",
      lang: "zh-CN",
      mode: "edit",
    },
  },
  token: "tok",
  documentServerVersion: "10.0.0.169",
};

/** Plants a DocsAPI fake and fires the load event on the injected script
 * (jsdom never loads src scripts). Returns the captured constructor. */
function plantDocsAPI(): { configs: Record<string, unknown>[]; instances: { destroyed: boolean }[] } {
  const configs: Record<string, unknown>[] = [];
  const instances: { destroyed: boolean }[] = [];
  (window as unknown as { DocsAPI?: unknown }).DocsAPI = class {
    cfg: Record<string, unknown>;
    destroyed: boolean;
    constructor(_el: string, cfg: Record<string, unknown>) {
      this.cfg = cfg;
      this.destroyed = false;
      configs.push(cfg);
      instances.push(this);
    }
    destroyEditor(): void {
      this.destroyed = true;
    }
  };
  const observer = new MutationObserver((mutations) => {
    for (const m of mutations) {
      for (const node of m.addedNodes) {
        if (node instanceof HTMLScriptElement && node.src !== "") {
          // 让 loader 的 promise 在当前微任务之后解决。
          setTimeout(() => node.dispatchEvent(new Event("load")), 0);
        }
      }
    }
  });
  observer.observe(document.head, { childList: true });
  return { configs, instances };
}

function cleanup(): void {
  delete (window as unknown as { DocsAPI?: unknown }).DocsAPI;
  document.body.replaceChildren();
  document.head.replaceChildren();
}

beforeEach(() => {
  createOfficeSession.mockReset();
  cleanup();
  vi.resetModules();
});

afterEach(cleanup);

describe("officeViewer adapter (naslo-wsgw7)", () => {
  it("mounts the DS editor with the session facts passed through verbatim", async () => {
    createOfficeSession.mockResolvedValue(SESSION);
    const { configs } = plantDocsAPI();
    const { mountOfficeViewer } = await loadAdapter();
    const body = document.createElement("div");
    const statuses: Array<[string, boolean]> = [];
    const handle = await mountOfficeViewer(body, {
      winId: "w1", rootId: "spc-1", wirePath: "docs/test.docx",
      onStatus: (text, isError) => statuses.push([text, isError]),
    });
    // 会话请求形状(root-relative path + locale 映射)。
    expect(createOfficeSession).toHaveBeenCalledWith({
      rootId: "spc-1", path: "docs/test.docx", lang: "en",
    });
    // 配置逐字透传 + 本模块只追加展示性字段(type/width/height/events)。
    expect(configs).toHaveLength(1);
    expect(configs[0]).toMatchObject({
      documentType: "word",
      document: SESSION.editor.document,
      editorConfig: SESSION.editor.editorConfig,
      token: "tok",
      type: "desktop",
      width: "100%",
      height: "100%",
    });
    // 编辑器宿主挂进 body(testid 锚点)。
    expect(body.querySelector('[data-testid="files-doc-office-w1"]')).not.toBeNull();
    handle.destroy();
  });

  it("loads the api.js script from the session's DS origin", async () => {
    createOfficeSession.mockResolvedValue(SESSION);
    plantDocsAPI();
    const { mountOfficeViewer } = await loadAdapter();
    const body = document.createElement("div");
    const handle = await mountOfficeViewer(body, {
      winId: "w2", rootId: "spc-1", wirePath: "a.docx", onStatus: () => {},
    });
    const script = document.head.querySelector("script");
    expect(script?.getAttribute("src")).toBe(SESSION.apiScriptUrl);
    handle.destroy();
  });

  it("surfaces DS events through the status callback verbatim", async () => {
    createOfficeSession.mockResolvedValue(SESSION);
    const { configs, instances } = plantDocsAPI();
    const { mountOfficeViewer } = await loadAdapter();
    const body = document.createElement("div");
    const statuses: Array<[string, boolean]> = [];
    const handle = await mountOfficeViewer(body, {
      winId: "w3", rootId: "spc-1", wirePath: "a.docx",
      onStatus: (text, isError) => statuses.push([text, isError]),
    });
    const cfg = configs[0]!;
    const events = ((cfg["events"] ?? {}) as Record<string, (e: { data?: unknown }) => void>);
    events["onDocumentStateChange"]!({ data: true });
    expect(handle.isDirty()).toBe(true);
    events["onError"]!({ data: "the document could not be saved" });
    events["onWarning"]!({ data: { message: "warning text" } });
    // 首个编辑动作先清一次旧状态("", false),随后错误/警告逐字上浮。
    expect(statuses).toEqual([
      ["", false],
      ["the document could not be saved", true],
      ["warning text", false],
    ]);
    // destroy 走 destroyEditor(DS 随后服务端落保存回调)。
    handle.destroy();
    expect(instances[0]!.destroyed).toBe(true);
  });

  it("propagates the typed session refusal to the caller", async () => {
    createOfficeSession.mockRejectedValue(
      Object.assign(new Error("office: no document server is connected; connect one in Settings"), {
        status: 409, code: "DEPENDENCY_BLOCKED",
      }),
    );
    plantDocsAPI();
    const { mountOfficeViewer } = await loadAdapter();
    const body = document.createElement("div");
    await expect(mountOfficeViewer(body, {
      winId: "w4", rootId: "spc-1", wirePath: "a.docx", onStatus: () => {},
    })).rejects.toMatchObject({ code: "DEPENDENCY_BLOCKED" });
    // 拒绝路径不残留脚本注入(下一次挂载重新走一遍完整流)。
    expect(document.head.querySelector("script")).toBeNull();
  });
});
