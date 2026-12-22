//go:build linux

package faccess

import (
	"os"
	"path/filepath"
	"testing"
)

// 三值钉测(f7k.4 验收):EACCES=ProvenNo(chmod 000 真腿)、可读=ProvenYes、
// 其他失败=Unknown(ENOENT/ELOOP 注入)。root 绕过 DAC,ProvenNo 腿按
// vertical_test.go 的 euid 先例显式 skip(是内核 DAC 事实的门,不是工具缺席)。
func TestAccessThreeValueVerdicts(t *testing.T) {
	root := t.TempDir()
	readable := filepath.Join(root, "readable")
	if err := os.WriteFile(readable, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if v, d := Access(readable, ModeRead); v != ProvenYes {
		t.Fatalf("readable file: verdict=%s detail=%q, want ProvenYes", v, d)
	}
	if v, d := Access(readable, ModeExecute); v != ProvenNo {
		t.Fatalf("non-executable as %v: verdict=%s detail=%q, want ProvenNo (EACCES)", ModeExecute, v, d)
	}
	if v, d := Access(readable, ModeWrite); v != ProvenYes {
		t.Fatalf("0600 file write by owner: verdict=%s detail=%q, want ProvenYes", v, d)
	}

	// 缺席目标:ENOENT 不是"无权限"——Unknown(整层不判定)。
	if v, d := Access(filepath.Join(root, "absent"), ModeRead); v != Unknown {
		t.Fatalf("absent path: verdict=%s detail=%q, want Unknown", v, d)
	}

	// 符号链接环:ELOOP 同样是证据缺失,不是拒绝。
	a := filepath.Join(root, "loop-a")
	b := filepath.Join(root, "loop-b")
	if err := os.Symlink(b, a); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a, b); err != nil {
		t.Fatal(err)
	}
	v, d := Access(a, ModeRead)
	if v != Unknown {
		t.Fatalf("symlink loop: verdict=%s detail=%q, want Unknown", v, d)
	}
	if d == "" {
		t.Fatal("Unknown must carry its errno detail")
	}
}

// chmod 000 真腿:非 root 下 EACCES → ProvenNo(已证实的无)。目录搜索权
// 拒绝(不可穿越父目录)走同一条 EACCES 通道,一并钉死。
func TestAccessProvenNoOnDeniedBits(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses DAC: chmod 000 is not a denial for uid 0; the EACCES legs need a non-root caller (same euid gate as the f7k.3 vertical precedent)")
	}
	root := t.TempDir()
	closed := filepath.Join(root, "closed")
	if err := os.WriteFile(closed, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o600) })

	if v, d := Access(closed, ModeRead); v != ProvenNo {
		t.Fatalf("chmod 000 file read: verdict=%s detail=%q, want ProvenNo (EACCES is a proven no, not Unknown)", v, d)
	}

	// 不可穿越的父目录:子路径读问询以同一 EACCES 拒绝(DAC 拒绝浮出的
	// 第二形态——目录 x 位)。先建内层再封目录(封了就建不进去了)。
	box := filepath.Join(root, "box")
	if err := os.MkdirAll(box, 0o700); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(box, "inner")
	if err := os.WriteFile(inner, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(box, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(box, 0o700) })
	if v, _ := Access(inner, ModeRead); v != ProvenNo {
		t.Fatalf("non-searchable parent: verdict=%v, want ProvenNo", v)
	}
}

// 词汇冻结:Verdict 的字符串值是对外 JSON 呈现形状,改名即漂移。
func TestVerdictVocabularyFrozen(t *testing.T) {
	for c, want := range map[Verdict]string{
		ProvenYes: "ProvenYes",
		ProvenNo:  "ProvenNo",
		Unknown:   "Unknown",
	} {
		if string(c) != want {
			t.Fatalf("verdict vocabulary drifted: %q != %q", c, want)
		}
	}
}
