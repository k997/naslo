/*
 * Session UI state (zustand vanilla: framework-agnostic, no React binding
 * layer — audit web.md §4: store holds pure data only, execution state
 * lives in closures). This store mirrors presentation facts (the login
 * form's phase and the signed-in identity); the server session cookie is
 * the authority — the store never stores authorization facts, only what
 * the UI shows.
 *
 * role (naslo-8rqx) is the server-projected product-role FACT the UI uses
 * to trim the Settings admin entries (architecture.md §11.1 授权先决定
 * 可见集合): "ADMIN" | "USER" from POST /api/v1/login (internal/api
 * auth.go LoginResponse) and GET /api/v1/setup (setup.go SetupState — the
 * router boot probe's read face). It is a presentation copy of a
 * server-owned fact, never an authorization decision: every unsafe verb
 * still meets the backend's per-request admin gate. Empty string = the
 * fact has not been established for THIS session (older binary, pre-probe
 * mount) — consumers must treat it as non-admin (fail-closed). reset()
 * clears it: unlike uid/name (identity, kept for the next mount's stale
 * success reset), a stale AUTHORIZATION fact must never outlive its
 * session.
 */
import { createStore } from "zustand/vanilla";

export type LoginPhase = "idle" | "submitting" | "success" | "error";

/** The product-role wire vocabulary (mirrors internal/api auth.go
 * LoginRoleAdmin/LoginRoleUser, themselves mirroring the identity domain's
 * two-value product roles). */
export type PrincipalRole = "ADMIN" | "USER";

export interface SessionState {
  phase: LoginPhase;
  /** Server-provided identity after a successful bootstrap act. */
  uid: string;
  name: string;
  /** Server-projected product role ("ADMIN" | "USER"); "" = not
   * established for this session (treat as non-admin). */
  role: string;
  /** Verbatim server refusal to render (never translated, never guessed). */
  errorCode: string;
  errorMessage: string;
  setPhase: (phase: LoginPhase) => void;
  setEstablished: (uid: string, name: string, role?: string) => void;
  setRole: (role: string) => void;
  setRefusal: (code: string, message: string) => void;
  reset: () => void;
}

export const sessionStore = createStore<SessionState>((set) => ({
  phase: "idle",
  uid: "",
  name: "",
  role: "",
  errorCode: "",
  errorMessage: "",
  setPhase: (phase) => set({ phase }),
  // role is optional for callers that never learned it (older binary);
  // a caller that DID learn it always passes it.
  setEstablished: (uid, name, role) =>
    set({ phase: "success", uid, name, ...(role !== undefined ? { role } : {}) }),
  setRole: (role) => set({ role }),
  setRefusal: (errorCode, errorMessage) => set({ phase: "error", errorCode, errorMessage }),
  reset: () => set({ phase: "idle", role: "", errorCode: "", errorMessage: "" }),
}));
