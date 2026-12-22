/*
 * Built-in application icons, 64x64 viewBox, raw DOM output. The licensed
 * WhiteSur functional artwork is the active desktop pack; NASlo original
 * compositions remain the fallback for apps without a suitable generic
 * asset (currently Photos) and for unknown app ids.
 *
 * Engineering constraints:
 *  - Every gradient/clip id carries a per-instance suffix minted from a
 *    module counter: two instances of the same icon on one page must
 *    never produce duplicate ids (pinned by icons.test.ts). A counter
 *    is preferred over crypto.randomUUID: deterministic and dependency-
 *    free, and ids only need uniqueness within the live document.
 *  - Colors are baked artwork, not theme tokens: app icons are
 *    decorative marks, so the spec's "functional components must not
 *    hardcode global colors" rule does not apply — §4 itself demands
 *    gradients and a unified light here.
 *  - No title/aria attributes on the SVG: callers own accessibility.
 */
import whiteSurDashboard from "../../assets/app-icons/whitesur/resources-monitor.svg?url";
import whiteSurFiles from "../../assets/app-icons/whitesur/files-folder.svg?url";
import whiteSurSettings from "../../assets/app-icons/whitesur/settings.svg?url";
import whiteSurNetwork from "../../assets/app-icons/whitesur/resources.svg?url";
import whiteSurMedia from "../../assets/app-icons/whitesur/media-player.svg?url";
import whiteSurBackup from "../../assets/app-icons/whitesur/backup.svg?url";
import whiteSurAppCenter from "../../assets/app-icons/whitesur/app-center-grid.svg?url";
import whiteSurLogs from "../../assets/app-icons/whitesur/logs.svg?url";
import whiteSurTrash from "../../assets/app-icons/whitesur/trash.svg?url";

export const DESIGNED_APP_IDS = [
  "dashboard",
  "files",
  "settings",
  "network",
  "media",
  "photos",
  "backup",
  "appcenter",
  "logs",
  "recyclebin",
] as const;

export type DesignedAppId = (typeof DESIGNED_APP_IDS)[number];

const SVG_NS = "http://www.w3.org/2000/svg";

let uidCounter = 0;

function nextUid(): string {
  uidCounter += 1;
  return `naslo-appicon-${uidCounter.toString(36)}-`;
}

/*
 * Squircle plate: superellipse |x/a|^5 + |y/a|^5 = 1 with a = 26 around
 * center (32,32), fitted with four cubic segments anchored on the axes;
 * the control offset k = 0.988 * a reproduces the n=5 diagonal exactly
 * (x(0.5) = 2^(-1/5) * a), worst radial deviation < 0.6%. Shared by
 * every plate so the whole suite reads as one material.
 */
const SQUIRCLE_PATH =
  "M58 32"
  + "C58 6.31 57.69 6 32 6"
  + "C6.31 6 6 6.31 6 32"
  + "C6 57.69 6.31 58 32 58"
  + "C57.69 58 58 57.69 58 32Z";

interface GradStop {
  readonly offset: number;
  readonly color: string;
  readonly opacity?: number;
}

/** One linearGradient; coordinates in objectBoundingBox units. */
function grad(
  id: string,
  x1: number,
  y1: number,
  x2: number,
  y2: number,
  stops: readonly GradStop[],
): string {
  const stopsMarkup = stops
    .map(
      (s) =>
        `<stop offset="${s.offset}" stop-color="${s.color}"`
        + (s.opacity === undefined ? "" : ` stop-opacity="${s.opacity}"`)
        + "/>",
    )
    .join("");
  return `<linearGradient id="${id}" x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}">${stopsMarkup}</linearGradient>`;
}

interface PlateSpec {
  /** Top-left light color. */
  readonly from: string;
  /** Bottom-right shade color. */
  readonly to: string;
}

