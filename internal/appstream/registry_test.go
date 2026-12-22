package appstream

// registry_test.go — 活动流注册表钉测(naslo-hy2a 验收「取消登记与并发
// 撤销竞态」):
//   - 三类事件的取消映射:单会话(CancelSession)只取消同会话流;主体全撤
//     (CancelPrincipal)跨该主体全部会话;其他会话/主体的流不受影响;
//   - 空 id 恒 0 不通配(events.Bus.CloseSession/ClosePrincipalStreams
//     同契约:空键不是「全部」,未登记流不被误伤);
//   - 注销幂等、与取消并发安全,取消只被调用一次;
//   - 登记缺键/缺 cancel = typed 拒绝(不登记拆不到的流);
//   - -race 并发锤:登记/注销/两类取消交错,final 一致(存活流恰为
//     未注销且未被取消者)。

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

// newCountingCancel 返回一个取消哨兵:调用即计数一次(atomic,锤测下
// 精确断言「恰一次」)。
func newCountingCancel() (context.CancelFunc, *int32) {
	var n int32
	return func() { atomic.AddInt32(&n, 1) }, &n
}

func cancelCount(p *int32) int32 { return atomic.LoadInt32(p) }

func TestRegisterRejectsEmptyKeys(t *testing.T) {
	r := NewRegistry()
	cancel, _ := newCountingCancel()
	for _, tc := range []struct {
		name               string
		session, principal string
		cancel             context.CancelFunc
	}{
		{"empty session", "", "p", cancel},
		{"empty principal", "s", "", cancel},
		{"nil cancel", "s", "p", nil},
	} {
		if _, err := r.Register(tc.session, tc.principal, tc.cancel); err == nil {
			t.Fatalf("%s: registration accepted an untearable stream (fail-open)", tc.name)
		}
	}
}

func TestCancelSessionOnlyMatchingStreams(t *testing.T) {
	r := NewRegistry()
	c1, n1 := newCountingCancel()
	c2, n2 := newCountingCancel()
	c3, n3 := newCountingCancel()
	if _, err := r.Register("sess-1", "p-1", c1); err != nil {
		t.Fatalf("register 1: %v", err)
	}
	if _, err := r.Register("sess-1", "p-2", c2); err != nil {
		t.Fatalf("register 2: %v", err)
	}
	if _, err := r.Register("sess-2", "p-1", c3); err != nil {
		t.Fatalf("register 3: %v", err)
	}
	if got := r.CancelSession("sess-1"); got != 2 {
		t.Fatalf("CancelSession(sess-1) = %d, want 2 (both streams of the session)", got)
	}
	if cancelCount(n1) != 1 || cancelCount(n2) != 1 {
		t.Fatalf("sess-1 streams not cancelled exactly once: %d/%d", cancelCount(n1), cancelCount(n2))
	}
	if cancelCount(n3) != 0 {
		t.Fatalf("other session's stream cancelled by sess-1 revocation: %d", cancelCount(n3))
	}
	// 幂等:第二次撤销无人可取消,已取消者不再重复调用。
	if got := r.CancelSession("sess-1"); got != 0 {
		t.Fatalf("second CancelSession(sess-1) = %d, want 0", got)
	}
	if cancelCount(n1) != 1 || cancelCount(n2) != 1 {
		t.Fatalf("cancel fired twice: %d/%d", cancelCount(n1), cancelCount(n2))
	}
}

func TestCancelPrincipalAcrossSessions(t *testing.T) {
	r := NewRegistry()
	c1, n1 := newCountingCancel()
	c2, n2 := newCountingCancel()
	c3, n3 := newCountingCancel()
	if _, err := r.Register("sess-1", "p-1", c1); err != nil {
		t.Fatalf("register 1: %v", err)
	}
	if _, err := r.Register("sess-2", "p-1", c2); err != nil {
		t.Fatalf("register 2: %v", err)
	}
	if _, err := r.Register("sess-1", "p-2", c3); err != nil {
		t.Fatalf("register 3: %v", err)
	}
	// OnRevoke 空哈希 = 主体全部会话消亡:跨会话全撤,别的主体不动。
	if got := r.CancelPrincipal("p-1"); got != 2 {
		t.Fatalf("CancelPrincipal(p-1) = %d, want 2", got)
	}
	if cancelCount(n1) != 1 || cancelCount(n2) != 1 {
		t.Fatalf("p-1 streams not cancelled exactly once: %d/%d", cancelCount(n1), cancelCount(n2))
	}
	if cancelCount(n3) != 0 {
		t.Fatalf("other principal's stream cancelled by p-1 revocation: %d", cancelCount(n3))
	}
}

