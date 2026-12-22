package managercore

// face_officialapps_test.go — 官方集成编排面的钉测(naslo-27se,GAP-01
// 安装编排;naslo-z7qd 生命周期):fake apps 域 + fake Core 登记/注销通道上
// 钉住编排次序与三态语义——
//   - 新装happy path:ListApps 无名 → Install*(域动词,容器身份/口令
//     形状在此钉)→ Start* → 登记(基址读回 compose env 的发布端口,
//     不以请求参数复述);
//   - resume-by-name:同名 Active Official 在场 → 跳过 Install*(崩溃在
//     install 与 register 之间的重进不死局),直走 Start*+登记;
//   - 异族同名:Active Official 同名但 env 是另一集成的端口键 → typed
//     冲突,零安装零登记;
//   - Start* 失败 typed 逐字上抛(不重驱、不翻译),登记不发生;
//   - 登记 ALREADY_EXISTS 逐字透传;
//   - 生命周期(naslo-z7qd):启停按 env 端口键鉴别集成;升级补 Manager 侧
//     持有的事实(jellyfin 容器身份、immich 读回现有 .env 口令);
//     **卸载先 deregister Core 实例行再卸载 apps 行**(次序 + deregister
//     的 NOT_FOUND 按目标态已达成收敛 + apps 卸载失败时行保持 Active);
//   - 装配 fail-closed(三个注入面缺一不可)。
//
// 不碰真 docker:域动词与 Core 通道全 fake——编排逻辑(次序/续作/上抛)
// 是本面的全部职责,引擎腿由域自己的竖切钉死。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/integrations/immich"
	"naslo/internal/api"
	"naslo/internal/domain/apps"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// fakeOfficialApps 是 officialAppsDomain 的可编程 fake:记录调用、按需
// 回 typed 拒绝。
type fakeOfficialApps struct {
	list       []apps.App
	jfInstalls []apps.JellyfinInstallSpec
	imInstalls []apps.ImmichInstallSpec
	jfStarts   []string
	imStarts   []string
	jfStops    []string
	imStops    []string
	jfUpgrades []apps.JellyfinUpgradeSpec
	imUpgrades []apps.ImmichUpgradeSpec
	jfUpVer    []int64
	imUpVer    []int64
	jfUninst   []int64
	imUninst   []int64
	deletes    []officialDeleteCall
	rollbacks  []officialRollbackCall
	installErr error
	startErr   error
	stopErr    error
	upgradeErr error
	uninstErr  error
	deleteErr  error
	// rollbackErr 注入域回退动词的 typed 拒绝(资格词逐字透传的钉)。
	rollbackErr     error
	rollbackJournal apps.UpgradeJournal
	// 观察(naslo-sqfed):按 kind 记录观察调用,收据/错误分别注入——
	// 三值收据的投影与 typed 拒绝的透传都以 fake 注入钉死。
	jfObserves   []string
	imObserves   []string
	jfObserveRes apps.RuntimeReceipt
	imObserveRes apps.RuntimeReceipt
	observeErr   error
	jfApp        apps.App
	imApp        apps.App
}

type officialRollbackCall struct {
	uid     string
	actor   string
	confirm bool
}

func (f *fakeOfficialApps) RollbackOfficial(_ context.Context, uid string, confirmRollback bool,
	callers ...apps.AuditContext) (apps.UpgradeJournal, error) {
	if f.rollbackErr != nil {
		return apps.UpgradeJournal{}, f.rollbackErr
	}
	actor := ""
	if len(callers) > 0 {
		actor = callers[0].ActorID
	}
	f.rollbacks = append(f.rollbacks, officialRollbackCall{uid: uid, actor: actor, confirm: confirmRollback})
	return f.rollbackJournal, nil
}

// ObserveJellyfin / ObserveImmich 是只读观察的 fake(naslo-sqfed):按 kind
// 记录观察调用(uid),收据/typed 拒绝按注入回——observeErr 短路在记账前
// (失败调用不进成功账,officialapps_test.go 同纪律)。
func (f *fakeOfficialApps) ObserveJellyfin(_ context.Context, uid string) (apps.RuntimeReceipt, error) {
	if f.observeErr != nil {
		return apps.RuntimeReceipt{}, f.observeErr
	}
	f.jfObserves = append(f.jfObserves, uid)
	return f.jfObserveRes, nil
}

func (f *fakeOfficialApps) ObserveImmich(_ context.Context, uid string) (apps.RuntimeReceipt, error) {
	if f.observeErr != nil {
		return apps.RuntimeReceipt{}, f.observeErr
	}
	f.imObserves = append(f.imObserves, uid)
	return f.imObserveRes, nil
}

func (f *fakeOfficialApps) ListApps(context.Context) ([]apps.App, error) { return f.list, nil }

func (f *fakeOfficialApps) InstallJellyfin(_ context.Context, spec apps.JellyfinInstallSpec, _ ...apps.AuditContext) (apps.App, error) {
	if f.installErr != nil {
		return apps.App{}, f.installErr
	}
	f.jfInstalls = append(f.jfInstalls, spec)
	return f.jfApp, nil
}

func (f *fakeOfficialApps) StartJellyfin(_ context.Context, uid string, _ ...apps.AuditContext) (apps.RuntimeReceipt, error) {
	if f.startErr != nil {
		return apps.RuntimeReceipt{}, f.startErr
	}
	f.jfStarts = append(f.jfStarts, uid)
	return apps.RuntimeReceipt{Command: "up", AppID: uid, Known: true}, nil
}

func (f *fakeOfficialApps) InstallImmich(_ context.Context, spec apps.ImmichInstallSpec, _ ...apps.AuditContext) (apps.App, error) {
	if f.installErr != nil {
		return apps.App{}, f.installErr
	}
	f.imInstalls = append(f.imInstalls, spec)
	return f.imApp, nil
}

func (f *fakeOfficialApps) StartImmich(_ context.Context, uid string, _ ...apps.AuditContext) (apps.RuntimeReceipt, error) {
	if f.startErr != nil {
		return apps.RuntimeReceipt{}, f.startErr
	}
	f.imStarts = append(f.imStarts, uid)
	return apps.RuntimeReceipt{Command: "up", AppID: uid, Known: true}, nil
}

func (f *fakeOfficialApps) StopJellyfin(_ context.Context, uid string, _ ...apps.AuditContext) (apps.RuntimeReceipt, error) {
	if f.stopErr != nil {
		return apps.RuntimeReceipt{}, f.stopErr
	}
	f.jfStops = append(f.jfStops, uid)
	return apps.RuntimeReceipt{Command: "down", AppID: uid, Known: true}, nil
}

func (f *fakeOfficialApps) StopImmich(_ context.Context, uid string, _ ...apps.AuditContext) (apps.RuntimeReceipt, error) {
	if f.stopErr != nil {
		return apps.RuntimeReceipt{}, f.stopErr
	}
	f.imStops = append(f.imStops, uid)
	return apps.RuntimeReceipt{Command: "down", AppID: uid, Known: true}, nil
}

