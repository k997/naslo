package managercore

// sharingwiring_ftpsftp_test.go — SFTPGo 生产面在 Manager 的装配级钉测
// (naslo-ipkw7.2):本票只钉假体(真二进制竖切归 tests/vm 与 providers/
// ftpsftp 的既有 vertical_test.go),钉面:
//   - 装配:临时 dataDir + 真 sqlite(完整迁移链)+ fake Core 通道,断言
//     provider_instances 落恰一条 sftpgo 登记(pin- 前缀 / Confirmed /
//     NASCreated / marker 指向受控配置),受控目录与两封空模板在场,且
//     配置与 dump 在装配期零落盘(零宿主落笔)。
//   - Surface 四方法:未知 UID 一律 typed NOT_FOUND(存在性单点在登记
//     面,不发明枚举)。
//   - 空代际:零 Enabled binding 时 Reconcile 渲染出零监听 + 零账号(落
//     盘字节断言,naslo-inkb 语义)。
//   - binding 驱动力:Enabled SFTP binding × Core 授权行 × 已供给账号
//     → 监听与该账号进 dump;已授权未供给的账号不进 dump(门关闭)。
//   - 守卫:同账号两个不同目录 → typed 拒绝;Enabled FTP binding 而部署
//     未配 FTP 监听 → typed 拒绝(两者都发生在任何宿主触碰之前)。
//   - 写后必观察:供给/撤回后重读落盘 dump 的投影,restartPending 逐字
//     携带(不折进 state)。
//
// 装配复用 sharingwiring_test.go 的 fakeCorePlane 与真实 Manager 库搭
// 法:同一核心处理器与同一条 Core 通道契约,不另造替身。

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
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// sftpTestAccountHash 是供给测试用的口令哈希形态(与渲染入口的
// validateSecretHash 同门:$ 前缀家族;不是任何真实秘密)。
const sftpTestAccountHash = "$argon2id$v=19$m=65536,t=3,p=1$c2FsdHNhbHRzYWx0c2FsdA$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U"

// sftpTestPublicKey 是供给测试用的公钥行(形状门只校验单行/无控制字符;
// 密钥类型真实性归后端装载校验)。
const sftpTestPublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKeyMaterialOnly0000000000000000 test@naslo"

// assembleFTPSFTPForTest 构造 SFTPGo 面竖切:复用 sharing 面的装配
// (真 Manager 库 + fake Core 通道 + 同一 NFS/SMB 注入形状),返回装配
// 与 Core 替身。SFTP 部署事实用缺省(回环 2022、无 FTP 监听),测试按需
// 经 assembleFTPSFTPFace 直接构造带 FTP 的部署。
func assembleFTPSFTPForTest(t *testing.T) (*sharingWiring, *fakeCorePlane) {
	t.Helper()
	w, _, core := assembleSharingForTest(t)
	if w.sftp == nil {
		t.Fatal("the sharing assembly must carry the sftpgo face (assembleFTPSFTPFace)")
	}
	return w, core
}

// TestManagerFTPSFTPAssemblyRegistersInstance:装配落恰一条 sftpgo 登记
// (pin- 形状 / Confirmed / NASCreated / marker 指向受控配置);受控目录
// 与两封空邮件模板在场;配置与 dump 在装配期零落盘。
func TestManagerFTPSFTPAssemblyRegistersInstance(t *testing.T) {
	w, _ := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	recs, err := instance.List(ctx, w.db)
	if err != nil {
		t.Fatalf("instance.List: %v", err)
	}
	var rec *instance.Record
	for i := range recs {
		if recs[i].Provider == ftpsftp.ProviderKind {
			if rec != nil {
				t.Fatalf("the sharing assembly must register exactly one sftpgo instance, got several")
			}
			rec = &recs[i]
		}
	}
	if rec == nil {
		t.Fatal("no sftpgo registration landed at assembly")
	}
	if rec.UID != w.sftp.uid {
		t.Fatalf("registration uid = %q, want the face's uid %q", rec.UID, w.sftp.uid)
	}
	if !strings.HasPrefix(rec.UID, "pin-") || len(rec.UID) != 26 {
		t.Fatalf("registration uid = %q, want the pin-* 26-character registry shape", rec.UID)
	}
	if rec.IdentityState != instance.StateConfirmed || rec.Creation != instance.CreationNASCreated {
		t.Fatalf("registration = %+v, want Confirmed/NASCreated", rec)
	}
	if rec.CreationMarker != w.sftp.spec.ConfigPath {
		t.Fatalf("creation marker = %q, want the managed config path %q", rec.CreationMarker, w.sftp.spec.ConfigPath)
	}
	// 受控目录形状:<DataDir>/sftpgo(0700)+ templates/email 下两封空模板
	// (2.7.6 实测:缺任一 = 后端启动即退;文件存在即可)。
	stateDir := filepath.Dir(w.sftp.spec.ConfigPath)
	if fi, serr := os.Stat(stateDir); serr != nil || !fi.IsDir() {
		t.Fatalf("controlled instance directory %s missing: %v", stateDir, serr)
	} else if fi.Mode().Perm() != 0o700 {
		t.Fatalf("controlled instance directory mode = %o, want 0700", fi.Mode().Perm())
	}
	for _, name := range sftpEmailTemplates {
		p := filepath.Join(stateDir, "templates", "email", name)
		fi, serr := os.Stat(p)
		if serr != nil || !fi.Mode().IsRegular() {
			t.Fatalf("email template %s missing (the backend refuses to boot without it): %v", p, serr)
		}
	}
	// 装配零宿主落笔:配置与 dump 在首次 Apply 之前不落盘。
	for _, p := range []string{w.sftp.spec.ConfigPath, w.sftp.usersDumpPath} {
		if _, serr := os.Stat(p); !errors.Is(serr, fs.ErrNotExist) {
			t.Fatalf("managed file %s must not exist before the first apply (zero host touch at assembly), stat = %v", p, serr)
		}
	}
}

