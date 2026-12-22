package helper

// disk.format.<fs> 动作族（naslo-1pq）：v1 开放的真实格式化效应。与
// mount 族同形态——绝对路径 mkfs 工具 + typed payload → argv 渲染——
// 其上多三条格式化专属纪律：
//
//   - 目标盘二次核验（pre-spawn 门）：payload 携带调用方（领域安全闸）
//     核验过的受控盘证据（major:minor + serial + sizeBytes），helper 作
//     为独立 root 进程在执行前按本机只读事实独立复核：设备节点存在且是
//     块设备、st_rdev 与证据 major:minor 一致、sysfs 容量与证据一致、
//     serial 两侧都记录时一致（缺席一侧不参与比对——与域身份重核同一
//     规则）、目标及其闭包（分区/父盘）当前不在 mountinfo 与 /proc/swaps
//     上。任一不成立或证据读不到，typed 拒绝——fail closed，"判不了"
//     不是"可以格式化"。
//   - 设备身份三腿单源（naslo-ff01）：payload Device（by-id 符号链接
//     词形，调用方可控字符串）只作定位输入——gate 跟随解析到真节点核
//     rdev；此后 preflight blkid、mkfs、写后 blkid 的 argv 一律由
//     canonicalDevice 按 gate 锚定的同一 major:minor 从 sysfs uevent 派
//     生内核规范名（/dev/<DEVNAME>）渲染，绝不二次 VFS 解析调用方词形
//     ——「核验的设备 == 被写的设备」按构造成立，窗口内把 symlink 换
//     靶系统盘改变不了 mkfs 落点。内核命名读不出 = STATE_UNREADABLE
//     typed 拒绝，零 spawn（fail-closed）。
//   - 写前空白重观察（naslo-dfua，与 wipe 族的写前 FSUUID 匹配门
//     naslo-n1wb 同机械、期望方向相反）：域闸只核 rdev/容量/serial/占
//     用,不核内容;COMPLETE 扫描放行后、mkfs spawn 前的窗口里,外部并发
//     写入或无 serial 设备同容量换盘都可能让 mkfs 清掉窗口内出现的数据
//     (残余 TOCTOU)。mkfs 启动前以新鲜 blkid 重观察空白性:缺席终态
//     (exit 2,blkid 对无签名设备的如实回答)是唯一放行词形;exit 0(探
//     针声称盘上有可识别签名)一律 FORMAT_TARGET_NOT_BLANK typed 拒绝
//     且 mkfs 永不启动;探针起不来/超时/其他非零退是读取失败腿
//     STATE_UNREADABLE(判不了 ≠ 可以格式化)。零破坏性效应指零格式化;
//     调用方前置的扫描/预检可能已先发生。
//   - 写后必观察：mkfs exit 0 不是证据。主效应成功后强制跑 blkid 探针
//     读回盘上实际文件系统（UUID/TYPE），TYPE 与动作登记的文件系统不
//     符、读不到 UUID、探针起不来/非零退，一律 INVOCATION_UNCERTAIN。
//
// 幂等语义（诚实钉死）：mkfs 非幂等——第二次执行会重建文件系统、更换
// UUID。本动作族无重试、无终态台账（privilege.md §4：结果不明归调用方
// 的领域台账管）；身份锚是收据里的新 FS UUID，幂等记录由调用方世界事实
// 兜底：已格式化的盘不再空白，领域 FORMAT 闸（空白盘四拒腿）必然拒绝
// 第二次效应。调用方收到 UNCERTAIN/失败不得隐式自动重试。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// 动作名前缀（wire-stable）：动作 = disk.format.<fsType>，一个动作绑定
// 一个绝对路径 mkfs 二进制（registry 的"动作=工具"形态）。
const ActionFormatPrefix = "disk.format."

