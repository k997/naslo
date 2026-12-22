package web

import (
	"io/fs"
	"strings"
	"testing"
)

// TestDistEmbedMountable pins the contract with web/vite.config.ts's
// outDir: the committed dist must expose index.html at the root of the
// embedded filesystem, and every asset path referenced by index.html's
// module/preload tags must exist (guards against a build that emitted
// paths outside the embed tree).
func TestDistEmbedMountable(t *testing.T) {
	sub, err := Dist()
	if err != nil {
		t.Fatalf("Dist: %v", err)
	}
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	body := string(index)
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(body)), "<!doctype html>") {
		t.Fatalf("index.html does not start with a doctype: %q", body[:min(40, len(body))])
	}
	// Every local asset reference ("/assets/..." absolute paths from the
	// Vite build) must resolve inside the embed tree.
	for _, ref := range assetRefs(body) {
		if strings.HasPrefix(ref, "/") {
			ref = strings.TrimPrefix(ref, "/")
		}
		if _, err := fs.Stat(sub, ref); err != nil {
			t.Errorf("index.html references %q which is not embedded: %v", ref, err)
		}
	}
}

// assetRefs extracts src/href attributes pointing at the dist root.
func assetRefs(html string) []string {
	var refs []string
	for _, attr := range []string{`src="`, `href="`} {
		rest := html
		for {
			i := strings.Index(rest, attr)
			if i < 0 {
				break
			}
			rest = rest[i+len(attr):]
			j := strings.Index(rest, `"`)
			if j < 0 {
				break
			}
			ref := rest[:j]
			rest = rest[j:]
			if strings.HasPrefix(ref, "/assets/") || strings.HasPrefix(ref, "assets/") {
				refs = append(refs, ref)
			}
		}
	}
	return refs
}

func TestDistRejectsEmptyIndex(t *testing.T) {
	// Dist() is the packaging gate: index.html must be present.
	sub, err := Dist()
	if err != nil {
		t.Fatalf("Dist: %v", err)
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		t.Fatalf("index.html missing: %v", err)
	}
}

// managerModuleCanary mirrors web/src/apps/managerApp/canary.ts — the
// literal the manager lazy chunk carries (window-property write the
// minifier cannot drop). Its presence in a file STATICALLY reachable
// from the core entry would mean a manager-only source leaked into the
// entry's module graph (the manager module may only be reached through
// the shell's runtime dynamic import — the capability-gated loader).
const managerModuleCanary = "naslo-manager-module"

// TestDistManagerCodeIsLazyOnly is the Go-side pin of the single-build
// manager-module discipline (naslo-rpjx Phase 3,单一 Web 构建裁决;
// build-time half in web/scripts/verify-manager-lazy.mjs):
//
//  1. walk the STATIC import graph from index.html's entry module: no
//     reachable file may carry the manager canary — core-only sessions
//     never execute manager module code;
//  2. the canary MUST exist in some file of the same dist (the lazy
//     chunk is part of the single build; a missing canary means the
//     manager chunk was dropped or the canary import was severed);
//  3. no file may reference the retired /manager/ui surface.
//
// Static-import scanning: built ESM output references its dependencies
// as from"..." / import"..." literals; the loader's dynamic import is
// the call form import("...") and is deliberately NOT followed.
func TestDistManagerCodeIsLazyOnly(t *testing.T) {
	sub, err := Dist()
	if err != nil {
		t.Fatalf("Dist: %v", err)
	}
	entry := entryModule(t, sub)

	reachable := map[string]bool{}
	stack := []string{entry}
	for len(stack) > 0 {
		name := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reachable[name] {
			continue
		}
		reachable[name] = true
		data, err := fs.ReadFile(sub, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(data), managerModuleCanary) {
			t.Errorf("statically reachable %s carries the manager canary %q (manager code must stay behind the dynamic import)", name, managerModuleCanary)
		}
		if strings.Contains(string(data), "/manager/ui") {
			t.Errorf("%s references the retired /manager/ui surface", name)
		}
		for _, dep := range staticImports(string(data)) {
			if !reachable[dep] {
				stack = append(stack, dep)
			}
		}
	}

	canarySeen := false
	err = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(sub, path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), managerModuleCanary) {
			canarySeen = true
			if reachable[path] {
				t.Errorf("manager canary file %s is statically reachable", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk dist: %v", err)
	}
	if !canarySeen {
		t.Errorf("no file in dist carries the manager canary %q — the manager lazy chunk is missing from the single build", managerModuleCanary)
	}
}

// entryModule resolves the single module script index.html loads (the
// core entry chunk).
func entryModule(t *testing.T, sub fs.FS) string {
	t.Helper()
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	for _, ref := range assetRefs(string(index)) {
		if strings.HasSuffix(ref, ".js") {
			return strings.TrimPrefix(ref, "/")
		}
	}
	t.Fatal("index.html references no entry .js module")
	return ""
}

// staticImports extracts module specifiers of STATIC imports from a
// built ESM file: `from"chunk.js"` / `import"chunk.js"` forms (bare
// specifiers cannot appear — the build bundles everything relative).
// The dynamic call form `import("...")` is excluded on purpose.
func staticImports(body string) []string {
	var out []string
	rest := body
	for {
		i := strings.Index(rest, `from"`)
		if i < 0 {
			break
		}
		rest = rest[i+len(`from"`):]
		// Built ESM references its chunks by RELATIVE specifiers only —
		// a from" whose text does not start with ./ or / is a
		// string-content false positive (e.g. transform"), skipped.
		if len(rest) > 0 && rest[0] != '.' && rest[0] != '/' {
			continue
		}
		j := strings.Index(rest, `"`)
		if j < 0 {
			break
		}
		out = append(out, strings.TrimPrefix(rest[:j], "/"))
		rest = rest[j:]
	}
	// Side-effect static import: import"./x.js" (not the call form
	// import( — the opening parenthesis discriminates).
	rest = body
	for {
		i := strings.Index(rest, `import"`)
		if i < 0 {
			break
		}
		rest = rest[i+len(`import"`):]
		if len(rest) > 0 && rest[0] != '.' && rest[0] != '/' {
			continue
		}
		// Reject the dynamic call form by checking the preceding rune is
		// not part of an expression expecting "(": import" is static.
		rest = rest[i+len(`import"`):]
		j := strings.Index(rest, `"`)
		if j < 0 {
			break
		}
		out = append(out, strings.TrimPrefix(rest[:j], "/"))
		rest = rest[j:]
	}
	return out
}
