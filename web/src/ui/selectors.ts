/*
 * Shared appearance selectors (naslo-56j language, naslo-8bzj theme).
 *
 * ONE dropdown face for the two personal appearance switches, used by
 * BOTH toolbars that carry them (login page toolbar and the Settings
 * header — architecture.md §11.1 reachability). Replaces the binary
 * flip buttons: the control now SHOWS the current value (the select's
 * selected option) and only changes it on an explicit choice from the
 * option list — the user can always see and pick the target.
 *
 * Decision boundaries kept intact:
 *   - Language set en/zh is pinned at qna/07 §I.1; options render each
 *     language's ENDONYM from the catalog ("简体中文" / "English"), the
 *     same literal in both catalogs by decision.
 *   - Theme options derive from the theme registry (theme.ts); the two
 *     built-ins are the shipped set, NO prefers-color-scheme follow
 *     (theme.ts header, pinned decision; System 三态留待后续裁决).
 *
 * Mechanics: a native <select> (platform dropdown semantics, keyboard
 * and assistive-tech behavior for free), state flows through the SAME
 * stores as before (languageStore/themeStore persist to localStorage
 * themselves — no new persistence mechanism). The component subscribes
 * to its store so external changes (another toolbar, prefs load) stay
 * reflected; the aria-label follows the active locale's catalog. Tests
 * bind data-testid, never copy.
 */
import { languageStore, t, type Locale } from "../i18n.ts";
import { themeDescriptor, themeIds, themeStore } from "../theme.ts";
import { el } from "./dom.ts";
import "../styles/selectors.css";

export interface SelectorHandle {
  root: HTMLSelectElement;
  destroy: () => void;
}

/** Option display order (naslo-56j: 简体中文/English). */
const LOCALE_OPTIONS: readonly Locale[] = ["zh", "en"];
const LOCALE_OPTION_KEYS: Record<Locale, `language.option.${Locale}`> = {
  en: "language.option.en",
  zh: "language.option.zh",
};

/** Builds one store-backed `<select>`: `options` are the value/label
 * pairs (labels re-read from the catalog on every refresh so a locale
 * switch re-renders them), `current` reads the store, `apply` writes an
 * explicit choice back. The change listener is owned here; the caller
 * only destroys. BOTH subscriptions (value store + language store) are
 * taken by every selector: the value must track external store writes
 * (another toolbar, server-prefs load), the labels/aria must track the
 * active locale. refresh is idempotent and cheap. */
function renderSelector<V extends string>(attrs: {
  testid: string;
  ariaKey: Parameters<typeof t>[0];
  options: readonly V[];
  labelOf: (value: V) => string;
  current: () => V;
  apply: (value: V) => void;
  /** Subscribes a refresh to the VALUE store (languageStore for the
   * locale selector, themeStore for the theme selector). */
  subscribeValue: (fn: () => void) => () => void;
}): SelectorHandle {
  const select = el("select", {
    class: "naslo-selector",
    "data-testid": attrs.testid,
    "aria-label": t(attrs.ariaKey),
  });

  function refresh(): void {
    select.setAttribute("aria-label", t(attrs.ariaKey));
    // Rebuild the option list (labels are catalog copy that follows the
    // active locale); the value survives via re-selection, not node reuse.
    select.replaceChildren();
    for (const value of attrs.options) {
      select.append(el("option", { value }, attrs.labelOf(value)));
    }
    select.value = attrs.current();
  }

  select.addEventListener("change", () => {
    attrs.apply(select.value as V);
  });

  const unsubLanguage = languageStore.subscribe(refresh);
  const unsubValue = attrs.subscribeValue(refresh);
  refresh();

  return {
    root: select,
    destroy: () => {
      unsubLanguage();
      unsubValue();
      select.remove();
    },
  };
}

/** The language selector (naslo-56j): shows the current locale under its
 * endonym; choosing 简体中文/English switches immediately and persists
 * via the store's existing localStorage key (naslo.locale). */
export function renderLocaleSelector(): SelectorHandle {
  return renderSelector<Locale>({
    testid: "language-selector",
    ariaKey: "language.toggleLabel",
    options: LOCALE_OPTIONS,
    labelOf: (value) => t(LOCALE_OPTION_KEYS[value]),
    current: () => languageStore.getState().locale,
    apply: (value) => {
      languageStore.getState().setLocale(value);
    },
    subscribeValue: (fn) => languageStore.subscribe(fn),
  });
}

/** The theme selector (naslo-8bzj fallback scope; qna/07 §J registry
 * rewire): options derive from the theme REGISTRY (two built-ins by
 * pinned decision — no system-follow option), labels from each
 * descriptor's catalog key. An id registered nowhere renders its id
 * verbatim — the honest face of a synced theme this build does not
 * know. Choosing applies through the same store (subscribers resolve
 * base + overrides onto <html>; persistence is the store's own
 * naslo.theme). */
export function renderThemeSelector(): SelectorHandle {
  return renderSelector<string>({
    testid: "theme-selector",
    ariaKey: "theme.toggleLabel",
    options: themeIds(),
    labelOf: (id) => {
      const descriptor = themeDescriptor(id);
      return descriptor === undefined ? id : t(descriptor.labelKey);
    },
    current: () => themeStore.getState().theme,
    apply: (id) => {
      themeStore.getState().setTheme(id);
    },
    subscribeValue: (fn) => themeStore.subscribe(fn),
  });
}
