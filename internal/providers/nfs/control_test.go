package nfs

// 控制动词测试族(naslo-0t4.4):三态回执与语义裁决在 seam 注入层钉死,
// 真二进制的端到端腿在 vertical_test.go。姿势照 smb control_test.go:
// 生产 seam 换成脚本,回执合同逐臂断言。
//
// 钉住的裁决:
//   - HOST-006 同族:exportfs ACK 不是证据(serving 需要 LoadKnown);
//     装载确证失败时观察全正也不得 serving(内核表确定还是旧内容);
//   - SH-19:装载结局不明 → unknown,绝不重放(reload 腿只调用一次);
//   - 工具缺席 → spawn 之前 typed EXEC_CLASS_UNREGISTERED,零副作用。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func testSpec(t *testing.T) Spec {
	t.Helper()
	return Spec{
		FragmentPath: filepath.Join(t.TempDir(), "naslo.exports"),
		Address:      "127.0.0.1",
	}
}

// scriptedRun records every leg and answers from a script (per-class).
type scriptedRun struct {
	mu     sync.Mutex
	calls  []string
	argsOf map[string][]string
	// answers: class → outcome; a nil entry means a clean exit 0.
	answers map[string]func() (executil.Result, error)
}

func newScriptedRun() *scriptedRun {
	return &scriptedRun{argsOf: map[string][]string{}, answers: map[string]func() (executil.Result, error){}}
}

func (s *scriptedRun) run(ctx context.Context, class string, args, env []string) (executil.Result, error) {
	s.mu.Lock()
	s.calls = append(s.calls, class)
	s.argsOf[class] = args
	answer := s.answers[class]
	s.mu.Unlock()
	if answer == nil {
		return executil.Result{ExitCode: 0}, nil
	}
	return answer()
}

func (s *scriptedRun) count(class string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if c == class {
			n++
		}
	}
	return n
}

func exitCode(code int, stderr string) func() (executil.Result, error) {
	return func() (executil.Result, error) {
		return executil.Result{ExitCode: code, Stderr: []byte(stderr)}, nil
	}
}

func typedKill(code errs.Code) func() (executil.Result, error) {
	return func() (executil.Result, error) {
		return executil.Result{}, errs.E(code, "killed before any exit status was observable")
	}
}

// scriptedObserve answers the observation seam.
type scriptedObserve struct {
	mu    sync.Mutex
	calls int
	obs   Observation
	err   error
}

func (s *scriptedObserve) observe(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.obs, s.err
}

func (s *scriptedObserve) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func availableObs() Observation {
	return Observation{Availability: "Available"}
}

func newTestControl(run *scriptedRun, obs *scriptedObserve) *Control {
	// classRegistered 默认恒真(naslo-6tbiy):scripted run 本就不执行任何
	// 工具,注册面在测试世界里是一切在场;原值查询全局 executil 注册表
	// (LookPath 结果),exportfs 缺席的宿主(GitHub runner/最小容器)上
	// 全族 Apply 测试的前提塌成 EXEC_CLASS_UNREGISTERED。缺席腿
	// (TestApplyClassAbsentRefused)显式覆写恒假,不受本默认影响。
	return &Control{
		run:             run.run,
		observe:         obs.observe,
		classRegistered: func(class string) bool { return true },
		readFile:        os.ReadFile,
		writeFile:       writeFileAtomic,
	}
}

func TestSpecValidate(t *testing.T) {
	if err := (Spec{}).Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty spec = %v, want SCHEMA_INVALID", err)
	}
	if err := (Spec{FragmentPath: "rel/path", Address: "127.0.0.1"}).Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative fragment path = %v, want SCHEMA_INVALID", err)
	}
	if err := (Spec{FragmentPath: "/tmp/x.exports", Address: "bad;addr"}).Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad address = %v, want SCHEMA_INVALID", err)
	}
	if err := testSpec(t).Validate(); err != nil {
		t.Fatalf("valid spec = %v", err)
	}
}

