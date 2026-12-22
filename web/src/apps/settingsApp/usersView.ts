/*
 * Users & groups management view (naslo-hm4.6, qna/02 §B14/§C6/§C16/C17;
 * architecture.md §6.1) over api/identityAdmin.ts (internal/api/
 * identity_admin.go — the wire contract; this file only renders).
 *
 * Layout: four sections —
 *   1. Users: the NORMAL list is USER rows only (App Identity never mixes
 *      into it, §B14; system accounts are not principals — they live on
 *      the host-users observe face, advanced there too). Every row shows
 *      its SOURCE verbatim-honestly (§C6: LOCAL → NAS-managed label,
 *      LINUX_LOCAL → Linux local; unknown values render verbatim, never
 *      invented labels), lifecycle state, product role (absent role
 *      renders as its own fact — "no role" ≠ USER), and the credential
 *      fact (false = no local password — the imported identity cannot
 *      log in until credentials are established). Row actions: grant
 *      ADMIN/USER role, disable/enable (confirmed), establish/reset the
 *      local password (inline field; the password never renders anywhere
 *      after submit).
 *   2. Advanced identities: a collapsed <details> — expanding it is the
 *      EXPLICIT advanced choice (§B14) and only then fetches
 *      includeApp=true. APP rows render read-only; there are no
 *      invented app actions here.
 *   3. Groups: list, create, per-group members (view / add user /
 *      remove). Membership edits ride the same admin gate server-side.
 *   4. Login-limit recovery (naslo-6l3zh): the admin unlock for a shared
 *      pure-IP rate-limit key behind a reverse proxy — confirmed clear
 *      with the {cleared} observation rendered in place (the uig20 verb's
 *      product entry; requestSensitive step-up under
 *      identity.login_limit.clear).
 *
 * Deletion face (naslo-zgx.1, §C13/§C14): LOCAL rows delete through an
 * inline panel — the verbatim data-holdings list first, then an explicit
 * TRANSFER/RETAIN/CONFIRM disposition (no mode preselected: the gate
 * defaults to refuse; the submit rides the strong-tier confirm that types
 * the user name). LINUX_LOCAL rows are never deleted from naslo (§C14: the
 * host account owns the identity truth) — their action is "mark invalid"
 * (TOMBSTONED via the invalidation verb; references stay for repair).
 *
 * Discipline: server refusals render in place verbatim (errorBox +
 * formatRefusal); exactly one submit per action, the list re-reads after
 * every settled write (写后必观察), in-flight responses are dropped by
 * the seq guard — never applied to a stale view (sessionsView pattern).
 * Lifecycle: the shell (settingsApp.ts) re-renders this view on locale
 * switches and drops it with the window.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  addGroupMember,
  createAccount,
  createGroup,
  deleteUser,
  establishUserCredential,
  getUserDeletionHoldings,
  invalidateUserIdentity,
  listGroupMembers,
  listGroups,
  listAccounts,
  removeGroupMember,
  setUserRole,
  clearLoginLimit,
  setUserState,
  supplySMBCredential,
  withdrawSMBCredential,
  type AccountDeletionLifecycle,
  type AccountDeletionConnectionScope,
  type DeleteUserMode,
  type Group,
  type SMBAccountEffect,
  type SMBDeletionGateState,
  type UserAccount,
  type UserDeletionHoldings,
} from "../../api/identityAdmin.ts";
import { isReauthenticationCancelled } from "../../api/reauth.ts";
import { notify } from "../../ui/notify.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";

/** Source display labels (§C6): the frozen wire vocabulary maps to
 * catalog keys; an unknown source value renders VERBATIM (never an
 * invented label — honest absence of a known label). */
const SOURCE_LABEL_KEYS: Record<string, CatalogKey> = {
  LOCAL: "users.source.LOCAL",
  LINUX_LOCAL: "users.source.LINUX_LOCAL",
  LDAP: "users.source.LDAP",
  AD: "users.source.AD",
};

const SMB_DELETION_GATE_KEYS: Record<SMBDeletionGateState, CatalogKey> = {
  NONE: "accounts.deleteLifecycle.gate.NONE",
  PLACEHOLDER: "accounts.deleteLifecycle.gate.PLACEHOLDER",
  ESTABLISHED: "accounts.deleteLifecycle.gate.ESTABLISHED",
  UNCERTAIN: "accounts.deleteLifecycle.gate.UNCERTAIN",
  DISABLED: "accounts.deleteLifecycle.gate.DISABLED",
  WITHDRAWN: "accounts.deleteLifecycle.gate.WITHDRAWN",
  UNKNOWN: "accounts.deleteLifecycle.gate.UNKNOWN",
};

const DELETION_CONNECTION_SCOPE_KEYS: Record<AccountDeletionConnectionScope, CatalogKey> = {
  SHARE: "accounts.deleteLifecycle.scope.SHARE",
  UNKNOWN: "accounts.deleteLifecycle.scope.UNKNOWN",
};

function catalogText(key: CatalogKey, values: Record<string, string>): string {
  let message = t(key);
  for (const [name, value] of Object.entries(values)) {
    message = message.replaceAll(`{${name}}`, value);
  }
  return message;
}

