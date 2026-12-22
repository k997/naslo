/*
 * Operation read/cancel client (naslo-v7e, the shell task center) over
 * internal/api/operations.go — that Go file (projecting the
 * internal/operation domain face) is the single source of truth; wire-pin
 * assertions in shell/taskCenter.test.ts go red by construction if either
 * side drifts.
 *
 * Routes (operations.go Handler):
 *
 *   GET  /api/v1/operations                    → one page, newest → oldest
 *                                                (keyset on (created_at,id);
 *                                                kind/state passed through
 *                                                VERBATIM — the state
 *                                                vocabulary's single owner
 *                                                is the domain query face)
 *   GET  /api/v1/operations/{uid}              → single row; errorMessage/
 *                                                result verbatim, absent
 *                                                facts stay absent
 *   POST /api/v1/operations/{uid}/cancel       → 200 + the row as of the
 *                                                answer moment; no request
 *                                                body; Idempotency-Key
 *                                                REQUIRED (client.ts stamps
 *                                                it on every unsafe method;
 *                                                the ledger replays a
 *                                                repeated (principal,key,uid)
 *                                                and answers typed
 *                                                IDEMPOTENCY_KEY_REUSED for
 *                                                a key reused on another uid)
 *
 * THE SIX-STATE VOCABULARY (architecture.md §9, openapi.yaml
 * OperationView.state enum, internal/operation/state.go) is pinned below
 * as a value — queued/running/succeeded/failed/cancelled/interrupted,
 * word for word. interrupted is a state of its own: an unproven outcome
 * with holds retained (§9 中断表) — the UI never folds it into failed,
 * never offers a fabricated "retry" (no such endpoint exists), and a
 * cancel answer for a still-running row keeps showing running until the
 * server's own observation settles it (诚实呈现, operations.go header).
 */
import { ApiError, request } from "./client.ts";

/** GET /api/v1/operations (operations.go route literal). */
export const OPERATIONS_PATH = "/api/v1/operations";
/** GET /api/v1/operations/{uid} (route literal; {uid} is the operation
 * row's uid). */
export const OPERATION_PATH = "/api/v1/operations/{uid}";
/** POST /api/v1/operations/{uid}/cancel (route literal). */
export const OPERATION_CANCEL_PATH = "/api/v1/operations/{uid}/cancel";
/** POST /api/v1/operations/{uid}/confirm (route literal; naslo-tijz — the
 * DANGEROUS confirmation gate, e.g. a files.delete batch parked queued). */
export const OPERATION_CONFIRM_PATH = "/api/v1/operations/{uid}/confirm";

/** The six-state vocabulary, verbatim and in §9's order (openapi.yaml
 * OperationView.state enum; v004 DDL CHECK). A pin, not a helper: tests
 * assert this exact array. */
export const OPERATION_STATES = [
  "queued",
  "running",
  "succeeded",
  "failed",
  "cancelled",
  "interrupted",
] as const;
export type OperationState = (typeof OPERATION_STATES)[number];

/** Danger / confirm words (internal/operation/state.go: NORMAL rows carry
 * NOT_REQUIRED for their whole life; DANGEROUS ones move PENDING →
 * CONFIRMED — a PENDING row is parked until its confirmation act). */
export const OPERATION_DANGERS = ["NORMAL", "DANGEROUS"] as const;
export type OperationDanger = (typeof OPERATION_DANGERS)[number];
export const OPERATION_CONFIRMS = ["NOT_REQUIRED", "PENDING", "CONFIRMED"] as const;
export type OperationConfirm = (typeof OPERATION_CONFIRMS)[number];

/** One operation row (operations.go OperationView projection,
 * field-for-field). Optional = omitempty on the wire: startedAt/finishedAt/
 * result/errorMessage absent means the fact is absent — never a zero-value
 * stand-in. errorMessage is the domain's verbatim text (不折叠不改写). */
