package smb

// 控制动词测试族(naslo-f7k.3):三态回执与语义裁决在 seam 注入层钉死,
// 真二进制的端到端腿在 vertical_test.go。对照 container/receipt.go 的
// matrix 测试姿势:生产 seam 换成脚本,回执合同逐臂断言。
//
// 钉住的裁决:
//   - HOST-006 双向:ACK 不是证据(serving 需要 ReloadKnown);reload 确证
//     失败时观察全正也不得 serving(内存确定还是旧配置);
//   - SH-19:reload 结局不明 → unknown,绝不重放(reload 腿只调用一次);
//   - HOST-010:start/stop 完成证明=端口重观察,exit 0 不是;
//   - 工具缺席 → spawn 之前 typed EXEC_CLASS_UNREGISTERED,零副作用。

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

func testSpec(t *testing.T) Spec {
	t.Helper()
	return Spec{
		Address:    "127.0.0.1",
		Port:       14455,
		ConfigPath: filepath.Join(t.TempDir(), "nas-managed.conf"),
		LogBase:    filepath.Join(t.TempDir(), "log"),
	}
}

// scriptedRun records every leg and answers from a script (per-class).
type scriptedRun struct {
	mu     sync.Mutex
	calls  []string
	argsOf map[string][]string
	// answers: class → outcome; a nil *scriptedExit means a clean exit 0.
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

func (s *scriptedRun) capturedArgs(class string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.argsOf[class]
}

func exitCode(code int, stderr string) func() (executil.Result, error) {
	return func() (executil.Result, error) {
		return executil.Result{ExitCode: code, Stderr: []byte(stderr)}, nil
	}
}

func typedKill(code errs.Code) func() (executil.Result, error) {
	return func() (executil.Result, error) {
		return executil.Result{}, errs.E(code, "scripted kill", "code", string(code))
	}
}

// positiveObservation is the all-positive three-chain evidence.
func positiveObservation() Observation {
	return Observation{
		Network:      L1Result{Outcome: NetworkReachable},
		Config:       L2Result{Outcome: ConfigParsable},
		Rendered:     L3Result{Outcome: RenderedMatch},
		Availability: storage.AvailabilityAvailable,
	}
}

func observationWith(avail string) Observation {
	obs := positiveObservation()
	obs.Availability = avail
	switch avail {
	case storage.AvailabilityUnavailable:
		obs.Rendered = L3Result{Outcome: RenderedDrift, Diagnosis: "scripted drift"}
	case storage.AvailabilityUnknown:
		obs.Config = L2Result{Outcome: ConfigUnknown}
	}
	return obs
}

// newScriptedControl wires a Control with a scripted reload leg and a
// scripted observation; the file IO stays real (the pipeline's read-back and
// backup are the discipline under test). The authorization face is wired and
// granted for the canonical input's instance uid (naslo-lim.2) — dedicated
// refusal tests below construct their own controls. The runtime-verification
// legs (naslo-qq3k) default to scripted positives: this file's existing
// matrix pins the ACK×observation settlement axes; each negative arm of the
// protocol/access axes gets its own dedicated nail (seam overrides).
func newScriptedControl(run *scriptedRun, obs func(ctx context.Context, spec Spec, in RenderInput) (Observation, error)) *Control {
	c := &Control{
		run:             run.run,
		observeLoaded:   obs,
		classRegistered: func(class string) bool { return true },
		readFile:        os.ReadFile,
		writeFile:       writeFileAtomic,
		negotiate: func(ctx context.Context, address string, port int) (ProtocolResult, error) {
			return ProtocolResult{Outcome: ProtocolServed, Detail: "scripted negotiate"}, nil
		},
		probeShares: func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
			return AccessResult{Outcome: AccessVerified, Detail: "scripted access face"}
		},
		ProofWindow: 300 * time.Millisecond,
		DialTimeout: 300 * time.Millisecond,
		now:         time.Now,
	}
	return c
}

// --- Apply ----------------------------------------------------------------

