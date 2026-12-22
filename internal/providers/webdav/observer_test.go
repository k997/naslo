package webdav

// 观察器测试族(naslo-0t4.4;形状照 smb/nfs observer_test.go):plan 语法
// 解析 golden 钉测 + 三链逐轴脚本化 + 真实 Server 的观察竖切(进程内,
// 无外部依赖)。归属纪律的钉死:无本进程存活代际时不做外部探测。

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

func observeInput(t *testing.T) (RenderInput, string) {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"docs", "媒体库"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 授权面:docs(ro)与 影视库(rw)各自携带 alice 的 RW 行(L2 探测
	// 主体合同)与一条 DENY 行(面词汇覆盖)。
	return RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442},
		Mounts: []MountSpec{
			{Name: "docs", Path: filepath.Join(root, "docs"), ReadOnly: true,
				Access: []PrincipalAccess{
					{Principal: "alice", Access: rights.DisplayReadWrite},
					{Principal: "mallory", Access: rights.DisplayDeny},
				}},
			{Name: "影视库", Path: filepath.Join(root, "媒体库"),
				Access: []PrincipalAccess{
					{Principal: "alice", Access: rights.DisplayReadWrite},
					{Principal: "bob", Access: rights.DisplayNone},
					{Principal: "mallory", Access: rights.DisplayDeny},
				}},
		},
	}, root
}

// observeProbe 是观察面测试的探测凭据(observeInput 的 alice 行)。
func observeProbe() ProbeCredential {
	return ProbeCredential{Principal: "alice", Password: "alice-观察面-口令"}
}

// fakeFace 是 LoadedFace 的脚本化注入(代际身份可任意捏造)。
type fakeFace struct {
	digest string
	body   string
	alive  bool
	addr   string
}

func (f fakeFace) LoadedDigest() string { return f.digest }
func (f fakeFace) LoadedBody() string   { return f.body }
func (f fakeFace) Alive() bool          { return f.alive }
func (f fakeFace) Addr() string         { return f.addr }

