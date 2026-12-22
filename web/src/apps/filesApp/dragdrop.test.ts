/*
 * Drag-drop core tests (naslo-w8r0v). Everything pinned here is PURE
 * logic — the DOM drag events are thin glue in filesApp.ts by design:
 *  - directory-tree walking over mock webkitGetAsEntry structures,
 *    including the readEntries truncation contract (>100 entries keep
 *    the reader calling until an empty batch) and per-entry honest
 *    error collection;
 *  - relative-path construction and the mkdir plan ordering
 *    (parents before children, target directory never included);
 *  - the subtree cycle guard and the full internal-move verdict table
 *    (background no-op / same-dir refusal / subtree refusal / cross-root
 *    dialog / same-root move);
 *  - the rename-retry suffix selector;
 *  - the internal-vs-external drag mutual exclusion.
 */
import { describe, expect, it } from "vitest";
import {
  DROP_TREE_MAX_DEPTH,
  NASLO_INTERNAL_DRAG_MIME,
  RENAME_RETRY_MAX_CANDIDATES,
  candidateName,
  candidateNames,
  clipboardFilesOf,
  collectMkdirDirs,
  decodeInternalDragPayload,
  dropFlowOf,
  encodeInternalDragPayload,
  emptyDropTree,
  folderUploadTree,
  isSelfOrDescendant,
  normalizeFolderRelPath,
  parentDirWire,
  planInternalDrop,
  readAllDirectoryEntries,
  walkDropTree,
  type FsEntryLike,
  type InternalDragPayload,
} from "./dragdrop.ts";

/* --------------------------------------------------------------------- */
/* Mock entry builders (the structural FsEntryLike contract)              */
/* --------------------------------------------------------------------- */

function mockFile(name: string, size = 1, content = "x"): FsEntryLike {
  return {
    name,
    isFile: true,
    isDirectory: false,
    file: (success) => {
      const part = new TextEncoder().encode(content.repeat(size)) as unknown as BlobPart;
      success(new File([part], name));
    },
  };
}

function brokenFile(name: string, message: string): FsEntryLike {
  return {
    name,
    isFile: true,
    isDirectory: false,
    file: (_success, error) => {
      error?.(new DOMException(message, "NotReadableError"));
    },
  };
}

function mockDir(name: string, children: FsEntryLike[], batches?: FsEntryLike[][]): FsEntryLike {
  return {
    name,
    isFile: false,
    isDirectory: true,
    createReader: () => {
      let calls = 0;
      return {
        readEntries: (success, _error) => {
          if (batches !== undefined) {
            const batch = batches[calls] ?? [];
            calls += 1;
            success(batch);
            return;
          }
          // Default: everything in one batch, then the empty terminator.
          const batch = calls === 0 ? children : [];
          calls += 1;
          success(batch);
        },
      };
    },
  };
}

function brokenDir(name: string, message: string): FsEntryLike {
  return {
    name,
    isFile: false,
    isDirectory: true,
    createReader: () => ({
      readEntries: (_success, error) => {
        error?.(new DOMException(message, "InvalidStateError"));
      },
    }),
  };
}

