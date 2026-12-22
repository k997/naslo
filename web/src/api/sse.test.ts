/*
 * SSE client tests (issue naslo-53j.3): a fake EventSource factory pins
 * the subscription contract against the LANDED backend (internal/api/
 * events.go:35 + internal/events/sse.go:50-51) — files.changed decode with
 * the wire path passed through verbatim, the lowercase `resync` terminal
 * frame, malformed-frame tolerance, unsubscribe close, the default URL,
 * and the no-EventSource degradation (old jsdom → no-op unsubscribe).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  EVENT_SOURCE_CLOSED,
  FILES_EVENTS_URL,
  RESYNC_EVENT,
  defaultEventSourceFactory,
  subscribeFilesChanged,
  subscribeNotificationsChanged,
  subscribePhotosChanged,
  type EventSourceLike,
  type FileChangedEvent,
} from "./sse.ts";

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

/** naslo-z1mu: the browser EventSource's fatal-close shape — an `error`
 * event observable through addEventListener plus a numeric readyState
 * (WHATWG: 0 CONNECTING, 1 OPEN, 2 CLOSED). Fakes WITHOUT a numeric
 * readyState keep the legacy EventSourceLike shape and are simply not
 * observed. */
class FakeFatalEventSource implements EventSourceLike {
  readonly listeners = new Map<string, Array<(ev: MessageEvent) => void>>();
  readonly errorListeners: Array<(ev: Event) => void> = [];
  readyState = 0;
  closed = false;

  addEventListener(type: string, cb: (ev: MessageEvent) => void): void {
    if (type === "error") {
      this.errorListeners.push(cb as unknown as (ev: Event) => void);
      return;
    }
    const list = this.listeners.get(type) ?? [];
    list.push(cb);
    this.listeners.set(type, list);
  }

  close(): void {
    this.closed = true;
    this.readyState = EVENT_SOURCE_CLOSED;
  }

  emit(type: string, data?: string): void {
    for (const cb of this.listeners.get(type) ?? []) {
      cb(new MessageEvent(type, { data }));
    }
  }

  /** A retryable transport error: readyState stays CONNECTING (the
   * browser's own reconnect is in progress) — not death. */
  failRetrying(): void {
    this.readyState = 0;
    for (const cb of this.errorListeners) cb(new Event("error"));
  }

  /** The fatal shape: readyState=CLOSED + the error event (non-200 or
   * unrecoverable transport — the browser never retries a CLOSED
   * EventSource). */
  failFatally(): void {
    this.readyState = EVENT_SOURCE_CLOSED;
    for (const cb of this.errorListeners) cb(new Event("error"));
  }
}

const created: FakeEventSource[] = [];
let factoryCalls: string[] = [];

function fakeFactory(url: string): EventSourceLike {
  factoryCalls.push(url);
  const es = new FakeEventSource();
  created.push(es);
  return es;
}

function lastSource(): FakeEventSource {
  const es = created[created.length - 1];
  if (es === undefined) throw new Error("no EventSource created");
  return es;
}

beforeEach(() => {
  created.length = 0;
  factoryCalls = [];
});

describe("subscribePhotosChanged", () => {
  it("subscribes to photos.changed + resync on the shared events URL", () => {
    const stop = subscribePhotosChanged({ onChanged: () => undefined }, { factory: fakeFactory });
    expect(factoryCalls).toEqual([FILES_EVENTS_URL]);
    expect(lastSource().listeners.has("photos.changed")).toBe(true);
    expect(lastSource().listeners.has("resync")).toBe(true);
    stop();
  });

  it("treats photos.changed as an invalidation and re-reads on resync", () => {
    let changes = 0;
    let resyncs = 0;
    const stop = subscribePhotosChanged({
      onChanged: () => { changes += 1; },
      onResync: () => { resyncs += 1; },
    }, { factory: fakeFactory });
    lastSource().emit("photos.changed", "{}");
    lastSource().emit("resync", JSON.stringify({ reason: "history-gap" }));
    expect(changes).toBe(1);
    expect(resyncs).toBe(1);
    stop();
    lastSource().emit("photos.changed", "{}");
    expect(changes).toBe(1);
  });

  it("degrades to a no-op subscription when EventSource does not exist", () => {
    vi.stubGlobal("EventSource", undefined);
    const stop = subscribePhotosChanged({ onChanged: () => undefined });
    expect(() => stop()).not.toThrow();
  });
});

