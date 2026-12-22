//go:build linux

package files

// datapath.go — Files 读面数据通路(naslo-d9x.3,architecture.md §6.2):
// 可恢复的受限读取以真 fd 操作落地,不拼路径。
//
// 读序列(与旧仓 internal/adapters/host/filefs/filefs.go 同族,搬运+重命名):
//
//	OpenRoot  打开并钉扎 root:openat(O_DIRECTORY|O_NOFOLLOW)+ fstat 锚
//	          (dev+ino+size/mtime 记录为 root 身份)。root fd 是整条链的锚,
//	          之后一切解析都是相对 openat,路径字符串从不参与对象解析。
//	walk      逐段 openat 相对解析,每段复验:O_NOFOLLOW 拒 symlink 越 root
//	          (ELOOP)、子项 dev ≠ 锚 dev 拒挂载逃逸(DATA-006:嵌套挂载的
//	          子树 dev 必然不同于父目录,open 后 fstat 即见)。
//	list      目录名全读 + 仅对页窗口 fstatat(NX-0388① 的成本形状,禁
//	          O(N²/limit) 全统计;窗口外条目被并发删除不得失败整页)。
//	stat/open fstatat(AT_SYMLINK_NOFOLLOW) / O_NOFOLLOW+O_NONBLOCK 打开,
//	          打开后 fstat 定身份与 regular-file 检查(IO-03:FIFO/设备拒开,
//	          O_NONBLOCK 防 FIFO 阻塞)。stat 叶子与 list 页窗口同样复验
//	          子项 dev==锚 dev(naslo-5vxg):浏览面与打开面的挂载边界判定
//	          一致——Stat 落 MOUNT_BOUNDARY,ListDir 跳过该条目。
//
// 保留名双拒(architecture.md §6.2 Files 只访问已导入空间):`.zfs` 与快照
// 命名空间 `snapshot` 在任一段出现即 typed 拒绝;既有 staging 命名空间
// (model.go stagingNamespace)同样在数据面不可见。ZFS 快照的历史访问位于
// `<dataset>/.zfs/snapshot/<name>` 的导出树之外,读面整体不进入。
//
// 嵌套挂载的注册面观察(旧仓 NX-0533 教训:进程内检查代码存在且单测绿 ≠
// 生产数据路径经过它):ScanNestedMounts 解析 /proc/self/mountinfo 形态的
// 挂载表,列出 root 路径之下(严格)的挂载点。生产接线(naslo-7nt0,
// architecture.md §5.2「纳管前识别危险链接/嵌套挂载」):storage 注册链
// (单盘创建/冗余创建/磁盘初始化登记腿)以 NestedMountScanner 端口消费
// 本观察,cmd/nasd 装配注入 ScanNestedMountsFromProc——含嵌套挂载的根在
// 纳管前 typed 拒绝(NESTED_MOUNTS),不是「代码存在+单测绿」。这补上
// 数据面 dev 检查的时间盲区(挂载发生在注册与打开之间时,数据面的逐段
// dev 复验兜底;注册期扫描把已知嵌套挡在装配入口)。
//
// fstatFn/fstatatFn 是测试缝(同包白盒测试):挂载切换竞态以 dev 注入的
// 方式模拟(mount namespace 不可用时),钉死"dev 比较发生在打开后的子 fd
// 上"这一比较轴。

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// Wire codes for the read datapath (Declare/Define discipline, see
// internal/sqlite/open.go precedent). The API layer maps its own
// transport-side codes; these are the domain answers an adapter forwards.
const (
	// CodeObjectUnreachable marks a read target whose parent directory
	// disappeared mid-walk: the path is not currently reachable (905 1024
	// style honest refusal, never a silent empty answer).
	CodeObjectUnreachable = "OBJECT_UNREACHABLE"
	// CodeMountBoundary marks traversal that crosses a mount boundary —
	// a nested mount inside the registered root is outside the imported
	// tree and is never served.
	CodeMountBoundary = "MOUNT_BOUNDARY"
)

func init() {
	errs.Declare(CodeObjectUnreachable)
	errs.Define(CodeObjectUnreachable, 409, errs.Blocked)
	errs.Declare(CodeMountBoundary)
	errs.Define(CodeMountBoundary, 403, errs.Blocked)
}

// Read-surface path limits (byte-exact, no folding): a single segment is at
// most maxSegmentBytes, a relative path at most maxRelBytes with at most
// maxRelSegments segments. Rejections are deterministic schema errors.
const (
	maxSegmentBytes = 255
	maxRelBytes     = 4096
	maxRelSegments  = 256
)

