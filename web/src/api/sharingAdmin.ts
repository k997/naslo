/* Management writes require NAS Admin; impact and observation remain readable. */
import { request } from "./managerPlane.ts";

export const SHARING_FOLDERS_PATH = "/api/v1/sharing/folders";
export const SHARING_FOLDER_PATH = "/api/v1/sharing/folders/{uid}";
export const SHARING_BINDINGS_PATH = "/api/v1/sharing/folders/{uid}/bindings";
export const SHARING_BINDING_PATH = "/api/v1/sharing/folders/{uid}/bindings/{bindingUid}";
export const SHARING_CONFLICTS_PATH = "/api/v1/sharing/folders/{uid}/conflicts";
export const SHARING_INSTANCES_PATH = "/api/v1/sharing/instances";
export const SHARING_INSTANCE_IMPACT_PATH = "/api/v1/sharing/instances/{instanceUid}/impact";

/** One shared_folders row (field-for-field with api.SharingFolderView,
 * sharing.go:91-101). status is the domain vocabulary "Active" | "Deleted"
 * (tombstone). entityVersion is the optimistic-concurrency counter that
 * deleteFolder sends back via If-Match. protocolHidden/uiHidden are the TWO
 * INDEPENDENT hidden dimensions (qna/02 B10, 02-requirements §6 "协议层隐藏
 * 与 NAS UI 隐藏分开"): the protocol face consumes protocolHidden (the SMB
 * renderer resolves it to browseable=no), the product list consumes
 * uiHidden; neither derives from the other. */
export interface SharingFolder {
  uid: string;
  name: string;
  spaceUid: string;
  path: string;
  readOnly: boolean;
  protocolHidden: boolean;
  uiHidden: boolean;
  status: string;
  entityVersion: number;
  createdAt: string;
  updatedAt: string;
}

/** POST /api/v1/sharing/folders body (api.SharingFolderCreate — domain
 * FolderSpec mirror; NO uid field: the server mints it). The two hidden
 * dimensions ride their own booleans, both defaulting to false. */
export interface SharingFolderCreate {
  name: string;
  spaceUid: string;
  path: string;
  readOnly: boolean;
  protocolHidden: boolean;
  uiHidden: boolean;
}

/** PUT /api/v1/sharing/folders/{uid} body (api.SharingFolderUpdate — a
 * FULL replacement: name/path/readOnly AND the two hidden dimensions all
 * ride along, booleans omitted mean false; there is no partial-update
 * shape). NO spaceUid field: a share never migrates spaces — that is
 * stop-sharing + re-import. The hidden dimensions replace independently
 * (qna/02 B10): setting one never derives the other. */
export interface SharingFolderUpdate {
  name: string;
  path: string;
  readOnly: boolean;
  protocolHidden: boolean;
  uiHidden: boolean;
}

/** One share_bindings row (api.SharingBindingView, sharing.go:120-131).
 * protocol is the domain-normalized UPPERCASE token (SMB/NFS/WEBDAV…);
 * accessSemantics: NATIVE | POSIX_PORTABLE | WINDOWS_ACL; status:
 * Enabled | Disabled (a fact — toggled by the POST enable/disable verbs,
 * see toggleSharingBinding; a Disabled SMB share serves available=no while
 * its definition stays). entityVersion is the optimistic-concurrency
 * counter the toggle sends back via If-Match. */
export interface SharingBinding {
  uid: string;
  folderUid: string;
  protocol: string;
  shareName: string;
  accessSemantics: string;
  config?: unknown;
  status: string;
  entityVersion: number;
  createdAt: string;
  updatedAt: string;
}

/** POST bindings body (api.SharingBindingCreate). config is the verbatim
 * protocol-specific JSON object (server re-validates the object shape
 * strictly; omitted = unrecorded). */
export interface SharingBindingCreate {
  protocol: string;
  shareName: string;
  accessSemantics: string;
  config?: unknown;
}

/** One permission-semantics conflict warning (api.SharingConflictWarning —
 * the domain ConflictWarning mirror, wire labels verbatim). kind is fixed
 * PERMISSION_SEMANTICS_MISMATCH; detail names both protocols and semantics
 * — rendered verbatim (evidence, not prose). */
export interface SharingConflictWarning {
  folderUid: string;
  protocolA: string;
  protocolB: string;
  kind: string;
  detail: string;
}

/** One NFS nested-export warning (api.SharingNestedExportWarning, naslo-uwy6,
 * §5.2 "嵌套导出须提示权限范围和文件系统边界风险"). parentPath/childPath
 * are host-side normalized absolute paths (the detection is a path-ancestor
 * judgment over the export set); detail states both risks verbatim — the
 * parent export's clients reach the child directory through the parent path,
 * and cross-filesystem nesting changes the kernel boundary behavior. */
