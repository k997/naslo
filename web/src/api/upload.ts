/*
 * 前端增量 SHA-256 与 tus 浏览器客户端(naslo-y9rm.1)。
 *
 * 1. 增量哈希 = 上传正确性的客户端半环:服务端对**收到的字节**做
 *    SHA-256 并与客户端声明的 digest 比对(internal/domain/files
 *    upload_service.go: "The server digests the ACTUAL bytes")。浏览器
 *    端必须能对整文件做同样的摘要,且大文件要能**分块喂入**(8 MiB
 *    chunk 边界),绝不允许"一次性 digest"与"逐 chunk digest"给出两个
 *    答案——upload.test.ts 在 1B / 3MiB / 8MiB-1 三个长度 × 多种喂入
 *    尺寸上逐字节钉死"增量 == 一次性"(node:crypto 为真值,jsdom 无
 *    crypto.subtle 时以纯 TS 实现自证)。
 *
 * 2. 纯 TS SHA-256 流式实现(无依赖、无 enum,erasableSyntaxOnly 兼容):
 *    Sha256Stream.update(Uint8Array) 任意尺寸喂入,digestHex() 出小写
 *    hex。浏览器走 crypto.subtle 快路径,环境缺 WebCrypto 时自动落到
 *    本实现——两条路径由同一批测试钉成同一答案。
 *
 * 3. tus-js-client 4.3.1 对接 internal/api/upload_tus.go 的 core +
 *    creation + termination 契约:创建 POST 用 Upload-Length 与
 *    Upload-Metadata(rootId/path/sha256),PATCH 和 HEAD 只认服务端
 *    Upload-Offset,最后一个成功 PATCH 即完成发布。503
 *    OPERATION_UNCERTAIN 是终态不确定答案,绝不重发;恢复时 HEAD
 *    offset 等于总长只能证明字节已收,不能证明发布状态。通道上的 401
 *    是会话死亡(naslo-4gmm):在 onAfterResponse 里触发与
 *    request()/requestRaw() 同一个全局 401 事件(raise401Event),路由
 *    层据此拆页,登出语义不落后于上传面。
 */
import { DetailedError, Upload as TusUpload } from "tus-js-client/lib/browser/index.js";
import {
  ApiError,
  type ApiErrorCode,
  CSRF_HEADER_NAME,
  IDEMPOTENCY_HEADER_NAME,
  csrfTokenFromCookie,
  isApiError,
  newIdempotencyKey,
  raise401Event,
  request,
  requestRaw,
} from "./client.ts";

/** 单块上限 8 MiB:与 Go 侧 files.MaxUploadChunkBytes /
 * api.MaxUploadChunkBytes 同值(§1 钉测:超限 413,由服务端执行)。 */
export const MAX_UPLOAD_CHUNK_BYTES = 8 << 20;

/* --------------------------------------------------------------------- */
/* 纯 TS 流式 SHA-256(任务 §7:增量喂入与一次性哈希逐字节一致)        */
/* --------------------------------------------------------------------- */

const SHA256_K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1,
  0x923f82a4, 0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3,
  0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786,
  0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147,
  0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13,
  0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
  0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a,
  0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208,
  0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

const SHA256_H0 = [
  0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c,
  0x1f83d9ab, 0x5be0cd19,
];

function rotr(x: number, n: number): number {
  return ((x >>> n) | (x << (32 - n))) >>> 0;
}

/** FIPS 180-4 SHA-256,流式。update 任意次数任意长度;digestHex 终结
 * (只能调一次:它会喂入 padding)。 */
export class Sha256Stream {
  private readonly h: number[] = SHA256_H0.slice();
  private readonly block = new Uint8Array(64);
  private blockUsed = 0;
  private bytesTotal = 0;

  update(data: Uint8Array): void {
    this.bytesTotal += data.length;
    let i = 0;
    if (this.blockUsed > 0) {
      const take = Math.min(64 - this.blockUsed, data.length);
      this.block.set(data.subarray(0, take), this.blockUsed);
      this.blockUsed += take;
      i = take;
      if (this.blockUsed === 64) {
        this.transform(this.block);
        this.blockUsed = 0;
      }
    }
    while (i + 64 <= data.length) {
      this.transform(data.subarray(i, i + 64));
      i += 64;
    }
    if (i < data.length) {
      this.block.set(data.subarray(i), 0);
      this.blockUsed = data.length - i;
    }
  }

