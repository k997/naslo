/*
 * Photos nine-state failure presentation (issue naslo-6xx.10).
 *
 * Discipline (docs/integrated-apps/README.md §9 line 239, verbatim):
 * 不得把所有上游 4xx/5xx 统一成“操作失败”。UI 应保留可行动的原因和恢复入口。
 *
 * Each product owns its state table and recovery routes. Both use the
 * shared errorBox refusal shell, with product-specific reason and action
 * slots.
 *
 * Every in-place refusal surface routes through photosFailureOrRefusal():
 * an error carrying a nine-state word (details.photosError,
 * api/integratedApps.ts) uses that state's reason and recovery entry;
 * otherwise the shared mapped lead and folded raw details are shown. An
 * unknown state word remains visible in those raw details (无吞态).
 *
 * State → recovery entry (README §9 meanings):
 *   backend_unavailable        → 重试
 *   operation_uncertain        → show the recovery action only when the
 *                                caller has a real result-observation route;
 *                                otherwise keep the warning without a button
 *   resource_expired           → 重试 (reopen/refresh)
 *   library_unavailable        → in-app Libraries view (check the binding)
 *   mapping_missing            → 建立后端连接 (administration surface)
 *   permission_denied          → text only (contact the administrator)
 *   backend_auth_invalid       → text only — NO retry. The supply layer has
 *                                already attempted one idempotent rebind
 *                                (naslo-ecpcn ④: upstream 401 on a live
 *                                binding triggers EstablishSession + one
 *                                retry), so a residual word means the stored
 *                                login material itself is dead — only an
 *                                administrator can re-take over.
 *   backend_contract_mismatch  → text only (upgrade/wait)
 *   configuration_drift        → text only (re-verify the backend config)
 */
import { t, type CatalogKey } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { isApiError } from "../../api/client.ts";
import { photosErrorCode, photosErrorMessage } from "../../api/photos.ts";
import {
  integratedAppStateOf,
  INTEGRATED_APP_STATES,
  type IntegratedAppState,
} from "../../api/integratedApps.ts";

/** The photos product's nine-state word set (same closed vocabulary). */
export type PhotosAppState = IntegratedAppState;

/** The nine states as a typed list (exhaustiveness guard for the tables). */
export const PHOTOS_APP_STATES: readonly PhotosAppState[] = INTEGRATED_APP_STATES;

/** What a Photos surface offers so a failure can be recovered from.
 * `retry` is always available; the two navigation entries are optional —
 * a state whose entry is absent renders its guidance TEXT only (never a
 * dead button). */
export interface PhotosFailureRecovery {
  /** Re-runs the failed read (or re-opens the asset). */
  retry: () => void;
  /** Explicit read-only observation that can resolve operation_uncertain.
   * If absent, the warning has no recovery button; retry is never used. */
  reobserve?: () => void;
  /** Opens the in-app Libraries view (check the library binding). */
  openLibraries?: () => void;
  /** Opens the NAS administration surface. */
  openSettings?: () => void;
}

/** One parsed photos failure: the nine-state word plus the server's
 * verbatim code+message. */
export interface PhotosFailure {
  state: PhotosAppState;
  code: string;
  message: string;
}

/** Parses a caught error into a PhotosFailure, or null when the envelope
 * carries no nine-state word (caller takes the generic verbatim path). */
export function photosFailureOf(err: unknown): PhotosFailure | null {
  const state = integratedAppStateOf("photos", err);
  if (state === null) return null;
  return { state, code: photosErrorCode(err), message: photosErrorMessage(err) };
}

type RecoveryKind = "retry" | "openLibraries" | "openSettings";

/** State → recovery entry. `null` = guidance text only (no honest
 * in-app control exists for that state). */
const RECOVERY_BY_STATE: Record<PhotosAppState, RecoveryKind | null> = {
  backend_unavailable: "retry",
  backend_auth_invalid: null,
  mapping_missing: "openSettings",
  permission_denied: null,
  library_unavailable: "openLibraries",
  backend_contract_mismatch: null,
  operation_uncertain: "retry",
  resource_expired: "retry",
  configuration_drift: null,
};

