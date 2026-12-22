//go:build linux

package files

// executor.go — 逐 item 执行器(naslo-d9x.5)。
//
// 执行纪律(docs/lessons/persistence.md §2):文件 I/O 全部发生在写事务外,
// ledger 的每次 CAS 是独立短事务;item 状态机是逐段持久化的证据推进:
//
//	PENDING → STAGED → DEST_DURABLE → DELETE_PENDING → DONE   (copy 跳过末段)
//
// 每一步先做完文件事实、再 CAS 落回执,所以崩溃点全部落在两个状态之间,
// recovery(见 recovery.go 的 RedriveBatch 入口)按证据列逐项判定 §9 恢复
// 表四分支:
//
//	补记:目标存在且 digest/身份匹配 → 只记证据,零文件变更
//	部分:可证部分(目的端已发布/源不可证) → 记录 PARTIAL 事实,绝不提升 DONE
//	续做:可证未执行(锚定源仍在、目的端空闲) → 按冻结顺序从断点继续
//	未决:不可判 → UNRESOLVED + COMMIT_UNCERTAIN,永不自动猜
//
// 跨 FS move 的条件删源(architecture.md §6.2):目标复制+durable 落定后,
// 删除源前做 inode 锚 + 写前重证——重新 stat 源,dev/ino/mtime/size 与
// 证据行记录完全一致,且整文件 digest 重核等于 staging 时刻回执(mtime 可被
// 属主级写者按 SMB2 set_info / NFS utimensat 还原到纳秒,四元组一致不等于
// 内容未变,naslo-7td3),才 unlink;任何一项不能证得一致 → 保留源 +
// UNRESOLVED,绝不盲删("move 中篡改源 mtime" 落在这条腿上)。
//
// 同 FS move 用 rename 握手(见下):原子、no-replace,绝不静默覆盖目标。
// 同 FS rename 保留 inode,所以"目标端 inode == 钉扎 inode"就是完成的
// 对象同一性证据(NX-0376 场景②的锚)。
//
// 写面锚定(naslo-dq6):本文件不再出现按路径字符串解析对象的操作。源、
// 目的、staging 一切解析从 Service.view / Service.staging 钉扎 fd 逐段
// openat(O_NOFOLLOW)+ dev 复验;破坏性动词(unlink/move/publish)经
// token 化临时名握手绑定锚定身份(writefs.go),封死"锚定与操作间换名"
// 的 TOCTOU 与 symlink/嵌套挂载逃逸。效果已发生而证明腿失败 →
// UNRESOLVED+COMMIT_UNCERTAIN,绝不记 FAILED 终态谎报未发生。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// Authorizer is the injected current-authorization port (OP-015 naslo shape:
// 恢复续做按当前授权重验;授权判定在域,装配在 cmd). naslo-oivm.3 起判定
// 对象带根轴:rootID 是 spc-* Storage 空间 UID,rel 是根内相对路径——源腿
// 与目标腿分别归因、分别判定(§6.1/§6.2 逐次核对授权)。
type Authorizer interface {
	// Authorize reports whether principal may perform action on rel under
	// rootID. Any non-nil error is a refusal.
	Authorize(ctx context.Context, principal, action, rootID, rel string) error
	// AuthorizeRoot is the root-granular DB judgment (principal + action +
	// rootID) — the per-request evaluation for faces that address many
	// members of ONE root (naslo-df5ix: the archive faces used to
	// re-evaluate the identical root-granular chain once per member,
	// O(members)×(4-6 SQL) inside every HTTP request; the authorization
	// model is root-granular, so members of the same request all collapse
	// to the same verdict). The kernel path leg is NOT part of it: path
	// granularity lives only in the per-path kernel ask, which the archive
	// build runs per member on its pinned root (archive_service.go
	// kernelAsk). Any non-nil error is a refusal.
	AuthorizeRoot(ctx context.Context, principal, action, rootID string) error
}

// Hooks are test seams for crash-window simulation. Production passes zero
// values.
type Hooks struct {
	// StatFile overrides the probe seam (counting tests inject one counter
	// that must see every source and destination probe — 1 per accepted item,
	// never a tree scan). In hook mode the probe resolves by (rootID, rel)
	// path; production has no hook and walks the anchored fd chain.
	StatFile func(rootID, rel string) (os.FileInfo, error)
	// BeforeSourceDelete fires after the destination is proven durable and
	// immediately before the conditional source delete re-attests the source.
	// Simulating an external tamper here (rewriting the file, bumping mtime,
	// swapping the inode — or rewriting the bytes at the same length and
	// RESTORING the exact mtimeNs, the owner-level-writer shape the digest
	// re-check owns, naslo-7td3) exercises the 写前重证 leg: unprovable →
	// 保留源.
	BeforeSourceDelete func(batchUID string, seq int)
	// AtYield fires at every batch-boundary yield, just before the write
	// face goes idle for YieldWindow — only when YieldWindow > 0 (没有窗口
	// 就没有宣布;see service.go RedriveBatch). naslo-zctp: the yield pins
	// key cold-writer admission on this announcement instead of wall-clock
	// idle inference, which host scheduling could counterfeit inside the
	// engine's inter-transaction I/O stretches; nil in production
	// (behavior unchanged).
	AtYield func()

	// AfterPublish fires right after an item's atomic publish rename took
	// effect (copy / move / the resumed STAGED leg alike — every leg goes
	// through Service.publish) and BEFORE the ledger CAS that records it:
	// the exact window a user cancel can land in (naslo-f1zhx) — the effect
	// is a fact on disk while the evidence row still says STAGED. Tests
	// cancel the handler ctx here to pin that the settlement of a landed
	// effect survives the cancellation. nil in production (behavior
	// unchanged).
	AfterPublish func(batchUID string, seq int)

	// naslo-d9x.6 最小增量 — trash crash-window seams (trash.go):
	// BeforeTrashRename fires immediately before the quarantine rename; a
	// non-nil error simulates the rename failing (the ABANDONED arm —
	// authoritative "nothing moved").
	BeforeTrashRename func(trashUID string) error
	// AfterTrashRename fires after the rename took effect and before the
	// durable ACTIVE receipt: a non-nil error is the MF-009 crash window
	// (object in the slot, intent still PREPARED).
	AfterTrashRename func(trashUID string) error
}

// opView is the batch context threaded through one pass. src/dst/staging are
// the pass's pinned anchors (oivm.3: opened per pass from the evidence rows'
// frozen root columns; staging lives on the DESTINATION storage so the
// publish rename stays same-device). delete carries only src/dstRoot"".
// srcRootID/dstRootID are the authorization words of each leg (the frozen
// evidence columns; the pinned anchors and these ids observe the same plan).
type opView struct {
	batchUID  string
	kind      string
	principal string
	srcRootID string
	dstRootID string
	src       *Root
	dst       *Root
	staging   *Root
}

// runState collects ledger-write failures for the Result projection (a lost
// CAS is recorded, never swallowed — silence is how false success is born).
type runState struct {
	errors []string
}

