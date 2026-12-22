/* Management writes require NAS Admin; impact and observation remain readable. */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  listSharingFolders,
  getSharingFolder,
  listSharingBindings,
  createSharingBinding,
  toggleSharingBinding,
  deleteSharingBinding,
  listSharingConflicts,
  listSharingInstances,
  protocolOptionsOf,
  type SharingFolder,
  type SharingBinding,
  type SharingBindingDeleteResult,
  type SharingConflictWarning,
  type SharingNestedExportWarning,
  type ProtocolOption,
} from "../../api/sharingAdmin.ts";
/* Shared-folder writes (naslo-rmmf, GAP-02): the Core fact face
 * (/api/v1/roots/{uid}/folders) — the Manager plane's folder CRUD is a
 * typed UNSUPPORTED in production that points here verbatim. Reads
 * (list/detail/bindings/conflicts) stay on the Manager observation
 * plane, which serves them in every deployment shape. */
import {
  createRootFolder,
  deleteRootFolder,
  updateRootFolder,
} from "../../api/roots.ts";
/* Storage grants of the folder's OWNING SPACE (naslo-5ag6; naslo-rmmf,
 * GAP-02: migrated to the Core authority face — the Manager grants
 * routes are not mounted in production, internal/api/roots.go is the
 * only live grants surface). */
import {
  clearFolderGrant,
  listFolderGrants,
  listRootGrants,
  setFolderGrant,
  type FolderGrant,
  type RootGrantInheritance,
} from "../../api/roots.ts";
import { listSpaces, type StorageSpace } from "../../api/storage.ts";
import { storageManagementLabel } from "../storageLabels.ts";
import { providerProduct } from "../protocolsApp/instancePicker.ts";
import { isApiError } from "../../api/client.ts";
import { notify } from "../../ui/notify.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { el } from "../../ui/dom.ts";
import {
  createPrincipalPicker,
  loadPrincipalDirectory,
  type PrincipalDirectory,
} from "../../ui/principalPicker.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { fieldRow } from "./storageView.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { renderFolderProtectionBlock } from "./protectionView.ts";

/** The access-semantics vocabulary (share_bindings DDL CHECK; the wire
 * tokens verbatim — the client never normalizes). */
export const ACCESS_SEMANTICS: readonly string[] = [
  "NATIVE",
  "POSIX_PORTABLE",
  "WINDOWS_ACL",
];

interface ConflictPanel {
  attemptedVersion: number;
  refusal: Refusal;
  current: SharingFolder | null;
  /** What the refused submit tried to change — the C column's body,
   * composed by the caller (the update's field values, or the delete's
   * action label). Evidence, rendered verbatim. */
  change: string;
}

/** Renders the sharing view into `root` (fresh on every tab switch and
 * locale change; the caller owns the node). */
export function renderSharingView(root: HTMLElement): void {
  type View = { kind: "list" } | { kind: "import" } | { kind: "detail"; uid: string };
  let view: View = { kind: "list" };
  let folders: SharingFolder[] = [];
  let listError: Refusal | null = null;
  let loading = false;
  // import form
  let importSpaces: StorageSpace[] | null = null;
  let importSpacesError: Refusal | null = null;
  let importError: Refusal | null = null;
  let importing = false;
  // detail
  let folder: SharingFolder | null = null;
  let bindings: SharingBinding[] = [];
  let warnings: SharingConflictWarning[] = [];
  // NFS nested-export warnings riding the create response (naslo-uwy6; §5.2
  // nested exports must prompt for permission scope and filesystem boundary
  // risk). Rendered verbatim like the semantics warnings — evidence, not
  // prose; null = none carried (field omitted by the assembly).
  let nestedWarnings: SharingNestedExportWarning[] | null = null;
  let detailError: Refusal | null = null;
  let attaching = false;
  let attachError: Refusal | null = null;
  // binding toggle (naslo-lzw verbs): the uid whose toggle is in flight
  // (null = idle; one at a time, like removingSubject), the verbatim
  // refusal, and WHICH three-state fact the refusal carries — the note and
  // the discipline differ per arm (stale re-read / stored-double-fact /
  // unobservable re-observe).
  let toggling: string | null = null;
  let toggleError: Refusal | null = null;
  let toggleFact: "stale" | "stored" | "uncertain" | null = null;
  // binding delete (naslo-bw2s3): the uid whose DELETE is in flight (one
  // write at a time, shared with toggling), the verbatim refusal, and the
  // 200 receipt's three-state drain words — presented as evidence, never
  // swallowed (drain.state=unknown is not a success, never blind-retried).
  let deleting: string | null = null;
  let deleteError: Refusal | null = null;
  let deleteReceipt: SharingBindingDeleteResult | null = null;
  let conflictPanel: ConflictPanel | null = null;
  // folder update (PUT full replacement, If-Match gated)
  let updating = false;
  let updateError: Refusal | null = null;
  // Storage grant rows of the OWNING SPACE (§5.2 — a shared folder carries
  // no per-folder user grants; lazy: null = not loaded yet, the load
  // button owns the first fetch; set/remove reload the list from the
  // server's answer)
  let grants: { grants: import("../../api/roots.ts").RootGrant[]; inherited: RootGrantInheritance[] } | null = null;
  // The folder's own override rows (naslo-0fohz): lazy like the space
  // base — the load button owns both fetches.
  let folderGrants: FolderGrant[] | null = null;
  let grantsLoading = false;
  let grantsError: Refusal | null = null;
  let settingGrant = false;
  let grantError: Refusal | null = null;
  // The matrix verbs' in-flight markers (one at a time): which subject's
  // override is being set (and to which word), which is being cleared.
  let settingAccess: string | null = null;
  let accessTarget: "RW" | "RO" | null = null;
  let clearingSubject: string | null = null;
  let seq = 0;
  let grantSeq = 0;
  // naslo-0jxys uid internalization: the grant form's subjects are picked
  // by name through the principal picker. The checked set lives HERE (the
  // picker survives re-renders as one instance — its node re-attaches);
  // uids stay internal values.
  let grantSelection: string[] = [];
  let grantSubmitBtn: HTMLButtonElement | null = null;
  let pickerFetchInFlight = false;
  const grantPicker = createPrincipalPicker({ prefix: "sharing-grant", accessEnabled: true });
  grantPicker.onChange(() => {
    grantSelection = grantPicker.getSelected().map((p) => p.subject);
    if (grantSubmitBtn !== null) grantSubmitBtn.disabled = settingGrant || grantSelection.length === 0;
  });
  // Best-effort uid→name resolution behind the grant tables' subject
  // columns (users/groups by name; unresolved subjects render verbatim —
  // never a guessed name). Loaded alongside the grant rows.
  let directory: PrincipalDirectory | null = null;
  // In-progress detail-form typing, snapshotted by render() BEFORE
  // replaceChildren detaches the inputs (a re-render happens on every
  // locale flip / parallel section refresh / submit). null = nothing to
  // preserve (a fresh openDetail resets it to the folder's own values).
  interface DetailFormState {
    updateName: string | null;
    updatePath: string | null;
    updateRo: boolean | null;
    updateProtocolHidden: boolean | null;
    updateUiHidden: boolean | null;
  }
  let formState: DetailFormState | null = null;
  // naslo-mu545 实例内部化: the binding form names the PROTOCOL only. The
  // options come from the registered file-sharing backends (deduplicated
  // by protocol — a binding create has no instance field on the wire, so
  // several backends serving one protocol still yield ONE option). null =
  // still loading. The space-name map (listSpaces) backs the list's Space
  // column and the detail row — a space that left the map renders its uid
  // verbatim (never a guessed name). Both load once per view mount.
  let protocolOptions: ProtocolOption[] | null = null;
  let spaceNames: Map<string, string> | null = null;
  // In-progress import-wizard typing, snapshotted by render() BEFORE
  // replaceChildren detaches the inputs — the same mechanism as
  // DetailFormState above (naslo-j1j: the snapshot used to live inside
  // renderImport(), which runs AFTER replaceChildren, so the query never
  // saw the form and every re-render wiped the typing). Re-renders happen
  // when the space list arrives / on submit / on a refusal / on a locale
  // flip. null fields = nothing to preserve (a fresh entry from the list
  // finds no import form in the DOM, so the defaults apply).
  interface ImportFormState {
    name: string | null;
    path: string | null;
    ro: boolean | null;
    protocolHidden: boolean | null;
    uiHidden: boolean | null;
  }
  let importFormState: ImportFormState | null = null;
  // The list's UI-hidden filter (qna/02 B10 NAS UI dimension): hidden
  // folders are not listed by default; the explicit toggle is the only way
  // they come back (and with them the management path — detail view).
  let showHidden = false;

  function render(): void {
    if (view.kind === "detail") {
      formState = {
        updateName: prevValue("sharing-update-name"),
        updatePath: prevValue("sharing-update-path"),
        updateRo: prevChecked("sharing-update-readonly"),
        updateProtocolHidden: prevChecked("sharing-update-protocol-hidden"),
        updateUiHidden: prevChecked("sharing-update-ui-hidden"),
      };
    } else if (view.kind === "import") {
      importFormState = {
        name: prevValue("sharing-import-name"),
        path: prevValue("sharing-import-path"),
        ro: prevChecked("sharing-import-readonly"),
        protocolHidden: prevChecked("sharing-import-protocol-hidden"),
        uiHidden: prevChecked("sharing-import-ui-hidden"),
      };
    }
    root.replaceChildren();
    if (view.kind === "list") renderList();
    else if (view.kind === "import") renderImport();
    else renderDetail(view.uid);
  }

  /* --- folder list ------------------------------------------------------- */
  function renderList(): void {
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "sharing-folders-reload", "data-i18n": "sharing.folders.reload" },
    t("sharing.folders.reload"));
    reload.addEventListener("click", () => void loadFolders());
    const importBtn = el("button", { type: "button", class: "settings-action settings-action-primary",
      "data-testid": "sharing-import-open", "data-i18n": "sharing.folders.import" },
    t("sharing.folders.import"));
    importBtn.addEventListener("click", () => {
      view = { kind: "import" };
      importSpaces = null;
      importSpacesError = null;
      importError = null;
      render();
      void loadImportSpaces();
    });
    root.append(pageHeader("sharing.folders.title", { actions: [reload, importBtn] }));

    if (listError !== null) root.append(errorBox("sharing-folders-error", listError));

    // UI 列表消费 NAS UI hidden 维(qna/02 B10,naslo-e55):uiHidden 行
    // 缺省不列出;显式开关是它们回来的唯一路(详情视图是管理入口)。过滤
    // 只作用于呈现,数据仍是服务端的完整 Active 列表——不发明第二个过滤
    // 端点。被滤掉的行数如实留痕(诚实缺席:空表 != 没有共享)。
    const visibleFolders = showHidden ? folders : folders.filter((f) => !f.uiHidden);
    const hiddenCount = folders.length - visibleFolders.length;

    const showHiddenBox = el("input", { type: "checkbox", "data-testid": "sharing-folders-show-hidden" });
    showHiddenBox.checked = showHidden;
    showHiddenBox.setAttribute("aria-label", t("sharing.folders.showHidden"));
    showHiddenBox.addEventListener("change", () => {
      showHidden = showHiddenBox.checked;
      render();
    });
    const showHiddenLabel = el("label", { class: "settings-label settings-check" },
      t("sharing.folders.showHidden"));
    showHiddenLabel.append(showHiddenBox);

    // First load renders a skeleton (loading + nothing yet + no refusal) —
    // the empty word stays an OBSERVATION, never a loading placeholder.
    if (loading && folders.length === 0 && listError === null) {
      root.append(showHiddenLabel, skeleton("sharing-folders-loading", { rows: 4 }));
      return;
    }

    const table = el("table", { class: "settings-table", "data-testid": "sharing-folders-list" });
    const thead = el("thead");
    const headRow = el("tr");
    const colKeys: CatalogKey[] = ["sharing.folders.col.name", "sharing.folders.col.space",
      "sharing.folders.col.path", "sharing.folders.col.readOnly", "sharing.folders.col.status"];
    for (const key of colKeys) headRow.append(el("th", { "data-i18n": key }, t(key)));
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const f of visibleFolders) {
      const row = el("tr", { class: "settings-row", "data-testid": "sharing-folder-row",
        "data-folder-uid": f.uid });
      row.append(
        el("td", { class: "settings-name" }, f.name),
        // naslo-8rwsk: the space by NAME (uid internal); the uid stays on
        // the row's data-folder-uid + the detail's advanced fold.
        el("td", { class: "settings-mono" }, spaceName(f.spaceUid)),
        el("td", { class: "settings-mono" }, f.path),
        el("td", {}, f.readOnly ? "ro" : "rw"),
        el("td", { class: "settings-mono", "data-testid": "sharing-folder-status", "data-status": f.status }, statusLabel(f.status, FOLDER_STATUS_KEYS)),
      );
      row.addEventListener("click", () => openDetail(f.uid));
      tbody.append(row);
    }
    table.append(tbody);
    root.append(showHiddenLabel, table);
    if (visibleFolders.length === 0 && listError === null && !loading) {
      root.append(el("p", { class: "settings-empty", "data-testid": "sharing-folders-empty",
        "data-i18n": "sharing.folders.empty" }, t("sharing.folders.empty")));
    }
    if (hiddenCount > 0) {
      root.append(el("p", { class: "settings-scope", "data-testid": "sharing-folders-hidden-note" },
        `${hiddenCount} ${t("sharing.folders.hiddenNote")}`));
    }
  }

  /* Management writes require NAS Admin; impact and observation remain readable. */
