/*
 * Typed calls over the setup wizard surface (internal/api/setup.go).
 * This module composes request paths and DTOs — the HTTP wire shape
 * (headers, envelope, CSRF) stays exclusively in client.ts.
 */
import { request } from "./client.ts";

/* --- the wizard state document (setup.go SetupState) ---------------------- */

/** One recorded step answer (setup.go Step). Source distinguishes an
 * operator-set value, an explicit skip, and the default applied at
 * completion — DEFAULT exists only after POST /setup/complete. */
export interface SetupStep {
  source: "SET" | "SKIPPED" | "DEFAULT" | "";
  value?: string;
}

/** The network confirmation step (setup.go NetworkStep). */
export interface SetupNetworkStep {
  source: "SET" | "SKIPPED" | "DEFAULT" | "";
  mode?: string;
  address?: string;
}

/** The storage discovery step (setup.go StorageStep). */
export interface SetupStorageStep {
  source: "SET" | "SKIPPED" | "";
  deviceId?: string;
}

/** The optional quick-create Storage Space step (setup_storage_space.go
 * StorageSpaceStep). It NEVER wears DEFAULT: a never-answered quick-create
 * is recorded SKIPPED at completion — "no space created" is a fact, not a
 * default value. Name is the ledger row's name (observed server-side via
 * StorageSpaceSurface.GetSpace, never the client's claim). */
export interface SetupStorageSpaceStep {
  source: "SET" | "SKIPPED" | "";
  spaceUid?: string;
  name?: string;
}

/** The wizard's durable state document (setup.go SetupState), as served
 * by GET /api/v1/setup and every step's response (stateResponse).
 *
 * role (naslo-8rqx) is the CALLER's product role ("ADMIN" | "USER"),
 * projected per answer by stateForCaller — a per-request session fact on
 * the read face, never part of the persisted wizard document. GET
 * /api/v1/setup is the router boot probe's session/status read face, so
 * this is where a refreshed desktop (F5 / session restore) learns the
 * role after the login response is gone. Optional: absent on faces that
 * never set it (public-state) and on older binaries — consumers treat
 * absent as non-admin (fail-closed). */
export interface SetupState {
  bootstrap: "PENDING" | "ESTABLISHED" | "ADOPTED";
  adminUid?: string;
  adminName?: string;
  role?: string;
  /** 本部署提供 Manager 面(naslo-q0k1t 存储单一入口;setup.go
   * ManagerPlane):存储空间步在一切部署形态在场,其形状由它表达——
   * true(或字段缺失,旧二进制回落)= 全目标(goal 选择 + 方案 + 创建 +
   * 既有目录登记);false(core-only)= 仅既有目录登记表单,无目标选择
   * 也无方案腿。与 role 同姿势的逐请求装配事实投影,永不落盘。 */
  managerPlane?: boolean;
  /** 本部署不提供的步骤键(naslo-7unim;setup.go WizardStep*):与 role 同
   * 姿势的逐请求装配事实投影,永不落盘。缺失(旧二进制/未投影)按空集
   * 处理——即「全部步骤可用」,与改动前行为一致。词汇是状态文档自己的
   * 字段名:timezone / network / storage / storageSpace / users
   * (naslo-w7pju 部署矩阵:timezone/network 仅在 core-only 出现)。 */
  unavailableSteps?: string[];
  nasName: SetupStep;
  /** manager 条件步(naslo-w7pju):仅在启用 Manager 的部署询问;core-only
   * 经 unavailableSteps 裁剪,字段恒零值。旧装机已记录事实原样保留。 */
  timezone: SetupStep;
  network: SetupNetworkStep;
  storage: SetupStorageStep;
  storageSpace: SetupStorageSpaceStep;
  completed: boolean;
  completedAt?: string;
  updatedAt: string;
}

/** One discoverable block device (setup.go StorageDevice). */
export interface SetupStorageDevice {
  id: string;
  name: string;
  type: string;
  sizeBytes: number;
  model?: string;
  filesystem?: string;
  mounted: boolean;
}

/** POST /setup/complete response: the completed state plus which steps
 * got their defaults applied (the 全跳过 path's honesty ledger). */
export interface SetupCompleteResponse {
  state: SetupState;
  defaultApplied: string[];
}

export const SETUP_STATE_PATH = "/api/v1/setup";
export const SETUP_NAS_PATH = "/api/v1/setup/nas";
export const SETUP_TIMEZONE_PATH = "/api/v1/setup/timezone";
export const SETUP_NETWORK_PATH = "/api/v1/setup/network";
export const SETUP_STORAGE_LIST_PATH = "/api/v1/setup/storage";
export const SETUP_STORAGE_SPACE_PATH = "/api/v1/setup/storage-space";
export const SETUP_COMPLETE_PATH = "/api/v1/setup/complete";

