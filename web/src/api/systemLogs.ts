/*
 * System-logs read client (naslo-j7ic, qna/03 §B4) over
 * internal/api/logs.go — that Go file is the single source of truth; the
 * wire-pin tests (systemLogs.test.ts) go red by construction if either
 * side drifts.
 *
 * Route (logs.go Handler):
 *
 *   GET /api/v1/system-logs → SystemLogPage
 *
 *     journal tail read, entries newest → oldest. scope is REQUIRED
 *     (closed words nas/managed); unit filters (scope=nas: optional —
 *     absent merges the NAS's own units; scope=managed: required and
 *     must be a currently managed unit); level is the journal priority
 *     CAP word (err → err and more severe); from/until are canonical UTC
 *     instants (until = the previous page's last row, an EXCLUSIVE
 *     cursor); limit is [1,200] at the transport (domain MaxLimit).
 *     partial=true declares the page itself truncated at the helper's
 *     capture budget (hasMore may then understate — the page says so
 *     instead of pretending completeness).
 *
 *     There is deliberately NO streaming/SSE leg on this face and NO
 *     host-wide-journal scope word (§B4 keeps the full host log behind
 *     "advanced viewing", outside this contract) — the client invents
 *     neither.
 *
 * Authorization is the server's admin gate (non-admin → 403
 * PERMISSION_DENIED verbatim); vocabulary/unit-membership/time-format
 * judgement is the domain's single point — this client passes the filter
 * words through VERBATIM and renders typed refusals in place, never
 * pre-validating with a copied vocabulary (the frozen words below exist
 * for option LABELING only, notificationRecords.ts discipline).
 */
import { ApiError } from "./client.ts";
import { request } from "./managerPlane.ts";

/** GET /api/v1/system-logs (logs.go route literal). */
export const SYSTEM_LOGS_PATH = "/api/v1/system-logs";

/** Frozen scope vocabulary (openapi enum = logs.ScopeNAS/ScopeManaged).
 * For selector options; any other wire word still renders verbatim. */
export const SYSTEM_LOG_SCOPES = ["nas", "managed"] as const;
export type SystemLogScope = (typeof SYSTEM_LOG_SCOPES)[number];

/** Frozen journal priority vocabulary (openapi enum =
 * helper.ValidateJournalPriority's words, emerg..debug). For selector
 * options; the single word on the wire keeps its cap semantics. */
export const SYSTEM_LOG_LEVELS = [
  "emerg",
  "alert",
  "crit",
  "err",
  "warning",
  "notice",
  "info",
  "debug",
] as const;
export type SystemLogLevel = (typeof SYSTEM_LOG_LEVELS)[number];

/** One journal line (logs.go SystemLogEntry, field-for-field). message is
 * the journal MESSAGE verbatim — non-UTF-8 bytes arrive as an explicit
 * "base64:" encoding, never a guessed literal. */
export interface SystemLogEntry {
  at: string;
  message: string;
}

/** One page (logs.go SystemLogPage). unit/nextUntil are omitempty on the
 * wire: an absent fact stays absent, never a zero-value stand-in. */
export interface SystemLogPage {
  scope: string;
  unit?: string;
  entries: SystemLogEntry[];
  hasMore: boolean;
  nextUntil?: string;
  partial: boolean;
}

/** GET /api/v1/system-logs query parameters. scope is required; every
 * other axis is optional and an omitted/empty axis is the domain's
 * wildcard. */
export interface SystemLogsQuery {
  scope: string;
  unit?: string;
  level?: string;
  from?: string;
  /** Pagination cursor: the previous page's nextUntil (older-than,
   * exclusive). */
  until?: string;
  /** Page size; 0/omitted = the domain default (50), out-of-range is a
   * typed SCHEMA_INVALID the caller renders verbatim. */
  limit?: number;
}

function buildListPath(query: SystemLogsQuery): string {
  const params = new URLSearchParams();
  params.set("scope", query.scope);
  if (query.unit !== undefined && query.unit !== "") params.set("unit", query.unit);
  if (query.level !== undefined && query.level !== "") params.set("level", query.level);
  if (query.from !== undefined && query.from !== "") params.set("from", query.from);
  if (query.until !== undefined && query.until !== "") params.set("until", query.until);
  if (query.limit !== undefined) params.set("limit", String(query.limit));
  const qs = params.toString();
  return qs === "" ? SYSTEM_LOGS_PATH : `${SYSTEM_LOGS_PATH}?${qs}`;
}

/** Client-side envelope classification: a 200 whose body is not the
 * contracted shape is wire drift, NOT data — raised as the documented
 * client-side INTERNAL refusal so a poison payload never reaches the
 * page dressed as an empty journal. */
function requireEnvelope(value: unknown, fields: string[]): Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new ApiError(500, { code: "INTERNAL", message: "system logs: malformed page envelope" });
  }
  const env = value as Record<string, unknown>;
  for (const field of fields) {
    const ok =
      field === "entries"
        ? Array.isArray(env[field])
        : typeof env[field] === "string" || typeof env[field] === "boolean";
    if (!ok) {
      throw new ApiError(500, {
        code: "INTERNAL",
        message: "system logs: malformed page envelope",
        details: { field },
      });
    }
  }
  return env;
}

/** GET /api/v1/system-logs — one page, newest first. Typed refusals
 * (PERMISSION_DENIED for a non-admin, NOT_FOUND for an unlisted unit,
 * SCHEMA_INVALID for an out-of-vocabulary filter, DEPENDENCY_BLOCKED for
 * an absent managed source) surface as ApiError with the server envelope
 * verbatim; the caller renders them in place. */
export async function listSystemLogs(query: SystemLogsQuery): Promise<SystemLogPage> {
  const env = requireEnvelope(await request<unknown>(buildListPath(query)), [
    "scope",
    "entries",
    "hasMore",
    "partial",
  ]);
  return {
    scope: env["scope"] as string,
    entries: env["entries"] as SystemLogEntry[],
    hasMore: env["hasMore"] as boolean,
    partial: env["partial"] as boolean,
    ...(typeof env["unit"] === "string" ? { unit: env["unit"] as string } : {}),
    ...(typeof env["nextUntil"] === "string" ? { nextUntil: env["nextUntil"] as string } : {}),
  };
}
