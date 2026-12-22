package helper

// storage.agg.<class> 动作族（naslo-tr4p）：聚合创建链的特权受控执行
// 通道。生产装配事实（naslo-n1fi VM 实证）：mdadm/btrfs/lvm 命令类若在
// nasd 进程内直跑，运行身份（uid 999 naslo，无 disk 组）对成员盘
// brw-rw---- root:disk 的 open 即 EACCES——mkfs.btrfs 把它伪因归到盘面
// （「probe of … failed, cannot detect existing filesystem」）。本族把
// 「以 root 身份跑指定命令类的 argv」做成受控动作，与既有动作族同纪律：
// typed payload、pre-spawn 全门、绝对路径工具、argv 白名单；差别只在结
// 局渲染——本族是结局交付型（deliverOutcome）：观察到的退出码原样交付，
// 三态折叠归调用方的 provider 效应面（非零退出=后端对占用/约束的确定性
// 拒绝、读回认账、UNCERTAIN 的结算逻辑都是 providers 各包已钉死的纪律，
// 本包不建第二套结算面）。
//
// 类规格单源（同源纪律）：动作不携带自己的词形/预算/工具副本——cmd/
// nas-helper 组装层从 executil 编译期注册表取 providers 各包 init() 登记
// 的同一批 Class（Bin/Args/Timeout/CancelSafe），本族只按规格绑定动作。
// argv 白名单因此与 nasd 执行端是同一个函数对象：providers 词形演进时两
// 侧零漂移，「零强制旗标红线」（mkfs -f、wipefs -f、mdadm --run 之外无
// 覆盖动词）由单一注册点担保。类缺席（工具不在）= 该动作不注册，调用得
// 到 typed unknown-action 拒绝（诚实缺席，纪律 7）。
//
// 成员盘二次核验门（仅效应类，CancelSafe=false）：payload 携带调用方核
// 验过的受控盘证据（device + major:minor + sizeBytes + serial），helper
// 按 format/wipe 两族同一道门（gateBlockTarget）逐成员独立复核：设备存
// 在且是块设备、rdev/容量/serial 一致、目标闭包不在 mountinfo/proc swaps
// 上。payload 证据集必须与 argv 中的稳定设备引用（/dev/disk/by-id|by-path
// 词形，providers 各类白名单已钉）一一对应——多报少报都是
// AGG_MEMBER_EVIDENCE_MISMATCH。只读类（CancelSafe=true）不得携带成员证
// 据：读回腿没有破坏半径，证据面只在破坏性动词上前置。
//
// 成员设备词三腿单源（naslo-ff01）：payload/argv 的 by-id/by-path 引用
// 是调用方可控字符串，只作定位输入——成员门跟随解析到真节点核 rdev；
// spawn argv 里的成员设备词一律按成员证据的 major:minor 由
// canonicalDevice 从 sysfs uevent 派生内核规范名重渲染（白名单门仍按
// payload 原词形校验，契约面不变），窗口内把 by-id symlink 换靶系统盘
// 改变不了效应落点。成员内核命名读不出 = STATE_UNREADABLE typed 拒绝，
// 零 spawn（fail-closed）。
//
// 挂载点围栏（naslo-z24k；naslo-bnhsa 补全）：argv 尾参是挂载点的类
// （mergerfs 聚合挂载）在注册期按 AggTools.MountRoots 钉管理挂载根——尾参
// 必须严格位于根内，且过 probeMountTarget 防遮蔽全矩阵（叶子符号链接/非
// 目录/既有挂载点/占位内容一律零 spawn 拒绝，mount.add 同一探针）。词法
// 前缀门挡不住服务用户可写挂载根内预置的符号链接——mount(2) 解析挂载点
// 时跟随符号链接（naslo-bnhsa 红测：无竞速一次呼叫即可击穿）。围栏与
// mount.remove 共用部署的管理挂载根事实，缺根 = 该类不注册（诚实缺席
// ——无围栏的挂载面根本不开放）。
//
// 三态语义：门拒绝/证据失配 = typed HELPER_GATE_REFUSED（零效应）；
// spawn 失败 = INVOCATION_FAILED/SPAWN_FAILED（子进程从未存在）；收割
// 不出终态 = INVOCATION_UNCERTAIN；效应类死于信号/超时 =
// INVOCATION_UNCERTAIN（副作用范围不可证，先观察，绝不盲重试）；只读类
// 死亡 = INVOCATION_FAILED。观察到的任意退出码 = 结果（AggResult）。

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ActionAggPrefix 是聚合通道动作名前缀（wire-stable）：动作 =
// storage.agg.<class>，一个动作绑定一个 executil 命令类（同一绝对路径工
// 具、同一 argv 白名单、同一预算）。
const ActionAggPrefix = "storage.agg."

