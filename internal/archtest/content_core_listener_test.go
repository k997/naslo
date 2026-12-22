package archtest

// content_core_listener_test.go — 服务命名空间「仅本机可达」契约的静态门
// (naslo-h3cee③;serviceface.go:20-31 自述的『全树单一监听』事实):
// Content Core 树(cmd/contentd + internal 的服务命名空间)不得创建监听,
// 唯一例外是显式登记的站点(allowedListenerSites,每条带理由)。未来树内
// 新增监听(最可能的形态:TLS 面)没有这道门就是静默放宽 loopback-only
// 契约——本门把它变成装配期即红的显式裁决。
//
// 判定形状:net.Listen / net.ListenUnix* / net.ListenConfig 声明与
// ListenConfig.Listen / tls.Listen / http.ListenAndServe* / net/http.Serve /
// (*http.Server).ListenAndServe / ListenAndServeTLS / .Serve(经本文件内
// 「标识符 = &http.Server{…}」赋值追踪接收者)。判定是 AST 调用形状不是
// import(_test.go 与 testdata 不在范围:httptest 是白盒测试的合法监听)。
// 服务面自身(serviceface.go)没有第二个监听是它的契约前提,不是注释能
// 保护的——2026-10-23 的 grep 证据由本门升级为常驻门。

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// coreListenerTrees 是「仅本机可达」契约所在的 Content Core 树(服务命名
// 空间的全部装配、面、域与设施包;与 content_core_boundary_test.go 同一
// 树词汇的超集)。
var coreListenerTrees = []string{
	"cmd/contentd", "internal/contentcore", "internal/assembly", "internal/api",
	"internal/domain", "internal/events", "internal/operation", "internal/sqlite",
	"internal/integrations", "internal/platform", "internal/support",
	"internal/observe", "internal/schedule", "internal/appstream",
	"internal/configarchive", "internal/executil",
}

// allowedListenerSites 是显式登记的监听创建点。每条必须带理由;死条目由
// 门尾的活性检查删除(同 TestAllowlistEntriesAreLive 纪律)。新监听要么进
// 这张表(显式裁决,写明它与 loopback-only 契约的关系),要么是对契约本身
// 的放宽(改 architecture.md 的裁决,不静默)。
var allowedListenerSites = map[string]string{
	// 唯一的 serve 监听:http.Server(Handler = asm.Handler),地址经
	// ValidatePlainListenAddr 钉在 loopback 词形(main.go)。
	"cmd/contentd/main.go": "the Core's single serve listener; ValidatePlainListenAddr pins its loopback-only shape",
	// LAN 发现信标:每个网卡地址一个公告监听——它就是发现面本身,产品
	// 即监听;loopback-only 契约管的是服务命名空间,不是发现面的公告。
	"internal/domain/discovery/beacon.go": "the LAN discovery beacon: one announce listener per interface address IS the discovery product",
	// 瞬时 bind 探针:ProbeTCPPPort 打开即关(同一调用内),应答「该端口
	// 是否被占」;永不 serve——冲突探测的证据通道,不是服务监听。
	"internal/platform/hw/probe.go": "transient bind probe: ProbeTCPPort opens and immediately closes a listener to answer 'is this port owned'; it never serves",
}

// listenerCallViolations parses one production source file and reports the
// banned listener-creation shapes in it. Factored out pure (path is for
// diagnostics only) so the red examples exercise the machinery without
// touching the tree.
func listenerCallViolations(rel string, src []byte) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return []string{rel + " does not parse: " + err.Error()}
	}
	var violations []string
	// 本文件内的接收者追踪:「标识符 = &http.Server{…}」与 net.ListenConfig
	// 声明(合成/本地)——.Serve/.Listen 的调用形状据此判定(无类型检查的
	// 静态门以文件内赋值为界;误报以显式豁免解决,漏报以本红例钉住形状)。
	servers := map[string]bool{}
	listenCfgs := map[string]bool{}

	flag := func(pos token.Pos, shape string) {
		violations = append(violations, fmt.Sprintf(
			"%s:%d creates a listener (%s) — the Core trees have exactly one serving listener (cmd/contentd/main.go) plus the explicitly registered sites in allowedListenerSites; a second listener silently widens the loopback-only service contract (naslo-h3cee③)",
			rel, fset.Position(pos).Line, shape))
	}

	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.AssignStmt:
			// srv := &http.Server{…} / lc := &net.ListenConfig{…}
			for i, rhs := range v.Rhs {
				if lit, ok := rhs.(*ast.UnaryExpr); ok && lit.Op == token.AND {
					rhs = lit.X
				}
				if lit, ok := rhs.(*ast.CompositeLit); ok {
					rhs = lit.Type
				}
				sel, ok := rhs.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				x, ok := sel.X.(*ast.Ident)
				if !ok {
					continue
				}
				if i >= len(v.Lhs) {
					continue
				}
				id, ok := v.Lhs[i].(*ast.Ident)
				if !ok {
					continue
				}
				switch {
				case x.Name == "http" && sel.Sel.Name == "Server":
					servers[id.Name] = true
				case x.Name == "net" && sel.Sel.Name == "ListenConfig":
					listenCfgs[id.Name] = true
					flag(v.Pos(), "net.ListenConfig literal")
				}
			}
		case *ast.GenDecl:
			// var lc net.ListenConfig
			if v.Tok != token.VAR {
				return true
			}
			for _, spec := range v.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				sel, ok := vs.Type.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == "net" && sel.Sel.Name == "ListenConfig" {
					for _, name := range vs.Names {
						listenCfgs[name.Name] = true
					}
					flag(v.Pos(), "net.ListenConfig declaration")
				}
			}
		case *ast.CallExpr:
			sel, ok := v.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch x := sel.X.(type) {
			case *ast.Ident:
				switch {
				case x.Name == "net" && (sel.Sel.Name == "Listen" || sel.Sel.Name == "ListenUnix" || sel.Sel.Name == "ListenUnixgram"):
					flag(v.Pos(), "net."+sel.Sel.Name)
				case x.Name == "tls" && sel.Sel.Name == "Listen":
					flag(v.Pos(), "tls.Listen")
				case x.Name == "http" && (sel.Sel.Name == "ListenAndServe" || sel.Sel.Name == "ListenAndServeTLS" || sel.Sel.Name == "Serve"):
					flag(v.Pos(), "http."+sel.Sel.Name)
				case sel.Sel.Name == "ListenAndServe" || sel.Sel.Name == "ListenAndServeTLS":
					// 这两个方法名是 *http.Server 的专属形状(任何接收者)。
					flag(v.Pos(), "(*http.Server)."+sel.Sel.Name)
				case sel.Sel.Name == "Serve" && servers[x.Name]:
					flag(v.Pos(), "(*http.Server).Serve")
				case sel.Sel.Name == "Listen" && listenCfgs[x.Name]:
					flag(v.Pos(), "ListenConfig.Listen")
				}
			}
		}
		return true
	})
	return violations
}