// TestManagerFTPSFTPAssemblyRefusesUnmarkedManagedConfig(naslo-vhgcy 同批):
// 受管配置在位但不携带 naslo 标记(外来替换/宿主编辑/v1 旧标记形态)=
// 装配 typed 拒绝,错误点名受管配置与处置办法(备份移出 + 重启)。拒绝发
// 生在任何登记写之前——provider_instances 零新增行;外来字节原样保留。
// 配置缺席的铸造分支与带标记读回分支由既有装配/重装配钉测钉死(本票不改
// 这两条)。
func TestManagerFTPSFTPAssemblyRefusesUnmarkedManagedConfig(t *testing.T) {
	dir := t.TempDir()
	db := openManagerTestDBForTest(t)
	_, coreClient := newFakeCoreChannelForTest(t)
	ctx := context.Background()
	stateDir := filepath.Join(dir, sftpStateDirName)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(stateDir, "sftpgo.json")
	const foreign = `{"sftpgo":{"data_directory":"externally-edited"}}`
	if err := os.WriteFile(configPath, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	before := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind)
	_, err := assembleFTPSFTPFace(ctx, db, coreClient, dir, nil)
	if err == nil {
		t.Fatal("assembly over an unmarked managed config: err = nil, want the typed refusal")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("unmarked managed config err = %v, want typed RESOURCE_VERSION_CONFLICT (aligned with the baseline drift refusal)", err)
	}
	if msg := err.Error(); !strings.Contains(msg, configPath) || !strings.Contains(msg, "back it up and move it out of the managed path") {
		t.Fatalf("refusal %q must name the managed config and the remediation", msg)
	}
	if after := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind); after != before {
		t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero (no half facts)", after-before)
	}
	raw, rerr := os.ReadFile(configPath)
	if rerr != nil || string(raw) != foreign {
		t.Fatalf("the refusal must leave the foreign bytes in place, got %q (%v)", raw, rerr)
	}
}

// TestManagerFTPSFTPSurfaceUnknownUID:四方法的未知 UID(形状合法但未登
// 记)一律 typed NOT_FOUND——存在性单点在登记面,本面不发明枚举。
func TestManagerFTPSFTPSurfaceUnknownUID(t *testing.T) {
	w, _ := assembleFTPSFTPForTest(t)
	ctx := context.Background()
	absent := instance.MintUID()

	if _, err := w.sftp.Observation(ctx, absent); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Observation(%s) err = %v, want typed NOT_FOUND", absent, err)
	}
	if _, err := w.sftp.Users(ctx, absent); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Users(%s) err = %v, want typed NOT_FOUND", absent, err)
	}
	pw := "a-long-enough-password-42"
	if _, err := w.sftp.SetUser(ctx, absent, "alu", api.SharingFTPSFTPUserSet{Password: &pw}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("SetUser(%s) err = %v, want typed NOT_FOUND", absent, err)
	}
	if _, err := w.sftp.ClearUser(ctx, absent, "alu"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("ClearUser(%s) err = %v, want typed NOT_FOUND", absent, err)
	}
}

