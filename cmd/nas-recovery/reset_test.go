package main

// reset_test.go — 配置重置子命令的出口配对钉测(NX-0427 出口纪律):
// 拒绝形(rc!=0,stderr 带码原因,stdout 空)与成功形(rc=0,stdout
// 正文,stderr 空)逐对,拒绝后再断言「什么都没变」;成功后再断言实际
// 落盘事实(真 fs:控制面成员换出、用户数据面与外部配置逐字节未动)。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// resetCLIEnv 是 reset 竖切的布景:完整老世界(真库+真身份窗口+全套
// 控制面成员+用户数据面)+数据目录之外的外部 fstab。
type resetCLIEnv struct {
	dir      string // dataDir
	fstab    string // 外部配置(数据目录之外)
	dbDigest string
	userDoc  []byte
	fstabDoc []byte
}

func newResetCLIEnv(t *testing.T) *resetCLIEnv {
	t.Helper()
	outer := t.TempDir()
	env := &resetCLIEnv{
		dir:      filepath.Join(outer, "data"),
		fstab:    filepath.Join(outer, "fstab"),
		userDoc:  []byte("user file content\n"),
		fstabDoc: []byte("/dev/sdZ9 /mnt/old ext4 defaults 0 0\n"),
	}
	if err := os.MkdirAll(env.dir, 0o700); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	writeFile(t, env.fstab, env.fstabDoc, 0o644)

	db := testutil.OpenControlCloneAt(t, filepath.Join(env.dir, "naslo.db"))
	seedActiveSession(t, db, "seed-live")
	if err := db.Close(); err != nil {
		t.Fatalf("close live db: %v", err)
	}
	var err error
	env.dbDigest, _, err = fileDigest(filepath.Join(env.dir, "naslo.db"))
	if err != nil {
		t.Fatalf("digest old world: %v", err)
	}

	authDB, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open auth control db: %v", err)
	}
	t.Cleanup(func() { _ = authDB.Close() })
	authMK, err := identity.LoadOrCreateMasterKey(filepath.Join(t.TempDir(), identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("identity master key: %v", err)
	}
	if _, err := auth.Bootstrap(env.dir, authDB, authMK); err != nil {
		t.Fatalf("auth bootstrap: %v", err)
	}
	if _, err := identity.LoadOrCreateMasterKey(filepath.Join(env.dir, "secret-master.key")); err != nil {
		t.Fatalf("master key: %v", err)
	}
	writeFile(t, filepath.Join(env.dir, "token.key"), []byte("old-hmac\n"), 0o600)
	writeFile(t, filepath.Join(env.dir, "login_limits.json"), []byte(`{}`), 0o600)
	writeFile(t, filepath.Join(env.dir, "state", "setup-state.json"), []byte(`{"completed":true}`), 0o600)
	writeFile(t, filepath.Join(env.dir, "data", "pool1", "movie.mkv"), env.userDoc, 0o600)
	return env
}