// TestApplyClassAbsentRefusedBeforeAnyEffect:工具缺席 → typed
// EXEC_CLASS_UNREGISTERED,读回缝零调用(零副作用,spawn 之前)。
func TestApplyClassAbsentRefusedBeforeAnyEffect(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)
	c.classRegistered = func(class string) bool { return false }

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("apply = %v, want EXEC_CLASS_UNREGISTERED", err)
	}
	if receipt.State != "" {
		t.Fatalf("a refused apply records no state: %+v", receipt)
	}
	if run.count(ClassExportfsReload) != 0 || obs.count() != 0 {
		t.Fatal("a refused apply must have zero effect legs")
	}
	if _, statErr := os.Stat(spec.FragmentPath); !os.IsNotExist(statErr) {
		t.Fatal("a refused apply must not touch the fragment file")
	}
}

// TestApplyFullPipelineServing:渲染→备份(无,首落盘)→原子写→读回
// digest 全等→ACK→观察全正 → serving + LoadKnown。
func TestApplyFullPipelineServing(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	obs := &scriptedObserve{obs: availableObs()}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateServing || !receipt.LoadKnown {
		t.Fatalf("receipt = %+v, want serving with LoadKnown", receipt)
	}
	if got, _ := os.ReadFile(spec.FragmentPath); digestOf(string(got)) != mustDigest(t, goldenInput()) {
		t.Fatal("the fragment file must carry the rendered generation")
	}
	// 备份:首落盘没有备份对象。
	if _, statErr := os.Stat(spec.FragmentPath + ".bak"); !os.IsNotExist(statErr) {
		t.Fatal("a first-write apply must not create a backup")
	}
}

// TestApplyReloadDefiniteFailureProvablyDead:exportfs 确证失败(非零
// 退出)→ provably-dead + typed Err,观察仍然执行(诊断素材)。
func TestApplyReloadDefiniteFailureProvablyDead(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	run.answers[ClassExportfsReload] = exitCode(1, "exportfs: could not open /var/lib/nfs/.etab.lock for locking: errno 13 (Permission denied)")
	obs := &scriptedObserve{obs: availableObs()}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v, want provably-dead", receipt)
	}
	if receipt.Err == nil || !strings.Contains(receipt.Err.Error(), "exited 1") {
		t.Fatalf("receipt.Err = %v, want the observed exportfs failure", receipt.Err)
	}
	// 观察全正也不得 serving:装载确定未发生。
	if receipt.LoadKnown != true {
		t.Fatal("a definite failure is a known outcome (LoadKnown=true)")
	}
	if obs.count() != 1 {
		t.Fatal("the post-reload observation must still run for the diagnosis")
	}
}

// TestApplyReloadUncertainNoReplay:被杀(EXEC_UNCERTAIN,效果发出型)→
// unknown;reload 腿只跑一次(绝不重放),观察照做。
func TestApplyReloadUncertainNoReplay(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	run.answers[ClassExportfsReload] = typedKill(executil.CodeUncertain)
	obs := &scriptedObserve{obs: availableObs()}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateUnknown {
		t.Fatalf("receipt = %+v, want unknown", receipt)
	}
	if receipt.Err != nil {
		t.Fatalf("an unobservable leg sets no Err: %v", receipt.Err)
	}
	if n := run.count(ClassExportfsReload); n != 1 {
		t.Fatalf("reload ran %d times, want exactly 1 (SH-19: never replay)", n)
	}
	if !strings.Contains(receipt.Detail, "never replay") {
		t.Fatalf("detail must carry the no-replay contract: %q", receipt.Detail)
	}
}

// TestApplyObservationUnavailableFoldsDead:ACK + 观察确证负 →
// provably-dead(观察驱动,无 Err——成因在 Observation 逐轴里)。
func TestApplyObservationUnavailableFoldsDead(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	obs := &scriptedObserve{obs: Observation{Availability: "Unavailable"}}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead || receipt.Err != nil {
		t.Fatalf("receipt = %+v, want provably-dead without Err", receipt)
	}
}

// TestApplyUnknownObservationKeepsUnknown:ACK 但观察 Unknown → unknown
// (ACK 不是 serving 证据)。
func TestApplyUnknownObservationKeepsUnknown(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	obs := &scriptedObserve{obs: Observation{Availability: "Unknown"}}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateUnknown {
		t.Fatalf("receipt = %+v, want unknown (ACK alone never serves)", receipt)
	}
}