// TestManagerFTPSFTPEmptyGenerationLandsZeroListenersAndAccounts:零
// Enabled binding 时渲染出零监听 + 零账号的合法空代际(naslo-inkb:末位
// 退出必须落盘,已停用的旧代际不得继续占据协议面)。断言落盘字节。
func TestManagerFTPSFTPEmptyGenerationLandsZeroListenersAndAccounts(t *testing.T) {
	w, _ := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	receipt, err := w.sftp.Reconcile(ctx)
	if err != nil {
		t.Fatalf("empty-generation Reconcile: %v", err)
	}
	if receipt.State != ftpsftp.StateApplied {
		t.Fatalf("receipt state = %s (%s), want applied", receipt.State, receipt.Detail)
	}
	if !receipt.RestartPending {
		t.Fatal("receipt must carry restartPending=true (the backend has no hot reload, pinned live on 2.7.6)")
	}
	cfgRaw, err := os.ReadFile(w.sftp.spec.ConfigPath)
	if err != nil {
		t.Fatalf("the empty generation must still land the config bytes: %v", err)
	}
	// 零监听 = 两个协议段都不发射(渲染器的 omitempty:无监听即无段);
	// 配置仍携带实例身份锚(登记契约不变)。
	var cfgDoc map[string]json.RawMessage
	if err := json.Unmarshal(cfgRaw, &cfgDoc); err != nil {
		t.Fatalf("the landed config must be JSON: %v", err)
	}
	if _, ok := cfgDoc["sftpd"]; ok {
		t.Fatalf("zero enabled sftp bindings must render no sftpd section, got:\n%s", cfgRaw)
	}
	if _, ok := cfgDoc["ftpd"]; ok {
		t.Fatalf("zero enabled ftp bindings must render no ftpd section, got:\n%s", cfgRaw)
	}
	anchor, ok := cfgDoc["naslo"]
	if !ok || !strings.Contains(string(anchor), w.sftp.uid) {
		t.Fatalf("the landed config must carry the instance identity anchor %q, got:\n%s", w.sftp.uid, cfgRaw)
	}
	usersRaw, err := os.ReadFile(w.sftp.usersDumpPath)
	if err != nil {
		t.Fatalf("the empty generation must still land the users dump: %v", err)
	}
	views, err := ftpsftp.ViewUsersDump(string(usersRaw))
	if err != nil {
		t.Fatalf("the landed dump must parse as the managed shape: %v", err)
	}
	if len(views) != 0 {
		t.Fatalf("the empty generation carries %d accounts, want zero", len(views))
	}
}

// TestManagerFTPSFTPBindingDrivesRenderInput:Enabled SFTP binding 驱动监听
// 进入渲染输入;已供给账号进 dump,已授权未供给账号不进(门关闭)。断言
// 渲染输入与落盘字节两条腿。
func TestManagerFTPSFTPBindingDrivesRenderInput(t *testing.T) {
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	// 授权行事实(派生单点在 Core,替身只回投影):boss 已供给,ghost 未
	// 供给——两者都被授权,门只在供给上。
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{
		{Username: "boss", Access: "RW"},
		{Username: "ghost", Access: "RW"},
	}
	core.mu.Unlock()

	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, mustSFTPBindingSpec(t, "SFTP", "media-sftp")); err != nil {
		t.Fatalf("insert sftp binding: %v", err)
	}
	if err := w.sftp.setAccount(ctx, sftpAccount{Username: "boss", SecretHash: sftpTestAccountHash}); err != nil {
		t.Fatalf("supply boss: %v", err)
	}

	cfgIn, usersIn, err := w.sftp.renderInput(ctx)
	if err != nil {
		t.Fatalf("renderInput: %v", err)
	}
	if len(cfgIn.SFTP) != 1 || cfgIn.SFTP[0].Address != "127.0.0.1" || cfgIn.SFTP[0].Port != 2022 {
		t.Fatalf("render input sftp listeners = %+v, want the deployment listener 127.0.0.1:2022", cfgIn.SFTP)
	}
	if len(cfgIn.FTP) != 0 {
		t.Fatalf("render input ftp listeners = %+v, want none (no enabled ftp binding)", cfgIn.FTP)
	}
	if len(usersIn.Users) != 1 || usersIn.Users[0].Username != "boss" {
		t.Fatalf("render input users = %+v, want exactly the supplied account boss", usersIn.Users)
	}
	if usersIn.Users[0].Dir != filepath.Join(coreRootPathForTest(t, w), "media") {
		t.Fatalf("boss home dir = %q, want the core root path joined with the folder path", usersIn.Users[0].Dir)
	}

	// 落盘代际:监听段与账号面同时进字节。
	receipt, err := w.sftp.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if receipt.State != ftpsftp.StateApplied {
		t.Fatalf("receipt state = %s (%s), want applied", receipt.State, receipt.Detail)
	}
	cfgRaw, err := os.ReadFile(w.sftp.spec.ConfigPath)
	if err != nil {
		t.Fatalf("read landed config: %v", err)
	}
	if !strings.Contains(string(cfgRaw), `"port": 2022`) {
		t.Fatalf("the landed config must carry the sftp listener, got:\n%s", cfgRaw)
	}
	usersRaw, err := os.ReadFile(w.sftp.usersDumpPath)
	if err != nil {
		t.Fatalf("read landed dump: %v", err)
	}
	views, err := ftpsftp.ViewUsersDump(string(usersRaw))
	if err != nil {
		t.Fatalf("ViewUsersDump: %v", err)
	}
	if len(views) != 1 || views[0].Username != "boss" || views[0].Access != "RW" {
		t.Fatalf("landed accounts = %+v, want exactly boss/RW", views)
	}
	if strings.Contains(string(usersRaw), "ghost") {
		t.Fatalf("the unsupplied (but authorized) account ghost must not enter the dump — the gate is closed, got:\n%s", usersRaw)
	}

	// 账号面读回:pending 投「授权行在、凭据未供给」的账号。
	view, err := w.sftp.Users(ctx, w.sftp.uid)
	if err != nil {
		t.Fatalf("Users: %v", err)
	}
	if len(view.Users) != 1 || view.Users[0].Username != "boss" || view.Users[0].Display != "RW" || view.Users[0].Status != "enabled" {
		t.Fatalf("users view = %+v, want boss enabled/RW", view.Users)
	}
	if len(view.Pending) != 1 || view.Pending[0] != "ghost" {
		t.Fatalf("pending = %v, want exactly ghost (authorized, unsupplied)", view.Pending)
	}
}

