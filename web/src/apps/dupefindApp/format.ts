/*
 * dupefind-local byte formatter (naslo-z5cpk). Deliberately a
 * SELF-CONTAINED copy of the tiny formatter shape (the dashboardApp
 * precedent: an app-local pure helper is cheaper than a dependency on a
 * file under another app's write-set).
 *
 * Units are IEC (KiB/MiB/GiB/TiB) — server byte counts are powers of two
 * in this product's copy; values below 1 KiB stay EXACT ("123 B", never
 * a rounded fraction — a report about wasted space does not round).
 * Above that, one decimal, trailing ".0" trimmed.
 */
const UNITS = ["KiB", "MiB", "GiB", "TiB"] as const;

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "0 B";
  if (n < 1024) return `${n} B`;
  let value = n;
  let unitIndex = 0; // 0 → KiB after the first division
  while (value >= 1024 * 1024 && unitIndex < UNITS.length - 1) {
    value /= 1024;
    unitIndex += 1;
  }
  value /= 1024;
  const text = value >= 100 ? value.toFixed(0) : value.toFixed(1).replace(/\.0$/, "");
  return `${text} ${UNITS[unitIndex]}`;
}
