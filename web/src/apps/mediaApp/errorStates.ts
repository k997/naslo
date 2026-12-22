/*
 * Media nine-state failure presentation (issue naslo-6xx.10).
 *
 * Discipline (docs/integrated-apps/README.md §9 line 239, verbatim):
 * 不得把所有上游 4xx/5xx 统一成“操作失败”。UI 应保留可行动的原因和恢复入口。
 *
 * Every in-place refusal surface in this app routes through
 * showMediaFailureOrRefusal(): when the caught error carries a nine-state
 * word (details.mediaError, api/integratedApps.ts) the box renders the
 * VERBATIM refusal (formatRefusal, UIP) plus the actionable reason for
 * that exact state plus its recovery entry; when no word is present the
 * box renders the plain verbatim refusal — the generic path is unchanged,
 * and a state word is never folded into it (无吞态).
 *
 * State → recovery entry (README §9 meanings):
 *   backend_unavailable        → 重试 (backend may be back)
 *   operation_uncertain        → show the recovery action only when the
 *                                caller has a real result-observation route;
 *                                otherwise keep the warning without a button
 *   resource_expired           → 重试 (reopen/refresh gets a fresh ticket)
 *   library_unavailable        → in-app Libraries admin (check the binding)
 *   mapping_missing            → 建立后端连接 (the administration surface)
 *   permission_denied          → text only (contact the administrator)
 *   backend_auth_invalid       → text only — NO retry button. The supply
 *                                layer already attempted one idempotent
 *                                rebind (naslo-ecpcn ④: upstream 401 on a
 *                                live binding triggers EstablishSession +
 *                                one retry), so a residual word means the
 *                                stored login material itself is dead —
 *                                only an administrator can re-take over.
 *   backend_contract_mismatch  → text only (upgrade/wait; nothing here)
 *   configuration_drift        → text only (re-verify the backend config)
 */
import { t, type CatalogKey } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { errorBox, formatRefusal, refuseOf } from "../../ui/refusal.ts";
import { isApiError } from "../../api/client.ts";
import {
  integratedAppStateOf,
  INTEGRATED_APP_STATES,
  type IntegratedAppState,
} from "../../api/integratedApps.ts";

/** The media product's nine-state word set (same closed vocabulary). */
export type MediaAppState = IntegratedAppState;

/** The nine states as a typed list (exhaustiveness guard for the tables). */
export const MEDIA_APP_STATES: readonly MediaAppState[] = INTEGRATED_APP_STATES;

/** What a view offers so a failure can be recovered from. Every view
 * fills all three; the state table decides which entry a given state uses. */
export interface MediaFailureRecovery {
  /** Re-runs the failed read for states whose recovery entry is retry. */
  retry: () => void;
  /** Explicit read-only observation that can resolve operation_uncertain.
   * If absent, the warning has no recovery button; retry is never used. */
  reobserve?: () => void;
  /** Opens the in-app Libraries admin view (check the library binding).
   * Absent for non-admin principals (naslo-qom4: the recovery leg is
   * management UI and is role-pruned with the nav item). */
  openLibraries?: () => void;
  /** Opens the NAS administration surface (establish the backend
   * connection / administrator work). Absent for non-admin principals. */
  openSettings?: () => void;
}

/** One parsed media failure: the nine-state word plus the server's
 * verbatim code+message. */
export interface MediaFailure {
  state: MediaAppState;
  code: string;
  message: string;
}

/** Parses a caught error into a MediaFailure, or null when the envelope
 * carries no nine-state word (caller takes the generic verbatim path). */
export function mediaFailureOf(err: unknown): MediaFailure | null {
  const state = integratedAppStateOf("media", err);
  if (state === null) return null;
  const code = isApiError(err) ? err.code : "INTERNAL";
  const message = isApiError(err) ? err.message : err instanceof Error ? err.message : String(err);
  return { state, code, message };
}

type RecoveryKind = "retry" | "openLibraries" | "openSettings";

/** State → recovery entry. `null` = guidance text only (no honest
 * in-app control exists for that state). */