// TestManagerFTPSFTPRefusesSameAccountTwoDirectories:一个账号无法诚实承
// 载两个 home_dir——两条不同目录的绑定授权同一账号 = typed 拒绝,且不发
// 生任何宿主触碰(渲染输入构造期拒绝)。
func TestManagerFTPSFTPRefusesSameAccountTwoDirectories(t *testing.T) {
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	// 同一空间下的第二个 folder(folder 事实来自 Core 通道,替身按资源
	// 键出集)。
	const secondFolderUID = "shf-manager000000000002"
	core.mu.Lock()
	core.folders[testRootUID] = append(core.folders[testRootUID], CoreFolder{
		UID: secondFolderUID, RootUID: testRootUID, Name: "photos", Path: "photos", EntityVersion: 1,
	})
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()

	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, mustSFTPBindingSpec(t, "SFTP", "media-sftp")); err != nil {
		t.Fatalf("insert first sftp binding: %v", err)
	}
	if _, _, err := insertManagerBinding(ctx, w.db, secondFolderUID, mustSFTPBindingSpec(t, "SFTP", "photos-sftp")); err != nil {
		t.Fatalf("insert second sftp binding: %v", err)
	}
	if err := w.sftp.setAccount(ctx, sftpAccount{Username: "boss", SecretHash: sftpTestAccountHash}); err != nil {
		t.Fatalf("supply boss: %v", err)
	}

	if _, _, err := w.sftp.renderInput(ctx); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("renderInput err = %v, want the typed schema refusal for one account on two directories", err)
	}
	if _, err := w.sftp.Reconcile(ctx); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Reconcile err = %v, want the typed schema refusal (zero host touch)", err)
	}
	// 零宿主触碰:拒绝发生在 Apply 之前,两个管理文件都不在场。
	for _, p := range []string{w.sftp.spec.ConfigPath, w.sftp.usersDumpPath} {
		if _, serr := os.Stat(p); !errors.Is(serr, fs.ErrNotExist) {
			t.Fatalf("the refused render must not touch %s, stat = %v", p, serr)
		}
	}
}

// TestManagerFTPSFTPRefusesFTPBindingWithoutDeploymentListener:Enabled FTP
// binding 而部署未配 FTP 监听 = typed 拒绝(渲染一个不服务它的代际是
// fail-open,naslo-7fs5)。同一部署配了 FTP 监听时同一输入成立(对照腿)。
func TestManagerFTPSFTPRefusesFTPBindingWithoutDeploymentListener(t *testing.T) {
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	// 先落一次空代际:受控配置在场并携带实例 UID(同路径重装配的身份事实
	// 源;零 binding 的合法空代际,naslo-inkb)。
	if _, err := w.sftp.Reconcile(ctx); err != nil {
		t.Fatalf("empty-generation Reconcile: %v", err)
	}

	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()
	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, mustSFTPBindingSpec(t, "FTP", "media-ftp")); err != nil {
		t.Fatalf("insert ftp binding: %v", err)
	}
	if err := w.sftp.setAccount(ctx, sftpAccount{Username: "boss", SecretHash: sftpTestAccountHash}); err != nil {
		t.Fatalf("supply boss: %v", err)
	}

	if _, _, err := w.sftp.renderInput(ctx); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("renderInput err = %v, want the typed refusal for an enabled ftp binding without a deployment listener", err)
	}
	if _, err := w.sftp.Reconcile(ctx); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Reconcile err = %v, want the typed refusal (zero host touch)", err)
	}

	// 对照腿:同一台账事实在配了 FTP 监听的部署上可渲染(监听事实是装配
	// 输入的常量部分)。
	withFTP, err := assembleFTPSFTPFace(ctx, w.db, w.core, filepath.Dir(filepath.Dir(w.sftp.spec.ConfigPath)), &SFTPConfig{
		Address: "127.0.0.1", SFTPPort: 2022,
		FTP: &SFTPFTPConfig{Port: 2121, TLSMode: "plain"},
	})
	if err != nil {
		t.Fatalf("assemble with ftp listener: %v", err)
	}
	if withFTP.uid != w.sftp.uid {
		t.Fatalf("same-path re-assembly minted a new identity %s, want %s", withFTP.uid, w.sftp.uid)
	}
	cfgIn, _, err := withFTP.renderInput(ctx)
	if err != nil {
		t.Fatalf("renderInput with ftp listener: %v", err)
	}
	if len(cfgIn.FTP) != 1 || cfgIn.FTP[0].Port != 2121 || cfgIn.FTP[0].TLSMode != ftpsftp.TLSNone {
		t.Fatalf("render input ftp listeners = %+v, want the deployment listener 127.0.0.1:2121/plain", cfgIn.FTP)
	}
	if len(cfgIn.SFTP) != 0 {
		t.Fatalf("render input sftp listeners = %+v, want none (no enabled sftp binding)", cfgIn.SFTP)
	}
}

