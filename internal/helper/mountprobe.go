package helper

// mount 目标探针（privilege.md §2：mount 目标 pre-spawn 探针）：挂载永不
// 遮蔽它没有创建的东西。目标若已是一个挂载点、是符号链接、非目录或持有
// 占位内容，一律 typed 拒绝；探针读不到也拒绝（fail-closed——看不见的
// 状态不是可以遮蔽的状态）。
//
// 已挂载判定读内核 /proc/self/mountinfo 表（第四个空白分隔字段，八进制
// 转义）；表格经 mountTable seam 注入以便测试。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// 稳定 reason token（Details["reason"]）：pre-spawn 拒绝的封闭词表。
const (
	ReasonStateUnreadable      = "STATE_UNREADABLE"
	ReasonTargetSymlink        = "MOUNT_TARGET_SYMLINK"
	ReasonTargetNotDirectory   = "MOUNT_TARGET_NOT_DIRECTORY"
	ReasonTargetShadowedMount  = "MOUNT_TARGET_SHADOWED_MOUNT"
	ReasonTargetShadowsContent = "MOUNT_TARGET_SHADOWS_CONTENT"
	ReasonTargetNotMounted     = "TARGET_NOT_MOUNTED"
	ReasonTargetNotManaged     = "TARGET_NOT_MANAGED"
	ReasonTargetIdentityDrift  = "MOUNT_TARGET_IDENTITY_DRIFT"
	ReasonPathNotAbsolute      = "PATH_NOT_ABSOLUTE"
	ReasonPathForbiddenChars   = "PATH_FORBIDDEN_CHARS"
	ReasonPathSymlink          = "PATH_COMPONENT_SYMLINK"
	ReasonPathNotRegularFile   = "PATH_NOT_REGULAR_FILE"
	ReasonPathNotInAllowedRoot = "PATH_NOT_IN_ALLOWED_ROOT"
	ReasonRootUnprotected      = "ROOT_UNPROTECTED"
	ReasonOptionUnknown        = "OPTION_UNKNOWN"
	ReasonFSTypeUnknown        = "FS_TYPE_UNKNOWN"
	ReasonModeUnsafe           = "MODE_UNSAFE"
	ReasonWriteFailed          = "WRITE_FAILED"
	ReasonVerifyFailed         = "VERIFY_FAILED"
	ReasonDirSyncUnproven      = "DIR_FSYNC_UNPROVEN"
	ReasonSpawnFailed          = "SPAWN_FAILED"
)

// mountTargetState 是目标的一次探针观察。零值 = 缺席的目标（mount 自己
// 会在缺席处落地，什么也不遮蔽）。
type mountTargetState struct {
	exists    bool
	isSymlink bool
	isDir     bool
	empty     bool
	mounted   bool
}

// mountTable 是 /proc/self/mountinfo 的读取 seam（测试注入假表）。
var mountTable = func() ([]byte, error) {
	return os.ReadFile("/proc/self/mountinfo")
}

// probeMountTarget 观察目标真实状态：Lstat 判存在/种类，有界 readdir 判
// 占位内容，mountinfo 判已是挂载点。任何读失败都是错误——调用方
// fail-closed 拒绝。
func probeMountTarget(path string) (mountTargetState, error) {
	st := mountTargetState{}
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, err
	}
	st.exists = true
	if fi.Mode()&os.ModeSymlink != 0 {
		st.isSymlink = true
		return st, nil
	}
	if !fi.IsDir() {
		return st, nil
	}
	st.isDir = true
	entries, err := os.ReadDir(path)
	if err != nil {
		return st, err
	}
	st.empty = len(entries) == 0
	mounted, err := pathIsMountpoint(path)
	if err != nil {
		return st, err
	}
	st.mounted = mounted
	return st, nil
}

// gateMountTarget 是 mount 动作的 pre-spawn 门：按"遮蔽即拒绝"的矩阵
// 裁决探针结果，拒绝 token 见各分支。
func gateMountTarget(target string) error {
	st, err := probeMountTarget(target)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"mount target %q state unreadable: %v (a target the helper cannot see is a target it must not shadow)", target, err)
	}
	switch {
	case st.isSymlink:
		return gateRefuse(ReasonTargetSymlink,
			"mount target %q is a symlink; the recorded target is not the real directory", target)
	case st.exists && !st.isDir:
		return gateRefuse(ReasonTargetNotDirectory,
			"mount target %q exists and is not a directory", target)
	case st.mounted:
		return gateRefuse(ReasonTargetShadowedMount,
			"mount target %q is itself a mount point; mounting would shadow it", target)
	case st.exists && !st.empty:
		return gateRefuse(ReasonTargetShadowsContent,
			"mount target %q holds placeholder content; mounting would shadow it", target)
	}
	return nil
}

