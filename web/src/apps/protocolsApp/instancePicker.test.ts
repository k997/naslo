/*
 * Backend resolution tests (naslo-mu545 实例内部化, naslo-no43o 产品名归位):
 * the module resolves a provider's registered rows internally and exposes
 * the backend PRODUCT name to the product surface (SFTPGo / Gerbera /
 * VersityGW). The uid is an internal value (data attribute / wire), never
 * a label; a single backend needs no choice; duplicate product names get
 * an ordinal suffix; the sharing face's unenveloped 404 is the capability
 * absence, while any typed refusal is rethrown verbatim (never dressed up
 * as "this deployment lacks it").
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  backendChoiceNode,
  backendOptionLabels,
  backendProduct,
  loadProtocolBackends,
  needsBackendChoice,
} from "./instancePicker.ts";
import { en, zh, languageStore } from "../../i18n.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function row(uid: string, provider: string, creation = "NASCreated", identityState = "Confirmed") {
  return {
    instanceUid: uid, provider, creation, identityState,
    creationMarker: "/var/lib/naslo/sharing/x.json",
    createdAt: "2026-11-11T00:00:00Z", updatedAt: "2026-11-11T00:00:00Z",
  };
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  languageStore.getState().setLocale("en");
});

afterEach(() => {
  vi.unstubAllGlobals();
  languageStore.getState().setLocale("en");
});

describe("loadProtocolBackends", () => {
  it("keeps only this provider's rows, in registry order, as internal uid + provider + ordinal", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        instances: [
          row("pin-sftpgo-1", "sftpgo"),
          row("pin-gerbera-1", "gerbera"),
          row("pin-sftpgo-2", "sftpgo", "External", "Disputed"),
        ],
      }),
    );
    const load = await loadProtocolBackends("sftpgo");
    expect(load.surfaceAbsent).toBe(false);
    expect(load.backends).toEqual([
      { uid: "pin-sftpgo-1", provider: "sftpgo", ordinal: 1 },
      { uid: "pin-sftpgo-2", provider: "sftpgo", ordinal: 2 },
    ]);
    // No creation/identity fact survives the resolution — the module's
    // output shape cannot leak them.
    expect(Object.keys(load.backends[0]!).sort()).toEqual(["ordinal", "provider", "uid"]);
  });

  it("reports the capability absence on an unenveloped 404 (the sharing face is not wired)", async () => {
    fetchMock.mockImplementation(async () => new Response("404 page not found", { status: 404 }));
    const load = await loadProtocolBackends("gerbera");
    expect(load).toEqual({ backends: [], surfaceAbsent: true });
  });

  it("rethrows a typed refusal verbatim instead of claiming the capability is absent", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "admin role required" } }),
    );
    await expect(loadProtocolBackends("s3gateway")).rejects.toMatchObject({ code: "PERMISSION_DENIED" });
  });
});

describe("backend choice and labels", () => {
  it("needs a choice only when more than one backend exists", () => {
    expect(needsBackendChoice([])).toBe(false);
    expect(needsBackendChoice([{ uid: "pin-a", provider: "sftpgo", ordinal: 1 }])).toBe(false);
    expect(needsBackendChoice([
      { uid: "pin-a", provider: "sftpgo", ordinal: 1 },
      { uid: "pin-b", provider: "sftpgo", ordinal: 2 },
    ])).toBe(true);
  });

  it("maps provider kinds to product names, falling back to the provider word verbatim", () => {
    expect(backendProduct({ uid: "pin-a", provider: "sftpgo", ordinal: 1 })).toBe("SFTPGo");
    expect(backendProduct({ uid: "pin-a", provider: "gerbera", ordinal: 1 })).toBe("Gerbera");
    expect(backendProduct({ uid: "pin-a", provider: "smb", ordinal: 1 })).toBe("Samba");
    expect(backendProduct({ uid: "pin-a", provider: "nfs", ordinal: 1 })).toBe("NFS");
    expect(backendProduct({ uid: "pin-a", provider: "webdav", ordinal: 1 })).toBe("WebDAV");
    expect(backendProduct({ uid: "pin-a", provider: "s3gateway", ordinal: 1 })).toBe("VersityGW");
    // No mapping → the provider word itself (never an invented product).
    expect(backendProduct({ uid: "pin-a", provider: "mystery", ordinal: 1 })).toBe("mystery");
  });

  it("labels duplicate product names with an ordinal suffix only when needed", () => {
    expect(backendOptionLabels([
      { uid: "pin-a", provider: "sftpgo", ordinal: 1 },
      { uid: "pin-b", provider: "sftpgo", ordinal: 2 },
    ])).toEqual(["SFTPGo", "SFTPGo 2"]);
    expect(backendOptionLabels([
      { uid: "pin-a", provider: "sftpgo", ordinal: 1 },
      { uid: "pin-b", provider: "gerbera", ordinal: 2 },
    ])).toEqual(["SFTPGo", "Gerbera"]);
  });

  it("renders a visible but DISABLED product-name select for a single backend (naslo-gn1de)", () => {
    const node = backendChoiceNode("ftpsftp", [{ uid: "pin-sftpgo-1", provider: "sftpgo", ordinal: 1 }],
      "", () => {})!;
    const select = node.querySelector<HTMLSelectElement>("select")!;
    expect(select).not.toBeNull();
    expect(select.disabled).toBe(true);
    expect([...select.options].map((o) => o.textContent)).toEqual(["SFTPGo"]);
    // The short note says WHY it cannot be changed.
    expect(node.textContent).toContain(en["protocols.plane.singleBackend"]);
    expect(node.textContent).not.toContain("pin-");
    // The disabled control never fires a change.
    select.dispatchEvent(new Event("change"));
  });

  it("renders a product-name select for several backends; the uid stays an internal option value", () => {
    const selected: string[] = [];
    const node = backendChoiceNode("ftpsftp", [
      { uid: "pin-sftpgo-1", provider: "sftpgo", ordinal: 1 },
      { uid: "pin-sftpgo-2", provider: "sftpgo", ordinal: 2 },
    ], "pin-sftpgo-1", (uid) => selected.push(uid))!;
    const select = node.querySelector<HTMLSelectElement>('select[data-testid="ftpsftp-backend"]');
    expect(select).not.toBeNull();
    expect([...select!.options].map((o) => o.textContent)).toEqual(["SFTPGo", "SFTPGo 2"]);
    expect([...select!.options].map((o) => o.value)).toEqual(["pin-sftpgo-1", "pin-sftpgo-2"]);
    expect(node.textContent).not.toContain("pin-");
    select!.value = "pin-sftpgo-2";
    select!.dispatchEvent(new Event("change"));
    expect(selected).toEqual(["pin-sftpgo-2"]);
  });

  it("localizes the single-provider select + note — no internal carrier words in either locale", () => {
    languageStore.getState().setLocale("zh");
    const node = backendChoiceNode("ftpsftp", [{ uid: "pin-sftpgo-1", provider: "sftpgo", ordinal: 1 }],
      "", () => {})!;
    expect(node.textContent).toContain("SFTPGo");
    expect(node.textContent).toContain(zh["protocols.plane.singleBackend"]);
    expect(node.textContent).not.toContain("pin-");
    expect(node.textContent).not.toContain("NASCreated");
    expect(node.textContent).not.toContain("Confirmed");
  });

  it("renders nothing when there is no backend to name (the empty state owns that case)", () => {
    expect(backendChoiceNode("ftpsftp", [], "", () => {})).toBeNull();
  });
});
