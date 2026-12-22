package webdav

// 数据面目录边界(naslo-0t4.4;naslo-uvhn 重裁决;docs/architecture.md
// §5.2:「Provider 必须在真实数据面落实共享边界、权限与逃逸限制;纳管
// 前识别危险链接/嵌套挂载并验证所选后端的限制能力。无法落实所承诺边
// 界时不能开放」)。
//
// 为什么必须有本文件:x/net/webdav 的默认 Dir 实现的文档逐字承认
// "Dir does not prevent traversal of symbolic links within its directory
// tree, including links that reference locations outside of the tree"——
// 默认后端不满足 §5.2 的边界承诺,直接开放即 fail-open。
//
// 边界的实现(naslo-uvhn:openat2 fd 锚定,替换旧的 Lstat 逐段预检):
//
//   - 旧实现残余窗口:Lstat 预检与真实 open 之间,中间目录组件被并发替
//     换为指向 mount 根外的 symlink 即逃逸(O_NOFOLLOW 只保护末段),且
//     无跨挂载点(st_dev)复验——注册后新挂进 mount 子树的嵌套挂载会被
//     正常 Serve,与 files 域(internal/domain/files/datapath.go 的 fd
//     锚定逐段 openat + st.Dev 复验)判定分裂。files 域是产品内部视图
//     语义,与宿主路径数据面不共用,不 import;本文件与其同语义独立
//     实现。
//   - root 是构造期打开并钉扎的目录 fd(O_NOFOLLOW:symlink 根拒绝装
//     载);此后一切动词都是相对该 fd 的 openat2 解析,路径字符串永不
//     参与对象解析。构造即探测 openat2 能力,缺席(ENOSYS/EINVAL,
//     Linux<5.6)时该 mount typed 拒绝装载——fail-closed,不回落 Lstat
//     预检:预检与真实 syscall 之间的窗口正是本票要消灭的,回落等于
//     保留漏洞(诚实降级,原则 5/7)。
//   - 全部解析一次 syscall 原子完成:openat2(RESOLVE_BENEATH|
//     RESOLVE_NO_SYMLINKS|RESOLVE_NO_XDEV)。BENEATH 拒绝对路径与
//     ".." 逃逸;NO_SYMLINKS 拒链中与末段 symlink(补全 O_NOFOLLOW 只
//     保护末段的缺口);NO_XDEV 拒跨挂载点——嵌套挂载(含注册后竞态
//     新挂进的)不再被 Serve,协议面上与 files 域 MOUNT_BOUNDARY 同判
//     定轴。
//   - RemoveAll 不用 os.RemoveAll(它不检查 st_dev,会穿越嵌套挂载删
//     除其下内容):自研 no-xdev 遍历。先整树预扫,子树内存在挂载点 →
//     typed 拒绝并折叠 404,零触碰(不做半删除);删除期逐条 openat2
//     重新分类,扫描与删除之间竞态进入的挂载点在触达处同样拒绝。
//   - 末段 symlink 语义与旧版一致:协议面不可见(404)、创建穿透拒绝、
//     删除/改名落在链接条目本身(unlink/rename 不跟随——用户自建链接
//     必须可清理,目标永不受伤)。
//   - 根自身不暴露为可建/可删/可改名对象(typed 拒绝)。
//   - 错误折叠纪律不变:拒绝对协议面一律 404 不可见(ELOOP/ENOTDIR/
//     EXDEV/ENOENT → os.ErrNotExist),不泄露边界形状。
//
// 并发竞态腿(换中间目录为 symlink)在本实现下不存在可命中的预检窗口:
// 解析与打开是同一次 syscall,约束由内核原子执行。该腿不以扩大超时的伪
// 竞态测试伪装;VM 实机竖切(并发 rename→symlink 打 GET/PUT 断言永不
// 触达哨兵)按票 naslo-uvhn 验收 2 登记 tests/vm 后续。

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"
	"syscall"

	"golang.org/x/net/webdav"
	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// resolveBelow 是全部动词共享的 openat2 解析约束(naslo-uvhn):三旗
// 合取即边界承诺的内核形态——BENEATH(不逃出锚)、NO_SYMLINKS(不穿
// 链接)、NO_XDEV(不跨挂载点)。
const resolveBelow = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV

// openat2Fn 是 openat2 的装配缝:生产 = unix.Openat2;测试注入
// ENOSYS/EINVAL 钉"内核无 openat2 时构造期 typed 拒绝"的 fail-closed
// 形状(内核依赖失败面,单测无法用真实内核复现)。
var openat2Fn = unix.Openat2

// boundedFS 是 no-follow、no-xdev 的 webdav.FileSystem:root 之下一切
// 解析不得穿过 symlink、不得跨出 root 所在挂载点。
//
// root fd 的生命周期:钉扎 fd 由 *os.File 承载,随代际(Server)可达性
// 存续;换代/停止后由 os.File 的 finalizer 收回。不在 Stop 时显式关闭
// 是裁决:control 的失败恢复腿会把退场代际重新 Start(restorePrevious
// Generation),Stop 关 fd 会杀死可恢复性;finalizer 保证代际不可达后
// fd 最终回收,不无限累积。
type boundedFS struct {
	root    *os.File // 拥有锚 fd(关闭与 finalizer 卫生由它承担)
	fd      int      // 锚 fd 的裸值(openat2 的 dirfd)
	rootDev uint64   // 锚所在设备(fstat on fd;末段 *at 动词的 dev 预检用)
}

// newBoundedFS 构造一个以 root 为界的文件系统(root 由装配层解析:渲
// 染输入的宿主绝对路径)。构造即钉扎 + 探测:root 打不开(缺失/非目录
// /symlink/无权限)或内核无 openat2 都 typed 拒绝——装载期失败,不产
// 生半个文件系统面(原则 7:能力不完整就拒绝)。
func newBoundedFS(root string) (boundedFS, error) {
	// 锚:O_NOFOLLOW 只作用于末段(root 自身);锚以上的路径属装配层
	// 解析范围,与 files 域 OpenRoot 同款立场。
	f, err := os.OpenFile(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return boundedFS{}, mapRootOpenErr(err)
	}
	fd := int(f.Fd())
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		f.Close()
		return boundedFS{}, errs.E(errs.CodeInternal,
			"webdav: the mount root opened but would not stat for identity pinning", "cause", err.Error())
	}
	// openat2 能力探测:解析一次 "."(最小可见面)。ENOSYS/EINVAL =
	// 内核无 openat2(Linux<5.6)→ fail-closed 拒绝装载,绝不回落
	// Lstat 预检(见文件头)。探测 fd 即刻关闭。
	probeFd, err := openat2Fn(fd, ".", &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: resolveBelow,
	})
	if err != nil {
		f.Close()
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
			return boundedFS{}, errs.E(errs.CodeUnsupported,
				"webdav: this kernel has no openat2 (Linux < 5.6); the bounded data face refuses to load without it (fail-closed; no Lstat-preflight fallback)",
				"reason", "KERNEL_NO_OPENAT2")
		}
		return boundedFS{}, errs.E(errs.CodeInternal,
			"webdav: the openat2 capability probe on the mount root failed", "cause", err.Error())
	}
	_ = unix.Close(probeFd)
	return boundedFS{root: f, fd: fd, rootDev: st.Dev}, nil
}

// mapRootOpenErr 把锚打开失败折成 typed 装载拒绝(词形与 files 域
// mapOpenErring 同轴;错误文本不携带宿主路径)。
func mapRootOpenErr(err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOENT, syscall.ENOTDIR:
			return errs.E(errs.CodeNotFound,
				"webdav: the mount root does not exist as a directory and cannot be pinned", "cause", errno.Error())
		case syscall.ELOOP:
			return errs.E(errs.CodeUnsupported,
				"webdav: the mount root is a symlink and is refused as a boundary anchor (O_NOFOLLOW)", "cause", errno.Error(), "reason", "SYMLINK")
		case syscall.EACCES, syscall.EPERM:
			return errs.E(errs.CodePermissionDenied,
				"webdav: the mount root cannot be opened for pinning", "cause", errno.Error())
		}
	}
	return errs.E(errs.CodeInternal,
		"webdav: the mount root could not be pinned", "cause", err.Error())
}