// equalArgs compares two argv vectors element for element.
func equalArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestApplyServingRequiresAckAndPositiveEvidence(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})
	spec := testSpec(t)
	if err := os.WriteFile(spec.ConfigPath, []byte("previous bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	in := canonicalInput()
	receipt, err := c.Apply(context.Background(), spec, in, digestOf("previous bytes"), nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateServing {
		t.Fatalf("state = %q, want serving (%s)", receipt.State, receipt.Detail)
	}
	if !receipt.ReloadKnown {
		t.Fatal("serving requires a known reload leg")
	}
	if receipt.Err != nil {
		t.Fatalf("serving carries no error: %v", receipt.Err)
	}
	// 写后读回:磁盘上就是渲染产物。
	art, _ := Render(in)
	got, _ := os.ReadFile(spec.ConfigPath)
	if string(got) != art.Body {
		t.Fatal("the managed file must hold the rendered artifact bytes")
	}
	// 备份:先备份后写(§4.3)。
	bak, _ := os.ReadFile(spec.ConfigPath + ".bak")
	if string(bak) != "previous bytes" {
		t.Fatalf("backup = %q, want the previous bytes", bak)
	}
	// reload 腿的 argv 是 D-42 形态。
	if got := run.capturedArgs(ClassReload); !equalArgs(got, SmbcontrolReloadArgs(spec.ConfigPath)) {
		t.Fatalf("reload argv = %q, want the pinned builder shape", got)
	}
}

func TestApplyReloadUnobservableIsUnknownEvenWithPositiveObservation(t *testing.T) {
	run := newScriptedRun()
	run.answers[ClassReload] = typedKill(executil.CodeUncertain)
	observations := 0
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		observations++
		return positiveObservation(), nil // 观察全正也不得 serving
	})
	spec := testSpec(t)
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), "", nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateUnknown || receipt.Status != ApplyStatusVerificationIncomplete {
		t.Fatalf("state/status = %q/%q, want unknown/applied-verification-incomplete (the delivery is unproven — HOST-006)", receipt.State, receipt.Status)
	}
	if receipt.ReloadKnown {
		t.Fatal("an unobservable leg must not claim ReloadKnown")
	}
	if observations != 1 {
		t.Fatalf("observations = %d, want 1 (observe once, never replay)", observations)
	}
	// SH-19:reload 只发一次,绝不重放。
	if n := run.count(ClassReload); n != 1 {
		t.Fatalf("reload legs = %d, want exactly 1", n)
	}
}

func TestApplyReloadDefiniteFailureIsProvablyDeadDespitePositiveObservation(t *testing.T) {
	run := newScriptedRun()
	run.answers[ClassReload] = exitCode(1, "message delivery failed")
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})
	spec := testSpec(t)
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), "", nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead || receipt.Status != ApplyStatusServiceVerificationFailed {
		t.Fatalf("state/status = %q/%q, want provably-dead/applied-service-verification-failed (the reload provably did not deliver)", receipt.State, receipt.Status)
	}
	if receipt.Err == nil {
		t.Fatal("a definite reload failure carries its typed error")
	}
	if receipt.Observation.Availability != storage.AvailabilityAvailable {
		t.Fatal("the positive observation rides the receipt as diagnosis")
	}
}

func TestApplyNegativeObservationIsProvablyDead(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		obs := positiveObservation()
		obs.Network = L1Result{Outcome: NetworkUnreachable, Detail: "the service host is unreachable"}
		obs.Availability = storage.AvailabilityUnavailable
		return obs, nil
	})
	spec := testSpec(t)
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), "", nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead || receipt.Status != ApplyStatusServiceVerificationFailed {
		t.Fatalf("state/status = %q/%q, want provably-dead/applied-service-verification-failed", receipt.State, receipt.Status)
	}
	// 观察驱动的负证据不设 Err——逐轴成因在 Observation 里。
	if receipt.Err != nil {
		t.Fatalf("observation-driven negatives keep Err nil: %v", receipt.Err)
	}
}

func TestApplyInvalidConfigObservationSettlesApplyFailed(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return Observation{
			Config:       L2Result{Outcome: ConfigInvalid, Detail: "testparm rejected the applied config"},
			Availability: storage.AvailabilityUnavailable,
		}, nil
	})
	receipt, err := c.Apply(context.Background(), testSpec(t), canonicalInput(), "", nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead || receipt.Status != ApplyStatusFailed {
		t.Fatalf("state/status = %q/%q, want provably-dead/apply-failed", receipt.State, receipt.Status)
	}
	if receipt.Observation.Config.Detail != "testparm rejected the applied config" {
		t.Fatalf("config failure evidence was lost: %+v", receipt.Observation.Config)
	}
}

