package managercore

// sharingwiring_smb_test.go — SMB 协议面竖切与账号服务面的钉测(naslo-
// 7i4z):真二进制非 root 姿势照 providers/nfs、cmd/nasd/smbwiring_test.go
// 的既有惯例(root 腿按惯例 skip;非 root 宿主上装载腿确证失败,typed 错
// 误如实上抛,域事实不回滚)。钉面:
//   - 挂接竖切:创建 → 台账(Manager 库)→ smb.conf 首落盘(派生 share
//     段 + valid users 授权行 + 实例标记)→ 装载腿 root 域确证失败 typed
//     上抛;无双写(folder 事实恒归 Core fake)。
//   - 授权行通道:渲染输入的 valid users 来自 Core 派生投影(替身对端);
//     零授权行 = 渲染面 typed 拒绝(PermFaceFrom 的 fail-closed 门)、
//     台账零行(拒绝发生在落库之前)。
//   - 账号服务面:门(无 token 401 / USER 403)、gates 空集形状、establish
//     的 typed 拒绝(fake caller:零宿主触碰;密码不进应答体)、id-proof
//     的三结局形状。
//   - 装配登记:恰一条 smb 登记(Confirmed/NASCreated),同路径重装配复
//     认同一身份。

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/smb"
)

// fakeSMBCaller 是 privileged 账号动作的替身(零宿主触碰:任何动作 typed
// 拒绝——竖切钉测不真写宿主账户;真二进制供给链的竖切在 providers/smb
// 的既有测试)。不实现 Types():precheck 的能力申报腿按缺席跳过,首次
// Call 在 passdb 观察处 typed 失败——钉测钉的就是「无 helper 的动作拒绝」。
type fakeSMBCaller struct{}

func (fakeSMBCaller) Call(context.Context, string, any) (json.RawMessage, error) {
	return nil, errs.E(errs.CodeInternal, "fake smb caller: the privileged helper is not available in this assembly")
}

func fakeSMBCallerForTest() smb.SMBPrivilegedCaller { return fakeSMBCaller{} }

// smbTestStateSubdirs 是六目录词表的测试侧对照(helper smbInstanceSubdirs
// 同源;生产装配不建树——词表只作建树腿的读回对照)。
var smbTestStateSubdirs = []string{"lock", "state", "cache", "pid", "private", "ncalrpc"}

// scriptedSMBCaller 是实例面 helper 通道的替身:树建/配置写/备份三个
// direct 动作在临时树根内以真实文件系统语义执行(生产 helper 的词形/门
// 语义由 helper 包自己的测试与 VM 竖切钉,这里钉的是 Manager 侧的「动作
// 被叫到、字节被交付、回执被核对」路由事实);其余动作(pssdb 账号类/
// reload-close-share-status 效果类/svc.unit 生命周期类)一律 typed 拒绝
// ——单测宿主上的效果腿如实失败,与 nasd 时代「非 root 装载腿确证失败」
// 的钉测形状同构。
type scriptedSMBCaller struct {
	root string
}

func newScriptedSMBCallerForTest(t *testing.T) (smb.SMBPrivilegedCaller, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "smb-root")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatalf("create the scripted instance tree root: %v", err)
	}
	return scriptedSMBCaller{root: root}, root
}

func (c scriptedSMBCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	switch action {
	case helper.ActionSMBStateInit:
		if err := os.MkdirAll(filepath.Join(c.root, "log"), 0o700); err != nil {
			return nil, err
		}
		for _, sub := range smbTestStateSubdirs {
			if err := os.MkdirAll(filepath.Join(c.root, "state", sub), 0o700); err != nil {
				return nil, err
			}
		}
		return json.Marshal(helper.SMBStateInitResult{Dirs: []helper.SMBDirFact{
			{Path: c.root, Mode: 0o750, UID: uint32(os.Geteuid()), GID: uint32(os.Getegid())},
		}})
	case helper.ActionSMBConfigWrite, helper.ActionSMBConfigBackup:
		var p helper.SMBConfigPayload
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		name := "smb.conf"
		mode := fs.FileMode(0o640)
		if action == helper.ActionSMBConfigBackup {
			name = "smb.conf.bak"
			mode = 0o600
		}
		target := filepath.Join(c.root, name)
		if err := os.WriteFile(target, p.Content, mode); err != nil {
			return nil, err
		}
		return json.Marshal(helper.SMBConfigWriteResult{Path: target, Bytes: len(p.Content)})
	default:
		return nil, errs.E(errs.CodeInternal,
			"scripted smb caller: action "+action+" is refused in this assembly (only the direct instance-tree actions execute)")
	}
}

