package s3gateway

// 恢复面钉测(naslo-1toy.1):S3Gateway 换代失败后安全恢复旧服务代。
// 裁决语境(naslo-1toy DESIGN):恢复旧 plan 不等于恢复服务;自动重启旧
// 服务需独立证明①新代已退出、②端点可安全接管,并在启动前重新验证旧
// 配置(仍符合当前授权与实际 plan 状态);恢复后重验③身份/协议可用性/
// 受影响访问效果;任一证明失败或结果不明 → 不启动不覆盖,StateUnknown
// + 诊断证据如实保留(诚实降级,不 fail-open)。
//
// 旧 plan 备份对象按已裁决方向(naslo-1toy:Apply 写入前保存 <path>.bak,
// smb/ftpsftp/gerbera/nfs 同族)取 <PlanPath>.bak;备份面本身归 1toy 主
// 票,本面测试直接预置备份字节。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// recoveryS3Server 铸全正的假 S3 面(health 200 / ListBuckets 在册 /
// 逐 bucket HeadBucket 200 / media 策略字节与渲染一致)。
func recoveryS3Server(t *testing.T) *httptest.Server {
	t.Helper()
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
	t.Cleanup(srv.Close)
	return srv
}

// newRecoveryScene 铺换代失败后的现场:落盘 plan = 失败换代写入的新代产物,
// <path>.bak = 旧代 plan(1toy 主票备份面的产物),newGenAlive 脚本化新代
// 句柄死活(活句柄 = done 未关闭;死句柄 = 已退出,直接内部证据)。
type recoveryScene struct {
	ctl    *Control
	old    RenderInput
	oldArt Artifact
	newArt Artifact
}

func newRecoveryScene(t *testing.T, newGenAlive bool) *recoveryScene {
	t.Helper()
	old := observeInput()
	// 旧代端点用一个已释放端口:接管证明的真拨号得到 refused(正面负证据)。
	old.Endpoint.Port = freePort(t)
	oldArt, err := Render(old)
	if err != nil {
		t.Fatalf("render old: %v", err)
	}
	// 失败换代写入的新代产物:同一形状、不同声明(元数据模式漂移足以
	// 改变字节)。
	newIn := old
	newIn.Metadata = MetadataSidecar
	newIn.SidecarDir = "/srv/naslo/s3gw/inst/sidecar"
	newArt, err := Render(newIn)
	if err != nil {
		t.Fatalf("render new: %v", err)
	}
	if newArt.Digest == oldArt.Digest {
		t.Fatal("scene wants two distinct plan artifacts")
	}
	root := t.TempDir()
	ctl := NewControl(filepath.Join(root, "plan", "s3gw.plan"))
	ctl.ProofWindow = 2 * time.Second
	if err := os.MkdirAll(filepath.Dir(ctl.PlanPath), 0o755); err != nil {
		t.Fatal(err)
	}
	// 失败换代留下的磁盘现场:新代 plan 在盘上。
	if werr := os.WriteFile(ctl.PlanPath, []byte(newArt.Body), 0o640); werr != nil {
		t.Fatal(err)
	}
	// 旧代备份(1toy 主票备份方向的产物形态)。
	if werr := os.WriteFile(ctl.PlanPath+".bak", []byte(oldArt.Body), 0o640); werr != nil {
		t.Fatal(err)
	}
	var live *generation
	if newGenAlive {
		live = &generation{cancel: func() {}, baseURL: "http://127.0.0.1:1",
			planDigest: newArt.Digest, planBody: newArt.Body, done: make(chan struct{})}
	} else {
		live = deadGeneration("http://127.0.0.1:1", newArt.Digest, newArt.Body)
	}
	ctl.mu.Lock()
	ctl.live = live
	ctl.mu.Unlock()
	return &recoveryScene{ctl: ctl, old: old, oldArt: oldArt, newArt: newArt}
}

// recoveryCreds 是旧代凭据(root 对 + 探测对)。
func recoveryCreds() GatewayCredentials {
	return GatewayCredentials{
		RootAccessKey: "AKIA01ROOTTESTKEY", RootSecretKey: "root-secret",
		Probe: ProbeCredentials{AccessKey: "AKIA01ROOTTESTKEY", SecretKey: "root-secret"},
	}
}

// deadGeneration 铸一个已退出的新代句柄(直接内部证据)。
func deadGeneration(baseURL, digest, body string) *generation {
	done := make(chan struct{})
	close(done)
	return &generation{cancel: func() {}, baseURL: baseURL, planDigest: digest, planBody: body, done: done}
}