// 本族拒绝的 reason token（Details["reason"]，封闭词表；gateBlockTarget
// 的 TARGET_* / STATE_UNREADABLE 词表照用不误）。
const (
	// ReasonAggClassMismatch:payload class 与动作登记的命令类不符（第二
	// 道防线：动作名与 payload 各自钉一次，FormatPayload.FSType 同规）。
	ReasonAggClassMismatch = "AGG_CLASS_MISMATCH"
	// ReasonAggMemberEvidenceMismatch:payload 证据集与 argv 稳定设备引用
	// 集不一一对应（多报/少报/词形不符）——证据面与执行面不是同一个世界。
	ReasonAggMemberEvidenceMismatch = "AGG_MEMBER_EVIDENCE_MISMATCH"
	// ReasonArgvRejected 是类白名单拒绝的 reason token（与 executil 的
	// EXEC_ARGV_REJECTED 同义的 helper 侧词形；Details 携带策略原文）。
	ReasonArgvRejected = "AGG_ARGV_REJECTED"
	// ReasonAggDiedBeforeExit 是只读类死于信号/超时击杀的拒绝 token（效应
	// 类的同结局折 INVOCATION_UNCERTAIN——见 deliverOutcome）。死亡不是
	// 工具的回答，也不与 SPAWN_FAILED（子进程从未存在）同词。
	ReasonAggDiedBeforeExit = "AGG_DIED_BEFORE_EXIT"
	// ReasonAggPoolGUIDRequired:destroy 类 payload 未携带期望池 GUID（或
	// 词形不符）——没有内容身份锚的整池销毁是盲销毁（wipe 族 fsUuid 必需
	// 同判，actions_wipe.go）。
	ReasonAggPoolGUIDRequired = "AGG_POOL_GUID_REQUIRED"
	// ReasonAggPoolGUIDMismatch:探针读回的在场池 GUID 与 payload 期望不符
	// ——名字背后的池不是调用方确认过的那个身份（名同非同一）。
	ReasonAggPoolGUIDMismatch = "AGG_POOL_GUID_MISMATCH"
)

// aggArgvBudget 是 argv 形状的进程级上界（词形门先于类白名单运行；类白
// 名单随后按各自形状精判）。参数个数与单参数长度都远超产品词形的上界，
// 只封畸形输入的形状。
const (
	aggMaxArgc      = 64
	aggMaxArgLength = 4096
)

// AggMember 是一个成员盘的受控盘证据（facts 传递：helper 不 import 领域，
// 二次核验锚定在与 FormatPayload/WipePayload 同一组事实上）。
type AggMember struct {
	// Device 是目标的稳定设备引用（/dev/disk/by-id|by-path/...；gate 按
	// 符号链接跟随解析到真实节点核身份，悬空引用 fail-closed）。仅作定
	// 位输入（naslo-ff01）：身份锚是 major:minor，spawn argv 的成员设备
	// 词由 canonicalDevice 从同一 (major:minor) 派生的内核规范名重渲染，
	// 调用方词形永不进 exec argv。
	Device string `json:"device"`
	// MajorMinor 是 boot 期内核身份("8:0")——helper 按 st_rdev 独立复核。
	MajorMinor string `json:"majorMinor"`
	// SizeBytes 是观察容量(字节;sysfs size 512B 扇区数×512 独立复核)。
	SizeBytes int64 `json:"sizeBytes"`
	// Serial 是观察身份字段(可空;两侧都记录时才参与比对)。
	Serial string `json:"serial,omitempty"`
}

// AggPayload 是 storage.agg.<class> 的 typed payload。
type AggPayload struct {
	// Class 必须与动作登记的命令类一致（第二道防线）。
	Class string `json:"class"`
	// Argv 是命令类的完整参数向量（不含 argv[0]；工具由动作绑定的绝对
	// 路径给出，wire 上永不携带）。按类规格的 argv 白名单 pre-spawn 校验。
	Argv []string `json:"argv"`
	// Members 是效应类的成员盘证据集（只读类必须为空）。
	Members []AggMember `json:"members,omitempty"`
	// PoolGUID 是池销毁类的内容身份确认半边（naslo-hqxve）：调用方域面
	// 预检时读回并确认的池 GUID——helper 在 spawn destroy 前经只读探针
	// （已在通道的 zpool.get.read 类）读回在场池的 GUID 精确比对，不符/
	// 缺席 typed 拒绝零 spawn（disk.wipe 的写前 FSUUID 匹配门同担保强度
	// ——整池销毁比 wipe 更不可逆，内容身份前门不得缺位）。字段只属于
	// 围栏登记的 destroy 类（AggTools.PoolDestroyFence）；其他类携带即拒
	// 绝（确认半边不得溢出到无关类）。
	PoolGUID string `json:"poolGuid,omitempty"`
}

// AggResult 是结局交付型动作的结果：一次观察到的进程结局（任意退出码）
// 与有界双捕获。截断按捕获契约标记——截断的输出吃不下承诺的形状时，调
// 用方的解析面按观察失败处理（typed，不猜）。
type AggResult struct {
	ExitCode        int    `json:"exitCode"`
	Stdout          string `json:"stdout"`
	Stderr          string `json:"stderr"`
	StdoutTruncated bool   `json:"stdoutTruncated"`
	StderrTruncated bool   `json:"stderrTruncated"`
}

// AggActionName 渲染一个命令类的动作名（wire-stable 拼写唯一来源）。
func AggActionName(class string) string { return ActionAggPrefix + class }

// AggClass 是聚合通道绑定的命令类规格——executil.Class 的 helper 侧镜像
// （naslo-yxcjw）：本包不得 import executil（archtest 规则 f 的传递升级：
// executil 自持 os/exec，helper 的依赖闭包携带它即重新开出 root 进程内的
// 第二执行面）。字段语义与 executil.Class 逐一同名单源；组合根在装配期从
// executil.Lookup 产物逐字段拷贝构造——providers 各包 init() 登记的同一批
// 类，词形/预算/工具/读写性与 nasd 执行端零漂移。
type AggClass struct {
	// Name 是命令类名（动作名 = ActionAggPrefix + Name）。
	Name string
	// Bin 是绝对路径工具（组合根来自注册表登记值；注册期再经 resolveTool
	// 复核）。
	Bin string
	// Args 是 argv 白名单——与 nasd 执行端同一个策略函数对象（类规格单
	// 源），词形漂移在两侧同时生效。
	Args func([]string) error
	// Timeout 是类预算（注册期校验正值）。
	Timeout time.Duration
	// CancelSafe 是读写性：true = 只读类（死亡折 INVOCATION_FAILED）；
	// false = 效应类（死亡折 INVOCATION_UNCERTAIN）。
	CancelSafe bool
}

