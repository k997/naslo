/*
 * 前端增量 SHA-256 与传输会话 wire-pin 单测(naslo-d9x.4,任务 §7 验收)。
 *
 * A. 增量喂入 ≡ 一次性哈希(验收钉:1B / 3MiB / 8MiB-1 三个边界长度,
 *    多种喂入尺寸逐字节一致;1B 等价性由"小缓冲全缓冲 1B + 大缓冲
 *    边界 1B"钉住——全缓冲逐字节对 8MiB 是 O(8M) 次调用,负载下超
 *    5s 超时(naslo-3xv),而块边界形态与之代数等价,见 feedBulkWithByteTail)。
 *    真值 = node:crypto createHash;被测 =
 *    纯 TS Sha256Stream 与 sha256Hex(其 crypto.subtle 快路径在 jsdom
 *    下落到同一纯 TS 实现)。
 * B. 已知向量:sha256("abc")、sha256("")。
 * C. tus wire 面:POST creation + Upload-Metadata、HEAD authoritative offset,
 *    PATCH acknowledged offset and final publish; termination is DELETE.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  MAX_UPLOAD_CHUNK_BYTES,
  Sha256Stream,
  isNoResponseUploadError,
  sha256Hex,
  sha256HexChunked,
  splitChunks,
  uploadTusFile,
  tusResourceURL,
  TUS_UPLOAD_ENDPOINT,
  UPLOAD_ADJUDICATE_PATH,
  adjudicateUpload,
} from "./upload.ts";
import { isApiError, on401 } from "./client.ts";
import { stubTusXHR, type TusRequestRecord, type TusResponseRecord } from "../testSupport/tusXhr.ts";

/** 真值:SHA-256 标准参考值(Node 内建 crypto 离线计算;LCG 夹具确定性
 * 可复现,见下方 pseudoRandom)。真值在测试外求一次,测试内钉死——
 * jsdom 环境零依赖 node 内置模块,tsc types 只有 vite/client。 */
const TRUTH: Record<number, string> = {
  1: "966c7c47125c74575a9a1153b799faf55be33a04e3d9f98760a3eeac377103df",
  3145728: "7e6f231f46c7565a0318017a3aebaf32cdd5a1cd089732d16a1fe007ceaa8786",
  8388607: "17dc2e20483c22e889b4450c59c687469229b3250d826e2861645afd8fc48798",
  // (16MiB-1 真值已随 naslo-7a2k 移除:16MiB 切块用例改为逐字节内容恒等,
  // 不再在测试体内重推该长度的纯 TS SHA-256;见该用例内注释。)
  200: "e07f5a2c80dfbbc24cba5e35af18488559ae12a2031d7840ed2b545c2d62e281",
};

/** 确定性伪随机字节(LCG):同一长度永远同一内容,测试可复现。 */
function pseudoRandom(length: number): Uint8Array {
  const out = new Uint8Array(length);
  let state = 0x2545f491;
  for (let i = 0; i < length; i++) {
    state = Math.imul(state, 0x00343fd) + 0x269ec3 >>> 0;
    out[i] = (state >>> 13) & 0xff;
  }
  return out;
}

function feedInChunks(data: Uint8Array, feedSize: number): string {
  const stream = new Sha256Stream();
  for (let off = 0; off < data.length; off += feedSize) {
    stream.update(data.subarray(off, Math.min(off + feedSize, data.length)));
  }
  return stream.digestHex();
}

/** 1B 喂入的边界等价形态:主体按 64B(SHA-256 块大小)对齐喂入,
 *  末 64 字节逐字节喂入。纯 TS 流的增量代数完全由 64B 块缓冲决定:
 *  主体对齐时块切分序列与全缓冲逐字节一致,末 64B 逐字节恰好覆盖
 *  "第 64 字节补满块触发压缩"与尾块逐字节填充的边界路径。对 8MiB
 *  把 O(8.4M) 次 update 降到 O(8.4M/64)+64 ≈ 13.1 万次。 */
