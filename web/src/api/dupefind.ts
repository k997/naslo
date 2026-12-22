/*
 * Dupefind client (naslo-z5cpk) — the duplicate-file scan faces over
 * internal/api/dupefind.go (that Go file is the single source of truth;
 * wire-pin tests in dupefind.test.ts).
 *
 * Routes (dupefind.go Handler):
 *
 *   POST /api/v1/files/dupefind/scans
 *        {rootIds:[spc-*], budget?} → 202 OperationView (kind
 *        files.dupefind.scan; NORMAL — no confirm leg). Idempotency-Key
 *        REQUIRED (client.ts stamps it on every unsafe method; the ledger
 *        replays a repeated (principal,key) with the SAME request shape and
 *        answers typed IDEMPOTENCY_KEY_REUSED for a drifted shape).
 *   GET  /api/v1/files/dupefind/scans/{uid}/groups?cursor&limit
 *        → {groups, nextCursor?, complete} (keyset on seq ascending —
 *        the scan's completion order).
 *   GET  /api/v1/files/dupefind/scans/{uid}/groups/{seq}/members?cursor&limit
 *        → {members, nextCursor?, complete} (keyset on seq — the group's
 *        (rootId,relPath) stable order).
 *   GET  /api/v1/files/dupefind/roots
 *        → {roots:[{id,name}]} (session principal's RW-covered spaces;
 *        per-subject filtering is assembly duty).
 *
 * Semantics pinned from the Go face (callers must not re-guess them):
 *   - progress/cancel are ZERO new faces: GET /operations/{uid} and POST
 *     /operations/{uid}/cancel (operations.ts) are the only observation
 *     and cancellation surfaces — the scan uid IS the operation uid.
 *   - ownership is anti-enumerable: unknown uid and a foreign scan answer
 *     the ONE typed NOT_FOUND — render, never retry.
 *   - budget axes may only TIGHTEN the defaults (0 = default; a value
 *     above the server ceiling answers typed SCHEMA_INVALID).
 *   - the scan is a REPORT: zero cleanup verbs exist on this face. keepSeq
 *     is a display-only suggestion marker (oldest mtime, ties broken by
 *     the smallest (rootId, relPath)).
 *   - result_json (once terminal) carries {truncated, truncatedBy,
 *     filesWalked, ...} — a truncated report is a DISCLOSURE, not a
 *     failure; the UI shows the disclosure bar, never folds it into an
 *     error.
 */
import { request } from "./client.ts";
import type { OperationView } from "./operations.ts";

/** POST route literal (internal/api/dupefind.go). */
export const DUPEFIND_SCANS_PATH = "/api/v1/files/dupefind/scans";
/** GET groups route literal (internal/api/dupefind.go). */
export const DUPEFIND_GROUPS_PATH = "/api/v1/files/dupefind/scans/{uid}/groups";
/** GET members route literal (internal/api/dupefind.go). */
export const DUPEFIND_MEMBERS_PATH = "/api/v1/files/dupefind/scans/{uid}/groups/{seq}/members";
/** GET roots route literal (internal/api/dupefind.go). */
export const DUPEFIND_ROOTS_PATH = "/api/v1/files/dupefind/roots";

/** The scan operation's kind word (files.Service KindDupefindScan). A pin,
 * not a helper: tests assert this exact word. */
export const DUPEFIND_SCAN_KIND = "files.dupefind.scan";

/** Request budget (api.DupefindBudgetWire; every axis optional, zero =
 * server default, negative/above-ceiling refused by the domain). */
export interface DupefindBudget {
  maxFiles?: number;
  maxHashBytes?: number;
  deadlineMs?: number;
}

/** POST /api/v1/files/dupefind/scans request body. */
export interface DupefindScanRequest {
  rootIds: string[];
  budget?: DupefindBudget;
}

/** One scan operation row: the operations face's OperationView reused
 * VERBATIM (the 202 answer IS the shared operation projection — a second
 * shape here would be a drift surface, not a convenience). */
export type DupefindScanView = OperationView;

/** The scan's business fact (domain DupefindResult, flat). truncatedBy is
 * one of maxFiles | maxHashBytes | deadline; absent = full observation. */
