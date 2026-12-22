/*
 * Upload queue pins (naslo-6xx.5.1.1, §6.7): the client-computed SHA-1
 * rides the batch check; the server's dedup verdict is projected
 * verbatim (duplicate = first-class terminal, never failure, never
 * silent); the upload POST carries the Naslo query vocabulary + the
 * X-Photos-Checksum header + the raw bytes; failures keep the server's
 * verbatim code+message and Retry re-enters at checking WITHOUT
 * re-hashing (the checksum is deterministic); stop is honest (never a
 * faked success); retries are explicit user actions — never automatic.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  uploadQueueStore,
  stopUpload,
  retryUpload,
  dismissUpload,
  subscribeUploadSettled,
} from "./uploadQueue.ts";
import { PHOTOS_CHECKSUM_HEADER } from "../../api/photos.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: c[1] as RequestInit }));
}

function textFile(name: string, content: string): File {
  // jsdom File: lastModified + name + blob content are all it takes.
  return new File([content], name, { type: "text/plain", lastModified: 1735732800000 });
}

function lastState(id: string) {
  const item = uploadQueueStore.getState().list().find((r) => r.id === id);
  if (item === undefined) throw new Error(`queue item ${id} missing`);
  return item;
}

async function waitFor(predicate: () => boolean): Promise<void> {
  await vi.waitFor(() => {
    if (!predicate()) throw new Error("condition not met yet");
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = "naslo_csrf=csrf-abc-123";
  uploadQueueStore.setState({ items: [] });
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = "naslo_csrf=; Max-Age=0";
});

/** Default happy wire: check accepts (echoing the client-asset id under the
 * wire key `id` — the contract's PhotosUploadCheckEntry, naslo-kjrfj),
 * upload answers the created readback. */
function acceptWire(): void {
  fetchMock.mockImplementation(async (input, init) => {
    const url = String(input);
    if (url.startsWith("/api/photos/uploads/check")) {
      return jsonResponse(200, { results: echoCheckVerdicts(init, false) });
    }
    if (url.startsWith("/api/photos/uploads?")) {
      return jsonResponse(201, { id: "asset-9", status: "created" });
    }
    return new Response("unexpected", { status: 500 });
  });
}

/** The backend echoes each checked asset's CLIENT id under the wire key
 * `id` (photos.go PhotosUploadCheckEntry.ID, json:"id" — naslo-6xx.20;
 * the queue correlates on that key, naslo-kjrfj). */
function echoCheckVerdicts(init: unknown, duplicate: boolean): Array<{ id: string; duplicate: boolean }> {
  const headers = (init ?? {}) as RequestInit;
  const body = JSON.parse(typeof headers.body === "string" ? headers.body : "{}") as {
    assets?: Array<{ id?: string }>;
  };
  return (body.assets ?? []).map((a) => ({ id: a.id ?? "", duplicate }));
}

/** A hung wire that honors the AbortSignal the way a real fetch does:
 * stop must reject the in-flight request, never just wait it out. */
function hangingWire(init: unknown): Promise<Response> & { release: (r: Response) => void } {
  let release!: (r: Response) => void;
  const signal = ((init ?? {}) as RequestInit).signal ?? null;
  const promise = new Promise<Response>((resolve, reject) => {
    release = resolve;
    if (signal !== null) {
      if (signal.aborted) {
        reject(new DOMException("aborted", "AbortError"));
        return;
      }
      signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")), { once: true });
    }
  }) as Promise<Response> & { release: (r: Response) => void };
  promise.release = release;
  return promise;
}

