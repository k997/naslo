/*
 * Sync v1 plane client (naslo-8u8d) over internal/api/sync.go +
 * sync_endpoints.go + sync_rebaseline.go — those Go files are the single
 * source of truth (contract openapi.yaml:2143-2318, schemas :6416-6713);
 * the wire-pin tests (sync.test.ts) go red by construction if either side
 * drifts.
 *
 * Verb family (architecture.md §8.2 — ALL management writes are NAS-Admin
 * infrastructure management, naslo-7pn/naslo-t80; the lists and probes
 * stay session-scoped reads):
 *
 *   GET    /api/v1/sync/jobs                              (keyset page, new→old)
 *   POST   /api/v1/sync/jobs                              (admin: create)
 *   GET    /api/v1/sync/jobs/{jobUid}/conflicts           (OPEN conflicts)
 *   POST   /api/v1/sync/jobs/{jobUid}/conflicts/resolve   (admin: selection Plan,
 *                                                          REQUIRES Idempotency-Key —
 *                                                          the shared client sends one
 *                                                          on every mutation)
 *   GET    /api/v1/sync/jobs/{jobUid}/preview             (mirror diff, read-only)
 *   POST   /api/v1/sync/jobs/{jobUid}/authorize-deletion  (admin: deletion-propagation
 *                                                          authorization, {} body + optional
 *                                                          deletionsExpected receipt (naslo-kwppx:
 *                                                          REQUIRED when the preview is truncated
 *                                                          with planned deletions), idempotent replay)
 *   POST   /api/v1/sync/jobs/{jobUid}/rebaseline          (admin: baseline
 *                                                          re-confirmation, {} body)
 *   GET    /api/v1/sync/endpoints                         (registry list)
 *   POST   /api/v1/sync/endpoints                         (admin: register, TOFU —
 *                                                          the operator-observed
 *                                                          SHA256: host-key fingerprint
 *                                                          is REQUIRED; credentials are
 *                                                          sealed server-side and ride
 *                                                          THIS request body only)
 *   DELETE /api/v1/sync/endpoints/{uid}                   (admin: remove registration, 204)
 *   GET    /api/v1/sync/endpoints/{uid}/capabilities      (three-state probe, read-only)
 *
 * Honesty contract carried verbatim from the Go face:
 *  - absent facts are OMITTED keys, never zero-fakes: mode "" = legacy
 *    conflict-face Profile, dailyAtUtc omitted = manual job,
 *    lastScheduledSlot omitted = never consumed, activeRunState omitted =
 *    no in-flight run, deleteAuthorizedAt omitted = not authorized;
 *  - the registry view NEVER carries credential material or sealed
 *    reference values (write-only fact — the password/keyPem exist only in
 *    the register request body);
 *  - the capabilities probe is a REAL non-destructive probe with a
 *    three-state verdict: CAPABILITIES_PROVEN (facts + mode gates) /
 *    ENDPOINT_CAPABILITY_UNSUPPORTED (reachable, endpoint class cannot — a
 *    DETERMINISTIC capability verdict) / ENDPOINT_UNAVAILABLE (everything
 *    else: unreachable/credentials/host-key mismatch — a transient fact
 *    with NO capability verdict). The detail word passes through verbatim;
 *  - authorize-deletion is an EXPLICIT action (never an implicit default of
 *    creating a MIRROR_MIRROR job); alreadyAuthorized=true is the idempotent
 *    replay of the ORIGINAL stamp; a truncated preview (itemsTruncated) with
 *    planned deletions makes the confirmation carry the deletionsExpected
 *    receipt — the server typed-refuses a missing or mismatched receipt;
 *  - rebaseline has deliberately NO idempotency key: it is an observational
 *    command re-derived from current facts (zero accumulated side effects);
 *  - empty sets arrive as [] and stay [] (an unknown job and zero conflicts
 *    are the same honest answer); typed refusals (admin 403
 *    PERMISSION_DENIED, mirror-face UNSUPPORTED, IDEMPOTENCY_KEY_REUSED
 *    409, unknown endpoint 404) pass through verbatim.
 */
import { request } from "./client.ts";

