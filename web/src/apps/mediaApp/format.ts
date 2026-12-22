/*
 * Media display helpers (naslo-6xx.6.1). Pure functions only: the wire
 * carries ticks (100ns units, the Jellyfin time unit projected through
 * api.MediaItemView.runtimeTicks/playbackPositionTicks and
 * MediaPlaybackRequest.startTimeTicks); the player and the detail view
 * need seconds and a compact label. No catalog lookups here — durations
 * are product data formatted mechanically (the files app renders sizes
 * the same way).
 */

/** Ticks (100ns) → seconds. 10^7 ticks per second. */
export function ticksToSeconds(ticks: number): number {
  return ticks / 10_000_000;
}

/** Seconds → ticks (inverse of ticksToSeconds; integral). */
export function secondsToTicks(seconds: number): number {
  return Math.round(seconds * 10_000_000);
}

/** Runtime label for one item: H:MM:SS when an hour or more, M:SS below
 * (compact and locale-free); "" for absent/non-positive runtime (the
 * field is omitempty on the wire). */
export function formatRuntimeTicks(ticks: number | undefined): string {
  if (ticks === undefined || ticks <= 0) return "";
  const total = Math.round(ticksToSeconds(ticks));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const ss = String(s).padStart(2, "0");
  if (h > 0) return `${h}:${String(m).padStart(2, "0")}:${ss}`;
  return `${m}:${ss}`;
}