// TestManagerFTPSFTPSetUserHashesAtSupplyBoundary:供给动词在供给边界
// 完成 argon2id——落库只存哈希形态(明文零落库),写后必观察读回投影,
// 回执携带 restartPending。
func TestManagerFTPSFTPSetUserHashesAtSupplyBoundary(t *testing.T) {
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "alu", Access: "RW"}}
	core.mu.Unlock()
	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, mustSFTPBindingSpec(t, "SFTP", "media-sftp")); err != nil {
		t.Fatalf("insert sftp binding: %v", err)
	}

	const plaintext = "a-long-enough-password-42"
	view, err := w.sftp.SetUser(ctx, w.sftp.uid, "alu", api.SharingFTPSFTPUserSet{Password: stringPtr(plaintext)})
	if err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	if !view.Apply.RestartPending {
		t.Fatal("the edit receipt must carry restartPending=true (no hot reload)")
	}
	if view.Apply.State != string(ftpsftp.StateApplied) {
		t.Fatalf("apply state = %q (%s), want applied", view.Apply.State, view.Apply.Detail)
	}
	if view.User.Username != "alu" || view.User.Status != "enabled" || view.User.Display != "RW" {
		t.Fatalf("edit view user = %+v, want the read-back projection alu/enabled/RW", view.User)
	}
	// 明文零落库:供给行只持哈希形态;落盘 dump 同样只含哈希。
	accounts, err := w.sftp.listAccounts(ctx)
	if err != nil {
		t.Fatalf("listAccounts: %v", err)
	}
	if len(accounts) != 1 || accounts[0].Username != "alu" {
		t.Fatalf("supply rows = %+v, want exactly alu", accounts)
	}
	if accounts[0].SecretHash == plaintext || !strings.HasPrefix(accounts[0].SecretHash, "$argon2id$") {
		t.Fatalf("the supply row must hold the argon2id hash only, got %q", accounts[0].SecretHash)
	}
	dump, err := os.ReadFile(w.sftp.usersDumpPath)
	if err != nil {
		t.Fatalf("read landed dump: %v", err)
	}
	if strings.Contains(string(dump), plaintext) {
		t.Fatalf("the plaintext password must never reach the dump, got:\n%s", dump)
	}
	if !strings.Contains(string(dump), accounts[0].SecretHash) {
		t.Fatalf("the dump must carry the supplied hash form")
	}

	// 撤回:记录退出下一次渲染的 dump,写后观察投影为 NONE。
	cleared, err := w.sftp.ClearUser(ctx, w.sftp.uid, "alu")
	if err != nil {
		t.Fatalf("ClearUser: %v", err)
	}
	if cleared.User.Display != "NONE" {
		t.Fatalf("cleared edit view display = %q, want NONE (the record left the dump)", cleared.User.Display)
	}
	dump, err = os.ReadFile(w.sftp.usersDumpPath)
	if err != nil {
		t.Fatalf("read dump after clear: %v", err)
	}
	views, err := ftpsftp.ViewUsersDump(string(dump))
	if err != nil {
		t.Fatalf("ViewUsersDump after clear: %v", err)
	}
	if len(views) != 0 {
		t.Fatalf("the cleared account must leave the dump, got %+v", views)
	}
}

