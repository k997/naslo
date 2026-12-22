/*
 * System status read client (naslo-53j.6 System Overview tab) over
 * internal/api/status.go (naslo-0t4.2) — that Go file is the single
 * source of truth; the wire-pin tests (status.test.ts) go red by
 * construction if either side drifts.
 *
 * Route (status.go Handler):
 *
 *   GET /api/v1/status → StatusView
 *
 * Three-state discipline (status.go header):
 *   - fresh observation        → 200 + the snapshot;
 *   - observation unknown      → 409 OBSERVATION_STALE ("poll again
 *     shortly" — polling again IS the legal path; the view renders the
 *     typed refusal and lets the user reload, never fabricates a zero);
 *   - observation failed       → the domain's typed refusal verbatim.
 *
 * Absence vocabulary (status.go header, projected verbatim):
 * cpuPercent/mem are nil, temps is an empty set, ups is nil — all legal
 * "this axis was not observable in this sample" forms (first sample has
 * no CPU baseline, the host has no thermal zones, no UPS source is
 * configured). The client never folds an absent field into zero and
 * never invents a placeholder reading.
 */
import { request } from "./client.ts";

/** GET /api/v1/status (internal/api/status.go route literal). */
export const STATUS_PATH = "/api/v1/status";

/** Memory ledger (status.go MemView; available-basis: used = total -
 * available). Always present when mem is present (no omitempty). */
export interface StatusMem {
  totalBytes: number;
  availableBytes: number;
  usedBytes: number;
}

/** One thermal zone reading (status.go TempView). type is omitempty
 * server-side — absent means the host carries no type description. */
export interface StatusTemp {
  name: string;
  type?: string;
  celsius: number;
}

/** One UPS observation (status.go UpsView). condition is the domain
 * vocabulary (ONLINE/ON_BATTERY/LOW_BATTERY/FORCED_SHUTDOWN/UNKNOWN)
 * rendered verbatim; reason is only present when condition is UNKNOWN. */
export interface StatusUps {
  condition: string;
  onBattery: boolean;
  upsName?: string;
  reason?: string;
}

/** One health snapshot (field-for-field with api.StatusView,
 * status.go:50-64). collectedAt is the freshness anchor; cpuPercent and
 * mem are omitempty (absent = not observable this sample); temps is
 * always an array server-side ([] when nothing is readable); notes
 * carry absence/partial-failure reasons (diagnostics, verbatim). */
export interface StatusView {
  collectedAt: string;
  cpuPercent?: number;
  mem?: StatusMem;
  temps: StatusTemp[];
  /** Disk health/temperature observations (naslo-jaq). Always an array
   * server-side; [] = the disk observation channel is absent (smartctl
   * missing, not completed yet, or no disks) — the reason goes to notes. */
  disks: StatusDisk[];
  ups?: StatusUps;
  notes?: string[];
}

/** GET /api/v1/status — the freshest health snapshot. Typed refusals
 * (OBSERVATION_STALE included) surface as ApiError with the server
 * envelope verbatim; the caller renders them in place and may simply
 * poll again — that is the face's own contract, not a blind retry. */
export function getStatus(): Promise<StatusView> {
  return request<StatusView>(STATUS_PATH);
}

/** One disk observation (status.go DiskView, naslo-jaq). The absence
 * vocabulary is per-axis: temperatureCelsius/healthPassed undefined =
 * "not observable in this round" (the reason is in detail); a 0 reading
 * is a REAL device-reported reading (virtio machines report 0), never
 * folded into absence. */
export interface StatusDisk {
  device: string;
  temperatureCelsius?: number;
  healthPassed?: boolean;
  detail?: string;
}

/** One history sample (status.go StatusSampleView, naslo-jaq). Same
 * per-axis absence vocabulary as the snapshot: undefined = that axis was
 * not observable in that sample; tempMax is the sample's hottest zone
 * (absent when the host reports no sensors). */
export interface StatusHistorySample {
  collectedAt: string;
  cpuPercent?: number;
  mem?: StatusMem;
  tempMax?: number;
}

/** The short-term resource history (status.go StatusHistoryView).
 * Samples ascend (oldest first); the ring is process memory — empty
 * after a restart, and an EMPTY array is the honest "none yet". */
export interface StatusHistoryView {
  samples: StatusHistorySample[];
}

/** GET /api/v1/status/history (status.go route literal). An empty ring
 * answers 200 + [] — history is accumulated, not owed. */
export const STATUS_HISTORY_PATH = "/api/v1/status/history";

export function getStatusHistory(): Promise<StatusHistoryView> {
  return request<StatusHistoryView>(STATUS_HISTORY_PATH);
}
