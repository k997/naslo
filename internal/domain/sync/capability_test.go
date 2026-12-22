package sync

// 能力门控钉测(naslo-dpt.7;§8.2「没有可靠枚举/条件写等必要能力的
// 端点明确限制相应模式」)。三组钉:
//
//  1. 模式禁用矩阵(纯函数):每个能力缺失轴 → 对应模式禁用 + typed
//     禁用词;删除轴的不对称(MIRROR_MIRROR 禁、仅更新照常)钉死。
//  2. 运行预检(引擎):能力缺失的轮次在扫描之前 BLOCKED——零扫描、
//     零写入,绝不降级硬跑(工程纪律 7)。
//  3. 探针三态:ErrCapabilityUnsupported 是确定性裁决
//     (ENDPOINT_CAPABILITY_UNSUPPORTED);其余探针错误是瞬态不可达
//     (ENDPOINT_UNAVAILABLE)——探针失败 ≠ 能力缺失。

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"naslo/internal/errs"
)

// --- 1. 模式禁用矩阵(纯函数;能力 → 模式禁用对照) -------------------

func TestCapabilityMatrixFullCapabilitiesEnablesAllModes(t *testing.T) {
	gates := CapabilityModeMatrix(FullCapabilities(), FullCapabilities())
	if len(gates) != 3 {
		t.Fatalf("matrix must cover all three modes, got %d", len(gates))
	}
	for _, g := range gates {
		if !g.Enabled || g.Reason != "" {
			t.Fatalf("mode %q must be enabled with full capabilities, got %+v", g.Mode, g)
		}
	}
}

func TestCapabilityMatrixEnumerationMissingDisablesEveryMode(t *testing.T) {
	// 源侧枚举缺失:枚举不完整连比较都推不出,一切模式禁用。
	src := EndpointCapabilities{FencedWrite: true, ContentIdentity: true, ConditionalDeletion: true}
	gates := CapabilityModeMatrix(src, FullCapabilities())
	for _, g := range gates {
		if g.Enabled || g.Reason != BlockedCapabilityEnumeration {
			t.Fatalf("mode %q must be disabled by ENUMERATION_UNSUPPORTED, got %+v", g.Mode, g)
		}
	}
	// 目的侧枚举缺失同面(双侧都要完整枚举)。
	gates = CapabilityModeMatrix(FullCapabilities(), EndpointCapabilities{FencedWrite: true, ContentIdentity: true, ConditionalDeletion: true})
	for _, g := range gates {
		if g.Enabled || g.Reason != BlockedCapabilityEnumeration {
			t.Fatalf("mode %q must be disabled by destination enum hole, got %+v", g.Mode, g)
		}
	}
}

func TestCapabilityMatrixFencedWriteMissingDisablesEveryMode(t *testing.T) {
	// 目的端无条件写:每个模式的传播面(最简也是 CREATE)都需要围栏,
	// 无围栏的写是盲写——全部禁用,不存在「能写一半」的模式。
	dst := EndpointCapabilities{Enumeration: true, ContentIdentity: true, ConditionalDeletion: true}
	gates := CapabilityModeMatrix(FullCapabilities(), dst)
	for _, g := range gates {
		if g.Enabled || g.Reason != BlockedCapabilityConditionalWrite {
			t.Fatalf("mode %q must be disabled by CONDITIONAL_WRITE_UNSUPPORTED, got %+v", g.Mode, g)
		}
	}
}

func TestCapabilityMatrixContentIdentityMissingDisablesEveryMode(t *testing.T) {
	// 判变依据缺失(无内容摘要、无后端可靠版本):§8.2 判变规则无依据,
	// 一切模式禁用。
	src := EndpointCapabilities{Enumeration: true, FencedWrite: true, ConditionalDeletion: true}
	gates := CapabilityModeMatrix(src, FullCapabilities())
	for _, g := range gates {
		if g.Enabled || g.Reason != BlockedCapabilityContentIdentity {
			t.Fatalf("mode %q must be disabled by CONTENT_IDENTITY_UNSUPPORTED, got %+v", g.Mode, g)
		}
	}
}

