package helper

// 部署模板静态钉（naslo-t55k；naslo-ktgq 收口）：三类 init 生产单元与
// install.sh 必须携带 file.write 的真实消费旗标（networkd drop-in 两根），
// 且**不得**再把回退产物根放进写根。registry 的 Types() 是安全边界的机
// 器可查陈述，而生产单元的 ExecStart/args 就是 Types() 的部署来源——旗
// 标缺席 = 生产 helper 不注册 file.write，消费动作恒 ACTION_UNKNOWN
// （naslo-t55k 票面事实）；回退根进写根 = file.write 重新打开「写任意脚
// 本字节 → 定时单元以 root 执行」的组合面，词表门被旁路（naslo-ktgq）。
// 本测试把「模板旗标」钉在 helper 常量上（DefaultRollbackRoot 同值引用），
// 模板拼写漂移在单测层即红，不等 VM。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readDeployFile 读仓库内部署文件（单测 cwd = 包目录，仓库根在 ../..）。
func readDeployFile(t *testing.T, rel ...string) string {
	t.Helper()
	path := filepath.Join(append([]string{"..", ".."}, rel...)...)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

// requireLineWith 断言文件中存在含全部子串的行（首个命中即过；找不到给
// 出逐字缺项）。
func requireLineWith(t *testing.T, what, content string, substrs ...string) {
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
	t.Fatalf("%s: no line carries all of %v — the production unit must pass the write roots its consumers use", what, substrs)
}

// refuseRollbackWriteRoot 钉「回退产物根不得再是写根」（naslo-ktgq）:
// 回退脚本内容经 network.rollback.schedule 的内容词表门后由 helper 自行
// 受控落盘;若部署再把该根放进 -write-root,file.write 就重新打开「写任
// 意脚本字节 → 定时单元以 root 执行」的组合面,词表门被旁路。
func refuseRollbackWriteRoot(t *testing.T, what, execLine string) {
	t.Helper()
	if strings.Contains(execLine, "-write-root "+DefaultRollbackRoot) {
		t.Fatalf("%s: the rollback artifact root %s must not be a file.write root (naslo-ktgq: the schedule action installs validated script content itself)", what, DefaultRollbackRoot)
	}
}

// refuseSMBConfigWriteRoot 钉「SMB 实例配置根不得再是写根」（naslo-pd0yf）:
// smb.conf 字节经 smb.config.write 的内容白名单门落盘;若部署把该根放进
// -write-root,file.write 就重新打开「词表门外落任意配置字节 → root smbd
// 消费」的组合面,白名单门被旁路。
func refuseSMBConfigWriteRoot(t *testing.T, what, execLine string) {
	t.Helper()
	if strings.Contains(execLine, "-write-root "+DefaultSMBRoot) {
		t.Fatalf("%s: the SMB instance root %s must not be a file.write root (naslo-pd0yf: the config write action installs whitelisted content itself)", what, DefaultSMBRoot)
	}
}

// TestSystemdUnitCarriesWriteRoots 钉 systemd 单元 ExecStart 的 -write-root。
func TestSystemdUnitCarriesWriteRoots(t *testing.T) {
	unit := readDeployFile(t, "scripts", "systemd", "nas-helper.service")
	requireLineWith(t, "scripts/systemd/nas-helper.service ExecStart", unit,
		"ExecStart=",
		"-write-root /etc/systemd/network",
		"-write-root /run/systemd/network",
	)
	for _, line := range strings.Split(unit, "\n") {
		if strings.HasPrefix(line, "ExecStart=") {
			refuseRollbackWriteRoot(t, "scripts/systemd/nas-helper.service ExecStart", line)
			refuseSMBConfigWriteRoot(t, "scripts/systemd/nas-helper.service ExecStart", line)
		}
	}
}

// TestSystemdUnitRestrictAddressFamiliesCarriesNetlink 钉沙箱与动作面的
// 相容（naslo-t55k VM 实证）：RestrictAddressFamilies 必须含 AF_NETLINK
// ——iproute2（network.addr/route/link 族）与 nft（network.fw 族）的
// spawn 都走 netlink 套接字；缺它则这些动作在沙箱内 spawn 即败（ nas-a
// 实机 2026-10-10 transient service 竖切：无 netlink 时 `ip addr add`
// exit 1、地址缺席；带则成功）。真边界是进程内 allowlist（单元注释的
// 在案裁决），单元级护栏不得制造静默失败。
func TestSystemdUnitRestrictAddressFamiliesCarriesNetlink(t *testing.T) {
	unit := readDeployFile(t, "scripts", "systemd", "nas-helper.service")
	requireLineWith(t, "scripts/systemd/nas-helper.service RestrictAddressFamilies", unit,
		"RestrictAddressFamilies=",
		"AF_NETLINK",
	)
}

// TestRunitRunCarriesWriteRoots 钉 runit run 脚本 exec 行的 -write-root。
func TestRunitRunCarriesWriteRoots(t *testing.T) {
	run := readDeployFile(t, "scripts", "runit", "nas-helper", "run")
	requireLineWith(t, "scripts/runit/nas-helper/run exec", run,
		"exec ",
		"-write-root /etc/systemd/network",
		"-write-root /run/systemd/network",
	)
	for _, line := range strings.Split(run, "\n") {
		if strings.HasPrefix(line, "exec ") {
			refuseRollbackWriteRoot(t, "scripts/runit/nas-helper/run exec", line)
			refuseSMBConfigWriteRoot(t, "scripts/runit/nas-helper/run exec", line)
		}
	}
}

// TestOpenrcConfCarriesWriteRoots 钉 OpenRC conf.d 参数行的 -write-root。
func TestOpenrcConfCarriesWriteRoots(t *testing.T) {
	conf := readDeployFile(t, "scripts", "openrc", "conf.d", "nas-helper")
	requireLineWith(t, "scripts/openrc/conf.d/nas-helper nas_helper_args", conf,
		"nas_helper_args=",
		"-write-root /etc/systemd/network",
		"-write-root /run/systemd/network",
	)
	for _, line := range strings.Split(conf, "\n") {
		if strings.HasPrefix(line, "nas_helper_args=") {
			refuseRollbackWriteRoot(t, "scripts/openrc/conf.d/nas-helper nas_helper_args", line)
			refuseSMBConfigWriteRoot(t, "scripts/openrc/conf.d/nas-helper nas_helper_args", line)
		}
	}
}

// TestDefaultRollbackRootOutsideStateDirectory 钉布局裁决（naslo-2lq3；
// 两进程形态 naslo-mht4 起业务状态目录是 /var/lib/naslo-content 与
// /var/lib/naslo-manager，StateDirectory 各归业务 uid 0700）：回退根必须
// 位于 root 属主祖先链下，不得放进任一业务进程的服务状态目录——
// schedule 写门的祖先属主纪律（naslo-gd7h）在状态目录内恒
// ROOT_UNPROTECTED（naslo-ynh2 实机归因：每次 Schedule 必拒），而豁免
// 祖先属主 = 给业务 uid 开「rename 回退根换入同 digest 攻击脚本、timer
// 以 root 执行」的提权面（安全裁决，不接受 carve-out）。install.sh 字面
// 量与本常量的同值由 TestInstallShCreatesRollbackDir 钉住；旧布局的迁移
// 语义由 TestInstallShMigratesLegacyRollbackDir 钉住。
func TestDefaultRollbackRootOutsideStateDirectory(t *testing.T) {
	for _, stateDir := range []string{"/var/lib/naslo", "/var/lib/naslo-content", "/var/lib/naslo-manager"} {
		if DefaultRollbackRoot == stateDir || strings.HasPrefix(DefaultRollbackRoot, stateDir+"/") {
			t.Fatalf("DefaultRollbackRoot %q sits inside a service state directory %s (StateDirectory owned by the business uid, 0700): the schedule write gate's ancestor-ownership discipline rejects it (ROOT_UNPROTECTED), and the state-directory owner could rename/replace the rollback root — keep the root under a root-owned ancestor chain (naslo-2lq3)", DefaultRollbackRoot, stateDir)
		}
	}
}

// TestInstallShMigratesLegacyRollbackDir 钉旧布局迁移（naslo-2lq3）：
// install.sh 携带旧布局回退根的逐字字面量（/var/lib/naslo/net-rollback，
// 2lq3 前部署形状），旧根存在时搬迁产物（*.sh/*.outcome）进新根并摘除
// 旧根——保留旧根 = nasd 持其父目录属主仍可换入脚本，升级前登记的
// pending timer 以 root 执行旧路径脚本，等于留着本票收闭的提权面；
// 迁移不静默双读：新登记只落新根。
func TestInstallShMigratesLegacyRollbackDir(t *testing.T) {
	script := readDeployFile(t, "scripts", "install.sh")
	requireLineWith(t, "scripts/install.sh legacy rollback root declaration", script,
		"OLD_ROLLBACK_DIR=/var/lib/naslo/net-rollback",
	)
	requireLineWith(t, "scripts/install.sh legacy artifact relocation source", script,
		"for rb_artifact in", "OLD_ROLLBACK_DIR",
	)
	requireLineWith(t, "scripts/install.sh legacy artifact relocation", script,
		"mv -f", "ROLLBACK_DIR",
	)
	requireLineWith(t, "scripts/install.sh legacy root removal", script,
		"rmdir", "OLD_ROLLBACK_DIR",
	)
}

// TestInstallShCreatesRollbackDir 钉 install.sh 的安装态自洽：回退产物目
// 录以与 DefaultRollbackRoot 逐字同值的字面量声明，安装时创建为 0750 并
// 观察属主（file.write 的目录链纪律：真实存在、非组写；nas-manager 以组
// naslo 读结局标记）。
func TestInstallShCreatesRollbackDir(t *testing.T) {
	script := readDeployFile(t, "scripts", "install.sh")
	requireLineWith(t, "scripts/install.sh ROLLBACK_DIR declaration", script,
		"ROLLBACK_DIR="+DefaultRollbackRoot,
	)
	requireLineWith(t, "scripts/install.sh rollback dir creation", script,
		"install -d -m 0750", "$ROLLBACK_DIR",
	)
	if !strings.Contains(script, "0750 root:$NASLO_USER") {
		t.Fatalf("scripts/install.sh: rollback dir ownership is not observed as 0750 root:$NASLO_USER after creation (写后必观察)")
	}
}

// TestInstallShDeploysTwoProcessTopology 钉部署形态（naslo-mht4 阶段 2，
// architecture §1 裁决的唯一部署形态）：install.sh 与三族 init 模板只
// speak 两进程形态——contentd + nas-manager 两个业务进程 + helper +
// recovery；retired 的 nasd 单件形态不得在任何部署事实（BIN_NAMES、
// UNIT_NAMES、单元模板、端口 8090）回潮。
func TestInstallShDeploysTwoProcessTopology(t *testing.T) {
	script := readDeployFile(t, "scripts", "install.sh")
	requireLineWith(t, "scripts/install.sh BIN_NAMES", script,
		"BIN_NAMES=(contentd nas-manager nas-helper nas-recovery)",
	)
	requireLineWith(t, "scripts/install.sh UNIT_NAMES", script,
		"UNIT_NAMES=(contentd nas-manager nas-helper nas-recovery naslo-smb naslo-sftpgo)",
	)
	requireLineWith(t, "scripts/install.sh contentd data dir", script,
		"CONTENT_DATA_DIR=/var/lib/naslo-content",
	)
	requireLineWith(t, "scripts/install.sh manager data dir", script,
		"MANAGER_DATA_DIR=/var/lib/naslo-manager",
	)
	requireLineWith(t, "scripts/install.sh service token file", script,
		"TOKEN_FILE=/etc/naslo/manager-token",
	)
	// nasd 只允许出现在退役迁移面:① remove_retired_nasd_service 函数
	// (从单件形态升级的节点上摘除旧合一单元);② 旧合一数据目录迁移的注释
	// 窗口(# 旧合一数据目录迁移… 到下一条非注释行)。非注释部署词形
	// (BIN_NAMES/UNIT_NAMES/ExecStart/端口探针)在任何位置都不得 speak nasd。
	inRetiredFn := false
	inMigrateComment := false
	for _, line := range strings.Split(script, "\n") {
		if strings.HasPrefix(line, "# remove_retired_nasd_service <init>") {
			inRetiredFn = true
			continue
		}
		if inRetiredFn && line == "}" {
			inRetiredFn = false
			continue
		}
		if strings.Contains(line, "remove_retired_nasd_service") {
			continue // 定义或调用退役迁移面本身
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(line, "# 旧合一数据目录迁移（naslo-mht4") {
			inMigrateComment = true
		}
		if inMigrateComment {
			if !strings.HasPrefix(line, "#") {
				inMigrateComment = false
			} else {
				continue // 迁移注记的注释行
			}
		}
		_ = trimmed
		if !inRetiredFn && strings.Contains(line, "nasd") {
			t.Fatalf("scripts/install.sh mentions nasd outside the retired-form migration surfaces: %s — the retired single-process deployment form must not speak through the installer (naslo-mht4)", trimmed)
		}
	}
	// 端口钉:8090 只允许出现在退役迁移注释里(描述旧形态),任何 ExecStart
	// 或探针词形不得再指 8090——contentd 8091 / nas-manager 8092。
	for _, line := range strings.Split(script, "\n") {
		if strings.Contains(line, "8090") && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			t.Fatalf("scripts/install.sh pins port 8090 outside a comment: %s — contentd listens on 8091 (two-process topology, naslo-mht4)", strings.TrimSpace(line))
		}
	}
}

// TestSystemdUnitsDeployTwoProcessTopology 钉 systemd 单元模板族：退役的
// nasd.service 不得回潮；contentd/nas-manager 单元按架构 §1.1 的两进程
// 装配姿态写 ExecStart（显式 flags，读单元即见部署形状）。
func TestSystemdUnitsDeployTwoProcessTopology(t *testing.T) {
	requireLineWith(t, "scripts/systemd/contentd.service ExecStart",
		readDeployFile(t, "scripts", "systemd", "contentd.service"),
		"ExecStart=/usr/local/bin/contentd serve -addr 127.0.0.1:8091",
		"-data-dir /var/lib/naslo-content",
		"-manager-url http://127.0.0.1:8092",
	)
	requireLineWith(t, "scripts/systemd/nas-manager.service ExecStart",
		readDeployFile(t, "scripts", "systemd", "nas-manager.service"),
		"ExecStart=/usr/local/bin/nas-manager serve -addr 127.0.0.1:8092",
		"-core-url http://127.0.0.1:8091",
		"-data-dir /var/lib/naslo-manager",
	)
	if _, err := os.Stat(filepath.Join("..", "..", "scripts", "systemd", "nasd.service")); err == nil {
		t.Fatalf("scripts/systemd/nasd.service must not exist — the retired unit template is a deployment-topology fact (naslo-mht4)")
	}
}

// TestManagerUnitPinHelperCaller 钉 helper 的授权调用方拓扑（§1「仅接受
// Manager 调用」）：helper 单元的 -allow-uid 占位符随 install.sh 的
// nas-manager 账号替换；nas-manager 单元以主组 naslo 达成 helper socket
// （0750 root:naslo / 0660 root:naslo）的组可达性。
func TestManagerUnitPinHelperCaller(t *testing.T) {
	unit := readDeployFile(t, "scripts", "systemd", "nas-manager.service")
	requireLineWith(t, "scripts/systemd/nas-manager.service Group", unit, "Group=naslo")
	requireLineWith(t, "scripts/systemd/nas-manager.service StateDirectory", unit,
		"StateDirectory=naslo-manager",
	)
	requireLineWith(t, "scripts/systemd/nas-manager.service EnvironmentFile", unit,
		"EnvironmentFile=/etc/naslo/manager-token",
	)
}
