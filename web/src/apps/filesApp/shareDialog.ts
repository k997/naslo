/*
 * The all-in-one share dialog (naslo-svh14): a Files directory row's
 * "Share this folder" action opens ONE form dialog that lands the whole
 * chain — folder import → per-subject access → per-protocol bindings —
 * over the ordinary write paths, each step's 201/201 answer being the
 * 写后必观察 read-back for the next step. No approval chain, no batch
 * endpoint (the lessons discipline: sequential ordinary writes).
 *
 * uid internalization (naslo-0jxys / naslo-mu545 rulings): subjects are
 * PICKED by name (ui/principalPicker), protocols are CHECKED by protocol
 * token (api/sharingAdmin protocolOptionsOf — one checkbox per protocol
 * token; the backend rows that serve it resolve internally and never
 * render), and the space rides the dialog's own context (the Files
 * window's current root).
 *
 * Partial failure honesty (三态纪律): every completed step is recorded
 * and composed into the refusal the dialog keeps showing (it stays open —
 * formDialog contract); a retry re-resolves the folder by space+path
 * (reusing the existing share), skips subjects already granted on the
 * space and protocols already bound — the finished steps are never
 * re-executed blind, and the server's typed refusals surface verbatim.
 *
 * Access lands on the OWNING SPACE (grantRoot — full read-write, the
 * only axis the space face has): this dialog never pretends a per-subject
 * RO choice exists here. Per-folder RW/RO overrides belong to the folder
 * grant face (naslo-0fohz) and are NOT invented on this surface.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  createSharingBinding,
  listSharingBindings,
  listSharingFolders,
  listSharingInstances,
  protocolOptionsOf,
  type ProtocolOption,
} from "../../api/sharingAdmin.ts";
import {
  createRootFolder,
  listFolderGrants,
  setFolderGrant,
  type FolderGrantAccess,
} from "../../api/roots.ts";
import { openFormDialog } from "../../ui/formDialog.ts";
import { createPrincipalPicker } from "../../ui/principalPicker.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { isApiError } from "../../api/client.ts";

export interface ShareDialogContext {
  /** The Files window's current storage space (the Core root uid). */
  rootId: string;
  /** The directory to share, space-relative (display path). */
  dirPath: string;
  /** The directory's own name (= the path's last segment; the default
   * share name). */
  dirName: string;
}

/** One composed partial-failure record: the step's catalog key (+ fill)
 * and the verbatim reason. */
interface StepRecord {
  label: string;
}

/** Opens the dialog. Resolves when the dialog closes (the share chain is
 * the submit's business; the dialog never closes on a partial failure). */
