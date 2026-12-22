/*
 * Shared page-structure primitive (naslo-p4s9): one builder for the
 * settings-style view head — title + description + primary-action slot,
 * with an optional toolbar slot — replacing the copy-pasted
 * `div.settings-viewhead` skeleton each view used to re-type (audit
 * 2026-10-08: the head shape lived only as a convention across
 * usersView/appsView/storageView/…, and the shared error helpers lived
 * in one view file instead of ui/).
 *
 * Zero-visual-regression contract: the head reuses the existing
 * .settings-viewhead face from the settings
 * stylesheet (no new visual vocabulary), every caller keeps its
 * data-testids and data-i18n attributes, and the returned wrapper is an
 * unstyled block — with no description/toolbar it renders exactly like
 * the old bare head.
 */
import { t, type CatalogKey } from "../i18n.ts";
import { el } from "./dom.ts";

export interface PageHeaderOptions {
  /** Heading level; subsection heads are h4 (appsView runtime,
   * notificationsView rules), top-level tab heads h3. App views whose
   * face is a full page use h1 (mediaApp). Default 3. */
  level?: 1 | 2 | 3 | 4;
  /** Additional class on the heading element itself (the caller's
   * existing face styles ride along; the wrapper stays unstyled). */
  headingClass?: string;
  /** Localized description line rendered under the head (optional). */
  descriptionKey?: CatalogKey;
  /** Primary-action slot: ready-built buttons appended left-to-right into
   * the head's action row (the caller keeps each button's testid). */
  actions?: HTMLElement[];
  /** Optional toolbar slot rendered after the head (the caller owns the
   * node and its spacing). */
  toolbar?: HTMLElement;
  /** Optional testid on the header root. */
  testid?: string;
}

/** Builds the shared view head. Locale switches re-render through the
 * caller's normal render path (the label resolves at call time, the
 * data-i18n attribute stays for applyI18n). */
export function pageHeader(titleKey: CatalogKey, opts: PageHeaderOptions = {}): HTMLElement {
  const head = el("div", { class: "settings-viewhead" });
  const tag = `h${opts.level ?? 3}` as "h1" | "h2" | "h3" | "h4";
  head.append(el(tag, {
    ...(opts.headingClass !== undefined ? { class: opts.headingClass } : {}),
    "data-i18n": titleKey,
  }, t(titleKey)));
  const actions = opts.actions;
  if (actions !== undefined && actions.length > 0) {
    const slot = el("div", { class: "naslo-pagehead-actions" });
    slot.append(...actions);
    head.append(slot);
  }
  const root = el("div", { class: "naslo-pagehead",
    ...(opts.testid !== undefined ? { "data-testid": opts.testid } : {}) });
  root.append(head);
  if (opts.descriptionKey !== undefined) {
    root.append(el("p", { class: "settings-scope", "data-i18n": opts.descriptionKey },
      t(opts.descriptionKey)));
  }
  if (opts.toolbar !== undefined) root.append(opts.toolbar);
  return root;
}
