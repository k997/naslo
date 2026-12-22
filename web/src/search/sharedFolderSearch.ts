/*
 * Shared Folder leg of the global search index (naslo-rvj, architecture.md
 * §11.1「全局搜索只查找/打开 App、Settings、Shared Folder 和有权限的索引
 * 文件」): loads the Shared Folder list and registers each visible folder as
 * a globalSearch resource — the FIRST production caller of the
 * registerResource mechanism (53j.2 built it; until this module it had test
 * callers only).
 *
 * Root/path vocabulary (the open-target contract; naslo-oivm.2):
 *  - The production files read plane is STORAGE-ADDRESSED: a rootId is a
 *    Storage space UID (spc-*, the /api/v1/files/roots vocabulary). A folder
 *    row's `path` is its SPACE-relative canonical path (sharing
 *    NormalizePath: trimmed of "/", no "..", no reserved prefix).
 *  - A Files window opens "rootId:displayPath" (filesApp parseResourceKey);
 *    the display path renders VERBATIM and may lack the leading slash. So
 *    the open target of folder {spaceUid: "spc-x", path: "vault/docs"} is
 *    `spc-x:vault/docs` — the folder's OWN space is the Files root.
 *    (Folders are no longer Files roots themselves: the shared-directory
 *    root registration retired with the oivm.2 slice.)
 *
 * Visibility (product-list semantics, qna/02 B10): the product surfaces
 * consume uiHidden (protocolHidden is the protocol face's own dimension and
 * is NOT this module's business). Registrations cover Active folders with
 * uiHidden=false — tombstones never appear in the list (sharing.go
 * ListFolders) and are re-filtered defensively anyway.
 *
 * Honesty boundaries:
 *  - The folder list is a mount-time snapshot PLUS the sharing change
 *    stream (naslo-rc2 ②): subscribeSharingFolderChanges turns the
 *    backend's sharing.folder.* events into re-syncs, so folders
 *    shared/hidden/deleted after the page loaded appear/vanish without a
 *    remount. Events are refresh hints, never facts (architecture.md §9):
 *    the handler re-reads the authorized list, it never merges the event
 *    payload. A failed re-sync keeps the last snapshot (mount rules apply);
 *    a cut stream (resync) is answered by the same re-read.
 *  - A failed list is an honest absence: syncSharedFolderResources rejects
 *    and the caller keeps the index without folder resources (filesApp's
 *    capability-report precedent) — it never fabricates entries.
 *  - The path index (activeFolderIndex) intentionally covers ALL Active
 *    folders, uiHidden included: it is PATH RESOLUTION for content-search
 *    hits the server already authorized per candidate (search.go), not a
 *    second permission filter. Stale paths surface as typed Files refusals
 *    — honest, in place. (Since rc2 ① the server's anchor fold answers
 *    first; this index is the unanchored-hit fallback.)
 */
import { registerResource } from "./globalSearch.ts";
import { listSharingFolders, type SharingFolder } from "../api/sharingAdmin.ts";
import { capabilitiesStore, managerAxes } from "../store/capabilities.ts";
import {
  FILES_EVENTS_URL,
  RESYNC_EVENT,
  defaultEventSourceFactory,
  observeFatalClose,
  type EventSourceFactory,
  type EventSourceLike,
} from "../api/sse.ts";

/** The Files open-target root of a shared folder: its OWN Storage space
 * (naslo-oivm.2 — folders are not Files roots; the space is). */
export function filesRootIdOfFolder(folder: Pick<SharingFolder, "spaceUid">): string {
  return folder.spaceUid;
}

/** The dedup/testid identity of one folder resource in the search index. */
export function sharedFolderResourceId(folderUid: string): string {
  return `shared-folder:${folderUid}`;
}

/** folder row → Files open target ("rootId:path", path verbatim canonical). */
export function sharedFolderResourceKey(folder: Pick<SharingFolder, "spaceUid" | "path">): string {
  return `${filesRootIdOfFolder(folder)}:${folder.path}`;
}

/** uid → folder row over the ACTIVE folders (path resolution for content
 * hits — see header for why uiHidden rows are in). */
export function activeFolderIndex(folders: readonly SharingFolder[]): Map<string, SharingFolder> {
  const out = new Map<string, SharingFolder>();
  for (const f of folders) {
    if (f.status === "Active") out.set(f.uid, f);
  }
  return out;
}

/** One live registration: the unregister handle plus the row it was built
 * from (a name/path change re-registers — the label and open target must
 * never drift from the server's row). */
interface FolderRegistration {
  unregister: () => void;
  folder: SharingFolder;
}

const registered = new Map<string, FolderRegistration>();
/** Last successful list snapshot: the path index the content leg resolves
 * hits against (empty until the first successful sync). */
let lastFolders: SharingFolder[] = [];
let syncSeq = 0;

/** The current path index over the last successfully listed Active folders
 * (never null — an empty map before the first sync means hits resolve as
 * unmapped and the content leg reports them honestly). */
export function activeFolderSnapshot(): Map<string, SharingFolder> {
  return activeFolderIndex(lastFolders);
}

/** Lists the Shared Folders and diffs the resource registrations into it.
 * Rejects on the API refusal (caller decides the honest absence rendering);
 * a stale in-flight sync (a newer one started) resolves without touching
 * state.
 *
 * Manager-plane gate (naslo-rpjx Phase 3): the folder list comes from the
 * sharing face, which belongs to the manager module's API plane (via
 * api/managerPlane.ts). Without a usable manager module the face cannot
 * answer — the sync makes NO request (core-only deployments stay clean)
 * and the register reflects that honestly: stale entries drop, the
 * search index simply carries no folder resources. */
