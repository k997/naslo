/*
 * Functional icon set (naslo-tksl): 24x24 stroke glyphs taken verbatim
 * from the Lucide icon collection (https://lucide.dev), lucide-static
 * v0.544.0, ISC License (https://lucide.dev/license). Per
 * docs/design/web-ui-spec.md §4 functional icons are Lucide only — no
 * other stroke library may be mixed in — and application icons live in
 * ./appIcons.ts, never here. Rendered as raw DOM: no npm dependency.
 *
 * Naslo name -> upstream Lucide glyph (v0.544.0):
 *   close          -> x              (window/action close)
 *   minimize       -> minus          (single horizontal line)
 *   maximize       -> square         (single box)
 *   restore        -> copy           (double box, window-restore sense)
 *   search         -> search
 *   bell           -> bell           (notification center)
 *   tasks          -> list-checks    (checked list = background tasks)
 *   chevron-down   -> chevron-down
 *   upload         -> upload
 *   download       -> download
 *   trash          -> trash-2
 *   plus           -> plus
 *   check          -> check
 *   alert-triangle -> triangle-alert
 *   info           -> info
 *   x-circle       -> circle-x
 *   refresh        -> refresh-cw
 *   external-link  -> external-link
 *   folder-open    -> folder-open     (files list empty state)
 *   chevron-left   -> chevron-left    (photo viewer prev)
 *   chevron-right  -> chevron-right   (photo viewer next)
 *   home           -> house           (media nav: Home)
 *   list-music     -> list-music      (media nav: Playlists)
 *   layers         -> layers          (media nav: Collections)
 *   library        -> library         (media nav: Libraries, library cards)
 *   heart          -> heart           (favorite badge)
 *   image-off      -> image-off       (missing-poster placeholder)
 *   pencil         -> pencil          (files context menu: rename)
 *   copy           -> copy            (files context menu: copy)
 *   folder-input   -> folder-input    (files context menu: move)
 *   file-archive   -> file-archive    (files context menu: extract)
 *   map            -> map             (photos nav: Map view, naslo-9o28c)
 *   zoom-in        -> zoom-in         (viewer zoom +, naslo-s5747)
 *   zoom-out       -> zoom-out        (viewer zoom −, naslo-s5747)
 *   eye-off        -> eye-off         (files hidden-files switch, naslo-btdnk)
 *
 * Presentation is fixed at viewBox "0 0 24 24", fill=none,
 * stroke=currentColor, stroke-width=1.75 (spec §4 default) with round
 * caps and joins; tint follows currentColor so themes own the color.
 * The SVG carries no title/aria attributes: callers own accessibility,
 * and per spec an icon must never be the only carrier of an important
 * state — state text and color channels always sit beside it.
 */

export type FunctionalIconName =
  | "close"
  | "minimize"
  | "maximize"
  | "restore"
  | "search"
  | "bell"
  | "tasks"
  | "chevron-down"
  | "chevron-left"
  | "chevron-right"
  | "upload"
  | "download"
  | "trash"
  | "plus"
  | "check"
  | "alert-triangle"
  | "info"
  | "x-circle"
  | "refresh"
  | "external-link"
  | "folder-open"
  | "home"
  | "list-music"
  | "layers"
  | "library"
  | "heart"
  | "image-off"
  | "list"
  | "layout-grid"
  | "eye"
  | "folder"
  | "file"
  | "monitor"
  | "hard-drive"
  | "network"
  | "users"
  | "shield"
  | "activity"
  | "share"
  | "server"
  | "settings-2"
  | "user"
  | "log-out"
  | "pencil"
  | "copy"
  | "scissors"
  | "folder-input"
  | "file-archive"
  | "map"
  | "zoom-in"
  | "zoom-out"
  | "eye-off";

export const FUNCTIONAL_ICON_NAMES: readonly FunctionalIconName[] = [
  "close",
  "minimize",
  "maximize",
  "restore",
  "search",
  "bell",
  "tasks",
  "chevron-down",
  "chevron-left",
  "chevron-right",
  "upload",
  "download",
  "trash",
  "plus",
  "check",
  "alert-triangle",
  "info",
  "x-circle",
  "refresh",
  "external-link",
  "folder-open",
  "home",
  "list-music",
  "layers",
  "library",
  "heart",
  "image-off",
  "list",
  "layout-grid",
  "eye",
  "folder",
  "file",
  "monitor",
  "hard-drive",
  "network",
  "users",
  "shield",
  "activity",
  "share",
  "server",
  "settings-2",
  "user",
  "log-out",
  "pencil",
  "copy",
  "scissors",
  "folder-input",
  "file-archive",
  "map",
  "zoom-in",
  "zoom-out",
  "eye-off",
];

