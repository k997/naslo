/*
 * listFilter unit pins (naslo-btdnk): the in-directory instant filter is a
 * pure narrowing of the LOADED listing — case-insensitive name substring,
 * independent hidden (dotfile) axis, order preserved, no re-sorting.
 */
import { describe, expect, it } from "vitest";
import { filterVisible, isHiddenName, nameMatchesQuery } from "./listFilter.ts";

interface E {
  name: string;
}

const list: E[] = [
  { name: "Report.pdf" },
  { name: "notes.txt" },
  { name: ".gitignore" },
  { name: "report-final.docx" },
  { name: "README.md" },
];

describe("nameMatchesQuery", () => {
  it("empty and whitespace-only queries match everything", () => {
    expect(nameMatchesQuery("anything", "")).toBe(true);
    expect(nameMatchesQuery("anything", "   ")).toBe(true);
  });

  it("matches case-insensitively on a substring of the name", () => {
    expect(nameMatchesQuery("Report.pdf", "report")).toBe(true);
    expect(nameMatchesQuery("report-final.docx", "PDF")).toBe(false); // substring, not fuzzy
    expect(nameMatchesQuery("notes.txt", "es.tx")).toBe(true);
    expect(nameMatchesQuery("README.md", "read")).toBe(true);
  });

  it("answers false for names that do not contain the query", () => {
    expect(nameMatchesQuery("a.png", "zzz")).toBe(false);
  });
});

describe("isHiddenName", () => {
  it("a leading dot marks the name hidden", () => {
    expect(isHiddenName(".gitignore")).toBe(true);
    expect(isHiddenName(".local/share")).toBe(true);
    expect(isHiddenName("report.pdf")).toBe(false);
    // A dot anywhere else is not a hidden marker.
    expect(isHiddenName("archive.tar.gz")).toBe(false);
    expect(isHiddenName("my.file.txt")).toBe(false);
  });
});

describe("filterVisible", () => {
  it("narrows to case-insensitive name matches, preserving listing order", () => {
    const out = filterVisible(list, "report", true);
    expect(out.map((e) => e.name)).toEqual(["Report.pdf", "report-final.docx"]);
  });

  it("an empty query keeps the whole listing in order", () => {
    expect(filterVisible(list, "", true)).toHaveLength(5);
    expect(filterVisible(list, "", true).map((e) => e.name)).toEqual(
      list.map((e) => e.name),
    );
  });

  it("the hidden axis drops dotfiles before the query runs", () => {
    const out = filterVisible(list, "", false);
    expect(out.map((e) => e.name)).toEqual(["Report.pdf", "notes.txt", "report-final.docx", "README.md"]);
    // Both axes compose: hidden axis first, then the substring query.
    expect(filterVisible(list, "git", false)).toEqual([]);
    expect(filterVisible(list, "git", true).map((e) => e.name)).toEqual([".gitignore"]);
  });

  it("never re-sorts: a query matching every entry returns the input order", () => {
    const ordered: E[] = [{ name: "z.txt" }, { name: "a.txt" }, { name: "m.txt" }];
    expect(filterVisible(ordered, ".txt", true).map((e) => e.name)).toEqual(["z.txt", "a.txt", "m.txt"]);
  });
});
