/*
 * SSE subscription client (issue naslo-53j.3, C 流). Contract pinned
 * against the LANDED backend (internal/api/events.go + internal/events/
 * sse.go — the events package owns the final semantics):
 *
 *  - GET /api/v1/events, text/event-stream, session cookie auth.
 *  - event `files.changed` (events.go:35), data JSON
 *    {"rootId":"<root id>","path":"<changed dir, view-root RELATIVE>"} —
 *    the SAME path vocabulary as the files read plane ("" = the root; no
 *    leading slash). This client hands the payload through VERBATIM; the
 *    display-path conversion is the Files app's concern.
 *  - event `photos.changed` (events.go, photos topic), data JSON {} —
 *    invalidation only; Photos views re-read their authorized projection.
 *  - event `notify.changed` (naslo-r7kf, internal/domain/notify/events.go:
 *    published after the notification-record transaction commits), data JSON
 *    {} ALWAYS — architecture.md §11.3 enforces the outbound sensitive-list
 *    (credential material, observation tokens, file paths and file names) on
 *    the SSE face, and notification titles/bodies are exactly where paths and
 *    file names show up. The handler therefore re-reads the records API
 *    (GET /api/v1/notifications + /unread-count) and NEVER merges payload
 *    data; the in-session record store is the fact source after reconnects
 *    too (no loss, no duplicates come from re-reading it).
 *  - event `resync` (internal/events/sse.go:50-51, lowercase — the hub's
 *    terminal "your stream was cut, re-read state" frame): the client must
 *    re-read its authorized state. The client NEVER merges a resync, it
 *    relists. The hub also opens with a `hello` position frame, which this
 *    client deliberately has no listener for.
 *  - Last-Event-ID replay, reconnect, RESYNC-after-cut and the heartbeat
 *    comment frames (": ping") are the BROWSER EventSource / hub's job —
 *    this client deliberately has no reconnect loop of its own.
 *  - Fatal-close observation (naslo-z1mu): the browser EventSource answers
 *    a non-200 (401, sustained 5xx — the status code itself is NOT exposed
 *    to JS) or an unrecoverable transport by closing WITHOUT retrying:
 *    readyState=CLOSED + one error event. The shared source observes that
 *    shape and surfaces a one-time onStreamDead hint to its subscribers —
 *    the FACT that the stream died, never a guessed reason (a session
 *    death is separately covered by the 401 teardown path; this leg is the
 *    "session still valid but the stream face keeps refusing" residual).
 *    readyState=CONNECTING (the browser's own auto-reconnect) is not
 *    death and fires nothing.
 *
 * The subscription returns an unsubscribe function. Browser subscribers
 * share one EventSource per URL and fan out event callbacks; this avoids
 * exhausting the HTTP/1.1 per-origin connection limit when several Files
 * windows and global views are open. Injected test factories remain
 * subscriber-local. jsdom has no EventSource, so the default factory
 * yields a no-op subscription there.
 */

/** Payload of `files.changed` (decoded once, verbatim — wire path form). */
export interface FileChangedEvent {
  rootId: string;
  /** Changed directory, view-root-relative ("" = root); read-plane
   * vocabulary, NOT the UI's display form. */
  path: string;
}

/** The EventSource surface this client needs — injectable for tests. */
export interface EventSourceLike {
  addEventListener(type: string, cb: (ev: MessageEvent) => void): void;
  close(): void;
}

/** The fatal-close observation surface the BROWSER EventSource carries
 * besides EventSourceLike (naslo-z1mu). Deliberately a SEPARATE optional
 * capability, not a widening of EventSourceLike: injected test fakes that
 * only implement the legacy shape stay compatible — a source without a
 * numeric readyState is simply not observed (the same honest degradation
 * as the no-EventSource jsdom path, never a crash). */
export interface EventSourceErrorSurface {
  addEventListener(type: "error", cb: (ev: Event) => void): void;
  readonly readyState: number;
}

export type EventSourceFactory = (url: string) => EventSourceLike;

/** The WHATWG EventSource readyState vocabulary (the constants live on
 * the constructor, not instances, and jsdom has no EventSource to read
 * them from): 0 CONNECTING, 1 OPEN, 2 CLOSED. Only CLOSED after an
 * `error` event is the fatal shape — the browser gives up and never
 * retries; CONNECTING is its own auto-reconnect in progress. */
export const EVENT_SOURCE_CLOSED = 2;

export const FILES_EVENTS_URL = "/api/v1/events";

const FILES_CHANGED_EVENT = "files.changed";
const PHOTOS_CHANGED_EVENT = "photos.changed";
/** internal/domain/notify/events.go EventRecordChanged — always-{} arrival
 * hint; facts come from re-reading the records API. */