// AggTools 携带聚合通道的注册期装配（naslo-z24k）：类清单来自 executil
// 编译期注册表（组装层 Lookup 过滤后的同一批规格）；MountRoots 按类名
// 钉「argv 尾参 = 挂载点」的类别的管理挂载根白名单（与 mount.remove 的
// -mount-root 同一部署事实，cmd/nas-helper 组合根单点注入）。
type AggTools struct {
	// Classes 是待绑定的命令类（组合根从 executil.Lookup 产物逐字段拷贝）。
	Classes []AggClass
	// Runner 是进程 spawn 缝（naslo-yxcjw）：数据集盲挂围栏的属性读回腿
	// （aggDatasetMountpointProbe）经它执行——本包不存在直接或间接的
	// executil 执行面。必填（nil = 注册期配置错误，boot 拒绝）。
	Runner Runner
	// MountRoots：在表中的类，其动作加挂载点围栏门——argv 尾参必须严格
	// 位于至少一根内且非既有挂载点（gateAggMountpoint）；根表为空 = 该
	// 动作不注册（诚实缺席，与 mount.remove 缺 ManagedRoots 同姿态——
	// 无围栏的 FUSE 挂载面不开放）。不在表中的类（btrfs/mdadm/lvm）没有
	// 挂载点事实，不加该门（gate 是类可选的，不强迫块设备类过挂载门）。
	MountRoots map[string][]string
	// DatasetFence 是 zfs 数据集创建/挂载两类的挂载点围栏（naslo-mwf8q，
	// 可为 nil = 两类不进通道，由组合根按部署事实决定——见 CreateClass
	// 注释）。mountvocab 的盲挂禁令（词表={zfs}）对 agg 通道同样成立：
	// 数据集 create 的 `-o mountpoint=` 值与盲挂类的实际挂载点（属性读回）
	// 都必须钉在管理挂载根内，否则被攻破的调用方经
	// create(mountpoint=/etc)→mount 或 import 外来池→mount 两条链把
	// 攻击者可控数据集以 root 盲挂到任意绝对路径。
	DatasetFence *AggDatasetFence
	// PoolDestroyFence 是 zpool destroy 类的内容身份前门（naslo-hqxve，
	// 可为 nil = 该类不加门；生产组合根恒注入——带 destroy 类的装配不带
	// 前门是被禁止的形状）。探针类缺席而 destroy 类在场 = boot 拒绝（半
	// 工具态，数据集围栏同判）；zfs 不在时两类都缺席，围栏惰性，部署照常。
	PoolDestroyFence *AggPoolDestroyFence
}

// AggPoolDestroyFence 描述 zpool destroy 类的内容身份前门接线（naslo-
// hqxve；类名由组合根注入，本包不 import providers——词形/预算单源纪律
// 不变）。destroy 是比 wipe 更不可逆的整池效应且 argv 只携池名（无设备
// 引用，成员证据门空转）——payload 的 PoolGUID 补上内容身份半边，helper
// spawn 前经只读探针精确比对：被攻破的调用方直呼 helper 时，「销毁任意
// 在场池」被收窄为「销毁调用方确认过且在场身份吻合的那个池」。
type AggPoolDestroyFence struct {
	// DestroyClass 是池销毁效应类（zpool.destroy.pool）。
	DestroyClass string
	// ProbeClass 是池身份只读读回类（zpool.get.read；argv 形状
	// [get -H -p -o value guid <pool>] 由该类白名单自校验——guid 在池属性
	// 读回词表内）。
	ProbeClass string
}

// AggDatasetFence 描述 zfs 数据集两类的围栏接线（类名由组合根注入，
// 本包不 import providers——词形/预算单源纪律不变）。
type AggDatasetFence struct {
	// CreateClass 是 argv 携带 `-o mountpoint=<v>` 的数据集创建类
	// （zfs.create.dataset）。围栏：v == "none" 放行，否则必须严格位于
	// Roots 内（创建期无挂载效应，canmount=noauto，只钉属性落点）。
	CreateClass string
	// MountClass 是盲挂类（argv == ["mount", <ds>]，zfs.mount.dataset）：
	// 挂载落点由数据集 mountpoint 属性决定，不在 argv 里——围栏在 spawn
	// 前经 ProbeClass 只读读回属性值，核在 Roots 内且过 probeMountTarget
	// 防遮蔽全矩阵（符号链接/非目录/既有挂载点/占位内容）。读不回 =
	// typed 拒绝零 spawn（看不见的落点是绝不允许的落点）。
	MountClass string
	// ProbeClass 是属性读回使用的只读命令类（zfs.get.read；argv 形状
	// [get -H -p -o value mountpoint <ds>] 由该类白名单自校验）。
	ProbeClass string
	// Roots 是管理挂载根（与 MountRoots 同一部署事实，-mount-root）。
	Roots []string
}