function renderProtocolDeletionLifecycle(panel: HTMLElement, lifecycle: AccountDeletionLifecycle): void {
  const yesNo = (value: boolean): string => t(value
    ? "accounts.deleteLifecycle.yes"
    : "accounts.deleteLifecycle.no");
  const lines: Array<[string, string]> = [
    ["account-delete-lifecycle-sessions", catalogText("accounts.deleteLifecycle.sessions", {
      count: String(lifecycle.activeNasloSessions),
    })],
    ["account-delete-lifecycle-disable", t(lifecycle.principalDisableRequired
      ? "accounts.deleteLifecycle.disableRequired"
      : "accounts.deleteLifecycle.alreadyDisabled")],
    ["account-delete-lifecycle-smb", catalogText("accounts.deleteLifecycle.smb", {
      required: yesNo(lifecycle.smbWithdrawalRequired),
      supplied: yesNo(lifecycle.smbSupplied),
      gate: t(SMB_DELETION_GATE_KEYS[lifecycle.smbGateState]),
    })],
    ["account-delete-lifecycle-connections", catalogText("accounts.deleteLifecycle.connections", {
      scope: t(DELETION_CONNECTION_SCOPE_KEYS[lifecycle.connectionTerminationScope]),
      others: yesNo(lifecycle.otherClientTreesMayBeDisconnected),
    })],
    ["account-delete-lifecycle-tombstone", catalogText("accounts.deleteLifecycle.tombstone", {
      identity: yesNo(lifecycle.unixIdentityBindingRetained),
      accountDeleted: yesNo(lifecycle.hostUnixAccountDeleted),
      filesDeleted: yesNo(lifecycle.filesDeleted),
    })],
  ];
  panel.append(el("p", { class: "settings-scope", "data-i18n": "accounts.deleteLifecycle" },
    t("accounts.deleteLifecycle")));
  for (const [testId, text] of lines) {
    panel.append(el("p", { class: "settings-scope", "data-testid": testId }, text));
  }
}

/** Frozen-vocabulary label maps (naslo-a7xx, qna/07 §I.3 — the §C6
 * source pattern extended to the rest of the identity vocabulary): a
 * known wire value renders its localized label; an UNKNOWN value renders
 * VERBATIM (never an invented label, never a masking rewrite). Product
 * words keep no keys at all (the SMB/NFS/WEBDAV protocol tokens live in
 * sharingView, untouched). Role rides the EXISTING main-catalog
 * users.role.* keys (they were already in the create form). */
const STATE_LABEL_KEYS: Record<string, CatalogKey> = {
  ACTIVE: "labels.userState.ACTIVE",
  DISABLED: "labels.userState.DISABLED",
  TOMBSTONED: "labels.userState.TOMBSTONED",
};

const GROUP_STATE_LABEL_KEYS: Record<string, CatalogKey> = {
  ACTIVE: "labels.groupState.ACTIVE",
  DISABLED: "labels.groupState.DISABLED",
};

const TYPE_LABEL_KEYS: Record<string, CatalogKey> = {
  USER: "labels.userType.USER",
  APP: "labels.userType.APP",
  PROTOCOL: "users.type.PROTOCOL",
};

const SMB_STAGE_LABEL_KEYS: Record<string, CatalogKey> = {
  "principal-state": "users.smb.stage.principalState",
  "principal-state-readback": "users.smb.stage.principalStateReadback",
  "unix-group": "users.smb.stage.unixGroup",
  "unix-user": "users.smb.stage.unixUser",
  "passdb-state": "users.smb.stage.passdbState",
  "passdb-absent": "users.smb.stage.passdbAbsent",
  "passdb-entry": "users.smb.stage.passdbEntry",
  "smb-configuration": "users.smb.stage.configuration",
  "smb-passdb-state": "users.smb.stage.passdbState",
  "smb-passdb-state-readback": "users.smb.stage.passdbReadback",
  "smb-supply-fact-readback": "users.smb.stage.supplyReadback",
  "smb-supply-state-readback": "users.smb.stage.supplyReadback",
  "smb-withdrawal-fact-readback": "users.smb.stage.withdrawalReadback",
  "smb-share-connections-terminated": "users.smb.stage.connections",
  "smb-credential-not-supplied": "users.smb.stage.noCredential",
};

const ROLE_LABEL_KEYS: Record<string, CatalogKey> = {
  USER: "users.role.USER",
  ADMIN: "users.role.ADMIN",
};

function stateLabel(state: string): string {
  const key = STATE_LABEL_KEYS[state];
  return key === undefined ? state : t(key);
}

function groupStateLabel(state: string): string {
  const key = GROUP_STATE_LABEL_KEYS[state];
  return key === undefined ? state : t(key);
}

function typeLabel(type: string): string {
  const key = TYPE_LABEL_KEYS[type];
  return key === undefined ? type : t(key);
}

function roleLabel(role: string): string {
  const key = ROLE_LABEL_KEYS[role];
  return key === undefined ? role : t(key);
}

function sourceLabel(source: string): string {
  const key = SOURCE_LABEL_KEYS[source];
  return key === undefined ? source : t(key);
}

function effectOutcomeLabel(outcome: string): string {
  switch (outcome) {
    case "SUCCEEDED": return t("users.smb.outcome.SUCCEEDED");
    case "FAILED": return t("users.smb.outcome.FAILED");
    case "UNCERTAIN": return t("users.smb.outcome.UNCERTAIN");
    default: return outcome;
  }
}

function effectStageLabel(stage: string): string {
  const key = SMB_STAGE_LABEL_KEYS[stage];
  return key === undefined ? stage : t(key);
}

function isSMBAccountEffect(value: unknown): value is SMBAccountEffect {
  return typeof value === "object" && value !== null &&
    "outcome" in value && "supplyOutcome" in value &&
    "configurationOutcome" in value && "connectionOutcome" in value;
}

function renderEffectNotice(action: string, result: SMBAccountEffect): HTMLElement {
  const section = el("section", { class: "settings-form", "data-testid": "smb-effect-result",
    "data-outcome": result.outcome, role: result.outcome === "SUCCEEDED" ? "status" : "alert" });
  section.append(el("strong", { "data-i18n": "users.smb.effectTitle" }, t("users.smb.effectTitle")));
  section.append(el("p", { "data-testid": "smb-effect-overall" },
    `${action}: ${effectOutcomeLabel(result.outcome)}`));
  const stages = el("ul", { "data-testid": "smb-effect-stages" });
  for (const [key, value] of [
    ["users.smb.effect.supply", result.supplyOutcome],
    ["users.smb.effect.configuration", result.configurationOutcome],
    ["users.smb.effect.connections", result.connectionOutcome],
  ] as [CatalogKey, string][]) {
    stages.append(el("li", { "data-testid": `smb-effect-${key.split(".").at(-1)}` },
      `${t(key)}: ${effectOutcomeLabel(value)}`));
  }
  section.append(stages);
  const completed = result.completed.length === 0
    ? t("users.smb.effect.noneCompleted")
    : result.completed.map(effectStageLabel).join(", ");
  section.append(el("p", { "data-testid": "smb-effect-completed" },
    `${t("users.smb.effect.completed")}: ${completed}`));
  if (result.detail !== undefined && result.detail !== "") {
    section.append(el("p", { class: "settings-scope", "data-testid": "smb-effect-detail" }, result.detail));
  }
  return section;
}

