package network

// 远程修改安全流程的域编排决策表钉测(naslo-dz8.2):确认撤销/超时回退/
// 外部修改停止/回退依据重验的每个分支都有机器可分支的结局词形。假件全
// 部本文件独立命名;观察输入用真实 ip 输出 fixture(原则 9 的观察面)。

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeRollbackSource 回放 fixture 观察(可切换:applier 执行后翻到
// after 形状——部分落地场景的重观察输入)。
type fakeRollbackSource struct {
	addrRaw    string
	routeRaw   string
	addrAfter  string
	routeAfter string
	calls      int
}

func (s *fakeRollbackSource) flip() {
	if s.addrAfter != "" {
		s.addrRaw = s.addrAfter
	}
	if s.routeAfter != "" {
		s.routeRaw = s.routeAfter
	}
}

func (s *fakeRollbackSource) IPAddr(context.Context) (string, error) {
	s.calls++
	return s.addrRaw, nil
}

func (s *fakeRollbackSource) IPRoute(context.Context) (string, error) {
	s.calls++
	return s.routeRaw, nil
}

func (s *fakeRollbackSource) ProcNetDev(context.Context) (string, error) {
	s.calls++
	return "", nil
}

func rollbackObs(t *testing.T, src *fakeRollbackSource) Observation {
	t.Helper()
	obs, err := ObserveNetwork(context.Background(), src)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	return obs
}

// fakeRollbackApplier 回放执行腿:success / 零前缀失败 / 部分前缀失败。
type fakeRollbackApplier struct {
	plans       []ApplyPlan
	failWith    error  // 非 nil = Apply 返回它
	failPending int    // 失败错误携带的 confirmedCount
	flip        func() // Apply 进入时点:世界翻到执行后形状(部分落地)
}

func (a *fakeRollbackApplier) Apply(_ context.Context, plan ApplyPlan) (ApplyReceipt, error) {
	a.plans = append(a.plans, plan)
	if a.flip != nil {
		a.flip()
	}
	if a.failWith != nil {
		return ApplyReceipt{}, withCount(a.failWith, a.failPending)
	}
	return ApplyReceipt{PlanDigest: plan.PlanDigest, AppliedAt: time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)}, nil
}

func withCount(err error, n int) error {
	var e *errs.Error
	if errors.As(err, &e) {
		cp := *e
		cp.Details = map[string]string{}
		for k, v := range e.Details {
			cp.Details[k] = v
		}
		cp.Details["confirmedCount"] = itoa(n)
		return &cp
	}
	return err
}

// fakeRollbackScheduler 回放宿主定时动作端口。
type fakeRollbackScheduler struct {
	scripts          []string
	digests          []string
	cancels          []string
	pending          bool // query 回答
	outcome          string
	outcomeSet       bool
	scheduleErr      error
	cancelWasPending bool  // cancel 的回答(false = 定时器在 cancel 时点已消失)
	dialErr          error // 置位 = 所有呼叫拨号失败
}

func (s *fakeRollbackScheduler) Schedule(_ context.Context, digest string, _ int, script string) error {
	if s.dialErr != nil {
		return s.dialErr
	}
	s.digests = append(s.digests, digest)
	s.scripts = append(s.scripts, script)
	if s.scheduleErr != nil {
		return s.scheduleErr
	}
	s.pending = true
	return nil
}

func (s *fakeRollbackScheduler) Cancel(_ context.Context, digest string) (bool, error) {
	if s.dialErr != nil {
		return false, s.dialErr
	}
	s.cancels = append(s.cancels, digest)
	if !s.cancelWasPending {
		return false, nil
	}
	s.pending = false
	return true, nil
}

func (s *fakeRollbackScheduler) Query(context.Context, string) (TimerState, error) {
	if s.dialErr != nil {
		return TimerState{}, s.dialErr
	}
	return TimerState{Pending: s.pending, SubState: "waiting"}, nil
}

func (s *fakeRollbackScheduler) ReadOutcome(string) (string, error) {
	if !s.outcomeSet {
		return "", os.ErrNotExist
	}
	return s.outcome, nil
}

// memRollbackRecords 是台账的内存实现。
type memRollbackRecords struct {
	rec *PendingRollback
}

func (m *memRollbackRecords) Load() (*PendingRollback, error) { return m.rec, nil }

