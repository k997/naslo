//go:build linux

package files

// write_tree.go — 目录树源的复制/跨根移动(naslo-tijz):树作为单个批 item,
// 与文件 item 共用同一状态机(PENDING→STAGED→DEST_DURABLE→[DELETE_PENDING
// →]DONE)与同一锚定纪律。收据是清单 digest(逐文件 rel+size+sha256 的确定性
// 哈希),存在既有 Digest 证据列:
//
//   - staging 腿:源树带 digest 遍历(读 1)→ 暂存树镜像复制(读 2,复制时同步
//     计算暂存 digest 并逐文件比对源 digest)→ 收据 = 源清单 digest;
//   - STAGED 恢复腿:重算暂存树清单 digest 对收据(读 3,仅恢复时);
//   - 目标 补记 腿:重算目标树清单 digest 对收据;
//   - 跨根 move 的条件删源腿:源树重遍历对收据(内容未变)→ 整树删除。
//
// 符号链接与特殊对象在遍历即 typed 拒绝(含链接的树不复制——链接正是逃逸
// 面;同根 rename 移动整树不经本文件,链接随树原子移动不受影响)。每个名字
// 经 openat(O_NOFOLLOW)+ dev 复验解析,与写面同族纪律。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
	"naslo/internal/errs"
)

// maxTreeWalkEntries bounds one anchored tree walk (staging/manifest/
// source-re-attestation legs):每轮有上限,超限 typed 拒绝保留现场。
const maxTreeWalkEntries = 100000

// treeMember is one regular file observed by a tree walk. Digest is only
// populated when the walk computed content digests.
type treeMember struct {
	Rel    string // slash-relative to the tree root
	Size   int64
	Digest string
}

