/*
 * DLNA(Gerbera) plane client (naslo-mn89) over
 * internal/api/sharing_gerbera.go — that Go file is the single source of
 * truth; the wire-pin tests (gerbera.test.ts) go red by construction if
 * either side drifts.
 *
 * Routes (sharing_gerbera.go Handler; openapi.yaml:3006-3078):
 *
 *   GET  /api/v1/sharing/gerbera/instances/{instanceUid}/observation
 *   PUT  /api/v1/sharing/gerbera/instances/{instanceUid}/plan
 *   POST /api/v1/sharing/gerbera/instances/{instanceUid}/deploy
 *   POST /api/v1/sharing/gerbera/instances/{instanceUid}/stop
 *
 * Honesty contract carried verbatim from the Go face:
 *  - the observation keeps every axis INDEPENDENT (face / plan+config
 *    files L2 / rendered bytes L3 / container / port occupancy);
 *    availability is a one-shot fold that never rewrites an axis.
 *    planPersisted=false (before the first landing) = axes ABSENT with a
 *    detail line — the face does not invent observations;
 *  - DLNA is an ANONYMOUS LAN face: there is no per-subject
 *    credential/ACL vocabulary at all — authorization lives only in the
 *    boundary of the content-source set (undeclared content does not
 *    exist on the protocol face). No per-user fields are invented here;
 *  - the plan request references content sources by SHARED FOLDER UID
 *    (§3.2 the path is only an access location): the host path is
 *    resolved by the assembly at submit time and lands in the confirmed
 *    baseline — it NEVER rides the submission face, and neither does any
 *    mount flag (read-only holds by construction);
 *  - the plan apply is the ExpectedDigest-baseline seam (expected =
 *    the caller's last read-back plan digest, "" = first landing); drift
 *    answers typed 409 RESOURCE_VERSION_CONFLICT zero-touch;
 *  - the plan receipt's restartPending is ALWAYS true (the backend has
 *    no config hot reload, pinned by measurement): a running container
 *    keeps serving the old generation until deploy rebuilds it;
 *  - deploy settles at MOST at "container running + face served on the
 *    declared port" (state deployed/unknown; docker's exit 0 and the
 *    container object existing are NOT settlement evidence — unknown
 *    means re-observe, NEVER a blind re-issue);
 *  - stop removes the container (idempotent absence; settlement = the
 *    post-removal state read-back) and touches ONLY the container — the
 *    plan/config files stay (stopping management is not destruction);
 *  - docker absent / engine identified as podman → the LIFECYCLE verbs
 *    answer typed refusals (honest absence) while the OBSERVATION face
 *    keeps serving; declared TCP port occupied by a foreign holder →
 *    typed 409 RESOURCE_CONFLICT (libupnp silently drifts its port when
 *    blocked — pinned verbatim).
 */
import { request } from "./managerPlane.ts";

/** The instance-scoped route stem (sharing_gerbera.go Handler). */
export const GERBERA_INSTANCE_PATH = "/api/v1/sharing/gerbera/instances/{instanceUid}";

/** One face-axis probe (api.GerberaFaceProbeView): the description.xml on
 * the declared port; an identity mismatch = the port is speaking for
 * another instance — a proven negative. */
export interface GerberaFaceProbeView {
  outcome: string;
  detail?: string;
  observedFriendlyName?: string;
  observedUDN?: string;
}

/** One container-axis fact (api.GerberaContainerView): present=false is
 * the not-deployed/removed FACT, an absence is not an error. */
export interface GerberaContainerView {
  present: boolean;
  running: boolean;
  status?: string;
  detail?: string;
}

/** One occupancy-axis fact (api.GerberaOccupancyView): UDP 1900 occupancy
 * is an OBSERVATION FACT, not a conflict — cooperative cohabitants are
 * legal and indistinguishable; settlement belongs to the face probe. */
export interface GerberaOccupancyView {
  udpOccupied: boolean;
  udpHolders?: string[];
  tcpOccupied: boolean;
  tcpHolders?: string[];
  unreadableRows?: number;
}

/** One structure axis (api.GerberaL2View): Valid/Invalid/Unknown. */
export interface GerberaL2View {
  outcome: string;
  detail?: string;
}

