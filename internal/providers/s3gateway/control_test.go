package s3gateway

// 控制面钉测(naslo-lim.5):落盘→读回复核、换代、三态回执、停止完成
// 证明(HOST-010)、授权收敛。start 注入缝脚本化(生产缝的真机竖切在
// vertical_docker_test.go)。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeGeneration 是 start 缝的产物;exitable 允许测试在任意时刻让子进程
// 「退出」。
type fakeGeneration struct {
	liveFace
	cancelled chan struct{}
	onCancel  func()
}

func newFakeGeneration(art Artifact, base string) *fakeGeneration {
	return &fakeGeneration{
		liveFace:  liveFace{alive: true, body: art.Body, digest: art.Digest, base: base, health: "/health"},
		cancelled: make(chan struct{}),
	}
}

func (f *fakeGeneration) stop() {
	f.alive = false
	close(f.cancelled)
}

// freePort 分配一个空闲端口并立即释放(grab-then-close)。控制面用例只
// 需要一个「不被本测试占用的端口号」:恢复/换代类用例依赖对它的真拨号
// 拿到 connection refused 作为接管证明的正面负证据(recovery_test
// newRecoveryScene),listener 不能持有到测试结束。真容器竖切的「占位
// →docker 绑定」窗口用 vertical_docker_test.go 的 holdPort/
// runGatewayContainer(naslo-iqp6)。
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestApplyHappyPathPersistsAndObserves(t *testing.T) {
	root := t.TempDir()
	in := observeInput()
	art, err := Render(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	// 假 S3 面:全正。
	policyMedia := policyDocument("media", []Grant{
		{Account: "AKIA01ROETESTKEY", Actions: []string{"s3:GetObject", "s3:ListBucket"}},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/health":
			w.Write([]byte("OK"))
		case r.URL.Path == "/":
			w.Write([]byte(mustReadTestdata(t, "listbuckets.xml")))
		case r.Method == http.MethodHead:
			w.WriteHeader(200)
		case r.URL.Path == "/media" && r.URL.RawQuery == "policy":
			w.Write([]byte(policyMedia))
		case r.URL.RawQuery == "policy":
			w.WriteHeader(404)
			w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchBucketPolicy</Code><Message>x</Message><RequestId>R</RequestId><HostId>H</HostId></Error>`))
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()

	ctl := NewControl(filepath.Join(root, "plan", "s3gw.plan"))
	ctl.ProofWindow = 2 * time.Second
	gen := newFakeGeneration(art, srv.URL)
	startCalls := 0
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		startCalls++
		if a.Digest != art.Digest {
			t.Errorf("start seam received a different generation: %s != %s", a.Digest, art.Digest)
		}
		if creds.RootAccessKey == "" || creds.RootSecretKey == "" {
			t.Error("start seam lost the root credentials")
		}
		// 生产缝的 planBody 语义:读落盘文件。fake 用渲染字节同形。
		gen.body = art.Body
		return &generation{cancel: func() { gen.stop() }, baseURL: gen.base, healthPath: gen.health,
			planDigest: art.Digest, planBody: art.Body, done: make(chan struct{})}, nil
	}

	rec, err := ctl.Apply(context.Background(), in, GatewayCredentials{
		RootAccessKey: "AKIA01ROOTTESTKEY", RootSecretKey: "root-secret",
		Probe: ProbeCredentials{AccessKey: "AKIA01ROOTTESTKEY", SecretKey: "root-secret"},
	}, "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if startCalls != 1 {
		t.Fatalf("start calls = %d, want 1", startCalls)
	}
	if rec.State != StateServing {
		t.Fatalf("state = %s (%s), want serving: %+v", rec.State, rec.Detail, rec.Observation)
	}
	if !rec.LoadKnown || rec.Addr != srv.URL {
		t.Fatalf("receipt addressing drifted: %+v", rec)
	}
	// 落盘读回:plan 文件字节 = 渲染字节(确认基线锚已落定)。
	persisted, rerr := os.ReadFile(ctl.PlanPath)
	if rerr != nil || string(persisted) != art.Body {
		t.Fatalf("plan artifact not persisted byte-identically: %v", rerr)
	}
	// 无残留临时文件。
	if _, serr := os.Stat(ctl.PlanPath + ".tmp"); !os.IsNotExist(serr) {
		t.Fatal("the tmp plan file leaked")
	}
}

func TestApplyBacksUpPlanAndAdjudicatesReadbackFailure(t *testing.T) {
	root := t.TempDir()
	in := observeInput()
	in.Endpoint.Port = freePort(t)
	oldArt, err := Render(in)
	if err != nil {
		t.Fatalf("render previous plan: %v", err)
	}
	next := in
	next.Metadata = MetadataSidecar
	next.SidecarDir = "/srv/naslo/s3gw/inst/sidecar"
	nextArt, err := Render(next)
	if err != nil {
		t.Fatalf("render next plan: %v", err)
	}
	planPath := filepath.Join(root, "plan", "s3gw.plan")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte(oldArt.Body), 0o640); err != nil {
		t.Fatal(err)
	}

	ctl := NewControl(planPath)
	ctl.ProofWindow = 0
	oldDone := make(chan struct{})
	oldGen := &generation{cancel: func() {}, baseURL: baseURLOf(in), planDigest: oldArt.Digest,
		planBody: oldArt.Body, done: oldDone}
	ctl.live = oldGen
	startCalls := 0
	ctl.start = func(context.Context, string, Artifact, RenderInput, GatewayCredentials) (*generation, error) {
		startCalls++
		return nil, errors.New("must not start after plan read-back failure")
	}

	files := ctl.planFiles()
	readFile := files.readFile
	planReads := 0
	files.readFile = func(path string) ([]byte, error) {
		if path == planPath {
			planReads++
			if planReads == 3 { // baseline, post-backup baseline, then post-write read-back
				return nil, errors.New("scripted read-back failure")
			}
		}
		return readFile(path)
	}
	ctl.planIO = files

	rec, err := ctl.Apply(context.Background(), next, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, oldArt.Digest)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rec.State != StateUnknown {
		t.Fatalf("unobserved plan publication must not claim a service state, got %+v", rec)
	}
	if !strings.Contains(rec.Detail, "restore adjudication (restored)") {
		t.Fatalf("the plan restore result must be explicit: %s", rec.Detail)
	}
	if startCalls != 0 || ctl.live != oldGen {
		t.Fatalf("the previous service handle must remain untouched: starts=%d live=%p want=%p", startCalls, ctl.live, oldGen)
	}
	if got, err := os.ReadFile(planPath); err != nil || string(got) != oldArt.Body {
		t.Fatalf("previous plan was not restored byte-for-byte: read error %v", err)
	}
	if got, err := os.ReadFile(planPath + ".bak"); err != nil || string(got) != oldArt.Body {
		t.Fatalf("previous plan backup is missing or changed: read error %v", err)
	}
	if nextArt.Digest == oldArt.Digest {
		t.Fatal("fixture plans must differ")
	}
}

func TestApplyKeepsExternalPlanDriftOnReadbackFailure(t *testing.T) {
	root := t.TempDir()
	in := observeInput()
	in.Endpoint.Port = freePort(t)
	oldArt, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	next := in
	next.Metadata = MetadataSidecar
	next.SidecarDir = "/srv/naslo/s3gw/inst/sidecar"
	planPath := filepath.Join(root, "plan", "s3gw.plan")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte(oldArt.Body), 0o640); err != nil {
		t.Fatal(err)
	}

	ctl := NewControl(planPath)
	oldDone := make(chan struct{})
	oldGen := &generation{cancel: func() {}, baseURL: baseURLOf(in), planDigest: oldArt.Digest,
		planBody: oldArt.Body, done: oldDone}
	ctl.live = oldGen
	startCalls := 0
	ctl.start = func(context.Context, string, Artifact, RenderInput, GatewayCredentials) (*generation, error) {
		startCalls++
		return nil, errors.New("must not start after external drift")
	}

	files := ctl.planFiles()
	atomicWrite := files.writeFile
	files.writeFile = func(path string, body []byte, mode os.FileMode) error {
		if path == planPath && string(body) != oldArt.Body {
			if err := atomicWrite(path, body, mode); err != nil {
				return err
			}
			return os.WriteFile(path, []byte("external plan edit"), mode)
		}
		return atomicWrite(path, body, mode)
	}
	ctl.planIO = files

	rec, err := ctl.Apply(context.Background(), next, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, oldArt.Digest)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rec.State != StateUnknown || !strings.Contains(rec.Detail, "restore adjudication (kept-drift)") {
		t.Fatalf("external plan drift must remain unknown and visible: %+v", rec)
	}
	if startCalls != 0 || ctl.live != oldGen {
		t.Fatalf("a drifted plan must not touch the running generation: starts=%d live=%p want=%p", startCalls, ctl.live, oldGen)
	}
	if got, err := os.ReadFile(planPath); err != nil || string(got) != "external plan edit" {
		t.Fatalf("external plan state was overwritten: read error %v", err)
	}
}

func TestApplyKeepsPlanWhenRestoreAdjudicationCannotRead(t *testing.T) {
	root := t.TempDir()
	in := observeInput()
	in.Endpoint.Port = freePort(t)
	oldArt, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	next := in
	next.Metadata = MetadataSidecar
	next.SidecarDir = "/srv/naslo/s3gw/inst/sidecar"
	nextArt, err := Render(next)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(root, "plan", "s3gw.plan")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte(oldArt.Body), 0o640); err != nil {
		t.Fatal(err)
	}

	ctl := NewControl(planPath)
	oldDone := make(chan struct{})
	oldGen := &generation{cancel: func() {}, baseURL: baseURLOf(in), planDigest: oldArt.Digest,
		planBody: oldArt.Body, done: oldDone}
	ctl.live = oldGen
	startCalls := 0
	ctl.start = func(context.Context, string, Artifact, RenderInput, GatewayCredentials) (*generation, error) {
		startCalls++
		return nil, errors.New("must not start when plan state is unreadable")
	}

	files := ctl.planFiles()
	readFile := files.readFile
	planReads := 0
	files.readFile = func(path string) ([]byte, error) {
		if path == planPath {
			planReads++
			if planReads >= 3 { // fail read-back and the subsequent restore adjudication
				return nil, errors.New("scripted plan read failure")
			}
		}
		return readFile(path)
	}
	ctl.planIO = files

	rec, err := ctl.Apply(context.Background(), next, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, oldArt.Digest)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rec.State != StateUnknown || !strings.Contains(rec.Detail, "restore adjudication (kept-unreadable)") {
		t.Fatalf("unreadable plan must remain unknown with evidence: %+v", rec)
	}
	if startCalls != 0 || ctl.live != oldGen {
		t.Fatalf("unreadable plan must not touch the running generation: starts=%d live=%p want=%p", startCalls, ctl.live, oldGen)
	}
	if got, err := os.ReadFile(planPath); err != nil || string(got) != nextArt.Body {
		t.Fatalf("unreadable plan was overwritten instead of preserved: read error %v", err)
	}
}

func TestApplyDoesNotStartNewGenerationWhenOldStopIsUnproven(t *testing.T) {
	root := t.TempDir()
	in := observeInput()
	in.Endpoint.Port = freePort(t)
	oldArt, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	next := in
	next.Metadata = MetadataSidecar
	next.SidecarDir = "/srv/naslo/s3gw/inst/sidecar"
	planPath := filepath.Join(root, "plan", "s3gw.plan")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte(oldArt.Body), 0o640); err != nil {
		t.Fatal(err)
	}
	ctl := NewControl(planPath)
	ctl.ProofWindow = 0
	oldDone := make(chan struct{}) // deliberately remains open: exit was not proven
	oldGen := &generation{cancel: func() {}, baseURL: baseURLOf(in), planDigest: oldArt.Digest,
		planBody: oldArt.Body, done: oldDone}
	ctl.live = oldGen
	startCalls := 0
	ctl.start = func(context.Context, string, Artifact, RenderInput, GatewayCredentials) (*generation, error) {
		startCalls++
		return nil, errors.New("must not start while old generation may be live")
	}

	rec, err := ctl.Apply(context.Background(), next, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, oldArt.Digest)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rec.State != StateUnknown || startCalls != 0 || ctl.live != oldGen {
		t.Fatalf("unproven old stop must retain the old handle and refuse start: receipt=%+v starts=%d live=%p want=%p", rec, startCalls, ctl.live, oldGen)
	}
	if !strings.Contains(rec.Detail, "the new generation was not started") {
		t.Fatalf("the refusal must be explicit: %s", rec.Detail)
	}
}

func TestApplyStartFailureNeedsEndpointProof(t *testing.T) {
	t.Run("listener makes the result unknown", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		in := observeInput()
		in.Endpoint.Port = listener.Addr().(*net.TCPAddr).Port
		ctl := NewControl(filepath.Join(t.TempDir(), "plan.plan"))
		ctl.start = func(context.Context, string, Artifact, RenderInput, GatewayCredentials) (*generation, error) {
			return nil, errors.New("scripted start failure")
		}
		rec, err := ctl.Apply(context.Background(), in, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, "")
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if rec.State != StateUnknown || !strings.Contains(rec.Detail, "endpoint completion proof: TCP connection established") {
			t.Fatalf("a listening endpoint must prevent a dead verdict: %+v", rec)
		}
	})

	t.Run("refused endpoint proves no service", func(t *testing.T) {
		in := observeInput()
		in.Endpoint.Port = freePort(t)
		ctl := NewControl(filepath.Join(t.TempDir(), "plan.plan"))
		ctl.start = func(context.Context, string, Artifact, RenderInput, GatewayCredentials) (*generation, error) {
			return nil, errors.New("scripted start failure")
		}
		rec, err := ctl.Apply(context.Background(), in, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, "")
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if rec.State != StateProvablyDead || !strings.Contains(rec.Detail, "connection refused") {
			t.Fatalf("a refused endpoint must prove the failed generation is not serving: %+v", rec)
		}
	})
}

func TestApplyRefusesShapeAndCredentialGaps(t *testing.T) {
	root := t.TempDir()
	ctl := NewControl(filepath.Join(root, "plan.plan"))
	in := observeInput()

	// 凭据缺口:typed 拒绝,零宿主触碰(无 plan 文件)。
	if _, err := ctl.Apply(context.Background(), in, GatewayCredentials{}, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("credential gap must be typed SCHEMA_INVALID, got %v", err)
	}
	// 基线锚缺席:typed 拒绝(授权已接线,不遮蔽装配缝拒绝)。
	unanchored := NewControl("")
	if _, err := unanchored.Apply(context.Background(), in, GatewayCredentials{
		RootAccessKey: "A", RootSecretKey: "B"}, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing plan path must be typed SCHEMA_INVALID, got %v", err)
	}
	// 输入形状 bug:typed 422,plan 文件不存在。
	bad := in
	bad.Region = ""
	if _, err := ctl.Apply(context.Background(), bad, GatewayCredentials{
		RootAccessKey: "A", RootSecretKey: "B"}, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("shape bug must be typed SCHEMA_INVALID, got %v", err)
	}
	if _, serr := os.Stat(ctl.PlanPath); !os.IsNotExist(serr) {
		t.Fatal("a refused apply must not touch the host (no plan file)")
	}
}

func TestApplyChildDiesDuringReadinessIsProvablyDead(t *testing.T) {
	root := t.TempDir()
	in := observeInput()
	ctl := NewControl(filepath.Join(root, "plan.plan"))
	ctl.ProofWindow = 2 * time.Second
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		// 子进程立即死亡:done 关闭 + waitErr 记录(生产缝的 drain 语义)。
		done := make(chan struct{})
		close(done)
		return &generation{cancel: func() {}, baseURL: "http://127.0.0.1:1",
			planDigest: a.Digest, planBody: a.Body, done: done,
			waitErr: errs.E(errs.CodeOperationUncertain, "killed before exit (test fixture)")}, nil
	}
	rec, err := ctl.Apply(context.Background(), in, GatewayCredentials{
		RootAccessKey: "A", RootSecretKey: "B",
		Probe: ProbeCredentials{AccessKey: "A", SecretKey: "B"},
	}, "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rec.State != StateProvablyDead || rec.Err == nil {
		t.Fatalf("dead child must be provably-dead with Err, got %+v", rec)
	}
	if !strings.Contains(rec.Detail, "died before answering") {
		t.Fatalf("the death must be named in the detail: %s", rec.Detail)
	}
}

func TestApplyStartFailureCarriesSwapCost(t *testing.T) {
	root := t.TempDir()
	in := observeInput()
	art, _ := Render(in)
	ctl := NewControl(filepath.Join(root, "plan.plan"))
	ctl.ProofWindow = 2 * time.Second
	// 预置一个「存活旧代」:换代先退场,启动失败时 Detail 如实携带代价。
	oldGen := newFakeGeneration(art, "http://127.0.0.1:1")
	oldStopped := false
	oldDone := make(chan struct{})
	ctl.mu.Lock()
	ctl.live = &generation{cancel: func() {
		oldStopped = true
		oldGen.stop()
		close(oldDone)
	}, done: oldDone}
	ctl.mu.Unlock()
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		return nil, fmt.Errorf("class unregistered (test fixture)")
	}
	rec, err := ctl.Apply(context.Background(), in, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rec.State != StateProvablyDead || rec.Err == nil {
		t.Fatalf("start failure must be provably-dead with Err, got %+v", rec)
	}
	if !oldStopped {
		t.Fatal("the old generation must have been stopped to make room")
	}
	if !strings.Contains(rec.Detail, "previous generation was stopped") {
		t.Fatalf("the swap cost must be carried honestly: %s", rec.Detail)
	}
}

func TestStopCompletionProof(t *testing.T) {
	root := t.TempDir()

	// 形 1:子进程退出 + 端口 refused → provably-dead(完成证明)。
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close() // 释放端口 → refused

	ctl := NewControl(filepath.Join(root, "p1.plan"))
	ctl.ProofWindow = 2 * time.Second
	done := make(chan struct{})
	close(done)
	ctl.mu.Lock()
	ctl.live = &generation{cancel: func() {}, baseURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		done: done}
	ctl.mu.Unlock()
	rec, err := ctl.Stop(context.Background())
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if rec.State != StateProvablyDead || rec.Port.Outcome != PortRefused {
		t.Fatalf("exited+refused must prove the stop, got %+v", rec)
	}

	// 形 2:没有存活代际 → 目标态直接成立。
	ctl2 := NewControl(filepath.Join(root, "p2.plan"))
	rec2, err := ctl2.Stop(context.Background())
	if err != nil || rec2.State != StateProvablyDead {
		t.Fatalf("no live generation must answer the goal state directly, got %+v %v", rec2, err)
	}

	// 形 3:子进程不退 + 端口有监听者 → serving + Err(确证未停)。
	holder, herr := net.Listen("tcp", "127.0.0.1:0")
	if herr != nil {
		t.Fatalf("listen: %v", herr)
	}
	defer holder.Close()
	hport := holder.Addr().(*net.TCPAddr).Port
	ctl3 := NewControl(filepath.Join(root, "p3.plan"))
	ctl3.ProofWindow = 500 * time.Millisecond
	ctl3.mu.Lock()
	ctl3.live = &generation{cancel: func() {}, baseURL: fmt.Sprintf("http://127.0.0.1:%d", hport),
		done: make(chan struct{})} // 永不关闭 = 子进程不退
	ctl3.mu.Unlock()
	rec3, err := ctl3.Stop(context.Background())
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if rec3.State != StateServing || rec3.Err == nil {
		t.Fatalf("an alive child with a serving port must answer serving+Err, got %+v", rec3)
	}
}

// --- Apply 授权闸与基线重验(naslo-lim.2)----------------------------------

// TestApplyWithoutGrantIsRefusedWithImpact:只纳管 binding(已接线、零授权)
// 后,实例级写被 typed 拒绝,错误携带完整影响面(逐 bucket、整份 plan、
// 运行中子进程)与所需范围(SharedConfig+Process)。

// TestApplyExpectedPlanDigestArms 基线重验四臂(§4.3「重验版本」):空基线
// 遇在场 plan、陈旧基线遇漂移字节、基线相符照常、基线遇 plan 消失。拒绝
// 零触碰:旧子进程也不为漂移让路。
func TestApplyExpectedPlanDigestArms(t *testing.T) {
	in := observeInput()
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("empty baseline over existing plan refuses", func(t *testing.T) {
		root := t.TempDir()
		ctl := NewControl(filepath.Join(root, "plan.plan"))
		ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
			t.Fatal("no start leg may run for a drifted baseline")
			return nil, fmt.Errorf("unreachable")
		}
		if err := os.WriteFile(ctl.PlanPath, []byte("host edited this plan"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ctl.Apply(context.Background(), in, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, "")
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
		}
		got, _ := os.ReadFile(ctl.PlanPath)
		if string(got) != "host edited this plan" {
			t.Fatal("a baseline-refused apply must not touch the persisted plan")
		}
	})
	t.Run("stale baseline refuses with observed digest", func(t *testing.T) {
		root := t.TempDir()
		ctl := NewControl(filepath.Join(root, "plan.plan"))
		if err := os.WriteFile(ctl.PlanPath, []byte(art.Body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ctl.PlanPath, []byte("host edited this plan"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ctl.Apply(context.Background(), in, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, art.Digest)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
		}
		if !strings.Contains(err.Error(), digestOfBytes([]byte("host edited this plan"))) {
			t.Fatalf("the refusal must carry the observed digest for resubmission: %v", err)
		}
	})
	t.Run("missing plan with baseline refuses", func(t *testing.T) {
		root := t.TempDir()
		ctl := NewControl(filepath.Join(root, "plan.plan"))
		_, err := ctl.Apply(context.Background(), in, GatewayCredentials{RootAccessKey: "A", RootSecretKey: "B"}, art.Digest)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want RESOURCE_VERSION_CONFLICT (baseline claims a generation the disk no longer holds)", err)
		}
	})
}

func TestApplyAuthorizationConvergesBothDirections(t *testing.T) {
	in := observeInput() // docs 无 grant(声明缺席),media 有 grant
	var puts, deletes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "policy" {
			w.WriteHeader(500)
			return
		}
		switch r.Method {
		case http.MethodPut:
			puts = append(puts, r.URL.Path)
			w.WriteHeader(200)
		case http.MethodDelete:
			deletes = append(deletes, r.URL.Path)
			w.WriteHeader(204)
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()

	if err := ApplyAuthorization(context.Background(), NewClient(srv.URL, "AK", "SK", "us-east-1", false), in); err != nil {
		t.Fatalf("apply authorization: %v", err)
	}
	if len(puts) != 1 || puts[0] != "/media" {
		t.Fatalf("media (with grants) must be put, got %v", puts)
	}
	if len(deletes) != 1 || deletes[0] != "/docs" {
		t.Fatalf("docs (declared absence) must be deleted, got %v", deletes)
	}
}

func TestApplyAuthorizationIdempotentAbsence(t *testing.T) {
	// 已是缺席态:NoSuchBucketPolicy 是幂等缺席,不是失败。
	in := observeInput()
	in.Buckets = in.Buckets[:1] // 只剩 docs(无 grant)
	in.Buckets[0].Grants = nil
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchBucketPolicy</Code><Message>x</Message><RequestId>R</RequestId><HostId>H</HostId></Error>`))
	}))
	defer srv.Close()
	if err := ApplyAuthorization(context.Background(), NewClient(srv.URL, "AK", "SK", "us-east-1", false), in); err != nil {
		t.Fatalf("idempotent absence must not fail: %v", err)
	}
}