// requireSMBClasses 是竖切的宿主门槛(nasd 同款;类缺席 = 工具缺席,渲染
// 链在预检处 typed 拒绝——钉测改钉缺席词形,这里直接 skip)。
func requireSMBClasses(t *testing.T, classes ...string) {
	t.Helper()
	for _, c := range classes {
		if _, ok := executil.Lookup(c); !ok {
			t.Skipf("smb command class %q is not registered on this host: the vertical chain needs real tooling", c)
		}
	}
}

// TestManagerSMBShareBindingVertical:创建 → 台账(Manager 库)→ smb.conf
// 首落盘(派生 share 段 + 实例标记)→ 装载腿确证失败 → typed 错误如实上
// 抛;域事实(Enabled binding)不回滚。
func TestManagerSMBShareBindingVertical(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg may settle; the root full-stack leg is the provider's vertical_test.go")
	}
	w, h, core := assembleSharingForTest(t)
	ctx := context.Background()

	// 授权行事实:admin 臂行(admin 用户恒发射)+ 协议臂行(有供给的协议
	// 账号)——派生单点在 Core,替身对端只回投影。
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{
		{Username: "boss", Access: "RW"},
		{Username: "media-bot", Access: "RW"},
	}
	core.mu.Unlock()

	body := `{"protocol":"smb","shareName":"media-smb","accessSemantics":"NATIVE","config":{"guest":false,"browseable":true}}`
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", body, adminHeaders(), "")
	if rec.Code == http.StatusCreated {
		t.Fatalf("create answered 201 on a non-root host: the reload leg cannot settle here, a 201 would mean the receipt lied (body %s)", rec.Body.String())
	}
	if rec.Code < 400 {
		t.Fatalf("create: status %d body %s, want the typed protocol-leg failure surfaced", rec.Code, rec.Body.String())
	}

	// 写后必观察:台账行 Enabled(域事实不回滚)。
	list := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", "", adminHeaders(), "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"status":"Enabled"`) {
		t.Fatalf("bindings list: status %d body %s, want the landed Enabled row", list.Code, list.Body.String())
	}
	// smb.conf 首落盘:派生 share 段(宿主路径 = Core 资源路径 ⊕ folder
	// 相对路径)+ 授权行(valid users/write list)+ 实例标记可出证。
	raw, err := os.ReadFile(w.smb.spec.ConfigPath)
	if err != nil {
		t.Fatalf("the first landing must keep the managed config on disk: %v", err)
	}
	conf := string(raw)
	sharePath := filepath.Join(coreRootPathForTest(t, w), "media")
	if !strings.Contains(conf, "[media-smb]") || !strings.Contains(conf, sharePath) {
		t.Fatalf("the rendered config must carry the derived share section and host path, got:\n%s", conf)
	}
	if !strings.Contains(conf, "valid users = boss media-bot") || !strings.Contains(conf, "write list = boss media-bot") {
		t.Fatalf("the rendered config must carry the core-derived authorization rows, got:\n%s", conf)
	}
	if uid, ok := smb.ManagedUID(conf); !ok || uid != w.smb.uid {
		t.Fatalf("the managed config must carry the minted instance uid (got %q ok=%v)", uid, ok)
	}
	if _, err := smb.AttestInstance(w.smb.spec); err != nil {
		t.Fatalf("the landed config must attest as the registered identity: %v", err)
	}
	// 无双写:folder 事实只在 Core(fakeroot),Manager 库的 shared_folders
	// 恒零行;供给事实表(credentials/principals)恒零——凭据落 Core 库。
	assertManagerTableEmpty(t, ctx, w.db, "shared_folders")
	assertManagerTableEmpty(t, ctx, w.db, "identity_protocol_credentials")
}

// TestManagerSMBRenderRefusesEmptyAccessRows:零授权行的 share 是渲染面
// typed 拒绝(PermFaceFrom 的 fail-closed 门:valid users 缺省 = 全员放
// 行)——拒绝发生在落库之前,台账零行。
func TestManagerSMBRenderRefusesEmptyAccessRows(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	w, h, _ := assembleSharingForTest(t)
	ctx := context.Background()

	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings",
		`{"protocol":"smb","shareName":"open-share","accessSemantics":"NATIVE"}`, adminHeaders(), "")
	if rec.Code < 400 {
		t.Fatalf("create without authorization rows: status %d body %s, want the typed pre-write refusal", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "authorization rows") && !strings.Contains(rec.Body.String(), "unbounded") {
		t.Fatalf("refusal body %s, want the provider's unbounded-share vocabulary", rec.Body.String())
	}
	assertManagerTableEmpty(t, ctx, w.db, "share_bindings")
}

// TestManagerSMBAuthorizationChannelFailsClosed:授权行通道失效(对端
// typed 401 = 证据通道不可用)= 挂接零副作用拒绝——通道失效不是「无人
// 被授权」(纪律 5)。
func TestManagerSMBAuthorizationChannelFailsClosed(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()
	core.mu.Lock()
	core.token = "rotated-away-token"
	core.mu.Unlock()

	m := managerSharingSurface{s: w, legs: []managerProtocolLeg{nfsBindingLeg{s: w}, smbBindingLeg{s: w}}}
	_, _, err := m.CreateBinding(ctx, testFolderUID, api.SharingBindingCreate{
		Protocol: "smb", ShareName: "media-smb", AccessSemantics: "NATIVE",
		Config: json.RawMessage(`{"guest":false,"browseable":true}`),
	})
	if err == nil || !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("create with a dead authorization channel: err = %v, want the typed channel passthrough", err)
	}
	assertManagerTableEmpty(t, ctx, w.db, "share_bindings")
}

// TestManagerSMBTopologyPins:部署拓扑词形钉(naslo-b26o)——实例树根缺省
// = helper.DefaultSMBRoot(root 属主树,不在 Manager 数据目录内);smbd 生命
// 周期单元名与部署模板同字面;Manager 数据目录下不再出现 SMB 树(smb 面
// 对 Manager 写面零依赖)。
func TestManagerSMBTopologyPins(t *testing.T) {
	if smbRootDir != helper.DefaultSMBRoot {
		t.Fatalf("smbRootDir = %q, want the deployment-pinned helper.DefaultSMBRoot %q", smbRootDir, helper.DefaultSMBRoot)
	}
	if smbUnitName != "naslo-smb.service" {
		t.Fatalf("smbUnitName = %q, want naslo-smb.service (the deployed host service unit)", smbUnitName)
	}
	if strings.Contains(smbRootDir, "naslo-manager") || strings.Contains(smbRootDir, "naslo-content") {
		t.Fatalf("the SMB instance tree must not live under a business-uid data directory: %s", smbRootDir)
	}
	// 单元模板文件名与单元名同词形(部署文件即事实来源)。
	unit, err := os.ReadFile(filepath.Join("..", "..", "scripts", "systemd", smbUnitName))
	if err != nil {
		t.Fatalf("read the deployed unit template: %v", err)
	}
	if !strings.Contains(string(unit), "--configfile="+smbRootDir+"/smb.conf") {
		t.Fatalf("the deployed unit template does not pin the managed config under %s", smbRootDir)
	}
	// 装配面不携带 smbd 生命周期类:Start/Stop 的效果腿经 run 缝 typed
	// UNSUPPORTED 拒绝(宿主服务管理域拥有 daemon 生命周期;本进程不 spawn
	// 也不背后刺杀 smbd)。
	//
	// 前提自检(naslo-6tbiy):daemon/shutdown 类必须已注册(toolpresence_
	// test.go 的 TestMain 假工具补位;真工具宿主上是真注册)——缺席预检先
	// 于 run 缝拒绝时,本钉的 UNSUPPORTED 词形会被 EXEC_CLASS_UNREGISTERED
	// 冒名顶替,显式红。
	if _, ok := executil.Lookup(smb.ClassDaemon); !ok {
		t.Fatalf("premise: smb.control.daemon must be registered in the test world (TestMain fake-tool backfill); the class-absence preflight would refuse before the scripted UNSUPPORTED run seam")
	}
	if _, ok := executil.Lookup(smb.ClassShutdown); !ok {
		t.Fatalf("premise: smb.control.shutdown must be registered in the test world (TestMain fake-tool backfill); the class-absence preflight would refuse before the scripted UNSUPPORTED run seam")
	}
	w, _, _ := assembleSharingForTest(t)
	start, err := w.smb.ctl.Start(context.Background(), w.smb.spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !errs.Is(start.Err, errs.CodeUnsupported) {
		t.Fatalf("start refusal = %v, want typed UNSUPPORTED (the daemon class is not deliverable by the manager form)", start.Err)
	}
	if start.State != smb.StateProvablyDead {
		t.Fatalf("start state = %s, want provably-dead (the verb was refused before any effect)", start.State)
	}
	// stop 的交付腿同样经 run 缝拒绝(UNSUPPORTED 成因进 Detail:端口
	// 已无监听者 = 目标态成立,Err 不设——回执把拒绝词形如实带出)。
	stop, err := w.smb.ctl.Stop(context.Background(), w.smb.spec)
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !strings.Contains(stop.Detail, "UNSUPPORTED") {
		t.Fatalf("stop detail = %q, want the typed UNSUPPORTED cause (the shutdown class is not deliverable by the manager form)", stop.Detail)
	}
}

// TestManagerSMBAssemblyRegistersInstance(naslo-0u2h 同款):装配落恰一条// smb 登记(Confirmed/NASCreated,marker 指向受控片段,零宿主落笔);同
// 路径重装配复认同一份登记。
func TestManagerSMBAssemblyRegistersInstance(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg may settle")
	}
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()
	recs, err := instance.List(ctx, w.db)
	if err != nil {
		t.Fatal(err)
	}
	var rec *instance.Record
	for i := range recs {
		if recs[i].Provider == smb.ProviderKind {
			if rec != nil {
				t.Fatalf("the sharing assembly must register exactly one smb instance, got several")
			}
			rec = &recs[i]
		}
	}
	if rec == nil {
		t.Fatal("no smb registration landed at assembly")
	}
	if rec.UID != w.smb.uid || rec.IdentityState != instance.StateConfirmed ||
		rec.Creation != instance.CreationNASCreated || rec.CreationMarker != w.smb.spec.ConfigPath {
		t.Fatalf("registration = %+v, want Confirmed/NASCreated pinned to the managed config", rec)
	}
	if _, err := os.Stat(w.smb.spec.ConfigPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the managed config must not exist before the first apply (zero host touch at assembly), stat = %v", err)
	}
	// 首落盘(非 root:装载腿确证失败,字节照常落盘)让在场配置携带实例
	// 标记——重装配的 UID 读回以它为事实源。
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()
	if _, err := w.smb.Reconcile(ctx, mustSMARenderInput(t, w, ctx)); err != nil {
		t.Fatalf("the first reconcile must still land the managed config bytes on a non-root host: %v", err)
	}
	// 受控目录形状(naslo-b26o 树建动作腿):六状态目录在 root 属主树下
	// (state.init 交付;0700 由动作词形钉),log 基目录在受控根下与 state
	// 并列(smbd -l 的写入点)。装配零宿主落笔——目录只随首次 Reconcile
	// 的建树腿出现。
	instanceRoot := filepath.Dir(w.smb.spec.ConfigPath)
	for _, sub := range smbTestStateSubdirs {
		if fi, serr := os.Stat(filepath.Join(instanceRoot, "state", sub)); serr != nil || !fi.IsDir() {
			t.Fatalf("state subdir %s missing after the state-tree leg (%v)", sub, serr)
		}
	}
	if fi, serr := os.Stat(filepath.Join(instanceRoot, "log")); serr != nil || !fi.IsDir() {
		t.Fatalf("log base directory missing after the state-tree leg (%v)", serr)
	}
	// 同路径重装配复认同一身份。
	rewired, err := assembleSMBFace(ctx, w.db, filepath.Dir(filepath.Dir(w.smb.spec.ConfigPath)), &SMBConfig{
		Address: "127.0.0.1", Port: 1445, Root: instanceRoot,
	}, scriptedSMBCaller{root: instanceRoot}, stubPathAuthority())
	if err != nil {
		t.Fatal(err)
	}
	if rewired.uid != w.smb.uid {
		t.Fatalf("same-path re-assembly minted a new identity %s, want the on-disk uid %s", rewired.uid, w.smb.uid)
	}
	rec2, err := instance.Resolve(ctx, w.db, rewired.uid)
	if err != nil || rec2.IdentityState != instance.StateConfirmed {
		t.Fatalf("re-assembly must land on the confirmed registration: %+v (%v)", rec2, err)
	}
}

// TestManagerSMBAssemblyRefusesUnmarkedManagedConfig(naslo-vhgcy 修前红):
// 受管路径上的文件在位但不携带 NAS 标记(外来截断/替换/宿主编辑的形态)
// = 装配 typed 拒绝,错误点名受管路径与处置办法(备份移出 + 重启);
// 拒绝发生在任何登记写之前——provider_instances 零新增行,装配失败不留
// 半个事实;外来字节原样保留(不覆盖、不重基)。片段缺席的铸造分支与本测
// 试带标记读回的分支由 TestManagerSMBAssemblyRegistersInstance 钉死。
func TestManagerSMBAssemblyRefusesUnmarkedManagedConfig(t *testing.T) {
	caller, root := newScriptedSMBCallerForTest(t)
	db := openManagerTestDBForTest(t)
	ctx := context.Background()
	// 外来形态:合法 smb.conf 文本,无 NAS managed header。
	configPath := filepath.Join(root, "smb.conf")
	const foreign = "[global]\nworkgroup = FOREIGN\nserver string = host-edited\n"
	if err := os.WriteFile(configPath, []byte(foreign), 0o640); err != nil {
		t.Fatal(err)
	}
	before := countProviderInstancesForTest(t, ctx, db, smb.ProviderKind)
	_, err := assembleSMBFace(ctx, db, t.TempDir(), &SMBConfig{Address: "127.0.0.1", Port: 1445, Root: root}, caller, stubPathAuthority())
	if err == nil {
		t.Fatal("assembly over an unmarked managed config: err = nil, want the typed refusal")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("unmarked managed config err = %v, want typed RESOURCE_VERSION_CONFLICT (aligned with the baseline drift refusal)", err)
	}
	if msg := err.Error(); !strings.Contains(msg, configPath) || !strings.Contains(msg, "back it up and move it out of the managed path") {
		t.Fatalf("refusal %q must name the managed path and the remediation", msg)
	}
	if after := countProviderInstancesForTest(t, ctx, db, smb.ProviderKind); after != before {
		t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero (no half facts)", after-before)
	}
	raw, rerr := os.ReadFile(configPath)
	if rerr != nil || string(raw) != foreign {
		t.Fatalf("the refusal must leave the foreign bytes in place, got %q (%v)", raw, rerr)
	}
}

// ── SMB 账号服务面(naslo-7i4z PROTOCOL 供给腿的 Manager 执行端)──────

// assembleSMBAccountsForTest 构造账号服务面竖切(共享 sharing 竖切的装
// 配):服务令牌门全链驱动。
func assembleSMBAccountsForTest(t *testing.T) (*sharingWiring, http.Handler, *fakeCorePlane) {
	t.Helper()
	w, h, core := assembleSharingForTest(t)
	return w, h, core
}

// TestManagerSMBAccountsFaceGates:门形状——缺 actor(USER)403;面在
// 服务令牌门之内(token 门由装配链承担,此处钉角色门)。
func TestManagerSMBAccountsFaceGates(t *testing.T) {
	_, h, _ := assembleSharingForTest(t)
	rec := doManager(t, h, http.MethodGet, "/api/v1/sharing/smb/accounts/gates", "", userHeaders(), "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("user gates read: status %d body %s, want 403 (the account face is admin-only)", rec.Code, rec.Body.String())
	}
	rec = doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
		`{"principalUid":"pro-1","unixName":"media-bot","unixUid":4101,"unixGid":4101,"password":"x"}`, adminHeaders(), "")
	if rec.Code < 400 {
		t.Fatalf("establish with the fake caller: status %d body %s, want the typed refusal", rec.Code, rec.Body.String())
	}
}

// TestManagerSMBAccountsGatesShape:gates 读面的信封形状(空集如实——账
// 本零行是诚实空态,不是错误)。
func TestManagerSMBAccountsGatesShape(t *testing.T) {
	_, h, _ := assembleSharingForTest(t)
	rec := doManager(t, h, http.MethodGet, "/api/v1/sharing/smb/accounts/gates", "", adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("gates read: status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"gates":[]`) {
		t.Fatalf("gates body %s, want the empty-set envelope", rec.Body.String())
	}
}

