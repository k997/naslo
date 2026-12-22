package storage

// 设备→挂载目标探针(naslo-te0):把"设备引用此刻挂在哪个挂载点"
// 变成一个带 typed 拒绝词表的观察事实。旧仓 mounttarget.go(NX-0299
// S8"盲挂占位"教训)的探针形态按 naslo 词汇移植:产品链在落 fstab
// 之前必须证明设备到挂载目标存在"无歧义、可观察、有权限"的映射,
// 四拒码任一命中即拒绝,拒绝即不落 fstab、不落记录。
//
// 探针只读:不创建目录、不挂载、不写任何状态——挂载目标探针是
// 落盘前的观察腿,写只发生在 fstab 命令面(SettleMount 的调用顺序
// 钉死探针先于命令)。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"naslo/internal/errs"
)

// CodeMountTargetUnresolved 是探针拒绝的 wire 码:设备→挂载目标映射
// 未建立(拒绝原因是 typed reason token,见文件头)。
const CodeMountTargetUnresolved errs.Code = "MOUNT_TARGET_UNRESOLVED"

func init() {
	errs.Declare(CodeMountTargetUnresolved)
	errs.Define(CodeMountTargetUnresolved, 409, errs.Blocked)
}

// 探针四拒码:无证据 / 歧义 / 不可观察 / 权限。
const (
	// ReasonMountTargetNoEvidence:设备引用解析不出设备号,或挂载表
	// 没有该设备号的条目——没有证据就拒绝,不猜。
	ReasonMountTargetNoEvidence = "MOUNT_TARGET_NO_EVIDENCE"
	// ReasonMountTargetAmbiguous:同一设备号挂在多个挂载点(bind/传播/
	// 多挂载点)。探针不选"最像"的那个:歧义必须人来裁决(§4.1)。
	ReasonMountTargetAmbiguous = "MOUNT_TARGET_AMBIGUOUS"
	// ReasonMountTargetUnobservable:挂载表读不出来,或设备/目标的
	// stat 不可达(EIO 类)。读不到 = 不可观察,与"不存在"分开表达;
	// 两者都不落 fstab(fail-closed)。
	ReasonMountTargetUnobservable = "MOUNT_TARGET_UNOBSERVABLE"
	// ReasonMountTargetPermission:设备引用 lstat 或挂载点 stat 被
	// 权限挡下(EACCES/EPERM)。权限拒绝是独立证据类别:产品链面
	// 没有权限观察的事实,没有资格落盘。
	ReasonMountTargetPermission = "MOUNT_TARGET_PERMISSION"
	// ReasonMountTargetMismatch:探针解析出的挂载点与记录声明的
	// mount_point 不等(记录过期/设备换挂)——settle 拒绝,记录保持
	// PENDING,不盲改记录也不盲写 fstab。
	ReasonMountTargetMismatch = "MOUNT_TARGET_MISMATCH"
)

// MountTarget 是探针的成功产出:一个设备引用到其当前挂载点的
// 无歧义映射。DevNumber 是内核 st_rdev 的 "major:minor" 拼写(挂载
// 表匹配的键,证据身份);FSType 是挂载表报告的活跃类型(观察事实,
// 记录里的 fs_type 由登记方声明,两者不混同)。
type MountTarget struct {
	DeviceRef  string
	DevNumber  string
	MountPoint string
	FSType     string
}

// MountTableReader 是挂载表读取端:返回 /proc/self/mountinfo 的全文。
// 装配方注入真实读取;测试注入字符串 fixture(探针只消费文本,
// 不 import platform)。
type MountTableReader interface {
	ReadMountTable(ctx context.Context) (string, error)
}

// DeviceMountTargetReader 生产挂载表读取器:直读内核 /proc/self/mountinfo
// (与 internal/platform/hw 的完整观察者共享同一事实源,互不依赖)。
// 读不出(权限/proc 缺席)返回错误,由探针翻译为 typed
// MOUNT_TARGET_UNOBSERVABLE——fail closed,绝不返回空表装无事发生。
type DeviceMountTargetReader struct{}

