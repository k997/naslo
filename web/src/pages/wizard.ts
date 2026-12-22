/*
 * First-install wizard page (issue naslo-53j.3, internal/api/setup.go):
 * the skippable steps — NAS name, timezone and network confirmation
 * (manager 部署条件步,naslo-w7pju:core-only 不问),storage, the
 * optional storage-space quick-create (naslo-53j.4.1,
 * internal/api/setup_storage_space.go) — plus the completion act. Design
 * rules pinned by the issues:
 *
 *  - The SERVER state document is the single source of truth: every
 *    save/skip/choose renders from the freshest SetupState in the step's
 *    response; nothing is cached or judged locally (no "completed → lock
 *    the input" client ruling — records are re-submittable and the
 *    server decides).
 *  - Refusals render in place, verbatim (prefix + code + message from
 *    the wire envelope — UIP discipline: the UI never translates,
 *    rewrites, or invents a server answer).
 *  - Storage discovery and the quick-create plan are only read on
 *    explicit operator action (the plan folds the freshest device scan;
 *    endpoints may 501 until wired): an unacted refusal is not shown on
 *    mount. Skip stays available either way.
 *  - Step semantics (naslo-8n0i4): NO per-step buttons — the per-step
 *    继续/用默认值继续 rows are gone. The typed NAS name rides the ONE
 *    completion button (提交已填值: a non-empty name POSTs first, then the
 *    completion applies defaults to every unanswered step server-side,
 *    {applyDefaults:true} — the naslo-7unim one-click ledger). A typed
 *    refusal renders in the step's error box and completion aborts;
 *    storage/space answers ride their own explicit verbs (device 使用,
 *    plan 创建) exactly as before. Testids wizard-*-save / wizard-*-skip
 *    no longer render (structure removed, not hidden).
 *  - The quick-create step is OPTIONAL (§20): a never-answered step is
 *    recorded SKIPPED at completion — the UI adds no pressure to answer
 *    it. Its plan carries the operator-chosen creation goal (naslo-q2qs;
 *    SINGLE_DISK remains the default): per-disk SINGLE_DISK_HOST_FS
 *    options create via create-disk, and plan options of other kinds
 *    supported redundant plans use create-redundant after strong typed
 *    confirmation. Plans without stable refs or an assembled effect stay
 *    read-only. A create refusal (four-leg gate, or the unwired format
 *    effect's honest 501) renders verbatim and leaves the wizard
 *    completable via skip.
 *
 * Test contract: every interactive/stable node carries a data-testid;
 * unit tests bind testids only and read expected copy from the i18n
 * catalog (en["wizard.*"]), never from hardcoded literals.
 *
 * naslo-berf additions (只增不删不改序): a presentation-only Welcome
 * first screen gates the form (no persistence, no backend state), and a
 * language step sits before the adjudicated steps. The language control
 * is the SHARED renderLocaleSelector (naslo-56j); its choice persists
 * via languageStore's own localStorage key and rides the naslo-6sw6
 * posture (store/prefs.ts savePrefs debounces the server sync — the
 * wizard runs inside the bootstrap session, so a refusal keeps
 * localStorage authoritative instead of inventing a retry).
 */
import "../styles/wizard.css";
import { applyI18n, languageStore, t, translate, type CatalogKey } from "../i18n.ts";
import type { Locale } from "../i18n.ts";
import { isApiError } from "../api/client.ts";
import { confirmDialog } from "../ui/confirm.ts";
import { el } from "../ui/dom.ts";
import { formatRefusal } from "../ui/refusal.ts";
import {
  bootstrap,
  chooseStorage,
  completeSetup,
  getSetupState,
  listStorageDevices,
  recordStorageSpace,
  setNASName,
  setNetwork,
  setTimezone,
  type SetupState,
  type SetupStorageDevice,
} from "../api/setup.ts";
import { sessionStore } from "../store/session.ts";
import { registerRoot } from "../api/roots.ts";
import {
  createStorageSpaceRedundant,
  createStorageSpaceDisk,
  isCreatableMergerfsOption,
  isCreatableRedundantOption,
  isCreatableStorageOption,
  mergerfsBranchesDefect,
  mergerfsCreateBodyForPlan,
  planStorageSpaces,
  redundantCreateBodyForPlan,
  spaceNameDefect,
  STORAGE_SPACE_GOALS,
  type StorageCreateDiskBody,
  type StoragePlan,
  type StoragePlanOption,
  type StorageSpaceGoal,
} from "../api/storageSpaces.ts";
import {
  importHostUser,
  listHostUserImportSuggestions,
  type HostUserImportSuggestion,
} from "../api/identityUsers.ts";
import { renderLocaleSelector } from "../ui/selectors.ts";
import { savePrefs } from "../store/prefs.ts";

type StepKey = "admin" | "nas" | "timezone" | "network" | "storage" | "space";

/** The quick-create goal vocabulary offered by the step (naslo-q2qs): the
 * frozen domain tokens via api/storageSpaces.ts. SINGLE_DISK stays the
 * default selection — the pre-q2qs behavior for an operator who never
 * touches the select. */
const GOAL_LABEL_KEYS: Record<StorageSpaceGoal, CatalogKey> = {
  SINGLE_DISK: "storage.goal.SINGLE_DISK",
  CAPACITY_FIRST: "storage.goal.CAPACITY_FIRST",
  SINGLE_DISK_PROTECTION: "storage.goal.SINGLE_DISK_PROTECTION",
  DUAL_DISK_PROTECTION: "storage.goal.DUAL_DISK_PROTECTION",
  EXISTING_DIRECTORY: "storage.goal.EXISTING_DIRECTORY",
};

interface StepRefs {
  status: HTMLElement;
  error: HTMLElement;
}

export interface WizardPageHandles {
  root: HTMLElement;
  destroy: () => void;
}

/** Badge copy for a recorded step: SET/DEFAULT read as set, SKIPPED as
 * skipped, "" (never recorded) as empty. */
function statusText(source: string): string {
  if (source === "SET" || source === "DEFAULT") return t("wizard.step.set");
  if (source === "SKIPPED") return t("wizard.step.skipped");
  return "";
}

/** naslo-s5747: whether a ledger source names a recorded answer — any of
 * the three sources counts (a skip is an answer too). Drives the progress
 * rail's filled dots. */
function recorded(source: string | undefined): boolean {
  return source === "SET" || source === "DEFAULT" || source === "SKIPPED";
}

/** Server answers render verbatim in place: localized prefix + the wire
 * envelope's code and message, byte for byte (UIP discipline). */
function refusalText(err: unknown): string {
  if (isApiError(err)) {
    return formatRefusal(err.code, err.message);
  }
  // Non-envelope failure (transport). Same convention as the login page.
  return formatRefusal("INTERNAL", String(err));
}

/** Device ids are product data; only their testid form is sanitized
 * (every char outside [A-Za-z0-9_-] becomes _), the raw id rides
 * data-device-id. */
function safeTestId(id: string): string {
  return id.replace(/[^A-Za-z0-9_-]/g, "_");
}

function humanSize(bytes: number): string {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const magnitude = unit === 0 ? String(value) : value.toFixed(1);
  return `${magnitude} ${units[unit] ?? "B"}`;
}

/** Device line: name/size/model/filesystem are product facts rendered
 * verbatim; booleans ride data attributes instead of prose. */
function deviceLabel(d: SetupStorageDevice): string {
  const parts: string[] = [d.name, humanSize(d.sizeBytes)];
  if (d.model !== undefined) parts.push(d.model);
  if (d.filesystem !== undefined) parts.push(d.filesystem);
  return parts.join(" · ");
}

