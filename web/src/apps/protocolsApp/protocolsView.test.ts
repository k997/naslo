/*
 * Protocols tab composition tests (naslo-mn89, naslo-mu545, naslo-no43o):
 * the tab hosts the three protocol planes; each title names the PROTOCOL
 * (no backend product), and the backend product lives in the backend
 * position (single-backend annotation or multi-backend select). 实例内部化
 * (naslo-mu545): each plane resolves its provider's registered backend
 * itself and observes it on mount — the composed page carries no instance
 * input, no datalist, no Observe button and no instance table, and never
 * renders `pin-`, `NASCreated`, `Confirmed` or `Disputed`. Assertions bind
 * data-testid; expected copy comes from the en catalog.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderProtocolsView } from "./protocolsView.ts";
import { en, zh } from "../../i18n.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("protocols tab composition", () => {
  it("hosts the three protocol planes; titles name the protocol only (naslo-no43o)", () => {
    const root = document.createElement("div");
    document.body.append(root);
    renderProtocolsView(root);

    expect(root.querySelector('[data-testid="protocols-view"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="protocols-title"]')?.textContent).toBe(
      en["protocols.title"],
    );
    for (const plane of ["ftpsftp", "gerbera", "s3gateway"] as const) {
      expect(root.querySelector(`[data-testid="${plane}-plane"]`)).not.toBeNull();
      expect(root.querySelector(`[data-testid="${plane}-title"]`)?.textContent).toBe(
        en[`protocols.${plane}.title` as keyof typeof en],
      );
      expect(root.querySelector(`[data-testid="${plane}-source"]`)?.textContent).toBe(
        en[`protocols.${plane}.source` as keyof typeof en],
      );
    }
    // 标题只写协议/能力:产品名不得出现在任何 plane 标题里。
    expect(root.querySelector('[data-testid="ftpsftp-title"]')?.textContent).toBe("FTP / SFTP");
    expect(root.querySelector('[data-testid="gerbera-title"]')?.textContent).toBe("DLNA media");
    expect(root.querySelector('[data-testid="s3gateway-title"]')?.textContent).toBe("S3 gateway");
    for (const title of ["ftpsftp-title", "gerbera-title", "s3gateway-title"]) {
      const text = root.querySelector(`[data-testid="${title}"]`)?.textContent ?? "";
      for (const product of ["SFTPGo", "Gerbera", "VersityGW"]) {
        expect(text, `${title} must not name ${product}`).not.toContain(product);
      }
    }
    // 实例内部化 (naslo-mu545): the tab carries no instance vocabulary —
    // no per-plane instance note, no instance input/datalist/table, and no
    // internal carrier word anywhere in the composed page.
    expect(root.querySelector('[data-testid="protocols-instances-note"]')).toBeNull();
    expect(root.querySelectorAll('[data-i18n="protocols.instancesNote"]')).toHaveLength(0);
    for (const plane of ["ftpsftp", "gerbera", "s3gateway"] as const) {
      expect(root.querySelectorAll(`[data-testid="${plane}-instances-note"]`)).toHaveLength(0);
      expect(root.querySelector(`[data-testid="${plane}-uid-form"]`)).toBeNull();
      expect(root.querySelector(`[data-testid="${plane}-uid-datalist"]`)).toBeNull();
      expect(root.querySelector(`[data-testid="${plane}-observe"]`)).toBeNull();
    }
    for (const word of ["pin-", "NASCreated", "Confirmed", "Disputed"]) {
      expect(root.textContent ?? "").not.toContain(word);
    }
  });

  it("keeps zh in lockstep with en on the tab-level keys (same-batch i18n discipline)", () => {
    const keys = [
      "protocols.title",
      "protocols.description",
      "protocols.plane.backendChoice",
      "protocols.plane.observation",
      "protocols.ftpsftp.title",
      "protocols.ftpsftp.source",
      "protocols.gerbera.title",
      "protocols.gerbera.source",
      "protocols.s3gateway.title",
      "protocols.s3gateway.source",
      "protocols.s3gateway.planOnly",
    ] as const;
    for (const k of keys) {
      expect(en[k].length, `en ${k} non-empty`).toBeGreaterThan(0);
      expect(zh[k as keyof typeof zh].length, `zh ${k} non-empty`).toBeGreaterThan(0);
    }
    // The word-verbatim discipline: the zh source lines name the backend
    // products as-is.
    expect(zh["protocols.gerbera.source"]).toContain("Gerbera");
    expect(zh["protocols.s3gateway.source"]).toContain("S3");
    // 标题只写协议/能力(naslo-no43o);产品名在来源说明与后端位置。
    expect(en["protocols.ftpsftp.title"]).toBe("FTP / SFTP");
    expect(zh["protocols.ftpsftp.title"]).toBe("FTP / SFTP");
    expect(en["protocols.gerbera.title"]).toBe("DLNA media");
    expect(zh["protocols.gerbera.title"]).toBe("DLNA 媒体服务");
    expect(en["protocols.s3gateway.title"]).toBe("S3 gateway");
    expect(zh["protocols.s3gateway.title"]).toBe("S3 网关");
    for (const k of ["protocols.ftpsftp.title", "protocols.gerbera.title"] as const) {
      expect(en[k]).not.toMatch(/SFTPGo|Gerbera/);
      expect(zh[k]).not.toMatch(/SFTPGo|Gerbera/);
    }
    // The provider control is labelled with a plain word, and the
    // single-provider note is short (naslo-gn1de). No internal carrier fact.
    expect(en["protocols.plane.backendChoice"].length).toBeGreaterThan(0);
    expect(zh["protocols.plane.backendChoice"].length).toBeGreaterThan(0);
    expect(en["protocols.plane.singleBackend"].length).toBeLessThanOrEqual(20);
    expect(zh["protocols.plane.singleBackend"].length).toBeLessThanOrEqual(6);
  });

  // naslo-lonbb: the epic acceptance is 「长说明段落在默认视图不出现」and it
  // is NOT locale-qualified — en is the effective default locale (prefs.ts
  // server-wins answers en/light when nothing was stored). The copy that
  // renders BEFORE any fold opens must stay a phrase, so this pins the
  // length of exactly those keys in BOTH catalogs. Longer explanations
  // belong inside the fold that owns the subject.
  it("keeps every default-view copy line within 60 characters in en and zh (naslo-lonbb)", () => {
    const defaultViewKeys = [
      "protocols.description",
      "protocols.ftpsftp.source",
      "protocols.gerbera.source",
      "protocols.s3gateway.source",
      "protocols.s3gateway.planOnly",
    ] as const;
    for (const k of defaultViewKeys) {
      expect([...en[k]].length, `en ${k} too long: ${en[k]}`).toBeLessThanOrEqual(60);
      expect([...zh[k]].length, `zh ${k} too long: ${zh[k]}`).toBeLessThanOrEqual(60);
    }
    // The longer explanations were not dropped: they moved into the folds.
    expect(en["protocols.gerbera.scopeNote"].length).toBeGreaterThan(0);
    expect(zh["protocols.gerbera.scopeNote"].length).toBeGreaterThan(0);
    expect(en["protocols.s3gateway.lifecycleNote"].length).toBeGreaterThan(0);
    expect(zh["protocols.s3gateway.lifecycleNote"].length).toBeGreaterThan(0);
  });
});