// TestApplyUnreadableCurrentFailsClosed:现状读不出 → typed 拒绝,零写。
func TestApplyUnreadableCurrentFailsClosed(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)
	c.readFile = func(path string) ([]byte, error) {
		return nil, errs.E(errs.CodeInternal, "unreadable for test")
	}

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("apply = %v, want typed INTERNAL", err)
	}
	if !strings.Contains(receipt.Detail, "nothing was written") {
		t.Fatalf("detail = %q, want the fail-closed contract", receipt.Detail)
	}
	if run.count(ClassExportfsReload) != 0 {
		t.Fatal("no reload may be attempted from an unreadable current state")
	}
}

// TestApplyReadbackMismatchRefusesReload:写后读回 digest 不复现 → 拒绝
// 装载(未核实的片段绝不送进 exportfs),typed INTERNAL + 零 reload。
func TestApplyReadbackMismatchRefusesReload(t *testing.T) {
	spec := testSpec(t)
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)
	calls := 0
	c.readFile = func(path string) ([]byte, error) {
		calls++
		switch calls {
		case 1:
			return nil, os.ErrNotExist // 基线重验:首落盘,无现状
		case 2:
			return nil, os.ErrNotExist // 备份后再核对:仍不在场
		default:
			return []byte("tampered between write and read-back\n"), nil // 读回复核
		}
	}

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("apply = %v, want typed INTERNAL", err)
	}
	if !strings.Contains(receipt.Detail, "reload was not attempted") {
		t.Fatalf("detail = %q, want the refuse-reload contract", receipt.Detail)
	}
	if run.count(ClassExportfsReload) != 0 {
		t.Fatal("an unverified fragment must never reach exportfs")
	}
}

// TestApplyBacksUpCurrentBytes:已有现状 → 备份文件逐字节等于旧内容。
func TestApplyBacksUpCurrentBytes(t *testing.T) {
	spec := testSpec(t)
	old := "# host-owned prior content\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	obs := &scriptedObserve{obs: availableObs()}
	c := newTestControl(run, obs)

	if _, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old)); err != nil {
		t.Fatalf("apply: %v", err)
	}
	bak, err := os.ReadFile(spec.FragmentPath + ".bak")
	if err != nil || string(bak) != old {
		t.Fatalf("backup = %q/%v, want the exact prior bytes", bak, err)
	}
}

// --- §4.3 失败恢复(naslo-i2w 横切验收钉测)--------------------------------

// TestApplyBaselineConflictRefusesStaleSubmission:基线重验(§4.3「重验
// 版本」,smb 同款)——当前字节 digest ≠ 申报基线 = 外部漂移,typed
// RESOURCE_VERSION_CONFLICT,零触碰(不备份、不写、不装载)。
func TestApplyBaselineConflictRefusesStaleSubmission(t *testing.T) {
	spec := testSpec(t)
	external := "# externally edited while we were away\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(external), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf("# stale baseline\n"))
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("apply = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if receipt.State != "" {
		t.Fatalf("a refused apply records no state: %+v", receipt)
	}
	if got, _ := os.ReadFile(spec.FragmentPath); string(got) != external {
		t.Fatal("the refused apply must leave the drifted fragment untouched")
	}
	if _, statErr := os.Stat(spec.FragmentPath + ".bak"); !os.IsNotExist(statErr) {
		t.Fatal("a refused apply must not create a backup")
	}
	if run.count(ClassExportfsReload) != 0 || obs.count() != 0 {
		t.Fatal("a refused apply must have zero effect legs")
	}
}

