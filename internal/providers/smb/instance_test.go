package smb

// SMB 实例身份面测试(naslo-lim.1 验收:同一 Samba 实例经多入口发现只
// 登记一次;端口/地址只用于定位,不合并也不分裂实例;naslo-lim.2 判据
// 修订:UID 进指纹与渲染标记,同路径重建不得与旧登记同键)。
//
// 实机纪律:本面是纯文件读 + 解析 + 哈希(零子进程),t.TempDir 真实
// 文件即可钉死;testparm/smbcontrol 的宿主行为钉测归既有 vertical_test
// (f7k.5),不在本票重复。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// writeManagedConfig 落一份带 NAS 管理锚(含实例 UID)的最小可解析配置
// (渲染器布局:managed header 必须是首行;[global] 让 parseConfig 通过)。
func writeManagedConfig(t *testing.T, dir, name, uid string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	body := managedHeaderFor(uid) + "[global]\n\tserver min protocol = SMB2\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config %s: %v", path, err)
	}
	return path
}

func TestInstanceFingerprintStableAcrossEntrances(t *testing.T) {
	dir := t.TempDir()
	path := writeManagedConfig(t, dir, "naslo-smb.conf", testInstanceUID)

	// 配置入口与网络入口:Address/Port 是探测定位参数,不进指纹。
	netEntrance := Spec{ConfigPath: path, Address: "127.0.0.1", Port: 445, LogBase: "/var/log/samba"}
	cfgEntrance := Spec{ConfigPath: path, Address: "10.0.0.9", Port: 1445}
	fpNet, err := InstanceFingerprint(netEntrance.ConfigPath, testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint (network entrance): %v", err)
	}
	fpCfg, err := InstanceFingerprint(cfgEntrance.ConfigPath, testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint (config entrance): %v", err)
	}
	if fpNet != fpCfg {
		t.Fatalf("fingerprints diverge across entrances: %q vs %q — the same control-config store is one instance", fpNet, fpCfg)
	}
	if !strings.HasPrefix(fpNet, fingerprintScheme+":") {
		t.Fatalf("fingerprint %q lacks its scheme prefix", fpNet)
	}
	// 不同控制配置存储:即使 Address/Port 相同也是不同实例(§3.2:端口
	// 只用于定位;独立部署仍是不同实例)。
	other := writeManagedConfig(t, dir, "other.conf", testInstanceUID)
	fpOther, err := InstanceFingerprint(other, testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint (other store): %v", err)
	}
	if fpOther == fpNet {
		t.Fatal("distinct config stores produced the same fingerprint: independent deployments must stay different instances")
	}
	// 相对路径与绝对路径归一到同一指纹(同一存储)。
	fpRel, err := InstanceFingerprint(filepath.Join(dir, ".", "naslo-smb.conf"), testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint (relative): %v", err)
	}
	if fpRel != fpNet {
		t.Fatalf("path normalization broke identity: %q vs %q", fpRel, fpNet)
	}
	if _, err := InstanceFingerprint("", testInstanceUID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty path: err = %v, want typed SCHEMA_INVALID", err)
	}
	// naslo-lim.2:UID 是判据的一部分——同路径不同铸造 UID = 不同指纹
	// (同路径重建不再与旧登记同键);空 UID typed 拒绝。
	otherUID, err := InstanceFingerprint(path, "pin-other000000000000000aa")
	if err != nil {
		t.Fatal(err)
	}
	if otherUID == fpNet {
		t.Fatal("the same store under two minted uids must not share a fingerprint (naslo-lim.2)")
	}
	if _, err := InstanceFingerprint(path, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty uid: err = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestAttestInstanceAnchorDiscipline(t *testing.T) {
	dir := t.TempDir()
	path := writeManagedConfig(t, dir, "naslo-smb.conf", testInstanceUID)

	// 正臂:出示的证据指纹与 (路径, 标记 UID) 的 InstanceFingerprint 相等,
	// 类别词 smb。
	ev, err := AttestInstance(Spec{ConfigPath: path})
	if err != nil {
		t.Fatalf("attest managed config: %v", err)
	}
	want, err := InstanceFingerprint(path, testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	if ev.Provider != ProviderKind || ev.Fingerprint != want {
		t.Fatalf("attested evidence = %+v, want provider smb with fingerprint %q", ev, want)
	}

	// 负臂 1:宿主替换了内容(锚不在首行)→ 拒绝出示。
	foreign := filepath.Join(dir, "foreign.conf")
	if err := os.WriteFile(foreign, []byte("# someone else's smb.conf\n[global]\n"), 0o600); err != nil {
		t.Fatalf("write foreign config: %v", err)
	}
	if _, err := AttestInstance(Spec{ConfigPath: foreign}); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("attest foreign config: err = %v, want typed IDENTITY_UNVERIFIED (refusing to attest a deployment whose managed anchor is gone)", err)
	}
	// 负臂 2:锚在但内容不可解析 → 拒绝出示。
	broken := filepath.Join(dir, "broken.conf")
	if err := os.WriteFile(broken, []byte(managedHeaderFor(testInstanceUID)+"[global\nthis is not a config"), 0o600); err != nil {
		t.Fatalf("write broken config: %v", err)
	}
	if _, err := AttestInstance(Spec{ConfigPath: broken}); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("attest unparsable config: err = %v, want typed IDENTITY_UNVERIFIED", err)
	}
	// 负臂 3(naslo-lim.2):锚在但不携带实例 UID(v1 时代产物)→ 现行
	// 判据出示不了证据——旧登记不得静默延续。
	legacy := filepath.Join(dir, "legacy.conf")
	if err := os.WriteFile(legacy, []byte("# Managed by naslo (smb provider). Do not edit: NAS-owned fragment.\n[global]\n"), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	if _, err := AttestInstance(Spec{ConfigPath: legacy}); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("attest legacy (uid-less) config: err = %v, want typed IDENTITY_UNVERIFIED", err)
	}
	// 负臂 4:文件不在场 → 拒绝出示。
	if _, err := AttestInstance(Spec{ConfigPath: filepath.Join(dir, "missing.conf")}); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("attest missing config: err = %v, want typed IDENTITY_UNVERIFIED", err)
	}
	// 负臂 5:非法路径形状 → 输入形状 422。
	if _, err := AttestInstance(Spec{ConfigPath: ""}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("attest empty path: err = %v, want typed SCHEMA_INVALID", err)
	}
}

