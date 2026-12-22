// Package archtest 落地依赖方向门：静态解析 internal/ 下每个生产 Go
// 文件的 import 块，断言 architecture.md §2 的可静态判定子集——
//
//	(a) domain 各包互不 import（跨域事实经小接口由装配层注入）
//	(b) api 不 import sqlite/providers/platform 实现（只面向领域与公共设施）
//	(c) providers 不 import api
//	(d) platform 不 import domain
//	(e) 公共设施不依赖具体业务领域
//	(f) internal/helper 不直接或传递依赖 import os/exec 的包（无通用
//	    exec：动作是编译期 registry 的绝对路径条目，进程 spawn 由
//	    cmd/nas-helper 注入；直接 import 与经仓内包的传递 import 都按
//	    违规判定——executil 自持 os/exec，只查直接 import 拦不住它）
//
// cmd/ 在装配层，不在检查范围（它允许 import 一切）；_test.go 不在范围
// （白盒测试合法地跨包搭 fixture）。违反以 (文件 → 导入包 — 规则) 列出。
// 豁免清单从空开始：每条豁免必须带理由，且活性测试保证死条目被删除。
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// repoRoot is the repository root, derived from this file's location so the
// check works no matter which directory the test binary runs from.
var repoRoot = func() string {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		panic("archtest: cannot locate dependency_test.go")
	}
	// thisFile: <root>/internal/archtest/dependency_test.go
	return filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
}()

// allowEntry is one explicitly documented exception to the rules below.
// Every entry must carry the reason it exists.
type allowEntry struct {
	importerFile string // repo-relative file path of the importer
	importedPkg  string // full import path that would otherwise violate
	because      string
}

// allowlisted is the current exception set — intentionally empty. Adding an
// entry requires a documented justification here; a stale entry fails
// TestAllowlistEntriesAreLive so dead exceptions get pruned.
var allowlisted = []allowEntry{}

// modulePath reads the module directive from go.mod.
func modulePath(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	t.Fatal("go.mod has no module directive")
	return ""
}

