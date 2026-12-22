package main

// diagnose_test.go — diagnose 子命令的装配钉测:CLI 出口纪律、闭集来源
// 报告、产物落盘与拒绝覆盖;域内敏感零命中/闭集钉测在 internal/domain/
// recovery/diagnose_test.go,这里只钉组合根接线。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/recovery"
)

func TestDiagnoseCLI(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "naslo.db"), []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := runCLI(t, dependencies{}, "diagnose", "-data-dir", dir)
	if r.rc != 0 || r.stderr != "" {
		t.Fatalf("diagnose rc = %d stderr = %q", r.rc, r.stderr)
	}
	// 回执带闭集来源与产物路径;产物在恢复工作目录内。
	for _, want := range append(recovery.DiagnoseSources(), filepath.Join(dir, "recovery")) {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("stdout = %q, want %q", r.stdout, want)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "recovery"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("recovery dir entries = %v err = %v, want exactly the artifact", entries, err)
	}
	artifact := filepath.Join(dir, "recovery", entries[0].Name())
	info, err := os.Stat(artifact)
	if err != nil {
		t.Fatalf("stat artifact: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("artifact mode = %v, want 0600", info.Mode().Perm())
	}

	// 同名 -out 拒绝覆盖(rc!=0 + stderr 带码,磁盘不变)。
	before, err := os.ReadFile(artifact)
	if err != nil {
		t.Fatal(err)
	}
	r = runCLI(t, dependencies{}, "diagnose", "-data-dir", dir, "-out", artifact)
	if r.rc == 0 || !strings.Contains(r.stderr, "ALREADY_EXISTS") {
		t.Fatalf("overwrite rc = %d stderr = %q, want typed ALREADY_EXISTS refusal", r.rc, r.stderr)
	}
	after, err := os.ReadFile(artifact)
	if err != nil || string(before) != string(after) {
		t.Fatalf("refused diagnose changed the artifact (err=%v)", err)
	}

	// 数据目录缺席 = typed NOT_FOUND 拒绝。
	r = runCLI(t, dependencies{}, "diagnose", "-data-dir", filepath.Join(dir, "nope"))
	if r.rc == 0 || !strings.Contains(r.stderr, "NOT_FOUND") {
		t.Fatalf("missing data-dir rc = %d stderr = %q, want typed NOT_FOUND", r.rc, r.stderr)
	}
}
