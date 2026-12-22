package system

// PowerGuard 决策面钉测试(naslo-uty.1 验收:power_guard 负例 40 轮
// 零动作测试移植,旧仓场景逐轮输入表逐字保留):
//   - 真值表全组合(每个 Condition × fresh 都有行);
//   - 正链:critical → 停止恰好一次 + typed 记录先行;
//   - 负例 fail-closed:无 NUT(typed Unknown)、stale FSD、LB on mains、
//     未知 token——40 轮零 stop、零 critical 记录;
//   - 记录写失败不阻断 fail-safe 停止(记录让位于动作);
//   - 正常 on-battery 反复告警、永不停止。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// scriptedObserver 回放固定观察序列,用尽后重复最后一项(UPS 停在
// 漂移到的位置上——40 轮负例正是这个持续形态)。rounds 计数已放出的
// 观察轮次(naslo-8fft1):Run 节律的确定性进度证据——断言等「已发生
// 的轮次」而不是墙钟窗,慢观察(满载/upsd 连接超时)不再制造假红,
// 零轮空转的假绿也不再可能。
type scriptedObserver struct {
	mu     sync.Mutex
	seq    []Observation
	i      int
	rounds int
}

func (s *scriptedObserver) Observe(context.Context) Observation {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rounds++
	if s.i < len(s.seq) {
		obs := s.seq[s.i]
		s.i++
		return obs
	}
	return s.seq[len(s.seq)-1]
}

// roundCount 报告已发生的观察轮次(并发安全;Observe 在 Run 的
// goroutine 上递增)。
func (s *scriptedObserver) roundCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rounds
}