export interface OperationView {
  uid: string;
  /** The operation kind word IS the source face (files.copy,
   * protection.backup.run, …) — rendered verbatim, it is product data. */
  kind: string;
  target: string;
  state: OperationState;
  danger: OperationDanger;
  confirm: OperationConfirm;
  progressDone: number;
  progressTotal: number;
  result?: string;
  errorMessage?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  updatedAt: string;
}

/** GET /api/v1/operations query parameters. Every axis is optional. */
export interface OperationsListQuery {
  kind?: string;
  state?: string;
  limit?: number;
  /** Keyset anchor: the previous page's "<createdAt>|<uid>" (nextCursor),
   * strictly older rows only. */
  cursor?: string;
}

/** One list page (operationsListResponse). nextCursor is absent on an
 * exhausted page (a Complete page carrying a cursor is a contract bug). */
export interface OperationsListResult {
  operations: OperationView[];
  nextCursor?: string;
  complete: boolean;
}

function buildListPath(query: OperationsListQuery): string {
  const params = new URLSearchParams();
  if (query.kind !== undefined && query.kind !== "") params.set("kind", query.kind);
  if (query.state !== undefined && query.state !== "") params.set("state", query.state);
  if (query.limit !== undefined) params.set("limit", String(query.limit));
  if (query.cursor !== undefined && query.cursor !== "") params.set("cursor", query.cursor);
  const qs = params.toString();
  return qs === "" ? OPERATIONS_PATH : `${OPERATIONS_PATH}?${qs}`;
}

/** Client-side envelope classification: a 200 whose body is not the
 * contracted shape is wire drift, NOT data. It is raised as the
 * documented client-side INTERNAL refusal (the convention the files
 * surface established for non-envelope answers) so a poison payload
 * never reaches the stores dressed as an empty list. */
function requireEnvelope(value: unknown, what: string, fields: string[]): Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new ApiError(500, { code: "INTERNAL", message: `operations: malformed ${what} envelope` });
  }
  const env = value as Record<string, unknown>;
  for (const field of fields) {
    const ok =
      field === "operations"
        ? Array.isArray(env[field])
        : field === "complete"
          ? typeof env[field] === "boolean"
          : typeof env[field] === "string";
    if (!ok) {
      throw new ApiError(500, {
        code: "INTERNAL",
        message: `operations: malformed ${what} envelope`,
        details: { field },
      });
    }
  }
  return env;
}

/** GET /api/v1/operations — one page, newest first. Typed refusals
 * (SCHEMA_INVALID for an out-of-vocabulary state filter included) surface
 * as ApiError with the server envelope verbatim. */
export async function listOperations(query: OperationsListQuery = {}): Promise<OperationsListResult> {
  const env = requireEnvelope(await request<unknown>(buildListPath(query)), "list", [
    "operations",
    "complete",
  ]);
  return {
    operations: env["operations"] as OperationView[],
    complete: env["complete"] as boolean,
    ...(typeof env["nextCursor"] === "string" ? { nextCursor: env["nextCursor"] as string } : {}),
  };
}

/** GET /api/v1/operations/{uid} — one row, errorMessage/result verbatim.
 * Unknown uid → the single typed NOT_FOUND answer (no ownership probe on
 * this face). THE operations read client (naslo-jj21): no other module
 * may re-export a GET /api/v1/operations/{uid} face. */
export async function getOperation(uid: string): Promise<OperationView> {
  const env = requireEnvelope(await request<unknown>(OPERATION_PATH.replace("{uid}", encodeURIComponent(uid))), "operation", ["uid"]);
  return env as unknown as OperationView;
}

/** True once the operation row reached a TERMINAL state — the backend
 * operation.State.Terminal() word set verbatim (succeeded/failed/
 * cancelled). interrupted is NOT terminal on the server: a domain settle
 * (or the explicit abandon entry, naslo-yrqc) can still move it. Wire-pin
 * test keeps this word set aligned with internal/operation/state.go. */
