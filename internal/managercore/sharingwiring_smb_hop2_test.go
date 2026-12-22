package managercore

// sharingwiring_smb_hop2_test.go — naslo-66xcy 修前红钉测:SMB 收敛腿二跳
// Apply 跳过 DB 基线漂移门。窗口:首跳 Apply 确证落库基线(R1)→ 单元收
// 敛腿拉起服务 → 二跳。修复前二跳 expected=currentManagedDigest() 重新读
// 盘——窗口内外部改写 smb.conf 的字节被当作 Apply 的 expected 喂回去,
// Provider 的基线重验(observed==expected)同义反复恒过:漂移字节被静默
// 覆盖、DB 基线被推进,typed VERSION_CONFLICT 永不浮出(§4.3 反面)。
//
// 确定性:全链除文件系统外全部脚本化——
//   - ctl 的 reload 腿换脚本成功(其余类照 production helper 路由;parse
//     腿经替身 caller 如实 refused → L2 未知 → 三态结算非 serving,正好
//     走二跳收敛路径);
//   - unitRunning 收敛腿经装配缝(ctl/caller 同族字段缝)注入确定性替
//     身:应答「单元被拉起」前注入外部文件改写——这正是「首跳基线落库
//     后、单元收敛腿前」的窗口时序,零睡眠,零宿主单元依赖。
// 修前红:Reconcile 对窗口内漂移静默覆盖、零 typed 冲突(钉测红);
// 修后:二跳 expected=首跳已落库基线,Apply 基线重验 typed
// VERSION_CONFLICT 拒,文件字节保持漂移不被覆盖(写后必观察)。

import (
	"context"
	"os"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/smb"
	"naslo/internal/sqlite"
)

// scriptedReloadRun 脚本化 reload 腿:exit 0 ACK(必要非充分);其余类
// 一律 typed 拒绝(本钉测不依赖任何真实二进制)。
func scriptedReloadRun(_ context.Context, class string, _, _ []string) (executil.Result, error) {
	if class == smb.ClassReload {
		return executil.Result{ExitCode: 0}, nil
	}
	return executil.Result{}, errs.E(executil.CodeClassUnregistered,
		"hop2 pin: exec class "+class+" is scripted out")
}

// TestManagerSMBHop2RefusesExternalDriftAfterBaselinePersistence 二跳基线
// 门钉测:窗口内漂移必须 typed VERSION_CONFLICT 拒,文件字节保持漂移、
// DB 基线不被推进。
func TestManagerSMBHop2RefusesExternalDriftAfterBaselinePersistence(t *testing.T) {
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()

	// 前提自检(naslo-6tbiy):ctl 的工具缺席预检查的是全局注册表(生产
	// 缝),脚本 reload 腿只有预检放行后才可达——注册面由 TestMain 的假工
	// 具补位(toolpresence_test.go);缺席时预检先于脚本缝拒绝,钉测的
	// VERSION_CONFLICT 语义会被 EXEC_CLASS_UNREGISTERED 冒名顶替,显式红。
	if _, ok := executil.Lookup(smb.ClassReload); !ok {
		t.Fatalf("premise: smb.control.reload must be registered in the test world (TestMain fake-tool backfill); the class-absence preflight would refuse before the scripted run seam")
	}

	// 授权行事实(与既有竖切同源;渲染输入从 Core 事实派生)。
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()

	spec := w.smb.spec
	const driftContent = "# external edit landed inside the convergence window\n"

	// 单元收敛腿替身:应答「单元被拉起」前,把受管片段改写成漂移字节
	// (真实 os.WriteFile,与 Naslo 写路径无关——这就是窗口内的外部编辑)。
	w.smb.unitRunning = func(context.Context) (bool, error) {
		if err := os.WriteFile(spec.ConfigPath, []byte(driftContent), 0o640); err != nil {
			return false, err
		}
		return true, nil
	}
	// ctl 效果替身:reload 腿 ACK;写/解析腿走既有 helper 投影(解析腿对
	// 替身如实 refused → L2 未知 → 非 serving 三态,恰好进入单元收敛)。
	w.smb.ctl = smb.NewControlWithEffects(
		scriptedReloadRun,
		smbHelperConfigWrite(w.smb.caller, spec, stubPathAuthority()),
		smbHelperParseConfig(w.smb.caller, spec))

	in := mustSMARenderInput(t, w, ctx)

	_, err := w.smb.Reconcile(ctx, in)

	// typed 冲突必须浮出(修前红:窗口内漂移被静默覆盖,err=nil)。
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("hop-2 apply after an in-window external edit: err = %v, want typed VERSION_CONFLICT (the convergence leg must not silently overwrite external drift)",
			err)
	}

	// 写后必观察:漂移字节仍在盘上(二跳拒绝对外无写入;首跳落的是渲染
	// 字节,漂移发生在其后——文件此刻必须仍是漂移字节)。
	raw, rerr := os.ReadFile(spec.ConfigPath)
	if rerr != nil {
		t.Fatalf("read back the managed fragment: %v", rerr)
	}
	if string(raw) != driftContent {
		t.Fatalf("external drift was overwritten by the convergence leg: file = %q, want the drift bytes preserved", raw)
	}

	// DB 基线不被推进:仍是首跳落库的渲染摘要(非漂移代际)。
	artifact, rerr := smb.Render(in)
	if rerr != nil {
		t.Fatalf("render for the baseline comparison: %v", rerr)
	}
	baseline, ok, berr := w.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigSMB, spec.ConfigPath)
	if berr != nil || !ok {
		t.Fatalf("managed baseline readback: ok=%v err=%v, want the hop-1 persisted baseline", ok, berr)
	}
	if baseline != artifact.Digest {
		t.Fatalf("baseline = %q, want the hop-1 rendered digest %q (the drift generation must not become the baseline)",
			baseline, artifact.Digest)
	}
}
