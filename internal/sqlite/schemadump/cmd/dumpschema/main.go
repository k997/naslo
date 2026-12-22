// Command dumpschema 把生产迁移注册表导出为 sqlc 的 schema 源目录
// (默认 internal/sqlite/schema/,与 sqlc.yaml 的 schema 路径一致)。再生成
// 入口:make gen-migrations;入库产物与注册表的漂移由 make gen-check 与
// schemadump 包内 drift 门双重把守。
package main

import (
	"fmt"
	"os"

	"naslo/internal/sqlite/migrations"
	"naslo/internal/sqlite/schemadump"
)

func main() {
	dest := "internal/sqlite/schema"
	if len(os.Args) > 1 {
		dest = os.Args[1]
	}
	chain := migrations.Chain()
	if err := schemadump.Dump(dest, chain); err != nil {
		fmt.Fprintln(os.Stderr, "dumpschema:", err)
		os.Exit(1)
	}
	fmt.Printf("dumped %d migrations to %s\n", len(chain), dest)
}