// TestManagerFTPSFTPSetUserRefusesShapeGates:供给端点的形状门先于任何落
// 库——越形名字 / 零凭据材料 / 坏公钥行都是 typed 422,供给表零行。
func TestManagerFTPSFTPSetUserRefusesShapeGates(t *testing.T) {
	w, _ := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	if _, err := w.sftp.SetUser(ctx, w.sftp.uid, "-bad-name", api.SharingFTPSFTPUserSet{PublicKeys: []string{sftpTestPublicKey}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("flag-shaped username err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := w.sftp.SetUser(ctx, w.sftp.uid, "alu", api.SharingFTPSFTPUserSet{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("no credential material err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := w.sftp.SetUser(ctx, w.sftp.uid, "alu", api.SharingFTPSFTPUserSet{PublicKeys: []string{"not a single line\nsecond"}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("multi-line public key err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := w.sftp.SetUser(ctx, w.sftp.uid, "alu", api.SharingFTPSFTPUserSet{Password: stringPtr("short")}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("short password err = %v, want typed SCHEMA_INVALID (the login-floor policy is reused)", err)
	}
	accounts, err := w.sftp.listAccounts(ctx)
	if err != nil {
		t.Fatalf("listAccounts: %v", err)
	}
	if len(accounts) != 0 {
		t.Fatalf("refused supplies must leave zero rows, got %+v", accounts)
	}
}

// mustSFTPBindingSpec 构造一条挂接输入(protocol 大写归一是域形状门的事,
// 测试按挂接面的归一后词形直接喂台账插入)。
func mustSFTPBindingSpec(t *testing.T, protocol, shareName string) sharing.BindingSpec {
	t.Helper()
	return sharing.BindingSpec{Protocol: protocol, ShareName: shareName, AccessSemantics: "NATIVE"}
}

func stringPtr(s string) *string { return &s }

// assembleFTPSFTPWithSuppliedAccount 构造带一条 Enabled SFTP binding 与已
// 供给账号 alu 的竖切(SetUser 记账测试共用)。
func assembleFTPSFTPWithSuppliedAccount(t *testing.T) (*sharingWiring, *fakeCorePlane) {
	t.Helper()
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "alu", Access: "RW"}}
	core.mu.Unlock()
	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, mustSFTPBindingSpec(t, "SFTP", "media-sftp")); err != nil {
		t.Fatalf("insert sftp binding: %v", err)
	}
	return w, core
}

// TestManagerFTPSFTPSetUserRecordsSupplyFact(naslo-rfi4y):宿主供给
// (sftpgo_accounts 落行)成功后,记账腿把 (SFTP, username) 记回 Core——
// 替身留痕的协议词与账号名逐字核对;供给回执不带记账噪音。
func TestManagerFTPSFTPSetUserRecordsSupplyFact(t *testing.T) {
	w, core := assembleFTPSFTPWithSuppliedAccount(t)
	ctx := context.Background()

	view, err := w.sftp.SetUser(ctx, w.sftp.uid, "alu", api.SharingFTPSFTPUserSet{Password: stringPtr("a-long-enough-password-42")})
	if err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	core.mu.Lock()
	records := append([]protocolCredentialRecord(nil), core.protocolCredentialRecords...)
	core.mu.Unlock()
	if len(records) != 1 || records[0].Protocol != "SFTP" || records[0].Name != "alu" {
		t.Fatalf("recorded supply facts = %+v, want exactly (SFTP, alu)", records)
	}
	if strings.Contains(view.Apply.Detail, "supply fact") {
		t.Fatalf("successful recording must not carry failure detail: %q", view.Apply.Detail)
	}
}

// TestManagerFTPSFTPSetUserKeepsSupplyWhenRecordingFails:记账腿失败不回
// 滚供给(记账是事实记录,不是供给的一部分)——SetUser 仍成功、供给行
// 与 dump 照常落定,失败以 detail 如实随行(SMB 供给编排的记账失败折算
// 同形:视图携带诚实事实,进程日志另留痕)。
func TestManagerFTPSFTPSetUserKeepsSupplyWhenRecordingFails(t *testing.T) {
	w, core := assembleFTPSFTPWithSuppliedAccount(t)
	ctx := context.Background()
	core.mu.Lock()
	core.credentialRecordStatus = http.StatusInternalServerError
	core.mu.Unlock()

	view, err := w.sftp.SetUser(ctx, w.sftp.uid, "alu", api.SharingFTPSFTPUserSet{Password: stringPtr("a-long-enough-password-42")})
	if err != nil {
		t.Fatalf("SetUser: %v (the recording failure must not fail the supply)", err)
	}
	if view.Apply.State != string(ftpsftp.StateApplied) {
		t.Fatalf("apply state = %q, want applied (the render chain is independent of the recording leg)", view.Apply.State)
	}
	if !strings.Contains(view.Apply.Detail, "SFTP host supply succeeded but the control-plane supply fact could not be recorded") {
		t.Fatalf("the edit receipt must carry the honest recording-failure detail: %q", view.Apply.Detail)
	}
	// 供给不回滚:sftpgo_accounts 行在,dump 收敛照常。
	accounts, err := w.sftp.listAccounts(ctx)
	if err != nil {
		t.Fatalf("listAccounts: %v", err)
	}
	if len(accounts) != 1 || accounts[0].Username != "alu" || accounts[0].SecretHash == "" {
		t.Fatalf("supply rows after failed recording = %+v, want the supplied alu row kept", accounts)
	}
	// 记账调用确实发生过(留痕对账,不是静默吞)。
	core.mu.Lock()
	records := append([]protocolCredentialRecord(nil), core.protocolCredentialRecords...)
	core.mu.Unlock()
	if len(records) != 1 || records[0].Name != "alu" {
		t.Fatalf("recorded supply facts = %+v, want the failed attempt on record", records)
	}
}

// TestManagerFTPSFTPSetUserRecordingRecordedFalseIsQuiet:Core 的决定性
// 「无事可记」(名字不是 PROTOCOL 主体——USER 臂的供给由 sftpgo_accounts
// 直接承载)是合法答案,不是失败:detail 零噪音。
func TestManagerFTPSFTPSetUserRecordingRecordedFalseIsQuiet(t *testing.T) {
	w, core := assembleFTPSFTPWithSuppliedAccount(t)
	ctx := context.Background()
	core.mu.Lock()
	core.credentialRecordStatus = -1
	core.mu.Unlock()

	view, err := w.sftp.SetUser(ctx, w.sftp.uid, "alu", api.SharingFTPSFTPUserSet{Password: stringPtr("a-long-enough-password-42")})
	if err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	if strings.Contains(view.Apply.Detail, "supply fact") {
		t.Fatalf("the nothing-to-record answer must not surface as failure detail: %q", view.Apply.Detail)
	}
}

// TestManagerFTPSFTPBindingLegPreflights:两条 binding 腿的 dry-run——协议
// token 各归各的视角,同一 Reconcile 链;prospective binding 的可渲染性
// 在落库前被门(实施期声明 FTP 腿而部署未配监听 = typed 拒绝;已在册行
// 走当前事实集;prospective folder 的授权行与现有账号面的同名冲突在预检
// 就拒)。
func TestManagerFTPSFTPBindingLegPreflights(t *testing.T) {
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	// 腿表的两条协议视角(同一渲染链):Protocol token 与任务书的词形一
	// 致,两条腿的 Reconcile 委托同一 sftpFace。
	if got := (ftpsftpBindingLeg{s: w, protocol: sharingProtocolSFTP}).Protocol(); got != "SFTP" {
		t.Fatalf("sftp leg protocol = %q, want SFTP", got)
	}
	if got := (ftpsftpBindingLeg{s: w, protocol: sharingProtocolFTP}).Protocol(); got != "FTP" {
		t.Fatalf("ftp leg protocol = %q, want FTP", got)
	}

	folder := sharing.Folder{
		UID: testFolderUID, Name: "media", SpaceUID: testRootUID, Path: "media", Status: sharing.FolderActive,
	}
	// prospective 行与挂接动词的构造同形(Status 未置,UID 未铸):create
	// 的预检就是这条形状。
	prospectiveSFTP := sharing.Binding{
		FolderUID: testFolderUID, Protocol: sharingProtocolSFTP, ShareName: "media-sftp",
		AccessSemantics: "NATIVE",
	}
	prospectiveFTP := sharing.Binding{
		FolderUID: testFolderUID, Protocol: sharingProtocolFTP, ShareName: "media-ftp",
		AccessSemantics: "NATIVE",
	}
	// 无 FTP 监听的部署:prospective FTP 腿 typed 拒绝(fail-open 禁)。
	if err := (ftpsftpBindingLeg{s: w, protocol: sharingProtocolFTP}).PreflightBindingRender(ctx, folder, prospectiveFTP); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("ftp preflight err = %v, want the typed refusal for a missing deployment listener", err)
	}
	// prospective SFTP 腿在当前事实集上可渲染(零 binding 的空代际之上)。
	if err := (ftpsftpBindingLeg{s: w, protocol: sharingProtocolSFTP}).PreflightBindingRender(ctx, folder, prospectiveSFTP); err != nil {
		t.Fatalf("sftp preflight: %v", err)
	}
	// 预检零副作用:台账仍零行。
	var n int
	if err := w.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT COUNT(*) FROM share_bindings").Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("share_bindings count = %d (%v), want zero (the preflight is side-effect free)", n, err)
	}

	// prospective folder 的授权行 × 已供给账号的另一目录授权:同名不同目
	// 录在预检就 typed 拒绝(不落库、不进入下一次渲染)。
	const secondFolderUID = "shf-manager000000000003"
	core.mu.Lock()
	core.folders[testRootUID] = append(core.folders[testRootUID], CoreFolder{
		UID: secondFolderUID, RootUID: testRootUID, Name: "photos", Path: "photos", EntityVersion: 1,
	})
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()
	photosBinding, _, err := insertManagerBinding(ctx, w.db, secondFolderUID, mustSFTPBindingSpec(t, "SFTP", "photos-sftp"))
	if err != nil {
		t.Fatalf("insert photos binding: %v", err)
	}
	if err := w.sftp.setAccount(ctx, sftpAccount{Username: "boss", SecretHash: sftpTestAccountHash}); err != nil {
		t.Fatalf("supply boss: %v", err)
	}
	if err := (ftpsftpBindingLeg{s: w, protocol: sharingProtocolSFTP}).PreflightBindingRender(ctx, folder, prospectiveSFTP); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("preflight with a two-directory account err = %v, want the typed schema refusal", err)
	}
	// 已落库的 enable(携带台账身份):已在渲染输入中走当前事实集——冲突
	// 同样暴露,不因「已在册」被绕过。
	if err := (ftpsftpBindingLeg{s: w, protocol: sharingProtocolSFTP}).PreflightBindingRender(ctx, folder, photosBinding); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("in-ledger preflight err = %v, want the typed schema refusal", err)
	}
}

