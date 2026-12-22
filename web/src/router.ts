/*
 * Status-driven routing for the SPA shell (issue naslo-53j.3; wizard-first
 * re-adjudication naslo-fwob). The page shown is decided by probing the
 * setup faces — the server's setup state, not location.pathname, is the
 * single source of truth:
 *
 *   public-state !initialized → wizard (BEFORE any session exists: the
 *                             first-install entry is no longer hidden
 *                             behind a collapsed login disclosure)
 *   ready + completed         → desktop
 *   ready + !completed        → first-install wizard
 *   unauthenticated (401)     → login
 *   unavailable (any other)   → login
 *
 * The "unavailable → login" trade-off is deliberate: when the backend is
 * unreachable/insane we land on the login page, and the login form's own
 * submission reports the real refusal verbatim — the router itself never
 * renders an invented error. A mid-session 401 event (any API call that
 * was NOT issued with skip401Event) tears the current page down and
 * remounts login; the login page resets a stale success phase on mount.
 * The login page's collapsed first-install bootstrap disclosure stays
 * (向后兼容): the normal path no longer depends on it.
 *
 * Test contract: decideRoute is a pure function (table-driven unit
 * tests); probeSetup and mountApp are tested through a stubbed fetch —
 * no real network, assertions bind data-testid and catalog copy only.
 */
import { ApiError, isApiError, on401 } from "./api/client.ts";
import { getPublicSetupState, getSetupState, type SetupState } from "./api/setup.ts";
import { renderLoginPage } from "./pages/login.ts";
import { renderWizardPage, type WizardPageHandles } from "./pages/wizard.ts";
import { renderDesktopPage } from "./pages/desktop.ts";
import { clearTransferPersistence } from "./apps/filesApp/transferStore.ts";
import { clearOpenAppsPersistence } from "./wm/persistence.ts";
import { installPrefsSync, loadPrefs } from "./store/prefs.ts";
import { sessionStore } from "./store/session.ts";
import { capabilitiesStore } from "./store/capabilities.ts";

/** The three pages the shell can present. */
export type AppRoute = "login" | "wizard" | "desktop";

/** The classified result of probing the setup faces. */
export type SetupProbe =
  | { kind: "uninitialized" }
  | { kind: "ready"; state: SetupState }
  | { kind: "unauthenticated" }
  | { kind: "unavailable"; error: ApiError };

/** Pure route decision over a classified probe. */
export function decideRoute(probe: SetupProbe): AppRoute {
  if (probe.kind === "uninitialized") return "wizard";
  if (probe.kind === "ready") {
    return probe.state.completed ? "desktop" : "wizard";
  }
  return "login";
}

/** Probes the setup faces and classifies the outcome. naslo-fwob: the
 * anonymous public-state probe answers FIRST — a strictly-false boolean
 * means "uninitialized" and routes to the wizard regardless of any
 * session. Only `initialized === false` counts: `true`, a malformed body
 * or a refused/unreadable face is not evidence for the wizard-first path,
 * and the session probe below then decides exactly as before (a 401 means
 * "no session"; any other ApiError means the backend is there but
 * unavailable/refusing — both are facts, not guesses). A non-envelope
 * failure (transport error) is classified as unavailable with an INTERNAL
 * wrapper: the router only reads `kind`, and the synthesized message is
 * never rendered. */
export async function probeSetup(): Promise<SetupProbe> {
  try {
    const pub = await getPublicSetupState();
    if (pub.initialized === false) return { kind: "uninitialized" };
  } catch {
    // public-state unreadable (older binary, transient fault): fall
    // through to the session probe — no invented state, zero behavior
    // change on the legacy path.
  }
  try {
    const state = await getSetupState();
    return { kind: "ready", state };
  } catch (err: unknown) {
    if (isApiError(err)) {
      if (err.status === 401) return { kind: "unauthenticated" };
      return { kind: "unavailable", error: err };
    }
    return {
      kind: "unavailable",
      error: new ApiError(500, { code: "INTERNAL", message: String(err) }),
    };
  }
}

export interface MountAppOptions {
  /** Skip the probe and mount this route immediately. Used by main.ts for
   * the "/login" direct jump (tests/manual): sign-in still continues
   * through the probe-driven navigation once authenticated. */
  initialRoute?: AppRoute;
}