// reservedSegmentNames are the namespace segments the data plane never enters
// nor lists: the ZFS snapshot namespace (".zfs" and its "snapshot" child
// convention), the Files staging namespace from model.go, and the trash
// quarantine namespace (naslo-d9x.6, trash.go — the quarantine lives inside
// the view root for same-FS rename, so it must be data-plane invisible).
var reservedSegmentNames = map[string]bool{
	".zfs":           true,
	"snapshot":       true,
	stagingNamespace: true,
	trashNamespace:   true,
}

// IsReservedSegment reports whether a single path segment names a reserved,
// data-plane-invisible namespace.
func IsReservedSegment(name string) bool { return reservedSegmentNames[name] }

// splitRel validates a view-root-relative path and splits it into segments.
// The empty path is the root itself (list/stat of root are legal; open is
// not). Rejected: absolute paths, leading/trailing slashes, empty segments,
// "." and ".." segments, NUL bytes, over-long segments/paths, and reserved
// namespace segments. Path bytes are taken byte-exact (no case folding, no
// Unicode normalization) — the kernel is the naming authority.
func splitRel(rel string) ([]string, error) {
	if rel == "" {
		return nil, nil // the root itself
	}
	if len(rel) > maxRelBytes {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: relative path exceeds %d bytes", maxRelBytes), "path", rel)
	}
	if strings.HasPrefix(rel, "/") {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"files: relative path must not be absolute", "path", rel)
	}
	if strings.HasSuffix(rel, "/") {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"files: relative path must not end with a slash", "path", rel)
	}
	if strings.IndexByte(rel, 0) >= 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: path segments must not contain NUL")
	}
	segs := strings.Split(rel, "/")
	if len(segs) > maxRelSegments {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: relative path exceeds %d segments", maxRelSegments), "path", rel)
	}
	for _, seg := range segs {
		if err := validateSegment(seg); err != nil {
			return nil, err
		}
	}
	return segs, nil
}

// validateSegment refuses the single-component names openat must never see:
// empty, ".", "..", any slash, NUL, over-long names, and reserved namespace
// names. The openat family is only ever handed one validated component.
func validateSegment(seg string) error {
	switch seg {
	case "", ".", "..":
		return errs.E(errs.CodeSchemaInvalid,
			"files: path segment must be a plain name: "+seg)
	}
	if strings.IndexByte(seg, 0) >= 0 || strings.IndexByte(seg, '/') >= 0 {
		return errs.E(errs.CodeSchemaInvalid, "files: path segment must not contain slashes or NUL")
	}
	if len(seg) > maxSegmentBytes {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: path segment exceeds %d bytes", maxSegmentBytes))
	}
	if IsReservedSegment(seg) {
		return errs.E(errs.CodeSchemaInvalid,
			"files: reserved namespace is not part of the exported tree: "+seg)
	}
	return nil
}

// fstatFn and fstatatFn are the observation seams. Production uses the real
// syscalls; the nested-mount race tests inject a switched dev to pin that
// the traversal compares the CHILD's opened fd, not a pre-open name lookup.
var fstatFn = func(fd int) (unix.Stat_t, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return st, err
	}
	return st, nil
}

var fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return st, err
	}
	return st, nil
}

// identityOf builds the object anchor from a stat result.
func identityOfStat(st unix.Stat_t) FileIdentity {
	return FileIdentity{
		Dev:     int64(st.Dev),
		Ino:     int64(st.Ino),
		MtimeNs: st.Mtim.Sec*1e9 + st.Mtim.Nsec,
		Size:    st.Size,
	}
}

// mapOpenErring translates one errno from the openat/fstatat family into the
// typed domain refusal. ENOENT/ENOTDIR answer NOT_FOUND (the path shape has
// no object today — Linux answers ENOTDIR for a symlink-to-directory behind
// O_DIRECTORY|O_NOFOLLOW, so "symlink where a directory is required" lands
// here too: the refusal axis is preserved even when the kernel does not give
// a symlink-specific errno). ELOOP answers UNSUPPORTED (a symlink opened as
// a file: symlinks are not served at all); EXDEV is the mount-boundary
// refusal; permission problems stay PERMISSION_DENIED. Everything else
// carries the raw errno inside an internal error (never a bare,
// unattributed success).
func mapOpenErring(op, name string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOENT, syscall.ENOTDIR:
			return errs.E(errs.CodeNotFound, "files: "+op+" "+name+": no such object")
		case syscall.ELOOP:
			return errs.E(errs.CodeUnsupported,
				"files: "+op+" "+name+": symlinks are not served (O_NOFOLLOW refusal)",
				"reason", "SYMLINK")
		case syscall.EXDEV:
			return errs.E(CodeMountBoundary,
				"files: "+op+" "+name+": traversal crosses a mount boundary outside the imported tree")
		case syscall.EACCES, syscall.EPERM:
			return errs.E(errs.CodePermissionDenied, "files: "+op+" "+name+": permission denied")
		case syscall.EINVAL:
			return errs.E(errs.CodeSchemaInvalid, "files: "+op+" "+name+": refused name (EINVAL)")
		case syscall.ENAMETOOLONG:
			return errs.E(errs.CodeSchemaInvalid, "files: "+op+" "+name+": name too long")
		}
	}
	return fmt.Errorf("files: %s %s: %w", op, name, err)
}