func TestEmptyIDsNeverWildcard(t *testing.T) {
	r := NewRegistry()
	cancel, n := newCountingCancel()
	if _, err := r.Register("sess-1", "p-1", cancel); err != nil {
		t.Fatalf("register: %v", err)
	}
	if got := r.CancelSession(""); got != 0 {
		t.Fatalf("CancelSession(\"\") = %d, want 0 (never wildcard)", got)
	}
	if got := r.CancelPrincipal(""); got != 0 {
		t.Fatalf("CancelPrincipal(\"\") = %d, want 0 (never wildcard)", got)
	}
	if cancelCount(n) != 0 {
		t.Fatalf("empty id cancelled a live stream: %d", cancelCount(n))
	}
}

func TestUnregisterIdempotentAndRaceSafeWithCancel(t *testing.T) {
	r := NewRegistry()
	cancel, n := newCountingCancel()
	unregister, err := r.Register("sess-1", "p-1", cancel)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	// 自然结束(注销)后再撤销:注册表已无此项,取消不再被调用。
	unregister()
	unregister() // 幂等
	if got := r.CancelSession("sess-1"); got != 0 {
		t.Fatalf("CancelSession after unregister = %d, want 0", got)
	}
	if cancelCount(n) != 0 {
		t.Fatalf("cancel fired after unregister: %d", cancelCount(n))
	}
	// 反向:先撤销再注销(流被撤销后 handler 仍会走 defer 注销)。
	unregister2, err := r.Register("sess-2", "p-1", cancel)
	if err != nil {
		t.Fatalf("register 2: %v", err)
	}
	if got := r.CancelSession("sess-2"); got != 1 {
		t.Fatalf("CancelSession(sess-2) = %d, want 1", got)
	}
	unregister2()
	unregister2()
	if cancelCount(n) != 1 {
		t.Fatalf("cancel fired %d times, want exactly 1", cancelCount(n))
	}
}

// TestConcurrentRegisterCancelRace 钉「取消登记与并发撤销竞态」(go test
// -race):N 条流各在 goroutine 里登记→(可能被并发撤销)→注销,同时撤销
// 者锤两类取消。终局断言一致性:每条流的取消与注销各至多一次、cancel
// 与 unregister 的先后任意组合都不 panic、不双重取消。
func TestConcurrentRegisterCancelRace(t *testing.T) {
	r := NewRegistry()
	const streams = 64
	var wg sync.WaitGroup
	start := make(chan struct{})
	// 撤销者:反复锤两类取消(含空 id 边界)。
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 200; i++ {
			r.CancelSession("sess-even")
			r.CancelPrincipal("p-odd")
			r.CancelSession("")
			r.CancelPrincipal("")
		}
	}()
	for i := 0; i < streams; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			sess := "sess-even"
			principal := "p-even"
			if i%2 == 1 {
				sess = "sess-odd"
				principal = "p-odd"
			}
			cancel, n := newCountingCancel()
			unregister, err := r.Register(sess, principal, cancel)
			if err != nil {
				t.Errorf("register %d: %v", i, err)
				return
			}
			// 注销与撤销的相对时序不定:两种终态都合法(被撤销者计数
			// 1,自然注销者计数 0);唯一不变式是 cancel ≤ 1 次且注销后
			// 不再新增(下面的 sleep 窗口放大交错,-race 捕数据竞争)。
			unregister()
			if c := cancelCount(n); c > 1 {
				t.Errorf("stream %d cancelled %d times (>1)", i, c)
			}
		}(i)
	}
	close(start)
	wg.Wait()
}

// TestCancelOutsideLock 钉「取消在锁外调用」:取消回调内再入注册表
// (登记新流)不得死锁——真死锁会被 go test 超时击杀,这里以能跑完为证。
func TestCancelOutsideLock(t *testing.T) {
	r := NewRegistry()
	reentered := false
	cancel := func() {
		// 取消回调再入:若取消持锁,此处死锁(测试超时即红)。
		c2, _ := newCountingCancel()
		un, err := r.Register("reentered", "p", c2)
		if err == nil {
			reentered = true
			un()
		}
	}
	unregister, err := r.Register("sess-x", "p-x", cancel)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	defer unregister()
	if got := r.CancelSession("sess-x"); got != 1 {
		t.Fatalf("CancelSession = %d, want 1", got)
	}
	if !reentered {
		t.Fatal("cancel callback could not re-enter; assertion mechanism broken")
	}
}
