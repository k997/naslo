package network

// 意图面测试:形状校验表、预览裁决表、批内去重、决策锚稳定性、
// 确认门与 Apply 形状(fail-closed)。决策表用手工小观察(确定性);
// 解析的真实性由 observe_test 对 testdata 钉死,两层各司其职。

import (
	"context"
	"errors"
	"testing"
	"time"

	"naslo/internal/errs"
)

// intentObs 是决策表的确定性观察:eth0(UP,唯一管理路径载体)+ eth1
// (DOWN,带全局地址但不构成路径)+ 回环。
func intentObs() Observation {
	return Observation{
		Coverage: CoverageFull,
		Links: []Link{
			{Index: 1, Name: "lo", LinkKind: "loopback", OperState: "UNKNOWN",
				Flags: []string{"LOOPBACK", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "127.0.0.1/8", Scope: "host"}}},
			{Index: 2, Name: "eth0", LinkKind: "ether", OperState: "UP",
				Flags: []string{"BROADCAST", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.0.0.9/24", Scope: "global"}}},
			{Index: 3, Name: "eth1", LinkKind: "ether", OperState: "DOWN",
				Flags: []string{"BROADCAST", "NO-CARRIER", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "192.168.50.1/24", Scope: "global"}}},
		},
		Routes: []Route{
			{Default: true, Via: "10.0.0.1", Dev: "eth0", Proto: "dhcp", Src: "10.0.0.9", Metric: 100},
			{Dst: "192.168.50.0/24", Dev: "eth1", Proto: "kernel", Scope: "link", Src: "192.168.50.1", LinkDown: true},
		},
		ObservedAt: time.Date(2026, 10, 6, 1, 0, 0, 0, time.UTC),
	}
}