func (f *fakeOfficialApps) UpgradeJellyfin(_ context.Context, uid string, expectedVersion int64,
	spec apps.JellyfinUpgradeSpec, _ ...apps.AuditContext) (apps.App, apps.RuntimeReceipt, error) {
	if f.upgradeErr != nil {
		return apps.App{}, apps.RuntimeReceipt{}, f.upgradeErr
	}
	f.jfUpgrades = append(f.jfUpgrades, spec)
	f.jfUpVer = append(f.jfUpVer, expectedVersion)
	app := f.jfApp
	app.UID = uid
	app.EntityVersion = expectedVersion + 1
	return app, apps.RuntimeReceipt{Command: "upgrade", AppID: uid, Known: true}, nil
}

func (f *fakeOfficialApps) UpgradeImmich(_ context.Context, uid string, expectedVersion int64,
	spec apps.ImmichUpgradeSpec, _ ...apps.AuditContext) (apps.App, apps.RuntimeReceipt, error) {
	if f.upgradeErr != nil {
		return apps.App{}, apps.RuntimeReceipt{}, f.upgradeErr
	}
	f.imUpgrades = append(f.imUpgrades, spec)
	f.imUpVer = append(f.imUpVer, expectedVersion)
	app := f.imApp
	app.UID = uid
	app.EntityVersion = expectedVersion + 1
	return app, apps.RuntimeReceipt{Command: "upgrade", AppID: uid, Known: true}, nil
}

func (f *fakeOfficialApps) UninstallJellyfin(_ context.Context, uid string, expectedVersion int64,
	_ ...apps.AuditContext) (apps.App, error) {
	// 尝试先记录(失败也要能证明腿已到达:域的 typed 失败如实上抛,行保持
	// Active 由域自己保证)。
	f.jfUninst = append(f.jfUninst, expectedVersion)
	if f.uninstErr != nil {
		return apps.App{}, f.uninstErr
	}
	app := f.jfApp
	app.UID = uid
	app.Status = apps.StatusUninstalled
	app.EntityVersion = expectedVersion + 1
	return app, nil
}

func (f *fakeOfficialApps) UninstallImmich(_ context.Context, uid string, expectedVersion int64,
	_ ...apps.AuditContext) (apps.App, error) {
	f.imUninst = append(f.imUninst, expectedVersion)
	if f.uninstErr != nil {
		return apps.App{}, f.uninstErr
	}
	app := f.imApp
	app.UID = uid
	app.Status = apps.StatusUninstalled
	app.EntityVersion = expectedVersion + 1
	return app, nil
}

// officialDeleteCall 记录 DeleteData 的调用事实(uid + 基线 + 显式确认)。
type officialDeleteCall struct {
	UID             string
	ExpectedVersion int64
	ConfirmDataLoss bool
}

func (f *fakeOfficialApps) DeleteData(_ context.Context, uid string, expectedVersion int64, confirmDataLoss bool,
	_ ...apps.AuditContext) (apps.DeleteDataResult, error) {
	if f.deleteErr != nil {
		return apps.DeleteDataResult{}, f.deleteErr
	}
	f.deletes = append(f.deletes, officialDeleteCall{UID: uid, ExpectedVersion: expectedVersion,
		ConfirmDataLoss: confirmDataLoss})
	return apps.DeleteDataResult{App: f.jfApp}, nil
}

// fakeOfficialCore 是 officialCoreRegistrar 的可编程 fake。calls 按调用
// 次序记录(naslo-z7qd:卸载编排的"先 deregister 后卸载"以它钉死)。
// folders 是 Core folder 登记事实(naslo-yfmxe 挂载声明台账预检面);
// folderErr 注入通道失联(typed SERVER_BUSY 同词)。
type fakeOfficialCore struct {
	jfCalls    [][2]string
	imCalls    [][2]string
	jfDreg     []string
	imDreg     []string
	order      []string
	jfInst     CoreIntegrationInstance
	imInst     CoreIntegrationInstance
	jfErr      error
	imErr      error
	jfDregErr  error
	imDregErr  error
	folders    map[string]CoreFolder
	roots      []CoreRoot
	folderErr  error
	getFolders []string
}

func (f *fakeOfficialCore) RegisterJellyfinInstance(_ context.Context, appInstanceUID, baseURL string) (CoreIntegrationInstance, error) {
	f.order = append(f.order, "register-jellyfin")
	if f.jfErr != nil {
		return CoreIntegrationInstance{}, f.jfErr
	}
	f.jfCalls = append(f.jfCalls, [2]string{appInstanceUID, baseURL})
	return f.jfInst, nil
}

func (f *fakeOfficialCore) RegisterImmichInstance(_ context.Context, appInstanceUID, baseURL string) (CoreIntegrationInstance, error) {
	f.order = append(f.order, "register-immich")
	if f.imErr != nil {
		return CoreIntegrationInstance{}, f.imErr
	}
	f.imCalls = append(f.imCalls, [2]string{appInstanceUID, baseURL})
	return f.imInst, nil
}

func (f *fakeOfficialCore) DeregisterJellyfinInstance(_ context.Context, appInstanceUID string) error {
	f.order = append(f.order, "deregister-jellyfin")
	if f.jfDregErr != nil {
		return f.jfDregErr
	}
	f.jfDreg = append(f.jfDreg, appInstanceUID)
	return nil
}

func (f *fakeOfficialCore) DeregisterImmichInstance(_ context.Context, appInstanceUID string) error {
	f.order = append(f.order, "deregister-immich")
	if f.imDregErr != nil {
		return f.imDregErr
	}
	f.imDreg = append(f.imDreg, appInstanceUID)
	return nil
}

// ListRoots 读 Core 目录资源登记(naslo-yfmxe 预检面的宿主路径解析腿):
// folderErr = 通道失联注入(与 GetFolder 同一通道)。
func (f *fakeOfficialCore) ListRoots(_ context.Context) ([]CoreRoot, error) {
	if f.folderErr != nil {
		return nil, f.folderErr
	}
	return f.roots, nil
}

// GetFolder 读 Core folder 登记事实(naslo-yfmxe 预检面):缺席 = typed
// NOT_FOUND(行不在台账),folderErr = 通道失联注入。
func (f *fakeOfficialCore) GetFolder(_ context.Context, uid string) (CoreFolder, error) {
	f.getFolders = append(f.getFolders, uid)
	if f.folderErr != nil {
		return CoreFolder{}, f.folderErr
	}
	folder, ok := f.folders[uid]
	if !ok {
		return CoreFolder{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("folders: the referenced directory resource does not exist: %s", uid),
			"folderUid", uid)
	}
	return folder, nil
}

func officialTestApp(uid, name string) apps.App {
	now := time.Date(2026, 10, 26, 8, 0, 0, 0, time.UTC)
	return apps.App{UID: uid, Name: name, Kind: apps.KindOfficial, Status: apps.StatusActive,
		EntityVersion: 1, CreatedAt: now, UpdatedAt: now}
}

