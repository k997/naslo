/*
 * Global transfer panel (issue naslo-53j.3, entry relocated by naslo-ipv9):
 * a task-bar toggle entry + panel listing every transfer record (they
 * outlive their windows — transferStore is a module singleton).
 *
 * Mounting contract (naslo-ipv9): the toggle lives IN the desktop shell's
 * task bar (the top bar that hosts the task center / notification center
 * buttons — same visual family), NOT as a floating button on document.body.
 * The desktop shell registers that container via setTransferPanelHost() at
 * mount and mounts the panel itself right after (naslo-kd0t — a session
 * restored without a Files window must still see the panel); the Files app
 * still calls ensureTransferPanelMounted() on every render (idempotent,
 * unchanged signature), which mounts the panel into the registered host —
 * or document.body when no shell is mounted (standalone/test fallback). The panel stays deliberately INDEPENDENT of
 * any window's lifecycle: closing every Files window never unmounts it.
 *
 * Presentation contract:
 *  - file names/paths are product data → verbatim, never catalog copy;
 *  - state words bind transfer.state.* catalog keys;
 *  - progress is the SERVER's frontier (upload) / received bytes
 *    (download) — nothing optimistic is shown;
 *  - "uncertain" renders as uncertain + hint + verbatim server message,
 *    NEVER as success, and offers no re-commit; the sanctioned settlement
 *    channel (POST /api/v1/uploads/{uid}/adjudicate, the route the 503
 *    COMMIT_UNCERTAIN answer names) IS reachable in-row: an uncertain
 *    UPLOAD with a known uploadUid gets the two adjudication verbs
 *    (CONFIRM / ABANDON, naslo-1a86) and the settled three-state result
 *    renders in place (committed / aborted / still uncertain with the
 *    server's latest verbatim answer). naslo-s5747 extends the same
 *    verdict vocabulary to the Operation-backed move/copy mirror rows:
 *    CONFIRM = one GET /api/v1/operations/{uid} observation landing the
 *    server's terminal answer, ABANDON = stop tracking;
 *  - the panel does NOT subscribe to the events stream (naslo-3gf): the
 *    Files windows own relisting (api/sse.ts); the panel is a pure
 *    renderer of transferStore state and needs no event participation.
 *  - panel open/close joins the shell-panel mutual exclusion registry
 *    (naslo-bqag over naslo-3ec7): the toggle shares the top-bar anchor
 *    and the panel shares the overlay layer with the task/notification
 *    centers, so opening it closes the others and vice versa.
 */
import "../../styles/shellpanels.css";
import { t, languageStore, type CatalogKey } from "../../i18n.ts";
import { transferStore, type TransferRecord, type TransferStatus } from "./transferStore.ts";
import { installTransferGuard } from "./transferGuard.ts";
import {
  adjudicateTransfer,
  cancelTransfer,
  renameRetryUpload,
  resumeTransfer,
  dismissTransfer,
} from "./transferRunner.ts";
import { getOperation, cancelOperation } from "../../api/operations.ts";
import { fileErrorCode, fileErrorMessage } from "../../api/files.ts";
import { el } from "../../ui/dom.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import { functionalIcon } from "../../ui/icons/index.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { notify } from "../../ui/notify.ts";
// Shared shell-panel mutual exclusion and Zag popover assembly.
import { mountShellPopover } from "../../shell/shellPanels.ts";

/** Status → catalog key (typed table, no template-string keys). */
export const TRANSFER_STATE_KEYS: Record<TransferStatus, CatalogKey> = {
  queued: "transfer.state.queued",
  active: "transfer.state.active",
  committed: "transfer.state.committed",
  uncertain: "transfer.state.uncertain",
  failed: "transfer.state.failed",
  aborted: "transfer.state.aborted",
};

/** The state word is kind-aware where the direction matters: an ACTIVE
 * download is "Downloading", not "Uploading"; an ACTIVE move/copy row
 * (naslo-s5747) reads "Moving"/"Copying" — the row states the verb it is
 * running, never a borrowed direction word (queued/terminal words are
 * direction-neutral). */
