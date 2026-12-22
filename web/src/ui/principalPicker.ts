/*
 * Principal picker (naslo-0jxys): the authorization / notification-recipient
 * faces pick subjects by NAME — internal uids never appear as operator-facing
 * text or free-typed input (the uid-internalization ruling, 2026-11-12). The
 * directory facts come from the identity admin face (api/identityAdmin.ts —
 * listAccounts / listGroups); identity renders by name only:
 *
 *   - ACTIVE USER accounts  → the account name, subject = the bare uid;
 *   - PROTOCOL accounts     → listed too (a protocol account can hold a
 *     storage grant — TestSetStorageGrantAdmitsProtocolAccount), annotated
 *     with the users.type.PROTOCOL word so the type is never disguised;
 *   - groups                → "Group: <name>" (组:<名>), subject =
 *     "group:<uid>" — the wire's own colon form, produced HERE, never
 *     hand-typed.
 *
 * Two seams share the directory:
 *   - createPrincipalPicker: the checkbox list the grant/recipient forms
 *     embed (getSelected answers {subject, name} pairs — uid stays an
 *     internal value on the row's data-subject). ONE instance per view
 *     mount owns the node: load() fetches and rebuilds the rows (the
 *     FIRST call is the mount-time paint; the grant faces re-invoke it on
 *     every grants (re)load so principals created after the view mounted
 *     stay pickable — the directory is live, never frozen at mount);
 *     rerender() rebuilds from the cached picks without re-fetching.
 *   - loadPrincipalDirectory: the uid→name map the grant tables use to
 *     render a subject column by name. Resolution is BEST-EFFORT display
 *     only: an unknown subject renders VERBATIM (never a guessed name, never
 *     a silent drop — the wire subject stays the evidence).
 */
import { el } from "./dom.ts";
import { t, type CatalogKey } from "../i18n.ts";
import { listAccounts, listGroups, type Account, type Group } from "../api/identityAdmin.ts";

/** One pickable subject: the internal subject token (bare uid or the
 * "group:<uid>" wire form) plus its display name. With the access axis
 * enabled (folder grants — naslo-0fohz), each pick carries its chosen
 * RW | RO; otherwise the field stays absent (a space grant is full RW —
 * inventing an axis there would be a lie). */
export interface PrincipalPick {
  subject: string;
  name: string;
  kind: "USER" | "PROTOCOL" | "GROUP";
  access?: "RW" | "RO";
}

/** The uid→name resolution face behind the grant tables' subject columns. */
export interface PrincipalDirectory {
  /** The display name for a subject ("Group: <name>" for the group form,
   * the account name otherwise); null = unresolved — the caller renders
   * the subject verbatim. */
  displayName(subject: string): string | null;
}

/** The visible form of a group subject (组:<名> / "Group: <name>"). */
export function groupDisplayName(name: string): string {
  return t("principal.groupName").replace("{name}", name);
}

/** Fetches the directory once and answers the resolution map. Throws on
 * refusal — the caller decides how honestly to degrade (the tables keep
 * rendering subjects verbatim; the picker surfaces the refusal). */
export async function loadPrincipalDirectory(): Promise<PrincipalDirectory> {
  const [accounts, groups] = await Promise.all([listAccounts(), listGroups()]);
  const byUid = new Map<string, string>();
  for (const a of accounts.accounts) byUid.set(a.uid, a.name);
  const byGroupUid = new Map<string, string>();
  for (const g of groups.groups) byGroupUid.set(g.uid, g.name);
  return {
    displayName(subject: string): string | null {
      if (subject.startsWith("group:")) {
        const name = byGroupUid.get(subject.slice("group:".length));
        return name === undefined ? null : groupDisplayName(name);
      }
      const name = byUid.get(subject);
      return name === undefined ? null : name;
    },
  };
}

/** Testid-safe token for a subject (uid / "group:<uid>" — the colon and
 * angle-free uid shapes map to [A-Za-z0-9_-], wizard.ts convention). */
function safeTestId(subject: string): string {
  return subject.replace(/[^A-Za-z0-9_-]/g, "_");
}

export interface PrincipalPickerOptions {
  /** Prefix for the container/row testids (`${prefix}-principal-list`,
   * `${prefix}-principal-<safe subject>`). */
  prefix: string;
  /** List PROTOCOL accounts too (storage grants admit them — the tag
   * names the type). Default true; the notification-recipient face sets
   * false (a protocol backend is not a message reader). */
  includeProtocol?: boolean;
  /** List groups. Default true. */
  includeGroups?: boolean;
  /** Render a per-row RW | RO switch and carry the choice on every pick
   * (the folder-grant faces — naslo-0fohz). Default false: the space
   * grant faces have exactly one access level (full RW), and the picker
   * never offers an axis the wire does not have. */
  accessEnabled?: boolean;
}