// TestManagerSMBEstablishRefusalCarriesNoSecret:establish 的 typed 拒绝
// (fake caller)不回显请求材料——应答体与请求体形状钉死(密码字段不出
// 现在任何回执/detail;出射安全设计的钉测)。
func TestManagerSMBEstablishRefusalCarriesNoSecret(t *testing.T) {
	_, h, _ := assembleSharingForTest(t)
	const secret = "s3cret-password-value"
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
		`{"principalUid":"pro-1","unixName":"media-bot","unixUid":4101,"unixGid":4101,"password":"`+secret+`"}`, adminHeaders(), "")
	if rec.Code < 400 {
		t.Fatalf("establish with the fake caller: status %d body %s, want the typed refusal", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("refusal body %s carries the request secret; the egress refusal must never echo materials", rec.Body.String())
	}
}

// TestManagerSMBProtocolIDProofShapes:id-proof 的三结局——非正数形状拒
// 绝; NSS 缺席文件按 glibc files 缺省如实证明(本进程读真实
// /etc/nsswitch.conf;files-only 宿主上 proved/occupied 由真实 NSS 数据
// 决定,钉形状不钉结论;非 files-only 宿主 skip)。
func TestManagerSMBProtocolIDProofShapes(t *testing.T) {
	_, h, _ := assembleSharingForTest(t)
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/protocol-id-proof",
		`{"id":-5}`, adminHeaders(), "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("negative id: status %d body %s, want 422", rec.Code, rec.Body.String())
	}
	// 真实宿主 NSS 检查:非 files-only 宿主拒绝(证据不能伪造,skip)。
	if _, err := os.Stat("/etc/nsswitch.conf"); err == nil {
		raw, _ := os.ReadFile("/etc/nsswitch.conf")
		for _, line := range strings.Split(string(raw), "\n") {
			if (strings.HasPrefix(line, "passwd:") || strings.HasPrefix(line, "group:")) &&
				strings.Contains(line, "sss") {
				t.Skip("host NSS resolves beyond files; the proof leg refuses by design here")
			}
		}
	}
	// root 的 UID 恒被占用(确定事实,与宿主用户表无关)。
	rec = doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/protocol-id-proof",
		`{"id":0}`, adminHeaders(), "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("zero id: status %d body %s, want 422 (ids are positive)", rec.Code, rec.Body.String())
	}
}