func (m *memRollbackRecords) Save(rec PendingRollback) error {
	cp := rec
	m.rec = &cp
	return nil
}

func (m *memRollbackRecords) Clear() error { m.rec = nil; return nil }

func rollbackFixtures(t *testing.T) Observation {
	t.Helper()
	src := &fakeRollbackSource{
		addrRaw:  mustFixture(t, "netns-addr-before.json"),
		routeRaw: mustFixture(t, "netns-route-before.json"),
	}
	return rollbackObs(t, src)
}

func newTestRemoteChange(t *testing.T, src Source, applier Applier, sched RollbackScheduler, recs RollbackRecordStore) *RemoteChange {
	t.Helper()
	rc, err := NewRemoteChange(RemoteChangeDeps{
		Applier: applier, Scheduler: sched, Source: src, Records: recs,
		Now:          func() time.Time { return time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC) },
		DelaySeconds: 60,
		ScriptPath:   func(digest string) string { return "/rb/" + digest + ".sh" },
		OutcomePath:  func(digest string) string { return "/rb/" + digest + ".outcome" },
	})
	if err != nil {
		t.Fatalf("NewRemoteChange: %v", err)
	}
	return rc
}

// swapBatch 是「地址换绑」批(会断联的会断联形状,回退反演已证)。
func swapBatch() []Intent {
	return []Intent{
		{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"},
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.99/24"},
	}
}

// TestRemoteChangeApplyHappy:预览 → 登记(先于应用,写后必观察)→
// 应用 → 台账落盘;回执携带回退安排事实。
func TestRemoteChangeApplyHappy(t *testing.T) {
	src := &fakeRollbackSource{addrRaw: mustFixture(t, "netns-addr-before.json"), routeRaw: mustFixture(t, "netns-route-before.json")}
	applier := &fakeRollbackApplier{}
	sched := &fakeRollbackScheduler{cancelWasPending: true}
	recs := &memRollbackRecords{}
	rc := newTestRemoteChange(t, src, applier, sched, recs)

	got, err := rc.Apply(context.Background(), swapBatch(), true)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got.PlanDigest != PlanDigest(swapBatch()) {
		t.Errorf("digest = %s", got.PlanDigest)
	}
	if got.Deadline.UTC() != time.Date(2026, 10, 7, 12, 1, 0, 0, time.UTC) {
		t.Errorf("deadline = %v, want +60s", got.Deadline)
	}
	if got.TimerUnit != "naslo-net-rollback-"+got.PlanDigest+".timer" || got.ScriptPath != "/rb/"+got.PlanDigest+".sh" {
		t.Errorf("rollback identity = %s / %s", got.TimerUnit, got.ScriptPath)
	}
	// 登记先于应用(§10:变更前安排并确认可执行);登记有且只有一次。
	if len(sched.digests) != 1 || len(applier.plans) != 1 {
		t.Fatalf("schedule=%d apply=%d, want 1/1", len(sched.digests), len(applier.plans))
	}
	if recs.rec == nil || recs.rec.State != RollbackStateScheduled {
		t.Fatalf("record = %+v, want scheduled", recs.rec)
	}
	if recs.rec.PlanDigest != got.PlanDigest {
		t.Errorf("record digest = %s, want %s", recs.rec.PlanDigest, got.PlanDigest)
	}
	// 脚本前提 = 本批承诺的事实(外部修改停止自动覆盖的判定面)。
	for _, want := range []string{
		"addr_present \"eth0\" \"10.0.0.9/24\" && drift",
		"addr_present \"eth0\" \"10.0.0.99/24\" || drift",
		"ip addr add 10.0.0.9/24 dev eth0",
		"ip addr del 10.0.0.99/24 dev eth0",
	} {
		if !strings.Contains(sched.scripts[0], want) {
			t.Errorf("script missing %q:\n%s", want, sched.scripts[0])
		}
	}
}

// TestRemoteChangeApplyGates:确认门/词族门/台账门/登记门,全部零效应。
func TestRemoteChangeApplyGates(t *testing.T) {
	src := &fakeRollbackSource{addrRaw: mustFixture(t, "netns-addr-before.json"), routeRaw: mustFixture(t, "netns-route-before.json")}
	applier := &fakeRollbackApplier{}
	sched := &fakeRollbackScheduler{cancelWasPending: true}
	recs := &memRollbackRecords{}
	rc := newTestRemoteChange(t, src, applier, sched, recs)
	ctx := context.Background()

	t.Run("no confirm is 428", func(t *testing.T) {
		_, err := rc.Apply(ctx, swapBatch(), false)
		wantCode(t, err, errs.CodePreconditionRequired, "")
	})

	t.Run("family outside the proven-rollback scope is refused before any effect", func(t *testing.T) {
		// 用户裁决 2026-10-07:远程面只收地址/路由四词;用户裁决
		// 2026-10-11 把 dhcp-disable 以配对组合词准入(见 rollback_dhcp_test.go)。
		// link/fw/dhcp-enable 词等同款回退证明的后续扩展。
		for _, batch := range [][]Intent{
			{{Kind: IntentKindLinkMaster, Link: "eth0", Parent: "bond0"}},
			{{Kind: IntentKindDHCPEnable, Link: "eth0"}},
			{{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"},
				{Kind: IntentKindFirewallRuleRemove, RuleID: "web"}},
		} {
			_, err := rc.Apply(ctx, batch, true)
			wantCode(t, err, CodeApplyBlocked, ReasonRemoteFamilyUnsupported)
		}
		if len(sched.digests) != 0 || len(applier.plans) != 0 {
			t.Fatalf("gates must be zero-effect: schedule=%d apply=%d", len(sched.digests), len(applier.plans))
		}
	})

	t.Run("an already pending rollback blocks a new change", func(t *testing.T) {
		if err := recs.Save(PendingRollback{PlanDigest: PlanDigest(swapBatch()), State: RollbackStateScheduled}); err != nil {
			t.Fatal(err)
		}
		sched.pending = true
		_, err := rc.Apply(ctx, swapBatch(), true)
		wantCode(t, err, CodeApplyBlocked, ReasonRollbackPending)
		// 对账后不再 pending 的旧台账腾位,新变更放行。
		sched.pending = false
		sched.outcomeSet = true
		sched.outcome = "rolled-back failed-lines=0"
		_, err = rc.Apply(ctx, swapBatch(), true)
		if err != nil {
			t.Fatalf("apply after reconcile: %v", err)
		}
		if recs.rec.State != RollbackStateScheduled || recs.rec.PlanDigest != PlanDigest(swapBatch()) {
			t.Errorf("record after apply = %+v", recs.rec)
		}
		recs.rec = nil
	})

	t.Run("unprovable schedule refuses the change with zero network effects", func(t *testing.T) {
		sched.scheduleErr = errs.E(errs.CodeInternal, "systemd-run exploded")
		appliesBefore := len(applier.plans)
		_, err := rc.Apply(ctx, swapBatch(), true)
		wantCode(t, err, CodeApplyBlocked, ReasonRollbackScheduleUnconfirmed)
		if len(applier.plans) != appliesBefore {
			t.Errorf("applier called after a failed schedule; no rollback, no change")
		}
		// 非 typed 底层错误不造 causeReason:没有机器可读的 reason 可透传,
		// 不发明(naslo-ynh2)。
		var untyped *errs.Error
		if errors.As(err, &untyped) {
			if untyped.Details["causeReason"] != "" {
				t.Errorf("causeReason = %q, want empty for a non-typed cause", untyped.Details["causeReason"])
			}
			if untyped.Details["causeCode"] != string(errs.CodeInternal) {
				t.Errorf("causeCode = %q, want %q", untyped.Details["causeCode"], errs.CodeInternal)
			}
		}
		sched.scheduleErr = nil
	})

	t.Run("typed helper rejections pass their reason through the wire (naslo-ynh2)", func(t *testing.T) {
		// helper 词表门拒绝(内容与渲染器词形不一致)是 Schedule 失败面的
		// 真实形态:修前整个失败面折成同一个 UNCONFIRMED,wire 无可归因
		// 面;现在 causeCode/causeReason 逐字透传(契约码/reason 不动)。
		sched.scheduleErr = errs.E("HELPER_GATE_REFUSED", "rollback script line 7 is outside the renderer vocabulary",
			"reason", "NETWORK_ROLLBACK_SCRIPT_CONTENT_INVALID")
		appliesBefore := len(applier.plans)
		_, err := rc.Apply(ctx, swapBatch(), true)
		e := wantCode(t, err, CodeApplyBlocked, ReasonRollbackScheduleUnconfirmed)
		if len(applier.plans) != appliesBefore {
			t.Errorf("applier called after a failed schedule; no rollback, no change")
		}
		if e.Details["causeCode"] != "HELPER_GATE_REFUSED" {
			t.Errorf("causeCode = %q, want HELPER_GATE_REFUSED", e.Details["causeCode"])
		}
		if e.Details["causeReason"] != "NETWORK_ROLLBACK_SCRIPT_CONTENT_INVALID" {
			t.Errorf("causeReason = %q, want NETWORK_ROLLBACK_SCRIPT_CONTENT_INVALID", e.Details["causeReason"])
		}
		sched.scheduleErr = nil
	})

	t.Run("helper unreachable at schedule is dependency-blocked", func(t *testing.T) {
		sched.dialErr = &net.OpError{Op: "dial", Net: "unix", Err: errors.New("connection refused")}
		_, err := rc.Apply(ctx, swapBatch(), true)
		wantCode(t, err, errs.CodeDependencyBlocked, ReasonHelperUnreachable)
		sched.dialErr = nil
	})
}

// TestRemoteChangeApplyFailurePaths:部分落地改期接管;零前缀撤销上浮。
func TestRemoteChangeApplyFailurePaths(t *testing.T) {
	ctx := context.Background()
	t.Run("partial landing reschedules the rollback for the confirmed prefix", func(t *testing.T) {
		// 批 = [remove 10.0.0.9/24, add 10.0.0.99/24];第一条落地、第二条
		// 未生效——重观察切到 remove 之后的形状(9 消失,99 不在)。
		src := &fakeRollbackSource{
			addrRaw:  mustFixture(t, "netns-addr-before.json"),
			routeRaw: mustFixture(t, "netns-route-before.json"),
			// remove 之后的重观察世界(-json 词形):9 已消失,99 不在;
			// 空路由表是 ip -json route show 的空数组形态。
			addrAfter: `[{"ifindex":1,"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"mtu":65536,"qdisc":"noqueue","operstate":"UNKNOWN","link_type":"loopback","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host","label":"lo","valid_life_time":4294967295,"preferred_life_time":4294967295}]},
				{"ifindex":2,"ifname":"eth0","flags":["BROADCAST","NOARP","UP","LOWER_UP"],"mtu":1500,"qdisc":"noqueue","operstate":"UNKNOWN","link_type":"ether","address":"3e:87:ed:b4:26:61","broadcast":"ff:ff:ff:ff:ff:ff","addr_info":[{"family":"inet6","local":"fe80::3c87:edff:feb4:2661","prefixlen":64,"scope":"link","protocol":"kernel_ll","valid_life_time":4294967295,"preferred_life_time":4294967295}]}]`,
			routeAfter: "[]",
		}
		applier := &fakeRollbackApplier{failWith: errs.E(CodeApplyBlocked,
			"intent 1 did not take effect", "reason", ReasonIntentNotEffective, "index", "1"),
			failPending: 1, flip: src.flip}
		sched := &fakeRollbackScheduler{cancelWasPending: true}
		recs := &memRollbackRecords{}
		rc := newTestRemoteChange(t, src, applier, sched, recs)
		_, err := rc.Apply(ctx, swapBatch(), true)
		e := wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
		if e.Details["rollback"] == "" {
			t.Errorf("apply error must carry the reschedule fact: %+v", e.Details)
		}
		if len(sched.cancels) != 1 || len(sched.digests) != 2 {
			t.Fatalf("cancel=%d schedule=%d, want cancel 1 + reschedule 1", len(sched.cancels), len(sched.digests))
		}
		// 改期脚本的前提 = 已证前缀的事实(add 10.0.0.99 不在前缀:未落地
		// 的事实不做前提——否则到期必然 drift-stop,前缀无人回滚)。
		rescheduled := sched.scripts[1]
		if !strings.Contains(rescheduled, "addr_present \"eth0\" \"10.0.0.9/24\" && drift") {
			t.Errorf("rescheduled script must premise the confirmed removal:\n%s", rescheduled)
		}
		if strings.Contains(rescheduled, "10.0.0.99") {
			t.Errorf("rescheduled script must not premise the un-landed intent:\n%s", rescheduled)
		}
		if recs.rec == nil || recs.rec.PartialNote == "" {
			t.Errorf("record must carry the partial note: %+v", recs.rec)
		}
	})

	t.Run("zero-prefix refusal cancels the scheduled timer and passes through", func(t *testing.T) {
		src := &fakeRollbackSource{addrRaw: mustFixture(t, "netns-addr-before.json"), routeRaw: mustFixture(t, "netns-route-before.json")}
		applier := &fakeRollbackApplier{failWith: errs.E(errs.CodeDependencyBlocked,
			"nas-helper is unreachable", "reason", ReasonHelperUnreachable), failPending: 0}
		sched := &fakeRollbackScheduler{cancelWasPending: true}
		recs := &memRollbackRecords{}
		rc := newTestRemoteChange(t, src, applier, sched, recs)
		_, err := rc.Apply(ctx, swapBatch(), true)
		wantCode(t, err, errs.CodeDependencyBlocked, ReasonHelperUnreachable)
		if len(sched.cancels) != 1 {
			t.Errorf("cancels = %d, want 1 (zero effects, timer withdrawn)", len(sched.cancels))
		}
		if recs.rec != nil {
			t.Errorf("no record must be left: %+v", recs.rec)
		}
	})
}

// TestRemoteChangeConfirm:确认撤销/已执行拒绝/drift 知情接受/结局不明。
func TestRemoteChangeConfirm(t *testing.T) {
	digest := PlanDigest(swapBatch())
	newPending := func() (*fakeRollbackScheduler, *memRollbackRecords) {
		sched := &fakeRollbackScheduler{pending: true, cancelWasPending: true}
		recs := &memRollbackRecords{rec: &PendingRollback{PlanDigest: digest, State: RollbackStateScheduled}}
		return sched, recs
	}
	ctx := context.Background()
	src := &fakeRollbackSource{addrRaw: mustFixture(t, "netns-addr-before.json"), routeRaw: mustFixture(t, "netns-route-before.json")}

	t.Run("unknown digest is not found", func(t *testing.T) {
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, &fakeRollbackScheduler{}, &memRollbackRecords{})
		_, err := rc.Confirm(ctx, digest)
		wantCode(t, err, errs.CodeNotFound, "")
	})

	t.Run("pending timer is cancelled and the record settles confirmed", func(t *testing.T) {
		sched, recs := newPending()
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, sched, recs)
		got, err := rc.Confirm(ctx, digest)
		if err != nil {
			t.Fatalf("Confirm: %v", err)
		}
		if got.Outcome != ConfirmOutcomeCancelled || len(sched.cancels) != 1 {
			t.Fatalf("confirm = %+v cancels=%d", got, len(sched.cancels))
		}
		if recs.rec.State != RollbackStateConfirmed || recs.rec.SettledAt == nil {
			t.Errorf("record = %+v, want confirmed with settledAt", recs.rec)
		}
	})

	t.Run("already executed rollback refuses confirmation", func(t *testing.T) {
		sched, recs := newPending()
		sched.pending = false
		sched.outcomeSet = true
		sched.outcome = "rolled-back failed-lines=0"
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, sched, recs)
		_, err := rc.Confirm(ctx, digest)
		wantCode(t, err, CodeApplyBlocked, ReasonRollbackAlreadyExecuted)
		if recs.rec.State != RollbackStateRolledBack || recs.rec.Outcome != sched.outcome {
			t.Errorf("record = %+v, want rolled-back with the marker", recs.rec)
		}
	})

	t.Run("skipped-drift is acknowledged, not refought", func(t *testing.T) {
		sched, recs := newPending()
		sched.pending = false
		sched.outcomeSet = true
		sched.outcome = "skipped-drift premise=0:addr-absent:eth0:10.0.0.9/24"
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, sched, recs)
		got, err := rc.Confirm(ctx, digest)
		if err != nil {
			t.Fatalf("Confirm: %v", err)
		}
		if got.Outcome != ConfirmOutcomeDriftKnown {
			t.Errorf("outcome = %s, want drift-acknowledged", got.Outcome)
		}
		if recs.rec.State != RollbackStateSkippedDrift {
			t.Errorf("record state = %s, want skipped-drift", recs.rec.State)
		}
	})

	t.Run("unprovable outcome is uncertain, never guessed", func(t *testing.T) {
		sched, recs := newPending()
		sched.pending = false // 无标记(重启丢 transient 单元/外部 stop)
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, sched, recs)
		_, err := rc.Confirm(ctx, digest)
		wantCode(t, err, errs.CodeOperationUncertain, ReasonRollbackStateUnproven)
		if recs.rec.State != RollbackStateUnknown {
			t.Errorf("record state = %s, want unknown", recs.rec.State)
		}
	})

	t.Run("timer vanishing between query and cancel is uncertain", func(t *testing.T) {
		sched, _ := newPending()
		sched.cancelWasPending = false // cancel 回答「已不在」
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, sched, &memRollbackRecords{rec: &PendingRollback{PlanDigest: digest, State: RollbackStateScheduled}})
		_, err := rc.Confirm(ctx, digest)
		wantCode(t, err, errs.CodeOperationUncertain, ReasonRollbackStateUnproven)
	})
}

