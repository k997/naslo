//go:build linux

package files

// writefs.go — 写面 *at 原语(naslo-dq6,architecture.md §6.2)。
//
// 写面与读面共享同一条锚定纪律:一切对象解析从钉扎的 root fd 出发,逐段
// openat(O_NOFOLLOW)复验(dev 对比根锚拒挂载逃逸,类型复验拒 symlink/非
// 预期类型),破坏性动词(unlink/rename)只作用于从钉扎父目录 fd 解析出
// 的名字——路径字符串从不参与对象解析,与 datapath.go 读面同族(旧仓
// internal/adapters/host/filefs/filefs.go #44 的搬运落法)。
//
// TOCTOU 收口(写前重证与破坏动词之间不得留下可换名的窗口):
//
//	delete/move 用 token 化临时名握手:先把对象 rename 到同一目录下的
//	".naslo-del-<token>" / ".naslo-mov-<token>"(RENAME_NOREPLACE,原子、
//	拒覆盖),在独占名下 fstat 验证身份等于锚,再执行 unlink 或第二腿
//	rename。验证失败回搬恢复原名(回搬同样 RENAME_NOREPLACE:窗口内并发
//	占名的同名新对象绝不因回搬被 unlink);回搬也失败=效果部分发生、归因
//	未决 → UNRESOLVED+COMMIT_UNCERTAIN 交恢复,绝不假装终态。
//	publish 的收口在 staging 侧:staging 命名空间物理上位于共享树内
//	(SMB 客户端可写),所以发布前先把 part rename 到 staging 目录内的
//	".pub-<token>" 独占名完成对象认领,再搬运到目的名。
//
// token 是服务端确定的批次内唯一串(batchUID+seq / 会话 uid / tr-uid):
// 与对象一一对应,恢复期可重导出临时名;占用冲突=外部对象,typed 拒绝,
// 不盲改名。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// splitRelWrite validates a write-face relative path and splits it into
// segments. Same shape rules as splitRel (absolute, empty, "."/"..", NUL,
// length bounds), except reserved namespace segments ARE allowed: the write
// face legitimately enters the staging and trash namespaces (NormalizeRelPath
// keeps users out; the services own the reserved tree).
func splitRelWrite(rel string) ([]string, error) {
	if rel == "" {
		return nil, nil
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
		if err := validateSegmentShape(seg); err != nil {
			return nil, err
		}
	}
	return segs, nil
}

// validateSegmentShape enforces the openat-safe component form (no reserved
// name check — splitRel/validateSegment layers that on top for the read face).
func validateSegmentShape(seg string) error {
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
	return nil
}

