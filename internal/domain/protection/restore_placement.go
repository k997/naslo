package protection

// restore_placement.go — 恢复目标的 Storage 锚定寻址词汇与端口
// (naslo-o6gl,architecture.md §8.1 恢复面)。
//
// 票面事实:恢复准入门把 (rootId, rel) 解析成绝对路径、查 Storage 授权、
// 拒绝当前已存在的 symlink 前缀,然后把**绝对路径**冻进 operation;异步
// 执行面之后全部经**基于路径**的文件系统调用写入。gate 与执行之间路径
// 组件可被换成 symlink(TOCTOU)——受理时还是普通目录的组件,执行时已
// 指向 Storage root 之外。
//
// 裁决:冻结计划同时携带 (rootId, rel) 与展示用绝对路径;执行面**重开并
// 钉住 Storage root**(openat O_DIRECTORY|O_NOFOLLOW + fstat 锚),目标
// 遍历与发布全部以**逐组件 O_NOFOLLOW 的锚定 fd 链**完成(与 files 读/
// 写面同族原语:openat/mkdirat/linkat/renameat2/unlinkat 相对钉扎父目录
// fd;dev 复验拒嵌套挂载)。绝对路径退化为展示/引擎派发材料,执行面绝不
// 经它解析任何对象。既有 symlink 前缀拒绝门(装配 resolveRootTarget /
// versionsObjectAbs)原样保留——受理门与执行锚是同一红线的两段。
//
// 平台原语证据(man 2 openat / openat2 / fchmodat;内核 5.6 才有
// openat2,且 Linux fchmodat 忽略 AT_SYMLINK_NOFOLLOW):逐组件
// openat(O_NOFOLLOW) 从钉扎父 fd 前进在所有内核上成立,强度等价于
// openat2(RESOLVE_NO_SYMLINKS) 且更强(中间目录被持有为 fd,发布阶段
// 不再经过路径解析);fchmod 一律经已打开的 fd(unix.Fchmod)而非
// fchmodat。无此原语族的平台(!linux)诚实降级为 typed 拒绝,绝不路径
// 回退(纪律 7)。

import (
	"context"
	"path/filepath"
	"strings"
	"syscall"

	"naslo/internal/errs"
)

// ReasonRestoreRootsNotWired is the honest degradation word for an assembly
// that never wired the restore root resolver (nil port; appsource.go 的
// ReasonAppSourceNotWired 同族:端口缺席是接线事实,逐字披露)。
const ReasonRestoreRootsNotWired = "RESTORE_ROOTS_NOT_WIRED"

// RestoreRootResolver is the execution-face port that resolves the frozen
// target rootId to its bound Storage host path. The resolution happens
// AGAIN at execution (§5.1 每次访问重新核对 Storage 根身份、绑定、挂载状
// 态) — the admission-time host path is never trusted by the executor.
// 装配以 storage.GetBinding 闭合(域不 import storage;archtest (a))。
type RestoreRootResolver interface {
	// RestoreRootPath resolves one rootId to its bound host path. An
	// unaddressable root (no binding row / empty path) is a typed
	// NOT_FOUND — the same word shape the admission gates speak, never a
	// guessed default. Read failures propagate verbatim (fail-closed).
	RestoreRootPath(ctx context.Context, rootID string) (string, error)
}

// EnableRestoreRoots wires the execution-face root resolution port. Must be
// called before RegisterKinds (EnableSnapshots 同款接线纪律);重复接入是
// 接线 bug,typed 拒绝;nil 注入是构造错误(执行面没有寻址事实源不允许
// 存在,fail-closed——RootResolver 同纪律)。
func (s *Service) EnableRestoreRoots(resolver RestoreRootResolver) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if resolver == nil {
		return errs.E(errs.CodeInternal, "protection: restore root resolver is required (fail-closed,无默认)")
	}
	if s.restoreRoots != nil {
		return errs.E(errs.CodeInternal, "protection: restore root resolver is already wired")
	}
	if s.runner != nil {
		return errs.E(errs.CodeInternal, "protection: EnableRestoreRoots must precede RegisterKinds")
	}
	s.restoreRoots = resolver
	return nil
}

// restoreRootsOf returns the wired resolver (nil = 未接入).
func (s *Service) restoreRootsOf() RestoreRootResolver {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restoreRoots
}