// dirPin is one opened directory whose identity was taken from its own fd.
type dirPin struct {
	fd int
	id FileIdentity
}

func (d *dirPin) Close() error {
	if d == nil || d.fd < 0 {
		return nil
	}
	fd := d.fd
	d.fd = -1
	return unix.Close(fd)
}

// dup returns an OWNED pin (a fresh fd for the same directory) so callers
// may Close without releasing the root anchor: the root fd is pinned once
// for the registration's lifetime.
func (d *dirPin) dup() (*dirPin, error) {
	fd, err := unix.FcntlInt(uintptr(d.fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("files: dup dir fd: %w", err)
	}
	return &dirPin{fd: fd, id: d.id}, nil
}

// Root is a pinned, verified directory anchor: the fd opened at registration
// plus the dev/ino identity read off that fd. Every read-surface operation
// walks relative to this anchor; no operation ever opens by path string.
type Root struct {
	pin  dirPin
	path string // display path only (mount-table matching); never used to resolve
}

// OpenRoot opens and pins the registered root directory. The open is
// O_RDONLY|O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC: a symlinked root is refused
// (ELOOP), and the anchor identity is fstat'ed off the opened fd. Callers
// (the assembly) keep the Root for the registration's lifetime; Close
// releases the anchor.
func OpenRoot(path string) (*Root, error) {
	if path == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: root path is required")
	}
	fd, err := unix.Openat(unix.AT_FDCWD, path,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, mapOpenErring("open root", path, err)
	}
	st, err := fstatFn(fd)
	if err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("files: fstat root: %w", err)
	}
	return &Root{
		pin:  dirPin{fd: fd, id: identityOfStat(st)},
		path: path,
	}, nil
}

// Close releases the root anchor fd.
func (r *Root) Close() error { return r.pin.Close() }

// Identity returns the root's pinned object identity (dev+in+...).
func (r *Root) Identity() FileIdentity { return r.pin.id }

// Path returns the registration path (for the mount-table scan and display).
func (r *Root) Path() string { return r.path }

// openSegment opens one validated name under parent and revalidates it
// against the root anchor: O_NOFOLLOW (symlink refusals surface as ELOOP),
// the child's dev must equal the anchor dev (a child on a different device is
// a mount crossing — DATA-006), and a regular-file requirement applies to
// the final file open. The fstat is taken ON THE OPENED FD — the comparison
// axis of every identity check in the read surface.
func (r *Root) openSegment(parent *dirPin, name string, wantDir bool) (*dirPin, FileIdentity, error) {
	if err := validateSegment(name); err != nil {
		return nil, FileIdentity{}, err
	}
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if wantDir {
		flags |= unix.O_DIRECTORY
	} else {
		// O_NONBLOCK keeps a FIFO (or device) name from blocking the open
		// (IO-03); it is a no-op on regular files.
		flags |= unix.O_NONBLOCK
	}
	fd, err := unix.Openat(parent.fd, name, flags, 0)
	if err != nil {
		return nil, FileIdentity{}, mapOpenErring("openat", name, err)
	}
	st, err := fstatFn(fd)
	if err != nil {
		_ = unix.Close(fd)
		return nil, FileIdentity{}, fmt.Errorf("files: fstat %s: %w", name, err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		_ = unix.Close(fd)
		return nil, FileIdentity{}, errs.E(CodeMountBoundary,
			fmt.Sprintf("files: %q sits on device %d under a device-%d anchor: nested mount, outside the imported tree",
				name, st.Dev, r.pin.id.Dev))
	}
	id := identityOfStat(st)
	// btime 补读(naslo-6tbiy):读侧走链 pin 的身份喂给列表 cursor 绑定
	// (DIRECTORY_INCARNATION_CHANGED 判定)——ext4 快速复用同号 inode 时
	// dev+ino 判同会把换入目录误认成签发代际;fd 直接 statx,无二次解析窗。
	id.BtimeNs, _ = btimeOfFd(fd)
	if wantDir && st.Mode&unix.S_IFMT != unix.S_IFDIR {
		_ = unix.Close(fd)
		return nil, FileIdentity{}, errs.E(errs.CodeNotFound,
			"files: "+name+" is not a directory")
	}
	if !wantDir && st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, FileIdentity{}, errs.E(errs.CodeUnsupported,
			"files: "+name+" is not a regular file", "reason", "NON_REGULAR")
	}
	return &dirPin{fd: fd, id: id}, id, nil
}