describe("directory-tree walking (mock webkitGetAsEntry structures)", () => {
  it("collects nested files with their relative paths and every directory", async () => {
    const tree = mockDir("root", [
      mockFile("a.txt"),
      mockDir("docs", [mockFile("b.txt"), mockDir("sub", [mockFile("c.txt")])]),
    ]);
    const out = emptyDropTree();
    await walkDropTree(tree, "", out);
    expect(out.files.map((f) => f.relPath)).toEqual([
      "a.txt",
      "docs/b.txt",
      "docs/sub/c.txt",
    ]);
    // Names surface from the real File objects (product data).
    expect(out.files[0]?.file.name).toBe("a.txt");
    expect(out.dirs).toEqual(["", "docs", "docs/sub"]);
    expect(out.errors).toEqual([]);
  });

  it("keeps reading a directory until readEntries returns an empty batch (Chrome ~100 truncation)", async () => {
    const batch1 = Array.from({ length: 100 }, (_, i) => mockFile(`f${String(i)}.bin`));
    const batch2 = Array.from({ length: 57 }, (_, i) => mockFile(`g${String(i)}.bin`));
    const tree = mockDir("big", [], [batch1, batch2, []]);
    const out = emptyDropTree();
    await walkDropTree(tree, "", out);
    expect(out.files).toHaveLength(157);
    expect(out.files[0]?.relPath).toBe("f0.bin");
    expect(out.files[100]?.relPath).toBe("g0.bin");
    expect(out.errors).toEqual([]);
  });

  it("collects an empty directory as a directory entry without files", async () => {
    const tree = mockDir("root", [mockDir("empty", [])]);
    const out = emptyDropTree();
    await walkDropTree(tree, "", out);
    expect(out.files).toEqual([]);
    expect(out.dirs).toEqual(["", "empty"]);
    expect(out.errors).toEqual([]);
  });

  it("reports an unreadable file per-entry and keeps walking the rest (逐条诚实报错)", async () => {
    const tree = mockDir("root", [
      mockFile("ok.txt"),
      brokenFile("bad.bin", "the source cannot be read"),
      mockFile("after.txt"),
    ]);
    const out = emptyDropTree();
    await walkDropTree(tree, "", out);
    expect(out.files.map((f) => f.relPath)).toEqual(["ok.txt", "after.txt"]);
    expect(out.errors).toEqual([
      { path: "bad.bin", message: "the source cannot be read" },
    ]);
  });

  it("reports a failed directory listing and still collects sibling files", async () => {
    const tree = mockDir("root", [
      brokenDir("locked", "directory listing refused"),
      mockFile("sibling.txt"),
    ]);
    const out = emptyDropTree();
    await walkDropTree(tree, "", out);
    expect(out.files.map((f) => f.relPath)).toEqual(["sibling.txt"]);
    expect(out.dirs).toEqual(["", "locked"]);
    expect(out.errors).toEqual([
      { path: "locked", message: "directory listing refused" },
    ]);
  });

  it("refuses a path nesting beyond the bounded depth instead of walking to the stack limit", async () => {
    let tree: FsEntryLike = mockFile("leaf.txt");
    for (let i = 0; i < DROP_TREE_MAX_DEPTH + 3; i += 1) {
      tree = mockDir(`d${String(i)}`, [tree]);
    }
    const out = emptyDropTree();
    await walkDropTree(tree, "", out);
    expect(out.files).toEqual([]);
    expect(out.errors).toHaveLength(1);
    expect(out.errors[0]?.message).toContain("nesting exceeds");
  });

  it("readAllDirectoryEntries alone resolves only on the empty terminator batch", async () => {
    const seen: number[] = [];
    const reader = {
      readEntries: (success: (entries: FsEntryLike[]) => void) => {
        seen.push(1);
        if (seen.length === 1) success([mockFile("a"), mockFile("b")]);
        else if (seen.length === 2) success([mockFile("c")]);
        else success([]);
      },
    };
    const entries = await readAllDirectoryEntries(reader);
    expect(entries).toHaveLength(3);
    expect(seen).toHaveLength(3);
  });
});