export interface DupefindScanResult {
  truncated: boolean;
  truncatedBy?: string;
  /** The scan engine (naslo-8youc): "builtin" | "fclones"; absent rows
   * predate the engine axis and read it back absent — 如实的版本事实,不
   * 回填冒充. fclonesVersion carries the binary's own version word;
   * fclonesSkipped counts report paths outside the authorized roots or
   * un-statable members (fail-closed removals, 0 = omitted). */
  engine?: string;
  fclonesVersion?: string;
  fclonesSkipped?: number;
  filesWalked: number;
  filesSizeClustered: number;
  filesPartiallyHashed: number;
  filesFullyHashed: number;
  skippedNonRegular: number;
  groupsFound: number;
  wastedBytes: number;
}

/** Extracts the scan's summary from a settled operation row. Before a
 * terminal state the row carries no result (fact absent, never a zero
 * stand-in) — undefined until settled. */
export function dupefindResultOf(op: DupefindScanView): DupefindScanResult | undefined {
  if (op.result === undefined || op.result === null) return undefined;
  return op.result as unknown as DupefindScanResult;
}

/** POST /api/v1/files/dupefind/scans — 202 + the queued operation row.
 * Typed refusals (unknown/unauthorized root folded NOT_FOUND, budget
 * SCHEMA_INVALID, IDEMPOTENCY_KEY_REUSED) surface as ApiError verbatim. */
export async function submitDupefindScan(req: DupefindScanRequest): Promise<DupefindScanView> {
  return request<DupefindScanView>(DUPEFIND_SCANS_PATH, {
    method: "POST",
    jsonBody: req,
  });
}

/** One duplicate-content group (api.DupefindGroupView projection). keepSeq
 * names the suggested-keep member's seq — display only. */
export interface DupefindGroup {
  seq: number;
  digest: string;
  size: number;
  count: number;
  wastedBytes: number;
  keepSeq: number;
}

/** One groups page. nextCursor is absent on an exhausted page (a complete
 * page carrying a cursor is a contract bug — the operations face's rule). */
export interface DupefindGroupsPage {
  groups: DupefindGroup[];
  nextCursor?: string;
  complete: boolean;
}

/** One group member file (api.DupefindMemberView projection; size/mtimeNs/
 * ino are the scan-time observations, not a frozen world). */
export interface DupefindMember {
  seq: number;
  rootId: string;
  relPath: string;
  size: number;
  mtimeNs: number;
  ino: number;
}

/** One members page. */
export interface DupefindMembersPage {
  members: DupefindMember[];
  nextCursor?: string;
  complete: boolean;
}

/** GET groups page (keyset on seq). cursor = the previous page's
 * nextCursor (decimal seq), absent = from the start. */
export async function listDupefindScanGroups(
  uid: string,
  opts: { cursor?: string; limit?: number; signal?: AbortSignal } = {},
): Promise<DupefindGroupsPage> {
  const params = new URLSearchParams();
  if (opts.cursor !== undefined && opts.cursor !== "") params.set("cursor", opts.cursor);
  if (opts.limit !== undefined) params.set("limit", String(opts.limit));
  const qs = params.toString();
  const path =
    DUPEFIND_GROUPS_PATH.replace("{uid}", encodeURIComponent(uid)) + (qs === "" ? "" : `?${qs}`);
  return request<DupefindGroupsPage>(path, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET members page of one group (keyset on seq). */
export async function listDupefindScanMembers(
  uid: string,
  groupSeq: number,
  opts: { cursor?: string; limit?: number; signal?: AbortSignal } = {},
): Promise<DupefindMembersPage> {
  const params = new URLSearchParams();
  if (opts.cursor !== undefined && opts.cursor !== "") params.set("cursor", opts.cursor);
  if (opts.limit !== undefined) params.set("limit", String(opts.limit));
  const qs = params.toString();
  const path =
    DUPEFIND_MEMBERS_PATH.replace("{uid}", encodeURIComponent(uid))
      .replace("{seq}", String(groupSeq)) + (qs === "" ? "" : `?${qs}`);
  return request<DupefindMembersPage>(path, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** One entry of the dupefind roots face (the submit flow's space picker
 * source; id is the spc-* addressing word). */
export interface DupefindRoot {
  id: string;
  name: string;
}

/** GET /api/v1/files/dupefind/roots — the session principal's RW-covered
 * spaces. An empty array is the honest empty state (no covered spaces). */
export async function listDupefindRoots(
  opts: { signal?: AbortSignal } = {},
): Promise<{ roots: DupefindRoot[] }> {
  return request<{ roots: DupefindRoot[] }>(DUPEFIND_ROOTS_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}
