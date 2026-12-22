/*
 * Notification delivery-record client (naslo-2mq, the shell notification
 * center) over internal/api/notify.go + internal/domain/notify/query.go —
 * the Go files are the single source of truth; the wire-pin tests
 * (notificationRecords.test.ts-side assertions in
 * shell/notificationCenter.test.ts and any future dedicated pin file) go
 * red by construction if either side drifts.
 *
 * Routes (notify.go Handler):
 *
 *   GET  /api/v1/notifications                  → one page, newest → oldest
 *                                                 (keyset on the seq column;
 *                                                 state/severity passed
 *                                                 through VERBATIM — the
 *                                                 vocabulary's single owner
 *                                                 is the domain query face,
 *                                                 the client never copies it
 *                                                 to pre-validate)
 *   GET  /api/v1/notifications/unread-count     → {unread} (rows without
 *                                                 read_at)
 *   POST /api/v1/notifications/{uid}/read       → 204, no body; idempotent
 *                                                 (already-read replays the
 *                                                 same 204); unknown uid →
 *                                                 typed NOT_FOUND
 *   POST /api/v1/notifications/{uid}/requeue    → 204, no body; NAS Admin
 *                                                 gated (notify.go:185
 *                                                 g.admin); FAILED/EXPIRED
 *                                                 → PENDING and the
 *                                                 delivery lifecycle
 *                                                 reopens; PENDING/SENDING/
 *                                                 SENT → typed 409
 *                                                 LIFECYCLE_CONFLICT;
 *                                                 unknown uid → typed
 *                                                 NOT_FOUND (naslo-bw2s3,
 *                                                 verb from naslo-n6fcc)
 *
 * There is deliberately NO "mark all read" endpoint — "mark all" is the
 * client composing the single-row idempotent verb over the rows it knows;
 * it never fabricates a bulk route.
 *
 * Polling note (naslo-2mq): the SSE event stream carries only the
 * files/sharing topics today (internal/api/events.go), so the notification
 * center refreshes by polling; a realtime topic is a separate backend
 * ticket (naslo-r7kf) — none of that absence is disguised here.
 */
import { ApiError, request } from "./client.ts";

/** GET /api/v1/notifications (notify.go route literal). */
export const NOTIFICATIONS_PATH = "/api/v1/notifications";
/** GET /api/v1/notifications/unread-count (route literal). */
export const NOTIFICATIONS_UNREAD_COUNT_PATH = "/api/v1/notifications/unread-count";
/** POST /api/v1/notifications/{uid}/read (route literal; {uid} is the
 * server-minted record uid). */
export const NOTIFICATION_READ_PATH = "/api/v1/notifications/{uid}/read";
/** POST /api/v1/notifications/{uid}/requeue (route literal; naslo-bw2s3). */
export const NOTIFICATION_REQUEUE_PATH = "/api/v1/notifications/{uid}/requeue";

/** Frozen severity vocabulary (internal/domain/notify/model.go). Kept as a
 * value so the panel can label the known words while any other wire value
 * still renders verbatim (§I.3: frozen vocabularies get localized labels,
 * unknown values render as-is — never masked). */
export const NOTIFICATION_SEVERITIES = ["INFO", "WARNING", "ERROR", "CRITICAL"] as const;
export type NotificationSeverity = (typeof NOTIFICATION_SEVERITIES)[number];

/** Frozen delivery-state vocabulary (notify/query.go ListQuery: the v013
 * DDL CHECK words — this state is the DELIVERY fact, not a read flag; the
 * read fact is readAt's presence). Same verbatim-fallback rule applies. */
export const NOTIFICATION_DELIVERY_STATES = [
  "PENDING",
  "SENDING",
  "SENT",
  "FAILED",
  "EXPIRED",
] as const;
export type NotificationDeliveryState = (typeof NOTIFICATION_DELIVERY_STATES)[number];

/** The delivery states an explicit requeue accepts (docs/api/openapi.yaml
 * notificationRequeue summary: FAILED/EXPIRED move back to PENDING and the
 * delivery lifecycle reopens; PENDING/SENDING/SENT answer a typed 409
 * LIFECYCLE_CONFLICT). The client uses this set ONLY to offer the action
 * on the rows it plausibly applies to — the server re-judges every
 * submission, and a row that changed in the meantime surfaces its refusal
 * VERBATIM (never retried blindly; the row's state word is the
 * authority). */
export const NOTIFICATION_REQUEUEABLE_STATES = ["FAILED", "EXPIRED"] as const;

/** One delivered notification record (notify.go NotificationRecord
 * projection, field-for-field). Optional = omitempty on the wire: an
 * absent fact stays absent, never a zero-value stand-in. */