const SVG_NS = "http://www.w3.org/2000/svg";
const DEFAULT_SIZE = 18;

/** Verbatim Lucide inner markup, lucide-static v0.544.0 (ISC). */
const GLYPHS: Readonly<Record<FunctionalIconName, string>> = {
  close: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  minimize: '<path d="M5 12h14"/>',
  maximize: '<rect width="18" height="18" x="3" y="3" rx="2"/>',
  restore:
    '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/>'
    + '<path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  search: '<path d="m21 21-4.34-4.34"/><circle cx="11" cy="11" r="8"/>',
  bell:
    '<path d="M10.268 21a2 2 0 0 0 3.464 0"/>'
    + '<path d="M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/>',
  tasks:
    '<path d="M13 5h8"/><path d="M13 12h8"/><path d="M13 19h8"/>'
    + '<path d="m3 17 2 2 4-4"/><path d="m3 7 2 2 4-4"/>',
  "chevron-down": '<path d="m6 9 6 6 6-6"/>',
  "chevron-left": '<path d="m15 18-6-6 6-6"/>',
  "chevron-right": '<path d="m9 18 6-6-6-6"/>',
  upload:
    '<path d="M12 3v12"/><path d="m17 8-5-5-5 5"/>'
    + '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/>',
  download:
    '<path d="M12 15V3"/><path d="m7 10 5 5 5-5"/>'
    + '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/>',
  trash:
    '<path d="M10 11v6"/><path d="M14 11v6"/>'
    + '<path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/>'
    + '<path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>',
  plus: '<path d="M5 12h14"/><path d="M12 5v14"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  "alert-triangle":
    '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/>'
    + '<path d="M12 9v4"/><path d="M12 17h.01"/>',
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  "x-circle":
    '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6"/><path d="m9 9 6 6"/>',
  refresh:
    '<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/>'
    + '<path d="M21 3v5h-5"/>'
    + '<path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/>'
    + '<path d="M8 16H3v5"/>',
  "external-link":
    '<path d="M15 3h6v6"/><path d="M10 14 21 3"/>'
    + '<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
  "folder-open":
    '<path d="m6 14 1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2"/>',
  home:
    '<path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8"/>'
    + '<path d="M3 10a2 2 0 0 1 .709-1.528l7-6a2 2 0 0 1 2.582 0l7 6A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  "list-music":
    '<path d="M16 5H3"/><path d="M11 12H3"/><path d="M11 19H3"/>'
    + '<path d="M21 16V5"/><circle cx="18" cy="16" r="3"/>',
  layers:
    '<path d="M12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z"/>'
    + '<path d="M2 12a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 12"/>'
    + '<path d="M2 17a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 17"/>',
  library:
    '<path d="m16 6 4 14"/><path d="M12 6v14"/><path d="M8 8v12"/><path d="M4 4v16"/>',
  heart:
    '<path d="M2 9.5a5.5 5.5 0 0 1 9.591-3.676.56.56 0 0 0 .818 0A5.49 5.49 0 0 1 22 9.5c0 2.29-1.5 4-3 5.5l-5.492 5.313a2 2 0 0 1-3 .019L5 15c-1.5-1.5-3-3.2-3-5.5"/>',
  "image-off":
    '<line x1="2" x2="22" y1="2" y2="22"/><path d="M10.41 10.41a2 2 0 1 1-2.83-2.83"/>'
    + '<line x1="13.5" x2="6" y1="13.5" y2="21"/><line x1="18" x2="21" y1="12" y2="15"/>'
    + '<path d="M3.59 3.59A1.99 1.99 0 0 0 3 5v14a2 2 0 0 0 2 2h14c.55 0 1.052-.22 1.41-.59"/>'
    + '<path d="M21 15V5a2 2 0 0 0-2-2H9"/>',
  list:
    '<path d="M3 5h.01"/><path d="M3 12h.01"/><path d="M3 19h.01"/>'
    + '<path d="M8 5h13"/><path d="M8 12h13"/><path d="M8 19h13"/>',
  "layout-grid":
    '<rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/>'
    + '<rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/>',
  eye:
    '<path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"/>'
    + '<circle cx="12" cy="12" r="3"/>',
  folder:
    '<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>',
  file:
    '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>',
  monitor:
    '<rect width="20" height="14" x="2" y="3" rx="2"/><path d="M8 21h8"/><path d="M12 17v4"/>',
  "hard-drive":
    '<line x1="22" x2="2" y1="12" y2="12"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11Z"/><line x1="6" x2="6.01" y1="16" y2="16"/><line x1="10" x2="10.01" y1="16" y2="16"/>',
  network:
    '<rect x="16" y="16" width="6" height="6" rx="1"/><rect x="2" y="16" width="6" height="6" rx="1"/><rect x="9" y="2" width="6" height="6" rx="1"/><path d="M5 16v-3a1 1 0 0 1 1-1h12a1 1 0 0 1 1 1v3"/><path d="M12 12V8"/>',
  users:
    '<path d="M16 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="10" cy="7" r="4"/><path d="M20 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>',
  shield:
    '<path d="M12 22s8-4 8-11V5l-8-3-8 3v6c0 7 8 11 8 11Z"/><path d="m9 12 2 2 4-4"/>',
  activity:
    '<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>',
  share:
    '<circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><path d="m8.59 13.51 6.83 3.98"/><path d="m15.41 6.51-6.82 3.98"/>',
  server:
    '<rect width="20" height="8" x="2" y="3" rx="2"/><rect width="20" height="8" x="2" y="13" rx="2"/><path d="M6 7h.01"/><path d="M6 17h.01"/>',
  "settings-2":
    '<path d="M20 7h-9"/><path d="M14 17H5"/><circle cx="17" cy="17" r="3"/><circle cx="7" cy="7" r="3"/>',
  user:
    '<path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>',
  "log-out":
    '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" x2="9" y1="12" y2="12"/>',
  // naslo-9o28c (Files 直接操作): Files 上下文菜单的重命名/复制/移动/解压。
  // 路径逐字取自 lucide-static v0.544.0(ISC)。
  pencil:
    '<path d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"/><path d="m15 5 4 4"/>',
  copy:
    '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  // naslo-g30og (Files 剪贴板): Cut 动词的剪刀。路径逐字取自 lucide-static
  // v0.544.0(ISC)。
  scissors:
    '<circle cx="6" cy="6" r="3"/><path d="M8.12 8.12 12 12"/><path d="M20 4 8.12 15.88"/><circle cx="6" cy="18" r="3"/><path d="M14.8 14.8 20 20"/>',
  "folder-input":
    '<path d="M2 9V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H20a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-1"/><path d="M2 13h10"/><path d="m9 16 3-3-3-3"/>',
  "file-archive":
    '<path d="M10 12v-1"/><path d="M10 18v-2"/><path d="M10 7V6"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M15.5 22H18a2 2 0 0 0 2-2V7l-5-5H6a2 2 0 0 0-2 2v16a2 2 0 0 0 .274 1.01"/><circle cx="10" cy="20" r="2"/>',
  // naslo-9o28c (photos tab 图标): Map 视图。路径逐字取自 lucide-static
  // v0.544.0(ISC)。
  map:
    '<path d="M14.106 5.553a2 2 0 0 0 1.788 0l3.659-1.83A1 1 0 0 1 21 4.619v12.764a1 1 0 0 1-.553.894l-4.553 2.277a2 2 0 0 1-1.788 0l-4.212-2.106a2 2 0 0 0-1.788 0l-3.659 1.83A1 1 0 0 1 3 19.381V6.618a1 1 0 0 1 .553-.894l4.553-2.277a2 2 0 0 1 1.788 0z"/>'
    + '<path d="M15 5.764v15"/>'
    + '<path d="M9 3.236v15"/>',
  // naslo-s5747 (viewer 残留文本字形 → Lucide):photos/pdf viewer 的缩放
  // 放大/缩小按钮。路径逐字取自 lucide-static v0.544.0(ISC)。
  "zoom-in":
    '<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/>'
    + '<line x1="11" x2="11" y1="8" y2="14"/><line x1="8" x2="14" y1="11" y2="11"/>',
  "zoom-out":
    '<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/>'
    + '<line x1="8" x2="14" y1="11" y2="11"/>',
  "eye-off":
    '<path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"/>'
    + '<path d="M14.084 14.158a3 3 0 0 1-4.242-4.242"/>'
    + '<path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"/>'
    + '<path d="m2 2 20 20"/>',
};

/** Builds one icon instance sized `size` (default 18, spec §4 range 18-20). */
export function functionalIcon(
  name: FunctionalIconName,
  opts?: { size?: number },
): SVGSVGElement {
  const size = opts?.size ?? DEFAULT_SIZE;
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("width", String(size));
  svg.setAttribute("height", String(size));
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.75");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.innerHTML = GLYPHS[name];
  return svg;
}
