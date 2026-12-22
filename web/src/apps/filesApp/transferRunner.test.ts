/*
 * Transfer runner tests: tus HTTP traffic is stubbed at XMLHttpRequest;
 * download traffic remains stubbed at fetch. The assertions pin server
 * offsets, HEAD-based resume, cancellation, uncertain completion, and the
 * existing queue UI states.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  MAX_UPLOAD_CHUNK_BYTES,
  Sha256Stream,
  sha256Hex,
} from "../../api/upload.ts";
import { FILE_MKDIR_PATH, FILE_READ_PATH, FILE_STAT_PATH } from "../../api/files.ts";
import { stubTusXHR, type TusRequestRecord } from "../../testSupport/tusXhr.ts";
import { translate } from "../../i18n.ts";
import { transferStore, type TransferRecord } from "./transferStore.ts";
import {
  DOWNLOAD_BLOB_FALLBACK_MAX_BYTES,
  DOWNLOAD_TOO_LARGE_CODE,
  DOWNLOAD_TRUNCATED_CODE,
  adjudicateTransfer,
  cancelTransfer,
  dismissTransfer,
  enqueueDownload,
  enqueueDropUpload,
  enqueueUpload,
  ensureDropDirs,
  renameRetryUpload,
  resumeTransfer,
  saveArchiveBytes,
} from "./transferRunner.ts";

const CHUNK = MAX_UPLOAD_CHUNK_BYTES; // 8 MiB

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function record(id: string): TransferRecord {
  const rec = transferStore.getState().list().find((r) => r.id === id);
  if (rec === undefined) throw new Error(`missing transfer ${id}`);
  return rec;
}

/** Deterministic pattern bytes (fast to build, stable to hash). */
function patternBytes(length: number): Uint8Array {
  const bytes = new Uint8Array(length);
  for (let i = 0; i < length; i += 1) bytes[i] = (i * 7 + 3) & 0xff;
  return bytes;
}

function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

/** Wait until a store condition holds (real timers; runner legs resolve
 * through microtasks + the stubbed fetch). */
async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  while (!cond()) {
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  transferStore.setState({ transfers: [] });
  document.body.innerHTML = "";
});

afterEach(() => {
  vi.unstubAllGlobals();
});

/** A small upload fixture; large fixtures pass explicit bytes. */
function makeFile(input: string | Uint8Array = "notes bytes"): { file: File; bytes: Uint8Array } {
  const bytes = typeof input === "string" ? new TextEncoder().encode(input) : input;
  const part = bytes as unknown as BlobPart;
  return { file: new File([part], "notes.txt"), bytes };
}

function requestHeader(request: TusRequestRecord, name: string): string | undefined {
  const key = Object.keys(request.headers).find((candidate) => candidate.toLowerCase() === name.toLowerCase());
  return key === undefined ? undefined : request.headers[key];
}

function decodeTusMetadata(header: string | undefined): Record<string, string> {
  if (header === undefined || header === "") return {};
  return Object.fromEntries(header.split(",").map((field) => {
    const [key, value = ""] = field.split(" ", 2);
    return [key ?? "", value === "" ? "" : atob(value)];
  }));
}

describe("tus upload success", () => {
  it("declares the full digest and reaches committed only after final PATCH acknowledgement", async () => {
    const { file, bytes } = makeFile();
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") {
        expect(requestHeader(request, "Upload-Length")).toBe(String(bytes.length));
        expect(decodeTusMetadata(requestHeader(request, "Upload-Metadata"))["sha256"]).toBeTruthy();
        return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      }
      if (request.method === "PATCH") {
        expect(requestHeader(request, "Upload-Offset")).toBe("0");
        return { status: 204, headers: { "Upload-Offset": String(bytes.length) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });

    const id = enqueueUpload(file, "spc-files-test", "/docs");
    await until(() => record(id).state === "committed", "committed");

    expect(record(id).sent).toBe(bytes.length);
    expect(record(id).uploadUid).toBe("u1");
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH"]);
    expect(calls.every((call) => call.url.includes("/api/v1/uploads"))).toBe(true);
  });
});

