/*
 * Desktop wallpaper preference (naslo-pc8q, docs/design/web-ui-spec.md §2).
 * Wallpaper is browser-local because the account preference API only owns
 * locale, theme, and shortcuts. Presets are CSS data; an uploaded raster is
 * stored as a Blob in IndexedDB, never as executable CSS or a data URL.
 */
import { createStore } from "zustand/vanilla";
import type { CatalogKey } from "./i18n.ts";

export const WALLPAPER_STORAGE_KEY = "naslo.desktop-wallpaper";
export const WALLPAPER_DB_NAME = "naslo-desktop";
export const WALLPAPER_DB_VERSION = 1;
export const WALLPAPER_STORE_NAME = "wallpapers";
export const MAX_CUSTOM_WALLPAPER_BYTES = 12 * 1024 * 1024;

export interface OfficialWallpaper {
  readonly id: string;
  readonly labelKey: CatalogKey;
}

export const OFFICIAL_WALLPAPERS: readonly OfficialWallpaper[] = [
  { id: "aurora", labelKey: "wallpaper.option.aurora" },
  { id: "dusk", labelKey: "wallpaper.option.dusk" },
  { id: "lagoon", labelKey: "wallpaper.option.lagoon" },
];

export type WallpaperSelection =
  | { readonly kind: "official"; readonly id: string }
  | { readonly kind: "custom"; readonly id: string };

export type WallpaperLoadError = "unavailable" | "missing";

export interface WallpaperState {
  readonly selection: WallpaperSelection;
  readonly customUrl: string | null;
  readonly loadError: WallpaperLoadError | null;
}

export type WallpaperErrorCode = "unsupported-image" | "image-too-large" | "storage-unavailable";

export class WallpaperError extends Error {
  readonly code: WallpaperErrorCode;

  constructor(code: WallpaperErrorCode) {
    super(code);
    this.name = "WallpaperError";
    this.code = code;
  }
}

type StoredSelection =
  | {
    readonly version: 1;
    readonly kind: "official";
    readonly id: string;
  }
  | {
    readonly version: 1;
    readonly kind: "custom";
    readonly id: string;
  };

function isOfficialId(id: string): boolean {
  return OFFICIAL_WALLPAPERS.some((wallpaper) => wallpaper.id === id);
}

function readSelection(): WallpaperSelection {
  try {
    const raw = localStorage.getItem(WALLPAPER_STORAGE_KEY);
    if (raw === null) return { kind: "official", id: "aurora" };
    const value: unknown = JSON.parse(raw);
    if (typeof value !== "object" || value === null) return { kind: "official", id: "aurora" };
    const stored = value as Partial<StoredSelection>;
    if (stored.version !== 1) return { kind: "official", id: "aurora" };
    if (stored.kind === "official" && typeof stored.id === "string" && isOfficialId(stored.id)) {
      return { kind: "official", id: stored.id };
    }
    if (stored.kind === "custom" && typeof stored.id === "string" && /^[a-z0-9-]{1,64}$/.test(stored.id)) {
      return { kind: "custom", id: stored.id };
    }
  } catch {
    // Corrupt or unavailable local storage resolves to the documented default.
  }
  return { kind: "official", id: "aurora" };
}

export const wallpaperStore = createStore<WallpaperState>(() => ({
  selection: readSelection(),
  customUrl: null,
  loadError: null,
}));

let loaded = false;
let loading: Promise<void> | null = null;

function openDatabase(): Promise<IDBDatabase> {
  if (typeof indexedDB === "undefined") return Promise.reject(new WallpaperError("storage-unavailable"));
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(WALLPAPER_DB_NAME, WALLPAPER_DB_VERSION);
    request.onupgradeneeded = () => {
      if (!request.result.objectStoreNames.contains(WALLPAPER_STORE_NAME)) {
        request.result.createObjectStore(WALLPAPER_STORE_NAME);
      }
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(new WallpaperError("storage-unavailable"));
    request.onblocked = () => reject(new WallpaperError("storage-unavailable"));
  });
}

function transactionDone(transaction: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    transaction.oncomplete = () => resolve();
    transaction.onerror = () => reject(new WallpaperError("storage-unavailable"));
    transaction.onabort = () => reject(new WallpaperError("storage-unavailable"));
  });
}

async function readCustomBlob(id: string): Promise<Blob | null> {
  const database = await openDatabase();
  try {
    const transaction = database.transaction(WALLPAPER_STORE_NAME, "readonly");
    const done = transactionDone(transaction);
    const request = transaction.objectStore(WALLPAPER_STORE_NAME).get(id);
    const blob = await new Promise<Blob | null>((resolve, reject) => {
      request.onsuccess = () => resolve(request.result instanceof Blob ? request.result : null);
      request.onerror = () => reject(new WallpaperError("storage-unavailable"));
    });
    await done;
    return blob;
  } finally {
    database.close();
  }
}

async function writeCustomBlob(id: string, blob: Blob): Promise<void> {
  const database = await openDatabase();
  try {
    const transaction = database.transaction(WALLPAPER_STORE_NAME, "readwrite");
    const done = transactionDone(transaction);
    transaction.objectStore(WALLPAPER_STORE_NAME).put(blob, id);
    await done;
  } finally {
    database.close();
  }
}

async function deleteCustomBlob(id: string): Promise<void> {
  const database = await openDatabase();
  try {
    const transaction = database.transaction(WALLPAPER_STORE_NAME, "readwrite");
    const done = transactionDone(transaction);
    transaction.objectStore(WALLPAPER_STORE_NAME).delete(id);
    await done;
  } finally {
    database.close();
  }
}

