package apps

// drift_test.go — compose 外部变化检测钉测(naslo-6xx.2 验收第一条:
// "导入已有 compose 后 CLI 改动 → 外部变化检测")。文件系统即外部
// CLI 的写面:测试直接改写/删除 compose 文件,等价于用户在 NAS 之外
// 用 docker compose CLI 改了项目定义。

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"naslo/internal/integrations/composeparse"
)

func TestExternalChangeDetectionAfterImport(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	external := filepath.Join(t.TempDir(), "stack", "compose.yml")
	writeFile(t, external, composeV1)
	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "home-stack", Kind: KindExternalCompose, ComposePath: external,
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	// 基线一致:Clean。
	d, err := h.svc.ObserveCompose(ctx, app.UID)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if d.State != DriftClean || d.Baseline != sha256Hex(composeV1) || d.Current != d.Baseline {
		t.Fatalf("fresh import drift = %+v, want Clean on the recorded baseline", d)
	}

	// 外部 CLI 改动:Changed,现算指纹如实呈现(不回写文件)。
	const composeV2 = "services:\n  web:\n    image: nginx:1.29\n"
	writeFile(t, external, composeV2)
	d, err = h.svc.ObserveCompose(ctx, app.UID)
	if err != nil {
		t.Fatalf("observe after external edit: %v", err)
	}
	if d.State != DriftChanged || d.Current != sha256Hex(composeV2) || d.Baseline != sha256Hex(composeV1) {
		t.Fatalf("post-edit drift = %+v, want Changed with the new fingerprint", d)
	}
	if b, rerr := os.ReadFile(external); rerr != nil || string(b) != composeV2 {
		t.Fatalf("observation rewrote the user's file: %q (%v)", string(b), rerr)
	}

	// 确认外部修改为新基线:记录前进,观测回 Clean;文件仍是外部版。
	updated, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, false)
	if err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if updated.ComposeFingerprint != sha256Hex(composeV2) || updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("acknowledged row = %s v%d, want new baseline v%d", updated.ComposeFingerprint, updated.EntityVersion, app.EntityVersion+1)
	}
	if d, err = h.svc.ObserveCompose(ctx, app.UID); err != nil || d.State != DriftClean {
		t.Fatalf("post-acknowledge drift = %+v err=%v, want Clean", d, err)
	}

	// 外部删除:Missing 是诚实事实(不折算成 Changed/NotFound)。
	if err := os.Remove(external); err != nil {
		t.Fatalf("external delete: %v", err)
	}
	d, err = h.svc.ObserveCompose(ctx, app.UID)
	if err != nil {
		t.Fatalf("observe after external delete: %v", err)
	}
	if d.State != DriftMissing || d.Current != "" || d.Baseline != sha256Hex(composeV2) {
		t.Fatalf("post-delete drift = %+v, want Missing over the kept baseline", d)
	}

	// 缺席文件上确认:typed 拒绝(没有可接受之物,如实报告缺席)。
	_, err = h.svc.AcknowledgeCompose(ctx, app.UID, updated.EntityVersion, false)
	wantCode(t, err, "NOT_FOUND")
}

func TestDriftWorksForGenericAppsAndSurvivesUninstall(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)

	// 托管 compose 同样保留外部修改(§7 Generic/Custom Compose)。
	writeFile(t, app.ComposePath, composeV1+"\n# external edit\n")
	d, err := h.svc.ObserveCompose(ctx, app.UID)
	if err != nil || d.State != DriftChanged {
		t.Fatalf("generic app drift = %+v err=%v, want Changed", d, err)
	}

	// 卸载后观测仍是事实(文件不因停止管理而消失)。
	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if d, err = h.svc.ObserveCompose(ctx, app.UID); err != nil || d.State != DriftChanged {
		t.Fatalf("post-uninstall drift = %+v err=%v, want Changed", d, err)
	}
}

func TestAcknowledgeStaleVersionRefused(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)
	writeFile(t, app.ComposePath, composeV1+"\n# external edit\n")

	_, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion+3, false)
	wantCode(t, err, "RESOURCE_VERSION_CONFLICT")
	// 基线未被改动。
	row, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || row.ComposeFingerprint != sha256Hex(composeV1) {
		t.Fatalf("refused acknowledge moved the baseline: %+v (%v)", row, gerr)
	}
}