// walk opens the directory addressed by segs, one openat per segment from
// the root anchor. Intermediate segments are opened O_DIRECTORY|O_NOFOLLOW.
// The returned pin is OWNED (callers Close it); for the root itself (empty
// segs) the root fd is duplicated so closing the walk result never releases
// the pinned anchor.
func (r *Root) walk(segs []string) (*dirPin, error) {
	if len(segs) == 0 {
		return r.pin.dup()
	}
	cur, err := r.pin.dup()
	if err != nil {
		return nil, err
	}
	for _, seg := range segs {
		next, _, err := r.openSegment(cur, seg, true)
		_ = cur.Close()
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return cur, nil
}

// NodeInfo is one observed object: identity anchor plus the projection the
// read surface reports. Identity is read from the stat that proved existence
// (Stat) — the open handle's identity is FileHandle.Identity, taken off the
// opened fd (the NX-0446 comparison axis).
type NodeInfo struct {
	Name      string
	IsDir     bool
	IsSymlink bool
	Mode      uint32
	Nlink     uint64
	Size      int64
	ModTime   time.Time
	Identity  FileIdentity
}

// Stat resolves rel under the root and stats the target WITHOUT following a
// final symlink (AT_SYMLINK_NOFOLLOW). rel "" stats the root itself. A
// missing target is the honest absent answer (zero, false, nil); any probe
// failure is a typed error, never a masked absence (NX-0503 discipline:
// dependency failure ≠ nonexistence).
func (r *Root) Stat(rel string) (NodeInfo, bool, error) {
	segs, err := splitRel(rel)
	if err != nil {
		return NodeInfo{}, false, err
	}
	if len(segs) == 0 {
		st, err := fstatFn(r.pin.fd)
		if err != nil {
			return NodeInfo{}, false, fmt.Errorf("files: fstat root: %w", err)
		}
		return NodeInfo{Name: "", IsDir: true, Mode: uint32(st.Mode), Nlink: st.Nlink, Size: st.Size,
			ModTime:  time.Unix(st.Mtim.Sec, st.Mtim.Nsec),
			Identity: identityOfStat(st)}, true, nil
	}
	parent, err := r.walk(segs[:len(segs)-1])
	if err != nil {
		return NodeInfo{}, false, err
	}
	defer parent.Close()
	st, err := fstatatFn(parent.fd, segs[len(segs)-1])
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) && errno == syscall.ENOENT {
			return NodeInfo{}, false, nil
		}
		return NodeInfo{}, false, mapOpenErring("stat", rel, err)
	}
	// Same dev revalidation as the walk/open face (naslo-5vxg): a leaf that
	// stats onto a foreign device is a mount switched in under the path —
	// the browse face must refuse it exactly like openSegment does, never
	// hand out the mount point's real identity as an ordinary entry.
	if int64(st.Dev) != r.pin.id.Dev {
		return NodeInfo{}, false, errs.E(CodeMountBoundary,
			fmt.Sprintf("files: %q sits on device %d under a device-%d anchor: nested mount, outside the imported tree",
				segs[len(segs)-1], st.Dev, r.pin.id.Dev))
	}
	return NodeInfo{
		Name:      segs[len(segs)-1],
		IsDir:     st.Mode&unix.S_IFMT == unix.S_IFDIR,
		IsSymlink: st.Mode&unix.S_IFMT == unix.S_IFLNK,
		Mode:      uint32(st.Mode),
		Nlink:     st.Nlink,
		Size:      st.Size,
		ModTime:   time.Unix(st.Mtim.Sec, st.Mtim.Nsec),
		Identity:  identityOfStat(st),
	}, true, nil
}

// FileHandle is one opened regular file. Identity is the fstat taken on the
// opened fd — the comparison axis every objectToken revalidation is judged
// on (NX-0446: a token quotes the OBJECT, the opened handle is the object).
type FileHandle struct {
	f  *os.File
	id FileIdentity
}

// Identity returns the identity observed on the opened fd.
func (h *FileHandle) Identity() FileIdentity { return h.id }

// Observe re-reads the opened fd's identity and link count. Long-running
// readers use it before and after consuming bytes to detect in-place edits
// and hard-linked source files without resolving the path a second time.
func (h *FileHandle) Observe() (FileIdentity, uint64, error) {
	st, err := fstatFn(int(h.f.Fd()))
	if err != nil {
		return FileIdentity{}, 0, fmt.Errorf("files: fstat opened file: %w", err)
	}
	return identityOfStat(st), st.Nlink, nil
}