function writeSelectionAndReadBack(selection: StoredSelection): void {
  let encoded: string;
  try {
    encoded = JSON.stringify(selection);
    localStorage.setItem(WALLPAPER_STORAGE_KEY, encoded);
    if (localStorage.getItem(WALLPAPER_STORAGE_KEY) !== encoded) {
      throw new WallpaperError("storage-unavailable");
    }
  } catch {
    throw new WallpaperError("storage-unavailable");
  }
}

/** Loads the persisted image once per page lifetime. A missing image is
 * surfaced to Settings and the desktop renders its default wallpaper. */
export function loadWallpaper(): Promise<void> {
  if (loaded) return Promise.resolve();
  if (loading !== null) return loading;
  loading = (async () => {
    const selection = wallpaperStore.getState().selection;
    if (selection.kind === "custom") {
      try {
        const blob = await readCustomBlob(selection.id);
        const current = wallpaperStore.getState().selection;
        if (current.kind !== "custom" || current.id !== selection.id) return;
        if (blob === null) {
          wallpaperStore.setState({ customUrl: null, loadError: "missing" });
        } else {
          wallpaperStore.setState({ customUrl: URL.createObjectURL(blob), loadError: null });
        }
      } catch {
        const current = wallpaperStore.getState().selection;
        if (current.kind === "custom" && current.id === selection.id) {
          wallpaperStore.setState({ customUrl: null, loadError: "unavailable" });
        }
      }
    }
    loaded = true;
  })().finally(() => {
    loading = null;
  });
  return loading;
}

function revokeCurrentUrl(): void {
  const url = wallpaperStore.getState().customUrl;
  if (url !== null) URL.revokeObjectURL(url);
}

export function selectOfficialWallpaper(id: string): void {
  if (!isOfficialId(id)) throw new TypeError("unknown official wallpaper");
  const previous = wallpaperStore.getState().selection;
  writeSelectionAndReadBack({ version: 1, kind: "official", id });
  revokeCurrentUrl();
  wallpaperStore.setState({ selection: { kind: "official", id }, customUrl: null, loadError: null });
  loaded = true;
  if (previous.kind === "custom") void deleteCustomBlob(previous.id).catch(() => {});
}

function detectImageType(bytes: Uint8Array): string | null {
  if (bytes.length >= 8 && bytes[0] === 0x89 && bytes[1] === 0x50 && bytes[2] === 0x4e && bytes[3] === 0x47 &&
    bytes[4] === 0x0d && bytes[5] === 0x0a && bytes[6] === 0x1a && bytes[7] === 0x0a) return "image/png";
  if (bytes.length >= 3 && bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) return "image/jpeg";
  if (bytes.length >= 12 && String.fromCharCode(...bytes.slice(0, 4)) === "RIFF" &&
    String.fromCharCode(...bytes.slice(8, 12)) === "WEBP") return "image/webp";
  return null;
}

function equalBytes(left: Uint8Array, right: Uint8Array): boolean {
  if (left.length !== right.length) return false;
  return left.every((byte, index) => byte === right[index]);
}

function writeBlobAndReadBack(id: string, blob: Blob, expected: Uint8Array): Promise<void> {
  return writeCustomBlob(id, blob).then(async () => {
    const observed = await readCustomBlob(id);
    if (observed === null || observed.size !== blob.size || observed.type !== blob.type ||
      !equalBytes(new Uint8Array(await observed.arrayBuffer()), expected)) {
      throw new WallpaperError("storage-unavailable");
    }
  });
}

/** Validates and persists a user image, then activates it in the desktop.
 * The file stays local to this browser and never enters the NAS API. */
export async function setCustomWallpaper(file: File): Promise<void> {
  if (file.size > MAX_CUSTOM_WALLPAPER_BYTES) {
    throw new WallpaperError("image-too-large");
  }
  let buffer: ArrayBuffer;
  try {
    buffer = await file.arrayBuffer();
  } catch {
    throw new WallpaperError("unsupported-image");
  }
  const bytes = new Uint8Array(buffer);
  const type = detectImageType(bytes);
  if (type === null) throw new WallpaperError("unsupported-image");
  const blob = new Blob([buffer], { type });
  const previous = wallpaperStore.getState().selection;
  const id = typeof crypto.randomUUID === "function"
    ? crypto.randomUUID()
    : `wallpaper-${String(Date.now())}-${Math.random().toString(36).slice(2, 10)}`;
  let url: string | null = null;
  try {
    await writeBlobAndReadBack(id, blob, bytes);
    url = URL.createObjectURL(blob);
    writeSelectionAndReadBack({ version: 1, kind: "custom", id });
  } catch (error: unknown) {
    if (url !== null) URL.revokeObjectURL(url);
    await deleteCustomBlob(id).catch(() => {});
    throw error instanceof WallpaperError ? error : new WallpaperError("storage-unavailable");
  }
  if (url === null) throw new WallpaperError("storage-unavailable");
  revokeCurrentUrl();
  wallpaperStore.setState({ selection: { kind: "custom", id }, customUrl: url, loadError: null });
  loaded = true;
  if (previous.kind === "custom") void deleteCustomBlob(previous.id).catch(() => {});
}

/** Test isolation: clears the current object URL and preference cache. */
export function resetWallpaperForTests(): void {
  revokeCurrentUrl();
  wallpaperStore.setState({ selection: { kind: "official", id: "aurora" }, customUrl: null, loadError: null });
  loaded = false;
  loading = null;
}