export interface NotificationRecord {
  uid: string;
  kind: string;
  incidentKey?: string;
  title: string;
  body: string;
  severity: string;
  subjectRef?: string;
  recipient?: string;
  channel?: string;
  state: string;
  attempts: number;
  /** How many messages the merge window absorbed into this record. */
  occurrences: number;
  /** Channel error, verbatim (uty.6 discipline). */
  lastError?: string;
  /** Read timestamp; ABSENT = unread (unread-count counts these rows). */
  readAt?: string;
  sentAt?: string;
  createdAt: string;
  updatedAt: string;
}

/** GET /api/v1/notifications query parameters. Every axis is optional; an
 * omitted axis is the domain's wildcard. */
export interface NotificationsListQuery {
  state?: string;
  severity?: string;
  /** Page size; 0/omitted = the domain default (100), out-of-range is a
   * typed SCHEMA_INVALID the caller renders verbatim. */
  limit?: number;
  /** Keyset anchor: the previous page's last row seq (nextCursor), strictly
   * older than. */
  cursor?: string;
}

/** One list page (notify.go response shape). nextCursor is absent on an
 * exhausted page — the client treats its absence as the end of the log. */
export interface NotificationsListResult {
  notifications: NotificationRecord[];
  nextCursor?: string;
  complete: boolean;
}

function buildListPath(query: NotificationsListQuery): string {
  const params = new URLSearchParams();
  if (query.state !== undefined && query.state !== "") params.set("state", query.state);
  if (query.severity !== undefined && query.severity !== "") params.set("severity", query.severity);
  if (query.limit !== undefined) params.set("limit", String(query.limit));
  if (query.cursor !== undefined && query.cursor !== "") params.set("cursor", query.cursor);
  const qs = params.toString();
  return qs === "" ? NOTIFICATIONS_PATH : `${NOTIFICATIONS_PATH}?${qs}`;
}

/** Client-side envelope classification: a 200 whose body is not the
 * contracted shape is wire drift, NOT data — raised as the documented
 * client-side INTERNAL refusal so a poison payload never reaches the
 * store dressed as an empty list or a zero count. */
function requireEnvelope(value: unknown, what: string, fields: string[]): Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new ApiError(500, { code: "INTERNAL", message: `notifications: malformed ${what} envelope` });
  }
  const env = value as Record<string, unknown>;
  for (const field of fields) {
    const ok =
      field === "notifications"
        ? Array.isArray(env[field])
        : field === "complete"
          ? typeof env[field] === "boolean"
          : typeof env[field] === "number";
    if (!ok) {
      throw new ApiError(500, {
        code: "INTERNAL",
        message: `notifications: malformed ${what} envelope`,
        details: { field },
      });
    }
  }
  return env;
}

/** GET /api/v1/notifications — one page, newest first. Typed refusals
 * (SCHEMA_INVALID for an out-of-vocabulary filter included) surface as
 * ApiError with the server envelope verbatim; the caller renders them in
 * place. */
export async function listNotificationRecords(query: NotificationsListQuery = {}): Promise<NotificationsListResult> {
  const env = requireEnvelope(await request<unknown>(buildListPath(query)), "list", [
    "notifications",
    "complete",
  ]);
  return {
    notifications: env["notifications"] as NotificationRecord[],
    complete: env["complete"] as boolean,
    ...(typeof env["nextCursor"] === "string" ? { nextCursor: env["nextCursor"] as string } : {}),
  };
}

/** GET /api/v1/notifications/unread-count — rows without read_at. */
export async function getUnreadNotificationCount(): Promise<{ unread: number }> {
  const env = requireEnvelope(await request<unknown>(NOTIFICATIONS_UNREAD_COUNT_PATH), "unread-count", [
    "unread",
  ]);
  return { unread: env["unread"] as number };
}

/** POST /api/v1/notifications/{uid}/read — the idempotent read act. No
 * request body; resolves undefined on the 204. Re-marking an already-read
 * record replays the same 204. Unknown uid → typed NOT_FOUND verbatim. */
export function markNotificationRead(uid: string): Promise<void> {
  return request<void>(NOTIFICATION_READ_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
  });
}

/** POST /api/v1/notifications/{uid}/requeue (notify.go handleRequeue,
 * naslo-n6fcc verb) — the explicit redelivery act for a FAILED/EXPIRED
 * record: the domain moves the row back to PENDING and reopens the
 * delivery lifecycle. NAS Admin gated server-side (notify.go:185
 * `g.admin`); CSRF rides the assembly middleware (client.ts double-submit
 * on unsafe methods). No request body — the act is unambiguous from the
 * path (the backend's optional {reason} audit note stays a harness-only
 * affordance; the product surface sends none). Resolves undefined on the
 * 204. Refusals pass through VERBATIM to the caller: a record still
 * PENDING/SENDING/SENT answers typed 409 LIFECYCLE_CONFLICT, unknown uid
 * a typed NOT_FOUND — neither is retried blindly. */
export function requeueNotification(uid: string): Promise<void> {
  return request<void>(NOTIFICATION_REQUEUE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
  });
}
