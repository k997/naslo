import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  MAX_CUSTOM_WALLPAPER_BYTES,
  WALLPAPER_STORAGE_KEY,
  loadWallpaper,
  resetWallpaperForTests,
  selectOfficialWallpaper,
  setCustomWallpaper,
  wallpaperStore,
} from "./wallpaper.ts";

// jsdom 的 Blob 没有 arrayBuffer/text/stream(实测只有 slice+size),旧
// fake 因此在 put 时给每个 blob 覆写 arrayBuffer 且恒返回 png 签名字节
// ——生产代码「写后读回逐字节比对」的观察腿被 mock 伪造的字节喂空,
// storage-unavailable 分支零覆盖(naslo-9uons)。修法:测试内把全局
// Blob 换成 Node Blob(真实字节、完整 API),fake 只做存取,内容永不伪
// 造;分歧经 tamperNextReadBytes 注入(同长度同 type 不同内容)。
import { Blob as NodeBlob } from "node:buffer";

let tamperNextReadBytes: Uint8Array<ArrayBuffer> | null = null;

function fakeIndexedDB(blobs: Map<string, Blob>): IDBFactory {
  const objectStore = {
    get(key: IDBValidKey) {
      const requestState: { result: unknown; onsuccess: IDBRequest<unknown>["onsuccess"]; onerror: IDBRequest<unknown>["onerror"] } = {
        result: undefined,
        onsuccess: null,
        onerror: null,
      };
      const request = requestState as unknown as IDBRequest<unknown>;
      queueMicrotask(() => {
        const stored = blobs.get(String(key));
        if (stored !== undefined && tamperNextReadBytes !== null) {
          const tampered = tamperNextReadBytes;
          tamperNextReadBytes = null;
          requestState.result = new Blob([tampered], { type: stored.type });
        } else {
          requestState.result = stored;
        }
        requestState.onsuccess?.call(request, new Event("success"));
        queueMicrotask(() => transactionState.oncomplete?.call(transaction, new Event("complete")));
      });
      return request;
    },
    put(value: Blob, key: IDBValidKey) {
      queueMicrotask(() => {
        // 存真实 blob:读回的字节就是写入的字节(Node Blob 的
        // arrayBuffer 返回真实内容),分歧只经 tamperNextReadBytes 注入。
        blobs.set(String(key), value);
        transactionState.oncomplete?.call(transaction, new Event("complete"));
      });
      return {} as IDBRequest<IDBValidKey>;
    },
    delete(key: IDBValidKey) {
      queueMicrotask(() => {
        blobs.delete(String(key));
        transactionState.oncomplete?.call(transaction, new Event("complete"));
      });
      return {} as IDBRequest<undefined>;
    },
  } as unknown as IDBObjectStore;

  const transactionState: {
    oncomplete: IDBTransaction["oncomplete"];
    onerror: IDBTransaction["onerror"];
    onabort: IDBTransaction["onabort"];
  } = { oncomplete: null, onerror: null, onabort: null };
  const transaction = {
    get oncomplete() { return transactionState.oncomplete; },
    set oncomplete(value: IDBTransaction["oncomplete"]) { transactionState.oncomplete = value; },
    get onerror() { return transactionState.onerror; },
    set onerror(value: IDBTransaction["onerror"]) { transactionState.onerror = value; },
    get onabort() { return transactionState.onabort; },
    set onabort(value: IDBTransaction["onabort"]) { transactionState.onabort = value; },
    objectStore: () => objectStore,
  } as unknown as IDBTransaction;

  const database = {
    objectStoreNames: { contains: (name: string) => name === "wallpapers" },
    transaction: () => transaction,
    close: () => undefined,
  } as unknown as IDBDatabase;

  const factory = {
    open: () => {
      const requestState: {
        result: IDBDatabase;
        onsuccess: IDBOpenDBRequest["onsuccess"];
        onerror: IDBOpenDBRequest["onerror"];
        onblocked: IDBOpenDBRequest["onblocked"];
        onupgradeneeded: IDBOpenDBRequest["onupgradeneeded"];
      } = { result: database, onsuccess: null, onerror: null, onblocked: null, onupgradeneeded: null };
      const request = requestState as unknown as IDBOpenDBRequest;
      queueMicrotask(() => requestState.onsuccess?.call(request, new Event("success")));
      return request;
    },
  };
  return factory as unknown as IDBFactory;
}

const pngSignature = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01]);

function fileWithBuffer(name: string, parts: BlobPart[], type: string, buffer: ArrayBuffer): File {
  const file = new File(parts, name, { type });
  Object.defineProperty(file, "arrayBuffer", { value: () => Promise.resolve(buffer) });
  return file;
}