// anchor 是 openat2 的 dirfd 提取(零值防御:不经 newBoundedFS 构造的
// boundedFS 没有锚,typed 内部错误,不空指针)。同时复验锚对象的存活性:
// fstat 锚 fd 自身,nlink==0 表示根目录已被 unlink(装配后被外力删除)
// ——fd 钉扎会替已 unlink 的 inode 续命,服务它是伪装健康(写进去的数
// 据无路径可达,无人再能读到);数据面事实是"共享已消失",一切动词如
// 实 404。观测读 fd 本身:无路径重新解析、无预检窗口(与逃逸面同一
// 原子轴,不是退回 Lstat)。
func (b boundedFS) anchor() (int, error) {
	if b.root == nil {
		return -1, errs.E(errs.CodeInternal,
			"webdav: bounded filesystem carries no pinned root (constructed outside newBoundedFS)")
	}
	var st unix.Stat_t
	if err := unix.Fstat(b.fd, &st); err != nil {
		return -1, err
	}
	if st.Nlink == 0 {
		return -1, os.ErrNotExist
	}
	return b.fd, nil
}

// relUnder 把(已验证的)段列表折成 openat2 的相对路径;根自身用
// ".":openat2 拒收空串(ENOENT),而 "." 在三旗约束下等价于锚自身。
func relUnder(comps []string) string {
	if len(comps) == 0 {
		return "."
	}
	return strings.Join(comps, "/")
}

// segments splits a webdav name (slash-cleaned, absolute per the handler
// contract) into validated components. path.Clean runs first, so traversal
// shapes ("..", ".") normalize away inside the bounded namespace — they can
// never survive as segments, only ever re-anchor under root. NUL is refused
// outright (no fs call accepts it); a post-clean "." / ".." segment is
// impossible by construction and refused as defense-in-depth.
func segments(name string) ([]string, error) {
	if strings.ContainsRune(name, '\x00') {
		return nil, errs.E(errs.CodeSchemaInvalid, "path carries NUL", "name", name)
	}
	clean := path.Clean("/" + name)
	if clean == "/" {
		return nil, nil
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"path carries a dot or empty segment after cleaning", "name", name)
		}
	}
	return parts, nil
}

// openBelow 在锚之下一次 syscall 原子解析 rel 并打开(flags 是 openat2
// 的旗集;mode 仅在 O_CREAT 时生效)。约束见 resolveBelow:ELOOP(任
// 一段 symlink)、EXDEV(逃逸形状或挂载边界)、ENOTDIR(中段非目录)、
// ENOENT(缺失)由调用方按动词折叠。
func (b boundedFS) openBelow(rel string, flags uint64, mode uint32) (int, error) {
	fd, err := openat2Fn(b.fd, rel, &unix.OpenHow{Flags: flags, Mode: uint64(mode), Resolve: resolveBelow})
	if err != nil {
		return -1, err
	}
	return fd, nil
}

// openParentUnder 解析 name 的父链并打开父目录 fd(调用方负责关闭);
// 根级条目的父链是锚自身(".")。
func (b boundedFS) openParentUnder(comps []string) (int, error) {
	fd, err := b.openBelow(relUnder(comps), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	return fd, nil
}

// invisible folds every refused shape into the one error the handler maps
// to 404: ELOOP (any symlink component under RESOLVE_NO_SYMLINKS),
// ENOTDIR (the imagined directory shape does not exist in the bounded
// namespace — a file sits where the path expects a directory) and EXDEV
// (openat2's refusal for escape shapes and mount-boundary crossings under
// RESOLVE_BENEATH|RESOLVE_NO_XDEV — nested mounts read as "not here", the
// same adjudication axis as the files domain's MOUNT_BOUNDARY, folded so
// the boundary never leaks its shape) all read as "this shape is not here".
// ENOENT needs no folding: syscall.Errno already answers Is(os.ErrNotExist).
func invisible(err error) error {
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EXDEV) {
		return os.ErrNotExist
	}
	return err
}