export function transferStateKey(rec: Pick<TransferRecord, "state" | "kind">): CatalogKey {
  if (rec.state === "active" && rec.kind === "download") return "transfer.state.downloading";
  if (rec.state === "active" && rec.kind === "move") return "transfer.state.moving";
  if (rec.state === "active" && rec.kind === "copy") return "transfer.state.copying";
  return TRANSFER_STATE_KEYS[rec.state];
}

/** True when this row's uncertainty is settled through the Operation
 * observation face (naslo-s5747) rather than the upload adjudication
 * route: move/copy rows carry the operation uid. */
function isOperationRow(rec: TransferRecord): boolean {
  return (rec.kind === "move" || rec.kind === "copy") && rec.operationUid !== undefined;
}

function isTerminal(state: TransferStatus): boolean {
  return state !== "active" && state !== "queued";
}

/** Builds one transfer row. Rows are rebuilt on every store change
 * (small N; simple and correct over keyed patching). */
function buildItem(rec: TransferRecord): HTMLElement {
  const li = el("li", { class: "transfer-item", "data-testid": `transfer-item-${rec.id}` });
  li.setAttribute("data-state", rec.state);

  const head = el("div", { class: "transfer-item-head" });
  // Direction/verb glyphs are non-copy markers (no translation surface);
  // move/copy rows (naslo-s5747) use their own verb glyphs.
  const kindMark = el("span", { class: "transfer-kind", "aria-hidden": "true" });
  kindMark.append(functionalIcon(
    rec.kind === "upload" ? "upload"
      : rec.kind === "download" ? "download"
        : rec.kind === "move" ? "folder-input"
          : "copy",
    { size: 14 },
  ));
  head.append(
    kindMark,
    el("span", { class: "transfer-name", "data-testid": `transfer-name-${rec.id}` }, rec.fileName),
    el(
      "span",
      {
        class: "transfer-state",
        "data-testid": `transfer-state-${rec.id}`,
        "data-i18n": transferStateKey(rec),
      },
      t(transferStateKey(rec)),
    ),
  );

  const track = el("div", { class: "transfer-progress-track" });
  const pct = rec.totalSize > 0 ? Math.min(100, Math.round((rec.sent / rec.totalSize) * 100)) : 0;
  const fill = el("div", {
    class: "transfer-progress-fill",
    "data-testid": `transfer-progress-${rec.id}`,
    role: "progressbar",
    "aria-valuemin": "0",
    "aria-valuemax": "100",
    "aria-valuenow": String(pct),
  });
  fill.style.width = `${String(pct)}%`;
  track.append(fill);

  li.append(head, track);

  // Handle-lost note (naslo-kri7): a record rebuilt from the previous
  // page's persisted metadata states its own facts — the local File handle
  // is not recoverable (resume refuses honestly) AND the server still
  // holds the in-book staging session until the ~24h idle GC. Catalog copy
  // (a product sentence, not a server answer); cleared once the row moves
  // on (resume attempt / adjudication settle) and renders its own answer.
  if (rec.restored === true) {
    li.append(
      el("p", {
        class: "transfer-restored-note",
        "data-testid": `transfer-handle-note-${rec.id}`,
        "data-i18n": "transfer.restored.note",
      }, t("transfer.restored.note")),
    );
  }

  if (rec.state === "uncertain" || rec.state === "failed") {
    const errBox = el("p", {
      class: "transfer-error",
      "data-testid": `transfer-error-${rec.id}`,
      role: "alert",
    });
    if (rec.state === "uncertain") {
      // Never rendered as success: hint + the server's verbatim answer.
      // naslo-s5747: an operation-backed row's uncertainty means its
      // outcome is unproven (the observing window closed mid-operation,
      // or the row was observed interrupted) — its hint states exactly
      // that, not the upload publish vocabulary.
      const hintKey: CatalogKey = isOperationRow(rec)
        ? "transfer.operation.uncertain.hint"
        : "transfer.uncertain.hint";
      errBox.append(
        el("span", { class: "transfer-uncertain-hint", "data-i18n": hintKey }, t(hintKey)),
        document.createTextNode(" "),
      );
    }
    errBox.append(document.createTextNode(formatRefusal(rec.errorCode ?? "", rec.errorMessage ?? "")));
    li.append(errBox);
  }

  const actions = el("div", { class: "transfer-item-actions" });
  if (rec.state === "active" || rec.state === "queued") {
    // naslo-9o28c (图标细节): the cancel verb uses the functional x-circle
    // glyph instead of the text "■" (a text glyph is not in the icon
    // vocabulary and renders in the text font); the catalog's accessible
    // name is unchanged. Runner-owned rows cancel via runner.cancelTransfer;
    // operation mirror rows route to the real server cancel face (see
    // cancelOperationMirror).
    const cancelBtn = el("button", {
      type: "button",
      class: "transfer-action",
      "data-testid": `files-transfer-cancel-${rec.id}`,
      "data-i18n-aria": "transfer.action.cancel",
      "aria-label": t("transfer.action.cancel"),
    });
    cancelBtn.append(functionalIcon("x-circle", { size: 14 }));
    actions.append(cancelBtn);
  }
  // Resume verb (naslo-ku1q): aborted uploads AND failed uploads that
  // still carry their session address (uploadUid) — the staging session
  // may outlive the failure (断网/proxy 5xx), and resume's first move is
  // a HEAD that either yields the authoritative offset or refuses typed.
  // Rows without an uploadUid (creation refused/lost) have no session to
  // HEAD and render no verb.
  if (
    (rec.state === "aborted" || rec.state === "failed") &&
    rec.kind === "upload" &&
    rec.uploadUid !== undefined
  ) {
    actions.append(
      el(
        "button",
        {
          type: "button",
          class: "transfer-action",
          "data-testid": `files-transfer-resume-${rec.id}`,
          "data-i18n": "transfer.action.resume",
        },
        t("transfer.action.resume"),
      ),
    );
  }
  // Rename-retry (naslo-w8r0v): ONLY the failed TARGET_OCCUPIED upload
  // shape — the server refused the publish because the destination name
  // is taken. The verb picks the next free name(n).ext via the stat face
  // and re-queues the upload under it; 覆盖 (overwrite) is deliberately
  // absent — it needs its own adjudication. Other failure codes get no
  // verb: their answer is not "occupied", and a rename would lie.
  if (rec.state === "failed" && rec.kind === "upload" && rec.errorCode === "TARGET_OCCUPIED") {
    actions.append(
      el(
        "button",
        {
          type: "button",
          class: "transfer-action",
          "data-testid": `files-transfer-rename-retry-${rec.id}`,
          "data-i18n": "transfer.action.renameRetry",
        },
        t("transfer.action.renameRetry"),
      ),
    );
  }
  // Adjudication verbs (naslo-1a86): only an UNCERTAIN row with a known
  // server address is adjudicable — an upload needs its session uid; a
  // move/copy row (naslo-s5747) needs its operation uid. The row without
  // one (creation outcome lost, no Location) has no address to settle and
  // stays hint + verbatim refusal only. NOT a re-commit: CONFIRM asks the
  // server to re-derive (upload publish / operation state); ABANDON gives
  // up attribution (upload) or stops tracking (operation).
  const operationRow = isOperationRow(rec);
  if (
    rec.state === "uncertain" &&
    ((rec.kind === "upload" && rec.uploadUid !== undefined) || operationRow)
  ) {
    const confirmKey: CatalogKey = operationRow
      ? "transfer.action.operationConfirm"
      : "transfer.action.adjudicateConfirm";
    const abandonKey: CatalogKey = operationRow
      ? "transfer.action.operationAbandon"
      : "transfer.action.adjudicateAbandon";
    const confirmBtn = el(
      "button",
      {
        type: "button",
        class: "transfer-action",
        "data-testid": `files-transfer-adjudicate-confirm-${rec.id}`,
        "data-i18n": confirmKey,
      },
      t(confirmKey),
    );
    const abandonBtn = el(
      "button",
      {
        type: "button",
        class: "transfer-action",
        "data-testid": `files-transfer-adjudicate-abandon-${rec.id}`,
        "data-i18n": abandonKey,
      },
      t(abandonKey),
    );
    // One settlement in flight at a time (property assignment, same as the
    // storage adjudicate wiring): a disabled verb cannot double-fire.
    confirmBtn.disabled = rec.adjudicating === true;
    abandonBtn.disabled = rec.adjudicating === true;
    actions.append(confirmBtn, abandonBtn);
  }
  if (isTerminal(rec.state)) {
    actions.append(
      el(
        "button",
        {
          type: "button",
          class: "transfer-action",
          "data-testid": `files-transfer-dismiss-${rec.id}`,
          "data-i18n": "transfer.action.dismiss",
        },
        t("transfer.action.dismiss"),
      ),
    );
  }
  if (actions.childElementCount > 0) li.append(actions);
  return li;
}

