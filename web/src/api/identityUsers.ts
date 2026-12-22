/*
 * Typed calls over the local-user discovery/import face
 * (internal/api/identity_users.go, naslo-hm4.4). The first-install wizard
 * drives these MANAGEMENT faces directly inside the wizard session — the
 * storage quick-create precedent (setup.ts composition note): the wizard
 * session is the bootstrap-issued NAS session and the bootstrap admin
 * carries the ADMIN role the face gates on; no wizard-specific endpoints
 * exist.
 *
 * 发现 ≠ 导入 (discovery ≠ import): the scan/suggestion call is a pure
 * read; import happens ONLY when the operator clicks Import — nothing on
 * the client or the server imports automatically.
 */
import { managerPath, request } from "./managerPlane.ts";
import { requestSensitive } from "./reauth.ts";

/** GET /api/v1/identity/host-users/import-suggestions — importable
 * candidates (uid≥1000 human accounts) with the already-imported
 * annotation. System accounts never appear here (they are not importable;
 * the advanced observe face carries them). */
export const HOST_USERS_SUGGESTIONS_PATH = "/api/v1/identity/host-users/import-suggestions";

/** POST /api/v1/identity/host-users/import — the explicit import verb. */
export const HOST_USERS_IMPORT_PATH = "/api/v1/identity/host-users/import";

/** One suggestion row (identity_users.go ImportSuggestionView,
 * field-for-field). imported=true rows are NOT suggestions — they are the
 * observed fact "already in the product identity system" (principalUid
 * points at the imported principal). */
export interface HostUserImportSuggestion {
  name: string;
  uid: number;
  gid: number;
  home?: string;
  shell?: string;
  class: string;
  imported: boolean;
  principalUid?: string;
}

/** The import verb's answer (identity_users.go ImportedPrincipalView):
 * the fresh principals row. source is always LINUX_LOCAL — import
 * registers an EXTERNAL identity; uid is a freshly minted NAS stable id
 * (never the OS uid). An imported identity has NO password credential: it
 * cannot log in until credentials are explicitly established (§6.1). */
export interface ImportedPrincipal {
  uid: string;
  source: string;
  type: string;
  name: string;
  state: string;
  createdAt: string;
}

/** GET import suggestions. 401/403 ride the standard envelope; the admin
 * gate answers 403 for non-admin sessions. */
export function listHostUserImportSuggestions(): Promise<{ suggestions: HostUserImportSuggestion[] }> {
  return request<{ suggestions: HostUserImportSuggestion[] }>(HOST_USERS_SUGGESTIONS_PATH, {
    method: "GET",
  });
}

/** POST import — the operator's explicit decision. role is optional and
 * defaults to "no product role" (import is registration, not
 * authorization). Typed refusals render verbatim: NOT_FOUND (name absent
 * from the fresh observation), UNSUPPORTED (system account),
 * ALREADY_EXISTS (already imported), SCHEMA_INVALID (shape/vocabulary). */
export function importHostUser(body: { name: string; role?: string }): Promise<ImportedPrincipal> {
	// naslo-soobf: split 形态的票证据走请求体(api.CoordinatedReauthEvidence
	// ,naslo-xhaq)——Core→Manager 代理剥净一切 X-Naslo-* 头,头体位的票
	// 永远答 428「a fresh operation-bound authorization is required」。意图
	// 投影与取票侧逐字节一致({name}+非空 role):协调端点从动词自身字段
	// 推导同一投影,客户端声称值不是可验输入。
	return requestSensitive<ImportedPrincipal>(managerPath(HOST_USERS_IMPORT_PATH), {
    method: "POST",
    jsonBody: body,
	}, "identity.account.import", body.name, body, true);
}