func TestApplyUnknownObservationIsUnknown(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return observationWith(storage.AvailabilityUnknown), nil
	})
	spec := testSpec(t)
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), "", nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateUnknown || receipt.Status != ApplyStatusVerificationIncomplete {
		t.Fatalf("state/status = %q/%q, want unknown/applied-verification-incomplete", receipt.State, receipt.Status)
	}
}

func TestApplyReadbackMismatchRefusesReload(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		t.Fatal("observation must not run when the read-back fails")
		return Observation{}, nil
	})
	// 读回复核被脚本破坏:基线与备份后再核对给出旧内容(窗口内零外部
	// 落笔),写后读回给出被调包的字节(§6:执行阶段重读的 digest 必须
	// 仍等于冻结决策的锚)。
	calls := 0
	spec := testSpec(t)
	c.readFile = func(path string) ([]byte, error) {
		calls++
		switch calls {
		case 1:
			return []byte("old"), nil // 基线重验
		case 2:
			return []byte("old"), nil // 备份后再核对:仍等于基线
		default:
			return []byte("tampered bytes"), nil // 读回复核:被调包
		}
	}
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf("old"), nil)
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want a typed read-back refusal", err)
	}
	if receipt.State != StateUnknown || receipt.Status != ApplyStatusFailed {
		t.Fatalf("state/status = %q/%q, want unknown/apply-failed", receipt.State, receipt.Status)
	}
	if n := run.count(ClassReload); n != 0 {
		t.Fatalf("reload legs = %d, want 0 — an unverified file is never reloaded", n)
	}
}

// TestApplyExternalWriteDuringBackupPrepRefused(naslo-mpfl):基线核对后、
// 写入前(备份工件落定瞬间)外部字节落盘 → 备份落定后的基线再核对腿必须
// typed RESOURCE_VERSION_CONFLICT,绝不静默覆盖外部写入(s3gateway 手法
// naslo-1toy 补齐;smb 基线检查与备份共用同一次 readFile,缺的正是这条
// post-backup re-verify 腿)。
func TestApplyExternalWriteDuringBackupPrepRefused(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	foreign := "# an external editor landed during the backup window\n"
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		t.Fatal("observation must not run when the post-backup re-verify refuses")
		return Observation{}, nil
	})
	atomicWrite := c.writeFile
	c.writeFile = func(path string, data []byte) error {
		if err := atomicWrite(path, data); err != nil {
			return err
		}
		if path == spec.ConfigPath+".bak" {
			// 备份工件落定的瞬间,外部编辑器写入管理文件——正好落在
			// 基线核对之后、本次写入之前的窗口里。
			return os.WriteFile(spec.ConfigPath, []byte(foreign), 0o600)
		}
		return nil
	}

	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf(old), nil)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("apply = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	if receipt.State != "" {
		t.Fatalf("a refused apply records no state: %+v", receipt)
	}
	if got, rerr := os.ReadFile(spec.ConfigPath); rerr != nil || string(got) != foreign {
		t.Fatalf("the external write must survive verbatim: %q/%v", got, rerr)
	}
	if n := run.count(ClassReload); n != 0 {
		t.Fatalf("reload legs = %d, want 0 — a refused apply never reaches the reload", n)
	}
}

// --- §4.3 失败恢复钉测(naslo-i2w 横切验收;nfs control_test.go 同款形状)----

// TestApplyReloadDefiniteFailureRestoresPreviousConfig:reload 确证失败 +
// 配置仍是本次写入 → §4.3 自动恢复备份,恢复后读回 = 旧配置逐字;回执
// provably-dead 携带 reload 失败与恢复事实。
func TestApplyReloadDefiniteFailureRestoresPreviousConfig(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	run.answers[ClassReload] = exitCode(1, "message delivery failed")
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})

	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf(old), nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v (%s), want provably-dead", receipt.State, receipt.Detail)
	}
	if receipt.Err == nil || !strings.Contains(receipt.Err.Error(), "exited 1") {
		t.Fatalf("receipt.Err = %v, want the observed reload failure", receipt.Err)
	}
	if !strings.Contains(receipt.Detail, "restored") {
		t.Fatalf("detail must carry the restore fact: %q", receipt.Detail)
	}
	// 读回 = 旧配置逐字(§4.3 恢复合同);备份保持旧字节。
	got, err := os.ReadFile(spec.ConfigPath)
	if err != nil || string(got) != old {
		t.Fatalf("config after restore = %q/%v, want the previous bytes verbatim", got, err)
	}
	if bak, berr := os.ReadFile(spec.ConfigPath + ".bak"); berr != nil || string(bak) != old {
		t.Fatalf("backup = %q/%v, want the previous bytes", bak, berr)
	}
}

