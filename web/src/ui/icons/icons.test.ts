/*
 * Icon set tests (naslo-tksl): pin the visual contract of
 * docs/design/web-ui-spec.md §4 — Lucide-only functional glyphs on the
 * 24-grid at the 1.75 stroke default, 64-grid squircle app plates, and
 * the hard engineering rule that a second instance of the same app icon
 * must never mint a duplicate gradient/clip id anywhere in the document.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { DESIGNED_APP_IDS, appIcon } from "./appIcons.ts";
import { FUNCTIONAL_ICON_NAMES, functionalIcon } from "./functionalIcons.ts";

beforeEach(() => {
  document.body.innerHTML = "";
});

function mountedIds(): string[] {
  return [...document.body.querySelectorAll("[id]")].map(
    (node) => node.getAttribute("id") ?? "",
  );
}

/** All url(#...) targets referenced by painted/clipped elements. */
function urlReferenceTargets(): string[] {
  const targets: string[] = [];
  for (const el of document.body.querySelectorAll("[fill],[stroke],[clip-path]")) {
    for (const attr of ["fill", "stroke", "clip-path"] as const) {
      const value = el.getAttribute(attr);
      if (value !== null && value.startsWith("url(#")) {
        targets.push(value.slice(5, -1));
      }
    }
  }
  return targets;
}

describe("functional icons", () => {
  it("exposes the fixed name list without duplicates", () => {
    // 41 → 43 (naslo-zy54): the account menu's "user" trigger glyph and
    // the "log-out" action glyph join the Lucide set.
    // 43 → 47 (naslo-9o28c): the Files context menu's rename/copy/move/
    // extract glyphs join the Lucide set.
    // 47 → 48 (naslo-9o28c): the photos Map view tab's "map" glyph joins
    // the Lucide set.
    // 48 → 50 (naslo-s5747): the viewers' "zoom-in"/"zoom-out" glyphs join
    // the Lucide set (leftover text glyphs −/+ become real icons).
    // 50 → 51 (naslo-btdnk): the Files hidden-files switch's "eye-off"
    // glyph joins the Lucide set.
    // 51 → 52 (naslo-g30og): the Files clipboard Cut verb's "scissors"
    // glyph joins the Lucide set.
    expect(FUNCTIONAL_ICON_NAMES).toHaveLength(52);
    expect(new Set(FUNCTIONAL_ICON_NAMES).size).toBe(FUNCTIONAL_ICON_NAMES.length);
  });

  it("renders every name on the 24-grid, 1.75 stroke, 18px default", () => {
    for (const name of FUNCTIONAL_ICON_NAMES) {
      const svg = functionalIcon(name);
      expect(svg.getAttribute("viewBox")).toBe("0 0 24 24");
      expect(svg.getAttribute("stroke-width")).toBe("1.75");
      expect(svg.getAttribute("width")).toBe("18");
      expect(svg.getAttribute("height")).toBe("18");
      expect(svg.getAttribute("stroke")).toBe("currentColor");
      expect(svg.getAttribute("stroke-linecap")).toBe("round");
      expect(svg.getAttribute("stroke-linejoin")).toBe("round");
      expect(svg.children.length).toBeGreaterThan(0);
    }
  });

  it("honors a custom size for width and height", () => {
    const svg = functionalIcon("close", { size: 20 });
    expect(svg.getAttribute("width")).toBe("20");
    expect(svg.getAttribute("height")).toBe("20");
  });

  it("carries no fill coloring: root is fill=none and no child sets fill", () => {
    for (const name of FUNCTIONAL_ICON_NAMES) {
      const svg = functionalIcon(name);
      expect(svg.getAttribute("fill")).toBe("none");
      for (const child of svg.querySelectorAll("*")) {
        expect(child.getAttribute("fill")).toBeNull();
      }
    }
  });

  it("keeps Lucide geometry verbatim (spot check: close is two strokes)", () => {
    expect(functionalIcon("close").querySelectorAll("path")).toHaveLength(2);
  });
});