func TestObserveWithoutComposeSurfaceRefused(t *testing.T) {
	h := newHarness(t)
	seedAppRow(t, h.db, "app-official-1", "official-thing", KindOfficial, StatusActive)
	if _, err := h.svc.ObserveCompose(context.Background(), "app-official-1"); err == nil {
		t.Fatalf("official app has no compose surface; observation must refuse")
	}
}

// TestAcknowledgeRefusesCrossBoundaryNetworks:naslo-0v295——确认路径与
// 安装/导入/接管同过网络边界门;外部把托管 compose 改成 network_mode:host
// 后,接受基线必须 typed 拒绝(否则高直连姿态经确认洗白为新基线,随后
// Start 的 compose up 真实运行 host 网络到手动 Stop)。acceptSecurityDeviations
// 只豁免安全姿态门,不豁免网络边界门(两门语义不同,豁免轴各自独立)。
func TestAcknowledgeRefusesCrossBoundaryNetworks(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)
	const hostCompose = "services:\n  web:\n    image: nginx:1.29\n    network_mode: host\n"
	writeFile(t, app.ComposePath, hostCompose)
	if d, err := h.svc.ObserveCompose(ctx, app.UID); err != nil || d.State != DriftChanged {
		t.Fatalf("host-network drift = %+v (%v), want Changed", d, err)
	}

	// 豁免开关无论真假,网络边界门都拒绝:41uf1 的豁免只覆盖安全姿态轴。
	for _, accept := range []bool{false, true} {
		_, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, accept)
		wantCode(t, err, "SCHEMA_INVALID")
	}
	// 基线不动:指纹仍是安装时的词形。
	row, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || row.ComposeFingerprint != sha256Hex(composeV1) {
		t.Fatalf("refused acknowledge moved the baseline: %+v (%v)", row, gerr)
	}

	// 干净漂移仍可确认(门不误伤)。
	const cleanEdit = "services:\n  web:\n    image: nginx:1.30\n"
	writeFile(t, app.ComposePath, cleanEdit)
	updated, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, false)
	if err != nil {
		t.Fatalf("clean acknowledge: %v", err)
	}
	if updated.ComposeFingerprint != sha256Hex(cleanEdit) {
		t.Fatalf("clean acknowledge baseline = %s, want the accepted bytes", updated.ComposeFingerprint)
	}
}

// TestAcknowledgeComposeAuditsTheRuling:naslo-w4rzk——基线确认(可携
// 安全姿态豁免)是 admin 写动作,成功与豁免轴拒绝都必须落审计:取证面
// 要能回答「谁在何时接受了什么」。成功行骑同一事务携带确认前后指纹与
// 被豁免清单;拒绝行是 preflight DENIED 携带 typed reason。修前零审计
// (豁免高危姿态入基线无留痕,41uf1『调用方据此落审计』未履行)。
func TestAcknowledgeComposeAuditsTheRuling(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	// 外部导入的 compose 被改成 privileged 姿态:确认需显式豁免。
	external := filepath.Join(t.TempDir(), "stack", "compose.yml")
	writeFile(t, external, composeV1)
	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "audit-stack", Kind: KindExternalCompose, ComposePath: external,
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	const drifted = "services:\n  web:\n    image: nginx:1.29\n    privileged: true\n"
	writeFile(t, external, drifted)

	// 无豁免确认:428 拒绝 + preflight DENIED 审计行。
	_, err = h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, false, AuditContext{Source: "API", ActorID: "usr-op"})
	wantCode(t, err, "PRECONDITION_REQUIRED")
	events := readAppsAuditEvents(t, h)
	var denied int
	for _, ev := range events {
		if ev.Action == auditActionAppComposeAcknowledge && ev.Result == "DENIED" {
			denied++
			if ev.Source != "API" || ev.Actor != "usr-op" || ev.Target != app.UID {
				t.Fatalf("denied audit row = %+v, want API/usr-op on the app", ev)
			}
			if ev.Details["phase"] != "preflight" || ev.Details["reason"] == "" {
				t.Fatalf("denied audit details = %+v, want preflight phase and a typed reason", ev.Details)
			}
		}
	}
	if denied != 1 {
		t.Fatalf("acknowledge denial audit rows = %d, want 1", denied)
	}

	// 豁免确认:成功 + completed 审计行携带前后指纹与豁免清单。
	updated, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, true, AuditContext{Source: "API", ActorID: "usr-op"})
	if err != nil {
		t.Fatalf("acknowledge with exemption: %v", err)
	}
	events = readAppsAuditEvents(t, h)
	var confirmed int
	for _, ev := range events {
		if ev.Action == auditActionAppComposeAcknowledge && ev.Result == "OK" {
			confirmed++
			if ev.Target != app.UID || ev.Actor != "usr-op" {
				t.Fatalf("ok audit row = %+v, want usr-op on the app", ev)
			}
			if ev.Details["phase"] != "completed" ||
				ev.Details["prior_fingerprint"] != sha256Hex(composeV1) ||
				ev.Details["fingerprint"] != sha256Hex(drifted) ||
				ev.Details["fingerprint"] != updated.ComposeFingerprint {
				t.Fatalf("ok audit details = %+v, want completed phase, prior/current fingerprints", ev.Details)
			}
			if ev.Details["security_deviations"] == "" {
				t.Fatalf("ok audit details = %+v, want the exempted security deviations on record", ev.Details)
			}
		}
	}
	if confirmed != 1 {
		t.Fatalf("acknowledge success audit rows = %d, want 1", confirmed)
	}
}