/** Route literals (internal/api/sync.go Handler). */
export const SYNC_JOBS_PATH = "/api/v1/sync/jobs";
export const SYNC_CONFLICTS_PATH = "/api/v1/sync/jobs/{jobUid}/conflicts";
export const SYNC_RESOLVE_PATH = "/api/v1/sync/jobs/{jobUid}/conflicts/resolve";
export const SYNC_JOB_PREVIEW_PATH = "/api/v1/sync/jobs/{jobUid}/preview";
export const SYNC_AUTHORIZE_DELETION_PATH = "/api/v1/sync/jobs/{jobUid}/authorize-deletion";
export const SYNC_JOB_REBASELINE_PATH = "/api/v1/sync/jobs/{jobUid}/rebaseline";
/** naslo-y6b1 task control (internal/api/sync_control.go). */
export const SYNC_JOB_RUN_PATH = "/api/v1/sync/jobs/{jobUid}/run";
export const SYNC_JOB_PAUSE_PATH = "/api/v1/sync/jobs/{jobUid}/pause";
export const SYNC_JOB_RESUME_PATH = "/api/v1/sync/jobs/{jobUid}/resume";
export const SYNC_JOB_RUNS_PATH = "/api/v1/sync/jobs/{jobUid}/runs";
export const SYNC_ENDPOINTS_PATH = "/api/v1/sync/endpoints";
export const SYNC_ENDPOINT_PATH = "/api/v1/sync/endpoints/{uid}";
export const SYNC_CAPABILITIES_PATH = "/api/v1/sync/endpoints/{uid}/capabilities";

/* --- closed vocabulary (the Go words, mirrored verbatim; validation is
 * single-point in the domain — this client never invents a word) ---------- */

/** Direction (§8.2; vocab.go DirectionONE_WAY/DirectionTWO_WAY). */
export const SYNC_DIRECTION_ONE_WAY = "ONE_WAY";
export const SYNC_DIRECTION_TWO_WAY = "TWO_WAY";

/** Conflict policy (§8.2 matrix: never auto-overwrite; ConflictFAIL). */
export const SYNC_CONFLICT_FAIL = "FAIL";

/** Delete policy (KEEP_REMOTE = deletion does not propagate; MIRROR =
 * deletion propagation declared — execution still gated per-job by the
 * explicit authorization). */
export const SYNC_DELETE_KEEP_REMOTE = "KEEP_REMOTE";
export const SYNC_DELETE_MIRROR = "MIRROR";

/** One-way mirror modes (§8.2 "仅更新" vs "镜像含删除"). "" (absent) =
 * legacy v1 conflict-face Profile. */
export const SYNC_MODE_MIRROR_UPDATE = "MIRROR_UPDATE";
export const SYNC_MODE_MIRROR_MIRROR = "MIRROR_MIRROR";

/** Conflict decision words (resolve.go; validated in the domain). */
export const SYNC_DECISION_KEEP_REMOTE = "KEEP_REMOTE";
export const SYNC_DECISION_KEEP_BOTH = "KEEP_BOTH";
export const SYNC_DECISION_MANUAL = "MANUAL";

/** Per-selection outcome words in the resolve report. */
export const SYNC_OUTCOME_RESOLVED = "RESOLVED";
export const SYNC_OUTCOME_PENDING = "PENDING";
export const SYNC_OUTCOME_FAILED = "FAILED";

/** Endpoint auth methods (sync_endpoints.go). */
export const SYNC_AUTH_PASSWORD = "PASSWORD";
export const SYNC_AUTH_PRIVATE_KEY = "PRIVATE_KEY";

/** Capabilities verdict three-state (sync_endpoints.go). */
export const SYNC_VERDICT_PROVEN = "CAPABILITIES_PROVEN";
export const SYNC_VERDICT_UNSUPPORTED = "ENDPOINT_CAPABILITY_UNSUPPORTED";
export const SYNC_VERDICT_UNAVAILABLE = "ENDPOINT_UNAVAILABLE";

/* --- wire shapes (api.Sync*View, field-for-field) ------------------------- */

/** api.SyncFilterSpec — scope-prefix include/exclude (belongs to the
 * SOURCE enumeration; only source filters are interpreted in v1). */
export interface SyncFilterSpec {
  include?: string[];
  exclude?: string[];
}

/** api.SyncEndpointRef — a local imported-space storage scope in v1. */
export interface SyncEndpointRef {
  storageUid: string;
  scope?: string;
  filters?: SyncFilterSpec;
}

