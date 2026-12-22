/*
 * Apps lifecycle client (naslo-4kl over naslo-ufl). The wire contract is
 * pinned field-for-field against internal/api/apps.go + catalog.go — the Go
 * files are the single source of truth; if either side drifts the wire-pin
 * tests (apps.test.ts) go red by construction.
 *
 * Routes (apps.go Handler + catalog.go handleListApps):
 *
 *   GET    /api/v1/apps                       → {apps}          (catalog list face)
 *   GET    /api/v1/apps/{uid}                 → AppView
 *   POST   /api/v1/apps/{uid}/takeover        → AppRecord  (naslo-q8s4p: If-Match + confirm)
 *   POST   /api/v1/apps/{uid}/start           → AppRuntimeView
 *   POST   /api/v1/apps/{uid}/stop            → AppRuntimeView
 *   GET    /api/v1/apps/{uid}/runtime         → AppRuntimeView
 *   GET    /api/v1/apps/{uid}/logs?tail&service → AppLogsView   (naslo-4kl)
 *   POST   /api/v1/apps/{uid}/upgrade         → AppRuntimeView  (naslo-4kl)
 *   DELETE /api/v1/apps/{uid}                 → AppView         (If-Match)
 *   POST   /api/v1/apps/{uid}/data/delete     → AppView         (If-Match + confirm)
 *   GET    /api/v1/apps/{uid}/compose/drift   → AppDrift        (naslo-qwbcp: session read)
 *   POST   /api/v1/apps/{uid}/compose/acknowledge → AppRecord   (naslo-qwbcp: admin write,
 *          body {expectedVersion, acceptSecurityDeviations} — If-Match semantics on the
 *          body-carried CAS anchor; the domain owns every refusal verbatim)
 *   GET    /api/v1/apps/{uid}/volumes         → {mappings}      (naslo-0g55d: session read,
 *          §7 数据映射 — the mapping table's rows, app-level product references)
 *   POST   /api/v1/apps/{uid}/volumes         → AppDataMapping  (naslo-0g55d: admin write,
 *          body {target, refKind, refUid, refPath?}; domain gates — Active app, reference
 *          existence/tombstone NOT_FOUND, same-target ALREADY_EXISTS — pass through verbatim)
 *   DELETE /api/v1/apps/{uid}/volumes/{volumeUid} → 204         (naslo-0g55d: admin write; zero
 *          rows is a typed NOT_FOUND — deletion is not a repeatable grant)
 *   GET    /api/v1/apps/{uid}/mounts          → AppVolumeMounts (naslo-0g55d: session read, the
 *          runtime confirmation — engine inspect read-back × mapping table, dual-source receipt)
 *
 * Official integrated apps (naslo-27se — dedicated admin routes, NOT the
 * catalog: catalog installs are structurally Generic-only, Official never
 * goes through that path):
 *
 *   POST   /api/v1/apps/official/jellyfin/install → OfficialInstallResponse (201)
 *   POST   /api/v1/apps/official/immich/install   → OfficialInstallResponse (201)
 *
 * Official lifecycle (naslo-z7qd — the same dedicated face; the generic
 * /api/v1/apps/{uid}/* family refuses Official apps by design with a typed
 * NOT_IMPLEMENTED, so these routes are the only entry):
 *
 *   POST   /api/v1/apps/official/{uid}/start      → AppRuntime
 *   POST   /api/v1/apps/official/{uid}/stop       → AppRuntime
 *   GET    /api/v1/apps/official/{uid}/runtime    → AppRuntime (naslo-sqfed:
 *          the runtime OBSERVATION read face — session read per §7 应用详情,
 *          NOT the admin write gate; the Manager-side managed containers'
 *          actual running state, a separate observation axis from the Core
 *          upstream-health face)
 *   POST   /api/v1/apps/official/{uid}/upgrade    → OfficialUpgradeResponse (If-Match)
 *   DELETE /api/v1/apps/official/{uid}            → AppRecord (If-Match)
 *   POST   /api/v1/apps/official/{uid}/data/delete → AppRecord (If-Match + confirm)
 *
 * The lifecycle paths carry NO {kind} segment: which integration owns the
 * app is decided server-side from the app's compose env (the Manager's own
 * disk fact), not declared by the client. Uninstall's two-phase order
 * (deregister the Core instance row FIRST, then uninstall the app row) is
 * server-side too — the client only carries the read entityVersion.
 *
 * Vocabulary (domain, verbatim on the wire — the client never normalizes):
 *   kind:   "Generic" | "Official" | "ExternalCompose"
 *   status: "Active" | "Uninstalled" (§7 卸载默认保留数据)
 *   management: "" | "TakenOver" (naslo-q8s4p — the takeover fact word;
 *           an un-taken-over ExternalCompose refuses the lifecycle verbs
 *           with a typed NOT_IMPLEMENTED; takeover is the explicit action)
 *   state:  engine's own words (running/exited…); health "" = no
 *           HEALTHCHECK declared in the ps dialect (never read as healthy)
 *   command: up | down | ps | upgrade (settle facts ride along)
 *
 * Dangerous gates (the domain owns them; the client only carries the
 * caller's read state):
 *   - uninstall/delete-data/upgrade require If-Match = the READ
 *     entityVersion (missing/non-integer → 428; stale → 409 carrying the
 *     current version — re-read and re-decide, never blind-retry);
 *   - deleteData requires the explicit confirmDataLoss=true;
 *   - upgradeApp requires the explicit confirmUpgrade=true (§7 用户触发;
 *     the receipt is the converge read-back, NOT a new version number —
 *     an upgrade never writes the record).
 */