// gateMountAddTarget 是 mount.add 的管理根围栏门（与 gateUmountTarget
// 同一 posture）：目标必须严格位于本部署声明的 NAS 管理挂载根内——被
// 攻破的调用方（已过身份门的 Manager）不能令 root 把任意设备挂到管理
// 树外的任意宿主目录（遮蔽 /etc 等；agg 族 gateAggMountpoint 同一威胁
// 模型同一裁决）。词形判定与 pathInManagedRoots 的 Clean 后前缀语义
// 一致；符号链接/非目录/既有挂载点/占位内容的防遮蔽矩阵由后续
// gateMountTarget 探针把守，本门只钉位置。
func gateMountAddTarget(target string, managedRoots []string) error {
	if !pathInManagedRoots(target, managedRoots) {
		return gateRefuse(ReasonTargetNotManaged,
			"mount target %q is outside the managed mount roots %v; the helper only mounts inside the roots it manages", target, managedRoots)
	}
	return nil
}

// gateUmountTarget 是 umount 动作的 pre-spawn 门：目标必须属于本部署
// 声明的 NAS 管理挂载根（naslo-fb5q——无围栏的 umount 可卸任意活动挂载
// 点，含 /、/boot 等系统挂载；围栏把可卸目标收窄到 Naslo 自身管理的
// 挂载集，缺根注册的动作根本不开放），且当前就是一个活动挂载点——对
// 非挂载点的 umount 是调用方的 bug，不是子进程的活。
func gateUmountTarget(target string, managedRoots []string) error {
	if !pathInManagedRoots(target, managedRoots) {
		return gateRefuse(ReasonTargetNotManaged,
			"umount target %q is outside the managed mount roots %v; the helper only unmounts mounts it manages", target, managedRoots)
	}
	mounted, err := pathIsMountpoint(target)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"umount target %q state unreadable: %v", target, err)
	}
	if !mounted {
		return gateRefuse(ReasonTargetNotMounted,
			"umount target %q is not an active mount point", target)
	}
	return nil
}

// pathInManagedRoots 报告 path 是否严格位于至少一个管理根之内（双方
// Clean 后按「根前缀 + 路径分隔符」判定——与领域侧 normalizeSpaceMountPath
// 的钉法同形：等于根本身、根外路径与 ../ 穿越一律不算）。挂载点是目录
// 树位置，比较在 Clean 后的词形上进行，umount(8) 自己也会解析 ..。
func pathInManagedRoots(path string, roots []string) bool {
	clean := filepath.Clean(path)
	for _, root := range roots {
		if strings.HasPrefix(clean, filepath.Clean(root)+"/") {
			return true
		}
	}
	return false
}

// pathIsMountpoint 按 /proc/self/mountinfo 报告 path 是否活动挂载点。
func pathIsMountpoint(path string) (bool, error) {
	entry, err := findMountinfoEntry(path)
	if err != nil {
		return false, err
	}
	return entry != nil, nil
}

// mountinfoEntry 是 mountinfo 表中一个活动挂载条目的读回事实：mnt_dir
// 词形匹配调用方路径，字段 3 的 maj:min 是所挂文件系统的内核设备号。
type mountinfoEntry struct {
	devMajor int
	devMinor int
}

// findMountinfoEntry 在 mountinfo 表中找挂载点词形等于 path 的活动条目。
// 返回 (nil, nil) = 表可读而词形缺席（已证明缺席——verifyUnmountedTarget
// 的成功终态）。条目设备字段解不出 maj:min 是表本身不可信，fail-closed
// 上抛（门与读回都对读不全的表不认账）。
func findMountinfoEntry(path string) (*mountinfoEntry, error) {
	raw, err := mountTable()
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		// 字段 1..4 是 id，字段 5 是挂载点（八进制转义）。
		fields := strings.SplitN(line, " ", 6)
		if len(fields) < 5 {
			continue
		}
		if unescapeMountinfo(fields[4]) != path {
			continue
		}
		major, minor, ok := parseMountinfoDev(fields[2])
		if !ok {
			return nil, fmt.Errorf("mountinfo entry for %q carries an unusable device field %q", path, fields[2])
		}
		return &mountinfoEntry{devMajor: major, devMinor: minor}, nil
	}
	return nil, nil
}

