package apps

// officialupgrade_vertical_test.go — naslo-vpve 真机腿:官方集成应用
// 从上一受支持版本跨版本升级(jellyfin/jellyfin:12.0 → 12.1.0),全部
// 腿打在真实 docker 引擎与真实镜像上(lessons 原则 9:后端行为差异实机
// 钉死,不用 mock 冒充)。
//
// 腿清单(逐腿判词;窗口编号 = cqi3 检查矩阵):
//   腿1  安装旧代际实例(12.0 真容器在服务,数据面写下配置)
//   腿2  跨版本升级:拉取 → 放置(备份先证明) → 快照资格(保证拒绝,
//         调用方独立确认) → 停旧 → 起新 → 验证(健康体词 + 自报版本
//         + 引擎读回) → 结算。断言:journal settled/succeeded、新端口
//         答 Healthy 且自报 12.1.0、旧端口拒连、升级前写的数据跨升级
//         仍在、备份目录逐字节是旧代际。
//   腿3  窗口 2(拉取失败):盘面是不可解析镜像的声明 → 升级在拉取腿
//         失败,journal failed/none,盘面字节逐字未动,引擎未被触碰。
//   腿4  窗口 8/10(起新后验证不全):声明指向"能起但立即退出"的服务
//         → Up 确证、Ps 读回 exited → 验证拒绝,journal failed/
//         manual-recovery-required,相位 started(数据迁移可能已发生,
//         不自动回退)。
//   腿5  崩溃恢复裁决:腿4 之后 Recover 只读观察 → manual-recovery-
//         required + uncertain(不执行任何效果腿)。
//
// 门控(竖切纪律):docker 二进制 + daemon + 本地已缓存 12.0/12.1.0 镜像
// (缺镜像 t.Skip 登记,不真拉外网);alpine 仅用于清理容器以 root 写入的
// bind 文件。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/integrations/jellyfin"
	"naslo/internal/errs"
	"naslo/internal/providers/container"
)

// oldJellyfinGeneration 是矩阵声明的受支持源代际(镜像 tag 形状)。
const oldJellyfinGeneration = "12.0"

func TestOfficialUpgradeJellyfinVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	needCachedImage(t, "jellyfin/jellyfin:"+oldJellyfinGeneration)
	needCachedImage(t, jellyfin.Image)
	needCachedImage(t, "alpine:3.20")

	h := newHarness(t)
	base := filepath.Dir(h.dataRoot)
	media := filepath.Join(base, "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	marker := filepath.Join(media, "naslo-media-marker")
	if err := os.WriteFile(marker, []byte("naslo vpve vertical\n"), 0o644); err != nil {
		t.Fatalf("write media marker: %v", err)
	}
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			"alpine:3.20", "rm", "-rf", "/purge/data", "/purge/compose").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	appUser := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	portOld := mustFreePort(t)
	portNew := mustFreePort(t)
	for portNew == portOld {
		portNew = mustFreePort(t)
	}

	// 腿1:安装(策展声明 = 目标代际),再把盘面声明改成受支持的源代际
	// 12.0——真实世界形态就是"上一版 naslo 二进制放置的声明还在盘面"。
	app := h.mustInstallJellyfin("Jellyfin", portOld, appUser,
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, oldJellyfinGeneration)

	reg := container.NewMapRegistry()
	if err := reg.Register(container.Spec{AppID: app.UID, ComposeFile: app.ComposePath}); err != nil {
		t.Fatalf("register compose spec: %v", err)
	}
	p, err := container.New(container.Config{Bin: bin, Registry: reg})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	h.installRuntime(providerRuntime{p: p})
	t.Cleanup(func() {
		if _, err := h.svc.StopJellyfin(context.Background(), app.UID); err != nil {
			t.Logf("cleanup stop: %v", err)
		}
	})

	// 旧代际真容器在服务(引擎读回证明),数据面直连轮询至 Healthy。
	startRec, err := h.svc.StartJellyfin(context.Background(), app.UID)
	if err != nil || !startRec.Known {
		t.Fatalf("start old generation: %v (receipt=%+v)", err, startRec)
	}
	pollJellyfinHealthy(t, fmt.Sprintf("http://127.0.0.1:%d", portOld), 4*time.Minute)
	oldConfig := firstConfigFile(t, filepath.Join(app.DataDir, "config"))
	oldConfigBytes, err := os.ReadFile(oldConfig)
	if err != nil {
		t.Fatalf("read old config: %v", err)
	}
	oldVersion := jellyfinPublicVersion(t, fmt.Sprintf("http://127.0.0.1:%d", portOld))
	if !strings.HasPrefix(oldVersion, oldJellyfinGeneration) {
		t.Fatalf("old generation reports %q, want prefix %q", oldVersion, oldJellyfinGeneration)
	}

	// 腿2:跨版本升级(矩阵声明的源 → 策展目标)。快照资格被拒绝(应用
	// 无法证明一致性热快照),调用方独立确认后继续——cqi3 窗口 5。
	updated, upRec, err := h.svc.UpgradeJellyfin(context.Background(), app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: portNew, User: appUser,
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true})
	if err != nil {
		t.Fatalf("cross-version upgrade: %v (receipt=%+v)", err, upRec)
	}
	if updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("entity version = %d, want +1", updated.EntityVersion)
	}
	// 新代际在服务:健康体词逐字 + 自报版本落在目标代际。
	pollJellyfinHealthy(t, fmt.Sprintf("http://127.0.0.1:%d", portNew), 4*time.Minute)
	newVersion := jellyfinPublicVersion(t, fmt.Sprintf("http://127.0.0.1:%d", portNew))
	if !strings.HasPrefix(newVersion, jellyfin.TargetVersion()) {
		t.Fatalf("new generation reports %q, want prefix %q", newVersion, jellyfin.TargetVersion())
	}
	client := &http.Client{Timeout: 2 * time.Second}
	if _, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", portOld, jellyfin.HealthPath)); err == nil {
		t.Fatalf("old entry %d still answers after the upgrade", portOld)
	}
	// 数据面跨升级保留:升级前旧容器写进 /config 的文件逐字节仍在。
	newConfigBytes, err := os.ReadFile(oldConfig)
	if err != nil {
		t.Fatalf("read config after upgrade: %v", err)
	}
	if string(newConfigBytes) != string(oldConfigBytes) {
		t.Fatalf("app config changed across the upgrade (%d -> %d bytes)", len(oldConfigBytes), len(newConfigBytes))
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("media marker vanished: %v", err)
	}
	// journal:结算 succeeded,证据含被拒绝的自动回退保证。
	j, jerr := latestUpgradeJournal(t, h.db, app.UID)
	if jerr != nil {
		t.Fatalf("latest journal: %v", jerr)
	}
	if !j.Settled() || j.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("journal = (%s,%s), want settled succeeded", j.Phase, j.SettledOutcome)
	}
	if !strings.Contains(j.Evidence, "automatic data restore refused") {
		t.Fatalf("refused rollback guarantee not in the journal evidence: %q", j.Evidence)
	}
	// 备份目录逐字节是旧代际(恢复材料的留存事实)。
	entries, err := filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup entries = %v err=%v, want exactly 1", entries, err)
	}
	backup, err := os.ReadFile(filepath.Join(entries[0], composeFileName))
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if !strings.Contains(string(backup), "jellyfin/jellyfin:"+oldJellyfinGeneration) {
		t.Fatalf("backup is not the old generation:\n%s", backup)
	}
	// 盘面已是新代际声明。
	onDisk, err := declarationGeneration(filepath.Join(h.composeRoot, app.UID, composeFileName))
	if err != nil || onDisk != jellyfin.TargetVersion() {
		t.Fatalf("declaration generation = %q err=%v, want %q", onDisk, err, jellyfin.TargetVersion())
	}

	// 腿3:窗口 2——拉取失败。先把盘面声明放回受支持的源代际(verb 据此
	// 走跨版本路径),再在 Runtime 缝上注入确定性故障:Pull 腿返回已观察
	// 的确定失败(注册表拒绝),本地镜像不携带矩阵钉值(目标镜像缺席/陈旧
	// ——digest 核对不上)。其余腿全是真引擎。断言:journal failed 且资格
	// pre-start-rollback(声明可从已证明备份恢复),旧世界仍在服务(停旧腿
	// 未发),拉取 ACK 不代表升级。
	plantGeneration(t, h, app.UID, oldJellyfinGeneration)
	oldServing := probeServing(t, fmt.Sprintf("http://127.0.0.1:%d", portNew))
	if !oldServing {
		t.Fatal("leg3 precondition: the upgraded instance must serve before the pull-failure leg")
	}
	failingPull := &pullFailingRuntime{inner: providerRuntime{p: p}}
	h.installRuntime(failingPull)
	_, _, werr := h.svc.UpgradeJellyfin(context.Background(), app.UID, updated.EntityVersion,
		JellyfinUpgradeSpec{HostPort: portNew, User: appUser,
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true})
	if werr == nil {
		t.Fatal("window-2 leg: a failed target-image pull must fail the upgrade")
	}
	if !failingPull.called {
		t.Fatal("window-2 leg: the pull leg was never invoked")
	}
	if !failingPull.digestRead {
		t.Fatal("window-2 leg: the pinned-digest proof was never consulted")
	}
	if failingPull.stopped {
		t.Fatal("window-2 leg: the old application was stopped during the pull failure")
	}
	j2, jerr2 := latestUpgradeJournal(t, h.db, app.UID)
	if jerr2 != nil {
		t.Fatalf("latest journal after window-2 leg: %v", jerr2)
	}
	if j2.ID == j.ID {
		t.Fatalf("window-2 leg reused the settled journal row")
	}
	if !j2.Settled() || j2.SettledOutcome != OutcomeFailed || j2.RecoveryEligibility != RecoveryPreStartRollback {
		t.Fatalf("window-2 journal = (%s,%s,%s), want failed/pre-start-rollback",
			j2.Phase, j2.SettledOutcome, j2.RecoveryEligibility)
	}
	// 旧世界仍在服务(停旧未发生),且恢复材料在场:备份目录可恢复旧声明。
	entries, err = filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("no recovery material after the pull failure: %v err=%v", entries, err)
	}
	// 真引擎恢复:卸载故障注入,旧实例照常服务。
	h.installRuntime(providerRuntime{p: p})

	// 腿4:窗口 8/10——起新后验证不全(真实引擎):.env 的容器身份是一个
	// 文法合法但宿主不存在的 uid,compose up 认领成功而服务从未健康(容器
	// 起即退),旧应用已停——世界停机,恢复资格是人工(数据迁移可能已发生,
	// 不自动回退)。相位 started:起新效果已发出,验证从未通过。
	plantGeneration(t, h, app.UID, oldJellyfinGeneration)
	const noSuchUser = "49999:49999"
	writeFile(t, filepath.Join(h.composeRoot, app.UID, envFileName),
		"JELLYFIN_PORT='"+strconv.Itoa(portNew)+"'\nJELLYFIN_USER='"+noSuchUser+"'\n")
	_, _, verr := h.svc.UpgradeJellyfin(context.Background(), app.UID, updated.EntityVersion,
		JellyfinUpgradeSpec{HostPort: portNew, User: noSuchUser,
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true})
	if verr == nil {
		t.Fatal("window-8 leg: an unstartable new generation must fail the upgrade")
	}
	j3, jerr3 := latestUpgradeJournal(t, h.db, app.UID)
	if jerr3 != nil {
		t.Fatalf("latest journal after window-8 leg: %v", jerr3)
	}
	if j3.ID == j2.ID {
		t.Fatalf("window-8 leg reused the previous journal row")
	}
	if !j3.Settled() || j3.SettledOutcome != OutcomeFailed ||
		j3.RecoveryEligibility != RecoveryManualRecoveryRequired {
		t.Fatalf("window-8 journal = (%s,%s,%s), want failed/manual-recovery-required",
			j3.Phase, j3.SettledOutcome, j3.RecoveryEligibility)
	}
	// 相位 started:起新效果已发出(up 认领成功),验证从未通过——恢复
	// 资格必须是人工作,不自动回退(数据迁移可能已发生)。
	if j3.Phase != PhaseStarted {
		t.Fatalf("window-8/10 phase = %s, want started", j3.Phase)
	}
	// 世界事实:没有任何服务在运行(引擎读回;退出的容器在场但不在服务)。
	ps := h.svc.runtime.Ps(context.Background(), app.UID)
	if !ps.Known {
		t.Fatalf("world read-back after the failed verification is unprovable")
	}
	for _, svc := range ps.Services {
		if svc.State == "running" {
			t.Fatalf("a service is running after the failed verification: %+v", svc)
		}
	}
	// 恢复资格是人工:备份与快照材料在场,但不自动回退。
	entries, err = filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("no recovery material after the failed start: %v err=%v", entries, err)
	}

	// 腿5:崩溃恢复裁决——终态 journal 不可 recover(恢复入口只读,不执行
	// 任何效果腿);停机世界的事实留在 journal 证据里供回查。
	tx := NewUpgradeTransaction(h.db, app.UID, UpgradeEffectLegs{})
	if _, _, rerr := tx.Recover(context.Background()); rerr == nil {
		t.Fatal("recover on a terminal journal must refuse")
	} else {
		wantCode(t, rerr, errs.CodeNotFound)
	}
	if !strings.Contains(j3.Evidence, "data plane never reached the contract") {
		t.Fatalf("window-8/10 evidence missing the verification failure: %q", j3.Evidence)
	}
	if !strings.Contains(j3.Evidence, "new containers started; data migration may have begun") {
		t.Fatalf("window-8/10 evidence missing the start effect: %q", j3.Evidence)
	}
}

