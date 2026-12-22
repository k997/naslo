//go:build linux

package protection

// restore_anchor_linux.go — 恢复执行面的锚定文件系统原语(naslo-o6gl)。
//
// 与 files 域读/写面同族的原语形状(逐组件 openat O_NOFOLLOW 从钉扎父
// fd 前进、fstat 锚、dev 复验拒嵌套挂载),但自足于本域:domain 包互不
// import(archtest 规则 (a)),files 的内部原语不可借用;恢复执行面需要
// 的动词面(探测/mkdir/link/rename/unlink/创建/fchmod/树清除/引擎路径
// 复验)在此以同一内核纪律落地。
//
// 锚定纪律:
//
//	restoreRoot   重开并钉住 Storage root:openat(O_DIRECTORY|O_NOFOLLOW
//	              |O_CLOEXEC)+ fstat(dev+ino 锚)。根自身是 symlink =
//	              typed 拒(root 身份逐执行重核,§5.1)。
//	walk          逐段 openat(O_DIRECTORY|O_NOFOLLOW) 相对父 fd 前进;
//	              每段 fstat 复验 dev + STATX_MNT_ID == 根锚(包括同设备
//	              bind mount 的嵌套挂载逃逸 = typed 拒)且类型必须是目录。
//	              内核须支持 STATX_MNT_ID (Linux 5.8+);不支持/不返回该位
//	              时 typed 拒,不退化到仅比较设备号。任何一段是 symlink = typed 拒。
//	probe         fstatat(AT_SYMLINK_NOFOLLOW) + statx mount ID 从钉扎父
//	              fd 出发;缺席祖先 = 诚实缺席(与既有 os.Lstat 冲突扫描同语义)。
//	发布动词      linkat(不带 AT_SYMLINK_FOLLOW)/renameat2/unlinkat/
//	              mkdirat 全部相对钉扎父 fd——路径字符串从不参与对象解析,
//	              gate 与执行之间被换成 symlink 的组件在第一次 walk 即
//	              ELOOP typed 拒绝,零写入。
//	发布后复证    linkat 之后重开终名(O_NOFOLLOW)对照暂存 fd 的 dev+ino
//	              ——暂存名在 open 与 link 之间被换成 symlink 时,linkat
//	              会把 symlink 本身链过去(NAMES_CONTENTS_ONLY 违约),复
//	              证腿保留现场并 typed 拒绝:不符点上终名对象不可证明属
//	              于本次发布,不是恢复可删的对象,绝不 unlink(naslo-ig8a)。
//
// (内核事实:symlink 目录在 O_DIRECTORY|O_NOFOLLOW 之后的 openat 应答
// ENOTDIR,symlink 叶子应答 ELOOP——files/datapath.go mapOpenErring 同一
// 事实的两个 errno 都落 typed 拒。)
//
// 平台原语证据:man 2 openat(O_NOFOLLOW/ELOOP)、man 2 openat2
// (RESOLVE_NO_SYMLINKS 需内核 5.6,此处不依赖)、man 2 fchmodat(Linux
// 忽略 AT_SYMLINK_NOFOLLOW,fchmod 一律经已打开 fd)。逐组件钉扎前进行
// 强度等价于 openat2(RESOLVE_NO_SYMLINKS) 且更强:中间目录持有为 fd,
// 后续动词不再经过任何路径解析。

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// anchorStagingBudget bounds one anchored tree removal (staging reset /
// cleanup):每轮列举有上限,超限 typed 拒绝保留现场,不无限递归(与
// files 写面同一成本形状)。
const anchorStagingBudget = 100000

// anchorErring translates one errno from the anchored openat/fstatat
// family into the typed restore-face refusal. ELOOP (symlink leaf) and
// ENOTDIR (symlink where a directory was required — the errno Linux
// answers behind O_DIRECTORY|O_NOFOLLOW; the files read face pins the same
// fact) both land typed: a symlink at any resolved point is either a
// raced-in component swap or an alien tree shape — refused, never
// followed. ENOENT answers NOT_FOUND (honest absence); EXDEV is the
// mount-crossing refusal (the child's dev check usually fires first);
// permission problems stay PERMISSION_DENIED. Everything else carries the
// raw errno (never a bare, unattributed failure).
func anchorErring(op, name string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOENT:
			return errs.E(errs.CodeNotFound, "protection: restore target "+op+" "+name+": no such object")
		case syscall.ENOTDIR:
			return errs.E(errs.CodeNotFound, "protection: restore target "+op+" "+name+": not a directory (a symlink-to-directory behind O_DIRECTORY|O_NOFOLLOW answers ENOTDIR)")
		case syscall.ELOOP:
			return errs.E(errs.CodePermissionDenied,
				"protection: restore target "+op+" "+name+": path crosses a symlink (O_NOFOLLOW refusal); the frozen tree no longer matches the pinned root",
				"name", name)
		case syscall.EXDEV:
			return errs.E(errs.CodeDependencyBlocked,
				"protection: restore target "+op+" "+name+": traversal crosses a device boundary outside the pinned root")
		case syscall.EACCES, syscall.EPERM:
			return errs.E(errs.CodePermissionDenied, "protection: restore target "+op+" "+name+": permission denied")
		case syscall.EINVAL:
			return errs.E(errs.CodeSchemaInvalid, "protection: restore target "+op+" "+name+": refused name (EINVAL)")
		case syscall.ENAMETOOLONG:
			return errs.E(errs.CodeSchemaInvalid, "protection: restore target "+op+" "+name+": name too long")
		}
	}
	return fmt.Errorf("protection: restore target %s %s: %w", op, name, err)
}