function feedBulkWithByteTail(data: Uint8Array): string {
  const stream = new Sha256Stream();
  const bulk = Math.max(0, data.length - 64);
  for (let off = 0; off < bulk; off += 64) {
    stream.update(data.subarray(off, Math.min(off + 64, bulk)));
  }
  for (let i = bulk; i < data.length; i++) {
    stream.update(data.subarray(i, i + 1));
  }
  return stream.digestHex();
}

describe("A. 增量喂入与一次性哈希逐字节一致(验收 1B / 3MiB / 8MiB-1)", () => {
  const lengths = [1, 3 * 1024 * 1024, (8 << 20) - 1];
  // 1B 移出此循环:8MiB 逐字节是 8.4M 次 update,基线实测 5.6s,负载下必超
  // 5s 默认超时(naslo-3xv flaky)。1B 等价性由下方两个用例钉住:
  // 小缓冲(200B)全缓冲逐字节 + 大缓冲边界逐字节(feedBulkWithByteTail)。
  const feedSizes = [64, 1000, 3 * 1024 * 1024, MAX_UPLOAD_CHUNK_BYTES];

  it("length 200: 按 1B 喂入 = 一次性", () => {
    // 全缓冲逐字节保留在小尺寸:200B = 3 个满块 + 8B 尾块,逐字节覆盖
    // 补满块触发压缩与尾块填充两条路径,代价 O(200) 次调用。
    expect(feedInChunks(pseudoRandom(200), 1)).toBe(TRUTH[200] as string);
  });

  for (const length of lengths) {
    const data = pseudoRandom(length);
    const truth = TRUTH[length] as string;

    it(`length ${length}: 整块喂入 = node:crypto`, () => {
      const stream = new Sha256Stream();
      stream.update(data);
      expect(stream.digestHex()).toBe(truth);
    });

    for (const feed of feedSizes) {
      it(`length ${length}: 按 ${feed}B 喂入 = 一次性`, () => {
        expect(feedInChunks(data, feed)).toBe(truth);
      });
    }

    it(`length ${length}: 1B 边界喂入(主体 64B 对齐 + 末 64B 逐字节)= 一次性`, () => {
      // length=1 时 bulk=0,此形态退化为全缓冲逐字节,1B 路径在本长度仍被完整覆盖。
      expect(feedBulkWithByteTail(data)).toBe(truth);
    });

    it(`length ${length}: sha256Hex 与 sha256HexChunked 同答案`, async () => {
      expect(await sha256Hex(data)).toBe(truth);
      expect(sha256HexChunked(data, MAX_UPLOAD_CHUNK_BYTES)).toBe(truth);
    });
  }

  it("16MiB-1 字节按 8MiB 切块:2 块,尾块 8MiB-1", () => {
    const data = pseudoRandom(2 * (8 << 20) - 1);
    const chunks = splitChunks(data, MAX_UPLOAD_CHUNK_BYTES);
    expect(chunks).toHaveLength(2);
    expect(chunks[0]?.length).toBe(8 << 20);
    expect(chunks[1]?.length).toBe((8 << 20) - 1);
    // 切块内容恒等:块序拼接 == 源字节,逐字节核对(sendChunk wire 用例
    // 同款理由:toEqual 对多 MiB typed array 病态慢)。断言信息集 =
    // offset/长度/顺序/内容,逐字节恒等强于摘要等价;且不再在测试体内
    // 重推 16MiB 纯 TS SHA-256(独跑 ~0.85s,12 核饱和 5.3x 下单独超
    // 5s 预算 = naslo-7a2k 红)。“跨块喂入摘要代数”仍由上方 8MiB-1
    // 的 64B/1000B 多块喂入与 sha256HexChunked 同答案用例钉住。
    let same = true;
    let offset = 0;
    for (const c of chunks) {
      for (let i = 0; i < c.length; i++) {
        if (c[i] !== data[offset + i]) {
          same = false;
          break;
        }
      }
      if (!same) break;
      offset += c.length;
    }
    expect(same).toBe(true);
    expect(offset).toBe(data.length);
  });

  it("空输入与已知向量 FIPS 180-4 / RFC 6234", () => {
    expect(feedInChunks(new Uint8Array(0), 64)).toBe(
      "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
    );
    expect(feedInChunks(new TextEncoder().encode("abc"), 64)).toBe(
      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    );
  });
});