/**
 * Shared squircle base: plate gradient (top-left lit), one soft bottom
 * volume shade, one faint top sheen, and a 1px inner rim light — the
 * single lighting model every glyph sits on.
 */
function plate(uid: string, spec: PlateSpec, body: string): string {
  return (
    "<defs>"
    + grad(`${uid}p`, 0, 0, 1, 1, [
        { offset: 0, color: spec.from },
        { offset: 1, color: spec.to },
      ])
    + grad(`${uid}g`, 0, 0, 0, 1, [
        { offset: 0, color: "#ffffff", opacity: 0.35 },
        { offset: 1, color: "#ffffff", opacity: 0 },
      ])
    + grad(`${uid}d`, 0, 0, 0, 1, [
        { offset: 0, color: "#000000", opacity: 0 },
        { offset: 1, color: "#000000", opacity: 0.16 },
      ])
    + `<clipPath id="${uid}c"><path d="${SQUIRCLE_PATH}"/></clipPath>`
    + "</defs>"
    + `<path d="${SQUIRCLE_PATH}" fill="url(#${uid}p)"/>`
    + `<g clip-path="url(#${uid}c)">`
    + body
    + `<rect x="6" y="30" width="52" height="28" fill="url(#${uid}d)"/>`
    + `<rect x="6" y="6" width="52" height="20" fill="url(#${uid}g)"/>`
    + "</g>"
    + `<path d="${SQUIRCLE_PATH}" fill="none" stroke="rgba(255,255,255,0.28)" stroke-width="1"/>`
  );
}

export interface AppDesign {
  readonly plate: PlateSpec;
  /** Returns the glyph markup; `uid` scopes every id it mints. */
  readonly body: (uid: string) => string;
}

/*
 * The ten designed compositions. One original idea each, all lit from
 * the top-left, white/near-white glyphs over one saturated hue so the
 * suite reads as a family:
 */

/** Resource monitor: two layered area waves plus one pinned data point. */
const dashboard: AppDesign = {
  plate: { from: "#5E97F6", to: "#345FC0" },
  body: (u) =>
    grad(`${u}w`, 0, 0, 0, 1, [
      { offset: 0, color: "#ffffff" },
      { offset: 1, color: "#CFE0FA" },
    ])
    + '<path d="M12 37C17 30 21 29 26 34C30 38 34 38 39 31C43 26 47 25 52 30L52 50C52 52.2 50.2 54 48 54L16 54C13.8 54 12 52.2 12 50Z" fill="#ffffff" opacity="0.35"/>'
    + `<path d="M12 44C16 39 20 37 25 41C29 44 32.5 45 36.5 40C40.5 35 45.5 33 52 38L52 50C52 52.2 50.2 54 48 54L16 54C13.8 54 12 52.2 12 50Z" fill="url(#${u}w)"/>`
    + '<circle cx="25" cy="41" r="2.8" fill="#ffffff"/>'
    + '<circle cx="25" cy="41" r="1.2" fill="#2F62C4"/>',
};

/** Files: two stacked folder layers peeking over a solid front tray. */
const files: AppDesign = {
  plate: { from: "#DEE8F6", to: "#B3C5DF" },
  body: (u) =>
    grad(`${u}f2`, 0, 0, 0, 1, [
      { offset: 0, color: "#BCD8FA" },
      { offset: 1, color: "#8FB4EA" },
    ])
    + grad(`${u}f1`, 0, 0, 0, 1, [
        { offset: 0, color: "#6FA5F2" },
        { offset: 1, color: "#3D6FD0" },
      ])
    + `<path d="M16 22C16 19.8 17.8 18 20 18L29.5 18L33.5 22L52 22C54.2 22 56 23.8 56 26L56 40C56 42.2 54.2 44 52 44L20 44C17.8 44 16 42.2 16 40Z" fill="url(#${u}f2)"/>`
    + `<path d="M12 27C12 24.8 13.8 23 16 23L25.5 23L29.5 27L48 27C50.2 27 52 28.8 52 31L52 45C52 47.2 50.2 49 48 49L16 49C13.8 49 12 47.2 12 45Z" fill="url(#${u}f1)"/>`
    + '<rect x="12" y="42" width="40" height="7" rx="3.5" fill="#2E5CB6" opacity="0.3"/>',
};

