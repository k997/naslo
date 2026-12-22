package managercore

// sharingwiring_webdav_test.go — WebDAV 生产面在 Manager 的装配级钉测
// (naslo-ha7bc;harness 形状照 sharingwiring_ftpsftp_test.go:真 sqlite 完
// 整迁移链 + fake Core 通道,本票只钉假体,真机两进程实测归 VM/验收):
//   - 装配:登记行(pin- 形状 / Confirmed / NASCreated / marker = 端点标签,
//     指纹判据)、受控目录 <dataDir>/webdav(0700)、同端点重装配复认同一
//     身份、端点变更 = 新登记(旧行留给显式退场)、凭据核验通道缺席装配
//     期 typed 拒绝。
//   - mount 派生:Enabled WEBDAV binding × Core folder 事实 × protocol-
//     access 投影(WEBDAV 词门)→ MountSpec(Name/宿主路径/只读轴/逐主体
//     行);封闭键表外配置 typed 拒绝;悬挂台账行 fail-closed;预检零副
//     作用;腿的协议 token 与回执投影。
//   - Basic 核验通道三态:200 正面 / 401 负面(typed UNAUTHORIZED 信封)/
//     通道失效(SERVER_BUSY,含失联与非信封 401 两形)。
//   - serving 全链:probe 凭据接线(装配生产面不接线,测试经 Control 缝
//     显式供给)→ Reconcile serving → 基线落库;真 HTTP:正确凭据 207、
//     坏口令 401、已认证无授权行 403;Core 通道失效 → 同一凭据也 401
//     (fail-closed,绝不放行)。

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/webdav"
	"naslo/internal/sqlite"
)

// ── fake Core:webdav-auth 端点的替身(契约钉 servicewebdavauth.go)─────

// fakeWebdavAuthPlane 是 Core 侧 WebDAV Basic 凭据核验端点的替身:信封形
// 状逐字钉 contentcore/servicewebdavauth.go 的三态词形(200 {"authenticated":
// true} / 401 UNAUTHORIZED typed 信封 / 503 SERVER_BUSY typed 信封)。同构
// 锚定纪律与 fakeCorePlane 相同(替身与真实对端同构,不允许自建契约);
// 真实面形状由 contentcore 的 servicewebdavauth_test.go 独立钉死。
type fakeWebdavAuthPlane struct {
	mu sync.Mutex
	// users 是可核验的凭据对(username → password;缺席主体 = 域内负面)。
	users map[string]string
	// undecidable 是「核验面缺席」模式(503 SERVER_BUSY typed 信封)。
	undecidable bool
	// rawUnauthorized 是「非信封 401」模式(通道上的异常形状,折算
	// SERVER_BUSY 而不是负面)。
	rawUnauthorized bool
}

func (f *fakeWebdavAuthPlane) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+coreWebdavAuthPath, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case f.undecidable:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"SERVER_BUSY","message":"fake core: the identity credential face is unavailable"}}`))
			return
		case f.rawUnauthorized:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`not-a-typed-envelope`))
			return
		}
		var doc struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := mustDecodeForTest(raw, &doc); err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":{"code":"SCHEMA_INVALID","message":"fake core: malformed body"}}`))
			return
		}
		if pw, ok := f.users[doc.Username]; ok && pw == doc.Password {
			_, _ = w.Write([]byte(`{"authenticated":true}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"fake core: the webdav credential pair was not accepted"}}`))
	})
	return mux
}

// ── 装配:真实 Manager 库 + fake Core 通道(sharing 事实 ⊕ webdav-auth)──

// webdavTestEnv 是 WebDAV 面竖切的装配事实(面、Core 替身、auth 替身与
// 通道服务器;关闭 server 即「通道失效」的确定性机械)。
type webdavTestEnv struct {
	face    *webdavFace
	db      *sqlite.DB
	core    *fakeCorePlane
	auth    *fakeWebdavAuthPlane
	server  *httptest.Server
	port    int
	dataDir string
}