// TestCoreTreesHaveOneListenerSite walks the Core trees' production files
// and refuses any listener-creation shape outside the explicitly registered
// sites; it then keeps the registered sites honest (live, still creating).
func TestCoreTreesHaveOneListenerSite(t *testing.T) {
	var violations []string
	for _, tree := range coreListenerTrees {
		root := filepath.Join(repoRoot, filepath.FromSlash(tree))
		walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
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
			rel = filepath.ToSlash(rel)
			if _, allowed := allowedListenerSites[rel]; allowed {
				return nil // 显式登记站点:门尾活性检查管它
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			violations = append(violations, listenerCallViolations(rel, src)...)
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", tree, walkErr)
		}
	}
	// 豁免活性:每个登记站点必须仍存在、仍命中监听形状——服务面迁移或
	// 探针退场后,死条目必须删除而不是替新监听背书。
	var sites []string
	for rel := range allowedListenerSites {
		sites = append(sites, rel)
	}
	sort.Strings(sites)
	for _, rel := range sites {
		src, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			violations = append(violations, "stale allowed site: "+rel+" is missing: "+err.Error())
			continue
		}
		if n := len(listenerCallViolations(rel, src)); n == 0 {
			violations = append(violations, "stale allowed site: "+rel+" no longer creates a listener; prune the entry (reason: "+allowedListenerSites[rel]+")")
		}
	}
	for _, v := range violations {
		t.Errorf("%s", v)
	}
}

// TestCoreListenerGateMachineryRedExample pins the matcher with synthetic
// red and green sources (TestViolationRedExamples 同方法学):每一个被禁形状
// 都被抓到、合法的 mux 装配/拨号/探测面零误报、同一违规源落在登记站点则
// 由门豁免(活性检查仍钉住它)。
func TestCoreListenerGateMachineryRedExample(t *testing.T) {
	red := []byte(`package planted
import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
)

func boot(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	var lc net.ListenConfig
	l2, err := lc.Listen(context.Background(), "tcp4", addr)
	_ = l2
	unix, err := net.ListenUnix("unix", &net.UnixAddr{Name: addr})
	_ = unix
	tls1, err := tls.Listen("tcp", addr, nil)
	_ = tls1
	srv := &http.Server{}
	go srv.Serve(ln)
	go http.ListenAndServe(addr, nil)
	go http.ListenAndServeTLS(addr, "", "")
	return err
}`)
	vs := listenerCallViolations("internal/contentcore/planted.go", red)
	for _, shape := range []string{
		"net.Listen)", "net.ListenConfig declaration", "ListenConfig.Listen",
		"net.ListenUnix)", "tls.Listen)", "(*http.Server).Serve)",
		"http.ListenAndServe)", "http.ListenAndServeTLS)",
	} {
		found := false
		for _, v := range vs {
			if strings.Contains(v, shape) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("red example must flag %s; got %v", shape, vs)
		}
	}

	green := []byte(`package clean
import (
	"net"
	"net/http"
)

// mux 装配、拨号与轮询不是监听:http.Client/HandleFunc/ServeMux/Close 都合法。
func wire(mux *http.ServeMux, addr string) error {
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {})
	srv := &http.Server{Handler: mux} // 仅构造,不 serve(serve 形状才是监听)
	_ = srv
	conn, err := net.Dial("tcp", addr)
	_ = conn
	return err
}
`)
	if vs := listenerCallViolations("internal/contentcore/clean.go", green); len(vs) != 0 {
		t.Errorf("green example must not be flagged; got %v", vs)
	}
}