/** POST /api/v1/sync/jobs body (api.SyncJobSpec). mode omitted = legacy
 * conflict-face Profile; mirror modes carry conflictPolicy "" (they have
 * NO conflict face). The uid is minted server-side. */
export interface SyncJobSpec {
  source: SyncEndpointRef;
  destination: SyncEndpointRef;
  direction: string;
  mode?: string;
  conflictPolicy: string;
  deletePolicy: string;
  filterRevision: number;
}

/** POST /api/v1/sync/jobs 201 projection (api.SyncJobView). */
export interface SyncJobView {
  uid: string;
  source: SyncEndpointRef;
  destination: SyncEndpointRef;
  direction: string;
  mode?: string;
  conflictPolicy: string;
  deletePolicy: string;
  filterRevision: number;
}

/** One list row (api.SyncJobSummary). Absent facts are omitted keys —
 * dailyAtUtc omitted = manual job, lastScheduledSlot omitted = never
 * consumed, activeRunState omitted = no in-flight run, deleteAuthorizedAt
 * omitted = not authorized; openConflicts/deleteAuthorized are ALWAYS
 * present. */
export interface SyncJobSummary {
  uid: string;
  source: SyncEndpointRef;
  destination: SyncEndpointRef;
  direction: string;
  mode?: string;
  conflictPolicy: string;
  deletePolicy: string;
  filterRevision: number;
  dailyAtUtc?: string;
  lastScheduledSlot?: string;
  deleteAuthorized: boolean;
  deleteAuthorizedAt?: string;
  activeRunState?: string;
  openConflicts: number;
  /** naslo-y6b1: scheduling pause bit — true = automatic scheduling is
   * paused (manual runs stay available). Always present on the wire. */
  paused: boolean;
  createdAt: string;
  updatedAt: string;
}

/** GET /api/v1/sync/jobs page: keyset on (created_at,uid), new→old;
 * nextCursor present only while hasMore (an exhausted page carries none). */
export interface SyncJobsListResponse {
  jobs: SyncJobSummary[];
  nextCursor?: string;
  complete: boolean;
}

/** One OPEN conflict (api.SyncConflictView). source/dest are the
 * resolution pins — the resolve request must carry them VERBATIM; an
 * empty source.version pins "source object missing" (the delete-side
 * conflict). */
export interface SyncConflictView {
  uid: string;
  runUid?: string;
  pathKey: string;
  state: string;
  reason?: string;
  policy?: string;
  source: Record<string, string>;
  dest: Record<string, string>;
  detail?: Record<string, string>;
  createdAt: string;
}

/** GET /api/v1/sync/jobs/{jobUid}/conflicts answer. */
export interface SyncConflictsResponse {
  jobUid: string;
  conflicts: SyncConflictView[];
}

/** One selection in the resolve Plan (api.SyncConflictSelection): the
 * decision plus the pins copied verbatim off the conflict view. */
export interface SyncConflictSelection {
  conflictUid: string;
  decision: string;
  sourceVersion: string;
  sourceDigest?: string;
  destinationVersion: string;
  destinationDigest?: string;
}

/** POST .../conflicts/resolve body. */
export interface SyncResolveInput {
  selections: SyncConflictSelection[];
}

/** One applied selection's outcome (api.SyncResolvedConflict):
 * outcome RESOLVED | PENDING (MANUAL) | FAILED (per-item honesty,
 * detail carries the reason). */
export interface SyncResolvedConflict {
  conflictUid: string;
  pathKey: string;
  decision: string;
  outcome: string;
  conflictObject?: string;
  detail?: string;
}

/** POST .../conflicts/resolve 200 report (baseline updated for the
 * successful selections only). */
export interface SyncResolveResult {
  jobUid: string;
  applied: SyncResolvedConflict[];
}

/** One mirror diff row (api.SyncPreviewItem): DELETE rows carry
 * requiresAuthorization=true while the job is unauthorized (授权才删). */
export interface SyncPreviewItem {
  pathKey: string;
  action: string;
  requiresAuthorization?: boolean;
}

/** GET /api/v1/sync/jobs/{jobUid}/preview answer (api.SyncPreview): the
 * items projection is bounded — the counts are authoritative. */