// finalCrossesMount 对末段做挂载点预检(给不经 openat2 解析末段的
// *at 动词:mkdirat/renameat 的内核结局是 EEXIST/EBUSY,会把不可见的
// 挂载点暴露为"这里有个东西";预检把同形状折成 404)。ENOENT 放行,
// 让动词自身的 ENOENT 语义保持不变。
func (b boundedFS) finalCrossesMount(parentFd int, name string) error {
	var st unix.Stat_t
	if err := unix.Fstatat(parentFd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	if st.Dev != b.rootDev {
		return os.ErrNotExist
	}
	return nil
}

// --- RemoveAll 的 no-xdev 遍历 -------------------------------------------
//
// os.RemoveAll 不检查 st_dev,会穿越嵌套挂载删除其下内容——不能用于本
// 边界。自研遍历的形状(naslo-uvhn):
//
//   - classify:每一条目一次 openat2(O_DIRECTORY)分类——成功即同挂载
//     真实目录(内核 NO_XDEV 已原子排除跨界);ENOTDIR 普通文件;
//     ELOOP symlink 条目;ENOENT 竞态消失;EXDEV 挂载点。
//   - 预扫(scanEntry):整树分类,EXDEV → 全单拒绝(折叠 404),删除
//     零触碰——不做"删了一半才撞上边界"的半删除。
//   - 删除(removeEntry):目录先递归后 rmdir;文件与 symlink 走
//     unlinkat(落在条目本身,永不跟随);扫描与删除之间竞态进入的挂
//     载点在触达处同样 EXDEV 拒绝。

// scanEntry 预扫 dirFd 下 name 起的子树:任何挂载点(EXDEV)→ typed
// 拒绝(404);文件/symlink/已消失无子树,放行。
func (b boundedFS) scanEntry(dirFd int, name string) error {
	fd, err := openat2Fn(dirFd, name, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: resolveBelow,
	})
	if err != nil {
		if errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOENT) {
			return nil
		}
		return invisible(err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := b.scanEntry(int(f.Fd()), n); err != nil {
			return err
		}
	}
	return nil
}

// removeEntry 删除 dirFd 下 name 这一条目(目录递归)。ENOENT 竞态消失
// 按已完成(os.RemoveAll 语义);EXDEV 是删除期撞上(竞态进入的)挂载
// 点,同样拒绝。
func (b boundedFS) removeEntry(dirFd int, name string) error {
	fd, err := openat2Fn(dirFd, name, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: resolveBelow,
	})
	if err != nil {
		switch {
		case errors.Is(err, unix.ENOTDIR), errors.Is(err, unix.ELOOP):
			return unix.Unlinkat(dirFd, name, 0)
		case errors.Is(err, unix.ENOENT):
			return nil
		default:
			return invisible(err)
		}
	}
	f := os.NewFile(uintptr(fd), name)
	names, err := f.Readdirnames(-1)
	if err != nil {
		f.Close()
		return err
	}
	childFd := int(f.Fd())
	for _, n := range names {
		if err := b.removeEntry(childFd, n); err != nil {
			f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return unix.Unlinkat(dirFd, name, unix.AT_REMOVEDIR)
}

// --- webdav.FileSystem ---------------------------------------------------

// Mkdir creates a directory. The parent chain resolves atomically under the
// anchor (openat2); the final component is created by mkdirat, which never
// follows a final symlink (an existing link yields EEXIST — nothing is
// created through it). A mountpoint as the final name reads as invisible
// (404), not EEXIST: the boundary does not leak that something sits there.
func (b boundedFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	if _, err := b.anchor(); err != nil {
		return err
	}
	comps, err := segments(name)
	if err != nil {
		return err
	}
	if len(comps) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "the mount root itself is never created", "name", name)
	}
	parentFd, err := b.openParentUnder(comps[:len(comps)-1])
	if err != nil {
		return invisible(err)
	}
	defer unix.Close(parentFd)
	final := comps[len(comps)-1]
	if err := b.finalCrossesMount(parentFd, final); err != nil {
		return err
	}
	return unix.Mkdirat(parentFd, final, uint32(perm.Perm()))
}