// TestApplyReloadDefiniteFailureKeepsExternalDrift:reload 确证失败,但裁决
// 读到的配置既非本次写入也非备份 = 窗口内外部落笔已确认 → 绝不自动覆盖,
// 保留实际状态;本次写入与实际观察两份 digest 在 Detail 可见(差异可见)。
func TestApplyReloadDefiniteFailureKeepsExternalDrift(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	foreign := "# an external editor landed during the window\n"
	run := newScriptedRun()
	run.answers[ClassReload] = exitCode(1, "message delivery failed")
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})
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

	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf(old), nil)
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

// TestApplyReloadUncertainNoRestore:reload 结局不明(EXEC_UNCERTAIN)→
// unknown,且绝不恢复(§4.3:恢复只属于确证失败;未证结局先观察)——
// 即使备份在手,配置也保持本次写入的字节。
func TestApplyReloadUncertainNoRestore(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	run.answers[ClassReload] = typedKill(executil.CodeUncertain)
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})

	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf(old), nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateUnknown {
		t.Fatalf("receipt = %+v, want unknown", receipt)
	}
	if !strings.Contains(receipt.Detail, "no restore is attempted on an unproven outcome") {
		t.Fatalf("detail must carry the no-restore-on-unknown contract: %q", receipt.Detail)
	}
	art, _ := Render(canonicalInput())
	got, rerr := os.ReadFile(spec.ConfigPath)
	if rerr != nil || string(got) != art.Body {
		t.Fatal("an unproven reload outcome must not trigger a restore; the config keeps this attempt's bytes")
	}
}

// TestApplyWriteFailureLandedBytesAreRestored:写入腿确证失败但裁决读到
// 本次写入的字节(rename 落地、收尾失败一类)→ 确认窗口内零外部落笔 →
// 自动恢复,读回 = 旧配置逐字;变更确证未生效 → provably-dead,
// reload 从未尝试(未核实的配置绝不送进服务)。
func TestApplyWriteFailureLandedBytesAreRestored(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		t.Fatal("observation must not run when the write fails before the reload")
		return Observation{}, nil
	})
	writes := 0
	c.writeFile = func(path string, data []byte) error {
		if path != spec.ConfigPath {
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

	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf(old), nil)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "write of") {
		t.Fatalf("apply = %v, want the typed write failure", err)
	}
	if receipt.State != StateProvablyDead || receipt.Status != ApplyStatusFailed {
		t.Fatalf("state/status = %q/%q (%s), want provably-dead/apply-failed (the change provably never took effect)", receipt.State, receipt.Status, receipt.Detail)
	}
	if !strings.Contains(receipt.Detail, "restored") {
		t.Fatalf("detail must carry the restore fact: %q", receipt.Detail)
	}
	if n := run.count(ClassReload); n != 0 {
		t.Fatalf("reload legs = %d, want 0 (an unverified config never reaches smbcontrol)", n)
	}
}

// TestApplyWriteFailureNotLandedFoldsDead:写入腿失败且裁决读到旧字节 =
// 变更确证未落盘 → 无需恢复(实际状态已是旧配置),provably-dead,
// 不产生恢复写。
func TestApplyWriteFailureNotLandedFoldsDead(t *testing.T) {
	spec := testSpec(t)
	old := "# previous generation\n"
	if err := os.WriteFile(spec.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		t.Fatal("observation must not run when the write fails before the reload")
		return Observation{}, nil
	})
	c.writeFile = func(path string, data []byte) error {
		if path != spec.ConfigPath {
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

	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf(old), nil)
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

func TestApplyToolMissingIsTypedPrecheck(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		t.Fatal("no observation may run when the tool is absent")
		return Observation{}, nil
	})
	c.classRegistered = func(class string) bool { return false }
	spec := testSpec(t)
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), "", nil)
	if !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("err = %v, want EXEC_CLASS_UNREGISTERED", err)
	}
	if receipt.State != "" {
		t.Fatalf("a precheck refusal returns a zero receipt, got %+v", receipt)
	}
	if _, serr := os.Stat(spec.ConfigPath); !errors.Is(serr, os.ErrNotExist) {
		t.Fatal("the managed file must not be touched when the tool is absent")
	}
	if n := run.count(ClassReload); n != 0 {
		t.Fatal("no leg may run when the tool is absent")
	}
}

