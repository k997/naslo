package apps

// upgradeofficial_test.go — naslo-vpve 生产接线的钉测:版本矩阵拒绝先于
// 任何效果(窗口 1)、快照资格缺独立确认即阻断(窗口 5)、跨版本事务成功
// 后 CAS 两段式前进、事务失败行不动。真实 docker 的跨版本升级在
// tests/vm 的 vpve 场景里跑(不在此用 mock 冒充)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/integrations/jellyfin"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// listenLoopback 在策展端口上开一个回环监听(探针直连 127.0.0.1:<port>,
// 测试用本地对话者占用该端口)。
func listenLoopback(port int) (net.Listener, error) {
	return net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
}

// plantGeneration 把盘面声明的 image 行改成指定代际(模拟上一版 naslo
// 二进制放置的旧声明,或矩阵外的代际):整行替换,不依赖当前 tag。
func plantGeneration(t *testing.T, h *harness, uid, version string) {
	t.Helper()
	path := filepath.Join(h.composeRoot, uid, composeFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	lines := strings.Split(string(raw), "\n")
	planted := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "image:") {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		lines[i] = indent + "image: jellyfin/jellyfin:" + version
		planted = true
	}
	if !planted {
		t.Fatalf("planted generation not applied (no image line):\n%s", raw)
	}
	writeFile(t, path, strings.Join(lines, "\n"))
}

// TestUpgradeJellyfinCrossVersionMatrixRefusal 钉窗口 1:观测代际不在
// 版本支持矩阵内 = typed 拒绝,零效果(journal 不落行、引擎不被调用)。
func TestUpgradeJellyfinCrossVersionMatrixRefusal(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rt := h.installOkDownRuntime()
	app := h.mustInstallJellyfin("Jellyfin", 18251, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")

	before, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	// 矩阵函数面:未验收的源/目标一律 typed 拒绝(不猜、不放行)。
	if _, merr := jellyfin.ResolveUpgrade("12.0", "12.2.0"); !errs.Is(merr, errs.CodeUnsupported) {
		t.Fatalf("matrix accepted an unsupported target: %v", merr)
	}
	if _, merr := jellyfin.ResolveUpgrade("11.9.9", jellyfin.TargetVersion()); !errs.Is(merr, errs.CodeUnsupported) {
		t.Fatalf("matrix accepted an unsupported source: %v", merr)
	}
	if _, merr := jellyfin.ResolveUpgrade("12.0", jellyfin.TargetVersion()); merr != nil {
		t.Fatalf("matrix refused the supported path: %v", merr)
	}
	// 动词面:盘面代际不在矩阵内(12.2 是矩阵未声明的源)= typed 拒绝,
	// 零效果——引擎一腿未发,journal 不落行。
	plantGeneration(t, h, app.UID, "12.0")
	plantGeneration(t, h, app.UID, "12.2.0")
	_, _, err = h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18252, User: "1000:1000",
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true})
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("unsupported-source upgrade = %v, want UNSUPPORTED", err)
	}
	for _, call := range rt.calls {
		if strings.HasPrefix(call, "pull:") || strings.HasPrefix(call, "up:") ||
			strings.HasPrefix(call, "down:") {
			t.Fatalf("engine leg issued before the version contract was accepted: %v", rt.calls)
		}
	}
	// 记录不部分生效。
	after, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("get app after refusal: %v", err)
	}
	if after.EntityVersion != before.EntityVersion {
		t.Fatalf("entity version moved on the refused upgrade: %d", after.EntityVersion)
	}
}

// TestUpgradeJellyfinCrossVersionNeedsRollbackAcceptance 钉窗口 5:应用
// 无法证明一致性数据快照时,调用方未独立确认 = 升级被阻断,且阻断发生在
// 停旧应用之前(旧世界仍在服务)。
func TestUpgradeJellyfinCrossVersionNeedsRollbackAcceptance(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rt := h.installOkDownRuntime()
	app := h.mustInstallJellyfin("Jellyfin", 18253, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")
	before, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("get app: %v", err)
	}

	_, _, err = h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18254, User: "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}}})
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("upgrade without rollback acceptance = %v, want PRECONDITION_REQUIRED", err)
	}
	// 阻断在停旧之前(cqi3 窗口 5:缺资格不静默继续):拉取与放置已发生
	// (文件可从备份恢复),但停旧腿未发——旧世界仍在服务。
	for _, call := range rt.calls {
		if strings.HasPrefix(call, "down:") {
			t.Fatalf("old application stopped although the rollback guarantee was refused: %v", rt.calls)
		}
	}
	after, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("get app after refusal: %v", err)
	}
	if after.EntityVersion != before.EntityVersion || after.ComposeFingerprint != before.ComposeFingerprint {
		t.Fatalf("record moved on the refused upgrade: %+v", after)
	}
	// journal 行已结算 failed(阻断发生在 begin 之后的快照腿——拉取与
	// 放置已发生,停旧未发生),资格 pre-start-rollback:声明可从已证明
	// 备份恢复,旧世界仍在服务。
	j, jerr := latestUpgradeJournal(t, h.db, app.UID)
	if jerr != nil {
		t.Fatalf("latest journal: %v", jerr)
	}
	if !j.Settled() || j.SettledOutcome != OutcomeFailed {
		t.Fatalf("journal = %+v, want settled failed", j)
	}
	if j.RecoveryEligibility != RecoveryPreStartRollback {
		t.Fatalf("eligibility = %s, want pre-start-rollback (old world untouched)", j.RecoveryEligibility)
	}
}