export interface SharingNestedExportWarning {
  parentPath: string;
  childPath: string;
  detail: string;
}

export interface SharingFoldersResponse {
  folders: SharingFolder[];
}

export interface SharingBindingsResponse {
  folderUid: string;
  bindings: SharingBinding[];
}

export interface SharingBindingCreatedResponse {
  binding: SharingBinding;
  warnings: SharingConflictWarning[];
  /** NFS nested-export warnings (naslo-uwy6); present only when the
   * assembly wires the NFS render face — omitted means "not assessed here",
   * an empty array means "assessed, nothing nested". */
  nestedExportWarnings?: SharingNestedExportWarning[];
}

export interface SharingConflictsResponse {
  folderUid: string;
  warnings: SharingConflictWarning[];
}

/** GET /api/v1/sharing/folders — Active folders only (tombstones stay out
 * of product lists by domain ruling; nil list arrives as []). */
export function listSharingFolders(): Promise<SharingFoldersResponse> {
  return request<SharingFoldersResponse>(SHARING_FOLDERS_PATH);
}

/** POST /api/v1/sharing/folders — create (= import an existing directory).
 * Admission refusals arrive typed (NOT_FOUND space / DEPENDENCY_BLOCKED
 * overlap / ALREADY_EXISTS name) and pass through verbatim. */
export function createSharingFolder(body: SharingFolderCreate): Promise<SharingFolder> {
  return request<SharingFolder>(SHARING_FOLDERS_PATH, { method: "POST", jsonBody: body });
}

/** GET /api/v1/sharing/folders/{uid} — one folder; tombstones readable. */
export function getSharingFolder(uid: string): Promise<SharingFolder> {
  return request<SharingFolder>(SHARING_FOLDER_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/** DELETE /api/v1/sharing/folders/{uid} — stop sharing (Active → Deleted
 * tombstone CAS). ifMatchEntityVersion is the caller's read entityVersion,
 * sent VERBATIM as If-Match. The same-transaction binding removal and the
 * name reservation are server facts; the response is just {uid}. */
export function deleteSharingFolder(
  uid: string,
  ifMatchEntityVersion: number,
): Promise<{ uid: string }> {
  return request<{ uid: string }>(
    SHARING_FOLDER_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "DELETE", ifMatch: String(ifMatchEntityVersion) },
  );
}

/** GET /api/v1/sharing/folders/{uid}/bindings — Enabled AND Disabled both
 * listed (status is a fact, not a filter). */
export function listSharingBindings(uid: string): Promise<SharingBindingsResponse> {
  return request<SharingBindingsResponse>(
    SHARING_BINDINGS_PATH.replace("{uid}", encodeURIComponent(uid)),
  );
}

/** POST /api/v1/sharing/folders/{uid}/bindings — attach one protocol
 * binding. The response ALWAYS carries the folder's current conflict
 * warning set (domain CreateBinding contract; empty set is []). */
export function createSharingBinding(
  uid: string,
  body: SharingBindingCreate,
): Promise<SharingBindingCreatedResponse> {
  return request<SharingBindingCreatedResponse>(
    SHARING_BINDINGS_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "POST", jsonBody: body },
  );
}

/** GET /api/v1/sharing/folders/{uid}/conflicts — derived data, recomputed
 * from binding rows on every read; empty set is []. */
export function listSharingConflicts(uid: string): Promise<SharingConflictsResponse> {
  return request<SharingConflictsResponse>(
    SHARING_CONFLICTS_PATH.replace("{uid}", encodeURIComponent(uid)),
  );
}

/** POST .../bindings/{bindingUid}/enable | /disable — the binding toggle
 * (naslo-lzw, §5.2「绑定启停」). enable picks the arm (the two verbs pin
 * one target state each); ifMatchEntityVersion is the caller's READ
 * binding entityVersion, sent VERBATIM as If-Match (missing/non-integer →
 * 428; stale → 409 RESOURCE_VERSION_CONFLICT; unknown/cross-folder
 * bindingUid → 404 NOT_FOUND). NO request body. The 200 response is the
 * post-toggle row READ BACK — same-target-state resubmission converges
 * idempotently at 200 (version unmoved), never a 201.
 *
 * The Apply half is three-state typed and the caller owes each state its
 * own discipline (§4.3 / T6):
 *  - 409 RESOURCE_VERSION_CONFLICT with "changed outside this submission"
 *    details: the managed config drifted off the caller's ExpectedDigest
 *    baseline — the write was refused zero-touch; RE-OBSERVE (re-read) and
 *    resubmit on the current generation, never blind-retry;
 *  - 409 DEPENDENCY_BLOCKED: the domain fact is ALREADY STORED (the toggle
 *    never rolls back) while the protocol face confirmed it did not follow
 *    — the DOUBLE fact: the re-read row is the authority, the refusal
 *    carries the provider's cause; resolve the cause and re-submit;
 *  - 503 OPERATION_UNCERTAIN: the Apply outcome is unobservable —
 *    re-observe only, never replay the submission. */