// TestApplyExternalWriteDuringBackupPrepRefused(naslo-mpfl):基线核对后、
// 写入前(备份工件落定瞬间)外部字节落盘 → 备份落定后的基线再核对腿必须
// typed RESOURCE_VERSION_CONFLICT,绝不静默覆盖外部写入(s3gateway 手法
// naslo-1toy 补齐;nfs 与 smb 同款:基线检查与备份共用同一次 readFile,
// 检查后到 writeFile 无再核对)。
func TestApplyExternalWriteDuringBackupPrepRefused(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	foreign := "# an external editor landed during the backup window\n"
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)
	atomicWrite := c.writeFile
	c.writeFile = func(path string, data []byte) error {
		if err := atomicWrite(path, data); err != nil {
			return err
		}
		if path == spec.FragmentPath+".bak" {
			// 备份工件落定的瞬间,外部编辑器写入管理片段——正好落在
			// 基线核对之后、本次写入之前的窗口里。
			return os.WriteFile(spec.FragmentPath, []byte(foreign), 0o600)
		}
		return nil
	}

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("apply = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	if receipt.State != "" {
		t.Fatalf("a refused apply records no state: %+v", receipt)
	}
	if got, rerr := os.ReadFile(spec.FragmentPath); rerr != nil || string(got) != foreign {
		t.Fatalf("the external write must survive verbatim: %q/%v", got, rerr)
	}
	if n := run.count(ClassExportfsReload); n != 0 || obs.count() != 0 {
		t.Fatalf("effect legs = reload %d / observe %d, want 0/0 — a refused apply is zero-effect", n, obs.count())
	}
}

// TestApplyFirstLandingRequiresAbsentFragment:申报空基线(首落盘)但片段
// 已在场 = 基线不符,typed 拒绝零触碰——不静默覆盖外部内容。
func TestApplyFirstLandingRequiresAbsentFragment(t *testing.T) {
	spec := testSpec(t)
	if err := os.WriteFile(spec.FragmentPath, []byte("# someone was here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)

	if _, err := c.Apply(context.Background(), spec, goldenInput(), ""); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("apply = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if run.count(ClassExportfsReload) != 0 {
		t.Fatal("a refused first landing must have zero effect legs")
	}
}

// TestApplyReloadDefiniteFailureRestoresPreviousConfig:装载确证失败 +
// 片段仍是本次写入 → §4.3 自动恢复备份,恢复后读回 = 旧配置逐字;
// 回执 provably-dead 携带装载失败与恢复事实。
func TestApplyReloadDefiniteFailureRestoresPreviousConfig(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	run.answers[ClassExportfsReload] = exitCode(1, "exportfs: could not open /var/lib/nfs/.etab.lock for locking: errno 13 (Permission denied)")
	obs := &scriptedObserve{obs: availableObs()}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v (%s), want provably-dead", receipt.State, receipt.Detail)
	}
	if receipt.Err == nil || !strings.Contains(receipt.Err.Error(), "exited 1") {
		t.Fatalf("receipt.Err = %v, want the observed exportfs failure", receipt.Err)
	}
	if !strings.Contains(receipt.Detail, "restored") {
		t.Fatalf("detail must carry the restore fact: %q", receipt.Detail)
	}
	// 读回 = 旧配置逐字(§4.3 恢复合同);备份保持旧字节。
	got, err := os.ReadFile(spec.FragmentPath)
	if err != nil || string(got) != old {
		t.Fatalf("fragment after restore = %q/%v, want the previous bytes verbatim", got, err)
	}
	if bak, berr := os.ReadFile(spec.FragmentPath + ".bak"); berr != nil || string(bak) != old {
		t.Fatalf("backup = %q/%v, want the previous bytes", bak, berr)
	}
}

// TestApplyReloadDefiniteFailureKeepsExternalDrift:装载确证失败,但裁决
// 读到的片段既非本次写入也非备份 = 窗口内外部落笔已确认 → 绝不自动覆盖,
// 保留实际状态;本次写入与实际观察两份 digest 在 Detail 可见(差异可见)。
func TestApplyReloadDefiniteFailureKeepsExternalDrift(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	art, err := Render(goldenInput())
	if err != nil {
		t.Fatal(err)
	}
	foreign := "# an external editor landed during the window\n"
	run := newScriptedRun()
	run.answers[ClassExportfsReload] = exitCode(1, "exportfs: boom")
	obs := &scriptedObserve{obs: availableObs()}
	c := newTestControl(run, obs)
	calls := 0
	c.readFile = func(path string) ([]byte, error) {
		calls++
		switch calls {
		case 1:
			return []byte(old), nil // 基线重验:旧配置
		case 2:
			return []byte(old), nil // 备份后再核对:仍等于基线
		case 3:
			return []byte(art.Body), nil // 读回复核:本次写入已落盘
		default:
			return []byte(foreign), nil // 恢复裁决:外部字节已落笔
		}
	}

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v, want provably-dead (the reload leg is a definite failure)", receipt)
	}
	if !strings.Contains(receipt.Detail, "kept-drift") || !strings.Contains(receipt.Detail, "no automatic overwrite") {
		t.Fatalf("detail must carry the keep-actual-state contract: %q", receipt.Detail)
	}
	if !strings.Contains(receipt.Detail, art.Digest) {
		t.Fatalf("detail must carry this submission's digest for the visible difference: %q", receipt.Detail)
	}
}