describe("relative-path construction", () => {
  it("joins nested names with slashes and keeps the drop-root level bare", async () => {
    const tree = mockDir("root", [
      mockDir("docs", [mockFile("b.txt")]),
    ]);
    const out = emptyDropTree();
    // A single dropped FILE (not a wrapping directory) walks at relPath "".
    await walkDropTree(tree, "", out);
    expect(out.dirs[0]).toBe("");
    expect(out.files[0]?.relPath).toBe("docs/b.txt");

    const flat = emptyDropTree();
    // A top-level FILE entry enters the walk under its own name (the glue
    // passes entry.name as the initial relPath for each harvested entry).
    await walkDropTree(mockFile("top.txt"), "top.txt", flat);
    expect(flat.files[0]?.relPath).toBe("top.txt");
    expect(flat.dirs).toEqual([]);
  });

  it("parentDirWire mirrors the wire-path vocabulary (empty string for root names)", () => {
    expect(parentDirWire("a.txt")).toBe("");
    expect(parentDirWire("docs/a.txt")).toBe("docs");
    expect(parentDirWire("docs/sub/a.txt")).toBe("docs/sub");
    expect(parentDirWire("")).toBe("");
  });
});

describe("mkdir plan (timing decision: mkdir first, level by level)", () => {
  it("lists every ancestor level parents-before-children and dedupes across files", () => {
    const plan = collectMkdirDirs("", ["docs/sub/a.txt", "docs/b.txt", "other/c.txt"], []);
    expect(plan).toEqual(["docs", "other", "docs/sub"]);
  });

  it("includes dropped directories themselves (empty dirs must be created) and their ancestors", () => {
    const plan = collectMkdirDirs("", ["x.txt"], ["docs", "empty", "docs/sub"]);
    expect(plan).toEqual(["docs", "empty", "docs/sub"]);
  });

  it("roots the plan under the target directory and never includes the target itself", () => {
    const plan = collectMkdirDirs("archive", ["docs/a.txt"], ["plain"]);
    expect(plan).toEqual(["archive/docs", "archive/plain"]);
    expect(plan).not.toContain("archive");
  });

  it("produces an empty plan for root-level flat files (nothing to mkdir)", () => {
    expect(collectMkdirDirs("", ["a.txt", "b.txt"], [])).toEqual([]);
  });
});

describe("subtree cycle guard", () => {
  it("flags the dragged directory itself and every path inside its subtree", () => {
    expect(isSelfOrDescendant("docs", "docs")).toBe(true);
    expect(isSelfOrDescendant("docs/sub", "docs")).toBe(true);
    expect(isSelfOrDescendant("docs/sub/deep", "docs")).toBe(true);
    // Prefix must bind at a slash: "docs2" is NOT inside "docs".
    expect(isSelfOrDescendant("docs2", "docs")).toBe(false);
    expect(isSelfOrDescendant("docs", "docs/sub")).toBe(false);
    expect(isSelfOrDescendant("", "docs")).toBe(false);
  });
});