import { request } from "./managerPlane.ts";

export const APPS_LIST_PATH = "/api/v1/apps";
export const APPS_APP_PATH = "/api/v1/apps/{uid}";
export const APPS_START_PATH = "/api/v1/apps/{uid}/start";
export const APPS_STOP_PATH = "/api/v1/apps/{uid}/stop";
export const APPS_RUNTIME_PATH = "/api/v1/apps/{uid}/runtime";
export const APPS_COMPOSE_PATH = "/api/v1/apps/{uid}/compose";
export const APPS_COMPOSE_DRIFT_PATH = "/api/v1/apps/{uid}/compose/drift";
export const APPS_COMPOSE_ACKNOWLEDGE_PATH = "/api/v1/apps/{uid}/compose/acknowledge";
export const APPS_VOLUMES_PATH = "/api/v1/apps/{uid}/volumes";
export const APPS_VOLUME_PATH = "/api/v1/apps/{uid}/volumes/{volumeUid}";
export const APPS_MOUNTS_PATH = "/api/v1/apps/{uid}/mounts";
export const APPS_LOGS_PATH = "/api/v1/apps/{uid}/logs";
export const APPS_UPGRADE_PATH = "/api/v1/apps/{uid}/upgrade";
export const APPS_TAKEOVER_PATH = "/api/v1/apps/{uid}/takeover";
export const APPS_DATA_DELETE_PATH = "/api/v1/apps/{uid}/data/delete";
export const APPS_OFFICIAL_JELLYFIN_INSTALL_PATH = "/api/v1/apps/official/jellyfin/install";
export const APPS_OFFICIAL_IMMICH_INSTALL_PATH = "/api/v1/apps/official/immich/install";
export const APPS_OFFICIAL_START_PATH = "/api/v1/apps/official/{uid}/start";
export const APPS_OFFICIAL_STOP_PATH = "/api/v1/apps/official/{uid}/stop";
export const APPS_OFFICIAL_RUNTIME_PATH = "/api/v1/apps/official/{uid}/runtime";
export const APPS_OFFICIAL_UPGRADE_PATH = "/api/v1/apps/official/{uid}/upgrade";
export const APPS_OFFICIAL_APP_PATH = "/api/v1/apps/official/{uid}";
export const APPS_OFFICIAL_DATA_DELETE_PATH = "/api/v1/apps/official/{uid}/data/delete";

