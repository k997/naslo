// Command nas-helper 是必须具备系统特权的受控动作执行器：本机 root 运行，
// 仅接受经本机私有通信验证的授权主进程调用；拒绝任意命令、任意路径和
// 不受限后端控制入口（docs/architecture.md §1、§12）。
//
// 本文件是组合根：把 flags 装配成 internal/helper 的 ServerConfig（socket
// 路径、allowlist、受限写根、工具绝对路径、生产 Runner），不承载协议与
// 门逻辑——那些都在 internal/helper。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/mergerfs"
	"naslo/internal/providers/zfs"
)

const version = "0.0.0-dev"

// 部署缺省（参数化常量；flags 可覆盖）。mkfs/blkid 是 Debian 的 /sbin
// 路径（usrmerge 下等价 /usr/sbin）；ip 是网络执行腿的 iproute2 二进制
// （/usr/sbin 词形，usrmerge 下与 /usr/bin 同指）；svc 族按 init 探测
// 分派（naslo-50r），各 init 的工具缺省 = 对应发行版的标准安装点
// （Alpine 实测：rc-service/rc-update/openrc=/sbin、rc-status=/bin；
// Void 实测：sv/ln/rm=/usr/bin）；非本宿主 init 的工具缺省路径无关紧
// 要——init 探测不选它、文件也不在；缺工具的动作不注册——调用得到
// typed unknown-action 拒绝，绝不走 PATH。
const (
	defaultSocketPath       = "/run/naslo/helper.sock"
	defaultMountTool        = "/usr/bin/mount"
	defaultUmountTool       = "/usr/bin/umount"
	defaultMkfsExt4Tool     = "/sbin/mkfs.ext4"
	defaultMkfsXfsTool      = "/sbin/mkfs.xfs"
	defaultWipefsTool       = "/sbin/wipefs"
	defaultBlkidTool        = "/sbin/blkid"
	defaultPartedTool       = "/sbin/parted"
	defaultSfdiskTool       = "/sbin/sfdisk"
	defaultIPTool           = "/usr/sbin/ip"
	defaultSystemctl        = "/usr/bin/systemctl"
	defaultJournalctl       = "/usr/bin/journalctl"
	defaultNftTool          = "/usr/sbin/nft"
	defaultNetworkctl       = "/usr/bin/networkctl"
	defaultSmartctlTool     = "/usr/sbin/smartctl"
	defaultSMBUseraddTool   = "/usr/sbin/useradd"
	defaultSMBGroupaddTool  = "/usr/sbin/groupadd"
	defaultSMBSmbpasswdTool = "/usr/bin/smbpasswd"
	defaultSMBPdbeditTool   = "/usr/bin/pdbedit"
	defaultSMBControlTool   = "/usr/bin/smbcontrol"
	defaultSMBStatusTool    = "/usr/bin/smbstatus"
	defaultSMBTestparmTool  = "/usr/bin/testparm"
	defaultSMBConfigRoot    = helper.DefaultSMBRoot
	// NFS 片段是与 SMB 实例树同一 posture 的 root 属主配置面：NAS 独占
	// 片段（/etc/exports.d 由 nfs-utils 逐文件包含），exportfs 装载以 root
	// 执行。两者都只经 helper 受控动作触达（naslo-6om78）。
	defaultNFSExportsPath  = "/etc/exports.d/naslo.exports"
	defaultNFSExportfsTool = "/usr/sbin/exportfs"

	defaultRcServiceTool = "/sbin/rc-service"
	defaultRcUpdateTool  = "/sbin/rc-update"
	defaultRcStatusTool  = "/bin/rc-status"
	defaultSvTool        = "/usr/bin/sv"
	defaultLnTool        = "/usr/bin/ln"
	defaultRmTool        = "/usr/bin/rm"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "nas-helper:", err)
		os.Exit(1)
	}
}

// uidList / pathList 是可重复 flag 的收集器（显式点名，而非逗号合并）。
type listFlag struct {
	items    *[]string
	allowDup bool
}

func (l listFlag) String() string {
	if l.items == nil {
		return ""
	}
	return fmt.Sprint(*l.items)
}