/** Settings: two slider tracks with offset knobs — an adjuster, not a gear. */
const settings: AppDesign = {
  plate: { from: "#4CB8AC", to: "#237587" },
  body: (u) =>
    grad(`${u}k`, 0, 0, 0, 1, [
      { offset: 0, color: "#ffffff" },
      { offset: 1, color: "#D9E8EA" },
    ])
    + '<rect x="14" y="23" width="36" height="6" rx="3" fill="#ffffff" opacity="0.38"/>'
    + '<rect x="14" y="37" width="36" height="6" rx="3" fill="#ffffff" opacity="0.38"/>'
    + '<circle cx="17.5" cy="26" r="1.1" fill="#ffffff" opacity="0.85"/>'
    + '<circle cx="17.5" cy="40" r="1.1" fill="#ffffff" opacity="0.85"/>'
    + '<circle cx="37" cy="27.6" r="6.4" fill="#123F4C" opacity="0.28"/>'
    + `<circle cx="37" cy="26" r="6.2" fill="url(#${u}k)"/>`
    + '<circle cx="37" cy="26" r="2.2" fill="#1E7C8C"/>'
    + '<circle cx="25" cy="41.6" r="6.4" fill="#123F4C" opacity="0.28"/>'
    + `<circle cx="25" cy="40" r="6.2" fill="url(#${u}k)"/>`
    + '<circle cx="25" cy="40" r="2.2" fill="#1E7C8C"/>',
};

/** Network: three nodes in a triangle mesh, hub node on top. */
const network: AppDesign = {
  plate: { from: "#6F80DC", to: "#40489E" },
  body: (u) =>
    grad(`${u}n`, 0, 0, 0, 1, [
      { offset: 0, color: "#ffffff" },
      { offset: 1, color: "#D8DDF5" },
    ])
    + '<path d="M32 19.5L20 42M32 19.5L44 42M20 42L44 42" fill="none" stroke="#ffffff" opacity="0.5" stroke-width="3.5" stroke-linecap="round"/>'
    + `<circle cx="20" cy="42" r="6" fill="url(#${u}n)"/>`
    + `<circle cx="44" cy="42" r="6" fill="url(#${u}n)"/>`
    + '<circle cx="20" cy="42" r="2.2" fill="#3D4690"/>'
    + '<circle cx="44" cy="42" r="2.2" fill="#3D4690"/>'
    + `<circle cx="32" cy="19.5" r="7" fill="url(#${u}n)"/>`
    + '<circle cx="32" cy="19.5" r="2.6" fill="#3D4690"/>',
};

/** Media: a soft ring stage behind an optically centered play wedge. */
const media: AppDesign = {
  plate: { from: "#B47EE8", to: "#7448C8" },
  body: (u) =>
    grad(`${u}m`, 0, 0, 0, 1, [
      { offset: 0, color: "#ffffff" },
      { offset: 1, color: "#E6D6F8" },
    ])
    + '<circle cx="32" cy="33" r="17" fill="#ffffff" opacity="0.2"/>'
    + '<circle cx="32" cy="33" r="17" fill="none" stroke="#ffffff" opacity="0.5" stroke-width="2.5"/>'
    + `<path d="M27.5 26.5L41 33L27.5 39.5Z" fill="url(#${u}m)" stroke="url(#${u}m)" stroke-width="4.5" stroke-linejoin="round"/>`,
};

