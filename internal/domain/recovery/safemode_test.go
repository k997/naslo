package recovery

// safemode_test.go — 安全模式三腿钉测(architecture.md §13 :514 逐字):
//
//	「安全模式禁止 NAS 管理的第三方应用自动启动,并可明确停止有权管理
//	 的实例;External App 自主启动不能假装已被禁用。」
//
//   - 腿一(禁自启):Generic(NAS 管理的第三方应用)在进入时经缝停止,
//     AutostartPrevented=true,模式持久化(marker 在,重启后仍是活动);
//   - 腿二(可停止):有权管理的实例(Active 非 Official)被逐一停止,
//     结局诚实三态(stopped/failed/uncertain/withheld);
//   - 腿三(诚实呈现):ExternalCompose 的事实永远 AutonomousStartRemains
//     =true、AutostartPrevented=false(naslo-q8s4p 重裁:未接管只能
//     withheld/历史 failed 词形;已接管可被停,但停的是实例、不是自启
//     能力);缝谎报即域层 typed 拒绝,绝不出「假装已禁用」的回执。
//
// 进入/退出纪律钉测:进入显式(-confirm)、退出显式(-confirm)、永不
// 自动退出;替库进行中(commit marker 在场)typed RECOVERY_REQUIRED 拒绝。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// fakeQuiescer 是 AppQuiescer 的脚本化替身:返回预置事实或错误,并计数
// 调用(拒绝路径的「缝一次都没被碰」断言用)。
type fakeQuiescer struct {
	facts []SafeModeAppFact
	err   error
	calls int
}

func (f *fakeQuiescer) QuiesceSafeMode(_ context.Context) ([]SafeModeAppFact, error) {
	f.calls++
	return f.facts, f.err
}

// mixedFacts 是覆盖三类词汇的预置事实:Generic 已停+禁自启、External
// 已接管实例被停(停下的是实例,自主自启仍在,不冒充禁用)、Official
// withheld。
func mixedFacts() []SafeModeAppFact {
	return []SafeModeAppFact{
		{UID: "app-generic", Name: "plex-ish", Kind: "Generic",
			Outcome: AppStopStopped, Stopped: true, AutostartPrevented: true},
		{UID: "app-external", Name: "user-compose", Kind: "ExternalCompose",
			Outcome: AppStopStopped, Stopped: true, TakenOver: true,
			AutostartPrevented: false, AutonomousStartRemains: true},
		{UID: "app-official", Name: "official-one", Kind: "Official",
			Outcome: AppStopWithheld,
			Detail:  "official integrated app lifecycle is owned by its dedicated integration code"},
	}
}

// TestEnterSafeModeThreeLegs 钉三条逐字要求的域内形状:进入成功后
// marker 在场、事实逐腿如实、写后必观察(重读=回执)。
func TestEnterSafeModeThreeLegs(t *testing.T) {
	dir := t.TempDir()
	q := &fakeQuiescer{facts: mixedFacts()}

	st, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{
		Confirm: true, Reason: "maintenance", Apps: q,
	})
	if err != nil {
		t.Fatalf("EnterSafeMode: %v", err)
	}
	if q.calls != 1 {
		t.Fatalf("quiescer calls = %d, want 1", q.calls)
	}

	// 写后必观察:磁盘重读与回执一致。
	disk, err := LoadSafeMode(dir)
	if err != nil {
		t.Fatalf("LoadSafeMode: %v", err)
	}
	if disk == nil {
		t.Fatal("safe mode marker absent after enter")
	}
	if !jsonxSameTime(disk.EnteredAt, st.EnteredAt) {
		t.Fatalf("enteredAt mismatch: disk=%s receipt=%s", disk.EnteredAt, st.EnteredAt)
	}

	// 腿一:NAS 管理的第三方应用自启被禁,且模式已持久化(重启后重读
	// 仍是活动——LoadSafeMode 是唯一的读面,没有内存态)。
	g := st.Apps[0]
	if g.Kind != "Generic" || !g.AutostartPrevented || !g.Stopped {
		t.Fatalf("generic fact = %+v, want stopped+autostartPrevented", g)
	}
	if disk == nil || len(disk.Apps) != 3 {
		t.Fatalf("persisted apps = %+v, want 3 facts", disk)
	}
	// 腿三(naslo-q8s4p 两类分别钉):已接管 External 被停,自主启动不被
	// 假装禁用;未接管实例只能 withheld。
	e := st.Apps[1]
	if e.Kind != "ExternalCompose" {
		t.Fatalf("fact kind = %s, want ExternalCompose", e.Kind)
	}
	if !e.TakenOver {
		t.Fatalf("external fact = %+v, want the takeover fact carried", e)
	}
	if e.AutostartPrevented || !e.AutonomousStartRemains {
		t.Fatalf("external fact = %+v, want autonomous start honestly presented as NOT disabled", e)
	}
	// Official:诚实 withheld,不冒充停止。
	o := st.Apps[2]
	if o.Outcome != AppStopWithheld || o.Stopped {
		t.Fatalf("official fact = %+v, want withheld and not pretended stopped", o)
	}
}

