/*
 * User/group management client (naslo-hm4.6) over internal/api/
 * identity_admin.go (that Go file is the single wire truth; wire-pin tests
 * in identityAdmin.test.ts). This is the MANAGEMENT face behind the admin
 * gate — the discovery/import face lives in identityUsers.ts.
 *
 * Routes (identity_admin.go Handler):
 *
 *   GET    /api/v1/identity/accounts?includeApp=       → {accounts: [...]}
 *          USER and PROTOCOL rows always; includeApp=true is the ADVANCED
 *          view that also carries APP identities (§B14). System accounts
 *          are not principals. Roles and local credentials belong only to
 *          USER; PROTOCOL rows report SMB supply and host-binding facts.
 *   POST   /api/v1/identity/accounts                   → created principal
 *          {type: USER|PROTOCOL, name, role?}; role is USER-only.
 *   POST   /api/v1/identity/accounts/{uid}/role        → 204  {role}
 *   POST   /api/v1/identity/accounts/{uid}/state       → USER 204,
 *          PROTOCOL SMBAccountEffect; only ACTIVE | DISABLED cross this face.
 *   POST   /api/v1/identity/accounts/{uid}/credential  → {uid, credentialEpoch, established}
 *          {password} — first establishment (established=true, audit
 *          credential.set) vs reset (credential.reset); the password
 *          itself is never echoed anywhere.
 *   GET    /api/v1/identity/groups                  → {groups: [...]}
 *   POST   /api/v1/identity/groups                  → created group {name}
 *   GET    /api/v1/identity/groups/{uid}/members    → {members: [...]}
 *   POST   /api/v1/identity/groups/{uid}/members    → 204  {uid}
 *   DELETE /api/v1/identity/groups/{uid}/members/{memberUid} → 204
 *
 * Login-limit recovery face (naslo-6l3zh — the uig20 verb's product entry):
 *
 *   POST   /api/v1/identity/login-limit/clear       → 200  {cleared}
 *          Bodyless global action: deletes every pure-IP rate-limit key
 *          (the reverse-proxy shared key that single-user successes can
 *          never clear). (name, peer) keys untouched. One-time reauth
 *          step-up under identity.login_limit.clear → login-limiter.
 *
 * Deletion face (naslo-zgx.1, §C13/§C14 — the registered absence above is
 * now filled):
 *
 *   GET    /api/v1/identity/accounts/{uid}/deletion    → holdings pre-check
 *          {uid, blockers: ["表.列: evidence", …], requiresResolution}
 *          — the data-holdings inventory, zero writes. blockers=[] means
 *          provably unreferenced.
 *   POST   /api/v1/identity/accounts/{uid}/deletion    → 204  {mode?, targetUid?}
 *          mode ∈ TRANSFER | RETAIN | CONFIRM (§C13 adopted B: deleting a
 *          user who still owns data REQUIRES an explicit resolution — a
 *          bare delete with holdings is refused 409 DEPENDENCY_BLOCKED
 *          carrying the verbatim blocker list). Retained rows keep the old
 *          uid (uids are never reused); trash entries and their physical
 *          files survive every path; TRANSFER of an app-linked user is
 *          refused (re-linking an in-app account is the app face's call).
 *   POST   /api/v1/identity/accounts/{uid}/invalidation → principal (TOMBSTONED)
 *          §C14: external (LINUX_LOCAL) identities are never deleted from
 *          naslo — the host account owns the truth. Invalidation re-observes
 *          the host first (428 PRECONDITION_REQUIRED while the host account
 *          is still present — disable instead), then marks TOMBSTONED.
 *          References are kept for repair; nothing is cleared silently.
 *
 * Typed refusals ride the standard envelope verbatim (client.ts): 401
 * UNAUTHORIZED, 403 PERMISSION_DENIED (admin gate), 404 NOT_FOUND (uid /
 * absent member pair), 409 ALREADY_EXISTS ((source,name) key), 409
 * DEPENDENCY_BLOCKED (unsettled references / holdings without a resolution),
 * 422 SCHEMA_INVALID (shape/vocabulary), 422 UNSUPPORTED (non-USER target on
 * the user face, LINUX_LOCAL deletion), 428 PRECONDITION_REQUIRED (host
 * account still present at invalidation). The UI renders them in place and
 * never blind-retries.
 */
import { request } from "./client.ts";
import { requestSensitive } from "./reauth.ts";

