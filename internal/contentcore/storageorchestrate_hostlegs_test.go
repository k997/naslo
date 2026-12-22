package contentcore

// storageorchestrate_hostlegs_test.go — 宿主腿观察通道的有界钉测
// (naslo-mbln7):Manager 假死(监听在、/healthz 正常、storage-host 腿
// 收下连接后永不回响应头)下,每条观察腿必须在包预算内以 typed
// SERVER_BUSY 收口(观察腿零副作用——「证据通道暂不可用」可重试,绝不折
// UNCERTAIN),fstab boot 对账必须在约一个预算内停轮(其余行原态保持);
// 效应腿不动:折叠词照旧 UNCERTAIN/DEPENDENCY_BLOCKED,预算只属于调用方
// ctx(全局 client 超时不得存在——长时 mkfs/备份不被杀)。
//
// 假死对端用连接劫持替身(收请求、持连接、永不回响应头);t.Cleanup 放行
// 全部阻塞 handler 并关闭服务端,零 goroutine/连接泄漏,httptest 临时
// 端口。每条腿呼叫在独立 goroutine 里跑,watchdog 超时即判红——修前行为
// 是无限期等响应头,不能让红形运行挂死整轮测试。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/providers/zfs"
)

// wedgedHostManager 是 Manager 假死替身:/healthz 照常应答(探活正常——
// 票面触发形态:waitForManagerListener 放行而 storage-host 腿挂死),其余
// 路径收下请求后劫持连接并阻塞,响应头永不回。
func wedgedHostManager(t *testing.T) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack %s: %v", r.URL.Path, err)
			return
		}
		<-release // 假死:连接已收下,响应头永不回(观察腿无限期等头)
		_ = conn.Close()
	}))
	t.Cleanup(func() {
		close(release) // 放行全部阻塞 handler(连接关闭,零泄漏)
		host.Close()
	})
	return host
}

// shortObservationBudget 把包观察预算换成短预算(构造时读入通道——测试
// 注入缝,无 sleep;用后还原,零跨测泄漏)。
func shortObservationBudget(t *testing.T, d time.Duration) {
	t.Helper()
	saved := storageHostObservationBudget
	storageHostObservationBudget = d
	t.Cleanup(func() { storageHostObservationBudget = saved })
}

// wedgedLegsAssembly 是假死世界的基本装配(短观察预算 + 宿主腿通道)。
func wedgedLegs(t *testing.T, hostURL string) *storageHostLegs {
	t.Helper()
	wiring, err := ManagerProxyFromFlags(hostURL, "shared-manager-token")
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	return newStorageHostLegs(wiring)
}

// callWithWatchdog 在独立 goroutine 里跑一次腿呼叫,watchdog 超时即判红
// (无限期等响应头的修前行为不得挂死整轮测试);缓冲通道保证判红后迟到
// 的结果不泄漏 goroutine。
func callWithWatchdog(t *testing.T, name string, watchdog time.Duration, call func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- call() }()
	select {
	case err := <-done:
		return err
	case <-time.After(watchdog):
		t.Fatalf("%s still blocked after %s: the leg has no deadline", name, watchdog)
		return nil
	}
}