// writeOfficialEnv 落一份 compose .env(发布端口的事实源;安装动词渲染
// 的同款 KEY=VALUE 文法)。
func writeOfficialEnv(t *testing.T, dir, uid, key string, port int) {
	t.Helper()
	appDir := filepath.Join(dir, uid)
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, ".env"), []byte(key+"="+itoa(port)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeOfficialImmichEnv 落一份带数据库口令的 immich .env(单引号字面量
// 文法,buildEnvFile 的同款形状;升级腿读回它重声明)。
func writeOfficialImmichEnv(t *testing.T, dir, uid string, port int, dbPassword string) {
	t.Helper()
	appDir := filepath.Join(dir, uid)
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := officialImmichEnvPortKey + "=" + itoa(port) + "\n" +
		immich.EnvDBPassword + "='" + dbPassword + "'\n"
	if err := os.WriteFile(filepath.Join(appDir, ".env"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func officialSurface(t *testing.T, apps_ *fakeOfficialApps, core *fakeOfficialCore) (officialLifecycleSurface, string) {
	t.Helper()
	dir := t.TempDir()
	return officialLifecycleSurface{
		apps:         apps_,
		core:         core,
		jellyfinUser: "1000:1000",
		composeRoot:  dir,
	}, dir
}

// 新装 happy path(jellyfin):Install* → Start* → 登记;基址读回 env 的
// 发布端口(写后必观察),容器身份是 Manager 进程的 uid:gid。
func TestOfficialInstallJellyfinHappyPath(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{jfInst: CoreIntegrationInstance{
		AppInstanceUID: "app-jf", BaseURL: "http://127.0.0.1:8096",
		BackendVersion: "12.1.0", SupportedContract: "jellyfin-12.1",
	}}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	res, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(appsDomain.jfInstalls) != 1 {
		t.Fatalf("install calls = %+v, want 1", appsDomain.jfInstalls)
	}
	if spec := appsDomain.jfInstalls[0]; spec.Name != "Media" || spec.HostPort != 8096 ||
		spec.User != "1000:1000" || len(spec.MediaMounts) != 0 {
		t.Fatalf("install spec = %+v, want the request projection + the manager process identity + no media mounts", spec)
	}
	if len(appsDomain.jfStarts) != 1 || appsDomain.jfStarts[0] != "app-jf" {
		t.Fatalf("start calls = %+v, want one start of the installed app", appsDomain.jfStarts)
	}
	if len(core.jfCalls) != 1 || core.jfCalls[0] != [2]string{"app-jf", "http://127.0.0.1:8096"} {
		t.Fatalf("register calls = %+v, want the env-read published port", core.jfCalls)
	}
	if res.App.UID != "app-jf" || res.App.Kind != "Official" || res.Instance.BackendVersion != "12.1.0" ||
		res.Instance.BaseURL != "http://127.0.0.1:8096" {
		t.Fatalf("response projection = %+v", res)
	}
}

// 新装 happy path(immich):DBPassword 由传输层 crypto/rand 铸造(hex 词形,
// ValidateDBPassword 准入),External 不传。
func TestOfficialInstallImmichMintsDBPassword(t *testing.T) {
	appsDomain := &fakeOfficialApps{imApp: officialTestApp("app-im", "Photos")}
	core := &fakeOfficialCore{imInst: CoreIntegrationInstance{
		AppInstanceUID: "app-im", BaseURL: "http://127.0.0.1:2283",
		BackendVersion: "3.2.4", SupportedContract: "immich-3.2",
	}}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-im", officialImmichEnvPortKey, 2283)

	res, err := surface.InstallImmich(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Photos", HostPort: 2283,
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(appsDomain.imInstalls) != 1 {
		t.Fatalf("install calls = %+v, want 1", appsDomain.imInstalls)
	}
	spec := appsDomain.imInstalls[0]
	if err := immich.ValidateDBPassword(spec.DBPassword); err != nil {
		t.Fatalf("minted db password refused by the curated validator: %v", err)
	}
	if len(spec.DBPassword) < 32 {
		t.Fatalf("minted db password = %q, want high-entropy material (>=32 chars)", spec.DBPassword)
	}
	if spec.Name != "Photos" || spec.HostPort != 2283 || len(spec.External) != 0 {
		t.Fatalf("install spec = %+v", spec)
	}
	if len(core.imCalls) != 1 || core.imCalls[0] != [2]string{"app-im", "http://127.0.0.1:2283"} {
		t.Fatalf("register calls = %+v", core.imCalls)
	}
	if res.Instance.SupportedContract != "immich-3.2" {
		t.Fatalf("response projection = %+v", res)
	}
}

// resume-by-name:同名 Active Official 在场 → 跳过 Install*(它在名字上
// 恒 ALREADY_EXISTS),直走 Start*+登记——崩溃在 install 与 register 之间
// 的重进不死局。登记用 env 的旧发布端口(请求端口不复述事实)。
func TestOfficialInstallResumesByName(t *testing.T) {
	appsDomain := &fakeOfficialApps{list: []apps.App{officialTestApp("app-old", "Media")}}
	core := &fakeOfficialCore{jfInst: CoreIntegrationInstance{
		AppInstanceUID: "app-old", BaseURL: "http://127.0.0.1:9096",
		BackendVersion: "12.1.0", SupportedContract: "jellyfin-12.1",
	}}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-old", officialJellyfinEnvPortKey, 9096)

	res, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
	})
	if err != nil {
		t.Fatalf("resumed install: %v", err)
	}
	if len(appsDomain.jfInstalls) != 0 {
		t.Fatalf("resume path must skip the install verb: %+v", appsDomain.jfInstalls)
	}
	if len(appsDomain.jfStarts) != 1 || appsDomain.jfStarts[0] != "app-old" {
		t.Fatalf("start calls = %+v, want one start of the resumed app", appsDomain.jfStarts)
	}
	if len(core.jfCalls) != 1 || core.jfCalls[0] != [2]string{"app-old", "http://127.0.0.1:9096"} {
		t.Fatalf("register calls = %+v, want the env-recorded port (not the request's)", core.jfCalls)
	}
	if res.App.UID != "app-old" {
		t.Fatalf("response projection = %+v", res)
	}
}

// 异族同名:Active Official 同名但 env 携带另一集成的端口键 → typed
// 冲突(不把 Jellyfin 应用登记成 Immich 实例),零安装零登记。
func TestOfficialInstallRefusesForeignNameOccupant(t *testing.T) {
	appsDomain := &fakeOfficialApps{list: []apps.App{officialTestApp("app-jf", "Media")}}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	_, err := surface.InstallImmich(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 2283,
	})
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("foreign name occupant = %v, want typed ALREADY_EXISTS", err)
	}
	if len(appsDomain.imInstalls) != 0 || len(appsDomain.imStarts) != 0 || len(core.imCalls) != 0 {
		t.Fatalf("refused install must have zero side effects: installs=%+v starts=%+v registers=%+v",
			appsDomain.imInstalls, appsDomain.imStarts, core.imCalls)
	}
}

// Start* 失败 typed 逐字上抛(三态回执不翻译不重驱),登记不发生。
func TestOfficialInstallStartFailurePropagates(t *testing.T) {
	typed := errs.E(errs.CodeOperationUncertain,
		"apps: runtime returned an unprovable receipt with no error (app app-jf, verb up)")
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media"), startErr: typed}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	_, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
	})
	if err == nil || !errs.Is(err, errs.CodeOperationUncertain) ||
		!strings.Contains(err.Error(), "unprovable receipt") {
		t.Fatalf("start failure = %v, want the runtime's typed words verbatim", err)
	}
	if len(core.jfCalls) != 0 {
		t.Fatalf("a failed start must not reach registration: %+v", core.jfCalls)
	}
}

