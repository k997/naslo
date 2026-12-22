package contentcore

// managerwatchdog_test.go — 可用性看门狗状态机验收(naslo-m4m6):宽限内
// 不告、超宽限一次 ALERT(不重复轰炸)、恢复恰一次 RECOVERY、未告警的
// 抖动不产生恢复事实。

import (
	"context"
	"testing"
	"time"

	"naslo/internal/domain/notify"
	"naslo/internal/errs"
)

type watchdogFixture struct {
	w     *managerWatchdog
	now   time.Time
	probe bool
	facts []notify.ManagementFact
}

func (f *watchdogFixture) check(t *testing.T) {
	t.Helper()
	f.w.check(context.Background())
}

func TestManagerWatchdogStateMachine(t *testing.T) {
	f := &watchdogFixture{now: time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)}
	f.w = newManagerWatchdog(nil, nil, nil)
	f.w.probe = func(context.Context) (bool, error) { return f.probe, nil }
	f.w.ingest = func(_ context.Context, fact notify.ManagementFact, _ []string) (notify.EnqueueResult, error) {
		f.facts = append(f.facts, fact)
		return notify.EnqueueResult{}, nil
	}
	f.w.timeNow = func() time.Time { return f.now }
	f.w.interval = managerWatchInterval
	f.w.grace = managerWatchGrace

	// 健康零事实。
	f.probe = true
	f.check(t)
	if len(f.facts) != 0 {
		t.Fatalf("healthy check emitted %d facts, want 0", len(f.facts))
	}
	// 首次失败=宽限起点,不告。
	f.probe = false
	f.check(t)
	if len(f.facts) != 0 {
		t.Fatalf("first failure emitted a fact before grace, want 0")
	}
	// 宽限内仍不告。
	f.now = f.now.Add(time.Minute)
	f.check(t)
	if len(f.facts) != 0 {
		t.Fatalf("in-grace failure emitted a fact, want 0")
	}
	// 超宽限:恰好一次 ALERT。
	f.now = f.now.Add(time.Minute)
	f.check(t)
	if len(f.facts) != 1 || f.facts[0].Kind != notify.KindAlert || f.facts[0].IncidentKey != managerIncidentKey {
		t.Fatalf("past-grace failure facts = %+v, want one ALERT", f.facts)
	}
	f.check(t)
	if len(f.facts) != 1 {
		t.Fatalf("alerted state repeated the ALERT, want suppressed")
	}
	// 恢复:恰一次 RECOVERY,状态回健康。
	f.probe = true
	f.check(t)
	if len(f.facts) != 2 || f.facts[1].Kind != notify.KindRecovery {
		t.Fatalf("recovery facts = %+v, want one RECOVERY", f.facts)
	}
	f.check(t)
	if len(f.facts) != 2 {
		t.Fatalf("healthy-after-recovery emitted a fact, want 0")
	}
	// 未告警的抖动(失败又恢复):零事实。
	f.probe = false
	f.check(t)
	f.probe = true
	f.check(t)
	if len(f.facts) != 2 {
		t.Fatalf("unalerted flap emitted facts, want 0")
	}
}

// TestManagerWatchdogAlertsCarryAdminFloor 钉看门狗告警的底线收件人透传:
// ingest 契约「调用层保证管理员在册」(ingest.go),零规则部署下 floor
// 是告警落地的唯一通道——修前看门狗恒传 nil,新装默认态(零通知规则)
// Manager 停止时零行落库、typed NOT_FOUND 被静默丢弃,无任何管理员以
// 任何渠道观察到 Manager 停止。
func TestManagerWatchdogAlertsCarryAdminFloor(t *testing.T) {
	f := &watchdogFixture{now: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)}
	var floors [][]string
	f.w = newManagerWatchdog(nil, nil, func(context.Context) ([]string, error) {
		return []string{"admin-1", "admin-2"}, nil
	})
	f.w.probe = func(context.Context) (bool, error) { return f.probe, nil }
	f.w.ingest = func(_ context.Context, fact notify.ManagementFact, floor []string) (notify.EnqueueResult, error) {
		f.facts = append(f.facts, fact)
		floors = append(floors, floor)
		return notify.EnqueueResult{}, nil
	}
	f.w.timeNow = func() time.Time { return f.now }
	f.w.grace = managerWatchGrace

	// 超宽限的一次 ALERT 必须携带按告警时刻解析的活跃管理员底线。
	f.probe = false
	f.check(t) // 首次失败:宽限起点。
	f.now = f.now.Add(managerWatchGrace + time.Second)
	f.check(t)
	if len(f.facts) != 1 {
		t.Fatalf("facts = %d, want 1 ALERT past grace", len(f.facts))
	}
	if len(floors) != 1 || len(floors[0]) != 2 || floors[0][0] != "admin-1" || floors[0][1] != "admin-2" {
		t.Fatalf("ALERT floor = %v, want the resolved active admins", floors)
	}
	// 恢复事实同一底线(恢复通知不因零规则而丢失)。
	f.probe = true
	f.check(t)
	if len(f.facts) != 2 || len(floors) != 2 || len(floors[1]) != 2 {
		t.Fatalf("RECOVERY floor = %v, want the resolved active admins", floors)
	}
}

// TestManagerWatchdogIngestFailureKeepsLooping 钉 ingest 失败的留痕与
// 韧性:错误不中断看门狗循环(下次告警照常尝试),也不再被静默吞掉。
func TestManagerWatchdogIngestFailureKeepsLooping(t *testing.T) {
	f := &watchdogFixture{now: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)}
	calls := 0
	f.w = newManagerWatchdog(nil, nil, nil)
	f.w.probe = func(context.Context) (bool, error) { return f.probe, nil }
	f.w.ingest = func(_ context.Context, _ notify.ManagementFact, _ []string) (notify.EnqueueResult, error) {
		calls++
		return notify.EnqueueResult{}, errs.E(errs.CodeNotFound, "notify-test: no subscriber")
	}
	f.w.timeNow = func() time.Time { return f.now }
	f.w.grace = managerWatchGrace

	f.probe = false
	f.check(t) // 首次失败:宽限起点。
	f.now = f.now.Add(managerWatchGrace + time.Second)
	f.check(t) // ingest 失败:不 panic、状态机照常进入 alerted。
	f.check(t) // 已 alerted:不重复告(失败不重试轰炸)。
	if calls != 1 {
		t.Fatalf("ingest calls = %d, want 1 (alerted state suppresses repeats)", calls)
	}
	// 恢复路径的 ingest 同样失败也不断循环。
	f.probe = true
	f.check(t)
	if calls != 2 {
		t.Fatalf("recovery ingest calls = %d, want 2", calls)
	}
	// 下一个告警周期照常尝试(失败未杀死循环)。
	f.probe = false
	f.check(t)
	f.now = f.now.Add(managerWatchGrace + time.Second)
	f.check(t)
	if calls != 3 {
		t.Fatalf("post-failure alert ingest calls = %d, want 3", calls)
	}
}