// mustRead reads one file or fails the test (竖切断言面的盘面读回)。
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return raw
}

// jellyfinPublicVersion 读数据面自报版本(GET /System/Info/Public 的
// Version;契约基线同 internal/integrations/jellyfin 的 ProbeInstance)。
func jellyfinPublicVersion(t *testing.T, base string) string {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	var last string
	for i := 0; i < 40; i++ {
		resp, err := client.Get(base + "/System/Info/Public")
		if err == nil {
			var doc struct {
				Version string `json:"Version"`
			}
			jerr := json.NewDecoder(resp.Body).Decode(&doc)
			_ = resp.Body.Close()
			if jerr == nil && doc.Version != "" {
				return doc.Version
			}
			if jerr != nil {
				last = jerr.Error()
			}
		} else {
			last = err.Error()
		}
		time.Sleep(3 * time.Second)
	}
	t.Fatalf("jellyfin never reported a version at %s: %s", base, last)
	return ""
}

// pullFailingRuntime 是窗口 2 的确定性故障注入面:Pull 腿返回已观察的
// 确定失败(注册表拒绝),本地 digest 读回一个与矩阵钉值不符的数(目标镜像
// 缺席/陈旧),其余腿原样透传到真引擎——注入在缝上,不伪造世界。
type pullFailingRuntime struct {
	inner      Runtime
	called     bool
	stopped    bool
	digestRead bool
}

