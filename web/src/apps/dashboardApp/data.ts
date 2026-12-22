/*
 * Dashboard data module (naslo-9fl; reshaped for the §5 rewrite,
 * naslo-omsy): the dashboard's SELF-CONTAINED read layer. Content:
 *
 *  1. Re-export-free imports of the EXISTING api clients (read-only
 *     imports — src/api/*.ts content is not modifiable by this ticket):
 *     status (snapshot + history ring), storage (spaces/disks),
 *     storageTopology (deduped capacity aggregate).
 *
 *  2. Error + number presentation helpers (self-contained on purpose).
 *
 * Faces that used to be typed here now consume their landed shared
 * clients directly (the replacement this module's header always
 * anticipated): notifications and operations via api/notificationRecords.ts
 * + api/operations.ts (naslo-7m82 ④), the network observation via
 * api/network.ts (naslo-5i6j — its client landed, so the local duplicate
 * left), and the NAS identity via api/setup.ts.
 *
 * The key-services face left with the §5 rewrite: the spec's default
 * content is five blocks and services is not among them; the shared
 * api/services.ts client stays untouched for its other consumers.
 *
 * Honesty (standing rules): absence is typed as undefined/[] and stays
 * absent (UPS 未接 = nil ups → "未接"; empty temps = no sensors; empty
 * ring = no history yet). Errors are the typed ApiError envelope decoded
 * by client.ts; refuseOf keeps code+message verbatim for the in-place
 * error presentation.
 */
import { isApiError } from "../../api/client.ts";
import {
  getStatus,
  getStatusHistory,
  type StatusView,
  type StatusHistoryView,
} from "../../api/status.ts";
import { listSpaces, listDisks, type StorageSpacesResponse, type StorageDisksResponse } from "../../api/storage.ts";
import { getSpaceTopology, type StorageSpaceTopology } from "../../api/storageTopology.ts";

export type {
  StatusView,
  StatusHistoryView,
  StorageSpacesResponse,
  StorageDisksResponse,
  StorageSpaceTopology,
};

export { getStatus, getStatusHistory, listSpaces, listDisks, getSpaceTopology };

/* --- error + number presentation (self-contained on purpose) --------------- */

/** The typed refusal shape this module hands to the views. ApiError keeps
 * the server envelope verbatim; anything else (transport failure) renders
 * under the stable INTERNAL shape — never an invented reason. */
export interface Refusal {
  code: string;
  message: string;
}

export function refuseOf(e: unknown): Refusal {
  if (isApiError(e)) return { code: e.code, message: e.wire.message };
  return { code: "INTERNAL", message: String(e) };
}

/** Byte-size presentation (formatSize precedent): binary units, one
 * decimal below 100, integral from 100 up. Display formatting only —
 * the wire number stays authoritative. */
export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB", "PiB"] as const;
  let value = bytes;
  let unit: (typeof units)[number] | "B" = "B";
  for (const u of units) {
    if (value < 1024) break;
    value /= 1024;
    unit = u;
  }
  return `${value >= 100 ? Math.round(value) : value.toFixed(1)} ${unit}`;
}

/** One percentage presentation: one decimal + the unit sign. */
export function formatPercent(value: number): string {
  return `${value.toFixed(1)}%`;
}