describe("app icons", () => {
  it("renders every designed id on the 64-grid", () => {
    for (const id of DESIGNED_APP_IDS) {
      const svg = appIcon(id);
      expect(svg.getAttribute("viewBox")).toBe("0 0 64 64");
      expect(svg.querySelector("path, image")).not.toBeNull();
    }
  });

  it("uses the shared NASlo squircle artwork family for every built-in app", () => {
    for (const id of DESIGNED_APP_IDS) {
      const svg = appIcon(id);
      expect(svg.querySelector("image")).toBeNull();
      expect(svg.querySelector("defs linearGradient")).not.toBeNull();
      expect(svg.querySelector("path")).not.toBeNull();
    }
  });

  it("mints unique ids when the same app icon mounts twice, per design", () => {
    for (const id of DESIGNED_APP_IDS) {
      document.body.innerHTML = "";
      document.body.append(appIcon(id), appIcon(id));
      const ids = mountedIds();
      expect(ids.length).toBeGreaterThan(0);
      expect(new Set(ids).size).toBe(ids.length);
    }
  });

  it("resolves every url(#...) reference to a mounted id", () => {
    for (const id of DESIGNED_APP_IDS) {
      document.body.innerHTML = "";
      document.body.append(appIcon(id), appIcon(id));
      const defined = new Set(mountedIds());
      for (const target of urlReferenceTargets()) {
        expect(defined.has(target)).toBe(true);
      }
    }
  });

  it("keeps ids unique when every icon mounts together on one page", () => {
    for (const id of [...DESIGNED_APP_IDS, "mystery-app"]) {
      document.body.append(appIcon(id), appIcon(id));
    }
    const ids = mountedIds();
    expect(new Set(ids).size).toBe(ids.length);
  });

  it("falls back to a neutral placeholder squircle for unknown ids", () => {
    const svg = appIcon("nonexistent");
    expect(svg.getAttribute("viewBox")).toBe("0 0 64 64");
    expect(svg.querySelector("path")).not.toBeNull();
    expect(svg.querySelector("text")?.textContent).toBe("N");
  });

  it("placeholders an empty id as ? without throwing", () => {
    const svg = appIcon("");
    expect(svg.querySelector("text")?.textContent).toBe("?");
  });

  it("uses the licensed WhiteSur artwork for mapped apps and keeps Photos original", () => {
    setActiveIconPack("whitesur");
    expect(activeIconPackId()).toBe("whitesur");
    expect(appIcon("dashboard").querySelector("image")?.getAttribute("href")).toContain(
      "resources-monitor.svg",
    );
    expect(appIcon("files").querySelector("image")?.getAttribute("href")).toBeTruthy();
    expect(appIcon("settings").querySelector("image")?.getAttribute("href")).toBeTruthy();
    expect(appIcon("photos").querySelector("image")).toBeNull();
    expect(appIcon("photos").querySelector("defs linearGradient")).not.toBeNull();
  });
});

/*
 * Icon packs (qna/07 §J, bd naslo-g1ov): a pack overlays the default
 * suite by app id; activation is explicit; unknown ids fall back to the
 * built-in suite. Packs are build-time factories (fresh DOM per call —
 * the id-uniqueness rule above must hold for pack icons too).
 */
import { activeIconPackId, registerIconPack, resetIconPacksForTests, setActiveIconPack } from "./appIcons.ts";

afterEach(() => {
  resetIconPacksForTests();
});

describe("icon packs", () => {
  /** A one-icon pack whose files glyph carries a marker attribute. */
  function packy(): Parameters<typeof registerIconPack>[0] {
    return {
      id: "packy",
      icons: {
        files: {
          plate: { from: "#111111", to: "#333333" },
          body: () => '<rect data-pk="packy" x="6" y="6" width="52" height="52"/>',
        },
      },
    };
  }

  it("an active pack overlays that icon; other ids keep the default suite", () => {
    registerIconPack(packy());
    setActiveIconPack("packy");
    expect(activeIconPackId()).toBe("packy");
    expect(appIcon("files").querySelector('[data-pk="packy"]')).not.toBeNull();
    expect(appIcon("dashboard").querySelector('[data-pk="packy"]')).toBeNull();
  });

  it("an unknown pack id falls back to the default suite (never overwrites)", () => {
    registerIconPack(packy());
    setActiveIconPack("no-such-pack");
    expect(activeIconPackId()).toBe("default");
    expect(appIcon("files").querySelector('[data-pk="packy"]')).toBeNull();
  });

  it("setActiveIconPack(undefined) returns to the built-in suite", () => {
    registerIconPack(packy());
    setActiveIconPack("packy");
    setActiveIconPack(undefined);
    expect(appIcon("files").querySelector('[data-pk="packy"]')).toBeNull();
  });

  it("registering the reserved 'default' id is a typed refusal", () => {
    expect(() => registerIconPack({ id: "default", icons: {} })).toThrow(/default/);
  });

  it("pack icons keep gradient/clip ids instance-unique across two mounts", () => {
    registerIconPack(packy());
    setActiveIconPack("packy");
    document.body.append(appIcon("files"), appIcon("files"));
    const ids = mountedIds();
    expect(new Set(ids).size).toBe(ids.length);
  });
});