// TestManagerFTPSFTPObservationProjectsProviderAxes:观察面把 Provider 的
// 三级证据逐轴投影(不折叠、不改写):落一代「一条 Enabled SFTP binding +
// 一个已供给账号」之后,L1 就是该 binding 的部署监听探测,L2 两轴 Valid,
// L3 两轴 Match(渲染输入可构造且字节全等)。本测宿主没有 sftpgo 后端在
// 2022 监听 → L1 是 NotServed 或 Unknown,绝不冒充 Served。
func TestManagerFTPSFTPObservationProjectsProviderAxes(t *testing.T) {
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()
	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, mustSFTPBindingSpec(t, "SFTP", "media-sftp")); err != nil {
		t.Fatalf("insert sftp binding: %v", err)
	}
	if err := w.sftp.setAccount(ctx, sftpAccount{Username: "boss", SecretHash: sftpTestAccountHash}); err != nil {
		t.Fatalf("supply boss: %v", err)
	}
	if _, err := w.sftp.Reconcile(ctx); err != nil {
		t.Fatalf("land the generation: %v", err)
	}

	view, err := w.sftp.Observation(ctx, w.sftp.uid)
	if err != nil {
		t.Fatalf("Observation: %v", err)
	}
	if view.InstanceUID != w.sftp.uid {
		t.Fatalf("instanceUid = %q, want %q", view.InstanceUID, w.sftp.uid)
	}
	if view.Config.Outcome != string(ftpsftp.StructValid) || view.Users.Outcome != string(ftpsftp.StructValid) {
		t.Fatalf("L2 axes = config %q / users %q, want Valid/Valid (the landed files are the managed shape)", view.Config.Outcome, view.Users.Outcome)
	}
	if view.RenderedConfig.Outcome != string(ftpsftp.BytesMatch) || view.RenderedUsers.Outcome != string(ftpsftp.BytesMatch) {
		t.Fatalf("L3 axes = config %q (%s) / users %q (%s), want Match/Match",
			view.RenderedConfig.Outcome, view.RenderedConfig.Diagnosis,
			view.RenderedUsers.Outcome, view.RenderedUsers.Diagnosis)
	}
	// L1:渲染输入里的监听事实被逐条探测(本宿主没有后端 → 确证负或证据
	// 没赚到;绝不冒充 Served)。
	if len(view.Bindings) != 1 || view.Bindings[0].Protocol != ftpsftp.ProtocolSFTP {
		t.Fatalf("L1 bindings = %+v, want exactly the rendered sftp listener probe", view.Bindings)
	}
	if view.Bindings[0].Address != "127.0.0.1" || view.Bindings[0].Port != 2022 {
		t.Fatalf("L1 binding endpoint = %s:%d, want the deployment listener 127.0.0.1:2022", view.Bindings[0].Address, view.Bindings[0].Port)
	}
	if view.Bindings[0].Outcome == string(ftpsftp.ProbeServed) {
		t.Fatalf("L1 outcome = Served without a running backend: the observation must not fabricate health")
	}
	// 折叠如实:任一轴非正 → availability 不是 available。
	if view.Availability == "Available" {
		t.Fatalf("availability = Available with a not-served L1 axis: the fold must not launder a negative")
	}
}