/** Photos: a tilted blank card behind a framed sun-over-ridge snapshot. */
const photos: AppDesign = {
  plate: { from: "#F4A96B", to: "#D9693F" },
  body: (u) =>
    grad(`${u}c1`, 0, 0, 0, 1, [
      { offset: 0, color: "#ffffff" },
      { offset: 1, color: "#F4E4D4" },
    ])
    + `<clipPath id="${u}cc"><rect x="17" y="24" width="30" height="24" rx="4.5"/></clipPath>`
    + '<rect x="18" y="15" width="28" height="22" rx="4" fill="#FFE7CE" opacity="0.75" transform="rotate(-7 32 26)"/>'
    + `<rect x="17" y="24" width="30" height="24" rx="4.5" fill="url(#${u}c1)"/>`
    + `<g clip-path="url(#${u}cc)">`
    + '<circle cx="25" cy="31.5" r="3" fill="#F2A26B"/>'
    + '<path d="M18 48L27.2 36.4C28.1 35.3 29.6 35.3 30.5 36.4L36.8 44.2L39.8 40.6C40.7 39.5 42.2 39.5 43.1 40.6L46 44.2L46 48Z" fill="#D9693F"/>'
    + "</g>",
};

/** Backup: two clockwise sweep arcs with arrow heads around a platter. */
const backup: AppDesign = {
  plate: { from: "#57B4E8", to: "#2C7BB8" },
  body: (u) =>
    grad(`${u}b`, 0, 0, 0, 1, [
      { offset: 0, color: "#F0F8FF" },
      { offset: 1, color: "#C2E2F6" },
    ])
    + '<path d="M16.03 41.81A17 17 0 0 1 45.02 25.07" fill="none" stroke="#ffffff" opacity="0.9" stroke-width="4" stroke-linecap="round"/>'
    + '<path d="M47.98 30.19A17 17 0 0 1 18.98 46.93" fill="none" stroke="#ffffff" opacity="0.9" stroke-width="4" stroke-linecap="round"/>'
    + '<path d="M-3.4 -2.8L3.6 0L-3.4 2.8Z" transform="translate(45.02 25.07) rotate(50)" fill="#ffffff"/>'
    + '<path d="M-3.4 -2.8L3.6 0L-3.4 2.8Z" transform="translate(18.98 46.93) rotate(-130)" fill="#ffffff"/>'
    + `<circle cx="32" cy="37" r="9.5" fill="url(#${u}b)"/>`
    + '<circle cx="32" cy="37" r="6" fill="none" stroke="#2C7BB8" opacity="0.3" stroke-width="1.5"/>'
    + '<circle cx="32" cy="37" r="3.2" fill="#2C7BB8"/>',
};

/** App Center: a 2x2 tile mosaic, one solid tile carrying a plus. */
const appcenter: AppDesign = {
  plate: { from: "#6EC98A", to: "#35915A" },
  body: () =>
    '<rect x="17.45" y="17.85" width="13" height="13" rx="4" fill="#1E6B43" opacity="0.35"/>'
    + '<rect x="16.25" y="16.25" width="13" height="13" rx="4" fill="#ffffff" opacity="0.95"/>'
    + '<rect x="34.75" y="16.25" width="13" height="13" rx="4" fill="#ffffff" opacity="0.55"/>'
    + '<rect x="16.25" y="34.75" width="13" height="13" rx="4" fill="#ffffff" opacity="0.55"/>'
    + '<rect x="34.75" y="34.75" width="13" height="13" rx="4" fill="#1E6B43"/>'
    + '<rect x="39.4" y="38.9" width="3.7" height="9.7" rx="1.85" fill="#ffffff"/>'
    + '<rect x="36.4" y="41.9" width="9.7" height="3.7" rx="1.85" fill="#ffffff"/>',
};