/** One apps row (field-for-field with api.AppView, apps.go). entityVersion
 * is the If-Match baseline for uninstall/delete-data/upgrade/takeover.
 * composeProject rides the recorded original compose project name of an
 * imported instance (naslo-q8s4p; "" for Generic/Official) — it is a
 * DISPLAY fact, never an addressing input: the engine addressing word is
 * server-side only. management carries the takeover fact word
 * ("" = not taken over, "TakenOver" = lifecycle granted). */
export interface AppRecord {
  uid: string;
  name: string;
  kind: string;
  status: string;
  composeProject: string;
  management: string;
  entityVersion: number;
  dataDestroyed: boolean;
  createdAt: string;
  updatedAt: string;
}

/** One app list row (catalog face, api.CatalogAppView — no entityVersion
 * on the list wire; the detail read carries the baseline). */
export interface AppListItem {
  uid: string;
  name: string;
  kind: string;
  status: string;
  createdAt: string;
  updatedAt: string;
}

/** One service's observed state (engine's own words; health "" = no
 * HEALTHCHECK declared in the ps dialect — never healthy). */
export interface AppRuntimeService {
  service: string;
  container: string;
  image?: string;
  state: string;
  health: string;
  exitCode: number;
}

/** One lifecycle verb's observation (services read-back + settle facts;
 * no desired-state field exists — running is an observed fact). */
export interface AppRuntime {
  command: string;
  uid: string;
  services: AppRuntimeService[];
  redriven: number;
  adjudicated: boolean;
  parked: boolean;
}

/** One bounded logs lookback (naslo-4kl). text === "" is the honest fact a
 * quiet project produces; service/tail echo the request verbatim. */
export interface AppLogs {
  command: string;
  uid: string;
  service: string;
  tail: number;
  text: string;
  redriven: number;
  adjudicated: boolean;
  parked: boolean;
}

export interface AppsListResponse {
  apps: AppListItem[];
}

/** One media-mount declaration (jellyfin leg, §5.5): a Naslo Shared
 * Folder's host tree mounted read-only into the container. The
 * container-side path is DERIVED server-side from the stable ID
 * (jellyfin.MediaTarget) — the client cannot name a mount point, so the
 * projection carries host-side facts only. */
export interface OfficialMediaMount {
  sharedFolderId: string;
  hostPath: string;
}

/** One External Library declaration (immich leg, §6.2.2) — field-for-field
 * with immich.ExternalLibrary; the container path is likewise derived
 * server-side (immich.ExternalTarget). */
export interface OfficialExternalLibrary {
  folderId: string;
  hostDir: string;
}

/** One official integration's install request (name + host publish port +
 * the OPTIONAL mount selection; naslo-l52m ①). Each leg's route accepts
 * only its own declaration field — the other leg's field is an unknown
 * field and the strict server decode answers 422, so a declaration never
 * silently crosses legs. */
export interface OfficialInstallRequest {
  name: string;
  hostPort: number;
  mediaMounts?: OfficialMediaMount[];
  external?: OfficialExternalLibrary[];
}

/** The official upgrade's re-declaration (naslo-z7qd): the user's facts
 * (port + the mount selection + the cross-version confirmation). The
 * container identity (jellyfin) and the database password (immich) are
 * NOT client facts — the Manager holds them (process identity / the
 * disk-read credential), so they never appear on this wire. */
export interface OfficialUpgradeRequest {
  hostPort: number;
  mediaMounts?: OfficialMediaMount[];
  external?: OfficialExternalLibrary[];
  acceptNoRollbackGuarantee: boolean;
}

/** The upgrade orchestration's answer: the record (the baseline moved with
 * the CAS) + the converge leg's observation. */
export interface OfficialUpgradeResponse {
  app: AppRecord;
  runtime: AppRuntime;
}

/** The registered integration instance (the Core-side instance row's
 * projection: the Manager-published loopback base url the row records,
 * the observed upstream version, the accepted contract). */
