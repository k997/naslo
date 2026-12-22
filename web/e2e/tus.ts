/*
 * e2e/tus.ts — API 直连的 tus 种子上传助手(naslo-sd2w)。
 *
 * 旧私有上传面(POST /api/v1/uploads create → {uid}/chunk → {uid}/commit)
 * 已整体退役(naslo-gwd3,旧词 404)。本模块把 e2e 里「API 上传一个小文件
 * 造事实」的用法迁到唯一上传协议面——tus v1 core + creation + termination
 * (internal/api/upload_tus.go,docs/architecture.md §6.2),wire 形态与
 * web/src/api/upload.ts(tus-js-client 桥)及 internal/api/upload_tus_test.go
 * 逐字段对齐:
 *
 *   OPTIONS /api/v1/uploads/        发现(Tus-Version/Tus-Extension)
 *   POST   /api/v1/uploads/         创建:Upload-Length + Upload-Metadata
 *                                   (rootId/path/sha256,tus 词形 key base64)
 *                                   → 201 + Location 资源地址
 *   PATCH  {Location}               追加:Upload-Offset + 应用偏移字节;
 *                                   最后一块在同一请求内校验并发布
 *                                   (upload_tus.go WriteChunk 内联 CommitUpload)
 *
 * CSRF:POST/PATCH 是 unsafe 方法,/api/v1 整体过 CSRFMiddleware
 * (internal/api/csrf.go double-submit),storageState 里的 naslo_csrf
 * 必须回显(naslo-f10;files-pagination 同款)。
 *
 * 单块预算:≤ 8 MiB(internal/api MaxUploadChunkBytes / upload.ts
 * MAX_UPLOAD_CHUNK_BYTES 同值)。多块/断点续传/UNCERTAIN 裁决面由
 * files-acceptance(真实 UI 上传 + 路由拦截)钉测,本助手只服务小种子。
 */
import { createHash } from "node:crypto";
import type { APIRequestContext } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";

/** tus 面挂载路径(internal/api/upload_tus.go TusUploadsBasePath)。 */
export const TUS_UPLOADS_BASE = "/api/v1/uploads/";
/** 本面支持的协议版本(OPTIONS 应答的 Tus-Version 词)。 */
export const TUS_VERSION = "1.0.0";
/** 单块字节预算(api/upload.ts MAX_UPLOAD_CHUNK_BYTES 同值)。 */
export const TUS_MAX_CHUNK_BYTES = 8 << 20;

/** tus Upload-Metadata 词形:key base64value,逗号分隔(tus v1 规范;
 * 与 upload_tus_test.go tusEncodeMetadata 同构)。 */
function tusMetadata(kv: Record<string, string>): string {
  return Object.entries(kv)
    .map(([k, v]) => `${k} ${Buffer.from(v, "utf8").toString("base64")}`)
    .join(",");
}

/** CSRF 回显头(naslo-f10;files-pagination 同款)。 */
async function csrfEcho(req: APIRequestContext, who: string): Promise<Record<string, string>> {
  const state = await req.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`${who}: no ${CSRF_COOKIE_NAME} cookie in storageState`);
  }
  return { [CSRF_HEADER_NAME]: csrf };
}

/** OPTIONS 发现(每个请求上下文一次):钉住发现面在场且协议版本吻合,
 * 漂移在这里就红——不从配置猜协议。 */
const discovered = new WeakMap<APIRequestContext, Promise<void>>();

function tusDiscover(req: APIRequestContext): Promise<void> {
  let p = discovered.get(req);
  if (p === undefined) {
    p = (async () => {
      const res = await req.fetch(TUS_UPLOADS_BASE, { method: "OPTIONS" });
      const version = res.headers()["tus-version"] ?? "";
      if (res.status() !== 200 || version !== TUS_VERSION) {
        throw new Error(
          `tus seed: OPTIONS discovery → ${String(res.status())} Tus-Version=${version} (want 200/${TUS_VERSION}) ${await res.text()}`,
        );
      }
    })();
    discovered.set(req, p);
  }
  return p;
}

export interface TusSeed {
  rootId: string;
  path: string;
  body: Buffer;
}

/** 经真实 tus 面上传一个小种子文件并在终块内联发布(OPTIONS 发现 →
 * POST 创建(声明长度 + rootId/path/整文件 SHA-256 元数据)→ PATCH
 * 追加,终块即发布回执)。发布成功后服务端在总线发 files.changed
 * (naslo-d7jh;被测 SSE 链的起点就是它)。单块即整文件:终块 PATCH
 * 的 204 应答把发布也带在同一请求里,非 204 就是 typed 拒绝或
 * UNCERTAIN,逐字抛出。 */
export async function tusUploadSeed(req: APIRequestContext, seed: TusSeed, who = "tus seed"): Promise<void> {
  const { rootId, path, body } = seed;
  if (body.length > TUS_MAX_CHUNK_BYTES) {
    throw new RangeError(`${who}: seed body ${String(body.length)}B exceeds the single-chunk budget`);
  }
  await tusDiscover(req);
  const digest = createHash("sha256").update(body).digest("hex");
  const echo = await csrfEcho(req, who);

  const create = await req.post(TUS_UPLOADS_BASE, {
    headers: {
      ...echo,
      "Tus-Resumable": TUS_VERSION,
      "Upload-Length": String(body.length),
      "Upload-Metadata": tusMetadata({ rootId, path, sha256: digest }),
    },
  });
  if (create.status() !== 201) {
    throw new Error(`${who}: tus create ${path} → ${String(create.status())} ${await create.text()}`);
  }
  const location = create.headers()["location"] ?? "";
  if (!location.includes("/api/v1/uploads/")) {
    throw new Error(`${who}: tus create ${path} answered without a resource Location: ${location}`);
  }

  const patch = await req.patch(location, {
    headers: {
      ...echo,
      "Tus-Resumable": TUS_VERSION,
      "Upload-Offset": "0",
      "content-type": "application/offset+octet-stream",
    },
    data: body,
  });
  if (patch.status() !== 204) {
    throw new Error(`${who}: tus patch ${path} → ${String(patch.status())} ${await patch.text()}`);
  }
  // 终块即发布:204 的 Upload-Offset 必须已到达声明长度(发布失败的腿
  // 不会拿到 204——UNCERTAIN 以 503 呈现在同一个 PATCH 上)。
  const offset = patch.headers()["upload-offset"] ?? "";
  if (offset !== String(body.length)) {
    throw new Error(`${who}: tus patch ${path} offset=${offset}, want ${String(body.length)} (publish receipt)`);
  }
}