// webdavFreePort 预约一个空闲回环端口(plan 端点是显式事实;不钉 8080,
// 避免与并行负载争抢固定端口)。
func webdavFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve a loopback port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// assembleWebDAVForTest 构造 WebDAV 面竖切:真 Manager 库 + fake Core
// (sharing 事实子树 + webdav-auth 端点,同一服务器同一令牌门)+ 临时受
// 控目录;监听用预约的空闲回环端口。closeServer 关闭通道服务器后,一切
// 核验都必须 fail-closed(确定性通道失效机械)。
func assembleWebDAVForTest(t *testing.T) *webdavTestEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	core := &fakeCorePlane{token: testServiceToken, folders: map[string][]CoreFolder{}}
	core.accessRows = map[string][]CoreProtocolAccessRow{}
	dataRoot := t.TempDir()
	shareDir := filepath.Join(dataRoot, "media")
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	core.roots = []CoreRoot{{
		UID: testRootUID, Name: "vault", Path: dataRoot,
		Provider: "fslocal", Status: "Managed", Availability: "Available",
	}}
	core.folders[testRootUID] = []CoreFolder{{
		UID: testFolderUID, RootUID: testRootUID, Name: "media", Path: "media",
		ReadOnly: false, EntityVersion: 1,
	}}
	auth := &fakeWebdavAuthPlane{users: map[string]string{}}
	outer := http.NewServeMux()
	outer.Handle(coreWebdavAuthPath, auth.handler())
	outer.Handle("/api/v1/service/", core.handler())
	srv := httptest.NewServer(outer)
	t.Cleanup(srv.Close)
	coreClient, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	port := webdavFreePort(t)
	face, err := assembleWebDAVFace(ctx, db, coreClient, dir, &WebDAVConfig{Address: "127.0.0.1", Port: port})
	if err != nil {
		t.Fatalf("assembleWebDAVFace: %v", err)
	}
	t.Cleanup(face.Shutdown)
	return &webdavTestEnv{face: face, db: db, core: core, auth: auth, server: srv, port: port, dataDir: dir}
}

// mustDecodeForTest 是替身请求体的严格解码(通道契约的形状半边)。
func mustDecodeForTest(raw []byte, v any) error {
	return jsonx.DecodeStrict(raw, v)
}

// coreRootPathForWebDAVTest 读替身里测试根资源的宿主路径(路径是 core
// roots 事实的一部分;读在锁内)。
func coreRootPathForWebDAVTest(env *webdavTestEnv) string {
	env.core.mu.Lock()
	defer env.core.mu.Unlock()
	for _, r := range env.core.roots {
		if r.UID == testRootUID {
			return r.Path
		}
	}
	return ""
}

// mustWEBDAVBindingSpec 构造一条挂接输入(挂接面的归一后词形直接喂台账
// 插入,与 mustSFTPBindingSpec 同形)。
func mustWEBDAVBindingSpec(t *testing.T, shareName string) sharing.BindingSpec {
	t.Helper()
	return sharing.BindingSpec{Protocol: "WEBDAV", ShareName: shareName, AccessSemantics: "NATIVE"}
}

// ── 装配钉测 ─────────────────────────────────────────────────────────