// Size returns the size from a fresh fstat of the open handle (not the
// stat-then-open value: the stream binds the opened object).
func (h *FileHandle) Size() (int64, error) {
	st, err := fstatFn(int(h.f.Fd()))
	if err != nil {
		return 0, fmt.Errorf("files: fstat size: %w", err)
	}
	return st.Size, nil
}

// ReadAt reads from the opened fd.
func (h *FileHandle) ReadAt(p []byte, off int64) (int, error) { return h.f.ReadAt(p, off) }

// Close releases the file fd.
func (h *FileHandle) Close() error { return h.f.Close() }

// Open opens rel (a regular file below the root) for reading through the
// walked, revalidated segment chain. rel must name a file ("" targets the
// root directory and is refused).
func (r *Root) Open(rel string) (*FileHandle, error) {
	segs, err := splitRel(rel)
	if err != nil {
		return nil, err
	}
	if len(segs) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: open requires a file path below the root")
	}
	parent, err := r.walk(segs[:len(segs)-1])
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	pin, id, err := r.openSegment(parent, segs[len(segs)-1], false)
	if err != nil {
		return nil, err
	}
	return &FileHandle{f: os.NewFile(uintptr(pin.fd), rel), id: id}, nil
}

// openDirStream returns one fd with a PRIVATE file description for reading
// d's entries (naslo-dq6). The walked directory for the root itself is a
// dup of the pinned root fd: F_DUPFD there shares the root pin's file
// description — the directory OFFSET is shared state, and concurrent root
// listings rewind each other mid-pass and silently drop entries. The root
// case opens a fresh description through /proc/self/fd/N of the pinned fd
// (process-local, kernel-guaranteed to name the pinned object — the anchor
// stays the fd, no path-string resolution), verified by dev+ino fstat.
// A freshly walked subdirectory already owns its description; it is dup'ed
// for the stream so the caller's dir.Close stays independent.
func (r *Root) openDirStream(d *dirPin) (int, error) {
	if int64(d.id.Dev) == r.pin.id.Dev && int64(d.id.Ino) == r.pin.id.Ino {
		fd, err := unix.Openat(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", d.fd),
			unix.O_RDONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			return -1, fmt.Errorf("files: open dir stream for root: %w", err)
		}
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			_ = unix.Close(fd)
			return -1, fmt.Errorf("files: fstat dir stream: %w", err)
		}
		if int64(st.Dev) != r.pin.id.Dev || int64(st.Ino) != r.pin.id.Ino {
			_ = unix.Close(fd)
			return -1, fmt.Errorf("files: dir stream does not resolve to the pinned object")
		}
		return fd, nil
	}
	fd, err := unix.FcntlInt(uintptr(d.fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("files: dup dir fd for list: %w", err)
	}
	return fd, nil
}

// DirEntry is one listed entry with its observed identity anchor.
type DirEntry struct {
	Name     string
	IsDir    bool
	Mode     uint32
	Nlink    uint64
	Size     int64
	ModTime  time.Time
	Identity FileIdentity
}

// ListPage is one ordered page of a directory listing. NextAfter is the
// name a continuation starts strictly after (empty at the end); NextValue
// is the window edge's sort-key value for the size/mtime sorts — the key
// half of the continuation anchor the client echoes back (always 0 for the
// name sorts, where the name is the whole anchor). Complete says the
// listing was exhausted.
type ListPage struct {
	Entries   []DirEntry
	NextAfter string
	NextValue int64
	Complete  bool
}

// ListSortKey picks the axis a listing orders by (naslo-nub6p,裁决源
// naslo-gdevv). The empty value and ListSortName are the same order:
// byte-wise name order, the historical default every pre-sort cursor and
// client was issued under.
type ListSortKey string

const (
	ListSortName  ListSortKey = "name"
	ListSortSize  ListSortKey = "size"
	ListSortMtime ListSortKey = "mtime"
)

// ListSortOrder is the direction of ONE composite sequence. Desc reverses
// the WHOLE (key, name) order — equal keys settle in reversed name order —
// so every (key, order) pair is one total sequence a continuation can count
// against (directory names are unique, so the composite never truly ties).
type ListSortOrder string

const (
	ListSortAsc  ListSortOrder = "asc"
	ListSortDesc ListSortOrder = "desc"
)

// ListDir lists rel ("" is the root) starting strictly after the cursor
// name, at most limit entries, in byte-wise name order — the historical
// shape (naslo-nub6p: the default stays byte-compatible through the
// generalized ordered face below; every pre-sort caller and cursor keeps
// its exact contract).
func (r *Root) ListDir(rel, after string, limit int) (ListPage, FileIdentity, error) {
	return r.ListDirOrdered(rel, after, 0, limit, ListSortName, ListSortAsc)
}