// TestApplyReloadUncertainNoRestore:装载结局不明(EXEC_UNCERTAIN)→
// unknown,且绝不恢复(§4.3:恢复只属于确证失败;未证结局先观察)——
// 即使备份在手,片段也保持本次写入的字节。
func TestApplyReloadUncertainNoRestore(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	run.answers[ClassExportfsReload] = typedKill(executil.CodeUncertain)
	obs := &scriptedObserve{obs: availableObs()}
	c := newTestControl(run, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateUnknown {
		t.Fatalf("receipt = %+v, want unknown", receipt)
	}
	if !strings.Contains(receipt.Detail, "no restore is attempted on an unproven outcome") {
		t.Fatalf("detail must carry the no-restore-on-unknown contract: %q", receipt.Detail)
	}
	art, _ := Render(goldenInput())
	got, rerr := os.ReadFile(spec.FragmentPath)
	if rerr != nil || string(got) != art.Body {
		t.Fatal("an unproven reload outcome must not trigger a restore; the fragment keeps this attempt's bytes")
	}
}

// TestApplyWriteFailureLandedBytesAreRestored:写入腿确证失败但裁决读到
// 本次写入的字节(rename 落地、收尾失败一类)→ 确认窗口内零外部落笔 →
// 自动恢复,读回 = 旧配置逐字;变更确证未生效 → provably-dead。
func TestApplyWriteFailureLandedBytesAreRestored(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	art, err := Render(goldenInput())
	if err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)
	writes := 0
	c.writeFile = func(path string, data []byte) error {
		if path != spec.FragmentPath {
			return nil // 备份腿(.bak)照常成功
		}
		writes++
		if writes == 1 {
			return errs.E(errs.CodeInternal, "simulated post-rename failure")
		}
		return nil // 恢复腿
	}
	reads := 0
	c.readFile = func(path string) ([]byte, error) {
		reads++
		switch reads {
		case 1:
			return []byte(old), nil // 基线重验
		case 2:
			return []byte(old), nil // 备份后再核对:仍等于基线
		case 3:
			return []byte(art.Body), nil // 恢复裁决:本次写入的字节仍在
		default:
			return []byte(old), nil // 恢复读回:旧配置逐字
		}
	}

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "write of") {
		t.Fatalf("apply = %v, want the typed write failure", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("state = %q (%s), want provably-dead (the change provably never took effect)", receipt.State, receipt.Detail)
	}
	if !strings.Contains(receipt.Detail, "restored") {
		t.Fatalf("detail must carry the restore fact: %q", receipt.Detail)
	}
	if n := run.count(ClassExportfsReload); n != 0 {
		t.Fatalf("reload legs = %d, want 0 (an unverified fragment never reaches exportfs)", n)
	}
}

// TestApplyWriteFailureNotLandedFoldsDead:写入腿失败且裁决读到旧字节 =
// 变更确证未落盘 → 无需恢复(实际状态已是旧配置),provably-dead,
// 不产生恢复写。
func TestApplyWriteFailureNotLandedFoldsDead(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	obs := &scriptedObserve{}
	c := newTestControl(run, obs)
	c.writeFile = func(path string, data []byte) error {
		if path != spec.FragmentPath {
			return nil // 备份腿
		}
		return errs.E(errs.CodeInternal, "simulated write refusal")
	}
	reads := 0
	c.readFile = func(path string) ([]byte, error) {
		reads++
		if reads == 1 {
			return []byte(old), nil // 基线重验
		}
		return []byte(old), nil // 恢复裁决:旧字节仍在(写入未落地)
	}

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("apply = %v, want typed INTERNAL", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("state = %q (%s), want provably-dead", receipt.State, receipt.Detail)
	}
	if !strings.Contains(receipt.Detail, "the change provably never landed") {
		t.Fatalf("detail must carry the nothing-to-restore fact: %q", receipt.Detail)
	}
}

