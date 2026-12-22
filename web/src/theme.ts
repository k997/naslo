/*
 * Theme registry + runtime application (qna/07 §F/§J, bd naslo-2fsu).
 *
 * A theme is DATA, not an enum (the DSH "cheap reskinning" idea, adopted
 * without a DSH runtime/plugin system): a ThemeDescriptor carries
 *
 *   - id        — the registry key AND the wire form (account
 *                 preferences sync it; the server shape-validates
 *                 `^[a-z][a-z0-9-]{0,31}$` and does NOT own the
 *                 catalog — internal/api/account_prefs.go);
 *   - base      — which built-in palette resolves the CSS cascade via
 *                 <html data-theme> (tokens.css owns both palettes;
 *                 per qna/07 §J the built-in colors are unchanged);
 *   - overrides — OPTIONAL alias-token overrides (--naslo-* custom
 *                 properties applied inline on <html>, on top of the
 *                 base palette). The built-ins carry none.
 *
 * Runtime rules:
 *   - Unknown/absent id resolves to the LIGHT base and the stored id is
 *     KEPT (a synced theme this build does not know must survive until
 *     a build that knows it — removing/missing a theme never overwrites
 *     the durable preference). Unknown ids render as the light base and
 *     the selector shows the id verbatim.
 *   - There is intentionally NO prefers-color-scheme follow (naslo-53j.1
 *     pins "无系统跟随"; the user's explicit choice is the only
 *     authority) and no "system" entry in the registry.
 *   - Override application is the injection boundary: property NAMES
 *     must match ^--naslo-[a-z0-9-]+$ (the alias layer components are
 *     allowed to consume — tokens.css rules), anything else is skipped.
 *     Values are CSS custom-property values (data, not selectors).
 *
 * index.html carries a synchronous pre-paint bootstrap that mirrors the
 * storage key and the built-in base fallback (it cannot know registry
 * extensions; overrides land when the app bundle arrives).
 */
import { createStore } from "zustand/vanilla";
import type { CatalogKey } from "./i18n.ts";
import { setActiveIconPack } from "./ui/icons/appIcons.ts";

/** One registered theme. Built-ins ship below; future preset packs and
 * locally defined user themes enter through registerThemes() — a data
 * seam, NOT a plugin loader (qna/07 §F: no DSH runtime).
 *
 * A descriptor is SELF-CONTAINED skin data: palette mood (base) +
 * alias-token overrides. Wallpaper and fonts ride `overrides` as plain
 * token values (--naslo-wallpaper, --naslo-font-family-ui/brand — the
 * tokens exist in tokens.css, every surface consumes them), so they need
 * no dedicated fields. Icons are not CSS values, so a pack reference is
 * an explicit field: `iconPack` names a pack registered through
 * registerIconPack() (ui/icons); an unknown pack falls back to the
 * built-in suite without touching the stored id. */
export interface ThemeDescriptor {
  readonly id: string;
  readonly base: "light" | "dark";
  readonly labelKey: CatalogKey;
  readonly overrides?: Readonly<Record<string, string>>;
  readonly iconPack?: string;
}

/** The shipped themes (qna/07 §G palette ruling; §J keeps their colors
 * byte-identical — light/dark labels come from the catalog). */
export const BUILTIN_THEMES: readonly ThemeDescriptor[] = [
  { id: "light", base: "light", labelKey: "theme.option.light", iconPack: "whitesur" },
  { id: "dark", base: "dark", labelKey: "theme.option.dark", iconPack: "whitesur" },
];

/** Same shape the server enforces (internal/api/account_prefs.go); the
 * client filters corrupted storage values through it on load. */
const THEME_ID_RE = /^[a-z][a-z0-9-]{0,31}$/;

export function isValidThemeId(id: string): boolean {
  return THEME_ID_RE.test(id);
}

const registry = new Map<string, ThemeDescriptor>();

function rebuildRegistry(): void {
  registry.clear();
  for (const descriptor of BUILTIN_THEMES) registry.set(descriptor.id, descriptor);
}
rebuildRegistry();

/** Registers/updates theme descriptors (id-keyed; later wins). The
 * extension seam for future preset packs and locally defined user
 * themes. */
export function registerThemes(entries: readonly ThemeDescriptor[]): void {
  for (const descriptor of entries) registry.set(descriptor.id, descriptor);
}

/** Test isolation: back to exactly the built-ins. */
export function resetThemesForTests(): void {
  rebuildRegistry();
}

export function themeDescriptor(id: string): ThemeDescriptor | undefined {
  return registry.get(id);
}

/** Registered ids in registration order (the selector's option list). */
export function themeIds(): string[] {
  return [...registry.keys()];
}

const THEME_STORAGE_KEY = "naslo.theme";

function initialTheme(): string {
  try {
    const stored = localStorage.getItem(THEME_STORAGE_KEY);
    if (stored !== null && isValidThemeId(stored)) return stored;
  } catch {
    // storage unavailable: the default stands.
  }
  return "light";
}

export interface ThemeState {
  theme: string;
  setTheme: (id: string) => void;
}

export const themeStore = createStore<ThemeState>((set) => ({
  theme: initialTheme(),
  setTheme: (id) => {
    try {
      localStorage.setItem(THEME_STORAGE_KEY, id);
    } catch {
      // persistence is a courtesy; the switch applies regardless.
    }
    set({ theme: id });
  },
}));

/** Alias-token names applyTheme may write on <html> (see header). */
const OVERRIDE_NAME_RE = /^--naslo-[a-z0-9-]+$/;

/** Override names applied by the LAST applyTheme call — switching
 * themes removes exactly these, never blanket-clears the inline style. */
let appliedOverrideNames: string[] = [];

/** Reflects a theme id onto the document element: data-theme receives
 * the RESOLVED BASE (unknown/absent id → light), alias-token overrides
 * land as inline custom properties, and the icon artwork source follows
 * the descriptor's pack reference. Idempotent per id and safe on every
 * store change. */
export function applyTheme(id: string): void {
  const root = document.documentElement;
  const descriptor = themeDescriptor(id);
  root.dataset["theme"] = descriptor?.base ?? "light";
  const style = root.style;
  for (const name of appliedOverrideNames) style.removeProperty(name);
  appliedOverrideNames = [];
  const overrides = descriptor?.overrides;
  if (overrides !== undefined) {
    for (const [name, value] of Object.entries(overrides)) {
      if (!OVERRIDE_NAME_RE.test(name)) continue; // injection boundary, see header
      style.setProperty(name, value);
      appliedOverrideNames.push(name);
    }
  }
  // Artwork follows the theme; unknown pack ids resolve to the built-in
  // suite inside setActiveIconPack (never overwrites the stored theme).
  setActiveIconPack(descriptor?.iconPack);
}