// ReasonFormatFamilyAbsent 是 nasd 侧适配的拒绝 token：fsType 不属于本
// 动作族声明集（与域侧消费同一 token,单一定义源在本包）。
const ReasonFormatFamilyAbsent = "FORMAT_FAMILY_ABSENT"

// 本族拒绝的 reason token（Details["reason"]，封闭词表）。
const (
	// ReasonFormatFSTypeMismatch:payload fsType 与动作登记的文件系统不符。
	ReasonFormatFSTypeMismatch = "FORMAT_FSTYPE_MISMATCH"
	// ReasonTargetDeviceAbsent:证据引用的设备节点在本机不存在。
	ReasonTargetDeviceAbsent = "TARGET_DEVICE_ABSENT"
	// ReasonTargetNotBlockDevice:引用存在但不是块设备节点。
	ReasonTargetNotBlockDevice = "TARGET_NOT_BLOCK_DEVICE"
	// ReasonTargetIdentityMismatch:目标与本机事实不符(rdev/容量/serial
	// 任一字段对不上 payload 证据)——世界不是调用方看到的样子。
	ReasonTargetIdentityMismatch = "TARGET_IDENTITY_MISMATCH"
	// ReasonTargetInUse:目标或其闭包(分区/父盘)当前挂在 mountinfo 或
	// /proc/swaps 上——挂载中的盘(含系统盘的活体证据)永不格式化。
	ReasonTargetInUse = "TARGET_IN_USE"
	// ReasonPostFormatUnproven:mkfs 已执行而 blkid 读回不认账——结果
	// 不明(INVOCATION_UNCERTAIN),绝不折成失败、绝不报成功。
	ReasonPostFormatUnproven = "POST_FORMAT_UNPROVEN"
	// ReasonFormatTargetNotBlank:写前空白重观察腿不认账(naslo-dfua)——
	// mkfs 启动前的新鲜 blkid 观察到目标携带可识别签名(域闸放行后、
	// spawn 前的窗口内被并发写入/同容量换盘),mkfs 从未启动的确定性门
	// 拒绝。物理身份核验(rdev/容量/serial)不能替代这道空白性核验。
	ReasonFormatTargetNotBlank = "FORMAT_TARGET_NOT_BLANK"
)

// formatFamilyFSTypes 是本族声明的文件系统封闭词表:每项对应一个
// disk.format.<fs> 动作与其 mkfs 二进制(缺工具的动作不注册)。扩表是
// 代码变更,不是运行时输入。刻意不含 vfat/exfat/ntfs3(整盘 mkfs 需要
// -I/-F 类强制旗标,破坏性动词永不强制)、不含 swap/btrfs(后端路径归
// providers,单盘创建流的默认面是 ext4)。
var formatFamilyFSTypes = []string{"ext4", "xfs"}

// majorMinorPattern 是内核设备身份的封闭形状(major:minor 十进制)。
var majorMinorPattern = regexp.MustCompile(`^[0-9]+:[0-9]+$`)

// 本族声明的子进程预算:mkfs 在大容量/SMR 盘上可达分钟级(声明即契约,
// 超时由 runner 杀整组并按三事实上报);blkid 是毫秒级只读探针。
const (
	formatFamilyTimeout = 15 * time.Minute
	formatProbeTimeout  = time.Minute
)