describe("tus cancel and resume", () => {
  it("cancels without termination, then resumes from the server HEAD offset", async () => {
    const { file, bytes } = makeFile(patternBytes(CHUNK + 5));
    let serverOffset = 0;
    let firstPatch = true;
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      if (request.method === "PATCH" && firstPatch) {
        firstPatch = false;
        serverOffset = CHUNK; // accepted server-side, response is interrupted
        return null;
      }
      if (request.method === "HEAD") {
        return { status: 200, headers: { "Upload-Offset": String(serverOffset), "Upload-Length": String(bytes.length) } };
      }
      if (request.method === "PATCH") {
        expect(requestHeader(request, "Upload-Offset")).toBe(String(CHUNK));
        serverOffset = bytes.length;
        return { status: 204, headers: { "Upload-Offset": String(serverOffset) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });

    const id = enqueueUpload(file, "spc-files-test", "/");
    await until(() => calls.some((call) => call.method === "PATCH"), "first PATCH");
    cancelTransfer(id);
    await until(() => record(id).state === "aborted", "aborted");
    expect(record(id).sent).toBe(0); // no progress before a server acknowledgement

    resumeTransfer(id);
    await until(() => record(id).state === "committed", "committed after resume");
    expect(record(id).sent).toBe(bytes.length);
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH", "HEAD", "PATCH"]);
    expect(calls.filter((call) => call.method === "DELETE")).toHaveLength(0);
    expect(calls.filter((call) => call.method === "POST")).toHaveLength(1);
  });

  it("does not offer resume for downloads (no server session to resume)", async () => {
    const id = transferStore.getState().enqueue({
      kind: "download",
      rootId: "main",
      path: "/a.txt",
      fileName: "a.txt",
      totalSize: 3,
      sent: 0,
      state: "aborted",
    });
    resumeTransfer(id);
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(record(id).state).toBe("aborted");
    expect(fetchMock).not.toHaveBeenCalled();
    transferStore.getState().remove(id);
  });
});

describe("tus offset correction and uncertain completion", () => {
  it("corrects one offset conflict by HEAD and continues from the server frontier", async () => {
    const { file, bytes } = makeFile(patternBytes(CHUNK + 5));
    let serverOffset = CHUNK;
    let conflicted = false;
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      if (request.method === "PATCH" && !conflicted) {
        conflicted = true;
        return { status: 409, body: "CHUNK_OFFSET_CONFLICT: files: offset 0 does not match frontier" };
      }
      if (request.method === "HEAD") {
        return { status: 200, headers: { "Upload-Offset": String(serverOffset), "Upload-Length": String(bytes.length) } };
      }
      if (request.method === "PATCH") {
        expect(requestHeader(request, "Upload-Offset")).toBe(String(CHUNK));
        serverOffset = bytes.length;
        return { status: 204, headers: { "Upload-Offset": String(serverOffset) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });

    const id = enqueueUpload(file, "spc-files-test", "/");
    await until(() => record(id).state === "committed", "committed");
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH", "HEAD", "PATCH"]);
    expect(record(id).sent).toBe(bytes.length);
  });

  it("keeps a final PATCH OPERATION_UNCERTAIN and never retries it", async () => {
    const { file } = makeFile("uncertain bytes");
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      if (request.method === "PATCH") {
        return {
          status: 503,
          body: "OPERATION_UNCERTAIN: COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/u1/adjudicate",
        };
      }
      throw new Error("unexpected tus request " + request.method);
    });

    const id = enqueueUpload(file, "spc-files-test", "/");
    await until(() => record(id).state === "uncertain", "uncertain");
    expect(record(id).errorCode).toBe("OPERATION_UNCERTAIN");
    expect(record(id).errorMessage).toBe("COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/u1/adjudicate");
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH"]);
  });

  it("a completed HEAD is uncertain, never success", async () => {
    const { file, bytes } = makeFile(patternBytes(CHUNK + 5));
    let patchStarted = false;
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u2" } };
      if (request.method === "PATCH") {
        patchStarted = true;
        return null;
      }
      if (request.method === "HEAD") {
        // Another client may have completed the resource after the local
        // PATCH was interrupted; HEAD does not expose publication state.
        return { status: 200, headers: { "Upload-Offset": String(file.size), "Upload-Length": String(file.size) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });
    const active = enqueueUpload(file, "spc-files-test", "/");
    await until(() => patchStarted, "first PATCH");
    cancelTransfer(active);
    await until(() => record(active).state === "aborted", "aborted");
    resumeTransfer(active);
    await until(() => record(active).state === "uncertain", "uncertain from complete HEAD");
    expect(record(active).sent).toBe(bytes.length);
    expect(record(active).state).not.toBe("committed");
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH", "HEAD"]);
  });
});

describe("uploads adjudication (naslo-1a86)", () => {
  /** One uncertain upload record with a known server session — the only
   * shape the adjudication verb accepts. */
  function uncertainRecord(overrides?: { uploadUid?: string; state?: TransferRecord["state"] }): string {
    return transferStore.getState().enqueue({
      kind: "upload",
      rootId: "spc-files-test",
      path: "/docs/notes.txt",
      fileName: "notes.txt",
      totalSize: 100,
      sent: 100,
      state: overrides?.state ?? "uncertain",
      ...(overrides?.uploadUid !== undefined ? { uploadUid: overrides.uploadUid } : {}),
      errorCode: "OPERATION_UNCERTAIN",
      errorMessage: "COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/u1/adjudicate",
    });
  }

  function jsonResponse(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }

  it("CONFIRM POSTs the route literal with the strict-JSON decision; 200 COMMITTED settles committed", async () => {
    const id = uncertainRecord({ uploadUid: "u1" });
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      expect(String(input)).toBe("/api/v1/uploads/u1/adjudicate");
      expect(init?.method).toBe("POST");
      expect(String(init?.body)).toBe('{"decision":"CONFIRM"}');
      return jsonResponse(200, {
        uid: "u1",
        path: "docs/notes.txt",
        totalSize: 100,
        state: "COMMITTED",
        frontier: 100,
        revision: 3,
      });
    });

    adjudicateTransfer(id, "CONFIRM");
    await until(() => record(id).state === "committed", "committed settle");

    // The settled row IS the observation: frontier is the authority, the
    // uncertain refusal fields are gone, the verb is re-armed.
    expect(record(id).sent).toBe(100);
    expect(record(id).errorCode).toBeUndefined();
    expect(record(id).errorMessage).toBeUndefined();
    expect(record(id).adjudicating ?? false).toBe(false);
  });

  it("ABANDON settles aborted and drops the resume address (the session is terminal server-side)", async () => {
    const id = uncertainRecord({ uploadUid: "u1" });
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: "u1",
        path: "docs/notes.txt",
        totalSize: 100,
        state: "ABORTED",
        frontier: 100,
        revision: 4,
      }),
    );

    adjudicateTransfer(id, "ABANDON");
    await until(() => record(id).state === "aborted", "aborted settle");

    // ABANDON closed the session: no uploadUid → the resume verb (whose
    // HEAD would 404 on the terminated resource) must not render anymore.
    expect(record(id).uploadUid).toBeUndefined();
    expect(record(id).errorCode).toBeUndefined();
    expect(record(id).errorMessage).toBeUndefined();
  });

  it("a refused CONFIRM (503 OPERATION_UNCERTAIN) keeps the row uncertain with the new verbatim answer", async () => {
    const id = uncertainRecord({ uploadUid: "u1" });
    fetchMock.mockImplementation(async () =>
      jsonResponse(503, {
        error: {
          code: "OPERATION_UNCERTAIN",
          message: "upload: the published effect cannot be re-derived; the session stays COMMIT_UNCERTAIN",
        },
      }),
    );

    adjudicateTransfer(id, "CONFIRM");
    await until(
      () => record(id).errorMessage === "upload: the published effect cannot be re-derived; the session stays COMMIT_UNCERTAIN",
      "verbatim refusal rendered",
    );

    // 仍不确定:never guessed into a terminal word, verbs stay armed.
    expect(record(id).state).toBe("uncertain");
    expect(record(id).errorCode).toBe("OPERATION_UNCERTAIN");
    expect(record(id).adjudicating ?? false).toBe(false);
  });

  it("refuses to adjudicate records outside the uncertain-upload shape (no request moves)", async () => {
    fetchMock.mockImplementation(async () => {
      throw new Error("unexpected adjudicate fetch");
    });
    const noUid = uncertainRecord({}); // uncertain but no session address
    const settled = uncertainRecord({ uploadUid: "u1", state: "aborted" });
    adjudicateTransfer(noUid, "CONFIRM");
    adjudicateTransfer(settled, "ABANDON");
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(record(noUid).state).toBe("uncertain");
    expect(record(settled).state).toBe("aborted");
    expect(fetchMock).not.toHaveBeenCalled();
    transferStore.getState().remove(noUid);
    transferStore.getState().remove(settled);
  });
});