// waitRounds 等观察轮次到达 n(确定性屏障:n 轮 Observe 是已发生的事件,
// 不是时长预算;5s 内到不了按归因失败——守卫节律停摆本身就是红)。
func waitRounds(t *testing.T, obs *scriptedObserver, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for obs.roundCount() < n {
		if time.Now().After(deadline) {
			t.Fatalf("guard only ran %d observation round(s), want >= %d (poll rhythm stalled?)", obs.roundCount(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// scriptedUPS 是固定应答的 Observer(health 测试用)。
type scriptedUPS struct{ obs Observation }

func (s scriptedUPS) Observe(context.Context) Observation { return s.obs }

func freshObs(c Condition, onBattery bool, raw string) Observation {
	return Observation{Condition: c, OnBattery: onBattery, UpsName: "lab-ups", RawStatus: raw, ObservedAt: time.Now()}
}

func TestDecidePowerTruthTable(t *testing.T) {
	cases := []struct {
		name       string
		obs        Observation
		fresh      bool
		wantAction Action
	}{
		// fresh = true:七个条件逐行。
		{"FSD stops", freshObs(ConditionForcedShutdown, false, "FSD"), true, ActionStop},
		{"FSD over other tokens stops", freshObs(ConditionForcedShutdown, true, "OB LB FSD"), true, ActionStop},
		{"on battery with low battery stops", freshObs(ConditionLowBattery, true, "OB LB"), true, ActionStop},
		{"low battery on mains warns only", freshObs(ConditionLowBattery, false, "OL LB"), true, ActionWarn},
		{"plain on battery warns only", freshObs(ConditionOnBattery, true, "OB"), true, ActionWarn},
		{"online is none", freshObs(ConditionOnline, false, "OL"), true, ActionNone},
		{"unknown is none (fail-closed)", freshObs(ConditionUnknown, false, "OFF"), true, ActionNone},
		// fresh = false:stale 读数一律不动作——过期的 FSD 也可能是
		// 事件丢失后的陈旧回放(宁不动作不误停)。
		{"stale FSD is none", staleObs(ConditionForcedShutdown, false, "FSD"), false, ActionNone},
		{"stale low battery is none", staleObs(ConditionLowBattery, true, "OB LB"), false, ActionNone},
		{"stale online is none", staleObs(ConditionOnline, false, "OL"), false, ActionNone},
		{"zero-time observation (failed read) is none", Observation{Condition: ConditionUnknown, Reason: "connect refused"}, false, ActionNone},
		{"future timestamp (clock skew) is none", Observation{Condition: ConditionForcedShutdown, RawStatus: "FSD", ObservedAt: time.Now().Add(time.Hour)}, false, ActionNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, _ := Decide(tc.obs, tc.fresh)
			if action != tc.wantAction {
				t.Fatalf("Decide = %s, want %s", action, tc.wantAction)
			}
		})
	}
}

// staleObs 构造一小时前的过期读数。
func staleObs(c Condition, onBattery bool, raw string) Observation {
	return Observation{Condition: c, OnBattery: onBattery, UpsName: "lab-ups", RawStatus: raw, ObservedAt: time.Now().Add(-time.Hour)}
}

// TestFresh:新鲜度 seam——零时刻(失败的读)过期;未来时刻(时钟回
// 拨/前跳)fail closed;窗口内新鲜;超窗过期。
func TestFresh(t *testing.T) {
	now := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	window := 15 * time.Second
	if Fresh(Observation{Condition: ConditionOnline}, now, window) {
		t.Fatal("zero-time observation must be stale")
	}
	if Fresh(Observation{ObservedAt: now.Add(time.Second)}, now, window) {
		t.Fatal("future observation must fail closed (negative age)")
	}
	if !Fresh(Observation{ObservedAt: now.Add(-14*time.Second + time.Millisecond)}, now, window) {
		t.Fatal("in-window observation must be fresh")
	}
	if !Fresh(Observation{ObservedAt: now.Add(-window)}, now, window) {
		t.Fatal("observation exactly at the window edge is fresh")
	}
	if Fresh(Observation{ObservedAt: now.Add(-window - time.Millisecond)}, now, window) {
		t.Fatal("observation past the window is stale")
	}
}

func TestPowerGuardCriticalChainStopsOnceWithAudit(t *testing.T) {
	obs := &scriptedObserver{seq: []Observation{
		freshObs(ConditionOnline, false, "OL"),
		freshObs(ConditionOnBattery, true, "OB"),
		freshObs(ConditionLowBattery, true, "OB LB"),
	}}
	var mu sync.Mutex
	warns, audits := 0, 0
	stopped := make(chan Observation, 1)
	g := &Guard{
		Observer:  obs,
		Interval:  time.Millisecond,
		Freshness: time.Minute,
		Now:       time.Now,
		Audit: func(context.Context, Observation, string) error {
			mu.Lock()
			defer mu.Unlock()
			audits++
			return nil
		},
		OnWarn: func(Observation, string) {
			mu.Lock()
			defer mu.Unlock()
			warns++
		},
		OnStop: func(o Observation, reason string) {
			if !strings.Contains(reason, "low battery") {
				t.Errorf("stop reason %q should name the critical condition", reason)
			}
			stopped <- o
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.Run(ctx)

	select {
	case o := <-stopped:
		if o.Condition != ConditionLowBattery || !o.OnBattery {
			t.Fatalf("stop fired on %s (onBattery=%v), want LOW_BATTERY/onBattery", o.Condition, o.OnBattery)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("critical observation did not fire the stop")
	}
	mu.Lock()
	defer mu.Unlock()
	if audits != 1 {
		t.Fatalf("critical decision audits = %d, want exactly 1", audits)
	}
	if warns != 1 {
		t.Fatalf("warn calls = %d, want 1 (the on-battery leg before the critical leg)", warns)
	}
	// 一次守卫生命周期只有一次触发:后续 critical 读数不再重复 onStop
	// (停止已在途中)。
	g.poll(context.Background())
	select {
	case <-stopped:
		t.Fatalf("second critical observation fired the stop twice")
	default:
	}
}

func TestPowerGuardFailClosedNegativesNeverAct(t *testing.T) {
	// 旧仓场景逐轮输入表(40 轮负例,零动作):无 NUT(typed Unknown,
	// 无 ObservedAt)、事件丢失后的 stale FSD、LB on mains(唯一合法
	// 告警)、未知 token;序列以 fresh Unknown 结尾并重复它——持续的
	// "无 NUT"形态正是宿主常有的姿态。
	obs := &scriptedObserver{seq: []Observation{
		{Condition: ConditionUnknown, Reason: "connect 127.0.0.1:3493: connection refused"},
		{Condition: ConditionForcedShutdown, RawStatus: "FSD", ObservedAt: time.Now().Add(-time.Hour)}, // stale
		{Condition: ConditionLowBattery, OnBattery: false, RawStatus: "OL LB", ObservedAt: time.Now()},
		{Condition: ConditionUnknown, Reason: "unrecognized status tokens \"OFF\"", ObservedAt: time.Now()},
	}}
	var mu sync.Mutex
	warns, stops, audits := 0, 0, 0
	g := &Guard{
		Observer:  obs,
		Interval:  time.Millisecond,
		Freshness: time.Minute,
		Now:       time.Now,
		Audit: func(context.Context, Observation, string) error {
			mu.Lock()
			defer mu.Unlock()
			audits++
			return nil
		},
		OnWarn: func(Observation, string) {
			mu.Lock()
			defer mu.Unlock()
			warns++
		},
		OnStop: func(Observation, string) {
			mu.Lock()
			defer mu.Unlock()
			stops++
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.Run(ctx); close(done) }()
	// 确定性轮次屏障(naslo-8fft1):等脚本全部消费 + 尾项(Unknown)
	// 再重复 5 轮——「持续的无 NUT 形态不误动作」以已发生轮次作证,
	// 不再是 40ms 时窗(满载/慢 upsd 下零轮或两轮都曾可能 → 假红/假绿)。
	waitRounds(t, obs, len(obs.seq)+5)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("guard did not exit on context cancel")
	}
	mu.Lock()
	defer mu.Unlock()
	if stops != 0 {
		t.Fatalf("fail-closed negatives produced %d stop(s); must be 0", stops)
	}
	if audits != 0 {
		t.Fatalf("fail-closed negatives produced %d critical audit row(s); must be 0", audits)
	}
	// LB on mains 是唯一合法的 warn(battery health,非紧急)。
	if warns != 1 {
		t.Fatalf("warn calls = %d, want 1 (the LB-on-mains battery-health warning only)", warns)
	}
}

func TestPowerGuardOnBatteryRepeatedlyWarnsAndNeverStops(t *testing.T) {
	obs := &scriptedObserver{seq: []Observation{
		freshObs(ConditionOnBattery, true, "OB"),
	}}
	var mu sync.Mutex
	warns, stops := 0, 0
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
		OnStop: func(Observation, string) {
			mu.Lock()
			defer mu.Unlock()
			stops++
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.Run(ctx); close(done) }()
	// 确定性轮次屏障(naslo-8fft1):「反复告警」以已发生轮次作证——
	// 至少 3 轮 on-battery 观察,每轮都必须调用 OnWarn(契约:每次 warn
	// 观察调用),warn-once 回归(边沿触发)在这里红,不再靠 30ms 时窗
	// 的 warns>=1 假绿。
	waitRounds(t, obs, 3)
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if stops != 0 {
		t.Fatalf("plain on-battery produced %d stop(s); 正常 on-battery 只告警", stops)
	}
	rounds := obs.roundCount()
	if warns != rounds || warns < 2 {
		t.Fatalf("warn calls = %d over %d on-battery round(s), want one per round (>=2): 正常 on-battery 反复告警,不停", warns, rounds)
	}
}

// 记录写失败不得撤销 fail-safe 动作:记录让位于停止(§10:数据库
// 写入失败不能阻止已明确必要的本机安全动作)。
func TestCriticalStopProceedsPastAuditFailure(t *testing.T) {
	obs := &scriptedObserver{seq: []Observation{
		freshObs(ConditionForcedShutdown, false, "FSD"),
	}}
	stopped := make(chan struct{}, 1)
	g := &Guard{
		Observer:  obs,
		Interval:  time.Millisecond,
		Freshness: time.Minute,
		Now:       time.Now,
		Audit: func(context.Context, Observation, string) error {
			return errors.New("control db already closed")
		},
		OnStop: func(Observation, string) { stopped <- struct{}{} },
	}
	go g.Run(context.Background())
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatalf("audit failure blocked the fail-safe stop")
	}
}