// runItem executes/judges one non-terminal item and returns its post-run
// state. Every file mutation precedes the CAS that records it; the ledger is
// the only writer of item state.
func (s *Service) runItem(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	if !it.HasSrcIdentity {
		// No object identity anchored: neither completion nor non-execution
		// is provable along the evidence bar — 未决 (the rename-shape lesson:
		// 不重执行、不补造).
		return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"the item carries no pinned source identity; neither the effect nor its absence is provable (COMMIT_UNCERTAIN)", Evidence{}, rs)
	}
	switch it.OpKind {
	case KindDelete:
		return s.runDelete(ctx, view, it, rs)
	case KindCopy:
		return s.runCopy(ctx, view, it, rs)
	case KindMove:
		return s.runMove(ctx, view, it, rs)
	}
	return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
		"unsupported operation kind "+it.OpKind, Evidence{}, rs)
}

// runDelete judges/executes a files.delete item (the trash-intent shape of
// the old verdict, simplified: the evidence row IS the intent). Deletable
// sources are any object under the name — regular files, symlinks (the link
// itself, never its target) and directory trees.
func (s *Service) runDelete(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	// delete 的可删集合是"名字下的对象"(正规文件/符号链接/目录树):
	// lstat 形状探测,身份锚在握手/树删腿逐项复验(符号链接删链不删目标)。
	srcID, present, srcMode, err := s.probeSource(view.src, it.SrcRel)
	if err != nil {
		return s.settleIO(it, err, rs)
	}
	isTree := srcMode&unix.S_IFMT == unix.S_IFDIR
	if !present {
		// 不凭 absence 判 DONE: an absent source proves someone deleted it,
		// never that THIS item did (场景⑭ shape). The one exception is the
		// resumable window: a delete interrupted between the handshake's
		// claim rename and the unlink leaves the object under this item's
		// token temp name — deleting it there is attributable.
		if done, rerr := s.resumeDelete(view, it, rs); rerr != nil {
			if publishApplied(rerr) {
				return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
					"the resumed source delete took effect but its durability proof failed: "+rerr.Error(), Evidence{}, rs)
			}
			return s.settleIO(it, rerr, rs)
		} else if done {
			return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
		}
		return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"the source is absent and the deletion's attribution is unprovable — not judged done, not claimed retained", Evidence{}, rs)
	}
	if !srcID.equal(it.SrcIdentity) {
		return s.settleTo(ctx, it, StateFailed, CodeSourceChanged,
			"the source no longer carries the pinned identity; a stand-in object is never deleted", Evidence{}, rs)
	}
	if err := s.authorize(ctx, view, "files.delete", view.srcRootID, it.SrcRel); err != nil {
		return s.annotate(ctx, it, CodePermissionDenied,
			"the source delete is not authorized by the current policy", rs)
	}
	// 目录源走有界 deepest-first 删除(removeTreeAnchored,与清空/purge
	// 同一原语):身份已证(锚相等 + 逐项 dev 复验在删除原语内),unlinkat
	// 只对非目录有定义故非目录保持 token 握手。目录树删除是多步效果:
	// 中途失败现场保留(有界预算耗尽/不可解名),FAILED 携带 typed 原因,
	// 已删部分可由重新列举观察——绝不判 DONE。
	if isTree {
		// 写前身份重证(naslo-o4fcw,4hgk 同一纪律在批面的落地):probe 的
		// 身份复核与树删收口 fstat 之间是换名窗口,树删原语带锚执行——
		// 名字下的对象不是 probe 所证的那个,替身树绝不删。
		budget := maxRecursiveDeleteEntries
		if err := view.src.removeTreeAnchoredAttested(it.SrcRel, &budget, it.SrcIdentity); err != nil {
			if errors.Is(err, errForeignObject) {
				return s.settleTo(ctx, it, StateFailed, CodeSourceChanged,
					"the directory tree under the name is not the probed identity (a stand-in tree is never deleted)", Evidence{}, rs)
			}
			return s.settleTo(ctx, it, StateFailed, CodeIOError,
				"the directory tree deletion did not complete: "+err.Error(), Evidence{}, rs)
		}
		if err := view.src.fsyncDirRel(parentRel(it.SrcRel)); err != nil {
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the directory tree was deleted but its parent's durability proof failed: "+err.Error(), Evidence{}, rs)
		}
		return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
	}
	deleted, err := s.deleteAnchored(view, it, it.SrcIdentity)
	if err != nil {
		if publishApplied(err) {
			// The unlink landed through the handshake; only its durability
			// proof failed — effect happened, 未决, never FAILED, never a
			// fake DONE (naslo-dq6 残差裁决: the fsync binds to the pinned
			// parent fd inside the handshake).
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the source delete took effect but its durability proof failed: "+err.Error(), Evidence{}, rs)
		}
		if errors.Is(err, errForeignObject) {
			return s.settleTo(ctx, it, StateFailed, CodeSourceChanged,
				"the object under the source name changed between anchoring and the delete: a stand-in object is never deleted", Evidence{}, rs)
		}
		return s.settleIO(it, err, rs)
	}
	if !deleted {
		// The name vanished between the identity proof and the handshake:
		// not this call's deletion.
		return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"the source vanished during the delete window; the deletion's attribution is unprovable", Evidence{}, rs)
	}
	// The unlink's durability was proven on the pinned parent fd inside the
	// handshake (writefs.go deleteAnchored) — nothing left to prove here.
	return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
}

// deleteToken names the handshake temp-name token of one item (deterministic
// from the evidence row: batch uid + seq — recovery re-derives it).
func deleteToken(view opView, seq int) string {
	return "del-" + view.batchUID + "-" + strconv.Itoa(seq)
}

// moveToken names the handshake temp-name token of one move item.
func moveToken(view opView, seq int) string {
	return "mov-" + view.batchUID + "-" + strconv.Itoa(seq)
}

// deleteAnchored runs the token temp-name delete handshake for one item's
// source, returning (deleted, error) with the semantics of
// (*Root).deleteAnchored.
func (s *Service) deleteAnchored(view opView, it *ItemRecord, anchor FileIdentity) (bool, error) {
	segs, err := splitRelWrite(it.SrcRel)
	if err != nil {
		return false, err
	}
	return view.src.deleteAnchored(segs[:len(segs)-1], segs[len(segs)-1], deleteToken(view, it.Seq), anchor)
}

// resumeDelete re-derives this item's delete temp name and, when the object
// sits under it with the pinned identity, unlinks it (crash-window completion).
func (s *Service) resumeDelete(view opView, it *ItemRecord, _ *runState) (bool, error) {
	deleted, _, err := view.src.deleteResume(parentRel(it.SrcRel), deleteToken(view, it.Seq), it.SrcIdentity)
	return deleted, err
}

// runCopy is the PENDING/STAGED/DEST_DURABLE state machine of files.copy.
func (s *Service) runCopy(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	switch it.State {
	case StatePending:
		return s.runCopyPending(ctx, view, it, rs)
	case StateStaged:
		destID, done := s.stageVerifiedPublish(ctx, view, it, rs)
		if done {
			return it.State
		}
		if err := s.settleErr(ctx, it, StateDestDurable, "", "", Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs); err != nil {
			return it.State
		}
		return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
	case StateDestDurable:
		destID, present, err := s.lstatIdentity(view.dst, it.DstRel)
		if err != nil {
			return s.settleIO(it, err, rs)
		}
		// 补记: the published identity receipt matches the object under the
		// destination name — the effect is proven, record the receipt only.
		if !present || !destID.SameObject(it.DestIdentity) {
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the published destination is no longer observable with the receipt identity (COMMIT_UNCERTAIN)", Evidence{}, rs)
		}
		return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
	}
	return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
		"copy item in unexpected state "+it.State, Evidence{}, rs)
}

