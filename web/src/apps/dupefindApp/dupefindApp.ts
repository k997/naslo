/*
 * Dupefind App body (naslo-z5cpk) — the desktop OPTIONAL TOOL over
 * /api/v1/files/dupefind (internal/api/dupefind.go is the single source
 * of truth). The window is ONE report workbench:
 *
 *   1. space multi-select — the dupefind roots face (GET /dupefind/roots,
 *      the session's RW-covered spaces; an empty set renders the honest
 *      empty word — there is no default root to invent);
 *   2. trigger — POST /dupefind/scans (≥1 space selected; the request
 *      carries no budget: the server's pinned defaults apply, the client
 *      does not re-guess them);
 *   3. progress — the operation row (GET /operations/{uid} poll; the walk
 *      phase answers total=0 honestly, the hash phase fills in the
 *      candidate count; cancel goes through the operations face — zero
 *      new verbs here);
 *   4. report — groups pages (keyset seq) with the wasted-bytes total in
 *      the header, the truncated disclosure bar (a truncated report is a
 *      DISCLOSURE, not an error — never folded into a failure state),
 *      per-group keepSeq suggestion marker (DISPLAY ONLY: the first
 *      version ships zero cleanup verbs — the user verdict pinned on
 *      naslo-zplfk ④).
 *
 * Copy: visible UI wording lives in i18n.ts (en + zh, the catalog's two
 * locales). Product data (paths, digests, root names) renders verbatim.
 * data-testid binding: assertions never bind localized text.
 *
 * Lifecycle: one private seq guard per read face (roots/groups runs must
 * not invalidate each other); the operation poll stops once the row
 * settles (operationSettled — interrupted included, never a fabricated
 * retry); locale switches re-render the pinned copy; the poll loop tears
 * down with the window (the windowManager membership leg).
 */
import "../../styles/dupefind.css";
import { en, languageStore, t } from "../../i18n.ts";
import type { CatalogKey } from "../../i18n.ts";
import {
  DUPEFIND_SCAN_KIND,
  dupefindResultOf,
  listDupefindRoots,
  listDupefindScanGroups,
  listDupefindScanMembers,
  submitDupefindScan,
  type DupefindGroup,
  type DupefindMember,
  type DupefindScanResult,
} from "../../api/dupefind.ts";
import { getOperation, operationSettled, type OperationView } from "../../api/operations.ts";
import { errorBox as sharedErrorBox, refuseOf } from "../../ui/refusal.ts";
import { windowManager } from "../../wm/windowManager.ts";
import { formatBytes } from "./format.ts";
import type { WindowRecord } from "../../wm/types.ts";

/** The app's own catalog keys (the fragment-parity pin mirrors
 * dashboardApp: every dupefind.* key resolves in BOTH locales). */
export const DUPEFIND_COPY_KEYS: readonly CatalogKey[] = (Object.keys(en) as CatalogKey[]).filter(
  (k) => k.startsWith("dupefind."),
);

/** dupefind-local DOM builder (the dashboardApp shape: typed tag,
 * verbatim attributes, optional textContent). */
function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  attrs: Record<string, string> = {},
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  if (text !== undefined) node.textContent = text;
  return node;
}

/** The catalog's interpolation convention (i18n.ts keys carry {word}
 * placeholders; the filesApp call sites replace them inline). One helper
 * keeps every dupefind call site honest: a missing param renders as the
 * literal placeholder word — visible, never silently empty. */
function tfmt(key: CatalogKey, params: Record<string, string>): string {
  let text = t(key);
  for (const [k, v] of Object.entries(params)) text = text.replaceAll(`{${k}}`, v);
  return text;
}

/** Group/member page size per fetch (keyset reads stay bounded). */
const PAGE_LIMIT = 100;
/** The progress poll cadence. */
const POLL_MS = 1000;