export function renderWizardPage(
  container: HTMLElement,
  opts: { onComplete?: () => void } = {},
): WizardPageHandles {
  let state: SetupState | null = null;
  let devices: SetupStorageDevice[] = [];
  let plan: StoragePlan | null = null;
  // naslo-yoj9: the mergerfs branch-directory textarea text (one absolute
  // existing-directory path per line — the aggregate's "members"). A new
  // plan resets it, same lifecycle as the settings view's branch input.
  let branchText = "";
  let defaultsApplied: readonly string[] = [];
  // Local-user discovery step (naslo-hm4.4): presentation of the
  // management face's suggestions; import is per-operator-click. The step
  // records NO wizard state (nothing for completion to consume) and has
  // its own busy flag — the per-step machinery above is stateful-step
  // machinery, this step is a read + explicit verb.
  let suggestions: HostUserImportSuggestion[] = [];
  let usersBusy = false;
  // naslo-8n0i4:空态行只陈述「最近一次扫描」的事实——扫描发生前它没有
  // 说过话的资格,藏起来(mount 时刻渲染它是在陈述一个不存在的事实)。
  let usersScanned = false;
  const busy = new Set<StepKey>();
  let completing = false;

  // --- step count badges + progress rail (naslo-s5747) --------------------
  // The page is a fixed 8-step single page (language → admin → nas →
  // timezone → network → storage → space → users); every step head carries
  // a "Step n of 8" badge and the title is followed by one dot per step.
  const WIZARD_TOTAL_STEPS = 8;
  /** Live badge nodes with their fixed index — refreshed on every locale
   * switch (data-i18n would apply the raw {n}/{total} template, so the
   * text is rendered and re-rendered here instead). */
  const stepCountBadges: { el: HTMLElement; n: number }[] = [];
  function countText(n: number): string {
    return t("wizard.step.count").replace("{n}", String(n)).replace("{total}", String(WIZARD_TOTAL_STEPS));
  }
  function stepCountBadge(n: number): HTMLElement {
    const badge = el("span", {
      class: "wizard-step-count",
      "data-testid": `wizard-step-count-${String(n)}`,
    });
    badge.textContent = countText(n);
    stepCountBadges.push({ el: badge, n });
    return badge;
  }

  // --- static skeleton ----------------------------------------------------
  const root = el("section", { class: "wizard-page", "data-testid": "wizard-page" });
  const title = el(
    "h1",
    { class: "wizard-title", "data-testid": "wizard-title", "data-i18n": "wizard.title" },
    t("wizard.title"),
  );
  // Page-level slot for the initial state fetch's refusal (the pinned
  // per-step error boxes have no step to belong to before any action).
  const loadError = el("p", {
    class: "wizard-error",
    "data-testid": "wizard-load-error",
    role: "alert",
    hidden: "true",
  });

  // Welcome screen (naslo-berf): a presentation-only first screen — the
  // product description plus the start act. It records NOTHING (no
  // persistence, no backend state): the gate lives only in this mount,
  // a fresh mount always opens on it.
  const welcomeStart = el(
    "button",
    {
      type: "button",
      class: "wizard-button wizard-button-primary",
      "data-testid": "wizard-welcome-start",
      "data-i18n": "wizard.welcome.start",
    },
    t("wizard.welcome.start"),
  );
  const welcome = el("section", { class: "wizard-welcome", "data-testid": "wizard-welcome" });
  welcome.append(
    el(
      "h1",
      {
        class: "wizard-title",
        "data-testid": "wizard-welcome-title",
        "data-i18n": "wizard.welcome.title",
      },
      t("wizard.welcome.title"),
    ),
    el(
      "p",
      {
        class: "wizard-welcome-body",
        "data-testid": "wizard-welcome-body",
        "data-i18n": "wizard.welcome.body",
      },
      t("wizard.welcome.body"),
    ),
    welcomeStart,
  );

  // Language step (naslo-berf): the SHARED locale selector (naslo-56j —
  // endonym options, instant switch, localStorage via languageStore)
  // wrapped in a step like every other step. The extra change listener
  // rides the naslo-6sw6 posture on top: savePrefs debounces the server
  // sync for the signed-in principal; a refusal keeps localStorage
  // authoritative and is never blind-retried (store/prefs.ts pinned
  // semantics).
  //
  // naslo-borzl 修:语言步站在 Admin 步之前,所以它可以在「还没有会话」
  // 时被操作——此前的无条件 savePrefs 会发出一个必然 401 的 PUT,而
  // 那条 401 未豁免全局 401 事件,于是路由把整个向导拆掉换登录页(实
  // 机复现:未初始化实例点语言下拉 → 直接落到登录框)。会话存在时照旧
  // 即时落盘;没有会话时只落 localStorage(选择本身就由 languageStore
  // 持久化),真值由 flushPrefsOnce 在会话建立点补刷一次——与 naslo-
  // berf 既有的「会话前不落盘」裁决同一条路,不再制造会话死亡信号。
  const languageSelector = renderLocaleSelector();
  languageSelector.root.addEventListener("change", () => {
    if (!sessionReady) return; // localStorage 已由 languageStore 落盘
    savePrefs({ locale: languageSelector.root.value as Locale });
  });
  const languageSection = el("section", {
    class: "wizard-step",
    "data-testid": "wizard-step-language",
  });
  const languageHead = el("div", { class: "wizard-step-head" });
  languageHead.append(
    el(
      "h2",
      {
        class: "wizard-step-title",
        "data-i18n": "wizard.step.language.title",
      },
      t("wizard.step.language.title"),
    ),
    // naslo-s5747: the language step is the rail's step 1 of 8.
    stepCountBadge(1),
  );
  languageSection.append(
    languageHead,
    el(
      "p",
      {
        class: "wizard-storage-empty",
        "data-testid": "wizard-language-hint",
        "data-i18n": "wizard.step.language.hint",
      },
      t("wizard.step.language.hint"),
    ),
    languageSelector.root,
  );

  // 缺口修复(验收复审,naslo-berf;naslo-borzl 起 Admin 步确实在向导内):
  // 语言步站在 Admin 步之前,所以它在「还没有会话」时就可被操作——此刻
  // 不落盘(localStorage 才是真值),由会话建立点补刷一次。Admin 步成功
  // 或向导内任一步骤 POST 成功都是会话已建立的可靠证明(setup.go guard
  // 只放行会话内请求),此刻把 localStorage 真值补刷到偏好面,desktop
  // 首挂 loadPrefs(server-wins)才能读回同一 locale。补刷仍走既有
  // savePrefs 节流;失败照旧诚实降级。完成点是同一路径上更晚的证明点,
  // 作为兜底同享这一个 flag(至多一次)。
  let prefsFlushed = false;
  function flushPrefsOnce(): void {
    if (prefsFlushed) return;
    prefsFlushed = true;
    savePrefs({ locale: languageStore.getState().locale });
  }

  // Whether the mount's state read has settled: until it has, neither the
  // admin act nor the session-gated steps are offered — the page shows the
  // language step and waits for the server's classification instead of
  // guessing which world it is in (a completed wizard re-opened by F5
  // must not flash the token form; an uninitialized box must not flash a
  // bare 401 banner — naslo-borzl).
  let stateProbeDone = false;
  // Whether the 401 was actually OBSERVED: only that answer proves "no
  // session, and the token act is how one starts". A 5xx/transport fault
  // is not evidence of an uninitialized box — offering the token form
  // there would be an invented world (the shell's unavailable→login
  // discipline), so it renders the page-level refusal instead.
  let sessionAbsentProven = false;

  function buildStep(
    stepTestid: string,
    titleKey: CatalogKey,
    statusTestid: string,
    errorTestid: string,
    body: HTMLElement[],
    count: number,
  ): { section: HTMLElement; status: HTMLElement; error: HTMLElement } {
    const status = el("span", { class: "wizard-status", "data-testid": statusTestid });
    const head = el("div", { class: "wizard-step-head" });
    head.append(
      el("h2", { class: "wizard-step-title", "data-i18n": titleKey }, t(titleKey)),
      // naslo-s5747: the "Step n of 8" count badge sits on the status row,
      // left of the status word.
      stepCountBadge(count),
      status,
    );
    const error = el("p", {
      class: "wizard-error",
      "data-testid": errorTestid,
      role: "alert",
      hidden: "true",
    });
    const section = el("section", { class: "wizard-step", "data-testid": stepTestid });
    section.append(head, ...body, error);
    return { section, status, error };
  }

  // Admin step (naslo-borzl): the wizard's FIRST durable act is the
  // bootstrap-token authorization (qna/04 §10 "创建 Admin"). Until now the
  // act lived only on the login page's collapsed disclosure while the
  // wizard-first route sent uninitialized boxes straight here — the
  // operator saw a settings form whose every read answered 401, with no
  // token entry anywhere. The session (and the CSRF companion cookie) is
  // minted by POST /api/v1/setup/bootstrap; every step below runs inside
  // that session.
  //
  // Password semantics follow the server's two paths (bootstrap.Service):
  // first install REQUIRES a password; a restored world (adoption) refuses
  // one — so the field stays optional and the server's refusal is the
  // authority, exactly like the login page's bootstrap form.
  const adminHint = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-admin-hint",
      "data-i18n": "wizard.step.admin.hint",
    },
    t("wizard.step.admin.hint"),
  );
  const adminTokenLabel = el(
    "label",
    { "data-i18n": "wizard.step.admin.tokenLabel", for: "wizard-admin-token" },
    t("wizard.step.admin.tokenLabel"),
  );
  const adminTokenInput = el("input", {
    type: "text",
    class: "wizard-input",
    id: "wizard-admin-token",
    "data-testid": "wizard-admin-token",
    autocomplete: "off",
    spellcheck: "false",
    "data-i18n-placeholder": "wizard.step.admin.tokenPlaceholder",
  });
  const adminPasswordLabel = el(
    "label",
    { "data-i18n": "wizard.step.admin.passwordLabel", for: "wizard-admin-password" },
    t("wizard.step.admin.passwordLabel"),
  );
  const adminPasswordInput = el("input", {
    type: "password",
    class: "wizard-input",
    id: "wizard-admin-password",
    "data-testid": "wizard-admin-password",
    autocomplete: "new-password",
    "data-i18n-placeholder": "wizard.step.admin.passwordPlaceholder",
  });
  const adminSubmit = el(
    "button",
    { type: "button", class: "wizard-button wizard-button-primary", "data-testid": "wizard-admin-submit" },
    t("wizard.step.admin.submit"),
  );
  // The escape hatch for the world the token can no longer serve: an
  // administrator already exists (bootstrap answered 428) and the wizard
  // needs a password login it cannot perform. /login is the SPA's one
  // direct-jump route (main.ts); after signing in, the router re-probes
  // and returns here with a session.
  const adminLoginLink = el(
    "a",
    {
      class: "wizard-admin-login",
      "data-testid": "wizard-admin-login",
      href: "/login",
      "data-i18n": "wizard.step.admin.login",
    },
    t("wizard.step.admin.login"),
  );
  const admin = buildStep(
    "wizard-step-admin",
    "wizard.step.admin.title",
    "wizard-status-admin",
    "wizard-error-admin",
    [
      adminHint,
      adminTokenLabel,
      adminTokenInput,
      adminPasswordLabel,
      adminPasswordInput,
      adminSubmit,
      adminLoginLink,
    ],
    2,
  );
  // sessionReady: a wizard session exists (the admin act landed, or the
  // mount state read proved one). Every step below the admin step is
  // session-guarded server-side, so the UI only offers them once this is
  // true — offering them earlier would be a promise the server must refuse
  // (the exact dead end naslo-borzl fixes).
  let sessionReady = false;
  let adminBusy = false;

  // NAS name step.
  const nasInput = el("input", {
    type: "text",
    class: "wizard-input",
    id: "wizard-nas-input",
    "data-testid": "wizard-nas-input",
    "data-i18n-placeholder": "wizard.step.nas.placeholder",
    autocomplete: "off",
    spellcheck: "false",
  });
  // NAS name step (naslo-8n0i4): the typed value rides the completion
  // button — no per-step save/skip row.
  const nas = buildStep(
    "wizard-step-nas",
    "wizard.step.nas.title",
    "wizard-status-nas",
    "wizard-error-nas",
    [nasInput],
    3,
  );

  // Timezone step (naslo-w7pju: manager 条件步——core-only 经
  // unavailableSteps 裁剪;无每步按钮,已填值随完成按钮提交,naslo-8n0i4)。
  const tzInput = el("input", {
    type: "text",
    class: "wizard-input",
    id: "wizard-tz-input",
    "data-testid": "wizard-tz-input",
    "data-i18n-placeholder": "wizard.step.timezone.placeholder",
    autocomplete: "off",
    spellcheck: "false",
  });
  const tz = buildStep(
    "wizard-step-timezone",
    "wizard.step.timezone.title",
    "wizard-status-timezone",
    "wizard-error-timezone",
    [tzInput],
    4,
  );

  // Network step(同上:manager 条件步;mode/address 的任何交互都算
  // 操作者作答意图——触过的控件随完成按钮提交,未触过交由完成动作按
  // 默认记账,绝不替操作者把静息值说成作答)。
  const netMode = el("select", {
    class: "wizard-input",
    id: "wizard-net-mode",
    "data-testid": "wizard-net-mode",
    "data-i18n-aria": "wizard.step.network.mode.label",
  });
  netMode.append(
    el("option", { value: "dhcp", "data-i18n": "wizard.step.network.mode.dhcp" }, t("wizard.step.network.mode.dhcp")),
    el("option", { value: "static", "data-i18n": "wizard.step.network.mode.static" }, t("wizard.step.network.mode.static")),
  );
  const netAddress = el("input", {
    type: "text",
    class: "wizard-input",
    id: "wizard-net-address",
    "data-testid": "wizard-net-address",
    "data-i18n-placeholder": "wizard.step.network.address.placeholder",
    autocomplete: "off",
    spellcheck: "false",
  });
  const net = buildStep(
    "wizard-step-network",
    "wizard.step.network.title",
    "wizard-status-network",
    "wizard-error-network",
    [netMode, netAddress],
    5,
  );
  let netTouched = false;
  const markNetTouched = (): void => {
    netTouched = true;
  };
  netMode.addEventListener("change", markNetTouched);
  netAddress.addEventListener("input", markNetTouched);

  // Storage step: devices load on explicit rescan only (see header note).
  const reloadBtn = el(
    "button",
    {
      type: "button",
      class: "wizard-button",
      "data-testid": "wizard-storage-reload",
      "data-i18n": "wizard.step.storage.reload",
    },
    t("wizard.step.storage.reload"),
  );
  const devicesList = el("ul", { class: "wizard-devices", "data-testid": "wizard-storage-devices" });
  const emptyNotice = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-storage-empty",
      "data-i18n": "wizard.step.storage.empty",
    },
    t("wizard.step.storage.empty"),
  );
  const storage = buildStep(
    "wizard-step-storage",
    "wizard.step.storage.title",
    "wizard-status-storage",
    "wizard-error-storage",
    [reloadBtn, devicesList, emptyNotice],
    6,
  );

  // Storage-space quick-create step (naslo-53j.4.1, setup_storage_space.go):
  // the plan loads on explicit action only, for the operator-chosen goal
  // (naslo-q2qs); a plan option's create button runs its matching create
  // endpoint then records the outcome; skip stays live throughout.
  // Options without a stable ref or matching effect stay read-only behind
  // the honest nocreate note.
  const spaceHint = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-space-hint",
      "data-i18n": "wizard.step.space.hint",
    },
    t("wizard.step.space.hint"),
  );
  const spaceGoal = el("select", {
    class: "wizard-input",
    id: "wizard-space-goal",
    "data-testid": "wizard-space-goal",
    "data-i18n-aria": "wizard.step.space.goal.label",
  });
  for (const goal of STORAGE_SPACE_GOALS) {
    const labelKey = GOAL_LABEL_KEYS[goal];
    spaceGoal.append(el("option", { value: goal, "data-i18n": labelKey }, t(labelKey)));
  }
  const planBtn = el(
    "button",
    {
      type: "button",
      class: "wizard-button",
      "data-testid": "wizard-space-plan",
      "data-i18n": "wizard.step.space.plan",
    },
    t("wizard.step.space.plan"),
  );
  const spaceName = el("input", {
    type: "text",
    class: "wizard-input",
    id: "wizard-space-name",
    "data-testid": "wizard-space-name",
    "data-i18n-placeholder": "wizard.step.space.name.placeholder",
    autocomplete: "off",
    spellcheck: "false",
  });
  // naslo-zifo5: the EXISTING_DIRECTORY goal's action surface. The plan
  // face honestly answers GOAL_NO_DIRECTORY_IMPORT for this goal (the
  // fslocal import chain is not assembled — 方案面不冒充), so the
  // registration does NOT ride the plan: the product's authoritative
  // existing-directory write is the Core root registry (naslo-rmmf,
  // POST /api/v1/roots — the same face the settings storage view's
  // 登记已有目录 drives), and the wizard drives it directly. The form
  // shows only for this goal; 查看方案 hides with it (no disk observation
  // is involved in registering an existing directory).
  const importDirHint = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-space-importdir-hint",
      "data-i18n": "wizard.step.space.importdir.hint",
    },
    t("wizard.step.space.importdir.hint"),
  );
  const importDirPathInput = el("input", {
    type: "text",
    class: "wizard-input",
    id: "wizard-space-importdir-path",
    "data-testid": "wizard-space-importdir-path",
    "data-i18n-placeholder": "wizard.step.space.importdir.path.placeholder",
    autocomplete: "off",
    spellcheck: "false",
  });
  const importDirBtn = el(
    "button",
    {
      type: "button",
      class: "wizard-button wizard-button-primary",
      "data-testid": "wizard-space-importdir-register",
      "data-i18n": "wizard.step.space.importdir.register",
    },
    t("wizard.step.space.importdir.register"),
  );
  const optionsList = el("ul", { class: "wizard-devices", "data-testid": "wizard-space-options" });
  const unsupportedNotice = el("p", {
    class: "wizard-storage-empty",
    "data-testid": "wizard-space-unsupported",
    hidden: "true",
  });
  const noDiskNotice = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-space-empty",
      "data-i18n": "wizard.step.space.empty",
    },
    t("wizard.step.space.empty"),
  );
  // Shown only when the plan carries options this UI cannot drive to
  // creation — those rows render their facts read-only, without a verb.
  const noCreateNotice = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-space-nocreate",
      "data-i18n": "wizard.step.space.nocreate",
      hidden: "true",
    },
    t("wizard.step.space.nocreate"),
  );
  // The derived mount point is DISPLAYED, never hidden: the operator sees
  // the exact path the create call will carry (an editable per-space mount
  // choice belongs to the storage management page, not the quick-create).
  const mountLine = el("p", { class: "wizard-storage-empty", "data-testid": "wizard-space-mount" });
  const recordedLine = el("p", {
    class: "wizard-defaults",
    "data-testid": "wizard-space-recorded",
    hidden: "true",
  });
  const space = buildStep(
    "wizard-step-space",
    "wizard.step.space.title",
    "wizard-status-space",
    "wizard-error-space",
    [
      spaceHint,
      spaceGoal,
      planBtn,
      spaceName,
      mountLine,
      importDirHint,
      importDirPathInput,
      importDirBtn,
      optionsList,
      unsupportedNotice,
      noDiskNotice,
      noCreateNotice,
      recordedLine,
    ],
    7,
  );

  // Local-user discovery step (naslo-hm4.4, §20 初次启动可扫描并建议导入
  // 本地用户): suggestions load on explicit scan only (storage 同款——
  // 未动作的拒绝不在 mount 时上屏);每行的 Import 按钮是操作者的显式
  // 决定,发现 ≠ 导入,页面没有任何自动导入路径。本步不记录向导状态
  // (完成动作不消费它),busy 走独立旗标(见 usersRefs)。
  const usersHint = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-users-hint",
      "data-i18n": "wizard.step.users.hint",
    },
    t("wizard.step.users.hint"),
  );
  const usersScanBtn = el(
    "button",
    {
      type: "button",
      class: "wizard-button",
      "data-testid": "wizard-users-scan",
      "data-i18n": "wizard.step.users.scan",
    },
    t("wizard.step.users.scan"),
  );
  const usersList = el("ul", { class: "wizard-devices", "data-testid": "wizard-users-list" });
  const usersEmpty = el(
    "p",
    {
      class: "wizard-storage-empty",
      "data-testid": "wizard-users-empty",
      "data-i18n": "wizard.step.users.empty",
    },
    t("wizard.step.users.empty"),
  );
  const users = buildStep(
    "wizard-step-users",
    "wizard.step.users.title",
    "wizard-status-users",
    "wizard-error-users",
    [usersHint, usersScanBtn, usersList, usersEmpty],
    8,
  );
  const usersRefs: StepRefs = {
    status: users.status,
    error: users.error,
  };

  // Completion act (naslo-8n0i4): ONE button. It submits the typed NAS
  // name first (a refusal lands in the step's error box and aborts), then
  // completes with {applyDefaults:true} (naslo-7unim): every available
  // step the operator never answered lands DEFAULT/SKIPPED server-side in
  // the same honesty ledger. 未作答不再需要逐个「用默认值继续」——一键
  // 完成就是那一次显式表态。
  const completeBtn = el(
    "button",
    { type: "button", class: "wizard-button wizard-button-primary", "data-testid": "wizard-complete" },
    t("wizard.complete"),
  );
  const completeErrorBox = el("p", {
    class: "wizard-error",
    "data-testid": "wizard-complete-error",
    role: "alert",
    hidden: "true",
  });
  const defaultsBox = el("p", {
    class: "wizard-defaults",
    "data-testid": "wizard-defaults-applied",
    role: "status",
    hidden: "true",
  });
  const completeActions = el("div", { class: "wizard-actions" });
  completeActions.append(completeBtn);
  const completeSection = el("div", { class: "wizard-complete" });
  completeSection.append(completeActions, completeErrorBox, defaultsBox);

  // naslo-s5747: the progress rail under the page title — one dot per
  // wizard step (the fixed 8-step shape), mirroring the server ledger: a
  // recorded answer (or the established admin session) fills the dot with
  // the primary, the FIRST unanswered step is the outlined "current" dot,
  // the rest keep the neutral border. Pure visuals + a title naming the
  // step; the dots are not buttons and invent no navigation (the form is
  // a single page).
  const progressRail = el("div", {
    class: "wizard-progress",
    "data-testid": "wizard-progress",
  });
  const progressDots: { dot: HTMLElement; titleKey: CatalogKey; done: () => boolean }[] = [];
  function progressDot(titleKey: CatalogKey, done: () => boolean): void {
    const dot = el("div", {
      class: "wizard-progress-dot",
      "data-testid": `wizard-progress-dot-${String(progressDots.length + 1)}`,
    });
    progressDots.push({ dot, titleKey, done });
    progressRail.append(dot);
  }
  // Language is always answered (a locale is in effect from the first
  // paint — the step records no ledger row but is never an open question).
  progressDot("wizard.step.language.title", () => true);
  progressDot("wizard.step.admin.title", () => sessionReady);
  progressDot("wizard.step.nas.title", () => recorded(state?.nasName.source));
  progressDot("wizard.step.timezone.title", () => recorded(state?.timezone.source));
  progressDot("wizard.step.network.title", () => recorded(state?.network.source));
  progressDot("wizard.step.storage.title", () => recorded(state?.storage.source));
  progressDot("wizard.step.space.title", () => recorded(state?.storageSpace.source));
  // The users step records NO wizard state (naslo-hm4.4) — it can render
  // as the current dot once everything else is answered, never as done.
  progressDot("wizard.step.users.title", () => false);

  /** One projection pass for the rail (ledger states + localized titles). */
  function renderProgress(): void {
    const locale = languageStore.getState().locale;
    let currentSeen = false;
    for (const { dot, titleKey, done } of progressDots) {
      dot.title = translate(locale, titleKey);
      if (done()) dot.dataset["state"] = "done";
      else if (!currentSeen) {
        dot.dataset["state"] = "current";
        currentSeen = true;
      } else {
        dot.dataset["state"] = "todo";
      }
    }
  }

  /** Re-renders every count badge's localized text ({n}/{total} filled). */
  function renderStepCounts(): void {
    for (const { el: badge, n } of stepCountBadges) badge.textContent = countText(n);
  }

  // The form wrapper (naslo-berf): everything behind the Welcome gate —
  // the language step first (presentation-only, needs no session, and it
  // must be usable BEFORE the operator can read the admin form), then the
  // ADMIN act (naslo-borzl: the session-minting act — every persisted
  // step below is session-guarded), then the adjudicated steps in their
  // pinned order (nas → timezone → network → storage → space → users →
  // complete; timezone/network 只在 manager 部署渲染,naslo-w7pju).
  // The gate is presentation only: the sections keep their relative
  // order, testids and semantics byte-for-byte.
  const form = el("div", {
    class: "wizard-form",
    "data-testid": "wizard-form",
    hidden: "true",
  });
  form.append(
    title,
    progressRail,
    loadError,
    languageSection,
    admin.section,
    nas.section,
    tz.section,
    net.section,
    storage.section,
    space.section,
    users.section,
    completeSection,
  );

  // 部署适用性裁剪(naslo-7unim;architecture.md §13「网络、存储池、协议共享
  // 及其他高权限设置仅在启用 Manager 时出现」):服务端在状态文档里陈述
  // 本部署不提供的步骤键,这里据此隐藏对应 section。渲染一个后端面在结构
  // 上不存在的步骤,只会产出必然失败的按钮(恒 501 / typed 404)——那是
  // 假承诺,不是能力。
  //
  // 判据只来自服务端(unavailableSteps),客户端不猜部署形态;缺失(旧
  // 二进制)按空集处理 = 既有全量行为,零回归。section 只是隐藏,节点与
  // testid 保留(单测/兼容路径仍可寻址),且被裁步骤的完成门在服务端同样
  // 豁免——两侧同源。
  const stepSections: Record<string, HTMLElement> = {
    timezone: tz.section,
    network: net.section,
    storage: storage.section,
    storageSpace: space.section,
    users: users.section,
  };

  // Every section below the admin act is session-guarded server-side.
  // The language step is deliberately NOT gated: it persists to
  // localStorage only until the session exists (naslo-berf's honest-401
  // posture), so it must stay usable before the administrator is
  // established — including by an operator who cannot read the admin
  // form's language yet.
  const sessionGatedSections: HTMLElement[] = [
    nas.section,
    tz.section,
    net.section,
    storage.section,
    space.section,
    users.section,
    completeSection,
  ];

  /** One visibility authority: a section shows iff the session exists
   * (naslo-borzl) AND the deployment provides the step (naslo-7unim; the
   * server's unavailableSteps is the only judge — absent means "all
   * steps", the old-binary zero-regression default). The two facts are
   * independent; neither may resurrect the other. Nodes and testids stay
   * addressable while hidden (unit tests / compat paths). */
  function applyVisibility(): void {
    const unavailable = new Set(state?.unavailableSteps ?? []);
    // The admin act renders only when the probe proved there is no
    // session yet (401) — not before the probe answered (no flash), and
    // not once a session exists (the token form would be a dead verb).
    admin.section.hidden = !stateProbeDone || sessionReady || !sessionAbsentProven;
    for (const section of sessionGatedSections) {
      const stepKey = Object.keys(stepSections).find((k) => stepSections[k] === section);
      const trimmed = stepKey !== undefined && unavailable.has(stepKey);
      section.hidden = !sessionReady || trimmed;
    }
  }

  // 开始: reveal the form, dismiss the welcome screen. No persistence —
  // this is a within-mount gate, never a recorded fact.
  let formRevealed = false;
  welcomeStart.addEventListener("click", () => {
    formRevealed = true;
    renderWelcomeGate();
  });

  /** welcome 门跟随世界(naslo-zofa1):探测未应答前两块都不显示——不发明
   * 世界,也不让已初始化机器闪过一屏无关的门;探测证明无会话(401)时
   * 直接进表单,令牌步就是第一屏(用户裁决「直接要求输入 token」,免去
   * welcome 点击);探测证明有会话(向导中途 F5 重入)时保留 welcome 门
   * 作为重入屏。admin 步成功后 formRevealed 本就为真,流程不受影响。 */
  function renderWelcomeGate(): void {
    if (!stateProbeDone) {
      welcome.hidden = true;
      form.hidden = true;
      return;
    }
    const showForm = formRevealed || !sessionReady;
    welcome.hidden = showForm;
    form.hidden = !showForm;
  }

  root.append(welcome, form);
  container.append(root);

  const steps: Record<StepKey, StepRefs> = {
    admin: { status: admin.status, error: admin.error },
    nas: { status: nas.status, error: nas.error },
    timezone: { status: tz.status, error: tz.error },
    network: { status: net.status, error: net.error },
    storage: { status: storage.status, error: storage.error },
    space: { status: space.status, error: space.error },
  };

  // --- rendering ----------------------------------------------------------
  function clearError(refs: StepRefs): void {
    refs.error.hidden = true;
    refs.error.textContent = "";
  }

  function showError(refs: StepRefs, err: unknown): void {
    refs.error.textContent = refusalText(err);
    refs.error.hidden = false;
  }

  function renderDevices(): void {
    const items: HTMLElement[] = [];
    for (const d of devices) {
      const li = el("li", { class: "wizard-device" });
      li.dataset["mounted"] = String(d.mounted);
      const chosen = state !== null && state.storage.deviceId !== undefined && state.storage.deviceId === d.id;
      const choose = el("button", {
        type: "button",
        class: "wizard-button wizard-device-choose",
        "data-testid": `wizard-storage-choose-${safeTestId(d.id)}`,
        "data-device-id": d.id,
      }, chosen ? t("wizard.step.storage.chosen") : t("wizard.step.storage.choose"));
      choose.addEventListener("click", () => {
        if (busy.has("storage")) return;
        void runStep("storage", () => chooseStorage({ device: d.id }));
      });
      li.append(el("span", { class: "wizard-device-label" }, deviceLabel(d)), choose);
      items.push(li);
    }
    devicesList.replaceChildren(...items);
    devicesList.hidden = devices.length === 0;
    emptyNotice.hidden = devices.length !== 0;
  }

  /** Plan option line: device name/capacity/filesystem are product facts
   * rendered verbatim; risk tokens are the domain's frozen vocabulary —
   * rendered verbatim too (逐字上屏), never reworded. */
  function optionLabel(o: StoragePlanOption): string {
    const parts: string[] = [];
    if (o.deviceName !== undefined) parts.push(o.deviceName);
    if (o.capacityBytes !== undefined) parts.push(humanSize(o.capacityBytes));
    if (o.fileSystem !== undefined) parts.push(o.fileSystem);
    if (o.backend !== undefined) parts.push(o.backend);
    if (o.layout !== undefined) parts.push(o.layout);
    if (o.usableBytes !== undefined && o.usableBytes > 0) parts.push(humanSize(o.usableBytes));
    if (o.memberMajorMinors !== undefined && o.memberMajorMinors.length > 0) {
      const members = o.memberMajorMinors.map((majorMinor, i) =>
        `${o.memberNames?.[i] ?? majorMinor} (${majorMinor}${o.memberExpectedSizeBytes?.[i] !== undefined
          ? `, ${humanSize(o.memberExpectedSizeBytes[i]!)}`
          : ""})`);
      parts.push(`${t("storage.create.members")}: ${members.join(", ")}`);
    }
    if (o.risks !== undefined && o.risks.length > 0) parts.push(o.risks.join(", "));
    return parts.join(" · ");
  }

  function renderPlan(): void {
    if (plan === null) {
      optionsList.replaceChildren();
      optionsList.hidden = true;
      unsupportedNotice.hidden = true;
      noDiskNotice.hidden = true;
      noCreateNotice.hidden = true;
      return;
    }
    if (plan.unsupportedReason !== undefined) {
      // The domain's signed refusal renders verbatim, never hidden behind
      // options (2026-10-21 device-class adjudication: classification is
      // not a refusal — the GOAL_PHYSICAL_QUALIFICATION_UNPROVEN token no
      // longer exists; advanced/shared targets are offered with the
      // authorization flow carried by the settings storage view).
      unsupportedNotice.textContent =
        `${t("wizard.step.space.unsupported.prefix")} ${plan.unsupportedReason}`;
      unsupportedNotice.hidden = false;
      optionsList.replaceChildren();
      optionsList.hidden = true;
      noDiskNotice.hidden = true;
      noCreateNotice.hidden = true;
      return;
    }
    unsupportedNotice.hidden = true;
    if (plan.options.length === 0) {
      // Goal supported but the latest observation has no eligible object.
      noDiskNotice.hidden = false;
      optionsList.replaceChildren();
      optionsList.hidden = true;
      noCreateNotice.hidden = true;
      return;
    }
    noDiskNotice.hidden = true;
    const isBusy = busy.has("space");
    const items: HTMLElement[] = [];
    let nonCreatable = false;
    for (const o of plan.options) {
      const li = el("li", { class: "wizard-device" });
      const key = o.deviceMajorMinor ?? o.deviceName ?? "";
      const redundant = isCreatableRedundantOption(o);
      // naslo-yoj9: the mergerfs aggregate's "members" are the typed
      // branch directories (the plan pins no disks for it).
      const aggregate = isCreatableMergerfsOption(o);
      if (isCreatableStorageOption(o)) {
        const actionKey = redundant || aggregate ? `layout-${o.layout}` : key;
        const create = el(
          "button",
          {
            type: "button",
            class: "wizard-button wizard-device-choose",
            "data-testid": `wizard-space-create-${safeTestId(actionKey)}`,
            "data-device-minor": key,
            "data-option-kind": o.kind,
            ...(redundant || aggregate ? { "data-option-layout": o.layout } : {}),
          },
          t("wizard.step.space.create"),
        );
        // The typed branches parse (trimmed, empty lines dropped) shared
        // by the verb's gate and the defect line.
        const branchLines = (): string[] => branchText.split("\n")
          .map((line) => line.trim()).filter((line) => line !== "");
        create.disabled = isBusy || spaceName.value.trim() === "" ||
          (aggregate
            ? mergerfsBranchesDefect(branchLines(), o.minimumMembers ?? 0) !== null
            : false);
        if (redundant) create.dataset["memberMajorMinors"] = o.memberMajorMinors?.join(",") ?? "";
        create.addEventListener("click", () => createFromOption(o));
        li.append(el("span", { class: "wizard-device-label" }, optionLabel(o)), create);
        if (aggregate) {
          // The branch-directory textarea renders INSIDE the option row:
          // one absolute existing-directory path per line, nothing
          // pre-filled; the defect line names the signed token while the
          // typed set cannot form the aggregate.
          const wrap = el("div", { class: "wizard-branches",
            "data-testid": "wizard-space-branches" });
          const input = el("textarea", {
            "data-testid": "wizard-space-branches-input",
            "data-i18n-placeholder": "storage.create.branches.placeholder",
            rows: "3",
            autocomplete: "off",
            spellcheck: "false",
          }) as HTMLTextAreaElement;
          input.value = branchText;
          const defectLine = el("p", { class: "wizard-branchdefect",
            "data-testid": "wizard-space-branches-defect" });
          const updateDefect = (): void => {
            const defect = mergerfsBranchesDefect(branchLines(), o.minimumMembers ?? 0);
            if (defect === null) {
              defectLine.hidden = true;
              defectLine.textContent = "";
              return;
            }
            defectLine.hidden = false;
            defectLine.textContent = defect === "BRANCHES_BELOW_MINIMUM"
              ? t("storage.create.branches.minHint")
                .replace("{min}", String(o.minimumMembers))
                .replace("{count}", String(branchLines().length))
              : `${t("storage.create.branches.invalid")} ${defect}`;
          };
          input.addEventListener("input", () => {
            branchText = input.value;
            create.disabled = isBusy || spaceName.value.trim() === "" ||
              mergerfsBranchesDefect(branchLines(), o.minimumMembers ?? 0) !== null;
            updateDefect();
          });
          updateDefect();
          wrap.append(input, defectLine);
          li.append(wrap);
        }
      } else {
        // A plan kind without a matching effect remains read-only; its
        // available facts stay visible and no create verb is invented.
        nonCreatable = true;
        li.dataset["optionKind"] = o.kind;
        li.append(el("span", { class: "wizard-device-label" }, optionLabel(o)));
      }
      items.push(li);
    }
    noCreateNotice.hidden = !nonCreatable;
    optionsList.replaceChildren(...items);
    optionsList.hidden = false;
  }

  /** The mount point the create call will carry, derived from the space
   * name and DISPLAYED (never a hidden derivation). Empty name → hidden.
   * The EXISTING_DIRECTORY goal — and the core-only import-only face —
   * derive no /srv/spaces mount (the space binds the registered directory
   * as-is) — the line hides for them. */
  function updateMountLine(): void {
    const name = spaceName.value.trim();
    if (name === "" || state?.managerPlane === false ||
      spaceGoal.value === "EXISTING_DIRECTORY") {
      mountLine.hidden = true;
      mountLine.textContent = "";
      return;
    }
    mountLine.textContent = `${t("wizard.step.space.mount.prefix")} /srv/spaces/${name}`;
    mountLine.hidden = false;
  }

  /** The deployment-shaped action surface of THE single storage entrance
   * (naslo-zifo5 + naslo-q0k1t 存储单一入口): the storage-space step is
   * present in every deployment form; its shape rides the server's
   * ManagerPlane projection (缺失按 true 回落——旧二进制的唯一现实,零
   * 回归).
   *
   * managerPlane: the goal select drives everything — EXISTING_DIRECTORY
   * rides the root-registry registration form (no plan leg: a directory
   * registration observes one path, not the device scan, and the plan
   * face for this goal honestly signs GOAL_NO_DIRECTORY_IMPORT), every
   * other goal shows the plan leg.
   *
   * core-only (managerPlane=false): the plan/create faces are structurally
   * absent (manager namespace) — the entrance IS the registration form,
   * no goal question is asked, and the plan leg is hidden outright.
   * Changing the goal re-renders the plan artifacts away (a new goal is a
   * new candidate list — same adjudication as branchText dying with the
   * old plan). */
  function renderSpaceActions(): void {
    const importOnly = state?.managerPlane === false;
    const importDir = importOnly || spaceGoal.value === "EXISTING_DIRECTORY";
    spaceHint.hidden = importOnly;
    spaceGoal.hidden = importOnly;
    importDirHint.hidden = !importDir;
    importDirPathInput.hidden = !importDir;
    importDirBtn.hidden = !importDir;
    planBtn.hidden = importDir;
    if (importDir) {
      plan = null;
      renderPlan();
      importDirBtn.disabled = busy.has("space") ||
        spaceName.value.trim() === "" || importDirPathInput.value.trim() === "";
    }
  }

  /** Suggestion rows: name/home/shell are product facts rendered
   * verbatim; imported=true rows are the observed "already in the product
   * identity system" fact — their button is disabled and labelled
   * Imported, never a second import. */
  function renderUsers(): void {
    usersScanBtn.disabled = usersBusy;
    usersScanBtn.textContent = usersBusy
      ? t("wizard.step.users.scanning")
      : t("wizard.step.users.scan");
    const items: HTMLElement[] = [];
    for (const s of suggestions) {
      const li = el("li", { class: "wizard-device" });
      li.dataset["imported"] = String(s.imported);
      const parts: string[] = [s.name];
      if (s.home !== undefined) parts.push(s.home);
      if (s.shell !== undefined) parts.push(s.shell);
      const action = el(
        "button",
        {
          type: "button",
          class: "wizard-button wizard-device-choose",
          "data-testid": `wizard-users-import-${safeTestId(s.name)}`,
          "data-user-name": s.name,
        },
        s.imported ? t("wizard.step.users.imported") : t("wizard.step.users.import"),
      );
      action.disabled = s.imported || usersBusy;
      if (!s.imported) {
        action.addEventListener("click", () => importSuggestedUser(s));
      }
      li.append(el("span", { class: "wizard-device-label" }, parts.join(" · ")), action);
      items.push(li);
    }
    usersList.replaceChildren(...items);
    usersList.hidden = suggestions.length === 0;
    usersEmpty.hidden = !usersScanned || suggestions.length !== 0;
  }

  /** Syncs everything derived from the state document (badges, prefill,
   * chosen labels, defaults line). Inputs with no server value are left
   * untouched — a rejected or skipped attempt must not lose typing. */
  function renderState(): void {
    // The admin act's badge states the session fact, not a wizard step
    // answer: with a session the act is over (the token was consumed or a
    // login established it); without one there is nothing recorded.
    steps.admin.status.textContent = sessionReady ? t("wizard.step.admin.done") : "";
    // naslo-s5747: the count badges and the progress rail ride the same
    // render passes (mount, state echo, locale switch) as every badge.
    renderStepCounts();
    renderProgress();
    renderWelcomeGate();
    if (state !== null) {
      steps.nas.status.textContent = statusText(state.nasName.source);
      steps.timezone.status.textContent = statusText(state.timezone.source);
      steps.network.status.textContent = statusText(state.network.source);
      steps.storage.status.textContent = statusText(state.storage.source);
      steps.space.status.textContent = statusText(state.storageSpace.source);
      if (state.nasName.value !== undefined) nasInput.value = state.nasName.value;
      if (state.timezone.value !== undefined) tzInput.value = state.timezone.value;
      if (state.network.mode === "dhcp" || state.network.mode === "static") {
        netMode.value = state.network.mode;
      }
      if (state.network.address !== undefined) netAddress.value = state.network.address;
    }
    renderDevices();
    renderSpaceActions();
    renderPlan();
    updateMountLine();
    renderUsers();
    applyVisibility();
    const recorded = state?.storageSpace;
    if (recorded !== undefined && recorded.source === "SET" && recorded.name !== undefined) {
      // The ledger-observed space name: product data, verbatim.
      recordedLine.textContent = `${t("wizard.step.space.recorded.prefix")} ${recorded.name}`;
      recordedLine.hidden = false;
    } else {
      recordedLine.hidden = true;
      recordedLine.textContent = "";
    }
    if (defaultsApplied.length > 0) {
      defaultsBox.textContent = `${t("wizard.defaults.prefix")} ${defaultsApplied.join(", ")}`;
      defaultsBox.hidden = false;
    } else {
      defaultsBox.hidden = true;
      defaultsBox.textContent = "";
    }
  }

  /** Syncs busy/disabled/label state of every control. The step rows hold
   * no buttons (naslo-8n0i4): only the explicit verbs (reload, plan, the
   * per-device/per-option create buttons via renderPlan), the admin act
   * (naslo-borzl) and the completion act carry disabled state. */
  function renderControls(): void {
    adminSubmit.disabled = adminBusy || sessionReady;
    adminSubmit.textContent = adminBusy
      ? t("wizard.step.admin.working")
      : sessionReady ? t("wizard.step.admin.done") : t("wizard.step.admin.submit");
    // The token/password inputs are one-shot credentials: once the session
    // exists the act is over and the values must not linger on screen.
    adminTokenInput.disabled = sessionReady;
    adminPasswordInput.disabled = sessionReady;
    // Session-gated steps: the admin act must land before anything below
    // offers a verb the server would refuse (naslo-borzl's dead end).
    applyVisibility();
    if (!sessionReady) {
      renderDevices();
      renderPlan();
      renderUsers();
      return;
    }
    reloadBtn.disabled = busy.has("storage");
    planBtn.disabled = busy.has("space");
    planBtn.textContent = busy.has("space")
      ? t("wizard.step.space.working")
      : t("wizard.step.space.plan");
    completeBtn.disabled = completing;
    completeBtn.textContent = completing ? t("wizard.completing") : t("wizard.complete");
    // The plan option buttons disable with the step (renderPlan is
    // idempotent and reads the busy set itself); the registration button
    // follows the same busy set plus its own filled inputs.
    renderSpaceActions();
    renderPlan();
  }

  // --- actions ------------------------------------------------------------
  async function runStep(key: StepKey, action: () => Promise<SetupState>): Promise<void> {
    const refs = steps[key];
    clearError(refs);
    busy.add(key);
    renderControls();
    try {
      state = await action();
      renderState();
      // 步骤成功 = 会话内事实:补刷语言真值(至多一次,见 flushPrefsOnce)。
      flushPrefsOnce();
    } catch (err: unknown) {
      showError(refs, err);
    } finally {
      busy.delete(key);
      renderControls();
    }
  }

  /** The quick-create step's three ways (setup_storage_space.go contract):
   * plan + create + record (the server observes the ledger row before
   * recording — the created fact, not the client's claim), a typed refusal
   * rendered verbatim (nothing recorded, wizard still completable via
   * skip), and the explicit skip. */
  function createBodyFor(o: StoragePlanOption, name: string): StorageCreateDiskBody {
    // naslo-fe1p: the mount point is DERIVED from the name below — same
    // admission as the redundant path (redundantCreateBodyForPlan): a name
    // carrying a path separator or a dot-dot segment would derive a mount
    // point OUTSIDE /srv/spaces and is refused here, before anything is
    // built (no partial body, no request). The signed defect token renders
    // verbatim via showError.
    assertSpaceName(name);
    const body: StorageCreateDiskBody = {
      name,
      deviceMajorMinor: o.deviceMajorMinor ?? "",
      deviceRef: o.deviceRef ?? "",
      mountPoint: `/srv/spaces/${name}`,
      fsType: o.fileSystem ?? "",
      expectedSizeBytes: o.expectedSizeBytes ?? 0,
    };
    if (o.expectedWwn !== undefined && o.expectedWwn !== "") body.expectedWwn = o.expectedWwn;
    if (o.expectedSerial !== undefined && o.expectedSerial !== "") body.expectedSerial = o.expectedSerial;
    return body;
  }

  function assertSpaceName(name: string): void {
    const nameDefect = spaceNameDefect(name);
    if (nameDefect !== null) {
      throw new Error(
        `space name rejected (${nameDefect}): the derived mount point must stay inside /srv/spaces`,
      );
    }
  }

  function createFromOption(o: StoragePlanOption): void {
    if (busy.has("space")) return;
    const name = spaceName.value.trim();
    const redundant = isCreatableRedundantOption(o);
    // naslo-yoj9: the mergerfs aggregate flow — typed branches, no member
    // disks, no formatting (its own confirm message names the branches).
    const aggregate = isCreatableMergerfsOption(o);
    void (async () => {
      clearError(steps.space);
      busy.add("space");
      renderControls();
      try {
        // Validate the name before presenting a destructive confirmation.
        // An invalid path must produce no prompt and no write request.
        assertSpaceName(name);
        if (aggregate) {
          // Fail closed before any confirm dialog: an unsendable branch
          // set never acquires a prompt or a request.
          const branches = branchText.split("\n")
            .map((line) => line.trim()).filter((line) => line !== "");
          if (mergerfsBranchesDefect(branches, o.minimumMembers ?? 0) !== null) return;
          const message = t("storage.create.mergerfsConfirm")
            .replace("{layout}", o.layout)
            .replace("{branches}", branches.join(", "));
          const confirmed = await confirmDialog({
            tier: "strong",
            titleKey: "confirm.strong.title",
            message,
            resourceName: name,
          });
          if (!confirmed || spaceName.value.trim() !== name) return;
          plan = null; // a refusal requires a fresh plan before another effect attempt
          branchText = ""; // the typed branches die with the plan
          renderControls();
          const outcome = await createStorageSpaceRedundant(
            mergerfsCreateBodyForPlan(o, name, branches),
          );
          state = await recordStorageSpace({ spaceUid: outcome.spaceUid });
          renderState();
          return;
        }
        if (redundant) {
          const members = o.memberMajorMinors.map((majorMinor, i) =>
            `${o.memberNames?.[i] ?? majorMinor} (${majorMinor}, ${humanSize(o.memberExpectedSizeBytes[i]!)})`).join(", ");
          const message = t("storage.create.redundantConfirm")
            .replace("{layout}", o.layout)
            .replace("{members}", members);
          const confirmed = await confirmDialog({
            tier: "strong",
            titleKey: "confirm.strong.title",
            message,
            resourceName: name,
          });
          if (!confirmed || spaceName.value.trim() !== name) return;
          plan = null; // a refusal requires a fresh plan before another effect attempt
          renderControls();
        } else {
          const device = `${o.deviceName ?? o.deviceMajorMinor} (${o.deviceMajorMinor})`;
          const message = t("storage.create.diskConfirm")
            .replace("{device}", device)
            .replace("{filesystem}", o.fileSystem ?? "");
          const confirmed = await confirmDialog({
            tier: "strong",
            titleKey: "confirm.strong.title",
            message,
            resourceName: name,
          });
          if (!confirmed || spaceName.value.trim() !== name) return;
          plan = null;
          renderControls();
        }
        const outcome = redundant
          ? await createStorageSpaceRedundant(
            redundantCreateBodyForPlan(o, name),
          )
          : await createStorageSpaceDisk(createBodyFor(o, name));
        // The create succeeded; record the outcome against the wizard
        // ledger. A record refusal here renders verbatim — the space may
        // exist, and the step still ends SKIPPED-or-retried honestly.
        state = await recordStorageSpace({ spaceUid: outcome.spaceUid });
        renderState();
      } catch (err: unknown) {
        showError(steps.space, err);
      } finally {
        busy.delete("space");
        renderControls();
      }
    })();
  }

  /** Registration = the operator's explicit existing-directory answer
   * (naslo-zifo5): POST /api/v1/roots observes the directory server-side
   * (absolute path, must exist and be a directory; duplicates answer
   * ALREADY_EXISTS verbatim) and creates the ledger space row; the
   * storage-space step then records it against the SAME ledger
   * observation as every other record path (写后必观察 — the recorded
   * name comes from the ledger, not from this call's claim). A typed
   * refusal renders verbatim in the step's error box and records nothing;
   * the step stays completable via the completion act's defaults. No
   * confirm dialog: registration moves, erases and mounts nothing. */
  importDirBtn.addEventListener("click", () => {
    if (busy.has("space")) return;
    const name = spaceName.value.trim();
    const path = importDirPathInput.value.trim();
    if (name === "" || path === "") return;
    void (async () => {
      clearError(steps.space);
      busy.add("space");
      renderControls();
      try {
        const root = await registerRoot({ name, path });
        state = await recordStorageSpace({ spaceUid: root.uid });
        renderState();
      } catch (err: unknown) {
        showError(steps.space, err);
      } finally {
        busy.delete("space");
        renderControls();
      }
    })();
  });

  planBtn.addEventListener("click", () => {
    if (busy.has("space")) return;
    void (async () => {
      clearError(steps.space);
      busy.add("space");
      renderControls();
      try {
        // naslo-q2qs: the plan folds the operator-chosen goal (the
        // domain's frozen vocabulary; unsupported goals come back with
        // the signed reason and render verbatim in renderPlan).
        plan = await planStorageSpaces({ goal: spaceGoal.value });
        branchText = ""; // a new plan is a new candidate list — typed branches die with the old one
        renderPlan();
      } catch (err: unknown) {
        showError(steps.space, err);
      } finally {
        busy.delete("space");
        renderControls();
      }
    })();
  });

  spaceName.addEventListener("input", () => {
    updateMountLine();
    renderSpaceActions();
    renderPlan();
  });

  importDirPathInput.addEventListener("input", () => {
    renderSpaceActions();
  });

  spaceGoal.addEventListener("change", () => {
    // A new goal is a new candidate list: plan artifacts (and their typed
    // branches) die with the old plan.
    plan = null;
    branchText = "";
    renderSpaceActions();
    renderPlan();
    updateMountLine();
  });

  reloadBtn.addEventListener("click", () => {
    if (busy.has("storage")) return;
    void (async () => {
      clearError(steps.storage);
      busy.add("storage");
      renderControls();
      try {
        devices = (await listStorageDevices()).devices;
        renderDevices();
      } catch (err: unknown) {
        // 501 NOT_IMPLEMENTED and friends render verbatim; skip stays live.
        showError(steps.storage, err);
      } finally {
        busy.delete("storage");
        renderControls();
      }
    })();
  });

  /** Scan = explicit read of the management face's suggestions. A typed
   * refusal (403 on a non-admin session, observation channel failure)
   * renders verbatim; the step stays usable. */
  usersScanBtn.addEventListener("click", () => {
    if (usersBusy) return;
    void (async () => {
      clearError(usersRefs);
      usersBusy = true;
      renderUsers();
      try {
        suggestions = (await listHostUserImportSuggestions()).suggestions;
        usersScanned = true;
        renderUsers();
      } catch (err: unknown) {
        showError(usersRefs, err);
      } finally {
        usersBusy = false;
        renderUsers();
      }
    })();
  });

  /** Import = the operator's explicit decision (发现 ≠ 导入). Success
   * re-reads the suggestions so the imported annotation comes from the
   * server's observation (写后必观察), not from this call's claim; a
   * typed refusal renders verbatim and nothing re-renders as imported. */
  function importSuggestedUser(s: HostUserImportSuggestion): void {
    if (usersBusy) return;
    void (async () => {
      clearError(usersRefs);
      usersBusy = true;
      renderUsers();
      try {
        await importHostUser({ name: s.name });
        suggestions = (await listHostUserImportSuggestions()).suggestions;
      } catch (err: unknown) {
        showError(usersRefs, err);
        if (isApiError(err) && err.code === "OPERATION_UNCERTAIN") {
          try {
            suggestions = (await listHostUserImportSuggestions()).suggestions;
          } catch (observeErr: unknown) {
            // Remove stale import actions when the post-write observation
            // failed; a retry must start from a successful fresh scan.
            suggestions = [];
            showError(usersRefs, observeErr);
          }
        }
      } finally {
        usersBusy = false;
        renderUsers();
      }
    })();
  }

  /** The completion act (naslo-8n0i4): the ONE button. 提交已填值 first —
   * a non-empty NAS name POSTs as the nas step (its refusal renders in the
   * step's error box, verbatim, and completion aborts; an empty name
   * simply stays unanswered) — then submits `{applyDefaults:true}`
   * (naslo-7unim): the operator says "the rest is fine as-is" once, and
   * the server defaults every AVAILABLE unanswered step into the same
   * defaultApplied ledger. Steps trimmed by the deployment are not
   * questions; removed steps (naslo-39jx1) never were. */
  function runComplete(): void {
    // The completion legs are session-guarded server-side (naslo-borzl):
    // without the admin act there is nothing to complete and firing would
    // only manufacture a 401 the router reads as session death. The button
    // is hidden in that world; this is the belt to that braces.
    if (completing || !sessionReady) return;
    void (async () => {
      completeErrorBox.hidden = true;
      completeErrorBox.textContent = "";
      completing = true;
      renderControls();
      // 哪一腿拒绝,拒绝落在哪个面:步骤腿 → 步骤自己的错误框;完成腿
      // → 完成区错误框。不能用 busy.has(step) 分诊——finally 已先于外层
      // catch 清掉 busy,旗标是唯一诚实的归属。
      let refusedLeg: StepKey | null = null;
      // 提交已填值(naslo-8n0i4;naslo-w7pju 起含 manager 条件步):每个
      // 步骤在「控制件的当前值 ≠ 状态文档已记录事实」时随完成按钮提交
      // ——网络步另需触过旗标(未触过的静息 dhcp 不冒充操作者作答),
      // 其余步骤空值即未作答。每腿成功都从最新响应文档重渲染徽章;
      // 拒绝中止完成,逐字落在该步错误框。
      const legs: Array<{ key: StepKey; post: () => Promise<SetupState> }> = [];
      const name = nasInput.value.trim();
      if (name !== "" && name !== state?.nasName.value) {
        legs.push({ key: "nas", post: () => setNASName({ name }) });
      }
      const tz = tzInput.value.trim();
      if (tz !== "" && tz !== state?.timezone.value) {
        legs.push({ key: "timezone", post: () => setTimezone({ timezone: tz }) });
      }
      if (netTouched) {
        const mode = netMode.value;
        const address = netAddress.value.trim();
        if (mode !== state?.network.mode || address !== (state?.network.address ?? "")) {
          legs.push({
            key: "network",
            post: () => {
              const body: { mode: string; address?: string } = { mode };
              if (address !== "") body.address = address;
              return setNetwork(body);
            },
          });
        }
      }
      try {
        for (const leg of legs) {
          clearError(steps[leg.key]);
          busy.add(leg.key);
          renderControls();
          try {
            state = await leg.post();
            renderState();
            // 步骤成功 = 会话内事实:补刷语言真值(至多一次)。
            flushPrefsOnce();
          } catch (err: unknown) {
            refusedLeg = leg.key;
            throw err;
          } finally {
            busy.delete(leg.key);
            renderControls();
          }
        }
        const res = await completeSetup({ applyDefaults: true });
        state = res.state;
        // 旧二进制的空账本可能是 null(nil slice 形状)——数组合约按缺省
        // 空集收口,渲染腿永不踩 null.length。
        defaultsApplied = res.defaultApplied ?? [];
        renderState();
        // 兜底证明点(见 flushPrefsOnce):完成成功同样证明会话;flag
        // 保证与前序步骤补刷合计至多一次。
        flushPrefsOnce();
        // Navigation is the router's call (onComplete re-probes); the
        // defaults line stays honest either way.
        opts.onComplete?.();
      } catch (err: unknown) {
        // 步骤腿的拒绝落在该步错误框(逐字、就地);完成腿落完成区。
        // 两者都保持向导可重试。
        if (refusedLeg !== null) {
          showError(steps[refusedLeg], err);
        } else {
          completeErrorBox.textContent = refusalText(err);
          completeErrorBox.hidden = false;
        }
      } finally {
        completing = false;
        renderControls();
      }
    })();
  }

  completeBtn.addEventListener("click", () => runComplete());

  /** The admin act (naslo-borzl): the wizard's FIRST durable step and the
   * one that mints the session every later step runs inside. The server's
   * answer is the authority on which path was taken (first install needs a
   * password, adoption refuses one); a refusal renders verbatim in the
   * step box and the wizard stays retryable. On success the freshly
   * minted session is proven by re-reading the state document — the same
   * 写后必观察 discipline as every other step (the session cookie alone is
   * not evidence that the wizard faces answer). */
  function runAdminAct(): void {
    if (adminBusy || sessionReady) return;
    void (async () => {
      clearError(steps.admin);
      adminBusy = true;
      renderControls();
      try {
        const token = adminTokenInput.value.trim();
        const password = adminPasswordInput.value;
        const res = await bootstrap({
          token,
          ...(password !== "" ? { password } : {}),
        });
        // The session store mirrors the established identity (the same
        // contract the login page honours); the desktop reads its role
        // from the boot probe afterwards.
        sessionStore.getState().setEstablished(res.uid, res.name);
        // 写后必观察: the state read is what proves the session, and it
        // is also where the badges come from.
        state = await getSetupState();
        sessionReady = true;
        adminTokenInput.value = "";
        adminPasswordInput.value = "";
        renderState();
        // 会话建立 = 语言真值的证明点(见 flushPrefsOnce)。
        flushPrefsOnce();
      } catch (err: unknown) {
        showError(steps.admin, err);
      } finally {
        adminBusy = false;
        renderControls();
      }
    })();
  }

  adminSubmit.addEventListener("click", () => runAdminAct());

  // Initial state fetch: badges and prefill come from the server document.
  // A 401 here is the uninitialized world's honest answer — it means the
  // admin act has not landed yet, NOT that the page is broken. The admin
  // step is the page's answer to it; the raw refusal is therefore not
  // thrown at the operator as a page-level error (that was naslo-borzl's
  // reported symptom: a settings form plus an unactionable 401 banner).
  void (async () => {
    try {
      state = await getSetupState();
      sessionReady = true;
      renderState();
    } catch (err: unknown) {
      if (isApiError(err) && err.status === 401) {
        // No session yet: the admin act is the page's answer to it, and
        // its "already set up? sign in" link covers the world where the
        // token no longer serves (an initialized box whose session
        // expired mid-wizard — the server refuses that token either way,
        // verbatim). The wizard never guesses which of the two it is.
        sessionReady = false;
        sessionAbsentProven = true;
        // naslo-zofa1: uninitialized world skips the welcome gate — the
        // token form IS the first screen (用户裁决「直接要求输入 token」).
        formRevealed = true;
        renderState();
        return;
      }
      loadError.textContent = refusalText(err);
      loadError.hidden = false;
    } finally {
      stateProbeDone = true;
      // renderState/renderControls above ran before the flag settled; one
      // more pass publishes the classified world (admin form OR steps).
      renderState();
      renderControls();
    }
  })();

  const unsubLanguage = languageStore.subscribe(() => {
    applyI18n(root, languageStore.getState().locale);
    renderState();
    renderControls();
  });

  // Initial paint.
  applyI18n(root);
  renderState();
  renderControls();

  return {
    root,
    destroy: () => {
      unsubLanguage();
      // The shared selector holds its own languageStore subscription —
      // drop it with the page or it would refresh a detached node.
      languageSelector.destroy();
      root.remove();
    },
  };
}