  digestHex(): string {
    // 终结块:0x80 + 零填充 + 64-bit 大端 bit 长(FIPS 180-4 §5.1.1)。
    const totalBits = this.bytesTotal * 8;
    const hi = Math.floor(totalBits / 4294967296);
    const lo = totalBits >>> 0;
    const padLen = this.blockUsed + 9 <= 64 ? 64 - this.blockUsed : 128 - this.blockUsed;
    const pad = new Uint8Array(padLen);
    pad[0] = 0x80;
    const dv = new DataView(pad.buffer);
    dv.setUint32(padLen - 8, hi);
    dv.setUint32(padLen - 4, lo);
    this.update(pad);

    const out = new Uint8Array(32);
    const odv = new DataView(out.buffer);
    for (let i = 0; i < 8; i++) odv.setUint32(i * 4, this.h[i] as number);
    return bytesToHex(out);
  }

  private transform(block: Uint8Array): void {
    const w = new Uint32Array(64);
    const dv = new DataView(block.buffer, block.byteOffset, block.byteLength);
    for (let i = 0; i < 16; i++) w[i] = dv.getUint32(i * 4);
    for (let i = 16; i < 64; i++) {
      const x = w[i - 15] as number;
      const y = w[i - 2] as number;
      const s0 = (rotr(x, 7) ^ rotr(x, 18) ^ (x >>> 3)) >>> 0;
      const s1 = (rotr(y, 17) ^ rotr(y, 19) ^ (y >>> 10)) >>> 0;
      w[i] = ((w[i - 16] as number) + s0 + (w[i - 7] as number) + s1) >>> 0;
    }
    let a = this.h[0] as number;
    let b = this.h[1] as number;
    let c = this.h[2] as number;
    let d = this.h[3] as number;
    let e = this.h[4] as number;
    let f = this.h[5] as number;
    let g = this.h[6] as number;
    let h = this.h[7] as number;
    for (let i = 0; i < 64; i++) {
      const S1 = (rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)) >>> 0;
      const ch = ((e & f) ^ (~e & g)) >>> 0;
      const t1 = (h + S1 + ch + (SHA256_K[i] as number) + (w[i] as number)) >>> 0;
      const S0 = (rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)) >>> 0;
      const maj = ((a & b) ^ (a & c) ^ (b & c)) >>> 0;
      const t2 = (S0 + maj) >>> 0;
      h = g;
      g = f;
      f = e;
      e = (d + t1) >>> 0;
      d = c;
      c = b;
      b = a;
      a = (t1 + t2) >>> 0;
    }
    this.h[0] = ((this.h[0] as number) + a) >>> 0;
    this.h[1] = ((this.h[1] as number) + b) >>> 0;
    this.h[2] = ((this.h[2] as number) + c) >>> 0;
    this.h[3] = ((this.h[3] as number) + d) >>> 0;
    this.h[4] = ((this.h[4] as number) + e) >>> 0;
    this.h[5] = ((this.h[5] as number) + f) >>> 0;
    this.h[6] = ((this.h[6] as number) + g) >>> 0;
    this.h[7] = ((this.h[7] as number) + h) >>> 0;
  }
}

function bytesToHex(b: Uint8Array): string {
  let out = "";
  for (const byte of b) out += byte.toString(16).padStart(2, "0");
  return out;
}

/** 一次性 SHA-256 hex:优先 crypto.subtle(WebCrypto),环境没有
 * (jsdom)时落到纯 TS 实现——同一测试族钉两条路径同答案。 */
export async function sha256Hex(data: Uint8Array): Promise<string> {
  const subtle = globalThis.crypto?.subtle;
  if (subtle !== undefined) {
    // Copy into a fresh ArrayBuffer-backed view: BufferSource requires
  // ArrayBuffer (TS 5.7 generic typed arrays); the copy is one-pass.
  const buf = await subtle.digest("SHA-256", new Uint8Array(data));
    return bytesToHex(new Uint8Array(buf));
  }
  const stream = new Sha256Stream();
  stream.update(data);
  return stream.digestHex();
}