// aggProbeSingleValue 是探针腿的执行核心（naslo-yxcjw）：经注入的 Runner
// 缝跑一次只读类呼叫（root 身份、argv 过类白名单、类预算内、stdout 捕获
// ——与 spawnEffect 同一 Runner 纪律），本包不经 executil 执行任何命令。
// 探针类的规格（Bin/Args/Timeout）在注册期从命令类清单解析；类缺席或半
// 工具态由注册侧裁决（probe 类缺席而围栏类在场 = boot 拒绝）。要求恰一行
// 单值读回（-H 无头 -p 可解析形态），空值/多段读回不是证据。
func aggProbeSingleValue(ctx context.Context, runner Runner, spec AggClass, argv []string, what string) (string, error) {
	if err := spec.Args(argv); err != nil {
		return "", fmt.Errorf("probe argv rejected by the class whitelist: %w", err)
	}
	inv, err := runner.Run(ctx, SpawnPlan{
		Tool:          spec.Bin,
		Args:          argv,
		Env:           SpawnEnv,
		Timeout:       spec.Timeout,
		CaptureStdout: true,
	})
	if err != nil {
		return "", err
	}
	if inv.Uncertain || inv.Signaled || inv.Killed || inv.ExitCode != 0 {
		return "", fmt.Errorf("probe class %s did not report a usable exit (exit=%d signaled=%v killed=%v uncertain=%v): %s",
			spec.Name, inv.ExitCode, inv.Signaled, inv.Killed, inv.Uncertain, strings.TrimSpace(inv.StderrTail))
	}
	v := strings.TrimSpace(inv.StdoutTail)
	if v == "" || strings.ContainsAny(v, "\n\t") {
		return "", fmt.Errorf("%s is not one -H value line: %q", what, truncateSMBConfigLine(v))
	}
	return v, nil
}

// aggDatasetProbe 构造盲挂围栏的属性读回腿（naslo-yxcjw）：argv 词形
// [get -H -p -o value mountpoint <ds>]（zfs.get.read 类白名单自校验）。
func aggDatasetProbe(runner Runner, spec AggClass) func(ctx context.Context, ds string) (string, error) {
	return func(ctx context.Context, ds string) (string, error) {
		argv := []string{"get", "-H", "-p", "-o", "value", "mountpoint", ds}
		return aggProbeSingleValue(ctx, runner, spec, argv, "mountpoint readback")
	}
}

// aggPoolGUIDProbe 构造池身份读回腿（naslo-hqxve）：argv 词形
// [get -H -p -o value guid <pool>]（zpool.get.read 类白名单自校验——guid
// 在池属性读回词表内，-p 形态回十进制数字串）。
func aggPoolGUIDProbe(runner Runner, spec AggClass) func(ctx context.Context, pool string) (string, error) {
	return func(ctx context.Context, pool string) (string, error) {
		argv := []string{"get", "-H", "-p", "-o", "value", "guid", pool}
		return aggProbeSingleValue(ctx, runner, spec, argv, "pool guid readback")
	}
}

// gateAggDatasetCreateMountpoint 是创建类的 `-o mountpoint=` 值围栏。
func gateAggDatasetCreateMountpoint(argv []string, roots []string) error {
	v, ok := aggDatasetMountpointValue(argv)
	if !ok {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"argv carries no mountpoint= option for the fenced dataset-create class (the class whitelist pins the option; its absence is a policy drift)")
	}
	if v == "none" {
		return nil
	}
	if !pathInManagedRoots(v, roots) {
		return gateRefuse(ReasonTargetNotManaged,
			"dataset mountpoint %q is outside the managed mount roots %v; a dataset created to land outside the roots reopens the blind-mount surface the mount vocabulary forbids (zfs)", v, roots)
	}
	return nil
}

func aggDatasetMountpointValue(argv []string) (string, bool) {
	for _, a := range argv {
		if v, ok := strings.CutPrefix(a, "mountpoint="); ok {
			return v, true
		}
	}
	return "", false
}

// gateAggDatasetBlindMount 是盲挂类围栏：spawn 前读回数据集挂载点属性，
// 值必须位于根内且过防遮蔽矩阵。argv 词形 [mount <ds>] 由类白名单先裁
// （本门随白名单之后运行），此处再钉一次形状——白名单演进时围栏不松。
// probe 是注册期构造的属性读回腿（注入 Runner 缝 + 探针类规格）。
func gateAggDatasetBlindMount(argv []string, probe func(ctx context.Context, ds string) (string, error), roots []string) error {
	if len(argv) != 2 || argv[0] != "mount" {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"the blind-mount fence expects argv [mount <dataset>], got %q (the class whitelist drifted; refusing)", argv)
	}
	ds := argv[1]
	v, err := probe(context.Background(), ds)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"dataset %q mountpoint could not be read back before the blind mount: %v (a landing point the helper cannot see is a landing point it must never mount on)", ds, err)
	}
	if !pathInManagedRoots(v, roots) {
		return gateRefuse(ReasonTargetNotManaged,
			"dataset %q mounts at %q, outside the managed mount roots %v; the mount vocabulary forbids blind zfs mounts outside the roots", ds, v, roots)
	}
	st, err := probeMountTarget(v)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"dataset %q mountpoint %q state unreadable: %v (a target the helper cannot see is a target it must not shadow)", ds, v, err)
	}
	switch {
	case st.isSymlink:
		return gateRefuse(ReasonTargetSymlink,
			"dataset %q mountpoint %q is a symlink; the mount would land on the symlink target", ds, v)
	case st.exists && !st.isDir:
		return gateRefuse(ReasonTargetNotDirectory,
			"dataset %q mountpoint %q exists and is not a directory", ds, v)
	case st.mounted:
		return gateRefuse(ReasonTargetShadowedMount,
			"dataset %q mountpoint %q is itself a mount point; mounting would shadow it", ds, v)
	case st.exists && !st.empty:
		return gateRefuse(ReasonTargetShadowsContent,
			"dataset %q mountpoint %q holds placeholder content; mounting would shadow it", ds, v)
	}
	return nil
}