func (s *Service) runCopyPending(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	srcID, present, srcMode, err := s.probeSource(view.src, it.SrcRel)
	if err != nil {
		return s.settleIO(it, err, rs)
	}
	if !present {
		return s.settleTo(ctx, it, StateFailed, CodeSourceMissing,
			"the source is gone; the copy never ran and cannot run on an absent object", Evidence{}, rs)
	}
	isTree := srcMode&unix.S_IFMT == unix.S_IFDIR
	if !isTree && srcMode&unix.S_IFMT != unix.S_IFREG {
		return s.settleIO(it, nonRegularRefusal(it.SrcRel), rs)
	}
	if !srcID.equal(it.SrcIdentity) {
		return s.settleTo(ctx, it, StateFailed, CodeSourceChanged,
			"the source no longer carries the pinned identity; the copy never ran on this object", Evidence{}, rs)
	}
	if _, dPresent, err := s.lstatIdentity(view.dst, it.DstRel); err != nil {
		return s.settleIO(it, err, rs)
	} else if dPresent {
		// A source-pinned item has PROVEN it never published, so an occupied
		// destination is an external object: no-replace refuses honestly,
		// overwrite is never granted without a current target version.
		return s.settleTo(ctx, it, StateFailed, CodeTargetOccupied,
			"the destination exists; overwrite requires a re-authorized current target version", Evidence{}, rs)
	}
	// 源读取授权与目的写入授权分别核对(§6.1/§6.2 逐次核对授权):
	// copy 把源内容复制到调用者可写处即完成读出——未授权读源不可因
	// 目的端可写而成立(2026-10-05 审查裁决)。files.copy 钉在源根的
	// SrcRel,files.write 钉在目标根的 DstRel——两根各自归因、各自判定
	//(oivm.3:move/copy 源目标分别校验)。
	if err := s.authorize(ctx, view, "files.copy", view.srcRootID, it.SrcRel); err != nil {
		return s.annotate(ctx, it, CodePermissionDenied,
			"the copy is not authorized to read the source by the current policy", rs)
	}
	if err := s.authorize(ctx, view, "files.write", view.dstRootID, it.DstRel); err != nil {
		return s.annotate(ctx, it, CodePermissionDenied,
			"the copy is not authorized by the current policy", rs)
	}
	var digest string
	if isTree {
		// 目录树源:暂存整树(镜像布局 + 逐文件 digest 比对),收据 = 清单
		// digest;发布是一棵树的原子 rename(与文件 item 同一握手)。
		var treeTotal int64
		digest, treeTotal, err = s.stageTree(view.src, it.SrcRel, view.staging, view.batchUID, it.Seq)
		it.BookedBytes = treeTotal
	} else {
		digest, err = s.stageFile(view.src, it.SrcRel, view.staging, view.batchUID, it.Seq)
	}
	if err != nil {
		return s.settleIO(it, err, rs)
	}
	it.StagingDir, it.StagingFile = view.batchUID, stagingName(it.Seq, isTree)
	if err := s.settleErr(ctx, it, StateStaged, "", "", Evidence{
		Digest: digest, StagingDir: it.StagingDir, StagingFile: it.StagingFile,
	}, rs); err != nil {
		return it.State
	}
	destID, err := s.publish(view, it)
	if err != nil {
		if publishApplied(err) {
			// The destination name EXISTS; its proof/durability leg failed.
			// The effect happened — 未决 with the visible identity, never
			// FAILED (已发生效果不得谎报为未发生, 2026-10-05 审查裁决).
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the publish rename took effect; destination proof/durability is unproven: "+err.Error(),
				Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs)
		}
		// Pre-effect failure: the staged part stays (or is this item's to
		// retire); other items' staged material is never touched.
		if errors.Is(err, errTargetOccupied) {
			// 窗口期占名与受理预检是同一事实(NOREPLACE 败者,确定性失
			// 败,重试永不自愈——naslo-de6v0):TARGET_OCCUPIED 给出「换
			// 目标名」的指引,不与预检腿分诊不一致地折进 IO_ERROR。
			s.retireStagedPart(view.staging, it)
			return s.settleTo(ctx, it, StateFailed, CodeTargetOccupied,
				"the destination was taken during the publish window; the staged part was never published", Evidence{}, rs)
		}
		s.retireStagedPart(view.staging, it)
		return s.settleIO(it, err, rs)
	}
	if err := s.settleErr(ctx, it, StateDestDurable, "", "", Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs); err != nil {
		return it.State
	}
	if err := s.settleErr(ctx, it, StateDone, "", "", Evidence{}, rs); err != nil {
		return it.State
	}
	s.retireStagedPart(view.staging, it)
	return StateDone
}