// dup returns an OWNED pin (a fresh fd for the same directory) so callers
// may Close without releasing the parent anchor.
func (d *anchorDir) dup() (*anchorDir, error) {
	fd, err := unix.FcntlInt(uintptr(d.fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("protection: restore anchor dup: %w", err)
	}
	return &anchorDir{fd: fd, dev: d.dev, ino: d.ino, mntID: d.mntID}, nil
}

func mountIDUnavailable(err error) error {
	return errs.E(errs.CodeUnsupported,
		"protection: restore requires kernel mount identity reporting (statx STATX_MNT_ID); refusing an unprovable mount boundary",
		"reason", "RESTORE_MOUNT_ID_UNAVAILABLE", "cause", err.Error())
}

func statxMountID(mask uint32, mountID uint64, err error) (uint64, error) {
	if err != nil {
		return 0, mountIDUnavailable(err)
	}
	if mask&unix.STATX_MNT_ID == 0 {
		return 0, mountIDUnavailable(fmt.Errorf("statx omitted STATX_MNT_ID"))
	}
	return mountID, nil
}

func checkRestoreMountID(rootMountID, targetMountID uint64, what string) error {
	if targetMountID == rootMountID {
		return nil
	}
	return errs.E(errs.CodeDependencyBlocked,
		"protection: restore target "+what+" crosses a mount boundary outside the pinned Storage root",
		"what", what)
}

func mountIDForFD(fd int) (uint64, error) {
	var st unix.Statx_t
	err := unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &st)
	return statxMountID(st.Mask, st.Mnt_id, err)
}

func mountIDAt(parentFD int, name string, observed unix.Stat_t) (uint64, error) {
	var st unix.Statx_t
	err := unix.Statx(parentFD, name, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_MNT_ID, &st)
	mountID, err := statxMountID(st.Mask, st.Mnt_id, err)
	if err != nil {
		return 0, err
	}
	if st.Ino != observed.Ino || st.Mode != uint16(observed.Mode) ||
		st.Dev_major != unix.Major(uint64(observed.Dev)) || st.Dev_minor != unix.Minor(uint64(observed.Dev)) {
		return 0, errs.E(errs.CodeObservationStale,
			"protection: restore target changed during mount-boundary observation; re-evaluate",
			"name", name)
	}
	return mountID, nil
}

// fstatAnchor reads the identity off an opened fd (the pinned comparison
// axis) and refuses a device crossing against the root anchor.
func (r *restoreRoot) fstatAnchor(fd int, what string) (anchorStat, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return anchorStat{}, fmt.Errorf("protection: restore fstat %s: %w", what, err)
	}
	mntID, err := mountIDForFD(fd)
	if err != nil {
		return anchorStat{}, err
	}
	if err := checkRestoreMountID(r.dir.mntID, mntID, what); err != nil {
		return anchorStat{}, err
	}
	if uint64(st.Dev) != r.dir.dev {
		return anchorStat{}, errs.E(errs.CodeDependencyBlocked,
			"protection: restore target "+what+" sits on a different device than the pinned root: nested mount, outside the anchored tree")
	}
	return anchorStat{
		IsDir:     st.Mode&unix.S_IFMT == unix.S_IFDIR,
		IsRegular: st.Mode&unix.S_IFMT == unix.S_IFREG,
		IsLink:    st.Mode&unix.S_IFMT == unix.S_IFLNK,
		Size:      st.Size,
		Perm:      uint32(st.Mode & 0o777),
		Dev:       uint64(st.Dev),
		Ino:       uint64(st.Ino),
	}, nil
}

