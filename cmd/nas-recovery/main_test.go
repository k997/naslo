package main

// main_test.go — CLI 出口纪律(NX-0427,docs/audit/nexora/reports/
// cmd-misc-archtest.md §5.2:变量遮蔽曾使 CLI 拒绝打印 "null" 且 rc=0)
// 的出口配对钉测:每个子命令至少一对成功形(rc=0,stdout 正文,stderr
// 空)与拒绝形(rc!=0,stderr 带码原因,stdout 空);拒绝后再断言「什
// 么都没变」。
//
// 恢复面竖切:归档由真导出器(protection.ExportConfigArchive)从真实
// 控制库克隆铸出——CLI 的 age 缺席降级(本机无 age)由真 configvault
// 的 typed 拒绝腿单独钉住。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/configvault"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"

	_ "modernc.org/sqlite"
)

// fakeVault 是 ArchiveVault 的明文直通替身(域测试同形)。
type fakeVault struct{}

func (fakeVault) Encrypt(_ context.Context, _, inPath, outPath string) error {
	b, err := os.ReadFile(inPath)
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, b, 0o600)
}

func (fakeVault) DecryptFile(_ context.Context, _, archivePath, outPath string, maxPlaintext int64) error {
	b, err := os.ReadFile(archivePath)
	if err != nil {
		return err
	}
	if int64(len(b)) > maxPlaintext {
		return errs.E(errs.CodePayloadTooLarge, "fake vault: plaintext exceeds budget")
	}
	return os.WriteFile(outPath, b, 0o600)
}

// cliResult 是一次 run 的可观察出口。
type cliResult struct {
	rc     int
	stdout string
	stderr string
}

// runCLI 在捕获管道里跑一个子命令(exit 走 rc 字段,不真退进程)。
func runCLI(t *testing.T, deps dependencies, args ...string) cliResult {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := capture(t, &out, &errBuf, func() int {
		if err := run(args, deps); err != nil {
			fmt.Fprintln(os.Stderr, "nas-recovery:", renderErr(err))
			return 1
		}
		return 0
	})
	return cliResult{rc: code, stdout: out.String(), stderr: errBuf.String()}
}

// capture 重定向 stdout/stderr 跑 fn,返回其 rc(main 的 os.Exit 不经过
// 这里:run 返回 error,main 才退出——测试直接对 rc 编码)。
func capture(t *testing.T, out, errW *bytes.Buffer, fn func() int) int {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout, os.Stderr = wOut, wErr
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(out, rOut)
		_, _ = io.Copy(errW, rErr)
		close(done)
	}()
	rc := fn()
	os.Stdout, os.Stderr = oldOut, oldErr
	_ = wOut.Close()
	_ = wErr.Close()
	<-done
	return rc
}

// cliEnv 是 CLI 竖切的布景:老世界 dataDir(真库+真身份+活会话)+
// 另一化身世界铸出的真归档。
type cliEnv struct {
	dir            string
	binDir         string
	unitDir        string
	archive        string
	manifest       protection.ExportReceipt
	oldDigest      string
	oldIncarnation string
	newIncarnation string
}