describe("tus refusal and panel lifecycle", () => {
  it("TARGET_OCCUPIED on creation fails verbatim without a second POST", async () => {
    const { file } = makeFile("occupied");
    const calls = stubTusXHR((request) => {
      expect(request.method).toBe("POST");
      return { status: 409, body: "TARGET_OCCUPIED: files: target already exists" };
    });
    const id = enqueueUpload(file, "spc-files-test", "/docs");
    await until(() => record(id).state === "failed", "failed");
    expect(record(id).errorCode).toBe("TARGET_OCCUPIED");
    expect(record(id).errorMessage).toBe("files: target already exists");
    expect(calls.map((call) => call.method)).toEqual(["POST"]);
  });

  it("dismiss removes a terminal record and its kept File handle", async () => {
    const { file } = makeFile("occupied");
    stubTusXHR(() => ({ status: 409, body: "TARGET_OCCUPIED: files: target already exists" }));
    const id = enqueueUpload(file, "spc-files-test", "/docs");
    await until(() => record(id).state === "failed", "failed");
    dismissTransfer(id);
    expect(transferStore.getState().list().some((entry) => entry.id === id)).toBe(false);
  });

  it("dismiss never removes a running transfer", async () => {
    const { file } = makeFile("running");
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      return null;
    });
    const id = enqueueUpload(file, "spc-files-test", "/");
    await until(() => calls.some((call) => call.method === "PATCH"), "active PATCH");
    dismissTransfer(id);
    expect(transferStore.getState().list().some((entry) => entry.id === id)).toBe(true);
    cancelTransfer(id);
    await until(() => record(id).state === "aborted", "aborted");
  });
});

/* --------------------------------------------------------------------- */
/* Mid-flight network failure is recoverable (naslo-ku1q): a transport   */
/* failure with NO HTTP response (Wi-Fi cut, server restart) on an       */
/* upload whose server session is known lands aborted (HEAD-resumable    */
/* until the ~24h staging GC), never a permanent failed row; and any     */
/* failed upload that still carries its uploadUid keeps the Resume verb  */
/* open — resume HEADs the authoritative offset either way.              */
/* --------------------------------------------------------------------- */