/** One byte-identity axis (api.GerberaL3View): Match/Drift/Unknown. */
export interface GerberaL3View {
  outcome: string;
  diagnosis?: string;
  expectedDigest?: string;
  observedDigest?: string;
}

/** GET observation (api.GerberaObservationView, field-for-field). */
export interface GerberaObservationView {
  instanceUid: string;
  planPersisted: boolean;
  planDigest?: string;
  availability?: string;
  face?: GerberaFaceProbeView;
  plan?: GerberaL2View;
  config?: GerberaL2View;
  renderedPlan?: GerberaL3View;
  renderedConfig?: GerberaL3View;
  container?: GerberaContainerView;
  occupancy?: GerberaOccupancyView;
  detail?: string;
}

/** One content-source declaration (api.GerberaSourceSpec): the Shared
 * Folder is referenced by its stable product identity; name is the
 * in-container mount segment (conservative alphabet, out-of-shape → 422). */
export interface GerberaSourceSpec {
  folderUid: string;
  name: string;
}

/** PUT plan body (api.GerberaPlanRequest): serving-face safety fields +
 * the content-source authorization set + the digest-pinned image (a
 * floating tag is a supply-chain lie, typed refusal). NO host paths, NO
 * mount flags — assembly facts, never submission fields. */
export interface GerberaPlanRequest {
  expectedPlanDigest: string;
  friendlyName: string;
  port: number;
  ip?: string;
  image: string;
  sources: GerberaSourceSpec[];
}

/** PUT plan receipt (api.GerberaPlanReceiptView): state applied/unknown
 * (file-face verdict); planDigest is the post-write read-back (the
 * caller's NEXT baseline; a failed read stays honestly absent);
 * restartPending is ALWAYS true — see the header. */
export interface GerberaPlanReceiptView {
  state: string;
  planDigest?: string;
  configDigest?: string;
  restartPending: boolean;
  detail?: string;
  observation?: GerberaObservationView;
}

/** POST deploy/stop receipt (api.GerberaDeployReceiptView): deploy's
 * state lands deployed/unknown; stop answers the post-removal container
 * state (absent = done). */
export interface GerberaDeployReceiptView {
  state: string;
  container?: GerberaContainerView;
  face?: GerberaFaceProbeView;
  occupancy?: GerberaOccupancyView;
  detail?: string;
}

function gerberaPath(instanceUid: string, suffix: string): string {
  return `${GERBERA_INSTANCE_PATH.replace("{instanceUid}", encodeURIComponent(instanceUid))}${suffix}`;
}

/** GET .../observation — the full observation (unknown instance → typed
 * 404 pass-through). */
export function getGerberaObservation(instanceUid: string): Promise<GerberaObservationView> {
  return request<GerberaObservationView>(gerberaPath(instanceUid, "/observation"));
}

/** PUT .../plan — submit the next serving generation (baseline seam;
 * authorization and identity gates sit at the Provider seam BEFORE any
 * host touch). The receipt carries the post-write digest to use as the
 * next expectedPlanDigest. */
export function applyGerberaPlan(
  instanceUid: string,
  body: GerberaPlanRequest,
): Promise<GerberaPlanReceiptView> {
  return request<GerberaPlanReceiptView>(gerberaPath(instanceUid, "/plan"), {
    method: "PUT",
    jsonBody: body,
  });
}

/** POST .../deploy — deploy/rebuild the container (engine dialect gate →
 * Process; unknown state means re-observe, never a blind re-issue. */
export function deployGerbera(instanceUid: string): Promise<GerberaDeployReceiptView> {
  return request<GerberaDeployReceiptView>(gerberaPath(instanceUid, "/deploy"), {
    method: "POST",
  });
}

/** POST .../stop — remove the container (idempotent absence; the
 * plan/config files are NOT touched: stopping management is not
 * destruction). */
export function stopGerbera(instanceUid: string): Promise<GerberaDeployReceiptView> {
  return request<GerberaDeployReceiptView>(gerberaPath(instanceUid, "/stop"), {
    method: "POST",
  });
}