// treeManifestDigest is the deterministic receipt of a tree: SHA-256 over
// the sorted "rel\x00size\x00digest\n" lines. Sorting makes the digest
// independent of the directory-read order.
func treeManifestDigest(members []treeMember) string {
	sorted := make([]treeMember, len(members))
	copy(sorted, members)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Rel < sorted[j].Rel })
	h := sha256.New()
	for _, m := range sorted {
		fmt.Fprintf(h, "%s\x00%d\x00%s\n", m.Rel, m.Size, m.Digest)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// treeWalk anchored-walks the directory tree at rel under the pinned root.
// Every name resolves through openat(O_NOFOLLOW) + dev revalidation; a
// symlink or special object is a typed refusal (a tree that contains one
// is never copied — the link is exactly the escape surface). The budget
// bounds one walk; exhaustion is a typed refusal that leaves the scene
// intact. withDigest=false collects sizes only (the acceptance leg's quota
// attribution); withDigest=true streams every file through SHA-256 (the
// staging receipt leg). dirs lists every directory rel (excluding the tree
// root itself); files lists the regular members.
func treeWalk(r *Root, rel string, budget *int, withDigest bool) (dirs []string, files []treeMember, err error) {
	segs, err := splitRelWrite(rel)
	if err != nil {
		return nil, nil, err
	}
	if len(segs) == 0 {
		return nil, nil, errs.E(errs.CodeSchemaInvalid, "files: tree walk requires a path below the root")
	}
	pin, err := r.walkWrite(segs)
	if err != nil {
		return nil, nil, err
	}
	defer pin.Close()
	if err := r.walkTreeFrom(pin, "", budget, withDigest, &dirs, &files); err != nil {
		return nil, nil, err
	}
	return dirs, files, nil
}

// walkTreeFrom recurses one pinned directory: the entry stream comes from a
// freshly opened fd (its own file description — never shared with the walk),
// every entry name is opened through the pin with O_NOFOLLOW and dev
// revalidation (same shape as removeUnder).
func (r *Root) walkTreeFrom(pin *dirPin, prefix string, budget *int, withDigest bool, dirs *[]string, files *[]treeMember) error {
	streamFd, oerr := unix.Openat(pin.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if oerr != nil {
		return fmt.Errorf("files: tree walk open stream %s: %w", prefix, oerr)
	}
	sf := os.NewFile(uintptr(streamFd), prefix)
	entries, rerr := sf.ReadDir(-1)
	sf.Close()
	if rerr != nil {
		return fmt.Errorf("files: tree walk read dir %s: %w", prefix, rerr)
	}
	for _, de := range entries {
		*budget--
		if *budget < 0 {
			return errs.E(errs.CodeUnsupported,
				"files: the bounded tree-walk budget is exhausted; the scene is left intact")
		}
		st, serr := fstatAtNoFollow(pin.fd, de.Name())
		if serr != nil {
			return fmt.Errorf("files: tree walk probe %s/%s: %w", prefix, de.Name(), serr)
		}
		if int64(st.Dev) != r.pin.id.Dev {
			return mountBoundary(de.Name(), int64(st.Dev), r.pin.id.Dev)
		}
		rel := de.Name()
		if prefix != "" {
			rel = prefix + "/" + rel
		}
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			child, cerr := r.openDirSegment(pin, de.Name())
			if cerr != nil {
				return fmt.Errorf("files: tree walk open dir %s: %w", rel, cerr)
			}
			*dirs = append(*dirs, rel)
			if werr := r.walkTreeFrom(child, rel, budget, withDigest, dirs, files); werr != nil {
				child.Close()
				return werr
			}
			child.Close()
		case unix.S_IFREG:
			member := treeMember{Rel: rel, Size: st.Size}
			if withDigest {
				digest, n, derr := digestOpenLeaf(r, pin, de.Name())
				if derr != nil {
					return derr
				}
				if n != st.Size {
					// The file changed size between the probe and the read:
					// a receipt over mixed content is never written.
					return errs.E(errs.CodeVersionConflict,
						"files: tree member changed size during the walk: "+rel)
				}
				member.Digest = digest
			}
			*files = append(*files, member)
		default:
			return errs.E(errs.CodeUnsupported,
				"files: tree member is not a regular file or directory (symlinks and special objects are not copied): "+rel,
				"reason", "NON_REGULAR")
		}
	}
	return nil
}

// digestOpenLeaf streams one opened leaf through SHA-256 and returns the
// digest and byte count (the fd is closed by this call).
func digestOpenLeaf(r *Root, pin *dirPin, name string) (string, int64, error) {
	fd, _, err := r.openLeaf(pin, name, unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", 0, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	h := sha256.New()
	n, cerr := io.Copy(h, f)
	if cerr != nil {
		return "", 0, fmt.Errorf("files: digest tree member %s: %w", name, cerr)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// stagingTreeName is the deterministic directory name a staged tree uses
// inside the batch's staging directory (the item's own namespace, keyed by
// seq). The name is recorded in the evidence row (StagingFile), so recovery
// locates the staged tree by the receipt, never by re-deriving the layout.
func stagingTreeName(seq int) string { return fmt.Sprintf("tree-%d", seq) }

// stageTree stages the directory tree at srcRel into
// staging/<batchUID>/tree-<seq>/ (mirroring the source layout) and returns
// the manifest digest receipt plus the tree's total content size (the
// write-face booking leg books content bytes, not the directory inode). The
// walk (read 1) plans and receipts the source; the copy (read 2) streams
// every file through SHA-256 and each staged digest is compared against the
// source digest — a copy that does not reproduce the source content refuses
// here, so the receipt is only ever written over verified material. A stale
// staged tree from an earlier attempt is removed first (the namespace is
// this item's own).
func (s *Service) stageTree(src *Root, srcRel string, staging *Root, batchUID string, seq int) (string, int64, error) {
	budget := maxTreeWalkEntries
	dirs, members, err := treeWalk(src, srcRel, &budget, true)
	if err != nil {
		return "", 0, err
	}
	receipt := treeManifestDigest(members)
	var total int64
	for _, m := range members {
		total += m.Size
	}
	name := stagingTreeName(seq)
	treeRel := batchUID + "/" + name
	// 清建本 item 的暂存树(重入暂存覆盖自己的旧副本,不碰他 item 的暂存物)。
	if present, perr := stagingProbePresent(staging, treeRel); perr != nil {
		return "", 0, perr
	} else if present {
		clearBudget := maxRecursiveDeleteEntries
		if rerr := removeTreeAnchored(staging, treeRel, &clearBudget); rerr != nil {
			return "", 0, fmt.Errorf("files: clear stale staged tree: %w", rerr)
		}
	}
	if err := staging.mkdirAllWrite([]string{batchUID, name}, 0o700); err != nil {
		return "", 0, fmt.Errorf("files: create staged tree root: %w", err)
	}
	for _, dir := range dirs {
		segs := append([]string{batchUID, name}, strings.Split(dir, "/")...)
		if err := staging.mkdirAllWrite(segs, 0o700); err != nil {
			return "", 0, fmt.Errorf("files: create staged dir %s: %w", dir, err)
		}
	}
	for _, m := range members {
		stagedRel := treeRel + "/" + m.Rel
		digest, err := stageTreeFile(src, srcRel, m.Rel, staging, stagedRel)
		if err != nil {
			return "", 0, err
		}
		if digest != m.Digest {
			return "", 0, errs.E(errs.CodeInternal,
				"files: staged tree member does not reproduce the source digest: "+m.Rel)
		}
	}
	// 暂存树的持久性:每个目录(含树根)fsync。目录项与文件内容都已落盘后
	// 才写收据。
	if err := staging.fsyncDirRel(treeRel); err != nil {
		return "", 0, err
	}
	for _, dir := range dirs {
		if err := staging.fsyncDirRel(treeRel + "/" + dir); err != nil {
			return "", 0, err
		}
	}
	if err := staging.fsyncDirRel(batchUID); err != nil {
		return "", 0, err
	}
	return receipt, total, nil
}

// stagingProbePresent reports whether a staging-relative object exists.
func stagingProbePresent(staging *Root, rel string) (bool, error) {
	st, err := staging.probe(rel)
	if err != nil {
		return false, err
	}
	return st.Present, nil
}

// stageTreeFile copies one source tree member into the staged tree, streaming
// the copy through SHA-256, and returns the staged digest. Re-staging goes
// through the caller's anchored clear of the stale copy (removeTreeAnchored),
// so creation is O_EXCL — a name present at creation time is a foreign object
// and is refused, never truncated (naslo-exke3); the source fd is
// dev-revalidated by openRead.
func stageTreeFile(src *Root, srcRel, memberRel string, staging *Root, stagedRel string) (string, error) {
	in, _, err := src.openRead(strings.TrimPrefix(srcRel+"/"+memberRel, "/"))
	if err != nil {
		return "", fmt.Errorf("files: open tree member for staging: %w", err)
	}
	defer in.Close()
	segs, err := splitRelWrite(stagedRel)
	if err != nil {
		return "", err
	}
	parent, err := staging.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return "", fmt.Errorf("files: open staged tree dir: %w", err)
	}
	defer parent.Close()
	// O_EXCL(naslo-exke3):staging 命名空间是 SMB 可写段——清场与逐文件
	// 创建之间被植入的外来对象是占名者,typed 拒绝绝不截断覆盖(stageFile
	// 同款「material is foreign, refusing it is the honest answer」)。
	fd, _, err := staging.openLeaf(parent, segs[len(segs)-1],
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		return "", errs.E(CodeTargetOccupied,
			fmt.Sprintf("files: the staged tree member name is occupied (foreign object in the SMB-writable staging segment): %v", err),
			"stagedRel", stagedRel)
	}
	out := os.NewFile(uintptr(fd), segs[len(segs)-1])
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()
		return "", fmt.Errorf("files: stage tree member: %w", err)
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return "", fmt.Errorf("files: fsync staged tree member: %w", err)
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("files: close staged tree member: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// treeDigestAt computes the manifest digest of the tree at rel under root
// (the STAGED-resume and destination-补记 verification legs).
func treeDigestAt(root *Root, rel string) (string, error) {
	budget := maxTreeWalkEntries
	_, members, err := treeWalk(root, rel, &budget, true)
	if err != nil {
		return "", err
	}
	return treeManifestDigest(members), nil
}

// isTreeSource reports whether rel is a present directory under root (an
// absent object answers false; probe failures are typed errors).
func isTreeSource(root *Root, rel string) (bool, error) {
	return root.probeIsDir(rel)
}
