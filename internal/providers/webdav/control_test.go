package webdav

// 控制器测试族(naslo-0t4.4;形状照 smb control_test.go):三态回执、
// bind 失败的确证性、换代语义、SH-19(unknown 只重观察)、端口完成证明
// ——网络面全部打真实进程内监听器(127.0.0.1 临时端口),只有观察缝
// (Control.observe)按 smb 注入缝先例脚本化。

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// freePort 返回一个此刻空闲的端口(分配即释放;bind 竞态由各测试的
// 重试循环吸收)。
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func tempMountDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// probeUser/probePassword 是控制面测试的通用主体(bindServing 装配:每个
// mount 挂它的 RW 授权行——L2 探测凭据合同,见 ProbeCredential)。
const (
	probeUser     = "probe"
	probePassword = "probe-控制面-口令"
)

// withFace 给每个 mount 挂 probe 主体的 RW 授权行(测试装配;L2 探测
// 以该主体穿越授权门)。
func withFace(mounts []MountSpec) []MountSpec {
	out := make([]MountSpec, len(mounts))
	for i, m := range mounts {
		m.Access = []PrincipalAccess{{Principal: probeUser, Access: rights.DisplayReadWrite}}
		out[i] = m
	}
	return out
}

// bindServing 在一个空闲端口上 Apply 真实 plan(bind 竞态重试),返回
// Control 与最终输入。
func bindServing(t *testing.T, mounts ...MountSpec) (*Control, RenderInput) {
	t.Helper()
	c := NewControl()
	c.Credentials = testCreds{probeUser: probePassword}
	c.Probe = ProbeCredential{Principal: probeUser, Password: probePassword}
	in := RenderInput{Endpoint: Endpoint{Address: "127.0.0.1", Port: freePort(t)}, Mounts: withFace(mounts)}
	for attempt := 0; attempt < 5; attempt++ {
		r, err := c.Apply(context.Background(), in)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if r.State == StateProvablyDead && r.Err != nil && isBindFailure(r.Err) {
			in.Endpoint.Port = freePort(t) // 端口被并发抢占:换一个再来
			continue
		}
		if r.State != StateServing {
			t.Fatalf("receipt = %+v, want serving", r)
		}
		return c, in
	}
	t.Fatal("no free port after 5 attempts")
	return nil, RenderInput{}
}

func isBindFailure(err error) bool {
	return err != nil && strings.Contains(err.Error(), "bind")
}

func TestApplyServingEndToEnd(t *testing.T) {
	c, in := bindServing(t,
		MountSpec{Name: "docs", Path: tempMountDir(t, "docs"), ReadOnly: true},
		MountSpec{Name: "影视库", Path: tempMountDir(t, "媒体库")},
	)
	// 独立重观察(写后必观察的观察腿):结果一致。
	obs, err := c.Observe(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Availability != storage.AvailabilityAvailable ||
		obs.Loaded.Outcome != GenerationLoaded || obs.Face.Outcome != FaceServed ||
		obs.Plan.Outcome != PlanMatch {
		t.Fatalf("re-observe = %+v, want the same positive chain", obs)
	}
}

func TestApplyInvalidInputTyped422(t *testing.T) {
	c := NewControl()
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: freePort(t)},
		Mounts:   []MountSpec{{Name: "a/b", Path: tempMountDir(t, "docs")}},
	}
	if _, err := c.Apply(context.Background(), in); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("apply with an illegal name = %v, want typed 422", err)
	}
	// 零触碰:无效输入不留下任何监听器。
	r, err := c.Stop(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateProvablyDead || r.Port.Outcome != "" {
		t.Fatalf("stop after a 422 = %+v, want the already-holds goal state with no port proof", r)
	}
}

func TestApplyBindConflictProvablyDead(t *testing.T) {
	// 占住端口:bind 失败是确证失败(不是 unknown)。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	c := NewControl()
	c.Credentials = testCreds{probeUser: probePassword}
	c.Probe = ProbeCredential{Principal: probeUser, Password: probePassword}
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: port},
		Mounts:   withFace([]MountSpec{{Name: "docs", Path: tempMountDir(t, "docs")}}),
	}
	r, aerr := c.Apply(context.Background(), in)
	if aerr != nil {
		t.Fatalf("bind conflict must be a receipt, not an input error: %v", aerr)
	}
	if r.State != StateProvablyDead || r.Err == nil || !isBindFailure(r.Err) {
		t.Fatalf("receipt = %+v, want provably-dead with the bind fact", r)
	}
	if r.Addr != "" {
		t.Fatalf("nothing bound; Addr = %q", r.Addr)
	}
	// 观察面:L1/L2 确证负;L3 无装载体(Unknown 轴优先折叠)。
	obs, oerr := c.Observe(context.Background(), in)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if obs.Loaded.Outcome != GenerationAbsent || obs.Face.Outcome != FaceNotServed {
		t.Fatalf("L1/L2 = %s/%s, want Absent/NotServed", obs.Loaded.Outcome, obs.Face.Outcome)
	}
	if obs.Availability != storage.AvailabilityUnknown {
		t.Fatalf("availability = %s, want Unknown (the L3 axis has no body to re-emit)", obs.Availability)
	}
}