// OpenFile opens (and optionally creates) a file. The whole path resolves
// in one openat2 under the anchor: symlink components anywhere, escape
// shapes and mount crossings are refused by the kernel atomically — there
// is no precheck window to race. The handle is a plain *os.File, which
// satisfies webdav.File (http.File + io.Writer) directly — no wrapper, no
// widening. The mount root itself opens as a fresh directory description
// (PROPFIND on the mount root; a private description per open keeps
// concurrent listings from sharing one directory offset).
func (b boundedFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	if _, err := b.anchor(); err != nil {
		return nil, err
	}
	comps, err := segments(name)
	if err != nil {
		return nil, err
	}
	flags := uint64(flag) | unix.O_CLOEXEC
	if len(comps) == 0 {
		flags |= unix.O_DIRECTORY
	}
	fd, err := b.openBelow(relUnder(comps), flags, uint32(perm.Perm()))
	if err != nil {
		return nil, invisible(err)
	}
	return os.NewFile(uintptr(fd), name), nil
}

// RemoveAll removes a subtree. The parent chain resolves atomically; the
// subtree is pre-scanned for nested mounts (EXDEV → typed refusal folded to
// 404, zero touches) and then removed by the no-xdev walk above: symlinks
// unlink as entries (never followed), mountpoints never entered.
func (b boundedFS) RemoveAll(ctx context.Context, name string) error {
	if _, err := b.anchor(); err != nil {
		return err
	}
	comps, err := segments(name)
	if err != nil {
		return err
	}
	if len(comps) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "the mount root itself is never removed", "name", name)
	}
	parentFd, err := b.openParentUnder(comps[:len(comps)-1])
	if err != nil {
		return invisible(err)
	}
	defer unix.Close(parentFd)
	final := comps[len(comps)-1]
	// 零触碰预扫:子树内存在挂载点 → 先拒绝,不产生部分删除。
	if err := b.scanEntry(parentFd, final); err != nil {
		return err
	}
	return b.removeEntry(parentFd, final)
}

// Rename renames within the bounded namespace. Both parent chains resolve
// atomically under the anchor; renameat follows no symlinks on either side,
// so moving onto (replacing) or moving a symlink itself never touches its
// target. A mountpoint as either final name reads as invisible (404): the
// kernel's EBUSY would otherwise leak that something unlistable sits there.
// Cross-device rename is structurally impossible here: both parents resolved
// under RESOLVE_NO_XDEV share the anchor's device.
func (b boundedFS) Rename(ctx context.Context, oldName, newName string) error {
	if _, err := b.anchor(); err != nil {
		return err
	}
	oldComps, err := segments(oldName)
	if err != nil {
		return err
	}
	newComps, err := segments(newName)
	if err != nil {
		return err
	}
	if len(oldComps) == 0 || len(newComps) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "the mount root itself is never renamed", "old", oldName, "new", newName)
	}
	oldParentFd, err := b.openParentUnder(oldComps[:len(oldComps)-1])
	if err != nil {
		return invisible(err)
	}
	defer unix.Close(oldParentFd)
	newParentFd, err := b.openParentUnder(newComps[:len(newComps)-1])
	if err != nil {
		return invisible(err)
	}
	defer unix.Close(newParentFd)
	for _, side := range []struct {
		fd   int
		name string
	}{{oldParentFd, oldComps[len(oldComps)-1]}, {newParentFd, newComps[len(newComps)-1]}} {
		if err := b.finalCrossesMount(side.fd, side.name); err != nil {
			return err
		}
	}
	return unix.Renameat(oldParentFd, oldComps[len(oldComps)-1], newParentFd, newComps[len(newComps)-1])
}

// Stat stats a path without following symlinks anywhere in it (one openat2
// with O_PATH: stat-only semantics — an unreadable file still stats, same
// permission axis as the old Lstat chain). A symlink anywhere, an escape
// shape or a mountpoint reads as nonexistent (invisible): the information
// beyond the boundary never leaks through the protocol face. The mount root
// stats off the pinned anchor fd.
func (b boundedFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	if _, err := b.anchor(); err != nil {
		return nil, err
	}
	comps, err := segments(name)
	if err != nil {
		return nil, err
	}
	if len(comps) == 0 {
		return b.root.Stat()
	}
	fd, err := b.openBelow(strings.Join(comps, "/"), unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, invisible(err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	return f.Stat()
}