// openRestoreRoot re-opens and pins the Storage root host path. A symlinked
// root is refused (ELOOP); the identity is fstat'ed off the opened fd.
func openRestoreRoot(hostPath string) (*restoreRoot, error) {
	if hostPath == "" {
		return nil, errs.E(errs.CodeNotFound, "protection: restore root path is empty; the root is not addressable")
	}
	fd, err := unix.Openat(unix.AT_FDCWD, hostPath,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, anchorErring("open root", hostPath, err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("protection: restore fstat root %s: %w", hostPath, err)
	}
	mntID, err := mountIDForFD(fd)
	if err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	root := &restoreRoot{dir: anchorDir{fd: fd, dev: uint64(st.Dev), ino: uint64(st.Ino), mntID: mntID}, path: hostPath}
	return root, nil
}

// openAnchorDir opens name under parent as a directory, O_NOFOLLOW, and
// revalidates dev/type on the opened fd. The caller owns the returned pin.
func (r *restoreRoot) openAnchorDir(parent *anchorDir, name string) (*anchorDir, error) {
	fd, err := unix.Openat(parent.fd, name,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, anchorErring("openat", name, err)
	}
	dir := &anchorDir{fd: fd}
	st, err := r.fstatAnchor(fd, name)
	if err != nil {
		dir.close()
		return nil, err
	}
	if !st.IsDir {
		dir.close()
		return nil, errs.E(errs.CodeNotFound, "protection: restore target "+name+" is not a directory")
	}
	dir.dev, dir.ino, dir.mntID = st.Dev, st.Ino, r.dir.mntID
	return dir, nil
}

// walkFrom resolves segs from an arbitrary pinned directory (the root pin
// walks target rels; the staging pin walks staged names the same way),
// one O_NOFOLLOW openat per segment. Absent segments are NOT created.
func (r *restoreRoot) walkFrom(parent *anchorDir, segs []string) (*anchorDir, error) {
	cur, err := parent.dup()
	if err != nil {
		return nil, err
	}
	for _, seg := range segs {
		if err := anchorSegment(seg); err != nil {
			cur.close()
			return nil, err
		}
		next, err := r.openAnchorDir(cur, seg)
		cur.close()
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return cur, nil
}

// walkOrMkdirFrom resolves segs from a pinned directory, creating missing
// directories with mkdirat(0o755) as it goes (the anchored shape of the
// old os.MkdirAll): an existing segment is accepted only as a directory on
// the root's device (a symlinked segment is ELOOP-refused, never followed).
func (r *restoreRoot) walkOrMkdirFrom(parent *anchorDir, segs []string) (*anchorDir, error) {
	return r.walkOrMkdirFromMode(parent, segs, 0o755)
}

func (r *restoreRoot) walkOrMkdirFromMode(parent *anchorDir, segs []string, mode uint32) (*anchorDir, error) {
	dir, _, err := r.walkOrMkdirFromModeCreated(parent, segs, mode)
	return dir, err
}

func (r *restoreRoot) walkOrMkdirFromModeCreated(parent *anchorDir, segs []string, mode uint32) (*anchorDir, bool, error) {
	cur, err := parent.dup()
	if err != nil {
		return nil, false, err
	}
	leafCreated := false
	for i, seg := range segs {
		if err := anchorSegment(seg); err != nil {
			cur.close()
			return nil, false, err
		}
		next, err := r.openAnchorDir(cur, seg)
		if err != nil {
			if !errs.Is(err, errs.CodeNotFound) {
				cur.close()
				return nil, false, err
			}
			// Absent → create (mkdirat) and re-open through the pinned
			// parent; a raced-in symlink at the name is refused by the
			// re-open (O_NOFOLLOW), never followed.
			mkerr := unix.Mkdirat(cur.fd, seg, mode)
			if mkerr != nil && !errors.Is(mkerr, syscall.EEXIST) {
				cur.close()
				return nil, false, anchorErring("mkdirat", seg, mkerr)
			}
			if mkerr == nil && i == len(segs)-1 {
				leafCreated = true
			}
			next, err = r.openAnchorDir(cur, seg)
			if err != nil {
				cur.close()
				return nil, false, err
			}
		}
		cur.close()
		cur = next
	}
	return cur, leafCreated, nil
}

// probeAtBase fstats one validated leaf name under a walked directory
// without following symlinks; a device crossing is refused. A
// deterministically absent leaf (or absent ancestor, at the walk) is the
// honest absent answer — the same semantics the path-based os.Lstat
// conflict scan had (NX-0503: dependency failure ≠ absence; probe
// failures propagate).
func (r *restoreRoot) probeAtBase(parent *anchorDir, name string) (anchorStat, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(parent.fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTDIR) {
			return anchorStat{}, nil // honest absence
		}
		return anchorStat{}, anchorErring("probe", name, err)
	}
	mntID, err := mountIDAt(parent.fd, name, st)
	if err != nil {
		return anchorStat{}, err
	}
	if err := checkRestoreMountID(r.dir.mntID, mntID, name); err != nil {
		return anchorStat{}, err
	}
	if uint64(st.Dev) != r.dir.dev {
		return anchorStat{}, errs.E(errs.CodeDependencyBlocked,
			"protection: restore target "+name+" sits on a different device than the pinned root: nested mount, outside the anchored tree")
	}
	return anchorStat{
		Present:   true,
		IsDir:     st.Mode&unix.S_IFMT == unix.S_IFDIR,
		IsRegular: st.Mode&unix.S_IFMT == unix.S_IFREG,
		IsLink:    st.Mode&unix.S_IFMT == unix.S_IFLNK,
		Size:      st.Size,
		Perm:      uint32(st.Mode & 0o777),
		Dev:       uint64(st.Dev),
		Ino:       uint64(st.Ino),
	}, nil
}

// ---------------------------------------------------------------------------
// restoreWorkspace verbs — the executors' entire target-side filesystem
// vocabulary. Every act resolves through the pinned root/target/staging
// fds; no verb takes a path string that reaches the kernel un-anchored.
// ---------------------------------------------------------------------------

// probeRootRel probes one root-relative rel (targetRel combined with an
// item rel) from the pinned root — the conflict/occupied scans' verb.
func (w *restoreWorkspace) probeRootRel(rel string) (anchorStat, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return anchorStat{}, err
	}
	if len(segs) == 0 {
		return w.root.fstatAnchor(w.root.dir.fd, "root")
	}
	parent, err := w.root.walkFrom(&w.root.dir, segs[:len(segs)-1])
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return anchorStat{}, nil // absent ancestor → absent leaf
		}
		return anchorStat{}, err
	}
	defer parent.close()
	return w.root.probeAtBase(parent, segs[len(segs)-1])
}

// openRootRel opens one root-relative leaf O_NOFOLLOW and returns the
// owned handle plus the identity read off THAT fd. The occupied scan's
// content digest reads through this fd (naslo-cngfk): the bytes it freezes
// are the bytes of the object the pin denotes, never of a raced name.
func (w *restoreWorkspace) openRootRel(rel string) (*os.File, anchorStat, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return nil, anchorStat{}, err
	}
	if len(segs) == 0 {
		return nil, anchorStat{}, errs.E(errs.CodeSchemaInvalid, "protection: scoped open requires a path below the Storage root")
	}
	parent, err := w.root.walkFrom(&w.root.dir, segs[:len(segs)-1])
	if err != nil {
		return nil, anchorStat{}, err
	}
	defer parent.close()
	return w.openLeafNoFollow(parent, segs[len(segs)-1], rel)
}