// stageVerifiedPublish resumes a STAGED item: verify the staging evidence
// (digest), re-attest the source (staging must not publish stale content),
// judge the destination (present+matching digest → 补记; present+foreign →
// 未决, an unknown publish is never overwritten — REPLACE 非豁免), and on
// an empty destination re-issue the atomic publish. It reports
// terminal=true when the item state was settled by this call (DONE via 补记,
// FAILED, UNRESOLVED, or a recorded ledger failure) and the caller must not
// continue; on terminal=false the item is published at the destination and
// the caller proceeds to the post-publish state machine.
func (s *Service) stageVerifiedPublish(ctx context.Context, view opView, it *ItemRecord, rs *runState) (FileIdentity, bool) {
	stagedRel := stagedRelPath(it)
	_, stagingPresent, err := s.stagingIdentity(view.staging, stagedRel)
	if err != nil {
		s.settleIO(it, err, rs)
		return FileIdentity{}, true
	}
	if stagingPresent {
		dg, _, err := s.digestStaged(ctx, view.staging, stagedRel)
		if err != nil {
			s.settleIO(it, err, rs)
			return FileIdentity{}, true
		}
		if dg != it.Digest {
			s.settleTo(ctx, it, StateUnresolved, CodeDigestMismatch,
				"the staged content does not match its durable digest receipt (COMMIT_UNCERTAIN)", Evidence{}, rs)
			return FileIdentity{}, true
		}
	}
	// 源一致性: staging matches the recorded digest, so the source content is
	// pinned by that digest — the source anchor must still match, or resuming
	// would publish content the source no longer has (部分 not lifted).
	srcID, srcPresent, srcMode, err := s.probeSource(view.src, it.SrcRel)
	if err != nil {
		s.settleIO(it, err, rs)
		return FileIdentity{}, true
	}
	isTree := srcMode&unix.S_IFMT == unix.S_IFDIR
	if srcPresent && !isTree && srcMode&unix.S_IFMT != unix.S_IFREG {
		s.settleIO(it, nonRegularRefusal(it.SrcRel), rs)
		return FileIdentity{}, true
	}
	if !srcPresent || !srcID.equal(it.SrcIdentity) {
		s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"the source changed while the item was staged; resuming the publish would not reproduce the original effect (COMMIT_UNCERTAIN)", Evidence{}, rs)
		return FileIdentity{}, true
	}
	destID, dPresent, err := s.lstatIdentity(view.dst, it.DstRel)
	if err != nil {
		s.settleIO(it, err, rs)
		return FileIdentity{}, true
	}
	if dPresent {
		dg, _, err := s.digestView(ctx, view.dst, it.DstRel)
		if err != nil {
			s.settleIO(it, err, rs)
			return FileIdentity{}, true
		}
		if dg == it.Digest {
			// 补记: 目标存在且 digest 与 staged 证据一致 → 只记回执,零文件变更.
			if err := s.settleErr(ctx, it, StateDone, "", "", Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs); err != nil {
				return FileIdentity{}, true
			}
			s.retireStagedPart(view.staging, it)
			return FileIdentity{}, true
		}
		s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"a destination entry is present whose content is not provably this item's staged digest; an unknown publish is never overwritten (COMMIT_UNCERTAIN)", Evidence{}, rs)
		return FileIdentity{}, true
	}
	if !stagingPresent {
		s.settleTo(ctx, it, StateFailed, CodeStagingLost,
			"staging evidence is gone and no entry was published; the item cannot continue", Evidence{}, rs)
		return FileIdentity{}, true
	}
	if err := s.authorize(ctx, view, "files.copy", view.srcRootID, it.SrcRel); err != nil {
		s.settleTo(ctx, it, StateUnresolved, CodePermissionDenied,
			"the publish resume is not authorized to read the source by the current policy", Evidence{}, rs)
		return FileIdentity{}, true
	}
	if err := s.authorize(ctx, view, "files.write", view.dstRootID, it.DstRel); err != nil {
		s.settleTo(ctx, it, StateUnresolved, CodePermissionDenied,
			"the publish resume is not authorized by the current policy", Evidence{}, rs)
		return FileIdentity{}, true
	}
	destID, err = s.publish(view, it)
	if err != nil {
		if publishApplied(err) {
			s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the publish rename took effect; destination proof/durability is unproven: "+err.Error(),
				Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs)
			return FileIdentity{}, true
		}
		if errors.Is(err, errTargetOccupied) {
			// 同 naslo-de6v0:恢复续做的发布腿同分诊;staging 处置保持
			// 该腿既有语义(不 retire),只正证据码。
			s.settleTo(ctx, it, StateFailed, CodeTargetOccupied,
				"the destination was taken during the publish resume window; the staged part was never published", Evidence{}, rs)
			return FileIdentity{}, true
		}
		s.settleIO(it, err, rs)
		return FileIdentity{}, true
	}
	return destID, false
}

// runMove is the state machine of files.move (same-FS rename and cross-FS
// copy+conditional-delete legs share the evidence states).
func (s *Service) runMove(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	switch it.State {
	case StatePending:
		return s.runMovePending(ctx, view, it, rs)
	case StateStaged:
		destID, done := s.stageVerifiedPublish(ctx, view, it, rs)
		if done {
			return it.State
		}
		if err := s.settleErr(ctx, it, StateDestDurable, "", "", Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs); err != nil {
			return it.State
		}
		if err := s.settleErr(ctx, it, StateDeletePending, "", "", Evidence{}, rs); err != nil {
			return it.State
		}
		return s.deleteSource(ctx, view, it, rs)
	case StateDestDurable, StateDeletePending:
		destID, present, err := s.lstatIdentity(view.dst, it.DstRel)
		if err != nil {
			return s.settleIO(it, err, rs)
		}
		if !present || !destID.SameObject(it.DestIdentity) {
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the published destination is no longer observable with the receipt identity (COMMIT_UNCERTAIN)", Evidence{}, rs)
		}
		if it.State == StateDestDurable {
			if err := s.settleErr(ctx, it, StateDeletePending, "", "", Evidence{}, rs); err != nil {
				return it.State
			}
		}
		return s.deleteSource(ctx, view, it, rs)
	}
	return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
		"move item in unexpected state "+it.State, Evidence{}, rs)
}

