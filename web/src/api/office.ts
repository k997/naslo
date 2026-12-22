/*
 * ONLYOFFICE editing-session client (naslo-wsgw7, internal/api/office.go).
 *
 * The wire contract is pinned field-for-field against the Go face — the
 * Go file is the single source of truth; if either side drifts the
 * wire-pin test (office.test.ts) goes red by construction.
 *
 * Routes (the OfficeService Handler; CORE transport):
 *
 *   POST /api/v1/office/session → OfficeSessionResponse (200)
 *
 * The session answer carries everything `new DocsAPI.DocEditor(el, cfg)`
 * needs: the DS api.js URL, the editor config object, and the config
 * JWT. The frontend hands `editor` + `token` to api.js VERBATIM — every
 * security-relevant fact (document key, the two server-to-server URLs,
 * the signed token) is decided by the backend; nothing here re-derives
 * or edits the config (前端不做任何再加工).
 *
 * Vocabulary: typed refusals pass through verbatim. The two the Files
 * UX acts on: DEPENDENCY_BLOCKED (no document server connected — point
 * the operator at Settings) and UNSUPPORTED (format outside the
 * engine's edit vocabulary).
 */
import { request } from "./client.ts";

export const OFFICE_SESSION_PATH = "/api/v1/office/session";

/** POST /api/v1/office/session — create an editing session for one file.
 * The storage root is a registered Storage space UID (spc-*), `path` is
 * root-relative. `lang` (optional, ≤16 chars) sets the DS editor UI
 * language. */
export function createOfficeSession(
  q: { rootId: string; path: string; lang?: string },
  opts: { signal?: AbortSignal } = {},
): Promise<OfficeSessionResponse> {
  return request<OfficeSessionResponse>(OFFICE_SESSION_PATH, {
    method: "POST",
    jsonBody: q,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** The DS editor config object, verbatim pass-through to DocEditor. The
 * backend owns every field (document/fileType/key/title/url/permissions,
 * documentType, editorConfig/callbackUrl/lang/mode); the shape here is
 * the minimum the Files UX reads (mounting + the doc key equality pin),
 * the rest rides the index signature untouched. */
export interface OfficeEditorConfig {
  documentType: string;
  document: {
    fileType: string;
    key: string;
    title: string;
    url: string;
    permissions: Record<string, boolean>;
  };
  editorConfig: {
    callbackUrl: string;
    lang?: string;
    mode: string;
  };
  [field: string]: unknown;
}

/** The session answer (internal/api/office.go officeSessionResponse). */
export interface OfficeSessionResponse {
  /** The DS origin's api.js script URL (cross-origin script tag). */
  apiScriptUrl: string;
  /** The editor config object — pass to DocEditor as-is. */
  editor: OfficeEditorConfig;
  /** The HS256 JWT signing the config object (DS verifies it). */
  token: string;
  /** The DS version observed at connect time (diagnostics). */
  documentServerVersion: string;
}