func TestCapabilityMatrixDeletionMissingDisablesOnlyMirrorMirror(t *testing.T) {
	// 矩阵的不对称项(§8.2「仅更新」与「镜像含删除」是两个模式):
	// 条件删除缺失只禁 MIRROR_MIRROR——仅更新模式的传播面不碰删除。
	dst := EndpointCapabilities{Enumeration: true, FencedWrite: true, ContentIdentity: true}
	gates := CapabilityModeMatrix(FullCapabilities(), dst)
	byMode := map[string]ModeGate{}
	for _, g := range gates {
		byMode[g.Mode] = g
	}
	for _, mode := range []string{"", ModeMirrorUpdate} {
		g := byMode[mode]
		if !g.Enabled || g.Reason != "" {
			t.Fatalf("mode %q must stay enabled without conditional deletion, got %+v", mode, g)
		}
	}
	g := byMode[ModeMirrorMirror]
	if g.Enabled || g.Reason != BlockedDeletionUnsupported {
		t.Fatalf("MIRROR_MIRROR must be disabled by DELETION_UNSUPPORTED, got %+v", g)
	}
}

func TestCapabilityRefusalForIsDeterministicOnOrder(t *testing.T) {
	// 同一能力事实永远产出同一原因词(先源后目的、轴序固定):判定
	// 确定性是 typed 如实的下限,不是 UI 偏好。
	src := EndpointCapabilities{}
	dst := EndpointCapabilities{}
	if word := capabilityRefusalFor(ModeMirrorUpdate, src, dst); word != BlockedCapabilityEnumeration {
		t.Fatalf("source enumeration must be judged first, got %q", word)
	}
	src = EndpointCapabilities{Enumeration: true, ContentIdentity: true}
	dst = EndpointCapabilities{}
	if word := capabilityRefusalFor(ModeMirrorUpdate, src, dst); word != BlockedCapabilityEnumeration {
		t.Fatalf("destination enumeration must precede fenced write, got %q", word)
	}
	dst = EndpointCapabilities{Enumeration: true, ContentIdentity: true}
	if word := capabilityRefusalFor(ModeMirrorUpdate, src, dst); word != BlockedCapabilityConditionalWrite {
		t.Fatalf("destination fenced write must be the remaining refusal, got %q", word)
	}
}

// --- 2. 运行预检(引擎):能力缺失 → 扫描之前 BLOCKED -------------------

// assertCapabilityBlocked 断言一轮被能力预检 BLOCK 的 run:typed 词正确、
// 零扫描(端点树未被触碰)、零写(绝不降级硬跑)、零 item 判定。
func (f *engineFixture) assertCapabilityBlocked(jobUID, wantWord string) RunResult {
	f.t.Helper()
	res, err := passTransient(f.t, "RunSync(capability)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), jobUID)
	})
	if err != nil {
		f.t.Fatalf("RunSync: %v", err)
	}
	if res.State != RunBlocked || res.BlockedReason != wantWord {
		f.t.Fatalf("run must be BLOCKED(%s), got state=%s reason=%q", wantWord, res.State, res.BlockedReason)
	}
	if len(f.ft.scans) != 0 {
		f.t.Fatalf("capability-blocked run must not scan; scanned %v", f.ft.scans)
	}
	if f.writesTotal() != 0 {
		f.t.Fatalf("capability-blocked run must not write; writes=%d", f.writesTotal())
	}
	if res.Coverage.SourceItems != 0 || res.Coverage.Created != 0 || res.Coverage.Updated != 0 {
		f.t.Fatalf("capability-blocked run must not judge items: %+v", res.Coverage)
	}
	return res
}

func TestRunPreflightBlocksWhenDestinationLacksFencedWrite(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.caps = map[string]EndpointCapabilities{
		// 目的端枚举/判变在、条件写不在(如缺围栏扩展的对象端点)。
		"fs-dst": {Enumeration: true, ContentIdentity: true},
	}
	job := f.createJob("nofence", "docs", "docs")
	f.assertCapabilityBlocked(job, BlockedCapabilityConditionalWrite)
	// 探针确在预检中被调用(双侧),且身份探测照常先行。
	if len(f.ft.probeCalls) != 2 {
		f.t.Fatalf("preflight must probe both endpoints, got %v", f.ft.probeCalls)
	}
}