export function toggleSharingBinding(
  uid: string,
  bindingUid: string,
  enable: boolean,
  ifMatchEntityVersion: number,
): Promise<SharingBinding> {
  const base = SHARING_BINDING_PATH
    .replace("{uid}", encodeURIComponent(uid))
    .replace("{bindingUid}", encodeURIComponent(bindingUid));
  return request<SharingBinding>(base + (enable ? "/enable" : "/disable"), {
    method: "POST",
    ifMatch: String(ifMatchEntityVersion),
  });
}

/** One per-instance disposition word row of the last-binding receipt
 * (api.SharingInstanceDispositionItem, sharing.go — field-for-field).
 * disposition is the provider's word for what happened to THIS instance's
 * protocol leg when the protocol's last binding went away; rendered
 * verbatim (evidence, not prose). detail is omitempty on the wire. */
export interface SharingInstanceDisposition {
  instanceUid: string;
  provider: string;
  creation: string;
  disposition: string;
  detail?: string;
}

/** The last-binding half of the delete receipt
 * (api.SharingLastBindingDispositionView). Carried ONLY when the deleted
 * binding was its protocol's last — omitted means other bindings of the
 * protocol remain and no instance disposition was assessed; an empty
 * instances array is the honest "this assembly registers no instance face
 * for the protocol". */
export interface SharingLastBindingDisposition {
  protocol: string;
  providerKind?: string;
  instances: SharingInstanceDisposition[];
  detail?: string;
}

/** The protocol-leg drain receipt (api.SharingDrainView). state is the
 * THREE-STATE outcome word — drained | still-connected | unknown — and
 * unknown is NOT a success and is never blind-retried; detail carries the
 * scope and cause (mandatory reading when state=unknown). */
export interface SharingDrain {
  state: string;
  share: string;
  detail?: string;
}

/** 200 answer of the binding delete verb (api.SharingBindingDeleteView,
 * sharing.go:131-141 — the removal receipt: the NAS-side row-removal fact
 * plus the protocol leg's three-state drain outcome). */
export interface SharingBindingDeleteResult {
  bindingUid: string;
  folderUid: string;
  drain: SharingDrain;
  lastBindingDisposition?: SharingLastBindingDisposition;
}

/** DELETE /api/v1/sharing/folders/{uid}/bindings/{bindingUid} (sharing.go
 * handleBindingDelete, naslo-allv) — remove the binding row, 先断后删: the
 * protocol leg is drained (revocation terminated) before the row goes.
 * ifMatchEntityVersion is the caller's READ binding entityVersion, sent
 * VERBATIM as If-Match (missing/non-integer → 428; stale → 409
 * RESOURCE_VERSION_CONFLICT carrying the current version; unknown/
 * cross-folder bindingUid → 404 NOT_FOUND). NO request body. The 200
 * response is the DELETE RECEIPT — the drain words on it are evidence the
 * caller owes the operator (§4.3 three-state discipline), never a success
 * gloss to swallow: drain.state=unknown is not a success and is never
 * retried blindly. */
export function deleteSharingBinding(
  uid: string,
  bindingUid: string,
  ifMatchEntityVersion: number,
): Promise<SharingBindingDeleteResult> {
  const base = SHARING_BINDING_PATH
    .replace("{uid}", encodeURIComponent(uid))
    .replace("{bindingUid}", encodeURIComponent(bindingUid));
  return request<SharingBindingDeleteResult>(base, {
    method: "DELETE",
    ifMatch: String(ifMatchEntityVersion),
  });
}

/** PUT /api/v1/sharing/folders/{uid} — update (FULL replacement of
 * name/path/readOnly). ifMatchEntityVersion is the caller's read
 * entityVersion, sent VERBATIM as If-Match (the same gate as delete:
 * missing → 428; stale → 409 RESOURCE_VERSION_CONFLICT carrying the
 * current version; tombstone → 409 DEPENDENCY_BLOCKED; overlap / name
 * clash → the domain's typed refusal). The response is the UPDATED
 * projection — its entityVersion is the next round's gate. */