// poolGUIDPattern 是池 GUID 的词形（zpool get -H -p -o value guid 的 -p
// 可解析形态：十进制数字串，uint64 上界 20 位）。空白词形与空值同罪——
// 没有内容身份锚的整池销毁是盲销毁（wipe 族 fsUuid 必需同判）。
var poolGUIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)

// gateAggPoolDestroy 是 zpool destroy 类的内容身份前门（naslo-hqxve；
// disk.wipe 的写前 FSUUID 匹配门同机械，担保强度与破坏半径相称）：
// payload 必须携带域面确认的池 GUID，spawn 前经 ProbeClass 只读探针读回
// 在场池的 GUID 精确比对——不符/缺席/读不出 typed 拒绝零 spawn。argv 词
// 形 [destroy <pool>] 由类白名单先裁（本门随白名单之后运行），此处再钉一
// 次形状——白名单演进时围栏不松（盲挂门同法）。GUID 词形不符按缺席同判
// （AGG_POOL_GUID_REQUIRED）：没有可核对的锚，就没有可放行的销毁；探针
// 读不出按 STATE_UNREADABLE 拒（fail-closed——看不见的身份不是可销毁的
// 身份）；读回与期望不符按 AGG_POOL_GUID_MISMATCH 拒（名同非同一，与
// Provider 面 ConfirmGUID 重核同词）。
func gateAggPoolDestroy(p *AggPayload, probe func(ctx context.Context, pool string) (string, error)) error {
	if len(p.Argv) != 2 || p.Argv[0] != "destroy" {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"the pool-destroy fence expects argv [destroy <pool>], got %q (the class whitelist drifted; refusing)", p.Argv)
	}
	if !poolGUIDPattern.MatchString(p.PoolGUID) {
		return gateRefuse(ReasonAggPoolGUIDRequired,
			"payload carries no confirmed pool GUID for the destroy of %q: destroy requires the confirm-observed pool identity to match against (a name is never an identity; an evidence-free pool destroy is a blind destroy)", p.Argv[1])
	}
	observed, err := probe(context.Background(), p.Argv[1])
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"pool %q identity could not be read back before the destroy: %v (a pool the helper cannot see is a pool it must not destroy)", p.Argv[1], err)
	}
	if observed != p.PoolGUID {
		return gateRefuse(ReasonAggPoolGUIDMismatch,
			"pool %q carries GUID %s, not the confirmed %s: the pool changed since the confirmation (a name match is never an identity)", p.Argv[1], observed, p.PoolGUID)
	}
	return nil
}