// parentRel strips the final segment of a normalized relative path ("" for a
// path directly under the root).
func parentRel(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

// mountBoundary is the write-face dev-crossing refusal: an object whose dev
// differs from the root anchor's dev sits on a nested mount, outside the
// imported space, and is never served by the data plane (DATA-006).
func mountBoundary(name string, dev int64, anchorDev int64) error {
	return errs.E(CodeMountBoundary,
		fmt.Sprintf("files: %q sits on device %d under a device-%d anchor: nested mount, outside the imported tree",
			name, dev, anchorDev))
}

// openDirSegment opens one validated name under parent as a directory,
// revalidating against the root anchor: O_NOFOLLOW refuses symlinked names,
// the child's dev must equal the anchor dev, and the child must be a
// directory. The fstat is taken ON THE OPENED FD.
func (r *Root) openDirSegment(parent *dirPin, name string) (*dirPin, error) {
	fd, err := unix.Openat(parent.fd, name,
		unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, mapOpenErring("walk", name, err)
	}
	st, err := fstatFn(fd)
	if err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("files: fstat dir %s: %w", name, err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		_ = unix.Close(fd)
		return nil, mountBoundary(name, int64(st.Dev), r.pin.id.Dev)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		_ = unix.Close(fd)
		return nil, errs.E(errs.CodeNotFound, "files: "+name+": not a directory")
	}
	return &dirPin{fd: fd, id: identityOfStat(st)}, nil
}

// walkWrite resolves segs from the pinned root, one openat per segment, for
// the write face. The returned pin is OWNED (callers Close). Unlike the read
// face's walk, reserved namespace segments are accepted (validated by
// splitRelWrite by the caller). For the root itself the pin fd is duplicated
// — a fresh fd for the same object, safe for name-based operations (the
// shared file description is only a concern for directory-offset streams).
func (r *Root) walkWrite(segs []string) (*dirPin, error) {
	cur, err := r.pin.dup()
	if err != nil {
		return nil, err
	}
	for _, seg := range segs {
		next, err := r.openDirSegment(cur, seg)
		_ = cur.Close()
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return cur, nil
}

// openLeaf opens one validated name under parent with the given flags. O_NOFOLLOW
// and O_CLOEXEC are always added; the opened fd is fstat'ed and its dev is
// compared against the root anchor. The returned fd is OWNED.
func (r *Root) openLeaf(parent *dirPin, name string, flags int, perm uint32) (int, FileIdentity, error) {
	fd, err := unix.Openat(parent.fd, name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, perm)
	if err != nil {
		return -1, FileIdentity{}, mapOpenErring("openat", name, err)
	}
	st, err := fstatFn(fd)
	if err != nil {
		_ = unix.Close(fd)
		return -1, FileIdentity{}, fmt.Errorf("files: fstat %s: %w", name, err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		_ = unix.Close(fd)
		return -1, FileIdentity{}, mountBoundary(name, int64(st.Dev), r.pin.id.Dev)
	}
	id := identityOfStat(st)
	// btime 补读(naslo-6tbiy):打开即有的 fd 直接 statx,消费方的
	// SameObject 在两侧都有 btime 时自动升级为复用感知判定。
	id.BtimeNs, _ = btimeOfFd(fd)
	return fd, id, nil
}

// probeStat is one observed object on the write face: identity, file type,
// and presence.
type probeStat struct {
	ID      FileIdentity
	Mode    uint32
	Present bool
}

// probe resolves rel under the root WITHOUT following any symlink (the final
// name is fstat'ed with AT_SYMLINK_NOFOLLOW — a symlink is a present object
// of type S_IFLNK, never a followed alias), and dev-revalidates the name
// against the root anchor. Absence is the honest (zero, false, nil) answer;
// probe failures are typed errors, never masked absence (NX-0503).
func (r *Root) probe(rel string) (probeStat, error) {
	segs, err := splitRelWrite(rel)
	if err != nil {
		return probeStat{}, err
	}
	if len(segs) == 0 {
		return probeStat{}, errs.E(errs.CodeSchemaInvalid, "files: probe requires a path below the root")
	}
	parent, err := r.walkWrite(segs[:len(segs)-1])
	if err != nil {
		// A deterministically absent ancestor (ENOENT/ENOTDIR — mapped to
		// CodeNotFound by mapOpenErring) makes the leaf absent too: this is
		// the same honest absence the path-based face reported via
		// os.Lstat(ENOENT), not a probe failure. Transient refusals
		// (EACCES/EIO/...) keep propagating — 诚实降级,不吞证据.
		if errs.Is(err, errs.CodeNotFound) {
			return probeStat{}, nil
		}
		return probeStat{}, err
	}
	defer parent.Close()
	st, err := fstatatFn(parent.fd, segs[len(segs)-1])
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) && (errno == syscall.ENOENT || errno == syscall.ENOTDIR) {
			return probeStat{}, nil
		}
		return probeStat{}, mapOpenErring("probe", rel, err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		return probeStat{}, mountBoundary(segs[len(segs)-1], int64(st.Dev), r.pin.id.Dev)
	}
	id := identityOfStat(st)
	// btime 不在此补读(naslo-6tbiy):受理/执行面把锚落库,持久列是四元
	// (dev/ino/mtime/size)——这里补 btime 会让接受证据与回读列失配。复用
	// 感知只在回执链的显式观测面(probeWithBtime)开启,持久半边由
	// upload_sessions.staging_btime 专列承载。
	return probeStat{ID: id, Mode: uint32(st.Mode), Present: true}, nil
}

// probeIsDir reports whether rel is a present directory on the write face.
// An absent object answers (false, nil): absence is judged by the caller's
// own handshake legs (probe failures are typed errors, never masked
// absence — NX-0503).
func (r *Root) probeIsDir(rel string) (bool, error) {
	st, err := r.probe(rel)
	if err != nil {
		return false, err
	}
	if !st.Present {
		return false, nil
	}
	return st.Mode&unix.S_IFMT == unix.S_IFDIR, nil
}

// fsyncDirRel fsyncs the directory addressed by dirRel ("" is the root
// itself) through the anchored chain. The durability fact is made on the
// directory fd opened relative to the pinned root — a path-based open would
// follow symlinks and fsync a directory outside the imported tree. The Fsync
// runs through fsyncFdFn so every durability act on this face is bound (and
// mechanism-pinned) to the walked directory object (naslo-4lr).
func (r *Root) fsyncDirRel(dirRel string) error {
	segs, err := splitRelWrite(dirRel)
	if err != nil {
		return err
	}
	dir, err := r.walkWrite(segs)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := fsyncFdFn(dir.fd); err != nil {
		return fmt.Errorf("files: fsync dir %s: %w", dirRel, err)
	}
	return nil
}

// mkdirAllWrite creates the directory chain under the pinned root, one
// mkdirat per segment (0700 staging/quarantine mode; the caller picks). An
// existing segment is accepted only if it is a directory on the anchor's
// device; a non-directory in the chain is refused, never replaced.
func (r *Root) mkdirAllWrite(segs []string, perm uint32) error {
	cur, err := r.pin.dup()
	if err != nil {
		return err
	}
	for _, seg := range segs {
		if err := validateSegmentShape(seg); err != nil {
			_ = cur.Close()
			return err
		}
		if err := unix.Mkdirat(cur.fd, seg, perm); err != nil && !errors.Is(err, syscall.EEXIST) {
			_ = cur.Close()
			return fmt.Errorf("files: mkdir %s: %w", seg, err)
		}
		next, err := r.openDirSegment(cur, seg)
		_ = cur.Close()
		if err != nil {
			return fmt.Errorf("files: mkdir %s: %w", seg, err)
		}
		cur = next
	}
	return cur.Close()
}

// fstatAtNoFollow fstats one name under a directory fd without following
// symlinks. It runs through the fstatatFn seam (datapath.go) so the write
// face's name-based proofs — publish receipts, handshake identity legs —
// are injectable by tests exactly like the read face's.
func fstatAtNoFollow(dirfd int, name string) (unix.Stat_t, error) {
	return fstatatFn(dirfd, name)
}

// fsyncFdFn is the write face's durability seam (旧仓 filefs fault.go 的注入
// 形状): production fsyncs the fd; tests pin WHICH object a durability proof
// bound to. Only the anchored verbs route through it — a durability act that
// resolves its target by path string must never exist on this face.
var fsyncFdFn = func(fd int) error { return unix.Fsync(fd) }

// ---------------------------------------------------------------------------
// Destructive verbs: token-identified temp-name handshake.
// ---------------------------------------------------------------------------

const (
	deleteTempPrefix  = ".naslo-del-"
	moveTempPrefix    = ".naslo-mov-"
	publishTempPrefix = ".pub-"
)

// tempName builds the deterministic temp name for one token, shape-validated
// (token is server-side data: batchUID+seq, session uid, trash uid).
func tempName(prefix, token string) (string, error) {
	name := prefix + token
	if err := validateSegmentShape(name); err != nil {
		return "", errs.E(errs.CodeInternal, "files: invalid temp-name token: "+token)
	}
	return name, nil
}

// errForeignObject reports the handshake's identity-leg refusal: the object
// under the name is NOT the pinned one — a stand-in is never destroyed.
var errForeignObject = errors.New("files: object under the name is not the pinned identity")

// errTargetOccupied is the internal marker of a NOREPLACE loser leg.
var errTargetOccupied = errors.New("files: destination name is occupied")

// errClaimStranded marks a refused publish whose ROLLBACK met a concurrent
// claimant at the part name (naslo-axse): the staged object stays preserved
// under the claim temp name (.pub-<token>). The fact is PRE-effect — nothing
// was named at the destination (never publishApplied), and the
// errTargetOccupied loser contract ("the session keeps its staging" at the
// part name) does not hold. Decidable by errors.Is; re-exportable by the
// token resume leg (publishResume) once the part name frees up.
var errClaimStranded = errors.New("files: the staged object stays under the publish claim name")

// errSourceMissing is the move handshake's first-leg ENOENT made decidable
// (naslo-ibvs): the src name was absent at the claim rename — "nothing
// moved" as a typed fact. Callers must never read (zero, false, nil) as a
// success: that shape is reserved for the completed move only, and dropping
// the distinction once produced a false ACTIVE (SubmitTrash) and a false
// RESTORED (RestoreTrash).
var errSourceMissing = errors.New("files: move source is absent; nothing moved")

// occupiedErr reports the rename-at-destination refusal set.
func occupiedErr(err error) bool {
	return errors.Is(err, syscall.ENOTDIR) ||
		errors.Is(err, syscall.EISDIR) ||
		errors.Is(err, syscall.EEXIST) ||
		errors.Is(err, syscall.ENOTEMPTY)
}

// deleteAnchored removes the object at rel (split into parent segs + base,
// pre-validated) under the pinned root, binding the destruction to the
// anchor identity via a token temp name:
//
//	rename name→tmp (RENAME_NOREPLACE) → fstat tmp == anchor → unlinkat tmp
//
// The rename into the exclusive tmp name closes the window between the
// identity proof and the unlink (the object sits under a name only this
// operation touches). Identity proof failure rolls the name back. The
// unlink's durability is proven on the SAME pinned parent fd inside the
// handshake — never on a path re-resolution an attacker can redirect; a
// failed durability proof is reported with errPublishApplied (deleted=true)
// so callers settle UNRESOLVED+COMMIT_UNCERTAIN, never FAILED, never a fake
// DONE. A failed ROLLBACK after a refused proof leaves the object under the
// token temp name (preserved, never destroyed) and returns (true, error).
// present=false (ENOENT at the first rename) reports "name absent, nothing
// deleted" without touching the tree.
func (r *Root) deleteAnchored(parentSegs []string, base, token string, anchor FileIdentity) (bool, error) {
	tmp, err := tempName(deleteTempPrefix, token)
	if err != nil {
		return false, err
	}
	parent, err := r.walkWrite(parentSegs)
	if err != nil {
		return false, err
	}
	defer parent.Close()
	if err := unix.Renameat2(parent.fd, base, parent.fd, tmp, unix.RENAME_NOREPLACE); err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) && errno == syscall.ENOENT {
			return false, nil
		}
		if occupiedErr(err) {
			return false, fmt.Errorf("files: delete refused: temp name %s occupied by an external object: %w", tmp, err)
		}
		return false, fmt.Errorf("files: delete rename to temp: %w", err)
	}
	st, serr := fstatAtNoFollow(parent.fd, tmp)
	if serr != nil {
		// The entry vanished between the atomic rename and its fstat — not
		// possible for a name we exclusively own; surface it honestly. The
		// restore is NOREPLACE like every rollback leg (naslo-d3mk): a
		// concurrent same-name claimant is never unlinked by it — a failed
		// restore keeps the object under the token name and reports 未决.
		if rerr := unix.Renameat2(parent.fd, tmp, parent.fd, base, unix.RENAME_NOREPLACE); rerr != nil {
			return true, fmt.Errorf("files: delete identity proof failed, restore refused (the object stays under %s): %w (rename back: %v)",
				tmp, serr, rerr)
		}
		return false, fmt.Errorf("files: delete identity proof: %w", serr)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		if rerr := unix.Renameat2(parent.fd, tmp, parent.fd, base, unix.RENAME_NOREPLACE); rerr != nil {
			return true, fmt.Errorf("files: delete on a cross-device object, restore failed: %w (rename back: %v)",
				mountBoundary(base, int64(st.Dev), r.pin.id.Dev), rerr)
		}
		return false, mountBoundary(base, int64(st.Dev), r.pin.id.Dev)
	}
	if !identityOfStat(st).equal(anchor) {
		if rerr := unix.Renameat2(parent.fd, tmp, parent.fd, base, unix.RENAME_NOREPLACE); rerr != nil {
			return true, fmt.Errorf("files: foreign object under the name (restore failed): %w (rename back: %v)",
				errForeignObject, rerr)
		}
		return false, errForeignObject
	}
	if err := unix.Unlinkat(parent.fd, tmp, 0); err != nil {
		return false, fmt.Errorf("files: delete unlink %s: %w", tmp, err)
	}
	// Durability of the unlink binds to the SAME pinned parent fd the
	// handshake acted through (naslo-dq6 残差裁决): fsyncing here can never
	// be redirected to an attacker-planted same-name directory the way a
	// path-based re-resolution would. A failed proof is the post-effect
	// marker: the unlink landed, only its durability is unproven — callers
	// settle UNRESOLVED+COMMIT_UNCERTAIN, never FAILED, never a fake DONE.
	if err := fsyncFdFn(parent.fd); err != nil {
		return true, &publishAppliedError{
			fmt.Errorf("files: delete unlink landed but its durability proof failed: %w", err)}
	}
	return true, nil
}