func TestApplyInputShapeRefusedBeforeAnyEffect(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		t.Fatal("no observation for malformed input")
		return Observation{}, nil
	})
	spec := testSpec(t)
	bad := canonicalInput()
	bad.Shares[0].Path = "not/absolute"
	if _, err := c.Apply(context.Background(), spec, bad, "", nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("err = %v, want SCHEMA_INVALID", err)
	}
	if _, serr := os.Stat(spec.ConfigPath); !errors.Is(serr, os.ErrNotExist) {
		t.Fatal("malformed input must leave zero file effects")
	}
	if n := run.count(ClassReload); n != 0 {
		t.Fatal("no reload for malformed input")
	}
}

// --- Apply 授权闸与基线重验(naslo-lim.2)----------------------------------

// TestApplyGrantScopeIsNotEnoughForOtherInstances:授权归属实例——另一
// 实例的 SharedConfig 授权不放行本实例的写。

// TestApplyExpectedDigestArms 基线重验四臂(§4.3「重验版本」):空基线
// 遇在场文件、陈旧基线遇漂移字节、基线相符照常、基线遇文件消失。
func TestApplyExpectedDigestArms(t *testing.T) {
	in := canonicalInput()
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("empty baseline over existing file refuses", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
			t.Fatal("no observation may run for a drifted baseline")
			return Observation{}, nil
		})
		spec := testSpec(t)
		if err := os.WriteFile(spec.ConfigPath, []byte("host edited this"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := c.Apply(context.Background(), spec, in, "", nil)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want typed RESOURCE_VERSION_CONFLICT (first-landing claim over an existing file is drift)", err)
		}
		got, _ := os.ReadFile(spec.ConfigPath)
		if string(got) != "host edited this" {
			t.Fatal("a baseline-refused apply must not touch the managed file")
		}
		if n := run.count(ClassReload); n != 0 {
			t.Fatal("no reload leg may run for a drifted baseline")
		}
	})
	t.Run("stale baseline refuses with observed digest", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
			t.Fatal("no observation may run for a drifted baseline")
			return Observation{}, nil
		})
		spec := testSpec(t)
		if err := os.WriteFile(spec.ConfigPath, []byte("host edited this"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := c.Apply(context.Background(), spec, in, art.Digest, nil)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
		}
		if !strings.Contains(err.Error(), digestOf("host edited this")) {
			t.Fatalf("the refusal must carry the observed digest for resubmission: %v", err)
		}
		got, _ := os.ReadFile(spec.ConfigPath)
		if string(got) != "host edited this" {
			t.Fatal("a stale-baseline apply must not silently overwrite external drift")
		}
	})
	t.Run("matching baseline proceeds", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
			return positiveObservation(), nil
		})
		spec := testSpec(t)
		if err := os.WriteFile(spec.ConfigPath, []byte(art.Body), 0o644); err != nil {
			t.Fatal(err)
		}
		receipt, err := c.Apply(context.Background(), spec, in, art.Digest, nil)
		if err != nil {
			t.Fatalf("apply with the current baseline: %v", err)
		}
		if receipt.State != StateServing {
			t.Fatalf("state = %q, want serving (%s)", receipt.State, receipt.Detail)
		}
	})
	t.Run("missing file with baseline refuses", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
			t.Fatal("no observation may run for a drifted baseline")
			return Observation{}, nil
		})
		spec := testSpec(t)
		if _, err := c.Apply(context.Background(), spec, in, art.Digest, nil); !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want RESOURCE_VERSION_CONFLICT (baseline claims a generation the disk no longer holds)", err)
		}
	})
}

// --- Start / Stop -----------------------------------------------------------

// listenLocally opens a real loopback listener; its port answers the port
// proof with serving. The closer runs at test cleanup.
func listenLocally(t *testing.T) Spec {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	port := l.Addr().(*net.TCPAddr).Port
	s := testSpec(t)
	s.Port = port
	return s
}