/** Recovery entry → button copy (compile-time pinned to the catalog). */
const RECOVERY_LABEL_KEYS: Record<RecoveryKind, CatalogKey> = {
  retry: "photos.state.action.retry",
  openLibraries: "photos.state.action.openLibraries",
  openSettings: "photos.state.action.openSettings",
};

/** State → reason copy (compile-time pinned to the catalog). */
export function photosStateReasonKey(state: PhotosAppState): CatalogKey {
  return `photos.state.${state}`;
}

/** State → its recovery entry (null = text-only guidance). Exported for
 * the upload-queue rows, which keep their own action buttons. */
export function photosStateRecovery(state: PhotosAppState): RecoveryKind | null {
  return RECOVERY_BY_STATE[state];
}

/** Recovery entry → button copy (upload rows compose their own rows). */
export function photosStateRecoveryLabelKey(kind: RecoveryKind): CatalogKey {
  return RECOVERY_LABEL_KEYS[kind];
}

function photosRefusal(err: unknown): Refusal {
  if (isApiError(err)) return refuseOf(err);
  return { code: photosErrorCode(err), message: photosErrorMessage(err) };
}

/** Opens the NAS administration surface. The destination tab is a
 * deployment fact (deep-linked inside the unified Settings host) —
 * ui/adminSurface.ts owns that decision; re-exported here so this app's
 * call sites keep their single import (naslo-kdisy). */
export { openAdminSurface } from "../../ui/adminSurface.ts";

/** Builds the in-place failure node for a caught error: the nine-state
 * surface (verbatim refusal + reason + recovery entry) when the word is
 * present, otherwise the plain verbatim refusal — never a collapse of a
 * state word into the generic box. */
export function photosFailureOrRefusal(
  err: unknown,
  idSuffix: string,
  recovery: PhotosFailureRecovery,
): HTMLElement {
  const failure = photosFailureOf(err);
  const refusal = photosRefusal(err);
  if (failure === null) {
    const capabilityAbsent = refusal.code === "NOT_FOUND";
    let action: HTMLElement | null = null;
    if (capabilityAbsent && recovery.openSettings !== undefined) {
      action = el("button", {
        type: "button",
        class: "photos-button photos-refusal-recovery",
        "data-testid": `photos-capability-manage-${idSuffix}`,
        "data-i18n": "photos.capability.manage",
      }, t("photos.capability.manage"));
      action.addEventListener("click", recovery.openSettings);
    }
    return errorBox(`photos-refusal-${idSuffix}`, refusal, {
      rootClass: `photos-refusal${capabilityAbsent ? " photos-capability-unavailable" : ""}`,
      ...(capabilityAbsent
        ? { rootRole: "status" as const, messageKey: "photos.capability.absent", actionSlot: action }
        : {}),
    });
  }

  const kind = RECOVERY_BY_STATE[failure.state];
  let recoveryButton: HTMLElement | null = null;
  const action = kind === null
    ? undefined
    : failure.state === "operation_uncertain"
      ? recovery.reobserve
      : recovery[kind];
  if (kind !== null && action !== undefined) {
    recoveryButton = el("button", {
      type: "button",
      class: "photos-button photos-refusal-recovery",
      "data-testid": `photos-state-recovery-${idSuffix}`,
      "data-recovery": kind,
      "data-i18n": RECOVERY_LABEL_KEYS[kind],
    }, t(RECOVERY_LABEL_KEYS[kind]));
    recoveryButton.addEventListener("click", () => action());
  }
  const stateTestid = `photos-refusal-${idSuffix}`;
  const albumUnmapped = failure.state === "mapping_missing" &&
    refusal.details?.["reason"] === "album_unmapped_members";
  return errorBox(stateTestid, refusal, {
    rootTestid: stateTestid,
    rootClass: "photos-refusal photos-refusal-state",
    uncertain: failure.state === "operation_uncertain",
    messageKey: albumUnmapped ? "photos.album.unmappedMembers" : photosStateReasonKey(failure.state),
    messageTestid: `photos-state-${failure.state}-${idSuffix}`,
    messageClass: "photos-refusal-reason",
    rawTestid: `photos-state-refusal-${idSuffix}`,
    rawClass: "photos-refusal-code",
    rawRole: null,
    actionSlot: recoveryButton,
  });
}