// writeFile 落一个固定内容的文件(铸造臂用;父目录自动创建)。
func writeFile(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// ---- reset 出口配对 ----

func TestResetExitsPairWise(t *testing.T) {
	env := newResetCLIEnv(t)
	deps := dependencies{}

	// 拒绝形 1:无 -confirm(rc!=0,stdout 空,零变更)。
	res := runCLI(t, deps, "reset", "-data-dir", env.dir)
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "PRECONDITION_REQUIRED") {
		t.Fatalf("no-confirm leg rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}
	// 拒绝后「什么都没变」:库逐字节原样,首装窗口在位。
	digest, _, err := fileDigest(filepath.Join(env.dir, "naslo.db"))
	if err != nil || digest != env.dbDigest {
		t.Fatalf("live db changed under refusal (digest %q, err %v)", digest, err)
	}
	if _, err := os.Lstat(filepath.Join(env.dir, "principals.json")); err != nil {
		t.Fatalf("principals.json must survive refusal: %v", err)
	}

	// 拒绝形 2:锚不符(带 -confirm 喂错锚)。
	res = runCLI(t, deps, "reset", "-data-dir", env.dir, "-anchor", strings.Repeat("00", 32), "-confirm")
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("wrong-anchor leg rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}

	// 成功形 1:preview(rc=0,stdout 有锚+失去/保留两清单,stderr 空)。
	prev := runCLI(t, deps, "reset", "-preview", "-data-dir", env.dir)
	if prev.rc != 0 || prev.stderr != "" {
		t.Fatalf("preview leg rc=%d stderr=%q", prev.rc, prev.stderr)
	}
	for _, want := range []string{"anchor(决策锚): " + env.dbDigest, "将失去", "sessions-active", "将保留", "data", "fstab", "新管理员凭据"} {
		if !strings.Contains(prev.stdout, want) {
			t.Fatalf("preview stdout missing %q:\n%s", want, prev.stdout)
		}
	}

	// 成功形 2:确认执行(rc=0,stdout 回执;stderr 空)。
	okRes := runCLI(t, deps, "reset", "-data-dir", env.dir, "-anchor", env.dbDigest, "-confirm")
	if okRes.rc != 0 || okRes.stderr != "" {
		t.Fatalf("reset success leg rc=%d stderr=%q", okRes.rc, okRes.stderr)
	}
	for _, want := range []string{"nas-recovery reset: OK", "artifact-dir:", "moved: naslo.db", "moved: principals.json", "新管理员凭据"} {
		if !strings.Contains(okRes.stdout, want) {
			t.Fatalf("reset stdout missing %q:\n%s", want, okRes.stdout)
		}
	}
	// 实际落盘事实:控制面成员在活路径缺席,用户数据面逐字节幸存,
	// 外部 fstab 逐字节幸存(负向钉测:外部配置重写=红)。
	for _, name := range []string{"naslo.db", "principals.json", "secret-master.key", "token.key", "login_limits.json", "state"} {
		if _, err := os.Lstat(filepath.Join(env.dir, name)); !os.IsNotExist(err) {
			t.Fatalf("member %s still at live path after reset (err=%v)", name, err)
		}
	}
	gotUser, err := os.ReadFile(filepath.Join(env.dir, "data", "pool1", "movie.mkv"))
	if err != nil || string(gotUser) != string(env.userDoc) {
		t.Fatalf("user data changed after reset (err=%v)", err)
	}
	gotFstab, err := os.ReadFile(env.fstab)
	if err != nil || string(gotFstab) != string(env.fstabDoc) {
		t.Fatalf("external fstab changed after reset (err=%v)", err)
	}
	artifactDir := fieldFromStdout(t, okRes.stdout, "  artifact-dir: ")
	if _, err := os.Lstat(filepath.Join(artifactDir, "naslo.db")); err != nil {
		t.Fatalf("old world db missing from artifact dir: %v", err)
	}

	// 幂等重跑:rc=0,如实注记无事可做。
	again := runCLI(t, deps, "reset", "-data-dir", env.dir, "-anchor", "absent", "-confirm")
	if again.rc != 0 || again.stderr != "" {
		t.Fatalf("idempotent rerun rc=%d stderr=%q", again.rc, again.stderr)
	}
	if !strings.Contains(again.stdout, "nothing was moved") {
		t.Fatalf("idempotent rerun must report nothing-to-do:\n%s", again.stdout)
	}
}

// TestResetHelpListsSubcommand 钉 help 面与新子命令同步。
func TestResetHelpListsSubcommand(t *testing.T) {
	res := runCLI(t, dependencies{}, "help")
	if res.rc != 0 || !strings.Contains(res.stdout, "reset") {
		t.Fatalf("help must list reset:\n%s", res.stdout)
	}
}

// fieldFromStdout 从回执 stdout 里按前缀取字段值(artifact-dir 提取)。
func fieldFromStdout(t *testing.T, stdout, key string) string {
	t.Helper()
	for _, line := range strings.Split(stdout, "\n") {
		if i := strings.Index(line, key); i >= 0 {
			return strings.TrimSpace(line[i+len(key):])
		}
	}
	t.Fatalf("stdout carries no %q:\n%s", key, stdout)
	return ""
}
