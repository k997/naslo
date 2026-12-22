/*
 * External backup discovery/import client (naslo-6yco). The wire contract
 * is pinned field-for-field against internal/api/externaldiscovery.go and
 * docs/api/openapi.yaml (externalDiscoveriesScan / externalDiscoveryImport);
 * externalDiscovery.test.ts is the executable spec — if either side
 * drifts it goes red by construction.
 *
 * Route (externaldiscovery.go Handler):
 *
 *   GET  /api/v1/protection/external/discoveries                       → ExternalDiscoveriesView
 *   POST /api/v1/protection/external/discoveries/{discoveryUid}/import → BackupTaskView (201)
 *
 * Honesty contract (naslo-6yco, dpt.9 判定表 — protectionView renders
 * these facts; this client only carries them):
 *   - A discovery row is NOT a registered row: it carries only
 *     importable/importVerdict. No "verified repository" fact exists on
 *     this wire, and this client invents none — discovery rows never
 *     merge into a registered-repository list.
 *   - Every verdict word (DISCOVERY_*) and channel reason word
 *     (AVAILABLE/BINARY_ABSENT/NO_FILES/PARSER_UNPINNED/SCAN_FAILED/
 *     TRUNCATED) passes through VERBATIM — the client never normalizes,
 *     translates, or hides a wire word.
 *   - Import carries {name} and nothing else (additionalProperties:false):
 *     source/target/schedule/retention are the server's live
 *     re-derivation. The 201 BackupTaskView pins the dpt.9 ruling —
 *     schedule "{}" (manual) + retention "{}" (off): an import never
 *     schedules anything; automatic runs require an explicitly
 *     configured schedule.
 *   - The unwired surface is a typed 409 (fail-closed), never a 200
 *     empty set: code EXTERNAL_UNSUPPORTED +
 *     details.reason EXTERNAL_DISCOVERY_NOT_WIRED, both verbatim.
 *
 * Transport (naslo-gc83): both verbs ride client.ts's request() — the
 * ONE HTTP boundary (README「API client 单一边界」) — so CSRF, the
 * Idempotency-Key rule, same-origin credentials, signal/keepalive and
 * the 401 event hook (session death tears the shell down to login) all
 * behave exactly like every other face; the old face-private fetch
 * duplicated none of that (its 401 never raised the event — a half-dead
 * shell until some other request happened to refuse). The face keeps
 * only its own error TYPE: EXTERNAL_UNSUPPORTED joined client.ts's
 * declared ApiErrorCode union (internal/domain/protection/external.go
 * init, 409 BLOCKED), so the shared decoder keeps the code AND its
 * details verbatim — DiscoveryApiError below carries them unchanged,
 * and protectionView renders the reason word byte-for-byte. Two verbs
 * only — scan and import; no contract-external verbs are prebuilt.
 */
import { ApiError, request } from "./client.ts";

export const EXTERNAL_DISCOVERIES_PATH = "/api/v1/protection/external/discoveries";

/** Import route (externaldiscovery.go literal); the UID is path-escaped —
 * an old UID that drifted answers 404 server-side, the client never
 * guesses. */
export function externalDiscoveryImportPath(discoveryUid: string): string {
  return `${EXTERNAL_DISCOVERIES_PATH}/${encodeURIComponent(discoveryUid)}/import`;
}

/** dpt.9 import-verdict words (openapi ExternalBackupDiscoveryView
 * .importVerdict enum; internal/domain/protection/external_discovery.go
 * 判定表). Closed list pinned by the wire test; a word outside it is wire
 * drift and still renders verbatim (only the explanation note is
 * word-keyed). */
export const DISCOVERY_IMPORT_VERDICTS = [
  "DISCOVERY_IMPORTABLE",
  "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT",
  "DISCOVERY_NOT_A_BACKUP_TASK",
  "DISCOVERY_REPO_FORM_ABSENT",
  "DISCOVERY_SOURCE_SHAPE_UNSUPPORTED",
  "DISCOVERY_SOURCE_OUTSIDE_TASK_VOCABULARY",
  "DISCOVERY_TARGET_OUTSIDE_TASK_VOCABULARY",
  "DISCOVERY_RCLONE_CHANNEL_UNPINNED",
  "DISCOVERY_NOT_UNDERSTOOD",
] as const;

export type DiscoveryImportVerdict = (typeof DISCOVERY_IMPORT_VERDICTS)[number];

/** The only verdict an import button may key on (naslo-6yco ②). */
export const DISCOVERY_IMPORTABLE: DiscoveryImportVerdict = "DISCOVERY_IMPORTABLE";

/** Channel availability words (openapi
 * ExternalDiscoveryChannelView.reason enum; the channel's own usability
 * facts — degradations surface, never hide the channel). */
export const DISCOVERY_CHANNEL_REASONS = [
  "AVAILABLE",
  "BINARY_ABSENT",
  "NO_FILES",
  "PARSER_UNPINNED",
  "SCAN_FAILED",
  "TRUNCATED",
] as const;

export type DiscoveryChannelReason = (typeof DISCOVERY_CHANNEL_REASONS)[number];

/** The unwired surface's typed refusal pair (fail-closed 409). */
export const DISCOVERY_NOT_WIRED_CODE = "EXTERNAL_UNSUPPORTED";
export const DISCOVERY_NOT_WIRED_REASON = "EXTERNAL_DISCOVERY_NOT_WIRED";

/** One discovered backup-command line (api.ExternalBackupDiscoveryView).
 * `line` is the host's text VERBATIM — credentials referenced inside it
 * are never read or resolved by anyone. state: PARSED | OPAQUE. */
