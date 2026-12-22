package contentcore

// sync_deletion_probe_pin_test.go — 生产装配链的删除探针钉测(naslo-08ceh②,
// 引擎级 + syncTransportLeg 委托链路):源端存在性重验必须走 Probe,绝不
// 打开数据面读窗——断言在端到端请求日志上作出(引擎 → 生产 leg →
// syncsftp → 真 SSH → 服务器),替身层的调用计数钉不到委托链。
//
// 世界构造:源端 = 进程内 SFTP 服务器(经生产 HTTP 面登记进 sync_endpoints
// 注册表,leg 的 SFTP 分支真实拨号);目的端 = 本机 Storage Space(fslocal
// 分支)。MIRROR_MIRROR + 显式授权,三轮:
//
//	P1  基线建立(src a.txt → dst;SFTP 读面全量走通——正常行为不回归);
//	P2  源端彻底缺席 → 删除候选;探针答可证缺席 → 删除执行;日志零
//	    数据面请求(修前:applyDeleteItem 的 Read 先 OPEN——红);
//	P3  源端「扫描漏列、探针在场」(外部挪回复现形状)→ 删除候选;探针
//	    答在场 → 跳过保留;日志零数据面请求(修前:整个复现文件先全量
//	    下载进 scratch 读窗再弃——红)。
//
// 修前红:P2/P3 轮的服务器日志里出现 OPEN/READ——存在性提问发生在数据面。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/api"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/operation"
)

// registerSftpEndpoint 走生产 HTTP 面把进程内 SFTP 服务器登记进
// sync_endpoints(登记动作同时换进程内注册表快照——生产 engine 的 leg
// 在下一次 transportFor 即看到该端点)。
func registerSftpEndpoint(t *testing.T, h http.Handler, admin []*http.Cookie, srv *legSftpServer) string {
	t.Helper()
	body := `{"name":"probe-pin-src","host":"127.0.0.1","port":` + itoaOf(srv.port()) +
		`,"username":"legsync","authMethod":"PASSWORD","password":"leg-sync-password",` +
		`"hostKeyFingerprint":"` + srv.fingerprint + `","root":"/srv"}`
	rec := doCore(t, h, http.MethodPost, "/api/v1/sync/endpoints", body, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register sftp endpoint: status %d body %s", rec.Code, rec.Body.String())
	}
	var view api.SyncEndpointView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID == "" {
		t.Fatalf("register sftp endpoint: no uid in %s", rec.Body.String())
	}
	return view.UID
}

// legRunResult 是引擎 run 操作终态结果里本钉测消费的投影。
type legRunResult struct {
	RunUID        string `json:"runUid"`
	State         string `json:"state"`
	BlockedReason string `json:"blockedReason"`
	Coverage      struct {
		Created           int `json:"created"`
		Kept              int `json:"kept"`
		DeletionsPlanned  int `json:"deletionsPlanned"`
		DeletionsExecuted int `json:"deletionsExecuted"`
		DeletionsSkipped  int `json:"deletionsSkipped"`
	} `json:"coverage"`
}

// runResultOf 解码一次 run 操作的终态结果(引擎 run 报告词 + coverage)。
func runResultOf(t *testing.T, op operation.Operation) legRunResult {
	t.Helper()
	var out legRunResult
	if err := json.Unmarshal(op.Result, &out); err != nil {
		t.Fatalf("decode run result: %v (%s)", err, string(op.Result))
	}
	return out
}