describe("mid-flight network failure is recoverable (naslo-ku1q)", () => {
  it("a mid-PATCH network cut (no HTTP response) with a known session lands aborted, not failed, and resumes via HEAD", async () => {
    const { file, bytes } = makeFile(patternBytes(CHUNK + 5));
    let serverOffset = 0;
    let networkDown = true;
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      if (request.method === "PATCH" && networkDown) {
        // XHR error event: the request died WITHOUT any HTTP response.
        networkDown = false;
        throw new Error("network dropped");
      }
      if (request.method === "HEAD") {
        return { status: 200, headers: { "Upload-Offset": String(serverOffset), "Upload-Length": String(bytes.length) } };
      }
      if (request.method === "PATCH") {
        serverOffset = bytes.length;
        return { status: 204, headers: { "Upload-Offset": String(serverOffset) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });

    const id = enqueueUpload(file, "spc-files-test", "/");
    await until(
      () => record(id).state !== "active" && record(id).state !== "queued",
      "terminal after the network cut",
    );

    // 断网(无响应)是瞬态失败:会话仍在服务端 staging,行必须可恢复。
    expect(record(id).state).toBe("aborted");
    expect(record(id).uploadUid).toBe("u1");
    expect(record(id).state).not.toBe("failed");

    resumeTransfer(id);
    await until(() => record(id).state === "committed", "committed after resume");
    expect(record(id).sent).toBe(bytes.length);
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH", "HEAD", "PATCH"]);
    expect(calls.filter((call) => call.method === "POST")).toHaveLength(1); // no replacement session
    expect(calls.filter((call) => call.method === "DELETE")).toHaveLength(0); // no termination
  });

  it("a failed upload with a known session address is resumable (HEAD first; commit clears the stale refusal)", async () => {
    const { file, bytes } = makeFile(patternBytes(CHUNK + 5));
    let serverOffset = 0;
    let refuseOnce = true;
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      if (request.method === "PATCH" && refuseOnce) {
        // An ANSWERED refusal (deterministic rendering stays failed) — but
        // the session lives on, so the Resume verb must stay open.
        refuseOnce = false;
        return { status: 500, body: "INTERNAL: files: staging write failed" };
      }
      if (request.method === "HEAD") {
        return { status: 200, headers: { "Upload-Offset": String(serverOffset), "Upload-Length": String(bytes.length) } };
      }
      if (request.method === "PATCH") {
        serverOffset = bytes.length;
        return { status: 204, headers: { "Upload-Offset": String(serverOffset) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });

    const id = enqueueUpload(file, "spc-files-test", "/");
    await until(() => record(id).state === "failed", "failed with the answered refusal");
    expect(record(id).uploadUid).toBe("u1");

    resumeTransfer(id);
    await until(() => record(id).state === "committed", "committed after resume from failed");
    expect(record(id).sent).toBe(bytes.length);
    // The stale refusal fields do not ride the committed row.
    expect(record(id).errorCode).toBeUndefined();
    expect(record(id).errorMessage).toBeUndefined();
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH", "HEAD", "PATCH"]);
    expect(calls.filter((call) => call.method === "POST")).toHaveLength(1);
  });
});

describe("honest upload progress", () => {
  it("reports accepted frontier, not XHR progress", async () => {
    const { file } = makeFile("frontier");
    let releasePatch: (() => void) | undefined;
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      if (request.method === "PATCH") {
        return new Promise((resolve) => {
          releasePatch = () => resolve({ status: 204, headers: { "Upload-Offset": String(file.size) } });
        });
      }
      throw new Error("unexpected tus request " + request.method);
    });
    const id = enqueueUpload(file, "spc-files-test", "/");
    await until(() => calls.some((call) => call.method === "PATCH"), "PATCH in flight");
    expect(record(id).sent).toBe(0);
    releasePatch?.();
    await until(() => record(id).state === "committed", "committed");
    expect(record(id).sent).toBe(file.size);
  });

  it("incremental feeding equals one-shot digest", async () => {
    const bytes = patternBytes(1024);
    const stream = new Sha256Stream();
    for (let off = 0; off < bytes.length; off += MAX_UPLOAD_CHUNK_BYTES) {
      stream.update(bytes.subarray(off, Math.min(off + MAX_UPLOAD_CHUNK_BYTES, bytes.length)));
    }
    expect(stream.digestHex()).toBe(await sha256Hex(bytes));
  });
});

/* --------------------------------------------------------------------- */
/* Downloads (naslo-e5cw): 流式直写落盘 + blob 护栏                       */
/*                                                                       */
/*  J. streaming: showSaveFilePicker present → reader chunks are written  */
/*     into the picked file ONE PER CHUNK (boundaries preserved — the    */
/*     heap never assembles the whole file), close once, committed;      */
/*  K. no size cap on the streaming path (the guard is fallback-only);   */
/*  L. save-dialog cancel → honest "aborted", zero bytes requested;      */
/*  M. abort mid-stream → writable.abort discards the partial file,      */
/*     never close, never committed;                                     */
/*  N. blob fallback (no picker, small file) keeps working verbatim;     */
/*  O. over the cap with no picker → typed refusal BEFORE any request;   */
/*  P. stream drift beyond the cap (listing size lied) refuses on the    */
/*     received-bytes evidence instead of OOMing.                        */
/* --------------------------------------------------------------------- */

/** jsdom has neither the File System Access API nor object URLs — every
 * download test below states which engine shape it pins. */

interface FakeWritableCalls {
  writes: Uint8Array[];
  closeCalls: number;
  abortCalls: number;
}

/** Stubs showSaveFilePicker with a handle whose writable records every
 * write (the runner must stream chunks into it) — returns the record. */
function stubSavePicker(): FakeWritableCalls {
  const calls: FakeWritableCalls = { writes: [], closeCalls: 0, abortCalls: 0 };
  const writable = {
    write: async (chunk: Uint8Array) => {
      calls.writes.push(chunk);
    },
    close: async () => {
      calls.closeCalls += 1;
    },
    abort: async () => {
      calls.abortCalls += 1;
    },
  };
  const handle = {
    createWritable: async () => writable,
  };
  vi.stubGlobal(
    "showSaveFilePicker",
    vi.fn(async (_options: { suggestedName: string }) => handle),
  );
  return calls;
}

/** Stubs the picker as absent (the blob-fallback engine shape). */
function stubPickerAbsent(): void {
  vi.stubGlobal("showSaveFilePicker", undefined);
}

/** jsdom's URL has no object URLs and anchor click would attempt
 * navigation; the blob-fallback path needs both stubbed — and the recording
 * lets tests prove a Blob was (or was never) built. */
function stubSaveSink(): { createdBlobs: Blob[]; restore: () => void } {
  const urlStatics = URL as unknown as Record<string, unknown>;
  const originalCreate = urlStatics["createObjectURL"];
  const originalRevoke = urlStatics["revokeObjectURL"];
  const createdBlobs: Blob[] = [];
  urlStatics["createObjectURL"] = (blob: Blob) => {
    createdBlobs.push(blob);
    return `blob:mock-${String(createdBlobs.length)}`;
  };
  urlStatics["revokeObjectURL"] = () => undefined;
  const clickSpy = vi.spyOn(HTMLElement.prototype, "click").mockImplementation(() => {});
  return {
    createdBlobs,
    restore: () => {
      if (originalCreate === undefined) delete urlStatics["createObjectURL"];
      else urlStatics["createObjectURL"] = originalCreate;
      if (originalRevoke === undefined) delete urlStatics["revokeObjectURL"];
      else urlStatics["revokeObjectURL"] = originalRevoke;
      clickSpy.mockRestore();
    },
  };
}