/* ------------------------------------------------------------------ */
/* C. tus wire-pin: creation, authoritative offset, cancellation, errors. */
/* ------------------------------------------------------------------ */

const UID = "upl-abcdefghij0123456789ab";

function metadataOf(header: string | undefined): Record<string, string> {
  if (header === undefined || header === "") return {};
  return Object.fromEntries(header.split(",").map((item) => {
    const [key, encoded = ""] = item.split(" ", 2);
    return [key ?? "", encoded === "" ? "" : atob(encoded)];
  }));
}

function bodyBytes(body: unknown): Promise<Uint8Array> {
  if (!(body instanceof Blob)) throw new Error("tus PATCH body is not a Blob");
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.addEventListener("load", () => resolve(new Uint8Array(reader.result as ArrayBuffer)));
    reader.addEventListener("error", () => reject(reader.error ?? new Error("blob read failed")));
    reader.readAsArrayBuffer(body);
  });
}

function requestHeader(request: TusRequestRecord, name: string): string | undefined {
  const key = Object.keys(request.headers).find((candidate) => candidate.toLowerCase() === name.toLowerCase());
  return key === undefined ? undefined : request.headers[key];
}

beforeEach(() => {
  document.cookie = "naslo_csrf=test-token";
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("C. tus upload wire", () => {
  it("creates with declared SHA-256 metadata and reports only server-confirmed offsets", async () => {
    const bytes = new TextEncoder().encode("tus bytes");
    const file = new File([bytes], "report.txt");
    const digest = await sha256Hex(bytes);
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") {
        return {
          status: 201,
          headers: { Location: "/api/v1/uploads/" + UID },
        };
      }
      if (request.method === "PATCH") {
        return { status: 204, headers: { "Upload-Offset": String(bytes.length) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });
    const offsets: number[] = [];
    const uids: string[] = [];
    const result = await uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "docs/report.txt",
      sha256: digest,
      onOffset: (offset) => offsets.push(offset),
      onUploadUid: (uid) => uids.push(uid),
    });

    expect(result).toEqual({ uid: UID, completedBy: "PATCH" });
    expect(uids).toEqual([UID]);
    expect(offsets).toEqual([bytes.length, bytes.length]);
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH"]);
    const create = calls[0];
    expect(create?.url).toBe(new URL(TUS_UPLOAD_ENDPOINT, window.location.href).toString());
    expect(requestHeader(create!, "Tus-Resumable")).toBe("1.0.0");
    expect(requestHeader(create!, "Upload-Length")).toBe(String(bytes.length));
    expect(metadataOf(requestHeader(create!, "Upload-Metadata"))).toEqual({
      rootId: "spc-upload-test",
      path: "docs/report.txt",
      sha256: digest,
    });
    expect(requestHeader(create!, "X-CSRF-Token")).toBe("test-token");
    expect(requestHeader(create!, "Idempotency-Key")).toBeTruthy();

    const patch = calls[1];
    expect(patch?.url).toBe(tusResourceURL(UID));
    expect(requestHeader(patch!, "Tus-Resumable")).toBe("1.0.0");
    expect(requestHeader(patch!, "Upload-Offset")).toBe("0");
    expect(requestHeader(patch!, "Content-Type")).toBe("application/offset+octet-stream");
    expect(requestHeader(patch!, "X-CSRF-Token")).toBe("test-token");
    const sent = await bodyBytes(patch?.body);
    expect(sent.length).toBe(bytes.length);
    expect(sent.every((byte, index) => byte === bytes[index])).toBe(true);
  });

  it("resumes with HEAD authority and never creates a replacement if that resource is missing", async () => {
    const bytes = new TextEncoder().encode("abcdef");
    const file = new File([bytes], "resume.txt");
    const calls = stubTusXHR((request) => {
      if (request.method === "HEAD") {
        return {
          status: 200,
          headers: { "Upload-Offset": "3", "Upload-Length": String(bytes.length) },
        };
      }
      if (request.method === "PATCH") {
        expect(requestHeader(request, "Upload-Offset")).toBe("3");
        return { status: 204, headers: { "Upload-Offset": String(bytes.length) } };
      }
      throw new Error("unexpected tus request " + request.method);
    });
    const offsets: number[] = [];
    await expect(uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "resume.txt",
      sha256: "aa".repeat(32),
      uploadUid: UID,
      onOffset: (offset) => offsets.push(offset),
      onUploadUid: () => undefined,
    })).resolves.toEqual({ uid: UID, completedBy: "PATCH" });
    expect(calls.map((call) => call.method)).toEqual(["HEAD", "PATCH"]);
    expect(offsets).toEqual([3, bytes.length, bytes.length]);

    const missing = stubTusXHR((request) => {
      expect(request.method).toBe("HEAD");
      return { status: 404, body: "ERR_UPLOAD_NOT_FOUND: upload does not exist" };
    });
    const error = await uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "resume.txt",
      sha256: "aa".repeat(32),
      uploadUid: UID,
      onOffset: () => undefined,
      onUploadUid: () => undefined,
    }).catch((reason: unknown) => reason);
    expect(isApiError(error) && error.code).toBe("NOT_FOUND");
    expect(missing.map((call) => call.method)).toEqual(["HEAD"]);
  });

  it("keeps OPERATION_UNCERTAIN verbatim and makes exactly one final PATCH attempt", async () => {
    const file = new File(["uncertain"], "uncertain.txt");
    const calls = stubTusXHR((request): TusResponseRecord => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/" + UID } };
      if (request.method === "PATCH") {
        return { status: 503, body: "OPERATION_UNCERTAIN: COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/" + UID + "/adjudicate" };
      }
      throw new Error("unexpected tus request " + request.method);
    });
    const error = await uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "uncertain.txt",
      sha256: "bb".repeat(32),
      onOffset: () => undefined,
      onUploadUid: () => undefined,
    }).catch((reason: unknown) => reason);
    expect(isApiError(error)).toBe(true);
    if (isApiError(error)) {
      expect(error.status).toBe(503);
      expect(error.code).toBe("OPERATION_UNCERTAIN");
      expect(error.message).toBe("COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/" + UID + "/adjudicate");
    }
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH"]);
  });

  it("keeps the UID from a zero-byte uncertain creation response", async () => {
    const file = new File([], "empty.txt");
    const calls = stubTusXHR((request) => {
      expect(request.method).toBe("POST");
      return {
        status: 503,
        headers: { Location: "/api/v1/uploads/" + UID },
        body: "OPERATION_UNCERTAIN: COMMIT_UNCERTAIN: adjudicate this upload",
      };
    });
    const uids: string[] = [];
    const error = await uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "empty.txt",
      sha256: "cc".repeat(32),
      onOffset: () => undefined,
      onUploadUid: (uid) => uids.push(uid),
    }).catch((reason: unknown) => reason);
    expect(isApiError(error) && error.code).toBe("OPERATION_UNCERTAIN");
    expect(uids).toEqual([UID]);
    expect(calls.map((call) => call.method)).toEqual(["POST"]);
  });

  it("treats a lost creation response as uncertain and does not retry", async () => {
    const file = new File(["bytes"], "lost.txt");
    const calls = stubTusXHR(() => null);
    const controller = new AbortController();
    const pending = uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "lost.txt",
      sha256: "dd".repeat(32),
      signal: controller.signal,
      onOffset: () => undefined,
      onUploadUid: () => undefined,
    });
    while (calls.length === 0) await new Promise((resolve) => setTimeout(resolve, 0));
    controller.abort();
    const error = await pending.catch((reason: unknown) => reason);
    expect(isApiError(error) && error.code).toBe("OPERATION_UNCERTAIN");
    expect(calls.map((call) => call.method)).toEqual(["POST"]);
  });

  it("marks a no-response mid-PATCH transport failure as noResponse, distinct from an answered refusal (naslo-ku1q)", async () => {
    // Larger than one chunk so the interrupted PATCH is NOT the final
    // publish (a lost final PATCH stays OPERATION_UNCERTAIN).
    const bytes = pseudoRandom(MAX_UPLOAD_CHUNK_BYTES + 5);
    const file = new File([bytes as unknown as BlobPart], "netcut.txt");
    let networkDown = true;
    const calls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/" + UID } };
      if (request.method === "PATCH" && networkDown) {
        networkDown = false;
        throw new Error("network dropped"); // XHR error: NO HTTP response
      }
      throw new Error("unexpected tus request " + request.method);
    });

    const error = await uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "netcut.txt",
      sha256: "11".repeat(32),
      onOffset: () => undefined,
      onUploadUid: () => undefined,
    }).catch((reason: unknown) => reason);

    expect(isApiError(error)).toBe(true);
    if (isApiError(error)) {
      // Status 0 = the channel died before any answer (tus itself uses 0
      // for originalResponse-less DetailedErrors); the marker detail is
      // what the runner's recoverability decision reads.
      expect(error.status).toBe(0);
      expect(error.code).toBe("INTERNAL");
      expect(error.wire.details?.["noResponse"]).toBe("true");
      expect(error.message).toMatch(/failed to upload chunk at offset 0/);
    }
    expect(isNoResponseUploadError(error)).toBe(true);
    expect(calls.map((call) => call.method)).toEqual(["POST", "PATCH"]);
  });

  it("an answered refusal (HTTP response present) is NOT marked noResponse (naslo-ku1q)", async () => {
    const file = new File(["answered"], "answered.txt");
    stubTusXHR((request) => {
      if (request.method === "POST") return { status: 409, body: "TARGET_OCCUPIED: files: target already exists" };
      throw new Error("unexpected tus request " + request.method);
    });
    const error = await uploadTusFile({
      file,
      rootId: "spc-upload-test",
      path: "answered.txt",
      sha256: "22".repeat(32),
      onOffset: () => undefined,
      onUploadUid: () => undefined,
    }).catch((reason: unknown) => reason);
    expect(isApiError(error) && error.code).toBe("TARGET_OCCUPIED");
    expect(isNoResponseUploadError(error)).toBe(false);
  });

  it("raises the global 401 event EXACTLY ONCE per 401 response and still rejects typed (naslo-4gmm)", async () => {
    const file = new File(["session gone"], "expired.txt");
    const calls = stubTusXHR((request): TusResponseRecord => {
      if (request.method === "POST") return { status: 401, body: "UNAUTHORIZED: account: session required" };
      throw new Error("unexpected tus request " + request.method);
    });
    const fired: number[] = [];
    const unsubscribe = on401((status) => fired.push(status));
    try {
      const error = await uploadTusFile({
        file,
        rootId: "spc-upload-test",
        path: "expired.txt",
        sha256: "ee".repeat(32),
        onOffset: () => undefined,
        onUploadUid: () => undefined,
      }).catch((reason: unknown) => reason);
      // The typed rejection the caller surfaces inline is UNCHANGED —
      // the event is ADDITIVE teardown semantics, not an error rewrite.
      expect(isApiError(error)).toBe(true);
      if (isApiError(error)) expect(error.status).toBe(401);
      // Same semantics as an in-band 401 through request(): one event
      // per 401 response (onAfterResponse is the exactly-once
      // observation point; onError carries the SAME response and must
      // not fire a second event).
      expect(fired).toEqual([401]);
      expect(calls.map((call) => call.method)).toEqual(["POST"]);
    } finally {
      unsubscribe();
    }
  });

  it("raises the 401 event on a resumed (HEAD) session-death answer too (naslo-4gmm)", async () => {
    const file = new File(["resume"], "resume-401.txt");
    stubTusXHR((request): TusResponseRecord => {
      if (request.method === "HEAD") return { status: 401, body: "UNAUTHORIZED: account: session required" };
      throw new Error("unexpected tus request " + request.method);
    });
    const fired: number[] = [];
    const unsubscribe = on401((status) => fired.push(status));
    try {
      const error = await uploadTusFile({
        file,
        rootId: "spc-upload-test",
        path: "resume-401.txt",
        sha256: "ff".repeat(32),
        uploadUid: UID,
        onOffset: () => undefined,
        onUploadUid: () => undefined,
      }).catch((reason: unknown) => reason);
      expect(isApiError(error) && error.status).toBe(401);
      expect(fired).toEqual([401]);
    } finally {
      unsubscribe();
    }
  });

  it("does NOT raise the 401 event for a non-401 tus failure (naslo-4gmm)", async () => {
    const file = new File(["uncertain"], "uncertain-quiet.txt");
    stubTusXHR((request): TusResponseRecord => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/" + UID } };
      if (request.method === "PATCH") return { status: 503, body: "OPERATION_UNCERTAIN: COMMIT_UNCERTAIN: adjudicate" };
      throw new Error("unexpected tus request " + request.method);
    });
    const fired: number[] = [];
    const unsubscribe = on401((status) => fired.push(status));
    try {
      const error = await uploadTusFile({
        file,
        rootId: "spc-upload-test",
        path: "uncertain-quiet.txt",
        sha256: "ab".repeat(32),
        onOffset: () => undefined,
        onUploadUid: () => undefined,
      }).catch((reason: unknown) => reason);
      expect(isApiError(error) && error.code).toBe("OPERATION_UNCERTAIN");
      expect(fired).toEqual([]);
    } finally {
      unsubscribe();
    }
  });
});