export function updateSharingFolder(
  uid: string,
  ifMatchEntityVersion: number,
  body: SharingFolderUpdate,
): Promise<SharingFolder> {
  return request<SharingFolder>(
    SHARING_FOLDER_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "PUT", ifMatch: String(ifMatchEntityVersion), jsonBody: body },
  );
}

/* Management writes require NAS Admin; impact and observation remain readable. */
export const INSTANCE_ACTIONS = ["config.apply", "users.write", "process.start", "process.stop"] as const;
export type InstanceAction = (typeof INSTANCE_ACTIONS)[number];

/* Management writes require NAS Admin; impact and observation remain readable. */
export interface SharingInstanceImpact {
  instanceUid: string;
  provider: string;
  action: InstanceAction;
  affected: string[];
  reason?: string;
}

/* Management writes require NAS Admin; impact and observation remain readable. */
/** GET /api/v1/sharing/instances/{uid}/impact?action=… — the pre-check.
 * The action rides the query VERBATIM (closed vocabulary select upstream);
 * unknown instance → typed 404 NOT_FOUND (existence is single-point in the
 * registry), unknown action → typed 422. */
export function getSharingInstanceImpact(
  instanceUid: string,
  action: InstanceAction,
): Promise<SharingInstanceImpact> {
  const qs = `?action=${encodeURIComponent(action)}`;
  return request<SharingInstanceImpact>(
    SHARING_INSTANCE_IMPACT_PATH.replace("{instanceUid}", encodeURIComponent(instanceUid)) + qs,
  );
}

/* Management writes require NAS Admin; impact and observation remain readable. */

/** One provider_instances registration row (api.SharingInstanceListView,
 * sharing_instances.go — field-for-field). Instances are rows THIS NAS
 * minted at assembly time, not facts to be discovered (naslo-6gtip: the
 * "no product instance list" ruling is overturned); external/unregistered
 * instances are never listed and none are discovered. identityState is the
 * registry's Confirmed | Disputed two-state fact — a Disputed row appears
 * WITH its state word (management writes are domain-gated); it is not a
 * filter. creationMarker is the NAS-created persistent marker (empty for
 * External). */
export interface SharingInstanceListView {
  instanceUid: string;
  provider: string;
  creation: string;
  identityState: string;
  creationMarker: string;
  createdAt: string;
  updatedAt: string;
}

export interface SharingInstancesResponse {
  instances: SharingInstanceListView[];
}

/** GET /api/v1/sharing/instances — the registered instance rows of THIS
 * NAS, deterministic order (provider × uid byte order, pinned by the
 * registry query). Admin-gated (registration rows are this NAS's
 * infrastructure topology — the externalrepo read-gate precedent,
 * naslo-5exs); an empty registry answers [] (a fact, not null). */
export function listSharingInstances(): Promise<SharingInstancesResponse> {
  return request<SharingInstancesResponse>(SHARING_INSTANCES_PATH);
}

/* --- protocol-facing presentation helpers (naslo-mu545 实例内部化:
 *   the binding names the PROTOCOL only — a binding create has no
 *   instance field on the wire, so the instance a provider row happens to
 *   carry is never a product choice and never renders) ---------------- */

/** Provider word → the folder-binding protocol token(s) its face consumes.
 * Evidence: internal/managercore/sharingwiring_smb.go (SMB),
 * sharingwiring.go (NFS), sharingwiring_webdav.go (WEBDAV),
 * sharingwiring_ftpsftp.go (SFTP and FTP — one sftpgo backend serves both
 * tokens). Providers without a folder-binding face (gerbera, s3gateway)
 * consume no share_bindings and never appear in a folder's protocol face. */
export const PROVIDER_PROTOCOLS: Record<string, readonly string[]> = {
  smb: ["SMB"],
  nfs: ["NFS"],
  webdav: ["WEBDAV"],
  sftpgo: ["SFTP", "FTP"],
};

/** One pickable protocol option: the protocol token IS the binding's wire
 * value and the only operator-facing text. No instance field: creating a
 * binding never selects an instance (SharingBindingCreate has none). */
export interface ProtocolOption {
  protocol: string;
}

/** The protocol options a folder binding may name: the deduplicated
 * tokens of the registered file-sharing backends (a protocol appears
 * once even when several backends serve it — the binding names the
 * protocol, not the backend). Order follows the registry's deterministic
 * provider order. */
export function protocolOptionsOf(instances: SharingInstanceListView[]): ProtocolOption[] {
  const seen = new Set<string>();
  const options: ProtocolOption[] = [];
  for (const row of instances) {
    for (const token of PROVIDER_PROTOCOLS[row.provider] ?? []) {
      if (seen.has(token)) continue;
      seen.add(token);
      options.push({ protocol: token });
    }
  }
  return options;
}