// openTargetRel opens one target-relative leaf O_NOFOLLOW — the publish
// fence's content observation (a swapped symlink is refused, never
// followed) — returning the own handle and its identity.
func (w *restoreWorkspace) openTargetRel(rel string) (*os.File, anchorStat, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return nil, anchorStat{}, err
	}
	if len(segs) == 0 {
		return nil, anchorStat{}, errs.E(errs.CodeSchemaInvalid, "protection: scoped open requires a path below the target")
	}
	if w.target == nil {
		return nil, anchorStat{}, errs.E(errs.CodeInternal, "protection: restore target directory is not pinned")
	}
	parent, err := w.root.walkFrom(w.target, segs[:len(segs)-1])
	if err != nil {
		return nil, anchorStat{}, err
	}
	defer parent.close()
	return w.openLeafNoFollow(parent, segs[len(segs)-1], rel)
}

// openLeafNoFollow is the shared leaf-open verb of the two scoped content
// observations: O_NONBLOCK keeps a FIFO from blocking the open (IO-03) and
// is a no-op on regular files; O_NOFOLLOW refuses a swapped symlink leaf.
func (w *restoreWorkspace) openLeafNoFollow(parent *anchorDir, name, rel string) (*os.File, anchorStat, error) {
	fd, err := unix.Openat(parent.fd, name,
		unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, anchorStat{}, anchorErring("open", rel, err)
	}
	f := os.NewFile(uintptr(fd), rel)
	if f == nil {
		_ = unix.Close(fd)
		return nil, anchorStat{}, errs.E(errs.CodeInternal, "protection: scoped content handle", "path", rel)
	}
	st, err := w.root.fstatAnchor(fd, rel)
	if err != nil {
		_ = f.Close()
		return nil, anchorStat{}, err
	}
	return f, st, nil
}

// probeTargetRel probes one target-relative rel (a coverage item path)
// from the pinned target directory, no-follow.
func (w *restoreWorkspace) probeTargetRel(rel string) (anchorStat, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return anchorStat{}, err
	}
	if w.target == nil {
		return anchorStat{}, errs.E(errs.CodeInternal, "protection: restore target directory is not pinned")
	}
	if len(segs) == 0 {
		return w.root.fstatAnchor(w.target.fd, "target")
	}
	parent, err := w.root.walkFrom(w.target, segs[:len(segs)-1])
	if err != nil {
		return anchorStat{}, err
	}
	defer parent.close()
	return w.root.probeAtBase(parent, segs[len(segs)-1])
}

// ensureTargetDir walks (creating missing directories, mkdirat 0o755) the
// target rel from the pinned root and keeps the target directory pinned.
func (w *restoreWorkspace) ensureTargetDir() error {
	if w.target != nil {
		return nil
	}
	segs, err := anchorSegs(w.targetRel)
	if err != nil {
		return err
	}
	dir, err := w.root.walkOrMkdirFrom(&w.root.dir, segs)
	if err != nil {
		return err
	}
	w.target = dir
	return nil
}

// mkdirAllTargetRel creates the directory chain of a target-relative rel
// (publish parents, directory items) under the pinned target fd.
func (w *restoreWorkspace) mkdirAllTargetRel(rel string) error {
	return w.mkdirAllTargetRelMode(rel, 0o755)
}

func (w *restoreWorkspace) mkdirAllTargetRelMode(rel string, mode uint32) error {
	_, err := w.mkdirTargetRelMode(rel, mode)
	return err
}

func (w *restoreWorkspace) mkdirTargetRelMode(rel string, mode uint32) (bool, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return false, err
	}
	if len(segs) == 0 {
		return false, nil
	}
	if w.target == nil {
		return false, errs.E(errs.CodeInternal, "protection: restore target directory is not pinned")
	}
	dir, created, err := w.root.walkOrMkdirFromModeCreated(w.target, segs, mode&0o777)
	if err != nil {
		return false, err
	}
	dir.close()
	return created, nil
}

// chmodTargetRel changes an existing target directory's ordinary rwx mode
// through a freshly reopened no-follow fd beneath the pinned target root.
func (w *restoreWorkspace) chmodTargetRel(rel string, mode uint32) error {
	segs, err := anchorSegs(rel)
	if err != nil {
		return err
	}
	if len(segs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "protection: chmod requires a path below the target")
	}
	if w.target == nil {
		return errs.E(errs.CodeInternal, "protection: restore target directory is not pinned")
	}
	parent, err := w.root.walkFrom(w.target, segs[:len(segs)-1])
	if err != nil {
		return err
	}
	defer parent.close()
	dir, err := w.root.openAnchorDir(parent, segs[len(segs)-1])
	if err != nil {
		return err
	}
	defer dir.close()
	if err := unix.Fchmod(dir.fd, mode&0o777); err != nil {
		return anchorErring("fchmod", rel, err)
	}
	return nil
}