// TestManagerWebDAVAssemblyRegistersInstance:装配落恰一条 webdav 登记
// (pin- 形状 / Confirmed / NASCreated / marker = 端点标签 / 指纹 = 端点
// ⊕ UID),受控目录在场;同端点重装配复认同一身份;端点变更 = 新登记,
// 旧行留给显式退场。
func TestManagerWebDAVAssemblyRegistersInstance(t *testing.T) {
	env := assembleWebDAVForTest(t)
	ctx := context.Background()

	recs, err := instance.List(ctx, env.db)
	if err != nil {
		t.Fatalf("instance.List: %v", err)
	}
	var rec *instance.Record
	for i := range recs {
		if recs[i].Provider == webdav.ProviderKind {
			if rec != nil {
				t.Fatal("the assembly must register exactly one webdav instance, got several")
			}
			rec = &recs[i]
		}
	}
	if rec == nil {
		t.Fatal("no webdav registration landed at assembly")
	}
	if rec.UID != env.face.uid {
		t.Fatalf("registration uid = %q, want the face's uid %q", rec.UID, env.face.uid)
	}
	if !strings.HasPrefix(rec.UID, "pin-") || len(rec.UID) != 26 {
		t.Fatalf("registration uid = %q, want the pin-* 26-character registry shape", rec.UID)
	}
	if rec.IdentityState != instance.StateConfirmed || rec.Creation != instance.CreationNASCreated {
		t.Fatalf("registration = %+v, want Confirmed/NASCreated", rec)
	}
	label := net.JoinHostPort("127.0.0.1", strconv.Itoa(env.port))
	if rec.CreationMarker != label {
		t.Fatalf("creation marker = %q, want the endpoint label %q", rec.CreationMarker, label)
	}
	fp, err := webdav.InstanceFingerprint("127.0.0.1", env.port, rec.UID)
	if err != nil {
		t.Fatalf("InstanceFingerprint: %v", err)
	}
	if rec.BackendIdentity != fp {
		t.Fatalf("backend identity = %q, want the endpoint⊕uid fingerprint %q", rec.BackendIdentity, fp)
	}
	// 受控目录形状:<DataDir>/webdav(0700;进程内形态零文件产物)。
	stateDir := filepath.Join(env.dataDir, webdavStateDirName)
	if fi, serr := os.Stat(stateDir); serr != nil || !fi.IsDir() {
		t.Fatalf("controlled instance directory %s missing: %v", stateDir, serr)
	} else if fi.Mode().Perm() != 0o700 {
		t.Fatalf("controlled instance directory mode = %o, want 0700", fi.Mode().Perm())
	}

	// 同端点重装配:登记行指纹全等 = 同一监听面复认同一身份。
	again, err := assembleWebDAVFace(ctx, env.db, env.face.core, env.dataDir,
		&WebDAVConfig{Address: "127.0.0.1", Port: env.port})
	if err != nil {
		t.Fatalf("re-assembly at the same endpoint: %v", err)
	}
	defer again.Shutdown()
	if again.uid != env.face.uid {
		t.Fatalf("same-endpoint re-assembly minted a new identity %s, want %s", again.uid, env.face.uid)
	}

	// 端点变更 = 不同监听面 = 新登记(旧行不被装配代答退场)。
	changed, err := assembleWebDAVFace(ctx, env.db, env.face.core, env.dataDir,
		&WebDAVConfig{Address: "127.0.0.1", Port: webdavFreePort(t)})
	if err != nil {
		t.Fatalf("re-assembly at a changed endpoint: %v", err)
	}
	defer changed.Shutdown()
	if changed.uid == env.face.uid {
		t.Fatal("an endpoint change must mint a new registration identity (a different listener face)")
	}
}

// TestManagerWebDAVAssemblyRequiresCredentialChannel:凭据核验通道缺席
// (core nil)或库缺席 = 装配期 typed 拒绝——没有核验缝的面无法认证任何
// 人,fail-closed 的诚实形状是不服务(装配不留半个事实)。
func TestManagerWebDAVAssemblyRequiresCredentialChannel(t *testing.T) {
	env := assembleWebDAVForTest(t)
	ctx := context.Background()

	if _, err := assembleWebDAVFace(ctx, nil, env.face.core, env.dataDir, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil db err = %v, want typed INTERNAL", err)
	}
	if _, err := assembleWebDAVFace(ctx, env.db, nil, env.dataDir, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil core channel err = %v, want typed INTERNAL (the Basic face refuses to serve without a verifier)", err)
	}
	if _, err := assembleWebDAVFace(ctx, env.db, env.face.core, "  ", nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("empty dataDir err = %v, want typed INTERNAL", err)
	}
}

// ── mount 派生钉测 ───────────────────────────────────────────────────