export interface SyncPreview {
  jobUid: string;
  mode: string;
  deleteAuthorized: boolean;
  baselineState: string;
  complete: boolean;
  sourceItems: number;
  destItems: number;
  creates?: number;
  updates?: number;
  keeps?: number;
  keptRemote?: number;
  deletions?: number;
  items: SyncPreviewItem[];
  itemsTruncated?: boolean;
}

/** POST .../authorize-deletion answer (api.SyncAuthorizeDeletionResult):
 * alreadyAuthorized=true is the idempotent replay of the original stamp. */
export interface SyncAuthorizeDeletionResult {
  jobUid: string;
  authorizedAt: string;
  alreadyAuthorized: boolean;
}

/** POST .../authorize-deletion body (api.SyncAuthorizeDeletionInput,
 * naslo-kwppx): at most one receipt field. When the job's diff preview was
 * TRUNCATED (itemsTruncated) with planned deletions, deletionsExpected is
 * REQUIRED — the explicit echo of the preview's authoritative deletion
 * total; the server typed-refuses a missing receipt (422 SCHEMA_INVALID)
 * and a receipt that no longer matches its current projection (409
 * OBSERVATION_STALE — re-preview, then re-confirm). Untruncated jobs keep
 * the legacy no-receipt flow: {}, an empty body and no body all stay
 * accepted. */
export interface SyncAuthorizeDeletionInput {
  deletionsExpected?: number;
}

/** Rebaseline coverage (api.SyncRebaselineCoverage). */
export interface SyncRebaselineCoverage {
  scanIds?: string[];
  complete: boolean;
  sourceItems: number;
  destItems: number;
}

/** POST .../rebaseline answer (api.SyncRebaselineResult): head is the new
 * VALID baseline head; supersededHead omitted on first baseline; accepted
 * counts only objects whose digest re-read verified (unreadable objects
 * are NOT admitted). */
export interface SyncRebaselineResult {
  jobUid: string;
  head: string;
  supersededHead?: string;
  accepted: number;
  coverage: SyncRebaselineCoverage;
}

/** One registry row (api.SyncEndpointView). NEVER carries credential
 * material or sealed reference values (write-only fact). */
export interface SyncEndpointView {
  uid: string;
  name: string;
  host: string;
  port: number;
  username: string;
  authMethod: string;
  hostKeyFingerprint: string;
  root?: string;
  createdAt: string;
  updatedAt: string;
}

/** POST /api/v1/sync/endpoints body (api.SyncEndpointCreate): TOFU — the
 * operator-observed SHA256: host-key fingerprint is REQUIRED (the platform
 * never blind-adopts a first-connect fingerprint); credential fields ride
 * THIS request only (PASSWORD → password; PRIVATE_KEY → privateKeyPem
 * with optional keyPassphrase). */
export interface SyncEndpointCreate {
  name: string;
  host: string;
  port: number;
  username: string;
  authMethod: string;
  password?: string;
  privateKeyPem?: string;
  keyPassphrase?: string;
  hostKeyFingerprint: string;
  root?: string;
}

/** GET /api/v1/sync/endpoints answer (empty registry answers []). */
export interface SyncEndpointsListResponse {
  endpoints: SyncEndpointView[];
}

/** One mode-gate row (api.SyncModeGate): mode '' (legacy) /
 * MIRROR_UPDATE / MIRROR_MIRROR with the domain's single verdict. */
export interface SyncModeGate {
  mode: string;
  enabled: boolean;
  reason?: string;
}

/** Capability facts (api.SyncEndpointCapabilityFacts): the four axes the
 * engine's mode matrix consumes. */
export interface SyncEndpointCapabilityFacts {
  enumeration: boolean;
  fencedWrite: boolean;
  contentIdentity: boolean;
  conditionalDeletion: boolean;
}

/** GET .../capabilities answer (api.SyncEndpointCapabilitiesView):
 * PROVEN carries capabilities + modeGates and omits detail; the other two
 * verdicts carry the typed reason word in detail and no facts. */
export interface SyncEndpointCapabilitiesView {
  uid: string;
  verdict: string;
  capabilities?: SyncEndpointCapabilityFacts;
  modeGates?: SyncModeGate[];
  detail?: string;
}

/* --- jobs ----------------------------------------------------------------- */

/** GET /api/v1/sync/jobs — one keyset page (limit + "<createdAt>|<uid>"
 * anchor; both optional). */