// TestObservationLegsBoundedUnderWedgedManager 钉观察腿有界(naslo-mbln7
// 验收①):五处 context.Background() 观察腿(退休标记/嵌套挂载/fstab/
// stat/目录内容)+ 继承调用方 ctx 的观察腿(boot 信号 ctx 无 deadline 的
// 世界)在假死对端下都以 typed SERVER_BUSY 在预算内收口。
func TestObservationLegsBoundedUnderWedgedManager(t *testing.T) {
	budget := 150 * time.Millisecond
	shortObservationBudget(t, budget)
	host := wedgedHostManager(t)
	legs := wedgedLegs(t, host.URL)

	cases := []struct {
		name     string
		watchdog time.Duration
		call     func() error
	}{
		{"scan invalidate (ForceRefresh)", 8 * budget, func() error {
			// 退休腿的「应答」经 poison 折出:有界重试耗尽置 poison,
			// 后续 FreshScan 以 SERVER_BUSY 拒绝观察(poison 门)。
			p := newRemoteScanPort(legs)
			p.ForceRefresh()
			_, _, err := p.FreshScan(context.Background())
			return err
		}},
		{"scan (FreshScan)", 5 * budget, func() error {
			_, _, err := newRemoteScanPort(legs).FreshScan(context.Background())
			return err
		}},
		{"nested-mounts", 5 * budget, func() error {
			_, err := remoteNestedScanner(legs)("/srv/spaces/tank")
			return err
		}},
		{"fstab read", 5 * budget, func() error {
			_, err := remoteHostFacts{legs: legs}.readFstab(storageHostFSTabPath)
			return err
		}},
		{"stat", 5 * budget, func() error {
			_, err := remoteHostFacts{legs: legs}.statPath("/dev/sdb1", false)
			return err
		}},
		{"dir entries", 5 * budget, func() error {
			_, err := remoteDirEntries(legs)("/srv/spaces/tank")
			return err
		}},
		{"mount table", 5 * budget, func() error {
			_, err := remoteMountTableReader{legs: legs}.ReadMountTable(context.Background())
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := callWithWatchdog(t, tc.name, tc.watchdog, tc.call)
			if !errs.Is(err, errs.CodeServerBusy) {
				t.Fatalf("err = %v, want typed SERVER_BUSY (an observation has zero side effects: the channel is unavailable, retryable)", err)
			}
		})
	}
}

// TestEffectLegFoldUnchangedUnderCallerDeadline 钉效应腿不动(naslo-mbln7
// 方向③的回归护栏):观察预算只落观察腿单点——效应腿的通道失败照旧折
// OPERATION_UNCERTAIN(呼叫已发出,效应可能已落地),绝不折 SERVER_BUSY;
// 预算来自调用方 ctx(agg 类预算 + 余量),全局 client 超时不存在。
func TestEffectLegFoldUnchangedUnderCallerDeadline(t *testing.T) {
	host := wedgedHostManager(t)
	legs := wedgedLegs(t, host.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := remoteAggChannel{legs: legs}.RunClass(ctx, zfs.ClassPoolGet,
		[]string{"get", "-H", "-p", "-o", "value", "guid", "nsl-0123456789abcdef"})
	if !errs.Is(err, errs.CodeOperationUncertain) || errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("effect channel err = %v, want typed OPERATION_UNCERTAIN (never SERVER_BUSY: the effect budget belongs to the caller ctx)", err)
	}
}

// TestFstabBootReconcileStopsAtOneBudgetUnderWedgedManager 钉 boot 上界
// (naslo-mbln7 验收②,真实宿主腿通道):假死宿主下 ≥2 条 PENDING 意图
// 的对账在约一个观察预算内返回,全部行原态保持——asm.Start 的 boot 清点
// 段不再被假死 Manager 拖到无限期(contentd 永不绑端口的事故形态)。
func TestFstabBootReconcileStopsAtOneBudgetUnderWedgedManager(t *testing.T) {
	budget := 150 * time.Millisecond
	shortObservationBudget(t, budget)
	host := wedgedHostManager(t)
	wiring, err := ManagerProxyFromFlags(host.URL, "shared-manager-token")
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	asm, err := buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	rec1 := seedPendingMountRecord(t, asm)
	rec2, err := storage.RecordMount(context.Background(), asm.db, storage.RecordMountSpec{
		SpaceID: "spc-boot-2", Device: "/dev/sdb1", MountPoint: "/srv/spaces/tank-2", FSType: "ext4",
	})
	if err != nil {
		t.Fatalf("seed second pending record: %v", err)
	}
	rec, err := newFstabBootReconciler(asm.db, wiring)
	if err != nil {
		t.Fatalf("fstab boot reconciler: %v", err)
	}

	var report storage.FstabBootReport
	if err := callWithWatchdog(t, "fstab boot reconcile", 8*budget, func() error {
		var rerr error
		report, rerr = rec.Reconcile(context.Background())
		return rerr
	}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.Facts() != 1 {
		t.Fatalf("facts = %d (%+v), want 1 — the pass must stop at the channel failure, not pay rows × budget", report.Facts(), report.Rows)
	}
	for _, r := range []storage.MountRecord{rec1, rec2} {
		got, err := storage.GetMountRecord(context.Background(), asm.db, r.UID)
		if err != nil || got.State != storage.MountStatePending {
			t.Fatalf("record %s = %s err=%v, want PENDING (rows keep their states until the facts change)", r.UID, got.State, err)
		}
	}
}