// TestManagerSFTPConfigFromFlags:serve flags → 部署事实的折算钉(naslo-0dpkd)。
// 零 flags = nil(缺省行为零变化);词表外 TLS / 证书不成对在解析期即拒。
func TestManagerSFTPConfigFromFlags(t *testing.T) {
	if cfg, err := SFTPConfigFromFlags("", 0, 0, "", "", ""); err != nil || cfg != nil {
		t.Fatalf("all-zero flags = (%v, %v), want (nil, nil)", cfg, err)
	}
	cfg, err := SFTPConfigFromFlags("0.0.0.0", 2222, 0, "", "", "")
	if err != nil {
		t.Fatalf("sftp-only flags: %v", err)
	}
	if cfg.Address != "0.0.0.0" || cfg.SFTPPort != 2222 || cfg.FTP != nil {
		t.Fatalf("sftp-only cfg = %+v", cfg)
	}
	cfg, err = SFTPConfigFromFlags("", 0, 2121, "explicit", "/tmp/c.pem", "/tmp/k.pem")
	if err != nil {
		t.Fatalf("ftp explicit flags: %v", err)
	}
	if cfg.FTP == nil || cfg.FTP.Port != 2121 || cfg.FTP.TLSMode != "explicit" {
		t.Fatalf("ftp cfg = %+v", cfg.FTP)
	}
	for _, tc := range []struct {
		name              string
		addr              string
		sftpPort, ftpPort int
		tls, cert, key    string
	}{
		{"cert without key", "", 0, 2121, "explicit", "/tmp/c.pem", ""},
		{"key without cert", "", 0, 2121, "explicit", "", "/tmp/k.pem"},
		{"cert without tls mode", "", 0, 2121, "", "/tmp/c.pem", "/tmp/k.pem"},
		{"unknown tls word", "", 0, 2121, "bogus", "", ""},
	} {
		_, err := SFTPConfigFromFlags(tc.addr, tc.sftpPort, tc.ftpPort, tc.tls, tc.cert, tc.key)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want typed SCHEMA_INVALID", tc.name, err)
		}
	}
}