func (l listFlag) Set(v string) error {
	if v == "" {
		return errors.New("empty list entry")
	}
	if !l.allowDup {
		for _, have := range *l.items {
			if have == v {
				return fmt.Errorf("duplicate entry %q", v)
			}
		}
	}
	*l.items = append(*l.items, v)
	return nil
}

func run(args []string) error {
	fs := flag.NewFlagSet("nas-helper", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socketPath := fs.String("socket", defaultSocketPath, "本机 unix socket 路径（AF_UNIX 108 字节内）")
	var allowUIDs []string
	fs.Var(listFlag{items: &allowUIDs}, "allow-uid", "授权调用方 uid；可重复给出（必填，无缺省——uid 0 不例外）")
	var writeRoots []string
	fs.Var(listFlag{items: &writeRoots}, "write-root", "受控文件写的受限目录白名单；可重复给出（缺省 = 不注册文件写）")
	var fstabRoots []string
	fs.Var(listFlag{items: &fstabRoots, allowDup: false}, "fstab-root", "fstab 持久化的受限目录白名单（如 /etc）；可重复给出（缺省 = 不注册 fstab 动作）")
	var mountRoots []string
	fs.Var(listFlag{items: &mountRoots, allowDup: false}, "mount-root", "NAS 管理挂载点根白名单（mount.remove 围栏，如 /srv/spaces）；可重复给出（缺省 = 不注册 mount.remove）")
	var nvmetDeviceRoots []string
	fs.Var(listFlag{items: &nvmetDeviceRoots, allowDup: false}, "nvmet-device-root", "nvmet namespace backing 的绝对路径白名单；可重复给出（缺省 = 不注册 nvmet 动作）")
	nvmetcliTool := fs.String("nvmetcli-tool", "/usr/sbin/nvmetcli", "nvmetcli 绝对路径（缺席时 nvmet 动作不注册）")
	nvmetConfigFSRoot := fs.String("nvmet-configfs-root", helper.DefaultNvmetConfigFSRoot, "nvmet configfs 根目录")
	nvmetPersistencePath := fs.String("nvmet-config-path", helper.DefaultNvmetConfigPath, "nvmetcli save 持久化快照路径")
	var targetcliDeviceRoots []string
	fs.Var(listFlag{items: &targetcliDeviceRoots, allowDup: false}, "targetcli-device-root", "LIO backstore backing 的绝对路径白名单；可重复给出（缺省 = 不注册 targetcli 动作）")
	targetcliTool := fs.String("targetcli-tool", "/usr/bin/targetcli", "targetcli 绝对路径（缺席时 targetcli 动作不注册）")
	targetcliConfigFSRoot := fs.String("targetcli-configfs-root", helper.DefaultTargetcliConfigFSRoot, "LIO configfs 根目录")
	targetcliPersistencePath := fs.String("targetcli-config-path", helper.DefaultTargetcliConfigPath, "targetcli saveconfig 持久化快照路径")
	targetcliAddress := fs.String("targetcli-address", "0.0.0.0", "iSCSI portal 监听地址（IPv4 字面量）")
	mountTool := fs.String("mount-tool", defaultMountTool, "mount(8) 绝对路径")
	umountTool := fs.String("umount-tool", defaultUmountTool, "umount(8) 绝对路径")
	mkfsExt4Tool := fs.String("mkfs-ext4-tool", defaultMkfsExt4Tool, "mkfs.ext4 绝对路径（缺文件则 disk.format.ext4 不注册）")
	mkfsXfsTool := fs.String("mkfs-xfs-tool", defaultMkfsXfsTool, "mkfs.xfs 绝对路径（缺文件则 disk.format.xfs 不注册）")
	wipefsTool := fs.String("wipefs-tool", defaultWipefsTool, "wipefs(8) 绝对路径（缺文件则 disk.wipe 不注册）")
	blkidTool := fs.String("blkid-tool", defaultBlkidTool, "blkid 绝对路径（格式化/擦除族的写后必观察探针；缺文件则两族不注册）")
	partedTool := fs.String("parted-tool", defaultPartedTool, "parted(8) 绝对路径（disk.partition.* 动作族；缺文件则整族不注册）")
	sfdiskTool := fs.String("sfdisk-tool", defaultSfdiskTool, "sfdisk(8) 绝对路径（分区族的写后必观察探针；缺文件则整族不注册）")
	ipTool := fs.String("ip-tool", defaultIPTool, "iproute2 ip 绝对路径（network.addr/route/link 动作族；缺文件则两族不注册）")
	systemctlTool := fs.String("systemctl-tool", defaultSystemctl, "systemctl 绝对路径（svc.unit.* 动作族的 systemd 词形；init 探测为 systemd 且缺文件则整组不注册）")
	rcServiceTool := fs.String("rc-service-tool", defaultRcServiceTool, "rc-service 绝对路径（svc.unit.* 动作族的 OpenRC 词形 start/stop/restart/reload/status；init 探测为 OpenRC 且缺文件则该组不注册）")
	rcUpdateTool := fs.String("rc-update-tool", defaultRcUpdateTool, "rc-update 绝对路径（svc.unit.enable/disable 的 OpenRC 词形；缺文件则该组不注册）")
	rcStatusTool := fs.String("rc-status-tool", defaultRcStatusTool, "rc-status 绝对路径（svc.unit.list 的 OpenRC 词形；缺文件则该动作不注册）")
	svTool := fs.String("sv-tool", defaultSvTool, "sv 绝对路径（svc.unit.* 动作族的 runit 词形 start/stop/restart/status；init 探测为 runit 且缺文件则该组不注册）")
	lnTool := fs.String("ln-tool", defaultLnTool, "ln 绝对路径（svc.unit.enable 的 runit 词形=软链入服务目录；缺文件则该组不注册）")
	rmTool := fs.String("rm-tool", defaultRmTool, "rm 绝对路径（svc.unit.disable 的 runit 词形=软链出服务目录；缺文件则该组不注册）")
	runitServiceDir := fs.String("runit-service-dir", helper.DefaultRunitServiceDir, "runit 运行服务目录（enable 目标/disable 对象的固定根）")
	runitSourceDir := fs.String("runit-source-dir", helper.DefaultRunitSourceDir, "runit 服务定义根（enable 的软链源固定根）")
	journalctlTool := fs.String("journalctl-tool", defaultJournalctl, "journalctl 绝对路径（journal.read 动作族；缺文件则整族不注册）")
	nftTool := fs.String("nft-tool", defaultNftTool, "nft 绝对路径（network.fw 动作族；缺文件则整族不注册）")
	networkctlTool := fs.String("networkctl-tool", defaultNetworkctl, "networkctl 绝对路径（network.networkctl.reload 动作族；缺文件则整族不注册）")
	smartctlTool := fs.String("smartctl-tool", defaultSmartctlTool, "smartctl 绝对路径（smart.* 动作族：健康/属性读、自检日志、自检启动；缺文件则整族不注册）")
	smbUseraddTool := fs.String("smb-useradd-tool", defaultSMBUseraddTool, "useradd 绝对路径（smb.unix.user.add；缺文件则动作不注册）")
	smbGroupaddTool := fs.String("smb-groupadd-tool", defaultSMBGroupaddTool, "groupadd 绝对路径（smb.unix.group.add；缺文件则动作不注册）")
	smbpasswdTool := fs.String("smb-passwd-tool", defaultSMBSmbpasswdTool, "smbpasswd 绝对路径（SMB passdb 动作；缺文件则动作不注册）")
	smbPdbeditTool := fs.String("smb-pdbedit-tool", defaultSMBPdbeditTool, "pdbedit 绝对路径（smb.passwd.list 观察动作；缺文件则动作不注册）")
	smbcontrolTool := fs.String("smbcontrol-tool", defaultSMBControlTool, "smbcontrol 绝对路径（smb.reload/smb.close-share 消息总线动作；缺文件则动作不注册）")
	smbstatusTool := fs.String("smbstatus-tool", defaultSMBStatusTool, "smbstatus 绝对路径（smb.status 只读会话枚举；缺文件则动作不注册）")
	smbTestparmTool := fs.String("smb-testparm-tool", defaultSMBTestparmTool, "testparm 绝对路径（smb.testparm 配置可解析 root 交付腿；缺文件则动作不注册）")
	smbConfigRoot := fs.String("smb-config-root", defaultSMBConfigRoot, "受限 SMB 实例树根（root 属主）；SMB passdb/实例动作只接受根内的受管配置")
	nfsExportsPath := fs.String("nfs-exports-path", defaultNFSExportsPath, "NAS 独占 exports 片段路径（root 消费；nfs.exports.write/reload 的钉死落点；空 = 整族不注册）")
	nfsExportfsTool := fs.String("nfs-exportfs-tool", defaultNFSExportfsTool, "exportfs 绝对路径（nfs.exportfs.reload；缺文件则装载动作不注册）")
	sharingAuthKey := fs.String("sharing-auth-key", helper.DefaultSharingAuthorityPubKey, "Core 签发的路径授权公钥信任锚（naslo-hdexl；NFS/SMB 落盘动作的验签锚，文件缺/失格 = 每次写 typed 拒绝；空串 = 无锚，同样拒绝）")
	systemdRunTool := fs.String("systemd-run-tool", "/usr/bin/systemd-run", "systemd-run 绝对路径（network.rollback 定时回退动作族；缺文件则整族不注册）")
	rollbackRoot := fs.String("rollback-root", helper.DefaultRollbackRoot, "网络限时回退产物目录（network.rollback 动作族；空 = 整族不注册；install.sh 安装时创建，部署缺席时由 file.write 受控创建）")
	fs.Usage = func() { usage(os.Stderr, fs) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("未知参数 %q", fs.Arg(0))
	}
	uids, err := parseUIDs(allowUIDs)
	if err != nil {
		return err
	}
	// 监听表观察缝（naslo-yxcjw）：nvmet/targetcli 端口占用判定的 /proc/net
	// 解析单源在 platform/hw，经本缝注入——helper 不 import hw（hw 自持
	// os/exec，传递 exec 边界）。
	helper.SetTCPListenerObserver(newTCPListenerObserver())

	registry := helper.NewRegistry()
	// 签名路径授权围栏的验签面（naslo-hdexl）：信任锚是部署钉定的公钥文件
	// （缺省钉在 Core 数据目录内——0700 naslo 属主目录，被攻破的 Manager 换
	// 不了公钥）。缺锚不是启动失败（Core 可能晚于 helper 首装铸钥），是每
	// 次 NFS/SMB 落盘动作的 typed 拒绝（fail-closed，诚实缺席）。
	sharingAuthority := helper.NewSharingAuthority(*sharingAuthKey)
	if _, err := registry.RegisterMountFamily(helper.MountTools{
		MountTool:    *mountTool,
		UmountTool:   *umountTool,
		ManagedRoots: mountRoots,
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterFormatFamily(helper.FormatTools{
		ProbeTool: *blkidTool,
		MkfsTools: map[string]string{
			"ext4": *mkfsExt4Tool,
			"xfs":  *mkfsXfsTool,
		},
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterWipeFamily(helper.WipeTools{
		ProbeTool: *blkidTool,
		WipeTool:  *wipefsTool,
	}); err != nil {
		return err
	}
	// 分区表动作族（naslo-n15i）：GPT/MBR 建表、单分区方案与删分区经
	// parted 受控词形执行，sfdisk -d 承担写后必观察读回；工具缺席整族
	// 不注册（诚实缺席；域面据此签字，不伪装分区能力在位）。
	if _, err := registry.RegisterPartitionFamily(helper.PartitionTools{
		ProbeTool:  *sfdiskTool,
		PartedTool: *partedTool,
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterNetworkFamily(helper.NetworkTools{
		IPTool: *ipTool,
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterLinkFamily(helper.NetworkTools{
		IPTool:         *ipTool,
		NftTool:        *nftTool,
		NetworkctlTool: *networkctlTool,
	}); err != nil {
		return err
	}
	// 防火墙写族与 networkctl reload(naslo-dz8.1):工具缺席各自整族不注册
	// (诚实缺席;两族共用 NetworkTools 的对应字段)。
	if _, err := registry.RegisterFirewallFamily(helper.NetworkTools{
		NftTool: *nftTool,
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterNetworkctlFamily(helper.NetworkTools{
		NetworkctlTool: *networkctlTool,
	}); err != nil {
		return err
	}
	// 限时回退动作族(naslo-dz8.2,§10):systemd-run transient timer 承载
	// 回退执行,独立于 nasd 与 helper 存活;systemctl 服务查询/撤销。工具
	// 缺席或未点名根 → 整族不注册(诚实缺席;远程风险变更在领域侧因此
	// 被拒绝——无回退,不变更)。
	if _, err := registry.RegisterRollbackFamily(helper.RollbackTools{
		SystemctlTool:  *systemctlTool,
		SystemdRunTool: *systemdRunTool,
		Root:           *rollbackRoot,
	}); err != nil {
		return err
	}
	// 服务生命周期动作族（naslo-50r）：init 探测在族内分派——systemd
	// systemctl / OpenRC rc-service+rc-update+rc-status / runit
	// sv+ln+rm（enable/disable=软链进出固定服务目录）。探测不出 init 或
	// 对应工具缺席 = 整族/该词组不注册（诚实缺席；Types() 即边界陈述）。
	if _, err := registry.RegisterServiceFamily(helper.ServiceTools{
		SystemctlTool:   *systemctlTool,
		RcServiceTool:   *rcServiceTool,
		RcUpdateTool:    *rcUpdateTool,
		RcStatusTool:    *rcStatusTool,
		SvTool:          *svTool,
		LnTool:          *lnTool,
		RmTool:          *rmTool,
		RunitServiceDir: *runitServiceDir,
		RunitSourceDir:  *runitSourceDir,
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterJournalFamily(helper.JournalTools{
		JournalctlTool: *journalctlTool,
	}); err != nil {
		return err
	}
	// SMART 观测/自检动作族（naslo-9qzj，§12）：smartctl 的设备调用面
	// 要特权（非 root nasd 恒 open denied），健康读/自检日志/自检启动经
	// helper 以 root 执行；工具缺席整族不注册（诚实缺席）。
	if _, err := registry.RegisterSmartFamily(helper.SmartTools{
		SmartctlTool: *smartctlTool,
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterSMBAccountFamily(*smbConfigRoot, helper.SMBAccountTools{
		UseraddTool: *smbUseraddTool, GroupaddTool: *smbGroupaddTool, SmbpasswdTool: *smbpasswdTool, PdbeditTool: *smbPdbeditTool,
	}); err != nil {
		return err
	}
	// SMB 实例面动作族（naslo-b26o/x3ko 部署拓扑裁决）：smbd 生命周期与
	// 六目录迁出 Manager 写面后，Manager 对 root 属主实例树的唯一受控通
	// 道——建树/观察、配置写/备份（内容词表门）、reload/close-share 消息
	// 总线效果、smbstatus 只读证明。工具缺席的动词各自不注册（诚实缺
	// 席）；生命周期启停不在此族（svc.unit.* 归宿主服务管理域）。
	if _, err := registry.RegisterSMBInstanceFamily(*smbConfigRoot, helper.SMBInstanceTools{
		SmbcontrolTool: *smbcontrolTool, SmbstatusTool: *smbstatusTool, TestparmTool: *smbTestparmTool,
		Authority: sharingAuthority,
	}); err != nil {
		return err
	}
	// NFS 共享面的受控通道（naslo-6om78）：片段内容门 + fd 锚定原子写 +
	// 钉死 argv 的 exportfs 装载。生产两进程形态下 Manager 非特权，
	// /etc/exports.d 与 exportfs -ra 属 root——本族是它唯一的受控通道；
	// 片段路径空 = 整族不注册（诚实缺席）。
	if _, err := registry.RegisterNFSExportsFamily(helper.NFSExportsTools{
		FragmentPath: *nfsExportsPath,
		ExportfsTool: *nfsExportfsTool,
		Authority:    sharingAuthority,
	}); err != nil {
		return err
	}
	// 聚合创建链受控执行通道（naslo-tr4p，§12）：mdadm/btrfs/lvm/mergerfs/zfs
	// 命令类以 root 身份的结局交付型动作。类规格（绝对路径工具/argv 白名单/
	// 预算/读写性）从 executil 编译期注册表取用——providers 各包 init()
	// 按本机工具事实登记的同一批类，nasd 执行端与本通道零词形漂移；
	// 工具缺席的类根本不登记，对应动作不注册（诚实缺席）。类清单只开
	// 冗余创建链实际呼叫的命令（纪律 10：无消费者的面不开）；mergerfs 的
	// 创建链单类（聚合挂载，naslo-bene——分支表 argv 词形，FUSE 特权身份
	// 在此以 root 落地）；zfs 的创建链五类（建池+GUID 读回+建数据集+属性
	// 读回+数据集挂载，naslo-bene 放行——建池 argv 携带成员 by-id 引用，
	// 通道的成员证据门逐成员核验；数据集类 argv 无设备引用，空证据集与
	// 门形状自洽）。
	// zfs 数据集创建/挂载两类的挂载点围栏（naslo-mwf8q）：mountvocab 的
	// 盲挂禁令（词表={zfs}）对 agg 通道同样成立——数据集 create 的
	// `-o mountpoint=` 值与盲挂类的实际挂载点（spawn 前经 zfs.get.read
	// 只读读回）都必须钉在管理挂载根内。被攻破的调用方可经
	// create(mountpoint=/etc)→mount 或 import 外来池→mount 两条链把攻击
	// 者可控数据集以 root 盲挂到任意绝对路径（池根已被 poolCreateArgvPolicy
	// 钉 -O mountpoint=none，import -N 不自动挂载，两类是仅剩的 zfs 落点
	// 通道）。根缺席（部署未点名 -mount-root）= 两类不进通道（与 mergerfs
	// 挂载类同姿态：无围栏的挂载面不开放）。
	datasetFence := (*helper.AggDatasetFence)(nil)
	if len(mountRoots) > 0 {
		datasetFence = &helper.AggDatasetFence{
			CreateClass: zfs.ClassDatasetCreate,
			MountClass:  zfs.ClassDatasetMount,
			ProbeClass:  zfs.ClassDatasetGet,
			Roots:       mountRoots,
		}
	}
	// 类规格逐字段拷贝（naslo-yxcjw）：helper 包不 import executil（archtest
	// 规则 f 的传递升级），组合根把 Lookup 产物 Bin/argv 策略/预算/读写性
	// 逐字段装进 helper.AggClass——规格单源不变，执行面只在注入的 Runner
	// 一处。类清单只开冗余创建/销毁/boot 对账链实际呼叫的命令（纪律 10：
	// 无消费者的面不开），工具缺席的类不拷贝（对应动作不注册，诚实缺席）。
	aggSpecs := assembleAggClasses(executil.Lookup, datasetFence)
	// zpool destroy 的内容身份前门（naslo-hqxve）：destroy 类的 payload 必
	// 须携带域面确认的池 GUID，helper 在 spawn 前经 zpool.get.read 只读探
	// 针精确比对——不符/缺席 typed 拒绝零 spawn（disk.wipe 的写前 FSUUID
	// 匹配门同担保强度；整池销毁比 wipe 更不可逆，argv 只携池名不携设备
	// 引用，内容身份半边不得缺位）。探针类缺席而 destroy 类在场 = boot
	// 拒绝（半工具态）；zfs 不在时两类都缺席，围栏惰性。
	poolDestroyFence := &helper.AggPoolDestroyFence{
		DestroyClass: zfs.ClassPoolDestroy,
		ProbeClass:   zfs.ClassPoolGet,
	}
	// mergerfs 聚合挂载类的目标围栏（naslo-z24k）：挂载点围栏与
	// mount.remove 共用 -mount-root 同一部署事实（单一来源）；根表空
	// （部署未点名管理挂载根）= 该类不进 agg 通道（族内诚实缺席，其余
	// 类不受影响）——无围栏的 FUSE 挂载面不开放。
	// Runner 注入（naslo-yxcjw）：数据集盲挂围栏与池销毁前门的只读探针
	// 腿经组合根注入的生产 Runner 执行——helper 包不再 import executil，
	// root 进程只有这一条 spawn 面（对外部工具的唯一执行机制）。
	if _, err := registry.RegisterAggFamily(helper.AggTools{
		Runner:           execRunner{},
		Classes:          aggSpecs,
		MountRoots:       map[string][]string{mergerfs.ClassMount: mountRoots},
		DatasetFence:     datasetFence,
		PoolDestroyFence: poolDestroyFence,
	}); err != nil {
		return err
	}
	if _, err := registry.RegisterFileWriteFamily(writeRoots); err != nil {
		return err
	}
	// fstab 条目 mountPoint 围栏与 mount.add/mount.remove 共用 -mount-root
	// 同一部署事实(单一来源):fstab 条目是开机 root 挂载的持久化身,开机
	// 挂载无防遮蔽语义,可持久化挂载点收窄到管理挂载树内(2026-11-03 审查
	// 轮收口,与 agg/mount 族同一 posture)。根表空(部署未点名管理挂载根)
	// = fstab 族整体不注册(无围栏不开放,与 write-root/fstab-root 缺席
	// 同一词形)。
	if _, err := registry.RegisterFstabFamily(fstabRoots, mountRoots); err != nil {
		return err
	}
	// nvmet configfs 是易失管理面；只有部署明确给出 namespace backing
	// 路径白名单时才开放动作。每次写入还要求固定 nvmetcli 快照并读回。
	if len(nvmetDeviceRoots) != 0 {
		if _, err := registry.RegisterNvmetFamily(helper.NvmetTools{
			ConfigFSRoot:    *nvmetConfigFSRoot,
			DeviceRoots:     nvmetDeviceRoots,
			NvmetcliTool:    *nvmetcliTool,
			PersistencePath: *nvmetPersistencePath,
		}); err != nil {
			return err
		}
	}
	// LIO configfs（naslo-ndrn）与 nvmet 同一姿态：只有部署显式点名 backing
	// 路径白名单才开放动作；每次 kernel 变更后以固定 targetcli saveconfig
	// 快照并读回（configfs 易失，重启存活靠 rtslib-fb-targetctl.service）。
	if len(targetcliDeviceRoots) != 0 {
		if _, err := registry.RegisterTargetcliFamily(helper.TargetcliTools{
			ConfigFSRoot:    *targetcliConfigFSRoot,
			DeviceRoots:     targetcliDeviceRoots,
			TargetcliTool:   *targetcliTool,
			PersistencePath: *targetcliPersistencePath,
			Address:         *targetcliAddress,
		}); err != nil {
			return err
		}
	}

	srv, err := helper.Serve(helper.ServerConfig{
		SocketPath: *socketPath,
		AllowUIDs:  uids,
		Registry:   registry,
		Runner:     execRunner{},
		// 逐动作审计（naslo-ykml）：每个请求帧一行（action 名 + 对端 uid +
		// 封闭词表 decision/code/reason token,不含 payload）。落点 = 本进程
		// 既有日志设施（stdlib log → stderr → journald）：journald 归 root、
		// 由其轮转与封存——防篡改与轮转引用既有设施,helper 进程内不重复造
		// 第二落盘面;nasd/DB 被清后审计行独立于被约束方存活。
		Audit: func(line string) { log.Printf("%s", line) },
	})
	if err != nil {
		return err
	}
	defer srv.Close()
	log.Printf("nas-helper %s: listening on %s; allow-uid=%v; actions=%v (missing tools drop their actions)",
		version, srv.SocketPath(), uids, registry.Types())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	log.Println("nas-helper: 收到退出信号，退出")
	return nil
}

// parseUIDs 把 allow-uid 项解析为 uid 列表；空表与非法项都拒绝启动
// （部署姿态必须显式点名授权调用方）。
func parseUIDs(items []string) ([]int, error) {
	if len(items) == 0 {
		return nil, errs.E(helper.CodeHelperConfigInvalid,
			"--allow-uid is required: the deployment must name its authorized caller(s); uid 0 is refused like any other unlisted uid")
	}
	uids := make([]int, 0, len(items))
	for _, item := range items {
		uid, err := strconv.Atoi(item)
		if err != nil || uid < 0 {
			return nil, fmt.Errorf("--allow-uid %q is not a non-negative uid", item)
		}
		uids = append(uids, uid)
	}
	return uids, nil
}

func usage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintf(w, `nas-helper %s — naslo 特权执行器

用法:
  nas-helper [flags]

flags:
`, version)
	fs.PrintDefaults()
}