// TestEnterSafeModeConvergesRerun 进入是幂等收敛:重跑(已有 marker)
// 保留最初 enteredAt、重驱缝、更新事实——中断的进入由重跑收敛。
func TestEnterSafeModeConvergesRerun(t *testing.T) {
	dir := t.TempDir()
	q1 := &fakeQuiescer{facts: mixedFacts()}
	first, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Confirm: true, Apps: q1})
	if err != nil {
		t.Fatalf("first enter: %v", err)
	}

	q2 := &fakeQuiescer{facts: mixedFacts()}
	second, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Confirm: true, Apps: q2})
	if err != nil {
		t.Fatalf("re-enter: %v", err)
	}
	if q2.calls != 1 {
		t.Fatalf("re-enter quiescer calls = %d, want 1 (quiesce is re-driven)", q2.calls)
	}
	if second.EnteredAt != first.EnteredAt {
		t.Fatalf("re-enter changed enteredAt: %s -> %s", first.EnteredAt, second.EnteredAt)
	}
}

// TestEnterSafeModeRefusals 拒绝阶梯:无确认、缝缺席、替库进行中、
// 缝硬失败——全部 typed 拒绝且零写入(marker 不在场、缝未被调)。
func TestEnterSafeModeRefusals(t *testing.T) {
	t.Run("no confirm", func(t *testing.T) {
		dir := t.TempDir()
		q := &fakeQuiescer{facts: mixedFacts()}
		_, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Apps: q})
		if !errsIs(err, errs.CodePreconditionRequired) {
			t.Fatalf("err = %v, want typed PRECONDITION_REQUIRED", err)
		}
		if q.calls != 0 {
			t.Fatalf("quiescer calls = %d, want 0 (refusal touches nothing)", q.calls)
		}
		if m, _ := LoadSafeMode(dir); m != nil {
			t.Fatalf("marker written on refusal: %+v", m)
		}
	})

	t.Run("nil seam", func(t *testing.T) {
		dir := t.TempDir()
		_, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Confirm: true})
		if !errsIs(err, errs.CodeInternal) {
			t.Fatalf("err = %v, want typed INTERNAL (assembly must wire the seam, never silently degrade)", err)
		}
	})

	t.Run("pending restore", func(t *testing.T) {
		dir := t.TempDir()
		if err := writeCommitMarker(dir, CommitMarker{
			SchemaVersion: markerSchemaVersion, SnapshotDigest: "ab",
			CreatedAt: jsonx.FormatTime(time.Now()),
		}); err != nil {
			t.Fatalf("seed commit marker: %v", err)
		}
		q := &fakeQuiescer{facts: mixedFacts()}
		_, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Confirm: true, Apps: q})
		if !errsIs(err, sqlite.CodeRecoveryRequired) {
			t.Fatalf("err = %v, want typed RECOVERY_REQUIRED while a restore is pending", err)
		}
		if q.calls != 0 {
			t.Fatalf("quiescer calls = %d, want 0 (never touch apps mid-restore)", q.calls)
		}
	})

	t.Run("seam hard failure", func(t *testing.T) {
		dir := t.TempDir()
		q := &fakeQuiescer{err: errs.E(errs.CodeDependencyBlocked, "no container runtime is wired")}
		_, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Confirm: true, Apps: q})
		if !errsIs(err, errs.CodeDependencyBlocked) {
			t.Fatalf("err = %v, want the seam's typed refusal verbatim", err)
		}
		if m, _ := LoadSafeMode(dir); m != nil {
			t.Fatalf("marker written despite seam failure: %+v", m)
		}
	})
}