// parseMountinfoDev 解析 mountinfo 字段 3 的 "maj:min" 词形。
func parseMountinfoDev(s string) (int, int, bool) {
	maj, min, ok := strings.Cut(s, ":")
	if !ok {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(maj)
	minor, err2 := strconv.Atoi(min)
	if err1 != nil || err2 != nil || major < 0 || minor < 0 {
		return 0, 0, false
	}
	return major, minor, true
}

// unescapeMountinfo 解码内核 mountinfo 路径字段的八进制转义（\040 空格、
// \011 制表、\012 换行、\134 反斜杠）。
func unescapeMountinfo(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// mountTargetIdentity 是一个目录的内核身份 (dev,ino[,btime])：no-follow
// 走链后 Fstat 的读回事实,加 statx 诞生时间(naslo-6tbiy:ext4 快速
// inode 复用下 dev+ino 判同会把换入目录误认锚定目录,btime 是第二半边;
// 不报 btime 的文件系统为 0,sameAs 对 0 按既有 dev+ino 落回)。mount.add
// 门期锚定目标身份、效应后重走比对（naslo-yp2s）；两值都来自 helper
// 自身进程的同一内核视图，可比。
type mountTargetIdentity struct {
	Dev   uint64
	Ino   uint64
	Btime int64
}

// sameAs 报告两次身份观察是否同一目录:dev+ino 相同,且两侧都有 btime
// 时 btime 也必须相同(0 = 未知半边,永不构成失配)。
func (id mountTargetIdentity) sameAs(anchored mountTargetIdentity) bool {
	if id.Dev != anchored.Dev || id.Ino != anchored.Ino {
		return false
	}
	if id.Btime != 0 && anchored.Btime != 0 && id.Btime != anchored.Btime {
		return false
	}
	return true
}

// no-follow 走链的两种可分类终态（哨兵）：缺席与符号链接组件。其余失败
// 原样上抛。分类是调用方的裁决料——门期锚定把缺席放行（现行为）、把
// 符号链接 typed 拒绝；效应后重走把一切失败都折 UNCERTAIN。
var (
	// errMountTargetAbsent：任一组件 ENOENT，目标词形当前不指向任何
	// 目录（挂载会确定性失败，什么也不遮蔽）。
	errMountTargetAbsent = errors.New("mount target path is absent")
	// errMountTargetSymlink：任一组件是符号链接（O_NOFOLLOW 拒绝跟随；
	// ELOOP/ENOTDIR 漂移词形由 isSymlinkComponent 钉死，naslo-2q1x）。
	// 门刚按 Lstat 观察过非符号链接的形状再见到它 = 门与锚定之间世界
	// 变过——TOCTOU 形状。
	errMountTargetSymlink = errors.New("mount target path component is a symlink")
)

// anchorMountTarget 是 mount.add 门期的身份锚定（naslo-yp2s）：目标词形
// 经 no-follow 走链解析时返回 (dev,ino)，随 Plan 传给 prespawn 重验腿与
// observe 腿比对。目标缺席返回 (nil, nil)——保持门语义（缺席目标放行，
// 效应后仅 mountinfo 词形核对；缺席目标的身份钉死需产品裁决，票面未裁，
// 不动）。走链发现符号链接组件 = 门观察之后世界变过，pre-spawn typed
// 拒绝（零效应、确定性，调用方以新鲜观察重试）；其余走链失败按
// fail-closed 拒绝——helper 走不动的目标是它不得遮蔽的目标。
func anchorMountTarget(target string) (*mountTargetIdentity, error) {
	id, err := walkTargetIdentity(filepath.Clean(target))
	switch {
	case err == nil:
		return id, nil
	case errors.Is(err, errMountTargetAbsent):
		return nil, nil
	case errors.Is(err, errMountTargetSymlink):
		return nil, gateRefuse(ReasonPathSymlink,
			"mount target %q grew a symlink component after the shadow gate observed it: %v (the gated shape is gone; refusing to mount through it)", target, err)
	default:
		return nil, gateRefuse(ReasonStateUnreadable,
			"mount target %q state unreadable while anchoring its identity: %v (a target the helper cannot walk is a target it must not shadow)", target, err)
	}
}

// mountIdentityWalk 是身份走链的注入缝（naslo-yp2s 重验腿的钉测注入：
// 替身按序返回不同身份驱动「门后换靶」，不真 mount；nil = 生产实现）。
// 锚定与重验两条腿共用同一缝——替身按呼叫序分歧即两次 stat 身份分歧。
var mountIdentityWalk func(path string) (*mountTargetIdentity, error)

// walkTargetIdentity 经缝分发身份走链（nil = 生产 no-follow 走链）。
func walkTargetIdentity(target string) (*mountTargetIdentity, error) {
	if mountIdentityWalk != nil {
		return mountIdentityWalk(target)
	}
	return walkMountTargetIdentity(target)
}

// verifyMountTargetIdentity 是 mount.add 的效应前身份重验腿（naslo-yp2s
// 最小收口）：门期锚定的 (dev,ino) 在 spawn 启动前 no-follow 重走目标词
// 形，核对解析落点仍是门期那一个目录——门放行的世界必须仍是它放行时的
// 世界。任何漂移都在效应前确定性 typed 拒绝，零 spawn（遮蔽即拒绝的门
// 在换靶后不许再放行）：组件缺席/同型替换 = MOUNT_TARGET_IDENTITY_DRIFT、
// 符号链接组件 = PATH_COMPONENT_SYMLINK（与门期锚定同词）、其余走链失败
// = STATE_UNREADABLE（fail-closed——重验走不动就绝不 spawn）。锚定缺席
// （门期目标缺席）保持门语义：无身份可验，效应前不重验（其换靶形状由
// 效应后读回的词形核对兜底）。
//
// 残余窗（如实陈述）：本腿把「门→效应」竞窗收口到「重验→fork/exec」
// ——重验通过后、mount(8) 经 VFS 解析路径串之前仍有一次内联竞窗，攻击
// 者须在该窗内完成换靶。根治（fd 锚定 + /proc/self/fd 挂载点实参，门与
// 效应解析同一 inode）归票面①，待 spawn 面 fd 继承与 VM 实机验证后
// 收口；效应后读回腿（verifyMountedTarget）对一切可观察分歧继续不认账。
func verifyMountTargetIdentity(target string, anchored *mountTargetIdentity) error {
	if anchored == nil {
		return nil
	}
	clean := filepath.Clean(target)
	walked, err := walkTargetIdentity(clean)
	switch {
	case err == nil:
	case errors.Is(err, errMountTargetAbsent):
		return gateRefuse(ReasonTargetIdentityDrift,
			"mount target %q vanished after the shadow gate observed it: the gated shape is gone (the mount would land on whatever appears at the wordform, not the gated directory)", target)
	case errors.Is(err, errMountTargetSymlink):
		return gateRefuse(ReasonPathSymlink,
			"mount target %q grew a symlink component after the shadow gate observed it: %v (mount(8) would follow it; refusing before the effect)", target, err)
	default:
		return gateRefuse(ReasonStateUnreadable,
			"mount target %q state unreadable while re-verifying its gated identity before the effect: %v (a target the helper cannot re-walk is a target it must not mount)", target, err)
	}
	if !walked.sameAs(*anchored) {
		return gateRefuse(ReasonTargetIdentityDrift,
			"mount target %q walks to dev=%d ino=%d, not the gated identity (dev=%d ino=%d): the target was replaced after the gate (mount(8) resolves the path string and would land on the replacement)", target, walked.Dev, walked.Ino, anchored.Dev, anchored.Ino)
	}
	return nil
}

// verifyMountedTarget 是 mount.add 的效应后读回腿（写后必观察，
// naslo-yp2s）：mount(8) 以路径字符串把目标重解析一次——门与效应之间
// 的任何换靶都不被本设计阻止（路径串 spawn 的固有极限），但一切可观察
// 分歧在此永不认证：
//
//	(a) mountinfo 必须含目标词形（Clean 后）的活动挂载条目——条目缺席 =
//	    挂载落在了别处（换靶符号链接的解析落点）或已被卸下，不认账；
//	(b) 门期锚定了目标身份（目标在场且为目录）时，no-follow 重走目标
//	    词形：走链失败（组件缺席/符号链接）不认账；走到的身份与锚定相等
//	    = 词形仍解析到门期那一个目录，认账；不等而走链落点的设备号与
//	    mountinfo 条目记录的所挂文件系统（maj:min）相符 = 词形解析进
//	    恰是表所记录的那次挂载（挂载已覆盖词形路径），认账；两者都不
//	    成立 = 观察到的路径与记录到的挂载互相矛盾，不认账。
//
// 生产语义钉死：真挂载覆盖目标词形路径后，被覆盖目录的身份从词形不可达
// （无 pre-held fd 的固有盲区），重走落点恒为所挂文件系统根——设备对应
// 腿即为此设（st_dev 经 glibc huge 编码解出的 maj:min 与 mountinfo 字段
// 3 同源，df/findmnt 同款对应；VM 实机核对项见票面）。同型替换叶目录且
// 挂载确落在词形路径的场合在效应后不可证伪——根治归 fd 锚定（票面①）。
// 表读不到同样不认账。返回的错误由 execute 折成 INVOCATION_UNCERTAIN
// （效应可能已落地，调用方先观察，绝不盲重试）。
//
// 核对按 Clean 后词形进行（mountinfo 记录内核规范化路径，尾斜杠/重复
// 分隔符的调用方词形必须先归一）。已知诚实降级的角落：目标的中间组件
// 含符号链接时，内核表记录的是解析后路径，与调用方词形不等——(a) 即
// 不认账（不做 EvalSymlinks 一类的效应后重解析——那会把「目标被换成
// 指向 /etc 的符号链接」的换靶也解析成内核表里的换靶路径，读回就永远
// 认账了，本腿失效）。
func verifyMountedTarget(target string, anchored *mountTargetIdentity) error {
	clean := filepath.Clean(target)
	entry, err := findMountinfoEntry(clean)
	if err != nil {
		return fmt.Errorf("mount table unreadable after mount(8) exited 0 (the effect may have landed; re-observe before any retry): %v", err)
	}
	if entry == nil {
		return fmt.Errorf("target %q is not an active mount point in the mount table after mount(8) exited 0: the mount may have landed at a swapped location, the path wordform may not match the kernel's canonical one, or it was unmounted before read-back; re-observe before any retry", target)
	}
	if anchored == nil {
		return nil
	}
	walked, err := walkMountTargetIdentity(clean)
	if err != nil {
		return fmt.Errorf("target %q no longer walks without symlinks to a directory after mount(8) exited 0: %v (the mount may have landed at a swapped location; re-observe before any retry)", target, err)
	}
	if walked.sameAs(*anchored) || walked.deviceMatches(entry.devMajor, entry.devMinor) {
		return nil
	}
	return fmt.Errorf("target %q walks to dev=%d ino=%d, which is neither the gated identity (dev=%d ino=%d) nor the filesystem recorded for its mountinfo entry (%d:%d): the observed path and the recorded mount disagree; re-observe before any retry",
		target, walked.Dev, walked.Ino, anchored.Dev, anchored.Ino, entry.devMajor, entry.devMinor)
}

// verifyUnmountedTarget 是 mount.remove 的效应后读回腿（写后必观察，
// naslo-2h61k，与 mount.add 的 observe 腿对称）：umount(8) 退出 0 后按
// mountinfo 核对目标词形确已不再是活动挂载点。表读不到不认账（效应可能
// 已落地，结果不明）；表仍记录目标不认账（退出 0 与内核表冲突——竞态
// 重挂或收敛未至，先观察，绝不盲重试）；词形缺席 = 已证明缺席，umount
// 的成功终态。同一事实在两个相位是两种词形：门相位缺席是 typed 拒绝
// （TARGET_NOT_MOUNTED——对非挂载点 umount 是调用方的 bug），效应后
// 相位缺席恰是期望事实。核对按 Clean 后词形（verifyMountedTarget 同法）。
// 残余（诚实边界）：门与效应之间目标被换靶时，umount(8) 按名解析可能
// 作用于解析落点——本读回只能证明「词形已不在表中」，证明不了「卸的就
// 是门期那个挂载」；管理根围栏把可卸目标收窄到部署自有的挂载集，根治归
// fd 锚定（naslo-yp2s 票面①，同族未收口的同一极限）。
func verifyUnmountedTarget(target string) error {
	mounted, err := pathIsMountpoint(filepath.Clean(target))
	if err != nil {
		return fmt.Errorf("mount table unreadable after umount(8) exited 0 (the effect may have landed; re-observe before any retry): %v", err)
	}
	if mounted {
		return fmt.Errorf("target %q is still an active mount point after umount(8) exited 0: the unmount may have raced a remount or the table may not have converged; re-observe before any retry", target)
	}
	return nil
}

// validateMountPath 是 mount/umount 路径的词形门（比后端更保守的名称
// 校验，privilege.md §2）：必须绝对；拒绝 NUL、ASCII 控制字符与空白
// （argv 选项伪装由绝对路径+直接 argv 数组排除，空白路径对 mountinfo
// 与 fstab 生态都是敌意输入）。
func validateMountPath(path, field string) error {
	if path == "" {
		return gateRefuse(ReasonPathNotAbsolute, "%s is empty", field)
	}
	if !strings.HasPrefix(path, "/") {
		return gateRefuse(ReasonPathNotAbsolute, "%s %q must be an absolute path", field, path)
	}
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c == 0 || c < 0x20 || c == ' ' {
			return gateRefuse(ReasonPathForbiddenChars,
				"%s %q contains a NUL, control or whitespace byte", field, path)
		}
	}
	return nil
}