/** A 200 octet-stream Response whose body replays the given chunks. */
function streamResponse(chunks: Uint8Array[]): Response {
  return new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        for (const c of chunks) controller.enqueue(c);
        controller.close();
      },
    }),
    { status: 200, headers: { "Content-Type": "application/octet-stream" } },
  );
}

function entryOf(name: string, size: number): { name: string; isDir: boolean; size: number; modTime: string } {
  return { name, isDir: false, size, modTime: "2026-01-01T00:00:00Z" };
}

describe("downloads (naslo-e5cw: 流式落盘 + 护栏)", () => {
  let sinkRestore: (() => void) | null = null;
  afterEach(() => {
    sinkRestore?.();
    sinkRestore = null;
  });

  it("streams reader chunks straight into the picked file, one write per chunk, and lands committed", async () => {
    const bytes = patternBytes(48);
    const chunk0 = bytes.subarray(0, 20);
    const chunk1 = bytes.subarray(20);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === FILE_READ_PATH) return streamResponse([chunk0, chunk1]);
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const writable = stubSavePicker();

    const id = enqueueDownload("spc-files-test", "/docs", entryOf("big.iso", bytes.length));
    await until(() => record(id).state === "committed", "committed");

    expect(record(id).sent).toBe(bytes.length);
    // Per-chunk writes: the stream's chunk boundaries reach the file
    // as-is — if the runner re-assembled the file in the heap first,
    // this would be one giant write instead.
    expect(writable.writes).toHaveLength(2);
    expect(bytesEqual(writable.writes[0] ?? new Uint8Array(), chunk0)).toBe(true);
    expect(bytesEqual(writable.writes[1] ?? new Uint8Array(), chunk1)).toBe(true);
    expect(writable.closeCalls).toBe(1);
    expect(writable.abortCalls).toBe(0);
  });

  it("the streaming path has no size cap (the guard is fallback-only)", async () => {
    const writable = stubSavePicker();
    // Declared size is over the blob fallback's cap; the stream serves
    // EXACTLY that many bytes by replaying one 1 MiB buffer (naslo-2a1u
    // made the commit gate count received bytes, so a fixture serving 16
    // bytes for a 512 MiB declaration now refuses honestly — the old
    // fixture was pinning that very fake success).
    const declared = DOWNLOAD_BLOB_FALLBACK_MAX_BYTES * 2 + 7;
    const unit = patternBytes(1 << 20);
    const chunks: Uint8Array[] = [];
    for (let served = 0; served < declared; served += unit.length) {
      chunks.push(unit.subarray(0, Math.min(unit.length, declared - served)));
    }
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === FILE_READ_PATH) return streamResponse(chunks);
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload("spc-files-test", "/", entryOf("huge.iso", declared));
    await until(() => record(id).state === "committed", "committed");

    expect(writable.writes).toHaveLength(chunks.length);
    expect(writable.closeCalls).toBe(1);
    expect(writable.abortCalls).toBe(0);
  });

  it("cancelling the save dialog stops the transfer before any byte moves", async () => {
    vi.stubGlobal(
      "showSaveFilePicker",
      vi.fn(async () => {
        throw new DOMException("the user aborted a request", "AbortError");
      }),
    );
    fetchMock.mockImplementation(async (input: unknown) => {
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload("spc-files-test", "/", entryOf("a.bin", 10));
    await until(() => record(id).state === "aborted", "aborted");

    // Nothing was requested: the dialog cancel happens before the fetch.
    expect(fetchMock).not.toHaveBeenCalled();
    expect(record(id).state).not.toBe("committed");
    expect(record(id).state).not.toBe("failed");
  });

  it("abort mid-stream discards the partial file (writable.abort, never close)", async () => {
    const writable = stubSavePicker();
    const chunk0 = patternBytes(16);
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      if (String(input) === FILE_READ_PATH) {
        const signal = init?.signal as AbortSignal | undefined;
        return new Response(
          new ReadableStream<Uint8Array>({
            start(controller) {
              controller.enqueue(chunk0);
              // Mirror the real fetch: aborting the request errors the
              // body stream (the runner is parked inside reader.read()).
              signal?.addEventListener("abort", () => {
                controller.error(new DOMException("aborted", "AbortError"));
              });
            },
          }),
          { status: 200, headers: { "Content-Type": "application/octet-stream" } },
        );
      }
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload("spc-files-test", "/", entryOf("a.bin", 16));
    await until(() => record(id).sent === 16, "first chunk written");
    cancelTransfer(id);
    await until(() => record(id).state === "aborted", "aborted");

    // 停止 = 停止,且不留半截文件:abort 回滚已写字节,close 从未发生。
    expect(writable.abortCalls).toBe(1);
    expect(writable.closeCalls).toBe(0);
    expect(record(id).state).not.toBe("committed");
  });

  it("blob fallback (no picker, small file) keeps working: one Blob, whole bytes, saveBlob", async () => {
    stubPickerAbsent();
    const sink = stubSaveSink();
    sinkRestore = sink.restore;
    const bytes = patternBytes(40);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === FILE_READ_PATH) {
        return streamResponse([bytes.subarray(0, 15), bytes.subarray(15)]);
      }
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload("spc-files-test", "/", entryOf("small.bin", bytes.length));
    await until(() => record(id).state === "committed", "committed");

    expect(record(id).sent).toBe(bytes.length);
    expect(sink.createdBlobs).toHaveLength(1);
    expect(sink.createdBlobs[0]?.size).toBe(bytes.length);
  });

  it("over the cap with no streaming API: typed refusal before any request", async () => {
    stubPickerAbsent();
    fetchMock.mockImplementation(async (input: unknown) => {
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload(
      "spc-files-test",
      "/",
      entryOf("nas-iso.iso", DOWNLOAD_BLOB_FALLBACK_MAX_BYTES + 1),
    );
    await until(() => record(id).state === "failed", "failed");

    const rec = record(id);
    expect(rec.errorCode).toBe(DOWNLOAD_TOO_LARGE_CODE);
    // The refusal names the SAME limit the guard enforces ({limit} filled
    // from the constant) — never a second number.
    expect(rec.errorMessage).toBe(
      translate("en", "transfer.download.overFallbackLimit").replace(
        "{limit}",
        `${DOWNLOAD_BLOB_FALLBACK_MAX_BYTES / (1024 * 1024)} MiB`,
      ),
    );
    expect(rec.state).not.toBe("committed");
    expect(fetchMock).not.toHaveBeenCalled(); // refused before any byte moved
  });

  it("stream drift beyond the cap (listing size lied) refuses on the received-bytes evidence instead of OOM", async () => {
    stubPickerAbsent();
    const sink = stubSaveSink();
    sinkRestore = sink.restore;
    // One 1 MiB buffer re-viewed 300×: the STREAM claims 300 MiB (over the
    // 256 MiB cap) while the test allocates ~1 MiB — the guard must trip
    // on the stream's own byte count, not the (under-cap) listing size.
    const unit = patternBytes(1 << 20);
    const chunks = Array.from({ length: 300 }, () => unit);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === FILE_READ_PATH) return streamResponse(chunks);
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload("spc-files-test", "/", entryOf("drift.bin", 1 << 20));
    await until(() => record(id).state === "failed", "failed");

    const rec = record(id);
    expect(rec.errorCode).toBe(DOWNLOAD_TOO_LARGE_CODE);
    expect(rec.sent).toBeGreaterThan(DOWNLOAD_BLOB_FALLBACK_MAX_BYTES);
    // The refusal path cancelled the reader and never built a Blob.
    expect(sink.createdBlobs).toHaveLength(0);
    expect(rec.state).not.toBe("committed");
  });

  /* --- naslo-2a1u: 提前 EOF 的 commit 门 --------------------------------
   * 服务端/代理截断的响应体以干净的 done 结束——传输层无错,但收到的字节
   * 少于 listing 声明的 size。修前是假 committed + 残缺文件;钉测要求
   * typed 客户端拒绝(既有 failed 呈现)且不落盘。                       */

  it("a body that ends before the declared size is failed, never committed (streaming path aborts the writable)", async () => {
    const writable = stubSavePicker();
    const bytes = patternBytes(32);
    fetchMock.mockImplementation(async (input: unknown) => {
      // EOF after 12 of the declared 32 bytes — a clean, error-free cut.
      if (String(input) === FILE_READ_PATH) return streamResponse([bytes.subarray(0, 12)]);
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload("spc-files-test", "/", entryOf("cut.iso", bytes.length));
    await until(() => record(id).state === "failed", "failed");

    const rec = record(id);
    expect(rec.errorCode).toBe(DOWNLOAD_TRUNCATED_CODE);
    expect(rec.errorMessage).toBe(
      translate("en", "transfer.download.truncated")
        .replace("{received}", "12")
        .replace("{declared}", "32"),
    );
    expect(rec.sent).toBe(12); // the honest received count stays visible
    // The partial file was discarded (abort rolled it back), never closed
    // out as complete.
    expect(writable.abortCalls).toBe(1);
    expect(writable.closeCalls).toBe(0);
    expect(rec.state).not.toBe("committed");
  });

  it("a short body on the blob fallback refuses before any Blob is built", async () => {
    stubPickerAbsent();
    const sink = stubSaveSink();
    sinkRestore = sink.restore;
    const bytes = patternBytes(40);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === FILE_READ_PATH) return streamResponse([bytes.subarray(0, 15)]);
      throw new Error(`unexpected fetch ${String(input)}`);
    });

    const id = enqueueDownload("spc-files-test", "/", entryOf("cut.bin", bytes.length));
    await until(() => record(id).state === "failed", "failed");

    const rec = record(id);
    expect(rec.errorCode).toBe(DOWNLOAD_TRUNCATED_CODE);
    expect(rec.sent).toBe(15);
    // The refusal path never handed the truncated buffer to the save flow.
    expect(sink.createdBlobs).toHaveLength(0);
    expect(rec.state).not.toBe("committed");
  });
});

