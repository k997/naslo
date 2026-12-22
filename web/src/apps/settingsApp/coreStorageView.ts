/*
 * Core Settings — Storage view (naslo-e5td): the Core roots face over the
 * AUTHORITATIVE Core plane (api/roots.ts — internal/api/roots.go +
 * internal/api/folders.go; those Go files are the single source of truth,
 * wire-pinned in api/roots.test.ts).
 *
 * Role since 统一设置宿主 (naslo-occ4i): the fallback FACE of the unified
 * Settings host's storage tab. The manager chunk's storage contribution
 * replaces this face by plain registration wherever that chunk is live;
 * here — on a Core-only deployment, before the chunk lands, or after an
 * unavailable/failed load — the Core face keeps the storage entry usable,
 * because the Core plane itself is fully wired and served natively in
 * every deployment shape (arch §13「仅 Core 亦是完整有效部署形态」). Historically
 * (pre-unification) this view WAS the Core-only deployment's only storage
 * entry, capability-gated to render only when no manager was installed, so a
 * Core+Manager deployment never carries a duplicate storage entry (the
 * manager host owns the full storage plane there — a second entry is a
 * defect, the ticket's acceptance says so).
 *
 * Scope — exactly what the Core face can do honestly:
 *   - register an existing host directory (name + path) as a directory
 *     resource (POST /api/v1/roots; the write-before observation is
 *     server-side — NOT_FOUND / SCHEMA_INVALID / ALREADY_EXISTS are the
 *     honest answers, rendered verbatim);
 *   - the registered roots list (name / path / status);
 *   - per-root shared folders: create with the product bits (readOnly +
 *     the two INDEPENDENT hidden dimensions, naslo-e55), full-replacement
 *     update and delete — both If-Match gated on the READ entityVersion
 *     (a stale submit is a typed RESOURCE_VERSION_CONFLICT: the refusal
 *     renders verbatim, the §4.3 three-column panel shows the server's
 *     current answer, and there is never a blind retry);
 *   - per-root storage grants: list + inherited-source annotation, grant
 *     (upsert, {subject} in the body) and revoke — full RW only, no
 *     access axis (§6.1).
 *
 * Honest absence: SMB/NFS protocol bindings are IMPOSSIBLE without the
 * Manager protocol plane — where the manager plane's sharing view would
 * render bindings, this view renders a scope note naming the absence. No
 * dead control, no disguised failure.
 *
 * Patterns (the established settings-view shapes): vanilla TS over el();
 * typed refusals render verbatim through refuseOf/errorBox; seq guards
 * drop in-flight answers of stale views; in-progress form typing is
 * snapshotted before a re-render detaches the inputs (sharingView
 * DetailFormState convention); data-testids use the core-storage-* prefix
 * (storage-* is the manager plane's, taken); copy comes from the catalogs
 * via t() — product data (names, paths, subjects, refusals) renders
 * verbatim.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  listRoots,
  registerRoot,
  listRootFolders,
  createRootFolder,
  updateRootFolder,
  deleteRootFolder,
  listRootGrants,
  grantRoot,
  revokeRoot,
  type Folder,
  type Root,
  type RootGrant,
  type RootGrantInheritance,
} from "../../api/roots.ts";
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
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { storageAvailabilityLabel, storageManagementLabel } from "../storageLabels.ts";

/** One §4.3 three-column conflict record after a refused If-Match write
 * (update OR delete): the folder this window attempted, the entityVersion
 * it attempted with, the verbatim refusal, the server's current answer
 * for that folder (filled by the re-read; null while loading or once the
 * folder left the ACTIVE list), and what the refused submit tried to
 * change (the C column's body — evidence, rendered verbatim). */
interface FolderConflict {
  folderUid: string;
  attemptedVersion: number;
  refusal: Refusal;
  current: Folder | null;
  change: string;
}

/** In-progress form typing, snapshotted by render() BEFORE
 * replaceChildren detaches the inputs (a re-render happens on every
 * submit / refusal / parallel section refresh / locale flip). null fields
 * = nothing to preserve (the defaults apply). The sharingView
 * DetailFormState convention, one state bag for this view's four forms. */
interface FormState {
  registerName: string | null;
  registerPath: string | null;
  createName: string | null;
  createPath: string | null;
  createReadOnly: boolean | null;
  createProtocolHidden: boolean | null;
  createUiHidden: boolean | null;
  editName: string | null;
  editPath: string | null;
  editReadOnly: boolean | null;
  editProtocolHidden: boolean | null;
  editUiHidden: boolean | null;
}

/** Renders the Core storage view into `root` (called fresh on every tab
 * switch and locale change; the caller owns the node). */