// FormatPayload 是 disk.format.<fs> 的 typed payload。MajorMinor/Serial/
// SizeBytes 是调用方安全闸核验过的受控盘证据(facts 传递:helper 不 import
// 领域,二次核验锚定在同一组事实上)。
type FormatPayload struct {
	// Device 是目标的稳定设备引用(/dev/disk/by-id/...;sdX 跨重启位移
	// 是旧仓教训,产品面只收稳定引用)。by-id 引用是指向真实设备节点的
	// symlink:gate 按符号链接跟随词形解析到真实节点核身份(naslo-0vl,
	// 与 nasd 侧引用腿同语义);悬空引用 fail-closed。Device 仅作定位
	// 输入——身份锚是证据 major:minor;preflight/mkfs/写回 blkid 的
	// argv 由 canonicalDevice 从同一 (major:minor) 派生的内核规范名渲染
	// (naslo-ff01),调用方词形永不进 exec argv。
	Device string `json:"device"`
	// FSType 必须与动作登记的文件系统一致(第二道防线:动作名与
	// payload 各自钉一次)。
	FSType string `json:"fsType"`
	// MajorMinor 是 boot 期内核身份("8:0")——helper 按 st_rdev 独立复核。
	MajorMinor string `json:"majorMinor"`
	// Serial 是观察身份字段(可空;两侧都记录时才参与比对)。
	Serial string `json:"serial,omitempty"`
	// SizeBytes 是观察容量(字节;sysfs size 512B 扇区数×512 独立复核)。
	SizeBytes int64 `json:"sizeBytes"`
}

// FormatResult 是格式化的成功回执:blkid 读回的新文件系统身份(写后必
// 观察的效应侧半;收据不自证——FSUUID 缺席到不了调用方)。
type FormatResult struct {
	Device     string `json:"device"`
	MajorMinor string `json:"majorMinor"`
	FSType     string `json:"fsType"`
	FSUUID     string `json:"fsUuid"`
}

// FormatTools 携带本族的工具绝对路径(参数化常量,部署可覆盖)。ProbeTool
// 是写后必观察探针(blkid);它缺席时整族不注册——没有读回腿的格式化
// 不是本族开放的能力(纪律 7:能力不完整就拒绝,不静默降级)。
type FormatTools struct {
	ProbeTool string
	// MkfsTools 是 fsType → mkfs 绝对路径;词表外或缺席的条目被忽略
	// (该动作不注册,调用得到 typed unknown-action 拒绝)。
	MkfsTools map[string]string
}

// FormatActionName 渲染一个文件系统的动作名(wire-stable 拼写唯一来源)。
func FormatActionName(fsType string) string { return ActionFormatPrefix + fsType }

// FormatActionFor 报告一个文件系统类型在本族声明集内的动作名(nasd 侧
// 适配消费;false = 词表外,调用方给出 typed 拒绝)。
func FormatActionFor(fsType string) (string, bool) {
	for _, fs := range formatFamilyFSTypes {
		if fs == fsType {
			return FormatActionName(fs), true
		}
	}
	return "", false
}