function wireActions(root: HTMLElement): void {
  root.addEventListener("click", (ev) => {
    const target = ev.target instanceof Element ? ev.target : null;
    if (target === null) return;
    const btn = target.closest<HTMLButtonElement>("button");
    if (btn === null) return;
    const testid = btn.getAttribute("data-testid") ?? "";
    if (testid.startsWith("files-transfer-cancel-")) {
      const id = testid.slice("files-transfer-cancel-".length);
      const rec = findRecord(id);
      // Operation mirror rows (move/copy) are NOT runner-owned: a local
      // abort patch would be a fake cancel — the server Operation keeps
      // running. Their cancel verb goes to the real cancel face instead.
      if (rec !== undefined && rec.operationUid !== undefined &&
        (rec.kind === "move" || rec.kind === "copy")) {
        void cancelOperationMirror(id, rec.operationUid);
      } else {
        cancelTransfer(id);
      }
    }
    else if (testid.startsWith("files-transfer-resume-")) resumeTransfer(testid.slice("files-transfer-resume-".length));
    else if (testid.startsWith("files-transfer-rename-retry-")) renameRetryUpload(testid.slice("files-transfer-rename-retry-".length));
    else if (testid.startsWith("files-transfer-dismiss-")) dismissTransfer(testid.slice("files-transfer-dismiss-".length));
    else if (testid.startsWith("files-transfer-adjudicate-confirm-")) {
      const id = testid.slice("files-transfer-adjudicate-confirm-".length);
      if (findRecord(id)?.operationUid !== undefined) void adjudicateOperation(id, "CONFIRM");
      else adjudicateTransfer(id, "CONFIRM");
    } else if (testid.startsWith("files-transfer-adjudicate-abandon-")) {
      const id = testid.slice("files-transfer-adjudicate-abandon-".length);
      if (findRecord(id)?.operationUid !== undefined) void adjudicateOperation(id, "ABANDON");
      else adjudicateTransfer(id, "ABANDON");
    }
  });
}