// TestSafeModeFactInvariants 域层不变量:缝的事实词形违规/谎报(External
// 声称自启被禁、Generic 声称停而未禁、Official 冒充其他结局)一律
// typed INTERNAL——架构第三腿(不能假装已禁用)在域内执法。
func TestSafeModeFactInvariants(t *testing.T) {
	cases := []struct {
		name  string
		facts []SafeModeAppFact
	}{
		{"external claims autostart disabled", []SafeModeAppFact{{
			UID: "app-e", Name: "x", Kind: "ExternalCompose", Outcome: AppStopStopped,
			Stopped: true, AutostartPrevented: true}},
		},
		{"external hides autonomy", []SafeModeAppFact{{
			UID: "app-e", Name: "x", Kind: "ExternalCompose", Outcome: AppStopStopped,
			Stopped: true, AutostartPrevented: false}},
		},
		{"un-taken-over external pretended stopped", []SafeModeAppFact{{
			UID: "app-e", Name: "x", Kind: "ExternalCompose", Outcome: AppStopStopped,
			Stopped: true, AutostartPrevented: false, AutonomousStartRemains: true}},
		},
		{"un-taken-over external pretended failed", []SafeModeAppFact{{
			UID: "app-e", Name: "x", Kind: "ExternalCompose", Outcome: AppStopUncertain,
			AutostartPrevented: false, AutonomousStartRemains: true}},
		},
		{"taken-over external withheld", []SafeModeAppFact{{
			UID: "app-e", Name: "x", Kind: "ExternalCompose", Outcome: AppStopWithheld,
			TakenOver: true, AutostartPrevented: false, AutonomousStartRemains: true}},
		},
		{"taken-over external claims autostart disabled", []SafeModeAppFact{{
			UID: "app-e", Name: "x", Kind: "ExternalCompose", Outcome: AppStopStopped,
			Stopped: true, TakenOver: true, AutostartPrevented: true,
			AutonomousStartRemains: true}},
		},
		{"generic stopped without autostart prevention", []SafeModeAppFact{{
			UID: "app-g", Name: "x", Kind: "Generic", Outcome: AppStopStopped,
			Stopped: true}},
		},
		{"outcome outside vocabulary", []SafeModeAppFact{{
			UID: "app-g", Name: "x", Kind: "Generic", Outcome: "meh"}},
		},
		{"kind outside vocabulary", []SafeModeAppFact{{
			UID: "app-x", Name: "x", Kind: "Alien", Outcome: AppStopStopped, Stopped: true,
			AutostartPrevented: true}},
		},
		{"official pretended stopped", []SafeModeAppFact{{
			UID: "app-o", Name: "x", Kind: "Official", Outcome: AppStopStopped, Stopped: true,
			AutostartPrevented: true}},
		},
		{"empty uid", []SafeModeAppFact{{
			UID: "", Name: "x", Kind: "Generic", Outcome: AppStopStopped, Stopped: true,
			AutostartPrevented: true}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			q := &fakeQuiescer{facts: tc.facts}
			_, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Confirm: true, Apps: q})
			if !errsIs(err, errs.CodeInternal) {
				t.Fatalf("err = %v, want typed INTERNAL for lying seam facts", err)
			}
			if m, _ := LoadSafeMode(dir); m != nil {
				t.Fatalf("marker written with lying facts: %+v", m)
			}
		})
	}
}

