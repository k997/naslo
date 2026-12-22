/*
 * Admin view (§5.10 管理界面):媒体库列表 / 从 Shared Folder 选源 /
 * library type / 挂载状态 / 用户 library 权限 / 扫描。
 *
 * Wire facts (api/media.ts pins):
 *  - GET/POST /api/media/libraries, PATCH+DELETE .../{id},
 *    POST .../{id}/scan triggers Jellyfin's instance-wide scan; GET
 *    /api/media/scan observes its real task state without retriggering it.
 *  - PATCH accepts {allowedPrincipals} ONLY (media.go serveLibraryPatch)
 *    — the ACL edit is the one library mutation this surface offers.
 *  - Create body {name, collectionType, folders:[{id,mountPath,
 *    allowedPrincipals}]}. mountPath is the CONTAINER mount path the
 *    caller supplies (jellyfin.md §5.5: shared folder id → /naslo/media/
 *    <id> curated mapping); the form prefills that mapping per folder and
 *    leaves it editable — the server grammar is the authority
 *    (library.go mountPathGrammar) and its refusal renders verbatim.
 *  - §5.5.1: all folders in one library MUST carry the same effective
 *    principal set; the form applies ONE principal set to every picked
 *    folder (the split-into-two-libraries honesty is the server's typed
 *    refusal, surfaced verbatim).
 *  - Sources come from GET /api/v1/sharing/folders (api/sharingAdmin.ts,
 *    the plane's one client since the api/sharing.ts slice collapsed —
 *    naslo-ccg.f); only status "Active" rows are offered (a tombstoned
 *    folder is not a media source).
 *  - Delete is destructive: strong-tier confirm (ui/confirm.ts), the
 *    library name retyped byte-exactly.
 *
 * Wire note: the /api/media plane exposes NO field for Jellyfin health/
 * transcode capability/storage usage (§5.10 rows the backend has not
 * landed) — those admin rows are absent here, not invented.
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { errorBox } from "../../ui/refusal.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import {
  createMediaLibrary,
  deleteMediaLibrary,
  fetchMediaLibraries,
  fetchMediaScanStatus,
  scanMediaLibrary,
  updateMediaLibraryACL,
  type MediaLibrary,
} from "../../api/media.ts";
import { listSharingFolders, type SharingFolder } from "../../api/sharingAdmin.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton, updateSkeletonLabel } from "../../ui/skeleton.ts";
// Shared polling loop (ui/panelPoll.ts since naslo-tbi2 — apps must not
// import shell/): the scan poll is the same setTimeout chain the shell
// panels run, with a continueWhen predicate that stops the chain at the
// terminal scan observation.
import { mountPanelPoll } from "../../ui/panelPoll.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface AdminViewHandle {
  teardown: () => void;
}

/** The §5.5 curated mapping shared folder id → container mount path.
 * Editable in the form; the server grammar is authoritative. */
export function defaultMountPath(folderUid: string): string {
  return `/naslo/media/${folderUid}`;
}

function splitPrincipals(raw: string): string[] {
  return raw
    .split(",")
    .map((s) => s.trim())
    .filter((s) => s !== "");
}