// TestManagerWebDAVBindingDrivesMountDerivation:Enabled WEBDAV binding ×
// Core folder 事实 × protocol-access 投影 → MountSpec;封闭键表外配置
// typed 拒绝;悬挂台账行 fail-closed;预检零副作用;腿的协议 token、
// dry-run 与回执投影。
func TestManagerWebDAVBindingDrivesMountDerivation(t *testing.T) {
	env := assembleWebDAVForTest(t)
	ctx := context.Background()
	env.core.mu.Lock()
	env.core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	env.core.mu.Unlock()

	inLedger, _, err := insertManagerBinding(ctx, env.db, testFolderUID, mustWEBDAVBindingSpec(t, "media-webdav"))
	if err != nil {
		t.Fatalf("insert webdav binding: %v", err)
	}
	in, err := env.face.renderInput(ctx)
	if err != nil {
		t.Fatalf("renderInput: %v", err)
	}
	if len(in.Mounts) != 1 {
		t.Fatalf("render input mounts = %+v, want exactly one", in.Mounts)
	}
	mount := in.Mounts[0]
	if mount.Name != "media-webdav" {
		t.Fatalf("mount name = %q, want the binding's share name", mount.Name)
	}
	wantPath := filepath.Join(coreRootPathForWebDAVTest(env), "media")
	if mount.Path != wantPath {
		t.Fatalf("mount path = %q, want the core root path joined with the folder path %q", mount.Path, wantPath)
	}
	if mount.ReadOnly {
		t.Fatal("the fixture folder is writable; the mount must not plan read-only")
	}
	if len(mount.Access) != 1 || mount.Access[0].Principal != "boss" || mount.Access[0].Access != rights.DisplayReadWrite {
		t.Fatalf("mount access rows = %+v, want exactly boss/RW", mount.Access)
	}
	if in.Endpoint.Address != "127.0.0.1" || in.Endpoint.Port != env.port {
		t.Fatalf("render input endpoint = %s:%d, want the deployment listener", in.Endpoint.Address, in.Endpoint.Port)
	}

	// 封闭键表为空:键表外配置 typed 拒绝(渲染一个缩水的导出是 fail-open)。
	withConfig := sharing.Binding{UID: "shb-test", ShareName: "media-webdav", ConfigJSON: `{"guest":true}`}
	if _, err := webdavMountSpec(withConfig, wantPath, false, mount.Access); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("config-carrying binding err = %v, want typed SCHEMA_INVALID", err)
	}

	// 悬挂台账行:Core 侧 folder 已不在 Active 集 → 渲染输入 typed 拒绝
	// (点名行,fail-closed)。
	env.core.dropFolder(testFolderUID)
	if _, err := env.face.renderInput(ctx); !errs.Is(err, errs.CodeSchemaInvalid) || !strings.Contains(err.Error(), testFolderUID) {
		t.Fatalf("dangling render err = %v, want the typed refusal naming the stale binding's folder", err)
	}

	// 预检零副作用(在悬挂事实修复后):prospective binding 过纯渲染,
	// 台账仍单行(预检不落库)。
	env.core.mu.Lock()
	env.core.folders[testRootUID] = []CoreFolder{{
		UID: testFolderUID, RootUID: testRootUID, Name: "media", Path: "media",
		ReadOnly: false, EntityVersion: 1,
	}}
	env.core.mu.Unlock()
	prospective := sharing.Binding{FolderUID: testFolderUID, Protocol: sharingProtocolWebDAV, ShareName: "media-wd2", AccessSemantics: "NATIVE"}
	folder := sharing.Folder{UID: testFolderUID, Name: "media", SpaceUID: testRootUID, Path: "media", Status: sharing.FolderActive}
	if err := env.face.PreflightBindingRender(ctx, folder, prospective); err != nil {
		t.Fatalf("prospective preflight: %v", err)
	}
	// 在册且已 Enabled 的行:已在渲染输入中(幂等 enable)走当前事实集,
	// 不重复注入(重名会被纯渲染误拒)。
	if err := env.face.PreflightBindingRender(ctx, folder, inLedger); err != nil {
		t.Fatalf("in-ledger (idempotent enable) preflight: %v", err)
	}
	var n int
	if err := env.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT COUNT(*) FROM share_bindings").Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("share_bindings count = %d (%v), want 1 (the preflight is side-effect free)", n, err)
	}

	// 腿:协议 token、dry-run 透传、回执投影(词汇外状态降格 unknown)。
	leg := webdavBindingLeg{f: env.face}
	if got := leg.Protocol(); got != sharingProtocolWebDAV {
		t.Fatalf("leg protocol = %q, want WEBDAV", got)
	}
	if err := leg.PreflightBindingRender(ctx, folder, prospective); err != nil {
		t.Fatalf("leg preflight: %v", err)
	}
	receipt, err := leg.Reconcile(ctx)
	if err != nil {
		t.Fatalf("leg Reconcile: %v", err)
	}
	// 生产装配不接线探测凭据:带 mount 的面 L2 如实 Unknown(不可观察 ≠
	// 健康),归一回执如实 unknown——不冒充 served。
	if receipt.State == "served" {
		t.Fatal("the leg must not report served without the serving verdict (L2 stays Unknown with no probe credentials)")
	}
	if projectWebDAVApplyReceipt(webdav.ApplyReceipt{State: "bogus"}).State != "unknown" {
		t.Fatal("an out-of-vocabulary apply state must degrade to unknown (fail-closed)")
	}
}