// RestorePlacement is the frozen target (or object) placement of one
// restore admission: the Storage root the path lives in (RootID, the spc-*
// uid the files 读面 speaks), the root-relative path (Rel, "" = the root
// itself), and the absolute display path the admission gate resolved from
// (RootID, Rel) and validated (隔离门/预算/NUL 全在 Abs 上)。执行面只消费
// (RootID, Rel);Abs 是展示与既有隔离门的材料,绝不参与执行面解析。
type RestorePlacement struct {
	RootID string // Storage root uid (spc-*);empty = unaddressable
	Rel    string // root-relative path;"" = the root itself
	Abs    string // absolute display path (admission-gated)
}

// validatePlacement pins the frozen placement grammar: a rootId must be
// present, the rel must be a plain root-relative path (empty = root; no
// absolute/`.`/`..`/NUL/over-budget/over-deep segments — 逃逸在冻结面不可
// 表达), and the display abs must be absolute within the byte budget. The
// wiring's own gates (resolveRootTarget/versionsObjectAbs) re-check the
// SAME grammar at admission time against the live tree; this is the frozen
// document's shape gate (纵深防御,单点不豁免复制).
func validatePlacement(p RestorePlacement, what string) error {
	switch {
	case p.RootID == "":
		return errs.E(errs.CodeSchemaInvalid, what+" requires a Storage root id", "field", "targetRootId")
	case strings.HasPrefix(p.Rel, "/"):
		return errs.E(errs.CodeSchemaInvalid, what+" rel must be relative to its Storage root", "field", "targetRel")
	case strings.ContainsRune(p.Rel, 0):
		return errs.E(errs.CodeSchemaInvalid, what+" rel must not contain NUL", "field", "targetRel")
	case len(p.Rel) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, what+" rel exceeds the 4096-byte budget", "field", "targetRel")
	}
	if p.Rel != "" {
		segs := strings.Split(p.Rel, "/")
		if len(segs) > 256 {
			return errs.E(errs.CodeSchemaInvalid, what+" rel exceeds 256 path segments", "field", "targetRel")
		}
		for _, seg := range segs {
			switch {
			case seg == "" || seg == "." || seg == "..":
				return errs.E(errs.CodeSchemaInvalid,
					what+" rel must not contain empty, '.' or '..' segments", "field", "targetRel", "segment", seg)
			case strings.HasPrefix(seg, "-"):
				return errs.E(errs.CodeSchemaInvalid, what+" rel segments must not start with '-' (flag-shaped)", "field", "targetRel", "segment", seg)
			case len(seg) > 255:
				return errs.E(errs.CodeSchemaInvalid, what+" rel segment exceeds 255 bytes", "field", "targetRel", "segment", seg)
			}
		}
	}
	switch {
	case p.Abs == "":
		return errs.E(errs.CodeSchemaInvalid, what+" requires the display absolute path", "field", "target")
	case !strings.HasPrefix(p.Abs, "/"):
		return errs.E(errs.CodeSchemaInvalid, what+" display path must be absolute", "target", p.Abs)
	case strings.ContainsRune(p.Abs, 0):
		return errs.E(errs.CodeSchemaInvalid, what+" display path must not contain NUL")
	case len(p.Abs) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, what+" display path exceeds the 4096-byte budget")
	case filepath.Clean(p.Abs) == "/":
		return errs.E(errs.CodeSchemaInvalid, what+" must not be the filesystem root")
	}
	return nil
}

// anchorRelJoin joins two root-relative rels ("a" + "b/c" → "a/b/c"; either
// side empty returns the other) — the combined address a probe walks from
// the pinned root.
func anchorRelJoin(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	default:
		return a + "/" + b
	}
}