// deleteResume probes the token temp name in the parent directory of rel and,
// when it carries the pinned identity, unlinks it. This is the crash-recovery
// leg of the handshake: a delete interrupted between the first rename and the
// unlink leaves the object under the temp name, and the deterministic token
// re-derives it. Returns (deleted, found, error).
func (r *Root) deleteResume(parentRelPath, token string, anchor FileIdentity) (bool, bool, error) {
	tmp, err := tempName(deleteTempPrefix, token)
	if err != nil {
		return false, false, err
	}
	segs, err := splitRelWrite(parentRelPath)
	if err != nil {
		return false, false, err
	}
	parent, err := r.walkWrite(segs)
	if err != nil {
		return false, false, err
	}
	defer parent.Close()
	st, err := fstatAtNoFollow(parent.fd, tmp)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return false, false, nil
		}
		return false, false, fmt.Errorf("files: resume delete probe: %w", err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		return false, true, mountBoundary(tmp, int64(st.Dev), r.pin.id.Dev)
	}
	if !identityOfStat(st).equal(anchor) {
		return false, true, nil // a foreign object under the temp name: never touched
	}
	if err := unix.Unlinkat(parent.fd, tmp, 0); err != nil {
		return false, true, fmt.Errorf("files: resume delete unlink: %w", err)
	}
	// Same durability binding as deleteAnchored: the fsync runs on the
	// pinned parent fd, never on a path re-resolution (naslo-dq6 残差裁决).
	if err := fsyncFdFn(parent.fd); err != nil {
		return true, true, &publishAppliedError{
			fmt.Errorf("files: resumed delete unlinked the object but its durability proof failed: %w", err)}
	}
	return true, true, nil
}