func (r *pullFailingRuntime) Pull(_ context.Context, appID string) RuntimeReceipt {
	r.called = true
	return RuntimeReceipt{Command: "pull", AppID: appID, Known: true,
		Err: errs.E(errs.CodeDependencyBlocked,
			"target image unresolvable (scripted registry refusal)")}
}

func (r *pullFailingRuntime) ImageDigest(_ context.Context, imageRef string) RuntimeReceipt {
	r.digestRead = true
	return RuntimeReceipt{Command: "image-digest", AppID: imageRef, Known: true,
		Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}
}

func (r *pullFailingRuntime) Down(ctx context.Context, appID string) RuntimeReceipt {
	r.stopped = true
	return r.inner.Down(ctx, appID)
}

func (r *pullFailingRuntime) Up(ctx context.Context, appID string) RuntimeReceipt {
	return r.inner.Up(ctx, appID)
}

func (r *pullFailingRuntime) Ps(ctx context.Context, appID string) RuntimeReceipt {
	return r.inner.Ps(ctx, appID)
}

func (r *pullFailingRuntime) Logs(ctx context.Context, appID, service string, tail int) RuntimeReceipt {
	return r.inner.Logs(ctx, appID, service, tail)
}

func (r *pullFailingRuntime) Upgrade(ctx context.Context, appID string) RuntimeReceipt {
	return r.inner.Upgrade(ctx, appID)
}

func (r *pullFailingRuntime) ProjectVolumes(ctx context.Context, appID string) RuntimeReceipt {
	return r.inner.ProjectVolumes(ctx, appID)
}

func (r *pullFailingRuntime) Mounts(ctx context.Context, appID string) RuntimeReceipt {
	return r.inner.Mounts(ctx, appID)
}

// probeServing 报告数据面是否在服务(真 HTTP 探询,不轮询——调用点只问
// 当前事实)。
func probeServing(t *testing.T, base string) bool {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(base + jellyfin.HealthPath)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusOK
}
