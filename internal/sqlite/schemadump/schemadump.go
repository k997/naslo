// Package schemadump 把生产迁移注册表(internal/sqlite/migrations)导出为
// sqlc 的 schema 源目录(internal/sqlite/schema/)。schema 唯一事实源仍是
// Go 迁移注册表(naslo-3ny 边界①):导出是确定性的机械搬运,不做任何手工
// 转写;提交在仓库里的导出产物由 drift 门(TestCommittedSchemaMatchesRegistry)
// 与注册表逐字节比对,防止两边漂移。
//
// 导出规则(唯一的两处规范化,均不影响语义):
//   - 每步一个文件,文件名 v%03d.sql(零填充,字典序=版本序);
//   - 文件体 = 去掉尾部空白与分号后的注册表 SQL + 恰一个 ";\n"。
//     与 pilot(naslo-xkn chaindump)相同的规范化:modernc 驱动整段执行
//     不挑剔尾分号,sqlc 的语句切分器要求每条语句以分号收尾。
//
// 不生成 Down 段、不做 PRAGMA/其他转写:本仓不提供降级,sqlc 也只读 DDL。
package schemadump

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"naslo/internal/sqlite/migrations"
)

// FileName is the on-disk name of one exported chain step.
func FileName(m migrations.Migration) string {
	return fmt.Sprintf("v%03d.sql", m.Version)
}

// FileBody renders one chain step's export body (see package comment for the
// two normalizations).
func FileBody(m migrations.Migration) string {
	return strings.TrimRight(m.SQL, " \t\n\r;") + ";\n"
}

// Export renders the whole chain into an in-memory filename→bytes map. The
// drift gate compares this against the committed internal/sqlite/schema/.
func Export(chain []migrations.Migration) map[string][]byte {
	out := make(map[string][]byte, len(chain))
	for _, m := range chain {
		out[FileName(m)] = []byte(FileBody(m))
	}
	return out
}

// Dump writes the exported chain into destDir (created if missing) and
// removes stale files from previous exports: the directory must mirror
// exactly the current registry — a leftover vNNN.sql of a renumbered or
// removed step would silently widen sqlc's schema view.
func Dump(destDir string, chain []migrations.Migration) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	want := Export(chain)
	// 先清后写:目录最终状态 = 注册表现状,不多一个文件。
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if _, keep := want[e.Name()]; !keep {
			if err := os.Remove(filepath.Join(destDir, e.Name())); err != nil {
				return err
			}
		}
	}
	names := make([]string, 0, len(want))
	for name := range want {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(destDir, name), want[name], 0o644); err != nil {
			return err
		}
	}
	return nil
}