func newCLIEnv(t *testing.T) *cliEnv {
	t.Helper()
	dir := t.TempDir()
	env := &cliEnv{dir: dir, binDir: t.TempDir(), unitDir: t.TempDir()}

	db := testutil.OpenControlCloneAt(t, filepath.Join(dir, "naslo.db"))

	// auth 面(naslo-avp):principals.json(纯 bootstrap 窗口)用真 auth
	// 构造给出;其凭据/会话权威库与恢复 CLI 的替库世界解耦(落本 temp
	// 目录,不是恢复世界的实体——恢复世界的会话钉测走下面的直接种豆)。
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

	if _, err := auth.Bootstrap(dir, authDB, authMK); err != nil {
		t.Fatalf("auth bootstrap: %v", err)
	}

	// 活库种豆:老世界一枚 ACTIVE 会话行(替库前可证明的旧登录;回执
	// sessionsRevoked 的实体)。取事实前干净关闭活库句柄:恢复的前提是
	// nasd 已停服——打开的句柄会占住 -shm,晋升前的会话撤销就无法经干
	// 净关闭把事务收进主文件(真实世界没有第二个连接;fixture 必须同一
	// 姿态)。干净关闭同时折叠种豆事务,digest 是纯主文件的稳定事实。
	seedActiveSession(t, db, "seed-live")
	if err := db.Close(); err != nil {
		t.Fatalf("close live db before staging: %v", err)
	}

	var err2 error
	env.oldDigest, _, err2 = fileDigest(filepath.Join(dir, "naslo.db"))
	if err2 != nil {
		t.Fatalf("digest old world: %v", err2)
	}
	env.oldIncarnation = peekInc(t, filepath.Join(dir, "naslo.db"))

	// 另一化身世界铸归档(替库可观察性)。
	otherPath := filepath.Join(t.TempDir(), "naslo.db")
	other := testutil.OpenControlCloneAt(t, otherPath)
	if err := other.Close(); err != nil {
		t.Fatalf("close other: %v", err)
	}
	raw, err := sql.Open("sqlite", otherPath)
	if err != nil {
		t.Fatalf("open other raw: %v", err)
	}
	if _, err := raw.Exec(`UPDATE nas_meta SET db_incarnation = 'aabbccdd11223344' WHERE singleton = 1`); err != nil {
		t.Fatalf("re-incarnate: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close other raw: %v", err)
	}
	env.newIncarnation = "aabbccdd11223344"
	other2 := testutil.ReopenControlDB(t, otherPath)
	// 候选库种豆:导出世界一枚 ACTIVE 会话行——归档快照随之自带,晋升
	// 前的撤销(§13)才有实体可堵。
	seedActiveSession(t, other2, "seed-export")
	receipt, err := protection.ExportConfigArchive(context.Background(), other2, fakeVault{},
		protection.ExportOptions{Recipient: "age1fixture", Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if err := other2.Close(); err != nil {
		t.Fatalf("close export source: %v", err)
	}
	env.archive = receipt.ArchivePath
	env.manifest = receipt
	return env
}

func (e *cliEnv) dbPath() string { return filepath.Join(e.dir, "naslo.db") }

// seedActiveSession 给一个已打开的控制库直接种一枚 ACTIVE 会话行(种豆
// 钉:naslo-avp 起会话是控制库 sessions 表的行;恢复/回滚要堵的实体必须
// 先确实在场,「读回 0」才是证据。签发语义由 auth 包自己的测试钉)。
// 写后必观察:重读 ACTIVE 计数恰一枚。
func seedActiveSession(t *testing.T, db *sqlite.DB, principalUID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions
			   (token_hash, principal_uid, credential_epoch, issued_at, idle_expires_at, absolute_expires_at, state)
			 VALUES (?, ?, 0, ?, ?, ?, 'ACTIVE')`,
			"seeded-"+strings.Repeat("cd", 28), principalUID,
			jsonx.FormatTime(now), jsonx.FormatTime(now.Add(30*time.Minute)),
			jsonx.FormatTime(now.Add(12*time.Hour)))
		return err
	})
	if err != nil {
		t.Fatalf("seed active session: %v", err)
	}
	var n int64
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT count(*) FROM sessions WHERE state = 'ACTIVE'").Scan(&n)
	}); err != nil {
		t.Fatalf("observe seeded session: %v", err)
	}
	if n != 1 {
		t.Fatalf("seeded ACTIVE session count = %d, want 1 (write-after-observe)", n)
	}
}

// countSessionsFile 打开只读文件连接数指定状态的会话行(测试探针:直接
// SQL 读磁盘上的库文件)。
func countSessionsFile(t *testing.T, path, state string) int64 {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		t.Fatalf("open %s read-only: %v", path, err)
	}
	defer func() { _ = q.Close() }()
	var n int64
	if err := q.QueryRowContext(context.Background(),
		"SELECT count(*) FROM sessions WHERE state = ?", state).Scan(&n); err != nil {
		t.Fatalf("count %s sessions in %s: %v", state, path, err)
	}
	return n
}

func fileDigest(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), n, nil
}

func peekInc(t *testing.T, path string) string {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		t.Fatalf("open read-only %s: %v", path, err)
	}
	defer func() { _ = q.Close() }()
	var inc string
	if err := q.QueryRowContext(context.Background(),
		"SELECT db_incarnation FROM nas_meta WHERE singleton = 1").Scan(&inc); err != nil {
		t.Fatalf("peek incarnation: %v", err)
	}
	return inc
}

// configvaultVault 是真 age 适配的构造别名。
func configvaultVault() configvault.Vault { return configvault.Vault{} }

func execLookPath(bin string) (string, error) { return exec.LookPath(bin) }

// ---- check 出口配对 ----

func TestCheckExitsPairWise(t *testing.T) {
	env := newCLIEnv(t)
	deps := dependencies{}

	okRes := runCLI(t, deps, "check", "-data-dir", env.dir,
		"-bin-dir", env.binDir, "-unit-dir", env.unitDir)
	if okRes.rc != 0 {
		t.Fatalf("check rc = %d, stderr: %s", okRes.rc, okRes.stderr)
	}
	if okRes.stderr != "" {
		t.Fatalf("check success must keep stderr empty, got %q", okRes.stderr)
	}
	// 权威态成员如实:控制库(会话是库内事实,naslo-avp)、principals
	// (bootstrap 窗口)、用户数据面明示。sessions.json 不复存在。
	for _, want := range []string{"control-db: current", "principals.json", "sessions", "用户数据面"} {
		if !strings.Contains(okRes.stdout, want) {
			t.Fatalf("check stdout missing %q:\n%s", want, okRes.stdout)
		}
	}
	if strings.Contains(okRes.stdout, "sessions.json") {
		t.Fatalf("check stdout still lists the retired sessions.json file:\n%s", okRes.stdout)
	}

	badRes := runCLI(t, deps, "check", "-data-dir", filepath.Join(env.dir, "missing"))
	if badRes.rc == 0 {
		t.Fatal("check on a missing data dir must exit non-zero")
	}
	if badRes.stderr == "" {
		t.Fatal("check refusal must carry a stderr reason")
	}
	if badRes.stdout != "" {
		t.Fatalf("check refusal must keep stdout empty, got %q", badRes.stdout)
	}
}

// ---- restore 出口配对 ----

func TestRestoreExitsPairWise(t *testing.T) {
	env := newCLIEnv(t)
	deps := dependencies{Vault: fakeVault{}}

	// 拒绝形 1:无 -confirm(rc!=0,stdout 空,零变更)。
	res := runCLI(t, deps, "restore", "-data-dir", env.dir,
		"-archive", env.archive, "-identity", "unused")
	if res.rc == 0 || res.stdout != "" || res.stderr == "" {
		t.Fatalf("no-confirm leg rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}
	if !strings.Contains(res.stderr, "PRECONDITION_REQUIRED") {
		t.Fatalf("no-confirm stderr = %q, want PRECONDITION_REQUIRED", res.stderr)
	}
	// 拒绝形 2:锚不符(先 preview 取真锚,再喂错锚)。
	prev := runCLI(t, deps, "restore", "-preview", "-data-dir", env.dir,
		"-archive", env.archive, "-identity", "unused")
	if prev.rc != 0 {
		t.Fatalf("preview rc = %d, stderr: %s", prev.rc, prev.stderr)
	}
	trueAnchor := anchorFromPreview(t, prev.stdout)
	res = runCLI(t, deps, "restore", "-data-dir", env.dir, "-archive", env.archive,
		"-identity", "unused", "-anchor", strings.Repeat("00", 32), "-confirm")
	if res.rc == 0 || !strings.Contains(res.stderr, "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("wrong anchor leg rc=%d stderr=%q", res.rc, res.stderr)
	}
	// 拒绝后「什么都没变」:库逐字节原样,种入的 ACTIVE 会话行原样。
	digest, _, err := fileDigest(env.dbPath())
	if err != nil || digest != env.oldDigest {
		t.Fatalf("live db changed under refusals (digest %q, err %v)", digest, err)
	}
	if got := countSessionsFile(t, env.dbPath(), "ACTIVE"); got != 1 {
		t.Fatalf("seeded ACTIVE session must survive refusals, got %d", got)
	}

	// 成功形:preview(rc=0,stdout 有锚+目标活库的会话在场事实)→
	// confirm(rc=0,stdout 回执)。
	if !strings.Contains(prev.stdout, trueAnchor) {
		t.Fatalf("preview stdout must carry the anchor %q:\n%s", trueAnchor, prev.stdout)
	}
	if !strings.Contains(prev.stdout, "active sessions in target: true") {
		t.Fatalf("preview stdout must report the seeded ACTIVE sessions in the target:\n%s", prev.stdout)
	}
	okRes := runCLI(t, deps, "restore", "-data-dir", env.dir, "-archive", env.archive,
		"-identity", "unused", "-anchor", trueAnchor, "-confirm")
	if okRes.rc != 0 || okRes.stderr != "" {
		t.Fatalf("restore success leg rc=%d stderr=%q", okRes.rc, okRes.stderr)
	}
	for _, want := range []string{"restore: OK", env.newIncarnation, "rollback-artifact", "sessions revoked: 1"} {
		if !strings.Contains(okRes.stdout, want) {
			t.Fatalf("restore stdout missing %q:\n%s", want, okRes.stdout)
		}
	}
	// 世界真的换了:化身=归档世界;旧登录不复活(写后必观察,直接 SQL
	// 读回):库内 ACTIVE=0,候选自带的那枚行已 REVOKED(晋升前撤销,
	// 不是连行删除);回滚产物保留。
	if got := peekInc(t, env.dbPath()); got != env.newIncarnation {
		t.Fatalf("incarnation after restore = %q, want %q", got, env.newIncarnation)
	}
	if got := countSessionsFile(t, env.dbPath(), "ACTIVE"); got != 0 {
		t.Fatalf("restored world still carries %d ACTIVE session(s)", got)
	}
	if got := countSessionsFile(t, env.dbPath(), "REVOKED"); got != 1 {
		t.Fatalf("restored world REVOKED sessions = %d, want 1 (snapshot row revoked)", got)
	}
	if _, err := os.Stat(env.dbPath() + ".pre-restore"); err != nil {
		t.Fatalf("rollback artifact missing: %v", err)
	}
}

// TestRestoreAgeAbsentDegradesTyped 钉 age 缺席宿主的诚实降级:真
// configvault 在 age 不在册时按 typed EXEC_CLASS_UNREGISTERED 拒绝,
// 不静默成功(本机无 age;装了 age 的宿主此腿自然变成端到端加密竖切)。
func TestRestoreAgeAbsentDegradesTyped(t *testing.T) {
	if hasAgeBin() {
		t.Skip("age 在册的宿主:此腿由真端到端竖切覆盖(NASLO_TEST_AGE_BIN 先例)")
	}
	env := newCLIEnv(t)
	deps := dependencies{Vault: configvaultVault()}
	res := runCLI(t, deps, "restore", "-preview", "-data-dir", env.dir,
		"-archive", env.archive, "-identity", "unused")
	if res.rc == 0 {
		t.Fatal("age-absent preview must not succeed")
	}
	if !strings.Contains(res.stderr, "EXEC_CLASS_UNREGISTERED") {
		t.Fatalf("age-absent stderr = %q, want EXEC_CLASS_UNREGISTERED", res.stderr)
	}
}

// ---- rollback 出口配对 ----

func TestRollbackExitsPairWise(t *testing.T) {
	env := newCLIEnv(t)
	deps := dependencies{Vault: fakeVault{}}

	// 拒绝形 1:无 -confirm。
	res := runCLI(t, deps, "rollback", "-data-dir", env.dir)
	if res.rc == 0 || res.stdout != "" || !strings.Contains(res.stderr, "PRECONDITION_REQUIRED") {
		t.Fatalf("no-confirm leg rc=%d stdout=%q stderr=%q", res.rc, res.stdout, res.stderr)
	}
	// 拒绝形 2:无产物。
	res = runCLI(t, deps, "rollback", "-data-dir", env.dir, "-confirm")
	if res.rc == 0 || !strings.Contains(res.stderr, "NOT_FOUND") {
		t.Fatalf("no-artifact leg rc=%d stderr=%q", res.rc, res.stderr)
	}
	digest, _, err := fileDigest(env.dbPath())
	if err != nil || digest != env.oldDigest {
		t.Fatalf("live db changed under refusals (digest %q, err %v)", digest, err)
	}

	// 成功形:先 restore,再 rollback(rc=0,stdout 回执,世界回老身)。
	if r := runCLI(t, deps, "restore", "-data-dir", env.dir, "-archive", env.archive,
		"-identity", "unused", "-anchor", anchorFromPreview(t,
			runCLI(t, deps, "restore", "-preview", "-data-dir", env.dir,
				"-archive", env.archive, "-identity", "unused").stdout),
		"-confirm"); r.rc != 0 {
		t.Fatalf("restore for rollback setup failed: %s", r.stderr)
	}
	okRes := runCLI(t, deps, "rollback", "-data-dir", env.dir, "-confirm")
	if okRes.rc != 0 || okRes.stderr != "" {
		t.Fatalf("rollback success leg rc=%d stderr=%q", okRes.rc, okRes.stderr)
	}
	if !strings.Contains(okRes.stdout, env.oldIncarnation) {
		t.Fatalf("rollback stdout missing the restored incarnation:\n%s", okRes.stdout)
	}
	if got := peekInc(t, env.dbPath()); got != env.oldIncarnation {
		t.Fatalf("incarnation after rollback = %q, want %q", got, env.oldIncarnation)
	}
	// 回滚不复活旧登录(§13,CLI 竖切同钉):老世界的种豆行已撤销。
	if got := countSessionsFile(t, env.dbPath(), "ACTIVE"); got != 0 {
		t.Fatalf("rolled-back world still carries %d ACTIVE session(s)", got)
	}
	// 幂等重跑:rc=0,stdout 报 already。
	again := runCLI(t, deps, "rollback", "-data-dir", env.dir, "-confirm")
	if again.rc != 0 || !strings.Contains(again.stdout, "已回滚") {
		t.Fatalf("rollback rerun rc=%d stdout=%q", again.rc, again.stdout)
	}
}

// ---- version/help 出口 ----

func TestVersionAndHelpExitZero(t *testing.T) {
	deps := dependencies{}
	for _, args := range [][]string{{"version"}, {"help"}} {
		res := runCLI(t, deps, args...)
		if res.rc != 0 || res.stdout == "" || res.stderr != "" {
			t.Fatalf("%v leg rc=%d stdout=%q stderr=%q", args, res.rc, res.stdout, res.stderr)
		}
	}
	res := runCLI(t, deps, "restore", "-data-dir", "unused", "-anchor", "x", "-confirm", "-bogus-flag")
	if res.rc == 0 {
		t.Fatal("unknown flag must exit non-zero")
	}
}

// ---- 小工具 ----

func anchorFromPreview(t *testing.T, stdout string) string {
	t.Helper()
	const key = "manifest-digest(决策锚): "
	for _, line := range strings.Split(stdout, "\n") {
		if i := strings.Index(line, key); i >= 0 {
			return strings.TrimSpace(line[i+len(key):])
		}
	}
	t.Fatalf("preview stdout carries no anchor:\n%s", stdout)
	return ""
}

func hasAgeBin() bool {
	_, err := execLookPath("age")
	return err == nil
}