export interface OfficialInstance {
  appInstanceUid: string;
  baseUrl: string;
  backendVersion: string;
  supportedContract: string;
}

/** The install orchestration's answer: the app record (Manager-side apps
 * row) + the registered instance (Core-side instance row). */
export interface OfficialInstallResponse {
  app: AppRecord;
  instance: OfficialInstance;
}

/** GET /api/v1/apps — every Active app (catalog list face; nil arrives
 * as []). */
export function listApps(): Promise<AppsListResponse> {
  return request<AppsListResponse>(APPS_LIST_PATH);
}

/** GET /api/v1/apps/{uid} — one app record (Uninstalled rows stay
 * readable by design: delete-data and audit need the data reference). */
export function getApp(uid: string): Promise<AppRecord> {
  return request<AppRecord>(APPS_APP_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/** POST /api/v1/apps/{uid}/start — compose up; success settles on the
 * engine's ps read-back (never the quiet stdout). */
export function startApp(uid: string): Promise<AppRuntime> {
  return request<AppRuntime>(APPS_START_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
  });
}

/** POST /api/v1/apps/{uid}/stop — compose down; an already-absent project
 * answers a clean proven success with an empty services list. */
export function stopApp(uid: string): Promise<AppRuntime> {
  return request<AppRuntime>(APPS_STOP_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
  });
}

/** GET /api/v1/apps/{uid}/runtime — the observed service states. */
export function observeApp(uid: string): Promise<AppRuntime> {
  return request<AppRuntime>(APPS_RUNTIME_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/** GET /api/v1/apps/{uid}/logs — one bounded lookback (tail 1..10000 is
 * the domain's pinned budget; out-of-range answers the provider's typed
 * SCHEMA_INVALID verbatim). service omits = all services. */
export function getAppLogs(uid: string, tail: number, service?: string): Promise<AppLogs> {
  const params = new URLSearchParams({ tail: String(tail) });
  if (service !== undefined && service !== "") params.set("service", service);
  return request<AppLogs>(
    `${APPS_LOGS_PATH.replace("{uid}", encodeURIComponent(uid))}?${params.toString()}`,
  );
}

/** POST /api/v1/apps/{uid}/takeover — explicitly take over an imported
 * ExternalCompose instance's lifecycle (naslo-q8s4p, 2026-11-16 ruling):
 * grants NAS authority to start/stop/upgrade/tear down the user's running
 * stack AT ITS RECORDED ORIGINAL compose project name. Carries the read
 * entityVersion as If-Match (stale → 409, re-read and re-decide), the
 * explicit confirmTakeover boolean (false → 428, zero effect) and the
 * optional acceptSecurityDeviations switch (naslo-41uf1 shape: the fresh
 * declaration's high-risk posture is refused by default; the accepted list
 * rides the audit). Resolves with the taken-over record. */
export function takeoverApp(
  uid: string,
  entityVersion: number,
  confirmTakeover: boolean,
  acceptSecurityDeviations = false,
): Promise<AppRecord> {
  return request<AppRecord>(APPS_TAKEOVER_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    ifMatch: String(entityVersion),
    jsonBody: acceptSecurityDeviations ? { confirmTakeover, acceptSecurityDeviations } : { confirmTakeover },
  });
}

/** POST /api/v1/apps/{uid}/upgrade — user-triggered update (§7). Carries
 * the read entityVersion as If-Match (the confirm anchor; stale → 409,
 * re-read and re-confirm) and the explicit confirmUpgrade boolean
 * (false → 428, zero effect). Resolves with the converge read-back. */
export function upgradeApp(
  uid: string,
  entityVersion: number,
  confirmUpgrade: boolean,
): Promise<AppRuntime> {
  return request<AppRuntime>(APPS_UPGRADE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    ifMatch: String(entityVersion),
    jsonBody: { confirmUpgrade },
  });
}

/** DELETE /api/v1/apps/{uid} — uninstall, data RETAINED (§7); the caller's
 * read entityVersion rides If-Match verbatim. */
