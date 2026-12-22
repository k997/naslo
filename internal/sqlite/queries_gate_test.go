package sqlite_test

// sqlc 门禁(naslo-3ny,条件来自试点 naslo-xkn 的实证缺陷):sqlc
// v1.31.1 的 SQLite 引擎在查询文件含多字节字符时会把生成的 SQL 常量
// 静默截断(编译通过、运行必坏)。门禁在生成之前把守:internal/sqlite/
// queries/ 下任何查询文件出现非 ASCII 字节即失败,截断缺陷无从进入。

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSqlcQueryFilesAreASCIIOnly(t *testing.T) {
	entries, err := os.ReadDir("queries")
	if err != nil {
		t.Fatalf("read queries dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("queries dir is empty; expected at least one .sql query file")
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		body, err := os.ReadFile(filepath.Join("queries", e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		for i, b := range body {
			if b >= utf8.RuneSelf {
				line := 1 + bytes.Count(body[:i], []byte{'\n'})
				t.Errorf("%s: non-ASCII byte 0x%02x at line %d — query files must stay ASCII-only (sqlc multibyte truncation defect, naslo-xkn)", e.Name(), b, line)
				break
			}
		}
	}
}