func TestRunPreflightBlocksWhenSourceLacksContentIdentity(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.caps = map[string]EndpointCapabilities{
		// 源侧判变依据缺失:比较推不出判定,模式禁用。
		"fs-src": {Enumeration: true, FencedWrite: true},
	}
	job := f.createJob("noident", "docs", "docs")
	f.assertCapabilityBlocked(job, BlockedCapabilityContentIdentity)
}

func TestRunPreflightMirrorMirrorNeedsConditionalDeletion(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.caps = map[string]EndpointCapabilities{
		// 目的端传播能力全在、条件删除不在:仅更新可跑,镜像含删除禁用。
		"fs-dst": {Enumeration: true, FencedWrite: true, ContentIdentity: true},
	}
	job := f.createMirrorJob("nodelete", "docs", "docs", ModeMirrorMirror)
	f.assertCapabilityBlocked(job, BlockedDeletionUnsupported)

	// 同一端点事实下镜像仅更新照常可跑(矩阵不对称项的运行面钉)。
	f2 := newEngineFixture(t)
	f2.ft.caps = f.ft.caps
	job2 := f2.createMirrorJob("update-only", "docs", "docs", ModeMirrorUpdate)
	f2.ft.src.put("a.txt", "hello")
	res := f2.run(job2)
	if res.State != RunCompleted {
		f.t.Fatalf("MIRROR_UPDATE must run against deletion-less endpoint, got %s", res.State)
	}
}

func TestRunPreflightCapabilityProbeUnsupportedIsDeterministicVerdict(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.probeErr["fs-dst"] = fmt.Errorf("subsystem negotiation: %w", ErrCapabilityUnsupported)
	job := f.createJob("unsup", "docs", "docs")
	f.assertCapabilityBlocked(job, BlockedCapabilityEndpointUnsupported)
}

func TestRunPreflightProbeFailureIsNotACapabilityVerdict(t *testing.T) {
	f := newEngineFixture(t)
	// 探针失败(网络/超时/凭据)= 瞬态不可达,没有能力裁决——绝不把
	// 「现在连不上」记成「端点没有能力」。
	f.ft.probeErr["fs-src"] = errors.New("dial timeout")
	job := f.createJob("unreach", "docs", "docs")
	f.assertCapabilityBlocked(job, BlockedEndpointUnavailable)

	// 端点恢复(探针注入清空)后同一任务照常可跑:不可达裁决不粘住任务。
	f.ft.probeErr["fs-src"] = nil
	f.ft.src.put("a.txt", "hello")
	if res := f.run(job); res.State != RunCompleted {
		f.t.Fatalf("recovered endpoint must run, got %s (%s)", res.State, res.BlockedReason)
	}
}

func TestRunWithoutProberSkipsPreflight(t *testing.T) {
	// 未实现 CapabilityProber 的 transport(本地适配器形状——端口契约
	// 结构性含全部能力)跳过预检:现有行为不变。仅委托 SyncTransport
	// 接口的 wrapper 结构性没有探针方法,类型断言必然失败。
	f := newEngineFixture(t)
	transport := proberlessTransport{SyncTransport: f.ft}
	job := f.createJob("noprober", "docs", "docs")
	f.ft.src.put("a.txt", "hello")
	res, err := passTransient(f.t, "RunSync(no-prober)", func() (RunResult, error) {
		return NewEngine(EngineDeps{DB: f.db, Transport: transport}).
			RunSync(context.Background(), job)
	})
	if err != nil {
		f.t.Fatalf("RunSync: %v", err)
	}
	if res.State != RunCompleted {
		f.t.Fatalf("transport without prober must run unchanged, got %s (%s)", res.State, res.BlockedReason)
	}
	if len(f.ft.probeCalls) != 0 {
		f.t.Fatalf("preflight must be skipped without the prober port; probed %v", f.ft.probeCalls)
	}
}

// proberlessTransport 是「本地适配器」形状的测试替身:只实现
// SyncTransport,没有 CapabilityProber。
type proberlessTransport struct{ SyncTransport }

// --- 3. typed 词的 errs 接线 -------------------------------------------

func TestCapabilityUnsupportedCodeIsDeclared(t *testing.T) {
	var e *errs.Error
	if !errors.As(ErrCapabilityUnsupported, &e) || e.Code != CodeCapabilityUnsupported {
		t.Fatalf("sentinel must carry the declared code, got %v", ErrCapabilityUnsupported)
	}
}