// RegisterFormatFamily 登记词表内各文件系统的 format 动作。工具启动期
// 解析:未点名的条目(空串)与缺文件都让该动作不注册——调用得到 typed
// unknown-action 拒绝;探针缺席则整族不注册(写后必观察能力不完整就
// 拒绝开放);相对路径是配置形状错误,boot 拒绝(绝不走 PATH)。返回
// 实际注册的动作名(boot 日志素材)。
func (r *Registry) RegisterFormatFamily(tools FormatTools) ([]string, error) {
	if tools.ProbeTool == "" {
		return nil, nil // 无 blkid:没有读回腿,整族不开(诚实缺席)
	}
	probeBin, err := resolveTool(tools.ProbeTool)
	if err != nil {
		return nil, err
	}
	if probeBin == "" {
		return nil, nil // 探针文件缺席:同上,整族不开
	}
	var registered []string
	for _, fsType := range formatFamilyFSTypes {
		mkfsPath := tools.MkfsTools[fsType]
		if mkfsPath == "" {
			continue // 未点名:该动作不注册(边界陈述保持诚实)
		}
		mkfsBin, err := resolveTool(mkfsPath)
		if err != nil {
			return nil, err
		}
		if mkfsBin == "" {
			continue // 缺工具:该动作不注册(边界陈述保持诚实)
		}
		fsType := fsType
		register(r, TypedSpec[FormatPayload]{
			Name: FormatActionName(fsType),
			Tool: mkfsBin,
			Validate: func(p *FormatPayload) error {
				return p.validate(fsType)
			},
			Gates: []func(*FormatPayload) error{
				func(p *FormatPayload) error { return gateFormatTarget(p) },
			},
			Plan: func(p *FormatPayload) (effect, error) {
				// 设备身份三腿单源(naslo-ff01):gate 已按调用方词形解析
				// 到真节点并核对 rdev == 证据 major:minor;此后三腿 argv
				// 不再二次 VFS 解析调用方可控字符串,一律由 sysfs uevent
				// 派生的内核规范名渲染——窗口内换靶 symlink 改变不了
				// mkfs 落点。内核命名读不出 = STATE_UNREADABLE typed
				// 拒绝,零 spawn(fail-closed)。
				device, err := canonicalDevice(p.MajorMinor)
				if err != nil {
					return effect{}, err
				}
				// argv 渲染:mkfs 只有目标引用一个参数——永不携带任何
				// 强制旗标(-f/-F/-I),破坏性动词的每一次执行都由前门
				// 全额担保。预期收据在此冻结,probe.Parse 对着它读回
				// (Device 字段回显调用方定位词形,收据词形不变;DEVNAME
				// 核对对着实际探测的规范名)。
				expected := FormatResult{
					Device: p.Device, MajorMinor: p.MajorMinor, FSType: fsType,
				}
				return effect{
					// 主体入审计行（naslo-33pu）：格式化了哪块盘，取证面
					// 从 major:minor 回答。
					subject: p.MajorMinor,
					// 写前空白重观察腿(naslo-dfua,与 wipe 族的写前 FSUUID
					// 匹配门同机械、期望方向相反):先于 mkfs,零效应期的
					// 确定性门。缺席终态(exit 2)是唯一放行词形;签名在场
					// 与输出歧义折 FORMAT_TARGET_NOT_BLANK,读取失败腿
					// (起不来/超时/其他非零退)由 runPreflight/Decide 折
					// STATE_UNREADABLE。
					preflight: &preflightEffect{
						Tool:    probeBin,
						Args:    []string{"-p", "-o", "export", device},
						Timeout: formatProbeTimeout,
						Decide: func(exitCode int, stdout string) error {
							return verifyFormatPreflightBlank(exitCode, stdout, device)
						},
					},
					spawn: &spawnEffect{
						Tool:    mkfsBin,
						Args:    mkfsArgv(device),
						Timeout: formatFamilyTimeout,
					},
					probe: &probeEffect{
						Tool:            probeBin,
						Args:            []string{"-p", "-o", "export", device},
						Timeout:         formatProbeTimeout,
						UncertainReason: ReasonPostFormatUnproven,
						Parse: func(stdout string) (any, error) {
							return parseBlkidExport(stdout, device, expected)
						},
					},
				}, nil
			},
		})
		registered = append(registered, FormatActionName(fsType))
	}
	return registered, nil
}

// mkfsArgv 渲染 mkfs 参数(不含 argv[0]):只有目标引用。纯函数,钉测
// 防止任何"顺手加个 -f"回归——强制旗标是本动作族的红线。
func mkfsArgv(device string) []string {
	return []string{device}
}

// validate 是 payload 的词形/证据形状校验(注册期机器校验的声明即契约)。
func (p *FormatPayload) validate(fsType string) error {
	if p.FSType != fsType {
		return gateRefuse(ReasonFormatFSTypeMismatch,
			"payload fsType %q does not match the action's filesystem %q", p.FSType, fsType)
	}
	if err := validateMountPath(p.Device, "device"); err != nil {
		return err
	}
	for i := 0; i < len(p.Device); i++ {
		if p.Device[i] == '@' {
			return gateRefuse(ReasonPathForbiddenChars,
				"device %q contains '@' (device references never carry it; privilege.md §2 name discipline)", p.Device)
		}
	}
	if !majorMinorPattern.MatchString(p.MajorMinor) {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"majorMinor %q is not a major:minor kernel identity", p.MajorMinor)
	}
	if p.SizeBytes <= 0 {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"sizeBytes %d is not a positive observation; an evidence-free format is a blind format", p.SizeBytes)
	}
	return nil
}