export function uninstallApp(uid: string, entityVersion: number): Promise<AppRecord> {
  return request<AppRecord>(APPS_APP_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "DELETE",
    ifMatch: String(entityVersion),
  });
}

/** POST /api/v1/apps/{uid}/data/delete — destroy the app-owned data dir
 * (§7 单独确认): explicit confirmDataLoss + If-Match. Only ever answers
 * for an Uninstalled app. */
export function deleteAppData(
  uid: string,
  entityVersion: number,
  confirmDataLoss: boolean,
): Promise<AppRecord> {
  return request<AppRecord>(APPS_DATA_DELETE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    ifMatch: String(entityVersion),
    jsonBody: { confirmDataLoss },
  });
}

/** GET /api/v1/apps/{uid}/compose — the compose declaration's read-only
 * projection (naslo-bvc; the ports/data-mapping display face, §7). Read
 * fresh off disk on every call, never cached: the answer is what the file
 * says right now. The official upgrade uses it to show the CURRENT
 * published port, because a re-declaration must state the port. */
export interface AppComposePort {
  published?: string;
  target: number;
  protocol?: string;
  hostIp?: string;
}

export interface AppComposeService {
  name: string;
  image?: string;
  ports?: AppComposePort[];
}

export interface AppCompose {
  uid: string;
  services: AppComposeService[];
  /** The mapping table's product-level rows (naslo-0g55d dual-source:
   * compose volumes are the engine declaration, dataMappings the product
   * claim — neither derives from nor rewrites the other). */
  dataMappings?: AppDataMapping[];
}

