/*
 * Refusal presentation (naslo-nts, docs/qna/07 §I.2) — two layers:
 *
 *  1. formatRefusal(): the VERBATIM in-place line
 *     `${error.inPlace.prefix} ${code} — ${message}` (naslo-3gf dedup,
 *     UIP discipline: the UI never translates, rewrites, or invents a
 *     server answer). Backward-compatible export: media/photos/files,
 *     wizard, desktop and the settings topology notes render through it
 *     byte-for-byte, and their tests pin those bytes — its shape is
 *     therefore frozen. The localized prefix resolves at call time
 *     (locale-resolved via t()), so a locale switch re-renders through
 *     the caller's normal render path.
 *
 *  2. errorBox(): the UPGRADED presentation for the settings views —
 *     the mapped human message (ui/errorMessages.ts, keyed by
 *     ApiErrorCode) leads, the suggested action follows, and the raw
 *     technical record (code / message / details, verbatim, never
 *     rewritten or dropped) sits in a collapsed 「查看详情」 fold.
 *     Compat note: the box's original alert element keeps its
 *     data-testid AND its byte-identical verbatim text — e2e and
 *     settingsApp tests pin both — so the mapped layer renders as
 *     siblings around it, not instead of it. An unknown code maps to the
 *     honest fallback copy while the raw code stays visible (§I.2: never
 *     disguised as a familiar error).
 */
import { isApiError } from "../api/client.ts";
import { t, type CatalogKey } from "../i18n.ts";
import { el } from "./dom.ts";
import { errorCodeCopy } from "./errorMessages.ts";
import "./../styles/refusal.css";

/** Formats one server refusal: localized prefix + wire code + wire
 * message, byte for byte. `code` "INTERNAL" is the client-side
 * convention for a non-envelope (transport) failure. */
export function formatRefusal(code: string, message: string): string {
  return `${t("error.inPlace.prefix")} ${code} — ${message}`;
}

/** One decoded server refusal kept for rendering. ApiError carries the
 * envelope verbatim (details included); anything else is a transport
 * failure rendered under the stable INTERNAL shape (client.ts
 * convention) — never an invented reason. */
export interface Refusal {
  code: string;
  message: string;
  details?: Record<string, string>;
}

/** Typed refusal extraction (moved here from storageView.ts /
 * protectionView.ts / appsView.ts — one home for the shared helper,
 * naslo-p4s9 prerequisite). */
export function refuseOf(e: unknown): Refusal {
  if (isApiError(e)) {
    return {
      code: e.code,
      message: e.wire.message,
      ...(e.wire.details !== undefined ? { details: e.wire.details } : {}),
    };
  }
  return { code: "INTERNAL", message: String(e) };
}

export interface ErrorBoxOptions {
  /** Optional read-again affordance rendered after the action line
   * (dashboard pattern: the box carries its own retry so the user never
   * has to find the toolbar reload). Omitted = no button. */
  retry?: () => void;
  /** Catalog key for the retry label (default dashboard.error.retry —
   * the established "重试" copy). */
  retryKey?: CatalogKey;
  /** Overrides the mapped lead message (e.g. a capability-absent
   * guidance where the generic errmap copy would mislead). The verbatim
   * raw line is unaffected. */
  messageKey?: CatalogKey;
  /** Optional product-owned content for the action position. `null`
   * suppresses the generic errmap action; omitted keeps the default. */
  actionSlot?: HTMLElement | readonly HTMLElement[] | null;
  /** Narrow presentation hooks for products that keep their own state
   * tables while sharing this refusal shell. */
  messageClass?: string;
  messageTestid?: string;
  rawClass?: string;
  rawRole?: "alert" | null;
  rawTestid?: string;
  rootClass?: string;
  rootRole?: "alert" | "status";
  rootTestid?: string;
  uncertain?: boolean;
}

/** The upgraded settings-view refusal box (§I.2): mapped message +
 * suggested action lead; the verbatim compatibility line (original testid, byte-
 * identical content — pinned by tests that this layer must not break)
 * follows; the technical record folds away by default. */