func TestParsePlanGolden(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	p, err := parsePlan(art.Body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.Listen != (Endpoint{Address: "127.0.0.1", Port: 8442}) {
		t.Fatalf("listen = %+v", p.Listen)
	}
	if len(p.Mounts) != 2 {
		t.Fatalf("mounts = %+v", p.Mounts)
	}
	if p.Mounts[0].Name != "docs" || !p.Mounts[0].ReadOnly || p.Mounts[0].Path != "/srv/nas/团队 文档" {
		t.Fatalf("mount[0] = %+v", p.Mounts[0])
	}
	if p.Mounts[1].Name != "影视库" || p.Mounts[1].ReadOnly || p.Mounts[1].Path != "/srv/nas/媒体库" {
		t.Fatalf("mount[1] = %+v", p.Mounts[1])
	}
	// 授权行读回(naslo-klu ④):行集、主体序(字节序)、四态原样。
	if len(p.Mounts[0].Access) != 2 ||
		p.Mounts[0].Access[0] != (PrincipalAccess{Principal: "alice", Access: rights.DisplayReadWrite}) ||
		p.Mounts[0].Access[1] != (PrincipalAccess{Principal: "mallory", Access: rights.DisplayDeny}) {
		t.Fatalf("mount[0] authz rows = %+v", p.Mounts[0].Access)
	}
	if len(p.Mounts[1].Access) != 3 ||
		p.Mounts[1].Access[0] != (PrincipalAccess{Principal: "alice", Access: rights.DisplayReadWrite}) ||
		p.Mounts[1].Access[1] != (PrincipalAccess{Principal: "bob", Access: rights.DisplayNone}) ||
		p.Mounts[1].Access[2] != (PrincipalAccess{Principal: "mallory", Access: rights.DisplayDeny}) {
		t.Fatalf("mount[1] authz rows = %+v", p.Mounts[1].Access)
	}
	// 重发射 digest 按构造可比:解析→发射核→与渲染产物全等。
	if got := digestOf(observedPlanBody(p)); got != art.Digest {
		t.Fatalf("re-emission digest %s, want %s", got, art.Digest)
	}
}

func TestParsePlanRefusals(t *testing.T) {
	header := managedHeader
	cases := []struct {
		name string
		body string
	}{
		{"no listen line", header + "mount docs -> /srv/nas/docs (read-only=no)\n"},
		{"second listen line", header + "listen 127.0.0.1:1\nlisten 127.0.0.1:2\n"},
		{"bad port", header + "listen 127.0.0.1:0\n"},
		{"port not a number", header + "listen 127.0.0.1:https\n"},
		{"listen without port", header + "listen 127.0.0.1\n"},
		{"empty listen address", header + "listen :8442\n"},
		{"mount without arrow", header + "listen 127.0.0.1:8442\nmount docs /srv/nas/docs\n"},
		{"mount without axis", header + "listen 127.0.0.1:8442\nmount docs -> /srv/nas/docs\n"},
		{"mount empty name", header + "listen 127.0.0.1:8442\nmount  -> /srv/nas/docs (read-only=no)\n"},
		{"unknown line shape", header + "listen 127.0.0.1:8442\npublish docs -> /srv/nas/docs\n"},
		{"authz before any mount", header + "listen 127.0.0.1:8442\nauthz docs alice RW\nmount docs -> /srv/nas/docs (read-only=no)\nauthz docs alice RW\n"},
		{"authz names another mount", header + "listen 127.0.0.1:8442\nmount docs -> /srv/nas/docs (read-only=no)\nauthz media alice RW\n"},
		{"authz with two tokens", header + "listen 127.0.0.1:8442\nmount docs -> /srv/nas/docs (read-only=no)\nauthz docs alice\n"},
		{"authz with four tokens", header + "listen 127.0.0.1:8442\nmount docs -> /srv/nas/docs (read-only=no)\nauthz docs alice RW extra\n"},
		{"authz drifted access word", header + "listen 127.0.0.1:8442\nmount docs -> /srv/nas/docs (read-only=no)\nauthz docs alice admin\n"},
		{"mount without authz rows", header + "listen 127.0.0.1:8442\nmount docs -> /srv/nas/docs (read-only=no)\nmount media -> /srv/nas/media (read-only=no)\nauthz media alice RW\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parsePlan(tc.body); err == nil {
				t.Fatalf("parsePlan accepted %q", tc.body)
			}
		})
	}
}

// TestParsePlanDriftedAxisIsStillDrift:轴值在语法上只认 yes|no(渲染器
// 只会发射这两个),未知值是解析拒绝——而证据层把解析拒绝如实折成
// Drift(漂移是证据事实,不是 422)。
func TestParsePlanDriftedAxisIsStillDrift(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	drifted := strings.Replace(art.Body, "(read-only=yes)", "(read-only=maybe)", 1)
	if _, perr := parsePlan(drifted); perr == nil {
		t.Fatal("an unknown axis value must not parse (the renderer never emits one)")
	}
	r := CompareLoaded(art, drifted)
	if r.Outcome != PlanDrift || !strings.Contains(r.Diagnosis, "no longer parses") {
		t.Fatalf("= %+v, want Drift with the parse diagnosis", r)
	}
}

func TestCompareLoadedOutcomes(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("byte-identical is Match", func(t *testing.T) {
		r := CompareLoaded(art, art.Body)
		if r.Outcome != PlanMatch {
			t.Fatalf("= %+v, want Match", r)
		}
	})
	t.Run("comment/whitespace drift re-emits equal", func(t *testing.T) {
		r := CompareLoaded(art, strings.Replace(art.Body, "mount docs", "# touched\nmount docs", 1))
		if r.Outcome != PlanDrift || !strings.Contains(r.Diagnosis, "outside the emitted facts") {
			t.Fatalf("= %+v, want Drift with re-emission-equal diagnosis", r)
		}
	})
	t.Run("managed value drift does not re-emit equal", func(t *testing.T) {
		r := CompareLoaded(art, strings.Replace(art.Body, "8442", "8443", 1))
		if r.Outcome != PlanDrift || !strings.Contains(r.Diagnosis, "does not carry this generation") {
			t.Fatalf("= %+v, want Drift with generation-mismatch diagnosis", r)
		}
	})
	t.Run("unparsable body is Drift", func(t *testing.T) {
		r := CompareLoaded(art, "listen\nnonsense\n")
		if r.Outcome != PlanDrift || !strings.Contains(r.Diagnosis, "no longer parses") {
			t.Fatalf("= %+v, want Drift with parse diagnosis", r)
		}
	})
	t.Run("empty body is Unknown", func(t *testing.T) {
		r := CompareLoaded(art, "")
		if r.Outcome != PlanUnknown {
			t.Fatalf("= %+v, want Unknown", r)
		}
	})
}