export function getAppCompose(uid: string): Promise<AppCompose> {
  return request<AppCompose>(APPS_COMPOSE_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/* --- Data mappings (naslo-0g55d, QNA 02 F6=A: a Generic App may map a
 * Storage Space / Shared Folder as its volume; stable product references,
 * never host paths — the engine read-back carries the host sources) --- */

/** One data-mapping row (field-for-field with api.AppDataMappingView).
 * target is the container mount point; refKind ∈ Space|Folder; refUid is
 * the referenced product row's stable UID; refPath is the space-relative
 * canonical path ("" = whole space; always empty for Folder). */
export interface AppDataMapping {
  uid: string;
  target: string;
  refKind: string;
  refUid: string;
  refPath?: string;
  createdAt: string;
}

/** One data-mapping declaration's request shape (the catalog install
 * request's volumes[] items share this exact vocabulary). */
export interface AppVolumeMappingRequest {
  target: string;
  refKind: string;
  refUid: string;
  refPath?: string;
}

export interface AppDataMappingList {
  uid: string;
  mappings: AppDataMapping[];
}

/** One engine-read mount row (engine words verbatim; name only rides
 * volume mounts, binds carry none). source is the HOST path the engine
 * read back — the dual-source receipt, never a client guess. */
export interface AppContainerMount {
  type: string;
  name?: string;
  source: string;
  destination: string;
  mode?: string;
  rw: boolean;
  propagation?: string;
}

export interface AppContainerMounts {
  container: string;
  mounts: AppContainerMount[];
}

/** One mapping's cross-check verdict (same order as the mapping list):
 * mounted=true is the PROVEN fact a mount exists at the declared container
 * target; observedSource is the engine-read host source that proved it. */
export interface AppVolumeMountCheck {
  volumeUid: string;
  target: string;
  mounted: boolean;
  observedSource?: string;
}

/** The runtime-confirmation receipt: engine facts × mapping table. */
export interface AppVolumeMounts {
  uid: string;
  mounts: AppContainerMounts[];
  check: AppVolumeMountCheck[];
  unmappedTargets?: string[];
}

/** GET /api/v1/apps/{uid}/volumes — the mapping table's rows (session
 * read; an empty list is the honest fact of no declared mappings). */
export function listAppVolumes(uid: string): Promise<AppDataMappingList> {
  return request<AppDataMappingList>(APPS_VOLUMES_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/** POST /api/v1/apps/{uid}/volumes — add one mapping (admin write). The
 * domain gates pass through verbatim: non-Active app 428, missing/tombstone
 * reference 404, same-target 409. Resolves with the landed row. */
export function addAppVolume(uid: string, req: AppVolumeMappingRequest): Promise<AppDataMapping> {
  return request<AppDataMapping>(APPS_VOLUMES_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    jsonBody: req,
  });
}

/** DELETE /api/v1/apps/{uid}/volumes/{volumeUid} — remove one mapping
 * (admin write; 204 = removed, second remove answers 404 verbatim). */
export function removeAppVolume(uid: string, volumeUid: string): Promise<void> {
  return request<void>(
    APPS_VOLUME_PATH.replace("{uid}", encodeURIComponent(uid)).replace(
      "{volumeUid}",
      encodeURIComponent(volumeUid),
    ),
    { method: "DELETE" },
  );
}

/** GET /api/v1/apps/{uid}/mounts — the runtime confirmation receipt
 * (session read). An unprovable observation leg passes through as the
 * domain's typed degradation — never folded into "unmounted". */
export function getAppVolumeMounts(uid: string): Promise<AppVolumeMounts> {
  return request<AppVolumeMounts>(APPS_MOUNTS_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/** One compose drift observation (naslo-qwbcp; field-for-field with
 * api.AppDriftView, apps.go). state is the domain's closed three-word
 * vocabulary, verbatim: "Clean" = the freshly computed fingerprint matches
 * the recorded baseline; "Changed" = the file exists but its content
 * differs (the external edit is IN EFFECT — displayed, never rewritten);
 * "Missing" = the file was externally deleted (an honest fact, never folded
 * into Changed or NotFound). baseline is the recorded fingerprint ("" =
 * never recorded); current is the freshly computed one (absent when
 * Missing). */
export interface AppDrift {
  uid: string;
  state: "Clean" | "Changed" | "Missing";
  baseline: string;
  current?: string;
}

/** GET /api/v1/apps/{uid}/compose/drift — one compose drift observation
 * (naslo-qwbcp). A session READ face (『应用详情、Compose 声明』 per §7 —
 * NOT behind the admin write gate). Pure observation: computes the current
 * fingerprint off disk, touches nothing. Apps with no recorded compose
 * surface (Official rows, seeds) answer the domain's typed NOT_FOUND. */
export function getAppComposeDrift(uid: string): Promise<AppDrift> {
  return request<AppDrift>(APPS_COMPOSE_DRIFT_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/** POST /api/v1/apps/{uid}/compose/acknowledge — accept the compose file's
 * CURRENT content as the new baseline (naslo-qwbcp; the close of the
 * §7「保留外部修改」 loop: external edit → observe → human accepts). The
 * body carries expectedVersion — the read entityVersion as the CAS anchor
 * (If-Match semantics; a moved row answers 409 RESOURCE_VERSION_CONFLICT,
 * re-read and re-decide, never blind-retry) and the explicit
 * acceptSecurityDeviations switch (naslo-41uf1 shape: an accepted baseline
 * may carry externally-edited high-risk posture, so the posture gate is
 * re-run at install strength; the 0v295 cross-boundary network gate is NOT
 * exemptible — host/external networks refuse verbatim). Resolves with the
 * updated record (the baseline moved, entityVersion advanced). */
export function acknowledgeAppCompose(
  uid: string,
  expectedVersion: number,
  acceptSecurityDeviations: boolean,
): Promise<AppRecord> {
  // The switch rides only when the caller opted in (the takeover client's
  // same shape): absent = the default refusal posture, never a silent yes.
  return request<AppRecord>(
    APPS_COMPOSE_ACKNOWLEDGE_PATH.replace("{uid}", encodeURIComponent(uid)),
    {
      method: "POST",
      jsonBody: acceptSecurityDeviations
        ? { expectedVersion, acceptSecurityDeviations }
        : { expectedVersion },
    },
  );
}

/** POST /api/v1/apps/official/jellyfin/install — install the official
 * Jellyfin integration (naslo-27se): resume-by-name → install → start →
 * register, orchestrated on the Manager. Answers 201 with the app record
 * plus the registered instance; typed refusals (name occupied, start
 * failure, registration conflict) pass through verbatim. */
export function installOfficialJellyfin(req: OfficialInstallRequest): Promise<OfficialInstallResponse> {
  return request<OfficialInstallResponse>(APPS_OFFICIAL_JELLYFIN_INSTALL_PATH, {
    method: "POST",
    jsonBody: req,
  });
}

/** POST /api/v1/apps/official/immich/install — install the official
 * Immich integration (same orchestration as the jellyfin leg). */
export function installOfficialImmich(req: OfficialInstallRequest): Promise<OfficialInstallResponse> {
  return request<OfficialInstallResponse>(APPS_OFFICIAL_IMMICH_INSTALL_PATH, {
    method: "POST",
    jsonBody: req,
  });
}

/** POST /api/v1/apps/official/{uid}/start — start the official app (compose
 * up; success settles on the engine's ps read-back). */
export function startOfficialApp(uid: string): Promise<AppRuntime> {
  return request<AppRuntime>(APPS_OFFICIAL_START_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
  });
}

/** POST /api/v1/apps/official/{uid}/stop — stop the official app (compose
 * down; an already-absent project answers a clean proven success). */
export function stopOfficialApp(uid: string): Promise<AppRuntime> {
  return request<AppRuntime>(APPS_OFFICIAL_STOP_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
  });
}

/** GET /api/v1/apps/official/{uid}/runtime — the official app's runtime
 * OBSERVATION (naslo-sqfed; the Manager-side managed containers/services as
 * the engine's ps read-back presents them). A session READ face (§7 应用详情 —
 * NOT the admin write gate, same classification as the generic GET runtime).
 * Pure observation: no If-Match, no side effects, never re-driven — the
 * three-value contract passes through verbatim (a definite failure or an
 * unprovable leg arrives as the domain's typed refusal; an empty services
 * list is the PROVEN fact that no compose project exists, never "unknown"). */
export function observeOfficialApp(uid: string): Promise<AppRuntime> {
  return request<AppRuntime>(APPS_OFFICIAL_RUNTIME_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/** POST /api/v1/apps/official/{uid}/upgrade — user-triggered update of an
 * official app (§7). Carries the read entityVersion as If-Match (stale →
 * 409, re-read and re-decide) plus the re-declared user facts; the answer
 * is the converge read-back, NOT a new version number. */
export function upgradeOfficialApp(
  uid: string,
  entityVersion: number,
  req: OfficialUpgradeRequest,
): Promise<OfficialUpgradeResponse> {
  return request<OfficialUpgradeResponse>(APPS_OFFICIAL_UPGRADE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    ifMatch: String(entityVersion),
    jsonBody: req,
  });
}

/** DELETE /api/v1/apps/official/{uid} — uninstall an official app, data
 * RETAINED (§7). The Manager deregisters the Core instance row first and
 * the app row second; the caller's read entityVersion rides If-Match
 * verbatim. */
export function uninstallOfficialApp(uid: string, entityVersion: number): Promise<AppRecord> {
  return request<AppRecord>(APPS_OFFICIAL_APP_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "DELETE",
    ifMatch: String(entityVersion),
  });
}

/** POST /api/v1/apps/official/{uid}/data/delete — destroy the app-owned
 * data dir of an UNINSTALLED official app (§7 单独确认): explicit
 * confirmDataLoss + If-Match. Volume-mounted data (shared folders,
 * External Libraries) is never in scope. */
export function deleteOfficialAppData(
  uid: string,
  entityVersion: number,
  confirmDataLoss: boolean,
): Promise<AppRecord> {
  return request<AppRecord>(APPS_OFFICIAL_DATA_DELETE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    ifMatch: String(entityVersion),
    jsonBody: { confirmDataLoss },
  });
}