// RegisterAggFamily 按命令类规格登记聚合通道动作。类规格由组装层从
// executil 编译期注册表拷贝而来（providers 各包 init() 按本机工具事实
// 登记；组装层传入前已按 Lookup 过滤缺席类）——词形/预算/工具/读写性与
// nasd 执行端单源（naslo-yxcjw：本包不 import executil，规格经 AggClass
// 逐字段交付）。Bin 再经 resolveTool 复核（缺席/不可执行 = 该动作不注
// 册）。返回实际注册的动作名（boot 日志素材）。
func (r *Registry) RegisterAggFamily(tools AggTools) ([]string, error) {
	var registered []string
	// zfs 数据集围栏的注册期解析（naslo-mwf8q）：根必须绝对且非空；探针
	// 类的存在性在类循环后核（探针类与本循环的类来自组装层同一份
	// Lookup 过滤清单——被围栏类在场而探针类缺席是半工具态，boot 拒绝；
	// 两类都缺席（zfs 不在）时围栏惰性，部署照常）。探针腿的执行缝在此
	// 解析：探针类规格从清单取出、Bin 经 resolveTool 复核、经注入 Runner
	// 构造（naslo-yxcjw）。Runner 只在探针腿真正成形时必填——无围栏或
	// 探针类缺席（zfs 不在）时没有需要执行缝的腿，不把无关部署卡在
	// 装配面上。
	var datasetRoots []string
	var mountProbe func(ctx context.Context, ds string) (string, error)
	if f := tools.DatasetFence; f != nil {
		if f.CreateClass == "" || f.MountClass == "" || f.ProbeClass == "" {
			return nil, errsConfig("agg family: dataset fence requires create/mount/probe class names")
		}
		if len(f.Roots) == 0 {
			return nil, errsConfig("agg family: dataset fence requires at least one managed mount root")
		}
		for _, root := range f.Roots {
			if !filepath.IsAbs(root) {
				return nil, errsConfig(fmt.Sprintf(
					"agg family: dataset fence root %q must be an absolute path", root))
			}
			datasetRoots = append(datasetRoots, filepath.Clean(root))
		}
		for _, class := range tools.Classes {
			if class.Name != f.ProbeClass {
				continue
			}
			bin, err := resolveTool(class.Bin)
			if err != nil {
				return nil, err
			}
			if bin != "" {
				if class.Args == nil || class.Timeout <= 0 {
					return nil, errsConfig(fmt.Sprintf(
						"agg family: dataset fence probe class %q carries no argv policy or budget", f.ProbeClass))
				}
				// 探针腿经注入 Runner 执行（naslo-yxcjw）：helper 不携带
				// executil 执行面；缝缺席 = 装配不完整，boot 拒绝（能力
				// 不完整就拒绝，不静默降级）。
				if tools.Runner == nil {
					return nil, errsConfig("agg family: runner seam is required when the dataset fence probe class is present; the probe leg spawns through the injected runner and the helper carries no executil face")
				}
				probeSpec := class
				probeSpec.Bin = bin
				mountProbe = aggDatasetProbe(tools.Runner, probeSpec)
			}
			break
		}
	}
	// zpool destroy 内容身份前门的注册期解析（naslo-hqxve）：DestroyClass/
	// ProbeClass 类名必填；探针类规格从同一份类清单解析（与数据集围栏同
	// 判——探针类在场而 Bin 解析不出时主循环不注册该类，destroy 类在场而
	// 探针类缺席 = 半工具态，循环后 boot 拒绝；zfs 不在时两类都缺席，围
	// 栏惰性）。探针腿的执行缝同样只在真正成形时必填 Runner。
	var destroyProbe func(ctx context.Context, pool string) (string, error)
	destroyClass := ""
	if f := tools.PoolDestroyFence; f != nil {
		if f.DestroyClass == "" || f.ProbeClass == "" {
			return nil, errsConfig("agg family: pool-destroy fence requires destroy/probe class names")
		}
		destroyClass = f.DestroyClass
		for _, class := range tools.Classes {
			if class.Name != f.ProbeClass {
				continue
			}
			bin, err := resolveTool(class.Bin)
			if err != nil {
				return nil, err
			}
			if bin != "" {
				if class.Args == nil || class.Timeout <= 0 {
					return nil, errsConfig(fmt.Sprintf(
						"agg family: pool-destroy fence probe class %q carries no argv policy or budget", f.ProbeClass))
				}
				if tools.Runner == nil {
					return nil, errsConfig("agg family: runner seam is required when the pool-destroy fence probe class is present; the probe leg spawns through the injected runner and the helper carries no executil face")
				}
				probeSpec := class
				probeSpec.Bin = bin
				destroyProbe = aggPoolGUIDProbe(tools.Runner, probeSpec)
			}
			break
		}
	}
	registeredSet := make(map[string]bool, len(tools.Classes))
	for _, class := range tools.Classes {
		if class.Name == "" {
			return nil, errsConfig("agg family: class spec carries no name")
		}
		bin, err := resolveTool(class.Bin)
		if err != nil {
			return nil, err
		}
		if bin == "" {
			continue // 工具缺席：该动作不注册（边界陈述保持诚实）
		}
		if class.Args == nil || class.Timeout <= 0 {
			return nil, errsConfig(fmt.Sprintf("agg family: class %q carries no argv policy or budget", class.Name))
		}
		spec := class
		destructive := !spec.CancelSafe
		// 挂载点围栏根的注册期解析（naslo-z24k）：表内类的根必须绝对
		// （相对即配置错误，boot 拒绝）；根表空 = 该类不注册。
		mountRoots := []string(nil)
		if raw, fenced := tools.MountRoots[spec.Name]; fenced {
			if len(raw) == 0 {
				continue // 无围栏的挂载类不注册（诚实缺席）
			}
			for _, root := range raw {
				if !filepath.IsAbs(root) {
					return nil, errsConfig(fmt.Sprintf(
						"agg family: mount root %q of class %q must be an absolute path", root, spec.Name))
				}
				mountRoots = append(mountRoots, filepath.Clean(root))
			}
		}
		gates := []func(*AggPayload) error{
			func(p *AggPayload) error {
				// argv 白名单：与 nasd 执行端同一个策略函数对象（类规
				// 格单源），词形漂移在两侧同时生效。
				if err := spec.Args(p.Argv); err != nil {
					return gateRefuse(ReasonArgvRejected,
						"argv rejected by the class whitelist: %v", err)
				}
				return nil
			},
			func(p *AggPayload) error {
				if !destructive {
					return nil
				}
				return gateAggMembers(p)
			},
		}
		if mountRoots != nil {
			gates = append(gates, func(p *AggPayload) error {
				return gateAggMountpoint(p.Argv, mountRoots)
			})
		}
		if f := tools.DatasetFence; f != nil {
			switch spec.Name {
			case f.CreateClass:
				gates = append(gates, func(p *AggPayload) error {
					return gateAggDatasetCreateMountpoint(p.Argv, datasetRoots)
				})
			case f.MountClass:
				gates = append(gates, func(p *AggPayload) error {
					return gateAggDatasetBlindMount(p.Argv, mountProbe, datasetRoots)
				})
			}
		}
		if tools.PoolDestroyFence != nil && spec.Name == tools.PoolDestroyFence.DestroyClass {
			gates = append(gates, func(p *AggPayload) error {
				return gateAggPoolDestroy(p, destroyProbe)
			})
		}
		register(r, TypedSpec[AggPayload]{
			Name: AggActionName(spec.Name),
			Tool: bin,
			Validate: func(p *AggPayload) error {
				return p.validate(spec.Name, destructive, destroyClass)
			},
			Gates: gates,
			Plan: func(p *AggPayload) (effect, error) {
				// 成员设备词三腿单源(naslo-ff01):成员门已按 by-id 词形
				// 解析并核对 rdev;spawn argv 的成员设备词重渲染为
				// canonicalDevice 派生的内核规范名——argv 不携带调用方
				// 可控字符串,窗口内换靶 symlink 改变不了效应落点。白名
				// 单门跑在 payload 原词形上(契约面不变)。
				args, err := renderAggArgv(p)
				if err != nil {
					return effect{}, err
				}
				return effect{
					spawn: &spawnEffect{
						Tool:    bin,
						Args:    args,
						Timeout: spec.Timeout,
						Deliver: &deliverOutcome{UncertainOnSignal: destructive},
					},
				}, nil
			},
		})
		registered = append(registered, AggActionName(spec.Name))
		registeredSet[spec.Name] = true
	}
	if f := tools.DatasetFence; f != nil && (registeredSet[f.CreateClass] || registeredSet[f.MountClass]) && !registeredSet[f.ProbeClass] {
		return nil, errsConfig(fmt.Sprintf(
			"agg family: dataset fence probe class %q is absent while a fenced dataset class is present (half-tool state); refusing to open the unfenced dataset mount channel", f.ProbeClass))
	}
	if f := tools.PoolDestroyFence; f != nil && registeredSet[f.DestroyClass] && !registeredSet[f.ProbeClass] {
		return nil, errsConfig(fmt.Sprintf(
			"agg family: pool-destroy fence probe class %q is absent while the destroy class %q is present (half-tool state); refusing to open an ungated pool-destroy channel", f.ProbeClass, f.DestroyClass))
	}
	return registered, nil
}

