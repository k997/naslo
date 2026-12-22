package identity

// d1a #1 持久性钉测:LoadOrCreateMasterKey 首建 master key 文件后,
// 必须 fsync 文件所在目录的条目——首装时该文件是全部密封版本的唯一
// 钥匙副本,没有目录 fsync,掉电可以让整个文件条目从未存在过。
// seam = 包级 var syncDir(见 secret_material.go):测试记录调用,
// 真实 fsync 照常执行。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateMasterKeyFsyncsContainingDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.key")
	var calls []string
	orig := syncDir
	syncDir = func(p string) error {
		calls = append(calls, p)
		return orig(p)
	}
	t.Cleanup(func() { syncDir = orig })

	if _, err := LoadOrCreateMasterKey(path); err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	if len(calls) != 1 || calls[0] != path {
		t.Fatalf("create fsync calls = %v, want exactly one on the new key file", calls)
	}
	// 写后必观察:seam 不吞真实 fsync,钥匙文件确实落盘。
	if fi, err := os.Stat(path); err != nil {
		t.Fatalf("master key file missing after create: %v", err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("master key file mode = %v, want 0600", fi.Mode().Perm())
	}

	// 加载已有文件不新增目录条目:不允许出现目录 fsync。
	calls = nil
	if _, err := LoadOrCreateMasterKey(path); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("reload fsync calls = %v, want none", calls)
	}
}