export function renderCoreStorageView(root: HTMLElement): void {
  /* --- roots list ------------------------------------------------------ */
  let roots: Root[] = [];
  let listError: Refusal | null = null;
  let listLoading = false;
  let listSeq = 0;
  /** The selected root uid (null = the list view). */
  let selected: string | null = null;

  /* --- register panel (POST /api/v1/roots) ------------------------------ */
  let registerOpen = false;
  let registerBusy = false;
  let registerError: Refusal | null = null;

  /* --- folders ---------------------------------------------------------- */
  let folders: Folder[] | null = null;
  let foldersError: Refusal | null = null;
  let folderSeq = 0;
  let createOpen = false;
  let createBusy = false;
  let createError: Refusal | null = null;
  /** The folder uid whose inline update form is open (null = none). */
  let editing: string | null = null;
  let updateBusy = false;
  let updateError: Refusal | null = null;
  /** The folder uid whose delete is in flight (null = idle). */
  let deleting: string | null = null;
  let deleteError: Refusal | null = null;
  let conflict: FolderConflict | null = null;

  /* --- storage grants ---------------------------------------------------- */
  // Lazy: null = not loaded yet, the load button owns the first fetch (an
  // unacted refusal never renders on mount — the storageView discipline).
  let grants: { grants: RootGrant[]; inherited: RootGrantInheritance[] } | null = null;
  let grantsLoading = false;
  let grantsError: Refusal | null = null;
  let settingGrant = false;
  let grantError: Refusal | null = null;
  let removingSubject: string | null = null;
  let grantSeq = 0;
  // naslo-0jxys uid internalization: subjects are picked by name (the
  // principal picker — ONE instance per view mount, its node re-attaches
  // across re-renders); uids stay internal values. The directory is the
  // best-effort uid→name map behind the subject columns (unresolved
  // subjects render verbatim).
  let grantSelection: string[] = [];
  let grantSubmitBtn: HTMLButtonElement | null = null;
  let pickerFetchInFlight = false;
  const grantPicker = createPrincipalPicker({ prefix: "core-storage-grant" });
  grantPicker.onChange(() => {
    grantSelection = grantPicker.getSelected().map((p) => p.subject);
    if (grantSubmitBtn !== null) {
      grantSubmitBtn.disabled = settingGrant || removingSubject !== null || grantSelection.length === 0;
    }
  });
  let directory: PrincipalDirectory | null = null;

  let formState: FormState | null = null;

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

  function snapshotForms(): FormState {
    return {
      registerName: prevValue("core-storage-register-name"),
      registerPath: prevValue("core-storage-register-path"),
      createName: prevValue("core-storage-folder-create-name"),
      createPath: prevValue("core-storage-folder-create-path"),
      createReadOnly: prevChecked("core-storage-folder-create-readonly"),
      createProtocolHidden: prevChecked("core-storage-folder-create-protocol-hidden"),
      createUiHidden: prevChecked("core-storage-folder-create-ui-hidden"),
      editName: prevValue("core-storage-folder-update-name"),
      editPath: prevValue("core-storage-folder-update-path"),
      editReadOnly: prevChecked("core-storage-folder-update-readonly"),
      editProtocolHidden: prevChecked("core-storage-folder-update-protocol-hidden"),
      editUiHidden: prevChecked("core-storage-folder-update-ui-hidden"),
    };
  }

  function render(): void {
    formState = snapshotForms();
    root.replaceChildren();
    if (selected !== null) renderDetail(selected);
    else renderList();
  }

  /* --- roots list -------------------------------------------------------- */
  function renderList(): void {
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "core-storage-reload", "data-i18n": "coreStorage.reload" },
    t("coreStorage.reload"));
    reload.addEventListener("click", () => void loadRoots());
    const registerToggle = el("button", { type: "button",
      class: "settings-action settings-action-primary",
      "data-testid": "core-storage-register", "data-i18n": "storage.register.open" },
    t("storage.register.open"));
    registerToggle.addEventListener("click", () => {
      registerOpen = !registerOpen;
      registerError = null;
      render();
    });
    root.append(pageHeader("coreStorage.title", {
      descriptionKey: "coreStorage.scope",
      actions: [reload, registerToggle],
      testid: "core-storage-header",
    }));

    if (listError !== null) root.append(errorBox("core-storage-error", listError, { retry: () => void loadRoots() }));

    // First load renders a skeleton — the empty word stays an observation.
    if (listLoading && roots.length === 0 && listError === null) {
      root.append(skeleton("core-storage-loading", { rows: 3 }));
      return;
    }

    if (roots.length === 0 && listError === null && !listLoading) {
      root.append(el("p", { class: "settings-empty", "data-testid": "core-storage-empty" },
        t("coreStorage.empty")));
    } else if (roots.length > 0) {
      const table = el("table", { class: "settings-table", "data-testid": "core-storage-list" });
      const thead = el("thead");
      const headRow = el("tr");
      for (const key of ["coreStorage.col.name", "coreStorage.col.path", "coreStorage.col.status"] as const) {
        headRow.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(headRow);
      table.append(thead);
      const tbody = el("tbody");
      for (const r of roots) {
        const row = el("tr", { class: "settings-row", "data-testid": "core-storage-row",
          "data-root-uid": r.uid });
        row.append(
          el("td", { class: "settings-name" }, r.name),
          el("td", { class: "settings-mono" }, r.path),
          el("td", { class: "settings-space-management", "data-status": r.status },
            storageManagementLabel(r.status)),
        );
        row.addEventListener("click", () => {
          selected = r.uid;
          openDetailState();
          render();
          void loadFolders(r.uid);
          // naslo-g30og: the authorization list rides WITH the detail open
          // (same decision as storageView) — no second click to see who
          // can access.
          void loadGrants(r.uid);
        });
        tbody.append(row);
      }
      table.append(tbody);
      root.append(table);
    }

    renderRegisterPanel();
  }

  /** Resets the detail-plane state when a root is (re)opened — every
   * family starts unloaded and unrefused, like openDetail in sharingView. */
  function openDetailState(): void {
    folders = null;
    foldersError = null;
    createOpen = false;
    createError = null;
    editing = null;
    updateError = null;
    deleteError = null;
    conflict = null;
    grants = null;
    grantsError = null;
    grantError = null;
  }

  /* --- register an existing host directory ------------------------------- */
  /** The registration panel: name + host path over POST /api/v1/roots.
   * The server observes the directory before writing (absolute, exists,
   * is a directory) and refuses duplicates with ALREADY_EXISTS — both
   * render verbatim. On success the roots list re-reads (写后必观察: the
   * answer is the registered root, the list is the fact that it is
   * addressable). */
  function renderRegisterPanel(): void {
    if (!registerOpen) return;
    const section = el("div", { class: "settings-subsection",
      "data-testid": "core-storage-register-panel" });
    section.append(el("h3", { "data-i18n": "storage.register.title" }, t("storage.register.title")));
    section.append(el("p", { class: "settings-scope", "data-i18n": "storage.register.scope" },
      t("storage.register.scope")));

    const close = el("button", { type: "button", class: "settings-action",
      "data-testid": "core-storage-register-close", "data-i18n": "storage.register.close" },
    t("storage.register.close"));
    close.addEventListener("click", () => {
      registerOpen = false;
      registerError = null;
      render();
    });
    section.append(close);

    const form = el("form", { class: "settings-form", "data-testid": "core-storage-register-form" });
    const name = el("input", { type: "text", class: "settings-input",
      "data-testid": "core-storage-register-name",
      placeholder: t("storage.register.name.placeholder"), autocomplete: "off" });
    name.setAttribute("aria-label", t("storage.register.name"));
    name.value = formState?.registerName ?? "";
    const path = el("input", { type: "text", class: "settings-input",
      "data-testid": "core-storage-register-path",
      placeholder: t("storage.register.path.placeholder"), autocomplete: "off" });
    path.setAttribute("aria-label", t("storage.register.path"));
    path.value = formState?.registerPath ?? "";
    const submit = el("button", { type: "submit",
      class: "settings-action settings-action-primary",
      "data-testid": "core-storage-register-submit" },
    registerBusy ? t("storage.register.submitting") : t("storage.register.submit"));
    submit.disabled = registerBusy;
    form.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "storage.register.name" },
        t("storage.register.name")),
      name,
      el("span", { class: "settings-fieldlabel", "data-i18n": "storage.register.path" },
        t("storage.register.path")),
      path,
      submit,
    );
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitRegister(name.value.trim(), path.value.trim());
    });
    section.append(form);
    if (registerError !== null) section.append(errorBox("core-storage-register-error", registerError));
    root.append(section);
  }

  async function submitRegister(name: string, path: string): Promise<void> {
    if (registerBusy || name === "" || path === "") return;
    registerBusy = true;
    registerError = null;
    render();
    try {
      const registered = await registerRoot({ name, path });
      registerBusy = false;
      registerOpen = false;
      notify(t("storage.register.done").replace("{name}", registered.name));
      // 写后必观察: the registered root is the answer; the list re-read is
      // what proves it is addressable.
      await loadRoots();
    } catch (e) {
      registerBusy = false;
      // NOT_FOUND (the directory does not resolve on this host) /
      // SCHEMA_INVALID (relative path, not a directory) / ALREADY_EXISTS
      // (same path or same directory identity) — typed, verbatim, in place.
      registerError = refuseOf(e);
      render();
    }
  }

  /* --- root detail --------------------------------------------------------- */
  function renderDetail(uid: string): void {
    const back = el("button", { type: "button", class: "settings-action",
      "data-testid": "core-storage-back", "data-i18n": "settings.common.back" },
    t("settings.common.back"));
    back.addEventListener("click", () => {
      selected = null;
      render();
      void loadRoots();
    });
    root.append(back);

    const r = roots.find((entry) => entry.uid === uid);
    if (r === undefined) {
      // The row left the list under us (another actor deregistered): an
      // honest absence, back to the re-read list.
      root.append(el("p", { class: "settings-empty", "data-testid": "core-storage-detail-missing" },
        t("coreStorage.detail.missing")));
      return;
    }
    root.append(
      el("h3", { class: "settings-detailtitle", "data-testid": "core-storage-detail-name" }, r.name),
      fieldRow("storage.detail.uid", r.uid),
      fieldRow("coreStorage.detail.path", r.path),
      fieldRow("coreStorage.detail.provider", r.provider),
      fieldRow("coreStorage.detail.status", storageManagementLabel(r.status)),
      fieldRow("storage.detail.availability", storageAvailabilityLabel(r.availability)),
    );

    renderFolders(uid);
    renderBindingsScope();
    renderGrants(uid);
  }

  /** Where the manager plane's sharing view renders protocol bindings,
   * this view renders the honest absence: SMB/NFS bindings need the
   * Manager protocol plane, which a Core-only deployment does not have.
   * Absent, never a dead control. */
  function renderBindingsScope(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "core-storage-bindings" });
    section.append(el("h4", { "data-i18n": "sharing.detail.bindings" },
      t("sharing.detail.bindings")));
    section.append(el("p", { class: "settings-scope",
      "data-testid": "core-storage-bindings-scope", "data-i18n": "coreStorage.folders.bindings.scope" },
    t("coreStorage.folders.bindings.scope")));
    root.append(section);
  }

  /* --- shared folders ------------------------------------------------------- */
  function renderFolders(uid: string): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "core-storage-folders" });
    section.append(el("h4", { "data-i18n": "coreStorage.folders.title" }, t("coreStorage.folders.title")));

    if (foldersError !== null) {
      section.append(errorBox("core-storage-folders-error", foldersError));
    } else if (folders === null) {
      section.append(skeleton("core-storage-folders-loading", { rows: 3 }));
    } else {
      if (conflict !== null) section.append(renderConflictPanel());
      if (folders.length === 0) {
        section.append(el("p", { class: "settings-empty", "data-testid": "core-storage-folders-empty" },
          t("coreStorage.folders.empty")));
      } else {
        const table = el("table", { class: "settings-table", "data-testid": "core-storage-folders-list" });
        const thead = el("thead");
        const headRow = el("tr");
        for (const key of ["coreStorage.col.name", "coreStorage.col.path",
          "coreStorage.folders.col.readOnly", "coreStorage.folders.col.protocolHidden",
          "coreStorage.folders.col.uiHidden"] as const) {
          headRow.append(el("th", { "data-i18n": key }, t(key)));
        }
        headRow.append(el("th", {}));
        thead.append(headRow);
        table.append(thead);
        const tbody = el("tbody");
        for (const f of folders) {
          const row = el("tr", { class: "settings-row", "data-testid": "core-storage-folder-row",
            "data-folder-uid": f.uid, "data-entity-version": String(f.entityVersion) });
          row.append(
            el("td", { class: "settings-name" }, f.name),
            el("td", { class: "settings-mono" }, f.path),
            el("td", { class: "settings-mono" }, String(f.readOnly)),
            el("td", { class: "settings-mono" }, String(f.protocolHidden)),
            el("td", { class: "settings-mono" }, String(f.uiHidden)),
          );
          const actionCell = el("td", {});
          const edit = el("button", { type: "button", class: "settings-action",
            "data-testid": "core-storage-folder-edit", "data-i18n": "coreStorage.folders.edit" },
          editing === f.uid ? t("coreStorage.folders.update.close") : t("coreStorage.folders.edit"));
          edit.disabled = updateBusy || deleting !== null;
          edit.addEventListener("click", () => {
            editing = editing === f.uid ? null : f.uid;
            updateError = null;
            conflict = null;
            render();
          });
          const del = el("button", { type: "button", class: "settings-action settings-action-danger",
            "data-testid": "core-storage-folder-delete" },
          deleting === f.uid ? t("coreStorage.folders.deleting") : t("coreStorage.folders.delete"));
          del.disabled = deleting !== null || updateBusy;
          del.addEventListener("click", () => void submitDeleteFolder(uid, f));
          actionCell.append(edit, del);
          row.append(actionCell);
          tbody.append(row);
          if (editing === f.uid) tbody.append(renderUpdateFormRow(uid, f));
        }
        table.append(tbody);
        section.append(table);
      }
      if (deleteError !== null) section.append(errorBox("core-storage-folder-delete-error", deleteError));
    }

    const createToggle = el("button", { type: "button", class: "settings-action",
      "data-testid": "core-storage-folder-create", "data-i18n": "coreStorage.folders.create.open" },
    t("coreStorage.folders.create.open"));
    createToggle.addEventListener("click", () => {
      createOpen = !createOpen;
      createError = null;
      render();
    });
    section.append(createToggle);
    if (createOpen) section.append(renderCreateForm(uid));

    root.append(section);
  }

  /** The create panel: name + path + the product bits (readOnly and the
   * two INDEPENDENT hidden dimensions — naslo-e55). The submit carries
   * exactly what the form holds; the domain re-checks every bit. */
  function renderCreateForm(uid: string): HTMLElement {
    const wrap = el("div", { class: "settings-subsection",
      "data-testid": "core-storage-folder-create-panel" });
    wrap.append(el("h3", { "data-i18n": "coreStorage.folders.create.title" },
      t("coreStorage.folders.create.title")));
    const name = el("input", { type: "text", "data-testid": "core-storage-folder-create-name",
      placeholder: t("coreStorage.folders.create.name.placeholder"), autocomplete: "off" });
    name.setAttribute("aria-label", t("coreStorage.folders.create.name"));
    name.value = formState?.createName ?? "";
    const path = el("input", { type: "text", "data-testid": "core-storage-folder-create-path",
      placeholder: t("coreStorage.folders.create.path.placeholder"), autocomplete: "off" });
    path.setAttribute("aria-label", t("coreStorage.folders.create.path"));
    path.value = formState?.createPath ?? "";
    const readOnly = bitCheckbox("core-storage-folder-create-readonly",
      "coreStorage.folders.create.readOnly", formState?.createReadOnly ?? false);
    const protocolHidden = bitCheckbox("core-storage-folder-create-protocol-hidden",
      "coreStorage.folders.create.protocolHidden", formState?.createProtocolHidden ?? false);
    const uiHidden = bitCheckbox("core-storage-folder-create-ui-hidden",
      "coreStorage.folders.create.uiHidden", formState?.createUiHidden ?? false);
    const submit = el("button", { type: "submit",
      class: "settings-action settings-action-primary",
      "data-testid": "core-storage-folder-create-submit" },
    createBusy ? t("coreStorage.folders.create.submitting") : t("coreStorage.folders.create.submit"));
    submit.disabled = createBusy;
    const form = el("form", { class: "settings-form", "data-testid": "core-storage-folder-create-form" });
    form.append(
      el("label", { class: "settings-label" }, t("coreStorage.folders.create.name")), name,
      el("label", { class: "settings-label" }, t("coreStorage.folders.create.path")), path,
      readOnly.label, protocolHidden.label, uiHidden.label, submit,
    );
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitCreateFolder(uid, name.value.trim(), path.value.trim(),
        readOnly.box.checked, protocolHidden.box.checked, uiHidden.box.checked);
    });
    wrap.append(form);
    if (createError !== null) wrap.append(errorBox("core-storage-folder-create-error", createError));
    return wrap;
  }

  /** The inline update row (full replacement — the wire has NO partial
   * shape; omitted booleans mean false): name, path and the three bits,
   * prefilled from the READ row, If-Match carries its entityVersion. */
  function renderUpdateFormRow(uid: string, f: Folder): HTMLElement {
    const row = el("tr", { class: "settings-row", "data-testid": "core-storage-folder-update-row",
      "data-folder-uid": f.uid });
    const cell = el("td", { colspan: "6" });
    const form = el("form", { class: "settings-form", "data-testid": "core-storage-folder-update-form" });
    const name = el("input", { type: "text", "data-testid": "core-storage-folder-update-name",
      autocomplete: "off" });
    name.setAttribute("aria-label", t("coreStorage.folders.update.name"));
    name.value = formState?.editName ?? f.name;
    const path = el("input", { type: "text", "data-testid": "core-storage-folder-update-path",
      autocomplete: "off" });
    path.setAttribute("aria-label", t("coreStorage.folders.update.path"));
    path.value = formState?.editPath ?? f.path;
    const readOnly = bitCheckbox("core-storage-folder-update-readonly",
      "coreStorage.folders.update.readOnly", formState?.editReadOnly ?? f.readOnly);
    const protocolHidden = bitCheckbox("core-storage-folder-update-protocol-hidden",
      "coreStorage.folders.update.protocolHidden", formState?.editProtocolHidden ?? f.protocolHidden);
    const uiHidden = bitCheckbox("core-storage-folder-update-ui-hidden",
      "coreStorage.folders.update.uiHidden", formState?.editUiHidden ?? f.uiHidden);
    const submit = el("button", { type: "submit",
      class: "settings-action settings-action-primary",
      "data-testid": "core-storage-folder-update-submit" },
    updateBusy ? t("coreStorage.folders.update.submitting") : t("coreStorage.folders.update.submit"));
    submit.disabled = updateBusy;
    const cancel = el("button", { type: "button", class: "settings-action",
      "data-testid": "core-storage-folder-update-cancel", "data-i18n": "confirm.cancel" },
    t("confirm.cancel"));
    cancel.addEventListener("click", () => {
      editing = null;
      updateError = null;
      render();
    });
    const actions = el("div", { class: "settings-formactions" });
    actions.append(cancel, submit);
    form.append(
      el("label", { class: "settings-label" }, t("coreStorage.folders.update.name")), name,
      el("label", { class: "settings-label" }, t("coreStorage.folders.update.path")), path,
      readOnly.label, protocolHidden.label, uiHidden.label, actions,
    );
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitUpdateFolder(uid, f, name.value.trim(), path.value.trim(),
        readOnly.box.checked, protocolHidden.box.checked, uiHidden.box.checked);
    });
    cell.append(form);
    if (updateError !== null) cell.append(errorBox("core-storage-folder-update-error", updateError));
    row.append(cell);
    return row;
  }

  /** One checkbox + its labeled row (the product bits share one shape on
   * the create and update forms). */
  function bitCheckbox(testid: string, labelKey: CatalogKey, checked: boolean): {
    box: HTMLInputElement;
    label: HTMLElement;
  } {
    const box = el("input", { type: "checkbox", "data-testid": testid }) as HTMLInputElement;
    box.checked = checked;
    box.setAttribute("aria-label", t(labelKey));
    const label = el("label", { class: "settings-label settings-check", "data-i18n": labelKey },
      t(labelKey));
    label.append(box);
    return { box, label };
  }

  /** §4.3 three-column panel after a refused If-Match write: A (the
   * version this window attempted) / B (the server's current answer) /
   * C (the refused change). Never a blind retry. */
  function renderConflictPanel(): HTMLElement {
    const cp = conflict;
    if (cp === null) return el("div", {});
    const panel = el("div", { class: "settings-drift", "data-testid": "core-storage-folder-conflict" });
    panel.append(el("h4", { "data-i18n": "storage.drift.title" }, t("storage.drift.title")));
    panel.append(errorBox("core-storage-folder-conflict-error", cp.refusal));
    const cols = el("div", { class: "settings-driftcols" });
    const col = (testid: string, heading: string, body: string): HTMLElement => {
      const c = el("div", { class: "settings-driftcol", "data-testid": `core-storage-folder-conflict-col-${testid}` });
      c.append(
        el("div", { class: "settings-driftcolhead" }, heading),
        el("div", { class: "settings-mono" }, body),
      );
      return c;
    };
    cols.append(
      col("original", t("storage.drift.col.original"), `${t("labels.versionWord")} ${cp.attemptedVersion}`),
      col("current", t("storage.drift.col.current"),
        cp.current === null
          ? t("coreStorage.folders.conflict.gone")
          : `${cp.current.path} · ${t("labels.versionWord")} ${cp.current.entityVersion}`),
      col("change", t("storage.drift.col.change"), cp.change),
    );
    panel.append(cols);
    if (cp.current !== null) {
      panel.append(el("p", { class: "settings-scope",
        "data-testid": "core-storage-folder-conflict-resolved",
        "data-i18n": "sharing.conflict.resolvedByOther" }, t("sharing.conflict.resolvedByOther")));
    }
    return panel;
  }

  async function submitCreateFolder(
    uid: string,
    name: string,
    path: string,
    readOnly: boolean,
    protocolHidden: boolean,
    uiHidden: boolean,
  ): Promise<void> {
    if (createBusy || name === "" || path === "") return;
    createBusy = true;
    createError = null;
    render();
    try {
      const created = await createRootFolder(uid, { name, path, readOnly, protocolHidden, uiHidden });
      createBusy = false;
      createOpen = false;
      notify(t("coreStorage.folders.create.done").replace("{name}", created.name));
      // 写后必观察: the answer is the persisted row; the list re-read is
      // what the table renders.
      await loadFolders(uid);
    } catch (e) {
      createBusy = false;
      // Typed admission refusal (NOT_FOUND space / DEPENDENCY_BLOCKED
      // overlap / ALREADY_EXISTS name / SCHEMA_INVALID shape) verbatim;
      // non-HTTP failures collapse to the stable INTERNAL shape.
      createError = refuseOf(e);
      render();
    }
  }

  async function submitUpdateFolder(
    uid: string,
    folder: Folder,
    name: string,
    path: string,
    readOnly: boolean,
    protocolHidden: boolean,
    uiHidden: boolean,
  ): Promise<void> {
    if (updateBusy || name === "" || path === "") return;
    updateBusy = true;
    updateError = null;
    render();
    try {
      await updateRootFolder(uid, folder.uid,
        { name, path, readOnly, protocolHidden, uiHidden }, folder.entityVersion);
      updateBusy = false;
      editing = null;
      notify(t("coreStorage.folders.update.done").replace("{name}", name));
      await loadFolders(uid);
    } catch (e) {
      updateBusy = false;
      if (isApiError(e) && e.code === "RESOURCE_VERSION_CONFLICT") {
        // §4.3: refuse the old submit → show verbatim → re-read the current
        // state (B) → three columns. Never blind-retry.
        conflict = {
          folderUid: folder.uid,
          attemptedVersion: folder.entityVersion,
          refusal: { code: e.code, message: e.wire.message },
          current: null,
          change: `${name} · ${path}`,
        };
        editing = null;
        render();
        await loadFolders(uid);
      } else {
        updateError = refuseOf(e);
        render();
      }
    }
  }

  async function submitDeleteFolder(uid: string, folder: Folder): Promise<void> {
    if (deleting !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("coreStorage.folders.delete.confirm"),
    });
    if (!ok) return;
    deleting = folder.uid;
    deleteError = null;
    render();
    try {
      await deleteRootFolder(uid, folder.uid, folder.entityVersion);
      deleting = null;
      editing = null;
      notify(t("coreStorage.folders.delete.done"));
      await loadFolders(uid);
    } catch (e) {
      deleting = null;
      if (isApiError(e) && e.code === "RESOURCE_VERSION_CONFLICT") {
        // Same §4.3 discipline as the update leg; the C column names the
        // refused verb (the delete itself).
        conflict = {
          folderUid: folder.uid,
          attemptedVersion: folder.entityVersion,
          refusal: { code: e.code, message: e.wire.message },
          current: null,
          change: t("coreStorage.folders.delete"),
        };
        render();
        await loadFolders(uid);
      } else {
        deleteError = refuseOf(e);
        render();
      }
    }
  }

  async function loadFolders(uid: string): Promise<void> {
    const mine = ++folderSeq;
    try {
      const res = await listRootFolders(uid);
      if (mine !== folderSeq) return;
      folders = res.folders;
      foldersError = null;
      // A pending conflict panel gets its B column filled from the re-read:
      // the server's current answer replaces what this window thought (the
      // Core face lists ACTIVE folders only — a folder stopped by another
      // actor simply leaves the list, which the panel states honestly).
      if (conflict !== null) {
        const current = res.folders.find((f) => f.uid === conflict?.folderUid) ?? null;
        conflict = { ...conflict, current };
      }
    } catch (e) {
      if (mine !== folderSeq) return;
      foldersError = refuseOf(e);
    } finally {
      if (mine === folderSeq) render();
    }
  }

  /* --- storage authorizations ------------------------------------------------- */
  /** Per-subject full-RW rows + inherited-source annotation (§6.1 权限界
   * 面形状). Lazy: the load button owns the fetch (an unacted refusal
   * never renders on mount). Subjects render by NAME (naslo-0jxys uid
   * internalization — the raw subject stays on the row's data-subject;
   * an unresolvable subject renders verbatim, never a guessed name). */
  function subjectDisplay(subject: string): string {
    return directory?.displayName(subject) ?? subject;
  }

  function renderGrants(uid: string): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "core-storage-grants" });
    section.append(el("h4", { "data-i18n": "storage.grants.title" }, t("storage.grants.title")));

    if (grantsError !== null) section.append(errorBox("core-storage-grants-error", grantsError));

    if (grants === null) {
      if (grantsLoading) {
        section.append(skeleton("core-storage-grants-loading", { rows: 2 }));
      } else {
        // Auto-load covers the normal open; the verb stays as the retry
        // after a refused read (the refusal renders above, in place).
        const load = el("button", { type: "button", class: "settings-action",
          "data-testid": "core-storage-grants-load" },
        t("storage.grants.load"));
        load.addEventListener("click", () => void loadGrants(uid));
        section.append(load);
      }
    } else if (grants.grants.length === 0) {
      section.append(el("p", { class: "settings-empty", "data-testid": "core-storage-grants-empty",
        "data-i18n": "storage.grants.empty" }, t("storage.grants.empty")));
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "core-storage-grants-list" });
      const thead = el("thead");
      const hr = el("tr");
      for (const key of ["storage.grants.col.subject", "storage.grants.col.updated"] as const) {
        hr.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(hr);
      table.append(thead);
      const tbody = el("tbody");
      for (const g of grants.grants) {
        const row = el("tr", { class: "settings-row", "data-testid": "core-storage-grant-row",
          "data-subject": g.subject });
        row.append(
          el("td", { class: "settings-mono" }, subjectDisplay(g.subject)),
          el("td", { class: "settings-mono" }, g.updatedAt),
        );
        const actionCell = el("td", {});
        const removeBtn = el("button", { type: "button", class: "settings-action settings-action-danger",
          "data-testid": "core-storage-grant-remove" },
        removingSubject === g.subject ? t("storage.grants.removing") : t("storage.grants.remove"));
        removeBtn.disabled = removingSubject !== null || settingGrant;
        removeBtn.addEventListener("click", () => void removeGrant(uid, g.subject));
        actionCell.append(removeBtn);
        row.append(actionCell);
        tbody.append(row);
      }
      table.append(tbody);
      section.append(table);
    }

    // Inherited sources (§6.1「展示父级继承来源」): which ancestor space's
    // grant rows already cover this space — read-only facts, never
    // editable here (editing happens on the source space).
    if (grants !== null && grants.inherited.length > 0) {
      const wrap = el("div", { "data-testid": "core-storage-grants-inherited" });
      wrap.append(el("h5", { "data-i18n": "storage.grants.inherited.title" },
        t("storage.grants.inherited.title")));
      const table = el("table", { class: "settings-table", "data-testid": "core-storage-grants-inherited-list" });
      const thead = el("thead");
      const hr = el("tr");
      for (const key of ["storage.grants.col.subject", "storage.grants.col.source"] as const) {
        hr.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(hr);
      table.append(thead);
      const tbody = el("tbody");
      for (const inh of grants.inherited) {
        const row = el("tr", { class: "settings-row", "data-testid": "core-storage-grant-inherited-row",
          "data-subject": inh.subject });
        const source = `${inh.sourceSpaceName} (${inh.sourceSpacePath})`;
        row.append(
          el("td", { class: "settings-mono" }, subjectDisplay(inh.subject)),
          el("td", { class: "settings-mono", "data-testid": "core-storage-grant-inherited-source" }, source),
        );
        tbody.append(row);
      }
      table.append(tbody);
      wrap.append(table);
      section.append(wrap);
    }

    // Set row (upsert): subjects are PICKED by name (principal picker —
    // ACTIVE users, groups, protocol accounts; uids stay internal). One
    // upsert POST per picked subject. No access axis: Storage grants are
    // full RW only. The picker is ONE instance per view mount: its node
    // re-attaches here, rows rebuild from the cache, the selection
    // restores from the view's snapshot.
    const form = el("form", { class: "settings-form", "data-testid": "core-storage-grant-form" });
    const subjectLabel = el("span", { class: "settings-fieldlabel",
      "data-i18n": "storage.grants.subjectLabel" }, t("storage.grants.subjectLabel"));
    grantPicker.rerender();
    grantPicker.setSelected(grantSelection);
    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "core-storage-grant-submit" },
    settingGrant ? t("storage.grants.adding") : t("storage.grants.add"));
    submit.disabled = settingGrant || removingSubject !== null || grantSelection.length === 0;
    grantSubmitBtn = submit;
    form.append(subjectLabel, grantPicker.node, submit);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitGrant(uid);
    });
    section.append(form);
    if (grantError !== null) section.append(errorBox("core-storage-grant-error", grantError));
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
        grantPicker.node.append(errorBox("core-storage-grant-picker-error", refuseOf(e)));
      });
    }
  }

  /** The picker rows refresh on every grants (re)load — principals created
   * after the view mounted stay pickable without leaving the view; the
   * mount-time load is the first paint, not a frozen directory. A refusal
   * surfaces INSIDE the picker (an honest error; the stale rows stay). */
  function refreshGrantPicker(): void {
    grantPicker.load().catch((e: unknown) => {
      grantPicker.node.append(errorBox("core-storage-grant-picker-error", refuseOf(e)));
    });
  }

  async function loadGrants(uid: string): Promise<void> {
    const mine = ++grantSeq;
    refreshGrantPicker();
    grantsLoading = true;
    render();
    try {
      const [res, dir] = await Promise.all([
        listRootGrants(uid),
        loadPrincipalDirectory().catch(() => null),
      ]);
      if (mine !== grantSeq) return;
      // Shape guard at the boundary (same discipline as storageView): a
      // 200 body without the promised arrays is wire drift — rendered as
      // the honest refusal, never crashed on.
      if (typeof res !== "object" || res === null || !Array.isArray(res.grants) || !Array.isArray(res.inherited)) {
        grantsError = { code: "INTERNAL", message: "malformed grants payload" };
        return;
      }
      grants = res;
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

  async function reloadGrants(uid: string): Promise<void> {
    const mine = ++grantSeq;
    refreshGrantPicker();
    try {
      const [res, dir] = await Promise.all([
        listRootGrants(uid),
        loadPrincipalDirectory().catch(() => null),
      ]);
      if (mine !== grantSeq) return;
      // Shape guard at the boundary (same discipline as storageView): a
      // 200 body without the promised arrays is wire drift — rendered as
      // the honest refusal, never crashed on.
      if (typeof res !== "object" || res === null || !Array.isArray(res.grants) || !Array.isArray(res.inherited)) {
        grantsError = { code: "INTERNAL", message: "malformed grants payload" };
        return;
      }
      grants = res;
      directory = dir;
      grantsError = null;
    } catch (e) {
      if (mine !== grantSeq) return;
      grantsError = refuseOf(e);
    } finally {
      if (mine === grantSeq) render();
    }
  }

  /** One upsert POST per picked subject (sequential ordinary writes; the
   * first refusal stops the loop — the rows that landed stay and the
   * list re-read shows exactly what the server holds). */
  async function submitGrant(uid: string): Promise<void> {
    if (settingGrant) return;
    const subjects = [...grantSelection];
    if (subjects.length === 0) return;
    settingGrant = true;
    grantError = null;
    render();
    let refused: Refusal | null = null;
    for (const subject of subjects) {
      try {
        await grantRoot(uid, subject);
      } catch (e) {
        // Unknown principal (NOT_FOUND), unbound space (DEPENDENCY_BLOCKED),
        // admin denial (PERMISSION_DENIED) — typed, verbatim, in place.
        refused = refuseOf(e);
        break;
      }
    }
    settingGrant = false;
    if (refused === null) notify(t("storage.grants.set.saved"));
    else grantError = refused;
    // 写后必观察: the re-read is what the table renders — also after a
    // refusal (the earlier subjects of this submit may have landed).
    await reloadGrants(uid);
  }

  async function removeGrant(uid: string, subject: string): Promise<void> {
    if (removingSubject !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("storage.grants.remove.confirm"),
    });
    if (!ok) return;
    removingSubject = subject;
    grantError = null;
    render();
    try {
      await revokeRoot(uid, subject);
      removingSubject = null;
      notify(t("storage.grants.removed"));
      await reloadGrants(uid);
    } catch (e) {
      removingSubject = null;
      // A missing row is a typed NOT_FOUND: this window's list was stale —
      // verbatim, and the list re-read refreshes it. Never a silent success.
      grantError = refuseOf(e);
      await reloadGrants(uid);
    }
  }

  /* --- roots data ------------------------------------------------------------- */
  async function loadRoots(): Promise<void> {
    const mine = ++listSeq;
    listLoading = true;
    try {
      const res = await listRoots();
      if (mine !== listSeq) return;
      roots = res.roots;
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

  render();
  void loadRoots();
}

/** One label/value row; the value is product data rendered verbatim. */
function fieldRow(labelKey: CatalogKey, value: string): HTMLElement {
  const row = el("div", { class: "settings-field" });
  row.append(
    el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
    el("span", { class: "settings-mono" }, value),
  );
  return row;
}