// validAggMemberRef 钉稳定设备引用词形（providers 各包 validMemberRef 的
// 同形独立实现；跨包不互 import 是仓内既有纪律）。payload 证据与 argv
// 引用的对应关系按同一词形判定。
func validAggMemberRef(p string) bool {
	if p == "" || len(p) > aggMaxArgLength {
		return false
	}
	if !strings.HasPrefix(p, "/dev/disk/by-id/") && !strings.HasPrefix(p, "/dev/disk/by-path/") {
		return false
	}
	return !strings.ContainsAny(p, " \t\r\n\x00")
}

// aggArgvDeviceRefs 提取 argv 里的稳定设备引用（保序去重）。聚合创建链
// 的全部效应类把成员盘以稳定引用放进 argv（各类白名单钉死位置与词形），
// 引用词形是两者的公共子集——按词形提取即按成员提取。
func aggArgvDeviceRefs(argv []string) []string {
	var refs []string
	seen := map[string]bool{}
	for _, a := range argv {
		if !validAggMemberRef(a) || seen[a] {
			continue
		}
		seen[a] = true
		refs = append(refs, a)
	}
	return refs
}

// validate 是 payload 的词形/证据形状校验（pre-spawn 门之前的机器校验）。
// destroyClass 是围栏登记的池销毁类名（无围栏 = 空串）——poolGuid 确认
// 半边只属于它，其他类携带即拒绝（确认半边不得溢出到无关类）。
func (p *AggPayload) validate(class string, destructive bool, destroyClass string) error {
	if p.Class != class {
		return gateRefuse(ReasonAggClassMismatch,
			"payload class %q does not match the action's command class %q", p.Class, class)
	}
	if p.PoolGUID != "" && class != destroyClass {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"payload carries a pool-guid confirmation but %q is not the fenced pool-destroy class; the confirmation half belongs to the destroy verb alone", class)
	}
	if len(p.Argv) == 0 || len(p.Argv) > aggMaxArgc {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"argv carries %d arguments, want 1..%d", len(p.Argv), aggMaxArgc)
	}
	for i, a := range p.Argv {
		if a == "" || len(a) > aggMaxArgLength {
			return gateRefuse(ReasonAggMemberEvidenceMismatch,
				"argv[%d] is empty or exceeds the %d byte bound", i, aggMaxArgLength)
		}
	}
	if !destructive {
		if len(p.Members) != 0 {
			return gateRefuse(ReasonAggMemberEvidenceMismatch,
				"read-only class %q accepts no member evidence; the evidence face precedes only destructive verbs", class)
		}
		return nil
	}
	if len(p.Members) > aggMaxArgc {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"%d member evidence rows exceed the %d row bound", len(p.Members), aggMaxArgc)
	}
	seenDevice := map[string]bool{}
	seenIdentity := map[string]bool{}
	for i, m := range p.Members {
		if !validAggMemberRef(m.Device) {
			return gateRefuse(ReasonAggMemberEvidenceMismatch,
				"member %d device %q is not a stable by-id/by-path identity", i, m.Device)
		}
		if strings.Contains(m.Device, "@") {
			return gateRefuse(ReasonPathForbiddenChars,
				"member %d device %q contains '@' (device references never carry it; privilege.md §2 name discipline)", i, m.Device)
		}
		if !majorMinorPattern.MatchString(m.MajorMinor) {
			return gateRefuse(ReasonAggMemberEvidenceMismatch,
				"member %d majorMinor %q is not a major:minor kernel identity", i, m.MajorMinor)
		}
		if m.SizeBytes <= 0 {
			return gateRefuse(ReasonAggMemberEvidenceMismatch,
				"member %d sizeBytes %d is not a positive observation; evidence-free aggregation is a blind aggregation", i, m.SizeBytes)
		}
		if seenDevice[m.Device] || seenIdentity[m.MajorMinor] {
			return gateRefuse(ReasonAggMemberEvidenceMismatch,
				"member %d repeats a device or kernel identity in the evidence set", i)
		}
		seenDevice[m.Device] = true
		seenIdentity[m.MajorMinor] = true
	}
	return nil
}