export function openShareDialog(ctx: ShareDialogContext): Promise<void> {
  // Dialog-local state (rebuilt per open; the formDialog re-render
  // discipline does not apply — the dialog's DOM persists until close).
  // naslo-0fohz: the access axis rides the folder grants — every picked
  // subject carries its own RW | RO (default RW).
  const picker = createPrincipalPicker({
    prefix: "files-share",
    includeProtocol: false,
    accessEnabled: true,
  });
  let protocolOptions: ProtocolOption[] | null = null; // null = still loading
  let loadFailed = false;

  const shareName = el("input", { type: "text", "data-testid": "files-share-name",
    autocomplete: "off" });
  shareName.value = ctx.dirName;

  const readOnly = el("input", { type: "checkbox", "data-testid": "files-share-readonly" });

  /* --- static structure -------------------------------------------------- */
  const folderBox = el("div", { class: "settings-field", "data-testid": "files-share-folder" });
  folderBox.append(
    factLine("files.share.space", ctx.rootId, "files-share-space"),
    factLine("files.share.path", ctx.dirPath === "" ? "/" : ctx.dirPath, "files-share-path"),
  );

  const whoBox = el("div", { class: "settings-field", "data-testid": "files-share-who" });
  whoBox.append(
    el("p", { class: "settings-fieldlabel", "data-i18n": "files.share.who" }, t("files.share.who")),
    el("p", { class: "settings-scope", "data-i18n": "files.share.whoNote" }, t("files.share.whoNote")),
    el("p", { class: "settings-scope", "data-i18n": "files.share.spaceGrantNote" }, t("files.share.spaceGrantNote")),
    picker.node,
  );

  const protocolsBox = el("div", { class: "settings-field", "data-testid": "files-share-protocols" });
  const protocolBoxes: Array<{ option: ProtocolOption; box: HTMLInputElement }> = [];

  function renderProtocols(): void {
    protocolsBox.replaceChildren();
    protocolBoxes.length = 0;
    protocolsBox.append(
      el("p", { class: "settings-fieldlabel", "data-i18n": "files.share.protocols" }, t("files.share.protocols")),
    );
    if (protocolOptions === null && !loadFailed) {
      protocolsBox.append(el("p", { class: "settings-scope" }, t("settings.common.loading")));
      return;
    }
    if (protocolOptions === null || protocolOptions.length === 0) {
      // Honest absence: no registered file-sharing protocol backend — the
      // folder lands with NO protocol access (the note says where to
      // enable one). Never an invented protocol row.
      protocolsBox.append(el("p", { class: "settings-scope",
        "data-testid": "files-share-protocols-empty" }, t("files.share.protocols.empty")));
      return;
    }
    for (const option of protocolOptions) {
      const box = el("input", { type: "checkbox",
        "data-testid": `files-share-protocol-${option.protocol.toLowerCase()}` });
      box.checked = true; // the whole chain lands in one share: all listed, operator unticks
      const label = el("label", { class: "settings-label settings-check",
        "data-testid": `files-share-protocol-row-${option.protocol.toLowerCase()}` }, option.protocol);
      label.append(box);
      protocolsBox.append(label);
      protocolBoxes.push({ option, box });
    }
  }
  renderProtocols();

  /* --- directory loads (in place; the dialog is already open) ------------ */
  void picker.load().catch(() => {
    // The picker renders the refusal inside itself (诚实降级: an empty
    // list is never a failed fetch dressed up).
  });
  void listSharingInstances().then((res) => {
    protocolOptions = protocolOptionsOf(res.instances);
    renderProtocols();
  }).catch(() => {
    loadFailed = true;
    protocolOptions = null;
    renderProtocols();
  });

  /* --- the sequential ordinary-write chain ------------------------------- */
  async function submitShare(): Promise<void> {
    const subjects = picker.getSelected();
    if (subjects.length === 0) {
      // Fail-closed is the product ruling: a share nobody can reach is a
      // config trap, not a success — refuse with the reason, stay open.
      throw { code: "INTERNAL", message: t("files.share.needSubject") };
    }
    const shareNameValue = shareName.value.trim();
    if (shareNameValue === "") {
      throw { code: "INTERNAL", message: t("files.share.needName") };
    }
    const selectedProtocols = protocolBoxes.filter((p) => p.box.checked).map((p) => p.option);
    const done: StepRecord[] = [];

    // Step 1 — resolve-or-create the folder (retry skips the existing
    // share: same space + same path ⇒ reuse its uid).
    let folderUid: string;
    try {
      const existing = await listSharingFolders();
      const match = existing.folders.find((f) => f.spaceUid === ctx.rootId && f.path === ctx.dirPath);
      if (match !== undefined) {
        folderUid = match.uid;
        done.push({ label: t("files.share.step.folderExisting") });
      } else {
        const created = await createRootFolder(ctx.rootId, {
          name: shareNameValue,
          path: ctx.dirPath,
          readOnly: readOnly.checked,
          protocolHidden: false,
          uiHidden: false,
        });
        folderUid = created.uid; // the 201 persisted row IS the read-back
        done.push({ label: t("files.share.step.folder").replace("{name}", created.name) });
      }
    } catch (e) {
      throw partial(done, "files.share.step.folder", e);
    }

    // Step 2 — per-subject access on THIS folder (naslo-0fohz folder
    // grants: setFolderGrant(folderUid, {subject, access}), the picked
    // RW | RO riding each pick; skip subjects already carrying the same
    // access — a retry never re-executes finished steps, and a changed
    // access is an honest upsert, not a skip).
    let existing = new Map<string, FolderGrantAccess>();
    try {
      const grantsView = await listFolderGrants(ctx.rootId, folderUid);
      existing = new Map(grantsView.grants.map((g) => [g.subject, g.access]));
    } catch {
      // The skip-check is best-effort: the upsert's own answer is the
      // authority, a refused read never fabricates a grant.
    }
    for (const subject of subjects) {
      const access: FolderGrantAccess = subject.access ?? "RW";
      if (existing.get(subject.subject) === access) {
        done.push({ label: t("files.share.step.grantExisting").replace("{name}", subject.name) });
        continue;
      }
      try {
        const row = await setFolderGrant(ctx.rootId, folderUid, {
          subject: subject.subject,
          access,
        }); // 201 row = read-back
        done.push({ label: t("files.share.step.grant")
          .replace("{name}", subject.name)
          .replace("{access}", row.access) });
      } catch (e) {
        throw partial(done, "files.share.step.grant", e, subject.name);
      }
    }

    // Step 3 — per-protocol bindings (skip protocols already bound: the
    // domain refuses a duplicate with ALREADY_EXISTS — the retry path
    // never trips it).
    let bound = new Set<string>();
    try {
      const bindingsView = await listSharingBindings(folderUid);
      bound = new Set(bindingsView.bindings.map((b) => b.protocol));
    } catch {
      // Best-effort skip-check; the create's own typed refusal stays the
      // authority (a duplicate never lands twice).
    }
    for (const option of selectedProtocols) {
      if (bound.has(option.protocol)) {
        done.push({ label: t("files.share.step.bindingExisting").replace("{protocol}", option.protocol) });
        continue;
      }
      try {
        const res = await createSharingBinding(folderUid, {
          protocol: option.protocol,
          shareName: shareNameValue,
          accessSemantics: "POSIX_PORTABLE",
        }); // 201 binding = read-back
        done.push({ label: t("files.share.step.binding").replace("{protocol}", res.binding.protocol) });
      } catch (e) {
        throw partial(done, "files.share.step.binding", e, option.protocol);
      }
    }

    notify(t("files.share.done").replace("{name}", shareNameValue));
  }

  /** The composed partial-failure refusal: what landed, which step
   * failed, the server's verbatim reason (never swallowed). */
  function partial(done: StepRecord[], stepKey: CatalogKey, e: unknown, fill?: string): RefusalShape {
    const reason = isApiError(e) ? `${e.code} — ${e.wire.message}` : String(e);
    const stepLabel = t(stepKey).replace("{name}", fill ?? "").replace("{protocol}", fill ?? "");
    const landed = done.map((d) => d.label).join(" · ") || t("files.share.noneYet");
    return {
      code: "INTERNAL",
      message: `${t("files.share.partialPrefix")} ${landed}; ${t("files.share.partialFailed")}: ${stepLabel} (${reason})`,
    };
  }

  return openFormDialog({
    titleKey: "files.share.title",
    fields: [
      { labelKey: "files.share.name", input: shareName, testid: "files-share-name" },
      { labelKey: "files.share.readOnly", input: readOnly, testid: "files-share-readonly" },
    ],
    appendNodes: [folderBox, whoBox, protocolsBox],
    submitTestid: "files-share-submit",
    submitKey: "files.share.submit",
    pendingKey: "files.share.submitting",
    onSubmit: submitShare,
  });
}

type RefusalShape = { code: string; message: string };

/** One readonly fact line of the folder area (space + path — the two
 * coordinates the share lands on; both display-only). */
function factLine(labelKey: string, value: string, testid: string): HTMLElement {
  const row = el("div", { class: "settings-field", "data-testid": testid });
  row.append(
    el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey as CatalogKey)),
    el("span", { class: "settings-mono" }, value),
  );
  return row;
}