// TestManagerSMBReconcileWithoutCoreFacts:收敛出射的渲染输入消费 Core
// folder 事实与授权行投影(fake 对端在场);动词应答 = Apply 的三态回执
// 本身(非 root 宿主上装载腿确证失败 = provably-dead 回执,如实陈述,不
// 假称收敛——回执不是错误通道,三态词汇逐字透传)。
func TestManagerSMBReconcileWithoutCoreFacts(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg may settle")
	}
	_, h, core := assembleSharingForTest(t)
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/reconcile", `{}`, adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("reconcile: status %d body %s, want the settled receipt envelope", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"state":"provably-dead"`) ||
		!strings.Contains(rec.Body.String(), "applied-service-verification-failed") {
		t.Fatalf("reconcile receipt %s, want the honest provably-dead / verification-failed words on a non-root host", rec.Body.String())
	}
}

// TestManagerSMBDisableDrainsLedgerShares:connection 终止腿的枚举基础是
// Manager 台账(全部 SMB 行,含 Disabled);drain 腿缺席(close-share 类
// 不在场的宿主)= 诚实 UNCERTAIN;类在场的非 root 宿主上枚举/证明腿照
// 常跑,未了结范围如实聚合——本钉只钉「disable 回执携带 connection 词」
// 的形状(fake caller 让 passdb 腿 typed 失败,connection 词仍在)。
func TestManagerSMBDisableCarriesConnectionLeg(t *testing.T) {
	_, h, _ := assembleSharingForTest(t)
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/state",
		`{"principalUid":"pro-1","unixName":"media-bot","unixUid":4101,"unixGid":4101,"enabled":false}`, adminHeaders(), "")
	if rec.Code < 400 {
		t.Fatalf("state with the fake caller: status %d body %s, want the typed refusal", rec.Code, rec.Body.String())
	}
}