const RECOVERY_BY_STATE: Record<MediaAppState, RecoveryKind | null> = {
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

/** Recovery entry → button copy. */
const RECOVERY_LABEL_KEYS: Record<RecoveryKind, CatalogKey> = {
  retry: "media.state.action.retry",
  openLibraries: "media.state.action.openLibraries",
  openSettings: "media.state.action.openSettings",
};

/** State → reason copy (compile-time pinned to the catalog). */
export function mediaStateReasonKey(state: MediaAppState): CatalogKey {
  return `media.state.${state}`;
}

/** Opens the NAS administration surface. The destination tab is a
 * deployment fact (deep-linked inside the unified Settings host) —
 * ui/adminSurface.ts owns that decision; re-exported here so this app's
 * call sites keep their single import (naslo-kdisy). */
export { openAdminSurface } from "../../ui/adminSurface.ts";

/** Renders one Media failure into the shared errorBox shell: the
 * nine-state word supplies this product's reason and recovery route;
 * generic and unknown words retain the mapped fallback and raw details.
 * A state failure only notifies when its write handler opts in. */
export function showMediaFailureOrRefusal(
  err: unknown,
  box: HTMLElement,
  idSuffix: string,
  recovery: MediaFailureRecovery,
  opts: LayeredFailureOptions = {},
): void {
  const rawTestid = box.getAttribute("data-testid") ?? `media-state-refusal-${idSuffix}`;
  const face = mediaFailureErrorBox(err, rawTestid, idSuffix, recovery, opts);
  box.className = face.className;
  for (const name of ["role", "data-uncertain"]) {
    const value = face.getAttribute(name);
    if (value === null) box.removeAttribute(name);
    else box.setAttribute(name, value);
  }
  box.replaceChildren(...Array.from(face.childNodes));
}

/** Options for the shared in-place face. */
export interface LayeredFailureOptions {
  /** Overrides the errorBox mapped lead (ui/refusal.ts) — e.g. home's
   * service-absent guidance where the generic errmap copy would mislead.
   * The verbatim raw line is unaffected. */
  messageKey?: CatalogKey;
  /** Read failures stay in place. Write handlers may opt in to preserve
   * their existing error notification alongside the refusal face. */
  notifyFailure?: boolean;
}

function mediaRefusal(err: unknown): { code: string; message: string; details?: Record<string, string> } {
  if (isApiError(err)) return refuseOf(err);
  return {
    code: "INTERNAL",
    message: err instanceof Error ? err.message : String(err),
  };
}

function mediaFailureErrorBox(
  err: unknown,
  rawTestid: string,
  idSuffix: string,
  recovery: MediaFailureRecovery,
  opts: LayeredFailureOptions,
): HTMLElement {
  const refusal = mediaRefusal(err);
  const failure = mediaFailureOf(err);
  if (failure === null) {
    return errorBox(rawTestid, refusal, {
      retry: recovery.retry,
      ...(opts.messageKey !== undefined ? { messageKey: opts.messageKey } : {}),
    });
  }

  const kind = RECOVERY_BY_STATE[failure.state];
  let action: HTMLElement | null = null;
  // naslo-qom4: a pruned recovery leg (management UI hidden for this
  // principal) renders no button — no dead entry that 403s on click.
  const callback =
    failure.state === "operation_uncertain" ? recovery.reobserve : recovery[kind ?? "retry"];
  if (kind !== null && callback !== undefined) {
    action = el("button", {
      type: "button",
      class: "media-error-recovery",
      "data-testid": `media-state-recovery-${idSuffix}`,
      "data-recovery": kind,
      "data-i18n": RECOVERY_LABEL_KEYS[kind],
    }, t(RECOVERY_LABEL_KEYS[kind]));
    action.addEventListener("click", () => callback());
  }
  if (opts.notifyFailure === true) notify(formatRefusal(failure.code, failure.message), { kind: "error" });

  const stateTestid = `media-state-refusal-${idSuffix}`;
  return errorBox(stateTestid, refusal, {
    rootClass: "media-error",
    rootRole: "alert",
    uncertain: failure.state === "operation_uncertain",
    messageKey: mediaStateReasonKey(failure.state),
    messageTestid: `media-state-${failure.state}-${idSuffix}`,
    messageClass: "media-error-reason",
    rawTestid: stateTestid,
    rawClass: "media-error-refusal",
    rawRole: null,
    actionSlot: action,
  });
}

/** One in-place failure slot rendered with the layered face (naslo-lcmj;
 * homeView.ts is the precedent, this is the shared helper the rest of the
 * media views ride):
 *
 *  - a nine-state word present → the shared errorBox shell carries the
 *    state-specific reason and action while this product keeps its own
 *    state table and recovery route;
 *  - a plain refusal → the ui/refusal errorBox: the mapped human message
 *    leads, the suggested action follows, the VERBATIM alert line keeps
 *    its original testid and byte-identical text (tests pin them —
 *    refusal.ts compat note), the technical record folds away by default,
 *    and the box carries its own retry (recovery.retry).
 *
 * UIP: the server's answer is always present, never rewritten. Read-path
 * failures render IN PLACE only by default. A write handler can opt into
 * its established error notification without changing read surfaces. */
export function showMediaFailureOrRefusalLayered(
  err: unknown,
  slot: HTMLElement,
  rawTestid: string,
  idSuffix: string,
  recovery: MediaFailureRecovery,
  opts: LayeredFailureOptions = {},
): void {
  slot.replaceChildren(mediaFailureErrorBox(err, rawTestid, idSuffix, recovery, opts));
}