// moveAnchored relocates the object at srcRel to dstRel under the same pinned
// root via the token handshake (src→tmp, prove, tmp→dst). The returned
// FileIdentity is the destination entry taken off the final name. Error
// cases:
//   - src name absent: (zero, false, errSourceMissing) — "nothing moved",
//     typed and decidable (naslo-ibvs); a completed move is the only
//     (identity, false, nil).
//   - identity mismatch at tmp: name restored; errForeignObject.
//   - destination occupied at the second leg: name restored; errTargetOccupied.
//   - a failed RESTORE after the object left the src name: (identity, true, err)
//     — the effect is partial, callers settle UNRESOLVED.
func (r *Root) moveAnchored(srcSegs []string, srcBase, dstRel, token string, anchor FileIdentity) (FileIdentity, bool, error) {
	tmp, err := tempName(moveTempPrefix, token)
	if err != nil {
		return FileIdentity{}, false, err
	}
	dstSegs, err := splitRelWrite(dstRel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	srcParent, err := r.walkWrite(srcSegs[:len(srcSegs)-1])
	if err != nil {
		return FileIdentity{}, false, err
	}
	defer srcParent.Close()
	dstParent, err := r.walkWrite(dstSegs[:len(dstSegs)-1])
	if err != nil {
		return FileIdentity{}, false, err
	}
	defer dstParent.Close()

	if err := unix.Renameat2(srcParent.fd, srcBase, srcParent.fd, tmp, unix.RENAME_NOREPLACE); err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) && errno == syscall.ENOENT {
			return FileIdentity{}, false, errSourceMissing
		}
		if occupiedErr(err) {
			return FileIdentity{}, false, fmt.Errorf("files: move refused: temp name %s occupied by an external object: %w", tmp, err)
		}
		return FileIdentity{}, false, fmt.Errorf("files: move rename to temp: %w", err)
	}
	st, serr := fstatAtNoFollow(srcParent.fd, tmp)
	if serr != nil {
		// Same rollback discipline as deleteAnchored (naslo-d3mk): NOREPLACE,
		// never unbinding a concurrent same-name claimant; a failed restore
		// keeps the object under the token name and reports 未决.
		if rerr := unix.Renameat2(srcParent.fd, tmp, srcParent.fd, srcBase, unix.RENAME_NOREPLACE); rerr != nil {
			return FileIdentity{}, true, fmt.Errorf("files: move identity proof failed, restore refused (the object stays under %s): %w (rename back: %v)",
				tmp, serr, rerr)
		}
		return FileIdentity{}, false, fmt.Errorf("files: move identity proof: %w", serr)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		if rerr := unix.Renameat2(srcParent.fd, tmp, srcParent.fd, srcBase, unix.RENAME_NOREPLACE); rerr != nil {
			return identityOfStat(st), true, fmt.Errorf("files: move of a cross-device object, restore failed: %w (rename back: %v)",
				mountBoundary(srcBase, int64(st.Dev), r.pin.id.Dev), rerr)
		}
		return FileIdentity{}, false, mountBoundary(srcBase, int64(st.Dev), r.pin.id.Dev)
	}
	if !identityOfStat(st).equal(anchor) {
		if rerr := unix.Renameat2(srcParent.fd, tmp, srcParent.fd, srcBase, unix.RENAME_NOREPLACE); rerr != nil {
			return identityOfStat(st), true, fmt.Errorf("files: foreign object under the name (restore failed): %w (rename back: %v)",
				errForeignObject, rerr)
		}
		return FileIdentity{}, false, errForeignObject
	}
	if err := unix.Renameat2(srcParent.fd, tmp, dstParent.fd, dstSegs[len(dstSegs)-1], unix.RENAME_NOREPLACE); err != nil {
		// Roll the object back to its original name.
		if rerr := unix.Renameat2(srcParent.fd, tmp, srcParent.fd, srcBase, unix.RENAME_NOREPLACE); rerr != nil {
			return identityOfStat(st), true, fmt.Errorf("files: move to destination failed (restore failed): %w (rename back: %v)", err, rerr)
		}
		if occupiedErr(err) {
			return FileIdentity{}, false, errTargetOccupied
		}
		return FileIdentity{}, false, fmt.Errorf("files: move rename to destination: %w", err)
	}
	// Durability of both directory entries (可见不冒充 durable: the receipt
	// is settled after both parents are fsync'ed through the seam).
	if err := fsyncFdFn(srcParent.fd); err != nil {
		return identityOfStat(st), true, fmt.Errorf("files: fsync source parent after move: %w", err)
	}
	if err := fsyncFdFn(dstParent.fd); err != nil {
		return identityOfStat(st), true, fmt.Errorf("files: fsync destination parent after move: %w", err)
	}
	id := identityOfStat(st)
	dstID, present, err := r.probeAtBase(dstParent, dstSegs[len(dstSegs)-1])
	if err != nil {
		return id, true, fmt.Errorf("files: re-observe moved destination: %w", err)
	}
	if !present || !dstID.SameObject(id) {
		return id, true, fmt.Errorf("files: destination entry vanished under our feet after the move")
	}
	return id, false, nil
}