func TestStartExitZeroIsNotProof(t *testing.T) {
	t.Run("port-serves", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, nil)
		spec := listenLocally(t)
		receipt, err := c.Start(context.Background(), spec)
		if err != nil {
			t.Fatalf("start: %v", err)
		}
		if receipt.State != StateServing || receipt.Port.Outcome != PortServing {
			t.Fatalf("receipt = %+v, want serving via the port proof", receipt)
		}
	})
	t.Run("port-refused-after-window", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, nil)
		spec := testSpec(t) // no listener on this port
		receipt, err := c.Start(context.Background(), spec)
		if err != nil {
			t.Fatalf("start: %v", err)
		}
		if receipt.State != StateProvablyDead || receipt.Port.Outcome != PortRefused {
			t.Fatalf("receipt = %+v, want provably-dead after the proof window", receipt)
		}
		if receipt.Err == nil {
			t.Fatal("a start that provably failed carries its typed failure")
		}
	})
}

func TestStartUncertainAdjudicatedByReObservation(t *testing.T) {
	run := newScriptedRun()
	run.answers[ClassDaemon] = typedKill(executil.CodeUncertain)
	c := newScriptedControl(run, nil)
	spec := listenLocally(t)
	receipt, err := c.Start(context.Background(), spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	// EXEC_UNCERTAIN 由重观察解决:端口 serving → 停止态确证(观察裁决)。
	if receipt.State != StateServing {
		t.Fatalf("state = %q, want serving adjudicated by the port proof (%s)", receipt.State, receipt.Detail)
	}
	if n := run.count(ClassDaemon); n != 1 {
		t.Fatalf("daemon legs = %d, want 1 — an unobservable start is never re-sent", n)
	}
}

func TestStartUncertainUnknownWhenPortCannotDecide(t *testing.T) {
	run := newScriptedRun()
	run.answers[ClassDaemon] = typedKill(executil.CodeUncertain)
	c := newScriptedControl(run, nil)
	spec := testSpec(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 端口证明通道也被取消:unknown,不折算成负证据
	receipt, err := c.Start(ctx, spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if receipt.State != StateUnknown || receipt.Port.Outcome != PortUnknown {
		t.Fatalf("receipt = %+v, want unknown", receipt)
	}
}

func TestStartObservedNonZeroIsDefiniteFailure(t *testing.T) {
	run := newScriptedRun()
	run.answers[ClassDaemon] = exitCode(1, "bind failed: Address already in use")
	c := newScriptedControl(run, nil)
	receipt, err := c.Start(context.Background(), testSpec(t))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if receipt.State != StateProvablyDead || receipt.Err == nil {
		t.Fatalf("receipt = %+v, want provably-dead with a typed failure", receipt)
	}
	if !strings.Contains(receipt.Err.Error(), "bind failed") {
		t.Fatalf("the stderr excerpt must ride the failure: %v", receipt.Err)
	}
}

func TestStartRefusalIsProvablyDeadWithTypedError(t *testing.T) {
	run := newScriptedRun()
	run.answers[ClassDaemon] = typedKill(executil.CodeStartFailed)
	c := newScriptedControl(run, nil)
	receipt, err := c.Start(context.Background(), testSpec(t))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if receipt.State != StateProvablyDead || !errs.Is(receipt.Err, executil.CodeStartFailed) {
		t.Fatalf("receipt = %+v, want provably-dead carrying EXEC_START_FAILED", receipt)
	}
}

func TestStartRequiresLogBaseAndRegisteredClass(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, nil)
	spec := testSpec(t)
	spec.LogBase = ""
	if _, err := c.Start(context.Background(), spec); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("err = %v, want SCHEMA_INVALID (the host daemon form pins its log base)", err)
	}
	c.classRegistered = func(class string) bool { return false }
	spec2 := testSpec(t)
	if _, err := c.Start(context.Background(), spec2); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("err = %v, want EXEC_CLASS_UNREGISTERED", err)
	}
	if n := run.count(ClassDaemon); n != 0 {
		t.Fatal("no daemon leg on a refusal")
	}
}

func TestStopProvenByPortRefusal(t *testing.T) {
	t.Run("ack-then-refused", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, nil)
		spec := testSpec(t) // nothing listens: refused on the first probe
		receipt, err := c.Stop(context.Background(), spec)
		if err != nil {
			t.Fatalf("stop: %v", err)
		}
		if receipt.State != StateProvablyDead || receipt.Port.Outcome != PortRefused || receipt.Err != nil {
			t.Fatalf("receipt = %+v, want provably-dead as the stop's success", receipt)
		}
	})
	t.Run("ack-but-still-serving", func(t *testing.T) {
		run := newScriptedRun()
		c := newScriptedControl(run, nil)
		spec := listenLocally(t)
		receipt, err := c.Stop(context.Background(), spec)
		if err != nil {
			t.Fatalf("stop: %v", err)
		}
		// HOST-010 钉死:ACK 之后端口仍 serving = 确证未停(Err),绝不
		// 把 exit 0 当成功。
		if receipt.State != StateServing || receipt.Port.Outcome != PortServing || receipt.Err == nil {
			t.Fatalf("receipt = %+v, want serving with a typed failure", receipt)
		}
	})
}