// TestRemoteChangePendingReconcile:pending 查询按宿主证据对账。
func TestRemoteChangePendingReconcile(t *testing.T) {
	digest := PlanDigest(swapBatch())
	ctx := context.Background()
	src := &fakeRollbackSource{addrRaw: mustFixture(t, "netns-addr-before.json"), routeRaw: mustFixture(t, "netns-route-before.json")}

	t.Run("no record is nil", func(t *testing.T) {
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, &fakeRollbackScheduler{}, &memRollbackRecords{})
		got, err := rc.Pending(ctx)
		if err != nil || got != nil {
			t.Fatalf("pending = %+v err = %v, want nil/nil", got, err)
		}
	})

	t.Run("scheduled reports the countdown without touching the record", func(t *testing.T) {
		sched := &fakeRollbackScheduler{pending: true}
		recs := &memRollbackRecords{rec: &PendingRollback{PlanDigest: digest, State: RollbackStateScheduled,
			Deadline: time.Date(2026, 10, 7, 12, 1, 0, 0, time.UTC)}}
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, sched, recs)
		got, err := rc.Pending(ctx)
		if err != nil {
			t.Fatalf("pending: %v", err)
		}
		if !got.TimerPending || got.SecondsRemaining != 60 {
			t.Errorf("status = %+v, want pending with 60s", got)
		}
		if recs.rec.State != RollbackStateScheduled {
			t.Errorf("scheduled state must not be settled by a plain query: %+v", recs.rec)
		}
	})

	t.Run("a fired timer settles by its outcome marker", func(t *testing.T) {
		sched := &fakeRollbackScheduler{pending: false, outcomeSet: true,
			outcome: "rolled-back failed-lines=1"}
		recs := &memRollbackRecords{rec: &PendingRollback{PlanDigest: digest, State: RollbackStateScheduled}}
		rc := newTestRemoteChange(t, src, &fakeRollbackApplier{}, sched, recs)
		got, err := rc.Pending(ctx)
		if err != nil {
			t.Fatalf("pending: %v", err)
		}
		if got.Record.State != RollbackStateRolledBack || got.Record.Outcome != sched.outcome {
			t.Errorf("record = %+v, want rolled-back with marker", got.Record)
		}
		if recs.rec.State != RollbackStateRolledBack {
			t.Errorf("reconcile must persist the settlement: %+v", recs.rec)
		}
	})
}

// TestFileRollbackRecordStore:文件台账的装载/原子落盘/缺席语义。
func TestFileRollbackRecordStore(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/pending-rollback.json"
	store, err := NewFileRollbackRecordStore(path)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	rec, err := store.Load()
	if err != nil || rec != nil {
		t.Fatalf("fresh load = %+v err = %v, want nil/nil", rec, err)
	}
	want := PendingRollback{PlanDigest: "abc", State: RollbackStateScheduled,
		Deadline: time.Date(2026, 10, 7, 12, 1, 0, 0, time.UTC), DelaySeconds: 60}
	if err := store.Save(want); err != nil {
		t.Fatalf("save: %v", err)
	}
	rec, err = store.Load()
	if err != nil || rec == nil || rec.PlanDigest != "abc" || rec.Deadline.UTC() != want.Deadline.UTC() {
		t.Fatalf("roundtrip = %+v err = %v", rec, err)
	}
	if err := store.Clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if rec, _ := store.Load(); rec != nil {
		t.Fatalf("post-clear load = %+v, want nil", rec)
	}
	if _, err := NewFileRollbackRecordStore(dir + "/missing/dir/x.json"); err == nil {
		t.Error("missing store directory must refuse construction")
	}
}