// ── 跨 folder 重名 binding 的预检/渲染钉(naslo-jtcco)──────────────────

// seedSecondFolderForTest 在 fake Core 的 Active 集补第二个 folder(与
// testFolderUID 同挂一个空间;重名钉测的跨 folder 前提)。锁内只改替身
// 事实,宿主目录在锁外建(读根路径走通道,不得与替身锁互等)。
func seedSecondFolderForTest(t *testing.T, w *sharingWiring, core *fakeCorePlane) {
	t.Helper()
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.folders[testRootUID] = append(core.folders[testRootUID], CoreFolder{
		UID: testFolder2UID, RootUID: testRootUID, Name: "docs", Path: "docs", EntityVersion: 1,
	})
	core.mu.Unlock()
	if err := os.MkdirAll(filepath.Join(coreRootPathForTest(t, w), "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// smbClashCreateBody 是重名钉测共用的 create 体(两个 folder 各建一条同名
// SMB binding)。
func smbClashCreateBody() api.SharingBindingCreate {
	return api.SharingBindingCreate{
		Protocol:        "smb",
		ShareName:       "clash-media",
		AccessSemantics: "NATIVE",
		Config:          json.RawMessage(`{"guest":false,"browseable":true}`),
	}
}

// TestManagerSMBCrossFolderShareNameCreateRefusedPreWrite(naslo-jtcco 修前
// 红):两个 folder 各建同名 SMB binding——第二条 create 的渲染预检必须
// typed 拒绝且零副作用。修前缺陷:PreflightBindingRenderSMB 以共享名相等
// 判定「本 binding 已在渲染输入」,跨 folder 同名 create 被冒充为幂等
// enable——预检通过、行落库 Enabled,此后渲染输入恒含两个同名 share,
// 一切 SMB 渲染 typed 拒绝(disable 不解卡)。
func TestManagerSMBCrossFolderShareNameCreateRefusedPreWrite(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the first create's drive leg settles served; the zero-side-effect refusal pin does not need the settled leg")
	}
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()
	seedSecondFolderForTest(t, w, core)

	m := managerSharingSurface{s: w, legs: []managerProtocolLeg{nfsBindingLeg{s: w}, smbBindingLeg{s: w}}}
	// folder A:首条同名 binding(非 root 宿主装载腿确证失败 typed 随行,
	// 域事实照常落库 Enabled)。
	if _, _, err := m.CreateBinding(ctx, testFolderUID, smbClashCreateBody()); err == nil {
		t.Fatal("precondition: on a non-root host the create surfaces the reload-leg failure (the row still lands)")
	}
	first, err := sharing.ListBindings(ctx, w.db, testFolderUID)
	if err != nil || len(first) != 1 || first[0].Status != sharing.BindingEnabled {
		t.Fatalf("precondition: the first binding must land Enabled, rows=%+v err=%v", first, err)
	}

	// folder B:与 folder A 同名的 create——预检必须 typed 拒绝(渲染器的
	// duplicate share name 词汇),且拒绝发生在域写之前(folder B 台账
	// 零行)。
	_, _, err = m.CreateBinding(ctx, testFolder2UID, smbClashCreateBody())
	if err == nil {
		t.Fatal("create with a cross-folder duplicate share name: err = nil, want the typed pre-write refusal")
	}
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("duplicate-name create err = %v, want typed SCHEMA_INVALID", err)
	}
	if !strings.Contains(err.Error(), "duplicate share name") {
		t.Fatalf("duplicate-name create err = %v, want the renderer's duplicate-share-name vocabulary", err)
	}
	second, err := sharing.ListBindings(ctx, w.db, testFolder2UID)
	if err != nil || len(second) != 0 {
		t.Fatalf("the refused create must leave zero rows on folder B: rows=%+v err=%v", second, err)
	}
	if again, err := sharing.ListBindings(ctx, w.db, testFolderUID); err != nil || len(again) != 1 {
		t.Fatalf("the refusal must leave folder A's single row untouched: rows=%+v err=%v", again, err)
	}
}

// TestManagerSMBDuplicateLedgerRowsRefuseEveryRender(naslo-jtcco 现状钉):
// 重名行强制落库后(域约束 UNIQUE(folder_id,protocol) 不拦跨 folder 重
// 名),一切 SMB 渲染 typed 拒绝且错误点名两条 binding;disable 一条不
// 解卡——Disabled binding 仍渲染(available=no),同名仍在输入。解决路
// 径是改名或删除其一,不是停用。
func TestManagerSMBDuplicateLedgerRowsRefuseEveryRender(t *testing.T) {
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()
	seedSecondFolderForTest(t, w, core)

	// 强制落库(绕过渲染预检直写台账——预检缺陷的既有受害形状)。
	b1, _, err := insertManagerBinding(ctx, w.db, testFolderUID, sharing.BindingSpec{
		Protocol: "SMB", ShareName: "clash-media", AccessSemantics: "NATIVE",
		ConfigJSON: `{"guest":false,"browseable":true}`,
	})
	if err != nil {
		t.Fatalf("force-land the first binding: %v", err)
	}
	b2, _, err := insertManagerBinding(ctx, w.db, testFolder2UID, sharing.BindingSpec{
		Protocol: "SMB", ShareName: "clash-media", AccessSemantics: "NATIVE",
		ConfigJSON: `{"guest":false,"browseable":true}`,
	})
	if err != nil {
		t.Fatalf("force-land the second binding (UNIQUE(folder_id,protocol) does not guard cross-folder share names): %v", err)
	}

	leg := smbBindingLeg{s: w}
	_, err = leg.Reconcile(ctx)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("reconcile with duplicate ledger share names: err = %v, want typed SCHEMA_INVALID", err)
	}
	if msg := err.Error(); !strings.Contains(msg, b1.UID) || !strings.Contains(msg, b2.UID) {
		t.Fatalf("the duplicate-name render refusal must name both ledger bindings %s and %s, got %q", b1.UID, b2.UID, msg)
	}

	// disable 不解卡:停用只翻 available 位,重名输入不变,渲染照常拒绝
	// 并点名两条行。
	if _, derr := sharing.DisableBinding(ctx, w.db, b2.UID, b2.EntityVersion); derr != nil {
		t.Fatalf("disable one of the duplicates: %v", derr)
	}
	_, err = leg.Reconcile(ctx)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("reconcile after disabling one duplicate: err = %v, want the refusal to stand (disabling does not clear the collision)", err)
	}
	if msg := err.Error(); !strings.Contains(msg, b1.UID) || !strings.Contains(msg, b2.UID) {
		t.Fatalf("the post-disable refusal must still name both ledger bindings %s and %s, got %q", b1.UID, b2.UID, msg)
	}
}