export function renderDupefindApp(record: WindowRecord): HTMLElement {
  const root = el("div", { class: "dupefind-app", "data-testid": "dupefind-app" });
  const guard = { seq: 0 };
  let currentOp: OperationView | null = null;
  let pollTimer: number | null = null;
  let scanUid = "";
  // The report accumulators (the header total recomputes from the loaded
  // groups — a display arithmetic over server numbers, never a re-sum of
  // the server's own result_json wastedBytes... the result summary carries
  // the scan's authoritative total; page loads fill the same numbers).
  let lastCursor: string | undefined;

  const title = el("h2", { class: "dupefind-title" }, t("app.dupefind.title"));
  const rootsBox = el("div", { class: "dupefind-roots", "data-testid": "dupefind-roots" });
  const notice = el("div", { class: "dupefind-notice", "data-testid": "dupefind-notice" });
  const startBtn = el(
    "button",
    { class: "dupefind-start", "data-testid": "dupefind-start", disabled: "" },
    t("dupefind.action.start"),
  );
  const progress = el("div", { class: "dupefind-progress", "data-testid": "dupefind-progress", hidden: "" });
  const truncatedBar = el("div", { class: "dupefind-truncated", "data-testid": "dupefind-truncated", hidden: "" });
  const summary = el("div", { class: "dupefind-summary", "data-testid": "dupefind-summary", hidden: "" });
  const groupsBox = el("div", { class: "dupefind-groups", "data-testid": "dupefind-groups" });
  const loadMoreBtn = el(
    "button",
    { class: "dupefind-more", "data-testid": "dupefind-more", hidden: "" },
    t("dupefind.action.more"),
  );

  root.append(title, rootsBox, notice, startBtn, progress, truncatedBar, summary, groupsBox, loadMoreBtn);

  const keepSeqByGroup = new Map<number, number>();

  function selectedRootIds(): string[] {
    return [...rootsBox.querySelectorAll<HTMLInputElement>('input[data-testid="dupefind-root-check"]:checked')]
      .map((c) => c.dataset["rootId"] ?? "")
      .filter((id) => id !== "");
  }

  function refreshStartEnabled(): void {
    if (selectedRootIds().length > 0 && currentOp === null) {
      startBtn.removeAttribute("disabled");
    } else {
      startBtn.setAttribute("disabled", "");
    }
  }

  async function loadRoots(): Promise<void> {
    const seq = ++guard.seq;
    try {
      const { roots } = await listDupefindRoots();
      if (seq !== guard.seq) return;
      rootsBox.replaceChildren(el("div", { class: "dupefind-roots-title" }, t("dupefind.roots.title")));
      if (roots.length === 0) {
        rootsBox.append(
          el("div", { class: "dupefind-empty", "data-testid": "dupefind-roots-empty" }, t("dupefind.roots.empty")),
        );
        return;
      }
      for (const r of roots) {
        const row = el("label", { class: "dupefind-root-row", "data-testid": "dupefind-root-row" });
        const check = el("input", { type: "checkbox", "data-testid": "dupefind-root-check" });
        check.dataset["rootId"] = r.id;
        check.addEventListener("change", refreshStartEnabled);
        row.append(
          check,
          el("span", { class: "dupefind-root-name", "data-testid": "dupefind-root-name" }, r.name),
          el("span", { class: "dupefind-root-id" }, r.id),
        );
        rootsBox.append(row);
      }
      refreshStartEnabled();
    } catch (err) {
      if (seq !== guard.seq) return;
      notice.replaceChildren(sharedErrorBox("dupefind-roots-error", refuseOf(err)));
    }
  }

  async function startScan(): Promise<void> {
    const ids = selectedRootIds();
    if (ids.length === 0) return;
    notice.replaceChildren();
    startBtn.setAttribute("disabled", "");
    try {
      const op = await submitDupefindScan({ rootIds: ids });
      if (op.kind !== DUPEFIND_SCAN_KIND) {
        // Wire drift is a contract break, not data — surface it, never
        // proceed on it (the operations client's requireEnvelope discipline).
        notice.replaceChildren(sharedErrorBox("dupefind-wire-error", refuseOf(new Error(`dupefind: operation kind ${op.kind}`))));
        refreshStartEnabled();
        return;
      }
      currentOp = op;
      scanUid = op.uid;
      showProgress(op);
      pollOperation(op.uid);
    } catch (err) {
      notice.replaceChildren(sharedErrorBox("dupefind-submit-error", refuseOf(err)));
      refreshStartEnabled();
    }
  }

  function showProgress(op: OperationView): void {
    progress.removeAttribute("hidden");
    progress.replaceChildren(
      el("span", { "data-testid": "dupefind-progress-state" }, op.state),
      el(
        "span",
        { "data-testid": "dupefind-progress-count" },
        op.progressTotal > 0 ? `${op.progressDone}/${op.progressTotal}` : String(op.progressDone),
      ),
    );
  }

  function pollOperation(uid: string): void {
    if (pollTimer !== null) {
      window.clearTimeout(pollTimer);
      pollTimer = null;
    }
    const tick = async (): Promise<void> => {
      if (currentOp === null || currentOp.uid !== uid) return;
      try {
        const op = await getOperation(uid);
        if (currentOp === null || currentOp.uid !== uid) return;
        currentOp = op;
        showProgress(op);
        if (!operationSettled(op)) {
          pollTimer = window.setTimeout(tick, POLL_MS);
          return;
        }
        onSettled(op);
      } catch {
        // An observation failure keeps the poll alive: determinism is the
        // operations face's classification; the report view simply keeps
        // observing until the row settles or the window closes.
        pollTimer = window.setTimeout(tick, POLL_MS);
      }
    };
    pollTimer = window.setTimeout(tick, POLL_MS);
  }

  function onSettled(op: OperationView): void {
    progress.setAttribute("hidden", "");
    if (op.state !== "succeeded") {
      // failed / cancelled / interrupted: the row's own words and message
      // render verbatim (诚实呈现); starting a new scan stays available.
      notice.replaceChildren(
        el(
          "div",
          { "data-testid": "dupefind-settled-error" },
          `${op.state}${op.errorMessage ? `: ${op.errorMessage}` : ""}`,
        ),
      );
      currentOp = null;
      refreshStartEnabled();
      return;
    }
    currentOp = null;
    refreshStartEnabled();
    lastCursor = undefined;
    keepSeqByGroup.clear();
    groupsBox.replaceChildren();
    summary.replaceChildren();
    truncatedBar.setAttribute("hidden", "");
    const result = dupefindResultOf(op);
    if (result) {
      renderSummary(result);
    }
    void loadGroups(op.uid);
  }

  function renderSummary(result: DupefindScanResult): void {
    if (result.truncated) {
      truncatedBar.removeAttribute("hidden");
      truncatedBar.replaceChildren(
        el(
          "span",
          { "data-testid": "dupefind-truncated-word" },
          tfmt("dupefind.truncated.banner", { by: result.truncatedBy ?? "" }),
        ),
      );
    }
    summary.removeAttribute("hidden");
    const engineChildren: HTMLElement[] = [];
    if (result.engine !== undefined) {
      engineChildren.push(
        el(
          "span",
          { "data-testid": "dupefind-summary-engine" },
          t("dupefind.summary.engine")
            .replace("{engine}", result.engine)
            .replace("{version}", result.fclonesVersion ?? ""),
        ),
      );
    }
    summary.replaceChildren(
      ...engineChildren,
      el(
        "span",
        { "data-testid": "dupefind-summary-groups" },
        tfmt("dupefind.summary.groups", { count: String(result.groupsFound) }),
      ),
      el(
        "span",
        { "data-testid": "dupefind-summary-wasted" },
        tfmt("dupefind.summary.wasted", { bytes: formatBytes(result.wastedBytes) }),
      ),
      el(
        "span",
        { "data-testid": "dupefind-summary-walked" },
        tfmt("dupefind.summary.walked", { count: String(result.filesWalked) }),
      ),
      el(
        "span",
        { "data-testid": "dupefind-summary-skipped" },
        tfmt("dupefind.summary.skipped", { count: String(result.skippedNonRegular) }),
      ),
    );
  }

  async function loadGroups(uid: string): Promise<void> {
    const seq = ++guard.seq;
    loadMoreBtn.setAttribute("hidden", "");
    try {
      const page = await listDupefindScanGroups(uid, {
        ...(lastCursor !== undefined ? { cursor: lastCursor } : {}),
        limit: PAGE_LIMIT,
      });
      if (seq !== guard.seq) return;
      for (const g of page.groups) {
        keepSeqByGroup.set(g.seq, g.keepSeq);
        groupsBox.append(renderGroupRow(uid, g));
      }
      lastCursor = page.nextCursor;
      if (!page.complete) {
        loadMoreBtn.removeAttribute("hidden");
      }
    } catch (err) {
      if (seq !== guard.seq) return;
      notice.replaceChildren(sharedErrorBox("dupefind-groups-error", refuseOf(err)));
    }
  }

  function renderGroupRow(uid: string, g: DupefindGroup): HTMLElement {
    const row = el("div", { class: "dupefind-group", "data-testid": "dupefind-group-row" });
    const head = el("div", { class: "dupefind-group-head" });
    head.append(
      el("span", { "data-testid": "dupefind-group-wasted" }, tfmt("dupefind.group.wasted", { bytes: formatBytes(g.wastedBytes) })),
      el("span", { "data-testid": "dupefind-group-count" }, tfmt("dupefind.group.count", { count: String(g.count) })),
      el("span", { "data-testid": "dupefind-group-size" }, tfmt("dupefind.group.size", { bytes: formatBytes(g.size) })),
    );
    row.append(head);
    const membersBox = el("div", { class: "dupefind-members", "data-testid": "dupefind-members", hidden: "" });
    const toggle = el(
      "button",
      { class: "dupefind-group-toggle", "data-testid": "dupefind-group-toggle" },
      t("dupefind.group.show"),
    );
    let membersLoaded = false;
    toggle.addEventListener("click", () => {
      const collapsed = membersBox.hasAttribute("hidden");
      if (collapsed) {
        membersBox.removeAttribute("hidden");
        toggle.textContent = t("dupefind.group.hide");
        if (!membersLoaded) {
          membersLoaded = true;
          void loadMembers(uid, g.seq, membersBox);
        }
      } else {
        membersBox.setAttribute("hidden", "");
        toggle.textContent = t("dupefind.group.show");
      }
    });
    row.append(toggle, membersBox);
    return row;
  }

  async function loadMembers(uid: string, groupSeq: number, box: HTMLElement): Promise<void> {
    let cursor: string | undefined;
    let more = true;
    while (more) {
      const page = await listDupefindScanMembers(uid, groupSeq, {
        ...(cursor !== undefined ? { cursor } : {}),
        limit: PAGE_LIMIT,
      });
      for (const m of page.members) {
        box.append(renderMemberRow(m, groupSeq));
      }
      cursor = page.nextCursor;
      more = !page.complete;
    }
  }

  function renderMemberRow(m: DupefindMember, groupSeq: number): HTMLElement {
    const row = el("div", { class: "dupefind-member", "data-testid": "dupefind-member-row" });
    if (keepSeqByGroup.get(groupSeq) === m.seq) {
      // keepSeq suggestion marker: display only (zero cleanup semantics —
      // 首版只报告,naslo-zplfk ④).
      row.classList.add("dupefind-member-keep");
      row.append(el("span", { "data-testid": "dupefind-keep-badge" }, t("dupefind.keep.badge")));
    }
    row.append(
      el("span", { "data-testid": "dupefind-member-root" }, m.rootId),
      el("span", { "data-testid": "dupefind-member-path" }, m.relPath),
      el("span", { "data-testid": "dupefind-member-size" }, formatBytes(m.size)),
    );
    return row;
  }

  startBtn.addEventListener("click", () => void startScan());
  loadMoreBtn.addEventListener("click", () => {
    if (currentOp === null && lastCursor !== undefined) {
      void loadGroups(scanUid);
    }
  });

  const localeUnsub = languageStore.subscribe(() => {
    title.textContent = t("app.dupefind.title");
    startBtn.textContent = t("dupefind.action.start");
    loadMoreBtn.textContent = t("dupefind.action.more");
  });

  // Init: paint the roots face.
  void loadRoots();
  // Cleanup rides the window-manager membership (the dashboardApp
  // precedent): when this record leaves the wm, the poll loop and the
  // locale subscription must not outlive the window.
  let torn = false;
  function teardown(): void {
    if (torn) return;
    torn = true;
    if (pollTimer !== null) {
      window.clearTimeout(pollTimer);
      pollTimer = null;
    }
    localeUnsub();
    unsubWm();
  }
  const unsubWm = windowManager.subscribe(() => {
    if (!windowManager.getState().windows.some((w) => w.id === record.id)) teardown();
  });

  return root;
}