// 登记 ALREADY_EXISTS 逐字透传(实例行已在场的重进; Manager 侧不吞)。
func TestOfficialInstallRegisterAlreadyExistsPassthrough(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{jfErr: errs.E(errs.CodeAlreadyExists,
		"nas-manager: core integration channel: register jellyfin instance answered 409: jellyfin integration state already exists for this app instance; initialization runs once")}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	_, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
	})
	if !errs.Is(err, errs.CodeAlreadyExists) || !strings.Contains(err.Error(), "initialization runs once") {
		t.Fatalf("register refusal = %v, want the channel's typed words verbatim", err)
	}
}

// 装配 fail-closed:resolver / core client / apps 域缺一不可(原则 7)。
func TestAssembleOfficialAppsFaceFailClosed(t *testing.T) {
	appsDomain := &fakeOfficialApps{}
	if _, err := assembleOfficialAppsFace(nil, &CoreClient{}, appsDomain, "/tmp"); err == nil {
		t.Fatal("missing session resolver accepted")
	}
	if _, err := assembleOfficialAppsFace(&actorSessionResolver{}, nil, appsDomain, "/tmp"); err == nil {
		t.Fatal("missing core client accepted")
	}
	if _, err := assembleOfficialAppsFace(&actorSessionResolver{}, &CoreClient{}, nil, "/tmp"); err == nil {
		t.Fatal("missing apps domain accepted")
	}
}

// 编译期钉:投影与域事实一致(AppView 的 jsonx 定宽时间)。
func TestOfficialInstallProjectionTimes(t *testing.T) {
	app := officialTestApp("app-jf", "Media")
	view := projectAppRecord(app)
	if view.CreatedAt != jsonx.FormatTime(app.CreatedAt) || view.UpdatedAt != jsonx.FormatTime(app.UpdatedAt) {
		t.Fatalf("projection times = %q/%q, want the pinned jsonx shape", view.CreatedAt, view.UpdatedAt)
	}
}

/* --- 生命周期(naslo-z7qd) --------------------------------------------- */

// 启停:env 端口键鉴别集成(jellyfin/immich 各自域名动词),域失败 typed
// 逐字上抛(不重驱、不翻译)。
func TestOfficialLifecycleStartStop(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	view, err := surface.Start(context.Background(), "usr-admin123", "app-jf")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if view.Command != "up" || view.UID != "app-jf" {
		t.Fatalf("start projection = %+v", view)
	}
	if len(appsDomain.jfStarts) != 1 || appsDomain.jfStarts[0] != "app-jf" {
		t.Fatalf("jellyfin start calls = %+v", appsDomain.jfStarts)
	}
	if view2, err := surface.Stop(context.Background(), "usr-admin123", "app-jf"); err != nil ||
		view2.Command != "down" {
		t.Fatalf("stop = %+v err=%v", view2, err)
	}
	if len(appsDomain.jfStops) != 1 {
		t.Fatalf("jellyfin stop calls = %+v", appsDomain.jfStops)
	}

	// immich 腿:同一 uid 鉴别成 immich 时走 immich 域名动词。
	imApps := &fakeOfficialApps{imApp: officialTestApp("app-im", "Photos")}
	imSurface, imDir := officialSurface(t, imApps, &fakeOfficialCore{})
	writeOfficialEnv(t, imDir, "app-im", officialImmichEnvPortKey, 2283)
	if _, err := imSurface.Stop(context.Background(), "usr-admin123", "app-im"); err != nil {
		t.Fatalf("immich stop: %v", err)
	}
	if len(imApps.imStops) != 1 || imApps.imStops[0] != "app-im" {
		t.Fatalf("immich stop calls = %+v", imApps.imStops)
	}
}

// 鉴别不了 = typed NOT_FOUND,域动词零接触(不猜集成、不按名字猜)。
func TestOfficialLifecycleUnknownIntegration(t *testing.T) {
	appsDomain := &fakeOfficialApps{}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	if _, err := surface.Start(context.Background(), "usr-admin123", "app-missing"); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("start of an env-less app = %v, want typed NOT_FOUND", err)
	}
	// 文件在场但无任何官方端口键:同样 typed NOT_FOUND。
	if err := os.MkdirAll(filepath.Join(dir, "app-x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app-x", ".env"), []byte("SOME_PORT=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := surface.Stop(context.Background(), "usr-admin123", "app-x"); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("stop of a foreign env = %v, want typed NOT_FOUND", err)
	}
	if len(appsDomain.jfStarts)+len(appsDomain.jfStops)+len(appsDomain.imStarts)+len(appsDomain.imStops) != 0 {
		t.Fatalf("an unidentifiable app must not reach any domain verb")
	}
}

// 升级(jellyfin):端口/挂载集/跨版本确认进 spec,容器身份是 Manager 进程
// 事实(不在 wire 上),If-Match 基线逐字带入。
func TestOfficialLifecycleUpgradeJellyfin(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{folders: map[string]CoreFolder{
		"shf-movies": {UID: "shf-movies", RootUID: "spc-media", Path: "movies"},
	}, roots: []CoreRoot{{UID: "spc-media", Path: "/nas/media"}}}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	view, err := surface.Upgrade(context.Background(), "usr-admin123", "app-jf", 4, api.OfficialUpgradeRequest{
		HostPort: 8097,
		MediaMounts: []api.OfficialMediaMountView{
			{SharedFolderID: "shf-movies", HostPath: "/nas/media/movies"},
		},
		AcceptNoRollbackGuarantee: true,
	})
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if len(appsDomain.jfUpgrades) != 1 {
		t.Fatalf("jellyfin upgrade calls = %+v", appsDomain.jfUpgrades)
	}
	spec := appsDomain.jfUpgrades[0]
	if spec.HostPort != 8097 || spec.User != "1000:1000" || !spec.AcceptNoRollbackGuarantee ||
		len(spec.MediaMounts) != 1 || spec.MediaMounts[0].SharedFolderID != "shf-movies" ||
		spec.MediaMounts[0].HostPath != "/nas/media/movies" {
		t.Fatalf("jellyfin upgrade spec = %+v", spec)
	}
	if appsDomain.jfUpVer[0] != 4 {
		t.Fatalf("upgrade If-Match baseline = %d, want 4", appsDomain.jfUpVer[0])
	}
	if view.App.EntityVersion != 5 || view.Runtime.Command != "upgrade" {
		t.Fatalf("upgrade projection = %+v", view)
	}
}

// 升级(immich):数据库口令**读回现有 .env 原值**重声明(上游 postgres 只在
// 首初始化时应用口令,换新值是确定性失败,不是可重试的瞬态)。
func TestOfficialLifecycleUpgradeImmichReadsBackDBPassword(t *testing.T) {
	appsDomain := &fakeOfficialApps{imApp: officialTestApp("app-im", "Photos")}
	core := &fakeOfficialCore{folders: map[string]CoreFolder{
		"shf-pics": {UID: "shf-pics", RootUID: "spc-photos", Path: "pics"},
	}, roots: []CoreRoot{{UID: "spc-photos", Path: "/nas/photos"}}}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialImmichEnv(t, dir, "app-im", 2283, "0123456789abcdef0123456789abcdef")

	if _, err := surface.Upgrade(context.Background(), "usr-admin123", "app-im", 2, api.OfficialUpgradeRequest{
		HostPort: 2284,
		External: []api.OfficialExternalLibraryView{
			{FolderID: "shf-pics", HostDir: "/nas/photos/pics"},
		},
	}); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if len(appsDomain.imUpgrades) != 1 {
		t.Fatalf("immich upgrade calls = %+v", appsDomain.imUpgrades)
	}
	spec := appsDomain.imUpgrades[0]
	if spec.HostPort != 2284 || spec.DBPassword != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("immich upgrade spec = %+v, want the disk-read password verbatim", spec)
	}
	if err := immich.ValidateDBPassword(spec.DBPassword); err != nil {
		t.Fatalf("read-back password refused by the curated validator: %v", err)
	}
	if len(spec.External) != 1 || spec.External[0].FolderID != "shf-pics" ||
		spec.External[0].HostDir != "/nas/photos/pics" {
		t.Fatalf("immich external projection = %+v", spec.External)
	}
}

