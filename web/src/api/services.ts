/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
import { request } from "./managerPlane.ts";

/** One state word (nativesvc.go NativeServiceStateWord): the systemd
 * word verbatim (active/inactive/failed… or "" when no word was read),
 * known = a word fact was observed, notFound = the unit is not loaded,
 * detail = the honest reason when the channel could not answer. */
export interface NativeServiceStateWord {
  word: string;
  known: boolean;
  notFound?: boolean;
  detail?: string;
}

/** GET /api/v1/services (internal/api/nativesvc.go route literal). */
export const SERVICES_PATH = "/api/v1/services";

/** One registered native service (field-for-field with
 * api.NativeServiceView, nativesvc.go:73-82). identityState is the
 * domain's identity verdict word; disputeReason is omitempty — present
 * only when the identity is disputed, rendered verbatim when there. */
export interface NativeService {
  uid: string;
  unit: string;
  binary?: string;
  identityState: string;
  disputeReason?: string;
  creation: string;
  /** Live observations (naslo-jaq): undefined = not observed this round
   * (channel absent / per-service read failed — the list still carries
   * the registry row). */
  active?: NativeServiceStateWord;
  enabled?: NativeServiceStateWord;
  createdAt: string;
  updatedAt: string;
}

/** GET /api/v1/services — the registry rows; nil arrives as []. */
export function listNativeServices(): Promise<NativeService[]> {
  return request<NativeService[]>(SERVICES_PATH);
}

/* --- verb face (naslo-mn89; nativesvc.go Handler) ------------------------- */

/** GET /api/v1/services/{uid} (nativesvc.go route literal). */
export const SERVICE_PATH = "/api/v1/services/{uid}";

/** The closed impact-action vocabulary (openapi NativeServiceImpact.
 * action enum): native services have NO config.apply/users.write face —
 * the vocabulary stops at the two process verbs, rendered verbatim. */
export const NATIVE_SERVICE_ACTIONS = ["process.start", "process.stop"] as const;
export type NativeServiceAction = (typeof NATIVE_SERVICE_ACTIONS)[number];

/** GET /api/v1/services/{uid} — the two independent word axes
 * (api.NativeServiceStateView): is-active and is-enabled stay separate,
 * never folded into one product state. */
export interface NativeServiceState {
  uid: string;
  unit: string;
  active: NativeServiceStateWord;
  enabled: NativeServiceStateWord;
}

/** POST/GET start|stop receipt (api.NativeServiceControlView): the
 * THREE-STATE settlement (Succeeded/Failed/Unknown — the is-active
 * re-observation is the evidence, not the helper leg's exit 0);
 * activeWord/activeKnown carry that read-back verbatim. */
export interface NativeServiceControl {
  uid: string;
  unit: string;
  verb: string;
  state: string;
  activeWord: string;
  activeKnown: boolean;
  detail?: string;
}

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
export interface NativeServiceImpact {
  instanceUid: string;
  provider: string;
  action: NativeServiceAction;
  affected: string[];
  reason?: string;
}

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */

/** DELETE /api/v1/services/{uid} receipt (api.NativeServiceRetireView):
 * the stop-management facts. The host unit is NOT stopped or rewritten —
 * stopping management is not destruction. */
export interface NativeServiceRetire {
  uid: string;
  unit: string;
  rowExisted: boolean;
  recordRemoved: boolean;
}

/** POST /api/v1/services body (api.NativeServiceRegisterRequest): unit
 * required (service-type unit name; the word-shape gate is single-point
 * in the domain/helper), binary optional — importing an existing service
 * invents no data. Registration grants NOTHING (§4.1). */
export interface NativeServiceRegisterRequest {
  unit: string;
  binary?: string;
}

/** POST /api/v1/services — register one existing host service (admin
 * gate: typed 403 PERMISSION_DENIED verbatim for non-admins). "Already
 * there" is pinned by the domain's is-enabled observation: a unit not on
 * the host answers typed 404, an absent observation channel answers
 * typed DEPENDENCY_BLOCKED. */
export function registerNativeService(unit: string, binary?: string): Promise<NativeService> {
  const body: NativeServiceRegisterRequest =
    binary === undefined ? { unit } : { unit, binary };
  return request<NativeService>(SERVICES_PATH, { method: "POST", jsonBody: body });
}

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
export function getNativeServiceState(uid: string): Promise<NativeServiceState> {
  return request<NativeServiceState>(SERVICE_PATH.replace("{uid}", encodeURIComponent(uid)));
}

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
export function startNativeService(uid: string): Promise<NativeServiceControl> {
  return request<NativeServiceControl>(
    SERVICE_PATH.replace("{uid}", encodeURIComponent(uid)) + "/start",
    { method: "POST" },
  );
}

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
export function stopNativeService(uid: string): Promise<NativeServiceControl> {
  return request<NativeServiceControl>(
    SERVICE_PATH.replace("{uid}", encodeURIComponent(uid)) + "/stop",
    { method: "POST" },
  );
}

/** GET /api/v1/services/{uid}/impact?action=… — the §4.1 pre-check (no
 * side effects). The action rides the query VERBATIM (closed vocabulary
 * select upstream); an out-of-vocabulary action answers typed 422. */
export function getNativeServiceImpact(
  uid: string,
  action: NativeServiceAction,
): Promise<NativeServiceImpact> {
  const qs = `?action=${encodeURIComponent(action)}`;
  return request<NativeServiceImpact>(
    SERVICE_PATH.replace("{uid}", encodeURIComponent(uid)) + "/impact" + qs,
  );
}

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */

/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
export function retireNativeService(uid: string): Promise<NativeServiceRetire> {
  return request<NativeServiceRetire>(SERVICE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "DELETE",
  });
}