const NOTIFY_CHANGED_EVENT = "notify.changed";
/** internal/events/sse.go sseEventResync — lowercase, terminal frame.
 * Exported (naslo-3vfv ⑤) so sibling subscribers on the same endpoint
 * (search/sharedFolderSearch.ts) reuse this constant instead of
 * re-declaring the wire literal. */
export const RESYNC_EVENT = "resync";

/** Default factory: the browser EventSource. jsdom has none — callers in
 * tests inject a fake; the browser always has one. Exported (naslo-3vfv
 * ⑤) as THE one factory every subscriber on this endpoint defaults to —
 * a fourth subscriber imports it, it does not copy it. */
export function defaultEventSourceFactory(url: string): EventSourceLike {
  return new EventSource(url);
}

type EventHandler = (ev: MessageEvent) => void;

/** naslo-z1mu: the stream-death fact a subscriber can act on (relist,
 * notify) — fired once per source lifetime, with no reason attached. */
type StreamDeadHandler = () => void;

/** Mounts the fatal-close probe on a source that carries the browser's
 * error surface. Sources without it (legacy injected fakes) are skipped
 * without a word. The once-per-source dedup is the CALLER's (shared
 * source vs subscriber-local factory own their own flag). */
export function observeFatalClose(source: EventSourceLike, onDead: () => void): void {
  const capable = source as unknown as Partial<EventSourceErrorSurface>;
  if (typeof capable.addEventListener !== "function") return;
  if (typeof capable.readyState !== "number") return;
  capable.addEventListener("error", () => {
    // Only CLOSED is fatal. CONNECTING is the browser's own retry in
    // progress — no dead hint, no guessed reason.
    if (capable.readyState === EVENT_SOURCE_CLOSED) onDead();
  });
}

interface SharedEventSource {
  source: EventSourceLike;
  listeners: Map<string, Set<EventHandler>>;
  deadHandlers: Set<StreamDeadHandler>;
  deadNotified: boolean;
  subscribers: number;
}

const sharedSources = new Map<string, SharedEventSource>();

function subscribeEvents(
  bindings: Readonly<Record<string, EventHandler>>,
  opts: SubscribeOptions,
  onStreamDead?: StreamDeadHandler,
): () => void {
  const factory = opts.factory ?? defaultEventSourceFactory;
  const url = opts.url ?? FILES_EVENTS_URL;

  if (factory !== defaultEventSourceFactory) {
    let source: EventSourceLike;
    try {
      source = factory(url);
    } catch {
      return () => undefined;
    }
    if (onStreamDead !== undefined) {
      // Once per source: a fatal close never un-dies (the browser does
      // not retry a CLOSED EventSource), so later error frames are moot.
      let deadNotified = false;
      observeFatalClose(source, () => {
        if (deadNotified) return;
        deadNotified = true;
        onStreamDead();
      });
    }
    let closed = false;
    for (const [event, handler] of Object.entries(bindings)) source.addEventListener(event, handler);
    return () => {
      if (closed) return;
      closed = true;
      source.close();
    };
  }

  let shared = sharedSources.get(url);
  if (shared === undefined) {
    let source: EventSourceLike;
    try {
      source = factory(url);
    } catch {
      return () => undefined;
    }
    shared = { source, listeners: new Map(), deadHandlers: new Set(), deadNotified: false, subscribers: 0 };
    sharedSources.set(url, shared);
    // One error listener per SHARED source fans the one-time death fact
    // out to the subscribers registered at that moment. Death also retires
    // the entry (naslo-zqhs): a CLOSED EventSource never un-dies, so later
    // subscribers must build a fresh source instead of silently attaching
    // to a dead one. Resident subscribers (notification center) keep the
    // count above zero, so waiting for the zero-subscriber teardown would
    // pin the dead entry for the whole session.
    const connection = shared;
    observeFatalClose(source, () => {
      if (connection.deadNotified) return;
      connection.deadNotified = true;
      for (const handler of [...connection.deadHandlers]) handler();
      if (sharedSources.get(url) === connection) {
        sharedSources.delete(url);
      }
    });
  }

  const connection = shared;
  for (const [event, handler] of Object.entries(bindings)) {
    let listeners = connection.listeners.get(event);
    if (listeners === undefined) {
      const eventListeners = new Set<EventHandler>();
      listeners = eventListeners;
      connection.listeners.set(event, eventListeners);
      connection.source.addEventListener(event, (ev) => {
        for (const subscriber of [...eventListeners]) subscriber(ev);
      });
    }
    listeners.add(handler);
  }
  if (onStreamDead !== undefined) connection.deadHandlers.add(onStreamDead);
  connection.subscribers += 1;

  let closed = false;
  return () => {
    if (closed) return;
    closed = true;
    for (const [event, handler] of Object.entries(bindings)) {
      const listeners = connection.listeners.get(event);
      listeners?.delete(handler);
    }
    if (onStreamDead !== undefined) connection.deadHandlers.delete(onStreamDead);
    connection.subscribers -= 1;
    if (connection.subscribers === 0) {
      connection.source.close();
      // Identity check (naslo-zqhs): this teardown may belong to a
      // connection that already died and was replaced — it must not evict
      // the successor entry that later subscribers are attached to.
      if (sharedSources.get(url) === connection) {
        sharedSources.delete(url);
      }
    }
  };
}