// TestExitSafeModeExplicit 退出显式:无确认拒绝;非活动拒绝;确认后
// marker 消失;退出绝不重启任何东西(缝不出现在出口)。
func TestExitSafeModeExplicit(t *testing.T) {
	dir := t.TempDir()
	q := &fakeQuiescer{facts: mixedFacts()}
	if _, err := EnterSafeMode(context.Background(), dir, SafeModeOptions{Confirm: true, Apps: q}); err != nil {
		t.Fatalf("enter: %v", err)
	}

	if _, err := ExitSafeMode(context.Background(), dir, SafeModeExitOptions{}); !errsIs(err, errs.CodePreconditionRequired) {
		t.Fatalf("exit without confirm = %v, want typed PRECONDITION_REQUIRED", err)
	}
	if m, _ := LoadSafeMode(dir); m == nil {
		t.Fatal("refused exit removed the marker")
	}

	if _, err := ExitSafeMode(context.Background(), t.TempDir(), SafeModeExitOptions{Confirm: true}); !errsIs(err, errs.CodeDependencyBlocked) {
		t.Fatalf("exit while inactive = %v, want typed refusal", err)
	}

	prev, err := ExitSafeMode(context.Background(), dir, SafeModeExitOptions{Confirm: true})
	if err != nil {
		t.Fatalf("exit: %v", err)
	}
	if len(prev.Apps) != 3 {
		t.Fatalf("previous state apps = %d, want 3", len(prev.Apps))
	}
	if m, _ := LoadSafeMode(dir); m != nil {
		t.Fatalf("marker survived exit: %+v", m)
	}
	if q.calls != 1 {
		t.Fatalf("quiescer calls = %d, want 1 (exit never touches apps)", q.calls)
	}
}

// TestSafeModeMarkerCorruptionRefuses marker 面的未知与库面的未知同权:
// 解不开/schema 不认识/时间戳坏 = typed RECOVERY_REQUIRED 拒绝,不猜。
func TestSafeModeMarkerCorruptionRefuses(t *testing.T) {
	t.Run("undecodable", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, filepath.FromSlash(SafeModeFileName))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSafeMode(dir); !errsIs(err, sqlite.CodeRecoveryRequired) {
			t.Fatalf("err = %v, want typed RECOVERY_REQUIRED", err)
		}
	})
	t.Run("unknown schema", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, filepath.FromSlash(SafeModeFileName))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"schemaVersion":99}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSafeMode(dir); !errsIs(err, sqlite.CodeRecoveryRequired) {
			t.Fatalf("err = %v, want typed RECOVERY_REQUIRED", err)
		}
	})
	t.Run("corrupt timestamp", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, filepath.FromSlash(SafeModeFileName))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"schemaVersion":1,"enteredAt":"not-a-time","updatedAt":"not-a-time","apps":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSafeMode(dir); !errsIs(err, sqlite.CodeRecoveryRequired) {
			t.Fatalf("err = %v, want typed RECOVERY_REQUIRED", err)
		}
	})
}

// TestSafeModeAbsentIsInactive 无 marker = 非活动(文档化初始态)。
func TestSafeModeAbsentIsInactive(t *testing.T) {
	m, err := LoadSafeMode(t.TempDir())
	if err != nil {
		t.Fatalf("LoadSafeMode: %v", err)
	}
	if m != nil {
		t.Fatalf("state = %+v, want nil (inactive)", m)
	}
}

func jsonxSameTime(a, b string) bool {
	ta, err := jsonx.ParseTime(a)
	if err != nil {
		return false
	}
	tb, err := jsonx.ParseTime(b)
	if err != nil {
		return false
	}
	return ta.Equal(tb)
}