export interface PrincipalPicker {
  /** The checkbox list container (re-appendable across view re-renders —
   * one picker instance per view mount owns this node). */
  node: HTMLElement;
  /** Fetches accounts+groups and rebuilds the rows from the fresh facts.
   * The first call paints the mount-time rows; the grant faces re-invoke
   * it on every grants (re)load (a principal created after the view
   * mounted must be pickable — the directory is live, never frozen).
   * Idempotent: repeated calls converge on the current facts. Throws on
   * refusal — the caller renders it (诚实降级: an empty list is a fact,
   * a failed fetch is never rendered as one). */
  load(): Promise<void>;
  /** Rebuilds the rows from the cached picks (re-attach after the view's
   * replaceChildren, locale flips) without re-fetching. No-op before the
   * first load. Selection is NOT preserved by this — the caller restores
   * it with setSelected from its own snapshot. */
  rerender(): void;
  /** Whether load() has completed (rows are cached). */
  isLoaded(): boolean;
  /** The checked subjects, in row order. */
  getSelected(): PrincipalPick[];
  /** Restores a checked set after a re-render (the view's own selection
   * snapshot survives replaceChildren, the rebuilt nodes do not). */
  setSelected(subjects: readonly string[]): void;
  /** Registers a change listener (fires on any tick and after load — the
   * submit enablement is the caller's business). */
  onChange(cb: () => void): void;
}

/** Builds the checkbox principal picker (rows appended by load()). Rows
 * follow the storageView member-picker shape (label.settings-check wrapping
 * the checkbox): the visible text is the NAME (groups carry the 组: form,
 * PROTOCOL rows the type tag), the uid only ever rides data-subject. */
export function createPrincipalPicker(opts: PrincipalPickerOptions): PrincipalPicker {
  const includeProtocol = opts.includeProtocol ?? true;
  const includeGroups = opts.includeGroups ?? true;
  const accessEnabled = opts.accessEnabled ?? false;
  const node = el("div", {
    class: "settings-memberpick",
    "data-testid": `${opts.prefix}-principal-list`,
  });
  let picks: PrincipalPick[] | null = null;
  let rows: Array<{ pick: PrincipalPick; box: HTMLInputElement; access: HTMLSelectElement | null }> = [];
  let listeners: Array<() => void> = [];

  function fire(): void {
    for (const cb of listeners) cb();
  }

  function renderRows(): void {
    node.replaceChildren();
    rows = [];
    if (picks === null) return;
    if (picks.length === 0) {
      node.append(el("p", { class: "settings-empty", "data-testid": `${opts.prefix}-principal-empty`,
        "data-i18n": "principal.empty" satisfies CatalogKey }, t("principal.empty")));
      return;
    }
    for (const pick of picks) {
      const box = el("input", {
        type: "checkbox",
        "data-testid": `${opts.prefix}-principal-${safeTestId(pick.subject)}`,
        "data-subject": pick.subject,
        "data-kind": pick.kind,
      });
      box.addEventListener("change", fire);
      const label = el("label", {
        class: "settings-label settings-check",
        "data-testid": `${opts.prefix}-principal-row-${safeTestId(pick.subject)}`,
      }, pickerRowText(pick));
      label.append(box);
      let access: HTMLSelectElement | null = null;
      if (accessEnabled) {
        // The per-subject access switch (RW default — naslo-0fohz); the
        // wire words verbatim, the uid stays internal on the checkbox.
        access = el("select", {
          "data-testid": `${opts.prefix}-access-${safeTestId(pick.subject)}`,
          "aria-label": `${pickerRowText(pick)} — ${t("principal.access")}`,
        });
        for (const word of ["RW", "RO"] as const) {
          access.append(el("option", { value: word }, word));
        }
        access.addEventListener("change", fire);
        label.append(access);
      }
      label.append(access ?? document.createDocumentFragment());
      node.append(label);
      rows.push({ pick, box, access });
    }
  }

  async function load(): Promise<void> {
    const [accountsRes, groupsRes] = await Promise.all([listAccounts(), listGroups()]);
    const next: PrincipalPick[] = [];
    for (const a of accountsRes.accounts as Account[]) {
      if (a.type === "USER" && a.state !== "ACTIVE") continue; // ACTIVE users only
      if (a.type === "PROTOCOL" && !includeProtocol) continue;
      if (a.type !== "USER" && a.type !== "PROTOCOL") continue;
      next.push({ subject: a.uid, name: a.name, kind: a.type });
    }
    if (includeGroups) {
      for (const g of groupsRes.groups as Group[]) {
        next.push({ subject: `group:${g.uid}`, name: groupDisplayName(g.name), kind: "GROUP" });
      }
    }
    picks = next;
    renderRows();
    fire();
  }

  return {
    node,
    load,
    rerender(): void {
      renderRows();
    },
    isLoaded(): boolean {
      return picks !== null;
    },
    getSelected(): PrincipalPick[] {
      return rows.filter((r) => r.box.checked).map((r) => ({
        ...r.pick,
        ...(accessEnabled && r.access !== null ? { access: r.access.value as "RW" | "RO" } : {}),
      }));
    },
    setSelected(subjects: readonly string[]): void {
      const wanted = new Set(subjects);
      for (const r of rows) r.box.checked = wanted.has(r.pick.subject);
    },
    onChange(cb: () => void): void {
      listeners.push(cb);
    },
  };
}

/** One row's visible text: the NAME with the type facts a name alone would
 * disguise (PROTOCOL tag; groups carry the 组: form from groupDisplayName). */
export function pickerRowText(pick: PrincipalPick): string {
  if (pick.kind === "PROTOCOL") return `${pick.name} · ${t("users.type.PROTOCOL")}`;
  return pick.name;
}