func TestStopUncertainResolvedByRefusedPort(t *testing.T) {
	run := newScriptedRun()
	run.answers[ClassShutdown] = typedKill(executil.CodeUncertain)
	c := newScriptedControl(run, nil)
	spec := testSpec(t)
	receipt, err := c.Stop(context.Background(), spec)
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	// 交付结局不可证,端口 refused → UNCERTAIN 由观察解决(停成)。
	if receipt.State != StateProvablyDead || receipt.Err != nil {
		t.Fatalf("receipt = %+v, want provably-dead with no error", receipt)
	}
	if n := run.count(ClassShutdown); n != 1 {
		t.Fatalf("shutdown legs = %d, want 1 — an unobservable stop is never re-sent", n)
	}
}

func TestStopDeliveryRefusedAdjudicatedByPort(t *testing.T) {
	t.Run("goal-state-holds", func(t *testing.T) {
		run := newScriptedRun()
		run.answers[ClassShutdown] = exitCode(1, "Can't find pid for destination 'smbd'")
		c := newScriptedControl(run, nil)
		spec := testSpec(t)
		receipt, err := c.Stop(context.Background(), spec)
		if err != nil {
			t.Fatalf("stop: %v", err)
		}
		if receipt.State != StateProvablyDead || receipt.Err != nil {
			t.Fatalf("receipt = %+v, want provably-dead (the goal state holds)", receipt)
		}
		if !strings.Contains(receipt.Detail, "goal state holds") {
			t.Fatalf("the receipt must not credit this verb for the goal: %q", receipt.Detail)
		}
	})
	t.Run("still-serving", func(t *testing.T) {
		run := newScriptedRun()
		run.answers[ClassShutdown] = exitCode(1, "delivery failed")
		c := newScriptedControl(run, nil)
		spec := listenLocally(t)
		receipt, err := c.Stop(context.Background(), spec)
		if err != nil {
			t.Fatalf("stop: %v", err)
		}
		if receipt.State != StateServing || receipt.Err == nil {
			t.Fatalf("receipt = %+v, want serving with a typed failure", receipt)
		}
	})
}

// TestProbePortClassifiesRefusedNotUnknown:端口证明的三态——RST 是正面负
// 证据(refused),超时/取消是 unknown,绝不把不可达折算成"没监听"。
func TestProbePortClassifiesRefusedNotUnknown(t *testing.T) {
	c := newScriptedControl(newScriptedRun(), nil)
	spec := listenLocally(t)
	if got := c.probePort(context.Background(), spec); got.Outcome != PortServing {
		t.Fatalf("live listener: %+v, want serving", got)
	}
	// 立即关闭的监听者:RST → refused。
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	closed := testSpec(t)
	closed.Port = port
	if got := c.probePort(context.Background(), closed); got.Outcome != PortRefused {
		t.Fatalf("closed port: %+v, want refused", got)
	}
	// 取消的上下文:unknown。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := c.probePort(ctx, spec); got.Outcome != PortUnknown {
		t.Fatalf("cancelled dial: %+v, want unknown", got)
	}
}

// TestSpecValidate pins the spec shape refusals.
func TestSpecValidate(t *testing.T) {
	good := testSpec(t)
	if err := good.Validate(); err != nil {
		t.Fatalf("good spec: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*Spec)
	}{
		{"bad address", func(s *Spec) { s.Address = "127.0.0.1 0.0.0.0" }},
		{"port zero", func(s *Spec) { s.Port = 0 }},
		{"port high", func(s *Spec) { s.Port = 65536 }},
		{"relative config", func(s *Spec) { s.ConfigPath = "etc/smb.conf" }},
		{"flag config", func(s *Spec) { s.ConfigPath = "-x" }},
	}
	for _, tc := range cases {
		s := good
		tc.mut(&s)
		if err := s.Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
}