// anchorParentRel strips the final segment of a root-relative rel
// ("" stays "" — the parent of a root-level name is the root itself).
func anchorParentRel(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

// ---------------------------------------------------------------------------
// Anchored execution types — platform-neutral shapes. The constructors and
// methods are platform faces (restore_anchor_linux.go vs
// restore_anchor_other.go); a platform without the openat(O_NOFOLLOW)
// primitive family degrades to typed refusals, never a path fallback.
// ---------------------------------------------------------------------------

// anchorSegment validates one path component handed to the openat family:
// plain names only (no empty/`.`/`..`/slash/NUL/over-long). The anchored
// family is only ever given one validated component — a manifest root or
// item path carrying anything else (e.g. "..") dies here before any walk.
func anchorSegment(seg string) error {
	switch {
	case seg == "" || seg == "." || seg == "..":
		return errs.E(errs.CodeSchemaInvalid,
			"protection: restore path segment must be a plain name: "+seg)
	case strings.IndexByte(seg, 0) >= 0 || strings.IndexByte(seg, '/') >= 0:
		return errs.E(errs.CodeSchemaInvalid, "protection: restore path segment must not contain slashes or NUL")
	case len(seg) > 255:
		return errs.E(errs.CodeSchemaInvalid, "protection: restore path segment exceeds 255 bytes")
	}
	return nil
}

// anchorSegs splits a root-relative rel into validated segments ("" = no
// segments: the root itself).
func anchorSegs(rel string) ([]string, error) {
	if rel == "" {
		return nil, nil
	}
	segs := strings.Split(rel, "/")
	for _, seg := range segs {
		if err := anchorSegment(seg); err != nil {
			return nil, err
		}
	}
	return segs, nil
}

// anchorStat is one observed object on the anchored face: presence, type,
// size, and the identity (dev+ino) fstat'ed off an opened fd or a
// no-follow stat. The identity is the comparison axis of every publish
// proof (the object, never the name). Perm carries the low mode bits
// (the rwx shape the NAMES_CONTENTS_ONLY normalization preserves).
type anchorStat struct {
	Present   bool
	IsDir     bool
	IsRegular bool
	IsLink    bool
	Size      int64
	Perm      uint32
	Dev       uint64
	Ino       uint64
}

// anchorDir is one opened directory pinned by its own fd, carrying the
// identity fstat'ed OFF THAT FD (the identity of the object the fd
// denotes, never of a name). fd < 0 = closed.
type anchorDir struct {
	fd    int
	dev   uint64
	ino   uint64
	mntID uint64
}

// restoreRoot is a re-opened, pinned Storage root: the anchor every target
// traversal and publish of one restore execution hangs from. path is the
// display host path only (engine dispatch material); it is never resolved
// through.
type restoreRoot struct {
	dir  anchorDir
	path string
}

// restoreWorkspace pins one restore execution's target: the Storage root
// anchor, the walked target directory, and the run-private staging
// directory. The executors consume it (and only it) for every target-side
// filesystem act; no executor code resolves a path string.
type restoreWorkspace struct {
	root    *restoreRoot
	target  *anchorDir // pinned after ensureTargetDir
	staging *anchorDir // pinned after ensureStagingDir

	targetRel    string            // root-relative target path
	stagingName  string            // run-private staging directory name
	stagingPath  string            // display path handed to the engine (verified, never trusted)
	archivePerms map[string]uint32 // sanitized USTAR rwx bits applied only at publish
}

// recordArchivePerm remembers only ordinary rwx bits from a validated tar
// header. Staged files remain owner-readable for byte proof even when the
// final restored mode is 000; the final mode is applied through the opened
// inode fd immediately before publication.
func (w *restoreWorkspace) recordArchivePerm(rel string, perm uint32) error {
	if _, err := anchorSegs(rel); err != nil {
		return err
	}
	if w.archivePerms == nil {
		w.archivePerms = make(map[string]uint32)
	}
	w.archivePerms[rel] = perm & 0o777
	return nil
}

func (w *restoreWorkspace) stagedPublishPerm(rel string, fallback uint32) uint32 {
	if perm, ok := w.archivePerms[rel]; ok {
		return perm
	}
	return fallback & 0o777
}

// close releases the workspace's anchors (idempotent; unused anchors carry
// fd < 0).
func (w *restoreWorkspace) close() {
	w.staging.close()
	w.target.close()
	w.root.dir.close()
}

// close releases the pinned fd (idempotent).
func (d *anchorDir) close() {
	if d == nil || d.fd < 0 {
		return
	}
	_ = syscall.Close(d.fd)
	d.fd = -1
}

// openRestoreWorkspace resolves the frozen rootId through the port, pins
// the Storage root, and pins nothing else yet (the conflict/occupied scans
// probe BEFORE any target touch; the target/staging pins follow their
// gates). A nil resolver is the not-wired posture: typed refusal with the
// reason word (appsource.go 的端口缺席同款,纪律 5).
func openRestoreWorkspace(ctx context.Context, resolver RestoreRootResolver, rootID, rel string) (*restoreWorkspace, error) {
	if resolver == nil {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"restore execution is refused: this assembly wires no restore root resolver (RESTORE_ROOTS_NOT_WIRED)",
			"reason", ReasonRestoreRootsNotWired)
	}
	host, err := resolver.RestoreRootPath(ctx, rootID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(host) == "" {
		return nil, errs.E(errs.CodeNotFound,
			"restore root is not addressable (empty binding path)", "rootId", rootID)
	}
	root, err := openRestoreRoot(host)
	if err != nil {
		return nil, err
	}
	return &restoreWorkspace{root: root, targetRel: rel}, nil
}
