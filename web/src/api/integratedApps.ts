/*
 * Integrated-apps nine-state error vocabulary (issue naslo-6xx.10).
 *
 * Contract source: docs/integrated-apps/README.md §9 (lines 223-239).
 * Naslo normalizes upstream errors into NINE named states, and the same
 * section pins the presentation discipline verbatim (line 239):
 *
 *   不得把所有上游 4xx/5xx 统一成“操作失败”。UI 应保留可行动的原因和恢复入口。
 *
 * Wire shape (pinned against internal/integrations/* and
 * internal/api/media_test.go:583 / photos_test.go:701): every refusal is
 * the shared {"error":{"code","message","details"}} envelope (client.ts
 * decodes it into ApiError.wire.details) and the nine-state word rides
 *   - details.mediaError   (media product), or
 *   - details.photosError  (photos product).
 * The word set is CLOSED — a value outside it is wire drift, not a state
 * this client may interpret (it falls back to the generic verbatim path).
 *
 * Expected errs wire code per state — the lockstep mirror of the Go
 * table, same discipline as ApiErrorCode/ERROR_STATUS in client.ts (the
 * test pins it; the parser does NOT enforce it: the server owns the
 * code/state pairing and both facts render verbatim):
 *
 *   DEPENDENCY_BLOCKED  → backend_unavailable, backend_auth_invalid,
 *                         backend_contract_mismatch, configuration_drift
 *   NOT_FOUND           → mapping_missing, library_unavailable,
 *                         resource_expired
 *   PERMISSION_DENIED   → permission_denied
 *   OPERATION_UNCERTAIN → operation_uncertain
 */
import type { ApiErrorCode } from "./client.ts";
import { isApiError } from "./client.ts";

/** The closed nine-state vocabulary (README §9 table, in table order). */
export const INTEGRATED_APP_STATES = [
  "backend_unavailable",
  "backend_auth_invalid",
  "mapping_missing",
  "permission_denied",
  "library_unavailable",
  "backend_contract_mismatch",
  "operation_uncertain",
  "resource_expired",
  "configuration_drift",
] as const;

/** One nine-state word. */
export type IntegratedAppState = (typeof INTEGRATED_APP_STATES)[number];

/** The two products that carry the word in their own details key. */
export type IntegratedAppProduct = "media" | "photos";

/** Product → the details key the nine-state word rides (envelope contract,
 * internal/api/media_test.go:583 / photos_test.go:701). */
export const INTEGRATED_APP_DETAIL_KEYS: Record<IntegratedAppProduct, "mediaError" | "photosError"> = {
  media: "mediaError",
  photos: "photosError",
};

/** Expected errs wire code per state (lockstep mirror — see header). */
export const INTEGRATED_APP_STATE_CODES: Record<IntegratedAppState, ApiErrorCode> = {
  backend_unavailable: "DEPENDENCY_BLOCKED",
  backend_auth_invalid: "DEPENDENCY_BLOCKED",
  mapping_missing: "NOT_FOUND",
  permission_denied: "PERMISSION_DENIED",
  library_unavailable: "NOT_FOUND",
  backend_contract_mismatch: "DEPENDENCY_BLOCKED",
  operation_uncertain: "OPERATION_UNCERTAIN",
  resource_expired: "NOT_FOUND",
  configuration_drift: "DEPENDENCY_BLOCKED",
};

/** Reads the nine-state word out of one decoded envelope's details. The
 * key is product-specific (mediaError/photosError); ONLY the nine known
 * words count — anything else (missing key, unknown word) is `null` and
 * the caller MUST take its generic verbatim path instead of inventing an
 * interpretation (UIP; README §9 line 239). */
export function integratedAppStateFromDetails(
  product: IntegratedAppProduct,
  details: Record<string, string> | undefined,
): IntegratedAppState | null {
  if (details === undefined) return null;
  const raw = details[INTEGRATED_APP_DETAIL_KEYS[product]];
  if (typeof raw !== "string") return null;
  return (INTEGRATED_APP_STATES as readonly string[]).includes(raw)
    ? (raw as IntegratedAppState)
    : null;
}

/** Reads the nine-state word from a caught error: an ApiError carries the
 * decoded envelope (wire.details); anything else has no state word. */
export function integratedAppStateOf(
  product: IntegratedAppProduct,
  err: unknown,
): IntegratedAppState | null {
  if (!isApiError(err)) return null;
  return integratedAppStateFromDetails(product, err.wire.details);
}
