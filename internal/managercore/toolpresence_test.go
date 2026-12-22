package managercore

// toolpresence_test.go — 竖切测试世界的工具在场前提补位(naslo-6tbiy)。
//
// 根因(GitHub Actions 首跑 naslo-6tbiy):本包一批竖切把「命令类已注册」
// 钉在开发机(全工具箱)上——providers/smb、providers/nfs、providers/
// gerbera 的命令类在各自 import 期 init 按 exec.LookPath 自注册,工具缺
// 席的宿主(GitHub runner / 最小容器)上类不在注册表,Provider 的工具缺
// 席预检(EXEC_CLASS_UNREGISTERED)先于测试注入的脚本缝拒绝,测试前提塌
// 掉。先例:internal/providers/nfs/control_test.go newTestControl 把
// classRegistered 缝默认恒真(commit 0252835)——但 Manager 形态的
// Control 由产品装配构造(smb.NewControlWithEffects 等),缝在别的包的私
// 有字段里,本包测试够不着;唯一不动产品代码的缝是编译期注册表本身。
//
// 裁决:TestMain 在一切测试运行之前(也在任何 Seal 之前——Seal 只发生
// 在 Build 的 registerAndSealCommandClasses 与首次 Run/Start)按假工具补
// 位「本包竖切需要的最小类族」;真工具在场的宿主(开发机)上一律不碰
// ——同名类异 Bin 注册是 panic,注册表是编译期表面,测试世界与生产世
// 界同规。补位只覆盖测试注入缝消费的类:
//   - smb.control.{reload,shutdown,daemon,close-share}:Manager 形态的
//     效果路由是 helper 受控动作缝(smbHelperEffectRun),假二进制永不执
//     行;预检过了之后测试钉的正是缝上的 typed UNSUPPORTED 词形。
//   - nfs.exportfs.{list,reload}:本地测试缝(localNFSSeams)真执行
//     reload——假二进制恒 exit 1(非特权宿主上 exportfs -ra 确证失败的
//     确定性形状,与真实 EACCES 同族),片段照常落盘(kept-no-backup),
//     首落盘身份标记可读回。
//   - gerbera.ctl.{deploy,stop,state}:生命周期类在竖切里被注入缝整体替
//     换(scriptedGerberaLifecycle);观察面的 docker inspect 腿真执行假
//     二进制——exit 1 且 stderr 不含 "no such object" = 容器轴「证据没
//     赚到」的诚实形状,绝不冒充「已证缺席」。
//
// 不补位的类是有意缺席:ClassTestparm(requireSMBClasses 门据以 skip,
// 真渲染竖切在真工具宿主上跑)、smbpasswd/smbstatus/smbclient 账号与证
// 明族(fake caller 替身在缝上拒绝)、showmount、ss、versitygw(s3gateway
// 的缺席词形钉测依赖类缺席)——补了会把「诚实缺席」钉测翻红。

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/executil"
	"naslo/internal/providers/gerbera"
	"naslo/internal/providers/nfs"
	"naslo/internal/providers/smb"
)

// fakeTestToolScript 是补位假工具的本体:恒 exit 1 并留 stderr 旁证——
// 任何消费到它的腿都得到确定性的「确证失败」而不是死锁或假成功。
const fakeTestToolScript = "#!/bin/sh\n" +
	"echo \"naslo-managercore test tool: this class must ride a scripted seam; real execution is refused\" >&2\n" +
	"exit 1\n"

// TestMain 在全部测试之前补位工具在场前提(见文件头)。临时目录跨整轮
// 测试进程存活(注册表钉的是绝对路径),进程退出时清理。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "naslo-managercore-test-tools")
	if err != nil {
		fmt.Fprintln(os.Stderr, "naslo-managercore tests: create the fake tool directory:", err)
		os.Exit(1)
	}
	code := func() int {
		defer os.RemoveAll(dir)
		ensureTestToolPresence(dir)
		return m.Run()
	}()
	os.Exit(code)
}

// ensureTestToolPresence 按「整族缺席才补位」补注册:真工具在场的类一
// 律不碰(异 Bin 注册 panic;注册表与生产同规)。族内任一类已在场即视为
// 整族在场——部分在场的宿主上补位会与真注册同族冲突,如实不补(该形态
// 由真实工具宿主的测试世界覆盖)。
func ensureTestToolPresence(dir string) {
	tool := fakeTestTool(dir, "naslo-test-tool")
	if classesAbsent(smb.ClassDaemon) {
		smb.RegisterClasses(smb.Tools{Smbd: tool})
	}
	if classesAbsent(smb.ClassReload, smb.ClassShutdown, smb.ClassCloseShare) {
		smb.RegisterClasses(smb.Tools{Smbcontrol: tool})
	}
	if classesAbsent(nfs.ClassExportfsList, nfs.ClassExportfsReload) {
		nfs.RegisterClasses(nfs.Tools{Exportfs: tool})
	}
	if classesAbsent(gerbera.ClassDeploy, gerbera.ClassStop, gerbera.ClassState) {
		gerbera.RegisterClasses(gerbera.Tools{Docker: tool})
	}
}

// classesAbsent 报告类名集是否全部不在注册表(补位的整族前提)。
func classesAbsent(names ...string) bool {
	for _, n := range names {
		if _, ok := executil.Lookup(n); ok {
			return false
		}
	}
	return true
}

// fakeTestTool 在 dir 造一个可执行脚本并返回绝对路径(internal/helper/
// server_test.go 的 fakeTool 同款;TestMain 期没有 *testing.T,落包级临
// 时目录,失败即 panic——前提塌掉的测试轮不值得跑)。
func fakeTestTool(dir, name string) string {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(fakeTestToolScript), 0o755); err != nil {
		panic("naslo-managercore tests: write the fake tool " + path + ": " + err.Error())
	}
	return path
}
