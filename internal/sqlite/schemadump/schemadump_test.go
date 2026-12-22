package schemadump

// drift 门:提交在 internal/sqlite/schema/ 的导出产物必须与当前注册表
// 逐字节一致(naslo-3ny 边界①的自动门禁)。注册表任何一步变更(新增
// vNNN、改写既有步)都会让本测试变红,强制走 make gen-migrations 再生成,
// sqlc 永远不会消费一份过期 schema 快照。

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/sqlite/migrations"
)

// committedSchemaDir is the sqlc schema source directory declared in
// sqlc.yaml, relative to this package directory.
const committedSchemaDir = "../schema"

func TestCommittedSchemaMatchesRegistry(t *testing.T) {
	want := Export(migrations.Chain())
	if len(want) == 0 {
		t.Fatal("registry exported zero files; migration chain is empty")
	}
	entries, err := os.ReadDir(committedSchemaDir)
	if err != nil {
		t.Fatalf("read committed schema dir: %v", err)
	}
	seen := make(map[string]bool)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		seen[name] = true
		wantBody, ok := want[name]
		if !ok {
			t.Errorf("committed schema file %s has no registry counterpart (stale export; run make gen-migrations)", name)
			continue
		}
		gotBody, err := os.ReadFile(filepath.Join(committedSchemaDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if !bytes.Equal(gotBody, wantBody) {
			t.Errorf("schema export %s drifted from the registry (run make gen-migrations)", name)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("registry step %s missing from committed schema dir (run make gen-migrations)", name)
		}
	}
}
