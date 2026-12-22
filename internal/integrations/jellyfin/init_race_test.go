package jellyfin

// init_race_test.go — naslo-6spr4 的并发双 init 钉测(修前红,修复后为
// 回归钉):InitializeInstance 的"恰好一个已登记实例"判定在 PutInstance
// 事务外(service.go 的 ListInstances 判空是 check-then-act),两个并发
// init(不同 appInstanceUID)可双双过检、各插一行——resolveInstance 从
// 此以"多于一个实例"typed 冲突楔死全部 Media 产品路由,且没有任何产品
// 路径摘除整行。
//
// 确定性构造:barrier 钉在 POST /Startup/User(每个 init 恰命中一次,
// 在 ListInstances 预检之后、登记写之前)——双方到齐才放行,保证双方都
// 已通过事务外预检,修前红不靠碰运气的 interleave。上游夹具 multiInit
// (fakeUpstream 字段注释)让双方都走完全链,唯一裁决点落在登记写
// (PutInstance)。
//
// 断言:恰一方成功、另一方 typed ALREADY_EXISTS、落库恰一行。

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestInitializeInstanceConcurrentDoubleInitRegistersExactlyOne(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.multiInit = true
	ctx := context.Background()

	baseURL := fx.up.srv.URL
	// barrier 钉在 POST /Startup/User:它在本 goroutine 的流程里恰出现
	// 一次,且在事务外预检(ListInstances)之后、登记写(PutInstance)
	// 之前——双方到齐即双方都已过预检。探针端点不行:/System/Info/
	// Public 在每个 init 里被 service 探针与 init.go 端点内探针各打一次,
	// 计数会超。barrier 在互斥区外,防死锁。
	var startup sync.WaitGroup
	startup.Add(2)
	var upMu sync.Mutex // serve 的夹具状态非并发安全,串行化全部上游命中
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Startup/User" && r.Method == http.MethodPost {
			releasePair(&startup)
		}
		upMu.Lock()
		defer upMu.Unlock()
		fx.up.serve(w, r)
	})

	start := make(chan struct{})
	type outcome struct {
		uid string
		err error
	}
	outcomes := make(chan outcome, 2)
	run := func(uid string) {
		<-start
		_, err := fx.svc.InitializeInstance(ctx, uid, baseURL)
		outcomes <- outcome{uid: uid, err: err}
	}
	go run("app-race-1")
	go run("app-race-2")
	close(start)

	a, b := <-outcomes, <-outcomes
	wins, losses := 0, 0
	for _, oc := range []outcome{a, b} {
		switch {
		case oc.err == nil:
			wins++
		case isCode(oc.err, errs.CodeAlreadyExists):
			losses++
		default:
			t.Fatalf("concurrent init %s = %v, want success or typed ALREADY_EXISTS", oc.uid, oc.err)
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatalf("concurrent double init: wins=%d losses=%d (exactly-one-instance policy did not arbitrate; both registrations landed)", wins, losses)
	}
	list, err := fx.store.ListInstances(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("instance rows after concurrent double init = %d (err %v), want exactly 1", len(list), err)
	}
}

// releasePair 是两方 barrier:双方 Done 后一起放行;带超时兜底(某一方
// 在上游腿意外失败时测试不挂死,超时后照常放行由断言裁决)。
func releasePair(wg *sync.WaitGroup) {
	wg.Done()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
	}
}