func TestObserveAgainstLiveServer(t *testing.T) {
	in, _ := observeInput(t)
	srv, err := compileGeneration(in, testCreds{"alice": "alice-观察面-口令"})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop(context.Background())

	obs, err := Observe(context.Background(), nil, srv, in, observeProbe())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Loaded.Outcome != GenerationLoaded {
		t.Fatalf("L1 = %+v, want Loaded", obs.Loaded)
	}
	if obs.Face.Outcome != FaceServed {
		t.Fatalf("L2 = %+v (%+v), want Served", obs.Face, obs.Face.Probes)
	}
	if len(obs.Face.Probes) != 2 {
		t.Fatalf("probes = %+v, want one per mount", obs.Face.Probes)
	}
	for _, p := range obs.Face.Probes {
		if p.Detail != "" {
			t.Fatalf("probe %q carries a fault detail: %s", p.Name, p.Detail)
		}
	}
	if obs.Plan.Outcome != PlanMatch {
		t.Fatalf("L3 = %+v, want Match", obs.Plan)
	}
	if obs.Availability != storage.AvailabilityAvailable {
		t.Fatalf("availability = %s, want Available", obs.Availability)
	}
}

func TestObserveAbsentGeneration(t *testing.T) {
	in, _ := observeInput(t)
	// live = nil:确证负,且不做外部探测(归属纪律)。
	obs, err := Observe(context.Background(), nil, nil, in, observeProbe())
	if err != nil {
		t.Fatal(err)
	}
	if obs.Loaded.Outcome != GenerationAbsent {
		t.Fatalf("L1 = %+v, want Absent", obs.Loaded)
	}
	if obs.Face.Outcome != FaceNotServed {
		t.Fatalf("L2 = %+v, want NotServed", obs.Face)
	}
	if !strings.Contains(obs.Face.Detail, "no external probe") {
		t.Fatalf("L2 detail must record the attribution discipline: %s", obs.Face.Detail)
	}
	if obs.Plan.Outcome != PlanUnknown {
		t.Fatalf("L3 = %+v, want Unknown (nothing loaded to re-emit)", obs.Plan)
	}
	// 折叠纪律:任一轴 Unknown → Unknown(不可观察≠健康),保守优先。
	if obs.Availability != storage.AvailabilityUnknown {
		t.Fatalf("availability = %s, want Unknown (an unknown L3 axis dominates)", obs.Availability)
	}
}

func TestObserveDeadServeLoop(t *testing.T) {
	in, _ := observeInput(t)
	srv, err := compileGeneration(in, testCreds{"alice": "alice-观察面-口令"})
	if err != nil {
		t.Fatal(err)
	}
	// 从未 Start:Serve 循环不存在(确证负),身份自证仍在。
	obs, err := Observe(context.Background(), nil, srv, in, observeProbe())
	if err != nil {
		t.Fatal(err)
	}
	if obs.Loaded.Outcome != GenerationAbsent || obs.Face.Outcome != FaceNotServed {
		t.Fatalf("L1/L2 = %+v / %+v, want Absent/NotServed", obs.Loaded, obs.Face)
	}
	if obs.Plan.Outcome != PlanMatch {
		t.Fatalf("L3 = %+v, want Match (the handle carries this generation's body)", obs.Plan)
	}
}