/** 把整文件切成 ≤ size 的块(默认 MAX_UPLOAD_CHUNK_BYTES),上传流按
 * 块序喂入:第 i 块的 offset = 前 i 块长度之和 = 服务端 frontier 的
 * 客户端镜像。 */
export function splitChunks(
  data: Uint8Array,
  size: number = MAX_UPLOAD_CHUNK_BYTES,
): Uint8Array[] {
  if (size <= 0) throw new RangeError("chunk size must be > 0");
  const out: Uint8Array[] = [];
  for (let off = 0; off < data.length; off += size) {
    out.push(data.subarray(off, Math.min(off + size, data.length)));
  }
  return out;
}

/** 分块喂入的全文摘要(任务 §7 验收:与一次性哈希逐字节一致)。 */
export function sha256HexChunked(data: Uint8Array, chunkSize: number): string {
  const stream = new Sha256Stream();
  for (const chunk of splitChunks(data, chunkSize)) stream.update(chunk);
  return stream.digestHex();
}

/* --------------------------------------------------------------------- */
/* tus-js-client bridge (tus v1 wire implemented by the tusd v2 handler). */
/* --------------------------------------------------------------------- */

export const TUS_UPLOAD_ENDPOINT = "/api/v1/uploads/";

export type TusCompletionResponse = "POST" | "PATCH" | "HEAD";

export interface TusUploadOptions {
  file: File;
  rootId: string;
  path: string;
  sha256: string;
  /** Omit to create a session; provide the server UID to resume via HEAD. */
  uploadUid?: string;
  signal?: AbortSignal;
  onUploadUid: (uid: string) => void;
  /** Called only with a server-confirmed Upload-Offset. */
  onOffset: (offset: number) => void;
}

export interface TusUploadResult {
  uid: string;
  completedBy: TusCompletionResponse;
}

/** Build an absolute same-origin endpoint because tus-js-client resolves the
 * server's Location header against its endpoint URL. */
function tusEndpointURL(): string {
  return new URL(TUS_UPLOAD_ENDPOINT, window.location.href).toString();
}

/** Resource URLs are derived only from a UID previously returned in Location. */
export function tusResourceURL(uid: string): string {
  return new URL(encodeURIComponent(uid), tusEndpointURL()).toString();
}

function uidFromResourceURL(resourceURL: string): string {
  const resource = new URL(resourceURL, tusEndpointURL());
  const endpointPath = new URL(tusEndpointURL()).pathname;
  if (!resource.pathname.startsWith(endpointPath)) {
    throw new Error("tus: resource Location is outside the upload endpoint");
  }
  const encodedUID = resource.pathname.slice(endpointPath.length);
  if (encodedUID === "" || encodedUID.includes("/")) {
    throw new Error("tus: resource Location does not contain one upload UID");
  }
  return decodeURIComponent(encodedUID);
}

const TUS_ERROR_CODES: Record<string, ApiErrorCode> = {
  CHUNK_OFFSET_CONFLICT: "CHUNK_OFFSET_CONFLICT",
  ERR_MISMATCHED_OFFSET: "CHUNK_OFFSET_CONFLICT",
  TARGET_OCCUPIED: "TARGET_OCCUPIED",
  QUOTA_EXCEEDED: "QUOTA_EXCEEDED",
  STAGING_DRIFTED: "STAGING_DRIFTED",
  OPERATION_UNCERTAIN: "OPERATION_UNCERTAIN",
  ERR_UPLOAD_NOT_FOUND: "NOT_FOUND",
  ERR_UPLOAD_TERMINATED: "NOT_FOUND",
};

