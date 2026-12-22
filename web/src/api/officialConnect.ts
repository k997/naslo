/*
 * Official-integration EXISTING-instance connect client (naslo-l52m,
 * docs/integrated-apps/README.md §4.1 path a).
 *
 * The wire contract is pinned field-for-field against
 * internal/api/officialconnect.go — the Go file is the single source of
 * truth; if either side drifts the wire-pin test (officialConnect.test.ts)
 * goes red by construction.
 *
 * Routes (the Handler() of the Core-side face; CORE transport, not the
 * manager plane — connecting a user-run instance never touches the
 * Manager):
 *
 *   POST /api/v1/integrations/jellyfin/connect  → OfficialConnectResponse (201)
 *   POST /api/v1/integrations/immich/connect    → OfficialConnectResponse (201)
 *   POST /api/v1/integrations/onlyoffice/connect    → OfficeConnectResponse (201)
 *   POST /api/v1/integrations/onlyoffice/disconnect → OfficeDisconnectResponse (200)
 *   GET  /api/v1/integrations/onlyoffice/status     → OfficeStatusResponse (200)
 *
 * Request body {baseUrl, username, password}: the operator's connection
 * intent — the user-run instance's reachable base url plus an
 * administrator account on THAT instance. `username` is one wire field
 * for both integrations (the upstream vocabulary differs — Jellyfin
 * authenticates by username, Immich by email — the assembly projects it;
 * the wire never grows a second field, §7.3).
 *
 * Vocabulary (domain, verbatim on the wire — the client never normalizes):
 *   - typed refusals pass through verbatim (already registered = exactly
 *     one instance policy; uninitialized/unreachable upstream; contract
 *     mismatch; a non-administrator account);
 *   - the password rides the request body ONLY: never logged, never
 *     persisted, never echoed by any envelope.
 */
import { request } from "./client.ts";

export const OFFICIAL_CONNECT_JELLYFIN_PATH = "/api/v1/integrations/jellyfin/connect";
export const OFFICIAL_CONNECT_IMMICH_PATH = "/api/v1/integrations/immich/connect";

/** One connect request (base url + the instance's administrator account).
 * The password is held in view state only for the lifetime of the form
 * submission — the client never stores it. */
export interface OfficialConnectRequest {
  baseUrl: string;
  username: string;
  password: string;
}

/** The registered integration instance (the Core-side instance row's
 * projection: the base url the row records, the observed upstream version,
 * the accepted contract). No sealed refs, no credentials. */
export interface OfficialConnectInstance {
  appInstanceUid: string;
  baseUrl: string;
  backendVersion: string;
  supportedContract: string;
}

/** The connect answer: the registered instance (there is no apps row —
 * connecting a user-run instance never goes through the Manager). */
export interface OfficialConnectResponse {
  instance: OfficialConnectInstance;
}

/** POST /api/v1/integrations/jellyfin/connect — connect a user-run
 * Jellyfin instance (naslo-l52m, §4.1 path a). Answers 201 with the
 * registered instance; typed refusals pass through verbatim. */
export function connectOfficialJellyfin(req: OfficialConnectRequest): Promise<OfficialConnectResponse> {
  return request<OfficialConnectResponse>(OFFICIAL_CONNECT_JELLYFIN_PATH, {
    method: "POST",
    jsonBody: req,
  });
}

/** POST /api/v1/integrations/immich/connect — connect a user-run Immich
 * instance (same path as the jellyfin leg; `username` carries the email
 * the upstream authenticates by). */
export function connectOfficialImmich(req: OfficialConnectRequest): Promise<OfficialConnectResponse> {
  return request<OfficialConnectResponse>(OFFICIAL_CONNECT_IMMICH_PATH, {
    method: "POST",
    jsonBody: req,
  });
}

/* --- ONLYOFFICE Document Server (naslo-wsgw7) --------------------------- */

export const OFFICE_CONNECT_PATH = "/api/v1/integrations/onlyoffice/connect";
export const OFFICE_DISCONNECT_PATH = "/api/v1/integrations/onlyoffice/disconnect";
export const OFFICE_STATUS_PATH = "/api/v1/integrations/onlyoffice/status";

/** One ONLYOFFICE connect request: the independently deployed DS's base
 * url plus the shared JWT secret configured on THAT deployment (the
 * correctness of the secret is proven by the probe, never by format
 * checks). `callbackBaseUrl` (optional) is the DS→Naslo base url for the
 * deployments where DS cannot reach Naslo through the request's own
 * host. The secret rides the request body only. */
export interface OfficeConnectRequest {
  baseUrl: string;
  jwtSecret: string;
  callbackBaseUrl?: string;
}

/** The registered DS instance (the instance row's projection — no sealed
 * refs, no secret material). */
export interface OfficeConnectInstance {
  appInstanceUid: string;
  baseUrl: string;
  callbackBaseUrl: string;
  backendVersion: string;
  supportedContract: string;
}

export interface OfficeConnectResponse {
  instance: OfficeConnectInstance;
}

export interface OfficeDisconnectResponse {
  connected: boolean;
}

export interface OfficeStatusResponse {
  connected: boolean;
  instance?: OfficeConnectInstance;
}

/** POST /api/v1/integrations/onlyoffice/connect — connect an
 * independently deployed ONLYOFFICE Document Server. The probe proves
 * reachability, secret consistency and the version contract in one
 * roundtrip; typed refusals (wrong secret / out-of-contract version /
 * already registered) pass through verbatim. */
export function connectOfficialOnlyOffice(req: OfficeConnectRequest): Promise<OfficeConnectResponse> {
  return request<OfficeConnectResponse>(OFFICE_CONNECT_PATH, {
    method: "POST",
    jsonBody: {
      baseUrl: req.baseUrl,
      jwtSecret: req.jwtSecret,
      ...(req.callbackBaseUrl !== undefined && req.callbackBaseUrl !== ""
        ? { callbackBaseUrl: req.callbackBaseUrl }
        : {}),
    },
  });
}

/** POST /api/v1/integrations/onlyoffice/disconnect — remove the
 * registration (revoke = delete the row; the DS itself is untouched).
 * Absent registration answers typed NOT_FOUND verbatim. */
export function disconnectOfficialOnlyOffice(): Promise<OfficeDisconnectResponse> {
  return request<OfficeDisconnectResponse>(OFFICE_DISCONNECT_PATH, { method: "POST" });
}

/** GET /api/v1/integrations/onlyoffice/status — the connection state the
 * settings face renders (connected:false is a fact, not an error). */
export function fetchOnlyOfficeStatus(opts: { signal?: AbortSignal } = {}): Promise<OfficeStatusResponse> {
  return request<OfficeStatusResponse>(OFFICE_STATUS_PATH, {
    method: "GET",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}