func TestApplyGenerationSwap(t *testing.T) {
	c, in := bindServing(t, MountSpec{Name: "docs", Path: tempMountDir(t, "v1")})
	art1, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}

	// 换代:同端口、不同 mount 集(新 mount 集自带授权行)。
	in2 := in
	in2.Mounts = withFace([]MountSpec{{Name: "media", Path: tempMountDir(t, "v2")}})
	r, err := c.Apply(context.Background(), in2)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateServing {
		t.Fatalf("swap receipt = %+v, want serving", r)
	}
	if !strings.Contains(r.Detail, "previous generation was stopped") {
		t.Fatalf("swap receipt must carry the cost: %s", r.Detail)
	}
	art2, err := Render(in2)
	if err != nil {
		t.Fatal(err)
	}
	if art1.Digest == art2.Digest {
		t.Fatal("the two generations must differ")
	}
	// 面上跑的是新代:对新代全等,对旧代身份相悖。
	obs2, oerr := c.Observe(context.Background(), in2)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if obs2.Plan.Outcome != PlanMatch || obs2.Loaded.Outcome != GenerationLoaded {
		t.Fatalf("new-generation observe = %+v", obs2)
	}
	obs1, oerr := c.Observe(context.Background(), in)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if obs1.Loaded.Outcome != GenerationAbsent || obs1.Plan.Outcome != PlanDrift {
		t.Fatalf("old-generation observe = %+v, want Absent + Drift", obs1)
	}
}

func TestStopProvesByPortReobservation(t *testing.T) {
	c, in := bindServing(t, MountSpec{Name: "docs", Path: tempMountDir(t, "docs")})
	r, err := c.Stop(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Verb != "stop" || r.State != StateProvablyDead {
		t.Fatalf("stop receipt = %+v, want provably-dead (the goal state)", r)
	}
	if r.Port.Outcome != PortRefused {
		t.Fatalf("port proof = %+v, want refused (HOST-010: the enumeration is the proof)", r.Port)
	}
	if r.Err != nil {
		t.Fatalf("stop Err = %v, want nil", r.Err)
	}
	// 观察面同步落负(重观察入口)。
	obs, oerr := c.Observe(context.Background(), in)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if obs.Loaded.Outcome != GenerationAbsent || obs.Face.Outcome != FaceNotServed {
		t.Fatalf("L1/L2 = %s/%s, want Absent/NotServed", obs.Loaded.Outcome, obs.Face.Outcome)
	}
}

func TestStopWithoutLiveGeneration(t *testing.T) {
	c := NewControl()
	r, err := c.Stop(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateProvablyDead || r.Err != nil {
		t.Fatalf("stop receipt = %+v, want the goal state with no error", r)
	}
	if r.Port.Outcome != "" {
		t.Fatalf("no endpoint is known; port proof = %+v must be absent", r.Port)
	}
	// 幂等语义由调用方组合:第二次 Stop 同样成立。
	r2, err := c.Stop(context.Background())
	if err != nil || r2.State != StateProvablyDead {
		t.Fatalf("second stop = %+v, %v", r2, err)
	}
}

// TestApplyObservationUnknownStaysUnknown:观察面不可判定时,回执是
// unknown,绝不冒充 serving——SH-19 的消费端合同(观察不重放,只重
// 观察;重观察裁决后落 serving)。
func TestApplyObservationUnknownStaysUnknown(t *testing.T) {
	c := NewControl()
	c.Credentials = testCreds{probeUser: probePassword}
	c.Probe = ProbeCredential{Principal: probeUser, Password: probePassword}
	c.observe = func(ctx context.Context, in RenderInput) (Observation, error) {
		return Observation{Availability: storage.AvailabilityUnknown}, nil
	}
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: freePort(t)},
		Mounts:   withFace([]MountSpec{{Name: "docs", Path: tempMountDir(t, "docs")}}),
	}
	for attempt := 0; attempt < 5; attempt++ {
		r, err := c.Apply(context.Background(), in)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if r.State == StateProvablyDead && isBindFailure(r.Err) {
			in.Endpoint.Port = freePort(t)
			continue
		}
		if r.State != StateUnknown || !r.LoadKnown {
			t.Fatalf("receipt = %+v, want unknown with a known load leg", r)
		}
		if r.Addr == "" {
			t.Fatal("the listener is bound; the receipt must carry the address even when unknown")
		}
		break
	}
	// 重观察裁决(SH-19 的裁定者):恢复真实现 → serving 可证。
	c.observe = nil
	obs, err := c.Observe(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Availability != storage.AvailabilityAvailable {
		t.Fatalf("re-observation = %+v, want Available", obs)
	}
}

// TestApplyObservationChannelFailureStaysUnknown:观察通道 typed 失败 = 结局
// 未证,回执 unknown 且携带成因,不冒充 serving。
func TestApplyObservationChannelFailureStaysUnknown(t *testing.T) {
	c := NewControl()
	c.Credentials = testCreds{probeUser: probePassword}
	c.Probe = ProbeCredential{Principal: probeUser, Password: probePassword}
	c.observe = func(ctx context.Context, in RenderInput) (Observation, error) {
		return Observation{}, errs.E(errs.CodeInternal, "observation channel exploded")
	}
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: freePort(t)},
		Mounts:   withFace([]MountSpec{{Name: "docs", Path: tempMountDir(t, "docs")}}),
	}
	r, err := c.Apply(context.Background(), in)
	if err != nil {
		if isBindFailure(err) {
			t.Skip("port was grabbed concurrently; rerun")
		}
		t.Fatalf("apply: %v", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("receipt = %+v, want unknown when the observation channel fails", r)
	}
	if r.Err == nil {
		t.Fatal("the channel failure must be carried as the receipt's Err")
	}
	// 退场清理:监听面必须可停。
	if _, serr := c.Stop(context.Background()); serr != nil {
		t.Fatal(serr)
	}
}