// moveAnchoredFor is the rel-path front door of moveAnchored: srcRel is
// split into segments (moveAnchored takes the full chain and strips the
// base name itself); dstRel resolves under the same pinned root.
func (r *Root) moveAnchoredFor(srcRel, dstRel, token string, anchor FileIdentity) (FileIdentity, bool, error) {
	srcSegs, err := splitRelWrite(srcRel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	return r.moveAnchored(srcSegs, srcSegs[len(srcSegs)-1], dstRel, token, anchor)
}

// probeAtBase fstats one validated name under a walked directory.
func (r *Root) probeAtBase(dir *dirPin, name string) (FileIdentity, bool, error) {
	st, err := fstatAtNoFollow(dir.fd, name)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return FileIdentity{}, false, nil
		}
		return FileIdentity{}, false, mapOpenErring("probe", name, err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		return FileIdentity{}, false, mountBoundary(name, int64(st.Dev), r.pin.id.Dev)
	}
	return identityOfStat(st), true, nil
}

// moveResume probes the token temp name in the parent of srcRel; when it
// carries the pinned identity it completes the second leg (tmp→dst) for the
// crashed-move recovery. Returns (dstIdentity, resumed, error).
func (r *Root) moveResume(srcRel, dstRel, token string, anchor FileIdentity) (FileIdentity, bool, error) {
	tmp, err := tempName(moveTempPrefix, token)
	if err != nil {
		return FileIdentity{}, false, err
	}
	srcSegs, err := splitRelWrite(srcRel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	dstSegs, err := splitRelWrite(dstRel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	srcParent, err := r.walkWrite(srcSegs[:len(srcSegs)-1])
	if err != nil {
		return FileIdentity{}, false, err
	}
	defer srcParent.Close()
	st, err := fstatAtNoFollow(srcParent.fd, tmp)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return FileIdentity{}, false, nil
		}
		return FileIdentity{}, false, fmt.Errorf("files: resume move probe: %w", err)
	}
	id := identityOfStat(st)
	if int64(st.Dev) != r.pin.id.Dev || !id.equal(anchor) {
		return FileIdentity{}, false, nil // not our object under the temp name
	}
	dstParent, err := r.walkWrite(dstSegs[:len(dstSegs)-1])
	if err != nil {
		return FileIdentity{}, false, err
	}
	defer dstParent.Close()
	if err := unix.Renameat2(srcParent.fd, tmp, dstParent.fd, dstSegs[len(dstSegs)-1], unix.RENAME_NOREPLACE); err != nil {
		return FileIdentity{}, false, fmt.Errorf("files: resume move rename: %w", err)
	}
	if err := fsyncFdFn(srcParent.fd); err != nil {
		return id, true, fmt.Errorf("files: resume move fsync source parent: %w", err)
	}
	if err := fsyncFdFn(dstParent.fd); err != nil {
		return id, true, fmt.Errorf("files: resume move fsync destination parent: %w", err)
	}
	return id, true, nil
}

// ---------------------------------------------------------------------------
// Publish: staging-root → view-root with the claim handshake.
// ---------------------------------------------------------------------------