// ── Basic 凭据核验通道钉测 ───────────────────────────────────────────

// TestManagerWebDAVCredentialChannelThreeStates:200 正面 / 401 负面
// (typed UNAUTHORIZED 信封)/ 通道失效(SERVER_BUSY:失联、503 信封、非
// 信封 401 三形都折算 fail-closed)。
func TestManagerWebDAVCredentialChannelThreeStates(t *testing.T) {
	env := assembleWebDAVForTest(t)
	ctx := context.Background()
	env.auth.mu.Lock()
	env.auth.users["boss"] = "pw-boss"
	env.auth.mu.Unlock()

	if ok, err := env.face.core.VerifyWebDAVBasic(ctx, "boss", "pw-boss"); err != nil || !ok {
		t.Fatalf("positive pair: ok=%t err=%v, want (true, nil)", ok, err)
	}
	if ok, err := env.face.core.VerifyWebDAVBasic(ctx, "boss", "wrong"); err != nil || ok {
		t.Fatalf("negative pair: ok=%t err=%v, want (false, nil) — the identity domain's verdict, not a channel failure", ok, err)
	}
	if ok, err := env.face.core.VerifyWebDAVBasic(ctx, "nobody", "pw"); err != nil || ok {
		t.Fatalf("unknown principal: ok=%t err=%v, want (false, nil) (same refusal shape, anti-enumeration)", ok, err)
	}
	// 核验面缺席(503 typed 信封):通道失效,折算 SERVER_BUSY。
	env.auth.mu.Lock()
	env.auth.undecidable = true
	env.auth.mu.Unlock()
	if ok, err := env.face.core.VerifyWebDAVBasic(ctx, "boss", "pw-boss"); ok || !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("unavailable face: ok=%t err=%v, want (false, SERVER_BUSY)", ok, err)
	}
	// 非信封 401(通道上的异常形状):不是身份域裁决,折算 SERVER_BUSY。
	env.auth.mu.Lock()
	env.auth.undecidable = false
	env.auth.rawUnauthorized = true
	env.auth.mu.Unlock()
	if ok, err := env.face.core.VerifyWebDAVBasic(ctx, "boss", "pw-boss"); ok || !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("unpinned 401: ok=%t err=%v, want (false, SERVER_BUSY)", ok, err)
	}
	// 失联:通道服务器关闭后一切核验 SERVER_BUSY。
	env.server.Close()
	if ok, err := env.face.core.VerifyWebDAVBasic(ctx, "boss", "pw-boss"); ok || !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("core unreachable: ok=%t err=%v, want (false, SERVER_BUSY)", ok, err)
	}
}

// TestManagerWebDAVCredentialFaceFailsClosed:布尔缝对一切错误拒闭——通道
// 失效折算成拒证(provider 的 authorizedFace 对拒证应答 401),绝不放行。
func TestManagerWebDAVCredentialFaceFailsClosed(t *testing.T) {
	env := assembleWebDAVForTest(t)
	env.auth.mu.Lock()
	env.auth.users["boss"] = "pw-boss"
	env.auth.mu.Unlock()
	face := webdavCredentialFace{core: env.face.core}
	if !face.VerifyBasic("boss", "pw-boss") {
		t.Fatal("a positive pair must pass the boolean seam")
	}
	if face.VerifyBasic("boss", "wrong") {
		t.Fatal("a negative verdict must be refused")
	}
	env.auth.mu.Lock()
	env.auth.undecidable = true
	env.auth.mu.Unlock()
	if face.VerifyBasic("boss", "pw-boss") {
		t.Fatal("a channel failure must be refused fail-closed (never allowed through)")
	}
	if (webdavCredentialFace{core: nil}).VerifyBasic("boss", "pw-boss") {
		t.Fatal("a missing channel must be refused fail-closed")
	}
}