export function operationTerminal(op: { state: string }): boolean {
  return op.state === "succeeded" || op.state === "failed" || op.state === "cancelled";
}

/** POLLING-STOP policy — deliberately NOT the backend terminal predicate.
 * The UI stops observing interrupted rows too: their exit is explicit
 * (task-center abandon / re-observation, naslo-yrqc), not something this
 * view can observe by waiting. Stopping the poll NEVER licenses folding
 * interrupted into a failure presentation (naslo-y5fm) — render it as
 * its own state. */
export function operationSettled(op: { state: string }): boolean {
  return ["succeeded", "failed", "cancelled", "interrupted"].includes(
    op.state,
  );
}

/** Transient-vs-deterministic classification for operation-observation
 * failures (naslo-zpl3, the filesApp archive observer's discipline
 * naslo-rrlf lifted to the operations face): a network-level fetch
 * reject, any 5xx (SERVER_BUSY is a real answer under write contention)
 * or OPERATION_UNCERTAIN may heal by waiting; every typed 4xx envelope
 * is deterministic — none of them heals, so the poll stops there. */
export function transientOperationObserveFailure(err: unknown): boolean {
  if (!(err instanceof ApiError)) return true;
  // Wire-drift collapse is deterministic (naslo-npiob): the client table
  // mirrors the full Go Declare/Define set (naslo-kz5cj), so an envelope
  // code outside it is a contract break — surface it, never retry it away
  // (纪律 6). A bare 500 INTERNAL stays transient (SERVER_BUSY family).
  const details = err.wire.details;
  if (err.code === "INTERNAL" && typeof details === "object" && details !== null &&
      "unexpectedCode" in details) {
    return false;
  }
  return err.status >= 500 || err.code === "OPERATION_UNCERTAIN";
}

/** POST /api/v1/operations/{uid}/cancel — the one cancel verb. No request
 * body; resolves with the row AS OF THE ANSWER (a queued/interrupted row
 * answers already cancelled; a running row may STILL answer running — the
 * request was delivered, the terminal state settles via later observation;
 * the UI shows exactly that, it never locally upgrades the row to
 * cancelled). Terminal rows refuse typed DEPENDENCY_BLOCKED (409) — passed
 * through verbatim, never retried here. `idempotencyKey` pins a key for a
 * deliberate replay leg; omitted, client.ts mints a fresh one per click. */
export async function cancelOperation(uid: string, idempotencyKey?: string): Promise<OperationView> {
  const env = requireEnvelope(
    await request<unknown>(OPERATION_CANCEL_PATH.replace("{uid}", encodeURIComponent(uid)), {
      method: "POST",
      ...(idempotencyKey !== undefined ? { idempotencyKey } : {}),
    }),
    "cancel",
    ["uid"],
  );
  return env as unknown as OperationView;
}

/** POST /api/v1/operations/{uid}/confirm — confirm a DANGEROUS operation
 * (naslo-tijz: the files.delete batch's parked-queued gate). The
 * confirmation CAS and the dispatch land as one server-side change; the
 * row answers as of this moment (a queued leg may still read queued — the
 * execution is observed through the task center / events). Idempotent: a
 * replayed confirmation of an already-CONFIRMED row answers the same 200.
 * No request body; the server consults NO idempotency key — the
 * operation uid IS the handle — but the single-boundary transport still
 * stamps a fresh Idempotency-Key header on every unsafe method
 * (client.ts buildRequest); this endpoint simply ignores it. The caller
 * pins no key (unlike cancelOperation's deliberate replay legs). */
export async function confirmOperation(uid: string): Promise<OperationView> {
  const env = requireEnvelope(
    await request<unknown>(OPERATION_CONFIRM_PATH.replace("{uid}", encodeURIComponent(uid)), {
      method: "POST",
    }),
    "confirm",
    ["uid"],
  );
  return env as unknown as OperationView;
}
