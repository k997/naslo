/*
 * Apps admin view (naslo-4kl over naslo-ufl) over api/apps.ts
 * (internal/api/apps.go + catalog.go — the wire contract; this file only
 * renders).
 *
 * Layout (architecture.md §11.1 管理页形状): list → detail. The list is
 * the catalog face (GET /api/v1/apps); the detail consumes the whole
 * lifecycle subtree: record (GET {uid}), observed runtime (GET runtime),
 * bounded logs lookback (GET logs?tail&service), start/stop (POST),
 * upgrade (POST upgrade — §7 用户触发), uninstall (DELETE, data retained)
 * and delete-data (POST data/delete, 单独确认).
 *
 * Dangerous gates (server-owned; the view only carries the read state):
 *   - upgrade/uninstall: STRONG-tier confirm (type the app name) then the
 *     read entityVersion as If-Match; a stale anchor answers 409 with the
 *     current version — the refusal renders verbatim and the detail is
 *     RE-READ (the user re-decides on B; never a blind retry);
 *   - upgrade preview half = the facts already on screen (record status +
 *     observed services) + the scope note (pull per the compose file as it
 *     stands, containers replaced, data dirs untouched, the engine
 *     read-back proves the outcome);
 *   - delete-data: strong confirm, only offered for an Uninstalled record
 *     whose data is not yet destroyed;
 *   - Official apps: lifecycle belongs to the dedicated integration code
 *     (§7) — the GENERIC verbs refuse them by design (typed
 *     NOT_IMPLEMENTED), so the official detail renders the official verbs
 *     on their own admin routes (naslo-z7qd) instead of fake generic
 *     buttons. The running state is the dedicated observation read face
 *     (naslo-sqfed, GET official runtime): observed once when the detail of
 *     an Active official app opens, again on refresh — the status line is
 *     the honest three-valued word (running/stopped from the proven ps
 *     read-back, unknown when no observation is available), never a folded
 *     product state.
 *
 * Official install cards (naslo-27se, naslo-l52m ①): name + port + the
 * OPTIONAL mount picker. The picker lists every Shared Folder of every
 * registered space, NOTHING pre-ticked — the operator's ticks are the only
 * submitted subset (the same ruling as storageView's redundant member
 * selection). A folder's host path is the space root's path joined with
 * the folder's relative path, computed here and DISPLAYED next to each
 * checkbox so the operator sees exactly what will be mounted. Empty
 * selection = no mounts (the v1 default is preserved).
 *
 * Engine words (state/health/command) render verbatim; health "" is the ps
 * dialect's honest "no HEALTHCHECK declared", never read as healthy.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  acknowledgeAppCompose,
  deleteAppData,
  deleteOfficialAppData,
  getApp,
  getAppCompose,
  getAppComposeDrift,
  getAppLogs,
  installOfficialImmich,
  installOfficialJellyfin,
  listApps,
  observeApp,
  observeOfficialApp,
  startApp,
  startOfficialApp,
  stopApp,
  stopOfficialApp,
  takeoverApp,
  uninstallApp,
  uninstallOfficialApp,
  upgradeApp,
  upgradeOfficialApp,
  addAppVolume,
  getAppVolumeMounts,
  listAppVolumes,
  removeAppVolume,
  type AppDataMapping,
  type AppDrift,
  type AppListItem,
  type AppRecord,
  type AppRuntime,
  type AppVolumeMounts,
  type OfficialExternalLibrary,
  type OfficialInstallRequest,
  type OfficialMediaMount,
  type OfficialUpgradeRequest,
} from "../../api/apps.ts";
import { listRootFolders, listRoots } from "../../api/roots.ts";
import { notify } from "../../ui/notify.ts";

/** Kind/status label maps (naslo-9o28c): the closed wire vocabulary
 * (api/apps.ts — kind ∈ Generic/Official/ExternalCompose, status ∈
 * Active/Uninstalled) renders its localized word; an unknown value stays
 * VERBATIM (the §C6 source pattern — never an invented label). The
 * lifecycle decisions below keep comparing the WIRE words. */
const APP_KIND_LABEL_KEYS: Record<string, CatalogKey> = {
  Generic: "labels.appKind.Generic",
  Official: "labels.appKind.Official",
  ExternalCompose: "labels.appKind.ExternalCompose",
};

const APP_STATUS_LABEL_KEYS: Record<string, CatalogKey> = {
  Active: "labels.appStatus.Active",
  Uninstalled: "labels.appStatus.Uninstalled",
};

function appKindLabel(kind: string): string {
  const key = APP_KIND_LABEL_KEYS[kind];
  return key === undefined ? kind : t(key);
}

function appStatusLabel(status: string): string {
  const key = APP_STATUS_LABEL_KEYS[status];
  return key === undefined ? status : t(key);
}
import { confirmDialog } from "../../ui/confirm.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { connectCardBody, officeCard } from "./officialConnectSection.ts";
import { openFormDialog } from "../../ui/formDialog.ts";

/** The bounded tail choices the view offers (the domain's 1..10000 budget;
 * the caller states its lookback explicitly — no invented default beyond
 * the preselected 500). */
export const LOG_TAIL_CHOICES = [100, 500, 1000, 5000] as const;

/** One picker candidate (naslo-l52m ①): a Shared Folder inside a
 * registered space, plus the host path the server would mount. The host
 * path is computed HERE (space root path + the folder's relative path) and
 * displayed so the operator sees exactly what will be mounted; the
 * container-side path is derived server-side and never on this wire. */
interface MountCandidate {
  /** Checkbox identity: space uid + folder uid (stable, unique per row). */
  key: string;
  /** The Shared Folder's stable ID (server-side mount-path segment). */
  sharedFolderId: string;
  /** The host directory that will be mounted (absolute, computed here). */
  hostPath: string;
  /** The row label: space name + folder name (product data, verbatim). */
  label: string;
}

/** folderHostPath joins a space root's path with a folder's relative path
 * (the Core face stores the folder path as a canonical relative path, so
 * the absolute host path is derived here, not invented). */
function folderHostPath(rootPath: string, folderPath: string): string {
  const base = rootPath.replace(/\/+$/, "");
  const rel = folderPath.replace(/^\/+/, "").replace(/\/+$/, "");
  if (rel === "" || rel === ".") return base;
  return `${base}/${rel}`;
}

/** One official integration's install card state (naslo-27se). The name
 * and port ride the request verbatim; the installed note derives from the
 * list (an Active Official app with that name is what the server's
 * resume-by-name sees); the mount picker (naslo-l52m ①) keeps this card's
 * ticks (the candidate list itself is shared by both cards — one read of
 * the same facts). */
interface OfficialCardState {
  name: string;
  port: string;
  working: boolean;
  refusal: Refusal | null;
  mountTicks: Set<string>;
}

function officialCard(kind: "jellyfin" | "immich"): OfficialCardState {
  return {
    name: t(kind === "jellyfin" ? "apps.official.jellyfin.defaultName" : "apps.official.immich.defaultName"),
    port: kind === "jellyfin" ? "8096" : "2283",
    working: false,
    refusal: null,
    mountTicks: new Set<string>(),
  };
}

/** The card's selected mounts as the jellyfin leg's declaration (field
 * order follows the candidate list, so the wire set is deterministic). */
function selectedMediaMounts(candidates: MountCandidate[], state: OfficialCardState): OfficialMediaMount[] {
  const out: OfficialMediaMount[] = [];
  for (const c of candidates) {
    if (state.mountTicks.has(c.key)) {
      out.push({ sharedFolderId: c.sharedFolderId, hostPath: c.hostPath });
    }
  }
  return out;
}

/** The same ticks as the immich leg's External Library declaration (the
 * curated package derives the container path from the stable ID, so the
 * folder's uid rides as folderId). */
function selectedExternalLibraries(
  candidates: MountCandidate[],
  state: OfficialCardState,
): OfficialExternalLibrary[] {
  const out: OfficialExternalLibrary[] = [];
  for (const c of candidates) {
    if (state.mountTicks.has(c.key)) {
      out.push({ folderId: c.sharedFolderId, hostDir: c.hostPath });
    }
  }
  return out;
}