function findRecord(id: string): TransferRecord | undefined {
  return transferStore.getState().list().find((r) => r.id === id);
}

/* ----------------------------------------------------------------------- */
/* Operation-row adjudication (naslo-s5747)                                 */
/*                                                                          */
/* A move/copy row lands UNCERTAIN when the Files window that observed     */
/* the Operation closed before it finished (teardown patches the row).     */
/* The server Operation keeps running — the row's settlement reuses the    */
/* panel's existing verdict vocabulary, no new flow: CONFIRM = one          */
/* GET /api/v1/operations/{uid} observation that renders whatever terminal */
/* state the server answers (succeeded → committed, failed → failed with   */
/* the verbatim errorMessage, cancelled → aborted; an interrupted or       */
/* unknown state proves nothing and STAYS uncertain with the evidence);    */
/* ABANDON = stop tracking (the row is removed — the Operation itself is   */
/* the server's fact, visible in the task center; the panel only ever     */
/* held the observation mirror).                                           */
/* ----------------------------------------------------------------------- */

/** Cancel an operation mirror row through the REAL server cancel face —
 * the same endpoint and confirm gate the task center uses (naslo-g30og).
 * The 200 answer may still read queued/running (cancel delivered, the
 * server settles at its next safe checkpoint): the row then stays as-is
 * and the Files window's operation observation lands the terminal state.
 * Only a server-answered cancelled lands as aborted locally — never a
 * local upgrade (写后必观察). */