function tusApiError(error: Error | DetailedError): ApiError {
  const response = error instanceof DetailedError ? error.originalResponse : null;
  if (error instanceof DetailedError && response == null) {
    // A dispatched request that died with NO HTTP response at all (Wi-Fi
    // cut, server restart — the tus XHR error surface, upload.js
    // "_emitHttpError(req, null, ...)"): status 0 mirrors tus's own
    // originalResponse-less convention, and the noResponse detail marks
    // the failure as transport-transient so the runner can keep the row
    // recoverable (HEAD resumption) instead of permanently failed
    // (naslo-ku1q). Deliberately still INTERNAL — a transport failure
    // renders under the stable INTERNAL shape, never an invented reason.
    return new ApiError(0, {
      code: "INTERNAL",
      message: error.message,
      details: { noResponse: "true" },
    });
  }
  const status = response?.getStatus() ?? 500;
  const body = response?.getBody().replace(/(?:\r?\n)+$/, "") ?? "";
  const separator = body.indexOf(": ");
  if (separator > 0) {
    const wireCode = body.slice(0, separator);
    const message = body.slice(separator + 2);
    const code = TUS_ERROR_CODES[wireCode];
    if (code !== undefined) return new ApiError(status, { code, message });
    return new ApiError(status, {
      code: "INTERNAL",
      message: error.message,
      details: { unexpectedCode: wireCode, serverMessage: body },
    });
  }
  return new ApiError(status, {
    code: "INTERNAL",
    message: body || error.message,
    ...(body !== "" ? { details: { serverMessage: body } } : {}),
  });
}

/** True when a tus upload failed with NO HTTP response at all (the
 * transport died before any answer). Such a failure says nothing about the
 * server session — with a known uploadUid the staging session survives and
 * a HEAD-based resume is the sanctioned recovery, so the transfer row
 * stays recoverable instead of permanently failed (naslo-ku1q). */
export function isNoResponseUploadError(err: unknown): boolean {
  return isApiError(err) && err.status === 0 && err.wire.details?.["noResponse"] === "true";
}

function uncertainUploadError(message: string): ApiError {
  return new ApiError(503, { code: "OPERATION_UNCERTAIN", message });
}

function isTusCompletionMethod(method: string | undefined): method is TusCompletionResponse {
  return method === "POST" || method === "PATCH" || method === "HEAD";
}

/* --------------------------------------------------------------------- */
/* Adjudication face (naslo-1a86, internal/api/upload.go handleAdjudicate)*/
/* --------------------------------------------------------------------- */

/** POST /api/v1/uploads/{uid}/adjudicate — the settlement channel the 503
 * COMMIT_UNCERTAIN answer names on both transfer faces (upload_tus.go
 * tusErr / upload.go writeUploadCommitFailure). Session-gated; the body is
 * STRICT JSON (an empty body is SCHEMA_INVALID server-side). */
export const UPLOAD_ADJUDICATE_PATH = "/api/v1/uploads/{uid}/adjudicate";

/** The settlement decision vocabulary (domain upload.go: CONFIRM re-derives
 * the publish — proven → COMMITTED; ABANDON gives up attribution → ABORTED
 * with the destination untouched). Anything else is SCHEMA_INVALID. */
export type UploadAdjudicationDecision = "CONFIRM" | "ABANDON";

/** The old-face session view (upload.go UploadSessionView): `state` is the
 * server's own vocabulary (PENDING / ACTIVE / COMMITTED / COMMIT_UNCERTAIN /
 * ABORTED) and `frontier` is the durable byte count — the wire is the
 * authority for rendering, never the client's bookkeeping. */
export interface UploadSessionView {
  uid: string;
  rootId?: string;
  path: string;
  totalSize: number;
  state: string;
  frontier: number;
  revision: number;
  targetPath?: string;
  lastCode?: string;
  lastReason?: string;
}

/** POST adjudicate — settle one COMMIT_UNCERTAIN session. The 200 answer IS
 * the settled session row (COMMITTED on a proven CONFIRM, ABORTED on
 * ABANDON), so rendering it is the observation; a typed refusal rejects
 * verbatim — OPERATION_UNCERTAIN means CONFIRM could not re-derive the
 * effect and the session STAYS COMMIT_UNCERTAIN (never a blind re-send). */
export function adjudicateUpload(
  uid: string,
  decision: UploadAdjudicationDecision,
): Promise<UploadSessionView> {
  return request<UploadSessionView>(
    UPLOAD_ADJUDICATE_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "POST", jsonBody: { decision } },
  );
}