func itoaOf(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// createMirrorMirrorJob 走 admin 面创建 MIRROR_MIRROR + DeleteMIRROR 任务
// 并回 uid(删除传播的唯一准入词形;包内既有 createSyncJob 助手钉的是
// KEEP_REMOTE 词形,不在本钉测的范围里改)。
func createMirrorMirrorJob(t *testing.T, h http.Handler, admin []*http.Cookie, src, dst string) string {
	t.Helper()
	body := fmt.Sprintf(`{"source":{"storageUid":%q},"destination":{"storageUid":%q},`+
		`"direction":"ONE_WAY","mode":"MIRROR_MIRROR","conflictPolicy":"",`+
		`"deletePolicy":"MIRROR","filterRevision":1}`, src, dst)
	rec := doCore(t, h, http.MethodPost, "/api/v1/sync/jobs", body, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create MIRROR_MIRROR job: status %d body %s", rec.Code, rec.Body.String())
	}
	var view api.SyncJobView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID == "" {
		t.Fatalf("create MIRROR_MIRROR job: no uid in %s", rec.Body.String())
	}
	return view.UID
}

// authorizeDeletion 走生产 HTTP 面显式授权删除传播。
func authorizeDeletion(t *testing.T, h http.Handler, admin []*http.Cookie, jobUID string) {
	t.Helper()
	rec := doCore(t, h, http.MethodPost,
		"/api/v1/sync/jobs/"+jobUID+"/authorize-deletion", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorize deletion: status %d body %s", rec.Code, rec.Body.String())
	}
}

// TestMirrorDeletionProbeStaysOffTheDataPlaneOverProductionLeg:删除传播的
// 源端存在性重验经生产装配链(syncTransportLeg 委托链)零数据面请求。
func TestMirrorDeletionProbeStaysOffTheDataPlaneOverProductionLeg(t *testing.T) {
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

	srv := startLegSftpServer(t)
	srv.putFile("a.txt", "alpha-bytes")
	srcUID := registerSftpEndpoint(t, h, admin, srv)

	dstDir := filepath.Join(dir, "probe-pin-dst")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dstUID := registerRoot(t, h, admin, "probe-pin-dst", dstDir)

	jobUID := createMirrorMirrorJob(t, h, admin, srcUID, dstUID)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// P1:基线建立——SFTP 源读面经生产 leg 全量走通(正常行为不回归)。
	accepted := submitSyncRun(t, h, admin, jobUID, "probe-pin-p1")
	op := waitSyncRunOperationTerminal(t, asm.runner, accepted.UID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("P1 operation landed %s (%s)", op.State, op.ErrorMessage)
	}
	p1 := runResultOf(t, op)
	if p1.State != domainsync.RunCompleted || p1.Coverage.Created != 1 {
		t.Fatalf("P1 = %s/%s coverage %+v, want COMPLETED with 1 created (the SFTP source must be readable through the production leg)",
			p1.State, p1.BlockedReason, p1.Coverage)
	}
	if got, rerr := os.ReadFile(filepath.Join(dstDir, "a.txt")); rerr != nil || string(got) != "alpha-bytes" {
		t.Fatalf("P1 destination bytes = %q (%v), want the copied source content", got, rerr)
	}

	authorizeDeletion(t, h, admin, jobUID)

	// P2:源端彻底缺席——探针答可证缺席,删除执行;全程零数据面请求。
	srv.removeFile("a.txt")
	srv.resetLog()
	accepted2 := submitSyncRun(t, h, admin, jobUID, "probe-pin-p2")
	op2 := waitSyncRunOperationTerminal(t, asm.runner, accepted2.UID)
	if op2.State != operation.StateSucceeded {
		t.Fatalf("P2 operation landed %s (%s)", op2.State, op2.ErrorMessage)
	}
	p2 := runResultOf(t, op2)
	if p2.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("P2 deletions executed = %d (state %s/%s), want 1 (a provably absent source must not block the deletion); server log %v",
			p2.Coverage.DeletionsExecuted, p2.State, p2.BlockedReason, srv.logSnapshot())
	}
	if _, statErr := os.Stat(filepath.Join(dstDir, "a.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("P2: a.txt must be deleted at the destination (stat err %v)", statErr)
	}
	if data := srv.dataRequests(); len(data) != 0 {
		t.Fatalf("RED (naslo-08ceh): the source-absence re-verification ran data-plane requests %v over the production leg; an existence question must probe (log %v)",
			data, srv.logSnapshot())
	}

	// P3:源端「扫描漏列、探针在场」(外部挪回的复现形状)——删除候选的
	// 存在性重验必须以探针观察在场并跳过保留;零数据面请求。
	dstCopy := filepath.Join(dstDir, "a.txt")
	if err := os.WriteFile(dstCopy, []byte("alpha-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.putFile("a.txt", "resurrected-externally")
	srv.hideFile("a.txt")
	srv.resetLog()
	accepted3 := submitSyncRun(t, h, admin, jobUID, "probe-pin-p3")
	op3 := waitSyncRunOperationTerminal(t, asm.runner, accepted3.UID)
	if op3.State != operation.StateSucceeded {
		t.Fatalf("P3 operation landed %s (%s)", op3.State, op3.ErrorMessage)
	}
	p3 := runResultOf(t, op3)
	if p3.Coverage.DeletionsSkipped != 1 || p3.Coverage.DeletionsExecuted != 0 {
		t.Fatalf("P3 deletion face = skipped %d executed %d (state %s/%s), want 1/0 (a reappeared source lifts the deletion mandate); server log %v",
			p3.Coverage.DeletionsSkipped, p3.Coverage.DeletionsExecuted, p3.State, p3.BlockedReason, srv.logSnapshot())
	}
	if got, rerr := os.ReadFile(dstCopy); rerr != nil || string(got) != "alpha-bytes" {
		t.Fatalf("P3: the destination copy must survive the reappearance skip (%q, %v)", got, rerr)
	}
	if data := srv.dataRequests(); len(data) != 0 {
		t.Fatalf("RED (naslo-08ceh): the reappeared source was downloaded for an existence question (requests %v) over the production leg; the probe must answer it with zero data-plane traffic (log %v)",
			data, srv.logSnapshot())
	}
}
