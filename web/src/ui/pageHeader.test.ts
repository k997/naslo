/*
 * PageHeader primitive tests (naslo-p4s9): the shared view-head builder
 * renders the localized title (with its data-i18n attribute), the action
 * slot, the optional description/toolbar slots and the h4 subsection
 * level. Assertions bind data-testid/attributes, copy from the catalog.
 */
import { describe, expect, it } from "vitest";
import { pageHeader } from "./pageHeader.ts";
import { el } from "./dom.ts";
import { en } from "../i18n.ts";

describe("pageHeader (naslo-p4s9)", () => {
  it("renders the title head with data-i18n, actions in one slot", () => {
    const a = el("button", { "data-testid": "ph-a" }, "A");
    const b = el("button", { "data-testid": "ph-b" }, "B");
    const head = pageHeader("users.title", { actions: [a, b], testid: "ph-root" });
    document.body.append(head);
    expect(head.getAttribute("data-testid")).toBe("ph-root");
    const h3 = head.querySelector("h3")!;
    expect(h3.getAttribute("data-i18n")).toBe("users.title");
    expect(h3.textContent).toBe(en["users.title"]);
    expect(head.querySelectorAll(".settings-viewhead .naslo-pagehead-actions button")).toHaveLength(2);
    expect(head.querySelector('[data-testid="ph-a"]')).not.toBeNull();
    expect(head.querySelector('[data-testid="ph-b"]')).not.toBeNull();
  });

  it("defaults to h3, supports the h4 subsection level and the toolbar slot", () => {
    const toolbar = el("div", { "data-testid": "ph-toolbar" });
    const head = pageHeader("apps.runtime.title", { level: 4, toolbar });
    document.body.append(head);
    expect(head.querySelector("h4")).not.toBeNull();
    expect(head.querySelector("h3")).toBeNull();
    expect(head.querySelector('[data-testid="ph-toolbar"]')).not.toBeNull();
  });

  it("renders the optional description line under the head", () => {
    const head = pageHeader("sessions.title", { descriptionKey: "sessions.scope" });
    document.body.append(head);
    const desc = head.querySelector("p.settings-scope")!;
    expect(desc.getAttribute("data-i18n")).toBe("sessions.scope");
    expect(desc.textContent).toBe(en["sessions.scope"]);
  });

  it("supports the h1 level and a heading class (naslo-7m82 app-view heads)", () => {
    const head = pageHeader("media.nav.collections", {
      level: 1,
      headingClass: "media-view-head",
      testid: "ph-app-head",
    });
    document.body.append(head);
    const h1 = head.querySelector("h1")!;
    expect(head.querySelector("h3")).toBeNull();
    expect(h1.getAttribute("data-i18n")).toBe("media.nav.collections");
    expect(h1.textContent).toBe(en["media.nav.collections"]);
    // The heading class lands on the heading element, not the wrapper.
    expect(h1.className).toBe("media-view-head");
    expect(head.className).toBe("naslo-pagehead");
    expect(head.getAttribute("data-testid")).toBe("ph-app-head");
  });

  it("default face is unchanged: a bare classless h3 in the wrapper", () => {
    const head = pageHeader("users.title");
    document.body.append(head);
    const h3 = head.querySelector("h3")!;
    expect(h3.className).toBe("");
    expect(head.querySelector("h1")).toBeNull();
  });
});