async function cancelOperationMirror(id: string, operationUid: string): Promise<void> {
  const rec = findRecord(id);
  if (rec === undefined || (rec.state !== "active" && rec.state !== "queued")) return;
  const ok = await confirmDialog({
    tier: "normal",
    titleKey: "confirm.normal.title",
    message: t("taskcenter.cancel.confirm.message"),
    danger: true,
  });
  if (!ok) return;
  try {
    const updated = await cancelOperation(operationUid);
    if (updated.state === "cancelled") {
      transferStore.getState().patch(id, {
        state: "aborted",
        sent: updated.progressDone,
        totalSize: updated.progressTotal,
        errorCode: undefined,
        errorMessage: undefined,
      });
    }
    // queued/running = cancel delivered, settling server-side (the same
    // honesty the task center renders); interrupted/terminal answers need
    // no patch here — the observation loop owns the mirror.
  } catch (err: unknown) {
    notify(formatRefusal(fileErrorCode(err), fileErrorMessage(err)), { kind: "error" });
  }
}

async function adjudicateOperation(id: string, decision: "CONFIRM" | "ABANDON"): Promise<void> {
  const rec = findRecord(id);
  if (rec === undefined || rec.state !== "uncertain") return;
  if (rec.operationUid === undefined || rec.adjudicating === true) return;
  if (decision === "ABANDON") {
    transferStore.getState().remove(id);
    return;
  }
  transferStore.getState().patch(id, { adjudicating: true });
  try {
    const row = await getOperation(rec.operationUid);
    if (row.state === "succeeded") {
      transferStore.getState().patch(id, {
        state: "committed",
        sent: row.progressTotal,
        totalSize: row.progressTotal,
        errorCode: undefined,
        errorMessage: undefined,
        adjudicating: false,
      });
      return;
    }
    if (row.state === "failed" || row.state === "cancelled") {
      transferStore.getState().patch(id, {
        state: row.state === "failed" ? "failed" : "aborted",
        sent: row.progressDone,
        totalSize: row.progressTotal,
        ...(row.state === "failed"
          ? { errorCode: row.state, errorMessage: row.errorMessage ?? "" }
          : { errorCode: undefined, errorMessage: undefined }),
        adjudicating: false,
      });
      return;
    }
    // interrupted (or a state outside the six-word vocabulary — wire
    // drift) settles nothing: the row stays uncertain with the server's
    // latest verbatim answer as evidence; the verbs re-arm.
    transferStore.getState().patch(id, {
      state: "uncertain",
      errorCode: row.state,
      errorMessage: row.errorMessage ?? "",
      adjudicating: false,
    });
  } catch (err: unknown) {
    // Refusal leg: the row stays uncertain with the server's verbatim
    // answer; the verbs stay available for a re-decision.
    transferStore.getState().patch(id, {
      state: "uncertain",
      errorCode: fileErrorCode(err),
      errorMessage: fileErrorMessage(err),
      adjudicating: false,
    });
  }
}

let teardownPanel: (() => void) | null = null;

/** The container hosting the toggle entry (the desktop shell's task bar,
 * registered at shell mount via setTransferPanelHost). Null = no shell is
 * mounted → the document.body fallback applies (standalone/test renders).
 * Last registration wins; production mounts one desktop at a time. */
let transferHost: HTMLElement | null = null;

/** Registers the container that hosts the transfer toggle entry
 * (naslo-ipv9): the desktop shell's task bar (top bar). Passing null
 * falls back to document.body. Called by the desktop shell at mount and
 * again with null at destroy. */
export function setTransferPanelHost(host: HTMLElement | null): void {
  transferHost = host;
}

/** Idempotently mounts the transfer panel into the registered shell task
 * bar (or document.body when no shell is mounted) and wires it to the
 * store. Safe to call from every Files window render. */