export function listSyncJobs(limit?: number, cursor?: string): Promise<SyncJobsListResponse> {
  const params = new URLSearchParams();
  if (limit !== undefined) params.set("limit", String(limit));
  if (cursor !== undefined) params.set("cursor", cursor);
  const qs = params.toString();
  return request<SyncJobsListResponse>(qs === "" ? SYNC_JOBS_PATH : `${SYNC_JOBS_PATH}?${qs}`);
}

/** POST /api/v1/sync/jobs — create a job (admin; the admitted spec
 * combinations are frozen in the domain and typed-rejected outside). The
 * 201 body is the accepted job projection. */
export function createSyncJob(spec: SyncJobSpec): Promise<SyncJobView> {
  return request<SyncJobView>(SYNC_JOBS_PATH, { method: "POST", jsonBody: spec });
}

/* --- conflicts ------------------------------------------------------------ */

/** GET /api/v1/sync/jobs/{jobUid}/conflicts — the job's OPEN conflicts
 * (unknown job and zero conflicts are the same honest []). */
export function listSyncConflicts(jobUid: string): Promise<SyncConflictsResponse> {
  return request<SyncConflictsResponse>(
    SYNC_CONFLICTS_PATH.replace("{jobUid}", encodeURIComponent(jobUid)),
  );
}

/** POST /api/v1/sync/jobs/{jobUid}/conflicts/resolve — execute the
 * selection Plan (admin). The server REQUIRES an Idempotency-Key (428
 * without one); the shared client supplies one on every mutation. The
 * pins ride verbatim off the conflict view. */
export function resolveSyncConflicts(
  jobUid: string,
  selections: SyncConflictSelection[],
): Promise<SyncResolveResult> {
  return request<SyncResolveResult>(
    SYNC_RESOLVE_PATH.replace("{jobUid}", encodeURIComponent(jobUid)),
    { method: "POST", jsonBody: { selections } },
  );
}

/* --- mirror face ------------------------------------------------------------ */

/** GET /api/v1/sync/jobs/{jobUid}/preview — the one-shot mirror diff
 * projection (read-only; legacy Profiles answer typed UNSUPPORTED — their
 * presentation face is the conflict view). */
export function getSyncPreview(jobUid: string): Promise<SyncPreview> {
  return request<SyncPreview>(
    SYNC_JOB_PREVIEW_PATH.replace("{jobUid}", encodeURIComponent(jobUid)),
  );
}

/** POST /api/v1/sync/jobs/{jobUid}/authorize-deletion — the explicit
 * deletion-propagation authorization (admin; only MIRROR_MIRROR jobs,
 * typed UNSUPPORTED otherwise). Body is the literal `{}` document unless a
 * receipt rides along (naslo-kwppx: pass deletionsExpected when the loaded
 * preview is truncated with planned deletions — see
 * SyncAuthorizeDeletionInput). Replays return the ORIGINAL stamp
 * (alreadyAuthorized=true). */
export function authorizeSyncDeletion(
  jobUid: string,
  input: SyncAuthorizeDeletionInput = {},
): Promise<SyncAuthorizeDeletionResult> {
  return request<SyncAuthorizeDeletionResult>(
    SYNC_AUTHORIZE_DELETION_PATH.replace("{jobUid}", encodeURIComponent(jobUid)),
    { method: "POST", jsonBody: input.deletionsExpected !== undefined ? input : {} },
  );
}

/** POST /api/v1/sync/jobs/{jobUid}/rebaseline — the explicit baseline
 * re-confirmation (admin; the only loop back after HISTORY_UNKNOWN).
 * 无字段命令体: the literal `{}` document; deliberately no idempotency
 * key (observational command, zero accumulated side effects). */
export function rebaselineSyncJob(jobUid: string): Promise<SyncRebaselineResult> {
  return request<SyncRebaselineResult>(
    SYNC_JOB_REBASELINE_PATH.replace("{jobUid}", encodeURIComponent(jobUid)),
    { method: "POST", jsonBody: {} },
  );
}

/* --- endpoints -------------------------------------------------------------- */

/** GET /api/v1/sync/endpoints — the registry list (admin-gated read since
 * naslo-5exs: registry rows are intranet topology facts, same sensitivity as
 * registration; non-admin callers get a typed 403). Credentials never appear. */
export function listSyncEndpoints(): Promise<SyncEndpointsListResponse> {
  return request<SyncEndpointsListResponse>(SYNC_ENDPOINTS_PATH);
}