// rewriteAfterParsePrecheck 是 TOCTOU 注入缝(naslo-lnquz 腿1):内层解析
// 完成后、控制权交回确认链前,外部写者把 compose 文件换成不同内容——
// 修前形状(T1 解析、T2 哈希)下这些字节不过姿态/网络门直接成为基线。
type rewriteAfterParsePrecheck struct {
	inner ComposePrecheck
	path  string
	bytes []byte
	armed *atomic.Bool
}

func (p rewriteAfterParsePrecheck) Precheck(ctx context.Context, in ComposeInput) (ComposeModel, error) {
	m, err := p.inner.Precheck(ctx, in)
	if err != nil {
		return m, err
	}
	if p.armed.Load() {
		if err := os.WriteFile(p.path, p.bytes, 0o600); err != nil {
			return ComposeModel{}, err
		}
	}
	return m, nil
}

// TestAcknowledgeRefusesBytesChangedUnderTheGate:naslo-lnquz 腿1——确认
// 过程中(门解析与指纹之间)文件被外部改写时,确认必须 typed
// RESOURCE_VERSION_CONFLICT 拒绝、基线零推进;修前未过门的字节直接成为
// 新基线(红形态:确认成功且基线=注入字节)。
func TestAcknowledgeRefusesBytesChangedUnderTheGate(t *testing.T) {
	db := mustOpenDB(t)
	root := t.TempDir()
	const original = "services:\n  web:\n    image: nginx:1.27\n"
	const injected = "services:\n  web:\n    image: nginx:1.29\n    privileged: true\n"
	external := filepath.Join(t.TempDir(), "stack", "compose.yml")
	writeFile(t, external, original)
	inner := composePrecheckAdapter{parser: composeparse.New(MaxComposeBytes)}
	armed := &atomic.Bool{}
	svc, err := NewService(db, Config{
		DataRoot:    filepath.Join(root, "data"),
		ComposeRoot: filepath.Join(root, "compose"),
		Compose: rewriteAfterParsePrecheck{
			inner: inner, path: external, bytes: []byte(injected), armed: armed,
		},
	})
	if err != nil {
		t.Fatalf("new apps service: %v", err)
	}
	app, err := svc.Install(context.Background(), InstallSpec{
		Name: "racing-stack", Kind: KindExternalCompose, ComposePath: external,
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	armed.Store(true) // 确认阶段武装:parse 后改写,模拟与确认并发的恶意外部写者
	_, err = svc.AcknowledgeCompose(context.Background(), app.UID, app.EntityVersion, false)
	wantCode(t, err, "RESOURCE_VERSION_CONFLICT")
	// 基线零推进:仍是最初导入指纹,操作员重新观察后会看到注入字节的漂移。
	row, gerr := svc.GetApp(context.Background(), app.UID)
	if gerr != nil || row.ComposeFingerprint != sha256Hex(original) || row.EntityVersion != app.EntityVersion {
		t.Fatalf("raced acknowledge moved the baseline: %+v (want original fingerprint, version untouched) (%v)", row, gerr)
	}
}