/** GET/POST /api/v1/identity/accounts (identity_admin.go route literals). */
export const IDENTITY_ACCOUNTS_PATH = "/api/v1/identity/accounts";
/** POST /api/v1/identity/accounts/{uid}/role|state|credential (route
 * literals; {uid} is the NAS stable principal id). */
export const IDENTITY_ACCOUNT_ROLE_PATH = "/api/v1/identity/accounts/{uid}/role";
export const IDENTITY_ACCOUNT_STATE_PATH = "/api/v1/identity/accounts/{uid}/state";
export const IDENTITY_ACCOUNT_CREDENTIAL_PATH = "/api/v1/identity/accounts/{uid}/credential";
/** GET/POST user deletion face; POST external-identity invalidation. */
export const IDENTITY_ACCOUNT_DELETION_PATH = "/api/v1/identity/accounts/{uid}/deletion";
export const IDENTITY_ACCOUNT_INVALIDATION_PATH = "/api/v1/identity/accounts/{uid}/invalidation";
export const IDENTITY_ACCOUNT_SMB_CREDENTIAL_PATH = "/api/v1/identity/accounts/{uid}/smb/credential";
export const IDENTITY_ACCOUNT_SMB_WITHDRAWAL_PATH = "/api/v1/identity/accounts/{uid}/smb/withdrawal";
/** GET/POST /api/v1/identity/groups. */
export const IDENTITY_GROUPS_PATH = "/api/v1/identity/groups";
/** Group membership routes. */
export const IDENTITY_GROUP_MEMBERS_PATH = "/api/v1/identity/groups/{uid}/members";
export const IDENTITY_GROUP_MEMBER_PATH = "/api/v1/identity/groups/{uid}/members/{memberUid}";
/** POST /api/v1/identity/login-limit/clear — the pure-IP login rate-limit
 * recovery verb (naslo-6l3zh product entry over the naslo-uig20 backend
 * verb; identity_admin.go Handler is the wire truth). */
export const IDENTITY_LOGIN_LIMIT_CLEAR_PATH = "/api/v1/identity/login-limit/clear";

/** One unified account row (identity_admin.go UserAccountView,
 * field-for-field). role is USER-only; SMB fields are PROTOCOL facts. */
export interface Account {
  uid: string;
  source: string;
  type: string;
  name: string;
  state: string;
  role?: string;
  createdAt: string;
  credentialEstablished: boolean;
  smbSupplied: boolean;
  unixName?: string;
  unixUid?: number;
  unixGid?: number;
  smbGateState?: string;
  smbOperation?: string;
  smbOutcome?: string;
  smbDetail?: string;
}
export type UserAccount = Account;

/** Created-principal answer (CreatedPrincipalView): source LOCAL for
 * NAS-managed USER or PROTOCOL creation. */
export interface CreatedPrincipal {
  uid: string;
  source: string;
  type: string;
  name: string;
  state: string;
  createdAt: string;
}

/** Credential-establishment answer (identity_admin.go CredentialView):
 * established=true is the FIRST establishment, false a reset. */
export interface EstablishedCredential {
  uid: string;
  credentialEpoch: number;
  established: boolean;
}

/** One group row (identity_admin.go GroupView). */
export interface Group {
  uid: string;
  name: string;
  state: string;
  createdAt: string;
}

/** One group-member row (identity_admin.go GroupMemberView; members are
 * USER principals). */
export interface GroupMember {
  uid: string;
  name: string;
  state: string;
}

/** GET /api/v1/identity/accounts — the unified USER and PROTOCOL account list. */
export function listAccounts(options?: { includeApp?: boolean }): Promise<{ accounts: Account[] }> {
  const query = options?.includeApp ? "?includeApp=true" : "";
  return request<{ accounts: Account[] }>(IDENTITY_ACCOUNTS_PATH + query);
}

/** POST /api/v1/identity/accounts — type is explicit; USER and PROTOCOL
 * account authentication capabilities remain distinct. */
export function createAccount(body: { type: "USER" | "PROTOCOL"; name: string; role?: string }): Promise<CreatedPrincipal> {
	return requestSensitive<CreatedPrincipal>(IDENTITY_ACCOUNTS_PATH, { method: "POST", jsonBody: body },
		"identity.account.create", body.name, body);
}

/** POST /api/v1/identity/accounts/{uid}/role — grant/overwrite the product
 * role (USER | ADMIN; §C16/C17 two-role vocabulary). Resolves undefined
 * on the 204. */
