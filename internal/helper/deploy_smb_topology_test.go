package helper

// deploy_smb_topology_test.go — SMB 部署拓扑的静态同值钉(naslo-b26o/
// x3ko):root 属主实例树的单一事实来源是 DefaultSMBRoot,部署四类文件
// (install.sh 建树/迁移、systemd 单元、OpenRC/runit 模板、uninstall.sh
// 清理)与它逐字同值;helper 的 -smb-config-root 部署替换值同值。词形漂
// 移在单测层即红,不等 VM。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// requireLiteral 钉文件中存在含全部子串的行(首个命中即过)。
func requireLiteral(t *testing.T, what, content string, substrs ...string) {
	t.Helper()
	for _, line := range strings.Split(content, "\n") {
		ok := true
		for _, s := range substrs {
			if !strings.Contains(line, s) {
				ok = false
				break
			}
		}
		if ok {
			return
		}
	}
	t.Fatalf("%s: no line carries all of %v", what, substrs)
}

// TestSMBSingleSourceOfTruthIsDefaultSMBRoot:部署常量本身锚定字面量
// (改动它是显式裁决,不是漂移)。
func TestSMBSingleSourceOfTruthIsDefaultSMBRoot(t *testing.T) {
	if DefaultSMBRoot != "/var/lib/naslo-smb" {
		t.Fatalf("DefaultSMBRoot = %q, want the pinned /var/lib/naslo-smb", DefaultSMBRoot)
	}
}

// TestDeploySMBSingleSourceOfTruth 钉四类部署文件与 DefaultSMBRoot 同值。
func TestDeploySMBSingleSourceOfTruth(t *testing.T) {
	configPath := DefaultSMBRoot + "/" + smbManagedConfigName
	logBase := DefaultSMBRoot + "/" + smbLogSubdirName

	install := readDeployFile(t, "scripts", "install.sh")
	requireLiteral(t, "scripts/install.sh SMB_ROOT_DIR declaration", install,
		"SMB_ROOT_DIR="+DefaultSMBRoot)
	requireLiteral(t, "scripts/install.sh SMB root creation (0750 root:naslo)", install,
		"install -d -m 0750 -o root -g", "$SMB_ROOT_DIR")
	requireLiteral(t, "scripts/install.sh SMB root ownership observation", install,
		"0750 root:$NASLO_USER")
	requireLiteral(t, "scripts/install.sh SMB state dirs creation (0700 root:root)", install,
		"install -d -m 0700 -o root -g root", "$SMB_ROOT_DIR/state")
	requireLiteral(t, "scripts/install.sh helper smb-config-root substitution", install,
		"-e \"s|@NASLO_SMB_CONFIG_ROOT@|$SMB_ROOT_DIR|g\"")
	requireLiteral(t, "scripts/install.sh legacy smb tree migration guard", install,
		"OLD_SMB_DIR=$MANAGER_DATA_DIR/smb")
	requireLiteral(t, "scripts/install.sh legacy smb stop pins the managed argv", install,
		"--configfile=$OLD_SMB_DIR/smb.conf")
	requireLiteral(t, "scripts/install.sh legacy smb migration copies private", install,
		"OLD_SMB_DIR/state/$sub")

	unit := readDeployFile(t, "scripts", "systemd", "naslo-smb.service")
	requireLiteral(t, "scripts/systemd/naslo-smb.service ExecStart", unit,
		"ExecStart=/usr/sbin/smbd --foreground --no-process-group --configfile="+configPath,
		"-l "+logBase)
	requireLiteral(t, "scripts/systemd/naslo-smb.service ExecReload", unit,
		"ExecReload=/usr/bin/smbcontrol smbd reload-config --configfile="+configPath)
	requireLiteral(t, "scripts/systemd/naslo-smb.service ConditionPathExists", unit,
		"ConditionPathExists="+configPath)
	requireLiteral(t, "scripts/systemd/naslo-smb.service smbd executable condition", unit,
		"ConditionFileIsExecutable=/usr/sbin/smbd")

	openrcInit := readDeployFile(t, "scripts", "openrc", "init.d", "naslo-smb")
	requireLiteral(t, "scripts/openrc/init.d/naslo-smb start guard", openrcInit,
		"[ -f "+configPath+" ]")
	requireLiteral(t, "scripts/openrc/init.d/naslo-smb reload", openrcInit,
		"smbcontrol smbd reload-config --configfile="+configPath)
	openrcConf := readDeployFile(t, "scripts", "openrc", "conf.d", "naslo-smb")
	requireLiteral(t, "scripts/openrc/conf.d/naslo-smb args", openrcConf,
		"--configfile="+configPath, "-l "+logBase)
	runitRun := readDeployFile(t, "scripts", "runit", "naslo-smb", "run")
	requireLiteral(t, "scripts/runit/naslo-smb/run config wait", runitRun,
		"[ ! -f "+configPath+" ]")
	requireLiteral(t, "scripts/runit/naslo-smb/run exec", runitRun,
		"--configfile="+configPath, "-l "+logBase)

	uninstall := readDeployFile(t, "scripts", "uninstall.sh")
	requireLiteral(t, "scripts/uninstall.sh SMB_ROOT_DIR declaration", uninstall,
		"SMB_ROOT_DIR="+DefaultSMBRoot)
	requireLiteral(t, "scripts/uninstall.sh naslo-smb unit removal", uninstall,
		"UNIT_NAMES=(contentd nas-manager nas-helper nas-recovery naslo-smb naslo-sftpgo)")
	requireLiteral(t, "scripts/uninstall.sh naslo-smb stop", uninstall,
		"STOPPABLE_UNITS=(contentd nas-manager nas-helper naslo-smb)")
	requireLiteral(t, "scripts/uninstall.sh smb tree purge-data", uninstall,
		"rm -rf \"$(p \"$SMB_ROOT_DIR\")\"")
}

