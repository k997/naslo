package apidoc

// apidoc_test.go — 三向漂移钉测(ticket naslo-v8v):
//
//  1. TestRoutesManifestSelfConsistent:manifest 自身无重复条目;
//  2. TestOpenAPISpecMatchesManifest:docs/api/openapi.yaml 的
//     paths 方法+路径集合与 Routes 逐条相等(双向差集即红);
//  3. TestSpecErrorEnumMatchesVocabulary:spec 的 ApiErrorCode 枚举与
//     ErrorCodes 逐字相等(双向);
//  4. TestErrorVocabularyMatchesErrsRegistry:ErrorCodes 每行的状态映射
//     与 errs.Code.HTTPStatus() 活体相等(Define 漂移即红);
//  5. TestMobileSubsetPresentInManifest:mobile-scope.md §2.1 A1–A8 引用
//     的端点全部在 manifest(spec 缺 mobile 面即红)。
//
// YAML 解析:本仓不引第三方 yaml 依赖(go.mod 纪律),解析器按
// docs/api/openapi.yaml 的书写规范(canonical style,见文件头注记)做
// 缩进敏感的行级提取——只认本文件承诺的格式:paths 下路径键固定两空格、
// 方法键固定四空格;ApiErrorCode.enum 列表项固定八空格 `- `。格式漂移
// (改缩进/换键位)同样会让钉测红,这正是钉的意图。

import (
	"os"
	"regexp"
	"strings"
	"testing"

	// 空白导入全部 errs.Declare/Define 的包:词表注册发生在各包 init,
	// 不链接就没有注册表(产品二进制链接全部,故钉测也必须全部链接,
	// 否则活体核对会对每个域码误报 500)。
	_ "naslo/internal/api"
	_ "naslo/internal/domain/certs"
	_ "naslo/internal/domain/files"
	_ "naslo/internal/domain/identity"
	_ "naslo/internal/domain/identity/auth"
	_ "naslo/internal/domain/network"
	_ "naslo/internal/domain/notify"
	_ "naslo/internal/domain/protection"
	_ "naslo/internal/domain/recovery"
	_ "naslo/internal/domain/storage"
	_ "naslo/internal/domain/sync"
	_ "naslo/internal/domain/system"
	_ "naslo/internal/executil"
	_ "naslo/internal/helper"
	_ "naslo/internal/platform/hw"
	_ "naslo/internal/platform/pkgmgr"
	_ "naslo/internal/providers/configvault"
	_ "naslo/internal/providers/container"
	_ "naslo/internal/providers/instance"
	_ "naslo/internal/providers/remotemount"
	_ "naslo/internal/providers/restic"
	// zfs(naslo-vk1e):POOL_BUSY/POOL_IDENTITY_MISMATCH 的 Declare/Define
	// 在该包 init——不链接就没有注册表,反向钉会误报这两个码缺席词表。
	_ "naslo/internal/providers/zfs"
	// syncsftp(naslo-v6y):SFTP_HOST_KEY_MISMATCH 的 Declare/Define 在
	// 该包 init——不链接就没有注册表,活体核对会把它误报成默认 500。
	_ "naslo/internal/providers/syncsftp"
	_ "naslo/internal/sqlite"
	_ "naslo/internal/support"

	"naslo/internal/errs"
)

const specPath = "../../docs/api/openapi.yaml"

func readSpec(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read %s: %v (spec 是钉测的对照物,缺席即红)", specPath, err)
	}
	return string(raw)
}

// parseSpecRoutes 按 canonical style 提取 spec 的 method+path 集合:
//
//	paths:
//	  /api/v1/login:        ← 两空格路径键
//	    post:               ← 四空格方法键
func parseSpecRoutes(t *testing.T, spec string) map[string]bool {
	t.Helper()
	routes := map[string]bool{}
	var currentPath string
	inPaths := false
	pathRe := regexp.MustCompile(`^  (/\S+):\s*$`)
	methodRe := regexp.MustCompile(`^    (get|post|put|patch|delete|head|options):\s*$`)
	for i, line := range strings.Split(spec, "\n") {
		trimmed := strings.TrimRight(line, " \t")
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, " ") {
			// 顶级键:离开 paths 块。
			inPaths = trimmed == "paths:"
			currentPath = ""
			continue
		}
		if !inPaths {
			continue
		}
		if m := pathRe.FindStringSubmatch(trimmed); m != nil {
			currentPath = m[1]
			continue
		}
		if m := methodRe.FindStringSubmatch(trimmed); m != nil && currentPath != "" {
			key := strings.ToUpper(m[1]) + " " + currentPath
			if routes[key] {
				t.Fatalf("spec 重复条目:%s(line %d)", key, i+1)
			}
			routes[key] = true
		}
	}
	if len(routes) == 0 {
		t.Fatal("spec paths 未解析出任何条目:格式漂移或空文件")
	}
	return routes
}

