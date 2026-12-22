/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  getFtpsftpObservation,
  listFtpsftpUsers,
  setFtpsftpUser,
  clearFtpsftpUser,
  type FtpsftpObservationView,
  type FtpsftpUsersView,
} from "../../api/ftpsftp.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { isReauthenticationCancelled } from "../../api/reauth.ts";
import { isSurfaceAbsent } from "../../api/managerPlane.ts";
import {
  backendChoiceNode,
  loadProtocolBackends,
  type ProtocolBackend,
} from "./instancePicker.ts";
import { factPanel, factRow, tableFlow } from "./planeChrome.ts";
import {
  captureOpenFolds,
  cardFold,
  combineTones,
  protocolCard,
  protocolCardHead,
  statusBadge,
  statusGrid,
  type StatusCell,
} from "./protocolCard.ts";
import { axisStatus } from "../protocolStatus.ts";
import {
  protocolAccountStatusLabel,
  protocolAvailabilityLabel,
  protocolOutcomeLabel,
  protocolReceiptStateLabel,
} from "../protocolLabels.ts";

/** The receipt words of the LAST write (kept out of the observation
 * state on purpose: the receipt is the write's answer, the observation
 * is the plane's truth). */
interface ApplyShape {
  state: string;
  detail?: string;
}

/** Renders the FTP/SFTP plane into `root` (fresh on tab switch / locale
 * change; the caller owns the node).
 *
 * naslo-mu545 (实例内部化): the plane resolves the provider's registered
 * backend itself and observes it on mount. naslo-gn1de (协议卡): the card
 * head carries the protocol name, the provider select (visible even with
 * one provider, disabled) and the status badge; the four evidence axes
 * collapse into a 2×2 status grid; every form, the account list, the
 * supply form and the receipts fold away behind summaries. The uid,
 * creation word and identity state never render. */