describe("upload queue state machine", () => {
  it("notifies the Photos host once for done and duplicate, and can unsubscribe", async () => {
    const settled: string[] = [];
    const stop = subscribeUploadSettled((item) => settled.push(item.state));
    try {
      acceptWire();
      uploadQueueStore.getState().enqueue([textFile("done.txt", "done bytes")]);
      const doneId = uploadQueueStore.getState().list()[0]?.id;
      if (doneId === undefined) throw new Error("done item missing");
      await waitFor(() => lastState(doneId).state === "done");

      fetchMock.mockImplementation(async (input, init) => {
        if (String(input).startsWith("/api/photos/uploads/check")) {
          return jsonResponse(200, { results: echoCheckVerdicts(init, true) });
        }
        return jsonResponse(500, { error: { code: "INTERNAL", message: "duplicate must not upload" } });
      });
      uploadQueueStore.getState().enqueue([textFile("duplicate.txt", "duplicate bytes")]);
      const duplicateId = uploadQueueStore.getState().list()[1]?.id;
      if (duplicateId === undefined) throw new Error("duplicate item missing");
      await waitFor(() => lastState(duplicateId).state === "duplicate");

      expect(settled).toEqual(["done", "duplicate"]);
      stop();
      uploadQueueStore.getState().enqueue([textFile("unobserved.txt", "unobserved bytes")]);
      const unobservedId = uploadQueueStore.getState().list()[2]?.id;
      if (unobservedId === undefined) throw new Error("unobserved item missing");
      await waitFor(() => lastState(unobservedId).state === "duplicate");
      expect(settled).toEqual(["done", "duplicate"]);
    } finally {
      stop();
    }
  });

  it("pending → hashing → checking → uploading → done, wire shape per §6.7", async () => {
    acceptWire();
    const file = textFile("beach.txt", "hello photos");
    uploadQueueStore.getState().enqueue([file]);
    const id = uploadQueueStore.getState().list()[0]?.id;
    expect(id).toBeTypeOf("string");
    if (id === undefined) throw new Error("unreachable");

    await waitFor(() => lastState(id).state === "done");

    const check = calls().find((c) => c.url.startsWith("/api/photos/uploads/check"));
    expect(check).toBeDefined();
    if (check !== undefined) {
      const body = JSON.parse(typeof check.init.body === "string" ? check.init.body : "{}");
      expect(body.assets).toHaveLength(1);
      // The client-computed SHA-1 of "hello photos", pinned against the
      // standard vector (node:crypto truth, computed offline).
      expect(body.assets[0]?.checksum).toBe("be78fc26a46092e0332e884539f454075243be3e");
    }
    const upload = calls().find((c) => c.url.startsWith("/api/photos/uploads?"));
    expect(upload).toBeDefined();
    if (upload !== undefined) {
      const parsed = new URL(upload.url, "https://x.local");
      expect(parsed.searchParams.get("filename")).toBe("beach.txt");
      expect(parsed.searchParams.get("fileCreatedAt")).toBe("2025-01-01T12:00:00.000Z");
      expect(parsed.searchParams.get("fileModifiedAt")).toBe("2025-01-01T12:00:00.000Z");
      const headers = upload.init.headers as Record<string, string>;
      expect(headers[PHOTOS_CHECKSUM_HEADER]).toBe("be78fc26a46092e0332e884539f454075243be3e");
    }
    expect(lastState(id).assetId).toBe("asset-9");
  });

  it("server verdict duplicate=true is a first-class terminal state — no upload is sent", async () => {
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url.startsWith("/api/photos/uploads/check")) {
        return jsonResponse(200, { results: echoCheckVerdicts(init, true) });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "must not be called" } });
    });
    uploadQueueStore.getState().enqueue([textFile("dupe.txt", "same bytes")]);
    const id = uploadQueueStore.getState().list()[0]?.id;
    if (id === undefined) throw new Error("unreachable");
    await waitFor(() => lastState(id).state === "duplicate");
    expect(calls().some((c) => c.url.startsWith("/api/photos/uploads?"))).toBe(false);
  });

  it("upload readback status=duplicate (200) renders the duplicate terminal, never done (naslo-kjrfj)", async () => {
    // The check leg accepted (race window: the asset lands between check
    // and upload — the server-side dedup is the authority). The upload
    // answers 200 + status="duplicate"; the row must settle as duplicate,
    // the same first-class terminal the check leg produces.
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url.startsWith("/api/photos/uploads/check")) {
        return jsonResponse(200, { results: echoCheckVerdicts(init, false) });
      }
      if (url.startsWith("/api/photos/uploads?")) {
        return jsonResponse(200, { id: "asset-existing-1", status: "duplicate" });
      }
      return new Response("unexpected", { status: 500 });
    });
    uploadQueueStore.getState().enqueue([textFile("raced.txt", "raced bytes")]);
    const id = uploadQueueStore.getState().list()[0]?.id;
    if (id === undefined) throw new Error("unreachable");
    await waitFor(() => lastState(id).state === "duplicate");
    expect(lastState(id).assetId).toBe("asset-existing-1");
    expect(lastState(id).state).not.toBe("done");
  });

  it("failure keeps the server's verbatim answer; retry re-checks without re-hashing", async () => {
    let uploadAttempts = 0;
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url.startsWith("/api/photos/uploads/check")) {
        return jsonResponse(200, { results: echoCheckVerdicts(init, false) });
      }
      uploadAttempts += 1;
      if (uploadAttempts === 1) {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "immich denied the request" } });
      }
      return jsonResponse(201, { id: "asset-10", status: "created" });
    });
    uploadQueueStore.getState().enqueue([textFile("a.txt", "aaa")]);
    const id = uploadQueueStore.getState().list()[0]?.id;
    if (id === undefined) throw new Error("unreachable");

    await waitFor(() => lastState(id).state === "failed");
    expect(lastState(id).errorCode).toBe("PERMISSION_DENIED");
    expect(lastState(id).errorMessage).toBe("immich denied the request");
    const checkCallsBefore = calls().filter((c) => c.url.startsWith("/api/photos/uploads/check")).length;

    // Explicit user retry: re-check + re-upload; the checksum is already
    // pinned (hashing is deterministic — no second hashing pass).
    retryUpload(id);
    await waitFor(() => lastState(id).state === "done");
    expect(lastState(id).assetId).toBe("asset-10");
    const checkCallsAfter = calls().filter((c) => c.url.startsWith("/api/photos/uploads/check")).length;
    expect(checkCallsAfter).toBe(checkCallsBefore + 1);
  });

  it("stop marks stopped honestly; retry re-enters at checking", async () => {
    // Holder object: control-flow narrowing must not hide the release
    // handle from the assertions below.
    const holder: { hang: (Promise<Response> & { release: (r: Response) => void }) | null } = { hang: null };
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url.startsWith("/api/photos/uploads/check")) {
        return jsonResponse(200, { results: echoCheckVerdicts(init, false) });
      }
      holder.hang = hangingWire(init);
      return await holder.hang;
    });
    uploadQueueStore.getState().enqueue([textFile("big.txt", "bbb")]);
    const id = uploadQueueStore.getState().list()[0]?.id;
    if (id === undefined) throw new Error("unreachable");

    await waitFor(() => lastState(id).state === "uploading");
    stopUpload(id);
    await waitFor(() => lastState(id).state === "stopped");
    // Release the hung wire: the aborted run must NOT overwrite the
    // honest "stopped" with any terminal verdict.
    holder.hang?.release(jsonResponse(201, { id: "late-asset", status: "created" }));
    await new Promise((r) => setTimeout(r, 20));
    expect(lastState(id).state).toBe("stopped");

    // Retry: fresh wire, runs checking then upload to done.
    acceptWire();
    retryUpload(id);
    await waitFor(() => lastState(id).state === "done");
  });

  it("dismiss removes only terminal records", async () => {
    // The check answers; only the upload hangs (a hung CHECK would keep
    // the item in "checking" forever — not the state under test).
    fetchMock.mockImplementation(async (input, init) => {
      if (String(input).startsWith("/api/photos/uploads/check")) {
        return jsonResponse(200, { results: echoCheckVerdicts(init, false) });
      }
      return hangingWire(init);
    });
    uploadQueueStore.getState().enqueue([textFile("hang.txt", "zzz")]);
    const id = uploadQueueStore.getState().list()[0]?.id;
    if (id === undefined) throw new Error("unreachable");
    await waitFor(() => lastState(id).state === "uploading");
    dismissUpload(id);
    expect(lastState(id).state).toBe("uploading"); // still running: not dismissable
    stopUpload(id);
    await waitFor(() => lastState(id).state === "stopped");
    dismissUpload(id);
    expect(uploadQueueStore.getState().list().some((r) => r.id === id)).toBe(false);
  });

  it("uploads serialize: the second item's wire starts only after the first finishes", async () => {
    // Holder object: control-flow narrowing must not hide the release
    // handle from the assertions below.
    const holder: { first: (Promise<Response> & { release: (r: Response) => void }) | null } = { first: null };
    let firstUploadSeen = false;
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url.startsWith("/api/photos/uploads/check")) {
        return jsonResponse(200, { results: echoCheckVerdicts(init, false) });
      }
      if (!firstUploadSeen) {
        firstUploadSeen = true;
        holder.first = hangingWire(init);
        return await holder.first;
      }

      return jsonResponse(201, { id: "asset-2" });
    });
    uploadQueueStore.getState().enqueue([textFile("1.txt", "one"), textFile("2.txt", "two")]);
    // Item 1 reaches the wire first; item 2 waits on the chain.
    await waitFor(() => lastState(uploadQueueStore.getState().list()[0]?.id ?? "").state === "uploading");
    const secondId = uploadQueueStore.getState().list()[1]?.id;
    if (secondId === undefined) throw new Error("second item missing");
    expect(lastState(secondId).state).toBe("pending");
    // Release item 1: the chain advances to item 2 only now.
    holder.first?.release(jsonResponse(201, { id: "asset-1" }));
    await waitFor(() => lastState(secondId).state === "done");
    expect(lastState(uploadQueueStore.getState().list()[0]?.id ?? "").assetId).toBe("asset-1");
  });
});