export async function syncSharedFolderResources(): Promise<void> {
  const seq = ++syncSeq;
  const axes = managerAxes(capabilitiesStore.getState());
  if (!(axes.installed && axes.permitted && axes.available)) {
    lastFolders = [];
    for (const entry of registered.values()) entry.unregister();
    registered.clear();
    return;
  }
  const res = await listSharingFolders();
  if (seq !== syncSeq) return;
  lastFolders = res.folders;

  const visible = res.folders.filter((f) => f.status === "Active" && !f.uiHidden);
  const visibleByUid = new Map(visible.map((f) => [f.uid, f]));

  // Drop registrations that vanished or drifted (name/path are the label
  // and the open target — either changing means re-register, not patch).
  for (const [uid, entry] of [...registered]) {
    const now = visibleByUid.get(uid);
    if (now === undefined || now.name !== entry.folder.name || now.path !== entry.folder.path) {
      entry.unregister();
      registered.delete(uid);
    }
  }
  for (const f of visible) {
    if (registered.has(f.uid)) continue;
    const unregister = registerResource({
      id: sharedFolderResourceId(f.uid),
      label: f.name,
      appId: "files",
      resourceKey: sharedFolderResourceKey(f),
    });
    registered.set(f.uid, { unregister, folder: f });
  }
}

/** Drops every registration and the snapshot (desktop destroy; tests). */
export function resetSharedFolderResources(): void {
  syncSeq += 1; // an in-flight sync must not repopulate after the reset
  for (const entry of registered.values()) entry.unregister();
  registered.clear();
  lastFolders = [];
}

/* --- sharing change stream (naslo-rc2 ②) --------------------------------- */

/** The sharing-channel SSE event names — the backend vocabulary of
 * internal/domain/sharing/events.go, delivered on /api/v1/events by
 * internal/api/events.go (the endpoint pins topics files+sharing; both Go
 * sides pin these literals — events 契约:使用方常量,无注册表). */
export const SHARING_FOLDER_EVENT_NAMES = [
  "sharing.folder.created",
  "sharing.folder.updated",
  "sharing.folder.deleted",
  "sharing.folder.hidden_changed",
] as const;

/** Payload of the sharing.folder.* events (decoded once, minimal on
 * purpose: a refresh hint carrying ONLY the changed folder's uid — the
 * handler re-reads the authorized list, it never merges the payload). */
export interface SharingFolderChangeEvent {
  folderUid: string;
}

export interface SharingFolderChangeHandlers {
  onChange: (e: SharingFolderChangeEvent) => void;
  /** The hub's terminal "your stream was cut, re-read state" frame
   * (internal/events/sse.go sseEventResync). */
  onResync?: () => void;
  /** naslo-m4vd8 (sse.ts onStreamDead 同款):the stream died fatally
   * (readyState=CLOSED, the browser does not retry). Without this hint the
   * desktop folder register freezes silently until a full page reload —
   * the subscriber refreshes its register instead. Fired at most once. */
  onStreamDead?: () => void;
}

export interface SharingSubscribeOptions {
  factory?: EventSourceFactory;
  url?: string;
}

/* The resync literal and the default EventSource factory are THE shared
 * ones from api/sse.ts (naslo-3vfv ⑤ — this module used to re-declare
 * both; the third copy of the subscription boilerplate stops here). */

/** Subscribes to the sharing.folder.* events + resync on GET {url} (the
 * same /api/v1/events endpoint the files channel uses — one EventSource per
 * subscriber, api/sse.ts precedent). Returns the unsubscribe function
 * (closes the EventSource; idempotent). No EventSource implementation (old
 * jsdom) degrades to a no-op unsubscribe — the mount-time sync stays the
 * fallback, nothing fakes a connection. A malformed frame is ignored
 * without inventing semantics for it. */
export function subscribeSharingFolderChanges(
  handlers: SharingFolderChangeHandlers,
  opts: SharingSubscribeOptions = {},
): () => void {
  const factory = opts.factory ?? defaultEventSourceFactory;
  const url = opts.url ?? FILES_EVENTS_URL;
  let es: EventSourceLike;
  try {
    es = factory(url);
  } catch {
    // No EventSource in this environment: no events, no fake connection.
    return () => undefined;
  }
  let closed = false;
  if (handlers.onStreamDead !== undefined) {
    // Once per source: a fatal close never un-dies (sse.ts 同款语义).
    let deadNotified = false;
    observeFatalClose(es, () => {
      if (deadNotified || closed) return;
      deadNotified = true;
      handlers.onStreamDead?.();
    });
  }

  for (const name of SHARING_FOLDER_EVENT_NAMES) {
    es.addEventListener(name, (ev: MessageEvent) => {
      if (closed) return;
      const raw = typeof ev.data === "string" ? ev.data : "";
      let parsed: unknown;
      try {
        parsed = JSON.parse(raw);
      } catch {
        return; // Not JSON: not ours to interpret, ignore verbatim.
      }
      if (parsed === null || typeof parsed !== "object") return;
      const rec = parsed as { folderUid?: unknown };
      if (typeof rec.folderUid !== "string") return;
      handlers.onChange({ folderUid: rec.folderUid });
    });
  }

  es.addEventListener(RESYNC_EVENT, () => {
    if (closed) return;
    handlers.onResync?.();
  });

  return () => {
    if (closed) return;
    closed = true;
    es.close();
  };
}