export function setUserRole(uid: string, role: "USER" | "ADMIN"): Promise<void> {
	const body = { role };
	return requestSensitive<void>(IDENTITY_ACCOUNT_ROLE_PATH.replace("{uid}", encodeURIComponent(uid)), {
		method: "POST", jsonBody: body,
	}, "identity.account.role", uid, body);
}

/** POST /api/v1/identity/accounts/{uid}/state — enable (ACTIVE) or disable
 * (DISABLED) a user. Resolves undefined on the 204. */
export function setUserState(uid: string, state: "ACTIVE" | "DISABLED"): Promise<void | SMBAccountEffect> {
	const body = { state };
	return requestSensitive<void | SMBAccountEffect>(IDENTITY_ACCOUNT_STATE_PATH.replace("{uid}", encodeURIComponent(uid)), {
		method: "POST", jsonBody: body,
	}, "identity.account.state", uid, body);
}

/** POST /api/v1/identity/accounts/{uid}/credential — establish (first) or
 * reset the user's local password. The domain enforces the ≥12-character
 * policy; refusals surface verbatim. */
export function establishUserCredential(uid: string, password: string): Promise<EstablishedCredential> {
	const body = { password };
	return requestSensitive<EstablishedCredential>(
    IDENTITY_ACCOUNT_CREDENTIAL_PATH.replace("{uid}", encodeURIComponent(uid)),
		{ method: "POST", jsonBody: body }, "identity.account.credential_reset", uid, body,
  );
}

export interface SMBAccountEffect {
  state?: string;
  operation?: string;
  generation: number;
  outcome: string;
  supplyOutcome: string;
  configurationOutcome: string;
  connectionOutcome: string;
  completed: string[];
  detail?: string;
}

export function supplySMBCredential(uid: string, password: string): Promise<SMBAccountEffect> {
	const body = { password };
	return requestSensitive<SMBAccountEffect>(IDENTITY_ACCOUNT_SMB_CREDENTIAL_PATH.replace("{uid}", encodeURIComponent(uid)), {
		method: "POST", jsonBody: body,
	}, "identity.smb.credential_supply", uid, body);
}

export function withdrawSMBCredential(uid: string): Promise<SMBAccountEffect> {
	return requestSensitive<SMBAccountEffect>(IDENTITY_ACCOUNT_SMB_WITHDRAWAL_PATH.replace("{uid}", encodeURIComponent(uid)), {
		method: "POST",
	}, "identity.smb.credential_withdraw", uid, {});
}

/** GET /api/v1/identity/groups — the group list. */
export function listGroups(): Promise<{ groups: Group[] }> {
  return request<{ groups: Group[] }>(IDENTITY_GROUPS_PATH);
}

/** §C13 deletion resolution modes (identity domain vocabulary, passed
 * through verbatim). */
export type DeleteUserMode = "TRANSFER" | "RETAIN" | "CONFIRM";

/** Deletion pre-check answer (identity_admin.go UserDeletionHoldingsView):
 * blockers carry the verbatim 「表.列: evidence」 lines; requiresResolution
 * means the delete must carry an explicit §C13 resolution. PROTOCOL lifecycle
 * facts are typed so clients can localize them instead of rendering prose. */
export interface UserDeletionHoldings {
  uid: string;
  blockers: string[];
  requiresResolution: boolean;
  lifecycle?: AccountDeletionLifecycle;
}

export type SMBDeletionGateState =
  | "NONE"
  | "PLACEHOLDER"
  | "ESTABLISHED"
  | "UNCERTAIN"
  | "DISABLED"
  | "WITHDRAWN"
  | "UNKNOWN";

export type AccountDeletionConnectionScope = "SHARE" | "UNKNOWN";

export interface AccountDeletionLifecycle {
  activeNasloSessions: number;
  principalDisableRequired: boolean;
  smbWithdrawalRequired: boolean;
  smbSupplied: boolean;
  smbGateState: SMBDeletionGateState;
  connectionTerminationScope: AccountDeletionConnectionScope;
  otherClientTreesMayBeDisconnected: boolean;
  unixIdentityBindingRetained: boolean;
  hostUnixAccountDeleted: boolean;
  filesDeleted: boolean;
}

/** GET /api/v1/identity/accounts/{uid}/deletion — the data-holdings pre-check
 * (zero writes). 404 for an absent uid, verbatim. */
export function getUserDeletionHoldings(uid: string): Promise<UserDeletionHoldings> {
  return request<UserDeletionHoldings>(
    IDENTITY_ACCOUNT_DELETION_PATH.replace("{uid}", encodeURIComponent(uid)),
  );
}