// 升级的异族声明在编排面同向拒绝(wire 侧严格解码之外的第二道)。
func TestOfficialLifecycleUpgradeRefusesForeignDeclaration(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)
	_, err := surface.Upgrade(context.Background(), "usr-admin123", "app-jf", 1, api.OfficialUpgradeRequest{
		HostPort: 8096,
		External: []api.OfficialExternalLibraryView{{FolderID: "shf-pics", HostDir: "/nas/photos"}},
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("foreign declaration = %v, want typed SCHEMA_INVALID", err)
	}
	if len(appsDomain.jfUpgrades) != 0 {
		t.Fatalf("a refused upgrade must not reach the domain verb: %+v", appsDomain.jfUpgrades)
	}
}

// 卸载的两段次序(硬裁决):先 deregister Core 实例行,再卸载 apps 行。
// 反序会让已拆除的容器继续被能力探针声明。
func TestOfficialUninstallDeregistersBeforeUninstallingApp(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	view, err := surface.Uninstall(context.Background(), "usr-admin123", "app-jf", 6)
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if len(core.order) != 1 || core.order[0] != "deregister-jellyfin" {
		t.Fatalf("core calls = %+v, want exactly one deregister", core.order)
	}
	if len(core.jfDreg) != 1 || core.jfDreg[0] != "app-jf" {
		t.Fatalf("deregister calls = %+v", core.jfDreg)
	}
	if len(appsDomain.jfUninst) != 1 || appsDomain.jfUninst[0] != 6 {
		t.Fatalf("jellyfin uninstall calls = %+v, want the If-Match baseline 6", appsDomain.jfUninst)
	}
	if view.Status != apps.StatusUninstalled || view.EntityVersion != 7 {
		t.Fatalf("uninstall projection = %+v", view)
	}

	// immich 腿同序。
	imApps := &fakeOfficialApps{imApp: officialTestApp("app-im", "Photos")}
	imCore := &fakeOfficialCore{}
	imSurface, imDir := officialSurface(t, imApps, imCore)
	writeOfficialEnv(t, imDir, "app-im", officialImmichEnvPortKey, 2283)
	if _, err := imSurface.Uninstall(context.Background(), "usr-admin123", "app-im", 1); err != nil {
		t.Fatalf("immich uninstall: %v", err)
	}
	if len(imCore.order) != 1 || imCore.order[0] != "deregister-immich" {
		t.Fatalf("immich core calls = %+v", imCore.order)
	}
	if len(imApps.imUninst) != 1 {
		t.Fatalf("immich uninstall calls = %+v", imApps.imUninst)
	}
}

// deregister 失败 = typed 上抛,apps 行不动(仍 Active),admin 重试。
func TestOfficialUninstallDeregisterFailureRefuses(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{jfDregErr: errs.E(errs.CodeServerBusy,
		"nas-manager: core integration channel: deregister jellyfin instance: the core is unreachable")}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	_, err := surface.Uninstall(context.Background(), "usr-admin123", "app-jf", 6)
	if !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("deregister failure = %v, want the channel's typed SERVER_BUSY verbatim", err)
	}
	if len(appsDomain.jfUninst) != 0 {
		t.Fatalf("a refused deregister must not reach the uninstall verb: %+v", appsDomain.jfUninst)
	}
}

// deregister 应答 NOT_FOUND = 目标态(未声明)已达成:按幂等收敛继续卸载,
// 不把"行已缺席"当成卸载的失败(否则 deregister 成功而卸载失败的重试永无
// 完成日)。
func TestOfficialUninstallConvergesOnAlreadyDeregistered(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{jfDregErr: errs.E(errs.CodeNotFound,
		"jellyfin integration state for app instance app-jf is absent")}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	view, err := surface.Uninstall(context.Background(), "usr-admin123", "app-jf", 6)
	if err != nil {
		t.Fatalf("already-deregistered uninstall = %v, want convergence", err)
	}
	if view.Status != apps.StatusUninstalled {
		t.Fatalf("uninstall projection = %+v", view)
	}
	if len(appsDomain.jfUninst) != 1 {
		t.Fatalf("jellyfin uninstall calls = %+v, want the app leg to run", appsDomain.jfUninst)
	}
}

// apps 卸载失败(拆除不可证/版本冲突):行保持 Active,admin 重试;deregister
// 已在上一轮达成,重试走 NOT_FOUND 收敛腿。
func TestOfficialUninstallAppLegFailureKeepsRow(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media"),
		uninstErr: errs.E(errs.CodeOperationUncertain,
			"apps: container teardown for app app-jf is unprovable; the app stays Active")}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	_, err := surface.Uninstall(context.Background(), "usr-admin123", "app-jf", 6)
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("uninstall failure = %v, want the domain's typed words verbatim", err)
	}
	if len(core.jfDreg) != 1 || len(appsDomain.jfUninst) != 1 {
		t.Fatalf("deregister=%+v uninstall=%+v", core.jfDreg, appsDomain.jfUninst)
	}
}

// 销毁数据:鉴别前置 + 显式确认 + If-Match 基线逐字进域动词(域层裁决
// false/重复销毁/在册应用,本面只补鉴别)。
func TestOfficialDeleteData(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media")}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	if _, err := surface.DeleteData(context.Background(), "usr-admin123", "app-jf", 9, true); err != nil {
		t.Fatalf("delete data: %v", err)
	}
	if len(appsDomain.deletes) != 1 {
		t.Fatalf("delete calls = %+v", appsDomain.deletes)
	}
	if got := appsDomain.deletes[0]; got.UID != "app-jf" || got.ExpectedVersion != 9 || !got.ConfirmDataLoss {
		t.Fatalf("delete call = %+v, want uid + baseline + the explicit confirmation", got)
	}
	// 非官方 uid(无 env)= typed NOT_FOUND,域动词零接触。
	if _, err := surface.DeleteData(context.Background(), "usr-admin123", "app-generic", 9, true); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("delete data of a non-official uid = %v, want typed NOT_FOUND", err)
	}
	if len(appsDomain.deletes) != 1 {
		t.Fatalf("a refused delete must not reach the domain verb: %+v", appsDomain.deletes)
	}
}