// TestValidateIntentShape:形状校验表(422 词表/链路名/CIDR/网关/metric)。
func TestValidateIntentShape(t *testing.T) {
	ok := []Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.9/24"},
		{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"},
		{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "default", Via: "10.0.0.1", Metric: 100},
		{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "10.20.0.0/16"},
		{Kind: IntentKindRouteRemove, Dst: "10.20.0.0/16"},
		{Kind: IntentKindRouteRemove, Dst: "10.20.0.0/16", Via: "10.0.0.1", Dev: "eth0"},
	}
	for _, in := range ok {
		if err := validateIntent(in); err != nil {
			t.Errorf("validateIntent(%+v) = %v, want nil", in, err)
		}
	}
	bad := []struct {
		in    Intent
		field string
	}{
		{Intent{Kind: "vlan-magic", Link: "eth0", Addr: "10.0.0.9/24"}, "kind"},
		{Intent{Kind: IntentKindAddrAdd, Link: "", Addr: "10.0.0.9/24"}, "link"},
		{Intent{Kind: IntentKindAddrAdd, Link: "eth0/..", Addr: "10.0.0.9/24"}, "link"},
		{Intent{Kind: IntentKindAddrAdd, Link: "a very long name", Addr: "10.0.0.9/24"}, "link"},
		{Intent{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.9"}, "addr"},    // 裸 IP
		{Intent{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.9/33"}, "addr"}, // 掩码越界
		{Intent{Kind: IntentKindRouteAdd, Dev: "", Dst: "default"}, "dev"},           // 缺出口
		{Intent{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "10.0.0.0"}, "dst"},      // 裸 IP
		{Intent{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "default", Via: "1.2.3.256"}, "via"},
		{Intent{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "default", Metric: -1}, "metric"},
		{Intent{Kind: IntentKindRouteRemove, Dst: ""}, "dst"},
		// naslo-ehjgv:回退脚本词表对齐——引号/分号使 helper 词表门必拒,
		// 入口即拒(内核允许这些字节进 ifname,产品词形门先于词表门)。
		{Intent{Kind: IntentKindAddrAdd, Link: `x";poweroff #`, Addr: "10.0.0.9/24"}, "link"},
		{Intent{Kind: IntentKindAddrAdd, Link: "eth;0", Addr: "10.0.0.9/24"}, "link"},
	}
	for _, c := range bad {
		err := validateIntent(c.in)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
			t.Errorf("validateIntent(%+v) = %v, want %s", c.in, err, CodeIntentInvalid)
			continue
		}
		if e.Details["field"] != c.field && c.field != "" {
			t.Errorf("validateIntent(%+v) field = %q, want %q (details %v)", c.in, e.Details["field"], c.field, e.Details)
		}
	}
}

// TestPreviewApplyVerdicts:预览裁决表——链路证据、已在/不在、批内去重。
func TestPreviewApplyVerdicts(t *testing.T) {
	cases := []struct {
		name       string
		intents    []Intent
		wantIndex  int
		wantReason string
	}{
		{
			name:       "addr add on unknown link",
			intents:    []Intent{{Kind: IntentKindAddrAdd, Link: "eth9", Addr: "10.0.0.9/24"}},
			wantReason: ReasonLinkUnknown,
		},
		{
			name:       "addr add already present",
			intents:    []Intent{{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.9/24"}},
			wantReason: ReasonAlreadyPresent,
		},
		{
			name:       "addr remove not present",
			intents:    []Intent{{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.9.9.9/24"}},
			wantReason: ReasonNotPresent,
		},
		{
			name: "addr remove ok, then re-add in same batch ok (投影消费)",
			intents: []Intent{
				{Kind: IntentKindAddrRemove, Link: "eth1", Addr: "192.168.50.1/24"},
				{Kind: IntentKindAddrAdd, Link: "eth1", Addr: "192.168.50.2/24"},
			},
		},
		{
			name:       "route add duplicate of observed default",
			intents:    []Intent{{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "default", Via: "10.0.0.1"}},
			wantReason: ReasonAlreadyPresent,
		},
		{
			name: "route add batch-internal duplicate",
			intents: []Intent{
				{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "10.20.0.0/16", Via: "10.0.0.1"},
				{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "10.20.0.0/16", Via: "10.0.0.1"},
			},
			wantIndex:  1,
			wantReason: ReasonAlreadyPresent,
		},
		{
			name:       "route remove not present",
			intents:    []Intent{{Kind: IntentKindRouteRemove, Dst: "10.99.0.0/16", Dev: "eth0"}},
			wantReason: ReasonNotPresent,
		},
		{
			name:    "route remove matching by dst+dev ok",
			intents: []Intent{{Kind: IntentKindRouteRemove, Dst: "192.168.50.0/24", Dev: "eth1"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			preview, err := PreviewApply(intentObs(), c.intents)
			if err != nil {
				t.Fatalf("PreviewApply: %v", err)
			}
			idx := c.wantIndex
			if idx >= len(preview.Intents) {
				t.Fatalf("verdicts = %d, want > %d", len(preview.Intents), idx)
			}
			v := preview.Intents[idx]
			if c.wantReason == "" {
				if v.Status != VerdictOK {
					t.Errorf("verdict = %s/%s/%s, want OK", v.Status, v.Reason, v.Message)
				}
				return
			}
			if v.Status != VerdictRefused || v.Reason != c.wantReason {
				t.Errorf("verdict = %s/%s, want REFUSED/%s", v.Status, v.Reason, c.wantReason)
			}
			if !preview.Blocked {
				t.Errorf("preview with a refusal must be Blocked")
			}
		})
	}
}

// TestPreviewApplyAdminPathLost:唯一管理路径的地址全被移走 = 整批拒绝
// (票面验收:配置变更不得锁死管理面);另一条路径存活时放行。
func TestPreviewApplyAdminPathLost(t *testing.T) {
	// eth0 是唯一的 UP 载体;移走它的全局地址后无人存活:
	// eth1 带全局地址但 operstate DOWN 不构成路径,回环永不构成路径。
	preview, err := PreviewApply(intentObs(), []Intent{
		{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"},
	})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if preview.Survives {
		t.Fatalf("eth0 是唯一 UP 载体,移除其唯一全局地址后不应存活(paths=%v)", preview.SurvivingPaths)
	}
	if !preview.Blocked || preview.Refusals == 0 {
		t.Errorf("admin-path loss must block the batch (refusals=%d)", preview.Refusals)
	}

	// 新地址先加到 eth0,再移除旧地址:路径存活,放行。
	preview, err = PreviewApply(intentObs(), []Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"},
		{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(swap): %v", err)
	}
	if preview.Blocked || !preview.Survives {
		t.Errorf("swap batch must survive (blocked=%v paths=%v)", preview.Blocked, preview.SurvivingPaths)
	}
}

// TestPreviewApplyEmptyBatch:空批是形状错误。
func TestPreviewApplyEmptyBatch(t *testing.T) {
	_, err := PreviewApply(intentObs(), nil)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
		t.Fatalf("err = %v, want %s", err, CodeIntentInvalid)
	}
}

// TestPlanDigestStability:决策锚对内容稳定、对差异敏感。
func TestPlanDigestStability(t *testing.T) {
	a := []Intent{{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"}}
	b := []Intent{{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"}}
	c := []Intent{{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.11/24"}}
	if PlanDigest(a) == "" || PlanDigest(a) != PlanDigest(b) {
		t.Error("identical intents must produce the same digest")
	}
	if PlanDigest(a) == PlanDigest(c) {
		t.Error("different intents must produce different digests")
	}
}

// fakeApplier 记录收到的计划。
type fakeApplier struct {
	got   ApplyPlan
	calls int
}

func (f *fakeApplier) Apply(_ context.Context, plan ApplyPlan) (ApplyReceipt, error) {
	f.calls++
	f.got = plan
	return ApplyReceipt{PlanDigest: plan.PlanDigest, AppliedAt: time.Now()}, nil
}

// TestApplyChangeFailClosed:确认门 → 预检 → 执行端口的次序与 fail-closed。
func TestApplyChangeFailClosed(t *testing.T) {
	obs := intentObs()
	good := []Intent{{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"}}
	lockout := []Intent{{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"}}

	// 确认门:未确认 428,applier 零调用。
	var ap fakeApplier
	_, _, err := ApplyChange(context.Background(), &ap, obs, good, false)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code.HTTPStatus() != 428 {
		t.Fatalf("unconfirmed apply = %v, want 428", err)
	}
	if ap.calls != 0 {
		t.Fatal("confirmation gate must run before any applier call")
	}

	// 预检拒绝:零执行。
	_, _, err = ApplyChange(context.Background(), &ap, obs, lockout, true)
	if !errors.As(err, &e) || e.Code != CodeApplyBlocked || e.Details["reason"] != ReasonAdminPathLost {
		t.Fatalf("lockout apply = %v, want %s/%s", err, CodeApplyBlocked, ReasonAdminPathLost)
	}
	if ap.calls != 0 {
		t.Fatal("blocked batch must never reach the applier")
	}

	// 形状拒绝:零执行。
	_, _, err = ApplyChange(context.Background(), &ap, obs, []Intent{{Kind: "nope"}}, true)
	if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
		t.Fatalf("shape-invalid apply = %v, want %s", err, CodeIntentInvalid)
	}
	if ap.calls != 0 {
		t.Fatal("invalid batch must never reach the applier")
	}

	// Applier 缺席:typed NOT_IMPLEMENTED(VM 腿未落地),预检已过。
	_, preview, err := ApplyChange(context.Background(), nil, obs, good, true)
	if !errors.As(err, &e) || e.Code != errs.CodeNotImplemented || e.Details["reason"] != ReasonApplyLegPending {
		t.Fatalf("nil applier = %v, want NOT_IMPLEMENTED/%s", err, ReasonApplyLegPending)
	}
	if !preview.Survives || preview.Blocked {
		t.Errorf("nil-applier refusal must carry the passed preview (survives=%v blocked=%v)", preview.Survives, preview.Blocked)
	}

	// 有实现:计划携带决策锚。
	receipt, _, err := ApplyChange(context.Background(), &ap, obs, good, true)
	if err != nil {
		t.Fatalf("ApplyChange(good): %v", err)
	}
	if ap.calls != 1 || receipt.PlanDigest == "" || receipt.PlanDigest != ap.got.PlanDigest {
		t.Errorf("applier calls=%d receipt digest=%q plan digest=%q", ap.calls, receipt.PlanDigest, ap.got.PlanDigest)
	}
}

// TestValidateIfNameRejectsShellSubstitution 钉 naslo-rwdz7:含 '$' 或
// 反引号的接口名在意图入口即拒——回退脚本以 %q 插值进 #!/bin/sh,sh 双
// 引号内 $(...)/反引号仍执行命令替换;此前防线后置在 helper 回退词表门。
func TestValidateIfNameRejectsShellSubstitution(t *testing.T) {
	for _, name := range []string{"eth0$CMD", "eth0`CMD`", "e$(id)0", "a`b`"} {
		if err := validateIfName(name, "ifname"); !errs.Is(err, CodeIntentInvalid) {
			t.Fatalf("ifname %q = %v, want INTENT_INVALID at the intent entry", name, err)
		}
	}
	for _, name := range []string{"eth0", "lan-1", "wan_2", "br0.lan"} {
		if err := validateIfName(name, "ifname"); err != nil {
			t.Fatalf("ifname %q = %v, want admitted", name, err)
		}
	}
}