// publishAnchored names the staged object at dstRel. The staging namespace
// lives INSIDE the shared tree (SMB-writable), so the publish claims the
// staged part first: a RENAME_NOREPLACE into a token temp name in the batch's
// staging directory (an occupied temp name refuses — the object is not ours
// to take twice), then the identity is proven off the claimed name and the
// object is named at the destination (RENAME_NOREPLACE — never overwriting
// an incumbent).
//
// Failures BEFORE the destination rename are pre-effect (the staged object
// stays under its part name, the transfer is resumable). A refused ROLLBACK
// (a window-period claimant took the part name) keeps the staged object
// preserved under the claim temp name and carries the errClaimStranded
// marker — still pre-effect, re-exportable by publishResume (naslo-axse).
// Failures AFTER the destination name took effect carry the
// publishAppliedError marker: the effect is visible and durability/proof is
// incomplete → callers must settle UNRESOLVED+COMMIT_UNCERTAIN, never a
// clean failure.
func (r *Root) publishFrom(staging *Root, srcRel, dstRel, token string) (FileIdentity, error) {
	tmp, err := tempName(publishTempPrefix, token)
	if err != nil {
		return FileIdentity{}, err
	}
	srcSegs, err := splitRelWrite(srcRel)
	if err != nil {
		return FileIdentity{}, err
	}
	dstSegs, err := splitRelWrite(dstRel)
	if err != nil {
		return FileIdentity{}, err
	}
	stagingDir, err := staging.walkWrite(srcSegs[:len(srcSegs)-1])
	if err != nil {
		return FileIdentity{}, err
	}
	defer stagingDir.Close()
	// Claim: atomically move the part name to the token temp name. ENOENT
	// = the staged evidence is gone (StagingLost); EEXIST = an external
	// object squats the claim name for this token.
	if err := unix.Renameat2(stagingDir.fd, srcSegs[len(srcSegs)-1], stagingDir.fd, tmp, unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return FileIdentity{}, fmt.Errorf("files: publish: staged part %s is missing: %w", srcRel, err)
		}
		if occupiedErr(err) {
			return FileIdentity{}, fmt.Errorf("files: publish refused: claim name %s occupied: %w", tmp, err)
		}
		return FileIdentity{}, fmt.Errorf("files: publish claim: %w", err)
	}
	st, serr := fstatAtNoFollow(stagingDir.fd, tmp)
	if serr != nil {
		// The rollback is NOREPLACE like every restore leg (naslo-d3mk;
		// naslo-axse closes the five publish legs the same way): a
		// window-period claimant at the part name is never unlinked; the
		// staged object then stays preserved under the claim name
		// (pre-effect, errClaimStranded) for the token resume leg.
		if rerr := unix.Renameat2(stagingDir.fd, tmp, stagingDir.fd, srcSegs[len(srcSegs)-1], unix.RENAME_NOREPLACE); rerr != nil {
			return FileIdentity{}, fmt.Errorf("files: publish identity proof failed, restore refused (the staged object stays under %s): %v (rename back: %v): %w",
				tmp, serr, rerr, errClaimStranded)
		}
		return FileIdentity{}, fmt.Errorf("files: publish identity proof: %w", serr)
	}
	if int64(st.Dev) != staging.pin.id.Dev {
		if rerr := unix.Renameat2(stagingDir.fd, tmp, stagingDir.fd, srcSegs[len(srcSegs)-1], unix.RENAME_NOREPLACE); rerr != nil {
			return FileIdentity{}, fmt.Errorf("files: publish of a cross-device object, restore refused (the staged object stays under %s): %w (rename back: %v): %w",
				tmp, mountBoundary(tmp, int64(st.Dev), staging.pin.id.Dev), rerr, errClaimStranded)
		}
		return FileIdentity{}, mountBoundary(tmp, int64(st.Dev), staging.pin.id.Dev)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG && st.Mode&unix.S_IFMT != unix.S_IFDIR {
		if rerr := unix.Renameat2(stagingDir.fd, tmp, stagingDir.fd, srcSegs[len(srcSegs)-1], unix.RENAME_NOREPLACE); rerr != nil {
			return FileIdentity{}, fmt.Errorf("files: publish refuses non-regular staged material, restore refused (the object stays under %s) (rename back: %v): %w",
				tmp, rerr, errClaimStranded)
		}
		return FileIdentity{}, errs.E(errs.CodeUnsupported,
			"files: publish refuses non-regular staged material", "reason", "NON_REGULAR")
	}
	dstParent, err := r.walkWrite(dstSegs[:len(dstSegs)-1])
	if err != nil {
		if rerr := unix.Renameat2(stagingDir.fd, tmp, stagingDir.fd, srcSegs[len(srcSegs)-1], unix.RENAME_NOREPLACE); rerr != nil {
			return FileIdentity{}, fmt.Errorf("files: publish destination parent unreachable, restore refused (the staged object stays under %s): %v (rename back: %v): %w",
				tmp, err, rerr, errClaimStranded)
		}
		return FileIdentity{}, fmt.Errorf("files: publish destination parent: %w", err)
	}
	defer dstParent.Close()
	// Second leg: name the claimed object at the destination.
	if err := unix.Renameat2(stagingDir.fd, tmp, dstParent.fd, dstSegs[len(dstSegs)-1], unix.RENAME_NOREPLACE); err != nil {
		// Roll the object back to its part name — NOREPLACE like every
		// restore leg: a window-period claimant is never unlinked. A
		// refused rollback strands the staged object under the claim name
		// as a PRE-effect fact (nothing was named at the destination —
		// never publishApplied, never TARGET_OCCUPIED's intact-part-name
		// contract).
		if rerr := unix.Renameat2(stagingDir.fd, tmp, stagingDir.fd, srcSegs[len(srcSegs)-1], unix.RENAME_NOREPLACE); rerr != nil {
			return identityOfStat(st), fmt.Errorf("files: publish rename to destination failed, restore refused (the staged object stays under %s): %v (rename back: %v): %w",
				tmp, err, rerr, errClaimStranded)
		}
		if occupiedErr(err) {
			return FileIdentity{}, errTargetOccupied
		}
		return FileIdentity{}, fmt.Errorf("files: publish rename to destination: %w", err)
	}
	// From here the destination NAME exists: every remaining failure is a
	// post-effect proof leg (publishApplied).
	id := identityOfStat(st)
	dstID, present, perr := r.probeAtBase(dstParent, dstSegs[len(dstSegs)-1])
	if perr != nil {
		return id, &publishAppliedError{fmt.Errorf("files: publish re-observe destination: %w", perr)}
	}
	if !present || !dstID.SameObject(id) {
		return id, &publishAppliedError{fmt.Errorf("files: published entry vanished under our feet after the rename")}
	}
	if err := fsyncFdFn(dstParent.fd); err != nil {
		return id, &publishAppliedError{fmt.Errorf("files: publish fsync destination parent: %w", err)}
	}
	if err := fsyncFdFn(stagingDir.fd); err != nil {
		return id, &publishAppliedError{fmt.Errorf("files: publish fsync staging dir: %w", err)}
	}
	return id, nil
}

