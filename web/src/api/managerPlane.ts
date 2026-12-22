/*
 * Manager-plane API transport (naslo-rpjx Phase 3, split/content-core).
 *
 * The single Web build serves every deployment form, and the manager
 * APIs live at a DIFFERENT URL per form:
 *
 *   - contentd + nas-manager (two processes): the Core proxies
 *     /api/v1/manager/{rest} → the Manager's native /api/v1/{rest}
 *     (internal/contentcore/managerproxy.go; session + admin-role gates
 *     and X-Naslo-* header hygiene live in that proxy);
 *   - contentd alone: the prefix is not mounted — the typed 404 envelope
 *     IS the honest answer (the manager UI never loads, so nothing calls).
 *
 * The transitional unified product (nasd, an in-process prefix alias)
 * was retired on naslo-mht4; these two forms are the whole space.
 *
 * Manager-plane api modules therefore import request/requestRaw FROM HERE
 * instead of client.ts: the wire path is rewritten at the single choke
 * point (modules keep their native /api/v1/... literals — the wire-pin
 * tests assert the managerPlane-mapped URL). The prefix sits under /api
 * on purpose: the session cookie's Path=/api (internal/api/setup.go)
 * means any prefix outside /api would leave the browser's manager-plane
 * requests without credentials — see the proxy file header for the full
 * adjudication.
 *
 * Modules that stay on the CORE transport (client.ts) are those the
 * content core itself serves in every deployment: status/build/host/
 * setup, identity/accounts, files/sync/protection/media/photos, and the
 * integrated instance faces. Flipping a module is a DEPLOYMENT-PLANE
 * decision, not a file-location one — see managerApps.ts consumers.
 *
 * Every manager-plane module therefore exists at ONLY the
 * /api/v1/manager/* URL on the wire — there is no second
 * (native-prefix) entrance anywhere in the deployment forms.
 */
import {
  isApiError,
  request as coreRequest,
  requestRaw as coreRequestRaw,
  type RequestOptions,
} from "./client.ts";

/** The mounted manager prefix (managerproxy.go managerProxyPathPrefix);
 * since naslo-mht4 it is the ONLY point the manager plane exists at on
 * the wire — there is no native-prefix second entrance. */
export const MANAGER_API_PREFIX = "/api/v1/manager";

/** Maps a native /api/v1/... path onto the manager-plane prefix.
 * Non-/api/v1 paths pass through verbatim (defensive: a module literal
 * that drifts off the vocabulary stays visible in tests instead of
 * silently mangling). */
export function managerPath(path: string): string {
  if (path === "/api/v1") return MANAGER_API_PREFIX;
  if (path.startsWith("/api/v1/")) return `${MANAGER_API_PREFIX}${path.slice("/api/v1".length)}`;
  return path;
}

/** The single JSON entry point of the manager plane (client.ts request
 * over the mapped path). */
export function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  return coreRequest<T>(managerPath(path), opts);
}

/** requestRaw over the mapped path (byte streams of the manager plane). */
export function requestRaw(path: string, opts: RequestOptions = {}): Promise<Response> {
  return coreRequestRaw(managerPath(path), opts);
}

/** True when a manager-plane protocol surface is NOT wired in this
 * deployment.
 *
 * The evidence is narrow on purpose: HTTP 404 whose body was not a naslo
 * error envelope at all (`ApiError.unenveloped`). That is the Go mux
 * falling through — no route was ever registered for the path (the
 * default plain-text "404 page not found", or a deployment whose
 * catch-all differs). It is a DIFFERENT fact from a typed NOT_FOUND
 * envelope: there a mounted face DID answer and said "no such instance"
 * — the surface exists, the UID does not. Folding the two together would
 * turn a wrong UID into a capability claim, so this predicate only
 * accepts the unenveloped 404 and every other failure keeps its existing
 * refusal rendering. */
export function isSurfaceAbsent(e: unknown): boolean {
  return isApiError(e) && e.status === 404 && e.unenveloped;
}
