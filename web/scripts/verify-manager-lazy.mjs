/*
 * verify:manager-lazy (naslo-rpjx Phase 3, single-build ruling) — the
 * build-time pin of the ONE-dist manager-module discipline. Asserts, over
 * the single built tree (internal/web/dist):
 *
 *   1. no second web entry exists (no manager.html / manager-entry.js);
 *   2. walking the STATIC import graph from index.html's entry module
 *      (from"..."/import"..." specifiers — the dynamic import("...")
 *      call form is deliberately NOT followed) never reaches a file
 *      carrying the manager canary: core-only sessions never execute
 *      manager module code;
 *   3. the canary EXISTS in some file of the same dist — the manager
 *      lazy chunk is part of the single build (a missing canary means
 *      the chunk was dropped or the canary import severed);
 *   4. no file references the retired /manager/ui surface.
 *
 * The same facts are pinned from the Go side over the committed embed FS
 * (internal/web/embed_test.go TestDistManagerCodeIsLazyOnly) — this
 * script is the faster feedback loop inside `npm run build`.
 *
 * Exit code 0 = pass; any violation prints the offending file and
 * exits 1.
 */
import { readdirSync, existsSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

const CANARY = "naslo-manager-module";
const DIST = new URL("../../internal/web/dist", import.meta.url).pathname;

/** All files under root, relative paths. */
function walk(root) {
  const out = [];
  const visit = (dir) => {
    for (const name of readdirSync(dir)) {
      const full = join(dir, name);
      if (statSync(full).isDirectory()) visit(full);
      else out.push(full);
    }
  };
  visit(root);
  return out;
}

let failed = false;
const fail = (message) => {
  failed = true;
  console.error(`verify:manager-lazy: FAIL ${message}`);
};

// --- 1. one web, one entry -------------------------------------------------
for (const stray of ["manager.html", "manager-entry.js"]) {
  if (existsSync(join(DIST, stray))) {
    fail(`dist carries the retired second entry ${stray}`);
  }
}

const files = walk(DIST);

// --- entry module ------------------------------------------------------------
const index = readFileSync(join(DIST, "index.html"), "utf8");
const entryRefs = [...index.matchAll(/(?:src|href)="([^"]+\.js)"/g)].map((m) => m[1].replace(/^\//, ""));
if (entryRefs.length === 0) {
  fail("index.html references no entry .js module");
}

/** Static import specifiers of a built ESM file (from"x" / import"x";
 * the dynamic call form import( is excluded on purpose). */
function staticImports(body) {
  const out = [];
  // Built ESM references its chunks by RELATIVE specifiers only — a
  // `from"`/`import"` match whose capture does not start with ./ or /
  // is a string-content false positive (e.g. `transform"`), skipped.
  for (const m of body.matchAll(/from"([.\/][^"]*)"/g)) out.push(m[1].replace(/^\//, ""));
  for (const m of body.matchAll(/import"([.\/][^"]*)"/g)) out.push(m[1].replace(/^\//, ""));
  return out;
}

// --- 2. static reachability never crosses into the manager module -----------
const byName = new Map(files.map((f) => [f.slice(DIST.length + 1), f]));
const reachable = new Set();
const stack = [...entryRefs];
while (stack.length > 0) {
  const name = stack.pop();
  if (reachable.has(name)) continue;
  const full = byName.get(name);
  if (full === undefined) {
    fail(`entry graph references ${name} which is not in the dist`);
    reachable.add(name);
    continue;
  }
  reachable.add(name);
  const body = readFileSync(full, "utf8");
  if (body.includes(CANARY)) {
    fail(`statically reachable ${name} carries the manager canary ${CANARY}`);
  }
  if (body.includes("/manager/ui")) {
    fail(`${name} references the retired /manager/ui surface`);
  }
  for (const dep of staticImports(body)) {
    if (!reachable.has(dep)) stack.push(dep);
  }
}

// --- 3. the lazy chunk exists in the same dist ------------------------------
let canarySeen = false;
for (const file of files) {
  if (/\.(js|mjs|css|html|svg|map|txt)$/.test(file) && readFileSync(file, "utf8").includes(CANARY)) {
    canarySeen = true;
    if (reachable.has(file.slice(DIST.length + 1))) {
      fail(`manager canary file ${file} is statically reachable`);
    }
  }
}
if (!canarySeen) {
  fail(`no dist file carries the manager canary ${CANARY} — the manager lazy chunk is missing`);
}

if (failed) process.exit(1);
console.log(`verify:manager-lazy: ok (${files.length} files, ${reachable.size} statically reachable, manager chunk lazy)`);