export function errorBox(testid: string, refusal: Refusal, opts: ErrorBoxOptions = {}): HTMLElement {
  const copy = errorCodeCopy(refusal.code);
  const rootClasses = ["naslo-refusal", opts.rootClass].filter((name) => name !== undefined && name !== "").join(" ");
  const box = el("div", {
    class: rootClasses,
    ...(opts.rootTestid !== undefined ? { "data-testid": opts.rootTestid } : {}),
    role: opts.rootRole ?? "alert",
    ...(opts.uncertain === true ? { "data-uncertain": "true" } : {}),
  });
  const messageClasses = ["naslo-refusal-message", opts.messageClass].filter((name) => name !== undefined && name !== "").join(" ");
  box.append(el("p", {
    class: messageClasses,
    "data-testid": opts.messageTestid ?? `${testid}-message`,
  }, t(opts.messageKey ?? copy.messageKey)));
  if (opts.actionSlot === undefined) {
    box.append(el("p", { class: "naslo-refusal-action", "data-testid": `${testid}-action` }, t(copy.actionKey)));
  } else if (opts.actionSlot !== null) {
    if (Array.isArray(opts.actionSlot)) box.append(...opts.actionSlot);
    else box.append(opts.actionSlot as HTMLElement);
  }
  // The legacy in-place line keeps its class, testid, and verbatim text.
  // The wrapper owns the live announcement so assistive technology does
  // not announce the same refusal twice through nested alert regions.
  const rawClasses = ["settings-error", "naslo-refusal-raw", opts.rawClass]
    .filter((name) => name !== undefined && name !== "").join(" ");
  box.append(el("div", {
    class: rawClasses,
    ...(opts.rawRole === null || opts.rawRole === undefined ? {} : { role: opts.rawRole }),
    "data-testid": opts.rawTestid ?? testid,
  }, formatRefusal(refusal.code, refusal.message)));
  box.append(refusalDetailsFold(testid, refusal));
  if (opts.retry !== undefined) {
    const retryBtn = el("button", {
      type: "button",
      class: "settings-action naslo-refusal-retry",
      "data-testid": `${testid}-retry`,
      "data-i18n": opts.retryKey ?? "dashboard.error.retry",
    }, t(opts.retryKey ?? "dashboard.error.retry"));
    retryBtn.addEventListener("click", () => opts.retry?.());
    box.append(retryBtn);
  }
  return box;
}

/** The 「查看详情」 fold: code / message / details verbatim — the server's
 * answer is preserved, never rewritten (§I.2). Closed by default. */
export function refusalDetailsFold(testid: string, refusal: Refusal): HTMLElement {
  const details = el("details", { class: "naslo-refusal-details",
    "data-testid": `${testid}-details` });
  details.append(el("summary", { "data-testid": `${testid}-details-summary` },
    t("errmap.details.summary")));
  const body = el("div", { class: "naslo-refusal-details-body",
    "data-testid": `${testid}-details-body` });
  body.append(
    el("div", { class: "naslo-refusal-detail-line", "data-testid": `${testid}-details-code` },
      `${t("errmap.details.code")}: ${refusal.code}`),
    el("div", { class: "naslo-refusal-detail-line", "data-testid": `${testid}-details-message` },
      `${t("errmap.details.serverMessage")}: ${refusal.message}`),
  );
  const extra = refusal.details;
  if (extra !== undefined) {
    const keys = Object.keys(extra);
    if (keys.length > 0) {
      body.append(el("div", { class: "naslo-refusal-detail-label",
        "data-testid": `${testid}-details-extra` }, t("errmap.details.extra")));
      for (const k of keys) {
        body.append(el("div", { class: "naslo-refusal-detail-line",
          "data-testid": `${testid}-details-entry` }, `${k}: ${extra[k]}`));
      }
    }
  }
  details.append(body);
  return details;
}