/** POST /api/v1/sync/endpoints — register a remote endpoint (admin; TOFU
 * fingerprint required). The 201 body is the write-then-read-back row. */
export function registerSyncEndpoint(create: SyncEndpointCreate): Promise<SyncEndpointView> {
  return request<SyncEndpointView>(SYNC_ENDPOINTS_PATH, {
    method: "POST",
    jsonBody: create,
  });
}

/** DELETE /api/v1/sync/endpoints/{uid} — remove the registration (admin;
 * unknown uid answers typed NOT_FOUND; 204 on success). */
export function deleteSyncEndpoint(uid: string): Promise<void> {
  return request<void>(SYNC_ENDPOINT_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "DELETE",
  });
}

/** GET /api/v1/sync/endpoints/{uid}/capabilities — the real three-state
 * probe (read-only, non-destructive; the verdict authority is the domain's
 * CapabilityModeMatrix — this face only projects it). */
export function getSyncEndpointCapabilities(uid: string): Promise<SyncEndpointCapabilitiesView> {
  return request<SyncEndpointCapabilitiesView>(
    SYNC_CAPABILITIES_PATH.replace("{uid}", encodeURIComponent(uid)),
  );
}


/** naslo-y6b1: one accepted manual-run Operation row (202 projection).
 * Acceptance is never completion — the row's own state (and its result,
 * which carries the run's real state and typed reason words) is the truth. */
export interface SyncRunAccepted {
  uid: string;
  kind: string;
  target: string;
  state: string;
  subject?: string;
  errorMessage?: string;
  result?: string;
  createdAt: string;
}

/** One sync_runs row (read face; §8.2 state vocabulary verbatim). */
export interface SyncRunView {
  uid: string;
  jobUid: string;
  state: string;
  complete: boolean;
  sourceItems: number;
  destinationItems: number;
  created: number;
  updated: number;
  kept: number;
  keptRemote: number;
  conflicts: number;
  failures: number;
  deletionsPlanned?: number;
  deletionsExecuted?: number;
  baselineHead?: string;
  readmissionCause?: string;
  recoveryCause?: string;
  createdAt: string;
  updatedAt: string;
}

export interface SyncRunsListResult {
  runs: SyncRunView[];
  complete: boolean;
}

/** POST /api/v1/sync/jobs/{jobUid}/run — manual Run Now (admin;
 * Idempotency-Key required). 202 + the accepted Operation row. */
export async function runSyncJob(jobUid: string, opts: { idempotencyKey?: string } = {}): Promise<SyncRunAccepted> {
  return request<SyncRunAccepted>(SYNC_JOB_RUN_PATH.replace("{jobUid}", encodeURIComponent(jobUid)), {
    method: "POST",
    ...(opts.idempotencyKey !== undefined ? { idempotencyKey: opts.idempotencyKey } : {}),
  });
}

/** POST /api/v1/sync/jobs/{jobUid}/pause — pause the task's SCHEDULE
 * (admin): future automatic triggers stop, in-flight runs are not
 * interrupted, manual runs stay available. */
export async function pauseSyncJob(jobUid: string): Promise<SyncJobSummary> {
  return request<SyncJobSummary>(SYNC_JOB_PAUSE_PATH.replace("{jobUid}", encodeURIComponent(jobUid)), {
    method: "POST",
  });
}

/** POST /api/v1/sync/jobs/{jobUid}/resume — reopen the scheduling gate
 * only (admin): no re-authorization of deletion propagation, no bypass of
 * risk states. */
export async function resumeSyncJob(jobUid: string): Promise<SyncJobSummary> {
  return request<SyncJobSummary>(SYNC_JOB_RESUME_PATH.replace("{jobUid}", encodeURIComponent(jobUid)), {
    method: "POST",
  });
}

/** GET /api/v1/sync/jobs/{jobUid}/runs?limit= — the task's recent run
 * history (session-gated read). */
export async function listSyncRuns(jobUid: string, limit?: number): Promise<SyncRunsListResult> {
  const qs = limit !== undefined ? `?limit=${encodeURIComponent(String(limit))}` : "";
  return request<SyncRunsListResult>(
    `${SYNC_JOB_RUNS_PATH.replace("{jobUid}", encodeURIComponent(jobUid))}${qs}`,
    { method: "GET" },
  );
}