// unlinkTargetRel removes the leaf at a target-relative rel through the
// pinned parents (scoped displacement; a symlink is unlinked itself).
func (w *restoreWorkspace) unlinkTargetRel(rel string) error {
	segs, err := anchorSegs(rel)
	if err != nil {
		return err
	}
	if len(segs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "protection: unlink requires a path below the target")
	}
	parent, err := w.root.walkFrom(w.target, segs[:len(segs)-1])
	if err != nil {
		return err
	}
	defer parent.close()
	if err := unix.Unlinkat(parent.fd, segs[len(segs)-1], 0); err != nil {
		return anchorErring("unlink", rel, err)
	}
	return nil
}

// ensureStagingDir removes any prior object at the run-private staging
// name and creates the staging directory under the pinned target,
// returning its pinned identity. Fresh per attempt: staging is disposable
// scratch, the ledger is the resume truth. Every step is anchored.
func (w *restoreWorkspace) ensureStagingDir(name string) error {
	if err := anchorSegment(name); err != nil {
		return err
	}
	if w.target == nil {
		return errs.E(errs.CodeInternal, "protection: restore target directory is not pinned")
	}
	st, err := w.root.probeAtBase(w.target, name)
	if err != nil {
		return err
	}
	if st.Present {
		budget := anchorStagingBudget
		if err := w.removeUnder(w.target, name, &budget); err != nil {
			return fmt.Errorf("protection: staging reset: %w", err)
		}
	}
	if mkerr := unix.Mkdirat(w.target.fd, name, 0o700); mkerr != nil {
		if errors.Is(mkerr, syscall.EEXIST) {
			return errs.E(errs.CodeObservationStale, "restore staging name was replaced during creation", "name", name)
		}
		return anchorErring("mkdirat", name, mkerr)
	}
	dir, err := w.root.openAnchorDir(w.target, name)
	if err != nil {
		return err
	}
	w.staging.close()
	w.staging = dir
	w.stagingName = name
	// The engine dispatch path is display material (validated segments over
	// the pinned root's host path); verifyEngineStagingPath re-proves it
	// against the pinned identity before any engine spawn.
	w.stagingPath = path.Join(w.root.path, w.targetRel, name)
	return nil
}

// engineStagingPath returns the display staging path handed to the engine
// (the engine dispatches by path; the path is verified against the pinned
// staging identity before and after every spawn, never trusted).
func (w *restoreWorkspace) engineStagingPath() string { return w.stagingPath }

// verifyEngineStagingPath proves the absolute dispatch path CURRENTLY
// resolves — every component from / opened O_NOFOLLOW — to the pinned
// staging directory. This checks the path the path-only engine receives,
// not just the same relative name under the already-pinned Storage root.
// A swapped symlink component is a typed refusal; a same-shape stand-in
// directory is an identity-mismatch refusal.
//
// This is a point-in-time check. The engine still opens the path after this
// returns, so a rename between verification and the engine's path lookup
// can redirect its writes. The post-spawn verification prevents publishing
// from a changed chain; it cannot undo writes already made by the engine.
// Closing that residual window requires a stable directory-handle-capable
// engine/provider contract (and real-binary vertical validation).
func (w *restoreWorkspace) verifyEngineStagingPath() error {
	if w.staging == nil || w.stagingPath == "" {
		return errs.E(errs.CodeInternal, "protection: restore staging is not pinned")
	}
	if !path.IsAbs(w.stagingPath) || path.Clean(w.stagingPath) != w.stagingPath {
		return errs.E(errs.CodeInternal, "protection: restore engine staging path is not a clean absolute path", "path", w.stagingPath)
	}
	segments, err := anchorSegs(strings.TrimPrefix(w.stagingPath, "/"))
	if err != nil {
		return fmt.Errorf("protection: verify engine staging path %s: %w", w.stagingPath, err)
	}
	if len(segments) == 0 {
		return errs.E(errs.CodeInternal, "protection: restore engine staging path resolves to filesystem root", "path", w.stagingPath)
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return anchorErring("open filesystem root for engine path", "/", err)
	}
	currentFD := fd
	defer func() {
		if currentFD != fd {
			_ = unix.Close(currentFD)
		}
		_ = unix.Close(fd)
	}()
	for _, segment := range segments {
		nextFD, err := unix.Openat(currentFD, segment,
			unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return anchorErring("verify engine path component", segment, err)
		}
		if currentFD != fd {
			_ = unix.Close(currentFD)
		}
		currentFD = nextFD
	}
	var st unix.Stat_t
	if err := unix.Fstat(currentFD, &st); err != nil {
		return fmt.Errorf("protection: restore engine path fstat %s: %w", w.stagingPath, err)
	}
	if uint64(st.Dev) != w.staging.dev || uint64(st.Ino) != w.staging.ino {
		return errs.E(errs.CodeObservationStale,
			"the engine staging path no longer resolves to the pinned staging directory; refusing before the engine dispatch",
			"path", w.stagingPath)
	}
	return nil
}