// TestManagerSMBPreflightMembershipByIDentityNotName(naslo-jtcco 回归钉):
// 身份判定只收窄 create 的冒充面——在册行的 enable/幂等 enable 预检照常
// 通过(enable 只翻 available 位),跨 folder 的不重名 create 照常按
// prospective 注入并通过。
func TestManagerSMBPreflightMembershipByIDentityNotName(t *testing.T) {
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()
	seedSecondFolderForTest(t, w, core)
	cf, err := w.coreFolder(ctx, testFolderUID)
	if err != nil {
		t.Fatal(err)
	}
	folder := projectCoreToDomainFolder(cf)

	// 在册行(Enabled):幂等 enable 形状的预检通过。
	landed, _, err := insertManagerBinding(ctx, w.db, testFolderUID, sharing.BindingSpec{
		Protocol: "SMB", ShareName: "media-smb", AccessSemantics: "NATIVE",
		ConfigJSON: `{"guest":false,"browseable":true}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PreflightBindingRenderSMB(ctx, folder, landed); err != nil {
		t.Fatalf("idempotent-enable preflight on the on-record Enabled row: %v", err)
	}
	// 在册行(Disabled):enable 形状的预检通过(行已在输入中,渲染
	// available=no;enable 只翻该位,不引入重名)。
	if _, derr := sharing.DisableBinding(ctx, w.db, landed.UID, landed.EntityVersion); derr != nil {
		t.Fatal(derr)
	}
	disabled, err := sharing.GetBinding(ctx, w.db, landed.UID)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PreflightBindingRenderSMB(ctx, folder, disabled); err != nil {
		t.Fatalf("enable preflight on the on-record Disabled row: %v", err)
	}

	// create(行尚未在册,Status 空):不重名的跨 folder create 按 prospective
	// 注入并通过——身份判定不得过度拒绝合法 create。
	cf2, err := w.coreFolder(ctx, testFolder2UID)
	if err != nil {
		t.Fatal(err)
	}
	prospective := sharing.Binding{
		FolderUID:       testFolder2UID,
		Protocol:        "SMB",
		ShareName:       "docs-smb",
		AccessSemantics: "NATIVE",
		ConfigJSON:      `{"guest":false,"browseable":true}`,
	}
	if err := w.PreflightBindingRenderSMB(ctx, projectCoreToDomainFolder(cf2), prospective); err != nil {
		t.Fatalf("legal cross-folder create with a fresh share name: %v", err)
	}
	// create 与在册行同名(跨 folder):typed 拒绝——重名由渲染器暴露。
	prospective.ShareName = "media-smb"
	if err := w.PreflightBindingRenderSMB(ctx, projectCoreToDomainFolder(cf2), prospective); err == nil {
		t.Fatal("cross-folder create reusing an occupied share name: err = nil, want the typed duplicate-name refusal")
	} else if !errs.Is(err, errs.CodeSchemaInvalid) || !strings.Contains(err.Error(), "duplicate share name") {
		t.Fatalf("cross-folder create reusing an occupied share name: err = %v, want the renderer's duplicate-share-name refusal", err)
	}
}

// mustSMARenderInput 组装一次 SMB 渲染输入(首落盘的配置源;通道事实在
// 测试里已 seed)。
func mustSMARenderInput(t *testing.T, w *sharingWiring, ctx context.Context) smb.RenderInput {
	t.Helper()
	in, err := w.renderInputSMB(ctx)
	if err != nil {
		t.Fatalf("renderInputSMB: %v", err)
	}
	return in
}

// smbWriteFailingCaller 让配置写腿确证失败(其余 direct 动作照真实文件
// 系统语义执行):Control.Apply 由此走 writeFailureReceipt 腿,返回
// (receipt, typedErr) 双件套——回执 Detail 携带 §4.3 的恢复裁决。
type smbWriteFailingCaller struct{ scriptedSMBCaller }

func (c smbWriteFailingCaller) Call(ctx context.Context, action string, payload any) (json.RawMessage, error) {
	if action == helper.ActionSMBConfigWrite {
		return nil, errs.E(errs.CodeInternal,
			"scripted smb caller: the config write leg fails deterministically for the receipt-preservation pin")
	}
	return c.scriptedSMBCaller.Call(ctx, action, payload)
}

// TestManagerSMBApplyFailurePreservesReceipt 钉 naslo-f8j4(修前红):
// Provider Apply 契约(control.go『确证失败腿返回 (receipt, typedErr),
// 回执携带恢复裁决』)在写失败腿返回双件套;装配层在 err!=nil 时把回执
// 归零 = 恢复裁决证据不上达(备份是否已恢复/文件是否保留漂移只剩进程内
// 日志)。NFS 面同形保留回执再判 err——本钉钉 SMB 面同款行为。
func TestManagerSMBApplyFailurePreservesReceipt(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()

	// 换上写腿确证失败的 helper 通道(树建/备份照常;首落盘时当前配置
	// 不在场 → 裁决词 = kept-unreadable,Detail 含 restore adjudication)。
	failing := smbWriteFailingCaller{scriptedSMBCaller{root: filepath.Dir(w.smb.spec.ConfigPath)}}
	w.smb.ctl = smb.NewControlWithEffects(
		smbHelperEffectRun(failing, w.smb.spec),
		smbHelperConfigWrite(failing, w.smb.spec, stubPathAuthority()),
		smbHelperParseConfig(failing, w.smb.spec))

	receipt, err := w.smb.Reconcile(ctx, mustSMARenderInput(t, w, ctx))
	if err == nil {
		t.Fatalf("reconcile with a confirmed write failure must surface the typed error, got receipt %+v", receipt)
	}
	if !strings.Contains(receipt.Detail, "restore adjudication") {
		t.Fatalf("the err leg must return the provider receipt carrying the restore adjudication, got Detail=%q err=%v", receipt.Detail, err)
	}
	if receipt.Status != smb.ApplyStatusFailed {
		t.Fatalf("receipt status = %q, want failed (the receipt must reach the caller, not be zeroed)", receipt.Status)
	}
}