// procMountInfoPath 是生产挂载表来源(测试经自声明端口注入,不碰此路径)。
const procMountInfoPath = "/proc/self/mountinfo"

// ReadMountTable 读取 /proc/self/mountinfo 全文。
func (DeviceMountTargetReader) ReadMountTable(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("storage: read mount table: %w", err)
	}
	raw, err := os.ReadFile(procMountInfoPath)
	if err != nil {
		return "", fmt.Errorf("storage: read mount table: %w", err)
	}
	return string(raw), nil
}

// mountProbe 是探针实例:Reader 是注入的挂载表,零全局状态。
type mountProbe struct {
	Reader MountTableReader
}

// 生产 lstat/stat 缝(包级 var,测试注入;SettleMount 经 opts 显式
// 传缝,不依赖这两个变量)。
var (
	probeLstat = os.Lstat
	probeStat  = os.Stat
)

// ProbeDeviceMountTarget 用生产缝解析设备引用→当前挂载目标(装配面
// 入口;内部走同一方法,缝显式传入)。
func ProbeDeviceMountTarget(ctx context.Context, reader MountTableReader, deviceRef string) (MountTarget, error) {
	if reader == nil {
		return MountTarget{}, errs.E(errs.CodeSchemaInvalid, "mount probe requires a mount table reader", "field", "Reader")
	}
	return (&mountProbe{Reader: reader}).ProbeDeviceMountTarget(ctx, deviceRef, probeLstat, probeStat)
}

// ProbeDeviceMountTarget 解析设备引用 → 当前挂载目标。lstat/stat
// 是注入的文件系统缝(零全局变量:探针的每个事实都来自参数——
// 测试不需要碰全局,并发安全)。coMountedRefs 是聚合设备的共同成员
// 引用(可变参;单盘链零传参零漂移):多设备文件系统(naslo-tr4p VM
// 竖切)的 by-uuid 引用按 udev 事件序指向任意一个成员,单成员 rdev
// 匹配天然带竞态(run 7/8 命中 8:0、run 11 同一世界命中 8:32,逐字
// 在案)——聚合链把闸核验过的成员集一并交予探针,匿名设备行的超块
// 段源成员按「在记录设备 ∪ 成员集之内」判定;成员此刻解析不出只是
// 不参与判定,证据缺席仍在上层 fail closed。
//
// 步骤:引用词形归一 → lstat 取 st_rdev 设备号(symlink 先展开,
// /dev/disk/by-id 形态)→ 读挂载表 → major:minor 匹配 → 唯一性判定
// → 挂载点 stat 复核可达性。任何一步的证据缺口都是 typed 拒绝。
func (p *mountProbe) ProbeDeviceMountTarget(
	ctx context.Context,
	deviceRef string,
	lstat func(string) (os.FileInfo, error),
	stat func(string) (os.FileInfo, error),
	coMountedRefs ...string,
) (MountTarget, error) {
	if p == nil || p.Reader == nil {
		return MountTarget{}, errs.E(errs.CodeSchemaInvalid, "mount probe requires a mount table reader", "field", "Reader")
	}
	ref, err := normalizeDeviceRef(deviceRef)
	if err != nil {
		return MountTarget{}, err
	}
	if lstat == nil {
		lstat = os.Lstat
	}
	if stat == nil {
		stat = os.Stat
	}
	devNumber, err := resolveDevNumber(ref, lstat)
	if err != nil {
		return MountTarget{}, err
	}
	allowed := map[string]bool{devNumber: true}
	for _, extra := range coMountedRefs {
		if extra == "" {
			continue
		}
		if key, err := resolveDevNumber(extra, lstat); err == nil {
			allowed[key] = true
		}
	}
	raw, err := p.Reader.ReadMountTable(ctx)
	if err != nil {
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetUnobservable,
			"mount table unreadable: %v", err)
	}
	targets, fsType := scanMountTableFor(raw, allowed, lstat)
	switch len(targets) {
	case 0:
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetNoEvidence,
			"device %s (%s) has no entry in the mount table", ref, devNumber)
	case 1:
	default:
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetAmbiguous,
			"device %s (%s) is mounted at %d distinct mount points %v; refusing to pick one",
			ref, devNumber, len(targets), targets)
	}
	// 观察腿的最后一站:挂载点本身必须可 stat——表说挂着而文件系统
	// 上看不到,是观察互斥;权限挡下是权限类别,二者都 fail-closed。
	if fi, err := stat(targets[0]); err != nil {
		if isPermissionError(err) {
			return MountTarget{}, mountTargetRefuse(ReasonMountTargetPermission,
				"mount point %s cannot be observed: %v", targets[0], err)
		}
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetUnobservable,
			"mount point %s is not observable (%v): the mount table and the filesystem disagree",
			targets[0], err)
	} else if !fi.IsDir() {
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetUnobservable,
			"mount point %s is not a directory (%s)", targets[0], fi.Mode())
	}
	return MountTarget{DeviceRef: ref, DevNumber: devNumber, MountPoint: targets[0], FSType: fsType}, nil
}