export function renderAppsView(root: HTMLElement): void {
  let apps: AppListItem[] = [];
  let listError: Refusal | null = null;
  let selected: string | null = null;
  let record: AppRecord | null = null;
  let detailError: Refusal | null = null;
  let runtime: AppRuntime | null = null;
  let runtimeError: Refusal | null = null;
  // compose 漂移观察(naslo-qwbcp):详情打开即读一次,行内呈现三词与
  // 指纹;Changed 时给「接受为新基线」动作(域门在服务端)。
  let drift: AppDrift | null = null;
  let driftError: Refusal | null = null;
  // 数据映射面(naslo-0g55d):映射表当前行 + 运行时确认收据(引擎读回
  // 真实挂载 × 映射表对照)。两个读各有独立序号(与 driftSeq 同款裁决:
  // 互不使对方在飞读失效)。装后 CRUD(添加/移除)成功后重读清单+确认,
  // 行内呈现落定事实。
  let mappings: AppDataMapping[] | null = null;
  let mappingsError: Refusal | null = null;
  let volumeMounts: AppVolumeMounts | null = null;
  let volumeMountsError: Refusal | null = null;
  let mappingsSeq = 0;
  let mountsSeq = 0;
  // 映射表单的引用候选(空间 + 共享目录;与官方安装卡共用一次
  // loadMountCandidates 的 Core 事实读)。
  let mountSpaces: { uid: string; name: string }[] = [];
  let logs: string | null = null;
  let logsError: Refusal | null = null;
  let logsLoading = false;
  let submitRefusal: Refusal | null = null;
  let working: "start" | "stop" | "upgrade" | "uninstall" | "deleteData" | "takeover" | "acknowledge" | "removeMapping" | null = null;
  let listLoading = false;
  let listSeq = 0;
  let detailSeq = 0;
  // 漂移观察的独立序号(naslo-qwbcp):drift 读不与 runtime/logs 竞争
  // "最新请求"语义——它不使任何在飞读失效,只是自己的最新一次胜出
  // (共享 detailSeq 会让后开的 drift 读把 runtime 应答判为过期丢弃)。
  let driftSeq = 0;
  // 官方集成安装卡(naslo-27se):专用 admin 路由,不是 catalog。
  const official = {
    jellyfin: officialCard("jellyfin"),
    immich: officialCard("immich"),
  };
  // 官方应用详情(naslo-z7qd 生命周期 + naslo-sqfed 观察读面):最近一次
  // 观察的回执(详情打开即 GET 读回一次;启停动词的引擎读回同样落在这里,
  // 比只读观察更新)与升级的端口输入值。独立序号(driftSeq 同款裁决):
  // 官方观察读不与 runtime/logs/drift 竞争「最新请求」语义。
  let officialRuntime: AppRuntime | null = null;
  let officialRuntimeError: Refusal | null = null;
  let officialRuntimeLoading = false;
  let officialRuntimeSeq = 0;
  let officialPort = "";
  // 挂载 picker(naslo-l52m ①):两张安装卡共用同一份候选(同一份 roots/
  // folders 事实只读一次;两条腿的差异只在提交时的投影字段,不在候选集)。
  // 状态归本视图实例:读失败不粘死——拒绝框自带重试(见 mountPicker)。
  let mountCandidates: MountCandidate[] = [];
  let mountsLoaded = false;
  let mountsError: Refusal | null = null;
  // 打开中的安装弹窗里的 picker repaint 钩子(naslo-<apps-merge>):候选
  // 装载/失败后原地重绘节点,不整体重渲染(弹窗不被重建、输入不丢)。
  const activePickerRepaints = new Set<() => void>();

  function render(): void {
    root.replaceChildren();
    if (selected !== null) renderDetail();
    else renderList();
  }

  /* --- list --------------------------------------------------------------- */
  function renderList(): void {
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-list-reload", "data-i18n": "apps.list.reload" },
    t("apps.list.reload"));
    reload.addEventListener("click", () => void loadApps());
    root.append(pageHeader("apps.list.title", { actions: [reload] }));

    if (listError !== null) root.append(errorBox("apps-list-error", listError));
    if (listLoading && apps.length === 0 && listError === null) {
      root.append(skeleton("apps-list-loading", { rows: 4 }));
    }

    // 官方集成安装卡(naslo-27se)在列表之上:安装入口先于台账。
    renderOfficialSection();

    const table = el("table", { class: "settings-table", "data-testid": "apps-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of ["apps.list.col.name", "apps.list.col.kind", "apps.list.col.status"] as const) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const app of apps) {
      const row = el("tr", { class: "settings-row", "data-testid": "app-row", "data-app-uid": app.uid });
      row.append(
        el("td", { class: "settings-name" }, app.name),
        // naslo-9o28c: kind/status ride their label maps; an unknown wire
        // value stays verbatim.
        el("td", { "data-testid": "app-row-kind" }, appKindLabel(app.kind)),
        el("td", { "data-testid": "app-row-status" }, appStatusLabel(app.status)),
      );
      row.addEventListener("click", () => {
        selected = app.uid;
        record = null;
        detailError = null;
        runtime = null;
        runtimeError = null;
        drift = null;
        driftError = null;
        logs = null;
        logsError = null;
        officialRuntime = null;
        officialRuntimeError = null;
        officialRuntimeLoading = false;
        officialRuntimeSeq++;
        officialPort = "";
        submitRefusal = null;
        mappings = null;
        mappingsError = null;
        volumeMounts = null;
        volumeMountsError = null;
        render();
        void loadDetail(selected);
      });
      tbody.append(row);
    }
    table.append(tbody);
    root.append(table);
    if (apps.length === 0 && listError === null && !listLoading) {
      root.append(el("p", { class: "settings-empty", "data-testid": "apps-list-empty" },
        t("apps.list.empty")));
    }
  }

  /* --- official integrations (naslo-27se) --------------------------------- */
  // 专用 admin 路由(catalog 安装恒 Generic,Official 不经该路径):name +
  // port 两个输入 + 可选的挂载 picker(naslo-l52m ①)+ 安装按钮;已安装状态
  // 按列表事实派生(Active Official 同名在场 = 服务端的 resume-by-name 所
  // 见);typed 拒绝逐字呈现。
  function renderOfficialSection(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "apps-official" });
    section.append(pageHeader("apps.official.title", { level: 4 }));
    section.append(el("p", { class: "settings-scope", "data-testid": "apps-official-install-scope",
      "data-i18n": "apps.official.install.scope" }, t("apps.official.install.scope")));
    // naslo-<apps-merge>(2026-11-11 用户裁决「安装和连接已有实例怎么还两个
    // 界面,想办法整合」):一个集成 ONE 张卡——安装(托管,本机创建)与连接
    // 已有实例(外部,用户自跑)是该集成的两个动作,同卡并列、各开一个弹窗;
    // 不再有「Official integrations 安装区 + Connect an existing instance
    // 连接区」两套界面。派生事实(托管安装已登记/已连接)都在行内。
    section.append(officialUnifiedCard("jellyfin", official.jellyfin));
    section.append(officialUnifiedCard("immich", official.immich));
    // ONLYOFFICE Document Server(回归修复,sanlo-<apps-merge> 整合时整卡漏掉):
    // DS 由用户自跑、NAS 从不安装它,因此它只有「连接已有实例」一种方式
    // ——与 jellyfin/immich 同一种卡结构、同一条弹窗流程。
    section.append(officeCard());
    root.append(section);
    // picker 候选惰性装载(进面一次;读失败在原位呈现 typed 拒绝,不用空集
    // 伪装"没有可选目录"——诚实降级,纪律 5)。
    if (!mountsLoaded && mountsError === null) void loadMountCandidates();
  }

  /** loadMountCandidates 读 Core 的 roots/folders 事实面,铺开 picker 候选
   * (每个已登记空间下的每个 Shared Folder 一行;宿主路径在客户端按
   * root.path + folder.path 派生并显示,操作者看见的就是将被挂载的路径)。 */
  async function loadMountCandidates(): Promise<void> {
    try {
      const { roots } = await listRoots();
      const candidates: MountCandidate[] = [];
      const spaces: { uid: string; name: string }[] = [];
      for (const root_ of roots) {
        spaces.push({ uid: root_.uid, name: root_.name });
        // 单个空间的 folders 读失败:整批拒绝(不静默跳过——少列一个候选
        // 就是少给操作者一个真实可选目录,那是 fail-open)。
        const res = await listRootFolders(root_.uid);
        const folders = Array.isArray(res?.folders) ? res.folders : [];
        for (const f of folders) {
          candidates.push({
            key: `${root_.uid}/${f.uid}`,
            sharedFolderId: f.uid,
            hostPath: folderHostPath(root_.path, f.path),
            label: `${root_.name} / ${f.name}`,
          });
        }
      }
      mountCandidates = candidates;
      mountSpaces = spaces;
      mountsLoaded = true;
      mountsError = null;
    } catch (e) {
      mountsError = refuseOf(e);
    }
    // 原地重绘打开中的 picker(候选/拒绝/重试按钮的既定形态);无弹窗
    // 打开时是空操作,列表视图无需重渲染。
    for (const paint of [...activePickerRepaints]) paint();
  }

  /** mountPicker 是 naslo-l52m ① 的共享目录多选:一个候选一个复选框,
   * **什么都不预选**——操作者勾选的那个子集才是提交内容(storageView
   * 的 redundant 成员选择同款裁决)。每个复选框旁显示派生出的宿主路径,
   * 操作者看见的就是将被挂载的东西。update() 就地刷新已选行数,不重建
   * 输入框(焦点不丢)。 */
  function mountPicker(
    kind: "jellyfin" | "immich",
    state: OfficialCardState,
    onChange: () => void,
  ): { node: HTMLElement; update: () => void; dispose: () => void } {
    const testId = `apps-official-${kind}-mounts`;
    const pick = el("div", { class: "settings-memberpick", "data-testid": testId });
    let countLine: HTMLElement | null = null;

    const update = (): void => {
      if (countLine === null) return;
      const n = state.mountTicks.size;
      countLine.textContent = n === 0
        ? t("apps.official.mounts.none")
        : t("apps.official.mounts.selected").replace("{count}", String(n));
    };

    // build 是幂等的原地重绘(候选装载/失败/重试后调用):先清空再按当前
    // 事实铺开。state.mountTicks 保留勾选,所以重绘不丢操作者的选择。
    const build = (): void => {
      pick.replaceChildren(el("p", { class: "settings-label", "data-i18n": "apps.official.mounts.title" },
        t("apps.official.mounts.title")));
      countLine = el("p", { class: "settings-scan", "data-testid": `${testId}-count` });
      if (mountsError !== null) {
        // 拒绝框自带重试(errorBox 的既定形态):读失败不粘死。
        pick.append(errorBox(`${testId}-error`, mountsError, {
          retry: () => {
            mountsError = null;
            build();
            void loadMountCandidates();
          },
          retryKey: "apps.official.mounts.retry",
        }));
        return;
      }
      if (!mountsLoaded) {
        pick.append(skeleton(`${testId}-loading`, { rows: 2 }));
        return;
      }
      if (mountCandidates.length === 0) {
        pick.append(el("p", { class: "settings-empty", "data-testid": `${testId}-empty`,
          "data-i18n": "apps.official.mounts.empty" }, t("apps.official.mounts.empty")));
        update();
        pick.append(countLine);
        return;
      }
      for (const c of mountCandidates) {
        const safe = c.key.replace(/[^A-Za-z0-9_-]/g, "_");
        const box = el("input", {
          type: "checkbox",
          "data-testid": `${testId}-${safe}`,
          "data-mount-key": c.key,
        });
        box.checked = state.mountTicks.has(c.key);
        box.addEventListener("change", () => {
          if (box.checked) state.mountTicks.add(c.key);
          else state.mountTicks.delete(c.key);
          update();
          onChange();
        });
        const label = el("label", {
          class: "settings-label settings-check",
          "data-testid": `${testId}-row-${safe}`,
        });
        label.append(box, el("span", {}, ` ${c.label} `),
          el("span", { class: "settings-mono", "data-testid": `${testId}-host-${safe}` }, c.hostPath));
        pick.append(label);
      }
      pick.append(el("p", { class: "settings-scope", "data-testid": `${testId}-scope`,
        "data-i18n": "apps.official.mounts.scope" }, t("apps.official.mounts.scope")));
      update();
      pick.append(countLine);
    };

    build();
    activePickerRepaints.add(build);
    const dispose = (): void => {
      activePickerRepaints.delete(build);
    };
    return { node: pick, update, dispose };
  }


  /** 一张集成卡(naslo-<apps-merge>):标题 + 派生事实(托管安装已登记 /
   * 已连接外部实例)+ 两个动作按钮(安装…/连接已有实例…),表单各自开在
   * 弹窗里(ui/formDialog.ts)——页面不再随功能增长下拉。安装弹窗带名称/
   * 端口/挂载 picker;连接弹窗由 connectCardBody 提供(共享实现,同一
   * wire 契约)。 */
  function officialUnifiedCard(kind: "jellyfin" | "immich", state: OfficialCardState): HTMLElement {
    const card = el("div", { class: "settings-connect-card",
      "data-testid": `apps-official-${kind}-card` });

    // 行内状态副标题(成熟形态:一行事实,长说明归弹窗)。
    const installedNote = el("p", { class: "settings-scan",
      "data-testid": `apps-official-${kind}-installed`,
      "data-i18n": "apps.official.installed" }, t("apps.official.installed"));
    const notSetUp = el("p", { class: "settings-scan",
      "data-testid": `apps-official-${kind}-not-set-up`,
      "data-i18n": "apps.official.notSetUp" }, t("apps.official.notSetUp"));
    const paintInstalled = (): void => {
      // Active Official 同名在场(服务端 resume-by-name 的所见事实;异族
      // 同名的占用由服务端 typed 拒绝呈现,不在此预判)。
      const installed = apps.some((a) =>
        a.kind === "Official" && a.status === "Active" && a.name === state.name);
      installedNote.hidden = !installed;
      notSetUp.hidden = installed;
    };
    paintInstalled();

    const actions = el("div", { class: "settings-connect-actions" });

    // 安装(naslo-27se):名称 + 端口 + 挂载 picker,全在弹窗里。
    // 主操作:行右侧一个按钮(短动词,不重复集成名——名称已在行首)。
    const installOpen = el("button", { type: "button", class: "settings-action settings-action-primary",
      "data-testid": `apps-official-${kind}-install-open`,
      "data-i18n": "apps.official.setup" },
    t("apps.official.setup"));
    installOpen.addEventListener("click", () => {
      const nameInput = el("input", {
        type: "text",
        "data-testid": `apps-official-${kind}-name`,
        "aria-label": t(`apps.official.${kind}.name`),
        value: state.name,
        autocomplete: "off",
        spellcheck: "false",
      });
      nameInput.addEventListener("input", () => {
        state.name = nameInput.value;
        paintInstalled();
      });
      const portInput = el("input", {
        type: "text",
        "data-testid": `apps-official-${kind}-port`,
        "aria-label": t(`apps.official.${kind}.port`),
        value: state.port,
        inputMode: "numeric",
        autocomplete: "off",
      });
      portInput.addEventListener("input", () => {
        state.port = portInput.value;
      });
      const picker = mountPicker(kind, state, () => {});
      void openFormDialog({
        titleKey: `apps.official.${kind}.install`,
        noteKey: "apps.official.install.scope",
        fields: [
          { labelKey: `apps.official.${kind}.name`, input: nameInput, testid: `apps-official-${kind}-name` },
          { labelKey: `apps.official.${kind}.port`, input: portInput, testid: `apps-official-${kind}-port` },
        ],
        appendNodes: [picker.node],
        submitTestid: `apps-official-${kind}-install`,
        submitKey: `apps.official.${kind}.install`,
        pendingKey: `apps.official.${kind}.installing`,
        // 输入值在提交时读取(控件此刻的事实,不是事件快照);形状门归
        // 服务端(1..65535,域词汇逐字)。拒绝原词上抛 → 弹窗内逐字;
        // 成功关窗,列表重读(写后必观察)与已安装注记就地刷新。
        onSubmit: async () => {
          await runOfficialInstall(kind, state,
            nameInput.value.trim(), Number(portInput.value.trim()));
          if (state.refusal !== null) throw state.refusal;
        },
      }).finally(() => {
        picker.dispose();
        paintInstalled();
      });
    });

    // 连接已有实例(naslo-l52m §4.1 路径 a):共享实现(connectCardBody),
    // 表单与拒绝都在它自己的弹窗里。naslo-<apps-merge> 复审(用户:两个等权
    // 按钮不是成熟 UI):安装是主操作(primary),连接是次要动作,以文字
    // 动作挂在主按钮旁(testid 不变),不再并列两个大按钮。
    actions.append(installOpen, connectCardBody(kind, apps, { secondary: true }));

    const main = el("div", { class: "settings-connect-card-main" });
    main.append(
      el("h4", { class: "settings-connect-card-title",
        "data-i18n": `apps.official.${kind}.name` }, t(`apps.official.${kind}.name`)),
      installedNote,
      notSetUp,
    );
    card.append(main, actions);
    return card;
  }


  async function runOfficialInstall(
    kind: "jellyfin" | "immich",
    state: OfficialCardState,
    name: string,
    hostPort: number,
  ): Promise<void> {
    if (state.working) return;
    state.working = true;
    state.refusal = null;
    try {
      // 空选择 = 不挂载:字段整个省略,wire 与 v1 逐字节相同(默认不是"空
      // 数组",是"没有这个声明")。
      const mounts = selectedMediaMounts(mountCandidates, state);
      const external = selectedExternalLibraries(mountCandidates, state);
      const req: OfficialInstallRequest = kind === "jellyfin"
        ? { name, hostPort, ...(mounts.length > 0 ? { mediaMounts: mounts } : {}) }
        : { name, hostPort, ...(external.length > 0 ? { external } : {}) };
      const res = kind === "jellyfin"
        ? await installOfficialJellyfin(req)
        : await installOfficialImmich(req);
      notify(t("apps.official.done").replace("{name}", res.app.name));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — a submit's outcome is never
      // "nothing happened"; the re-read below is the observation.
      state.refusal = refuseOf(e);
    }
    // 写后必观察:成功与拒绝都重读列表(新记录/占用事实以列表为准)。
    // 弹窗开着时不整体重渲染(输入不丢);列表重读后由调用方就地刷
    // 派生注记。拒绝留在 state.refusal 里,由弹窗的 onSubmit 原词上抛。
    state.working = false;
    await loadApps();
    if (state.refusal === null) render();
  }

  /* --- detail --------------------------------------------------------------- */
  function renderDetail(): void {
    if (record === null) {
      if (detailError !== null) root.append(errorBox("apps-detail-error", detailError));
      else {
        root.append(skeleton("apps-detail-loading", { rows: 4 }));
      }
      root.append(backButton());
      return;
    }
    const d = record;
    if (submitRefusal !== null) root.append(errorBox("apps-submit-error", submitRefusal));
    // Internal identifier (uid class, qna/07 §I.3): OUT of the default
    // field list, into a collapsed advanced row — queryable, never
    // deleted, never rewritten. Unknown/unmapped fields keep their raw
    // rows below; the fold only carries the identifier face.
    const advanced = el("details", { class: "settings-advanced",
      "data-testid": "app-fields-advanced" });
    advanced.append(el("summary", {}, t("labels.apps.advanced")));
    const uidRow = el("div", { class: "settings-field", "data-testid": "app-fields-uid-row" });
    uidRow.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "apps.fields.uid" }, t("apps.fields.uid")),
      el("span", { class: "settings-mono", "data-testid": "app-fields-uid" }, d.uid),
    );
    advanced.append(uidRow);
    root.append(
      el("h3", { class: "settings-detailtitle", "data-testid": "app-name" }, d.name),
      advanced,
      // naslo-9o28c: the record's kind/status render their label words.
      fieldRow("apps.fields.kind", appKindLabel(d.kind)),
      fieldRow("apps.fields.status", appStatusLabel(d.status)),
      // naslo-q8s4p: 导入实例的原 compose 项目名(接管的事实锚,只读呈现——
      // 它不是寻址输入,引擎寻址词只在服务端)。
      ...(d.composeProject ? [rawRow("composeProject", d.composeProject)] : []),
      rawRow("entityVersion", String(d.entityVersion)),
      rawRow("dataDestroyed", String(d.dataDestroyed)),
      fieldRow("apps.fields.updated", d.updatedAt),
    );

    if (d.kind === "Official") {
      // §7: Official 的生命周期归其专用集成代码——通用动词对它是 typed
      // NOT_IMPLEMENTED(域层的诚实拒绝),因此这里渲染**专用面上的官方动词**
      // (naslo-z7qd),不是通用按钮的伪装副本。
      root.append(el("p", { class: "settings-scope", "data-testid": "apps-official-scope",
        "data-i18n": "apps.official.scope" }, t("apps.official.scope")));
      renderOfficialRuntimePanel();
      renderOfficialActions();
      root.append(backButton());
      return;
    }

    renderRuntimePanel();
    renderLogsPanel();
    renderDriftPanel();
    renderMappingsPanel();
    renderActions();
    root.append(backButton());
  }

  /* --- compose drift (naslo-qwbcp) ----------------------------------------- */
  // 漂移行(§7「保留外部修改」的呈现面):state 三词 Clean|Changed|Missing
  // 逐字(Missing 是文件被外部删除的诚实事实,不折算),基线/现算指纹
  // 原样呈现;Changed 时给「接受为新基线」动作——把外部修改立为记录声明
  // 是显式的危险写动作,域门(姿态门 41uf1/网络门 0v295/CAS)在服务端。
  function renderDriftPanel(): void {
    const d = record;
    if (d === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "apps-drift-panel" });
    const refresh = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-drift-refresh", "data-i18n": "apps.drift.refresh" },
    t("apps.drift.refresh"));
    refresh.addEventListener("click", () => void loadDrift(d.uid));
    section.append(pageHeader("apps.drift.title", { level: 4, actions: [refresh] }));
    section.append(el("p", { class: "settings-scope", "data-testid": "apps-drift-scope",
      "data-i18n": "apps.drift.scope" }, t("apps.drift.scope")));
    if (driftError !== null) {
      // 读失败(无 compose 面的记录 typed NOT_FOUND 等)在原位呈现 typed
      // 拒绝,不用空行伪装"没有漂移"。
      section.append(errorBox("apps-drift-error", driftError));
    } else if (drift !== null) {
      // state 三词逐字(呈现词汇不翻译);指纹是 hex 事实,mono 原样。
      section.append(fieldRow("apps.drift.stateLabel", drift.state));
      section.append(rawRow("baseline", drift.baseline));
      if (drift.current !== undefined && drift.current !== "") {
        section.append(rawRow("current", drift.current));
      }
      if (drift.state === "Changed") {
        section.append(
          actionButton("apps-actions-acknowledge", "apps.drift.acknowledge",
            working === "acknowledge" ? "apps.drift.acknowledging" : "apps.drift.acknowledge",
            () => void confirmAcknowledge()),
          el("p", { class: "settings-scope", "data-testid": "apps-drift-acknowledge-scope",
            "data-i18n": "apps.drift.acknowledgeScope" }, t("apps.drift.acknowledgeScope")),
        );
      }
    } else {
      section.append(skeleton("apps-drift-loading", { rows: 1 }));
    }
    root.append(section);
  }

  /** confirmAcknowledge 基线确认(naslo-qwbcp):危险确认照本页先例——
   * strong 档强确认(键入应用名);随后是显式豁免勾选的表单弹窗
   * (acceptSecurityDeviations 默认不勾:姿态豁免是操作者的显式决定,
   * 视图不代答;0v295 网络边界门不豁免,typed 拒绝逐字呈现在弹窗错误槽)。
   * expectedVersion 是详情读到的 entityVersion(If-Match 语义的 CAS 锚;
   * 锚漂移 409 逐字呈现,详情重读重决定,绝不盲重试)。 */
  async function confirmAcknowledge(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.drift.acknowledgeConfirm").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!ok) return;
    const acceptBox = el("input", { type: "checkbox",
      "data-testid": "apps-drift-accept-deviations" });
    await openFormDialog({
      titleKey: "apps.drift.acknowledgeTitle",
      noteKey: "apps.drift.acknowledgeDialogScope",
      fields: [
        { labelKey: "apps.drift.acceptDeviations", input: acceptBox,
          testid: "apps-drift-accept-deviations" },
      ],
      submitTestid: "apps-drift-acknowledge-submit",
      submitKey: "apps.drift.acknowledge",
      pendingKey: "apps.drift.acknowledging",
      onSubmit: async () => {
        await acknowledgeAppCompose(d.uid, d.entityVersion, acceptBox.checked);
        notify(t("apps.drift.acknowledgeDone"));
      },
    });
    // 写后必观察:成功与拒绝都重读详情(漂移行随详情重读刷新;409/428
    // 原词留在弹窗错误槽,绝不盲重试)。
    await loadDetail(d.uid);
  }

  async function loadDrift(uid: string): Promise<void> {
    const mine = ++driftSeq;
    try {
      const d = await getAppComposeDrift(uid);
      if (mine !== driftSeq) return;
      drift = d;
      driftError = null;
    } catch (e) {
      if (mine !== driftSeq) return;
      drift = null;
      driftError = refuseOf(e);
    } finally {
      if (mine === driftSeq) render();
    }
  }

  /* --- data mappings (naslo-0g55d) ----------------------------------------- */
  // 数据映射面板(§7「数据映射」):映射表当前行 + 运行时确认(引擎
  // inspect 读回的真实挂载与映射表对照)。映射是产品层声明,宿主路径不在
  // 面上——引擎读回的宿主源(mounted 行的 observedSource)原样呈现;
  // 添加/移除是管理写动作,域门(Active 应用/引用存在性/同 target 撞)
  // typed 拒绝逐字呈现在弹窗错误槽。
  async function loadMappings(uid: string): Promise<void> {
    const mine = ++mappingsSeq;
    try {
      const list = await listAppVolumes(uid);
      if (mine !== mappingsSeq) return;
      mappings = list.mappings;
      mappingsError = null;
    } catch (e) {
      if (mine !== mappingsSeq) return;
      mappings = null;
      mappingsError = refuseOf(e);
    } finally {
      if (mine === mappingsSeq) render();
    }
  }

  async function loadVolumeMounts(uid: string): Promise<void> {
    const mine = ++mountsSeq;
    try {
      const v = await getAppVolumeMounts(uid);
      if (mine !== mountsSeq) return;
      volumeMounts = v;
      volumeMountsError = null;
    } catch (e) {
      if (mine !== mountsSeq) return;
      volumeMounts = null;
      volumeMountsError = refuseOf(e);
    } finally {
      if (mine === mountsSeq) render();
    }
  }

  /** refLabel 把一条映射的被引用产品行渲染成可读词(类别词 + UID;refPath
   * 携带时追加)。UID 原样呈现——它是稳定产品引用,不是内部装饰。 */
  function refLabel(m: AppDataMapping): string {
    const kind = m.refKind === "Space"
      ? t("apps.mappings.formRefKindSpace")
      : m.refKind === "Folder"
      ? t("apps.mappings.formRefKindFolder")
      : m.refKind;
    const path = m.refPath !== undefined && m.refPath !== "" ? ` / ${m.refPath}` : "";
    return `${kind} ${m.refUid}${path}`;
  }

  function renderMappingsPanel(): void {
    const d = record;
    if (d === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "apps-mappings-panel" });
    const refresh = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-mappings-refresh", "data-i18n": "apps.mappings.refresh" },
    t("apps.mappings.refresh"));
    refresh.addEventListener("click", () => {
      void loadMappings(d.uid);
      void loadVolumeMounts(d.uid);
    });
    const add = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-mappings-add", "data-i18n": "apps.mappings.add" },
    t("apps.mappings.add"));
    add.addEventListener("click", () => void openMappingForm(d));
    section.append(pageHeader("apps.mappings.title", { level: 4, actions: [refresh, add] }));
    section.append(el("p", { class: "settings-scope", "data-testid": "apps-mappings-scope",
      "data-i18n": "apps.mappings.scope" }, t("apps.mappings.scope")));

    if (mappingsError !== null) {
      section.append(errorBox("apps-mappings-error", mappingsError, {
        retry: () => void loadMappings(d.uid),
        retryKey: "apps.mappings.refresh",
      }));
    } else if (mappings === null) {
      section.append(skeleton("apps-mappings-loading", { rows: 1 }));
    } else if (mappings.length === 0) {
      section.append(el("p", { class: "settings-empty", "data-testid": "apps-mappings-empty",
        "data-i18n": "apps.mappings.empty" }, t("apps.mappings.empty")));
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "apps-mappings-table" });
      const thead = el("thead");
      const headRow = el("tr");
      for (const key of ["apps.mappings.target", "apps.mappings.reference", "apps.mappings.mounted"] as const) {
        headRow.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(headRow);
      table.append(thead);
      const tbody = el("tbody");
      for (const m of mappings) {
        const row = el("tr", { class: "settings-row", "data-testid": "apps-mappings-row", "data-volume-uid": m.uid });
        const check = volumeMounts?.check.find((c) => c.volumeUid === m.uid);
        const stateCell = el("td", { "data-testid": `apps-mappings-mounted-${m.uid}` });
        if (check !== undefined) {
          stateCell.append(el("span", {}, check.mounted
            ? t("apps.mappings.mounted")
            : t("apps.mappings.notMounted")));
        } else {
          stateCell.append(el("span", { class: "settings-mono" }, "—"));
        }
        const sourceCell = el("td", {});
        sourceCell.append(el("span", { class: "settings-mono" }, refLabel(m)));
        if (check?.mounted === true && check.observedSource !== undefined && check.observedSource !== "") {
          sourceCell.append(el("div", { class: "settings-scan", "data-testid": `apps-mappings-source-${m.uid}` },
            `${t("apps.mappings.observedSource")}: ${check.observedSource}`));
        }
        const removeBtn = el("button", { type: "button", class: "settings-action settings-action-danger",
          "data-testid": `apps-mappings-remove-${m.uid}`, "data-i18n": "apps.mappings.remove" },
        t("apps.mappings.remove"));
        removeBtn.addEventListener("click", () => void confirmRemoveMapping(d, m));
        const actionCell = el("td", {});
        actionCell.append(removeBtn);
        row.append(
          el("td", { class: "settings-mono" }, m.target),
          sourceCell,
          stateCell,
          actionCell,
        );
        tbody.append(row);
      }
      table.append(tbody);
      section.append(table);
    }

    // 运行时确认的双源事实:映射表未声明的读回挂载如实呈现(应用自带
    // compose 声明);确认收据读失败(引擎不可证)typed 拒绝原位呈现,
    // 不折算成「未挂载」。
    if (volumeMountsError !== null) {
      section.append(errorBox("apps-mappings-mounts-error", volumeMountsError, {
        retry: () => void loadVolumeMounts(d.uid),
        retryKey: "apps.mappings.refresh",
      }));
    } else if (volumeMounts !== null && volumeMounts.unmappedTargets !== undefined && volumeMounts.unmappedTargets.length > 0) {
      const note = el("p", { class: "settings-scan", "data-testid": "apps-mappings-unmapped" },
        `${t("apps.mappings.unmapped")}: ${volumeMounts.unmappedTargets.join(", ")}`);
      section.append(note);
    }
    root.append(section);
  }

  /** openMappingForm 添加映射的管理写弹窗:naslo-0g55d 的请求词表逐字段
   * (target + refKind + refUid + refPath)。refUid 用 datalist 提供候选
   * (Space = 已登记空间;Folder = 空间下共享目录),类别切换重铺候选;
   * 提交后重读清单与确认收据(写后必观察)。 */
  async function openMappingForm(app: AppRecord): Promise<void> {
    if (!mountsLoaded && mountsError === null) await loadMountCandidates();
    const targetInput = el("input", { type: "text", "data-testid": "apps-mappings-form-target" });
    const spaceRadio = el("input", { type: "radio", name: "apps-mapping-refkind",
      value: "Space", "data-testid": "apps-mappings-form-kind-space" });
    spaceRadio.checked = true;
    const folderRadio = el("input", { type: "radio", name: "apps-mapping-refkind",
      value: "Folder", "data-testid": "apps-mappings-form-kind-folder" });
    const refUidInput = el("input", { type: "text", "data-testid": "apps-mappings-form-refuid",
      list: "apps-mappings-refuid-options" });
    const refPathInput = el("input", { type: "text", "data-testid": "apps-mappings-form-refpath" });
    const datalist = el("datalist", { id: "apps-mappings-refuid-options" });

    const repaintOptions = (): void => {
      const kind = folderRadio.checked ? "Folder" : "Space";
      const options = kind === "Space"
        ? mountSpaces.map((s) => ({ value: s.uid, label: s.name }))
        : mountCandidates.map((c) => ({ value: c.sharedFolderId, label: c.label }));
      datalist.replaceChildren(...options.map((o) => el("option", { value: o.value }, o.label)));
    };
    spaceRadio.addEventListener("change", repaintOptions);
    folderRadio.addEventListener("change", repaintOptions);
    repaintOptions();
    // 候选迟到装载后原地重铺(弹窗不重建,输入不丢)。
    const repaintHook = (): void => repaintOptions();
    activePickerRepaints.add(repaintHook);

    await openFormDialog({
      titleKey: "apps.mappings.add",
      noteKey: "apps.mappings.scope",
      fields: [
        { labelKey: "apps.mappings.formTarget", input: targetInput, testid: "apps-mappings-form-target" },
        { labelKey: "apps.mappings.formRefKindSpace", input: spaceRadio, testid: "apps-mappings-form-kind-space" },
        { labelKey: "apps.mappings.formRefKindFolder", input: folderRadio, testid: "apps-mappings-form-kind-folder" },
        { labelKey: "apps.mappings.formRefUid", input: refUidInput, testid: "apps-mappings-form-refuid" },
        { labelKey: "apps.mappings.formRefPath", input: refPathInput, testid: "apps-mappings-form-refpath" },
      ],
      appendNodes: [datalist],
      submitTestid: "apps-mappings-form-submit",
      submitKey: "apps.mappings.add",
      pendingKey: "apps.mappings.adding",
      onSubmit: async () => {
        await addAppVolume(app.uid, {
          target: targetInput.value.trim(),
          refKind: folderRadio.checked ? "Folder" : "Space",
          refUid: refUidInput.value.trim(),
          ...(refPathInput.value.trim() !== "" ? { refPath: refPathInput.value.trim() } : {}),
        });
        activePickerRepaints.delete(repaintHook);
        notify(t("apps.mappings.done"));
        void loadMappings(app.uid);
        void loadVolumeMounts(app.uid);
      },
    });
    activePickerRepaints.delete(repaintHook);
  }

  async function confirmRemoveMapping(app: AppRecord, m: AppDataMapping): Promise<void> {
    if (working !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("apps.mappings.confirmRemove").replace("{target}", m.target),
    });
    if (!ok) return;
    working = "removeMapping";
    render();
    try {
      await removeAppVolume(app.uid, m.uid);
      submitRefusal = null;
      notify(t("apps.mappings.removed"));
    } catch (e) {
      submitRefusal = refuseOf(e);
    } finally {
      working = null;
      void loadMappings(app.uid);
      void loadVolumeMounts(app.uid);
      render();
    }
  }

  /* --- official lifecycle (naslo-z7qd) + runtime observation (naslo-sqfed) -- */
  // 官方应用详情上的专用动词(启停/升级/卸载/销毁数据)与只读观察。
  // 观察读面(naslo-sqfed):详情打开即 GET 读回一次(ps 读回是引擎的
  // 观察事实,不是轮询);启停动词的引擎读回落同一处。刷新按钮是纯观察
  // 的再次读取(读面存在之后刷新不再是「再跑一次动词」)。运行状态行
  // 三值如实:运行中/停止来自读回的可证事实,未知 = 观察不可用(未读回/
  // 读失败/不可证降级)——绝不把「不知道」折算成状态词。
  function officialObservedState(rt: AppRuntime | null, refusal: Refusal | null): "running" | "stopped" | "unknown" {
    if (rt === null || refusal !== null) return "unknown";
    return rt.services.some((s) => s.state === "running") ? "running" : "stopped";
  }

  function officialObservedStateKey(state: "running" | "stopped" | "unknown"): CatalogKey {
    switch (state) {
      case "running": return "apps.official.runtime.state.running";
      case "stopped": return "apps.official.runtime.state.stopped";
      default: return "apps.official.runtime.state.unknown";
    }
  }

  function renderOfficialRuntimePanel(): void {
    const d = record;
    const section = el("div", { class: "settings-subsection",
      "data-testid": "apps-official-runtime-panel" });
    const refresh = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-official-runtime-refresh", "data-i18n": "apps.runtime.refresh" },
    t("apps.runtime.refresh"));
    if (d !== null) refresh.addEventListener("click", () => void loadOfficialRuntime(d.uid));
    section.append(pageHeader("apps.runtime.title", { level: 4, actions: [refresh] }));
    section.append(el("p", { class: "settings-scope", "data-testid": "apps-official-runtime-scope",
      "data-i18n": "apps.official.runtime.scope" }, t("apps.official.runtime.scope")));
    // 运行状态行:三值如实(值是呈现词汇,判断只来自读回事实)。
    const observed = officialObservedState(officialRuntime, officialRuntimeError);
    const stateRow = el("div", { class: "settings-field", "data-testid": "apps-official-runtime-state-row" });
    stateRow.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "apps.official.runtime.stateLabel" },
        t("apps.official.runtime.stateLabel")),
      el("span", { class: "settings-mono", "data-testid": "apps-official-runtime-state",
        "data-state": observed }, t(officialObservedStateKey(observed))),
    );
    section.append(stateRow);
    if (officialRuntimeError !== null) {
      section.append(errorBox("apps-official-runtime-error", officialRuntimeError));
    } else if (officialRuntime !== null) {
      const factLine = el("p", { class: "settings-scan", "data-testid": "apps-official-runtime-command" });
      factLine.append(
        el("span", { class: "settings-mono" }, officialRuntime.command),
        el("span", { class: "settings-sep" }, " · "),
        el("span", { class: "settings-mono", "data-testid": "apps-official-runtime-settle" },
          `redriven=${officialRuntime.redriven} adjudicated=${officialRuntime.adjudicated} parked=${officialRuntime.parked}`),
      );
      section.append(factLine);
      if (officialRuntime.services.length === 0) {
        section.append(el("p", { class: "settings-empty", "data-testid": "apps-official-runtime-empty" },
          t("apps.runtime.empty")));
      } else {
        const table = el("table", { class: "settings-table", "data-testid": "apps-official-runtime-services" });
        const thead = el("thead");
        const headRow = el("tr");
        for (const key of ["apps.runtime.col.service", "apps.runtime.col.container",
          "apps.runtime.col.state", "apps.runtime.col.health"] as const) {
          headRow.append(el("th", { "data-i18n": key }, t(key)));
        }
        thead.append(headRow);
        table.append(thead);
        const tbody = el("tbody");
        for (const s of officialRuntime.services) {
          const row = el("tr", { "data-testid": "app-service-row", "data-service": s.service });
          row.append(
            el("td", {}, s.service),
            el("td", { class: "settings-mono" }, s.container),
            el("td", { class: "settings-mono", "data-testid": "app-service-state" }, s.state),
            // 引擎原词逐字:ps 方言的空 Health = 无 HEALTHCHECK 声明,
            // 绝不折算 healthy。
            el("td", { class: "settings-mono", "data-testid": "app-service-health" }, s.health),
          );
          tbody.append(row);
        }
        table.append(tbody);
        section.append(table);
      }
    } else if (officialRuntimeLoading) {
      section.append(skeleton("apps-official-runtime-loading", { rows: 2 }));
    } else {
      // 无观察可用且无拒绝在场 = 卸载行(观察动词不服务已停止管理的
      // 应用,不主动问——诚实缺席)。
      section.append(el("p", { class: "settings-empty", "data-testid": "apps-official-runtime-none" },
        t("apps.official.runtime.none")));
    }
    root.append(section);
  }

  function renderOfficialActions(): void {
    const d = record;
    if (d === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "apps-official-actions" });
    if (d.status === "Active") {
      section.append(el("h4", { "data-i18n": "apps.actions.title" }, t("apps.actions.title")));
      section.append(
        actionButton("apps-official-actions-start", "apps.actions.start",
          working === "start" ? "apps.actions.starting" : "apps.actions.start",
          () => void runOfficialLifecycle("start")),
        actionButton("apps-official-actions-stop", "apps.actions.stop",
          working === "stop" ? "apps.actions.stopping" : "apps.actions.stop",
          () => void runOfficialLifecycle("stop")),
      );
      // 升级是用户事实的重新声明:端口必须在场(域动词的准入字段)。端口输
      // 入框预填当前发布端口——读的是 compose 声明的只读投影(§7「端口」
      // 展示面),那是当前事实的唯一读面;读失败时留空,由服务端的形状门
      // 逐字拒绝(不猜端口)。
      const portInput = el("input", {
        type: "text",
        class: "settings-input",
        "data-testid": "apps-official-upgrade-port",
        "aria-label": t("apps.upgrade.portAria"),
        value: officialPort,
      });
      portInput.addEventListener("input", () => {
        officialPort = portInput.value;
        submitRefusal = null;
      });
      section.append(
        el("span", { class: "settings-fieldlabel", "data-i18n": "apps.upgrade.portLabel" },
          t("apps.upgrade.portLabel")),
        portInput,
        actionButton("apps-official-actions-upgrade", "apps.actions.upgrade",
          working === "upgrade" ? "apps.actions.upgrading" : "apps.actions.upgrade",
          () => void confirmOfficialUpgrade()),
        el("p", { class: "settings-scope", "data-testid": "apps-official-upgrade-scope",
          "data-i18n": "apps.upgrade.scope" }, t("apps.upgrade.scope")),
        actionButton("apps-official-actions-uninstall", "apps.actions.uninstall",
          working === "uninstall" ? "apps.actions.uninstalling" : "apps.actions.uninstall",
          () => void confirmOfficialUninstall()),
        el("p", { class: "settings-scope", "data-testid": "apps-official-uninstall-scope",
          "data-i18n": "apps.uninstall.scope" }, t("apps.uninstall.scope")),
      );
    } else if (d.status === "Uninstalled") {
      section.append(el("h4", { "data-i18n": "apps.actions.title" }, t("apps.actions.title")));
      if (d.dataDestroyed) {
        section.append(el("p", { class: "settings-empty", "data-testid": "apps-official-data-destroyed",
          "data-i18n": "apps.deleteData.destroyed" }, t("apps.deleteData.destroyed")));
      } else {
        section.append(
          actionButton("apps-official-actions-delete-data", "apps.actions.deleteData",
            working === "deleteData" ? "apps.actions.deletingData" : "apps.actions.deleteData",
            () => void confirmOfficialDeleteData()),
          el("p", { class: "settings-scope", "data-testid": "apps-official-delete-data-scope",
            "data-i18n": "apps.deleteData.scope" }, t("apps.deleteData.scope")),
        );
      }
    }
    root.append(section);
  }

  async function confirmOfficialUpgrade(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.confirm.upgrade").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!ok) return;
    working = "upgrade";
    submitRefusal = null;
    render();
    try {
      // 端口在点击时读取(与安装卡同款:控件此刻的事实,不是事件快照);
      // 形状门归服务端(1..65535,域词汇逐字)——客户端不预判、不造拒绝。
      const req: OfficialUpgradeRequest = {
        hostPort: Number(officialPort.trim()),
        acceptNoRollbackGuarantee: true,
      };
      const res = await upgradeOfficialApp(d.uid, d.entityVersion, req);
      officialRuntime = res.runtime;
      officialRuntimeError = null;
      notify(t("apps.upgrade.done"));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    working = null;
    await loadDetail(d.uid);
  }

  async function confirmOfficialUninstall(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.confirm.uninstall").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!ok) return;
    working = "uninstall";
    submitRefusal = null;
    render();
    try {
      await uninstallOfficialApp(d.uid, d.entityVersion);
      notify(t("apps.uninstall.done"));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    working = null;
    await loadDetail(d.uid);
  }

  async function confirmOfficialDeleteData(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.confirm.deleteData").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!ok) return;
    working = "deleteData";
    submitRefusal = null;
    render();
    try {
      await deleteOfficialAppData(d.uid, d.entityVersion, true);
      notify(t("apps.deleteData.done"));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    working = null;
    await loadDetail(d.uid);
  }

  async function runOfficialLifecycle(kind: "start" | "stop"): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    working = kind;
    submitRefusal = null;
    render();
    try {
      const res = kind === "start"
        ? await startOfficialApp(d.uid)
        : await stopOfficialApp(d.uid);
      // 动词自己的读回落地:先推进序号使任何在飞的只读观察失效(动词读回
      // 携带本次动作的收敛事实,不许被更早发出的观察应答覆盖)。
      officialRuntimeSeq++;
      officialRuntime = res;
      officialRuntimeError = null;
      officialRuntimeLoading = false;
    } catch (e) {
      // Transport failures fold the same way (refuseOf: INTERNAL +
      // String(e)): the runtime read-back is dropped (its freshness is
      // unverifiable) and the refusal renders.
      officialRuntimeSeq++;
      officialRuntime = null;
      officialRuntimeError = refuseOf(e);
      officialRuntimeLoading = false;
    }
    working = null;
    render();
  }

  function renderRuntimePanel(): void {
    const d = record;
    if (d === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "apps-runtime-panel" });
    const refresh = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-runtime-refresh", "data-i18n": "apps.runtime.refresh" },
    t("apps.runtime.refresh"));
    refresh.addEventListener("click", () => void loadRuntime());
    section.append(pageHeader("apps.runtime.title", { level: 4, actions: [refresh] }));
    if (runtimeError !== null) {
      section.append(errorBox("apps-runtime-error", runtimeError));
    } else if (runtime !== null) {
      const factLine = el("p", { class: "settings-scan", "data-testid": "apps-runtime-command" });
      factLine.append(
        el("span", { class: "settings-mono" }, runtime.command),
        el("span", { class: "settings-sep" }, " · "),
        el("span", { class: "settings-mono", "data-testid": "apps-runtime-settle" },
          `redriven=${runtime.redriven} adjudicated=${runtime.adjudicated} parked=${runtime.parked}`),
      );
      section.append(factLine);
      if (runtime.services.length === 0) {
        section.append(el("p", { class: "settings-empty", "data-testid": "apps-runtime-empty" },
          t("apps.runtime.empty")));
      } else {
        const table = el("table", { class: "settings-table", "data-testid": "apps-runtime-services" });
        const thead = el("thead");
        const headRow = el("tr");
        for (const key of ["apps.runtime.col.service", "apps.runtime.col.container",
          "apps.runtime.col.state", "apps.runtime.col.health"] as const) {
          headRow.append(el("th", { "data-i18n": key }, t(key)));
        }
        thead.append(headRow);
        table.append(thead);
        const tbody = el("tbody");
        for (const s of runtime.services) {
          const row = el("tr", { "data-testid": "app-service-row", "data-service": s.service });
          row.append(
            el("td", {}, s.service),
            el("td", { class: "settings-mono" }, s.container),
            el("td", { class: "settings-mono", "data-testid": "app-service-state" }, s.state),
            // 引擎原词逐字:ps 方言的空 Health = 无 HEALTHCHECK 声明,
            // 绝不折算 healthy。
            el("td", { class: "settings-mono", "data-testid": "app-service-health" }, s.health),
          );
          tbody.append(row);
        }
        table.append(tbody);
        section.append(table);
      }
    } else {
      section.append(skeleton("apps-runtime-loading", { rows: 2 }));
    }
    root.append(section);
  }

  function renderLogsPanel(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "apps-logs-panel" });
    section.append(el("h4", { "data-i18n": "apps.logs.title" }, t("apps.logs.title")));
    section.append(el("p", { class: "settings-scope", "data-i18n": "apps.logs.scope" },
      t("apps.logs.scope")));

    const controls = el("div", { class: "settings-field" });
    const tailLabel = el("label", { "data-i18n": "apps.logs.tail" }, t("apps.logs.tail"));
    const tailSelect = el("select", { class: "settings-input", "data-testid": "apps-logs-tail" });
    for (const n of LOG_TAIL_CHOICES) {
      const opt = el("option", { value: String(n) }, String(n));
      if (n === 500) opt.selected = true;
      tailSelect.append(opt);
    }
    const serviceInput = el("input", {
      type: "text",
      class: "settings-input",
      "data-testid": "apps-logs-service",
      placeholder: t("apps.logs.servicePlaceholder"),
    });
    serviceInput.setAttribute("aria-label", t("apps.logs.servicePlaceholder"));
    const load = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-logs-load", "data-i18n": "apps.logs.load" }, t("apps.logs.load"));
    load.addEventListener("click", () => {
      void loadLogs(Number(tailSelect.value), serviceInput.value.trim());
    });
    controls.append(tailLabel, tailSelect, serviceInput, load);
    section.append(controls);

    if (logsError !== null) section.append(errorBox("apps-logs-error", logsError));
    if (logs !== null) {
      const pre = el("pre", { class: "settings-mono", "data-testid": "apps-logs-text" });
      // 空文本是安静项目的诚实事实,原样呈现(不造"暂无日志"占位)。
      pre.textContent = logs;
      section.append(pre);
    } else if (logsError === null && !logsLoading) {
      section.append(el("p", { class: "settings-empty", "data-testid": "apps-logs-empty",
        "data-i18n": "apps.logs.empty" }, t("apps.logs.empty")));
    }
    root.append(section);
  }

  function renderActions(): void {
    const d = record;
    if (d === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "apps-actions" });
    if (d.status === "Active") {
      section.append(el("h4", { "data-i18n": "apps.actions.title" }, t("apps.actions.title")));
      // naslo-q8s4p 显式接管:未接管的导入实例对启停/升级 typed
      // NOT_IMPLEMENTED(域门,naslo-yqg5 语义)——不渲染注定被拒的按钮
      // (诚实缺席,不伪装),呈现「接管」动作;接管后复用既有按钮。
      const externalReadOnly = d.kind === "ExternalCompose" && d.management !== "TakenOver";
      if (externalReadOnly) {
        section.append(
          el("p", { class: "settings-scope", "data-testid": "apps-takeover-scope",
            "data-i18n": "apps.takeover.scope" }, t("apps.takeover.scope")),
          actionButton("apps-actions-takeover", "apps.takeover.action",
            working === "takeover" ? "apps.takeover.takingOver" : "apps.takeover.action",
            () => void confirmTakeOver()),
        );
      } else {
        if (d.kind === "ExternalCompose") {
          // 接管后的事实注记:生命周期动词按记录的原项目名驱动。
          section.append(el("p", { class: "settings-scope", "data-testid": "apps-takenover-note",
            "data-i18n": "apps.takeover.note" },
          t("apps.takeover.note").replace("{project}", d.composeProject)));
        }
        section.append(
          actionButton("apps-actions-start", "apps.actions.start",
            working === "start" ? "apps.actions.starting" : "apps.actions.start",
            () => void runLifecycle("start")),
          actionButton("apps-actions-stop", "apps.actions.stop",
            working === "stop" ? "apps.actions.stopping" : "apps.actions.stop",
            () => void runLifecycle("stop")),
          actionButton("apps-actions-upgrade", "apps.actions.upgrade",
            working === "upgrade" ? "apps.actions.upgrading" : "apps.actions.upgrade",
            () => void confirmUpgrade()),
        );
        // 升级的预览半边:范围注记逐字(拉新镜像按 compose 文件现状,容器
        // 被替换,数据目录不动,结局以引擎读回证明;不承诺镜像回滚,§7)。
        section.append(el("p", { class: "settings-scope", "data-testid": "apps-upgrade-scope",
          "data-i18n": "apps.upgrade.scope" }, t("apps.upgrade.scope")));
      }
      section.append(
        actionButton("apps-actions-uninstall", "apps.actions.uninstall",
          working === "uninstall" ? "apps.actions.uninstalling" : "apps.actions.uninstall",
          () => void confirmUninstall()),
        el("p", { class: "settings-scope", "data-testid": "apps-uninstall-scope",
          "data-i18n": "apps.uninstall.scope" }, t("apps.uninstall.scope")),
      );
    } else if (d.status === "Uninstalled") {
      section.append(el("h4", { "data-i18n": "apps.actions.title" }, t("apps.actions.title")));
      if (d.dataDestroyed) {
        section.append(el("p", { class: "settings-empty", "data-testid": "apps-data-destroyed",
          "data-i18n": "apps.deleteData.destroyed" }, t("apps.deleteData.destroyed")));
      } else {
        section.append(
          actionButton("apps-actions-delete-data", "apps.actions.deleteData",
            working === "deleteData" ? "apps.actions.deletingData" : "apps.actions.deleteData",
            () => void confirmDeleteData()),
          el("p", { class: "settings-scope", "data-testid": "apps-delete-data-scope",
            "data-i18n": "apps.deleteData.scope" }, t("apps.deleteData.scope")),
        );
      }
    }
    root.append(section);
  }

  function actionButton(testid: string, labelKey: CatalogKey, busyKey: CatalogKey,
    onClick: () => void): HTMLElement {
    const btn = el("button", { type: "button", class: "settings-action", "data-testid": testid },
      t(working === null ? labelKey : busyKey));
    btn.setAttribute("data-i18n", working === null ? labelKey : busyKey);
    btn.disabled = working !== null;
    btn.addEventListener("click", onClick);
    return btn;
  }

  /* --- write loops ------------------------------------------------------------ */
  async function confirmUpgrade(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.confirm.upgrade").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!ok) return;
    working = "upgrade";
    submitRefusal = null;
    render();
    try {
      await upgradeApp(d.uid, d.entityVersion, true);
      notify(t("apps.upgrade.done"));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    // 写后必观察:成功与拒绝都重读记录与观察面(拒绝携带服务器的当前
    // 事实;绝不盲重试)。
    working = null;
    await loadDetail(d.uid);
  }

  async function confirmUninstall(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.confirm.uninstall").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!ok) return;
    working = "uninstall";
    submitRefusal = null;
    render();
    try {
      await uninstallApp(d.uid, d.entityVersion);
      notify(t("apps.uninstall.done"));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    working = null;
    await loadDetail(d.uid);
  }

  async function confirmDeleteData(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.confirm.deleteData").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!ok) return;
    working = "deleteData";
    submitRefusal = null;
    render();
    try {
      await deleteAppData(d.uid, d.entityVersion, true);
      notify(t("apps.deleteData.done"));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    working = null;
    await loadDetail(d.uid);
  }

  /** confirmTakeOver 显式接管(naslo-q8s4p):strong 档强确认(键入应用
   * 名),If-Match = 读到的 entityVersion,confirmTakeover=true。接管前的
   * 域门(现场重验/现解析网络与姿态门)在服务端;PRECONDITION_REQUIRED
   * (高危姿态,点名 acceptSecurityDeviations)逐字呈现——豁免是显式决定,
   * 视图不代答。成功与拒绝都重读详情(写后必观察,绝不盲重试)。 */
  async function confirmTakeOver(): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("apps.takeover.confirm").replace("{name}", d.name).replace("{project}", d.composeProject),
      resourceName: d.name,
    });
    if (!ok) return;
    working = "takeover";
    submitRefusal = null;
    render();
    try {
      await takeoverApp(d.uid, d.entityVersion, true);
      notify(t("apps.takeover.done"));
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    working = null;
    await loadDetail(d.uid);
  }

  async function runLifecycle(kind: "start" | "stop"): Promise<void> {
    const d = record;
    if (d === null || working !== null) return;
    working = kind;
    submitRefusal = null;
    render();
    try {
      if (kind === "start") await startApp(d.uid);
      else await stopApp(d.uid);
    } catch (e) {
      // Transport failures (fetch reject / bad JSON) fold the same way
      // (refuseOf: INTERNAL + String(e)) — never a silent rethrow: the
      // refusal renders and the re-read below is the observation.
      submitRefusal = refuseOf(e);
    }
    working = null;
    await loadRuntime();
  }

  /* --- data --------------------------------------------------------------- */
  async function loadApps(): Promise<void> {
    const mine = ++listSeq;
    listLoading = true;
    try {
      const res = await listApps();
      if (mine !== listSeq) return;
      apps = Array.isArray(res?.apps) ? res.apps : [];
      listError = null;
    } catch (e) {
      if (mine !== listSeq) return;
      listError = refuseOf(e);
    } finally {
      if (mine === listSeq) {
        listLoading = false;
        render();
      }
    }
  }

  async function loadDetail(uid: string): Promise<void> {
    const mine = ++detailSeq;
    officialRuntime = null;
    officialRuntimeError = null;
    officialRuntimeLoading = false;
    officialRuntimeSeq++;
    try {
      const rec = await getApp(uid);
      if (mine !== detailSeq) return;
      record = rec;
      detailError = null;
    } catch (e) {
      if (mine !== detailSeq) return;
      detailError = refuseOf(e);
    } finally {
      if (mine === detailSeq) {
        working = null;
        render();
        // 观察面跟随记录读:Active 的 Generic/ExternalCompose 详情打开即
        // 读一次(ps 读回是升级确认的预览半边);Uninstalled 的观察面是
        // typed DEPENDENCY_BLOCKED,不主动问。
        if (record !== null && record.status === "Active" && record.kind !== "Official") {
          void loadRuntime();
        }
        // 官方应用的运行状态观察(naslo-sqfed):Active 详情打开即 GET
        // 读回一次(§7『应用详情、基本状态』的会话读面;Uninstalled 不问,
        // 观察动词对已停止管理的应用 typed 拒,诚实缺席)。
        if (record !== null && record.kind === "Official" && record.status === "Active") {
          void loadOfficialRuntime(record.uid);
        }
        // 官方应用的升级是"用户事实的重新声明",端口必填:当前发布端口从
        // compose 声明的只读投影预填(§7「端口」展示面,当前事实的唯一读
        // 面)。读失败不阻塞详情(端口框留空,服务端形状门逐字拒绝)。
        if (record !== null && record.kind === "Official" && record.status === "Active") {
          void prefillOfficialPort(record.uid);
        }
        // compose 漂移行(naslo-qwbcp):Generic/ExternalCompose 详情打开即
        // 观测一次(卸载行同样是事实——文件不因停止管理而消失);Official
        // 无 compose 面,不问(§7 诚实缺席)。
        if (record !== null && record.kind !== "Official") {
          void loadDrift(record.uid);
          // 数据映射面(naslo-0g55d):清单读是映射行事实(卸载行同样可
          // 读——行保留语义);运行时确认只在 Active 应用上发(观察动词
          // 对卸载行 typed DEPENDENCY_BLOCKED,不主动问)。
          void loadMappings(record.uid);
          if (record.status === "Active") {
            void loadVolumeMounts(record.uid);
          }
        }
      }
    }
  }

  /** prefillOfficialPort 读 compose 投影,取第一个服务的第一个已发布端口
   * 填进升级输入框(没有发布端口的声明 = 留空,不猜)。读在详情打开后异步
   * 完成,因此成功后重渲染一次让预填值可见(此刻操作者尚未聚焦任何控件,
   * 重建不丢输入)。 */
  async function prefillOfficialPort(uid: string): Promise<void> {
    try {
      const doc = await getAppCompose(uid);
      const published = doc.services
        .flatMap((s) => s.ports ?? [])
        .map((p) => p.published ?? "")
        .find((v) => v !== "");
      if (published !== undefined && selected === uid) {
        officialPort = published;
        render();
      }
    } catch {
      // 投影读失败:端口框留空。升级时由服务端的形状门逐字拒绝——客户端
      // 不用默认端口冒充当前事实。
    }
  }

  async function loadRuntime(): Promise<void> {
    const mine = ++detailSeq;
    try {
      const rt = await observeApp(selected ?? "");
      if (mine !== detailSeq) return;
      runtime = rt;
      runtimeError = null;
    } catch (e) {
      if (mine !== detailSeq) return;
      runtime = null;
      runtimeError = refuseOf(e);
    } finally {
      if (mine === detailSeq) render();
    }
  }

  // loadOfficialRuntime 是官方运行状态观察的读循环(naslo-sqfed):独立
  // 序号(不使任何在飞读失效,只是自己的最新一次胜出——driftSeq 同款);
  // 读失败(未安装 NOT_FOUND/引擎不可证降级等)就地呈现 typed 拒绝,状态
  // 行如实落「未知」,绝不折算成运行中/停止。
  async function loadOfficialRuntime(uid: string): Promise<void> {
    const mine = ++officialRuntimeSeq;
    officialRuntimeLoading = true;
    render();
    try {
      const rt = await observeOfficialApp(uid);
      if (mine !== officialRuntimeSeq) return;
      officialRuntime = rt;
      officialRuntimeError = null;
    } catch (e) {
      if (mine !== officialRuntimeSeq) return;
      officialRuntime = null;
      officialRuntimeError = refuseOf(e);
    } finally {
      if (mine === officialRuntimeSeq) {
        officialRuntimeLoading = false;
        render();
      }
    }
  }

  async function loadLogs(tail: number, service: string): Promise<void> {
    const mine = ++detailSeq;
    if (selected === null) return;
    logsLoading = true;
    render();
    try {
      const res = await getAppLogs(selected, tail, service === "" ? undefined : service);
      if (mine !== detailSeq) return;
      logs = res.text;
      logsError = null;
    } catch (e) {
      if (mine !== detailSeq) return;
      logs = null;
      logsError = refuseOf(e);
    } finally {
      if (mine === detailSeq) {
        logsLoading = false;
        render();
      }
    }
  }

  /* --- shared builders ----------------------------------------------------- */
  function fieldRow(labelKey: CatalogKey, value: string): HTMLElement {
    const row = el("div", { class: "settings-field" });
    row.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
      el("span", { class: "settings-mono" }, value),
    );
    return row;
  }

  function rawRow(label: string, value: string): HTMLElement {
    const row = el("div", { class: "settings-field" });
    row.append(
      el("span", { class: "settings-fieldlabel" }, label),
      el("span", { class: "settings-mono" }, value),
    );
    return row;
  }

  function backButton(): HTMLElement {
    const back = el("button", { type: "button", class: "settings-action",
      "data-testid": "apps-detail-back", "data-i18n": "settings.common.back" },
    t("settings.common.back"));
    back.addEventListener("click", () => {
      selected = null;
      record = null;
      detailError = null;
      runtime = null;
      runtimeError = null;
      drift = null;
      driftError = null;
      logs = null;
      logsError = null;
      officialRuntime = null;
      officialRuntimeError = null;
      officialPort = "";
      submitRefusal = null;
      mappings = null;
      mappingsError = null;
      volumeMounts = null;
      volumeMountsError = null;
      render();
      void loadApps();
    });
    return back;
  }

  render();
  void loadApps();
}
