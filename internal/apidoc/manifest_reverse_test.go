package apidoc

// manifest_reverse_test.go — 反向钉(源注册面 → manifest,naslo-5gl①)。
//
// 既有三向钉都是「从 manifest 出发」:manifest↔spec 双向差集两边同缺即绿,
// 探针只迭代 apidoc.Routes——路由先于清单落地时(修前:selftest 六条 +
// sync preview/authorize-deletion 两条)整套钉测全绿却已破契约。本钉从
// 真实注册面出发反向求差集:internal/api 的非测试 HandleFunc 字面量里
// 每一条在役 /api/ 路由,manifest 必须在册——漏一条即红,清单式防线不再
// 有单向盲区。nasd 退役(naslo-mht4)后产品面即 internal/api 全量注册面,
// contentd-only 在册说明(NasdNotMountedRoutes 表)随归并移除,反向钉
// 无豁免腿。

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// handleFuncLiteral 匹配带方法词的路由注册("METHOD /path");纯挂载
// 模式(无方法词的子 mux 前缀)不构成逐条路由,不在此钉范围。
// naslo-b1jl:ru62 中间件收敛后注册面全量改为 mux.Handle("METHOD
// /path", gate(...)) 形态,非测试代码的 HandleFunc 字面量已为 0——
// 正则若只认 HandleFunc 便匹配空集恒绿,反向钉退化为摆设(修前实测
// 零命中)。现同时认 HandleFunc 与 Handle 两种字面量。
//
// 2026-11-06(naslo 契约轮):同时认 http.MethodGet+" /api/..." 拼接形态
// ——修前该形态(totp.go/passkey.go/auth.go/logout.go/account_password.go
// 共 14 条)整体在反向钉视野外,GET /api/v1/account/totp/status 以此
// 形态逃出 manifest+spec 双缺而无钉变红。两形态归一提取,方法词一律
// 规范化为大写。
var handleFuncLiteral = regexp.MustCompile(
	`Handle(?:Func)?\(\s*(?:"([A-Z]+) (/api/[^"]+)"|http\.Method([A-Za-z]+)\+\s*" (/api/[^"]+)")`)

// trackedGoFiles 列出 git 已跟踪的非测试 Go 文件。钉的作用域是「已提交
// 的路由面 ↔ 已提交的 manifest」:并行会话未落盘的在途新文件不计入
// (其落地提交按维护纪律必须同批带 manifest/spec——落盘后本钉立即接管)。
func trackedGoFiles(t *testing.T, repoRoot string) []string {
	t.Helper()
	// naslo-z6obl:作用域扩到 internal/managercore/*.go——SMB accounts 六条
	// 曾在 managercore 注册、反钉只扫 internal/api,三向钉全绿但契约缺席。
	// managercore 的 /api/ 路由经 Core 同源代理对 admin 可达,同属公开契约面。
	out, err := exec.Command("git", "-C", repoRoot, "ls-files", "--", "internal/api/*.go", "internal/managercore/*.go").Output()
	if err != nil {
		t.Skipf("git ls-files unavailable (%v); the reverse pin needs the tracked-file view", err)
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" || strings.HasSuffix(line, "_test.go") {
			continue
		}
		files = append(files, filepath.Join(repoRoot, line))
	}
	return files
}

func TestRegisteredRoutesAppearInManifest(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	inManifest := map[string]bool{}
	for _, r := range Routes {
		inManifest[r.Method+" "+r.Path] = true
	}

	var missing []string
	for _, path := range trackedGoFiles(t, repoRoot) {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range handleFuncLiteral.FindAllStringSubmatch(string(body), -1) {
			var key string
			if m[1] != "" {
				key = m[1] + " " + m[2]
			} else {
				// http.MethodGet+" /api/...":方法词规范化为大写。
				key = strings.ToUpper(strings.TrimPrefix(m[3], "Method")) + " " + m[4]
			}
			if inManifest[key] {
				continue
			}
			// /api/v1/service/ 是 Core→Manager 的特权协调命名空间
			//(serviceface.go 双向拒达:Core 代理拒答、Manager 令牌门内
			// 专设通道),不是公开契约面——豁免登记(naslo-z6obl 扩域时
			// 钉住的裁决)。
			if strings.HasPrefix(strings.SplitN(key, " ", 2)[1], "/api/v1/service/") {
				continue
			}
			missing = append(missing, key+"  ("+filepath.Base(path)+")")
		}
	}

	if len(missing) > 0 {
		t.Fatalf("routes registered on the real surface but absent from the manifest:\n%s\n(维护纪律:改 internal/api 路由面必须同批改 manifest 与 openapi.yaml)",
			strings.Join(missing, "\n"))
	}
}