func mustDigest(t *testing.T, in RenderInput) string {
	t.Helper()
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	return art.Digest
}

// --- naslo-onth:装载确证失败臂的内核表语义(部分应用是常态) --------------
//
// 真实 exportfs -ra 逐条应用、坏条目报错继续、最终非零退出——非零 exit
// 不是零效果的证据(『exit 0/ACK 不是证据』的非零对偶)。实机钉死归 VM
// 腿(tests/vm/scenarios/nfsv4-vertical.sh 腿6);本节在 seam 层钉住恢复
// 臂对内核表的纪律:恢复字节落地后必须补偿装载,做不到补偿的结局一律把
// 内核表降格 unproven,Detail 永不做『内核表未被触碰』这类未验证声明。

// sequencedControl builds a control whose reload leg answers from a fixed
// call sequence (call 0 = the original reload; call 1+ = compensating legs).
// reloadCalls returns how many reload legs have spawned so far.
func sequencedControl(t *testing.T, reloads []func() (executil.Result, error), obs *scriptedObserve) (c *Control, reloadCalls func() int) {
	t.Helper()
	n := 0
	c = &Control{
		run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			if class != ClassExportfsReload {
				t.Fatalf("unexpected command class %q (only the reload leg spawns)", class)
			}
			i := n
			n++
			if i >= len(reloads) {
				t.Fatalf("reload leg ran %d times, more than the scripted sequence", i+1)
			}
			return reloads[i]()
		},
		observe:         obs.observe,
		classRegistered: func(class string) bool { return true },
		readFile:        os.ReadFile,
		writeFile:       writeFileAtomic,
	}
	return c, func() int { return n }
}

// badEntryFailure 是真实 exportfs 坏条目形态的钉形(VM 腿6 实机证据的
// seam 投影):非零退出 + stderr 指名坏条目路径,而序列中更早的条目已
// 被应用(部分应用是常态)。
func badEntryFailure() func() (executil.Result, error) {
	return func() (executil.Result, error) {
		return executil.Result{ExitCode: 1, Stderr: []byte("exportfs: /srv/bad/path does not exist")}, nil
	}
}

// TestApplyReloadFailureRestoreRunsCompensatingReload:装载确证失败(非零
// 退出,二进制运行过)+ 恢复裁决成立 → 恢复字节落地后必须对恢复字节执行
// 恰好一次补偿性 exportfs -ra;Detail 携带补偿装载事实,且不得再声明
// 『内核表未被本尝试触碰』(非零 exit 不是零效果的证据——该内核声明是
// 本票消灭的虚报)。
func TestApplyReloadFailureRestoreRunsCompensatingReload(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	acks := 0
	reloads := []func() (executil.Result, error){
		badEntryFailure(),
		func() (executil.Result, error) { acks++; return executil.Result{ExitCode: 0}, nil },
	}
	obs := &scriptedObserve{obs: availableObs()}
	c, reloadCalls := sequencedControl(t, reloads, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v, want provably-dead", receipt)
	}
	if receipt.Err == nil || !strings.Contains(receipt.Err.Error(), "exited 1") {
		t.Fatalf("receipt.Err = %v, want the observed exportfs failure", receipt.Err)
	}
	if reloadCalls() != 2 {
		t.Fatalf("reload legs = %d, want exactly 2 (the failed original + one compensating reload over the restored bytes)", reloadCalls())
	}
	if acks != 1 {
		t.Fatalf("compensating reload ACKs = %d, want 1", acks)
	}
	if !strings.Contains(receipt.Detail, "compensating exportfs -ra") {
		t.Fatalf("detail must carry the compensating-reload fact: %q", receipt.Detail)
	}
	if strings.Contains(receipt.Detail, "never touched") {
		t.Fatalf("detail must not claim unverified kernel facts (\"never touched\"): %q", receipt.Detail)
	}
	if got, rerr := os.ReadFile(spec.FragmentPath); rerr != nil || string(got) != old {
		t.Fatalf("fragment after restore = %q/%v, want the previous bytes verbatim", got, rerr)
	}
}