export interface AppHandle {
  destroy: () => void;
}

interface MountedPage {
  route: AppRoute;
  destroy: () => void;
}

/** Mounts the app shell into `container` and owns its whole lifecycle:
 * probe → decide → render, re-probe after sign-in and wizard completion,
 * and teardown-to-login on a mid-session 401 event. */
export function mountApp(container: HTMLElement, opts: MountAppOptions = {}): AppHandle {
  let current: MountedPage | null = null;
  let switching = false; // re-entrancy guard: one teardown/remount at a time
  let destroyed = false;

  function mount(route: AppRoute): void {
    container.replaceChildren();
    if (route === "login") {
      const handles = renderLoginPage(container, {
        onAuthenticated: () => {
          void navigate();
        },
      });
      current = { route, destroy: handles.destroy };
    } else if (route === "wizard") {
      const handles: WizardPageHandles = renderWizardPage(container, {
        onComplete: () => {
          void navigate();
        },
      });
      current = { route, destroy: handles.destroy };
    } else {
      // Session-established entry (naslo-6sw6, the ONE load hook): pull
      // the principal's preferences and apply them over the local
      // stores — server wins once authenticated (登录后拉取并覆盖本
      // 地); any failure keeps localStorage truth (source:"local",
      // never a pretended sync). Also arms change→debounced-save for
      // the logged-in session; login-page toggles stay localStorage-
      // only (未登录行为与现状一致). Fire-and-forget: the desktop
      // renders immediately with local values, the server answer lands
      // over them (or honestly doesn't).
      void loadPrefs().then(() => installPrefsSync());
      const handles = renderDesktopPage(container);
      current = { route, destroy: handles.destroy };
    }
  }

  function teardownCurrent(): void {
    if (current !== null) {
      current.destroy();
      current = null;
    }
  }

  /** Probe again and land on the page the server state dictates. */
  async function navigate(): Promise<void> {
    if (destroyed || switching) return;
    switching = true;
    try {
      const probe = await probeSetup();
      if (destroyed) return;
      // naslo-8rqx: the boot probe is the session/status read face every
      // desktop entry shares (F5, session restore, post-login navigation).
      // When it carries the caller's product role, record it BEFORE
      // mounting so windows opened on the desktop (Settings trims its
      // admin tabs by this fact) see it from the first render. Absent
      // role (older binary) is not evidence of anything — keep the store
      // untouched and let consumers fail closed (non-admin view).
      if (probe.kind === "ready" && probe.state.role !== undefined) {
        sessionStore.getState().setRole(probe.state.role);
      }
      // naslo-rpjx: the capability snapshot is pulled at the same moment
      // the role fact lands (post-login / boot probe / wizard completion
      // — every path into the desktop). Fire-and-forget like loadPrefs:
      // the desktop renders immediately, the axes (manager visibility,
      // the manager chunk load) settle when the answer lands; failures
      // fold fail-closed to "all modules absent" inside the store.
      if (probe.kind === "ready") {
        void capabilitiesStore.getState().refresh();
      }
      if (probe.kind === "unauthenticated") {
        // naslo-ekucy: 会话已死(过期/吊销后首次加载)——desktop 从未挂载,
        // 其 destroy() 的清理不会发生;共享浏览器上,上一位用户的传输
        // 记录(文件名/路径)与打开窗口的 rootId:path 不能留给下一位
        // 登录者。登出/中途 401 的清理走 desktop destroy 既有路径。
        clearTransferPersistence();
        clearOpenAppsPersistence();
      }
      teardownCurrent();
      mount(decideRoute(probe));
    } finally {
      switching = false;
    }
  }

  const unsub401 = on401(() => {
    if (destroyed || switching) return;
    if (current?.route === "login") return; // login owns its own 401 copy
    switching = true;
    try {
      teardownCurrent();
      mount("login");
    } finally {
      switching = false;
    }
  });

  if (opts.initialRoute === undefined) {
    void navigate();
  } else {
    mount(opts.initialRoute);
  }

  return {
    destroy: () => {
      destroyed = true;
      unsub401();
      teardownCurrent();
    },
  };
}