export interface ExternalBackupDiscoveryRow {
  uid: string;
  channel: string;
  origin: string;
  line: string;
  engine?: string;
  subCommand?: string;
  state: string;
  sources?: string[];
  target?: string;
  scheduleWord?: string;
  importable: boolean;
  importVerdict: string;
  observedAt: string;
}

/** One channel's inventory row (api.ExternalDiscoveryChannelView).
 * reason is the closed availability vocabulary above; unrecognized lines
 * are counted, never projected (the view declares what it does not
 * show). */
export interface ExternalDiscoveryChannelRow {
  channel: string;
  available: boolean;
  reason: string;
  detail?: string;
  linesSeen: number;
  rowsEmitted: number;
  unrecognized: number;
}

/** The scan answer (api.ExternalDiscoveriesView): discovery rows + one
 * inventory row per wired channel. Zero rows / zero channels is a
 * normal 200 answer ([]), not an error. */
export interface ExternalDiscoveriesScanView {
  discoveries: ExternalBackupDiscoveryRow[];
  channels: ExternalDiscoveryChannelRow[];
}

/** The imported task projection (api.BackupTaskView). schedule/retention
 * are the server's canonical single-line JSON, verbatim — "{}" per the
 * dpt.9 import ruling. */
export interface ImportedBackupTaskView {
  uid: string;
  name: string;
  source: string;
  target: string;
  schedule: string;
  retention: string;
  enabled: boolean;
  lastScheduledSlot?: string;
  createdAt: string;
  updatedAt: string;
}

/** One decoded nasd refusal envelope, kept verbatim (code/message/
 * details). Structurally the Refusal shape ui/refusal.ts renders. */
export interface DiscoveryWireError {
  code: string;
  message: string;
  details?: Record<string, string>;
}

/** The typed error every call of this face rejects with. Structurally
 * ApiError's decoded envelope (status + verbatim code/message/details),
 * carried under this face's own name so discoveryNotWired and the view's
 * refusal extraction stay keyed to the discovery vocabulary. The face's
 * codes are all in client.ts's declared union (EXTERNAL_UNSUPPORTED
 * included, naslo-gc83), so the shared decoder keeps them byte-for-byte;
 * a future undeclared code collapses to the shared INTERNAL drift shape
 * like on every other face (files.ts fileErrorCode documents the union
 * lag convention). */
export class DiscoveryApiError extends Error {
  readonly status: number;
  readonly wire: DiscoveryWireError;

  constructor(status: number, wire: DiscoveryWireError) {
    super(wire.message);
    this.name = "DiscoveryApiError";
    this.status = status;
    this.wire = wire;
  }
}

export function isDiscoveryApiError(e: unknown): e is DiscoveryApiError {
  return e instanceof DiscoveryApiError;
}

/** True ONLY for the fail-closed unwired surface: 409 + code
 * EXTERNAL_UNSUPPORTED + details.reason EXTERNAL_DISCOVERY_NOT_WIRED,
 * all verbatim. Any other 409 (e.g. a verdict-word import refusal) is a
 * refusal, not an honest absence. */
export function discoveryNotWired(e: unknown): boolean {
  if (!isDiscoveryApiError(e)) return false;
  return (
    e.status === 409 &&
    e.wire.code === DISCOVERY_NOT_WIRED_CODE &&
    e.wire.details?.["reason"] === DISCOVERY_NOT_WIRED_REASON
  );
}

/** The face's transport (naslo-gc83): client.ts request() carries the
 * wire (CSRF echo on unsafe methods, Idempotency-Key on mutations,
 * same-origin credentials, the 401 event hook); the face keeps its own
 * error TYPE so the verbatim code/message/details vocabulary stays this
 * file's contract. EXTERNAL_UNSUPPORTED is in the client's declared
 * union, so the shared decoder hands it through untouched. GET and POST
 * only — the two contract verbs. */
async function discoveryRequest<T>(
  path: string,
  method: "GET" | "POST",
  jsonBody?: unknown,
): Promise<T> {
  try {
    return await request<T>(path, {
      method,
      ...(jsonBody !== undefined ? { jsonBody } : {}),
    });
  } catch (e) {
    if (e instanceof ApiError) {
      // Same shape, face-owned name: status + wire envelope verbatim
      // (including the INTERNAL collapse client.ts already applied to a
      // non-envelope body — reasons are never invented here either).
      throw new DiscoveryApiError(e.status, e.wire);
    }
    throw e;
  }
}

/** GET /api/v1/protection/external/discoveries — the live re-derivation
 * over every wired channel (pure read, zero persistence). */
export function externalDiscoveriesScan(): Promise<ExternalDiscoveriesScanView> {
  return discoveryRequest<ExternalDiscoveriesScanView>(EXTERNAL_DISCOVERIES_PATH, "GET");
}

/** POST /api/v1/protection/external/discoveries/{discoveryUid}/import —
 * writes one IMPORTABLE discovery row as a Backup Task. {name} is the
 * only client-carried field; the server re-derives and re-judges the row
 * live, so a drifted or non-importable row is refused typed (409 with
 * the verdict word verbatim) and an old UID answers 404. Import never
 * runs anything discovered. */
export function externalDiscoveryImport(
  discoveryUid: string,
  name: string,
): Promise<ImportedBackupTaskView> {
  return discoveryRequest<ImportedBackupTaskView>(
    externalDiscoveryImportPath(discoveryUid),
    "POST",
    { name },
  );
}