export function renderFtpsftpPlane(root: HTMLElement): void {
  let observation: FtpsftpObservationView | null = null;
  let users: FtpsftpUsersView | null = null;
  let obsError: Refusal | null = null;
  let observing = false;
  // The backend this plane is observing (INTERNAL uid; never rendered).
  let selectedUid = "";
  let lastApply: ApplyShape | null = null;
  let applyShown = false;
  // Which folds the operator opened; captured before each re-render so a
  // read-back never collapses the form under their hands.
  let openFolds = new Set<string>();
  // The in-progress supply typing, snapshotted before re-render (the
  // sharingView formState precedent).
  interface SupplyState {
    username: string | null;
    password: string | null;
    keys: string | null;
  }
  let supplyState: SupplyState | null = null;
  let supplyError: Refusal | null = null;
  let supplying = false;
  let withdrawing: string | null = null;
  // Set ONCE when the backend answered an unenveloped 404 (the route is not
  // wired in this deployment). It never clears: a capability absence is a
  // standing fact of this page load, so later renders keep the empty state
  // instead of falling back to a form that can only fail again.
  let surfaceAbsent = false;
  // The provider's registered backends, resolved once per mount (null =
  // still loading). A typed refusal of the resolution renders verbatim —
  // never a fabricated backend list and never a capability claim.
  let backends: ProtocolBackend[] | null = null;
  let backendsError: Refusal | null = null;

  function render(): void {
    openFolds = captureOpenFolds(root);
    supplyState = {
      username: prevValue("ftpsftp-supply-username"),
      password: null, // never re-display a secret
      keys: prevValue("ftpsftp-supply-keys"),
    };
    root.replaceChildren();
    renderPlane();
  }

  function prevValue(testid: string): string | null {
    const node = root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
    return node === null ? null : node.value;
  }

  function renderPlane(): void {
    const card = protocolCard("ftpsftp");
    const { head, providerSlot, badgeSlot } = protocolCardHead(
      "ftpsftp", "protocols.ftpsftp.title", t("protocols.ftpsftp.title"));
    card.append(head);
    // One short line: what this card serves and where the restart lives.
    card.append(el("p", { class: "settings-scope", "data-testid": "ftpsftp-source",
      "data-i18n": "protocols.ftpsftp.source" }, t("protocols.ftpsftp.source")));

    if (surfaceAbsent) {
      // The capability empty state replaces the whole card body; only the
      // protocol name and its one-line scope stay above it.
      renderSurfaceAbsent(card);
      root.append(card);
      return;
    }

    if (backendsError !== null) {
      // The backend resolution itself was refused (typed): say so
      // verbatim. Nothing is observed and no control is invented.
      providerSlot.append(errorBox("ftpsftp-backends-error", backendsError));
      badgeSlot.append(statusBadge("ftpsftp-status-badge", "error"));
      root.append(card);
      return;
    }
    if (backends === null) {
      providerSlot.append(el("p", { class: "settings-empty", "data-testid": "ftpsftp-loading",
        "data-i18n": "settings.common.loading" }, t("settings.common.loading")));
      root.append(card);
      return;
    }
    if (backends.length === 0) {
      // No backend is registered for this protocol in this deployment:
      // the honest capability empty state, not a form that can only fail.
      renderSurfaceAbsent(card);
      root.append(card);
      return;
    }

    const provider = backendChoiceNode("ftpsftp", backends, selectedUid,
      (uid) => void observeInstance(uid));
    if (provider !== null) providerSlot.append(provider);

    const cells = observation === null ? null : observationCells(observation);
    badgeSlot.append(statusBadge("ftpsftp-status-badge",
      cells === null ? "pending" : combineTones(cells.map((c) => c.tone))));

    if (obsError !== null) card.append(errorBox("ftpsftp-obs-error", obsError));
    if (observation === null) {
      if (obsError === null) {
        card.append(el("p", { class: "settings-empty", "data-testid": "ftpsftp-observing",
          "data-i18n": "settings.common.loading" }, t("settings.common.loading")));
      }
      root.append(card);
      return;
    }

    card.append(statusGrid("ftpsftp", cells ?? []));

    // Folds: the account list + supply form, then the evidence detail.
    const accountsOpen = openFolds.has("accounts") || applyShown;
    const accounts = cardFold("ftpsftp", "accounts", "protocols.fold.accounts", accountsOpen);
    renderUsers(accounts);
    card.append(accounts);

    card.append(renderTechnicalFold());
    root.append(card);
  }

  /** The capability empty state: this deployment does not serve the
   * protocol face at all, so the page says so instead of offering a form
   * whose every submission can only fail. */
  function renderSurfaceAbsent(card: HTMLElement): void {
    const box = el("div", { class: "settings-empty", "data-testid": "ftpsftp-unavailable" });
    box.append(
      el("p", { "data-i18n": "protocols.plane.unavailable" }, t("protocols.plane.unavailable")),
      el("p", { "data-i18n": "protocols.plane.unavailable.hint" }, t("protocols.plane.unavailable.hint")),
    );
    card.append(box);
  }

  /** 2×2 status cells (naslo-gn1de): icon + short label + short result. The
   * full conclusion rides the cell's title; the raw wire word stays on
   * data-word; the evidence rows and technical folds live in the technical
   * fold. */
  function observationCells(o: FtpsftpObservationView): StatusCell[] {
    return [
      cell("ftpsftp-status-config", "protocols.axis.config", o.config.outcome, o.config.detail),
      cell("ftpsftp-status-users", "protocols.axis.users", o.users.outcome, o.users.detail),
      cell("ftpsftp-status-renderedConfig", "protocols.axis.renderedConfig", o.renderedConfig.outcome,
        o.renderedConfig.diagnosis, { expected: o.renderedConfig.expectedDigest, observed: o.renderedConfig.observedDigest }),
      cell("ftpsftp-status-renderedUsers", "protocols.axis.renderedUsers", o.renderedUsers.outcome,
        o.renderedUsers.diagnosis, { expected: o.renderedUsers.expectedDigest, observed: o.renderedUsers.observedDigest }),
    ];
  }

  /** The technical fold: the same evidence as rows — Availability, the
   * port bindings table and every axis with its backend detail + digests
   * behind the per-row 技术详情 fold. Default collapsed. */
  function renderTechnicalFold(): HTMLElement {
    const fold = cardFold("ftpsftp", "technical", "protocols.technicalDetails", openFolds.has("technical"));
    const o = observation!;
    const panel = factPanel("ftpsftp", t("protocols.plane.observation"), "protocols.plane.observation");
    panel.append(factRow("ftpsftp-availability-row", t("protocols.plane.availability"),
      protocolAvailabilityLabel(o.availability), o.availability,
      { valueTestid: "ftpsftp-availability", labelKey: "protocols.plane.availability" }));

    if (o.bindings.length > 0) {
      const table = el("table", { class: "settings-table", "data-testid": "ftpsftp-bindings" });
      const thead = el("thead");
      const hr = el("tr");
      // naslo-g30og: column headers read in user language (the raw words
      // were the wire's field names).
      for (const head of [
        ["protocols.ftpsftp.col.protocol", "protocol"],
        ["protocols.ftpsftp.col.address", "address"],
        ["protocols.ftpsftp.col.port", "port"],
        ["protocols.ftpsftp.col.outcome", "outcome"],
      ] as const) {
        hr.append(el("th", { class: "settings-mono", "data-i18n": head[0], "data-word": head[1] }, t(head[0])));
      }
      thead.append(hr);
      table.append(thead);
      const tbody = el("tbody");
      for (const b of o.bindings) {
        const tr = el("tr", { class: "settings-row", "data-testid": "ftpsftp-binding-row" });
        const outcome = el("td", { class: "settings-mono", "data-testid": "ftpsftp-binding-outcome",
          "data-word": b.outcome }, protocolOutcomeLabel(b.outcome));
        if (b.detail !== undefined) outcome.setAttribute("title", b.detail);
        tr.append(
          el("td", { class: "settings-mono" }, b.protocol),
          el("td", { class: "settings-mono" }, b.address),
          el("td", { class: "settings-mono" }, String(b.port)),
          outcome,
        );
        tbody.append(tr);
      }
      table.append(tbody);
      panel.append(tableFlow(table));
    }

    // The evidence axes (naslo-lv9gv): the labels are USER WORDS (never the
    // wire field names), the value is the humanized conclusion, and the
    // backend's English detail + digests ride the collapsed 技术详情 fold.
    panel.append(axisRow("ftpsftp-axis-config", "protocols.axis.config", o.config.outcome,
      o.config.detail));
    panel.append(axisRow("ftpsftp-axis-users", "protocols.axis.users", o.users.outcome,
      o.users.detail));
    panel.append(axisRow("ftpsftp-axis-renderedConfig", "protocols.axis.renderedConfig", o.renderedConfig.outcome,
      o.renderedConfig.diagnosis, {
        expected: o.renderedConfig.expectedDigest,
        observed: o.renderedConfig.observedDigest,
      }));
    panel.append(axisRow("ftpsftp-axis-renderedUsers", "protocols.axis.renderedUsers", o.renderedUsers.outcome,
      o.renderedUsers.diagnosis, {
        expected: o.renderedUsers.expectedDigest,
        observed: o.renderedUsers.observedDigest,
      }));
    fold.append(panel);
    // Standing restart fact: a running backend keeps serving the previous
    // configuration until the host supervisor restarts it. One short line,
    // inside the fold (never page chrome).
    fold.append(el("p", { class: "settings-scope", "data-testid": "ftpsftp-apply-restart",
      "data-i18n": "protocols.ftpsftp.restartPending" }, t("protocols.ftpsftp.restartPending")));
    return fold;
  }

  /** One evidence axis: localized label key + humanized value; the raw
   * backend detail/digests stay in the collapsed technical fold. */
  function axisRow(
    testid: string,
    labelKey: CatalogKey,
    outcome: string,
    detail: string | undefined,
    digests?: { expected?: string | undefined; observed?: string | undefined },
  ): HTMLElement {
    const copy = axisStatus(outcome, detail, digests);
    return factRow(testid, t(labelKey), copy.shown, outcome,
      { labelKey, technical: copy.technical });
  }

  /** One 2×2 cell from an axis outcome. */
  function cell(
    testid: string,
    labelKey: CatalogKey,
    outcome: string,
    detail: string | undefined,
    digests?: { expected?: string | undefined; observed?: string | undefined },
  ): StatusCell {
    const copy = axisStatus(outcome, detail, digests);
    return {
      testid,
      labelKey,
      label: t(labelKey),
      short: copy.short,
      detail: copy.shown,
      tone: copy.tone,
      wire: outcome,
    };
  }

  /** The account fold body: the dump projection (by name, never a uid), the
   * pending list, the supply form and the last apply receipt. */
  function renderUsers(fold: HTMLElement): void {
    const u = users;
    if (u === null) return;
    const box = el("div", { class: "settings-subsection", "data-testid": "ftpsftp-users" });
    // The summary carries the count: 「服务账号 (2)」. naslo-9o28c: the
    // count lives in a CHILD span — overwriting summary.textContent
    // clobbered the data-i18n binding (an applyI18n pass then dropped the
    // count on locale switch); the label span carries data-i18n instead.
    const summary = fold.querySelector("summary");
    if (summary !== null) {
      summary.removeAttribute("data-i18n");
      summary.replaceChildren(
        el("span", { class: "protocol-fold-label", "data-i18n": "protocols.fold.accounts" },
          t("protocols.fold.accounts")),
        el("span", { class: "protocol-fold-count", "data-testid": "ftpsftp-fold-accounts-count",
          "data-count": String(u.users.length) }, ` (${u.users.length})`),
      );
    }

    if (u.users.length === 0) {
      box.append(el("p", { class: "settings-empty", "data-testid": "ftpsftp-users-empty",
        "data-i18n": "protocols.ftpsftp.usersEmpty" },
      t("protocols.ftpsftp.usersEmpty")));
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "ftpsftp-users-list" });
      const thead = el("thead");
      const hr = el("tr");
      for (const head of [
        ["protocols.ftpsftp.col.username", "username"],
        ["protocols.ftpsftp.col.status", "status"],
        ["protocols.ftpsftp.col.display", "display"],
      ] as const) {
        hr.append(el("th", { class: "settings-mono", "data-i18n": head[0], "data-word": head[1] }, t(head[0])));
      }
      hr.append(el("th", { class: "settings-mono" }));
      thead.append(hr);
      table.append(thead);
      const tbody = el("tbody");
      for (const user of u.users) {
        const tr = el("tr", { class: "settings-row", "data-testid": "ftpsftp-user-row",
          "data-username": user.username });
        // display "" + mappable=false renders the custom word — the
        // server's presentation ruling, never a product token (§6.1).
        const display = user.display === "" && !user.mappable
          ? el("span", { class: "settings-mono", "data-testid": "ftpsftp-user-display",
            "data-custom": "true" }, t("protocols.ftpsftp.custom"))
          : el("span", { class: "settings-mono", "data-testid": "ftpsftp-user-display" }, user.display);
        tr.append(
          el("td", { class: "settings-mono" }, user.username),
          el("td", { class: "settings-mono", "data-testid": "ftpsftp-user-status",
            "data-word": user.status }, protocolAccountStatusLabel(user.status)),
        );
        const displayCell = el("td", {});
        displayCell.append(display);
        tr.append(displayCell);
        const actionCell = el("td", {});
        const withdraw = el("button", { type: "button", class: "settings-action settings-action-danger",
          "data-testid": "ftpsftp-user-withdraw" },
        withdrawing === user.username ? t("protocols.ftpsftp.withdrawing") : t("protocols.ftpsftp.withdraw"));
        withdraw.disabled = withdrawing !== null;
        withdraw.addEventListener("click", () => void withdrawSupply(user.username));
        actionCell.append(withdraw);
        tr.append(actionCell);
        tbody.append(tr);
      }
      table.append(tbody);
      box.append(tableFlow(table));
    }

    if (u.pending.length > 0) {
      const pending = el("p", { class: "settings-scope", "data-testid": "ftpsftp-pending",
        "data-i18n": "protocols.ftpsftp.pending" }, t("protocols.ftpsftp.pending"));
      pending.append(el("span", { class: "settings-mono", "data-testid": "ftpsftp-pending-names" },
        u.pending.join(", ")));
      box.append(pending);
    }

    renderSupplyForm(box);
    if (supplyError !== null) box.append(errorBox("ftpsftp-supply-error", supplyError));
    if (applyShown) renderApplyReceipt(box);

    if (u.pending.length > 0) {
      // The pending names are an account fact, not prose: keep them on the
      // summary line too so the collapsed fold still tells the count
      // (naslo-9o28c: same child-span shape — data-i18n stays on the label).
      const summary = fold.querySelector("summary");
      const count = summary?.querySelector('[data-testid="ftpsftp-fold-accounts-count"]');
      if (count !== null && count !== undefined) {
        count.textContent = ` (${u.users.length}+${u.pending.length})`;
        count.setAttribute("data-count", `${u.users.length}+${u.pending.length}`);
      }
    }
    fold.append(box);
  }

  function renderSupplyForm(box: HTMLElement): void {
    const form = el("form", { class: "settings-form", "data-testid": "ftpsftp-supply-form" });
    form.append(el("h5", { "data-i18n": "protocols.ftpsftp.supplyTitle" }, t("protocols.ftpsftp.supplyTitle")));
    const username = el("input", { type: "text", "data-testid": "ftpsftp-supply-username",
      autocomplete: "off" });
    username.setAttribute("aria-label", t("protocols.ftpsftp.supplyUsername"));
    username.value = supplyState?.username ?? "";
    const password = el("input", { type: "password", "data-testid": "ftpsftp-supply-password",
      autocomplete: "new-password" });
    password.setAttribute("aria-label", t("protocols.ftpsftp.supplyPassword"));
    // The password is never re-displayed after a re-render (a snapshot
    // would round-trip the secret through component state for nothing).
    const keys = el("input", { type: "text", "data-testid": "ftpsftp-supply-keys", autocomplete: "off" });
    keys.setAttribute("aria-label", t("protocols.ftpsftp.supplyKeys"));
    keys.value = supplyState?.keys ?? "";
    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "ftpsftp-supply-submit" },
    supplying ? t("protocols.ftpsftp.supplying") : t("protocols.ftpsftp.supply"));
    submit.disabled = supplying;
    // Visible labels, not just aria-labels (naslo-lonbb): three bare boxes
    // gave the operator no on-screen hint about what to type. Same
    // label-wraps-control shape the Gerbera/S3 forms already use.
    form.append(
      labeled(t("protocols.ftpsftp.supplyUsername"), username),
      labeled(t("protocols.ftpsftp.supplyPassword"), password),
      labeled(t("protocols.ftpsftp.supplyKeys"), keys),
      submit,
    );
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void supply(username.value.trim(), password.value, keys.value);
    });
    box.append(form);
  }

  /** Visible label wrapping its control — the same shape the Gerbera and
   * S3 gateway forms use, so the three planes read alike. */
  function labeled(label: string, input: HTMLElement): HTMLElement {
    const wrap = el("label", { class: "settings-label" }, label);
    wrap.append(input);
    return wrap;
  }

  function renderApplyReceipt(box: HTMLElement): void {
    // The receipt of the LAST write: the words ride verbatim off the edit
    // view's apply half (kept out of the observation state on purpose).
    if (lastApply === null) return;
    const receipt = el("div", { class: "settings-factlist", "data-testid": "ftpsftp-apply-receipt",
      "data-state": lastApply.state });
    receipt.append(el("h5", { "data-i18n": "protocols.ftpsftp.applyTitle" }, t("protocols.ftpsftp.applyTitle")));
    receipt.append(factRow("ftpsftp-apply-state-row", t("protocols.receipt.state"),
      protocolReceiptStateLabel(lastApply.state),
      lastApply.state, { valueTestid: "ftpsftp-apply-state", labelKey: "protocols.receipt.state" }));
    if (lastApply.detail !== undefined && lastApply.detail !== "") {
      receipt.append(el("div", { class: "settings-mono" }, lastApply.detail));
    }
    box.append(receipt);
  }

  /* --- data ------------------------------------------------------------- */
  /** Observes one backend (the uid stays internal — it only reaches the
   * wire and the select's option values). */
  async function observeInstance(uid: string): Promise<void> {
    if (observing || uid === "") return;
    observing = true;
    obsError = null;
    selectedUid = uid;
    render();
    try {
      const [o, u] = await Promise.all([
        getFtpsftpObservation(uid),
        listFtpsftpUsers(uid),
      ]);
      observing = false;
      observation = o;
      users = u;
      applyShown = false;
      render();
    } catch (e) {
      observing = false;
      if (isSurfaceAbsent(e)) {
        // Route absent (no envelope): the face is not part of this
        // deployment. Switch the plane to the capability empty state and
        // keep it there — no automatic retry, no form.
        surfaceAbsent = true;
        observation = null;
        users = null;
        obsError = null;
        render();
        return;
      }
      obsError = refuseOf(e);
      render();
    }
  }

  async function supply(username: string, password: string, keysRaw: string): Promise<void> {
    if (supplying || selectedUid === "" || username === "") return;
    const keys = keysRaw.split("\n").map((k) => k.trim()).filter((k) => k !== "");
    const body: { password?: string; publicKeys?: string[] } = {};
    if (password !== "") body.password = password;
    if (keys.length > 0) body.publicKeys = keys;
    supplying = true;
    supplyError = null;
    render();
    try {
      const view = await setFtpsftpUser(selectedUid, username, body);
      supplying = false;
      lastApply = { state: view.apply.state, ...(view.apply.detail !== undefined ? { detail: view.apply.detail } : {}) };
      applyShown = true;
      await reobserve();
    } catch (e) {
      supplying = false;
      // A cancelled step-up is not a failure: the operator closed the prompt,
      // nothing was written, and the plane returns to its previous state.
      if (isReauthenticationCancelled(e)) {
        render();
        return;
      }
      supplyError = refuseOf(e);
      render();
    }
  }

  async function withdrawSupply(username: string): Promise<void> {
    if (withdrawing !== null || selectedUid === "") return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("protocols.ftpsftp.withdrawConfirm").replace("{username}", username),
    });
    if (!ok) return;
    withdrawing = username;
    supplyError = null;
    render();
    try {
      const view = await clearFtpsftpUser(selectedUid, username);
      withdrawing = null;
      lastApply = { state: view.apply.state, ...(view.apply.detail !== undefined ? { detail: view.apply.detail } : {}) };
      applyShown = true;
      await reobserve();
    } catch (e) {
      withdrawing = null;
      if (isReauthenticationCancelled(e)) {
        render();
        return;
      }
      supplyError = refuseOf(e);
      render();
    }
  }

  /** 写后必观察: the receipt says the write landed — the fresh observation
   * + users read-back is what the plane renders next. */
  async function reobserve(): Promise<void> {
    try {
      const [o, u] = await Promise.all([
        getFtpsftpObservation(selectedUid),
        listFtpsftpUsers(selectedUid),
      ]);
      observation = o;
      users = u;
      obsError = null;
    } catch (e) {
      obsError = refuseOf(e);
    }
    render();
  }

  render();
  // The provider's registered backends resolve once per mount (the
  // registry's provider word for the FTP/SFTP backend is "sftpgo"); the
  // first backend is observed immediately — no operator input.
  void loadProtocolBackends("sftpgo").then(({ backends: loaded, surfaceAbsent: absent }) => {
    if (absent) {
      // The sharing face answered an unenveloped 404: the route is not
      // part of this deployment. The capability empty state replaces the
      // plane — no automatic retry.
      surfaceAbsent = true;
      render();
      return;
    }
    backends = loaded;
    render();
    if (loaded.length > 0) void observeInstance(loaded[0]!.uid);
  }).catch((e: unknown) => {
    backendsError = refuseOf(e);
    render();
  });
}