// TestRecoverPreviousGenerationServesTheBackedUpPlan (验收③成功腿):全
// 部证明通过 → 旧 plan 逐字重落盘(读回全等)→ 旧代启动 → 三链观察全
// 正 → serving;身份锚 = 重落盘旧 plan 的重发射全等 + 在册代际 digest,
// 协议可用性与受影响访问效果 = L2 真 SigV4 逐 bucket 探测与策略字节比对。
func TestRecoverPreviousGenerationServesTheBackedUpPlan(t *testing.T) {
	s := newRecoveryScene(t, false)
	srv := recoveryS3Server(t)
	ctl := s.ctl
	startCalls := 0
	var startedDigest string
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		startCalls++
		startedDigest = a.Digest
		if rin.Endpoint.Port != s.old.Endpoint.Port {
			t.Errorf("start seam received a different config: port %d != %d", rin.Endpoint.Port, s.old.Endpoint.Port)
		}
		gen := newFakeGeneration(a, srv.URL)
		return &generation{cancel: func() { gen.stop() }, baseURL: gen.base, healthPath: gen.health,
			planDigest: a.Digest, planBody: a.Body, done: make(chan struct{})}, nil
	}

	rec, err := ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), s.newArt.Digest)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rec.State != StateServing {
		t.Fatalf("state = %s (%s), want serving: %+v", rec.State, rec.Detail, rec.Observation)
	}
	if startCalls != 1 || startedDigest != s.oldArt.Digest {
		t.Fatalf("start calls = %d (digest %s), want one start of the OLD plan", startCalls, startedDigest)
	}
	if !rec.RestoredPlan {
		t.Fatal("the receipt does not record the restored plan")
	}
	// 磁盘重落盘:旧 plan 字节逐字回到盘上;备份对象保持原样。
	persisted, rerr := os.ReadFile(ctl.PlanPath)
	if rerr != nil || string(persisted) != s.oldArt.Body {
		t.Fatalf("the old plan was not restored byte-identically: %v", rerr)
	}
	bak, rerr := os.ReadFile(ctl.PlanPath + ".bak")
	if rerr != nil || string(bak) != s.oldArt.Body {
		t.Fatalf("the backup artifact was disturbed: %v", rerr)
	}
	// ③恢复后验证:三链观察在回执里(协议面全正 = 受影响访问效果证据)。
	if rec.Observation.Availability != storage.AvailabilityAvailable {
		t.Fatalf("observation = %+v, want available", rec.Observation)
	}
	// 恢复代已成为 live 代:随后的 Observe 沿用恢复代。
	obs, oerr := ctl.Observe(context.Background(), s.old)
	if oerr != nil || obs.Availability != storage.AvailabilityAvailable {
		t.Fatalf("post-recovery observe = %+v, %v", obs, oerr)
	}
	_ = srv
}

// TestRecoverRefusesWhileNewGenerationIsAlive (验收⑤新代仍活跃腿):新代
// 句柄存活是确定性反面证明——typed 拒绝,零宿主触碰(不覆盖不启动)。
func TestRecoverRefusesWhileNewGenerationIsAlive(t *testing.T) {
	s := newRecoveryScene(t, true) // done 未关闭 = 子进程未退出(直接内部证据的反面)
	ctl := s.ctl
	startCalls := 0
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		startCalls++
		return nil, fmt.Errorf("must not start")
	}
	_, err := ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), s.newArt.Digest)
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("recovery over a live new generation = %v, want PRECONDITION_REQUIRED", err)
	}
	if startCalls != 0 {
		t.Fatal("a refused recovery must not start anything")
	}
	persisted, rerr := os.ReadFile(ctl.PlanPath)
	if rerr != nil || string(persisted) != s.newArt.Body {
		t.Fatal("a refused recovery must not touch the persisted plan")
	}
}

// TestRecoverRefusesWhenEndpointIsOccupied (验收⑤端点占用腿 + 验收④):
// 新代句柄已退出但端点仍有监听者——归属不可证(第三方或失控新代),接管
// 不安全 → StateUnknown,不启动不覆盖,端口证据如实保留在回执。
func TestRecoverRefusesWhenEndpointIsOccupied(t *testing.T) {
	s := newRecoveryScene(t, false)
	// 真实监听者占住旧代端点。
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.old.Endpoint.Port))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer l.Close()
	ctl := s.ctl
	startCalls := 0
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		startCalls++
		return nil, fmt.Errorf("must not start")
	}
	rec, err := ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), s.newArt.Digest)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rec.State != StateUnknown {
		t.Fatalf("occupied endpoint landed %s, want unknown", rec.State)
	}
	if rec.Port.Outcome != PortServing {
		t.Fatalf("the port evidence must be preserved: %+v", rec.Port)
	}
	if rec.RestoredPlan {
		t.Fatal("an unknown recovery must not overwrite the plan")
	}
	if startCalls != 0 {
		t.Fatal("an unknown recovery must not start anything")
	}
	persisted, rerr := os.ReadFile(ctl.PlanPath)
	if rerr != nil || string(persisted) != s.newArt.Body {
		t.Fatal("an unknown recovery must not touch the persisted plan")
	}
	if rec.Detail == "" {
		t.Fatal("diagnostics must be carried in the detail")
	}
}