/** POST /api/v1/setup/bootstrap request body (setup.go bootstrapRequest):
 * token: 64 lowercase hex chars (validated client-side for shape only;
 * the server is the authority); password is omitted for adoption paths
 * (omitempty: sending "password":"" is accepted by the strict decoder as
 * absent, but omitting is the canonical form). */
export interface BootstrapRequest {
  token: string;
  password?: string;
}

/** POST /api/v1/setup/bootstrap response (setup.go bootstrapResponse).
 * The session token itself never crosses the wire in the body — it rides
 * the Set-Cookie (naslo_session). */
export interface BootstrapResponse {
  path: "FIRST_INSTALL" | "ADOPT_EXISTED";
  uid: string;
  name: string;
  sessionExpiresAt: string;
}

export const SETUP_BOOTSTRAP_PATH = "/api/v1/setup/bootstrap";

/**
 * Establishes the administrator over a one-time bootstrap token.
 *
 * Idempotency: the mutation leg gets a client-generated Idempotency-Key
 * by the single boundary; callers replay the same key via options.
 * skip401Event: bootstrap's 401 (UNAUTHORIZED: invalid/expired token) is
 * a per-request credential refusal, not session death — the login form
 * must show it verbatim without tearing down the (not yet existing)
 * session presentation.
 */
export function bootstrap(
  body: BootstrapRequest,
  opts: { idempotencyKey?: string; signal?: AbortSignal } = {},
): Promise<BootstrapResponse> {
  return request<BootstrapResponse>(SETUP_BOOTSTRAP_PATH, {
    method: "POST",
    jsonBody: body,
    ...(opts.idempotencyKey !== undefined ? { idempotencyKey: opts.idempotencyKey } : {}),
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    skip401Event: true,
  });
}

/* --- wizard state + step calls (naslo-53j.3, internal/api/setup.go) -------
 *
 * Wire facts pinned against the Go handlers:
 *  - GET /api/v1/setup needs a session: no session → 401 UNAUTHORIZED;
 *    session but bootstrap incomplete → 428 PRECONDITION_REQUIRED. Every
 *    step POST responds with the FRESHEST SetupState document — the
 *    server, not the caller, is the single source of truth.
 *  - POST /setup/nas {name?,skip?}, /setup/timezone {timezone?,skip?},
 *    /setup/network {mode?("dhcp"|"static"),address?,skip?},
 *    /setup/storage {device?,skip?}, /setup/storage-space
 *    {spaceUid?,skip?}; skip=true must not carry a value (422 otherwise).
 *    timezone/network are manager-conditional steps (naslo-w7pju): the
 *    endpoints exist on every deployment, core-only only trims them from
 *    the wizard face and the completion gate.
 *  - GET /setup/storage → {devices: StorageDevice[]}; 501
 *    NOT_IMPLEMENTED while discovery is not wired (the step is skippable).
 *  - POST /setup/storage-space records the optional quick-create step:
 *    {spaceUid} is observed against the storage ledger server-side
 *    (StorageSpaceSurface.GetSpace — the SAME read face the storage page
 *    serves; a ghost uid is a typed NOT_FOUND, nothing recorded);
 *    {skip:true} touches no read; the Spaces face unwired answers 501 on
 *    the observe leg while skip stays available. Response is the freshest
 *    SetupState (whose storageSpace field never wears DEFAULT).
 *  - POST /setup/complete {} → {state, defaultApplied}; 428 when a step
 *    was neither recorded nor skipped, 409 ALREADY_EXISTS when done. A
 *    never-answered quick-create is recorded SKIPPED at completion —
 *    outside missing and outside defaultApplied (§20 可选).
 *  - Every step call keeps the 401 event armed (no skip401Event): a 401
 *    here IS session death and the router reacts to the event.
 */

/** GET /api/v1/setup — the current wizard state document.
 * skip401Event: this is the startup probe's call; its 401 means "not
 * signed in yet", not "session died mid-use" — the router classifies the
 * rejection instead of reacting to an event. */
export function getSetupState(): Promise<SetupState> {
  return request<SetupState>(SETUP_STATE_PATH, { method: "GET", skip401Event: true });
}

/** POST /api/v1/setup/nas — record or overwrite the NAS name; skip=true
 * records an explicit skip (and must not carry a name). */