// resolveDevNumber 取设备引用的内核设备号:先 lstat,symlink 展开后
// 重 lstat(/dev/disk/by-id/* → 真实节点)。只接受块设备(st_rdev>0
// 且 S_ISBLK)——fstab 的字段一是块设备(或标签/UUID 引用,归装配方
// 解析),字符设备/普通文件不是挂载证据。
func resolveDevNumber(ref string, lstat func(string) (os.FileInfo, error)) (string, error) {
	fi, err := lstat(ref)
	if err != nil {
		return "", statRefusal(ref, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(ref)
		if err != nil {
			return "", statRefusal(ref, err)
		}
		fi, err = lstat(resolved)
		if err != nil {
			return "", statRefusal(resolved, err)
		}
		ref = resolved
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || sys == nil {
		return "", mountTargetRefuse(ReasonMountTargetNoEvidence,
			"device %s has no stat metadata: device identity cannot be evidenced", ref)
	}
	if fi.Mode()&os.ModeDevice == 0 || fi.Mode()&os.ModeCharDevice != 0 {
		return "", mountTargetRefuse(ReasonMountTargetNoEvidence,
			"device %s is %s, not a block device: no mount evidence", ref, fi.Mode().Type())
	}
	return devNumberFromStat(sys), nil
}

// scanMountTableFor 在挂载表全文里收集 devNumber("major:minor")的
// 全部挂载点与首个 fstype。行形如
// `22 1 8:16 / /mnt/x rw shared:1 - ext4 /dev/sdc1 rw`:字段 3 是
// major:minor,字段 5 是挂载点(八进制转义),分隔符 "-" 后第一个
// 字段是 fstype。字段不足的畸形行是观察噪声,忽略(fail-closed 在
// 上层:没有合法证据 → NO_EVIDENCE)。
//
// 第二腿(多设备文件系统,naslo-tr4p VM 竖切):btrfs 这类多设备
// 文件系统的设备号字段是匿名 0:x,成员盘只出现在超块段源路径上
// (2026-10-10 VM 实测:mkfs.btrfs raid1 经 by-uuid 挂载后,mountinfo
// 行字段 3 = 0:N,成员 8:0 只在 "-" 后源路径;internal/helper 的磁盘
// 占用门 gateFormatTargetNotInUse 第二腿同一事实形态)——源路径经
// lstat(跟随 symlink)解析 st_rdev 后复核,命中即该行的挂载点同属
// 本设备的挂载证据。源路径 stat 不可达的行是观察噪声,跳过(证据
// 缺席在上层 fail-closed,不在逐行放宽)。
func scanMountTableFor(raw string, allowed map[string]bool, lstat func(string) (os.FileInfo, error)) (targets []string, fsType string) {
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		matched := allowed[fields[2]]
		sep := -1
		for i := 4; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+1 >= len(fields) {
			continue
		}
		if !matched {
			// 匿名设备行的成员腿:超块段源路径按 st_rdev 复核。源路径在
			// fstype 之后("- <fstype> <source> <flags...>"),缺位即畸形行。
			if !strings.HasPrefix(fields[2], "0:") || sep+2 >= len(fields) {
				continue
			}
			if lstat == nil {
				lstat = os.Lstat
			}
			fi, err := lstat(fields[sep+2])
			if err != nil {
				continue
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				resolved, err := filepath.EvalSymlinks(fields[sep+2])
				if err != nil {
					continue
				}
				if fi, err = lstat(resolved); err != nil {
					continue
				}
			}
			sys, ok := fi.Sys().(*syscall.Stat_t)
			if !ok || fi.Mode()&os.ModeDevice == 0 || fi.Mode()&os.ModeCharDevice != 0 {
				continue
			}
			matched = allowed[devNumberFromStat(sys)]
		}
		if !matched {
			continue
		}
		mountPoint := unescapeMountField(fields[4])
		if !seen[mountPoint] {
			seen[mountPoint] = true
			targets = append(targets, mountPoint)
		}
		if fsType == "" {
			fsType = fields[sep+1]
		}
	}
	return targets, fsType
}

// statRefusal 把 lstat/ReadLink 类文件系统错误翻译成四拒码中的
// 一类:权限 → PERMISSION;不存在 → NO_EVIDENCE;其余 → UNOBSERVABLE。
func statRefusal(path string, err error) error {
	switch {
	case isPermissionError(err):
		return mountTargetRefuse(ReasonMountTargetPermission,
			"device reference %s cannot be observed: %v", path, err)
	case errors.Is(err, fs.ErrNotExist):
		return mountTargetRefuse(ReasonMountTargetNoEvidence,
			"device reference %s does not exist: no evidence", path)
	default:
		return mountTargetRefuse(ReasonMountTargetUnobservable,
			"device reference %s state unreadable: %v", path, err)
	}
}

// isPermissionError 判定权限类错误(含 PathError 包裹)。
func isPermissionError(err error) bool {
	return errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

// devNumberFromStat 把 st_rdev 解码为内核 "major:minor" 拼写(huge
// dev_t 编码,mountinfo 设备字段同一形式;与 platform/hw 的编码规则
// 一致,此处独立实现避免 domain→platform 依赖)。
func devNumberFromStat(sys *syscall.Stat_t) string {
	major := (sys.Rdev >> 8) & 0xfff
	major |= (sys.Rdev >> 32) & ^uint64(0xfff)
	minor := sys.Rdev & 0xff
	minor |= (sys.Rdev >> 12) & ^uint64(0xff)
	return fmt.Sprintf("%d:%d", major, minor)
}

// unescapeMountField 解码 mountinfo/fstab 路径字段的八进制转义
// (\040 空格、\011 制表、\012 换行、\134 反斜杠;内核编码)。
func unescapeMountField(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctalDigits(s[i+1:i+4]) {
			v := 0
			for j := i + 1; j < i+4; j++ {
				v = v*8 + int(s[j]-'0')
			}
			b.WriteByte(byte(v))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// isOctalDigits 判定三位八进制数字串(内核转义恒为三位)。
func isOctalDigits(s string) bool {
	if len(s) != 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '7' {
			return false
		}
	}
	return true
}

// normalizeDeviceRef 冻结设备引用形态:TrimSpace → 绝对路径 →
// 拒绝空白/控制字符(与 mount 动作族同一保守词形:空白是 fstab/
// mountinfo 生态的敌意输入)→ filepath.Clean。
func normalizeDeviceRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "device reference must not be empty", "field", "deviceRef")
	}
	if !filepath.IsAbs(ref) {
		return "", errs.E(errs.CodeSchemaInvalid, "device reference must be an absolute path",
			"field", "deviceRef", "deviceRef", ref)
	}
	for i := 0; i < len(ref); i++ {
		if c := ref[i]; c <= 0x20 || c == 0x7f {
			return "", errs.E(errs.CodeSchemaInvalid,
				"device reference %q contains whitespace or a control character", ref)
		}
	}
	return filepath.Clean(ref), nil
}

// mountTargetRefuse 构造探针的 typed 拒绝(409 Blocked,reason token
// 进 details:拒绝是决策不是传输错误)。
func mountTargetRefuse(reason, format string, args ...any) error {
	return errs.E(CodeMountTargetUnresolved, fmt.Sprintf(format, args...), "reason", reason)
}
