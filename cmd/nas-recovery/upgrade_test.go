package main

// upgrade_test.go — 自升级 CLI 的出口配对钉测(NX-0427:成功=rc=0+
// stdout 正文+stderr 空;拒绝=rc!=0+stderr 带码+stdout 空;拒绝后再断言
// 「什么都没变」)。竖切:包由 CLI upgrade-build(真 ed25519)铸出、由
// 域 VerifyUpgradePackage 验证——CLI 写面与域读面之间的 wire 契约由这
// 条往返钉死;health 缺省装配(execSmokeHealth)由真进程腿单独钉住
// (脚本形 nasd,exit 0/exit 3),不 mock 自证。

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"naslo/internal/domain/recovery"
	"naslo/internal/sqlite/migrations"
	"naslo/internal/testutil"
)

// upgradeCliEnv 是 CLI 竖切布景:A/B 根(v1 脚本形三程序+指针)+
// 真控制库 + 真密钥 + CLI 铸出的 v2 包(schema 比活库新一档)。
type upgradeCliEnv struct {
	root     string
	dataDir  string
	pkg      string
	pubKey   string
	privKey  string
	anchor   string
	dbDigest string
	schema   int64
}

func newUpgradeCliEnv(t *testing.T) *upgradeCliEnv {
	t.Helper()
	env := &upgradeCliEnv{root: t.TempDir(), dataDir: t.TempDir()}
	env.pubKey = filepath.Join(t.TempDir(), "release.pub")
	env.privKey = filepath.Join(t.TempDir(), "release.key")

	res := runCLI(t, dependencies{}, "upgrade-keygen", "-priv", env.privKey, "-pub", env.pubKey)
	if res.rc != 0 || res.stderr != "" {
		t.Fatalf("keygen rc=%d stderr=%q", res.rc, res.stderr)
	}

	for _, name := range recovery.UpgradePayloadNames {
		writeScript(t, filepath.Join(env.root, "releases", "v1", name), 0)
	}
	if err := os.Symlink(filepath.Join("releases", "v1"), filepath.Join(env.root, "current")); err != nil {
		t.Fatal(err)
	}

	db := testutil.OpenControlCloneAt(t, filepath.Join(env.dataDir, "naslo.db"))
	if err := db.Close(); err != nil {
		t.Fatalf("close live db: %v", err)
	}
	var err error
	env.dbDigest, _, err = fileDigest(filepath.Join(env.dataDir, "naslo.db"))
	if err != nil {
		t.Fatal(err)
	}
	env.schema = migrations.CurrentVersion()
	env.pkg = env.build(t, "v2", env.schema+1)
	env.anchor = env.digestManifest(t, env.pkg)
	return env
}