describe("archive byte-save (naslo-twfx: 归档字节腿复用下载纪律)", () => {
  let restoreSink: (() => void) | null = null;
  afterEach(() => {
    restoreSink?.();
    restoreSink = null;
  });

  /** An archive GET response: byte stream + the server's own
   * Content-Length declaration (the commit gate's evidence). */
  function archiveResponse(chunks: Uint8Array[], declared: number | null): Response {
    return new Response(
      new ReadableStream<Uint8Array>({
        start(controller) {
          for (const c of chunks) controller.enqueue(c);
          controller.close();
        },
      }),
      {
        status: 200,
        headers: {
          "Content-Type": "application/zip",
          ...(declared === null ? {} : { "Content-Length": String(declared) }),
        },
      },
    );
  }

  it("streams the response into the picked file chunk-by-chunk and reports saved", async () => {
    const writable = stubSavePicker();
    const bytes = patternBytes(36);
    const res = archiveResponse([bytes.subarray(0, 16), bytes.subarray(16)], bytes.length);

    const out = await saveArchiveBytes(res, "archive-uid-1.zip");

    expect(out).toEqual({ outcome: "saved" });
    expect(writable.writes).toHaveLength(2);
    expect(bytesEqual(writable.writes[0] ?? new Uint8Array(), bytes.subarray(0, 16))).toBe(true);
    expect(bytesEqual(writable.writes[1] ?? new Uint8Array(), bytes.subarray(16))).toBe(true);
    expect(writable.closeCalls).toBe(1);
    expect(writable.abortCalls).toBe(0);
  });

  it("a picker SecurityError (activation expired during the poll) degrades to the capped blob path", async () => {
    vi.stubGlobal(
      "showSaveFilePicker",
      vi.fn(async () => {
        throw new DOMException("A user gesture is required", "SecurityError");
      }),
    );
    const sink = stubSaveSink();
    restoreSink = sink.restore;
    const bytes = patternBytes(20);
    const res = archiveResponse([bytes], bytes.length);

    const out = await saveArchiveBytes(res, "archive-uid-2.zip");

    expect(out).toEqual({ outcome: "saved" });
    expect(sink.createdBlobs).toHaveLength(1);
    expect(sink.createdBlobs[0]?.size).toBe(bytes.length);
  });

  it("a user picker cancel is an honest cancelled, nothing saved and no invented failure", async () => {
    vi.stubGlobal(
      "showSaveFilePicker",
      vi.fn(async () => {
        throw new DOMException("the user aborted a request", "AbortError");
      }),
    );
    const sink = stubSaveSink();
    restoreSink = sink.restore;
    const res = archiveResponse([patternBytes(4)], 4);

    const out = await saveArchiveBytes(res, "archive-uid-3.zip");

    expect(out).toEqual({ outcome: "cancelled" });
    expect(sink.createdBlobs).toHaveLength(0);
  });

  it("a body short of the declared Content-Length refuses typed and aborts the writable (never a partial archive)", async () => {
    const writable = stubSavePicker();
    const bytes = patternBytes(32);
    const res = archiveResponse([bytes.subarray(0, 12)], bytes.length);

    const out = await saveArchiveBytes(res, "archive-uid-4.zip");

    expect(out.outcome).toBe("refused");
    if (out.outcome !== "refused") return;
    expect(out.code).toBe(DOWNLOAD_TRUNCATED_CODE);
    expect(out.message).toBe(
      translate("en", "files.archive.download.truncated")
        .replace("{received}", "12")
        .replace("{declared}", "32"),
    );
    expect(writable.abortCalls).toBe(1);
    expect(writable.closeCalls).toBe(0);
  });

  it("over the blob-fallback cap with no picker refuses typed before any Blob is built", async () => {
    stubPickerAbsent();
    const sink = stubSaveSink();
    restoreSink = sink.restore;
    // 257 MiB in 1 MiB chunks: the stream's own byte count trips the cap.
    const unit = patternBytes(1 << 20);
    const chunks = Array.from({ length: DOWNLOAD_BLOB_FALLBACK_MAX_BYTES / (1 << 20) + 1 }, () => unit);
    const declared = chunks.length * unit.length;
    const res = archiveResponse(chunks, declared);

    const out = await saveArchiveBytes(res, "archive-uid-5.zip");

    expect(out.outcome).toBe("refused");
    if (out.outcome !== "refused") return;
    expect(out.code).toBe(DOWNLOAD_TOO_LARGE_CODE);
    expect(out.message).toBe(
      translate("en", "files.archive.download.overLimit").replace(
        "{limit}",
        `${DOWNLOAD_BLOB_FALLBACK_MAX_BYTES / (1024 * 1024)} MiB`,
      ),
    );
    expect(sink.createdBlobs).toHaveLength(0);
  });

  it("no Content-Length declaration skips the commit gate honestly (the header is the only evidence)", async () => {
    stubPickerAbsent();
    const sink = stubSaveSink();
    restoreSink = sink.restore;
    const bytes = patternBytes(8);
    const res = archiveResponse([bytes], null);

    const out = await saveArchiveBytes(res, "archive-uid-6.zip");

    expect(out).toEqual({ outcome: "saved" });
    expect(sink.createdBlobs[0]?.size).toBe(bytes.length);
  });
});