/** Attribute-selector escape for uid lookups. The domain mints uids from
 * the raw-URL base64 alphabet ([A-Za-z0-9_-], identity principal.go
 * isIDChar) — nothing here needs escaping in practice; the belt covers
 * unexpected values without depending on the CSS global (absent in some
 * DOM hosts). */
function attrEscape(v: string): string {
  return v.replace(/[^A-Za-z0-9_-]/g, (c) => `\\${c}`);
}

/** Renders the users & groups view into `root` (called fresh on every tab
 * switch and locale change; the caller owns the node). */
export function renderUsersView(root: HTMLElement): void {
  let users: UserAccount[] = [];
  let groups: Group[] = [];
  let listError: Refusal | null = null;
  let actionError: Refusal | null = null;
  let effectNotice: { action: string; result: SMBAccountEffect } | null = null;
  let loading = false;
  let busy = false;
  // Which control is in flight (its testid) while `busy` — the row button
  // renders the working label, every other write control only disables.
  let busyAction: string | null = null;
  // naslo-9o28c: the users section and the groups section each own their
  // create-form toggle — one shared flag made "Create user" pop the GROUP
  // form at the bottom of the page (and vice versa).
  let userCreateOpen = false;
  let groupCreateOpen = false;
  let seq = 0;
  // naslo-6l3zh: the login-limit clear's rendered observation — the
  // server's {cleared} count (null until a settled write; the observation
  // is the deleted-key count, not a success echo).
  let loginLimitCleared: number | null = null;

  function render(): void {
    root.replaceChildren();
    renderUsersSection();
    renderAdvancedSection();
    renderGroupsSection();
    renderLoginLimitSection();
  }

  // ---- section 1: users -------------------------------------------------

  function renderUsersSection(): void {
    const createBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": "users-create-toggle", "data-i18n": "users.createToggle" },
    t("users.createToggle"));
    createBtn.addEventListener("click", () => {
      userCreateOpen = !userCreateOpen;
      actionError = null;
      render();
    });
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "users-reload", "data-i18n": "users.reload" },
    t("users.reload"));
    reload.addEventListener("click", () => void load());
    root.append(pageHeader("users.title", { actions: [createBtn, reload] }));

    if (loading && users.length === 0 && listError === null) {
      root.append(skeleton("users-list-loading", { rows: 4 }));
    }
    if (userCreateOpen) renderCreateForm();
    if (actionError !== null) root.append(errorBox("users-action-error", actionError));
    if (effectNotice !== null) root.append(renderEffectNotice(effectNotice.action, effectNotice.result));
    if (listError !== null) root.append(errorBox("users-error", listError));

    const table = el("table", { class: "settings-table", "data-testid": "users-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of [
      "users.col.name",
      "users.col.type",
      "users.col.source",
      "users.col.state",
      "users.col.role",
      "users.col.credentials",
      "users.col.actions",
    ] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const user of users) {
      if (user.type === "APP") continue;
      tbody.append(userRow(user));
    }
    table.append(tbody);
    root.append(table);

    const visible = users.some((u) => u.type === "USER" || u.type === "PROTOCOL");
    if (!visible && listError === null && !loading) {
      root.append(el("p", { class: "settings-empty", "data-testid": "users-empty",
        "data-i18n": "users.empty" }, t("users.empty")));
    }
    root.append(el("p", { class: "settings-scope", "data-testid": "users-scope",
      "data-i18n": "users.scope" }, t("users.scope")));
  }

  function renderCreateForm(): void {
    // Real form carrier (naslo-fx4s): the browser's implicit Enter
    // submission rides the submit event — the same shape as the
    // sharing/storage forms.
    const form = el("form", { class: "settings-form", "data-testid": "users-create-form" });
    const nameInput = el("input", { type: "text", "data-testid": "users-create-name",
      placeholder: t("users.namePlaceholder") }) as HTMLInputElement;
    const nameLabel = el("label", { "data-i18n": "users.nameLabel" }, t("users.nameLabel"));
    const typeSelect = el("select", { "data-testid": "accounts-create-type" }) as HTMLSelectElement;
    for (const type of ["USER", "PROTOCOL"]) typeSelect.append(el("option", { value: type }, type));
    const typeLabel = el("label", { "data-i18n": "users.col.type" }, t("users.col.type"));
    const roleSelect = el("select", { "data-testid": "users-create-role" }) as HTMLSelectElement;
    for (const [value, key] of [
      ["", "users.role.none"],
      ["USER", "users.role.USER"],
      ["ADMIN", "users.role.ADMIN"],
    ] as [string, CatalogKey][]) {
      const opt = el("option", { value }, t(key));
      roleSelect.append(opt);
    }
    const roleLabel = el("label", { "data-i18n": "users.roleLabel" }, t("users.roleLabel"));
    typeSelect.addEventListener("change", () => {
      roleSelect.disabled = typeSelect.value === "PROTOCOL";
      if (roleSelect.disabled) roleSelect.value = "";
    });
    const submit = el("button", { type: "submit", class: "settings-action",
      "data-testid": "users-create-submit", "data-i18n": busy ? "users.working" : "users.create" },
      t(busy ? "users.working" : "users.create"));
    submit.disabled = busy;
    form.addEventListener("submit", (ev) => {
      ev.preventDefault(); // SPA stays put; the submit event is the one path
      if (busy) return;
      const name = nameInput.value;
      const type = typeSelect.value as "USER" | "PROTOCOL";
      const role = roleSelect.value;
      busy = true;
      busyAction = "users-create-submit";
      actionError = null;
      render();
      void (async () => {
        try {
          await createAccount(type === "USER"
            ? (role === "" ? { type, name } : { type, name, role: role as "USER" | "ADMIN" })
            : { type, name });
          userCreateOpen = false;
          notify(t("users.created"));
        } catch (e) {
          if (!isReauthenticationCancelled(e)) actionError = refuseOf(e);
        } finally {
          busy = false;
          await load();
        }
      })();
    });
    form.append(typeLabel, typeSelect, nameLabel, nameInput, roleLabel, roleSelect, submit);
    root.append(form);
  }

  function userRow(user: UserAccount): HTMLElement {
    const row = el("tr", { class: "settings-row", "data-testid": "user-row", "data-user-uid": user.uid });
    row.append(
      el("td", { class: "settings-mono" }, user.name),
      // naslo-9o28c: the frozen type word rides the same label map the
      // advanced table uses — an unknown value stays verbatim.
      el("td", { "data-testid": "account-type" }, typeLabel(user.type)),
      el("td", { "data-testid": "user-source" }, sourceLabel(user.source)),
      el("td", { class: "settings-mono", "data-testid": "user-state" }, stateLabel(user.state)),
    );
    // Role cell: absent role renders as its own fact (无角色 ≠ USER); a
    // frozen role rides its label, an unknown value stays verbatim.
    const roleCell = el("td", { "data-testid": "user-role" });
    roleCell.append(el("span", { class: "settings-mono" }, user.type === "USER"
      ? (user.role === undefined || user.role === "" ? t("users.role.none") : roleLabel(user.role))
      : "—"));
    row.append(roleCell);
    // Credential cell: the §6.1 structural fact, rendered honestly.
    const credCell = el("td", { "data-testid": "user-credentials" });
    if (user.type === "USER") {
      credCell.append(el("span", { "data-i18n": user.credentialEstablished ? "users.credential.yes" : "users.credential.no" },
        t(user.credentialEstablished ? "users.credential.yes" : "users.credential.no")));
    } else {
      credCell.append(el("span", {}, user.smbSupplied
        ? `${t("users.smb.label")}: ${user.smbGateState || t("users.smb.supplied")}`
        : t("users.smb.notSupplied")));
    }
    row.append(credCell);

    const actionsCell = el("td", { class: "settings-actions" });
    // Role grant: the two-role vocabulary (§C16/C17). The button offers
    // the role the user does NOT carry (absent counts as not-USER).
    if (user.type === "USER" && user.role !== "ADMIN") {
      actionsCell.append(actionButton("users.grantAdmin", "user-grant-admin", () =>
        void runWrite(() => setUserRole(user.uid, "ADMIN"), t("users.roleGranted"))));
    }
    if (user.type === "USER" && user.role !== "USER") {
      actionsCell.append(actionButton("users.grantUser", "user-grant-user", () =>
        void runWrite(() => setUserRole(user.uid, "USER"), t("users.roleGranted"))));
    }
    // 停用/启用 (confirmed; disable additionally revokes that user's
    // sessions server-side via the credential/lifecycle gates).
    if (user.state === "ACTIVE") {
      actionsCell.append(actionButton("users.disable", "user-disable", async () => {
        const ok = await confirmDialog({
          tier: "normal",
          titleKey: "confirm.normal.title",
          message: t(user.type === "PROTOCOL" ? "users.protocolDisableConfirm" : "users.disableConfirm"),
        });
        if (!ok) return;
        await runWrite(async () => {
          const result = await setUserState(user.uid, "DISABLED");
          if (user.type === "PROTOCOL" && !isSMBAccountEffect(result)) {
            throw new Error("Protocol state change returned no SMB effect receipt.");
          }
          return result;
        }, t(user.type === "PROTOCOL" ? "users.protocolDisabled" : "users.disabled"));
      }));
    } else if (user.state === "DISABLED") {
      actionsCell.append(actionButton("users.enable", "user-enable", () =>
        void runWrite(async () => {
          const result = await setUserState(user.uid, "ACTIVE");
          if (user.type === "PROTOCOL" && !isSMBAccountEffect(result)) {
            throw new Error("Protocol state change returned no SMB effect receipt.");
          }
          return result;
        }, t(user.type === "PROTOCOL" ? "users.protocolEnabled" : "users.enabled"))));
    }
    // Credential establishment: inline password field on demand; the
    // password is submitted once and never stored in view state.
    if (user.type === "USER") {
      actionsCell.append(actionButton("users.setPassword", "user-set-password", () => renderPasswordForm(user)));
    } else if (user.type === "PROTOCOL") {
      actionsCell.append(actionButton("users.setPassword", "protocol-set-smb-password", () => renderSMBPasswordForm(user)));
      if (user.smbSupplied) {
        actionsCell.append(el("button", { type: "button", "data-testid": "protocol-withdraw-smb",
          "data-i18n": "users.smb.withdraw" }, t("users.smb.withdraw")));
        actionsCell.lastElementChild?.addEventListener("click", async () => {
          // naslo-9o28c: withdrawing a stored credential breaks protocol
          // logins — the consequence is stated before the write, like the
          // other destructive verbs on this view.
          const ok = await confirmDialog({
            tier: "normal",
            titleKey: "confirm.normal.title",
            message: t("users.smb.withdrawConfirm"),
          });
          if (!ok) return;
          void runWrite(() => withdrawSMBCredential(user.uid), t("users.smb.withdrawn"));
        });
      }
    }
    // Deletion face (naslo-zgx.1, §C13/§C14): LOCAL users delete through
    // the holdings panel (explicit TRANSFER/RETAIN/CONFIRM resolution —
    // the gate defaults to refuse); LINUX_LOCAL users are NEVER deleted
    // from naslo (§C14: the host account owns the identity truth) — their
    // action is the invalidation verb (mark TOMBSTONED, keep references).
    if (user.type === "PROTOCOL") {
      actionsCell.append(actionButton("users.delete", "user-delete", () => {
        void renderDeletePanel(user);
      }));
    } else if (user.type === "USER" && user.source === "LOCAL") {
      actionsCell.append(actionButton("users.delete", "user-delete", () => {
        void renderDeletePanel(user);
      }));
    } else if (user.type === "USER") {
      actionsCell.append(actionButton("users.invalidate", "user-invalidate", async () => {
        const ok = await confirmDialog({
          tier: "normal",
          titleKey: "confirm.normal.title",
          message: t("users.invalidateConfirm"),
        });
        if (!ok) return;
        await runWrite(() => invalidateUserIdentity(user.uid).then(() => undefined), t("users.invalidated"));
      }));
    }
    row.append(actionsCell);
    return row;
  }

  function renderSMBPasswordForm(account: UserAccount): void {
    const form = el("form", { class: "settings-form", "data-testid": "protocol-smb-password-form",
      "data-user-uid": account.uid });
    const input = el("input", { type: "password", "data-testid": "protocol-smb-password-input",
      placeholder: t("users.smb.passwordPlaceholder") }) as HTMLInputElement;
    const submit = el("button", { type: "submit", class: "settings-action",
      "data-testid": "protocol-smb-password-submit", "data-i18n": "users.smb.supply" }, t("users.smb.supply"));
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      if (busy) return;
      const password = input.value;
      input.value = "";
      busyAction = "protocol-smb-password-submit";
      void runWrite(() => supplySMBCredential(account.uid, password), t("users.smb.suppliedToast"));
    });
    form.append(input, submit);
    const slot = root.querySelector<HTMLElement>(`[data-user-uid="${attrEscape(account.uid)}"]`);
    slot?.after(form);
  }

  function actionButton(labelKey: CatalogKey, testid: string, onClick: () => void): HTMLElement {
    const working = busy && busyAction === testid;
    const labelKeyNow = working ? "users.working" : labelKey;
    const btn = el("button", { type: "button", class: "settings-action",
      "data-testid": testid, "data-i18n": labelKeyNow }, t(labelKeyNow));
    btn.disabled = busy;
    // The wrapper, not the call site, records WHICH control is in flight —
    // the working label lands on the clicked button only.
    btn.addEventListener("click", () => {
      busyAction = testid;
      onClick();
    });
    return btn;
  }

  function renderPasswordForm(user: UserAccount): void {
    // One inline form at a time: the row's action cell is replaced by the
    // password field until settled or cancelled. Real form carrier
    // (naslo-fx4s): Enter submits; cancel stays a plain button.
    const form = el("form", { class: "settings-form", "data-testid": "users-password-form",
      "data-user-uid": user.uid });
    const input = el("input", { type: "password", "data-testid": "users-password-input",
      placeholder: t("users.passwordPlaceholder") }) as HTMLInputElement;
    const submit = el("button", { type: "submit", class: "settings-action",
      "data-testid": "users-password-submit", "data-i18n": "users.setPasswordSubmit" },
    t("users.setPasswordSubmit"));
    const cancel = el("button", { type: "button", class: "settings-action",
      "data-testid": "users-password-cancel", "data-i18n": "users.passwordCancel" },
    t("users.passwordCancel"));
    form.addEventListener("submit", (ev) => {
      ev.preventDefault(); // SPA stays put; the submit event is the one path
      if (busy) return;
      const password = input.value;
      busy = true;
      busyAction = "users-password-submit";
      actionError = null;
      // The password form lives outside the render tree (it replaced the
      // row) — the busy state is expressed on the controls in place.
      submit.disabled = true;
      submit.textContent = t("users.working");
      submit.setAttribute("data-i18n", "users.working");
      input.disabled = true;
      void (async () => {
        try {
          const answer = await establishUserCredential(user.uid, password);
          notify(t(answer.established ? "users.credentialSet" : "users.credentialReset"));
        } catch (e) {
          if (!isReauthenticationCancelled(e)) actionError = refuseOf(e);
        } finally {
          busy = false;
          busyAction = null;
          await load();
        }
      })();
    });
    cancel.addEventListener("click", () => render());
    form.append(
      el("label", { "data-i18n": "users.passwordLabel" }, t("users.passwordLabel")),
      input, submit, cancel,
    );
    const slot = root.querySelector<HTMLElement>(`[data-user-uid="${attrEscape(user.uid)}"]`);
    if (slot !== null) {
      slot.replaceWith(form);
    } else {
      render();
      root.append(form);
    }
  }

  // ---- deletion face (naslo-zgx.1, §C13) ---------------------------------

  /** Renders the delete panel after the account row: verbatim data blockers,
   * localized typed PROTOCOL lifecycle facts, and (when holdings exist) the
   * three §C13 dispositions. No mode is preselected —
   * the gate defaults to refuse; the submit rides the strong-tier confirm
   * (type the user name). Trash entries and their physical files survive
   * every path (stated on the panel, never invented away). */
  async function renderDeletePanel(user: UserAccount): Promise<void> {
    let holdings: UserDeletionHoldings;
    try {
      holdings = await getUserDeletionHoldings(user.uid);
    } catch (e) {
      if (!isReauthenticationCancelled(e)) actionError = refuseOf(e);
      render();
      return;
    }
    const panel = el("div", { class: "settings-form", "data-testid": "user-delete-panel",
      "data-user-uid": user.uid });
    const deleteTitleKey = user.type === "PROTOCOL" ? "accounts.deleteTitle" : "users.deleteTitle";
    panel.append(el("p", { class: "settings-scope", "data-i18n": deleteTitleKey }, t(deleteTitleKey)));

    const blockerBox = el("div", { "data-testid": "user-delete-blockers" });
    if (holdings.blockers.length > 0) {
      blockerBox.append(el("p", { class: "settings-scope",
        "data-i18n": "users.deleteHoldings" }, t("users.deleteHoldings")));
      for (const line of holdings.blockers) {
        blockerBox.append(el("div", { class: "settings-mono settings-scope",
          "data-testid": "user-delete-blocker-line" }, line));
      }
    } else if (holdings.lifecycle === undefined) {
      blockerBox.append(el("p", { class: "settings-scope",
        "data-i18n": "users.deleteClean" }, t("users.deleteClean")));
    } else {
      blockerBox.append(el("p", { class: "settings-scope",
        "data-i18n": "accounts.deleteReady" }, t("accounts.deleteReady")));
    }
    panel.append(blockerBox);

    if (holdings.lifecycle !== undefined) {
      renderProtocolDeletionLifecycle(panel, holdings.lifecycle);
    }

    let mode: DeleteUserMode | "" = "";
    const targetSelect = el("select", { "data-testid": "user-delete-target" }) as HTMLSelectElement;
    // targetWrap 声明在模式单选之后(运行期回调触发时已初始化——同步
    // 流程先行完成,TDZ 不涉)。
    let targetWrap!: HTMLElement;

    if (holdings.requiresResolution) {
      const choices = el("div", { "data-testid": "user-delete-modes" });
      const modes: Array<[DeleteUserMode, CatalogKey, CatalogKey]> = [
        ["TRANSFER", "users.deleteMode.TRANSFER", "users.deleteModeDesc.TRANSFER"],
        ["RETAIN", "users.deleteMode.RETAIN", "users.deleteModeDesc.RETAIN"],
        ["CONFIRM", "users.deleteMode.CONFIRM", "users.deleteModeDesc.CONFIRM"],
      ];
      for (const [value, labelKey, descKey] of modes) {
        const line = el("div", { class: "settings-field", "data-testid": "user-delete-mode-line" });
        const radio = el("input", { type: "radio", name: `user-delete-mode-${user.uid}`,
          value, "data-testid": `user-delete-mode-${value}` }) as HTMLInputElement;
        radio.addEventListener("change", () => {
          mode = value;
          targetWrap.style.display = value === "TRANSFER" ? "" : "none";
          submitBtn.removeAttribute("disabled");
        });
        const label = el("label", {}, `${t(labelKey)} — ${t(descKey)}`);
        label.prepend(radio);
        line.append(label);
        choices.append(line);
      }
      panel.append(choices);

      // TRANSFER target: every other USER row (uid is the stable key).
      for (const other of users) {
        if (other.type !== "USER" || other.uid === user.uid) continue;
        targetSelect.append(el("option", { value: other.uid }, other.name));
      }
      targetWrap = el("div", { class: "settings-field", "data-testid": "user-delete-target-wrap",
        style: "display:none" });
      targetWrap.append(
        el("label", { "data-i18n": "users.deleteTransferTarget" }, t("users.deleteTransferTarget")),
        targetSelect,
      );
      panel.append(targetWrap);

      panel.append(el("p", { class: "settings-scope", "data-i18n": "users.deleteTrashNote" },
        t("users.deleteTrashNote")));
    }

    const deleteSubmitKey = user.type === "PROTOCOL" ? "accounts.deleteSubmit" : "users.deleteSubmit";
    const submitBtn = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "user-delete-submit", "data-i18n": deleteSubmitKey }, t(deleteSubmitKey));
    if (holdings.requiresResolution) {
      submitBtn.setAttribute("disabled", "disabled");
    }
    submitBtn.addEventListener("click", () => {
      if (busy) return;
      if (holdings.requiresResolution && mode === "") return; // gate defaults to refuse
      void (async () => {
        const ok = await confirmDialog({
          tier: "strong",
          titleKey: "confirm.strong.title",
          message: t(user.type === "PROTOCOL" ? "accounts.deleteStrongConfirm" : "users.deleteStrongConfirm"),
          resourceName: user.name,
        });
        if (!ok) return;
        busyAction = "user-delete-submit";
        await runWrite(() => deleteUser(user.uid,
          mode === "" ? undefined
            : mode === "TRANSFER" ? { mode, targetUid: targetSelect.value }
              : { mode }), t("users.deleted"));
      })();
    });
    const cancelBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": "user-delete-cancel", "data-i18n": "users.deleteCancel" }, t("users.deleteCancel"));
    cancelBtn.addEventListener("click", () => render());
    panel.append(submitBtn, cancelBtn);

    // A settled write re-renders the whole view; the panel is a one-shot
    // decision surface — after any write it is gone with the re-render.
    const slot = root.querySelector<HTMLElement>(`tr[data-user-uid="${attrEscape(user.uid)}"]`);
    if (slot !== null) {
      slot.after(panel);
    } else {
      render();
      root.append(panel);
    }
  }

  // ---- section 2: advanced identities (§B14) ----------------------------

  function renderAdvancedSection(): void {
    const details = el("details", { class: "settings-advanced", "data-testid": "users-advanced" });
    const summary = el("summary", { "data-i18n": "users.advancedTitle" }, t("users.advancedTitle"));
    details.append(summary);
    const body = el("div", { class: "settings-advanced-body", "data-testid": "users-advanced-body" });
    body.append(el("p", { class: "settings-scope", "data-i18n": "users.advancedHint" }, t("users.advancedHint")));
    details.append(body);
    let loaded = false;
    details.addEventListener("toggle", () => {
      if (!details.open || loaded) return;
      loaded = true;
      void (async () => {
        try {
          const res = await listAccounts({ includeApp: true });
          const apps = res.accounts.filter((u) => u.type === "APP");
          body.replaceChildren(
            el("p", { class: "settings-scope", "data-i18n": "users.advancedHint" }, t("users.advancedHint")),
            advancedTable(apps),
          );
        } catch (e) {
          body.replaceChildren(errorBox("users-advanced-error", refuseOf(e)));
        }
      })();
    });
    root.append(details);
  }

  function advancedTable(apps: UserAccount[]): HTMLElement {
    const table = el("table", { class: "settings-table", "data-testid": "users-advanced-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of ["users.col.name", "users.col.type", "users.col.source", "users.col.state"] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const app of apps) {
      const row = el("tr", { class: "settings-row", "data-testid": "app-identity-row" });
      row.append(
        el("td", { class: "settings-mono" }, app.name),
        el("td", { class: "settings-mono", "data-testid": "app-identity-type" }, typeLabel(app.type)),
        el("td", { "data-testid": "app-identity-source" }, sourceLabel(app.source)),
        el("td", { class: "settings-mono", "data-testid": "app-identity-state" }, stateLabel(app.state)),
      );
      tbody.append(row);
    }
    table.append(tbody);
    const wrap = el("div", {});
    wrap.append(table);
    if (apps.length === 0) {
      wrap.append(el("p", { class: "settings-empty", "data-testid": "users-advanced-empty",
        "data-i18n": "users.advancedEmpty" }, t("users.advancedEmpty")));
    }
    return wrap;
  }

  // ---- section 3: groups -------------------------------------------------

  function renderGroupsSection(): void {
    const createBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": "groups-create-toggle", "data-i18n": "groups.createToggle" },
    t("groups.createToggle"));
    createBtn.addEventListener("click", () => {
      groupCreateOpen = !groupCreateOpen;
      actionError = null;
      render();
    });
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "groups-reload", "data-i18n": "groups.reload" },
    t("groups.reload"));
    reload.addEventListener("click", () => void loadGroups());
    root.append(pageHeader("groups.title", { actions: [createBtn, reload] }));

    if (loading && groups.length === 0 && listError === null) {
      root.append(skeleton("groups-list-loading", { rows: 3 }));
    }
    if (groupCreateOpen) renderGroupCreateForm();
    const table = el("table", { class: "settings-table", "data-testid": "groups-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of ["groups.col.name", "groups.col.state", "groups.col.actions"] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const group of groups) {
      tbody.append(groupRow(group));
    }
    table.append(tbody);
    root.append(table);
    if (groups.length === 0 && !loading) {
      root.append(el("p", { class: "settings-empty", "data-testid": "groups-empty",
        "data-i18n": "groups.empty" }, t("groups.empty")));
    }
  }

  function renderGroupCreateForm(): void {
    // Real form carrier (naslo-fx4s): Enter submits, as in sharing/storage.
    const form = el("form", { class: "settings-form", "data-testid": "groups-create-form" });
    const input = el("input", { type: "text", "data-testid": "groups-create-name",
      placeholder: t("groups.namePlaceholder") }) as HTMLInputElement;
    const submit = el("button", { type: "submit", class: "settings-action",
      "data-testid": "groups-create-submit", "data-i18n": busy ? "users.working" : "groups.create" },
      t(busy ? "users.working" : "groups.create"));
    submit.disabled = busy;
    form.addEventListener("submit", (ev) => {
      ev.preventDefault(); // SPA stays put; the submit event is the one path
      if (busy) return;
      const name = input.value;
      busy = true;
      busyAction = "groups-create-submit";
      actionError = null;
      render();
      void (async () => {
        try {
          await createGroup(name);
          groupCreateOpen = false;
          notify(t("groups.created"));
        } catch (e) {
          actionError = refuseOf(e);
        } finally {
          busy = false;
          await loadGroups();
        }
      })();
    });
    form.append(el("label", { "data-i18n": "groups.nameLabel" }, t("groups.nameLabel")), input, submit);
    root.append(form);
  }

  function groupRow(group: Group): HTMLElement {
    const row = el("tr", { class: "settings-row", "data-testid": "group-row", "data-group-uid": group.uid });
    row.append(
      el("td", { class: "settings-mono" }, group.name),
      el("td", { class: "settings-mono", "data-testid": "group-state" }, groupStateLabel(group.state)),
    );
    const actionsCell = el("td", { class: "settings-actions" });
    actionsCell.append(actionButton("groups.members", "group-members-toggle", () => {
      renderMembersPanel(group);
    }));
    row.append(actionsCell);
    return row;
  }

  function renderMembersPanel(group: Group): void {
    const panel = el("div", { class: "settings-form", "data-testid": "group-members-panel",
      "data-group-uid": group.uid });
    const title = el("p", { class: "settings-scope" }, `${t("groups.membersTitle")} — ${group.name}`);
    panel.append(title);
    const listBox = el("div", { "data-testid": "group-members-list" });
    panel.append(listBox);
    const addSelect = el("select", { "data-testid": "group-member-add-select" }) as HTMLSelectElement;
    for (const user of users) {
      if (user.type !== "USER" || user.state !== "ACTIVE") continue;
      addSelect.append(el("option", { value: user.uid }, user.name));
    }
    const addBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": "group-member-add", "data-i18n": "groups.addMember" }, t("groups.addMember"));
    addBtn.addEventListener("click", () => {
      if (busy || addSelect.value === "") return;
      const memberUid = addSelect.value;
      busy = true;
      busyAction = "group-member-add";
      addBtn.disabled = true;
      addBtn.textContent = t("users.working");
      void (async () => {
        try {
          await addGroupMember(group.uid, memberUid);
          notify(t("groups.memberAdded"));
        } catch (e) {
          if (!isReauthenticationCancelled(e)) {
            actionError = refuseOf(e);
            render();
          }
        } finally {
          busy = false;
          await refreshMembersPanel(group, panel);
        }
      })();
    });
    panel.append(addSelect, addBtn);
    const closeBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": "group-members-close", "data-i18n": "groups.membersClose" },
    t("groups.membersClose"));
    closeBtn.addEventListener("click", () => render());
    panel.append(closeBtn);

    const slot = root.querySelector<HTMLElement>(`tr[data-group-uid="${attrEscape(group.uid)}"]`);
    if (slot !== null) {
      slot.after(panel);
    } else {
      render();
      root.append(panel);
    }
    void refreshMembersPanel(group, panel);
  }

  async function refreshMembersPanel(group: Group, panel: HTMLElement): Promise<void> {
    const listBox = panel.querySelector<HTMLElement>('[data-testid="group-members-list"]');
    if (listBox === null) return;
    try {
      const res = await listGroupMembers(group.uid);
        listBox.replaceChildren();
      if (res.members.length === 0) {
        listBox.append(el("p", { class: "settings-empty", "data-testid": "group-members-empty",
          "data-i18n": "groups.membersEmpty" }, t("groups.membersEmpty")));
      }
      for (const member of res.members) {
        const line = el("div", { class: "settings-field", "data-testid": "group-member-line" });
        line.append(el("span", { class: "settings-mono" }, member.name));
        const rm = el("button", { type: "button", class: "settings-action settings-action-danger",
          "data-testid": "group-member-remove", "data-i18n": "groups.removeMember" },
        t("groups.removeMember"));
        rm.addEventListener("click", () => {
          if (busy) return;
          void (async () => {
            // naslo-9o28c: removing a member revokes the access the group
            // granted — confirmed like the other destructive verbs here.
            const ok = await confirmDialog({
              tier: "normal",
              titleKey: "confirm.normal.title",
              message: t("groups.memberRemoveConfirm"),
            });
            if (!ok) return;
            busy = true;
            busyAction = "group-member-remove";
            rm.disabled = true;
            rm.textContent = t("users.working");
            void (async () => {
              try {
                await removeGroupMember(group.uid, member.uid);
                notify(t("groups.memberRemoved"));
              } catch (e) {
                if (!isReauthenticationCancelled(e)) {
                  actionError = refuseOf(e);
                  render();
                }
              } finally {
                busy = false;
                busyAction = null;
                await refreshMembersPanel(group, panel);
              }
            })();
          })();
        });
        line.append(rm);
        listBox.append(line);
      }
    } catch (e) {
      listBox.replaceChildren(errorBox("group-members-error", refuseOf(e)));
    }
  }

  // ---- section 4: login limit recovery (naslo-6l3zh) ---------------------

  /** The reverse-proxy recovery entry over the uig20 verb: a shared pure-IP
   * rate-limit key can lock every client out of sign-in until the window
   * expires; this is the admin's unlock. The consequence is stated before
   * the write (the same discipline as the other destructive verbs on this
   * view), the write is exactly one POST, and the {cleared} observation is
   * rendered where the button lives. Refusals ride the shared actionError
   * box verbatim; never a blind retry. */
  function renderLoginLimitSection(): void {
    const section = el("section", { class: "settings-form", "data-testid": "login-limit-section" });
    section.append(el("strong", { "data-i18n": "users.loginLimit.title" }, t("users.loginLimit.title")));
    section.append(el("p", { class: "settings-scope", "data-i18n": "users.loginLimit.description" },
      t("users.loginLimit.description")));
    if (loginLimitCleared !== null) {
      section.append(el("p", { class: "settings-mono", "data-testid": "login-limit-cleared",
        "data-i18n": "users.loginLimit.cleared" },
      catalogText("users.loginLimit.cleared", { count: String(loginLimitCleared) })));
    }
    section.append(actionButton("users.loginLimit.clear", "login-limit-clear", async () => {
      const ok = await confirmDialog({
        tier: "normal",
        titleKey: "confirm.normal.title",
        message: t("users.loginLimit.confirm"),
      });
      if (!ok) return;
      void runClearLimit();
    }));
    root.append(section);
  }

  /** One settled clear → its notify → the observation rendered in place
   * (写后必观察: the count comes from the server answer, never invented
   * client-side). No list re-read: the verb touches rate-limit attack
   * state, not the accounts/groups this view lists. */
  async function runClearLimit(): Promise<void> {
    if (busy) return;
    busy = true;
    busyAction = "login-limit-clear";
    actionError = null;
    loginLimitCleared = null;
    render();
    try {
      const result = await clearLoginLimit();
      loginLimitCleared = result.cleared;
      notify(catalogText("users.loginLimit.cleared", { count: String(result.cleared) }));
    } catch (e) {
      if (!isReauthenticationCancelled(e)) actionError = refuseOf(e);
    } finally {
      busy = false;
      busyAction = null;
      render();
    }
  }

  // ---- data plumbing -----------------------------------------------------

  /** One settled write → its notify → exactly one list re-read (写后必
   * 观察); refusals render in place, never a blind retry. */
  async function runWrite(write: () => Promise<void | SMBAccountEffect>, done: string): Promise<void> {
    if (busy) return;
    busy = true;
    actionError = null;
    effectNotice = null;
    render();
    try {
      const result = await write();
      if (isSMBAccountEffect(result)) {
        effectNotice = { action: done, result };
        notify(`${done}: ${effectOutcomeLabel(result.outcome)}`, {
          kind: result.outcome === "SUCCEEDED" ? "info" : "error",
        });
      } else {
        notify(done);
      }
    } catch (e) {
      if (!isReauthenticationCancelled(e)) actionError = refuseOf(e);
    } finally {
      busy = false;
      busyAction = null;
      await load();
    }
  }

  async function load(): Promise<void> {
    const mine = ++seq;
    loading = true;
    try {
      const [usersRes, groupsRes] = await Promise.all([listAccounts(), listGroups()]);
      if (mine !== seq) return;
      users = usersRes.accounts;
      groups = groupsRes.groups;
      listError = null;
    } catch (e) {
      if (mine !== seq) return;
      listError = refuseOf(e);
    } finally {
      if (mine === seq) {
        loading = false;
        render();
      }
    }
  }

  async function loadGroups(): Promise<void> {
    const mine = ++seq;
    try {
      const res = await listGroups();
      if (mine !== seq) return;
      groups = res.groups;
      listError = null;
    } catch (e) {
      if (mine !== seq) return;
      listError = refuseOf(e);
    }
    render();
  }

  render();
  void load();
}