/** Logs: a document sheet with a margin rule and four entry lines. */
const logs: AppDesign = {
  plate: { from: "#E5B45E", to: "#B87E28" },
  body: (u) =>
    grad(`${u}l`, 0, 0, 0, 1, [
      { offset: 0, color: "#FFFDF6" },
      { offset: 1, color: "#F3E6CB" },
    ])
    + '<rect x="19.5" y="15" width="28" height="38" rx="4" fill="#7A5310" opacity="0.3"/>'
    + `<rect x="18" y="13" width="28" height="38" rx="4" fill="url(#${u}l)"/>`
    + '<rect x="22" y="14" width="3.5" height="36" rx="1.75" fill="#D98A2B" opacity="0.6"/>'
    + '<rect x="29.5" y="19" width="12" height="2.6" rx="1.3" fill="#A9791F" opacity="0.8"/>'
    + '<rect x="29.5" y="26" width="12" height="2.6" rx="1.3" fill="#A9791F" opacity="0.55"/>'
    + '<rect x="29.5" y="33" width="8" height="2.6" rx="1.3" fill="#A9791F" opacity="0.55"/>'
    + '<rect x="29.5" y="40" width="12" height="2.6" rx="1.3" fill="#A9791F" opacity="0.8"/>',
};

/** Recycle bin: lidded tapering container with two pressed grooves. */
const recyclebin: AppDesign = {
  plate: { from: "#97A8BC", to: "#5C6E84" },
  body: (u) =>
    grad(`${u}r2`, 0, 0, 0, 1, [
      { offset: 0, color: "#F4F8FB" },
      { offset: 1, color: "#D6DFE9" },
    ])
    + grad(`${u}r1`, 0, 0, 0, 1, [
        { offset: 0, color: "#E9EFF6" },
        { offset: 1, color: "#C6D2DF" },
      ])
    + '<rect x="27.5" y="13.5" width="9" height="3.2" rx="1.6" fill="#EDF2F7"/>'
    + `<rect x="17" y="16.5" width="30" height="5" rx="2.5" fill="url(#${u}r2)"/>`
    + `<path d="M19 25L21.2 47.5C21.4 49.5 23.1 51 25.1 51L38.9 51C40.9 51 42.6 49.5 42.8 47.5L45 25Z" fill="url(#${u}r1)"/>`
    + '<rect x="19" y="25" width="26" height="2.4" fill="#5C6E84" opacity="0.3"/>'
    + '<rect x="27.3" y="30" width="2.6" height="15" rx="1.3" fill="#5C6E84" opacity="0.45"/>'
    + '<rect x="34.1" y="30" width="2.6" height="15" rx="1.3" fill="#5C6E84" opacity="0.45"/>',
};

const DESIGNS: Readonly<Record<DesignedAppId, AppDesign>> = {
  dashboard,
  files,
  settings,
  network,
  media,
  photos,
  backup,
  appcenter,
  logs,
  recyclebin,
};

/*
 * Icon packs (qna/07 §F/§J, bd naslo-g1ov): the DSH "a theme swaps the
 * artwork" idea, narrowed to what is honest in this codebase — packs are
 * BUILD-TIME TS modules, not runtime-uploaded SVG (each icon must be a
 * fresh-DOM factory so gradient ids stay instance-unique; parsing
 * untrusted SVG strings would need a sanitizer an admin console should
 * not carry). A pack MERGES over the default suite by app id: it may
 * replace one icon or all ten. Themes address packs through
 * ThemeDescriptor.iconPack; theme.ts applies the switch.
 */
export interface IconPack {
  readonly id: string;
  /** Partial overlay over the default suite (DESIGNED_APP_IDS keys). */
  readonly icons: { readonly [appId: string]: AppDesign | string };
}

/** "default" names the built-in suite and is not registrable. */
const DEFAULT_PACK_ID = "default";

const packs = new Map<string, IconPack>();

/** WhiteSur generic app artwork: branded Finder/App Store/player marks
 * are intentionally excluded. URLs are emitted by Vite as local assets. */