export function ensureTransferPanelMounted(): void {
  // The page-life guard (naslo-btdnk) rides the panel's install point:
  // the panel is the GLOBAL transfer face and transfers outlive their
  // windows, so the guard (beforeunload confirm + wake lock) is a module
  // singleton that installs once and stays for the page's life. Idempotent.
  installTransferGuard();
  const existing = document.querySelector('[data-testid="transfer-panel-root"]');
  if (existing !== null) return;
  if (teardownPanel !== null) {
    // The document was wiped under us (tests, route swap): drop the stale
    // store/SSE subscriptions before building a fresh panel.
    teardownPanel();
    teardownPanel = null;
  }

  const root = el("div", { class: "transfer-root", "data-testid": "transfer-panel-root" });

  const toggle = el("button", {
    type: "button",
    class: "transfer-toggle",
    "data-testid": "transfer-panel-toggle",
    "data-i18n-aria": "transfer.title",
  });
  toggle.setAttribute("aria-label", t("transfer.title"));
  toggle.setAttribute("title", t("transfer.title"));
  const badge = el("span", { class: "transfer-badge", "data-testid": "transfer-panel-count", hidden: "true" }, "0");
  toggle.append(functionalIcon("upload"), badge);

  const panel = el("div", {
    class: "transfer-panel",
    "data-testid": "transfer-panel",
    "aria-label": t("transfer.title"),
    hidden: "true",
  });
  const head = el("div", { class: "transfer-panel-head" });
  head.append(
    el("h2", { class: "transfer-panel-title", "data-i18n": "transfer.title" }, t("transfer.title")),
    el("button", {
      type: "button",
      class: "transfer-panel-close",
      "data-testid": "transfer-panel-close",
      "data-i18n-aria": "transfer.panel.close",
    }, functionalIcon("close")),
  );
  const empty = el("p", { class: "transfer-empty", "data-testid": "transfer-panel-empty", "data-i18n": "transfer.empty" }, t("transfer.empty"));
  const list = el("ul", { class: "transfer-list", "data-testid": "transfer-panel-list" });
  panel.append(head, empty, list);
  root.append(toggle);
  // naslo-9o28c: the PANEL anchors to the SHELL root — the topbar's parent,
  // the same anchor the task/notification panels hang from — while the
  // toggle stays in the task bar. The topbar is a z-index:20 stacking
  // context, so the panel's own z 5000 never compared against the windows'
  // unbounded inline z: after ~20 focus/open actions ANY window covered the
  // open panel (desktop-shell 实测取证). The shellRoot anchor puts the
  // panel in the same stacking family as the other two panels.
  (transferHost?.parentElement ?? document.body).append(panel);
  (transferHost ?? document.body).append(root);

  // --- shared shell-panel popover (naslo-s896) ---------------------------
  const shellPopover = mountShellPopover({
    key: "transferpanel",
    idPrefix: "transfer",
    trigger: toggle,
    panel,
    // Transfer has no open-state side effects; the shared handle still
    // mirrors the machine state for mutual exclusion and its close path.
    onOpenChange: () => {},
  });
  head.querySelector<HTMLButtonElement>('[data-testid="transfer-panel-close"]')?.addEventListener("click", () => {
    shellPopover.setOpen(false);
  });

  // naslo-9o28c: the action delegation moves WITH the panel (the row verbs
  // live in the list inside it) — the toggle keeps root, the panel owns
  // its own click delegation now that they are separate subtrees.
  wireActions(panel);

  function render(): void {
    const records = transferStore.getState().list();
    const activeCount = records.filter((r) => r.state === "active" || r.state === "queued").length;
    badge.textContent = String(activeCount);
    badge.hidden = activeCount === 0;
    empty.hidden = records.length !== 0;
    list.replaceChildren(...records.map(buildItem));
  }

  const unsubStore = transferStore.subscribe(() => {
    render();
  });
  const unsubLocale = languageStore.subscribe(() => {
    // Full rebuild: verbatim refusal text and state words resolve t() at
    // render time (applyI18n alone cannot refresh composed text).
    render();
  });

  render();

  teardownPanel = () => {
    shellPopover.destroy();
    unsubStore();
    unsubLocale();
    root.remove();
    panel.remove();
  };
}

/** Test/session helper: unmounts the panel and drops its subscriptions. */
export function destroyTransferPanel(): void {
  teardownPanel?.();
  teardownPanel = null;
}
