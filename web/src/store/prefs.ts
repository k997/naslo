/*
 * User-preferences sync store (naslo-6sw6) — the server side of the
 * appearance preferences, over api/prefs.ts (internal/api/
 * account_prefs.go is the wire contract).
 *
 * Contract (the ticket's wording, pinned):
 *   - loadPrefs() → {locale, theme, shortcutsEnabled, source}. A
 *     server read applies the stored values over the three local stores
 *     and reports source:"server". ANY failure (unauthenticated,
 *     offline, 5xx) keeps localStorage truth untouched and reports
 *     source:"local" — the fallback is NEVER disguised as a sync
 *     (诚实呈现: the UI can always tell where the values came from).
 *     Server-wins-once-authenticated is the pinned semantics
 *     (登录后拉取并覆盖本地).
 *   - savePrefs(patch) debounces and PUTs; a refusal/failure leaves
 *     localStorage authoritative (the stores already persisted the
 *     change themselves) and does not blind-retry (discriminating
 *     transient from deterministic failures is the caller's/next
 *     change's business — a 401 after logout will never heal, a
 *     network blip is re-driven by the next toggle or the next
 *     desktop load).
 *   - installPrefsSync() wires the three stores' changes to the
 *     debounced save. Called ONCE a session is established (desktop
 *     mount); login-page toggles stay localStorage-only (未登录行为
 *     与现状一致). Application of loaded server values is suppressed
 *     from re-saving (no echo PUT right after the GET).
 */
import {
  getAccountPreferences,
  putAccountPreferences,
  type AccountPreferencesPatch,
} from "../api/prefs.ts";
import { languageStore, type Locale } from "../i18n.ts";
import { themeStore } from "../theme.ts";
import { shortcutsEnabledStore } from "../shortcuts/shortcuts.ts";
import { createStore } from "zustand/vanilla";

/** Where the values a caller sees actually came from. */
export type PrefsSource = "server" | "local";

export interface PrefsSnapshot {
  locale: Locale;
  /** Theme id as stored (qna/07 §J: registry-owned client-side; the
   * server shape-validates, unknown ids render the light base). */
  theme: string;
  shortcutsEnabled: boolean;
  source: PrefsSource;
}

/** Debounce window for change-driven saves (rapid toolbar toggles
 * collapse into one PUT; short enough that a last change is not left
 * behind on a quick reload). */
export const PREFS_SAVE_DEBOUNCE_MS = 800;

/** Whether the debounced saves are actually reaching the server
 * (naslo-d2up). stale=true means the LAST save attempt failed: the
 * values on this device are ahead of the server, and the settings page
 * renders the "saved on this device only" notice instead of letting the
 * drift stay invisible. Cleared by the next SUCCESSFUL save — the next
 * toggle re-drives the PUT (the pinned no-blind-retry semantics are
 * unchanged; the flag only makes the failure observable). */
export const prefsSyncStore = createStore<{ stale: boolean }>(() => ({ stale: false }));

let applying = false; // suppresses the change→save loop while applying server values
let saveTimer: ReturnType<typeof setTimeout> | null = null;
let pendingPatch: AccountPreferencesPatch = {};

/** The local stores' current values (localStorage truth — the stores
 * persist themselves). */
export function localPrefs(): { locale: Locale; theme: string; shortcutsEnabled: boolean } {
  return {
    locale: languageStore.getState().locale,
    theme: themeStore.getState().theme,
    shortcutsEnabled: shortcutsEnabledStore.getState().enabled,
  };
}

/** Loads the principal's server preferences and applies them over the
 * local stores. Resolves with the snapshot + honest source; never
 * rejects (a failed read IS the "local" answer, not an exception). */
export async function loadPrefs(): Promise<PrefsSnapshot> {
  try {
    const server = await getAccountPreferences();
    applying = true;
    try {
      languageStore.getState().setLocale(server.locale);
      themeStore.getState().setTheme(server.theme);
      shortcutsEnabledStore.getState().setEnabled(server.shortcutsEnabled);
    } finally {
      applying = false;
    }
    return {
      locale: server.locale,
      theme: server.theme,
      shortcutsEnabled: server.shortcutsEnabled,
      source: "server",
    };
  } catch {
    // Unauthenticated / offline / refusing: localStorage remains the
    // authority. Reported as "local", never as a pretended sync.
    return { ...localPrefs(), source: "local" };
  }
}

/** Sends the accumulated patch now (shared by the debounce expiry and
 * flushPrefs). Fire-and-forget by design: the local stores already
 * persisted the change; the server write is the sync courtesy whose
 * failure is observable through the NEXT loadPrefs' source, not through
 * this call. */
function sendPendingPatch(): void {
  const body = pendingPatch;
  pendingPatch = {};
  if (Object.keys(body).length === 0) return;
  void putAccountPreferences(body)
    .then(() => {
      // The sync debt is paid; the unsynced notice (naslo-d2up) stands
      // down.
      if (prefsSyncStore.getState().stale) prefsSyncStore.setState({ stale: false });
    })
    .catch(() => {
      // Refused/unreachable: localStorage stays authoritative (honest
      // fallback). No blind retry — deterministic refusals (401 after
      // logout, 422) never heal and transient ones are re-driven by
      // the next change or the next desktop load. The failure is NOT
      // silent (naslo-d2up): the flag flips and the settings page
      // renders the unsynced notice until a save succeeds.
      prefsSyncStore.setState({ stale: true });
    });
}

/** Queues one partial save (debounced). */
export function savePrefs(patch: AccountPreferencesPatch): void {
  pendingPatch = { ...pendingPatch, ...patch };
  if (saveTimer !== null) clearTimeout(saveTimer);
  saveTimer = setTimeout(() => {
    saveTimer = null;
    sendPendingPatch();
  }, PREFS_SAVE_DEBOUNCE_MS);
}

/** Flushes an armed debounced save immediately (desktop teardown /
 * naslo-j90qe): 偏好切换后 800ms 内登出/401 teardown 时,armed timer 在
 * shell 销毁后触发只会把 PUT 打进死会话——最后一次变更静默丢失于服务
 * 端(本地 localStorage 保留,下次从其它设备登录被旧值覆盖)。teardown
 * 里先 flush:pendingPatch 立即发出;无 pending 不发请求。语义与防抖
 * 保存同一契约(best-effort、失败如实翻 stale,不盲重试)。 */
export function flushPrefs(): void {
  if (saveTimer === null) return; // nothing armed: no request
  clearTimeout(saveTimer);
  saveTimer = null;
  sendPendingPatch();
}

let installed = false;

/** Wires change→debounced-save for the three preference stores;
 * idempotent per page load. Call ONLY once a session is established
 * (router's desktop mount): pre-login toggles stay localStorage-only. */
export function installPrefsSync(): void {
  if (installed) return;
  installed = true;
  languageStore.subscribe((state) => {
    if (!applying) savePrefs({ locale: state.locale });
  });
  themeStore.subscribe((state) => {
    if (!applying) savePrefs({ theme: state.theme });
  });
  shortcutsEnabledStore.subscribe((state) => {
    if (!applying) savePrefs({ shortcutsEnabled: state.enabled });
  });
}

/** Test isolation: drops the install flag, the pending patch and the
 * armed timer. */
export function resetPrefsSyncForTests(): void {
  installed = false;
  applying = false;
  if (saveTimer !== null) {
    clearTimeout(saveTimer);
    saveTimer = null;
  }
  pendingPatch = {};
  prefsSyncStore.setState({ stale: false });
}