// removeUnder deletes the file/symlink/directory tree at name under dir,
// deepest-first, through pinned fds only. A symlink is unlinked ITSELF
// (never followed); a device crossing or an unresolvable name is a typed
// refusal that leaves the scene intact (清空不删计划外对象). budget bounds
// the sweep; a partial sweep is never reported as complete.
func (w *restoreWorkspace) removeUnder(dir *anchorDir, name string, budget *int) error {
	st, err := w.root.probeAtBase(dir, name)
	if err != nil {
		return fmt.Errorf("protection: tree delete probe %s: %w", name, err)
	}
	if !st.Present {
		return nil // already gone: nothing to sweep
	}
	*budget--
	if *budget < 0 {
		return errs.E(errs.CodeDependencyBlocked,
			"protection: the restore staging sweep budget is exhausted; the scene is left intact")
	}
	if !st.IsDir {
		if err := unix.Unlinkat(dir.fd, name, 0); err != nil {
			return anchorErring("unlink", name, err)
		}
		return nil
	}
	child, err := w.root.openAnchorDir(dir, name)
	if err != nil {
		return fmt.Errorf("protection: tree delete open dir %s: %w", name, err)
	}
	defer child.close()
	// The entry stream gets its OWN file description opened through
	// /proc/self/fd/N of OUR pinned child fd — process-local, kernel
	// guaranteed to name the pinned object (no path-string resolution).
	streamFd, oerr := unix.Openat(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", child.fd),
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if oerr != nil {
		return fmt.Errorf("protection: tree delete open stream %s: %w", name, oerr)
	}
	sf := os.NewFile(uintptr(streamFd), name)
	names, rerr := sf.ReadDir(-1)
	sf.Close()
	if rerr != nil {
		return fmt.Errorf("protection: tree delete read dir %s: %w", name, rerr)
	}
	for _, de := range names {
		if err := anchorSegment(de.Name()); err != nil {
			return fmt.Errorf("protection: tree delete entry %s: %w", de.Name(), err)
		}
		if err := w.removeUnder(child, de.Name(), budget); err != nil {
			return err
		}
	}
	if err := unix.Unlinkat(dir.fd, name, unix.AT_REMOVEDIR); err != nil {
		return anchorErring("rmdir", name, err)
	}
	return nil
}

// cleanupStaging sweeps the run-private staging tree under the pinned
// target (best-effort face of the executors: the facts live in the ledger
// and the target, never in the scratch).
func (w *restoreWorkspace) cleanupStaging() error {
	if w.staging == nil {
		return nil
	}
	budget := anchorStagingBudget
	if err := w.clearPinnedStaging(&budget); err != nil {
		return err
	}
	if w.target == nil || w.stagingName == "" {
		return nil
	}
	st, err := w.root.probeAtBase(w.target, w.stagingName)
	if err != nil {
		return err
	}
	if !st.Present || !st.IsDir || st.Dev != w.staging.dev || st.Ino != w.staging.ino {
		// The pinned tree was moved or replaced. Its contents were cleared
		// through the held fd above; leave the moved empty directory and any
		// replacement at the original name untouched.
		return nil
	}
	if err := unix.Unlinkat(w.target.fd, w.stagingName, unix.AT_REMOVEDIR); err != nil {
		return anchorErring("rmdir staging", w.stagingName, err)
	}
	return nil
}

// clearPinnedStaging removes every child through the pinned staging fd.
// It deliberately leaves the directory itself in place so cleanup never
// follows a renamed staging name or deletes a same-name substitute.
func (w *restoreWorkspace) clearPinnedStaging(budget *int) error {
	streamFd, err := unix.Openat(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", w.staging.fd),
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("protection: staging cleanup open pinned stream: %w", err)
	}
	sf := os.NewFile(uintptr(streamFd), "restore-staging")
	names, err := sf.ReadDir(-1)
	_ = sf.Close()
	if err != nil {
		return fmt.Errorf("protection: staging cleanup read pinned directory: %w", err)
	}
	for _, de := range names {
		if err := anchorSegment(de.Name()); err != nil {
			return err
		}
		if err := w.removeUnder(w.staging, de.Name(), budget); err != nil {
			return err
		}
	}
	return nil
}

// probeStaged stats one staging-relative rel (the staged layout the engine
// materialized: manifest-root segments + item rel) from the pinned staging
// fd, no-follow.
func (w *restoreWorkspace) probeStaged(rel string) (anchorStat, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return anchorStat{}, err
	}
	if len(segs) == 0 {
		return anchorStat{}, errs.E(errs.CodeSchemaInvalid, "protection: staged probe requires a path below the staging")
	}
	if w.staging == nil {
		return anchorStat{}, errs.E(errs.CodeInternal, "protection: restore staging is not pinned")
	}
	parent, err := w.root.walkFrom(w.staging, segs[:len(segs)-1])
	if err != nil {
		return anchorStat{}, err
	}
	defer parent.close()
	return w.root.probeAtBase(parent, segs[len(segs)-1])
}

// openStaged opens one staging-relative leaf O_NOFOLLOW and returns the
// owned fd plus the identity read off THAT fd (the publish proof axis).
func (w *restoreWorkspace) openStaged(rel string) (int, anchorStat, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return -1, anchorStat{}, err
	}
	if len(segs) == 0 {
		return -1, anchorStat{}, errs.E(errs.CodeSchemaInvalid, "protection: staged open requires a path below the staging")
	}
	if w.staging == nil {
		return -1, anchorStat{}, errs.E(errs.CodeInternal, "protection: restore staging is not pinned")
	}
	parent, err := w.root.walkFrom(w.staging, segs[:len(segs)-1])
	if err != nil {
		return -1, anchorStat{}, err
	}
	defer parent.close()
	// O_NONBLOCK keeps a FIFO (or device) name from blocking the open
	// (IO-03); it is a no-op on regular files.
	fd, err := unix.Openat(parent.fd, segs[len(segs)-1],
		unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, anchorStat{}, anchorErring("open", rel, err)
	}
	st, err := w.root.fstatAnchor(fd, rel)
	if err != nil {
		_ = unix.Close(fd)
		return -1, anchorStat{}, err
	}
	return fd, st, nil
}