func TestObserveWrongGeneration(t *testing.T) {
	in, _ := observeInput(t)
	other := in
	other.Endpoint.Port = 9000
	otherArt, err := Render(other)
	if err != nil {
		t.Fatal(err)
	}
	// bind-then-close:占过即放的回环端口必拒(TestObserveRefusedFace 同款
	// 确定性做法;旧 addr 127.0.0.1:1 的「几乎必拒」假设在宿主占用端口 1
	// 时变假红,naslo-iqp6)。refused 属确证负。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusedAddr := ln.Addr().String()
	ln.Close()
	face := fakeFace{digest: otherArt.Digest, body: otherArt.Body, alive: true, addr: refusedAddr}
	obs, err := Observe(context.Background(), nil, face, in, observeProbe())
	if err != nil {
		t.Fatal(err)
	}
	if obs.Loaded.Outcome != GenerationAbsent || !strings.Contains(obs.Loaded.Detail, "different generation") {
		t.Fatalf("L1 = %+v, want Absent with generation-mismatch detail", obs.Loaded)
	}
	if obs.Face.Outcome != FaceNotServed {
		t.Fatalf("L2 = %+v, want NotServed (refused port)", obs.Face)
	}
	if obs.Plan.Outcome != PlanDrift {
		t.Fatalf("L3 = %+v, want Drift", obs.Plan)
	}
}

func TestObserveUndecidedFace(t *testing.T) {
	in, _ := observeInput(t)
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	// 接受连接但永不应答的监听者:探测在预算内不判定 → Unknown。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn // held open, never answered
		}
	}()
	face := fakeFace{digest: art.Digest, body: art.Body, alive: true, addr: ln.Addr().String()}
	client := &http.Client{Timeout: 300 * time.Millisecond}
	obs, err := Observe(context.Background(), client, face, in, observeProbe())
	if err != nil {
		t.Fatal(err)
	}
	if obs.Face.Outcome != FaceUnknown {
		t.Fatalf("L2 = %+v (%+v), want Unknown", obs.Face, obs.Face.Probes)
	}
	if obs.Availability != storage.AvailabilityUnknown {
		t.Fatalf("availability = %s, want Unknown (unobservable is not healthy)", obs.Availability)
	}
}

func TestObserveRefusedFace(t *testing.T) {
	in, _ := observeInput(t)
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	// 关闭的端口:ECONNREFUSED → 正面负证据。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	face := fakeFace{digest: art.Digest, body: art.Body, alive: true, addr: addr}
	obs, err := Observe(context.Background(), nil, face, in, observeProbe())
	if err != nil {
		t.Fatal(err)
	}
	if obs.Face.Outcome != FaceNotServed {
		t.Fatalf("L2 = %+v, want NotServed", obs.Face)
	}
	found := false
	for _, p := range obs.Face.Probes {
		if strings.Contains(p.Detail, "connection refused") {
			found = true
		}
	}
	if !found {
		t.Fatalf("probes must carry the refused fact: %+v", obs.Face.Probes)
	}
}

