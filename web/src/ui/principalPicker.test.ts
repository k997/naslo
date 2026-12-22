/*
 * Principal picker component tests (naslo-0jxys). Assertions bind
 * data-testid; expected copy comes from the en catalog (zh asserted for
 * the group form). The directory fixtures mirror api/identityAdmin.ts
 * shapes (USER/PROTOCOL accounts, groups). Pinned here:
 *
 *   - rows: ACTIVE users by NAME (uid only on data-subject), PROTOCOL
 *     accounts listed with the type tag (a protocol account can hold a
 *     storage grant), DISABLED users absent, groups as "Group: <name>"
 *     with the "group:<uid>" wire subject;
 *   - getSelected answers {subject, name} pairs — user → bare uid, group
 *     → the colon form (produced here, never hand-typed);
 *   - setSelected restores a snapshot after rerender (the re-render
 *     discipline: the view's selection survives replaceChildren);
 *   - includeProtocol: false drops protocol rows (the recipient face);
 *   - re-invoked load() rebuilds the rows from fresh facts (the live
 *     directory — a principal created after the first paint becomes
 *     pickable; the grant faces refresh on every grants reload);
 *   - load() refusal surfaces (the caller renders it) — an empty list is
 *     a fact, a failed fetch is never dressed up as one;
 *   - loadPrincipalDirectory: displayName resolves user names and the
 *     "Group: <name>" form; an unknown subject answers null (the caller
 *     renders the wire subject verbatim — never a guessed name).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  createPrincipalPicker,
  groupDisplayName,
  loadPrincipalDirectory,
} from "./principalPicker.ts";
import { en, zh, languageStore } from "../i18n.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

/** Fresh-response identity directory (a Response body reads ONCE — the
 * directory and the picker both fetch these paths). */