// gateFormatTarget 是格式化动作的目标盘二次核验门包装（pre-spawn）。
func gateFormatTarget(p *FormatPayload) error {
	return gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes)
}

// gateBlockTarget 是目标盘二次核验门（pre-spawn,全部只读;format 与 wipe
// 两族同一道门,naslo-1pq/eh4 同构）:设备引用按符号链接跟随词形解析到
// 真实节点(by-id 标准引用形态,naslo-0vl)——存在且是块设备、rdev 身份
// 一致、sysfs 容量一致、serial(两侧都记录时)一致、目标闭包不在
// mountinfo/proc swaps 上。证据读不到 = 拒绝,绝不读成"一致"。
func gateBlockTarget(device, majMinor, serial string, sizeBytes int64) error {
	fi, err := statDeviceNode(device)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return gateRefuse(ReasonTargetDeviceAbsent,
				"device %s is absent from this host: the evidence does not describe a device here", device)
		}
		return gateRefuse(ReasonStateUnreadable, "device %s state unreadable: %v", device, err)
	}
	if fi.Mode()&os.ModeDevice == 0 || fi.Mode()&os.ModeCharDevice != 0 {
		return gateRefuse(ReasonTargetNotBlockDevice,
			"device %s exists and is not a block device node", device)
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return gateRefuse(ReasonStateUnreadable, "device %s stat carries no stat_t", device)
	}
	if got := deviceNumberOfRdev(uint64(sys.Rdev)); got != majMinor {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"device %s resolves to kernel identity %s, not the evidenced %s", device, got, majMinor)
	}
	raw, err := sysfsBlockFile(majMinor, "size")
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"sysfs size of %s unreadable: %v (a disk the helper cannot size is a disk it must not format)", majMinor, err)
	}
	sectors, parseErr := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if parseErr != nil || sectors <= 0 {
		return gateRefuse(ReasonStateUnreadable,
			"sysfs size of %s is not a positive sector count: %q", majMinor, strings.TrimSpace(string(raw)))
	}
	if got := sectors * 512; got != sizeBytes {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"device %s holds %d bytes, not the evidenced %d bytes", majMinor, got, sizeBytes)
	}
	if serial != "" {
		if rawSerial, serialErr := sysfsBlockFile(majMinor, "device/serial"); serialErr == nil {
			if got := strings.TrimSpace(string(rawSerial)); got != "" && got != serial {
				return gateRefuse(ReasonTargetIdentityMismatch,
					"device %s reports serial %q, not the evidenced %q", majMinor, got, serial)
			}
		}
		// sysfs serial 缺席/不可读:该侧未记录此字段,不参与比对(与域
		// 身份重核 identityFieldMismatch 同一规则;身份锚仍是 rdev+容量)。
	}
	closure, err := blockClosureKeys(majMinor)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"device %s closure unreadable: %v (cannot prove what else sits on the disk)", majMinor, err)
	}
	return gateFormatTargetNotInUse(majMinor, closure)
}