// publishResume probes the publish claim temp name (.pub-<token>) in the
// parent directory of srcRel and, when it carries the pinned identity,
// rolls it back to the part name (RENAME_NOREPLACE — a concurrent claimant
// at the part name is never unlinked; the object then stays under the claim
// name for the next pass). This is the recovery leg of a refused publish
// whose rollback met a claimant (naslo-axse): the token re-derives the
// claim name deterministically, the anchor receipt proves the object is
// this session's own staged material (never a foreign stand-in), and the
// restore makes the part name observable to the normal verify→publish
// chain again. An absent claim name and a foreign object under it both
// answer (false, nil): nothing to resume, nothing touched. The identity
// axis is SameObject (dev+ino): the upload face's durable receipt is the
// inode receipt (naslo-0tik — the same axis openStagedForWrite re-opens its
// own object by), unlike deleteResume/moveResume whose batch anchors carry
// the full four-tuple. The durability of the restore binds to the walked
// parent fd (the fsyncFdFn seam), the same leg every rename on this face
// proves. Returns (resumed, error).
func (r *Root) publishResume(srcRel, token string, anchor FileIdentity) (bool, error) {
	tmp, err := tempName(publishTempPrefix, token)
	if err != nil {
		return false, err
	}
	segs, err := splitRelWrite(srcRel)
	if err != nil {
		return false, err
	}
	parent, err := r.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return false, err
	}
	defer parent.Close()
	st, err := fstatAtNoFollow(parent.fd, tmp)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return false, nil
		}
		return false, fmt.Errorf("files: resume publish probe: %w", err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		return false, mountBoundary(tmp, int64(st.Dev), r.pin.id.Dev)
	}
	cur := identityOfStat(st)
	// btime 补读(naslo-6tbiy):认领名下的对象与回执在两侧都有 btime 时
	// 做复用感知判定——ext4 同号复用的外来对象不再被收编。
	cur.BtimeNs, _ = btimeAt(parent.fd, tmp)
	if !cur.SameObject(anchor) {
		return false, nil // a foreign object under the claim name: never touched
	}
	if err := unix.Renameat2(parent.fd, tmp, parent.fd, segs[len(segs)-1], unix.RENAME_NOREPLACE); err != nil {
		if occupiedErr(err) {
			return false, fmt.Errorf("files: resume publish refused: the part name %s is occupied by an external object: %w",
				segs[len(segs)-1], err)
		}
		return false, fmt.Errorf("files: resume publish rename: %w", err)
	}
	if err := fsyncFdFn(parent.fd); err != nil {
		return false, fmt.Errorf("files: resume publish fsync staging dir: %w", err)
	}
	return true, nil
}

// publishAppliedError marks a publish whose DESTINATION EFFECT has already
// happened (the rename took effect) and whose remaining legs (identity
// re-observation, directory fsync) failed. Callers must settle the item/session
// UNRESOLVED/COMMIT_UNCERTAIN — reporting the effect as a clean failure is
// the lie this marker prevents (2026-10-05 审查裁决).
type publishAppliedError struct{ err error }

func (e *publishAppliedError) Error() string { return e.err.Error() }
func (e *publishAppliedError) Unwrap() error { return e.err }

// publishApplied reports whether err carries the post-effect marker.
func publishApplied(err error) bool {
	var pa *publishAppliedError
	return errors.As(err, &pa)
}

// ---------------------------------------------------------------------------
// Anchored content readers (digest, copy) — regular-file, dev-checked opens.
// ---------------------------------------------------------------------------

// openRead opens rel under the root for reading (O_RDONLY|O_NONBLOCK,
// O_NOFOLLOW + dev revalidation; a non-regular target is refused — IO-03).
func (r *Root) openRead(rel string) (*os.File, FileIdentity, error) {
	segs, err := splitRelWrite(rel)
	if err != nil {
		return nil, FileIdentity{}, err
	}
	if len(segs) == 0 {
		return nil, FileIdentity{}, errs.E(errs.CodeSchemaInvalid, "files: open requires a path below the root")
	}
	parent, err := r.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return nil, FileIdentity{}, err
	}
	defer parent.Close()
	fd, id, err := r.openLeaf(parent, segs[len(segs)-1], unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, FileIdentity{}, err
	}
	// Mode check on the opened fd's fstat: openLeaf returned identity from
	// that fstat; re-fstat for the type bits (identity carries no mode).
	st, serr := fstatFn(fd)
	if serr != nil {
		_ = unix.Close(fd)
		return nil, FileIdentity{}, fmt.Errorf("files: fstat %s: %w", rel, serr)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, FileIdentity{}, errs.E(errs.CodeUnsupported,
			"files: "+segs[len(segs)-1]+": not a regular file", "reason", "NON_REGULAR")
	}
	return os.NewFile(uintptr(fd), rel), id, nil
}