// ListDirOrdered lists rel ordered by (sortKey, orderKey) — the generalized
// face behind ListDir (naslo-nub6p): sortKey∈{name,size,mtime}(缺省 name)、
// orderKey∈{asc,desc}(缺省 asc)。
//
// 序与续页词形:每键一条全序。name 是字节序本身;size/mtime 以 (键值, 名字)
// 复合序——键值平局由名字定序,asc 保字节序、desc 整体反转(desc 的平局段
// 名字同样逆序)。目录内名字唯一,复合序无真平局。续页锚是页窗口的边界
// 条目 (NextValue, NextAfter);续页从锚「之后」开始(排他),恢复位置 =
// 有序集中「不后于锚」的条目数——与名字序的 SearchStrings+跳过锚完全同一
// 规则,只是计数轴换成了复合序。
//
// 成本形状(如实):
//   - name 键:名字来自 getdents,fstatat 只对页窗口支付(NX-0388① 不变;
//     名字轴不需要任何 entry stat)。
//   - size/mtime 键:键值就在 entry 的 stat 里,排序前必须全目录 stat——
//     O(n) fstatat/页,这是非名字键的诚实代价,绝不以 content 索引为
//     listing 权威(qna 02 B8:content 是异步派生视图)。代价带来的可见面
//     差异:此键形状下「窗口外」条目同样被观察,其竞态消失即为 typed
//     失败(名字序里窗口外条目从未被观察,删除不失败页);窗内条目两种
//     键形状同一(竞态消失 = typed 失败,遍历失败不得当空目录成功)。
//
// 锚词形校验(纵深防御,API 层先行校验同一词形):name 键不得携带键值;
// 键值不得缺名字锚。未知键/未知序/非正 limit 逐字 typed 拒。保留命名空间
// 条目不可见、跨代际目录身份随 fd fstat 签发,与名字序同一。
func (r *Root) ListDirOrdered(rel, after string, afterValue int64, limit int, sortKey ListSortKey, orderKey ListSortOrder) (ListPage, FileIdentity, error) {
	segs, err := splitRel(rel)
	if err != nil {
		return ListPage{}, FileIdentity{}, err
	}
	if limit <= 0 {
		return ListPage{}, FileIdentity{}, errs.E(errs.CodeSchemaInvalid,
			"files: list limit must be positive", "limit", fmt.Sprint(limit))
	}
	switch sortKey {
	case "":
		sortKey = ListSortName
	case ListSortName, ListSortSize, ListSortMtime:
	default:
		return ListPage{}, FileIdentity{}, errs.E(errs.CodeSchemaInvalid,
			"files: list sort key is unknown", "sort", string(sortKey))
	}
	switch orderKey {
	case "":
		orderKey = ListSortAsc
	case ListSortAsc, ListSortDesc:
	default:
		return ListPage{}, FileIdentity{}, errs.E(errs.CodeSchemaInvalid,
			"files: list order is unknown", "order", string(orderKey))
	}
	if sortKey == ListSortName && afterValue != 0 {
		return ListPage{}, FileIdentity{}, errs.E(errs.CodeSchemaInvalid,
			"files: the name sort carries no key value", "afterValue", fmt.Sprint(afterValue))
	}
	if after == "" && afterValue != 0 {
		return ListPage{}, FileIdentity{}, errs.E(errs.CodeSchemaInvalid,
			"files: a key value without a name anchor is not a continuation",
			"afterValue", fmt.Sprint(afterValue))
	}
	dir, err := r.walk(segs)
	if err != nil {
		return ListPage{}, FileIdentity{}, err
	}
	defer dir.Close()

	// The directory stream gets its OWN file description (naslo-dq6):
	// F_DUPFD on a dirPin that duplicates the ROOT pin shares the root
	// pin's file description — the directory OFFSET is shared state, so
	// concurrent root listings (and any future shared-offset read) rewound
	// each other mid-pass and silently dropped entries. A fresh openat of
	// the walked name starts every listing at offset 0 on a private
	// description. For the root itself (walk returned a dup of the pin),
	// the fresh description is opened through /proc/self/fd of the pinned
	// fd — that path is process-local and kernel-guaranteed to name the
	// pinned object, so the anchor stays the fd, not a path string.
	streamFd, err := r.openDirStream(dir)
	if err != nil {
		return ListPage{}, FileIdentity{}, err
	}
	df := os.NewFile(uintptr(streamFd), rel)
	defer df.Close()
	dirents, err := df.ReadDir(-1)
	if err != nil {
		return ListPage{}, FileIdentity{}, fmt.Errorf("files: readdir: %w", err)
	}
	names := make([]string, 0, len(dirents))
	for _, e := range dirents {
		if IsReservedSegment(e.Name()) {
			continue // reserved namespaces stay invisible on the data plane
		}
		names = append(names, e.Name())
	}

	if sortKey == ListSortName {
		return r.listByName(dir, names, after, limit, orderKey == ListSortAsc)
	}
	return r.listByKey(dir, names, after, afterValue, limit, sortKey, orderKey == ListSortAsc)
}

