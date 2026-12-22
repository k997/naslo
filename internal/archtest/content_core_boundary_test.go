package archtest

// content_core_boundary_test.go — 独立 Content Core 的零 helper 边界钉
// (naslo-ujzr Phase 1):internal/contentcore 与 cmd/contentd 不得 import
// internal/helper——Content Core 是零 helper 依赖的运行时(特权动作族归
// 管理面),静态解析 import 块断言(与 dependency_test.go 同一解析姿势;
// _test.go 白盒文件不在检查范围)。违反即红:helper 依赖会让 Core 在没有
// nas-helper 的部署上把特权面伪装成可用。

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestContentCoreHasNoHelperDependency walks internal/contentcore and
// cmd/contentd and refuses any import of internal/helper.
func TestContentCoreHasNoHelperDependency(t *testing.T) {
	module := modulePath(t)
	roots := []string{
		filepath.Join(repoRoot, "internal", "contentcore"),
		filepath.Join(repoRoot, "cmd", "contentd"),
	}
	var violations []string
	for _, root := range roots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				imported := strings.Trim(imp.Path.Value, `"`)
				if imported == module+"/internal/helper" || strings.HasPrefix(imported, module+"/internal/helper/") {
					violations = append(violations, rel+" imports "+imported+" — the content core must stay helper-free (privileged action families belong to the management plane)")
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	for _, v := range violations {
		t.Errorf("content-core helper violation: %s", v)
	}
}