// blockClosureKeys 计算目标的闭包设备键(目标自身 + 全部分区 + 目标自身
// 是分区时的父盘):挂载/交换可以坐在任何一层,格式化的破坏半径以盘为
// 界——闭包内任一层的占用都是拒绝理由。
func blockClosureKeys(majMinor string) ([]string, error) {
	keys := []string{majMinor}
	entries, err := sysfsBlockEntries(majMinor)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if _, partErr := sysfsBlockFile(majMinor, e.Name()+"/partition"); partErr != nil {
			continue // 不是分区的成员(holders/queue/power 等)不进闭包
		}
		rawDev, devErr := sysfsBlockFile(majMinor, e.Name()+"/dev")
		if devErr != nil {
			return nil, devErr
		}
		if key := strings.TrimSpace(string(rawDev)); key != "" {
			keys = append(keys, key)
		} else {
			// 分区的设备键读不出:闭包枚举不完整,挂载复核就有漏网面
			// ——fail closed(调用方拒绝)。
			return nil, fmt.Errorf("sysfs dev file of %s/%s is empty", majMinor, e.Name())
		}
	}
	// 目标自身是分区时,父盘也进闭包(格式化分区=对父盘的占用意图,
	// 父盘上有任何挂载都拒绝)。
	if _, partErr := sysfsBlockFile(majMinor, "partition"); partErr == nil {
		if rawParent, parentErr := sysfsBlockFile(majMinor, "../dev"); parentErr == nil {
			if key := strings.TrimSpace(string(rawParent)); key != "" {
				keys = append(keys, key)
			}
		}
	}
	return keys, nil
}

// gateFormatTargetNotInUse 复核目标闭包的占用事实(format/wipe 两族共用
// 的占用腿):mountinfo 的设备号字段(第 3 个空白分隔字段)与 /proc/swaps
// 的交换设备,任一命中闭包即拒绝——挂载中的盘(含系统盘的活体证据)与
// 交换中的盘永不格式化、永不擦除。
func gateFormatTargetNotInUse(majMinor string, closure []string) error {
	raw, err := mountTable()
	if err != nil {
		return gateRefuse(ReasonStateUnreadable, "mount table unreadable: %v", err)
	}
	var hits []string
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.SplitN(line, " ", 6)
		if len(fields) < 5 {
			continue
		}
		// 第一腿:设备号字段(第 3 个空白分隔字段)。ext4/xfs 等常规挂载
		// 直接显示源设备号。
		if inClosure(fields[2], closure) {
			hits = append(hits, "mounted "+fields[2])
			continue
		}
		// 第二腿:超块段的源设备路径(btrfs 这类多设备文件系统的设备号
		// 字段是匿名 0:x,成员盘只出现在源路径上)——lstat 解析后按
		// st_rdev 复核闭包。
		_, sb, hasSB := strings.Cut(line, " - ")
		if !hasSB {
			continue
		}
		sbFields := strings.Fields(sb)
		if len(sbFields) < 2 {
			continue
		}
		key, keyErr := deviceNumberOfPath(sbFields[1])
		if keyErr != nil {
			continue // 伪文件系统源(proc/tmpfs)或缺席路径:无设备事实,不命中
		}
		if inClosure(key, closure) {
			hits = append(hits, "mounted via "+sbFields[1])
		}
	}
	rawSwaps, err := swapTableSource()
	if err != nil {
		return gateRefuse(ReasonStateUnreadable, "swap table unreadable: %v", err)
	}
	for i, line := range strings.Split(string(rawSwaps), "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue // 首行是表头
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		key, keyErr := deviceNumberOfPath(fields[0])
		if keyErr != nil {
			if errors.Is(keyErr, fs.ErrNotExist) {
				// 交换条目的文件已缺席:它不构成对现存设备的占用,不命中。
				continue
			}
			return gateRefuse(ReasonStateUnreadable,
				"swap entry %q unreadable: %v (cannot prove it does not sit on the target)", fields[0], keyErr)
		}
		if inClosure(key, closure) {
			hits = append(hits, "swap "+key)
		}
	}
	if len(hits) > 0 {
		return gateRefuse(ReasonTargetInUse,
			"device %s (closure %v) is mounted or carries swap: %s — a disk in use is never a format target",
			majMinor, closure, strings.Join(hits, "; "))
	}
	return nil
}