// 安装腿的挂载声明(naslo-l52m ①):jellyfin 收 mediaMounts、immich 收
// external;异族声明在编排面同向拒绝。
func TestOfficialInstallMountDeclarations(t *testing.T) {
	appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media"),
		imApp: officialTestApp("app-im", "Photos")}
	core := &fakeOfficialCore{jfInst: CoreIntegrationInstance{AppInstanceUID: "app-jf"},
		imInst: CoreIntegrationInstance{AppInstanceUID: "app-im"},
		folders: map[string]CoreFolder{
			"shf-movies": {UID: "shf-movies", RootUID: "spc-media", Path: "movies"},
			"shf-shows":  {UID: "shf-shows", RootUID: "spc-media", Path: "shows"},
			"shf-pics":   {UID: "shf-pics", RootUID: "spc-photos", Path: ""},
		},
		roots: []CoreRoot{
			{UID: "spc-media", Path: "/nas/media"},
			{UID: "spc-photos", Path: "/nas/photos"},
		}}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)
	writeOfficialImmichEnv(t, dir, "app-im", 2283, "0123456789abcdef0123456789abcdef")

	if _, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
		MediaMounts: []api.OfficialMediaMountView{
			{SharedFolderID: "shf-movies", HostPath: "/nas/media/movies"},
			{SharedFolderID: "shf-shows", HostPath: "/nas/media/shows"},
		},
	}); err != nil {
		t.Fatalf("install jellyfin: %v", err)
	}
	if len(appsDomain.jfInstalls) != 1 || len(appsDomain.jfInstalls[0].MediaMounts) != 2 {
		t.Fatalf("jellyfin install spec = %+v", appsDomain.jfInstalls)
	}
	if _, err := surface.InstallImmich(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Photos", HostPort: 2283,
		External: []api.OfficialExternalLibraryView{{FolderID: "shf-pics", HostDir: "/nas/photos"}},
	}); err != nil {
		t.Fatalf("install immich: %v", err)
	}
	if len(appsDomain.imInstalls) != 1 || len(appsDomain.imInstalls[0].External) != 1 {
		t.Fatalf("immich install spec = %+v", appsDomain.imInstalls)
	}
	if _, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
		External: []api.OfficialExternalLibraryView{{FolderID: "shf-pics", HostDir: "/nas/photos"}},
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("cross-leg declaration = %v, want typed SCHEMA_INVALID", err)
	}
	if len(appsDomain.jfInstalls) != 1 {
		t.Fatalf("a refused install must not reach the domain verb: %+v", appsDomain.jfInstalls)
	}
}

// 钉 naslo-yfmxe(修前红):挂载声明 (folderID, hostPath) 必须与 Core 台账
// 核对——『Shared Folder 稳定 ID 引用真实目录』(architecture.md §2/§3.1)。
// 此前 folderID 是装饰性字段:声明 sf-movies + /etc 即把 /etc 只读挂进
// Jellyfin 容器,或以错位组合挂任意既有宿主目录。修复后:安装/升级预检经
// Core 窄面按 folderID 解析登记 host path,不相等 typed SCHEMA_INVALID、
// 零域动词调用(声明放置在域动词内——零调用即零 compose 落盘);行缺席
// = Core 的 typed NOT_FOUND 逐字上抛;台账不可达 = SERVER_BUSY,fail-closed
// (纪律 5:台账不可达不是「无声明可核」,assembly 的跨库台账预检同款)。
func TestOfficialMountDeclarationsVerifiedAgainstCoreLedger(t *testing.T) {
	newFixture := func() (*fakeOfficialApps, *fakeOfficialCore, officialLifecycleSurface, string) {
		appsDomain := &fakeOfficialApps{jfApp: officialTestApp("app-jf", "Media"),
			imApp: officialTestApp("app-im", "Photos")}
		core := &fakeOfficialCore{jfInst: CoreIntegrationInstance{AppInstanceUID: "app-jf"},
			imInst: CoreIntegrationInstance{AppInstanceUID: "app-im"},
			folders: map[string]CoreFolder{
				"sf-movies": {UID: "sf-movies", RootUID: "spc-media", Path: "movies"},
				"sf-pics":   {UID: "sf-pics", RootUID: "spc-photos", Path: ""},
			},
			roots: []CoreRoot{
				{UID: "spc-media", Path: "/nas/media"},
				{UID: "spc-photos", Path: "/nas/photos"},
			}}
		surface, dir := officialSurface(t, appsDomain, core)
		writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)
		writeOfficialImmichEnv(t, dir, "app-im", 2283, "0123456789abcdef0123456789abcdef")
		return appsDomain, core, surface, dir
	}

	// 腿 1:install(jellyfin)声明 folderId=sf-movies 而 hostPath 是别的
	// 既有目录 → typed SCHEMA_INVALID,零域动词、零登记。
	appsDomain, core, surface, _ := newFixture()
	_, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
		MediaMounts: []api.OfficialMediaMountView{
			{SharedFolderID: "sf-movies", HostPath: "/etc"},
		},
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("mismatched mount declaration = %v, want typed SCHEMA_INVALID", err)
	}
	if len(appsDomain.jfInstalls) != 0 || len(core.jfCalls) != 0 {
		t.Fatalf("a refused install reached the domain verb or the registrar: installs=%+v registers=%+v", appsDomain.jfInstalls, core.jfCalls)
	}

	// 腿 2:upgrade(jellyfin)错位声明同拒,零升级动词。
	if _, err := surface.Upgrade(context.Background(), "usr-admin123", "app-jf", 3, api.OfficialUpgradeRequest{
		HostPort: 8097,
		MediaMounts: []api.OfficialMediaMountView{
			{SharedFolderID: "sf-movies", HostPath: "/srv/elsewhere"},
		},
		AcceptNoRollbackGuarantee: true,
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("mismatched upgrade declaration = %v, want typed SCHEMA_INVALID", err)
	}
	if len(appsDomain.jfUpgrades) != 0 {
		t.Fatalf("a refused upgrade reached the domain verb: %+v", appsDomain.jfUpgrades)
	}

	// 腿 3:install(immich)external 同形错位(folderId/hostDir)同拒。
	if _, err := surface.InstallImmich(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Photos", HostPort: 2283,
		External: []api.OfficialExternalLibraryView{
			{FolderID: "sf-pics", HostDir: "/etc"},
		},
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("mismatched external declaration = %v, want typed SCHEMA_INVALID", err)
	}
	if len(appsDomain.imInstalls) != 0 {
		t.Fatalf("a refused install reached the domain verb: %+v", appsDomain.imInstalls)
	}

	// 腿 4:folderID 不在台账 = Core 的 typed NOT_FOUND 逐字上抛,零域动词。
	appsDomain, core, surface, _ = newFixture()
	if _, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
		MediaMounts: []api.OfficialMediaMountView{
			{SharedFolderID: "sf-unknown", HostPath: "/nas/media/movies"},
		},
	}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unregistered folder declaration = %v, want typed NOT_FOUND from the core ledger", err)
	}
	if len(appsDomain.jfInstalls) != 0 {
		t.Fatalf("a refused install reached the domain verb: %+v", appsDomain.jfInstalls)
	}

	// 腿 5:台账不可达 = typed SERVER_BUSY fail-closed,零域动词(台账
	// 不可达不是「无声明可核」)。
	appsDomain, core, surface, _ = newFixture()
	core.folderErr = errs.E(errs.CodeServerBusy,
		"nas-manager: core folder channel: get folder: the core is unreachable (connection refused)")
	if _, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
		MediaMounts: []api.OfficialMediaMountView{
			{SharedFolderID: "sf-movies", HostPath: "/nas/media/movies"},
		},
	}); !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("unreachable ledger = %v, want typed SERVER_BUSY (fail-closed)", err)
	}
	if len(appsDomain.jfInstalls) != 0 {
		t.Fatalf("an install over an unconsultable ledger reached the domain verb: %+v", appsDomain.jfInstalls)
	}

	// 腿 6(回归):一致声明照常进域动词(compose 放置在域内发生)。
	appsDomain, _, surface, _ = newFixture()
	if _, err := surface.InstallJellyfin(context.Background(), "usr-admin123", api.OfficialInstallRequest{
		Name: "Media", HostPort: 8096,
		MediaMounts: []api.OfficialMediaMountView{
			{SharedFolderID: "sf-movies", HostPath: "/nas/media/movies"},
		},
	}); err != nil {
		t.Fatalf("consistent declaration refused: %v", err)
	}
	if len(appsDomain.jfInstalls) != 1 || appsDomain.jfInstalls[0].MediaMounts[0].HostPath != "/nas/media/movies" {
		t.Fatalf("consistent install spec = %+v", appsDomain.jfInstalls)
	}
}