// digestAnchored streams rel through SHA-256: digest, size, and the opened
// object's identity. The content read binds to the opened fd (the object),
// not the name — the same comparison axis the read face pins.
func digestAnchored(ctx context.Context, root *Root, rel string) (string, int64, FileIdentity, error) {
	f, id, err := root.openRead(rel)
	if err != nil {
		return "", 0, FileIdentity{}, err
	}
	defer f.Close()
	h := sha256.New()
	// 逐块观察 ctx(naslo-upaog):commit 腿在会话锁内对 ≤8 GiB staged
	// 对象重哈希,断连/预算到点必须能在块界停止,不无限持锁。
	n, err := copyMemberBounded(ctx, h, f)
	if err != nil {
		return "", 0, FileIdentity{}, fmt.Errorf("files: digest %s: %w", rel, err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, id, nil
}

// ---------------------------------------------------------------------------
// Anchored tree removal (staging cleanup, trash purge).
// ---------------------------------------------------------------------------

// maxRecursiveDeleteEntries bounds one anchored tree deletion (旧仓 purge
// 的有界递归):每轮列举有上限,超限 typed 拒绝保留现场,不无限递归。
const maxRecursiveDeleteEntries = 100000

// removeTreeAnchored deletes the file or directory tree at rel under the
// pinned root, anchored end to end: every name resolves through the walked
// chain (no path strings), directory children are read from a freshly opened
// directory fd (own file description — never shared with the walk), and
// deletion runs deepest-first under a shared entry budget. A budget
// exhaustion, a device crossing, or an unresolvable name is a typed refusal
// that leaves the scene intact — 清空不删计划外对象, and a partial sweep is
// never reported as complete. 无锚变体:顶层条目不做身份复核,调用方自行
// 证身(批删除 runDelete 在锚定证据上比对)或场景自证(独占命名空间)。
func removeTreeAnchored(r *Root, rel string, budget *int) error {
	return r.removeTreeAnchoredAttested(rel, budget, FileIdentity{})
}

// removeTreeAnchoredAttested is the identity-bound front door of
// removeTreeAnchored: anchor 非 zero 时,树删的第一步就是写前身份重证——
// 顶层条目在钉扎父目录 fd 上复核 fstatAtNoFollow 所见与锚相等,不等 =
// errForeignObject(与 deleteAnchored 的握手身份腿同一拒绝集):probe 与
// 树删之间被并发换名(rmdir+mkdir)的替身树绝不删(naslo-4hgk)。复核
// 熔在 removeUnder 的既有 fstat 里,与随后的破坏动词之间不重新解名。
func (r *Root) removeTreeAnchoredAttested(rel string, budget *int, anchor FileIdentity) error {
	segs, err := splitRelWrite(rel)
	if err != nil {
		return err
	}
	if len(segs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "files: tree delete requires a path below the root")
	}
	parent, err := r.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return err
	}
	defer parent.Close()
	return r.removeUnder(parent, segs[len(segs)-1], budget, anchor)
}

// removeUnder deletes one name (file or tree) under the walked directory.
// anchor 非 zero 时,开头那次 fstatAtNoFollow 同时是身份复核:名字下的对象
// 必须就是锚,替身 = errForeignObject typed 拒绝、现场保留。递归与无锚
// 场景传 zero(FileIdentity{})。
func (r *Root) removeUnder(dir *dirPin, name string, budget *int, anchor FileIdentity) error {
	st, err := fstatAtNoFollow(dir.fd, name)
	if err != nil {
		return fmt.Errorf("files: tree delete probe %s: %w", name, err)
	}
	if int64(st.Dev) != r.pin.id.Dev {
		return mountBoundary(name, int64(st.Dev), r.pin.id.Dev)
	}
	if anchor != (FileIdentity{}) && !identityOfStat(st).equal(anchor) {
		return fmt.Errorf("files: tree delete %s: %w", name, errForeignObject)
	}
	*budget--
	if *budget < 0 {
		return errs.E(errs.CodeUnsupported,
			"files: the bounded deletion budget is exhausted; the scene is left intact")
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		if err := unix.Unlinkat(dir.fd, name, 0); err != nil {
			return fmt.Errorf("files: tree delete unlink %s: %w", name, err)
		}
		return nil
	}
	// The directory gets its own fd for the name chain (children resolve
	// through it) and a second, freshly opened fd for the entry stream (its
	// own file description — the stream's offset is private to this pass).
	child, err := r.openDirSegment(dir, name)
	if err != nil {
		return fmt.Errorf("files: tree delete open dir %s: %w", name, err)
	}
	defer child.Close()
	if child.id.Dev != int64(st.Dev) || child.id.Ino != int64(st.Ino) {
		return fmt.Errorf("files: tree delete directory %s: %w", name, errForeignObject)
	}
	// Read the attested directory itself; resolving the parent name again
	// would introduce another replacement window.
	streamFd, oerr := unix.Openat(child.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if oerr != nil {
		return fmt.Errorf("files: tree delete open stream %s: %w", name, oerr)
	}
	sf := os.NewFile(uintptr(streamFd), name)
	names, rerr := sf.ReadDir(-1)
	sf.Close()
	if rerr != nil {
		return fmt.Errorf("files: tree delete read dir %s: %w", name, rerr)
	}
	for _, de := range names {
		if err := r.removeUnder(child, de.Name(), budget, FileIdentity{}); err != nil {
			return err
		}
	}
	if err := unix.Unlinkat(dir.fd, name, unix.AT_REMOVEDIR); err != nil {
		return fmt.Errorf("files: tree delete rmdir %s: %w", name, err)
	}
	return nil
}