// 验收原文:同一 Samba 实例经多入口发现只登记一次;实例级操作作用于
// 唯一实体;身份变更触发再确认而非静默重绑。前两条在这里钉死,第三条
// 在 instance 包 continuity_test.go 钉死。
func TestSambaInstanceRegistersOnceAcrossEntrances(t *testing.T) {
	dir := t.TempDir()
	path := writeManagedConfig(t, dir, "naslo-smb.conf", testInstanceUID)

	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	// 两个入口各自出示证据(网络入口/配置入口,定位参数不同),归一到
	// 同一指纹 → 只登记一份。UID 进指纹后铸造发生在登记之前,登记面按
	// Spec.UID 落库。
	attest := func(address string, port int) instance.Evidence {
		t.Helper()
		ev, err := AttestInstance(Spec{ConfigPath: path, Address: address, Port: port})
		if err != nil {
			t.Fatalf("attest via %s:%d: %v", address, port, err)
		}
		return ev
	}
	evA := attest("127.0.0.1", 445)
	evB := attest("10.0.0.9", 1445)
	specA := instance.Spec{UID: testInstanceUID, Provider: evA.Provider, BackendIdentity: evA.Fingerprint, Creation: instance.CreationNASCreated, CreationMarker: "cfg:" + path}
	recA, outcomeA, err := instance.Register(ctx, db, specA)
	if err != nil {
		t.Fatalf("register entrance A: %v", err)
	}
	if outcomeA != instance.OutcomeRegistered {
		t.Fatalf("first outcome = %q, want Registered", outcomeA)
	}
	if recA.UID != testInstanceUID {
		t.Fatalf("the pre-minted uid must be the registration id: %s", recA.UID)
	}
	recB, outcomeB, err := instance.Register(ctx, db, instance.Spec{UID: testInstanceUID, Provider: evB.Provider, BackendIdentity: evB.Fingerprint})
	if err != nil {
		t.Fatalf("register entrance B: %v", err)
	}
	if outcomeB != instance.OutcomeReused || recB.UID != recA.UID {
		t.Fatalf("entrance B produced %s/%s: the same Samba instance must reuse one registration", outcomeB, recB.UID)
	}
	rows, err := instance.List(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("%d registrations for one real Samba instance, want 1", len(rows))
	}

	// 实例级操作作用于唯一实体:闸只认这个 ID,且凭新鲜出示的证据放行。
	evFresh := attest("127.0.0.1", 445)
	if _, err := instance.AuthorizeWrite(ctx, db, recA.UID, evFresh); err != nil {
		t.Fatalf("authorize with fresh attestation: %v", err)
	}

	// 身份变更(宿主把这份配置换成了外来内容)→ 出示不了证据 → 无法
	// 重验,拒绝管理写入,绝不静默续管。
	if err := os.WriteFile(path, []byte("# host took the file back\n[global]\n"), 0o600); err != nil {
		t.Fatalf("replace config: %v", err)
	}
	if _, err := AttestInstance(Spec{ConfigPath: path}); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("attest replaced config: err = %v, want typed IDENTITY_UNVERIFIED", err)
	}
	if _, err := instance.AuthorizeWrite(ctx, db, recA.UID, instance.Evidence{Provider: ProviderKind}); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("authorize without attestable identity: err = %v, want typed IDENTITY_UNVERIFIED", err)
	}
}

