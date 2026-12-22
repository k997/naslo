/*
 * Path format conversions for the Files surfaces (naslo-3gf dedup; the
 * wire facts are pinned in api/files.ts and internal/api/files.go): the
 * UI speaks DISPLAY paths (absolute; "" or "/" = the root), the read
 * plane speaks WIRE paths (view-root-relative; "" = the root —
 * normalizeReadPath refuses absolute paths).
 *
 * This is its own module (rather than an export on filesApp or
 * transferRunner) because BOTH own one side of the boundary — filesApp
 * navigates/renders display paths and converts SSE event paths,
 * transferRunner uploads/downloads through wire paths — so the
 * conversion is a shared contract, not either file's private detail.
 * (The wire→display direction has a single consumer — filesApp's SSE
 * subtree match — and stays there as wireToDisplayPath.)
 */

/** Display path → wire path (root-relative; internal/api/files.go
 * normalizeReadPath refuses absolute paths, "" is the root). */
export function displayToWirePath(display: string): string {
  if (display === "" || display === "/") return "";
  return display.startsWith("/") ? display.slice(1) : display;
}

/** Display path join: a root dir ("" or "/") yields "/name", else
 * "dir/name". */
export function joinDisplayPath(dirDisplay: string, name: string): string {
  if (dirDisplay === "" || dirDisplay === "/") return `/${name}`;
  return `${dirDisplay}/${name}`;
}

/** Wire path of the directory an entry path sits in ("" = the view
 * root). Listing-scoped judgments (naslo-lh0b's thumbnail invalidation)
 * use it to tell the browsed directory's entries from other directories'
 * cached entries, which the listing is no evidence for. */
export function wireParentPath(wire: string): string {
  const idx = wire.lastIndexOf("/");
  return idx <= 0 ? "" : wire.slice(0, idx);
}

/** Display path of the directory a display object path sits in ("/" for
 * root-level objects; the display path is absolute). The mirror of
 * wireParentPath for the display vocabulary — rename-retry (naslo-w8r0v)
 * derives a record's containing directory from its stored display path. */
export function parentDisplayPath(display: string): string {
  const idx = display.lastIndexOf("/");
  if (idx <= 0) return "/";
  return display.slice(0, idx);
}