// TestDeployHelperUnitStillCarriesSMBConfigRoot:helper 生产单元的
// -smb-config-root 占位符与 install.sh 的替换链保持在场(替换值即 root
// 属主树);naslo-smb 不得被误塞进 helper 单元。
func TestDeployHelperUnitStillCarriesSMBConfigRoot(t *testing.T) {
	unit := readDeployFile(t, "scripts", "systemd", "nas-helper.service")
	requireLiteral(t, "scripts/systemd/nas-helper.service ExecStart", unit,
		"-smb-config-root @NASLO_SMB_CONFIG_ROOT@")
	if strings.Contains(unit, "naslo-smb") {
		t.Fatal("the helper unit must not reference the smb instance unit (the helper carries only action families)")
	}
	install := readDeployFile(t, "scripts", "install.sh")
	if strings.Count(install, "@NASLO_SMB_CONFIG_ROOT@|$SMB_ROOT_DIR|g") < 3 {
		t.Fatal("install.sh must substitute the smb config root in all three init layouts")
	}
}

// TestDeploySMBBootEnrollmentIsConditional:naslo-smb 以「开机使能但不
// 进就绪等待门」登记(配置在场性条件门把守),且不进常驻服务等待面。
func TestDeploySMBBootEnrollmentIsConditional(t *testing.T) {
	install := readDeployFile(t, "scripts", "install.sh")
	requireLiteral(t, "scripts/install.sh enable-only units", install,
		"ENABLE_ONLY_UNITS=(naslo-smb naslo-sftpgo)")
	requireLiteral(t, "scripts/install.sh register-only services", install,
		"REGISTER_ONLY_SERVICES=(naslo-smb naslo-sftpgo)")
	for _, line := range strings.Split(install, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "ENABLED_UNITS=") || strings.HasPrefix(trimmed, "RESIDENT_SERVICES=") {
			if strings.Contains(trimmed, "naslo-smb") {
				t.Fatalf("%s must not carry naslo-smb (its start is condition-gated; the readiness gate waits for resident services only)", trimmed)
			}
		}
	}
}

// TestDeploySMBStateSubdirsMatchRendererPin:helper 建树词表与渲染器的六
// 目录发射同源(helper 建树缺席 = 内容门 EvalSymlinks 拒绝 = 写不进)。
// 渲染腿的形状由 managers 侧测试对照 smb.Render;这里钉本包词表自身。
func TestDeploySMBStateSubdirsMatchRendererPin(t *testing.T) {
	want := []string{"lock", "state", "cache", "pid", "private", "ncalrpc"}
	if len(smbInstanceSubdirs) != len(want) {
		t.Fatalf("smbInstanceSubdirs = %v, want %v", smbInstanceSubdirs, want)
	}
	for i := range want {
		if smbInstanceSubdirs[i] != want[i] {
			t.Fatalf("smbInstanceSubdirs[%d] = %q, want %q", i, smbInstanceSubdirs[i], want[i])
		}
	}
	// 六目录的父级是 state(渲染器 StateDir 钉的宿主目录名)。
	if smbStateSubdirName != "state" {
		t.Fatalf("smbStateSubdirName = %q, want state", smbStateSubdirName)
	}
}

// TestDeploySMBUnitFileInstallable:naslo-smb 单元模板无残留占位符(它
// 的全部路径都是钉死字面量,不经 install.sh sed)。
func TestDeploySMBUnitFileInstallable(t *testing.T) {
	unit := readDeployFile(t, "scripts", "systemd", "naslo-smb.service")
	if strings.Contains(unit, "@") && !strings.Contains(unit, "@@") {
		// 允许的 @ 只出现在 systemd 模板语法之外;本单元无模板占位符。
		for _, line := range strings.Split(unit, "\n") {
			if strings.Contains(line, "@") && strings.HasPrefix(strings.TrimSpace(line), "@") {
				t.Fatalf("unit template placeholder leaked: %q", line)
			}
		}
	}
	if !strings.Contains(unit, "WantedBy=multi-user.target") {
		t.Fatal("naslo-smb.service must be installable (WantedBy present)")
	}
	if !strings.Contains(unit, "Type=notify") {
		t.Fatal("naslo-smb.service must supervise the foreground daemon (Type=notify)")
	}
}

// TestDeploySMBScriptsAreExecutable:三族模板的文件位(可执行脚本)。
func TestDeploySMBScriptsAreExecutable(t *testing.T) {
	for _, rel := range [][]string{
		{"scripts", "openrc", "init.d", "naslo-smb"},
		{"scripts", "runit", "naslo-smb", "run"},
	} {
		path := filepath.Join(append([]string{"..", ".."}, rel...)...)
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if fi.Mode().Perm()&0o111 == 0 {
			t.Fatalf("%s must be executable (mode %04o)", path, fi.Mode().Perm())
		}
	}
}