// listByName is the name-axis page (naslo-nub6p): byte order asc or its
// full reversal desc, window-only fstatat — the NX-0388① cost shape is
// unchanged because the name axis never needs an entry stat. One sequence
// per direction, one anchor rule each: the page starts at the count of
// names at-or-before the anchor in THAT direction's order.
func (r *Root) listByName(dir *dirPin, names []string, after string, limit int, asc bool) (ListPage, FileIdentity, error) {
	if asc {
		sort.Strings(names)
	} else {
		sort.Slice(names, func(i, j int) bool { return names[i] > names[j] })
	}
	start := 0
	if after != "" {
		if asc {
			start = sort.SearchStrings(names, after)
			if start < len(names) && names[start] == after {
				start++ // cursor is exclusive: the page starts strictly after it
			}
		} else {
			// desc: entries at-or-before the anchor are the names >= after
			// (the sequence counts down); the first strictly-smaller name
			// opens the page. An anchor that raced away counts the same:
			// everything >= it was emitted on earlier pages.
			start = sort.Search(len(names), func(i int) bool { return names[i] < after })
		}
	}
	end := start + limit
	if end > len(names) {
		end = len(names)
	}
	page := ListPage{Entries: make([]DirEntry, 0, end-start), Complete: end >= len(names)}
	for _, name := range names[start:end] {
		st, serr := fstatatFn(dir.fd, name)
		if serr != nil {
			// Raced away between getdents and stat: report it, never skip
			// silently.
			return ListPage{}, FileIdentity{}, mapOpenErring("stat entry", name, serr)
		}
		if int64(st.Dev) != r.pin.id.Dev {
			// A mount switched in under the path (naslo-5vxg): the entry is
			// outside the imported tree and stays invisible on the data
			// plane, same as the reserved namespaces above — the refusal
			// axis matches the walk/open face.
			continue
		}
		page.Entries = append(page.Entries, DirEntry{
			Name: name, IsDir: st.Mode&unix.S_IFMT == unix.S_IFDIR,
			Mode: uint32(st.Mode), Nlink: st.Nlink,
			Size: st.Size, ModTime: time.Unix(st.Mtim.Sec, st.Mtim.Nsec),
			Identity: identityOfStat(st),
		})
	}
	// The continuation anchor is the WINDOW EDGE, not the last emitted
	// entry: a page whose window was entirely foreign-dev entries (skipped
	// above) must still advance — an empty page with an empty anchor and
	// Complete=false would strand pagers (the archive scan fails it as
	// no-progress; an API pager would spin). With no skips the edge IS the
	// last entry's name, so existing pagination is unchanged.
	if !page.Complete && end > start {
		page.NextAfter = names[end-1]
	}
	return page, dir.id, nil
}

// keyedEntry is one stat-observed candidate on a size/mtime walk: the sort
// key travels with its observation so the page build never re-stats.
type keyedEntry struct {
	name string
	key  int64
	st   unix.Stat_t
}