func (s *Service) runMovePending(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	srcID, srcPresent, srcMode, err := s.probeSource(view.src, it.SrcRel)
	if err != nil {
		return s.settleIO(it, err, rs)
	}
	if !srcPresent {
		return s.runMoveSourceGone(ctx, view, it, rs)
	}
	isTree := srcMode&unix.S_IFMT == unix.S_IFDIR
	if !isTree && srcMode&unix.S_IFMT != unix.S_IFREG {
		return s.settleIO(it, nonRegularRefusal(it.SrcRel), rs)
	}
	if !srcID.equal(it.SrcIdentity) {
		return s.settleTo(ctx, it, StateFailed, CodeSourceChanged,
			"the source no longer carries the pinned identity; the move never ran on this object", Evidence{}, rs)
	}
	if _, dPresent, err := s.lstatIdentity(view.dst, it.DstRel); err != nil {
		return s.settleIO(it, err, rs)
	} else if dPresent {
		return s.settleTo(ctx, it, StateFailed, CodeTargetOccupied,
			"the destination exists; the move requires a free destination", Evidence{}, rs)
	}
	// 源/目标两腿分别归因、分别判权(oivm.3):files.move 钉源根的 SrcRel,
	// files.write 钉目标根的 DstRel——两根各自过 EffectiveStorageRW
	// (§6.1/§6.2 逐次核对)。目标腿动词与受理门(Submit KindMove)及
	// Rename/stageVerifiedPublish 恢复腿一致(naslo-ioh00:此前执行腿用
	// files.move,任何未来按词区分的授权器会得到受理通过/执行拒绝的
	// 不一致)。
	if err := s.authorize(ctx, view, "files.move", view.srcRootID, it.SrcRel); err != nil {
		return s.annotate(ctx, it, CodePermissionDenied,
			"the move is not authorized on the source by the current policy", rs)
	}
	if err := s.authorize(ctx, view, "files.write", view.dstRootID, it.DstRel); err != nil {
		return s.annotate(ctx, it, CodePermissionDenied,
			"the move is not authorized on the destination by the current policy", rs)
	}
	if _, ok, err := s.statDirIdentity(view.dst, parentRel(it.DstRel)); err != nil {
		return s.settleIO(it, err, rs)
	} else if !ok {
		return s.settleTo(ctx, it, StateFailed, CodeIOError,
			"the destination parent directory is not reachable", Evidence{}, rs)
	}
	// 同根 move 保持 rename 握手(原子 no-replace);跨根 move(含同设备
	// 的嵌套空间)一律走复制+条件删源腿——§6.2「跨空间移动先复制并校验,
	// 删除源前重新核对源身份和内容」,rename 原语只在单一钉扎根内有定义。
	if view.src.Path() == view.dst.Path() {
		// 同根: the token temp-name handshake (rename→prove→rename — 原子
		// no-replace, never a silent overwrite, and the swap window between
		// the identity proof and the namespace effect is closed by the claim).
		destID, partial, err := s.moveAnchored(view, it, srcID)
		if err != nil {
			if errors.Is(err, errTargetOccupied) {
				return s.settleTo(ctx, it, StateFailed, CodeTargetOccupied,
					"the destination was taken during the move window; the move never overwrote it", Evidence{}, rs)
			}
			if errors.Is(err, errForeignObject) {
				return s.settleTo(ctx, it, StateFailed, CodeSourceChanged,
					"the object under the source name changed between anchoring and the move; a stand-in object is never moved", Evidence{}, rs)
			}
			if errors.Is(err, errSourceMissing) {
				// The source vanished between the pre-probe and the claim
				// rename (naslo-ibvs): the move never ran on anything — the
				// honest SOURCE_MISSING, never a DONE with empty evidence.
				return s.settleTo(ctx, it, StateFailed, CodeSourceMissing,
					"the source vanished during the move window; the move never ran", Evidence{}, rs)
			}
			if partial {
				// The object left the source name and the rollback failed:
				// effect partial, attribution unprovable → 未决.
				return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
					"the source was renamed into the move handshake and could not be restored: "+err.Error(), Evidence{}, rs)
			}
			return s.settleIO(it, err, rs)
		}
		return s.settleTo(ctx, it, StateDone, "", "", Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs)
	}
	// 跨根: copy → durable → 条件删源 (删前重证).
	var digest string
	if isTree {
		// 目录树源的跨根移动:暂存整树 + 清单收据;发布后按同一收据重证
		// 源树内容未变才整树删除(§6.2 跨空间移动纪律,树粒度同纪律)。
		var treeTotal int64
		digest, treeTotal, err = s.stageTree(view.src, it.SrcRel, view.staging, view.batchUID, it.Seq)
		it.BookedBytes = treeTotal
	} else {
		digest, err = s.stageFile(view.src, it.SrcRel, view.staging, view.batchUID, it.Seq)
	}
	if err != nil {
		return s.settleIO(it, err, rs)
	}
	it.StagingDir, it.StagingFile = view.batchUID, stagingName(it.Seq, isTree)
	if err := s.settleErr(ctx, it, StateStaged, "", "", Evidence{
		Digest: digest, StagingDir: it.StagingDir, StagingFile: it.StagingFile,
	}, rs); err != nil {
		return it.State
	}
	destID, err := s.publish(view, it)
	if err != nil {
		if publishApplied(err) {
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the publish rename took effect; destination proof/durability is unproven: "+err.Error(),
				Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs)
		}
		if errors.Is(err, errTargetOccupied) {
			// 同 naslo-de6v0:跨根 move 发布腿的窗口期占名与预检/同根腿
			// 同分诊——TARGET_OCCUPIED,不折 IO_ERROR。
			s.retireStagedPart(view.staging, it)
			return s.settleTo(ctx, it, StateFailed, CodeTargetOccupied,
				"the destination was taken during the publish window; the staged part was never published", Evidence{}, rs)
		}
		s.retireStagedPart(view.staging, it)
		return s.settleIO(it, err, rs)
	}
	if err := s.settleErr(ctx, it, StateDestDurable, "", "", Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs); err != nil {
		return it.State
	}
	if err := s.settleErr(ctx, it, StateDeletePending, "", "", Evidence{}, rs); err != nil {
		return it.State
	}
	return s.deleteSource(ctx, view, it, rs)
}

// runMoveSourceGone judges the move arms whose source name is empty: the
// 补记 leg (destination carries the pinned inode — same-FS renames preserve
// dev+ino) and the crash-resume leg (the object sits under this item's move
// token, proven by identity, and the second rename leg can be completed).
// A source name that is simply gone with nothing to show for it is an
// honest SOURCE_MISSING (the move never ran).
func (s *Service) runMoveSourceGone(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	destID, dPresent, err := s.lstatIdentity(view.dst, it.DstRel)
	if err != nil {
		return s.settleIO(it, err, rs)
	}
	if dPresent {
		if destID.SameObject(it.SrcIdentity) {
			// 补记 (场景②): the source end is free and the destination carries
			// the PINNED inode — a same-FS rename preserves dev+ino, so the
			// object correspondence is proven. Durability of the rename's
			// directory entries is settled by fsyncing both parents before
			// the receipt (可见不冒充 durable); the fsyncs run through the
			// anchored seam (fsyncFdFn) bound to the walked directory
			// objects, never a path re-resolution (naslo-4lr).
			if err := view.src.fsyncDirRel(parentRel(it.SrcRel)); err != nil {
				return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
					"the recovered move is visible with the pinned identity but its source parent's durability is unproven: "+err.Error(), Evidence{}, rs)
			}
			if err := view.dst.fsyncDirRel(parentRel(it.DstRel)); err != nil {
				return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
					"the recovered move is visible with the pinned identity but its destination parent's durability is unproven: "+err.Error(), Evidence{}, rs)
			}
			return s.settleTo(ctx, it, StateDone, "", "", Evidence{DestDev: destID.Dev, DestIno: destID.Ino}, rs)
		}
		return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"the destination entry does not carry the pinned identity; the rename attribution is unprovable (COMMIT_UNCERTAIN)", Evidence{}, rs)
	}
	// 断点续做: a move interrupted between the handshake's first rename and
	// the destination naming leaves the object under the item's token temp
	// name with the pinned identity — completing leg two is attributable.
	// The handshake only ever runs same-root (跨根走复制腿,不经握手), so
	// the resume leg is gated on the same condition — a cross-root PENDING
	// move with an empty source has no token temp name to complete.
	if view.src.Path() == view.dst.Path() {
		if id, resumed, err := view.src.moveResume(it.SrcRel, it.DstRel, moveToken(view, it.Seq), it.SrcIdentity); err != nil {
			return s.settleIO(it, err, rs)
		} else if resumed {
			return s.settleTo(ctx, it, StateDone, "", "", Evidence{DestDev: id.Dev, DestIno: id.Ino}, rs)
		}
	}
	return s.settleTo(ctx, it, StateFailed, CodeSourceMissing,
		"the source is gone and the move never ran", Evidence{}, rs)
}

