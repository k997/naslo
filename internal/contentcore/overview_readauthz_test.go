package contentcore

// overview_readauthz_test.go — /api/v1/protection/overview 逐主体授权半环
// 的端到端钉测(naslo-6u7jx,2026-11-03 审查轮):聚合面与 /backup/tasks
// (naslo-zcpo)、/sync/jobs(naslo-38fbb8d)读面同事实同权——backup 任务
// 事实(名/绝对 Source 路径)按 AuthorizeTaskRead 同链逐行过滤、sync 任务
// 按主体可见集过滤、folder 问法先过空间读授权(不可见答与未知同词形
// NOT_FOUND,反枚举)。修前红:未授权主体对全域问法拿到全部任务行与
// 绝对源路径。

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/protection"
	"naslo/internal/providers/restic"
)

// TestProtectionOverviewSubjectVisibility — naslo-6u7jx 验收链:未授权
// 主体全域问法拿不到任务行与源路径;授权后任务随授权可见;folder 问法
// 越权 404、授权后 200;admin 全可见。
func TestProtectionOverviewSubjectVisibility(t *testing.T) {
	needResticTest(t)
	// overview 面挂在 cfg.Backup 装配块内(诚实缺席语义),测试预置一个
	// 真实临时仓库把备份面整体点亮(newTestRepo 同款形状)。
	base := t.TempDir()
	repoDir := filepath.Join(base, "repo")
	repoCfg := restic.Config{Location: repoDir, Password: "naslo-overview-authz-test"}
	pre, err := restic.New(repoCfg)
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	if _, err := pre.LockVersion(t.Context()); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	if _, err := pre.Init(t.Context()); err != nil {
		t.Fatalf("Init: %v", err)
	}
	dataDir := filepath.Join(base, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	asm, err := buildForTest(t, AssemblyConfig{
		DataDir: dataDir, Version: "test-core",
		Backup: &BackupWiring{Repo: repoCfg},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	dir := base
	h := asm.Handler
	admin := coreWizard(t, asm)

	mkDir := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	srcAnchor := mkDir("ov-src")
	dstAnchor := mkDir("ov-dst")
	srcUID := registerRoot(t, h, admin, "ov-src", srcAnchor)
	dstUID := registerRoot(t, h, admin, "ov-dst", dstAnchor)

	// admin 事实:一个备份任务(捕获根在 src 空间)+ 一个 sync 任务
	//(双端 src/dst)——overview 的两个泄露面。捕获根目录必须在场:
	// files.read 的授权链对 rel 非空有内核 faccess 腿(zcpo 同款),
	// 缺席目录按证据缺席 fail-closed 拒,任务行会被过滤。
	if err := os.MkdirAll(filepath.Join(srcAnchor, "films"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := protection.CreateTask(context.Background(), asm.db, protection.TaskSpec{
		Name: "ov-secret-ledger", Source: filepath.Join(srcAnchor, "films"),
		Target:       filepath.Join(dir, "ov-repo"),
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	}); err != nil {
		t.Fatalf("seed backup task: %v", err)
	}
	jobUID := createSyncJob(t, h, admin, srcUID, dstUID, "")

	// 普通用户 bob(此刻无任何授权)。
	bobUID, bob := createCoreUser(t, h, admin, "bob")

	// (1) 全域问法:任务行/源路径/sync 事实按主体过滤 → 诚实空集。
	rec := doCore(t, h, http.MethodGet, "/api/v1/protection/overview", "", bob)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob overview: status %d body %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, leak := range []string{"ov-secret-ledger", srcAnchor, jobUID, srcUID, dstUID} {
		if strings.Contains(body, leak) {
			t.Fatalf("unauthorized principal must not see %q in overview: %s", leak, body)
		}
	}

	// (2) folder 问法:不可见空间答与未知空间同词形 NOT_FOUND(反枚举)。
	requireCoreNotFound(t, doCore(t, h, http.MethodGet,
		"/api/v1/protection/overview?spaceUid="+srcUID+"&path=films", "", bob))

	// (3) 授权后:任务事实随授权可见(backup 单侧捕获根在 src;sync 双端)。
	grantRoot(t, h, admin, srcUID, bobUID)
	rec = doCore(t, h, http.MethodGet, "/api/v1/protection/overview", "", bob)
	if rec.Code != http.StatusOK {
		t.Fatalf("granted overview: status %d body %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "ov-secret-ledger") {
		t.Fatalf("source-granted principal must see the backup task fact: %s", body)
	}
	if body := rec.Body.String(); strings.Contains(body, jobUID) {
		t.Fatalf("one-sided grant must not reveal the sync job (destination still invisible): %s", body)
	}
	rec = doCore(t, h, http.MethodGet,
		"/api/v1/protection/overview?spaceUid="+srcUID+"&path=films", "", bob)
	if rec.Code != http.StatusOK {
		t.Fatalf("granted folder overview: status %d body %s", rec.Code, rec.Body.String())
	}

	// (4) 双侧授权:sync 事实可见。
	grantRoot(t, h, admin, dstUID, bobUID)
	rec = doCore(t, h, http.MethodGet, "/api/v1/protection/overview", "", bob)
	if body := rec.Body.String(); !strings.Contains(body, jobUID) {
		t.Fatalf("both-sided grant must reveal the sync job: %s", body)
	}

	// (5) admin 全可见。
	rec = doCore(t, h, http.MethodGet, "/api/v1/protection/overview", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin overview: status %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "ov-secret-ledger") || !strings.Contains(body, jobUID) {
		t.Fatalf("admin must see all facts: %s", body)
	}
}