// TestProbeMountFaceAxisMatrix:写轴探测的判定矩阵——脚本化 handler 给出
// 计划内外的应答,钉死 enforce/reached-fs 的映射。
func TestProbeMountFaceAxisMatrix(t *testing.T) {
	statuses := map[string]int{}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(statuses[r.Method])
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go srv.Serve(ln)
	base := "http://" + ln.Addr().String()
	client := &http.Client{Timeout: 2 * time.Second}

	cases := []struct {
		name        string
		readOnly    bool
		mkcol       int
		wantFault   string
		wantNoFault bool
	}{
		{name: "ro enforced", readOnly: true, mkcol: http.StatusForbidden, wantNoFault: true},
		{name: "ro not enforced (wrapper absent)", readOnly: true, mkcol: http.StatusMethodNotAllowed,
			wantFault: "write refusal is not enforced"},
		{name: "rw without wrapper", readOnly: false, mkcol: http.StatusMethodNotAllowed, wantNoFault: true},
		{name: "rw with a ro refusal sitting on it", readOnly: false, mkcol: http.StatusForbidden,
			wantFault: "read-only refusal sits on the plan"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			statuses["PROPFIND"] = http.StatusMultiStatus
			statuses["MKCOL"] = tc.mkcol
			p := probeMountFace(context.Background(), client, base, managedMount{Name: "docs", ReadOnly: tc.readOnly}, ProbeCredential{})
			switch {
			case tc.wantNoFault && (p.Detail != "" || p.Verdict != ProbePositive):
				t.Fatalf("probe = %+v, want a clean positive", p)
			case tc.wantFault != "" && !strings.Contains(p.Detail, tc.wantFault):
				t.Fatalf("probe = %+v, want fault %q", p, tc.wantFault)
			}
		})
	}
	t.Run("propfind 404 is a missing mount", func(t *testing.T) {
		statuses["PROPFIND"] = http.StatusNotFound
		p := probeMountFace(context.Background(), client, base, managedMount{Name: "docs"}, ProbeCredential{})
		if !strings.Contains(p.Detail, "absent from the protocol face") {
			t.Fatalf("probe = %+v, want the absent fact", p)
		}
	})
	t.Run("propfind odd status is undecided", func(t *testing.T) {
		statuses["PROPFIND"] = http.StatusInsufficientStorage
		p := probeMountFace(context.Background(), client, base, managedMount{Name: "docs"}, ProbeCredential{})
		if !strings.HasPrefix(p.Detail, "undecided") {
			t.Fatalf("probe = %+v, want undecided", p)
		}
	})
}

func TestFoldAvailabilityMatrix(t *testing.T) {
	cases := []struct {
		name string
		l1   L1Outcome
		l2   L2Outcome
		l3   L3Outcome
		want string
	}{
		{"all positive", GenerationLoaded, FaceServed, PlanMatch, storage.AvailabilityAvailable},
		{"unknown face dominates", GenerationLoaded, FaceUnknown, PlanMatch, storage.AvailabilityUnknown},
		{"unknown plan dominates", GenerationLoaded, FaceServed, PlanUnknown, storage.AvailabilityUnknown},
		{"absent generation", GenerationAbsent, FaceServed, PlanMatch, storage.AvailabilityUnavailable},
		{"face not served", GenerationLoaded, FaceNotServed, PlanMatch, storage.AvailabilityUnavailable},
		{"plan drift", GenerationLoaded, FaceServed, PlanDrift, storage.AvailabilityUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FoldAvailability(tc.l1, tc.l2, tc.l3); got != tc.want {
				t.Fatalf("FoldAvailability(%s,%s,%s) = %s, want %s", tc.l1, tc.l2, tc.l3, got, tc.want)
			}
		})
	}
}

func TestObserveRejectsBadInput(t *testing.T) {
	in, _ := observeInput(t)
	in.Mounts[0].Name = "a/b"
	_, err := Observe(context.Background(), nil, nil, in, observeProbe())
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("observe with an illegal name = %v, want typed 422 before any evidence", err)
	}
}

// TestServerLoadedFaceContract:Server 的 LoadedFace 三件套返回的就是渲染
// 产物(digest 是确认基线锚)。
func TestServerLoadedFaceContract(t *testing.T) {
	in, _ := observeInput(t)
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := compileGeneration(in, testCreds{"alice": "alice-观察面-口令"})
	if err != nil {
		t.Fatal(err)
	}
	if srv.LoadedDigest() != art.Digest || srv.LoadedBody() != art.Body {
		t.Fatal("the server's self-attested identity is not the rendered artifact")
	}
	if srv.Alive() {
		t.Fatal("a compiled-but-unstarted server must not report alive")
	}
	if srv.Addr() != "" {
		t.Fatal("an unstarted server has no bound address")
	}
	// 汇编完整性:mount 集与输入一致且按名排序。
	got := srv.Mounts()
	if len(got) != len(in.Mounts) || got[0].Name != "docs" || got[1].Name != "影视库" {
		t.Fatalf("mounts = %+v", got)
	}
}