export function renderAdminView(ctx: MediaViewContext): AdminViewHandle {
  const { winId, content } = ctx;

  const head = pageHeader("media.admin.title", {
    level: 1,
    headingClass: "media-view-head",
    testid: `media-admin-title-${winId}`,
  });
  const headTitle = head.querySelector(".media-view-head") as HTMLElement;

  const loading = skeleton(`media-admin-loading-${winId}`, { labelKey: "media.list.loading" });
  loading.hidden = true;
  // The failure slot keeps the testid/hidden contract; its face is either
  // the layered naslo-refusal box (plain refusals + the create form's
  // client-side 422 pre-echo) or the nine-state media-error paragraph
  // (errorStates.ts) — media.css dresses both.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });
  const listBox = el("div", {
    class: "media-admin-list",
    "data-testid": `media-admin-list-${winId}`,
  });
  const empty = el("p", {
    class: "media-status",
    "data-testid": `media-admin-empty-${winId}`,
    "data-i18n": "media.admin.empty",
    hidden: "true",
  }, t("media.admin.empty"));

  content.append(head, loading, errorSlot, listBox, empty);

  const createHead = el("h2", {
    class: "media-row-head",
    "data-i18n": "media.admin.create.title",
  }, t("media.admin.create.title"));
  content.append(createHead);
  renderCreateForm();

  let libs: MediaLibrary[] = [];
  let seq = 0;
  let abort: AbortController | null = null;
  let scanState: { running: boolean; progressPercentage?: number } | null = null;
  let scanStarting = false;
  let scanReadInFlight = false;
  let disposed = false;

  /** Scan-poll cadence + hidden backoff (naslo-3vfv ④). The loop
   * mechanics are the shared ui/panelPoll.ts since naslo-tbi2 (same
   * chain the shell panels run: hidden ticks SKIP their fetch and
   * reschedule at the backed-off delay; the visibilitychange leg
   * refreshes immediately on return); the cadence constants stay in this
   * module. */
  const SCAN_POLL_MS = 5000;
  const SCAN_POLL_HIDDEN_BACKOFF_FACTOR = 5;

  // The chain runs only while a scan is running: the terminal
  // observation (adoptScanState, running=false) stops it, teardown
  // destroys it, and a later scan re-arms it. Cadence does not
  // distinguish an open state (openMs = closedMs).
  const scanPoll = mountPanelPoll(
    () => true,
    {
      openMs: SCAN_POLL_MS,
      closedMs: SCAN_POLL_MS,
      hiddenBackoffFactor: SCAN_POLL_HIDDEN_BACKOFF_FACTOR,
      continueWhen: () => !disposed && scanState?.running === true,
      tick: async () => {
        await refreshScanStatus();
      },
    },
  );

  function scanStateLabel(): string {
    if (scanStarting) return t("media.admin.scan.starting");
    if (scanState === null) return t("media.admin.scan.unknown");
    if (!scanState.running) return t("media.admin.scan.idle");
    const pct = scanState.progressPercentage;
    return pct === undefined
      ? t("media.admin.scan.running")
      : `${t("media.admin.scan.running")} ${String(pct)}%`;
  }

  function renderScanState(): void {
    for (const node of listBox.querySelectorAll<HTMLElement>('[data-testid^="media-admin-scanstate-"]')) {
      node.textContent = scanStateLabel();
    }
    for (const button of listBox.querySelectorAll<HTMLButtonElement>('[data-testid^="media-admin-scan-"]')) {
      button.disabled = scanStarting || scanState?.running === true;
    }
  }

  function adoptScanState(st: { running: boolean; progressPercentage?: number }): void {
    scanState = st;
    renderScanState();
    if (st.running) {
      // A manual re-observe while a tick is pending must not reset the
      // live cadence — schedule only when nothing is scheduled.
      if (!scanPoll.isScheduled()) scanPoll.scheduleTick();
    } else {
      scanPoll.stop();
    }
  }

  async function refreshScanStatus(): Promise<void> {
    if (disposed || scanReadInFlight) return;
    scanReadInFlight = true;
    try {
      adoptScanState(await fetchMediaScanStatus());
    } catch (err: unknown) {
      if (!disposed) showRefusal(err);
    } finally {
      scanReadInFlight = false;
    }
  }

  function showRefusal(err: unknown, notifyFailure = false): void {
    // Nine-state word present → actionable reason + recovery entry in
    // place (naslo-6xx.10); a plain refusal gets the layered errorBox
    // face with its own re-observe entry (naslo-lcmj). This view IS the
    // libraries admin, so the retry re-observes the list (写后必观察).
    showMediaFailureOrRefusalLayered(err, errorSlot, `media-admin-error-${winId}`, `admin-${winId}`, {
      retry: () => void load(),
      openLibraries: () => void load(),
      openSettings: openAdminSurface,
    }, { notifyFailure });
    errorSlot.hidden = false;
  }

  function renderLibraryRow(lib: MediaLibrary): HTMLElement {
    const row = el("div", {
      class: "media-admin-row",
      "data-testid": `media-admin-row-${winId}-${lib.libraryUid}`,
    });

    const info = el("div", { class: "media-admin-info" });
    info.append(el("span", {
      class: "media-admin-name",
      "data-testid": `media-admin-name-${winId}-${lib.libraryUid}`,
    }, lib.name));
    const facts: string[] = [lib.collectionType, lib.mountPath, ...lib.sharedFolders];
    if (lib.drift !== undefined && lib.drift !== "") facts.push(`${t("media.admin.drift")}: ${lib.drift}`);
    info.append(el("span", {
      class: "media-admin-facts",
      "data-testid": `media-admin-facts-${winId}-${lib.libraryUid}`,
    }, facts.join(" · ")));
    info.append(el("span", {
      class: "media-admin-refresh",
      "data-testid": `media-admin-refresh-${winId}-${lib.libraryUid}`,
    }, `${t("media.admin.refreshStatus")}: ${lib.refreshStatus}`));
    row.append(info);

    const principalsBox = el("div", { class: "media-admin-acl" });
    const principalsInput = el("input", {
      type: "text",
      class: "media-admin-acl-input",
      "data-testid": `media-admin-acl-input-${winId}-${lib.libraryUid}`,
      "aria-label": t("media.admin.principals"),
      value: lib.allowedPrincipals.join(", "),
    });
    const aclSave = el("button", {
      type: "button",
      class: "media-btn",
      "data-testid": `media-admin-acl-save-${winId}-${lib.libraryUid}`,
      "data-i18n": "media.admin.acl.save",
    }, t("media.admin.acl.save"));
    aclSave.addEventListener("click", () => {
      void (async () => {
        try {
          const updated = await updateMediaLibraryACL(lib.libraryUid, splitPrincipals(principalsInput.value));
          // 写后必观察: adopt the READ-BACK row, not the request intent.
          libs = libs.map((l) => (l.libraryUid === updated.libraryUid ? updated : l));
          renderRows();
          notify(t("media.admin.acl.saved"), { kind: "info" });
        } catch (err: unknown) {
          showRefusal(err, true);
        }
      })();
    });
    principalsBox.append(
      el("span", { class: "media-admin-acl-label", "data-i18n": "media.admin.principals" }, t("media.admin.principals")),
      principalsInput,
      aclSave,
    );
    row.append(principalsBox);

    const actions = el("div", { class: "media-admin-actions" });
    const scanBtn = el("button", {
      type: "button",
      class: "media-btn",
      "data-testid": `media-admin-scan-${winId}-${lib.libraryUid}`,
      "data-i18n": "media.admin.scan",
    }, t("media.admin.scan"));
    const scanStateNode = el("span", {
      class: "media-admin-scanstate",
      "data-testid": `media-admin-scanstate-${winId}-${lib.libraryUid}`,
    }, scanStateLabel());
    scanBtn.disabled = scanStarting || scanState?.running === true;
    scanBtn.addEventListener("click", () => {
      if (disposed || scanStarting) return;
      // The upstream task is instance-wide. A second click while it runs
      // observes current state instead of queuing another global refresh.
      if (scanState?.running === true) {
        void refreshScanStatus();
        return;
      }
      scanStarting = true;
      renderScanState();
      void (async () => {
        try {
          const st = await scanMediaLibrary(lib.libraryUid);
          adoptScanState(st);
        } catch (err: unknown) {
          showRefusal(err, true);
        } finally {
          scanStarting = false;
          renderScanState();
        }
      })();
    });
    const delBtn = el("button", {
      type: "button",
      class: "media-btn media-btn-danger",
      "data-testid": `media-admin-delete-${winId}-${lib.libraryUid}`,
      "data-i18n": "media.admin.delete",
    }, t("media.admin.delete"));
    delBtn.addEventListener("click", () => {
      void (async () => {
        const ok = await confirmDialog({
          tier: "strong",
          titleKey: "confirm.strong.title",
          message: `${t("media.admin.delete.confirm")} ${lib.name}`,
          resourceName: lib.name,
        });
        if (!ok) return;
        try {
          await deleteMediaLibrary(lib.libraryUid);
          libs = libs.filter((l) => l.libraryUid !== lib.libraryUid);
          renderRows();
        } catch (err: unknown) {
          showRefusal(err, true);
        }
      })();
    });
    actions.append(scanBtn, scanStateNode, delBtn);
    row.append(actions);
    return row;
  }

  function renderRows(): void {
    listBox.replaceChildren(...libs.map(renderLibraryRow));
    empty.hidden = libs.length !== 0;
    listBox.hidden = libs.length === 0;
  }

  async function load(): Promise<void> {
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loading.hidden = false;
    errorSlot.hidden = true;
    try {
      libs = await fetchMediaLibraries({ signal: ac.signal });
      if (mySeq !== seq) return;
      renderRows();
      loading.hidden = true;
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      showRefusal(err);
      loading.hidden = true;
    }
  }

  /* --- create form -------------------------------------------------------- */
  function renderCreateForm(): void {
    const form = el("div", {
      class: "media-admin-create",
      "data-testid": `media-admin-create-${winId}`,
    });

    const nameInput = el("input", {
      type: "text",
      class: "media-admin-input",
      "data-testid": `media-admin-create-name-${winId}`,
      "data-i18n-placeholder": "media.admin.create.name",
      placeholder: t("media.admin.create.name"),
      "aria-label": t("media.admin.create.name"),
    });
    const typeInput = el("input", {
      type: "text",
      class: "media-admin-input",
      "data-testid": `media-admin-create-type-${winId}`,
      "data-i18n-placeholder": "media.admin.create.type",
      placeholder: t("media.admin.create.type"),
      "aria-label": t("media.admin.create.type"),
      value: "movies",
    });
    const principalsInput = el("input", {
      type: "text",
      class: "media-admin-input",
      "data-testid": `media-admin-create-principals-${winId}`,
      "data-i18n-placeholder": "media.admin.create.principals",
      placeholder: t("media.admin.create.principals"),
      "aria-label": t("media.admin.create.principals"),
    });

    const foldersBox = el("div", {
      class: "media-admin-folders",
      "data-testid": `media-admin-create-folders-${winId}`,
    });
    const foldersStatus = el("p", {
      class: "media-status",
      "data-testid": `media-admin-folders-status-${winId}`,
      hidden: "true",
    });

    const picked = new Map<string, SharingFolder>();
    const mountInputs = new Map<string, HTMLInputElement>();

    async function loadFolders(): Promise<void> {
      try {
        const folders = (await listSharingFolders()).folders;
        // Only Active folders are media sources (tombstones are not).
        const active = folders.filter((f) => f.status === "Active");
        foldersBox.replaceChildren();
        mountInputs.clear();
        if (active.length === 0) {
          foldersStatus.textContent = t("media.admin.create.folders.empty");
          foldersStatus.hidden = false;
          return;
        }
        foldersStatus.hidden = true;
        for (const f of active) {
          const id = `media-admin-folder-${winId}-${f.uid}`;
          const cb = el("input", {
            type: "checkbox",
            "data-testid": id,
            value: f.uid,
          }) as HTMLInputElement;
          const mountInput = el("input", {
            type: "text",
            class: "media-admin-input media-admin-mount",
            "data-testid": `media-admin-mount-${winId}-${f.uid}`,
            "aria-label": t("media.admin.create.mountPath"),
            value: defaultMountPath(f.uid),
          });
          cb.addEventListener("change", () => {
            if (cb.checked) picked.set(f.uid, f);
            else picked.delete(f.uid);
            mountInput.hidden = !cb.checked;
          });
          const label = el("label", { class: "media-admin-folder" }, `${f.name} (${f.uid})`);
          const wrap = el("div", { class: "media-admin-folder-row" });
          wrap.append(cb, label, mountInput);
          foldersBox.append(wrap);
          mountInputs.set(f.uid, mountInput);
        }
      } catch (err: unknown) {
        showRefusal(err);
      }
    }
    void loadFolders();

    const submit = el("button", {
      type: "button",
      class: "media-btn media-btn-primary",
      "data-testid": `media-admin-create-submit-${winId}`,
      "data-i18n": "media.admin.create.submit",
    }, t("media.admin.create.submit"));
    submit.addEventListener("click", () => {
      void (async () => {
        errorSlot.hidden = true;
        const principals = splitPrincipals(principalsInput.value);
        if (nameInput.value.trim() === "" || picked.size === 0) {
          // Client-side shape echo of the server's 422s (media.go
          // serveLibrariesCreate): no request that is already refused —
          // rendered through the layered face, the verbatim alert line
          // keeping its pinned testid and bytes (naslo-lcmj).
          errorSlot.replaceChildren(errorBox(`media-admin-error-${winId}`, {
            code: "SCHEMA_INVALID",
            message: t("media.admin.create.missing"),
          }));
          errorSlot.hidden = false;
          return;
        }
        try {
          const created = await createMediaLibrary({
            name: nameInput.value.trim(),
            collectionType: typeInput.value.trim(),
            folders: [...picked.values()].map((f) => ({
              id: f.uid,
              mountPath: mountInputs.get(f.uid)?.value ?? defaultMountPath(f.uid),
              allowedPrincipals: principals,
            })),
          });
          // 写后必观察: relist and render the server's read-back row.
          libs = libs.concat(created);
          renderRows();
          nameInput.value = "";
          notify(t("media.admin.create.saved"), { kind: "info" });
        } catch (err: unknown) {
          showRefusal(err, true);
        }
      })();
    });

    form.append(
      nameInput,
      typeInput,
      principalsInput,
      el("span", { class: "media-admin-form-label", "data-i18n": "media.admin.create.folders" }, t("media.admin.create.folders")),
      foldersBox,
      foldersStatus,
      submit,
    );
    content.append(form);
  }

  const unsubLocale = languageStore.subscribe(() => {
    updateSkeletonLabel(loading, "media.list.loading");
    empty.textContent = t("media.admin.empty");
    headTitle.textContent = t("media.admin.title");
    renderRows();
  });

  void load();

  return {
    teardown: () => {
      disposed = true;
      scanPoll.destroy();
      seq += 1;
      abort?.abort();
      unsubLocale();
    },
  };
}