describe("subscribeNotificationsChanged", () => {
  it("subscribes to notify.changed + resync on the shared events URL", () => {
    const stop = subscribeNotificationsChanged({ onChanged: () => undefined }, { factory: fakeFactory });
    expect(factoryCalls).toEqual([FILES_EVENTS_URL]);
    expect(lastSource().listeners.has("notify.changed")).toBe(true);
    expect(lastSource().listeners.has("resync")).toBe(true);
    stop();
  });

  it("treats notify.changed as an arrival hint and re-reads on resync (payload never merged)", () => {
    let changes = 0;
    let resyncs = 0;
    const stop = subscribeNotificationsChanged({
      onChanged: () => { changes += 1; },
      onResync: () => { resyncs += 1; },
    }, { factory: fakeFactory });
    // §11.3: the hint payload is always {} — notification text (titles and
    // bodies can carry file paths and file names) never rides the SSE
    // outbound face. The handler re-reads the records API; whatever data
    // arrives is ignored, not merged.
    lastSource().emit("notify.changed", "{}");
    lastSource().emit("resync", JSON.stringify({ reason: "history-gap" }));
    expect(changes).toBe(1);
    expect(resyncs).toBe(1);
    stop();
    lastSource().emit("notify.changed", "{}");
    expect(changes).toBe(1);
  });

  it("degrades to a no-op subscription when EventSource does not exist", () => {
    vi.stubGlobal("EventSource", undefined);
    const stop = subscribeNotificationsChanged({ onChanged: () => undefined });
    expect(() => stop()).not.toThrow();
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("subscribeFilesChanged", () => {
  it("subscribes to the default events URL and both event names", () => {
    const stop = subscribeFilesChanged({ onChanged: () => undefined }, { factory: fakeFactory });
    expect(factoryCalls).toEqual([FILES_EVENTS_URL]);
    expect(factoryCalls[0]).toBe("/api/v1/events");
    expect(lastSource().listeners.has("files.changed")).toBe(true);
    expect(lastSource().listeners.has("resync")).toBe(true);
    stop();
  });

  it("decodes files.changed JSON into the typed event, verbatim wire path", () => {
    const seen: FileChangedEvent[] = [];
    let resyncs = 0;
    const stop = subscribeFilesChanged(
      { onChanged: (e) => seen.push(e), onResync: () => { resyncs += 1; } },
      { factory: fakeFactory },
    );
    // Wire path: view-root-relative ("" = root), NOT the display form.
    lastSource().emit("files.changed", JSON.stringify({ rootId: "main", path: "docs" }));
    lastSource().emit("files.changed", JSON.stringify({ rootId: "main", path: "" }));
    expect(seen).toEqual([
      { rootId: "main", path: "docs" },
      { rootId: "main", path: "" },
    ]);
    expect(resyncs).toBe(0);
    stop();
  });

  it("fires onResync from the lowercase `resync` terminal frame (sse.go:51)", () => {
    const seen: FileChangedEvent[] = [];
    let resyncs = 0;
    const stop = subscribeFilesChanged(
      { onChanged: (e) => seen.push(e), onResync: () => { resyncs += 1; } },
      { factory: fakeFactory },
    );
    lastSource().emit("resync", JSON.stringify({ reason: "history-gap" }));
    expect(resyncs).toBe(1);
    expect(seen).toHaveLength(0);
    stop();
  });

  it("ignores the hello position frame and heartbeats (no listeners, no throw)", () => {
    const stop = subscribeFilesChanged({ onChanged: () => undefined }, { factory: fakeFactory });
    const es = lastSource();
    // hello carries a position payload; nobody listens — no crash either way.
    es.emit("hello", JSON.stringify({ position: 1 }));
    expect(() => es.emit("message")).not.toThrow();
    stop();
  });

  it("ignores malformed frames without inventing semantics", () => {
    const seen: FileChangedEvent[] = [];
    let resyncs = 0;
    const stop = subscribeFilesChanged(
      { onChanged: (e) => seen.push(e), onResync: () => { resyncs += 1; } },
      { factory: fakeFactory },
    );
    const es = lastSource();
    es.emit("files.changed", "not-json{");
    es.emit("files.changed", JSON.stringify({ rootId: 42 })); // wrong shape
    es.emit("files.changed", JSON.stringify({ path: "/x" })); // missing rootId
    es.emit("files.changed", JSON.stringify({ rootId: "main", path: 7 })); // path not string
    es.emit("files.changed", JSON.stringify(null));
    es.emit("files.changed"); // no data
    expect(seen).toHaveLength(0);
    expect(resyncs).toBe(0);
    stop();
  });

  it("unsubscribe closes the EventSource exactly once", () => {
    const stop = subscribeFilesChanged({ onChanged: () => undefined }, { factory: fakeFactory });
    const es = lastSource();
    expect(es.closed).toBe(false);
    stop();
    expect(es.closed).toBe(true);
    stop(); // idempotent
    expect(es.closed).toBe(true);
  });

  it("events after unsubscribe are not delivered", () => {
    const seen: FileChangedEvent[] = [];
    const stop = subscribeFilesChanged({ onChanged: (e) => seen.push(e) }, { factory: fakeFactory });
    stop();
    lastSource().emit("files.changed", JSON.stringify({ rootId: "main", path: "x" }));
    expect(seen).toHaveLength(0);
  });

  it("degrades to a no-op subscription when EventSource does not exist", () => {
    vi.stubGlobal("EventSource", undefined);
    const stop = subscribeFilesChanged({ onChanged: () => undefined });
    expect(() => stop()).not.toThrow();
  });

  it("uses the ambient EventSource by default (browser path)", () => {
    class AmbientES extends FakeEventSource {
      constructor() {
        super();
        created.push(this);
      }
    }
    vi.stubGlobal("EventSource", AmbientES);
    const stop = subscribeFilesChanged({ onChanged: () => undefined });
    expect(created).toHaveLength(1);
    stop();
  });
});

describe("shared subscriber surface (naslo-3vfv ⑤)", () => {
  it("exports THE default factory + resync constant so sibling subscribers reuse them, not re-declare them", () => {
    // The wire literal stays pinned to internal/events/sse.go:50-51.
    expect(RESYNC_EVENT).toBe("resync");
    // The default factory constructs through the ambient EventSource —
    // the same object the sharedFolderSearch subscriber now defaults to.
    vi.stubGlobal("EventSource", FakeEventSource);
    const es = defaultEventSourceFactory(FILES_EVENTS_URL);
    expect(es).toBeInstanceOf(FakeEventSource);
  });

  it("browser subscribers share one default EventSource per URL", () => {
    class AmbientES extends FakeEventSource {
      constructor() {
        super();
        created.push(this);
      }
    }
    vi.stubGlobal("EventSource", AmbientES);
    const stops = [
      subscribeFilesChanged({ onChanged: () => undefined }),
      subscribePhotosChanged({ onChanged: () => undefined }),
      subscribeNotificationsChanged({ onChanged: () => undefined }),
    ];
    expect(created).toHaveLength(1);
    expect(created[0]?.listeners.has("files.changed")).toBe(true);
    expect(created[0]?.listeners.has("photos.changed")).toBe(true);
    expect(created[0]?.listeners.has("notify.changed")).toBe(true);
    for (const stop of stops) stop();
    for (const es of created) expect(es.closed).toBe(true);
  });
});

/* --- fatal stream observation (naslo-z1mu) ---------------------------------
 *
 * The browser EventSource answers a non-200 (401, sustained 5xx) or an
 * unrecoverable transport by closing WITHOUT retrying — readyState=CLOSED
 * + one error event; the status code itself is not exposed to JS. The
 * client must not guess WHY the stream died; it must only surface THAT it
 * died so the subscriber can relist / notify once. CONNECTING (the
 * browser's own auto-reconnect) is not death.
 * -------------------------------------------------------------------------- */

describe("fatal stream observation (naslo-z1mu)", () => {
  const createdFatal: FakeFatalEventSource[] = [];

  function fakeFatalFactory(url: string): EventSourceLike {
    factoryCalls.push(url);
    const es = new FakeFatalEventSource();
    createdFatal.push(es);
    return es;
  }

  beforeEach(() => {
    createdFatal.length = 0;
  });

  it("a fatal close (error + readyState CLOSED) reaches onStreamDead exactly once; a retrying error does not", () => {
    let dead = 0;
    const stop = subscribeFilesChanged(
      {
        onChanged: () => undefined,
        onStreamDead: () => {
          dead += 1;
        },
      },
      { factory: fakeFatalFactory },
    );
    // CONNECTING: the browser's own reconnect in progress — no dead hint,
    // no guessed reason.
    createdFatal[0]?.failRetrying();
    expect(dead).toBe(0);
    createdFatal[0]?.failFatally();
    expect(dead).toBe(1);
    // A CLOSED EventSource never un-dies: later error frames must not
    // re-fire the hint.
    createdFatal[0]?.failFatally();
    expect(dead).toBe(1);
    stop();
  });

  it("every subscriber on the shared browser source receives the dead hint once", () => {
    class AmbientFatalES extends FakeFatalEventSource {
      constructor() {
        super();
        createdFatal.push(this);
      }
    }
    vi.stubGlobal("EventSource", AmbientFatalES);
    let filesDead = 0;
    let photosDead = 0;
    let notifyDead = 0;
    const stops = [
      subscribeFilesChanged({
        onChanged: () => undefined,
        onStreamDead: () => {
          filesDead += 1;
        },
      }),
      subscribePhotosChanged({
        onChanged: () => undefined,
        onStreamDead: () => {
          photosDead += 1;
        },
      }),
      subscribeNotificationsChanged({
        onChanged: () => undefined,
        onStreamDead: () => {
          notifyDead += 1;
        },
      }),
    ];
    expect(createdFatal).toHaveLength(1); // still ONE shared source
    createdFatal[0]?.failFatally();
    expect(filesDead).toBe(1);
    expect(photosDead).toBe(1);
    expect(notifyDead).toBe(1);
    // Once per source lifetime — duplicate frames fan out to nobody.
    createdFatal[0]?.failFatally();
    expect(filesDead).toBe(1);
    for (const stop of stops) stop();
  });

  it("a fatally closed shared stream is replaced for later subscribers (naslo-zqhs)", () => {
    class AmbientFatalES extends FakeFatalEventSource {
      constructor() {
        super();
        createdFatal.push(this);
      }
    }
    vi.stubGlobal("EventSource", AmbientFatalES);
    // 常驻订阅(notificationCenter 形态):整会话不退订,使旧实现的
    // sharedSources 条目在致命关闭后仍被持有。
    let residentDead = 0;
    let lateStop: (() => void) | undefined;
    const residentStop = subscribeFilesChanged({
      onChanged: () => undefined,
      onStreamDead: () => {
        residentDead += 1;
      },
    });
    try {
      createdFatal[0]?.failFatally();
      expect(residentDead).toBe(1);
      // 死后新订阅:必须建新流(不是复用 CLOSED 死流),事件可达。
      let lateGot = 0;
      lateStop = subscribePhotosChanged({
        onChanged: () => {
          lateGot += 1;
        },
      });
      expect(createdFatal).toHaveLength(2);
      createdFatal[1]?.emit("photos.changed", "{}");
      expect(lateGot).toBe(1);
      // 旧连接的退订不得误删新条目(条目身份比对)。
      residentStop();
      createdFatal[1]?.emit("photos.changed", "{}");
      expect(lateGot).toBe(2);
    } finally {
      residentStop();
      lateStop?.();
    }
  });

  it("an unsubscribed handler stops receiving the dead hint (the shared source itself stays up for the rest)", () => {
    class AmbientFatalES extends FakeFatalEventSource {
      constructor() {
        super();
        createdFatal.push(this);
      }
    }
    vi.stubGlobal("EventSource", AmbientFatalES);
    let filesDead = 0;
    let photosDead = 0;
    const stopFiles = subscribeFilesChanged({
      onChanged: () => undefined,
      onStreamDead: () => {
        filesDead += 1;
      },
    });
    subscribePhotosChanged({
      onChanged: () => undefined,
      onStreamDead: () => {
        photosDead += 1;
      },
    });
    stopFiles();
    // The remaining subscriber keeps the shared source alive; a later
    // fatal close reaches only it.
    createdFatal[0]?.failFatally();
    expect(filesDead).toBe(0);
    expect(photosDead).toBe(1);
  });

  it("a source without the error surface (legacy fake shape) is simply not observed — no dead hint, no crash", () => {
    let dead = 0;
    const stop = subscribeFilesChanged(
      {
        onChanged: () => undefined,
        onStreamDead: () => {
          dead += 1;
        },
      },
      { factory: fakeFactory },
    );
    // The legacy FakeEventSource has no numeric readyState: the probe must
    // not have attached an error listener, and even a stray error frame
    // changes nothing.
    expect(lastSource().listeners.has("error")).toBe(false);
    lastSource().emit("error");
    expect(dead).toBe(0);
    stop();
  });
});