// TestStopBoundedWindowProof: ProofWindow 的重观察循环真实运转——
// serve 循环退出 + 端口 refused 在一个窗口内裁决停成。
func TestStopBoundedWindowProof(t *testing.T) {
	c, _ := bindServing(t, MountSpec{Name: "docs", Path: tempMountDir(t, "docs")})
	c.ProofWindow = 2 * time.Second
	done := make(chan ControlReceipt, 1)
	go func() {
		r, err := c.Stop(context.Background())
		if err != nil {
			t.Error(err)
			return
		}
		done <- r
	}()
	select {
	case r := <-done:
		if r.State != StateProvablyDead || r.Port.Outcome != PortRefused {
			t.Fatalf("stop receipt = %+v, want the proven goal state", r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stop did not conclude within the proof budget")
	}
}

// TestCompileSeamIsHonored:compile 注入缝被 Apply 走(形状照 smb 的
// observeLoaded 缝;编译失败 typed 422 穿透)。
func TestCompileSeamIsHonored(t *testing.T) {
	c := NewControl()
	boom := errs.E(errs.CodeSchemaInvalid, "scripted compile refusal")
	c.compile = func(in RenderInput, creds CredentialFace) (*Server, error) { return nil, boom }
	in := RenderInput{Endpoint: Endpoint{Address: "127.0.0.1", Port: freePort(t)}}
	_, err := c.Apply(context.Background(), in)
	if !errs.Is(err, errs.CodeSchemaInvalid) || !strings.Contains(err.Error(), "scripted") {
		t.Fatalf("apply = %v, want the scripted typed refusal", err)
	}
}

// isTCPAlive reports whether a listener still accepts at the port.
func isTCPAlive(t *testing.T, port int) bool {
	t.Helper()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// TestApplyWithoutCredentialFaceIsTypedRefused(naslo-klu):plan 携带
// mount 而凭据缝未接线 = 编译期 typed 拒绝(原则 7:能力不完整就拒绝;
// fail-closed),宿主零触碰。
func TestApplyWithoutCredentialFaceIsTypedRefused(t *testing.T) {
	c := NewControl()
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: freePort(t)},
		Mounts:   withFace([]MountSpec{{Name: "docs", Path: tempMountDir(t, "docs")}}),
	}
	_, err := c.Apply(context.Background(), in)
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("apply without a credential face = %v, want typed PRECONDITION_REQUIRED", err)
	}
	// 零触碰:拒绝的编译不留下任何监听器。
	r, err := c.Stop(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateProvablyDead || r.Port.Outcome != "" {
		t.Fatalf("stop after the refusal = %+v, want the already-holds goal state with no port proof", r)
	}
}

// --- §4.3 失败恢复(naslo-i2w 横切验收钉测;进程内形态)--------------------

// TestApplySwapBindFailureRestoresPreviousGeneration:换代 bind 确证失败 →
// §4.3 自动恢复旧代(再 Start)并以重观察验证——回执 provably-dead(本次
// 变更确证未生效),Detail 声明恢复已验证;恢复后旧代对旧输入观察全正
// (恢复的读回证据 = 旧 plan 逐字重发射),失败的新代从未装载。
func TestApplySwapBindFailureRestoresPreviousGeneration(t *testing.T) {
	c, in := bindServing(t, MountSpec{Name: "docs", Path: tempMountDir(t, "v1")})
	art1, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}

	// bind 缝:第一腿(新代)确证失败,其后(恢复腿)真装载。
	binds := 0
	production := (*Server).Start
	c.bind = func(s *Server) error {
		binds++
		if binds == 1 {
			return errs.E(errs.CodeInternal, "simulated bind failure")
		}
		return production(s)
	}

	in2 := in
	in2.Mounts = withFace([]MountSpec{{Name: "media", Path: tempMountDir(t, "v2")}})
	r, err := c.Apply(context.Background(), in2)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateProvablyDead || r.Err == nil {
		t.Fatalf("receipt = %+v, want provably-dead with the bind fact (the restore does not resurrect the failed change)", r)
	}
	if !strings.Contains(r.Detail, "restore adjudication (restored)") {
		t.Fatalf("detail must declare the verified restore: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, "never served") {
		t.Fatalf("detail must carry the failed generation's digest fact: %q", r.Detail)
	}
	if r.Addr == "" {
		t.Fatal("the restored generation is listening; Addr must carry it")
	}
	// 恢复的读回证据:旧代对旧输入观察全正(旧 plan 逐字在服务)。
	obs, oerr := c.Observe(context.Background(), in)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if obs.Availability != storage.AvailabilityAvailable ||
		obs.Loaded.Outcome != GenerationLoaded || obs.Plan.Outcome != PlanMatch {
		t.Fatalf("post-restore observe = %+v, want the previous generation loaded and matching", obs)
	}
	if got, _ := Render(in); got.Digest != art1.Digest {
		t.Fatal("the restored generation must be the confirmed baseline generation")
	}
	// 失败的新代对它的输入确证缺席。
	obs2, oerr := c.Observe(context.Background(), in2)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if obs2.Loaded.Outcome != GenerationAbsent {
		t.Fatalf("failed generation observe = %+v, want Absent (it never served)", obs2)
	}
}

// TestApplySwapBindFailureRestoreFailsKeepsActualState:换代 bind 失败且
// 恢复腿同样 bind 失败(退场与重听之间的窗口里端点被第三方监听者占据 =
// 外部干扰已确认)→ 绝不硬抢,保留实际状态;新旧两代 digest 在 Detail
// 可见(差异可见),本 binding 确证无任何监听面。
func TestApplySwapBindFailureRestoreFailsKeepsActualState(t *testing.T) {
	c, in := bindServing(t, MountSpec{Name: "docs", Path: tempMountDir(t, "v1")})
	art1, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}

	// bind 缝:第一腿(新代)确证失败,并在旧代退场与恢复之间的窗口里
	// 模拟第三方抢占端点;恢复腿(真装载)因此 bind 不上。
	production := (*Server).Start
	var third net.Listener
	binds := 0
	c.bind = func(s *Server) error {
		binds++
		if binds == 1 {
			ln, lerr := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", in.Endpoint.Port))
			if lerr != nil {
				t.Fatalf("third-party grab: %v", lerr)
			}
			third = ln
			return errs.E(errs.CodeInternal, "simulated bind failure (endpoint taken in the window)")
		}
		return production(s)
	}
	defer func() {
		if third != nil {
			third.Close()
		}
	}()

	in2 := in
	in2.Mounts = withFace([]MountSpec{{Name: "media", Path: tempMountDir(t, "v2")}})
	art2, err := Render(in2)
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Apply(context.Background(), in2)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateProvablyDead || r.Err == nil || !isBindFailure(r.Err) {
		t.Fatalf("receipt = %+v, want provably-dead with the bind fact", r)
	}
	if !strings.Contains(r.Detail, "restore adjudication (kept-unrestorable)") ||
		!strings.Contains(r.Detail, "external interference confirmed") {
		t.Fatalf("detail must carry the keep-actual-state contract: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, art1.Digest) || !strings.Contains(r.Detail, art2.Digest) {
		t.Fatalf("detail must carry both generations' digests for the visible difference: %q", r.Detail)
	}
	if r.Addr != "" {
		t.Fatalf("nothing of this binding is listening; Addr = %q", r.Addr)
	}
	// 旧代确证缺席(本 binding 无任何监听面;端口上是第三方)。
	obs, oerr := c.Observe(context.Background(), in)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if obs.Loaded.Outcome != GenerationAbsent {
		t.Fatalf("old generation observe = %+v, want Absent (the restore provably failed)", obs)
	}
}