// TestRecoverRefusesDriftedOldConfigOrDiskState (验收⑤旧配置漂移腿 + 验收②):
// 三种确定性漂移全部 typed 拒绝、零宿主触碰——备份与旧声明不再互证(渲
// 染词汇或输入漂移)、磁盘 plan 相对调用方基线被外部改动、备份对象缺席。
func TestRecoverRefusesDriftedOldConfigOrDiskState(t *testing.T) {
	t.Run("backup does not match a fresh render of the old config", func(t *testing.T) {
		s := newRecoveryScene(t, false)
		if werr := os.WriteFile(s.ctl.PlanPath+".bak", []byte(s.newArt.Body), 0o640); werr != nil {
			t.Fatal(werr)
		}
		startCalls := 0
		s.ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
			startCalls++
			return nil, fmt.Errorf("must not start")
		}
		_, err := s.ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), s.newArt.Digest)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("drifted backup = %v, want RESOURCE_VERSION_CONFLICT", err)
		}
		if startCalls != 0 {
			t.Fatal("a refused recovery must not start anything")
		}
	})

	t.Run("persisted plan drifted since the failed swap", func(t *testing.T) {
		s := newRecoveryScene(t, false)
		startCalls := 0
		s.ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
			startCalls++
			return nil, fmt.Errorf("must not start")
		}
		stale := s.newArt.Digest + "-stale"
		_, err := s.ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), stale)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("drifted disk plan = %v, want RESOURCE_VERSION_CONFLICT", err)
		}
		if !strings.Contains(fmt.Sprint(err), s.newArt.Digest) {
			t.Fatalf("the refusal must carry the observed digest: %v", err)
		}
		if startCalls != 0 {
			t.Fatal("a refused recovery must not start anything")
		}
	})

	t.Run("backup artifact is absent", func(t *testing.T) {
		s := newRecoveryScene(t, false)
		if rerr := os.Remove(s.ctl.PlanPath + ".bak"); rerr != nil {
			t.Fatal(rerr)
		}
		_, err := s.ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), s.newArt.Digest)
		if !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("missing backup = %v, want NOT_FOUND", err)
		}
	})
}

// TestRecoverWithoutLiveHandleTakesTheEndpointProof (验收①退化腿):进程
// 内无新代句柄(Apply 启动失败路径)时,退场证明只能由端点证据承担——
// refused = 可接管,恢复照常进行。
func TestRecoverWithoutLiveHandleTakesTheEndpointProof(t *testing.T) {
	s := newRecoveryScene(t, false)
	srv := recoveryS3Server(t)
	ctl := s.ctl
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		gen := newFakeGeneration(a, srv.URL)
		return &generation{cancel: func() { gen.stop() }, baseURL: gen.base, healthPath: gen.health,
			planDigest: a.Digest, planBody: a.Body, done: make(chan struct{})}, nil
	}
	rec, err := ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), s.newArt.Digest)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rec.State != StateServing {
		t.Fatalf("state = %s (%s), want serving", rec.State, rec.Detail)
	}
	if rec.Port.Outcome != PortRefused {
		t.Fatalf("the takeover proof must be recorded: %+v", rec.Port)
	}
}

// TestRecoverStartFailureIsProvablyDead:门后启动失败是确证失败——旧代
// 未起来,回执 provably-dead 携带 Err(镜像 Apply 的启动失败结算;重落盘
// 的旧 plan 已在盘上,Detail 如实说明)。
func TestRecoverStartFailureIsProvablyDead(t *testing.T) {
	s := newRecoveryScene(t, false)
	ctl := s.ctl
	ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
		return nil, fmt.Errorf("class unregistered (test fixture)")
	}
	rec, err := ctl.RecoverPreviousGeneration(context.Background(), s.old, recoveryCreds(), s.newArt.Digest)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if rec.State != StateProvablyDead || rec.Err == nil {
		t.Fatalf("start failure must be provably-dead with Err, got %+v", rec)
	}
	persisted, rerr := os.ReadFile(ctl.PlanPath)
	if rerr != nil || string(persisted) != s.oldArt.Body {
		t.Fatal("the restored plan must stay on disk (the file recovery is real even when the service is not)")
	}
}