/* --- 操作员回退入口(naslo-1m6iy) --------------------------------------- */

// TestOfficialRecoveryRollbackFace 钉回退入口在编排面的三条纪律(修前红:
// 路由缺席 404;本测经生产装配的 HTTP 面走,门序与生产一致):
//   - env 端口键鉴别前置:鉴别不了的 uid 不触达域动词(typed NOT_FOUND,
//     Start/Stop 同纪律);
//   - 确认布尔与 actor 逐字到达域动词;
//   - 域动词的 typed 拒绝(资格词逐字)与成功投影(journal 行视图)原样
//     透传,编排面不翻译、不折算。
func TestOfficialRecoveryRollbackFace(t *testing.T) {
	appsDomain := &fakeOfficialApps{
		jfApp: officialTestApp("app-jf", "Media"),
		rollbackJournal: apps.UpgradeJournal{
			ID: "upgj-1", AppUID: "app-jf", Phase: apps.PhasePrepared,
			SettledOutcome: apps.OutcomeFailed, RecoveryEligibility: apps.RecoveryNone,
			FromGeneration: "12.0", ToGeneration: "12.1.0",
			Evidence:  "declaration backup facts | rollback observed: declarations restored from the proven backup",
			UpdatedAt: time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC),
		},
	}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)

	// 鉴别前置:env 缺席的 uid = typed NOT_FOUND,域动词零接触。
	if _, err := surface.RecoveryRollback(context.Background(), "usr-admin123", "app-missing", true); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("rollback of an env-less app = %v, want typed NOT_FOUND", err)
	}
	if len(appsDomain.rollbacks) != 0 {
		t.Fatalf("an unidentifiable app reached the domain rollback verb: %+v", appsDomain.rollbacks)
	}

	// 生产同一门序的 HTTP 面:合成 admin cookie → 会话门 → admin 门。
	resolver := &actorSessionResolver{token: []byte("test-token")}
	svc, err := api.NewOfficialAppsService(api.OfficialAppsDeps{
		Surface:   surface,
		Sessions:  resolver,
		Authorize: managerPrincipalAdmin("apps"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	cookie, err := resolver.mint("usr-admin123", identity.RoleAdmin, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	do := func(body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/apps/official/app-jf/recovery/rollback",
			strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: api.SessionCookieName, Value: cookie})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	resp := do(`{"confirmRollback":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("recovery rollback = %d, want 200", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		JournalID           string `json:"journalId"`
		Phase               string `json:"phase"`
		SettledOutcome      string `json:"settledOutcome"`
		RecoveryEligibility string `json:"recoveryEligibility"`
		FromGeneration      string `json:"fromGeneration"`
		ToGeneration        string `json:"toGeneration"`
		Evidence            string `json:"evidence"`
		UpdatedAt           string `json:"updatedAt"`
	}
	if err := jsonx.DecodeStrict(raw, &view); err != nil {
		t.Fatalf("recovery view decode: %v", err)
	}
	if view.JournalID != "upgj-1" || view.SettledOutcome != "failed" ||
		view.RecoveryEligibility != "none" || !strings.Contains(view.Evidence, "rollback observed") ||
		view.UpdatedAt != jsonx.FormatTime(appsDomain.rollbackJournal.UpdatedAt) {
		t.Fatalf("recovery view = %+v, want the settled journal projection", view)
	}
	if len(appsDomain.rollbacks) != 1 || appsDomain.rollbacks[0].uid != "app-jf" ||
		appsDomain.rollbacks[0].actor != "usr-admin123" || !appsDomain.rollbacks[0].confirm {
		t.Fatalf("domain rollback calls = %+v, want one confirmed call as the authenticated actor", appsDomain.rollbacks)
	}

	// 域 typed 拒绝逐字透传(资格词在 details 里原样)。
	appsDomain.rollbackErr = errs.E(errs.CodeDependencyBlocked,
		"apps: the parked journal is manual-recovery-required; automatic rollback is refused by the no-data-downgrade ruling",
		"uid", "app-jf", "recoveryEligibility", "manual-recovery-required")
	resp = do(`{"confirmRollback":true}`)
	appsDomain.rollbackErr = nil
	if resp.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("typed refusal = %d, want %d", resp.StatusCode, errs.CodeDependencyBlocked.HTTPStatus())
	}
	raw, err = io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := jsonx.DecodeStrict(raw, &envelope); err != nil {
		t.Fatalf("refusal decode: %v", err)
	}
	if envelope.Error.Code != "DEPENDENCY_BLOCKED" ||
		envelope.Error.Details["recoveryEligibility"] != "manual-recovery-required" {
		t.Fatalf("refusal envelope = %+v, want the eligibility word verbatim", envelope.Error)
	}
	// 拒绝在域 fake 内短路(与 api stub 同纪律:失败调用不记入成功账)。
	if len(appsDomain.rollbacks) != 1 {
		t.Fatalf("domain rollback calls = %+v, want only the successful call recorded", appsDomain.rollbacks)
	}
}

// 观察面(naslo-sqfed):鉴别前置(env 端口键)→ 域 verbPs 读回 → 三值
// 收据逐字段投影。两态收据(运行中/停止)逐字段钉;typed 词形(鉴别
// NOT_FOUND 零域接触、已卸载 DEPENDENCY_BLOCKED、引擎不可证
// OPERATION_UNCERTAIN)逐字透传。
func TestOfficialObserveRuntimeFace(t *testing.T) {
	appsDomain := &fakeOfficialApps{
		jfApp: officialTestApp("app-jf", "Media"),
		imApp: officialTestApp("app-im", "Photos"),
		jfObserveRes: apps.RuntimeReceipt{
			Command: "ps", AppID: "app-jf", Known: true,
			Services: []apps.ServiceState{{
				Service: "jellyfin", Container: "nas-app-jf-jellyfin-1",
				Image: "jellyfin/jellyfin:12.1", State: "running", Health: "", ExitCode: 0,
			}},
			Redriven: 1, Adjudicated: true, Parked: false,
		},
	}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)
	writeOfficialEnv(t, dir, "app-im", officialImmichEnvPortKey, 2283)

	// 鉴别前置:env 缺席的 uid = typed NOT_FOUND,域动词零接触(从未安装/
	// 盘面被外部清空/无端口键的非托管面——同一词形,不猜集成)。
	if _, err := surface.ObserveRuntime(context.Background(), "app-missing"); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("observe of an env-less app = %v, want typed NOT_FOUND", err)
	}
	if len(appsDomain.jfObserves)+len(appsDomain.imObserves) != 0 {
		t.Fatalf("an unidentifiable app reached the domain observe verbs: jf=%v im=%v",
			appsDomain.jfObserves, appsDomain.imObserves)
	}

	// jellyfin 腿:运行中收据逐字段投影(引擎原词 + settle 事实如实)。
	view, err := surface.ObserveRuntime(context.Background(), "app-jf")
	if err != nil {
		t.Fatalf("observe jellyfin: %v", err)
	}
	if view.Command != "ps" || view.UID != "app-jf" || view.Redriven != 1 || !view.Adjudicated || view.Parked {
		t.Fatalf("jellyfin observation = %+v, want the ps receipt projected verbatim", view)
	}
	if len(view.Services) != 1 {
		t.Fatalf("jellyfin services = %+v, want the read-back row", view.Services)
	}
	svc := view.Services[0]
	if svc.Service != "jellyfin" || svc.Container != "nas-app-jf-jellyfin-1" ||
		svc.Image != "jellyfin/jellyfin:12.1" || svc.State != "running" || svc.Health != "" || svc.ExitCode != 0 {
		t.Fatalf("jellyfin service row = %+v, want engine words verbatim (ps health '' stays '')", svc)
	}
	if len(appsDomain.jfObserves) != 1 || appsDomain.jfObserves[0] != "app-jf" {
		t.Fatalf("domain observe calls = %v, want exactly one for app-jf", appsDomain.jfObserves)
	}

	// immich 腿:停止收据——Known 且空 services 是「项目不存在」的可证
	// 事实,如实投影(不折算成别的词)。
	appsDomain.imObserveRes = apps.RuntimeReceipt{Command: "ps", AppID: "app-im", Known: true}
	view, err = surface.ObserveRuntime(context.Background(), "app-im")
	if err != nil {
		t.Fatalf("observe immich: %v", err)
	}
	if view.Command != "ps" || view.UID != "app-im" || len(view.Services) != 0 ||
		view.Redriven != 0 || view.Adjudicated || view.Parked {
		t.Fatalf("immich observation = %+v, want the known-empty receipt verbatim", view)
	}
	if len(appsDomain.imObserves) != 1 || appsDomain.imObserves[0] != "app-im" {
		t.Fatalf("domain observe calls = %v, want exactly one for app-im", appsDomain.imObserves)
	}

	// 域 typed 拒绝逐字透传:已卸载行 DEPENDENCY_BLOCKED(生命周期观察
	// 不服务已停止管理的应用)。
	appsDomain.observeErr = errs.E(errs.CodeDependencyBlocked,
		"app app-jf is Uninstalled; jellyfin verbs require an Active app", "uid", "app-jf", "status", "Uninstalled")
	_, err = surface.ObserveRuntime(context.Background(), "app-jf")
	appsDomain.observeErr = nil
	if err == nil || !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("observe of an uninstalled app = %v, want typed DEPENDENCY_BLOCKED passthrough", err)
	}

	// 引擎不可证腿(Known=false 的 typed 降级)逐字上抛——三值合同的本面
	// 形状:UNCERTAIN 的 typed 词就是诚实报告,绝不折算成空收据。
	appsDomain.observeErr = errs.E(errs.CodeOperationUncertain,
		"apps: the runtime leg settled unprovable (compose ps)", "uid", "app-jf")
	_, err = surface.ObserveRuntime(context.Background(), "app-jf")
	if err == nil || !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unprovable observe leg = %v, want typed OPERATION_UNCERTAIN passthrough", err)
	}
	if len(appsDomain.jfObserves) != 1 {
		t.Fatalf("failed observe calls recorded = %v, want failures kept out of the success ledger", appsDomain.jfObserves)
	}
}

// 观察读门(naslo-sqfed):GET runtime 是 §7『应用详情、基本状态』的登录
// 会话读面——匿名 401;USER 会话 200(不套 admin 写门,apps.go GET
// runtime/drift 同门先例);admin 会话 200 + 投影逐字段。
func TestOfficialObserveRuntimeReadGate(t *testing.T) {
	appsDomain := &fakeOfficialApps{
		jfApp: officialTestApp("app-jf", "Media"),
		jfObserveRes: apps.RuntimeReceipt{
			Command: "ps", AppID: "app-jf", Known: true,
			Services: []apps.ServiceState{{
				Service: "jellyfin", Container: "nas-app-jf-jellyfin-1",
				State: "running", Health: "", ExitCode: 0,
			}},
		},
	}
	core := &fakeOfficialCore{}
	surface, dir := officialSurface(t, appsDomain, core)
	writeOfficialEnv(t, dir, "app-jf", officialJellyfinEnvPortKey, 8096)
	resolver := &actorSessionResolver{token: []byte("test-token")}
	svc, err := api.NewOfficialAppsService(api.OfficialAppsDeps{
		Surface:   surface,
		Sessions:  resolver,
		Authorize: managerPrincipalAdmin("apps"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)

	do := func(cookie string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/apps/official/app-jf/runtime", nil)
		if err != nil {
			t.Fatal(err)
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: api.SessionCookieName, Value: cookie})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	// 匿名 → 401(读门也是会话门)。
	if resp := do(""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous observe = %d, want 401", resp.StatusCode)
	}
	if len(appsDomain.jfObserves) != 0 {
		t.Fatalf("ungated observe reached the domain: %v", appsDomain.jfObserves)
	}

	// USER 会话 → 200(登录会话可读;authorizer 是写门,读面不经过它)。
	userCookie, err := resolver.mint("usr-alice456", identity.RoleUser, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	resp := do(userCookie)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("USER observe = %d body %s, want 200 (session read, not 403)", resp.StatusCode, body)
	}

	// admin 会话 → 200,投影逐字段(引擎原词 + settle 事实)。
	adminCookie, err := resolver.mint("usr-admin123", identity.RoleAdmin, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	resp = do(adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin observe = %d, want 200", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		Command  string `json:"command"`
		UID      string `json:"uid"`
		Services []struct {
			Service   string `json:"service"`
			Container string `json:"container"`
			Image     string `json:"image"`
			State     string `json:"state"`
			Health    string `json:"health"`
			ExitCode  int    `json:"exitCode"`
		} `json:"services"`
		Redriven    int  `json:"redriven"`
		Adjudicated bool `json:"adjudicated"`
		Parked      bool `json:"parked"`
	}
	if err := jsonx.DecodeStrict(raw, &view); err != nil {
		t.Fatalf("observation decode: %v", err)
	}
	if view.Command != "ps" || view.UID != "app-jf" || len(view.Services) != 1 ||
		view.Services[0].Service != "jellyfin" || view.Services[0].State != "running" ||
		view.Services[0].Health != "" || view.Redriven != 0 || view.Adjudicated || view.Parked {
		t.Fatalf("observation = %+v, want the ps receipt projected verbatim", view)
	}
	if len(appsDomain.jfObserves) != 2 || appsDomain.jfObserves[0] != "app-jf" || appsDomain.jfObserves[1] != "app-jf" {
		t.Fatalf("domain observe calls = %v, want one per gated request", appsDomain.jfObserves)
	}
}