// listByKey is the size/mtime-axis page (naslo-nub6p): the key lives in the
// entry's stat, so EVERY candidate is observed before ordering — O(n)
// fstatat per page (the honest cost of a non-name sort; ListDirOrdered's
// contract comment carries the full statement). Equal keys settle by name:
// asc keeps byte order, desc reverses it — the composite (key, name) is a
// total order because directory names are unique.
func (r *Root) listByKey(dir *dirPin, names []string, after string, afterValue int64, limit int, sortKey ListSortKey, asc bool) (ListPage, FileIdentity, error) {
	ordered := make([]keyedEntry, 0, len(names))
	for _, name := range names {
		st, serr := fstatatFn(dir.fd, name)
		if serr != nil {
			// Observed here means refusable here: on this axis a raced-away
			// entry anywhere (not only inside the page window) is a typed
			// failure — the order cannot be built without it (遍历失败不得
			// 当空目录成功).
			return ListPage{}, FileIdentity{}, mapOpenErring("stat entry", name, serr)
		}
		if int64(st.Dev) != r.pin.id.Dev {
			// A mount switched in under the path (naslo-5vxg): invisible on
			// the data plane, the same skip the window-stat shape applies —
			// skipped BEFORE ordering, so the window edge below is always
			// an emitted entry.
			continue
		}
		key := st.Size
		if sortKey == ListSortMtime {
			key = time.Unix(st.Mtim.Sec, st.Mtim.Nsec).UnixNano()
		}
		ordered = append(ordered, keyedEntry{name: name, key: key, st: st})
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.key != b.key {
			if asc {
				return a.key < b.key
			}
			return a.key > b.key
		}
		if asc {
			return a.name < b.name
		}
		return a.name > b.name
	})
	// The resume rule is the name path's rule counted against the composite:
	// start = entries at-or-before the anchor (afterValue, after) in this
	// order. The unchanged anchor itself counts (cursor exclusive); an entry
	// whose key changed mid-walk lands wherever its NEW key sorts — the same
	// repeat-or-skip class a rename produces on the name axis.
	start := 0
	if after != "" {
		for _, e := range ordered {
			atOrBefore := false
			if asc {
				atOrBefore = e.key < afterValue || (e.key == afterValue && e.name <= after)
			} else {
				atOrBefore = e.key > afterValue || (e.key == afterValue && e.name >= after)
			}
			if atOrBefore {
				start++
			}
		}
	}
	end := start + limit
	if end > len(ordered) {
		end = len(ordered)
	}
	page := ListPage{Entries: make([]DirEntry, 0, end-start), Complete: end >= len(ordered)}
	for _, e := range ordered[start:end] {
		st := e.st
		page.Entries = append(page.Entries, DirEntry{
			Name: e.name, IsDir: st.Mode&unix.S_IFMT == unix.S_IFDIR,
			Mode: uint32(st.Mode), Nlink: st.Nlink,
			Size: st.Size, ModTime: time.Unix(st.Mtim.Sec, st.Mtim.Nsec),
			Identity: identityOfStat(st),
		})
	}
	// The anchor is the window edge in BOTH halves (the key path skipped its
	// foreign-dev entries before ordering, so the edge is always an emitted
	// entry); NextValue is empty (0) exactly when the name is the whole
	// anchor.
	if !page.Complete && end > start {
		page.NextAfter = ordered[end-1].name
		page.NextValue = ordered[end-1].key
	}
	return page, dir.id, nil
}

// ScanNestedMounts parses mountinfo-formatted data (the shape of
// /proc/self/mountinfo) and returns every mount point located STRICTLY below
// rootPath. It is the registration-time observation face for nested mounts
// (NX-0533): a registered root that contains mounts must not be exposed.
// Malformed lines are skipped (unparseable rows carry no mount evidence);
// this is a scanner of a table, not a parser of user input, so best-effort
// skipping is the honest behaviour for kernel-version field drift.
//
// mountinfo 路径字段按内核规则八进制转义(proc(5):\040 空格等),而
// rootPath 是原始串:挂载点先经 unescapeMountField 反转义再与前缀比较,
// 返回值也是反转义后的真实路径——否则含空格路径下的嵌套挂载全部漏报
// (naslo-gw23;remotemount/zfs 的 mountinfo 反转义比对同一形态)。
func ScanNestedMounts(rootPath string, mountinfo []byte) []string {
	root := strings.TrimRight(rootPath, "/")
	if root == "" {
		root = "/"
	}
	// prefix 是「严格在 root 之下」的判据:非 / 根用 root+"/"(根自身的
	// 挂载行天然不匹配);/ 是树根时判据退化为单段 "/"——root+"/" 会变
	// 成 "//" 恒空,/ 之下的一切挂载点全部漏报(naslo-7nt0),根自身的
	// 行由下面的相等排除单独挡掉。
	prefix := root + "/"
	if root == "/" {
		prefix = "/"
	}
	var found []string
	for _, line := range strings.Split(string(mountinfo), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		mountPoint := unescapeMountField(fields[4])
		if mountPoint == root || !strings.HasPrefix(mountPoint, prefix) {
			continue // strictly below the root: a root's own mount row is not nested
		}
		found = append(found, mountPoint)
	}
	return found
}

// unescapeMountField 解码 mountinfo 路径字段的八进制转义(\040 空格、
// \011 制表、\012 换行、\134 反斜杠;内核编码;与 remotemount/storage
// 同一形态,独立实现避免跨包耦合)。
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

// ScanNestedMountsFromProc reads the kernel mount table and reports nested
// mounts under rootPath. A table this process cannot read is a typed failure
// (not an empty scan: absence of evidence is not evidence of absence).
func ScanNestedMountsFromProc(rootPath string) ([]string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, fmt.Errorf("files: read mount table: %w", err)
	}
	return ScanNestedMounts(rootPath, data), nil
}