/* ------------------------------------------------------------------ */
/* D. uploads adjudication face (naslo-1a86, internal/api/upload.go      */
/*    handleAdjudicate: strict-JSON decision body, the 200 answer IS the */
/*    settled session row, refusals reject verbatim).                    */
/* ------------------------------------------------------------------ */

describe("D. uploads adjudication wire", () => {
  function jsonResponse(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }

  it("POSTs the route literal with the uid substituted and the strict-JSON decision; decodes the settled row", async () => {
    const calls: { url: string; init: RequestInit }[] = [];
    vi.stubGlobal("fetch", vi.fn(async (input: unknown, init?: RequestInit) => {
      calls.push({ url: String(input), init: init ?? {} });
      return jsonResponse(200, {
        uid: UID,
        rootId: "spc-upload-test",
        path: "docs/a.bin",
        totalSize: 5,
        state: "COMMITTED",
        frontier: 5,
        revision: 2,
      });
    }));

    const view = await adjudicateUpload(UID, "CONFIRM");

    expect(UPLOAD_ADJUDICATE_PATH).toBe("/api/v1/uploads/{uid}/adjudicate");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.url).toBe(`/api/v1/uploads/${UID}/adjudicate`);
    expect(calls[0]?.init.method).toBe("POST");
    // The handler decodes STRICT JSON — the decision rides as exactly this
    // body shape (an empty body is SCHEMA_INVALID server-side).
    expect(calls[0]?.init.body).toBe('{"decision":"CONFIRM"}');
    const headers = new Headers(calls[0]?.init.headers);
    expect(headers.get("Content-Type")).toBe("application/json");
    expect(headers.get("X-CSRF-Token")).toBe("test-token");
    expect(headers.has("Idempotency-Key")).toBe(true);
    // The 200 answer IS the settled session row: state vocabulary verbatim.
    expect(view.state).toBe("COMMITTED");
    expect(view.frontier).toBe(5);
  });

  it("ABANDON passes the same wire shape with its own decision word", async () => {
    const bodies: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (_input: unknown, init?: RequestInit) => {
      bodies.push(String(init?.body));
      return jsonResponse(200, { uid: UID, path: "docs/a.bin", totalSize: 5, state: "ABORTED", frontier: 5, revision: 3 });
    }));

    const view = await adjudicateUpload(UID, "ABANDON");

    expect(bodies).toEqual(['{"decision":"ABANDON"}']);
    expect(view.state).toBe("ABORTED");
  });

  it("rejects a typed refusal verbatim — a refused CONFIRM stays an uncertain answer", async () => {
    vi.stubGlobal("fetch", vi.fn(async () =>
      jsonResponse(503, {
        error: {
          code: "OPERATION_UNCERTAIN",
          message: "upload: the published effect cannot be re-derived; the session stays COMMIT_UNCERTAIN",
        },
      }),
    ));

    const error = await adjudicateUpload(UID, "CONFIRM").then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(error)).toBe(true);
    if (isApiError(error)) {
      expect(error.status).toBe(503);
      expect(error.code).toBe("OPERATION_UNCERTAIN");
      expect(error.message).toBe("upload: the published effect cannot be re-derived; the session stays COMMIT_UNCERTAIN");
    }
  });
});