// moveAnchored runs the token temp-name move handshake for one item.
// Returns (destIdentity, partial, error) — partial marks the
// restore-failed arm (the object left the source name and cannot come back),
// which settles UNRESOLVED.
func (s *Service) moveAnchored(view opView, it *ItemRecord, srcID FileIdentity) (FileIdentity, bool, error) {
	srcSegs, err := splitRelWrite(it.SrcRel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	return view.src.moveAnchored(srcSegs, srcSegs[len(srcSegs)-1], it.DstRel, moveToken(view, it.Seq), srcID)
}

// deleteSource is the 条件删源 leg (task §3): the destination durable is
// settled by the caller; before unlinking, the source is re-attested against
// the recorded anchor (dev/ino/mtime/size) AND its content is re-verified
// against the staged digest receipt — the four tuple is a cheap witness, not
// a content proof: an owner-level writer can rewrite the bytes in place,
// keep the size, and restore the exact mtimeNs (naslo-7td3). Any inability
// to prove the source is the pinned, unchanged object → keep the source,
// seal the item UNRESOLVED. Never a blind delete.
func (s *Service) deleteSource(ctx context.Context, view opView, it *ItemRecord, rs *runState) string {
	if s.cfg.Hooks.BeforeSourceDelete != nil {
		s.cfg.Hooks.BeforeSourceDelete(view.batchUID, it.Seq)
	}
	srcID, present, srcMode, err := s.probeSource(view.src, it.SrcRel)
	if err != nil {
		return s.settleIO(it, err, rs)
	}
	isTree := srcMode&unix.S_IFMT == unix.S_IFDIR
	if !present {
		// The delete window's own crash arm: this item's token temp name
		// carrying the pinned identity is attributable evidence.
		if done, rerr := s.resumeDelete(view, it, rs); rerr != nil {
			if publishApplied(rerr) {
				return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
					"the resumed conditional source delete took effect but its durability proof failed: "+rerr.Error(), Evidence{}, rs)
			}
			return s.settleIO(it, rerr, rs)
		} else if done {
			return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
		}
		return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"the source is absent and the deletion's attribution is unprovable — the published copy is kept, source deletion is not claimed", Evidence{}, rs)
	}
	if !srcID.equal(it.SrcIdentity) {
		return s.settleTo(ctx, it, StateUnresolved, CodeSourceChanged,
			"the source cannot be proven identical to the pinned object (identity/mtime/size re-attestation failed); the source is retained", Evidence{}, rs)
	}
	// 内容重核 (naslo-7td3): the four-tuple re-attestation above is spoofable
	// by an owner-level writer — rewrite the content in place, keep the size,
	// restore the exact mtimeNs (SMB2 set_info / NFS utimensat) — so
	// architecture.md §6.2 "删除源前重新核对源身份和内容" needs the CONTENT
	// leg too: one more anchored full read of the source must reproduce the
	// staging-time digest receipt. Cost: one extra full read, the same axis
	// as the copy leg itself (先复制并校验). Mismatch → keep the source,
	// UNRESOLVED, zero deletion.
	dg, _, dgErr := s.digestView(ctx, view.src, it.SrcRel)
	if dgErr != nil {
		if errs.Is(dgErr, errs.CodeNotFound) {
			// The source left between the identity re-attestation and the
			// content read: the same mid-window absence the delete handshake
			// reports below — attribution unprovable, never an IO FAILED.
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the source vanished during the delete window; the deletion's attribution is unprovable", Evidence{}, rs)
		}
		return s.settleIO(it, dgErr, rs)
	}
	if dg != it.Digest {
		return s.settleTo(ctx, it, StateUnresolved, CodeSourceChanged,
			"the source content fails the staged digest re-verification (mtimeNs is restorable by an owner-level writer; the content re-attestation failed); the source is retained", Evidence{}, rs)
	}
	if err := s.authorize(ctx, view, "files.delete", view.srcRootID, it.SrcRel); err != nil {
		return s.settleTo(ctx, it, StateUnresolved, CodePermissionDenied,
			"the conditional source delete is not authorized by the current policy; the source is retained", Evidence{}, rs)
	}
	if isTree {
		// 树源:身份 + 整树清单 digest 都已重证一致——整树删除(有界
		// deepest-first)。树删原语带锚执行(naslo-o4fcw):digest 收口与
		// 树删收口 fstat 之间的换名窗口里,名字下的对象不是重证所锚的
		// 那个 → 替身树绝不删,源保留,UNRESOLVED/SOURCE_CHANGED。多步
		// 效果中途失败:目的地已 durable、源树部分删除 → UNRESOLVED
		// (效果部分发生,归因未决),绝不盲重试。
		budget := maxRecursiveDeleteEntries
		if err := view.src.removeTreeAnchoredAttested(it.SrcRel, &budget, it.SrcIdentity); err != nil {
			if errors.Is(err, errForeignObject) {
				return s.settleTo(ctx, it, StateUnresolved, CodeSourceChanged,
					"the source tree under the name is not the re-attested identity (a stand-in tree is never deleted); the source is retained", Evidence{}, rs)
			}
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the verified source tree deletion did not complete: "+err.Error(), Evidence{}, rs)
		}
		if err := view.src.fsyncDirRel(parentRel(it.SrcRel)); err != nil {
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the verified source tree was deleted but its parent's durability proof failed: "+err.Error(), Evidence{}, rs)
		}
		return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
	}
	deleted, err := s.deleteAnchored(view, it, it.SrcIdentity)
	if err != nil {
		if publishApplied(err) {
			// The unlink landed through the handshake; only its durability
			// proof failed — effect happened, 未决 (naslo-dq6 残差裁决).
			return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
				"the conditional source delete took effect but its durability proof failed: "+err.Error(), Evidence{}, rs)
		}
		if errors.Is(err, errForeignObject) {
			return s.settleTo(ctx, it, StateUnresolved, CodeSourceChanged,
				"the object under the source name is not the pinned one; the source is retained", Evidence{}, rs)
		}
		return s.settleIO(it, err, rs)
	}
	if !deleted {
		return s.settleTo(ctx, it, StateUnresolved, CodeCommitUncertain,
			"the source vanished during the delete window; the deletion's attribution is unprovable", Evidence{}, rs)
	}
	// Durability was proven on the pinned parent fd inside the handshake
	// (writefs.go deleteAnchored) — nothing left to prove here.
	return s.settleTo(ctx, it, StateDone, "", "", Evidence{}, rs)
}

// ---------------------------------------------------------------------------
// Ledger CAS helpers.

// settleBudget 是落定写的预算:效果已发生的账本 CAS 必须写得进去,不等
// 也不跟随 handler ctx 的取消;有界是为了账本失灵时仍能落回错误通道。
const settleBudget = 10 * time.Second

// settleCtx 把落定写与 handler ctx 的取消分离(naslo-f1zhx):批 item 的
// 发布/删除原语不受 ctx 约束(落地即事实),紧随其后的账本 CAS 若绑定
// handler ctx,用户取消落在两者之间时 CAS 必败——行停在中间态而效果已
// 落地,操作却按取消收尾(本票修前红实证:STAGED 行 + 已发布目的文件 +
// 终态 cancelled)。值(role 等)保留,只摘掉取消与截止。
func settleCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), settleBudget)
}

// settleTo CAS-moves the item to a new state, recording code/reason/evidence.
// A lost CAS (row moved concurrently) is recorded in rs.errors and leaves the
// local state untouched — a later pass re-decides from the ledger facts.
func (s *Service) settleTo(ctx context.Context, it *ItemRecord, to, code, reason string, ev Evidence, rs *runState) string {
	if err := s.settleErr(ctx, it, to, code, reason, ev, rs); err != nil {
		_ = err // recorded in rs.errors; the ledger facts drive the result
	}
	return it.State
}