// TestApplyReloadFailureCompensatingReloadFailsKernelUnproven:补偿装载自身
// 确证失败 → 内核表状态 unproven(部分条目可能仍挂着),重观察、绝不再次
// 重试(补偿装载恰好一次)。
func TestApplyReloadFailureCompensatingReloadFailsKernelUnproven(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	reloads := []func() (executil.Result, error){
		badEntryFailure(),
		badEntryFailure(), // 补偿装载同样失败(环境性成因的常态)
	}
	obs := &scriptedObserve{obs: availableObs()}
	c, reloadCalls := sequencedControl(t, reloads, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v, want provably-dead", receipt)
	}
	if reloadCalls() != 2 {
		t.Fatalf("reload legs = %d, want exactly 2 (the failed original + exactly one compensating attempt, never a third)", reloadCalls())
	}
	if !strings.Contains(receipt.Detail, "unproven") || !strings.Contains(receipt.Detail, "re-observe") {
		t.Fatalf("detail must downgrade the kernel table to unproven and require re-observation: %q", receipt.Detail)
	}
	if !strings.Contains(receipt.Detail, "never replay") {
		t.Fatalf("detail must carry the never-replay contract for the failed compensating leg: %q", receipt.Detail)
	}
}

// TestApplyReloadFailureFirstLandingKernelUnproven:首落盘(无备份)且装载
// 确证失败 → 失败代际留在盘上供检查,内核表状态 unproven(非零退出不证
// 明零效果),不跑补偿装载(没有可证的恢复字节可和解)。
func TestApplyReloadFailureFirstLandingKernelUnproven(t *testing.T) {
	spec := testSpec(t)
	reloads := []func() (executil.Result, error){badEntryFailure()}
	obs := &scriptedObserve{obs: availableObs()}
	c, reloadCalls := sequencedControl(t, reloads, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v, want provably-dead", receipt)
	}
	if reloadCalls() != 1 {
		t.Fatalf("reload legs = %d, want 1 (no compensating reload without verified restored bytes)", reloadCalls())
	}
	if !strings.Contains(receipt.Detail, "unproven") {
		t.Fatalf("detail must mark the kernel table unproven (a non-zero exit does not prove zero effect): %q", receipt.Detail)
	}
}

// TestApplyReloadPreSpawnRefusalNoCompensatingReload:pre-spawn typed 拒绝
// (EXEC_START_FAILED——二进制从未执行)→ 内核表未被本尝试触碰是可证事实
// (不是虚报),文件恢复即完全和解,不跑补偿装载。
func TestApplyReloadPreSpawnRefusalNoCompensatingReload(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.FragmentPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	reloads := []func() (executil.Result, error){
		func() (executil.Result, error) {
			return executil.Result{}, errs.E(executil.CodeStartFailed,
				"executil: class nfs.exportfs.reload: subprocess invocation failed: no such file")
		},
	}
	obs := &scriptedObserve{obs: availableObs()}
	c, reloadCalls := sequencedControl(t, reloads, obs)

	receipt, err := c.Apply(context.Background(), spec, goldenInput(), digestOf(old))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v, want provably-dead", receipt)
	}
	if reloadCalls() != 1 {
		t.Fatalf("reload legs = %d, want 1 (the binary never ran; a file restore fully reconciles, no compensating reload)", reloadCalls())
	}
	if !strings.Contains(receipt.Detail, "never ran") {
		t.Fatalf("detail must state the pre-spawn shape (the binary never ran): %q", receipt.Detail)
	}
	if got, rerr := os.ReadFile(spec.FragmentPath); rerr != nil || string(got) != old {
		t.Fatalf("fragment after restore = %q/%v, want the previous bytes verbatim", got, rerr)
	}
}