// writeScript 造一个 exit <code> 的脚本形程序(真实可执行:缺省 health
// 腿真跑它)。
func writeScript(t *testing.T, path string, exitCode int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("#!/bin/sh\necho %s\nexit %d\n", filepath.Base(path), exitCode)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// build 用 CLI upgrade-build 铸一个版本包(CLI 写面;由域读面验证)。
func (e *upgradeCliEnv) build(t *testing.T, version string, schema int64) string {
	t.Helper()
	pkg := filepath.Join(t.TempDir(), "pkg-"+version)
	binDir := t.TempDir()
	var specs []string
	for _, name := range recovery.UpgradePayloadNames {
		p := filepath.Join(binDir, name)
		writeScript(t, p, 0)
		specs = append(specs, name+"="+p)
	}
	res := runCLI(t, dependencies{}, "upgrade-build",
		"-out", pkg, "-version", version, "-schema", fmt.Sprint(schema),
		"-bin", strings.Join(specs, ","), "-key", e.privKey)
	if res.rc != 0 || res.stderr != "" {
		t.Fatalf("upgrade-build %s rc=%d stderr=%q", version, res.rc, res.stderr)
	}
	if _, err := recovery.VerifyUpgradePackage(pkg, e.pubKey); err != nil {
		t.Fatalf("CLI-built package fails domain verification: %v", err)
	}
	digest, _, err := fileDigest(filepath.Join(pkg, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.stdout, digest[:16]) {
		t.Fatalf("build stdout missing the manifest digest:\n%s", res.stdout)
	}
	return pkg
}

func (e *upgradeCliEnv) pointer() string {
	s, err := os.Readlink(filepath.Join(e.root, "current"))
	if err != nil {
		return "unreadable:" + err.Error()
	}
	return s
}

func (e *upgradeCliEnv) markerPresent() bool {
	_, err := os.Stat(filepath.Join(e.root, "upgrade-marker.json"))
	return err == nil
}

func (e *upgradeCliEnv) hasRelease(v string) bool {
	_, err := os.Stat(filepath.Join(e.root, "releases", v))
	return err == nil
}

func (e *upgradeCliEnv) applyArgs(pkg, anchor string) []string {
	return []string{"upgrade", "-pkg", pkg, "-pubkey", e.pubKey,
		"-root", e.root, "-data-dir", e.dataDir, "-anchor", anchor}
}

func (e *upgradeCliEnv) digestManifest(t *testing.T, pkg string) string {
	t.Helper()
	digest, _, err := fileDigest(filepath.Join(pkg, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

// miniTreeDigest 是拒绝零变更的对照锚(目录树逐字节;main_test 没有同
// 名帮手,CLI 侧自带)。
func miniTreeDigest(t *testing.T, root string) string {
	t.Helper()
	h := map[string]string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		if info.Mode().IsRegular() {
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			h[rel] = fmt.Sprintf("%x", len(b)) + ":" + fmt.Sprint(info.Mode())
		} else {
			h[rel] = "dir:" + fmt.Sprint(info.Mode())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := ""
	for _, k := range keys {
		out += k + "=" + h[k] + "\n"
	}
	return out
}

// ---- keygen / build 出口配对 --------------------------------------------

func TestUpgradeKeygenAndBuildExitPairs(t *testing.T) {
	env := newUpgradeCliEnv(t)

	// keygen 重跑:已存在=拒绝(rc!=0,stderr 带码,stdout 空)。
	res := runCLI(t, dependencies{}, "upgrade-keygen", "-priv", env.privKey, "-pub", env.pubKey)
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "ALREADY_EXISTS") {
		t.Fatalf("keygen rerun rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}

	// build:坏版本名拒绝。
	res = runCLI(t, dependencies{}, "upgrade-build", "-out", t.TempDir(),
		"-version", "../evil", "-schema", "1", "-bin", "nasd=x", "-key", env.privKey)
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "UPGRADE_PACKAGE_INVALID") {
		t.Fatalf("evil version build rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}
	// build:缺私钥拒绝(不产 unsigned 包)。
	res = runCLI(t, dependencies{}, "upgrade-build", "-out", t.TempDir(),
		"-version", "v2", "-schema", "1", "-bin", "nasd=x",
		"-key", filepath.Join(t.TempDir(), "absent.key"))
	if res.rc == 0 || !strings.Contains(res.stderr, "UPGRADE_PACKAGE_INVALID") {
		t.Fatalf("missing key build rc=%d stderr=%q", res.rc, res.stderr)
	}

	// 成功形已在 newUpgradeCliEnv/build 走过(rc=0,stderr 空,digest 在
	// stdout,域验证通过)。
}

// ---- upgrade preview/apply 出口配对(注入 health) ------------------------

func TestUpgradePreviewAndApplyExitPairs(t *testing.T) {
	env := newUpgradeCliEnv(t)
	deps := dependencies{Health: func(context.Context) error { return nil }}

	// preview:rc=0,stdout 带锚与迁移范围,stderr 空。
	res := runCLI(t, deps, "upgrade", "-preview", "-pkg", env.pkg,
		"-pubkey", env.pubKey, "-root", env.root, "-data-dir", env.dataDir)
	if res.rc != 0 || res.stderr != "" {
		t.Fatalf("preview rc=%d stderr=%q", res.rc, res.stderr)
	}
	for _, want := range []string{env.digestManifest(t, env.pkg)[:16], "upgrade-migrates", "v1"} {
		if !strings.Contains(res.stdout, want) {
			t.Fatalf("preview stdout missing %q:\n%s", want, res.stdout)
		}
	}

	// 拒绝形:无 -confirm(rc!=0,stdout 空,stderr 带码;零变更)。
	res = runCLI(t, deps, env.applyArgs(env.pkg, env.anchor)...)
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "PRECONDITION_REQUIRED") {
		t.Fatalf("no-confirm rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}
	// 拒绝形:锚不符。
	res = runCLI(t, deps, append(env.applyArgs(env.pkg, strings.Repeat("ab", 32)), "-confirm")...)
	if res.rc == 0 || !strings.Contains(res.stderr, "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("wrong anchor rc=%d stderr=%q", res.rc, res.stderr)
	}
	// 拒绝后「什么都没变」:指针原位、无 v2、无 marker、库逐字节原样。
	if got := env.pointer(); got != filepath.Join("releases", "v1") {
		t.Fatalf("pointer moved under refusals: %q", got)
	}
	if env.hasRelease("v2") || env.markerPresent() {
		t.Fatal("refusals left artifacts behind")
	}
	if d, _, err := fileDigest(filepath.Join(env.dataDir, "naslo.db")); err != nil || d != env.dbDigest {
		t.Fatalf("live db changed under refusals (err %v)", err)
	}

	// 成功形:apply(rc=0,stdout 回执,stderr 空)。
	res = runCLI(t, deps, append(env.applyArgs(env.pkg, env.anchor), "-confirm")...)
	if res.rc != 0 || res.stderr != "" {
		t.Fatalf("apply rc=%d stderr=%q", res.rc, res.stderr)
	}
	for _, want := range []string{"upgrade: OK", "v1 -> v2", "restore-point"} {
		if !strings.Contains(res.stdout, want) {
			t.Fatalf("apply stdout missing %q:\n%s", want, res.stdout)
		}
	}
	if got := env.pointer(); got != filepath.Join("releases", "v2") {
		t.Fatalf("pointer after apply = %q, want releases/v2", got)
	}
	if !env.markerPresent() {
		t.Fatal("committed marker must remain as the rollback anchor")
	}
	if d, _, err := fileDigest(filepath.Join(env.dataDir, "naslo.db")); err != nil || d != env.dbDigest {
		t.Fatalf("live db changed under a pure switch (err %v)", err)
	}

	// 幂等重跑:已是目标版本(rc=0)。
	res = runCLI(t, deps, append(env.applyArgs(env.pkg, env.anchor), "-confirm")...)
	if res.rc != 0 || !strings.Contains(res.stdout, "已是目标版本") {
		t.Fatalf("rerun rc=%d stdout=%q", res.rc, res.stdout)
	}
}

// ---- 缺省 health 腿(真实 exec,不注入) ---------------------------------

func TestUpgradeDefaultHealthExecSmoke(t *testing.T) {
	env := newUpgradeCliEnv(t)

	// v2 的脚本 exit 0:缺省装配(execSmokeHealth)真跑它 → 成功。
	res := runCLI(t, dependencies{}, append(env.applyArgs(env.pkg, env.anchor), "-confirm")...)
	if res.rc != 0 || res.stderr != "" {
		t.Fatalf("apply with healthy smoke rc=%d stderr=%q", res.rc, res.stderr)
	}
	if got := env.pointer(); got != filepath.Join("releases", "v2") {
		t.Fatalf("pointer = %q, want releases/v2", got)
	}

	// v3 的 nasd exit 3:切换后冒烟失败 → 自动回滚,typed UPGRADE_FAILED。
	// 包成员本身携带 exit 3 脚本(包与 staging 同源,staging 哈希门放行;
	// 坏的是运行时行为,不是字节)。
	v3bad := filepath.Join(t.TempDir(), "pkg-v3bad")
	binDir := t.TempDir()
	var specs []string
	for _, name := range recovery.UpgradePayloadNames {
		p := filepath.Join(binDir, name)
		code := 0
		if name == "contentd" {
			// 默认 health 腿冒烟的业务进程之一退出 3:切换后自动回滚。
			code = 3
		}
		writeScript(t, p, code)
		specs = append(specs, name+"="+p)
	}
	res = runCLI(t, dependencies{}, "upgrade-build", "-out", v3bad,
		"-version", "v3", "-schema", fmt.Sprint(env.schema+2),
		"-bin", strings.Join(specs, ","), "-key", env.privKey)
	if res.rc != 0 {
		t.Fatalf("build v3bad: %s", res.stderr)
	}
	anchor := env.digestManifest(t, v3bad)
	res = runCLI(t, dependencies{}, append(env.applyArgs(v3bad, anchor), "-confirm")...)
	if res.rc == 0 || !strings.Contains(res.stderr, "UPGRADE_FAILED") {
		t.Fatalf("unhealthy smoke rc=%d stderr=%q, want UPGRADE_FAILED", res.rc, res.stderr)
	}
	// 世界已放回:指针 v2,marker 消费(回滚收口),v3 目录留存取证。
	if got := env.pointer(); got != filepath.Join("releases", "v2") {
		t.Fatalf("pointer after failed upgrade = %q, want releases/v2", got)
	}
	if env.markerPresent() {
		t.Fatal("marker survived a completed auto-rollback")
	}
	if !env.hasRelease("v3") {
		t.Fatal("failed release dir should remain for forensics")
	}
}

// ---- upgrade-rollback 出口配对(迁移失败恢复路径) ------------------------

func TestUpgradeRollbackExitPairs(t *testing.T) {
	env := newUpgradeCliEnv(t)
	deps := dependencies{Health: func(context.Context) error { return nil }}

	// 拒绝形 1:无 -confirm。
	res := runCLI(t, deps, "upgrade-rollback", "-root", env.root, "-data-dir", env.dataDir)
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "PRECONDITION_REQUIRED") {
		t.Fatalf("no-confirm rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}
	// 拒绝形 2:无 marker(无升级在途)。
	res = runCLI(t, deps, "upgrade-rollback", "-root", env.root, "-data-dir", env.dataDir, "-confirm")
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "NOT_FOUND") {
		t.Fatalf("no-marker rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}

	// 成功形:apply → 模拟新版本迁移 → rollback(库放回迁移前世界)。
	res = runCLI(t, deps, append(env.applyArgs(env.pkg, env.anchor), "-confirm")...)
	if res.rc != 0 {
		t.Fatalf("apply: %s", res.stderr)
	}
	raw, err := sql.Open("sqlite", filepath.Join(env.dataDir, "naslo.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE cli_migration_probe(x)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE nas_meta SET schema_version = schema_version + 1 WHERE singleton = 1`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	res = runCLI(t, deps, "upgrade-rollback", "-root", env.root, "-data-dir", env.dataDir, "-confirm")
	if res.rc != 0 || res.stderr != "" {
		t.Fatalf("rollback rc=%d stderr=%q", res.rc, res.stderr)
	}
	for _, want := range []string{"upgrade-rollback: OK", "v1", "restore-point"} {
		if !strings.Contains(res.stdout, want) {
			t.Fatalf("rollback stdout missing %q:\n%s", want, res.stdout)
		}
	}
	if got := env.pointer(); got != filepath.Join("releases", "v1") {
		t.Fatalf("pointer after rollback = %q, want releases/v1", got)
	}
	if d, _, err := fileDigest(filepath.Join(env.dataDir, "naslo.db")); err != nil || d != env.dbDigest {
		t.Fatalf("live db after rollback differs from the pre-upgrade bytes (err %v)", err)
	}
	if env.markerPresent() {
		t.Fatal("marker survived a completed rollback")
	}

	// 幂等:回滚完成后再滚=如实无事可滚(rc!=0)。
	res = runCLI(t, deps, "upgrade-rollback", "-root", env.root, "-data-dir", env.dataDir, "-confirm")
	if res.rc == 0 || !strings.Contains(res.stderr, "NOT_FOUND") {
		t.Fatalf("rerun rollback rc=%d stderr=%q", res.rc, res.stderr)
	}
}