describe("desktop wallpaper preference", () => {
  const blobs = new Map<string, Blob>();

  beforeEach(() => {
    blobs.clear();
    localStorage.clear();
    resetWallpaperForTests();
    // 全局 Blob 换 Node Blob:生产代码 new Blob(...) 即真实字节可读回。
    vi.stubGlobal("Blob", NodeBlob);
    vi.stubGlobal("indexedDB", fakeIndexedDB(blobs));
    let nextUrl = 0;
    class TestURL extends URL {
      static override createObjectURL(_object: Blob | MediaSource): string {
        return `blob:wallpaper-${String(++nextUrl)}`;
      }

      static override revokeObjectURL(_url: string): void {}
    }
    vi.stubGlobal("URL", TestURL);
  });

  afterEach(() => {
    resetWallpaperForTests();
    vi.unstubAllGlobals();
  });

  it("persists official choices and rejects unknown preset ids", () => {
    selectOfficialWallpaper("dusk");
    expect(wallpaperStore.getState().selection).toEqual({ kind: "official", id: "dusk" });
    expect(JSON.parse(localStorage.getItem(WALLPAPER_STORAGE_KEY) ?? "null")).toEqual({
      version: 1,
      kind: "official",
      id: "dusk",
    });

    expect(() => selectOfficialWallpaper("unknown")).toThrow(TypeError);
    expect(wallpaperStore.getState().selection).toEqual({ kind: "official", id: "dusk" });
  });

  it("stores a validated raster in IndexedDB and reads it back on the next mount", async () => {
    await setCustomWallpaper(fileWithBuffer("wallpaper.png", [pngSignature.buffer], "image/png", pngSignature.buffer));

    const selection = JSON.parse(localStorage.getItem(WALLPAPER_STORAGE_KEY) ?? "null") as { id: string };
    expect(wallpaperStore.getState().selection).toEqual({ kind: "custom", id: selection.id });
    expect(wallpaperStore.getState().customUrl).toBe("blob:wallpaper-1");
    expect(blobs.get(selection.id)?.type).toBe("image/png");
    expect([...new Uint8Array(await blobs.get(selection.id)!.arrayBuffer())]).toEqual([...pngSignature]);

    resetWallpaperForTests();
    wallpaperStore.setState({ selection: { kind: "custom", id: selection.id }, customUrl: null, loadError: null });
    await loadWallpaper();
    expect(wallpaperStore.getState().customUrl).toBe("blob:wallpaper-2");
    expect(wallpaperStore.getState().loadError).toBeNull();
  });

  it("rejects invalid and oversized images without changing the saved choice", async () => {
    selectOfficialWallpaper("lagoon");
    const invalidBytes = new TextEncoder().encode("not an image");
    await expect(setCustomWallpaper(fileWithBuffer("wallpaper.txt", ["not an image"], "text/plain", invalidBytes.buffer)))
      .rejects.toMatchObject({ code: "unsupported-image" });

    const oversized = fileWithBuffer("large.png", ["x"], "image/png", new Uint8Array([0]).buffer);
    Object.defineProperty(oversized, "size", { value: MAX_CUSTOM_WALLPAPER_BYTES + 1 });
    await expect(setCustomWallpaper(oversized)).rejects.toMatchObject({ code: "image-too-large" });
    expect(wallpaperStore.getState().selection).toEqual({ kind: "official", id: "lagoon" });
    expect(JSON.parse(localStorage.getItem(WALLPAPER_STORAGE_KEY) ?? "null")).toMatchObject({ id: "lagoon" });
  });

  it("reports storage-unavailable when the read-back bytes diverge from what was written", async () => {
    selectOfficialWallpaper("lagoon");
    // 同长度、同 type、不同内容的读回(存储层损坏/静默替换):生产代码的
    // 写后读回逐字节比对必须如实失败,已保存选择与 localStorage 原样。
    tamperNextReadBytes = new Uint8Array([...pngSignature.slice(0, 9), 0x02]);
    await expect(setCustomWallpaper(fileWithBuffer("wallpaper.png", [pngSignature.buffer], "image/png", pngSignature.buffer)))
      .rejects.toMatchObject({ code: "storage-unavailable" });
    expect(wallpaperStore.getState().selection).toEqual({ kind: "official", id: "lagoon" });
    expect(JSON.parse(localStorage.getItem(WALLPAPER_STORAGE_KEY) ?? "null")).toMatchObject({ id: "lagoon" });
    tamperNextReadBytes = null;
  });
});