export function setNASName(body: { name?: string; skip?: boolean }): Promise<SetupState> {
  return request<SetupState>(SETUP_NAS_PATH, { method: "POST", jsonBody: body });
}

/** POST /api/v1/setup/timezone — record or overwrite the timezone
 * (manager-conditional step, naslo-w7pju; core-only trims the face). */
export function setTimezone(body: { timezone?: string; skip?: boolean }): Promise<SetupState> {
  return request<SetupState>(SETUP_TIMEZONE_PATH, { method: "POST", jsonBody: body });
}

/** POST /api/v1/setup/network — record dhcp/static (+ optional address)
 * (manager-conditional step, naslo-w7pju). */
export function setNetwork(body: {
  mode?: string;
  address?: string;
  skip?: boolean;
}): Promise<SetupState> {
  return request<SetupState>(SETUP_NETWORK_PATH, { method: "POST", jsonBody: body });
}

/** GET /api/v1/setup/storage — discover block devices. 501
 * NOT_IMPLEMENTED until discovery is wired server-side. */
export function listStorageDevices(): Promise<{ devices: SetupStorageDevice[] }> {
  return request<{ devices: SetupStorageDevice[] }>(SETUP_STORAGE_LIST_PATH, { method: "GET" });
}

/** POST /api/v1/setup/storage — choose a device or record a skip. */
export function chooseStorage(body: { device?: string; skip?: boolean }): Promise<SetupState> {
  return request<SetupState>(SETUP_STORAGE_LIST_PATH, { method: "POST", jsonBody: body });
}

/** POST /api/v1/setup/complete — finish the wizard; the response names
 * which steps got defaults applied (the 全跳过 honesty ledger).
 *
 * applyDefaults (naslo-7unim): the one-click finish. The server defaults
 * every AVAILABLE step the operator never answered and feeds the same
 * `defaultApplied` ledger; trimmed (unavailableSteps) steps are not
 * questions and stay untouched either way. Omitted = the strict gate (an
 * unanswered available step answers 428 naming it). */
export function completeSetup(opts: { applyDefaults?: boolean } = {}): Promise<SetupCompleteResponse> {
  const body: { applyDefaults?: boolean } = {};
  if (opts.applyDefaults === true) body.applyDefaults = true;
  return request<SetupCompleteResponse>(SETUP_COMPLETE_PATH, { method: "POST", jsonBody: body });
}

/** POST /api/v1/setup/storage-space — record the quick-create step:
 * either an explicit skip (which must not carry a spaceUid) or the created
 * space's uid, which the server observes against the storage ledger before
 * recording (写后必观察: the recorded name comes from the ledger row, not
 * from this call). */
export function recordStorageSpace(body: {
  skip?: boolean;
  spaceUid?: string;
}): Promise<SetupState> {
  return request<SetupState>(SETUP_STORAGE_SPACE_PATH, { method: "POST", jsonBody: body });
}

/* --- the anonymous initialization probe (naslo-fwob) ---------------------- */

/** GET /api/v1/setup/public-state response (setup.go publicStateResponse):
 * the ENTIRE body is one boolean — "is this install initialized". Anything
 * more would leak system state to unauthenticated callers; the wire-pin
 * test pins the single field. */
export interface SetupPublicState {
  initialized: boolean;
}

export const SETUP_PUBLIC_STATE_PATH = "/api/v1/setup/public-state";

/** GET /api/v1/setup/public-state — the anonymous initialization probe
 * (setup.go handlePublicState: deliberately the only anonymous GET under
 * /api/v1/setup; it reflects exactly SetupState.Completed and nothing
 * else). skip401Event: this is the router's startup probe call; the face
 * never answers 401 by design, and any refusal here is classified by the
 * caller (router.ts falls back to the session probe), never turned into a
 * session-teardown event. */
export function getPublicSetupState(): Promise<SetupPublicState> {
  return request<SetupPublicState>(SETUP_PUBLIC_STATE_PATH, { method: "GET", skip401Event: true });
}

/* --- the wizard's quick-create composition (moved, naslo-appg) ------------ *
 *
 * The plan/create calls over the d3z.1 faces (POST
 * /api/v1/storage/spaces/plan, POST /api/v1/storage/spaces/create-disk)
 * and their wire DTOs now live in api/storageSpaces.ts: the settings
 * storage page drives the SAME endpoints as the wizard quick-create
 * (naslo-appg), so the contract is pinned once, in one module. The wizard
 * ledger step (POST /setup/storage-space above) stays setup-scoped.
 */