func (s *Service) settleErr(ctx context.Context, it *ItemRecord, to, code, reason string, ev Evidence, rs *runState) error {
	dctx, cancel := settleCtx(ctx)
	defer cancel()
	won, err := s.ledger.SettleItem(dctx, it.BatchUID, it.Seq, it.State, to, code, reason, ev)
	if err == nil && !won {
		err = fmt.Errorf("evidence row moved concurrently (state %s)", it.State)
	}
	if err != nil {
		rs.errors = append(rs.errors, fmt.Sprintf("item %s/%d: ledger settle to %s: %v", it.BatchUID, it.Seq, to, err))
		return err
	}
	it.State = to
	// 内存记录随账本同步(naslo-tijz 修复):同一趟 pass 内后续腿读的
	// Digest/StagingDir/StagingFile/DestIdentity 必须是刚落账的事实——
	// 跨根 move 的 PENDING→STAGED→publish→DELETE_PENDING→条件删源在
	// 一趟内完成,删源腿的内容重核若拿受理时的空 Digest 比对,首趟跨根
	// 移动必然误判 UNRESOLVED(既有缺陷,树腿同款暴露)。
	if ev.Digest != "" {
		it.Digest = ev.Digest
	}
	if ev.StagingDir != "" {
		it.StagingDir = ev.StagingDir
	}
	if ev.StagingFile != "" {
		it.StagingFile = ev.StagingFile
	}
	if ev.DestDev != 0 {
		it.DestIdentity.Dev = ev.DestDev
	}
	if ev.DestIno != 0 {
		it.DestIdentity.Ino = ev.DestIno
	}
	if ev.DestDev != 0 || ev.DestIno != 0 {
		it.HasDestIdentity = true
	}
	if code != "" {
		it.ErrorCode, it.ErrorReason = code, reason
	}
	return nil
}

func (s *Service) settleIO(it *ItemRecord, err error, rs *runState) string {
	// ctx 取消不是 IO 事实(naslo-f1zhx):被取消的暂存/摘要腿没有产生任何
	// 可结算的效果(发布/删除原语不受 ctx 约束,真有效果时结算在它们之后
	// 且走分离 ctx)——行保持原态,不把「被叫停」记成 FAILED/IO_ERROR;操作
	// 的取消/停机结算与重新观察接手。
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return it.State
	}
	return s.settleTo(context.Background(), it, StateFailed, CodeIOError, err.Error(), Evidence{}, rs)
}

// annotate records a refusal verdict on a non-terminal item without moving
// its state: 恢复续做未获准 → item 保持 PENDING, 原因持久可追溯, 下一轮
// 授权满足时按同一证据行续做.
func (s *Service) annotate(ctx context.Context, it *ItemRecord, code, reason string, rs *runState) string {
	dctx, cancel := settleCtx(ctx)
	defer cancel()
	won, err := s.ledger.AnnotateItem(dctx, it.BatchUID, it.Seq, code, reason)
	if err != nil {
		rs.errors = append(rs.errors, fmt.Sprintf("item %s/%d: ledger annotate: %v", it.BatchUID, it.Seq, err))
		return it.State
	}
	if won {
		it.ErrorCode, it.ErrorReason = code, reason
	}
	return it.State
}

// ---------------------------------------------------------------------------
// Filesystem primitives (事务外): all file I/O lives here, outside every
// write transaction. Every resolution is anchored (writefs.go); the
// Hooks.StatFile seam is the single path-probe injection point for counting
// tests, and it resolves by path exactly as the pre-migration code did.

// stagedRelPath is the staging-root-relative path of an item's staged part,
// located BY RECEIPT (staging_dir/staging_file columns) — recovery never
// re-derives the staging layout (staged evidence must name where it lives).
func stagedRelPath(it *ItemRecord) string {
	return it.StagingDir + "/" + it.StagingFile
}

// statIdentity probes rel under the pinned root with the regular-file
// requirement (Files items are files; a symlink or non-regular object is a
// typed refusal, never a followed alias). The Hooks.StatFile seam replaces
// the probe in counting tests.
func (s *Service) statIdentity(root *Root, rel string) (FileIdentity, bool, error) {
	if s.cfg.Hooks.StatFile != nil {
		st, err := s.cfg.Hooks.StatFile(root.Path(), rel)
		return s.identityFrom(st, err)
	}
	ps, err := root.probe(rel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	if ps.Mode&unix.S_IFMT != unix.S_IFREG {
		return FileIdentity{}, false, errs.E(errs.CodeUnsupported,
			"files: "+rel+": not a regular file (symlinks and non-regular objects are not served)",
			"reason", "NON_REGULAR")
	}
	return ps.ID, true,
		nil
}

// probeSource probes rel ONCE and reports identity, presence and the
// object's type bits (unix.S_IFMT shape). The copy/move/delete legs branch
// file vs directory-tree off this single observation. The Hooks.StatFile
// seam keeps fault-injection tests seeing exactly one probe per leg (the
// seam resolves by path, as the pre-migration code did); production probes
// anchored (O_NOFOLLOW + dev revalidation).
func (s *Service) probeSource(root *Root, rel string) (FileIdentity, bool, uint32, error) {
	if s.cfg.Hooks.StatFile != nil {
		st, err := s.cfg.Hooks.StatFile(root.Path(), rel)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return FileIdentity{}, false, 0, nil
			}
			return FileIdentity{}, false, 0, err
		}
		return identityOf(st), true, fileModeSIFMT(st.Mode()), nil
	}
	ps, err := root.probe(rel)
	if err != nil {
		return FileIdentity{}, false, 0, err
	}
	if !ps.Present {
		return FileIdentity{}, false, 0, nil
	}
	return ps.ID, true, ps.Mode, nil
}

// fileModeSIFMT projects os.FileMode onto the unix.S_IFMT type bits (the
// StatFile seam's shape; production probes carry the real bits).
func fileModeSIFMT(m os.FileMode) uint32 {
	switch {
	case m.IsDir():
		return unix.S_IFDIR
	case m.IsRegular():
		return unix.S_IFREG
	case m&os.ModeSymlink != 0:
		return unix.S_IFLNK
	default:
		return 0 // special object: never a regular file, never a directory
	}
}

// nonRegularRefusal is the typed refusal for a copy/move source that is not
// a regular file (symlinks and special objects are never served as file
// content — the anchored open legs refuse them the same way).
func nonRegularRefusal(rel string) error {
	return errs.E(errs.CodeUnsupported,
		"files: "+rel+": not a regular file (symlinks and special objects are not served)",
		"reason", "NON_REGULAR")
}

// lstatIdentity probes rel under the pinned root without type
// requirements (presence + identity + dev revalidation).
func (s *Service) lstatIdentity(root *Root, rel string) (FileIdentity, bool, error) {
	if s.cfg.Hooks.StatFile != nil {
		st, err := s.cfg.Hooks.StatFile(root.Path(), rel)
		return s.identityFrom(st, err)
	}
	ps, err := root.probe(rel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	return ps.ID, true, nil
}

// statDirIdentity probes rel as a DIRECTORY under the pinned root
// ("" is the root itself — its anchor identity is the pinned fd's fstat).
func (s *Service) statDirIdentity(root *Root, dirRel string) (FileIdentity, bool, error) {
	if s.cfg.Hooks.StatFile != nil {
		st, err := s.cfg.Hooks.StatFile(root.Path(), dirRel)
		if err != nil {
			return FileIdentity{}, false, err
		}
		if !st.IsDir() {
			return FileIdentity{}, false, nil
		}
		return identityOf(st), true, nil
	}
	if dirRel == "" {
		return root.Identity(), true, nil
	}
	ps, err := root.probe(dirRel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	if ps.Mode&unix.S_IFMT != unix.S_IFDIR {
		return FileIdentity{}, false, errs.E(errs.CodeNotFound,
			"files: "+dirRel+": not a directory")
	}
	return ps.ID, true, nil
}

func (s *Service) identityFrom(st os.FileInfo, err error) (FileIdentity, bool, error) {
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return FileIdentity{}, false, nil
		}
		return FileIdentity{}, false, fmt.Errorf("files: stat: %w", err)
	}
	return identityOf(st), true, nil
}