// closeStaged releases an opened staged fd.
func (w *restoreWorkspace) closeStaged(fd int) {
	if fd >= 0 {
		_ = unix.Close(fd)
	}
}

// chmodStagedFile normalizes the mode of the OPENED staged fd (man 2
// fchmodat: Linux ignores AT_SYMLINK_NOFOLLOW, so the mode change runs on
// the pinned fd — an fd cannot be redirected by a name swap).
func (w *restoreWorkspace) chmodStaged(fd int, perm uint32) error {
	if err := unix.Fchmod(fd, perm); err != nil {
		return fmt.Errorf("protection: staged chmod: %w", err)
	}
	return nil
}

// createStaged creates (or truncates) one staging-relative leaf and
// returns it as an *os.File for the staged copy (O_NOFOLLOW: a raced-in
// symlink at the name is refused, never truncated through). Missing
// staging-relative parents are created (mkdirat) — the snapshot face
// stages files under fresh parent chains.
func (w *restoreWorkspace) createStaged(rel string) (*os.File, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return nil, err
	}
	if len(segs) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: staged create requires a path below the staging")
	}
	if w.staging == nil {
		return nil, errs.E(errs.CodeInternal, "protection: restore staging is not pinned")
	}
	parent, err := w.root.walkOrMkdirFrom(w.staging, segs[:len(segs)-1])
	if err != nil {
		return nil, err
	}
	defer parent.close()
	fd, err := unix.Openat(parent.fd, segs[len(segs)-1],
		unix.O_WRONLY|unix.O_CREAT|unix.O_TRUNC|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o644)
	if err != nil {
		return nil, anchorErring("create", rel, err)
	}
	return os.NewFile(uintptr(fd), rel), nil
}

// mkdirStaged creates one private staging directory chain relative to the
// pinned staging fd. No path string is resolved by the kernel after the
// initial root pin.
func (w *restoreWorkspace) mkdirStaged(rel string) error {
	segs, err := anchorSegs(rel)
	if err != nil {
		return err
	}
	if len(segs) == 0 {
		return nil
	}
	if w.staging == nil {
		return errs.E(errs.CodeInternal, "protection: restore staging is not pinned")
	}
	dir, err := w.root.walkOrMkdirFromMode(w.staging, segs, 0o700)
	if err != nil {
		return err
	}
	dir.close()
	return nil
}

// createStagedExclusive creates a fresh staged file under pinned parent
// fds. O_EXCL prevents replacement of any pre-existing leaf and O_NOFOLLOW
// refuses a raced-in symlink. The file mode is limited to ordinary rwx
// bits; the staging root itself is private (0700).
func (w *restoreWorkspace) createStagedExclusive(rel string, perm uint32) (*os.File, error) {
	segs, err := anchorSegs(rel)
	if err != nil {
		return nil, err
	}
	if len(segs) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: staged create requires a path below the staging")
	}
	if w.staging == nil {
		return nil, errs.E(errs.CodeInternal, "protection: restore staging is not pinned")
	}
	parent, err := w.root.walkOrMkdirFromMode(w.staging, segs[:len(segs)-1], 0o700)
	if err != nil {
		return nil, err
	}
	defer parent.close()
	fd, err := unix.Openat(parent.fd, segs[len(segs)-1],
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, perm&0o777)
	if err != nil {
		return nil, anchorErring("create exclusive staging file", rel, err)
	}
	if err := unix.Fchmod(fd, perm&0o777); err != nil {
		_ = unix.Close(fd)
		_ = unix.Unlinkat(parent.fd, segs[len(segs)-1], 0)
		return nil, fmt.Errorf("protection: chmod exclusive staging file: %w", err)
	}
	return os.NewFile(uintptr(fd), rel), nil
}

// unlinkStagedFn is the staged-leaf unlink seam of publishLinkedFile (the
// files write face's fsyncFdFn pattern: one package-level function
// variable, production binds the raw primitive, only tests swap it; the
// package runs no t.Parallel tests, so a process-wide seam is safe).
var unlinkStagedFn = func(dirfd int, path string, flags int) error {
	return unix.Unlinkat(dirfd, path, flags)
}

