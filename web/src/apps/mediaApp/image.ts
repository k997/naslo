/**
 * Build the bounded Jellyfin 12.1 image sizing query for a Naslo resource
 * ticket. The opaque ticket keeps the upstream route private; its `tag`
 * query remains in the browser URL as Jellyfin's cache key.
 */
export function scaledMediaImageURL(
  resourceURL: string | undefined,
  cssWidth: number,
  cssHeight: number,
  dpr = typeof window === "undefined" ? 1 : window.devicePixelRatio || 1,
): string | null {
  if (resourceURL === undefined || resourceURL === "") return null;
  const base = typeof window === "undefined" ? "http://localhost" : window.location.origin;
  let url: URL;
  try {
    url = new URL(resourceURL, base);
  } catch {
    return null;
  }
  // A tagless URL cannot safely use Jellyfin's image cache contract.
  if (!url.searchParams.get("tag")) return null;
  const scale = Number.isFinite(dpr) && dpr > 0 ? dpr : 1;
  const width = Math.ceil(Math.min(16384, Math.max(1, cssWidth) * scale));
  const height = Math.ceil(Math.min(16384, Math.max(1, cssHeight) * scale));
  url.searchParams.set("fillWidth", String(width));
  url.searchParams.set("fillHeight", String(height));
  url.searchParams.set("quality", "96");
  return `${url.pathname}${url.search}${url.hash}`;
}