function identityRoute(url: string): Response | undefined {
  if (url === "/api/v1/identity/accounts") {
    return jsonResponse(200, {
      accounts: [
        { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
          createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
        { uid: "usr-bob", source: "LOCAL", type: "USER", name: "bob", state: "DISABLED",
          createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
        { uid: "pin-smb", source: "LOCAL", type: "PROTOCOL", name: "smb", state: "ACTIVE",
          createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: true },
      ],
    });
  }
  if (url === "/api/v1/identity/groups") {
    return jsonResponse(200, {
      groups: [
        { uid: "grp-media", name: "media", state: "ACTIVE", createdAt: "2026-11-12T00:00:00Z" },
      ],
    });
  }
  return undefined;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
});

afterEach(() => {
  vi.unstubAllGlobals();
  for (const node of [...document.body.children]) node.remove();
});

describe("principal picker (naslo-0jxys)", () => {
  it("lists ACTIVE users, protocol accounts (type-tagged) and groups by name — uids stay internal", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const res = identityRoute(String(input));
      if (res !== undefined) return res;
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const picker = createPrincipalPicker({ prefix: "pick" });
    document.body.append(picker.node);
    await picker.load();

    // The DISABLED user has no row (ACTIVE users only); the other three do.
    expect(document.querySelector('[data-testid="pick-principal-usr-bob"]')).toBeNull();
    const boxes = [...document.querySelectorAll<HTMLInputElement>('input[data-testid^="pick-principal-"][data-subject]')];
    expect(boxes.map((b) => b.getAttribute("data-subject"))).toEqual([
      "usr-alice",
      "pin-smb",
      "group:grp-media",
    ]);
    expect(boxes.map((b) => b.getAttribute("data-kind"))).toEqual(["USER", "PROTOCOL", "GROUP"]);
    // Names only — the uid never becomes operator-facing text; the group
    // carries the 组: form, the protocol row the type tag.
    const labels = boxes.map((b) => b.closest("label")?.textContent);
    expect(labels[0]).toBe("alice");
    expect(labels[1]).toBe(`smb · ${en["users.type.PROTOCOL"]}`);
    expect(labels[2]).toBe("Group: media");
  });

  it("getSelected answers {subject, name} pairs: bare uid for users, the group colon form for groups", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const res = identityRoute(String(input));
      if (res !== undefined) return res;
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const picker = createPrincipalPicker({ prefix: "pick" });
    document.body.append(picker.node);
    await picker.load();

    expect(picker.getSelected()).toEqual([]);
    const alice = document.querySelector<HTMLInputElement>('[data-testid="pick-principal-usr-alice"]');
    const media = document.querySelector<HTMLInputElement>('[data-testid="pick-principal-group_grp-media"]');
    alice!.checked = true;
    media!.checked = true;
    expect(picker.getSelected()).toEqual([
      { subject: "usr-alice", name: "alice", kind: "USER" },
      { subject: "group:grp-media", name: "Group: media", kind: "GROUP" },
    ]);
  });

  it("setSelected restores a snapshot after rerender without refetching", async () => {
    let accountsReads = 0;
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === "/api/v1/identity/accounts") accountsReads += 1;
      const res = identityRoute(String(input));
      if (res !== undefined) return res;
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const picker = createPrincipalPicker({ prefix: "pick" });
    document.body.append(picker.node);
    await picker.load();
    const media = document.querySelector<HTMLInputElement>('[data-testid="pick-principal-group_grp-media"]');
    media!.checked = true;

    // The view re-render: rows rebuild (checked state is the view's own
    // snapshot, restored via setSelected), the directory is NOT refetched.
    picker.rerender();
    expect(picker.getSelected()).toEqual([]);
    picker.setSelected(["group:grp-media"]);
    expect(picker.getSelected()).toEqual([
      { subject: "group:grp-media", name: "Group: media", kind: "GROUP" },
    ]);
    expect(accountsReads).toBe(1);
  });

  it("includeProtocol: false drops protocol rows (the notification-recipient face)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const res = identityRoute(String(input));
      if (res !== undefined) return res;
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const picker = createPrincipalPicker({ prefix: "rcpt", includeProtocol: false });
    document.body.append(picker.node);
    await picker.load();
    const subjects = [...document.querySelectorAll<HTMLInputElement>('input[data-testid^="rcpt-principal-"][data-subject]')]
      .map((b) => b.getAttribute("data-subject"));
    expect(subjects).toEqual(["usr-alice", "group:grp-media"]);
  });

  it("re-invoked load() rebuilds the rows from the fresh facts — a principal created after the first paint becomes pickable (the grant faces refresh on every grants reload)", async () => {
    // The live-directory contract (naslo-0jxys refresh): the mount-time
    // load is the first paint, NOT a frozen directory. The grant faces
    // re-invoke load() on every grants (re)load; a principal created in
    // between (here: carol appears only in the second accounts answer)
    // must show up without re-mounting the view.
    let accountsAnswer = {
      accounts: [
        { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
          createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
      ],
    };
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === "/api/v1/identity/accounts") {
        return jsonResponse(200, accountsAnswer);
      }
      if (String(input) === "/api/v1/identity/groups") {
        return jsonResponse(200, { groups: [] });
      }
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const picker = createPrincipalPicker({ prefix: "live", includeProtocol: false, includeGroups: false });
    document.body.append(picker.node);
    await picker.load();
    expect(document.querySelector('[data-testid="live-principal-usr-carol"]')).toBeNull();

    accountsAnswer = {
      accounts: [
        { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
          createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
        { uid: "usr-carol", source: "LOCAL", type: "USER", name: "carol", state: "ACTIVE",
          createdAt: "2026-11-12T00:00:01Z", credentialEstablished: false, smbSupplied: false },
      ],
    };
    await picker.load();
    const carol = document.querySelector<HTMLInputElement>('[data-testid="live-principal-usr-carol"]');
    expect(carol).not.toBeNull();
    expect(carol?.getAttribute("data-subject")).toBe("usr-carol");
    const rows = [...document.querySelectorAll<HTMLInputElement>('input[data-testid^="live-principal-"][data-subject]')]
      .map((b) => b.getAttribute("data-subject"));
    expect(rows).toEqual(["usr-alice", "usr-carol"]);
  });

  it("an empty directory renders the honest empty note; load refusals surface to the caller", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === "/api/v1/identity/accounts") return jsonResponse(200, { accounts: [] });
      if (String(input) === "/api/v1/identity/groups") return jsonResponse(200, { groups: [] });
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const picker = createPrincipalPicker({ prefix: "pick" });
    document.body.append(picker.node);
    await picker.load();
    expect(document.querySelector('[data-testid="pick-principal-empty"]')?.textContent).toBe(
      en["principal.empty"],
    );
    expect(picker.getSelected()).toEqual([]);

    // A failed fetch is an error, never an empty list dressed up as fact:
    // load() rejects and the caller renders the refusal.
    fetchMock.mockImplementation(async () =>
      jsonResponse(500, { error: { code: "INTERNAL", message: "identity: internal error" } }));
    const failing = createPrincipalPicker({ prefix: "fail" });
    document.body.append(failing.node);
    await expect(failing.load()).rejects.toMatchObject({ code: "INTERNAL" });
  });

  it("the zh locale carries the 组: group form (the 组 wording is the ruling)", async () => {
    expect(groupDisplayName("media")).toBe(en["principal.groupName"].replace("{name}", "media"));
    languageStore.setState({ locale: "zh" });
    try {
      expect(groupDisplayName("media")).toBe(zh["principal.groupName"].replace("{name}", "media"));
      expect(zh["principal.groupName"]).toContain("组:");
    } finally {
      languageStore.setState({ locale: "en" });
    }
  });
});

describe("principal directory (naslo-0jxys)", () => {
  it("resolves user names and the Group: form; an unknown subject answers null (verbatim fallback)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const res = identityRoute(String(input));
      if (res !== undefined) return res;
      throw new Error(`unexpected fetch ${String(input)}`);
    });
    const directory = await loadPrincipalDirectory();
    expect(directory.displayName("usr-alice")).toBe("alice");
    expect(directory.displayName("pin-smb")).toBe("smb");
    expect(directory.displayName("group:grp-media")).toBe("Group: media");
    // Unknown user, unknown group, alien shape: null — the caller renders
    // the wire subject verbatim, never a guessed name.
    expect(directory.displayName("usr-ghost")).toBeNull();
    expect(directory.displayName("group:grp-gone")).toBeNull();
    expect(directory.displayName("app-widget")).toBeNull();

    // A directory refusal propagates (the callers decide the honest
    // degradation: tables fall back to the raw subjects).
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "admin gate" } }));
    await expect(loadPrincipalDirectory()).rejects.toMatchObject({ code: "PERMISSION_DENIED" });
  });
});