// gateAggMembers 是效应类的成员盘二次核验门（pre-spawn）：payload 证据
// 集与 argv 稳定设备引用集一一对应，随后逐成员走 format/wipe 两族同一道
// gateBlockTarget（存在/块设备/rdev/容量/serial/闭包占用——挂载中的盘与
// 交换中的盘永不聚合）。
func gateAggMembers(p *AggPayload) error {
	refs := aggArgvDeviceRefs(p.Argv)
	if len(refs) != len(p.Members) {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"argv carries %d stable device refs, payload carries %d evidence rows: the evidence set and the execution set must coincide",
			len(refs), len(p.Members))
	}
	byDevice := make(map[string]AggMember, len(p.Members))
	for _, m := range p.Members {
		byDevice[m.Device] = m
	}
	for _, ref := range refs {
		m, ok := byDevice[ref]
		if !ok {
			return gateRefuse(ReasonAggMemberEvidenceMismatch,
				"argv device ref %s carries no payload evidence; refusing an unevidenced aggregation target", ref)
		}
		if err := gateBlockTarget(m.Device, m.MajorMinor, m.Serial, m.SizeBytes); err != nil {
			return err
		}
	}
	return nil
}

// renderAggArgv 渲染 spawn argv（naslo-ff01）：携带成员证据的 payload
// （效应类）把 argv 里的成员设备引用按成员证据的 major:minor 重渲染为
// canonicalDevice 派生的内核规范名，其余参数逐字保留；无成员证据的
// payload（只读类）argv 逐字保留——白名单钉死的只读词形没有破坏半径，
// 也没有可锚的证据。成员内核命名读不出 = STATE_UNREADABLE typed 拒绝
// （零 spawn，fail-closed）。带证据的 payload 里出现无证据覆盖的稳定引
// 用词形按 AGG_MEMBER_EVIDENCE_MISMATCH 拒绝——gateAggMembers 的对应
// 核验已保证不可达，这里防御性钉死：绝不把未核验的调用方词形放回
// exec argv。
func renderAggArgv(p *AggPayload) ([]string, error) {
	if len(p.Members) == 0 {
		return append([]string(nil), p.Argv...), nil
	}
	canonical := make(map[string]string, len(p.Members))
	for _, m := range p.Members {
		dev, err := canonicalDevice(m.MajorMinor)
		if err != nil {
			return nil, err
		}
		canonical[m.Device] = dev
	}
	args := make([]string, len(p.Argv))
	for i, a := range p.Argv {
		if dev, ok := canonical[a]; ok {
			args[i] = dev
			continue
		}
		if validAggMemberRef(a) {
			return nil, gateRefuse(ReasonAggMemberEvidenceMismatch,
				"argv device ref %s carries no member evidence; refusing to render an unverified caller word form into the exec argv", a)
		}
		args[i] = a
	}
	return args, nil
}

// gateAggMountpoint 是携带管理挂载根的 agg 类（mergerfs 聚合挂载）的
// pre-spawn 挂载点门（naslo-z24k；naslo-bnhsa 补全探针矩阵）：argv 尾参
// mountpoint 必须严格位于部署钉死的管理挂载根内（pathInManagedRoots 的
// Clean 后前缀判定，等于根本身、根外路径与 ../ 穿越一律不算），且过
// probeMountTarget 全矩阵（叶子符号链接/非目录/既有挂载点/占位内容一律
// 零 spawn 拒绝，mount.add 的 gateMountTarget 同一探针同一事实轴；表经
// mountTable seam）。词法前缀门挡不住服务用户可写挂载根内预置的符号链
// 接——mount(2) 解析挂载点时跟随符号链接，FUSE 会以 root 落到解析落点
// （naslo-bnhsa：无竞速、一次呼叫即可把 /etc 等任意宿主目录遮蔽）。类
// argv 白名单的 validMountPoint 只钉词形，本门钉位置与真实状态——被攻破
// 的调用方（已过身份门的 nasd）不能令 root 把 FUSE 挂到任意宿主目录，
// 以攻击者应答遮蔽 root 进程新开的路径。门→spawn 窗口内换靶的残余竞窗
// 与 mount.add 同族（naslo-yp2s 裁决域），本门不重复处置。
func gateAggMountpoint(argv []string, roots []string) error {
	if len(argv) == 0 {
		return gateRefuse(ReasonAggMemberEvidenceMismatch,
			"argv carries no trailing mountpoint to fence (validate already refuses empty argv)")
	}
	mp := argv[len(argv)-1]
	if !pathInManagedRoots(mp, roots) {
		return gateRefuse(ReasonTargetNotManaged,
			"agg mountpoint %q is outside the managed mount roots %v; the helper only mounts inside the roots it manages", mp, roots)
	}
	st, err := probeMountTarget(mp)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"agg mountpoint %q state unreadable: %v (a target the helper cannot see is a target it must not shadow)", mp, err)
	}
	switch {
	case st.isSymlink:
		return gateRefuse(ReasonTargetSymlink,
			"agg mountpoint %q is a symlink; the recorded mountpoint is not the real directory (mount would land on the symlink target)", mp)
	case st.exists && !st.isDir:
		return gateRefuse(ReasonTargetNotDirectory,
			"agg mountpoint %q exists and is not a directory", mp)
	case st.mounted:
		return gateRefuse(ReasonTargetShadowedMount,
			"agg mountpoint %q is itself a mount point; mounting would shadow it", mp)
	case st.exists && !st.empty:
		return gateRefuse(ReasonTargetShadowsContent,
			"agg mountpoint %q holds placeholder content; mounting would shadow it", mp)
	}
	return nil
}