// deviceNumberOfPath 解析一个路径的设备键(交换条目或 mountinfo 源设备):
// 块设备取 st_rdev,普通文件取 st_dev(所在文件系统的设备)。两者都能对上 mountinfo/closure
// 的 major:minor 拼写。
func deviceNumberOfPath(path string) (string, error) {
	fi, err := statDeviceKeyPath(path)
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeDevice != 0 {
		if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
			return deviceNumberOfRdev(uint64(sys.Rdev)), nil
		}
		return "", errors.New("swap entry stat carries no stat_t")
	}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
		return deviceNumberOfRdev(uint64(sys.Dev)), nil
	}
	return "", errors.New("swap file stat carries no stat_t")
}

// inClosure 报告一个设备键是否落进闭包。
func inClosure(key string, closure []string) bool {
	for _, c := range closure {
		if key == c {
			return true
		}
	}
	return false
}

// deviceNumberOfRdev 把内核 dev_t 解码为 "major:minor" 拼写(huge dev_t
// 编码,与 cmd/nasd 的 resolveDeviceRefByRdev、platform/hw 的设备号同一
// 规则——此处独立实现,helper 不 import 装配层私有符号)。
func deviceNumberOfRdev(rdev uint64) string {
	major := (rdev >> 8) & 0xfff
	major |= (rdev >> 32) & ^uint64(0xfff)
	minor := rdev & 0xff
	minor |= (rdev >> 12) & ^uint64(0xff)
	return strconv.FormatUint(major, 10) + ":" + strconv.FormatUint(minor, 10)
}

// parseBlkidExport 解析 blkid -p -o export 的 KEY=VALUE 输出,并对预期
// 收据认账:DEVNAME(在时)必须指实际探测的设备(probed——探针 argv 的
// 内核规范名,blkid -p 对给定参数逐字回显)、UUID 必须在场、TYPE 必须与
// 动作登记的文件系统一致。任何一条不成立都是读回不认账(execute 折成
// UNCERTAIN,不是失败)。收据的 Device 字段回显调用方定位词形
// (expected.Device,partition 族同规)。
func parseBlkidExport(stdout, probed string, expected FormatResult) (FormatResult, error) {
	var devname, uuid, fsType string
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return FormatResult{}, fmt.Errorf("malformed export line %q", line)
		}
		switch key {
		case "DEVNAME":
			devname = value
		case "UUID":
			uuid = value
		case "TYPE":
			fsType = value
		}
	}
	if devname != "" && devname != probed {
		return FormatResult{}, fmt.Errorf("blkid answered for %s, want %s", devname, probed)
	}
	if uuid == "" {
		return FormatResult{}, errors.New("blkid export carries no filesystem UUID")
	}
	if fsType != expected.FSType {
		return FormatResult{}, fmt.Errorf("blkid observed fs %q, want %q", fsType, expected.FSType)
	}
	return FormatResult{
		Device: expected.Device, MajorMinor: expected.MajorMinor,
		FSType: fsType, FSUUID: uuid,
	}, nil
}

