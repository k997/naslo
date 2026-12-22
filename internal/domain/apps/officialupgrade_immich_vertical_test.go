package apps

// officialupgrade_immich_vertical_test.go — naslo-vpve 真机腿(Immich):
// 四服务栈从上一受支持版本跨版本升级(v3.2.2 → v3.2.4),全部腿打在真实
// docker 引擎与真实镜像上(lessons 原则 9)。与 Jellyfin 腿同构同纪律,
// 差异只在应用专有钩子与多服务事实:
//
//   腿1  安装旧代际实例(v3.2.2 四服务真容器在服务,server 首启自建
//        §6.2.1 的 Managed Library 布局)
//   腿2  跨版本升级:place(备份先证明) → 拉取(注册表拒绝时按矩阵钉值
//        证明四张目标镜像在场) → 快照资格(全量一致不可证明,调用方独立
//        确认) → 停旧 → 起新 → 验证(ping 体词 + 自报版本 + 引擎读回)
//        → 结算。断言:journal settled/succeeded、server 自报 v3.2.4、
//        升级前 server 写进 /data 的布局跨升级仍在、备份逐字节是旧代际。
//   腿3  窗口 2:拉取腿确定性失败且本地 digest 不符钉值 → journal
//        failed/pre-start-rollback,旧世界仍在服务。
//   腿4  窗口 8/10:起新后验证不全(server 永不就绪)→ failed/
//        manual-recovery-required,相位 started。
//
// 门控:docker + 本地已缓存 v3.2.2/v3.2.4 的 server/ML、postgres、
// valkey(缺则 t.Skip 登记,不真拉外网);alpine 仅用于清理。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/providers/container"
)

// oldImmichGeneration 是矩阵声明的受支持源代际(server 镜像 tag 形状)。
const oldImmichGeneration = "v3.2.2"

// immichStackImages 是四服务栈在源/目标两个代际的镜像(门控与 digest
// 核对用;数据库/缓存同世代不变)。
func immichStackImages(generation string) []string {
	return []string{
		"ghcr.io/immich-app/immich-server:" + generation,
		"ghcr.io/immich-app/immich-machine-learning:" + generation,
		immich.DatabaseImage,
		immich.RedisImage,
	}
}

func TestOfficialUpgradeImmichVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	// 两个代际的镜像 tag 都带 v 前缀(上游 tag 形状;目标代际 = 策展常量)。
	for _, img := range append(immichStackImages(oldImmichGeneration), immichStackImages(immich.TargetVersion())...) {
		needCachedImage(t, img)
	}
	needCachedImage(t, "alpine:3.20")

	h := newHarness(t)
	base := filepath.Dir(h.dataRoot)
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			"alpine:3.20", "rm", "-rf", "/purge/data", "/purge/compose").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	portOld := mustFreePort(t)
	portNew := mustFreePort(t)
	for portNew == portOld {
		portNew = mustFreePort(t)
	}

	// 腿1:安装(策展声明 = 目标代际),再把盘面四服务镜像改成受支持的源
	// 代际——真实世界形态是"上一版 naslo 二进制放置的声明还在盘面"。
	app := h.mustInstallImmich("Immich", portOld, nil)
	plantImmichOldGeneration(t, h, app.UID)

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
		if _, err := h.svc.StopImmich(context.Background(), app.UID); err != nil {
			t.Logf("cleanup stop: %v", err)
		}
	})

	startRec, err := h.svc.StartImmich(context.Background(), app.UID)
	if err != nil || !startRec.Known {
		t.Fatalf("start old generation: %v (receipt=%+v)", err, startRec)
	}
	if len(startRec.Services) != 4 {
		t.Fatalf("old generation services = %d, want 4", len(startRec.Services))
	}
	pollImmichReady(t, fmt.Sprintf("http://127.0.0.1:%d", portOld), 6*time.Minute)
	// server 首启自建 §6.2.1 的 Managed Library 布局(数据面事实;compose
	// 把 dataDir 整体挂在 /data,故 upload 直接在 dataDir 下)。
	uploadDir := filepath.Join(app.DataDir, "upload")
	if _, err := os.Stat(uploadDir); err != nil {
		t.Fatalf("managed library layout missing under the old generation: %v", err)
	}
	oldVersion := immichPublicVersion(t, fmt.Sprintf("http://127.0.0.1:%d", portOld))
	if oldVersion != oldImmichGeneration {
		t.Fatalf("old generation reports %q, want %q", oldVersion, oldImmichGeneration)
	}

	// 腿2:跨版本升级(矩阵声明的源 → 策展目标)。
	updated, upRec, err := h.svc.UpgradeImmich(context.Background(), app.UID, app.EntityVersion,
		ImmichUpgradeSpec{HostPort: portNew, DBPassword: testDBPassword,
			AcceptNoRollbackGuarantee: true})
	if err != nil {
		t.Fatalf("cross-version upgrade: %v (receipt=%+v)", err, upRec)
	}
	if updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("entity version = %d, want +1", updated.EntityVersion)
	}
	pollImmichReady(t, fmt.Sprintf("http://127.0.0.1:%d", portNew), 6*time.Minute)
	newVersion := immichPublicVersion(t, fmt.Sprintf("http://127.0.0.1:%d", portNew))
	if newVersion != immich.TargetVersion() {
		t.Fatalf("new generation reports %q, want %q", newVersion, immich.TargetVersion())
	}
	// 数据面跨升级保留:server 自管的 upload 布局仍在。
	if _, err := os.Stat(uploadDir); err != nil {
		t.Fatalf("managed library layout did not survive the upgrade: %v", err)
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
	// 备份目录逐字节是旧代际(四服务镜像全是 v3.2.2)。
	entries, err := filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup entries = %v err=%v, want exactly 1", entries, err)
	}
	backup, err := os.ReadFile(filepath.Join(entries[0], composeFileName))
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	for _, img := range []string{immich.Image, immich.MLImage} {
		if strings.Contains(string(backup), img) {
			t.Fatalf("backup carries the target generation image %s:\n%s", img, backup)
		}
	}
	if !strings.Contains(string(backup), "ghcr.io/immich-app/immich-server:"+oldImmichGeneration) {
		t.Fatalf("backup is not the old generation:\n%s", backup)
	}
	// 备份 .env 是 0600(口令是凭据)。
	info, err := os.Stat(filepath.Join(entries[0], envFileName))
	if err != nil {
		t.Fatalf("stat backup env: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("backup env mode = %v, want 0600", info.Mode().Perm())
	}

	// 腿3:窗口 2——拉取失败 + digest 核对不上(缝上注入,其余真引擎)。
	plantImmichOldGeneration(t, h, app.UID)
	if !probeImmichServing(t, fmt.Sprintf("http://127.0.0.1:%d", portNew)) {
		t.Fatal("leg3 precondition: the upgraded stack must serve before the pull-failure leg")
	}
	failing := &pullFailingRuntime{inner: providerRuntime{p: p}}
	h.installRuntime(failing)
	_, _, werr := h.svc.UpgradeImmich(context.Background(), app.UID, updated.EntityVersion,
		ImmichUpgradeSpec{HostPort: portNew, DBPassword: testDBPassword,
			AcceptNoRollbackGuarantee: true})
	if werr == nil {
		t.Fatal("window-2 leg: a failed target-image pull must fail the upgrade")
	}
	if !failing.called || !failing.digestRead {
		t.Fatalf("window-2 leg: pull called=%t digest read=%t, want both", failing.called, failing.digestRead)
	}
	if failing.stopped {
		t.Fatal("window-2 leg: the old stack was stopped during the pull failure")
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
	h.installRuntime(providerRuntime{p: p})

	// 腿4:窗口 8/10——起新后验证不全(真实引擎:数据库口令换成一个
	// database 服务不认的值,server 起不来;up 认领成功而服务永不就绪)。
	plantImmichOldGeneration(t, h, app.UID)
	const brokenPassword = "brokenPassword1234"
	_, _, verr := h.svc.UpgradeImmich(context.Background(), app.UID, updated.EntityVersion,
		ImmichUpgradeSpec{HostPort: portNew, DBPassword: brokenPassword,
			AcceptNoRollbackGuarantee: true})
	if verr == nil {
		t.Fatal("window-8/10 leg: an unready new generation must fail the upgrade")
	}
	j3, jerr3 := latestUpgradeJournal(t, h.db, app.UID)
	if jerr3 != nil {
		t.Fatalf("latest journal after window-8/10 leg: %v", jerr3)
	}
	if j3.ID == j2.ID {
		t.Fatalf("window-8/10 leg reused the previous journal row")
	}
	if !j3.Settled() || j3.SettledOutcome != OutcomeFailed ||
		j3.RecoveryEligibility != RecoveryManualRecoveryRequired {
		t.Fatalf("window-8/10 journal = (%s,%s,%s), want failed/manual-recovery-required",
			j3.Phase, j3.SettledOutcome, j3.RecoveryEligibility)
	}
	if j3.Phase != PhaseStarted {
		t.Fatalf("window-8/10 phase = %s, want started", j3.Phase)
	}
	if !strings.Contains(j3.Evidence, "data plane never reached the contract") {
		t.Fatalf("window-8/10 evidence missing the verification failure: %q", j3.Evidence)
	}
	// 世界事实:数据面(server)不在服务——多服务栈里辅助服务(database/
	// redis/ML)可以独立运行,这正是窗口 8 的"半新半旧"形状:整体不能
	// SUCCEEDED,恢复资格是人工作。
	if probeImmichServing(t, fmt.Sprintf("http://127.0.0.1:%d", portNew)) {
		t.Fatal("the new generation still serves after the failed verification")
	}
	ps := h.svc.runtime.Ps(context.Background(), app.UID)
	if !ps.Known {
		t.Fatalf("world read-back after the failed verification is unprovable")
	}
	for _, svc := range ps.Services {
		t.Logf("post-failure service: %s state=%s health=%s image=%s", svc.Service, svc.State, svc.Health, svc.Image)
		if svc.Service == immich.ServiceServer && svc.State == "running" {
			t.Fatalf("the server service runs although the data plane never became ready: %+v", svc)
		}
	}
	// 崩溃恢复入口:终态 journal 不可 recover,不执行任何效果腿。
	tx := NewUpgradeTransaction(h.db, app.UID, UpgradeEffectLegs{})
	if _, _, rerr := tx.Recover(context.Background()); rerr == nil {
		t.Fatal("recover on a terminal journal must refuse")
	} else {
		wantCode(t, rerr, errs.CodeNotFound)
	}
}

// plantImmichOldGeneration 把盘面四服务声明改成源代际(v3.2.2):server
// 与 ML 的 image 行整行替换,数据库/缓存镜像同世代不变。
func plantImmichOldGeneration(t *testing.T, h *harness, uid string) {
	t.Helper()
	path := filepath.Join(h.composeRoot, uid, composeFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "image:") {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		switch {
		case strings.Contains(trimmed, "/immich-server:"):
			lines[i] = indent + "image: ghcr.io/immich-app/immich-server:" + oldImmichGeneration
		case strings.Contains(trimmed, "/immich-machine-learning:"):
			lines[i] = indent + "image: ghcr.io/immich-app/immich-machine-learning:" + oldImmichGeneration
		}
	}
	writeFile(t, path, strings.Join(lines, "\n"))
}

// pollImmichReady 轮询数据面至契约就绪(ping 逐字 pong + 自报版本等于
// 观测代际);启动期数据库迁移窗口是诚实的未就绪。
func pollImmichReady(t *testing.T, base string, deadline time.Duration) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	end := time.Now().Add(deadline)
	var last string
	for {
		resp, err := client.Get(base + immich.PingPath)
		if err == nil {
			var ping struct {
				Res string `json:"res"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&ping)
			_ = resp.Body.Close()
			if ping.Res == immich.PingOK {
				return
			}
			last = "ping res=" + ping.Res
		} else {
			last = err.Error()
		}
		if time.Now().After(end) {
			t.Fatalf("immich never reached the contract at %s within %s: %s", base, deadline, last)
		}
		time.Sleep(5 * time.Second)
	}
}

// immichPublicVersion 读数据面自报版本(整数三元组 → tag 形状)。
func immichPublicVersion(t *testing.T, base string) string {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	var last string
	for i := 0; i < 40; i++ {
		resp, err := client.Get(base + immich.VersionPath)
		if err == nil {
			var v struct {
				Major int `json:"major"`
				Minor int `json:"minor"`
				Patch int `json:"patch"`
			}
			jerr := json.NewDecoder(resp.Body).Decode(&v)
			_ = resp.Body.Close()
			if jerr == nil && (v.Major != 0 || v.Minor != 0 || v.Patch != 0) {
				return fmt.Sprintf("v%d.%d.%d", v.Major, v.Minor, v.Patch)
			}
		} else {
			last = err.Error()
		}
		time.Sleep(3 * time.Second)
	}
	t.Fatalf("immich never reported a version at %s: %s", base, last)
	return ""
}

// probeImmichServing 报告数据面此刻是否在服务(真 HTTP 探询)。
func probeImmichServing(t *testing.T, base string) bool {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(base + immich.PingPath)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusOK
}
