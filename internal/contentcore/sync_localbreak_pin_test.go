package contentcore

// sync_localbreak_pin_test.go — naslo-kdic8 装配级钉(2026-11-18 代裁决;
// naslo-bfvli A 半翻转)。
//
// 裁决方向:A(接入本机 fslocal 的 SyncTransport 适配器)+B(可见性判定
// 与 sync_endpoints 并集对齐)。本文件钉住 A 半落地后的装配事实:以本机
// storage UID 创建的任务在生产装配下走 syncTransportLeg 的 local 分支
// (uid 命中 storage binding → internal/providers/syncfslocal),run 终态
// COMPLETED,目的端字节可读回。
//
// 翻转契约(syncfslocal 落地前本钉钉的是断裂现状 BLOCKED/
// ENDPOINT_UNAVAILABLE):本地适配器 + leg local 分支是终态从 BLOCKED
// 变为 COMPLETED 的唯一原因——sync_endpoints 注册表仍然零行(本机任务
// 不依赖远端登记),而 run 不再在 endpointFor 处失败。翻转是本次实现的
// 直接结果,不是掩盖;若未来装配再次退回「恒为 SFTP leg」,本钉先以
// 终态 ≠ COMPLETED 变红。
//
// 修前红(A 半实现前,同一驱动以本文件断言运行):逐字失败于
// "run terminal = BLOCKED/ENDPOINT_UNAVAILABLE"(存档
// /tmp/bfvli-pin-red.log)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/api"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// waitSyncRunOperationTerminal 轮询 operation runner 直到手动运行的操作
// 终态(手动运行与自动调度共用同一 runner;BLOCKED 是引擎的合法终局,
// 操作行本身 succeeded)。
func waitSyncRunOperationTerminal(t *testing.T, runner *operation.Runner, opID string) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), opID)
		if err != nil {
			t.Fatalf("runner.Get(%s): %v", opID, err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("sync run operation %s never reached a terminal state", opID)
	return operation.Operation{}
}

// submitSyncRun 走生产 HTTP 面提交一次手动运行(admin 门 + 幂等键头)。
func submitSyncRun(t *testing.T, h http.Handler, admin []*http.Cookie, jobUID, idemKey string) api.SyncRunAccepted {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/jobs/"+jobUID+"/run", nil)
	for _, c := range admin {
		req.AddCookie(c)
	}
	req.Header.Set(api.HeaderIdempotencyKey, idemKey)
	for _, c := range admin {
		if c.Name == api.CSRFCookieName {
			req.Header.Set(api.CSRFHeaderName, c.Value)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit sync run: status %d body %s", rec.Code, rec.Body.String())
	}
	var accepted api.SyncRunAccepted
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode run accepted: %v (%s)", err, rec.Body.String())
	}
	if accepted.UID == "" {
		t.Fatalf("run accepted carries no operation uid: %s", rec.Body.String())
	}
	return accepted
}

// TestSyncLocalStorageRunAssemblyRun 钉本机 storage 任务在生产装配下的
// run 终态与目的端效果(A 半翻转后的契约,见文件头)。
func TestSyncLocalStorageRunAssemblyRun(t *testing.T) {
	dir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{
		DataDir:      dir,
		Version:      "test-core",
		LANDiscovery: LANDiscoveryWiring{Disabled: true},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	h := asm.Handler
	admin := coreWizard(t, asm)

	mkDir := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	srcDir := mkDir("sync-local-src")
	dstDir := mkDir("sync-local-dst")
	const content = "alpha"
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	srcUID := registerRoot(t, h, admin, "sync-local-src", srcDir)
	dstUID := registerRoot(t, h, admin, "sync-local-dst", dstDir)

	// 产品文档唯一支持形态(§8.2):任务双侧都是本机已登记 Storage Space。
	jobUID := createSyncJob(t, h, admin, srcUID, dstUID, "MIRROR_UPDATE")

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	accepted := submitSyncRun(t, h, admin, jobUID, "bfvli-pin-1")
	op := waitSyncRunOperationTerminal(t, asm.runner, accepted.UID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("run operation landed %s (%s); a BLOCKED run is a legal engine outcome and must settle the operation succeeded",
			op.State, op.ErrorMessage)
	}
	var result struct {
		RunUID        string `json:"runUid"`
		State         string `json:"state"`
		BlockedReason string `json:"blockedReason"`
		BaselineHead  string `json:"baselineHead"`
		Coverage      struct {
			Created int `json:"created"`
		} `json:"coverage"`
	}
	if err := json.Unmarshal(op.Result, &result); err != nil {
		t.Fatalf("decode run result: %v (%s)", err, string(op.Result))
	}
	if result.RunUID == "" {
		t.Fatalf("run result carries no run uid: %s", string(op.Result))
	}

	// 机理钉子:sync_endpoints 注册表零行——本机任务从不登记为远端端点,
	// COMPLETED 只可能来自 leg 的 local 分支(文件头翻转契约)。
	var endpoints int
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM sync_endpoints").Scan(&endpoints)
	}); err != nil {
		t.Fatalf("count sync_endpoints: %v", err)
	}
	if endpoints != 0 {
		t.Fatalf("sync_endpoints rows = %d, want 0: a registered endpoint means the local-storage shape changed; re-read the assembly seam", endpoints)
	}

	if result.State != domainsync.RunCompleted {
		t.Fatalf("run terminal = %s/%s, want COMPLETED (the local fslocal transport must execute this job; BLOCKED/%s is the pre-A-half break)",
			result.State, result.BlockedReason, domainsync.BlockedEndpointUnavailable)
	}
	if result.Coverage.Created != 1 {
		t.Fatalf("run coverage created = %d, want 1 (%s)", result.Coverage.Created, string(op.Result))
	}
	if result.BaselineHead == "" {
		t.Fatalf("COMPLETED run carries no baseline head: %s", string(op.Result))
	}
	// 目的端字节断言:内容经适配器真实复制,不是仅状态字面量。
	got, err := os.ReadFile(filepath.Join(dstDir, "a.txt"))
	if err != nil {
		t.Fatalf("read destination after run: %v", err)
	}
	if string(got) != content {
		t.Fatalf("destination bytes = %q, want %q", got, content)
	}

	// 幂等重跑(验收 3):第二轮走同一扫描→比较路径,基线头已成立 →
	// 全部 KEEP、零 Created/Updated,目的端字节与 mtime 都不动(零写入)。
	before, err := os.Stat(filepath.Join(dstDir, "a.txt"))
	if err != nil {
		t.Fatalf("stat destination before rerun: %v", err)
	}
	accepted2 := submitSyncRun(t, h, admin, jobUID, "bfvli-pin-2")
	op2 := waitSyncRunOperationTerminal(t, asm.runner, accepted2.UID)
	if op2.State != operation.StateSucceeded {
		t.Fatalf("rerun operation landed %s (%s)", op2.State, op2.ErrorMessage)
	}
	var result2 struct {
		State    string `json:"state"`
		Coverage struct {
			Created int `json:"created"`
			Updated int `json:"updated"`
			Kept    int `json:"kept"`
		} `json:"coverage"`
		BaselineHead string `json:"baselineHead"`
	}
	if err := json.Unmarshal(op2.Result, &result2); err != nil {
		t.Fatalf("decode rerun result: %v (%s)", err, string(op2.Result))
	}
	if result2.State != domainsync.RunCompleted {
		t.Fatalf("rerun terminal = %s, want COMPLETED (%s)", result2.State, string(op2.Result))
	}
	if result2.Coverage.Created != 0 || result2.Coverage.Updated != 0 || result2.Coverage.Kept != 1 {
		t.Fatalf("rerun coverage = %+v, want 0 created / 0 updated / 1 kept (an unchanged tree is a zero-write pass)", result2.Coverage)
	}
	after, err := os.Stat(filepath.Join(dstDir, "a.txt"))
	if err != nil {
		t.Fatalf("stat destination after rerun: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatalf("rerun rewrote the destination (mtime %v -> %v, size %d -> %d); an idempotent pass must not write",
			before.ModTime(), after.ModTime(), before.Size(), after.Size())
	}
}