func identityOf(st os.FileInfo) FileIdentity {
	d, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return FileIdentity{}
	}
	return FileIdentity{
		Dev:     int64(d.Dev),
		Ino:     int64(d.Ino),
		MtimeNs: d.Mtim.Sec*1e9 + d.Mtim.Nsec,
		Size:    d.Size,
	}
}

// stagingPartName is the deterministic file name a staged item uses inside
// the batch's staging directory. The name is recorded in the item's evidence
// row (staging_dir/staging_file): recovery locates the half-written part by
// the receipt, never by re-deriving the layout (staged evidence must name
// where it lives — an empty location resolves to the staging ROOT and a
// root-directory publish is exactly the bug this pins out).
func stagingPartName(seq int) string { return fmt.Sprintf("part-%d.bin", seq) }

// stagingName picks the staged object's name for one item: a file item's
// part, a directory-tree item's tree directory (both deterministic from seq).
func stagingName(seq int, isTree bool) string {
	if isTree {
		return stagingTreeName(seq)
	}
	return stagingPartName(seq)
}

// stagingIdentity probes a staging-relative path (anchored lstat).
func (s *Service) stagingIdentity(staging *Root, stagedRel string) (FileIdentity, bool, error) {
	ps, err := staging.probe(stagedRel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	return ps.ID, true, nil
}

// digestStaged computes the receipt digest of a staging-relative object: a
// file item's part digest, a tree item's manifest digest (the shape matches
// what stageFile/stageTree recorded).
func (s *Service) digestStaged(ctx context.Context, staging *Root, stagedRel string) (string, int64, error) {
	isTree, err := isTreeSource(staging, stagedRel)
	if err != nil {
		return "", 0, err
	}
	if isTree {
		dg, derr := treeDigestAt(staging, stagedRel)
		if derr != nil {
			return "", 0, derr
		}
		return dg, 0, nil
	}
	dg, n, _, err := digestAnchored(ctx, staging, stagedRel)
	return dg, n, err
}

// digestView computes the receipt digest of a root-relative object: a file's
// content digest, a directory tree's manifest digest.
func (s *Service) digestView(ctx context.Context, root *Root, rel string) (string, int64, error) {
	isTree, err := isTreeSource(root, rel)
	if err != nil {
		return "", 0, err
	}
	if isTree {
		dg, derr := treeDigestAt(root, rel)
		if derr != nil {
			return "", 0, derr
		}
		return dg, 0, nil
	}
	dg, n, _, err := digestAnchored(ctx, root, rel)
	return dg, n, err
}

// stageFile streams the anchored source into the batch's staging part and
// returns the content digest. Durability order: file fsync, then the
// staging directory fsync — the receipt written afterwards (STAGED) can
// never claim a half-durable part. The part is created with O_EXCL under
// the pinned staging root: material at the deterministic name that this
// PENDING item did not write is foreign, and refusing it (never truncating
// it) is the honest answer.
func (s *Service) stageFile(src *Root, srcRel string, staging *Root, batchUID string, seq int) (string, error) {
	in, _, err := src.openRead(srcRel)
	if err != nil {
		return "", fmt.Errorf("files: open source for staging: %w", err)
	}
	defer in.Close()
	if err := staging.mkdirAllWrite([]string{batchUID}, 0o700); err != nil {
		return "", fmt.Errorf("files: create staging dir: %w", err)
	}
	dir, err := staging.walkWrite([]string{batchUID})
	if err != nil {
		return "", fmt.Errorf("files: open staging dir: %w", err)
	}
	defer dir.Close()
	part := stagingPartName(seq)
	fd, _, err := staging.openLeaf(dir, part, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("files: create staging part: %w", err)
	}
	out := os.NewFile(uintptr(fd), part)
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()
		return "", fmt.Errorf("files: stage content: %w", err)
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return "", fmt.Errorf("files: fsync staged part: %w", err)
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("files: close staged part: %w", err)
	}
	if err := staging.fsyncDirRel(batchUID); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// publish atomically names the staged part at the destination through the
// claim handshake (writefs.go publishFrom): claim in staging, prove, name at
// destination. The returned error carries publishApplied when the
// destination effect happened with an incomplete proof leg.
func (s *Service) publish(view opView, it *ItemRecord) (FileIdentity, error) {
	token := fmt.Sprintf("%s-%d", it.StagingDir, it.Seq)
	id, err := view.dst.publishFrom(view.staging, stagedRelPath(it), it.DstRel, token)
	if err == nil && s.cfg.Hooks.AfterPublish != nil {
		s.cfg.Hooks.AfterPublish(view.batchUID, it.Seq)
	}
	return id, err
}

// retireStagedPart removes ONE item's staged material: a file item's part
// under its token-free deterministic name, a tree item's staged tree, then a
// best-effort rmdir of the batch staging directory (kept while other items'
// evidence lives there — the batch directory belongs to the batch, not to
// this item).
func (s *Service) retireStagedPart(staging *Root, it *ItemRecord) {
	batchUID := it.StagingDir
	part := it.StagingFile
	if batchUID == "" || part == "" {
		return
	}
	stagedRel := batchUID + "/" + part
	if isTree, err := isTreeSource(staging, stagedRel); err == nil && isTree {
		budget := maxRecursiveDeleteEntries
		if err := removeTreeAnchored(staging, stagedRel, &budget); err != nil {
			return
		}
		_ = staging.fsyncDirRel(batchUID)
	} else {
		dir, err := staging.walkWrite([]string{batchUID})
		if err != nil {
			return
		}
		defer dir.Close()
		if err := unix.Unlinkat(dir.fd, part, 0); err != nil && !errors.Is(err, syscall.ENOENT) {
			return
		}
		_ = staging.fsyncDirRel(batchUID)
	}
	// Best-effort: the batch directory is removed only when empty.
	if err := unix.Unlinkat(staging.pin.fd, batchUID, unix.AT_REMOVEDIR); err == nil {
		_ = staging.fsyncDirRel("")
	}
}

// authorize runs the injected current-authorization port (non-nil by
// construction: normalized() rejects a nil Authorizer — 恢复续做的重验
// 永不 fail-open)。判定词带根轴(oivm.3):每条腿按自己的 (rootID, rel)
// 归因判定,源目标互不借用。
func (s *Service) authorize(ctx context.Context, view opView, action, rootID, rel string) error {
	return s.cfg.Authorizer.Authorize(ctx, view.principal, action, rootID, rel)
}