const WHITESUR_ICON_PACK: IconPack = {
  id: "whitesur",
  icons: {
    dashboard: whiteSurDashboard,
    files: whiteSurFiles,
    settings: whiteSurSettings,
    network: whiteSurNetwork,
    media: whiteSurMedia,
    backup: whiteSurBackup,
    appcenter: whiteSurAppCenter,
    logs: whiteSurLogs,
    recyclebin: whiteSurTrash,
  },
};

registerBuiltInIconPack();

function registerBuiltInIconPack(): void {
  packs.set(WHITESUR_ICON_PACK.id, WHITESUR_ICON_PACK);
}

let activePackId = DEFAULT_PACK_ID;

/** Registers (or replaces) one pack overlay. Ids are data, registration
 * order is irrelevant — activation is explicit via setActiveIconPack. */
export function registerIconPack(pack: IconPack): void {
  if (pack.id === DEFAULT_PACK_ID) {
    throw new Error("icons: 'default' is the reserved built-in pack id");
  }
  packs.set(pack.id, pack);
}

/** Switches the artwork source; unknown/absent ids fall back to the
 * built-in suite (a theme referencing a pack this build does not know
 * renders the default icons and keeps its stored id — the same
 * never-overwrite-the-preference semantics as unknown themes). */
export function setActiveIconPack(id?: string): void {
  activePackId = id !== undefined && packs.has(id) ? id : DEFAULT_PACK_ID;
}

export function activeIconPackId(): string {
  return activePackId;
}

/** Test isolation: back to exactly the built-in suite. */
export function resetIconPacksForTests(): void {
  packs.clear();
  registerBuiltInIconPack();
  activePackId = DEFAULT_PACK_ID;
}

function svgRoot(): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 64 64");
  svg.setAttribute("width", "64");
  svg.setAttribute("height", "64");
  return svg;
}

/**
 * Neutral fallback for unknown app ids: single-hue squircle with the
 * first letter of the id. Built via DOM text node (never interpolated
 * into markup) so arbitrary id strings cannot inject markup. Never
 * throws; an empty id renders "?".
 */
function renderPlaceholder(svg: SVGSVGElement, uid: string, appId: string): void {
  svg.innerHTML = plate(uid, { from: "#C9D0DB", to: "#98A1B0" }, "");
  const letter = (appId.trim().charAt(0) || "?").toUpperCase();
  const text = document.createElementNS(SVG_NS, "text");
  text.setAttribute("x", "32");
  text.setAttribute("y", "33");
  text.setAttribute("text-anchor", "middle");
  text.setAttribute("dominant-baseline", "central");
  text.setAttribute("font-family", "system-ui, sans-serif");
  text.setAttribute("font-size", "28");
  text.setAttribute("font-weight", "600");
  text.setAttribute("fill", "#ffffff");
  text.textContent = letter;
  svg.appendChild(text);
}

/** Builds one app icon instance. Resolution order: the active pack's
 * overlay for this id → the built-in design → the neutral placeholder
 * (unknown ids never throw). */
export function appIcon(appId: string): SVGSVGElement {
  const uid = nextUid();
  const svg = svgRoot();
  const overlay = packs.get(activePackId)?.icons[appId];
  const known = DESIGNED_APP_IDS.find((id) => id === appId);
  const design = overlay ?? (known !== undefined ? DESIGNS[known] : undefined);
  if (design === undefined) {
    renderPlaceholder(svg, uid, appId);
  } else if (typeof design === "string") {
    const image = document.createElementNS(SVG_NS, "image");
    image.setAttribute("x", "0");
    image.setAttribute("y", "0");
    image.setAttribute("width", "64");
    image.setAttribute("height", "64");
    image.setAttribute("preserveAspectRatio", "xMidYMid meet");
    image.setAttribute("href", design);
    svg.appendChild(image);
  } else {
    svg.innerHTML = plate(uid, design.plate, design.body(uid));
  }
  return svg;
}