// verifyFormatPreflightBlank 是写前空白重观察腿的核对(naslo-dfua,与
// wipe 族的 verifyWipePreflightUUID 同机械、期望方向相反):唯一放行词形
// 是缺席终态(exit 2,blkid 对无签名设备的如实回答)。exit 0 = 探针以成
// 功退出声称盘上有可识别签名——任何 KEY=VALUE 行(DEVNAME 自我指认行除
// 外,blkid -p 对给定路径逐字回显)、无 KEY=VALUE 形状的行、或空输出都是
// 「未证明空白」,按签名在场词拒绝(FORMAT_TARGET_NOT_BLANK);其余退出
// 码是读取失败腿(STATE_UNREADABLE,判不了 ≠ 可以格式化)。两个 token
// 都零破坏性效应——本腿任何拒绝时 mkfs 从未启动。
func verifyFormatPreflightBlank(exitCode int, stdout, device string) error {
	if exitCode == probeAbsentExitCode {
		return nil // 缺席终态 = 空白认账,mkfs 放行
	}
	if exitCode != 0 {
		return gateRefuse(ReasonStateUnreadable,
			"blkid preflight of %s exited %d: blankness cannot be observed; refusing to start mkfs",
			device, exitCode)
	}
	sawPartitionEntry := false
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return gateRefuse(ReasonFormatTargetNotBlank,
				"blkid preflight of %s carries an uninterpretable line %q: the target is not proven blank",
				device, line)
		}
		if key == "DEVNAME" && value == device {
			continue // 自我指认行不构成签名;任何 TYPE/UUID/PTTYPE 行都构
		}
		if strings.HasPrefix(key, "PART_ENTRY_") {
			// 分区表簿记不构成使用签名(naslo-5nhu):分区节点上内核
			// 恒暴露 PART_ENTRY_*(scheme/type/number/offset/size/disk)
			// ——它们是承载分区的表的事实,不是目标上曾有文件系统的
			// 证据;disk-init 链 mkpart→mkfs 的窗口内这些键必然在场,
			// 实机证据 tests/vm disk-init-vertical 20261022-073115。
			// 豁免只限本前缀:文件系统/内容键(TYPE/UUID/LABEL/USAGE/
			// PTTYPE...)仍然拒绝(见同表 partition node still carrying
			// a filesystem 腿)。
			sawPartitionEntry = true
			continue
		}
		return gateRefuse(ReasonFormatTargetNotBlank,
			"blkid observes %s=%q on %s: the target is not blank (a disk with an observable signature is never a format target)",
			key, value, device)
	}
	if sawPartitionEntry {
		// 出口 0 且全部可解释行都是自指认 + 分区簿记:blkid 证明这是
		// 分区节点且其上无任何内容签名——分区意义上的空白成立,mkfs
		// 放行(整盘意义上的空白仍以缺席终态 exit 2 为唯一词形)。
		return nil
	}
	// exit 0 而输出不含任何可解释内容:探针声称在场却不给证据——空白性
	// 证明不了,绝不放行。
	return gateRefuse(ReasonFormatTargetNotBlank,
		"blkid preflight of %s exited 0 without an interpretable export: blankness is unproven, refusing to start mkfs",
		device)
}

// 本门的只读事实缝(测试注入;生产即内核表/sysfs)。mountTable 复用
// mountprobe.go 的 /proc/self/mountinfo seam。
//
// 两处 stat 都跟随符号链接(naslo-0vl,与 nasd 侧 resolveDeviceRefByRdev
// 的 os.Stat 同语义——两世界一个词形):/dev/disk/by-id/* 是产品面的标准
// 引用形态,是指向真实设备节点的 symlink,解析必须落到目标节点的事实,
// 身份核验(st_rdev/sysfs)因此全部跑在真实节点上;swap 条目与 mountinfo
// 超块段的源路径同词形,不跟随会把占用证据解错键(跟随式才接得住)。
// 悬空 symlink 与缺席路径同词形(fs.ErrNotExist → TARGET_DEVICE_ABSENT,
// fail-closed 保持);环等病态解析错误不属 NotExist → STATE_UNREADABLE,
// 同样 fail-closed。
//
// stat 缝只服务 gate 的定位输入(naslo-ff01):preflight/spawn/probe 的
// 设备词形不由这些 stat 解析——三腿 argv 一律经 canonicalDevice
// (actions_partition.go)按 gate 锚定的 major:minor 从 sysfs uevent 派生
// 内核规范名,调用方词形永不进 exec argv。
var (
	statDeviceNode    = os.Stat
	statDeviceKeyPath = os.Stat
	sysfsBlockFile    = func(majMinor, leaf string) ([]byte, error) {
		return os.ReadFile(filepath.Join("/sys/dev/block/", majMinor, leaf))
	}
	sysfsBlockEntries = func(majMinor string) ([]os.DirEntry, error) {
		return os.ReadDir(filepath.Join("/sys/dev/block/", majMinor))
	}
	swapTableSource = func() ([]byte, error) { return os.ReadFile("/proc/swaps") }
)