// TestSamePathRebuildNeverInheritsRegistration 是 naslo-lim.2 的端到端钉测
// (登记面消费侧):同一路径的重建以新 UID 出示证据 → 旧登记落争执
// (原授权暂停),经 Retire 显式退场;新 UID 重新登记不与旧登记同键——
// 旧授权永不静默继承(§3.2:路径只用于定位)。
func TestSamePathRebuildNeverInheritsRegistration(t *testing.T) {
	dir := t.TempDir()
	path := writeManagedConfig(t, dir, "naslo-smb.conf", testInstanceUID)
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	// 首登。
	ev0, err := AttestInstance(Spec{ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{UID: testInstanceUID, Provider: ProviderKind, BackendIdentity: ev0.Fingerprint})
	if err != nil || outcome != instance.OutcomeRegistered {
		t.Fatalf("first registration: %s/%v/%v", rec.UID, outcome, err)
	}

	// 同路径重建:同一 ConfigPath 换了部署,渲染标记携带新铸造 UID。
	rebuiltUID := "pin-rebuild000000000000aaa"
	rebuiltPath := writeManagedConfig(t, dir, "naslo-smb.conf", rebuiltUID)
	if rebuiltPath != path {
		t.Fatalf("rebuild must be the same path: %s vs %s", rebuiltPath, path)
	}
	ev1, err := AttestInstance(Spec{ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if ev1.Fingerprint == ev0.Fingerprint {
		t.Fatal("a same-path rebuild must present a different fingerprint (naslo-lim.2)")
	}
	// 对旧登记出示重建证据:争执落库、原授权暂停,绝不静默续管。
	if _, err := instance.AuthorizeWrite(ctx, db, testInstanceUID, ev1); !errs.Is(err, instance.CodeIdentityDisputed) {
		t.Fatalf("authorize the old registration with the rebuild's evidence: err = %v, want IDENTITY_DISPUTED", err)
	}
	disputed, err := instance.Resolve(ctx, db, testInstanceUID)
	if err != nil || disputed.IdentityState != instance.StateDisputed || disputed.ObservedIdentity != ev1.Fingerprint {
		t.Fatalf("dispute state = %+v/%v, want Disputed carrying the rebuild's observation", disputed, err)
	}

	// cleanup 路径:被替换的旧登记显式退场;新 UID 重新登记不与旧登记同键。
	retired, err := instance.Retire(ctx, db, testInstanceUID)
	if err != nil || retired.UID != testInstanceUID {
		t.Fatalf("retire = %+v/%v", retired, err)
	}
	if _, err := instance.Resolve(ctx, db, testInstanceUID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("resolve after retire: err = %v, want NOT_FOUND", err)
	}
	rec2, outcome2, err := instance.Register(ctx, db, instance.Spec{UID: rebuiltUID, Provider: ProviderKind, BackendIdentity: ev1.Fingerprint})
	if err != nil || outcome2 != instance.OutcomeRegistered || rec2.UID != rebuiltUID {
		t.Fatalf("re-registration after rebuild = %s/%v/%v", rec2.UID, outcome2, err)
	}
	// 多入口归一在重建后依然成立:同一 (路径, UID) 再发现 → Reused。
	_, outcome3, err := instance.Register(ctx, db, instance.Spec{UID: rebuiltUID, Provider: ProviderKind, BackendIdentity: ev1.Fingerprint})
	if err != nil || outcome3 != instance.OutcomeReused {
		t.Fatalf("rediscovery after rebuild: %v/%v, want Reused", outcome3, err)
	}
}

// 真机竖切(本机 samba 实测;testparm 缺席的宿主显式跳过并登记原因):
// 渲染器产物 → 真实 testparm -s -v 判可解析(L2)→ AttestInstance 出示
// 身份证据 → instance.Register 落库。宿主剥掉管理锚后:真 testparm 仍判
// 可解析,而身份出示拒绝——锚是身份判据的一部分,可解析不等于可认领。
func TestAttestInstanceRealTestparmVertical(t *testing.T) {
	if _, ok := executil.Lookup(ClassTestparm); !ok {
		t.Skip("testparm is absent on this host: the real-binary identity vertical cannot run (unit-level anchor tests above still cover the face)")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "naslo-smb.conf")

	// 真渲染产物:真实输入形状走渲染核(managed header 含实例 UID +
	// 最小管理 share)。
	art, err := Render(RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{{
			Name:     "media",
			Path:     filepath.Join(dir, "media"),
			Visible:  true,
			ReadOnly: true,
			ACLMode:  ACLPOSIXPortable,
			Access:   []PrincipalAccess{{Username: "kong", Access: rights.AccessReadOnly}},
		}},
	})
	if err != nil {
		t.Fatalf("render managed artifact: %v", err)
	}
	if err := os.WriteFile(path, []byte(art.Body), 0o600); err != nil {
		t.Fatalf("publish artifact: %v", err)
	}

	// 真 testparm:配置可解析(L2 的判据,与身份出示互不冒充)。
	l2, err := ParseConfigFile(context.Background(), path)
	if err != nil {
		t.Fatalf("real testparm channel: %v", err)
	}
	if l2.Outcome != ConfigParsable {
		t.Fatalf("real testparm verdict = %s (%s), want Parsable", l2.Outcome, l2.Detail)
	}

	// 身份出示:真机可解析的 NAS 管理片段 → 证据成立,与指纹一致。
	ev, err := AttestInstance(Spec{ConfigPath: path})
	if err != nil {
		t.Fatalf("attest real rendered config: %v", err)
	}
	fp, err := InstanceFingerprint(path, testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	if ev.Provider != ProviderKind || ev.Fingerprint != fp {
		t.Fatalf("attested %+v, want smb/%s", ev, fp)
	}

	// 宿主剥锚:真 testparm 仍判可解析(语法完好),身份出示拒绝——
	// 「可解析」与「本 Provider 认领的实例」是两种证据。
	unanchored := strings.Replace(art.Body, managedHeaderFor(testInstanceUID), "", 1)
	if err := os.WriteFile(path, []byte(unanchored), 0o600); err != nil {
		t.Fatalf("republish unanchored: %v", err)
	}
	l2b, err := ParseConfigFile(context.Background(), path)
	if err != nil {
		t.Fatalf("real testparm channel (unanchored): %v", err)
	}
	if l2b.Outcome != ConfigParsable {
		t.Fatalf("real testparm verdict on unanchored config = %s, want Parsable (parsing and identity are different evidence)", l2b.Outcome)
	}
	if _, err := AttestInstance(Spec{ConfigPath: path}); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("attest unanchored config: err = %v, want typed IDENTITY_UNVERIFIED (the provider refuses to attest a deployment whose managed anchor is gone)", err)
	}
}
