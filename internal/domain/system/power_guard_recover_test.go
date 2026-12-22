package system

// power_guard_recover_test.go — 恢复 leg 钉测(naslo-4md:电源告警接通
// 通知发布面时的守卫半边)。恢复判定住 Guard.poll 的 act 半边:warn 在册
// (锁存,跨 Unknown 轮存活)之后,第一次 fresh 且 Condition==ONLINE 的
// 观察触发 OnRecover 恰好一次——Unknown 是"NUT 消失"、stale 是"证据
// 过期",两者都不是恢复证据(fail-closed 不谎报来电,工程纪律 5);无
// warn 在册永不恢复。测试直驱 poll(与
// TestPowerGuardCriticalChainStopsOnceWithAudit 的直驱同款姿势),零
// goroutine 时序,逐轮确定。

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestPowerGuardRecoverFiresOnceOnConfirmedOnline:OB → Unknown(NUT 消
// 失)→ fresh OL——恢复只在确认 ONLINE 的那一拍发射一次并携带该拍观察;
// Unknown 轮不触发恢复;后续 ONLINE 重复轮不重发(恢复是边沿事实,不是
// 节律事实)。
func TestPowerGuardRecoverFiresOnceOnConfirmedOnline(t *testing.T) {
	obs := &scriptedObserver{seq: []Observation{
		freshObs(ConditionOnBattery, true, "OB"),
		{Condition: ConditionUnknown, Reason: "connect 127.0.0.1:3493: connection refused", ObservedAt: time.Now()},
		freshObs(ConditionOnline, false, "OL"),
	}}
	var mu sync.Mutex
	warns, recovers := 0, 0
	var recovered Observation
	g := &Guard{
		Observer:  obs,
		Interval:  time.Millisecond,
		Freshness: time.Minute,
		Now:       time.Now,
		OnWarn: func(Observation, string) {
			mu.Lock()
			defer mu.Unlock()
			warns++
		},
		OnRecover: func(o Observation) {
			mu.Lock()
			defer mu.Unlock()
			recovers++
			recovered = o
		},
	}
	ctx := context.Background()
	if _, ok := g.poll(ctx); !ok {
		t.Fatal("warn poll ended the guard")
	}
	if _, ok := g.poll(ctx); !ok {
		t.Fatal("unknown poll ended the guard")
	}
	mu.Lock()
	if recovers != 0 {
		mu.Unlock()
		t.Fatalf("unknown observation fired %d recover(s); NUT 消失不是来电(fail-closed)", recovers)
	}
	mu.Unlock()
	if _, ok := g.poll(ctx); !ok {
		t.Fatal("online poll ended the guard")
	}
	mu.Lock()
	if recovers != 1 {
		mu.Unlock()
		t.Fatalf("recover calls = %d, want exactly 1 at the first confirmed ONLINE", recovers)
	}
	if recovered.Condition != ConditionOnline {
		mu.Unlock()
		t.Fatalf("recover carried %s, want the confirming ONLINE observation", recovered.Condition)
	}
	if warns != 1 {
		mu.Unlock()
		t.Fatalf("warn calls = %d, want 1 (the on-battery leg only)", warns)
	}
	mu.Unlock()
	// ONLINE 持续:恢复不随节律重发。
	g.poll(ctx)
	g.poll(ctx)
	mu.Lock()
	defer mu.Unlock()
	if recovers != 1 {
		t.Fatalf("recover calls after repeated ONLINE = %d, want still 1", recovers)
	}
}

// TestPowerGuardRecoverRequiresFreshOnline:warn 之后只来 stale 的
// ONLINE 读数——过期证据既不动作也不恢复(fail-closed 同一边),恢复
// 永不发生。
func TestPowerGuardRecoverRequiresFreshOnline(t *testing.T) {
	obs := &scriptedObserver{seq: []Observation{
		freshObs(ConditionOnBattery, true, "OB"),
		staleObs(ConditionOnline, false, "OL"),
	}}
	var mu sync.Mutex
	recovers := 0
	g := &Guard{
		Observer:  obs,
		Interval:  time.Millisecond,
		Freshness: time.Minute,
		Now:       time.Now,
		OnRecover: func(Observation) {
			mu.Lock()
			defer mu.Unlock()
			recovers++
		},
	}
	ctx := context.Background()
	if _, ok := g.poll(ctx); !ok {
		t.Fatal("warn poll ended the guard")
	}
	// 序列用尽后 scriptedObserver 重复最后一项:持续的 stale ONLINE。
	for i := 0; i < 3; i++ {
		if _, ok := g.poll(ctx); !ok {
			t.Fatal("stale poll ended the guard")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if recovers != 0 {
		t.Fatalf("stale ONLINE fired %d recover(s); 过期读数不是恢复证据", recovers)
	}
}

// TestPowerGuardNoRecoverWithoutPriorWarn:从未告警就 ONLINE——恢复 leg
// 零发射(没有在册告警就没有恢复事实)。
func TestPowerGuardNoRecoverWithoutPriorWarn(t *testing.T) {
	obs := &scriptedObserver{seq: []Observation{
		freshObs(ConditionOnline, false, "OL"),
	}}
	var mu sync.Mutex
	warns, recovers := 0, 0
	g := &Guard{
		Observer:  obs,
		Interval:  time.Millisecond,
		Freshness: time.Minute,
		Now:       time.Now,
		OnWarn: func(Observation, string) {
			mu.Lock()
			defer mu.Unlock()
			warns++
		},
		OnRecover: func(Observation) {
			mu.Lock()
			defer mu.Unlock()
			recovers++
		},
	}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, ok := g.poll(ctx); !ok {
			t.Fatal("online poll ended the guard")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if warns != 0 || recovers != 0 {
		t.Fatalf("plain ONLINE produced warns=%d recovers=%d, want 0/0 (没有在册告警就没有恢复事实)", warns, recovers)
	}
}