/** DELETE /api/v1/uploads/{uid} — tus termination (the core+creation+
 * termination surface, internal/api/upload_tus.go UseTerminater). Pinned
 * wire facts (tusd v2.10.1 source, pkg/handler/unrouted_handler.go):
 * every method except GET/HEAD must carry `Tus-Resumable: 1.0.0` or the
 * handler answers 412 ERR_UNSUPPORTED_VERSION; a successful termination
 * answers 204 and the domain releases the session's quota reservation
 * and cleans staging (AbortUpload). Used by the rename-retry flow to
 * retire the superseded session when its destination moves to a new name
 * (a tus session's destination path is fixed at creation). */
export async function terminateTusUpload(uid: string): Promise<void> {
  await requestRaw(tusResourceURL(uid), {
    method: "DELETE",
    headers: { "Tus-Resumable": "1.0.0" },
  });
}

/** Create or resume one tus upload. Automatic retries and browser URL
 * persistence are disabled: each retry must first HEAD the server frontier,
 * and an uncertain final PATCH must never be replayed blindly. */
export function uploadTusFile(options: TusUploadOptions): Promise<TusUploadResult> {
  const { file, signal } = options;
  if (signal?.aborted) return Promise.reject(new DOMException("the transfer was stopped", "AbortError"));

  const endpoint = options.uploadUid === undefined ? tusEndpointURL() : undefined;
  const uploadUrl = options.uploadUid === undefined ? undefined : tusResourceURL(options.uploadUid);

  return new Promise<TusUploadResult>((resolve, reject) => {
    let settled = false;
    let activeMethod: string | undefined;
    let activeRequestOffset: number | undefined;
    let activeRequestDispatched = false;
    let activeResponseReceived = false;
    let completionMethod: string | undefined;
    let reportedUID: string | undefined;
    let upload!: TusUpload;

    const cleanup = (): void => {
      signal?.removeEventListener("abort", onAbort);
    };
    const finish = (callback: () => void): void => {
      if (settled) return;
      settled = true;
      cleanup();
      callback();
    };
    const reportURL = (url: string | null): void => {
      if (url === null) return;
      try {
        const uid = uidFromResourceURL(url);
        if (uid !== reportedUID) {
          reportedUID = uid;
          options.onUploadUid(uid);
        }
      } catch (error: unknown) {
        finish(() => reject(error));
      }
    };
    const onAbort = (): void => {
      const creationOutcomeUnknown =
        activeMethod === "POST" && activeRequestDispatched && !activeResponseReceived;
      const finalPatchOutcomeUnknown =
        activeMethod === "PATCH" &&
        activeRequestDispatched &&
        activeRequestOffset !== undefined &&
        activeRequestOffset < file.size &&
        activeRequestOffset + Math.min(MAX_UPLOAD_CHUNK_BYTES, file.size - activeRequestOffset) >= file.size;
      if (creationOutcomeUnknown) {
        finish(() => reject(uncertainUploadError("upload: creation response was lost; a server session may exist")));
      } else if (finalPatchOutcomeUnknown) {
        finish(() => reject(uncertainUploadError("upload: final PATCH was stopped before its outcome was confirmed")));
      } else {
        finish(() => reject(new DOMException("the transfer was stopped", "AbortError")));
      }
      void upload.abort().catch(() => undefined);
    };

    upload = new TusUpload(file, {
      ...(endpoint !== undefined ? { endpoint } : {}),
      ...(uploadUrl !== undefined ? { uploadUrl } : {}),
      metadata: { rootId: options.rootId, path: options.path, sha256: options.sha256 },
      uploadSize: file.size,
      chunkSize: MAX_UPLOAD_CHUNK_BYTES,
      retryDelays: null,
      storeFingerprintForResuming: false,
      removeFingerprintOnSuccess: true,
      onBeforeRequest: (request) => {
        if (signal?.aborted) throw new DOMException("the transfer was stopped", "AbortError");
        activeRequestDispatched = false;
        const method = request.getMethod();
        activeMethod = method;
        activeResponseReceived = false;
        const offsetHeader = request.getHeader("Upload-Offset");
        activeRequestOffset = offsetHeader == null ? undefined : Number(offsetHeader);
        if (method === "POST" || method === "PATCH" || method === "DELETE") {
          const csrf = csrfTokenFromCookie();
          if (csrf !== "") request.setHeader(CSRF_HEADER_NAME, csrf);
          request.setHeader(IDEMPOTENCY_HEADER_NAME, newIdempotencyKey());
        }
        activeRequestDispatched = true;
      },
      onAfterResponse: (request, response) => {
        activeMethod = request.getMethod();
        activeResponseReceived = true;
        completionMethod = activeMethod;
        // naslo-4gmm: a 401 on the upload channel IS session death —
        // raise the SAME global 401 event request()/requestRaw() raise
        // (the router's teardown listens there; without this an upload
        // answered 401 only showed an inline failure and the logout
        // waited for the next 30s status poll). onAfterResponse is the
        // ONE exactly-once observation point: tus-js-client 4.3.1
        // sendRequest() invokes it for EVERY response including non-2xx,
        // then hands the SAME response to onError via _emitHttpError —
        // raising there too would double-fire one response's event.
        if (response.getStatus() === 401) raise401Event();
        if (activeMethod === "POST" && response.getStatus() >= 200 && response.getStatus() < 300) {
          reportURL(response.getHeader("Location") ?? null);
        }
        if (activeMethod === "HEAD" && response.getStatus() >= 200 && response.getStatus() < 300) {
          const rawOffset = response.getHeader("Upload-Offset");
          const offset = rawOffset == null ? Number.NaN : Number(rawOffset);
          if (Number.isSafeInteger(offset) && offset >= 0 && offset <= file.size) options.onOffset(offset);
        }
      },
      onUploadUrlAvailable: () => reportURL(upload.url),
      onChunkComplete: (_chunkSize, bytesAccepted) => options.onOffset(bytesAccepted),
      onSuccess: () => {
        const method = completionMethod;
        if (!isTusCompletionMethod(method)) {
          finish(() => reject(new Error("tus: completion response method is missing")));
          return;
        }
        if (method === "POST" && file.size === 0) options.onOffset(0);
        if (method === "PATCH") options.onOffset(file.size);
        const uid = upload.url === null ? options.uploadUid : uidFromResourceURL(upload.url);
        if (uid === undefined || uid === null) {
          finish(() => reject(uncertainUploadError("upload: completed tus response had no resource URL")));
          return;
        }
        finish(() => resolve({ uid, completedBy: method }));
      },
      onError: (error) => {
        const detailed = error instanceof DetailedError ? error : undefined;
        const request = detailed?.originalRequest;
        const response = detailed?.originalResponse;
        const method = request?.getMethod() ?? activeMethod;
        if (response !== null && response !== undefined) reportURL(response.getHeader("Location") ?? null);
        if (method === "POST" && response === null && activeRequestDispatched) {
          finish(() => reject(uncertainUploadError("upload: creation response was lost; a server session may exist")));
          return;
        }
        if (method === "POST" && response !== null && response !== undefined) {
          const status = response.getStatus();
          if (status >= 200 && status < 300 && response.getHeader("Location") == null) {
            finish(() => reject(uncertainUploadError("upload: creation succeeded without a resource Location")));
            return;
          }
        }
        const decoded = tusApiError(error);
        const finalPatchMayHavePublished = method === "PATCH" && response === null && activeRequestDispatched &&
          activeRequestOffset !== undefined && activeRequestOffset < file.size &&
          activeRequestOffset + Math.min(MAX_UPLOAD_CHUNK_BYTES, file.size - activeRequestOffset) >= file.size;
        if (finalPatchMayHavePublished && decoded.code !== "OPERATION_UNCERTAIN") {
          finish(() => reject(uncertainUploadError("upload: final PATCH response was lost; publication outcome is unknown")));
          return;
        }
        finish(() => reject(decoded));
      },
    });

    signal?.addEventListener("abort", onAbort, { once: true });
    upload.start();
  });
}