// TestDependencyDirections walks internal/ and asserts the documented
// dependency rules' statically decidable subset.
func TestDependencyDirections(t *testing.T) {
	module := modulePath(t)
	fset := token.NewFileSet()

	var violations []string
	err := filepath.Walk(filepath.Join(repoRoot, "internal"), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		// Judge against repo-relative paths so the rules read like the docs.
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			imported := strings.Trim(imp.Path.Value, `"`)
			// Documented exceptions are checked first so they stay visible
			// at the only place imports are judged.
			if rule, bad := violation(module, rel, imported); bad && !allowedByList(rel, imported) {
				violations = append(violations, rel+" imports "+imported+" — "+rule)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	for _, v := range violations {
		t.Errorf("dependency violation: %s", v)
	}
}

// TestAllowlistEntriesAreLive keeps the exception set honest: every entry
// must point at an existing file whose import is still a rule violation.
// An entry that no longer matches anything is stale and must be deleted.
func TestAllowlistEntriesAreLive(t *testing.T) {
	if problems := checkAllowlist(modulePath(t), allowlisted); len(problems) > 0 {
		for _, p := range problems {
			t.Error(p)
		}
	}
}

// checkAllowlist validates one exception set and returns human-readable
// problems; empty means the set is live. Factored out so the red tests can
// exercise the machinery without mutating the global list.
func checkAllowlist(module string, entries []allowEntry) []string {
	var problems []string
	for _, a := range entries {
		if a.because == "" {
			problems = append(problems, "allowlist entry "+a.importerFile+" -> "+a.importedPkg+" has no justification")
		}
		b, err := os.ReadFile(filepath.Join(repoRoot, a.importerFile))
		if err != nil {
			problems = append(problems, "allowlist entry points at missing file "+a.importerFile+": "+err.Error())
			continue
		}
		if !strings.Contains(string(b), `"`+a.importedPkg+`"`) {
			problems = append(problems, "stale allowlist entry: "+a.importerFile+" no longer imports "+a.importedPkg+"; prune the entry")
		}
		if _, bad := violation(module, a.importerFile, a.importedPkg); !bad {
			problems = append(problems, "stale allowlist entry: "+a.importerFile+" -> "+a.importedPkg+" is not a violation any more; prune the entry")
		}
	}
	return problems
}

// violation judges one (file, import) pair against rules (a)–(f). bad=true
// means the pair violates; rule names the breached clause.
func violation(module, file, imported string) (rule string, bad bool) {
	// Test files are out of scope: white-box fixtures legitimately build
	// from other packages. (The production walk also filters them; judging
	// here keeps the rule self-contained.)
	if strings.HasSuffix(file, "_test.go") {
		return "", false
	}
	// (f) helper 无通用 exec：internal/helper/** 不得 import os/exec——
	// 特权执行面只允许编译期 registry 的绝对路径动作，进程 spawn 由
	// cmd/nas-helper 组装层注入（architecture.md §12）。先于模块内前缀
	// 判定：这是对标准库导入的规则。
	if strings.HasPrefix(file, "internal/helper/") && imported == "os/exec" {
		return "internal/helper must not import os/exec; actions are compile-time registry entries and the process runner is injected by cmd/nas-helper (无通用 exec)", true
	}
	if !strings.HasPrefix(imported, module+"/internal/") {
		return "", false // standard library / external module
	}
	// rel is the import path in repo-relative form; the path helpers judge
	// repo-relative shapes so the rules read like the docs.
	rel := strings.TrimPrefix(imported, module+"/")

	// (a) domain ↔ domain: internal/domain/<x>[/<sub>] must not import
	// internal/domain/<y>[/<sub>].
	if fd := pathDomain(file); fd != "" {
		if id := pathDomain(rel); id != "" && id != fd {
			return "domain must not import another domain; declare a small interface and let the assembly layer (contentcore/managercore) inject it (architecture.md §2)", true
		}
	}

	// (b) api must not import storage/protocol/platform implementations.
	if strings.HasPrefix(file, "internal/api/") {
		switch {
		case rel == "internal/sqlite" || strings.HasPrefix(rel, "internal/sqlite/"):
			return "api must not import the persistence adapter; the API surface calls domain services and facilities, implementations are injected by the assembly layer (architecture.md §2)", true
		case strings.HasPrefix(rel, "internal/providers/"):
			return "api must not import a provider; the API surface calls domain services, implementations are injected by the assembly layer (architecture.md §2)", true
		case strings.HasPrefix(rel, "internal/platform/"):
			return "api must not import a platform adapter; the API surface calls domain services, implementations are injected by the assembly layer (architecture.md §2)", true
		}
	}

	// (c) providers must not import the API layer.
	if strings.HasPrefix(file, "internal/providers/") && rel == "internal/api" {
		return "provider must not import the API layer; providers face their domain's contract (architecture.md §2)", true
	}

	// (d) platform must not import domain implementations.
	if strings.HasPrefix(file, "internal/platform/") {
		if id := pathDomain(rel); id != "" {
			return "platform must not import a domain; declare a consumer-side interface and let the assembly layer (contentcore/managercore) inject it (architecture.md §2)", true
		}
	}

	// (e) 公共设施 must not depend on business domains.
	if inFacilityRoot(file) && pathDomain(rel) != "" {
		return "公共设施 must not depend on a business domain (architecture.md §2: 公共设施不能依赖具体业务领域)", true
	}
	return "", false
}

// facilityRoots are the shared infrastructure packages: they may depend on
// each other (and stdlib/external), never on a business domain.
// notify/audit 不是公共设施根:architecture.md §2 把通知与审计保持为
// 各领域内的薄功能,实现在 internal/domain/{notify,audit}。
// support/executil/appstream/schedule/apidoc 五包的文件头均承诺
// 「零业务领域 import」;rule (e) 就是该承诺的静态门。
var facilityRoots = []string{
	"internal/sqlite", "internal/errs", "internal/jsonx", "internal/ids",
	"internal/events", "internal/operation", "internal/observe", "internal/api",
	"internal/helper", "internal/web",
	"internal/testutil", "internal/configarchive",
	"internal/support", "internal/executil", "internal/appstream",
	"internal/schedule", "internal/apidoc",
}

// inFacilityRoot reports whether the repo-relative file path lies directly
// under one of the facility packages.
func inFacilityRoot(file string) bool {
	for _, root := range facilityRoots {
		if strings.HasPrefix(file, root+"/") {
			return true
		}
	}
	return false
}

// pathDomain returns the domain name when the repo-relative file path lies
// under internal/domain/<name>[/<sub>], and "" for anything outside it.
func pathDomain(file string) string {
	const root = "internal/domain"
	rest, ok := strings.CutPrefix(file, root+"/")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// allowedByList reports whether the (file, import) pair matches an explicit
// allowlist entry.
func allowedByList(file, imported string) bool {
	for _, a := range allowlisted {
		if a.importerFile == file && a.importedPkg == imported {
			return true
		}
	}
	return false
}

// importGraph builds the production import graph of the repository: package
// import path (module-prefixed) → the set of import paths its production
// files declare, plus the flag set of packages that import "os/exec" directly.
// Only production files count (_test.go is the white-box exception everywhere
// else in this gate); testdata directories are skipped — the go tool ignores
// them and so does the build. Files outside the module (none today) and
// standard-library imports are opaque: the closure walks repo packages only,
// with "os/exec" itself flagged wherever it appears directly.
func importGraph(t *testing.T, module string) (graph map[string]map[string]bool, directExec map[string]bool) {
	t.Helper()
	graph = map[string]map[string]bool{}
	directExec = map[string]bool{}
	err := filepath.Walk(repoRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			// .git and testdata are not build inputs; prune the walk there.
			name := info.Name()
			if path != repoRoot && (name == ".git" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		pkg := module + "/" + filepath.Dir(rel)
		file, err := parser.ParseFile(fsetFor(t), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		if graph[pkg] == nil {
			graph[pkg] = map[string]bool{}
		}
		for _, imp := range file.Imports {
			imported := strings.Trim(imp.Path.Value, `"`)
			if imported == "os/exec" {
				directExec[pkg] = true
			}
			if strings.HasPrefix(imported, module+"/") {
				graph[pkg][imported] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo for import graph: %v", err)
	}
	return graph, directExec
}

// fsetFor lazily shares one FileSet for the graph walk (diagnostics only).
var sharedFset token.FileSet

func fsetFor(t *testing.T) *token.FileSet { return &sharedFset }

// execReachViolations answers rule (f)'s transitive clause over a synthetic
// or real graph: starting from the given package set, every repo package
// reachable through module-internal imports that imports "os/exec" directly
// is a violation. Returns one violation per reached package (sorted for
// stable output). Factored out pure so the red/green examples exercise the
// machinery without touching the tree.
func execReachViolations(graph map[string]map[string]bool, directExec map[string]bool, start []string) []string {
	seen := map[string]bool{}
	var found []string
	var visit func(pkg string)
	visit = func(pkg string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		if directExec[pkg] {
			found = append(found, pkg)
		}
		for next := range graph[pkg] {
			visit(next)
		}
	}
	for _, s := range start {
		visit(s)
	}
	sort.Strings(found)
	return found
}

// TestHelperTransitiveExecBoundary upgrades rule (f) from the direct-import
// clause (TestDependencyDirections) to the full statement: internal/helper
// must not depend on an os/exec-importing package directly OR transitively.
// The spawn seam is the Runner injected by cmd/nas-helper; executil carries
// its own os/exec face, so a helper→executil edge re-opens the very surface
// the direct clause claims is closed (naslo-yxcjw: aggDatasetMountpointProbe
// executed executil.Run in the root process, invisible to the direct check).
func TestHelperTransitiveExecBoundary(t *testing.T) {
	module := modulePath(t)
	graph, directExec := importGraph(t, module)

	// Start set: every package the production helper files import (helper's
	// own files are judged by the direct clause; the closure starts one edge
	// out). A helper file importing "os/exec" itself is flagged here too —
	// the direct clause's start is the file, this is the package view.
	start := map[string]bool{}
	direct := filepath.Join(repoRoot, "internal", "helper")
	err := filepath.Walk(direct, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(&sharedFset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			imported := strings.Trim(imp.Path.Value, `"`)
			if imported == "os/exec" {
				start[module+"/internal/helper"] = true
			}
			if strings.HasPrefix(imported, module+"/") {
				start[imported] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/helper imports: %v", err)
	}
	var names []string
	for name := range start {
		names = append(names, name)
	}
	sort.Strings(names)
	if violations := execReachViolations(graph, directExec, names); len(violations) > 0 {
		for _, v := range violations {
			t.Errorf("transitive exec violation: internal/helper reaches %s which imports os/exec; the process spawn face is the cmd/nas-helper-injected Runner only (无通用 exec, rule f)", v)
		}
	}
}

// TestExecReachViolationsMachinery pins the transitive machinery with red and
// green graphs: a helper→executil→os/exec chain is caught, a chain through a
// clean facility is not, and the finding is reported for the exec-carrying
// package regardless of graph depth.
func TestExecReachViolationsMachinery(t *testing.T) {
	graph := map[string]map[string]bool{
		"naslo/internal/helper":   {"naslo/internal/executil": true, "naslo/internal/errs": true},
		"naslo/internal/executil": {"naslo/internal/errs": true},
		"naslo/internal/errs":     {"naslo/internal/jsonx": true},
		"naslo/internal/jsonx":    {},
	}
	directExec := map[string]bool{"naslo/internal/executil": true}
	start := []string{"naslo/internal/errs", "naslo/internal/jsonx"}
	if got := execReachViolations(graph, directExec, start); len(got) != 0 {
		t.Fatalf("clean closure reported %v, want none", got)
	}
	// The executil edge in the start set (what actions_agg.go had) is caught,
	// and so is the same package reached one hop deeper.
	start = []string{"naslo/internal/executil", "naslo/internal/errs"}
	if got := execReachViolations(graph, directExec, start); len(got) != 1 || got[0] != "naslo/internal/executil" {
		t.Fatalf("executil closure reported %v, want [naslo/internal/executil]", got)
	}
	// A deeper chain: helper → mid → leaf, leaf carries os/exec.
	graph["naslo/internal/helper"] = map[string]bool{"naslo/internal/mid": true}
	graph["naslo/internal/mid"] = map[string]bool{"naslo/internal/leaf": true}
	graph["naslo/internal/leaf"] = map[string]bool{}
	directExec = map[string]bool{"naslo/internal/leaf": true}
	start = []string{"naslo/internal/helper"}
	if got := execReachViolations(graph, directExec, start); len(got) != 1 || got[0] != "naslo/internal/leaf" {
		t.Fatalf("deep chain reported %v, want [naslo/internal/leaf]", got)
	}
}

// TestViolationRedExamples pins the rules with red examples: every forbidden
// direction is caught, every legitimate direction passes. The acceptance
// gate for rule changes — a rule edit must keep these verdicts or update
// them deliberately.
func TestViolationRedExamples(t *testing.T) {
	const module = "naslo"
	red := []struct {
		file, imported string
	}{
		// (a) domain ↔ domain, in both directions and across subpackages.
		{"internal/domain/storage/service.go", module + "/internal/domain/sharing"},
		{"internal/domain/sharing/bindings.go", module + "/internal/domain/files/list.go"},
		{"internal/domain/storage/sub/x.go", module + "/internal/domain/apps"},
		// (b) api must not import implementations.
		{"internal/api/router.go", module + "/internal/sqlite"},
		{"internal/api/router.go", module + "/internal/sqlite/opdb"},
		{"internal/api/router.go", module + "/internal/providers/smb"},
		{"internal/api/router.go", module + "/internal/platform/mount"},
		// (c) providers must not import the API layer.
		{"internal/providers/smb/render.go", module + "/internal/api"},
		// (d) platform must not import a domain.
		{"internal/platform/mount/linux.go", module + "/internal/domain/storage"},
		{"internal/platform/hw/probe.go", module + "/internal/domain/system"},
		// (e) 公共设施 must not depend on a domain.
		{"internal/events/bus.go", module + "/internal/domain/storage"},
		{"internal/operation/runner.go", module + "/internal/domain/protection"},
		{"internal/testutil/retry.go", module + "/internal/domain/storage"},
		{"internal/support/bundle.go", module + "/internal/domain/storage"},
		{"internal/executil/registry.go", module + "/internal/domain/storage"},
		{"internal/appstream/registry.go", module + "/internal/domain/system"},
		{"internal/schedule/schedule.go", module + "/internal/domain/protection"},
		{"internal/apidoc/manifest.go", module + "/internal/domain/files"},
		// (f) helper 无通用 exec：任何 helper 文件都不得 import os/exec。
		{"internal/helper/server.go", "os/exec"},
		{"internal/helper/actions_mount.go", "os/exec"},
		{"internal/helper/sub/x.go", "os/exec"},
	}
	for _, c := range red {
		rule, bad := violation(module, c.file, c.imported)
		if !bad {
			t.Errorf("red example must violate: %s imports %s", c.file, c.imported)
		}
		if rule == "" {
			t.Errorf("violation must name the breached rule: %s imports %s", c.file, c.imported)
		}
	}
	green := []struct {
		file, imported string
	}{
		// Cross-domain via a small interface the assembly injects: the
		// interface lives with the consumer and passes no package dependency.
		{"internal/domain/storage/service.go", module + "/internal/sqlite"},
		{"internal/domain/storage/service.go", module + "/internal/errs"},
		{"internal/domain/storage/sub/x.go", module + "/internal/domain/storage/y.go"},
		{"internal/api/router.go", module + "/internal/errs"},
		{"internal/api/router.go", module + "/internal/jsonx"},
		{"internal/api/router.go", module + "/internal/operation"},
		{"internal/providers/smb/render.go", module + "/internal/helper"},
		{"internal/platform/mount/linux.go", module + "/internal/helper"},
		{"internal/platform/mount/linux.go", module + "/internal/sqlite"},
		{"internal/events/bus.go", module + "/internal/jsonx"},
		{"internal/testutil/clone.go", module + "/internal/sqlite"},
		{"internal/testutil/clone.go", module + "/internal/errs"},
		// Standard library and external modules are out of scope.
		{"internal/domain/storage/service.go", "context"},
		{"internal/sqlite/open.go", "modernc.org/sqlite"},
		// cmd/ is the assembly layer: everything is allowed there.
		{"cmd/nasd/assemble.go", module + "/internal/domain/storage"},
		{"cmd/nasd/assemble.go", module + "/internal/providers/smb"},
		{"cmd/nasd/assemble.go", module + "/internal/platform/mount"},
		{"cmd/nasd/assemble.go", module + "/internal/sqlite"},
		// The production runner is the ONE os/exec face, injected by the
		// cmd/nas-helper assembly; stdlib/external imports of helper itself
		// (x/sys for SO_PEERCRED/flock) stay out of scope.
		{"cmd/nas-helper/runner.go", "os/exec"},
		{"internal/helper/server.go", "golang.org/x/sys/unix"},
		// Test files are out of scope (white-box fixtures).
		{"internal/domain/storage/service_test.go", module + "/internal/domain/sharing"},
	}
	for _, c := range green {
		if _, bad := violation(module, c.file, c.imported); bad {
			t.Errorf("green example must not violate: %s imports %s", c.file, c.imported)
		}
	}
}

// TestAllowlistMachineryRedExample: the liveness machinery surfaces a
// missing file, an import that vanished and a missing justification — so a
// stale exception cannot hide. (The live-entry pass path is exercised by
// TestAllowlistEntriesAreLive over the real, currently empty, list.)
func TestAllowlistMachineryRedExample(t *testing.T) {
	stale := []allowEntry{
		{importerFile: "internal/does/not/exist.go", importedPkg: "naslo/internal/domain/storage", because: "historical"},
		{importerFile: "internal/events/doc.go", importedPkg: "naslo/internal/errs", because: "not a violation any more"},
		{importerFile: "internal/events/doc.go", importedPkg: "naslo/internal/domain/storage"},
	}
	if problems := checkAllowlist("naslo", stale); len(problems) != 5 {
		t.Errorf("checkAllowlist(stale) = %d problems, want 5: %v", len(problems), problems)
	}
}