// TestObserveErrorPinning:证据通道的 transport 错误折叠必须区分
// refused 与 undecided(正面负证据永不冒充,负证据永不冒充未知)。
func TestObserveErrorPinning(t *testing.T) {
	if got := probeErrDetail(syscallLikeRefused()); !strings.Contains(got, "connection refused") {
		t.Fatalf("refused folded as %q, want the positive-negative wording", got)
	}
	if got := probeErrDetail(errors.New("i/o timeout")); !strings.HasPrefix(got, "undecided") {
		t.Fatalf("timeout folded as %q, want undecided", got)
	}
	// verdict 与 detail 同锁步(naslo-klu:结局是显式数据,不是前缀约定)。
	if v := probeErrVerdict("connection refused (no listener at the face)"); v != ProbeNegative {
		t.Fatalf("refused verdict = %s, want negative", v)
	}
	if v := probeErrVerdict("undecided: i/o timeout"); v != ProbeUndecided {
		t.Fatalf("undecided verdict = %s, want undecided", v)
	}
}

// syscallLikeRefused builds an ECONNREFUSED-shaped error chain without
// dialing a real port (the probe folds via errors.Is).
var errRefused = syscall.ECONNREFUSED

func syscallLikeRefused() error {
	return &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", errRefused)}
}

// TestParsePlanDriftedAuthzWordIsStillDrift:授权词在语法上只认四态(渲染
// 器只会发射这四个),未知词是解析拒绝——证据层把解析拒绝如实折成 Drift
// (漂移是证据事实,不是 422);授权面的漂移因此从不静默通过(naslo-klu ④)。
func TestParsePlanDriftedAuthzWordIsStillDrift(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	drifted := strings.Replace(art.Body, "authz docs alice RW", "authz docs alice RWX", 1)
	if _, perr := parsePlan(drifted); perr == nil {
		t.Fatal("a drifted authz word must not parse (the renderer never emits one)")
	}
	r := CompareLoaded(art, drifted)
	if r.Outcome != PlanDrift || !strings.Contains(r.Diagnosis, "no longer parses") {
		t.Fatalf("= %+v, want Drift with the parse diagnosis", r)
	}
	// 行缺失的漂移同理:抹掉一行 authz(每个 mount 仍保有行,语法完整),
	// 重发射 digest 不再全等——授权面的缺失是漂移,不是语法事故。
	rowless := strings.Replace(art.Body, "authz docs mallory DENY\n", "", 1)
	if _, perr := parsePlan(rowless); perr != nil {
		t.Fatalf("a plan whose mounts each keep rows must still parse: %v", perr)
	}
	r2 := CompareLoaded(art, rowless)
	if r2.Outcome != PlanDrift || !strings.Contains(r2.Diagnosis, "does not carry this generation") {
		t.Fatalf("row-stripped body = %+v, want Drift with the generation-mismatch diagnosis", r2)
	}
}

// TestObserveWithoutProbeCredentialsIsHonestUnknown:探测凭据未接线时,
// 授权面如实 401,L2 折叠 Unknown(不可观察 ≠ 健康),绝不虚标 served
// (ProbeCredential 合同的负面钉测)。
func TestObserveWithoutProbeCredentialsIsHonestUnknown(t *testing.T) {
	in, _ := observeInput(t)
	srv, err := compileGeneration(in, testCreds{"alice": "alice-观察面-口令"})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop(context.Background())
	obs, err := Observe(context.Background(), nil, srv, in, ProbeCredential{})
	if err != nil {
		t.Fatal(err)
	}
	if obs.Face.Outcome != FaceUnknown {
		t.Fatalf("L2 without probe credentials = %+v, want Unknown (the face is alive; the probe just cannot cross the gate)", obs.Face)
	}
	for _, p := range obs.Face.Probes {
		if p.Verdict != ProbeUndecided || !strings.Contains(p.Detail, "401") {
			t.Fatalf("probe %q = %+v, want an undecided 401 fact", p.Name, p)
		}
	}
	if obs.Availability != storage.AvailabilityUnknown {
		t.Fatalf("availability = %s, want Unknown", obs.Availability)
	}
}