/* ----------------------------------------------------------------------- */
/* Drop uploads + rename-retry (naslo-w8r0v)                                */
/* ----------------------------------------------------------------------- */

describe("drop uploads: mkdir-first sequencing (naslo-w8r0v)", () => {
  function jsonResponse(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }

  it("runs the ancestor mkdir legs before the tus session, level by level; ALREADY_EXISTS skips", async () => {
    const { file, bytes } = makeFile("drop bytes");
    const tusCalls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
      if (request.method === "PATCH") return { status: 204, headers: { "Upload-Offset": String(bytes.length) } };
      throw new Error("unexpected tus request " + request.method);
    });
    const wireCalls: string[] = [];
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === FILE_MKDIR_PATH) {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        wireCalls.push(`mkdir:${body.path ?? ""}`);
        // The first level already exists (the only tolerated refusal); the
        // second level is genuinely created.
        if (wireCalls.length === 1) {
          return jsonResponse(409, { error: { code: "ALREADY_EXISTS", message: "files: the target already exists: docs" } });
        }
        return jsonResponse(200, { rootId: "spc-x", path: body.path ?? "", isDir: true, size: 0 });
      }
      throw new Error(`unexpected fetch ${url}`);
    });

    const id = enqueueDropUpload(file, "spc-x", "/docs", "sub/a.txt", ["docs", "docs/sub"]);
    await until(() => record(id).state === "committed", "committed");

    // mkdir FIRST (levels in order), tus session afterwards; the tus
    // creation's destination path is the nested relative path.
    expect(wireCalls).toEqual(["mkdir:docs", "mkdir:docs/sub"]);
    expect(tusCalls.map((call) => call.method)).toEqual(["POST", "PATCH"]);
    expect(decodeTusMetadata(requestHeader(tusCalls[0] as TusRequestRecord, "Upload-Metadata"))["path"]).toBe("docs/sub/a.txt");
    expect(record(id).path).toBe("/docs/sub/a.txt");
    expect(record(id).fileName).toBe("sub/a.txt");
  });

  it("a mkdir refusal fails the transfer verbatim before any tus traffic", async () => {
    const { file } = makeFile("doomed");
    const tusCalls = stubTusXHR(() => {
      return { status: 201, headers: { Location: "/api/v1/uploads/never" } };
    });
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === FILE_MKDIR_PATH) {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: `files: mkdir ${body.path ?? ""}: permission denied` } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });

    const id = enqueueDropUpload(file, "spc-x", "/docs", "sub/a.txt", ["docs", "docs/sub"]);
    await until(() => record(id).state === "failed", "failed");

    expect(record(id).errorCode).toBe("PERMISSION_DENIED");
    expect(record(id).errorMessage).toContain("permission denied");
    // No session was ever opened: a deterministic refusal never turns into
    // a byte transfer.
    expect(tusCalls).toHaveLength(0);
  });

  it("ensureDropDirs creates every level sequentially in the caller's order", async () => {
    const wireCalls: string[] = [];
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === FILE_MKDIR_PATH) {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        wireCalls.push(body.path ?? "");
        return jsonResponse(200, { rootId: "spc-x", path: body.path ?? "", isDir: true, size: 0 });
      }
      throw new Error(`unexpected fetch ${url}`);
    });

    await ensureDropDirs("spc-x", ["a", "a/b", "c"]);
    expect(wireCalls).toEqual(["a", "a/b", "c"]);
  });
});