/* --- import wizard ------------------------------------------------------ */
  function renderImport(): void {
    // Re-renders happen when the space list arrives (or the locale
    // flips); the user's in-progress input survives them because render()
    // snapshotted it into importFormState BEFORE replaceChildren detached
    // the previous form (here the root is already empty — reading the DOM
    // now would always answer null).
    root.append(el("h3", { "data-i18n": "sharing.import.title",
      "data-testid": "sharing-import-title" }, t("sharing.import.title")));

    if (importSpacesError !== null) {
      root.append(errorBox("sharing-import-spaces-error", importSpacesError));
    } else if (importSpaces !== null && importSpaces.length === 0) {
      root.append(el("p", { class: "settings-empty", "data-testid": "sharing-import-space-empty",
        "data-i18n": "sharing.import.space.empty" }, t("sharing.import.space.empty")));
    }

    const form = el("form", { class: "settings-form", "data-testid": "sharing-import-form" });
    const name = el("input", { type: "text", "data-testid": "sharing-import-name",
      placeholder: t("sharing.import.name.placeholder"), autocomplete: "off" });
    name.setAttribute("aria-label", t("sharing.import.name"));
    name.value = importFormState?.name ?? "";
    const select = el("select", { "data-testid": "sharing-import-space" });
    select.setAttribute("aria-label", t("sharing.import.space"));
    if (importSpaces !== null) {
      for (const s of importSpaces) {
        const opt = el("option", { value: s.uid }, `${s.name} (${storageManagementLabel(s.management)})`);
        select.append(opt);
      }
    }
    const path = el("input", { type: "text", "data-testid": "sharing-import-path",
      placeholder: t("sharing.import.path.placeholder"), autocomplete: "off" });
    path.setAttribute("aria-label", t("sharing.import.path"));
    path.value = importFormState?.path ?? "";
    const ro = el("input", { type: "checkbox", "data-testid": "sharing-import-readonly" });
    ro.checked = importFormState?.ro ?? false;
    ro.setAttribute("aria-label", t("sharing.import.readOnly"));
    // 隐藏两维(naslo-e55,qna/02 B10):创建面即可独立设置两个维度。
    const protocolHidden = el("input", { type: "checkbox", "data-testid": "sharing-import-protocol-hidden" });
    protocolHidden.checked = importFormState?.protocolHidden ?? false;
    protocolHidden.setAttribute("aria-label", t("sharing.import.protocolHidden"));
    const uiHidden = el("input", { type: "checkbox", "data-testid": "sharing-import-ui-hidden" });
    uiHidden.checked = importFormState?.uiHidden ?? false;
    uiHidden.setAttribute("aria-label", t("sharing.import.uiHidden"));

    // F10 任意路径辅助导入(naslo-e55,纯呈现层,域侧不动):路径输入看
    // 起来像已导入空间之外的位置时,先呈现引导——把相关目录用存储页的
    // 「导入已有目录」起步建空间(F3)。提示不阻断:提交仍可继续,但如实
    // 警示覆盖范围(共享只引用所选空间内的规范化路径)。监听器直接翻转
    // 提示节点的可见性,不整表重渲染(打字不丢焦点);整表重渲染(空间
    // 列表到达/语言切换)时按快照值重算同一可见性。
    const outsideHint = el("p", { class: "settings-scope",
      "data-testid": "sharing-import-path-hint" }, t("sharing.import.path.outsideHint"));
    outsideHint.hidden = !pathLooksOutsideSpace(path.value);
    path.addEventListener("input", () => {
      outsideHint.hidden = !pathLooksOutsideSpace(path.value);
    });

    const nameLabel = el("label", { class: "settings-label" }, t("sharing.import.name"));
    const spaceLabel = el("label", { class: "settings-label" }, t("sharing.import.space"));
    const pathLabel = el("label", { class: "settings-label" }, t("sharing.import.path"));
    const roLabel = el("label", { class: "settings-label settings-check" }, t("sharing.import.readOnly"));
    roLabel.append(ro);
    const protocolHiddenLabel = el("label", { class: "settings-label settings-check" },
      t("sharing.import.protocolHidden"));
    protocolHiddenLabel.append(protocolHidden);
    const uiHiddenLabel = el("label", { class: "settings-label settings-check" },
      t("sharing.import.uiHidden"));
    uiHiddenLabel.append(uiHidden);

    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "sharing-import-submit" },
    importing ? t("sharing.import.submitting") : t("sharing.import.submit"));
    submit.disabled = importing || importSpaces === null || importSpaces.length === 0;
    const cancel = el("button", { type: "button", class: "settings-action",
      "data-testid": "sharing-import-cancel", "data-i18n": "confirm.cancel" },
    t("confirm.cancel"));
    cancel.addEventListener("click", () => {
      view = { kind: "list" };
      render();
      void loadFolders();
    });

    const formActions = el("div", { class: "settings-formactions" });
    formActions.append(cancel, submit);
    form.append(nameLabel, name, spaceLabel, select, pathLabel, path, outsideHint,
      roLabel, protocolHiddenLabel, protocolHidden, uiHiddenLabel, uiHidden, formActions);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitImport(name.value, select.value, path.value, ro.checked,
        protocolHidden.checked, uiHidden.checked);
    });
    root.append(form);
    if (importError !== null) root.append(errorBox("sharing-import-error", importError));
  }

  /** F10 的客户端检测(仅呈现层,不预判域裁决):输入看起来像宿主位置
   * 而非空间内相对路径——绝对路径(前导 "/")、home 相对("~")、Windows
   * 盘符/反斜杠、或含 ".." 段。域 NormalizePath 会把前导斜杠归一进空间
   * 视图、在准入处拒绝 ".." 逃逸;提示在准入之前先给引导,而不是等 typed
   * 拒绝。空串与普通相对路径(a/b)不触发。 */
  function pathLooksOutsideSpace(path: string): boolean {
    const p = path.trim();
    if (p === "") return false;
    if (p.startsWith("/") || p.startsWith("~")) return true;
    if (/^[A-Za-z]:/.test(p)) return true;
    if (p.includes("\\")) return true;
    return p.split("/").some((seg) => seg === "..");
  }

  async function submitImport(
    name: string,
    spaceUid: string,
    path: string,
    readOnly: boolean,
    protocolHidden: boolean,
    uiHidden: boolean,
  ): Promise<void> {
    if (importing) return;
    importing = true;
    importError = null;
    render();
    try {
      const created = await createRootFolder(spaceUid, { name, path, readOnly, protocolHidden, uiHidden });
      importing = false;
      notify(created.name);
      await openDetail(created.uid);
    } catch (e) {
      importing = false;
      // Typed admission refusal (NOT_FOUND space / DEPENDENCY_BLOCKED
      // overlap / ALREADY_EXISTS name / SCHEMA_INVALID shape) verbatim;
      // non-HTTP failures collapse to the stable INTERNAL shape.
      importError = refuseOf(e);
      render();
    }
  }

  async function loadImportSpaces(): Promise<void> {
    try {
      const res = await listSpaces();
      importSpaces = res.spaces;
      importSpacesError = null;
    } catch (e) {
      importSpacesError = refuseOf(e);
    }
    render();
  }

  /* --- folder detail ------------------------------------------------------- */
  function openDetail(uid: string): void {
    view = { kind: "detail", uid };
    folder = null;
    bindings = [];
    warnings = [];
    nestedWarnings = null;
    detailError = null;
    attachError = null;
    toggling = null;
    toggleError = null;
    toggleFact = null;
    deleting = null;
    deleteError = null;
    deleteReceipt = null;
    conflictPanel = null;
    updateError = null;
    updating = false;
    grants = null;
    grantsError = null;
    grantError = null;
    grantSelection = [];
    grantPicker.setSelected([]);
    directory = null;
    folderGrants = null;
    settingAccess = null;
    accessTarget = null;
    clearingSubject = null;
    formState = null;
    render();
    void loadDetail(uid);
  }

  /** Reads an in-progress input out of the CURRENT DOM (called by render()
   * before replaceChildren detaches the nodes — after them the root is
   * empty, so a read inside a render function would always answer null). */
  function prevValue(testid: string): string | null {
    const node = root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
    return node === null ? null : node.value;
  }

  function prevChecked(testid: string): boolean | null {
    const node = root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
    return node === null ? null : node.checked;
  }

  function renderDetail(_uid: string): void {
    const back = el("button", { type: "button", class: "settings-action",
      "data-testid": "sharing-folder-back", "data-i18n": "settings.common.back" },
    t("settings.common.back"));
    back.addEventListener("click", () => {
      view = { kind: "list" };
      folder = null;
      conflictPanel = null;
      render();
      void loadFolders();
    });
    root.append(back);

    if (folder === null) {
      if (detailError !== null) root.append(errorBox("sharing-folder-error", detailError));
      else {
        root.append(skeleton("sharing-folder-loading", { rows: 3 }));
      }
      return;
    }
    const f = folder;
    root.append(
      el("h3", { class: "settings-detailtitle", "data-testid": "sharing-folder-name" }, f.name),
      // naslo-8rwsk: the space by NAME; the folder uid and the raw space
      // uid are system-internal values — they fold into the advanced
      // details below, out of the operator's reading path.
      fieldRow("sharing.folders.col.space", spaceName(f.spaceUid)),
      fieldRow("sharing.folders.col.path", f.path),
      rawFactRow("readOnly", String(f.readOnly)),
      // 隐藏两维读回(qna/02 B10):两个独立事实逐字呈现,wire 名不化妆。
      rawFactRow("protocolHidden", String(f.protocolHidden)),
      rawFactRow("uiHidden", String(f.uiHidden)),
      fieldRow("sharing.folders.col.status", statusLabel(f.status, FOLDER_STATUS_KEYS)),
      renderInternalIdsFold(f.uid, f.spaceUid),
    );

    renderUpdateForm();
    if (conflictPanel !== null) renderConflictPanel();

    // 数据保护状态块(naslo-dpt.3):folder 问法打同一聚合面,四分区缺席词逐字。
    const protectionHost = el("div", { "data-testid": "sharing-folder-protection-host" });
    root.append(protectionHost);
    renderFolderProtectionBlock(protectionHost, { spaceUid: f.spaceUid, path: f.path });

    renderBindings();
    renderConflicts();
    renderNestedExports();
    renderGrants();

    const del = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "sharing-folder-delete", "data-i18n": "sharing.detail.delete" },
    t("sharing.detail.delete"));
    del.addEventListener("click", () => void stopSharing());
    const deleteRow = el("div", { class: "settings-formactions" });
    deleteRow.append(del);
    root.append(deleteRow);
  }

  /** The collapsed "advanced" fold carrying the system-internal ids
   * (naslo-8rwsk UID exit): the folder uid and the owning space uid stay
   * readable for support/repair, one explicit click away, never in the
   * operator's default reading path. */
  function renderInternalIdsFold(folderUid: string, spaceUid: string): HTMLElement {
    const details = el("details", { class: "settings-advanced",
      "data-testid": "sharing-detail-advanced" });
    details.append(el("summary", { "data-i18n": "settings.common.advanced" },
      t("settings.common.advanced")));
    details.append(
      fieldRow("storage.detail.uid", folderUid),
      fieldRow("sharing.detail.spaceUid", spaceUid),
    );
    return details;
  }

  /** UpdateFolder control: PUT full replacement (name/path/readOnly and
   * the two hidden dimensions — the wire has NO partial-update shape),
   * If-Match carries the read entityVersion. A stale submit lands in the
   * §4.3 three-column panel (never a blind retry); tombstone / overlap /
   * name-clash refusals render verbatim in place. */
  function renderUpdateForm(): void {
    const f = folder;
    if (f === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "sharing-update" });
    section.append(el("h4", { "data-i18n": "sharing.detail.update.title" },
      t("sharing.detail.update.title")));

    const form = el("form", { class: "settings-form", "data-testid": "sharing-update-form" });
    const name = el("input", { type: "text", "data-testid": "sharing-update-name",
      autocomplete: "off" });
    name.setAttribute("aria-label", t("sharing.detail.update.name"));
    name.value = formState?.updateName ?? f.name;
    const nameLabel = el("label", { class: "settings-label" }, t("sharing.detail.update.name"));
    nameLabel.append(name);

    const path = el("input", { type: "text", "data-testid": "sharing-update-path",
      autocomplete: "off" });
    path.setAttribute("aria-label", t("sharing.detail.update.path"));
    path.value = formState?.updatePath ?? f.path;
    const pathLabel = el("label", { class: "settings-label" }, t("sharing.detail.update.path"));
    pathLabel.append(path);

    const ro = el("input", { type: "checkbox", "data-testid": "sharing-update-readonly" });
    ro.checked = formState?.updateRo ?? f.readOnly;
    const roLabel = el("label", { class: "settings-label settings-check" },
      t("sharing.detail.update.readOnly"));
    roLabel.append(ro);

    // 隐藏两维(qna/02 B10):独立替换的两个开关,预填各自的读回事实。
    const protocolHidden = el("input", { type: "checkbox", "data-testid": "sharing-update-protocol-hidden" });
    protocolHidden.checked = formState?.updateProtocolHidden ?? f.protocolHidden;
    const protocolHiddenLabel = el("label", { class: "settings-label settings-check" },
      t("sharing.detail.update.protocolHidden"));
    protocolHiddenLabel.append(protocolHidden);
    const uiHidden = el("input", { type: "checkbox", "data-testid": "sharing-update-ui-hidden" });
    uiHidden.checked = formState?.updateUiHidden ?? f.uiHidden;
    const uiHiddenLabel = el("label", { class: "settings-label settings-check" },
      t("sharing.detail.update.uiHidden"));
    uiHiddenLabel.append(uiHidden);

    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "sharing-update-submit" },
    updating ? t("sharing.detail.update.submitting") : t("sharing.detail.update.submit"));
    submit.disabled = updating;
    const actions = el("div", { class: "settings-formactions" });
    actions.append(submit);
    form.append(nameLabel, name, pathLabel, path, roLabel, ro,
      protocolHiddenLabel, protocolHidden, uiHiddenLabel, uiHidden, actions);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitUpdate(name.value, path.value, ro.checked,
        protocolHidden.checked, uiHidden.checked);
    });
    section.append(form);
    if (updateError !== null) section.append(errorBox("sharing-update-error", updateError));
    root.append(section);
  }

  /** §4.3 three-column panel after a refused write (delete OR update): A
   * (你所见的版本) / B (服务端当前答案) / C (本次修改). */
  function renderConflictPanel(): void {
    const cp = conflictPanel;
    if (cp === null) return;
    const panel = el("div", { class: "settings-drift", "data-testid": "sharing-conflict-panel" });
    panel.append(el("h4", { "data-i18n": "storage.drift.title" }, t("storage.drift.title")));
    panel.append(errorBox("sharing-conflict-error", cp.refusal));
    const cols = el("div", { class: "settings-driftcols" });
    const col = (testid: string, heading: string, body: string): HTMLElement => {
      const c = el("div", { class: "settings-driftcol", "data-testid": `sharing-conflict-col-${testid}` });
      c.append(
        el("div", { class: "settings-driftcolhead" }, heading),
        el("div", { class: "settings-mono" }, body),
      );
      return c;
    };
    // naslo-g30og: the version word reads in user language (the wire field
    // name entityVersion stopped appearing in the reading path).
    cols.append(
      col("original", t("sharing.conflict.col.original"), `${t("labels.versionWord")} ${cp.attemptedVersion}`),
      col("current", t("sharing.conflict.col.current"),
        cp.current === null
          ? t("settings.common.loading")
          : `${t("sharing.folders.col.status")}: ${cp.current.status} · ${t("labels.versionWord")} ${cp.current.entityVersion}`),
      col("change", t("sharing.conflict.col.change"), cp.change),
    );
    panel.append(cols);
    if (cp.current !== null && cp.current.status === "Deleted") {
      panel.append(el("p", { class: "settings-scope", "data-testid": "sharing-conflict-resolved",
        "data-i18n": "sharing.conflict.resolvedByOther" }, t("sharing.conflict.resolvedByOther")));
    }
    root.append(panel);
  }

  /** The bindings plane: the table renders each binding's server-recorded
   * status through the frozen-vocabulary label (raw word kept on
   * data-status, naslo-7m82 ③), every row carries the toggle control (naslo-lzw
   * verbs) AND the delete control (naslo-bw2s3 — disabled is a fact about
   * serving, not a deletion; the deletion is its own verb), and a Disabled
   * presence states the available=no semantics. Toggle failures are
   * three-state (see toggleBindingAction): the refusal renders verbatim in
   * this section and the fact note names the discipline the arm owes. A
   * successful delete leaves its REMOVAL RECEIPT (the protocol leg's
   * three-state drain words, verbatim) until the next action replaces it. */
  function renderBindings(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "sharing-bindings" });
    section.append(el("h4", { "data-i18n": "sharing.detail.bindings" }, t("sharing.detail.bindings")));
    if (bindings.length === 0) {
      section.append(el("p", { class: "settings-empty", "data-testid": "sharing-bindings-empty",
        "data-i18n": "sharing.detail.bindings.empty" }, t("sharing.detail.bindings.empty")));
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "sharing-bindings-list" });
      const thead = el("thead");
      const hr = el("tr");
      for (const head of ["protocol", "shareName", "accessSemantics", "status", ""]) {
        hr.append(el("th", { class: "settings-mono" }, head));
      }
      thead.append(hr);
      table.append(thead);
      const tbody = el("tbody");
      for (const b of bindings) {
        const row = el("tr", { class: "settings-row", "data-testid": "sharing-binding-row",
          "data-binding-uid": b.uid });
        row.append(
          el("td", { class: "settings-mono" }, b.protocol),
          el("td", { class: "settings-mono" }, b.shareName),
          el("td", { class: "settings-mono" }, b.accessSemantics),
          el("td", { class: "settings-mono", "data-testid": "sharing-binding-status", "data-status": b.status }, statusLabel(b.status, BINDING_STATUS_KEYS)),
        );
        const actionCell = el("td", {});
        // The arm follows the server-recorded status: Enabled rows offer
        // Disable, Disabled rows offer Enable — the two verbs pin one
        // target state each.
        const disable = b.status === "Enabled";
        // Row-level busy: only the in-flight binding's toggle shows the
        // working label; other rows stay clickable-but-honest about whose
        // write is running (one write at a time, toggling pins the uid).
        const rowWorking = toggling === b.uid;
        const toggle = el("button", { type: "button",
          class: disable ? "settings-action settings-action-danger" : "settings-action settings-action-primary",
          "data-testid": "sharing-binding-toggle" },
        rowWorking
          ? t(disable ? "sharing.detail.binding.disabling" : "sharing.detail.binding.enabling")
          : t(disable ? "sharing.detail.binding.disable" : "sharing.detail.binding.enable"));
        // One write at a time across BOTH verbs: a toggle or delete in
        // flight disables every row's controls (naslo-lzw precedent, now
        // shared with the delete act).
        toggle.disabled = toggling !== null || deleting !== null;
        toggle.addEventListener("click", () => void toggleBindingAction(b, disable));
        const del = el("button", { type: "button",
          class: "settings-action settings-action-danger",
          "data-testid": "sharing-binding-delete" },
        deleting === b.uid
          ? t("sharing.detail.binding.deleting")
          : t("sharing.detail.binding.delete"));
        del.disabled = toggling !== null || deleting !== null;
        del.addEventListener("click", () => void deleteBindingAction(b));
        actionCell.append(toggle, del);
        row.append(actionCell);
        tbody.append(row);
      }
      table.append(tbody);
      section.append(table);
      if (bindings.some((b) => b.status === "Disabled")) {
        // The available semantics of a Disabled row (fact-tied: stated only
        // while a Disabled binding is on the table).
        section.append(el("p", { class: "settings-scope", "data-testid": "sharing-binding-disabled-note",
          "data-i18n": "sharing.detail.binding.disabledNote" }, t("sharing.detail.binding.disabledNote")));
      }
    }

    // The last delete's REMOVAL RECEIPT (naslo-bw2s3): the protocol leg's
    // three-state drain words verbatim — drained / still-connected /
    // unknown, unknown never read as a success — plus, when the deleted
    // binding was its protocol's last, the per-instance disposition
    // assessment. Evidence, not prose; the receipt supplements the table
    // (写后必观察 already re-read it) and survives until the next action.
    if (deleteReceipt !== null) {
      const drain = deleteReceipt.drain;
      let text = `${t("sharing.detail.binding.delete.receipt")} drain: ${drain.state} · share: ${drain.share}`;
      if (drain.detail !== undefined && drain.detail !== "") text += ` — ${drain.detail}`;
      section.append(el("p", { class: "settings-scope", "data-testid": "sharing-binding-delete-receipt" }, text));
      const last = deleteReceipt.lastBindingDisposition;
      if (last !== undefined) {
        // naslo-mu545 实例内部化: instances are named by backend PRODUCT
        // (uid/creation/identity never render); the disposition word stays
        // verbatim — it is the provider's evidence, not prose.
        let disposition = `${last.protocol}: ${last.instances.map((i) => `${providerProduct(i.provider)} ${i.disposition}`).join("; ")}`;
        if (last.detail !== undefined && last.detail !== "") disposition += ` — ${last.detail}`;
        section.append(el("p", { class: "settings-scope", "data-testid": "sharing-binding-delete-disposition" },
          disposition));
      }
    }
    if (deleteError !== null) {
      section.append(errorBox("sharing-binding-delete-error", deleteError));
    }

    if (toggleError !== null) {
      section.append(errorBox("sharing-binding-toggle-error", toggleError));
      if (toggleFact !== null) {
        const noteKey: CatalogKey = toggleFact === "stale"
          ? "sharing.detail.binding.toggle.staleNote"
          : toggleFact === "stored"
          ? "sharing.detail.binding.toggle.blockedNote"
          : "sharing.detail.binding.toggle.uncertainNote";
        section.append(el("p", { class: "settings-scope", "data-testid": "sharing-binding-toggle-fact",
          "data-i18n": noteKey }, t(noteKey)));
      }
    }

    // Attach form (create stays the only way a binding row is born).
    // naslo-mu545 实例内部化: the protocol select carries the PROTOCOL
    // token alone — the wire value and the visible text are the same. A
    // binding create has no instance field, so no backend/ordinal rides
    // the option. No registered protocol backend at all → the honest
    // empty state points at the protocol settings page; no invented
    // options, no free-text protocol.
    if (protocolOptions !== null && protocolOptions.length === 0) {
      section.append(el("p", { class: "settings-empty",
        "data-testid": "sharing-binding-protocol-empty",
        "data-i18n": "sharing.detail.binding.protocol.empty" }, t("sharing.detail.binding.protocol.empty")));
      if (attachError !== null) section.append(errorBox("sharing-binding-error", attachError));
      root.append(section);
      return;
    }
    const form = el("form", { class: "settings-form", "data-testid": "sharing-binding-form" });
    const protocol = el("select", { "data-testid": "sharing-binding-protocol" });
    protocol.setAttribute("aria-label", t("sharing.detail.binding.protocol"));
    if (protocolOptions !== null) {
      for (const opt of protocolOptions) {
        protocol.append(el("option", { value: opt.protocol }, opt.protocol));
      }
    }
    const shareName = el("input", { type: "text", "data-testid": "sharing-binding-sharename",
      placeholder: t("sharing.detail.binding.shareName"), autocomplete: "off" });
    shareName.setAttribute("aria-label", t("sharing.detail.binding.shareName"));
    // Prefill: the folder's own name (editable — the share name is a
    // protocol-facing fact the operator may rename per binding).
    shareName.value = folder?.name ?? "";
    // Access semantics fold into the advanced area (naslo-8rwsk): the
    // default is POSIX_PORTABLE; NATIVE/WINDOWS_ACL stay one click away.
    const advanced = el("details", { class: "settings-advanced",
      "data-testid": "sharing-binding-advanced" });
    advanced.append(el("summary", { "data-i18n": "settings.common.advanced" },
      t("settings.common.advanced")));
    const semantics = el("select", { "data-testid": "sharing-binding-semantics" });
    for (const s of ACCESS_SEMANTICS) semantics.append(el("option", { value: s }, s));
    semantics.value = "POSIX_PORTABLE";
    const semanticsLabel = el("span", { class: "settings-fieldlabel",
      "data-i18n": "sharing.detail.binding.semantics" }, t("sharing.detail.binding.semantics"));
    advanced.append(semanticsLabel, semantics);
    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "sharing-binding-submit" },
    attaching ? t("sharing.detail.binding.attaching") : t("sharing.detail.binding.submit"));
    submit.disabled = attaching || protocolOptions === null;
    form.append(protocol, shareName, advanced, submit);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      // The select's value IS the protocol token the wire takes.
      void attachBinding(protocol.value, shareName.value, semantics.value);
    });
    section.append(form);
    if (attachError !== null) section.append(errorBox("sharing-binding-error", attachError));
    root.append(section);
  }

  /** The toggle write loop: POST enable|disable with the row's READ
   * entityVersion as If-Match, then 写后必观察 — the detail re-read is
   * what the table renders next. Every refusal renders verbatim and STILL
   * re-reads (the appsView precedent: the refusal carries the server's
   * current facts; never a blind retry), with the fact note per arm:
   *  - RESOURCE_VERSION_CONFLICT (domain CAS stale OR the smb Apply
   *    baseline drifted zero-touch): "stale" — the fresh rows are the
   *    current answer, the user re-decides on them;
   *  - DEPENDENCY_BLOCKED: "stored" — the DOUBLE fact (the flip is already
   *    in the database, the protocol face confirmed it did not follow);
   *    the row below is the authority, the refusal carries the cause;
   *  - OPERATION_UNCERTAIN: "uncertain" — T6: re-observe only, never
   *    replay. */
  async function toggleBindingAction(b: SharingBinding, disable: boolean): Promise<void> {
    const f = folder;
    if (f === null || toggling !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t(disable ? "sharing.detail.binding.disable.confirm" : "sharing.detail.binding.enable.confirm"),
    });
    if (!ok) return;
    toggling = b.uid;
    toggleError = null;
    toggleFact = null;
    render();
    try {
      await toggleSharingBinding(f.uid, b.uid, !disable, b.entityVersion);
      toggling = null;
      notify(t("sharing.detail.binding.toggled"));
    } catch (e) {
      toggling = null;
      toggleError = refuseOf(e);
      if (isApiError(e)) {
        if (e.code === "RESOURCE_VERSION_CONFLICT") toggleFact = "stale";
        else if (e.code === "DEPENDENCY_BLOCKED") toggleFact = "stored";
        else if (e.code === "OPERATION_UNCERTAIN") toggleFact = "uncertain";
      }
    }
    // The re-read runs on success AND on every refusal (写后必观察): the
    // table below the refusal is the server's current answer.
    await loadDetail(f.uid);
  }

  /** The delete write loop (naslo-bw2s3): DELETE with the row's READ
   * entityVersion as If-Match, then 写后必观察 — the detail re-read is what
   * the table renders next (the row is gone when the removal landed). The
   * 200 receipt's drain words are the protocol leg's three-state outcome
   * and render verbatim above the table; every refusal renders verbatim
   * and STILL re-reads (the toggle precedent: the refusal carries the
   * server's current facts; never a blind retry — a stale If-Match means
   * re-decide on the fresh rows). */
  async function deleteBindingAction(b: SharingBinding): Promise<void> {
    const f = folder;
    if (f === null || toggling !== null || deleting !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("sharing.detail.binding.delete.confirm"),
    });
    if (!ok) return;
    deleting = b.uid;
    deleteError = null;
    deleteReceipt = null;
    render();
    try {
      const receipt = await deleteSharingBinding(f.uid, b.uid, b.entityVersion);
      deleting = null;
      deleteReceipt = receipt;
      notify(t("sharing.detail.binding.deleted"));
    } catch (e) {
      deleting = null;
      deleteError = refuseOf(e);
    }
    // The re-read runs on success AND on every refusal (写后必观察).
    await loadDetail(f.uid);
  }

  function renderConflicts(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "sharing-conflicts" });
    section.append(el("h4", { "data-i18n": "sharing.detail.conflicts" }, t("sharing.detail.conflicts")));
    if (warnings.length === 0) {
      section.append(el("p", { class: "settings-empty", "data-testid": "sharing-conflicts-empty",
        "data-i18n": "sharing.detail.conflicts.empty" }, t("sharing.detail.conflicts.empty")));
    } else {
      const ul = el("ul", { class: "settings-conflicts", "data-testid": "sharing-conflicts-list" });
      for (const w of warnings) {
        // Evidence, not prose: protocolA/protocolB/kind/detail verbatim.
        const li = el("li", { class: "settings-conflict", "data-testid": "sharing-conflict-item" });
        li.append(
          el("span", { class: "settings-mono" }, `${w.protocolA} × ${w.protocolB}`),
          el("span", { class: "settings-mono settings-conflictkind" }, w.kind),
          el("p", { class: "settings-mono" }, w.detail),
        );
        ul.append(li);
      }
      section.append(ul);
    }
    root.append(section);
  }

  /** NFS nested-export warnings (naslo-uwy6, §5.2): rendered only when the
   * create response carried them (null = the assembly does not assess this
   * face — absence is not "checked, nothing found"); paths and the typed
   * detail verbatim, evidence not prose. */
  function renderNestedExports(): void {
    if (nestedWarnings === null || nestedWarnings.length === 0) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "sharing-nested-exports" });
    section.append(el("h4", { "data-i18n": "sharing.detail.nestedexports" }, t("sharing.detail.nestedexports")));
    const ul = el("ul", { class: "settings-conflicts", "data-testid": "sharing-nested-exports-list" });
    for (const w of nestedWarnings) {
      const li = el("li", { class: "settings-conflict", "data-testid": "sharing-nested-export-item" });
      li.append(
        el("span", { class: "settings-mono" }, `${w.parentPath} ⊃ ${w.childPath}`),
        el("p", { class: "settings-mono" }, w.detail),
      );
      ul.append(li);
    }
    section.append(ul);
    root.append(section);
  }

  async function attachBinding(protocol: string, shareName: string, semantics: string): Promise<void> {
    if (folder === null || attaching) return;
    attaching = true;
    attachError = null;
    render();
    try {
      const res = await createSharingBinding(folder.uid, { protocol, shareName, accessSemantics: semantics });
      attaching = false;
      notify(t("sharing.detail.binding.attached"));
      if (res.warnings.length > 0) {
        // The create response rides the current warning set home — render
        // it, then the conflicts re-read below confirms (derived data).
        warnings = res.warnings;
      }
      if (res.nestedExportWarnings !== undefined) {
        // NFS nested-export warnings ride the same response (naslo-uwy6):
        // evidence, not prose — the parent/child paths and the typed detail
        // render verbatim; an empty array clears a previous warning honestly.
        nestedWarnings = res.nestedExportWarnings;
      }
      await loadDetail(folder.uid);
    } catch (e) {
      attaching = false;
      attachError = refuseOf(e);
      render();
    }
  }

  /* --- folder update -------------------------------------------------------- */
  async function submitUpdate(
    name: string,
    path: string,
    readOnly: boolean,
    protocolHidden: boolean,
    uiHidden: boolean,
  ): Promise<void> {
    const f = folder;
    if (f === null || updating) return;
    updating = true;
    updateError = null;
    render();
    try {
      await updateRootFolder(f.spaceUid, f.uid, { name, path, readOnly, protocolHidden, uiHidden }, f.entityVersion);
      updating = false;
      notify(t("sharing.detail.updated"));
      // 写后必观察: the response says "updated" — the re-read is what the
      // detail renders (and its entityVersion becomes the next gate).
      await loadDetail(f.uid);
    } catch (e) {
      updating = false;
      if (isApiError(e) && e.code === "RESOURCE_VERSION_CONFLICT") {
        // §4.3: refuse the old submit → verbatim → re-read B → three
        // columns with THIS submit's values in C. Never blind-retry.
        conflictPanel = {
          attemptedVersion: f.entityVersion,
          refusal: { code: e.code, message: e.wire.message },
          current: null,
          change: `${name} · ${path} · readOnly=${readOnly} · protocolHidden=${protocolHidden} · uiHidden=${uiHidden}`,
        };
        render();
        await loadDetail(f.uid);
      } else {
        // Tombstone (DEPENDENCY_BLOCKED), overlap (DEPENDENCY_BLOCKED),
        // name clash (ALREADY_EXISTS), shape (SCHEMA_INVALID) — typed,
        // verbatim, in place.
        updateError = refuseOf(e);
        render();
      }
    }
  }

  /* --- Who can access this folder (naslo-0fohz folder grants) --------------- */
  /** The ACCESS MATRIX over the folder: rows are the UNION of the
   * folder's own grant rows (RW | RO overrides, naslo-0fohz), the owning
   * space's Storage grants (the full-RW base) and the inherited ancestor
   * annotations — one row per subject with its EFFECTIVE access and the
   * SOURCE that provides it. Folder-override rows carry the three verbs
   * (set read-write / set read-only / clear override); the space base is
   * managed on the space's page, never deleted from the folder view.
   * Subjects render by NAME (naslo-0jxys: the raw subject stays on
   * data-subject; an unresolvable subject renders verbatim — never a
   * guessed name). There is NO DENY: absence from every set means no
   * access (fail-closed), and the matrix renders that absence honestly
   * instead of inventing a fourth word. */
  function subjectDisplay(subject: string): string {
    return directory?.displayName(subject) ?? subject;
  }

  /** The space NAME for a uid (listSpaces map); an unmapped uid renders
   * verbatim — never a guessed name (naslo-8rwsk uid internalization). */
  function spaceName(uid: string): string {
    return spaceNames?.get(uid) ?? uid;
  }

  /** One matrix row: the subject, its folder override (if any), and the
   * base beneath (space grant / inherited annotation). */
  interface AccessRow {
    subject: string;
    folderAccess?: "RW" | "RO";
    base: "space" | "inherited" | null;
    baseSpaceName?: string;
  }

  function buildAccessRows(): AccessRow[] {
    const rows = new Map<string, AccessRow>();
    const touch = (subject: string): AccessRow => {
      let row = rows.get(subject);
      if (row === undefined) {
        row = { subject, base: null };
        rows.set(subject, row);
      }
      return row;
    };
    if (folderGrants !== null) {
      for (const g of folderGrants) touch(g.subject).folderAccess = g.access;
    }
    if (grants !== null) {
      for (const g of grants.grants) touch(g.subject).base = "space";
      for (const line of grants.inherited) {
        const row = touch(line.subject);
        if (row.base === null) {
          row.base = "inherited";
          row.baseSpaceName = line.sourceSpaceName;
        }
      }
    }
    // Stable, honest order: folder overrides first, then the space base,
    // then inherited-only — the operator reads the strongest source first.
    return [...rows.values()].sort((a, b) => {
      const rank = (r: AccessRow): number => (r.folderAccess !== undefined ? 0 : r.base === "space" ? 1 : 2);
      return rank(a) - rank(b);
    });
  }

  /** The effective access a row yields: the override wins, else the RW
   * base, else NOTHING (fail-closed — rendered as its own word, never
   * dressed up as a quiet RW). */
  function effectiveAccess(row: AccessRow): "RW" | "RO" | "none" {
    if (row.folderAccess !== undefined) return row.folderAccess;
    if (row.base !== null) return "RW";
    return "none";
  }

  function renderGrants(): void {
    const f = folder;
    if (f === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "sharing-grants" });
    section.append(el("h4", { "data-i18n": "sharing.detail.grants.matrix" },
      t("sharing.detail.grants.matrix")));
    section.append(el("p", { class: "settings-scope", "data-testid": "sharing-grants-scope",
      "data-i18n": "sharing.detail.grants.matrix.note" }, t("sharing.detail.grants.matrix.note")));

    if (grantsError !== null) section.append(errorBox("sharing-grants-error", grantsError));

    if (folderGrants === null || grants === null) {
      if (grantsLoading) {
        section.append(skeleton("sharing-grants-loading", { rows: 2 }));
      } else {
        // Auto-load covers the normal open; the verb stays as the retry
        // after a refused read (the refusal renders above, in place).
        const load = el("button", { type: "button", class: "settings-action",
          "data-testid": "sharing-grants-load" },
        t("sharing.detail.grants.load"));
        load.addEventListener("click", () => void loadGrants(f.spaceUid, f.uid));
        section.append(load);
      }
    } else {
      const rows = buildAccessRows();
      if (rows.length === 0) {
        section.append(el("p", { class: "settings-empty", "data-testid": "sharing-grants-empty",
          "data-i18n": "sharing.detail.grants.matrixEmpty" }, t("sharing.detail.grants.matrixEmpty")));
      } else {
        const table = el("table", { class: "settings-table", "data-testid": "sharing-access-matrix" });
        const thead = el("thead");
        const hr = el("tr");
        for (const key of ["sharing.grants.col.subject", "sharing.grants.col.access",
          "sharing.grants.col.source", "sharing.detail.grants.actions"] as const) {
          hr.append(el("th", { "data-i18n": key }, t(key)));
        }
        thead.append(hr);
        table.append(thead);
        const tbody = el("tbody");
        for (const row of rows) {
          const effective = effectiveAccess(row);
          const tr = el("tr", { class: "settings-row", "data-testid": "sharing-access-row",
            "data-subject": row.subject,
            "data-source": row.folderAccess !== undefined ? "folder" : row.base ?? "none",
            "data-effective": effective });
          tr.append(
            // The subject by NAME; the raw wire subject stays on
            // data-subject.
            el("td", { class: "settings-mono" }, subjectDisplay(row.subject)),
            // The effective word: the wire tokens RW / RO verbatim; the
            // absence word is the honest "no access" (fail-closed).
            el("td", { class: "settings-mono", "data-testid": "sharing-access-effective" },
              effective === "none" ? t("sharing.grants.effective.none") : effective),
          );
          // The SOURCE cell: what provides the access, and what the
          // subject falls back to when the override is cleared.
          const sourceCell = el("td", { class: "settings-mono", "data-testid": "sharing-access-source" });
          if (row.folderAccess !== undefined) {
            sourceCell.append(el("span", { "data-testid": "sharing-access-source-folder" },
              t("sharing.grants.source.folder")));
            const fallback = row.base === "space"
              ? t("sharing.grants.source.space")
              : row.base === "inherited"
              ? t("sharing.grants.source.inherited").replace("{space}", row.baseSpaceName ?? "")
              : null;
            if (fallback !== null) {
              sourceCell.append(el("div", { class: "settings-scope",
                "data-testid": "sharing-access-fallback" },
                t("sharing.grants.fallback").replace("{source}", fallback)));
            }
          } else if (row.base === "space") {
            sourceCell.append(el("span", { "data-testid": "sharing-access-source-space" },
              t("sharing.grants.source.space")));
          } else if (row.base === "inherited") {
            sourceCell.append(el("span", { "data-testid": "sharing-access-source-inherited" },
              t("sharing.grants.source.inherited").replace("{space}", row.baseSpaceName ?? "")));
          } else {
            sourceCell.append(el("span", { "data-testid": "sharing-access-source-none" }, "—"));
          }
          tr.append(sourceCell);

          // The actions cell: the three verbs on folder-override rows; the
          // space base points at the space's page (never deleted here).
          const actionCell = el("td", {});
          if (row.folderAccess !== undefined) {
            const working = settingAccess === row.subject;
            const rw = el("button", { type: "button", class: "settings-action",
              "data-testid": "sharing-access-rw",
              "data-i18n": "sharing.detail.grants.setRw" },
            working && accessTarget === "RW" ? t("sharing.detail.grants.set.submitting") : t("sharing.detail.grants.setRw"));
            rw.disabled = settingAccess !== null || clearingSubject !== null || row.folderAccess === "RW";
            rw.addEventListener("click", () => void setAccess(row.subject, "RW"));
            const ro = el("button", { type: "button", class: "settings-action",
              "data-testid": "sharing-access-ro",
              "data-i18n": "sharing.detail.grants.setRo" },
            working && accessTarget === "RO" ? t("sharing.detail.grants.set.submitting") : t("sharing.detail.grants.setRo"));
            ro.disabled = settingAccess !== null || clearingSubject !== null || row.folderAccess === "RO";
            ro.addEventListener("click", () => void setAccess(row.subject, "RO"));
            const clear = el("button", { type: "button", class: "settings-action settings-action-danger",
              "data-testid": "sharing-access-clear",
              "data-i18n": "sharing.detail.grants.clear" },
            clearingSubject === row.subject ? t("sharing.detail.grants.clearing") : t("sharing.detail.grants.clear"));
            clear.disabled = settingAccess !== null || clearingSubject !== null;
            clear.addEventListener("click", () => void clearOverride(row.subject));
            actionCell.append(rw, ro, clear);
          } else if (row.base === "space") {
            actionCell.append(el("span", { class: "settings-scope",
              "data-testid": "sharing-access-spacehint",
              "data-i18n": "sharing.grants.manageOnSpace" }, t("sharing.grants.manageOnSpace")));
          }
          tr.append(actionCell);
          tbody.append(tr);
        }
        table.append(tbody);
        section.append(table);
      }
    }

    // Add row (upsert): subjects are PICKED by name with a per-subject
    // RW | RO switch (naslo-0fohz — the folder override IS an access
    // axis); one setFolderGrant POST per picked subject. The space base
    // is NOT editable here.
    const form = el("form", { class: "settings-form", "data-testid": "sharing-grant-form" });
    const subjectLabel = el("span", { class: "settings-fieldlabel",
      "data-i18n": "sharing.detail.grants.set.subject" }, t("sharing.detail.grants.set.subject"));
    grantPicker.rerender();
    grantPicker.setSelected(grantSelection);
    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "sharing-grant-submit" },
    settingGrant ? t("sharing.detail.grants.set.submitting") : t("sharing.detail.grants.set.submit"));
    submit.disabled = settingGrant || grantSelection.length === 0;
    grantSubmitBtn = submit;
    form.append(subjectLabel, grantPicker.node, submit);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitGrant();
    });
    section.append(form);
    if (grantError !== null) section.append(errorBox("sharing-grant-error", grantError));
    root.append(section);
    // First paint of the picker rows (the mount-time load; the LIVE
    // refresh happens on every grants (re)load — see refreshGrantPicker).
    // Rows appear in place (no view re-render — the form's other inputs
    // are untouched). A refusal renders INSIDE the picker (an honest
    // error, never an empty list dressed up as fact) and auto-retries
    // only on the next user-triggered re-render — never a loop.
    if (!grantPicker.isLoaded() && !pickerFetchInFlight) {
      pickerFetchInFlight = true;
      grantPicker.load().then(() => {
        pickerFetchInFlight = false;
      }).catch((e: unknown) => {
        pickerFetchInFlight = false;
        grantPicker.node.append(errorBox("sharing-grant-picker-error", refuseOf(e)));
      });
    }
  }

  /** Loads BOTH lists of the matrix (the folder's overrides and the
   * space's base) in one go; the directory rides along best-effort. */
  /** The picker rows refresh on every grants (re)load — principals created
   * after the view mounted stay pickable without leaving the view; the
   * mount-time load is the first paint, not a frozen directory. A refusal
   * surfaces INSIDE the picker (an honest error; the stale rows stay). */
  function refreshGrantPicker(): void {
    grantPicker.load().catch((e: unknown) => {
      grantPicker.node.append(errorBox("sharing-grant-picker-error", refuseOf(e)));
    });
  }
  async function loadGrants(spaceUid: string, folderUid: string): Promise<void> {
    const mine = ++grantSeq;
    refreshGrantPicker();
    grantsLoading = true;
    try {
      const [res, folderRes, dir] = await Promise.all([
        listRootGrants(spaceUid),
        listFolderGrants(spaceUid, folderUid),
        // Best-effort: a directory refusal leaves the subject columns on
        // the raw wire subjects (never a guessed name).
        loadPrincipalDirectory().catch(() => null),
      ]);
      if (mine !== grantSeq) return;
      // Shape guard at the boundary (same discipline as storageView): a
      // 200 body without the promised arrays is wire drift — rendered as
      // the honest refusal, never crashed on.
      const shapeOk = typeof res === "object" && res !== null
        && Array.isArray(res.grants) && Array.isArray(res.inherited)
        && typeof folderRes === "object" && folderRes !== null
        && Array.isArray(folderRes.grants);
      if (!shapeOk) {
        grantsError = { code: "INTERNAL", message: "malformed grants payload" };
        return;
      }
      grants = res;
      folderGrants = folderRes.grants;
      directory = dir;
      grantsError = null;
    } catch (e) {
      if (mine !== grantSeq) return;
      grantsError = refuseOf(e);
    } finally {
      if (mine === grantSeq) {
        grantsLoading = false;
        render();
      }
    }
  }

  async function reloadGrants(spaceUid: string, folderUid: string): Promise<void> {
    const mine = ++grantSeq;
    refreshGrantPicker();
    try {
      const [res, folderRes, dir] = await Promise.all([
        listRootGrants(spaceUid),
        listFolderGrants(spaceUid, folderUid),
        loadPrincipalDirectory().catch(() => null),
      ]);
      if (mine !== grantSeq) return;
      // Shape guard at the boundary (same discipline as storageView): a
      // 200 body without the promised arrays is wire drift — rendered as
      // the honest refusal, never crashed on.
      const shapeOk = typeof res === "object" && res !== null
        && Array.isArray(res.grants) && Array.isArray(res.inherited)
        && typeof folderRes === "object" && folderRes !== null
        && Array.isArray(folderRes.grants);
      if (!shapeOk) {
        grantsError = { code: "INTERNAL", message: "malformed grants payload" };
        return;
      }
      grants = res;
      folderGrants = folderRes.grants;
      directory = dir;
      grantsError = null;
    } catch (e) {
      if (mine !== grantSeq) return;
      grantsError = refuseOf(e);
    } finally {
      if (mine === grantSeq) render();
    }
  }

  /** One setFolderGrant upsert per picked subject (sequential ordinary
   * writes; the first refusal stops the loop — the rows that landed stay
   * and the matrix re-read below shows exactly what the server holds). */
  async function submitGrant(): Promise<void> {
    const f = folder;
    if (f === null || settingGrant) return;
    const picks = grantPicker.getSelected();
    if (picks.length === 0) return;
    settingGrant = true;
    grantError = null;
    render();
    let refused: Refusal | null = null;
    for (const pick of picks) {
      try {
        await setFolderGrant(f.spaceUid, f.uid, {
          subject: pick.subject,
          access: pick.access ?? "RW",
        });
      } catch (e) {
        // Unknown principal (NOT_FOUND), unbound space (DEPENDENCY_BLOCKED)
        // — typed, verbatim, in place; the loop stops, no blind retry.
        refused = refuseOf(e);
        break;
      }
    }
    settingGrant = false;
    grantSelection = [];
    grantPicker.setSelected([]);
    if (refused === null) notify(t("sharing.detail.grants.set.saved"));
    else grantError = refused;
    // 写后必观察: the re-read is what the matrix renders — also after a
    // refusal (the earlier subjects of this submit may have landed).
    await reloadGrants(f.spaceUid, f.uid);
  }

  /** One row's override flip: setFolderGrant(folder, {subject, access}) —
   * the upsert's 201 row is the write's own read-back, the matrix
   * re-read is what renders next. */
  async function setAccess(subject: string, access: "RW" | "RO"): Promise<void> {
    const f = folder;
    if (f === null || settingAccess !== null || clearingSubject !== null) return;
    settingAccess = subject;
    accessTarget = access;
    grantError = null;
    render();
    try {
      await setFolderGrant(f.spaceUid, f.uid, { subject, access });
      settingAccess = null;
      notify(t("sharing.detail.grants.set.saved"));
    } catch (e) {
      settingAccess = null;
      grantError = refuseOf(e);
    }
    await reloadGrants(f.spaceUid, f.uid);
  }

  /** Clears the folder override: the subject falls back to the space
   * grant or inheritance beneath (or loses access when neither covers
   * it — the confirm says so before the verb). */
  async function clearOverride(subject: string): Promise<void> {
    const f = folder;
    if (f === null || clearingSubject !== null || settingAccess !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("sharing.detail.grants.clear.confirm"),
    });
    if (!ok) return;
    clearingSubject = subject;
    grantError = null;
    render();
    try {
      await clearFolderGrant(f.spaceUid, f.uid, subject);
      clearingSubject = null;
      notify(t("sharing.detail.grants.cleared"));
    } catch (e) {
      clearingSubject = null;
      // A missing row is a typed NOT_FOUND: this window's matrix was
      // stale — verbatim, and the re-read refreshes it. Never a silent
      // success.
      grantError = refuseOf(e);
    }
    await reloadGrants(f.spaceUid, f.uid);
  }

    async function stopSharing(): Promise<void> {
    const f = folder;
    if (f === null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("sharing.detail.delete.confirm"),
    });
    if (!ok) return;
    try {
      await deleteRootFolder(f.spaceUid, f.uid, f.entityVersion);
      notify(t("sharing.detail.deleted"));
      view = { kind: "list" };
      folder = null;
      conflictPanel = null;
      render();
      void loadFolders();
    } catch (e) {
      if (isApiError(e) && e.code === "RESOURCE_VERSION_CONFLICT") {
        // §4.3: refuse the old submit → show verbatim → re-read the current
        // state (B) → three columns. Never blind-retry.
        conflictPanel = {
          attemptedVersion: f.entityVersion,
          refusal: { code: e.code, message: e.wire.message },
          current: null,
          change: t("sharing.detail.delete"),
        };
        render();
        // The re-read fills the panel's B column (current status+version).
        await loadDetail(f.uid);
      } else {
        detailError = refuseOf(e);
        render();
      }
    }
  }

  /* --- data ----------------------------------------------------------------- */
  async function loadFolders(): Promise<void> {
    const mine = ++seq;
    loading = true;
    try {
      const res = await listSharingFolders();
      if (mine !== seq) return;
      folders = res.folders;
      listError = null;
    } catch (e) {
      if (mine !== seq) return;
      listError = refuseOf(e);
    } finally {
      if (mine === seq) {
        loading = false;
        // A late list refresh must not wipe a form the user is filling
        // (the import view owns uncontrolled inputs); the refreshed data
        // renders when the user returns to the list.
        if (view.kind === "list") render();
      }
    }
  }

  async function loadDetail(uid: string): Promise<void> {
    const mine = ++seq;
    try {
      const [f, b, c] = await Promise.all([
        getSharingFolder(uid),
        listSharingBindings(uid),
        listSharingConflicts(uid),
      ]);
      if (mine !== seq) return;
      folder = f;
      bindings = b.bindings;
      warnings = c.warnings;
      detailError = null;
      // naslo-g30og: the access matrix rides WITH the detail open — same
      // decision as storageView/coreStorageView. Its sync prefix sets
      // grantsLoading before the finally-render, so the first paint of the
      // matrix is a skeleton, never a stray Load button.
      void loadGrants(f.spaceUid, f.uid);
      // A pending conflict panel gets its B column filled from the re-read:
      // the server's current answer replaces what this window thought.
      if (conflictPanel !== null) conflictPanel = { ...conflictPanel, current: f };
    } catch (e) {
      if (mine !== seq) return;
      detailError = refuseOf(e);
    } finally {
      if (mine === seq) {
        attaching = false;
        render();
      }
    }
  }

  render();
  void loadFolders();
  // naslo-mu545: the protocol options load once per view mount from the
  // registered file-sharing backends (deduplicated to protocol tokens),
  // alongside the space-name map behind the Space column/row. Both are
  // display conveniences over registry/list facts — a refusal leaves uids
  // verbatim and the binding form on its honest empty state, never a
  // guessed name or an invented protocol.
  void listSharingInstances().then((res) => {
    protocolOptions = protocolOptionsOf(res.instances);
    render();
  }).catch(() => {
    protocolOptions = [];
    render();
  });
  void listSpaces().then((res) => {
    spaceNames = new Map(res.spaces.map((sp) => [sp.uid, sp.name]));
    render();
  }).catch(() => {
    spaceNames = null;
  });
}

/** Frozen-vocabulary status labels (qna/07 §I.3 via naslo-a7xx; the
 * sharing leg lands with naslo-7m82 ③): the sharingAdmin folder.status /
 * binding.status words map to the catalog label; a word OUTSIDE the
 * vocabulary renders verbatim (never masked, never invented). The raw
 * wire word always stays on the row's data-status attribute. */
const FOLDER_STATUS_KEYS: Record<string, CatalogKey> = {
  Active: "labels.folderState.Active",
  Deleted: "labels.folderState.Deleted",
};
const BINDING_STATUS_KEYS: Record<string, CatalogKey> = {
  Enabled: "labels.bindingState.Enabled",
  Disabled: "labels.bindingState.Disabled",
};

function statusLabel(word: string, keys: Record<string, CatalogKey>): string {
  const key = keys[word];
  return key === undefined ? word : t(key);
}

/** A row labeled by a raw wire field name (not a catalog key). */
function rawFactRow(label: string, value: string): HTMLElement {
  const row = el("div", { class: "settings-field" });
  row.append(
    el("span", { class: "settings-fieldlabel settings-mono" }, label),
    el("span", { class: "settings-mono" }, value),
  );
  return row;
}