/** POST /api/v1/identity/accounts/{uid}/deletion — delete a LOCAL user. The
 * body is the §C13 resolution: omit it for a bare delete (refused with the
 * blocker list whenever holdings exist — the confirm gate defaults to
 * refuse); TRANSFER carries targetUid. Resolves undefined on the 204;
 * refusals (409 with the verbatim blocker list) surface as-is. */
export function deleteUser(
  uid: string,
  body?: { mode?: DeleteUserMode; targetUid?: string },
): Promise<void> {
	const intent = body ?? {};
	return requestSensitive<void>(
    IDENTITY_ACCOUNT_DELETION_PATH.replace("{uid}", encodeURIComponent(uid)),
	    { method: "POST", jsonBody: intent }, "identity.account.delete", uid, intent,
  );
}

/** POST /api/v1/identity/accounts/{uid}/invalidation — §C14: mark an imported
 * external identity invalid (TOMBSTONED) after the host account is observed
 * gone. References are kept for repair. Resolves with the updated
 * principal; 428 while the host account is still present. */
export function invalidateUserIdentity(uid: string): Promise<CreatedPrincipal> {
	return requestSensitive<CreatedPrincipal>(
    IDENTITY_ACCOUNT_INVALIDATION_PATH.replace("{uid}", encodeURIComponent(uid)),
	    { method: "POST" }, "identity.account.invalidate", uid, {},
  );
}

/** POST /api/v1/identity/groups — create a NAS-managed (LOCAL) group.
 * Subject-changing verb: one-time reauth step-up, same family as account
 * creation and member changes (§4.1). */
export function createGroup(name: string): Promise<Group> {
  const body = { name };
  return requestSensitive<Group>(
    IDENTITY_GROUPS_PATH, { method: "POST", jsonBody: body },
    "identity.group.create", name, body,
  );
}

/** GET /api/v1/identity/groups/{uid}/members — the member list. */
export function listGroupMembers(uid: string): Promise<{ members: GroupMember[] }> {
  return request<{ members: GroupMember[] }>(
    IDENTITY_GROUP_MEMBERS_PATH.replace("{uid}", encodeURIComponent(uid)),
  );
}

/** POST /api/v1/identity/groups/{uid}/members — add a USER as member
 * (duplicate pair → 409 ALREADY_EXISTS verbatim). Resolves undefined on
 * the 204. */
export function addGroupMember(uid: string, memberUid: string): Promise<void> {
	const body = { uid: memberUid };
	return requestSensitive<void>(
    IDENTITY_GROUP_MEMBERS_PATH.replace("{uid}", encodeURIComponent(uid)),
		{ method: "POST", jsonBody: body }, "identity.group.member_add", uid, body,
  );
}

/** DELETE /api/v1/identity/groups/{uid}/members/{memberUid} — remove one
 * member (absent pair → 404 NOT_FOUND verbatim). Resolves undefined on
 * the 204. */
export function removeGroupMember(uid: string, memberUid: string): Promise<void> {
	const intent = { memberUid };
	return requestSensitive<void>(
		IDENTITY_GROUP_MEMBER_PATH
	      .replace("{uid}", encodeURIComponent(uid))
	      .replace("{memberUid}", encodeURIComponent(memberUid)),
		{ method: "DELETE" }, "identity.group.member_remove", uid, intent,
	);
}

/** 200 answer of the login-limit clear verb (identity_admin.go
 * loginLimitClearResponse): the number of pure-IP keys the clear actually
 * deleted — the observation value, not a request echo. */
export interface LoginLimitClearResult {
	cleared: number;
}

/** POST /api/v1/identity/login-limit/clear — clear ALL pure-IP login
 * rate-limit keys (the reverse-proxy recovery path: a shared proxy address
 * locked everyone out of sign-in). Bodyless — the clear is a global action
 * with no per-name/per-IP selector; (name, peer) keys are never touched,
 * so direct-connection brute-force protection is unaffected. Admin verb
 * with a one-time reauth step-up under identity.login_limit.clear bound to
 * the limiter target (the server reserves and settles the ticket — the
 * deletion-authorization ledger stays closed). Refusals surface verbatim:
 * 403 PERMISSION_DENIED (admin gate), 428 PRECONDITION_REQUIRED (no fresh
 * step-up ticket). */
export function clearLoginLimit(): Promise<LoginLimitClearResult> {
	return requestSensitive<LoginLimitClearResult>(IDENTITY_LOGIN_LIMIT_CLEAR_PATH, {
		method: "POST",
	}, "identity.login_limit.clear", "login-limiter", {});
}