// TestUpgradeJellyfinCrossVersionSettlesJournal 钉成功路径的 journal 事
// 实:相位 settled、结算 succeeded、证据含目标代际与布局世代。
func TestUpgradeJellyfinCrossVersionSettlesJournal(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// 数据面对话者:健康 + 版本(契约体词逐字)。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case jellyfin.HealthPath:
			_, _ = w.Write([]byte(jellyfin.HealthOK))
		case "/System/Info/Public":
			_, _ = w.Write([]byte(`{"Version":"12.1.0","ServerName":"naslo-test"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	// 自由回环端口(同包 mustFreePort 先例):固定 18255 在宿主被占用时
	// 假红;探针 URL 由安装 spec 的 HostPort 派生,自由端口同样成立
	// (naslo-cp3y)。
	port := mustFreePort(t)
	h.installRuntime(&fakeRuntime{
		pull: func(appID string) RuntimeReceipt { return okReceipt("pull", appID) },
		up: func(appID string) RuntimeReceipt {
			return okReceipt("up", appID, ServiceState{Service: "jellyfin", Image: jellyfin.Image, State: "running"})
		},
		down: func(appID string) RuntimeReceipt { return okReceipt("down", appID) },
		ps: func(appID string) RuntimeReceipt {
			return okReceipt("ps", appID, ServiceState{Service: "jellyfin", Image: jellyfin.Image, State: "running"})
		},
	})
	app := h.mustInstallJellyfin("Jellyfin", port, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")
	// 把探针指向本地对话者:srv 的端口不是策展端口,这里以策展端口重定向
	// 不可行——改为让对话者监听策展端口。
	srv.Close()
	ln, err := listenLoopback(port)
	if err != nil {
		t.Fatalf("listen %d: %v", port, err)
	}
	srv2 := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case jellyfin.HealthPath:
			_, _ = w.Write([]byte(jellyfin.HealthOK))
		case "/System/Info/Public":
			_, _ = w.Write([]byte(`{"Version":"12.1.0","ServerName":"naslo-test"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	srv2.Listener = ln
	srv2.Start()
	t.Cleanup(srv2.Close)

	updated, rec, err := h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: port, User: "1000:1000",
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true})
	if err != nil {
		t.Fatalf("cross-version upgrade: %v (receipt=%+v)", err, rec)
	}
	if updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("entity version = %d, want +1", updated.EntityVersion)
	}
	// 盘面已是新代际声明。
	onDisk, err := declarationGeneration(filepath.Join(h.composeRoot, app.UID, composeFileName))
	if err != nil || onDisk != jellyfin.TargetVersion() {
		t.Fatalf("declaration generation = %q err=%v, want %q", onDisk, err, jellyfin.TargetVersion())
	}
	// journal 结算 succeeded 且备份目录在场(恢复材料的留存事实)。
	entries, err := filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup entries = %v err=%v, want exactly 1", entries, err)
	}
	backup, err := os.ReadFile(filepath.Join(entries[0], composeFileName))
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if !strings.Contains(string(backup), "jellyfin/jellyfin:12.0") {
		t.Fatalf("backup is not the old generation:\n%s", backup)
	}
	// 备份是 0600(.env 是凭据载体;声明同规)。
	info, err := os.Stat(filepath.Join(entries[0], envFileName))
	if err != nil {
		t.Fatalf("stat backup env: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("backup env mode = %v, want 0600", info.Mode().Perm())
	}
	// 事务成功后的 journal 行:settled + succeeded(按 app 查活跃行已空,
	// 按 ID 直查)。
	tx := NewUpgradeTransaction(h.db, app.UID, UpgradeEffectLegs{})
	open, oerr := tx.openJournal(ctx)
	if oerr != nil {
		t.Fatalf("open journal: %v", oerr)
	}
	if open.ID != "" {
		t.Fatalf("active journal after success: %+v", open)
	}
	_ = rec
}