describe("rename-retry (naslo-w8r0v: TARGET_OCCUPIED rows)", () => {
  function jsonResponse(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }

  it("probes name(n).ext through stat, retires the old session, and re-uploads under the free name", async () => {
    let phase = 1; // 1 = the occupied first attempt, 2 = the retry
    const tusCalls = stubTusXHR((request) => {
      if (request.method === "POST") {
        if (phase === 1) return { status: 201, headers: { Location: "/api/v1/uploads/u1" } };
        return { status: 201, headers: { Location: "/api/v1/uploads/u2" } };
      }
      if (request.method === "PATCH") {
        if (phase === 1) {
          phase = 2;
          return { status: 409, body: "TARGET_OCCUPIED: files: target already exists" };
        }
        return { status: 204, headers: { "Upload-Offset": String(bytes.length) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });
    const statCalls: string[] = [];
    const deleteCalls: Array<{ url: string; resumable: string | undefined }> = [];
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === FILE_STAT_PATH) {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        statCalls.push(body.path ?? "");
        if (body.path === "docs/notes(1).txt") {
          // Occupied: the stat answers with the object's facts.
          return jsonResponse(200, {
            name: "notes(1).txt", path: body.path, isDir: false, size: 3,
            modTime: "2026-11-13T00:00:00Z", objectToken: "tok",
          });
        }
        // Free: the ONLY evidence is a typed NOT_FOUND.
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "files: no such object" } });
      }
      // tus resource URLs are absolute (tusResourceURL): match by pathname.
      if (method === "DELETE" && new URL(url).pathname === "/api/v1/uploads/u1") {
        const headers = (init?.headers ?? {}) as Record<string, string>;
        deleteCalls.push({ url: new URL(url).pathname, resumable: headers["Tus-Resumable"] });
        return new Response(null, { status: 204 });
      }
      throw new Error(`unexpected fetch ${method} ${url}`);
    });
    const { file, bytes } = makeFile("retry bytes");

    const id = enqueueUpload(file, "spc-x", "/docs");
    await until(
      () => record(id).state === "failed" && record(id).errorCode === "TARGET_OCCUPIED",
      "failed with TARGET_OCCUPIED",
    );
    expect(record(id).uploadUid).toBe("u1");

    renameRetryUpload(id);
    await until(() => record(id).state === "committed", "committed after rename-retry");

    // name(1).ext was taken (stat 200), name(2).ext answered NOT_FOUND.
    expect(statCalls).toEqual(["docs/notes(1).txt", "docs/notes(2).txt"]);
    // The superseded session was retired with the tus termination word.
    expect(deleteCalls).toEqual([{ url: "/api/v1/uploads/u1", resumable: "1.0.0" }]);
    // The record moved to the free name and the new session's metadata
    // carries the new nested destination.
    expect(record(id).fileName).toBe("notes(2).txt");
    expect(record(id).path).toBe("/docs/notes(2).txt");
    expect(record(id).uploadUid).toBe("u2");
    const posts = tusCalls.filter((call) => call.method === "POST");
    expect(posts).toHaveLength(2);
    expect(decodeTusMetadata(requestHeader(posts[1] as TusRequestRecord, "Upload-Metadata"))["path"]).toBe("docs/notes(2).txt");
  });

  it("a lost File handle refuses honestly instead of pretending to retry", async () => {
    stubTusXHR(() => ({ status: 409, body: "TARGET_OCCUPIED: files: target already exists" }));
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, { error: { code: "TARGET_OCCUPIED", message: "files: target already exists" } }),
    );
    // Enqueue the record through the store directly: no File handle ever
    // existed for it (the restored-record shape).
    const id = transferStore.getState().enqueue({
      kind: "upload",
      rootId: "spc-x",
      path: "/docs/notes.txt",
      fileName: "notes.txt",
      totalSize: 5,
      sent: 5,
      state: "failed",
      errorCode: "TARGET_OCCUPIED",
      errorMessage: "files: target already exists",
    });

    renameRetryUpload(id);
    await until(() => record(id).errorCode === "INTERNAL", "honest refusal");

    expect(record(id).state).toBe("failed");
    expect(record(id).errorMessage).toContain("no longer available in this browser session");
  });
});