// publishLinkedFile publishes one staged leaf as a hard link at the
// target-relative final name: linkat without AT_SYMLINK_FOLLOW never
// follows either endpoint (a swapped-in symlink at the staged name would
// be linked ITSELF), and the post-link re-verification re-opens the final
// name (no-follow) and proves it carries the staged identity — the swap
// window between the staged open and the link closes HERE; a stand-in is
// refused typed with the scene kept: after a mismatch the object at the
// final name cannot be proven to be one this publish placed (a raced-in
// staged-name substitute and a post-link final-name swap are
// indistinguishable there), so it is never unlinked (naslo-ig8a). The
// staged leaf is removed after a verified publish (the hard link already
// holds the inode); a FAILED removal is staging hygiene, not the
// settlement — the publish was proven, the leftover is swept by the
// deferred staging cleanup, and only a log line records the unfinished
// scratch removal (naslo-b1xhy). EEXIST = the target path appeared during
// the run (冲突 FAIL only).
func (w *restoreWorkspace) publishLinkedFile(stagedRel, finalRel string, staged anchorStat) error {
	segs, err := anchorSegs(stagedRel)
	if err != nil {
		return err
	}
	finalSegs, err := anchorSegs(finalRel)
	if err != nil {
		return err
	}
	if len(segs) == 0 || len(finalSegs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "protection: publish requires paths below the staging and the target")
	}
	if w.staging == nil || w.target == nil {
		return errs.E(errs.CodeInternal, "protection: restore staging/target is not pinned")
	}
	stagedParent, err := w.root.walkFrom(w.staging, segs[:len(segs)-1])
	if err != nil {
		return err
	}
	defer stagedParent.close()
	finalParent, err := w.root.walkFrom(w.target, finalSegs[:len(finalSegs)-1])
	if err != nil {
		return err
	}
	defer finalParent.close()
	stagedName, finalName := segs[len(segs)-1], finalSegs[len(finalSegs)-1]
	if err := unix.Linkat(stagedParent.fd, stagedName, finalParent.fd, finalName, 0); err != nil {
		if errors.Is(err, syscall.EEXIST) {
			return errs.E(CodeRestoreConflict,
				"target path appeared during the run; the publish never overwrites", "path", finalRel)
		}
		return anchorErring("link", finalRel, err)
	}
	// Post-link identity re-verification: the final name must carry the
	// staged object (dev+ino off the opened staged fd). On a mismatch the
	// object now at the final name cannot be proven to be one this publish
	// placed — a stand-in linked through a swapped staged name and a
	// post-link swap of the final name are indistinguishable here — so it
	// is NOT ours to remove: the scene is kept and the publish refused
	// typed, with the observed identity on the refusal (naslo-ig8a).
	st, err := w.root.probeAtBase(finalParent, finalName)
	if err != nil {
		return err
	}
	if !st.Present || st.Dev != staged.Dev || st.Ino != staged.Ino {
		observed := "absent"
		if st.Present {
			observed = fmt.Sprintf("%d:%d", st.Dev, st.Ino)
		}
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("published entry is not the staged object (staged %d:%d, observed %s); the scene is kept and the publish refused",
				staged.Dev, staged.Ino, observed),
			"path", finalRel)
	}
	// The staged leaf's unlink is staging hygiene, NOT the settlement of
	// the publish: the publish was already proven above (linkat succeeded
	// and the final name re-verified to carry the staged identity — the
	// hard link holds the inode). Folding this single-point scratch-cleanup
	// failure into the settlement would report a PROVEN publish as
	// unpublished: the ledger row never lands and the re-run's conflict
	// scan probes the published content with no ledger row — the same
	// planKey refused RESTORE_CONFLICT forever (naslo-b1xhy). The leftover
	// leaf is swept by the deferred cleanupStaging (clearPinnedStaging
	// removes every child through the pinned staging fd — this leaf
	// included), so the failure degrades to a log line and the publish
	// settles as published. 不谎报 UNCERTAIN:发布已证,只是清理未竟。
	if err := unlinkStagedFn(stagedParent.fd, stagedName, 0); err != nil {
		log.Printf("protection: unlink of the staged leaf %s failed after a verified publish; the deferred staging sweep removes the leftover: %v", stagedRel, err)
	}
	return nil
}

// renameOverFinal atomically replaces the target-relative final name with
// the staged leaf (the overwrite mode's scoped publish): renameat2
// replaces the DESTINATION NAME itself (a symlink at the destination is
// replaced, never followed), and both endpoints resolve through pinned
// parent fds. The post-rename identity re-verification mirrors
// publishLinkedFile's (naslo-ig8a) leg: the final name must carry the
// staged object the caller proved (dev+ino off the opened staged fd); on a
// mismatch the object now at the final name cannot be proven to be one
// this publish placed — a stand-in renamed through a swapped staged name
// and a post-rename swap of the final name are indistinguishable there —
// so it is NOT ours to remove: the scene is kept and the replace refused
// typed, with the observed identity on the refusal (naslo-7pt7).
func (w *restoreWorkspace) renameOverFinal(stagedRel, finalRel string, staged anchorStat) error {
	segs, err := anchorSegs(stagedRel)
	if err != nil {
		return err
	}
	finalSegs, err := anchorSegs(finalRel)
	if err != nil {
		return err
	}
	if len(segs) == 0 || len(finalSegs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "protection: scoped replace requires paths below the staging and the target")
	}
	if w.staging == nil || w.target == nil {
		return errs.E(errs.CodeInternal, "protection: restore staging/target is not pinned")
	}
	stagedParent, err := w.root.walkFrom(w.staging, segs[:len(segs)-1])
	if err != nil {
		return err
	}
	defer stagedParent.close()
	finalParent, err := w.root.walkFrom(w.target, finalSegs[:len(finalSegs)-1])
	if err != nil {
		return err
	}
	defer finalParent.close()
	finalName := finalSegs[len(finalSegs)-1]
	if err := unix.Renameat2(stagedParent.fd, segs[len(segs)-1], finalParent.fd, finalName, 0); err != nil {
		return anchorErring("rename", finalRel, err)
	}
	// Post-rename identity re-verification (naslo-7pt7): 发布即已证字节.
	st, err := w.root.probeAtBase(finalParent, finalName)
	if err != nil {
		return err
	}
	if !st.Present || st.Dev != staged.Dev || st.Ino != staged.Ino {
		observed := "absent"
		if st.Present {
			observed = fmt.Sprintf("%d:%d", st.Dev, st.Ino)
		}
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("replaced entry is not the staged object (staged %d:%d, observed %s); the scene is kept and the replace refused",
				staged.Dev, staged.Ino, observed),
			"path", finalRel)
	}
	return nil
}