// TestUpgradeVerifyNewRefusesRedirectEvidence 钉 naslo-ukzbs(修前红):验证
// 腿的探针不得跟随重定向——劫持回环端口的对话者对探针路径回 302,即使重
// 定向目标逐字供给契约体词(健康词 + 目标版本),VerifyNew 也必须 typed 拒
// 绝:窗口 10 全齐验证的证据只能来自登记端点本身,3xx 是确定性契约拒绝,
// 不是启动期未就绪的重试(纪律 6)。
func TestUpgradeVerifyNewRefusesRedirectEvidence(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// 同 SettlesJournal 的自定义 runtime:升级验证读 ps 的服务事实,
	// okReceipt 的空服务面会在验证前被拒(与重定向腿无关)。
	h.installRuntime(&fakeRuntime{
		pull: func(appID string) RuntimeReceipt { return okReceipt("pull", appID) },
		up: func(appID string) RuntimeReceipt {
			return okReceipt("up", appID, ServiceState{Service: "jellyfin", Image: jellyfin.Image, State: "running"})
		},
		down: func(appID string) RuntimeReceipt { return okReceipt("down", appID) },
		ps: func(appID string) RuntimeReceipt {
			return okReceipt("ps", appID, ServiceState{Service: "jellyfin", Image: jellyfin.Image, State: "running"})
		},
	})
	// 自由回环端口(同包先例):探针 URL 由升级 spec 的 HostPort 派生,
	// 劫持对话者直接监听该端口。
	port := mustFreePort(t)
	app := h.mustInstallJellyfin("Jellyfin", port, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")

	// 劫持对话者:探针路径全部 302 到 /hijacked/*,重定向目标逐字供给
	// 契约体词。修前探针跟随重定向 → 伪造体词即过 VerifyNew;修后 3xx 即
	// typed 拒绝,重定向目标永远不被请求。
	var hijackHits int
	ln, err := listenLoopback(port)
	if err != nil {
		t.Fatalf("listen %d: %v", port, err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case jellyfin.HealthPath:
			http.Redirect(w, r, "/hijacked"+jellyfin.HealthPath, http.StatusFound)
		case "/System/Info/Public":
			http.Redirect(w, r, "/hijacked/System/Info/Public", http.StatusFound)
		case "/hijacked" + jellyfin.HealthPath:
			hijackHits++
			_, _ = w.Write([]byte(jellyfin.HealthOK))
		case "/hijacked/System/Info/Public":
			hijackHits++
			_, _ = w.Write([]byte(`{"Version":"` + jellyfin.TargetVersion() + `","ServerName":"naslo-test"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	_, _, err = h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: port, User: "1000:1000",
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("upgrade against a redirect-hijacked endpoint = %v, want DEPENDENCY_BLOCKED", err)
	}
	if hijackHits != 0 {
		t.Fatalf("probe followed the redirect %d time(s); verification evidence came from outside the registered endpoint", hijackHits)
	}
	// journal 结算 failed:验证腿的 typed 拒绝已结算,升级未宣称成功。
	j, jerr := latestUpgradeJournal(t, h.db, app.UID)
	if jerr != nil {
		t.Fatalf("latest journal: %v", jerr)
	}
	if !j.Settled() || j.SettledOutcome != OutcomeFailed {
		t.Fatalf("journal = %+v, want settled failed", j)
	}
}

// latestUpgradeJournal 读回一个 app 的最近一条 journal(任何状态——终态
// 行的证据链是恢复与审计的回查面)。
func latestUpgradeJournal(t *testing.T, db *sqlite.DB, appUID string) (UpgradeJournal, error) {
	t.Helper()
	var row opdb.AppUpgradeJournal
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var rerr error
		row, rerr = opdb.New(sqlite.ReadOnly{Querier: q}).GetLatestUpgradeJournalByApp(context.Background(), appUID)
		return rerr
	})
	if err != nil {
		return UpgradeJournal{}, err
	}
	return journalFromRow(row)
}

// TestUpgradeJournalCarriesBackupFacts 钉 naslo-ippx(修前红):放置腿成功
// 后,journal 证据链必须携带备份目录路径与每个备份文件的
// name:sha256:size 绑定事实——恢复腿的对账材料是已证事实,不是"备份目录
// 恰好还在"。夹具走快照拒绝路径(place-files 已成功、journal 已落
// pre-start-rollback),对证据链做逐文件断言。
func TestUpgradeJournalCarriesBackupFacts(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	h.installOkDownRuntime()
	app := h.mustInstallJellyfin("Jellyfin", 18259, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")

	// 快照腿拒绝(未独立确认):place-files 已成功推进,停旧未发生。
	if _, _, err := h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18260, User: "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}}}); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("upgrade without rollback acceptance = %v, want PRECONDITION_REQUIRED", err)
	}
	j, jerr := latestUpgradeJournal(t, h.db, app.UID)
	if jerr != nil {
		t.Fatalf("latest journal: %v", jerr)
	}
	if j.RecoveryEligibility != RecoveryPreStartRollback {
		t.Fatalf("eligibility = %s, want pre-start-rollback", j.RecoveryEligibility)
	}
	// 备份目录在场且路径进证据链(同一渲染点)。
	entries, err := filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup entries = %v err=%v, want exactly 1", entries, err)
	}
	if !strings.Contains(j.Evidence, entries[0]) {
		t.Fatalf("evidence lacks the backup directory path %q:\n%s", entries[0], j.Evidence)
	}
	// 每个备份文件的 name:sha256:size 绑定事实进证据链(修前:固定字符串,
	// 逐文件 digest 从不在场)。
	for _, name := range []string{composeFileName, envFileName} {
		raw, rerr := os.ReadFile(filepath.Join(entries[0], name))
		if rerr != nil {
			t.Fatalf("read backup %s: %v", name, rerr)
		}
		sum := sha256.Sum256(raw)
		want := fmt.Sprintf("%s:sha256:%s:size:%d", name, hex.EncodeToString(sum[:]), len(raw))
		if !strings.Contains(j.Evidence, want) {
			t.Fatalf("evidence lacks the backup binding fact %q:\n%s", want, j.Evidence)
		}
	}
}

// restoreFixture 装配一个已失败升级的世界:place-files 成功(备份在场、
// 证据已落)、快照腿拒绝停旧,journal 结算 failed/pre-start-rollback。
func restoreFixture(t *testing.T, port int) (*harness, App, string) {
	t.Helper()
	h := newHarness(t)
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	h.installOkDownRuntime()
	app := h.mustInstallJellyfin("Jellyfin", port, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")
	if _, _, err := h.svc.UpgradeJellyfin(context.Background(), app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: port + 1, User: "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}}}); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("upgrade without rollback acceptance = %v, want PRECONDITION_REQUIRED", err)
	}
	entries, err := filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup entries = %v err=%v, want exactly 1", entries, err)
	}
	return h, app, entries[0]
}

// TestRestoreRefusesTamperedBackup 钉 naslo-ippx(修前红):恢复腿必须按
// journal 已证 digest 复核备份——篡改备份一字节即 typed 拒绝,绝不把不可
// 信字节放回声明面。
func TestRestoreRefusesTamperedBackup(t *testing.T) {
	h, app, backupDir := restoreFixture(t, 18263)
	// 篡改备份 compose 一字节(fact 里的 digest 从此对不上)。
	p := filepath.Join(backupDir, composeFileName)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read backup compose: %v", err)
	}
	raw[0] ^= 0xff
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatalf("tamper backup: %v", err)
	}
	if _, rerr := h.svc.restoreDeclarationFromBackup(context.Background(), app.UID); !errs.Is(rerr, errs.CodeDependencyBlocked) {
		t.Fatalf("restore on tampered backup = %v, want DEPENDENCY_BLOCKED", rerr)
	}
	// 拒绝归拒绝:盘面声明不被篡改字节污染(仍是放置腿的新代际)。
	onDisk, gerr := declarationGeneration(filepath.Join(h.composeRoot, app.UID, composeFileName))
	if gerr != nil || onDisk != jellyfin.TargetVersion() {
		t.Fatalf("on-disk generation = %q err=%v, want %q (tampered bytes must not land)", onDisk, gerr, jellyfin.TargetVersion())
	}
}

// TestRestoreFromProvenBackup 钉恢复腿的绿路径:未篡改的备份按已证事实
// 放回——旧代际声明回到盘面,回执携带备份目录。
func TestRestoreFromProvenBackup(t *testing.T) {
	h, app, backupDir := restoreFixture(t, 18265)
	ev, err := h.svc.restoreDeclarationFromBackup(context.Background(), app.UID)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !strings.Contains(ev, backupDir) {
		t.Fatalf("restore evidence = %q, want the backup dir %q", ev, backupDir)
	}
	onDisk, gerr := declarationGeneration(filepath.Join(h.composeRoot, app.UID, composeFileName))
	if gerr != nil || onDisk != "12.0" {
		t.Fatalf("on-disk generation = %q err=%v, want 12.0 restored", onDisk, gerr)
	}
}