describe("internal-move verdict table (内外拖互斥 + 防环 + 同根/跨根)", () => {
  const payload: InternalDragPayload = {
    rootId: "spc-a",
    items: [
      { path: "docs/a.txt", name: "a.txt", isDir: false },
      { path: "docs/folder", name: "folder", isDir: true },
    ],
  };

  it("a background drop is a no-op (the current directory's own surface)", () => {
    expect(planInternalDrop(payload, { kind: "background" })).toEqual({ action: "none" });
  });

  it("same-root drop builds dst per entry (target dir + verbatim name)", () => {
    const plan = planInternalDrop(payload, { kind: "dir", rootId: "spc-a", dirWire: "docs/archive" });
    expect(plan).toEqual({
      action: "move",
      items: [
        { src: "docs/a.txt", dst: "docs/archive/a.txt" },
        { src: "docs/folder", dst: "docs/archive/folder" },
      ],
    });
  });

  it("root-level target joins without a leading slash", () => {
    const plan = planInternalDrop(
      { rootId: "spc-a", items: [{ path: "docs/a.txt", name: "a.txt", isDir: false }] },
      { kind: "dir", rootId: "spc-a", dirWire: "" },
    );
    expect(plan).toEqual({ action: "move", items: [{ src: "docs/a.txt", dst: "a.txt" }] });
  });

  it("refuses a drop onto the entries' own containing directory (typed SAME_DIR)", () => {
    const plan = planInternalDrop(payload, { kind: "dir", rootId: "spc-a", dirWire: "docs" });
    expect(plan).toEqual({ action: "refused", code: "SAME_DIR" });
  });

  it("refuses dropping a directory into itself (typed INTO_SUBTREE, cycle guard)", () => {
    const plan = planInternalDrop(payload, { kind: "dir", rootId: "spc-a", dirWire: "docs/folder" });
    expect(plan).toEqual({ action: "refused", code: "INTO_SUBTREE" });
    const deeper = planInternalDrop(
      { rootId: "spc-a", items: [{ path: "docs/folder", name: "folder", isDir: true }] },
      { kind: "dir", rootId: "spc-a", dirWire: "docs/folder/inner" },
    );
    expect(deeper).toEqual({ action: "refused", code: "INTO_SUBTREE" });
  });

  it("sibling-prefix names are not a subtree hit (docs2 vs docs)", () => {
    const plan = planInternalDrop(
      { rootId: "spc-a", items: [{ path: "docs", name: "docs", isDir: true }] },
      { kind: "dir", rootId: "spc-a", dirWire: "docs2" },
    );
    expect(plan).toEqual({ action: "move", items: [{ src: "docs", dst: "docs2/docs" }] });
  });

  it("cross-root drops route through the existing move verbs' cross-root face (202 Operation), never a second pipeline", () => {
    const plan = planInternalDrop(payload, { kind: "dir", rootId: "spc-b", dirWire: "incoming" });
    expect(plan).toEqual({
      action: "crossRoot",
      rootId: "spc-b",
      dirWire: "incoming",
      items: [
        { src: "docs/a.txt", dst: "incoming/a.txt" },
        { src: "docs/folder", dst: "incoming/folder" },
      ],
    });
  });
});

describe("internal/external drag mutual exclusion", () => {
  it("the internal MIME wins over everything; OS files route external; neither routes null", () => {
    expect(dropFlowOf([NASLO_INTERNAL_DRAG_MIME])).toBe("internal");
    expect(dropFlowOf([NASLO_INTERNAL_DRAG_MIME, "Files"])).toBe("internal");
    expect(dropFlowOf(["Files"])).toBe("external");
    expect(dropFlowOf(["text/plain"])).toBeNull();
    expect(dropFlowOf([])).toBeNull();
  });

  it("payload encoding round-trips; malformed payloads decode to null (refuse, never guess)", () => {
    const payload: InternalDragPayload = {
      rootId: "spc-a",
      items: [{ path: "docs/a.txt", name: "a.txt", isDir: false }],
    };
    expect(decodeInternalDragPayload(encodeInternalDragPayload(payload))).toEqual(payload);
    expect(decodeInternalDragPayload("not json")).toBeNull();
    expect(decodeInternalDragPayload("{}")).toBeNull();
    expect(decodeInternalDragPayload('{"rootId":"r","items":[]}')).toBeNull();
    expect(decodeInternalDragPayload('{"rootId":"","items":[{"path":"a","name":"a","isDir":false}]}')).toBeNull();
    expect(decodeInternalDragPayload('{"rootId":"r","items":[{"path":"","name":"a","isDir":false}]}')).toBeNull();
  });
});

describe("rename-retry suffix selector", () => {
  it("emits the name(n).ext word form pinned by the ticket", () => {
    expect(candidateName("a.txt", 1)).toBe("a(1).txt");
    expect(candidateName("a.txt", 2)).toBe("a(2).txt");
    expect(candidateNames("a.txt", 3)).toEqual(["a(1).txt", "a(2).txt", "a(3).txt"]);
  });

  it("keeps the whole multi-dot extension (first-dot split, not last-dot)", () => {
    expect(candidateName("archive.tar.gz", 1)).toBe("archive(1).tar.gz");
  });

  it("handles extension-less names, dotfiles, and dot-only names", () => {
    expect(candidateName("README", 1)).toBe("README(1)");
    // A leading dot is not an extension split: dotfiles stay whole.
    expect(candidateName(".hidden", 1)).toBe(".hidden(1)");
    expect(candidateName(".", 1)).toBe(".(1)");
  });

  it("bounds the probe loop at the exported ceiling", () => {
    const names = candidateNames("a.txt");
    expect(names).toHaveLength(RENAME_RETRY_MAX_CANDIDATES);
    expect(names[0]).toBe("a(1).txt");
    expect(names[names.length - 1]).toBe(`a(${String(RENAME_RETRY_MAX_CANDIDATES)}).txt`);
  });
});

