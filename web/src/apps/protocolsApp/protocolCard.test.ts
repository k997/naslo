/*
 * Protocol card shell tests (naslo-gn1de).
 *
 * The card is the ONLY structure of the Protocols tab: head (protocol name +
 * provider slot + status badge), a 2×2 status grid, and folds. These tests
 * pin the accessibility contract (colour is never the only channel: every
 * badge/cell carries a distinct glyph AND an aria-label AND a title) and the
 * fold defaults, because the visual review happens on screenshots while the
 * logic has to stay checkable headlessly.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  captureOpenFolds,
  cardFold,
  combineTones,
  protocolCard,
  protocolCardHead,
  statusBadge,
  statusGrid,
  type StatusCell,
  type StatusTone,
} from "./protocolCard.ts";
import { en, languageStore } from "../../i18n.ts";

const TONES: StatusTone[] = ["ok", "unconfigured", "pending", "error"];

beforeEach(() => {
  document.body.innerHTML = "";
  languageStore.getState().setLocale("en");
});

afterEach(() => {
  languageStore.getState().setLocale("en");
});

function cell(tone: StatusTone): StatusCell {
  return {
    testid: `cell-${tone}`,
    labelKey: "protocols.axis.config",
    label: en["protocols.axis.config"],
    short: en["protocols.short.valid"],
    detail: en["protocols.diagnosis.matches"],
    tone,
    wire: "Valid",
  };
}

describe("status badge", () => {
  it("carries a distinct glyph per tone — colour is never the only channel", () => {
    const shapes = TONES.map((tone) => {
      const badge = statusBadge(`badge-${tone}`, tone);
      const svg = badge.querySelector("svg")!;
      expect(svg, `${tone} glyph`).not.toBeNull();
      expect(svg.getAttribute("aria-hidden")).toBe("true");
      return [...svg.children].map((child) => child.tagName + (child.getAttribute("d") ?? "")).join("|");
    });
    // Four tones, four different glyph shapes.
    expect(new Set(shapes).size).toBe(4);
  });

  it("carries both aria-label and title with the full status phrase", () => {
    for (const tone of TONES) {
      const badge = statusBadge(`badge-${tone}`, tone);
      const word = en[`protocols.status.${tone === "unconfigured" ? "unconfigured" : tone}` as keyof typeof en];
      const expected = en["protocols.status.aria"].replace("{status}", word);
      expect(badge.getAttribute("aria-label")).toBe(expected);
      expect(badge.getAttribute("title")).toBe(expected);
      expect(badge.getAttribute("data-tone")).toBe(tone);
      expect(badge.textContent).toBe(word);
    }
  });

  it("localizes the badge in zh", () => {
    languageStore.getState().setLocale("zh");
    const badge = statusBadge("badge-ok", "ok");
    expect(badge.textContent).toBe("正常");
    expect(badge.getAttribute("aria-label")).toBe("状态:正常");
  });
});

describe("combineTones", () => {
  it("lets the worst tone win and treats an empty list as unconfirmed", () => {
    expect(combineTones([])).toBe("pending");
    expect(combineTones(["ok", "ok"])).toBe("ok");
    expect(combineTones(["ok", "unconfigured"])).toBe("ok");
    expect(combineTones(["pending", "ok"])).toBe("pending");
    expect(combineTones(["pending", "error"])).toBe("error");
    // All-unconfigured is its own state, not "ok".
    expect(combineTones(["unconfigured", "unconfigured"])).toBe("unconfigured");
  });
});

describe("status grid", () => {
  it("renders one cell per axis: glyph + short label + short result, with title/aria-label", () => {
    const grid = statusGrid("ftpsftp", TONES.map(cell));
    expect(grid.getAttribute("data-testid")).toBe("ftpsftp-status-grid");
    const cells = [...grid.querySelectorAll('[data-testid^="cell-"]')];
    expect(cells).toHaveLength(4);
    for (const node of cells) {
      expect(node.querySelector("svg")).not.toBeNull();
      expect(node.querySelector(".protocol-status-cell-label")).not.toBeNull();
      expect(node.querySelector(".protocol-status-cell-short")?.textContent).toBe(en["protocols.short.valid"]);
      expect(node.getAttribute("title")).toBe(en["protocols.diagnosis.matches"]);
      expect(node.getAttribute("aria-label")).toBe(
        `${en["protocols.axis.config"]}:${en["protocols.short.valid"]}`,
      );
      // The wire word stays on data-word (evidence, never product copy).
      expect(node.getAttribute("data-word")).toBe("Valid");
    }
  });
});

describe("card shell", () => {
  it("builds a head with the protocol title, a provider slot and a badge slot", () => {
    const { head, providerSlot, badgeSlot } = protocolCardHead(
      "ftpsftp", "protocols.ftpsftp.title", en["protocols.ftpsftp.title"]);
    expect(head.querySelector('[data-testid="ftpsftp-title"]')?.textContent).toBe("FTP / SFTP");
    expect(providerSlot.getAttribute("data-testid")).toBe("ftpsftp-provider-slot");
    expect(head.contains(providerSlot)).toBe(true);
    expect(head.contains(badgeSlot)).toBe(true);
    const card = protocolCard("ftpsftp");
    expect(card.getAttribute("data-testid")).toBe("ftpsftp-plane");
    expect(card.classList.contains("protocol-card")).toBe(true);
  });

  it("renders folds CLOSED by default and honours a restored open state", () => {
    const closed = cardFold("ftpsftp", "technical", "protocols.technicalDetails", false);
    expect(closed.open).toBe(false);
    expect(closed.querySelector("summary")?.textContent).toBe(en["protocols.technicalDetails"]);
    const open = cardFold("ftpsftp", "accounts", "protocols.fold.accounts", true);
    expect(open.open).toBe(true);
  });

  it("captures the open folds so a re-render never collapses the operator's work", () => {
    const host = document.createElement("div");
    const open = cardFold("ftpsftp", "accounts", "protocols.fold.accounts", true);
    const closed = cardFold("ftpsftp", "config", "protocols.fold.config", false);
    host.append(open, closed);
    expect([...captureOpenFolds(host)]).toEqual(["accounts"]);
  });
});
