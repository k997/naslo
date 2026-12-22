package apps

// lifecycle_serialization_test.go — 官方集成生命周期动词的 per-uid 串行
// 钉测(naslo-pah⑤,2026-10-07 审查)。
//
// service.go verbs 锁的书面裁决:「外部证明(Runtime Down/盘面 place)与
// 记录 CAS 之间不加锁会让交错把『基于过期证明的记录』写成事实——
// Uninstall×Start 的孤儿运行项目、Upgrade×Upgrade 的从未观察的指纹基线
// (2026-10-05 审查裁决)」。通用动词全部持锁;官方集成的
// Start/Stop/Observe/Uninstall 曾缺席,本文件以确定性交错钉死:Down 的
// 读回证明驻留期间(证明已取得、CAS 未发生),并发的官方启停动词不得
// 进入 Runtime 面。

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"naslo/integrations/jellyfin"
)

// TestOfficialVerbsSerializeWithUninstall:UninstallJellyfin 的拆除证明
// (runtime.Down)驻留时,并发的 StartJellyfin 必须被 verbs 锁挡在 Runtime
// 面之外。无锁实现里 Start 会穿过 loadJellyfin(记录仍 Active)直进
// runtime.Up——正是锁注释点名的「Uninstall×Start 的孤儿运行项目」交错。
func TestOfficialVerbsSerializeWithUninstall(t *testing.T) {
	h := newHarness(t)
	media := filepath.Join(t.TempDir(), "library")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	app := h.mustInstallJellyfin("Jellyfin", 18249, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})

	downEntered := make(chan struct{})
	releaseDown := make(chan struct{})
	var upDuringDown atomic.Bool
	rt := &fakeRuntime{
		up: func(appID string) RuntimeReceipt {
			// Up 是否发生在 Down 放行之前:串行正确时不可能(锁序保证
			// Uninstall 终结前 Start 进不了 Runtime)。
			select {
			case <-releaseDown:
			default:
				upDuringDown.Store(true)
			}
			return okReceipt("up", appID)
		},
		down: func(appID string) RuntimeReceipt {
			close(downEntered)
			<-releaseDown
			return okReceipt("down", appID)
		},
		ps: func(appID string) RuntimeReceipt { return okReceipt("ps", appID) },
	}
	h.installRuntime(rt)

	uninstallDone := make(chan error, 1)
	go func() {
		_, err := h.svc.UninstallJellyfin(context.Background(), app.UID, app.EntityVersion)
		uninstallDone <- err
	}()
	<-downEntered

	startDone := make(chan error, 1)
	go func() {
		_, err := h.svc.StartJellyfin(context.Background(), app.UID)
		startDone <- err
	}()
	// 确定性屏障(naslo-8fft1):等机制证据而不是墙钟窗——要么 start
	// 闯进了 Runtime 面(无锁回归当场红),要么它已停在 per-uid 串行锁
	// 上(verbLocks.waiters 白盒证据,observe.Cache attempt.waiters 先例)。
	// 50ms 时窗版在满载下(start 的 load 被推迟到 uninstall CAS 之后)
	// 曾整场漏检无锁回归;等待者证据把检测窗从时序扩成锁的生命周期序。
	deadline := time.Now().Add(5 * time.Second)
	for {
		if upDuringDown.Load() {
			t.Fatal("官方启停动词在 Uninstall 的证明—CAS 窗内进入了 Runtime:verbs 串行锁缺席(2026-10-05 裁决)")
		}
		if h.svc.verbs.waiters(app.UID) >= 1 {
			break // start 已可证明地停在串行锁上:证明—CAS 窗内进不了 Runtime
		}
		if time.Now().After(deadline) {
			t.Fatal("start 既未停在 per-uid 串行锁上也未闯入 Runtime 面:verbs 串行锁缺席(2026-10-05 裁决)")
		}
		time.Sleep(time.Millisecond)
	}

	close(releaseDown)
	if err := <-uninstallDone; err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	// 顺序观察(票面裁决):releaseDown 关闭、uninstall 落定之后再判一次
	// upDuringDown——持锁实现下 start 此刻仍未获锁,Up 不可能发生;读到
	// true 即证明锁内窗口曾被闯入。读 startDone 放在这道判定之后。
	if upDuringDown.Load() {
		t.Fatal("官方启停动词在 Uninstall 的证明—CAS 窗内进入了 Runtime:verbs 串行锁缺席(2026-10-05 裁决)")
	}
	if err := <-startDone; err == nil {
		t.Fatal("start concurrent with the uninstall must not succeed (record already Uninstalled)")
	}
}