export interface FilesChangedHandlers {
  onChanged: (e: FileChangedEvent) => void;
  onResync?: () => void;
  /** naslo-z1mu: the shared stream died fatally (readyState=CLOSED, no
   * retry). The FACT only — no reason is guessed; the subscriber decides
   * between notifying and one honest relist. Fired at most once per
   * source lifetime. */
  onStreamDead?: () => void;
}

export interface PhotosChangedHandlers {
  /** Invalidation only; the caller re-reads its authorized Photos view. */
  onChanged: () => void;
  onResync?: () => void;
  /** naslo-z1mu: see FilesChangedHandlers.onStreamDead. */
  onStreamDead?: () => void;
}

export interface NotificationsChangedHandlers {
  /** Arrival hint only (payload is always {}); the caller re-reads the
   * notification records API (GET /api/v1/notifications, /unread-count) —
   * §11.3 keeps notification text off the SSE face, and the in-session
   * record store stays the fact source across reconnects. */
  onChanged: () => void;
  onResync?: () => void;
  /** naslo-z1mu: see FilesChangedHandlers.onStreamDead. */
  onStreamDead?: () => void;
}

export interface SubscribeOptions {
  factory?: EventSourceFactory;
  url?: string;
}

/** Subscribes to files.changed + resync on GET {url}. Returns the
 * unsubscribe function (closes the EventSource; idempotent). If no
 * EventSource implementation exists (old jsdom) the subscription degrades
 * to a no-op unsubscribe — honest: no events will ever arrive, and the
 * caller's manual reload path stays the fallback. A malformed frame is
 * ignored without inventing semantics for it. */
export function subscribeFilesChanged(handlers: FilesChangedHandlers, opts: SubscribeOptions = {}): () => void {
  let closed = false;

  const stop = subscribeEvents({
    [FILES_CHANGED_EVENT]: (ev: MessageEvent) => {
    if (closed) return;
    const raw = typeof ev.data === "string" ? ev.data : "";
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      return; // Not JSON: not ours to interpret, ignore verbatim.
    }
    if (parsed === null || typeof parsed !== "object") return;
    const rec = parsed as { rootId?: unknown; path?: unknown };
    if (typeof rec.rootId !== "string" || typeof rec.path !== "string") return;
    handlers.onChanged({ rootId: rec.rootId, path: rec.path });
    },
    [RESYNC_EVENT]: () => {
    if (closed) return;
    handlers.onResync?.();
    },
  }, opts, handlers.onStreamDead);

  return () => {
    if (closed) return;
    closed = true;
    stop();
  };
}

/** Subscribes to Photos invalidation hints + resync. Payload data is not
 * merged; Photos views re-read their current authorized API projection. */
export function subscribePhotosChanged(handlers: PhotosChangedHandlers, opts: SubscribeOptions = {}): () => void {
  let closed = false;
  const stop = subscribeEvents({
    [PHOTOS_CHANGED_EVENT]: () => {
    if (!closed) handlers.onChanged();
    },
    [RESYNC_EVENT]: () => {
    if (!closed) handlers.onResync?.();
    },
  }, opts, handlers.onStreamDead);

  return () => {
    if (closed) return;
    closed = true;
    stop();
  };
}

/** Subscribes to notification arrival hints + resync. The `notify.changed`
 * payload is always {} by contract (sensitive-list discipline,
 * architecture.md §11.3) and is deliberately not even parsed; the handler
 * re-reads the notification records API. */
export function subscribeNotificationsChanged(handlers: NotificationsChangedHandlers, opts: SubscribeOptions = {}): () => void {
  let closed = false;
  const stop = subscribeEvents({
    [NOTIFY_CHANGED_EVENT]: () => {
    if (!closed) handlers.onChanged();
    },
    [RESYNC_EVENT]: () => {
    if (!closed) handlers.onResync?.();
    },
  }, opts, handlers.onStreamDead);

  return () => {
    if (closed) return;
    closed = true;
    stop();
  };
}