// ── serving 全链钉测 ─────────────────────────────────────────────────

// TestManagerWebDAVServingChainAuthorizationAndFailClosed:probe 凭据经
// Control 缝显式供给(测试场景;生产装配不发明)→ Enabled WEBDAV binding
// × Core 授权行 → Reconcile serving → 基线落库;真 HTTP 面上:正确凭据
// PROPFIND 207、坏口令 401、已认证无授权行 403、缺凭据 401;Core 通道失效
// 后同一正确凭据也 401(fail-closed,绝不放行)。
func TestManagerWebDAVServingChainAuthorizationAndFailClosed(t *testing.T) {
	env := assembleWebDAVForTest(t)
	ctx := context.Background()
	env.auth.mu.Lock()
	env.auth.users["boss"] = "pw-boss"
	env.auth.users["grace"] = "pw-grace"
	env.auth.mu.Unlock()
	env.core.mu.Lock()
	env.core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	env.core.mu.Unlock()
	if _, _, err := insertManagerBinding(ctx, env.db, testFolderUID, mustWEBDAVBindingSpec(t, "media-webdav")); err != nil {
		t.Fatalf("insert webdav binding: %v", err)
	}
	// 探测凭据(boss 在授权行上持 RW 行,ProbeCredential 合同;口令经同一
	// Core 核验通道裁决)。
	env.face.ctl.Probe = webdav.ProbeCredential{Principal: "boss", Password: "pw-boss"}

	receipt, err := env.face.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if receipt.State != webdav.StateServing {
		t.Fatalf("receipt state = %s (%s), want serving", receipt.State, receipt.Detail)
	}
	label := net.JoinHostPort("127.0.0.1", strconv.Itoa(env.port))
	if _, found, berr := env.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigWebDAV, label); berr != nil || !found {
		t.Fatalf("managed plan baseline after serving: found=%t err=%v, want the read-back confirmed digest persisted", found, berr)
	}

	base := fmt.Sprintf("http://127.0.0.1:%d", env.port)
	propfind := func(user, pass string) int {
		t.Helper()
		req, err := http.NewRequest("PROPFIND", base+"/media-webdav/", nil)
		if err != nil {
			t.Fatalf("build PROPFIND: %v", err)
		}
		req.Header.Set("Depth", "0")
		if user != "" {
			req.SetBasicAuth(user, pass)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PROPFIND: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode
	}
	if got := propfind("boss", "pw-boss"); got != http.StatusMultiStatus {
		t.Fatalf("PROPFIND with the granted pair = %d, want 207 (the authorization row and the core verdict both hold)", got)
	}
	if got := propfind("boss", "wrong"); got != http.StatusUnauthorized {
		t.Fatalf("PROPFIND with a bad password = %d, want 401", got)
	}
	if got := propfind("grace", "pw-grace"); got != http.StatusForbidden {
		t.Fatalf("PROPFIND as an authenticated principal without a row = %d, want 403 (no-row is fail-closed at the gate)", got)
	}
	if got := propfind("", ""); got != http.StatusUnauthorized {
		t.Fatalf("PROPFIND without credentials = %d, want 401", got)
	}

	// 通道失效 fail-closed:Core 通道关闭后,同一正确凭据也被拒证 → 401
	// (绝不放行;provider 的布尔缝把通道失效折算成拒证)。
	env.server.Close()
	if got := propfind("boss", "pw-boss"); got != http.StatusUnauthorized {
		t.Fatalf("PROPFIND with the granted pair after the channel died = %d, want 401 (fail-closed, never allowed through)", got)
	}
}
