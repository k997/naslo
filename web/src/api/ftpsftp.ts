/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
import { managerPath, request } from "./managerPlane.ts";
import { requestSensitive } from "./reauth.ts";

/** GET/PUT/DELETE route literals (sharing_ftpsftp.go Handler). */
export const FTPSFTP_OBSERVATION_PATH = "/api/v1/sharing/ftpsftp/{instanceUid}/observation";
export const FTPSFTP_USERS_PATH = "/api/v1/sharing/ftpsftp/{instanceUid}/users";
export const FTPSFTP_USER_PATH = "/api/v1/sharing/ftpsftp/{instanceUid}/users/{username}";

/** One L1 binding-face probe (api.SharingFTPSFTPBindingProbeView). outcome
 * Served/NotServed/Unknown — Unknown means the probe EARNED NO EVIDENCE
 * (timeout/empty read/implicit-TLS silence) and never folds to a
 * negative. */
export interface FtpsftpBindingProbeView {
  protocol: string;
  address: string;
  port: number;
  outcome: string;
  detail?: string;
}

/** One L2 structure axis (api.SharingFTPSFTPL2View): Valid/Invalid/Unknown. */
export interface FtpsftpL2View {
  outcome: string;
  detail?: string;
}

/** One L3 byte-identity axis (api.SharingFTPSFTPL3View):
 * Match/Drift/Unknown — diagnosis is presentation material, never a
 * rewrite of the outcome. */
export interface FtpsftpL3View {
  outcome: string;
  diagnosis?: string;
  expectedDigest?: string;
  observedDigest?: string;
}

/** GET observation (api.SharingFTPSFTPObservationView, field-for-field). */
export interface FtpsftpObservationView {
  instanceUid: string;
  availability: string;
  bindings: FtpsftpBindingProbeView[];
  config: FtpsftpL2View;
  users: FtpsftpL2View;
  renderedConfig: FtpsftpL3View;
  renderedUsers: FtpsftpL3View;
}

/** One account row (api.SharingFTPSFTPUserView). status enabled/disabled
 * comes from the dump's own bytes; display is the four-state product word
 * or "" when mappable=false (rendered verbatim, never re-worded). */
export interface FtpsftpUserView {
  username: string;
  status: string;
  display: string;
  mappable: boolean;
}

/** One Apply receipt (api.SharingFTPSFTPApplyView). state applied/unknown;
 * restartPending is ALWAYS true — see the header (no hot reload). */
export interface FtpsftpApplyView {
  state: string;
  configDigest: string;
  usersDigest: string;
  restartPending: boolean;
  detail?: string;
}

/** PUT/DELETE response (api.SharingFTPSFTPUserEditView): user is the
 * post-write read-back projection (a re-read of the dump, NOT an echo —
 * an unregistered account answers with display "NONE" / status
 * "disabled" zero-values presented AS unregistered, not as success
 * prose), apply is the receipt of the Apply the write drove. */
export interface FtpsftpUserEditView {
  user: FtpsftpUserView;
  apply: FtpsftpApplyView;
}

/** PUT body (api.SharingFTPSFTPUserSet): password and/or publicKeys —
 * at least one (both empty = the record could never authenticate, typed
 * 422). The password rides the request body ONLY; the server hashes it
 * (argon2id) and it never persists in any other shape. */
export interface FtpsftpUserSet {
  password?: string;
  publicKeys?: string[];
}

/** GET users (api.SharingFTPSFTPUsersView): two fact sources listed
 * SEPARATELY — users from the on-disk dump, pending from the control
 * store's grant rows; neither masquerades as the other. */
export interface FtpsftpUsersView {
  instanceUid: string;
  users: FtpsftpUserView[];
  pending: string[];
}

/** GET /api/v1/sharing/ftpsftp/{uid}/observation — the three-level
 * evidence observation (unknown instance → typed 404 pass-through). */
export function getFtpsftpObservation(instanceUid: string): Promise<FtpsftpObservationView> {
  return request<FtpsftpObservationView>(
    FTPSFTP_OBSERVATION_PATH.replace("{instanceUid}", encodeURIComponent(instanceUid)),
  );
}

/** GET /api/v1/sharing/ftpsftp/{uid}/users — the account face (before the
 * first dump lands, users answers [] honestly). */
export function listFtpsftpUsers(instanceUid: string): Promise<FtpsftpUsersView> {
  return request<FtpsftpUsersView>(
    FTPSFTP_USERS_PATH.replace("{instanceUid}", encodeURIComponent(instanceUid)),
  );
}

/** The step-up intent projection for a supply (api.FTPSFTPUserSetIntent,
 * byte-for-byte): fixed keys, absent password = "", absent keys = []. The
 * ticket is minted for exactly this object and Core recomputes it from the
 * verb's own decoded fields. */
export function ftpsftpSupplyIntent(username: string, body: FtpsftpUserSet): Record<string, unknown> {
  return {
    instanceOperation: "credential_supply",
    username,
    password: body.password ?? "",
    publicKeys: body.publicKeys ?? [],
  };
}

/** The withdrawal's step-up intent projection (api.FTPSFTPUserClearIntent). */
export const FTPSFTP_WITHDRAW_INTENT = { instanceOperation: "credential_withdraw" } as const;

/* Credential supply is a sensitive management write: role gate + a one-time
 * 5-minute step-up (naslo-ipkw7.1). The ticket rides the BODY (`reauth`), not
 * the X-Naslo-Reauth header — the Core→Manager proxy strips every X-Naslo-*
 * header, so the header slot would answer 428 forever. */
export function setFtpsftpUser(
  instanceUid: string,
  username: string,
  body: FtpsftpUserSet,
): Promise<FtpsftpUserEditView> {
  return requestSensitive<FtpsftpUserEditView>(
    managerPath(
      FTPSFTP_USER_PATH
        .replace("{instanceUid}", encodeURIComponent(instanceUid))
        .replace("{username}", encodeURIComponent(username)),
    ),
    { method: "PUT", jsonBody: body },
    "sharing.ftpsftp.credential_supply",
    `${instanceUid}/${username}`,
    ftpsftpSupplyIntent(username, body),
    true,
  );
}

/** DELETE /api/v1/sharing/ftpsftp/{uid}/users/{username} — withdraw the
 * credential supply (the record leaves the next rendered dump, the door
 * closes). No request body; withdrawing an unsupplied account is an
 * idempotent fact carried by the Apply receipt. */
export function clearFtpsftpUser(instanceUid: string, username: string): Promise<FtpsftpUserEditView> {
  return requestSensitive<FtpsftpUserEditView>(
    managerPath(
      FTPSFTP_USER_PATH
        .replace("{instanceUid}", encodeURIComponent(instanceUid))
        .replace("{username}", encodeURIComponent(username)),
    ),
    { method: "DELETE" },
    "sharing.ftpsftp.credential_withdraw",
    `${instanceUid}/${username}`,
    FTPSFTP_WITHDRAW_INTENT,
    true,
  );
}