// parseSpecErrorEnum 提取 components.schemas.ApiErrorCode.enum 的逐字列表:
//
//	ApiErrorCode:
//	  enum:
//	    - RESOURCE_VERSION_CONFLICT
func parseSpecErrorEnum(t *testing.T, spec string) []string {
	t.Helper()
	lines := strings.Split(spec, "\n")
	enumRe := regexp.MustCompile(`^        - ([A-Z0-9_]+)\s*$`)
	var codes []string
	inEnum := false
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		switch {
		case trimmed == "    ApiErrorCode:":
			inEnum = false // 等到 enum: 行才开始收
		case inEnum && trimmed == "":
			continue
		case inEnum:
			m := enumRe.FindStringSubmatch(trimmed)
			if m == nil {
				inEnum = false
				continue
			}
			codes = append(codes, m[1])
		case trimmed == "      enum:":
			inEnum = true
		}
	}
	if len(codes) == 0 {
		t.Fatal("spec 未解析出 ApiErrorCode.enum:格式漂移或空枚举")
	}
	return codes
}

func TestRoutesManifestSelfConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Routes {
		key := r.Method + " " + r.Path
		if seen[key] {
			t.Fatalf("manifest 重复条目:%s", key)
		}
		seen[key] = true
	}
	if len(Routes) == 0 {
		t.Fatal("manifest 为空")
	}
	// tag 非空:spec 分组的锚。
	for _, r := range Routes {
		if r.Tag == "" {
			t.Fatalf("manifest 条目缺 tag:%s %s", r.Method, r.Path)
		}
	}
}

func TestOpenAPISpecMatchesManifest(t *testing.T) {
	spec := parseSpecRoutes(t, readSpec(t))
	want := map[string]bool{}
	for _, r := range Routes {
		want[r.Method+" "+r.Path] = true
	}
	var missingInSpec, extraInSpec []string
	for key := range want {
		if !spec[key] {
			missingInSpec = append(missingInSpec, key)
		}
	}
	for key := range spec {
		if !want[key] {
			extraInSpec = append(extraInSpec, key)
		}
	}
	for _, k := range missingInSpec {
		t.Errorf("路由在 manifest 但缺席 spec:%s", k)
	}
	for _, k := range extraInSpec {
		t.Errorf("路由在 spec 但缺席 manifest(发明即红):%s", k)
	}
	if len(missingInSpec)+len(extraInSpec) > 0 {
		t.Fatalf("spec↔manifest 差集:缺 %d 条、多 %d 条", len(missingInSpec), len(extraInSpec))
	}
}

func TestSpecErrorEnumMatchesVocabulary(t *testing.T) {
	specCodes := parseSpecErrorEnum(t, readSpec(t))
	specSet := map[string]bool{}
	for _, c := range specCodes {
		if specSet[c] {
			t.Errorf("spec 枚举重复:%s", c)
		}
		specSet[c] = true
	}
	wantSet := map[string]bool{}
	for _, e := range ErrorCodes {
		wantSet[e.Code] = true
	}
	for _, c := range specCodes {
		if !wantSet[c] {
			t.Errorf("spec 枚举含词表外码(发明即红):%s", c)
		}
	}
	for _, e := range ErrorCodes {
		if !specSet[e.Code] {
			t.Errorf("词表码缺席 spec 枚举:%s", e.Code)
		}
	}
}

func TestErrorVocabularyMatchesErrsRegistry(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range ErrorCodes {
		if seen[e.Code] {
			t.Fatalf("词表重复:%s", e.Code)
		}
		seen[e.Code] = true
		if got := errs.Code(e.Code).HTTPStatus(); got != e.Status {
			t.Errorf("code %s:词表状态 %d ≠ errs 注册表 %d(Define 漂移)",
				e.Code, e.Status, got)
		}
	}
}

// TestErrsRegistryFullyMirroredInErrorCodes 是词表的反向钉(注册表→
// manifest):上方活体核对只从 ErrorCodes 行出发单向核对 errs,新增
// errs.Declare/Define 而漏改 manifest(+spec 枚举)时旧钉全绿——码以
// 未登记形态逃出公开词表(mobile 生成客户端与用户脚本永远看不到)。
// 本钉经 errs.All() 枚举注册表求差集,漏登记即红(与
// manifest_reverse_test 的路由反向钉同形)。
func TestErrsRegistryFullyMirroredInErrorCodes(t *testing.T) {
	inVocab := map[string]bool{}
	for _, e := range ErrorCodes {
		inVocab[e.Code] = true
	}
	var missing []string
	for _, code := range errs.All() {
		if !inVocab[string(code)] {
			missing = append(missing, string(code))
		}
	}
	if len(missing) > 0 {
		t.Fatalf("errs 注册表码缺席公开词表(manifest ErrorCodes + openapi spec 枚举须同批):\n%s\n(维护纪律:新增 errs 码必须三处登记——manifest 镜像、openapi.yaml ApiErrorCode、make mobile-api-generate)",
			strings.Join(missing, "\n"))
	}
}

func TestMobileSubsetPresentInManifest(t *testing.T) {
	manifest := map[string]bool{}
	for _, r := range Routes {
		manifest[r.Method+" "+r.Path] = true
	}
	for _, m := range MobileEndpoints {
		key := m.Method + " " + m.Path
		if !manifest[key] {
			t.Errorf("mobile-scope.md §2.1 引用端点缺席 manifest/spec:%s(%s)", key, m.Tag)
		}
	}
}
