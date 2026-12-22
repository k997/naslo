/*
 * Shared loading skeleton (naslo-ajge): the ONE async-loading primitive
 * for the settings surfaces, replacing the copy-pasted "Loading…"
 * paragraphs. Contract:
 *
 *   - tokens only: bars dress from --naslo-* aliases, zero hardcoded
 *     colors (styles/skeleton.css);
 *   - respects prefers-reduced-motion: the shimmer stops and the bars
 *     become a static placeholder;
 *   - the "settings.common.loading" word stays as the visible fallback
 *     caption under the bars (and as the aria-label) — the catalog key is
 *     NOT removed (ticket discipline: 文字键保留为兜底);
 *   - callers keep their data-testids (the primitive takes one).
 */
import { t, type CatalogKey } from "../i18n.ts";
import { el } from "./dom.ts";
import "./../styles/skeleton.css";

export interface SkeletonOptions {
  /** Number of placeholder bars (default 3). */
  rows?: number;
  /** Caption/aria label key; defaults to the shared loading word. */
  labelKey?: CatalogKey;
}

/** Deterministic bar widths (a pulse that reads as "content will land
 * here", not as random noise): the sequence cycles per row. */
const BAR_WIDTHS = [88, 100, 72, 94, 60] as const;

/** Builds one skeleton block. Pure DOM, no timers: the animation is CSS
 * and reduced-motion is the stylesheet's decision. */
export function skeleton(testid: string, opts: SkeletonOptions = {}): HTMLElement {
  const rows = opts.rows ?? 3;
  const labelKey: CatalogKey = opts.labelKey ?? "settings.common.loading";
  const root = el("div", {
    class: "naslo-skeleton",
    "data-testid": testid,
    role: "status",
    "aria-busy": "true",
    "aria-label": t(labelKey),
  });
  for (let i = 0; i < rows; i++) {
    const bar = el("span", { class: "naslo-skeleton-bar" });
    bar.style.width = `${BAR_WIDTHS[i % BAR_WIDTHS.length]}%`;
    root.append(bar);
  }
  root.append(el("span", { class: "naslo-skeleton-label", "data-i18n": labelKey }, t(labelKey)));
  return root;
}

/** Re-resolves the loading caption on an already-mounted skeleton after a
 * locale switch: updates the root's aria-label and the label row's
 * data-i18n/textContent in place. The bars and the surrounding structure
 * stay untouched — callers that keep the skeleton mounted across locale
 * switches update it through this entry instead of rebuilding the node. */
export function updateSkeletonLabel(root: HTMLElement, labelKey: CatalogKey): void {
  root.setAttribute("aria-label", t(labelKey));
  const label = root.querySelector<HTMLElement>(".naslo-skeleton-label");
  if (label !== null) {
    label.setAttribute("data-i18n", labelKey);
    label.textContent = t(labelKey);
  }
}