describe("folder-picker upload (webkitdirectory, naslo-398yo)", () => {
  function picked(name: string, relPath: string): File {
    const file = new File([new TextEncoder().encode("x") as unknown as BlobPart], name);
    Object.defineProperty(file, "webkitRelativePath", { configurable: true, value: relPath });
    return file;
  }

  it("expands the flat FileList into relative paths and every ancestor directory", () => {
    const tree = folderUploadTree([
      picked("a.txt", "trips/day1/a.txt"),
      picked("b.txt", "trips/b.txt"),
      picked("top.txt", "trips/top.txt"),
    ]);
    expect(tree.files.map((f) => f.relPath)).toEqual(["trips/day1/a.txt", "trips/b.txt", "trips/top.txt"]);
    expect(tree.dirs).toEqual(["trips", "trips/day1"]);
    expect(tree.errors).toEqual([]);
    // The mkdir plan reuses the drop facility verbatim: parents first, the
    // target directory itself never included.
    expect(collectMkdirDirs("", tree.files.map((f) => f.relPath), tree.dirs)).toEqual(["trips", "trips/day1"]);
  });

  it("normalizes backslashes and refuses absolute or escaping paths honestly", () => {
    expect(normalizeFolderRelPath("docs\\sub\\a.txt")).toBe("docs/sub/a.txt");
    expect(normalizeFolderRelPath("./docs/a.txt")).toBe("docs/a.txt");
    expect(normalizeFolderRelPath("docs//a.txt")).toBe("docs/a.txt");
    expect(normalizeFolderRelPath("/etc/passwd")).toBeNull();
    expect(normalizeFolderRelPath("../outside.txt")).toBeNull();
    expect(normalizeFolderRelPath("./")).toBeNull();

    const tree = folderUploadTree([
      picked("ok.txt", "docs/ok.txt"),
      picked("bad.txt", "../escape.txt"),
      picked("no-relative-path.txt", ""),
    ]);
    // Empty webkitRelativePath falls back to the bare name (flat file).
    expect(tree.files.map((f) => f.relPath)).toEqual(["docs/ok.txt", "no-relative-path.txt"]);
    expect(tree.errors).toEqual([{ path: "../escape.txt", message: "unusable relative path" }]);
  });
});

describe("clipboard file harvest (paste upload, naslo-398yo)", () => {
  it("collects clipboardData.files and file-backed items without duplicates", () => {
    const file = new File([new TextEncoder().encode("x") as unknown as BlobPart], "shot.png");
    const other = new File([new TextEncoder().encode("y") as unknown as BlobPart], "clip.mov");
    const files = clipboardFilesOf({
      files: [file],
      items: [
        { kind: "string", getAsFile: () => null },
        { kind: "file", getAsFile: () => file },
        { kind: "file", getAsFile: () => other },
      ],
    });
    expect(files).toEqual([file, other]);
  });

  it("returns nothing for an absent clipboard or a text-only clipboard", () => {
    expect(clipboardFilesOf(null)).toEqual([]);
    expect(clipboardFilesOf({ files: [], items: [{ kind: "string", getAsFile: () => null }] })).toEqual([]);
    expect(clipboardFilesOf({ files: [], items: [{ kind: "file" }] })).toEqual([]);
  });
});
