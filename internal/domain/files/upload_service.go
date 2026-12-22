//go:build linux

package files

// upload_service.go — 可恢复传输会话的执行面(naslo-d9x.4,任务 §1–§5)。
//
// 每条链路的写序都是"文件事实先行,账本回执随后":
//
//	Chunk  (task §2): write → fsync → CAS(期望 offset)→ ACK。
//	  ACK 只发生在 fsync 成功之后:fsync 失败时 chunk 行不落、frontier
//	  不动、返回 typed 503(RETRY_READ)——客户端重发同 offset+digest 是
//	  合法的未确认区间重写;fsync 成功而 CAS 失败(并发)同样是
//	  "已写未确认",已确认字节绝不改写。
//	Commit (task §4): 收齐校验 → 文件 fsync → staging 目录 fsync →
//	  rename(RENAME_NOREPLACE)→ 目标目录 fsync → CAS 落 COMMITTED+配额
//	  消耗。任一 fsync/rename 失败都在 rename 之前,清理发布回执即可
//	  回到 ACTIVE(resumable);rename 成功而目录 fsync 或 ACK 丢失 →
//	  COMMIT_UNCERTAIN(可见≠durable,IO-001),裁决通道见 Adjudicate/
//	  Reconcile。
//
// 续传只认服务端 frontier(task §3):客户端自报 offset 仅是期望值,
// 与 durable frontier 不符即 typed CHUNK_OFFSET_CONFLICT,永不按客户端
// 自报写位。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
)

// NewUploadServiceOn builds the transfer service over any write face
// (production *sqlite.DB; tests inject a wrapped face).
func NewUploadServiceOn(db writeFace, cfg UploadConfig) (*UploadService, error) {
	return newUploadService(db, cfg)
}

// stagingLabel renders the session's staged-file absolute path for the hook
// seam / evidence labels (oivm.3: the staging root is the DESTINATION
// storage's reserved segment, resolved per session). Path form is the hook
// seam / label only — the transfer face resolves objects through the pinned
// anchors (naslo-dq6).
func stagingFileLabel(staging *Root, uid string) string {
	return filepath.Join(staging.Path(), uid, "upload.bin")
}

// destAbsLabel renders a root-relative path under the pinned destination
// root (hook seam / quota attribution only — never an object resolution).
func destAbsLabel(view *Root, rel string) string {
	return filepath.Join(view.Path(), filepath.FromSlash(rel))
}

// stagingRel is the staging-root-relative path of a session's staged file
// (the layout is record-specified: uid/upload.bin, located by receipt).
func stagingRel(uid string) string { return uid + "/upload.bin" }

// rootProbe resolves rel under a pinned root (anchored lstat, dev
// revalidated).
func rootProbe(root *Root, rel string) (FileIdentity, bool, error) {
	ps, err := root.probe(rel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	return ps.ID, true, nil
}

// rootProbeBtime 是 staging 回执链的观测(naslo-6tbiy):probeWithBtime
// 的扁平脸——首块 ACK 的回执、commit 门与裁决门的再观测都走本面,观测
// 与持久列(staging_btime)两侧齐备,SameObject 的复用感知子句才激活。
// 目标面观测继续走 rootProbe:其比对对象是落库四元锚(btime=0),回落
// 既有 dev+ino 语义。
func rootProbeBtime(root *Root, rel string) (FileIdentity, bool, error) {
	ps, err := root.probeWithBtime(rel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	return ps.ID, true, nil
}

// rootDirProbe resolves rel as a DIRECTORY under the pinned root
// ("" is the root itself).
func rootDirProbe(root *Root, dirRel string) (FileIdentity, bool, error) {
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
		return FileIdentity{}, false, errs.E(errs.CodeSchemaInvalid,
			"upload: "+dirRel+": not a directory")
	}
	return ps.ID, true, nil
}

// ---------------------------------------------------------------------------
// Create — session open + quota reservation (task §5).
// ---------------------------------------------------------------------------

// Create opens a transfer session and reserves its byte quota in the SAME
// Mutate (the ledger.CreateSession transaction: account reservation +
// session insert are one atomic step). The declared total size is the
// reservation; chunks beyond it are refused at the frontier check. The
// NAS write-face quota gate runs HERE, at acceptance (naslo-8sys): staging
// lives on the destination storage itself, so the declared size must clear
// the registered quota layers before any staging byte can land — a typed
// refusal books nothing. Commit keeps its terminal re-check.
func (s *UploadService) Create(ctx context.Context, req CreateUploadRequest) (UploadSession, error) {
	if req.Principal == "" {
		return UploadSession{}, errs.E(errs.CodeSchemaInvalid, "upload: principal is required", "field", "principal")
	}
	if req.RootID == "" {
		return UploadSession{}, errs.E(errs.CodeSchemaInvalid, "upload: destination root is required", "field", "rootId")
	}
	rel, err := NormalizeRelPath(req.Path)
	if err != nil {
		return UploadSession{}, fmt.Errorf("upload: destination: %w", err)
	}
	digest, err := normalizeDigest(req.Digest)
	if err != nil {
		return UploadSession{}, fmt.Errorf("upload: digest: %w", err)
	}
	if req.TotalSize < 0 {
		return UploadSession{}, errs.E(errs.CodeSchemaInvalid, "upload: totalSize must be >= 0", "field", "totalSize")
	}
	// 声明尺寸帽(naslo-ymx1):受理面的内建资源界,typed 413、零效应。
	// 配额闸(quotaReserve 下方)是装配缝,nil 直通——声明量不受帽的
	// 形状下,未装配闸的二进制里超帽声明可逐块写满 staging 所在盘。
	// 上限构造期缺省注入(8 GiB,归档面同口径),见 DefaultMaxUploadTotalBytes。
	if req.TotalSize > s.cfg.MaxUploadTotalBytes {
		return UploadSession{}, errs.E(errs.CodePayloadTooLarge,
			"upload: declared totalSize exceeds the per-session ceiling",
			"limitBytes", fmt.Sprint(s.cfg.MaxUploadTotalBytes))
	}
	if err := s.cfg.Authorizer.Authorize(ctx, req.Principal, "files.write", req.RootID, rel); err != nil {
		return UploadSession{}, err
	}
	// 写面配额闸的受理腿(naslo-8sys 受理即判,naslo-vgqt 判定+预留):
	// staging 是目标 Storage 自己的保留段(会话根钉扎,oivm.3)——chunk
	// 先落 staging 的字节在 Commit 之前就已占用目标盘,唯闸在 Commit 的
	// 旧形状拦不住任何已落盘字节,超限主体可循环建会话填满整盘。Create
	// 即按声明 TotalSize 判定并入账(naslo-vgqt:通过即以会话 uid 为持有
	// 者键预留声明量,后续判定以台账 + 全部在途声明量裁决,N 路并发受理
	// 合计不越限;Abort/Sweep/裁决/Commit 结算归还),typed 拒绝
	// (STORAGE_QUOTA_EXCEEDED 507 / OBSERVATION_STALE 409)零效应:先于
	// CreateSession 任何持久化(会话行/预留/staging 全不落),建行失败
	// 即时归还。声明量语义与 files 各写入口一致(声明尺寸,非实写)。
	// 目标宿主路径只用于配额归因(与 Commit 腿 destAbsLabel 同一标签形状,
	// 批受理 RootPath 先例),不是对象解析——解析失败 typed 上抛
	// (fail-closed:寻址事实源失效不是"无限额")。Commit 保留终闸:受理
	// 与发布之间用量/证据可能已移动,发布前按当前占用再判一次。
	hostRoot, err := s.cfg.Roots.RootPath(ctx, req.RootID)
	if err != nil {
		return UploadSession{}, err
	}
	now := jsonx.FormatTime(s.now().UTC())
	u := UploadSession{
		UID:            ids.NewUID("upl-"),
		Principal:      req.Principal,
		RootID:         req.RootID,
		DestRel:        rel,
		TotalSize:      req.TotalSize,
		DeclaredDigest: digest,
		State:          UploadStatePending,
		ReservedBytes:  req.TotalSize,
		Revision:       1,
	}
	release, err := quotaReserve(ctx, QuotaWrite{
		DestAbs:        filepath.Join(hostRoot, filepath.FromSlash(rel)),
		Principal:      req.Principal,
		RequestedBytes: req.TotalSize,
		Holder:         u.UID,
	})
	if err != nil {
		return UploadSession{}, err
	}
	// 会话行落定即预留移交会话生命周期(Abort/Sweep/裁决/Commit 结算);
	// 落定之前的任何失败即时归还。
	booked := false
	defer func() {
		if !booked {
			release()
		}
	}()
	if err := s.ledger.CreateSession(ctx, u, now); err != nil {
		return UploadSession{}, err
	}
	booked = true
	u.CreatedAt, u.UpdatedAt = now, now
	return u, nil
}

// ---------------------------------------------------------------------------
// Chunk — the write → fsync → CAS → ACK idempotency chain (task §2).
// ---------------------------------------------------------------------------

// Chunk accepts one chunk at the SERVER frontier. The client's offset is
// an expectation, never an authority: anything other than the durable
// frontier is a typed conflict (the idempotent replay leg is resolved
// first).
func (s *UploadService) Chunk(ctx context.Context, req ChunkRequest) (ChunkResult, error) {
	unlock := s.sessionLocks.lock(req.UID)
	defer unlock()
	digest, err := normalizeDigest(req.Digest)
	if err != nil {
		return ChunkResult{}, fmt.Errorf("upload: chunk digest: %w", err)
	}
	u, err := s.loadOwned(ctx, req.Principal, req.UID)
	if err != nil {
		return ChunkResult{}, err
	}
	if err := s.authorizeSession(ctx, u); err != nil {
		return ChunkResult{}, err
	}
	switch u.State {
	case UploadStateCommitted, UploadStateAborted:
		return ChunkResult{}, errs.E(errs.CodeVersionConflict,
			"upload: session is decided and accepts no more chunks", "state", u.State)
	case UploadStateCommitUncertain:
		// 裁决入口之"重发末块重推导": the session's LAST confirmed chunk
		// re-sent with its recorded digest triggers a fresh re-derivation
		// of the publish effect (the effect, not the bytes, is what needs
		// proving after a publish-window crash).
		return s.rederiveFromChunk(ctx, u, req, digest)
	}
	if req.Offset < 0 {
		return ChunkResult{}, errs.E(errs.CodeSchemaInvalid, "upload: chunk offset must be >= 0", "field", "offset")
	}
	if len(req.Body) == 0 {
		return ChunkResult{}, errs.E(errs.CodeSchemaInvalid, "upload: empty chunk body")
	}
	if int64(len(req.Body)) > MaxUploadChunkBytes {
		return ChunkResult{}, errs.E(errs.CodePayloadTooLarge,
			"upload: chunk exceeds the 8 MiB limit",
			"limitBytes", fmt.Sprint(int64(MaxUploadChunkBytes)))
	}
	if req.Offset+int64(len(req.Body)) > u.TotalSize {
		return ChunkResult{}, errs.E(errs.CodePayloadTooLarge,
			"upload: chunk writes beyond the declared totalSize",
			"declaredSize", fmt.Sprint(u.TotalSize))
	}
	// The server digests the ACTUAL bytes — the client digest is a
	// consistency check, never a content proof.
	sum := sha256.Sum256(req.Body)
	got := hex.EncodeToString(sum[:])
	if got != digest {
		return ChunkResult{}, errs.E(errs.CodeSchemaInvalid,
			"upload: chunk body does not match the declared digest", "field", "digest")
	}
	if req.Offset != u.Frontier {
		return s.replayChunk(ctx, u, req, got)
	}

	// --- the durability chain: write → fsync → CAS → ACK ---
	// Every staging touch is anchored (naslo-dq6): the session directory
	// and upload.bin resolve through the pinned staging root (the session's
	// DESTINATION storage's reserved segment, oivm.3), and fsync happens on
	// the opened fd — the durability act binds to the object the bytes live
	// in, never to a name a concurrent writer can swap.
	staging, releaseStaging, err := s.openSessionStaging(ctx, u.RootID)
	if err != nil {
		return ChunkResult{}, err
	}
	defer releaseStaging()
	partRel := stagingRel(u.UID)
	if err := staging.mkdirAllWrite([]string{u.UID}, 0o700); err != nil {
		return ChunkResult{}, fmt.Errorf("upload: create staging directory: %w", err)
	}
	dir, err := staging.walkWrite([]string{u.UID})
	if err != nil {
		return ChunkResult{}, fmt.Errorf("upload: open staging dir: %w", err)
	}
	fd, opened, freshCreate, err := openStagedForWrite(staging, dir, u)
	dir.Close()
	if err != nil {
		return ChunkResult{}, err
	}
	// 独占创建即落 inode 回执(naslo-0tik):回执的观测点从首块 ACK 提前到
	// EXCL 建文件时刻——fsync 失败的未确认重试腿凭回执按锚重开自己的对象
	//(IO-001:未确认区间重写合法),被同名换入的对象在写任何字节前 typed
	// 拒绝。一次性 CAS 只填空槽(与 commit 补记同一闸),回执落定失败则本
	// chunk 不写:未持回执的对象上一条字节都不落。
	if freshCreate {
		if s.cfg.Hooks.SetStagingIdentity != nil {
			if err := s.cfg.Hooks.SetStagingIdentity(u.UID); err != nil {
				_ = unix.Close(fd)
				return ChunkResult{}, err
			}
		}
		if err := s.ledger.SetStagingIdentity(ctx, u.UID, opened.Dev, opened.Ino, opened.BtimeNs,
			jsonx.FormatTime(s.now().UTC())); err != nil {
			_ = unix.Close(fd)
			return ChunkResult{}, err
		}
	}
	f := os.NewFile(uintptr(fd), partRel)
	// 分块体写的唯一路径(naslo-krxqe):错误与短写同罪——任何「没有完整
	// 落盘」都必须在 ACK 前拦下(无 chunk 行、frontier 不动、会话可续传),
	// 否则已确认前缀的完整性会被静默断裂(IO-001:短写后推进 offset 或
	// ACK 即前缀谎报)。
	if n, werr := s.writeChunk(f, req.Body, req.Offset); werr != nil || n != len(req.Body) {
		_ = f.Close()
		reason := errs.E(errs.CodeServerBusy,
			"upload: the chunk write did not complete; nothing was confirmed, retry the same offset",
			"reason", "CHUNK_WRITE_FAILED")
		if werr != nil {
			reason = errs.E(errs.CodeServerBusy,
				"upload: the chunk write failed; nothing was confirmed, retry the same offset",
				"reason", "CHUNK_WRITE_FAILED", "cause", werr.Error())
		}
		return ChunkResult{}, reason
	}
	// IO-001: fsync the DATA before any offset claim. A fsync failure
	// NEVER acks: no chunk row, frontier untouched, the client may retry
	// the same (unconfirmed) range.
	if err := s.syncFile(stagingFileLabel(staging, u.UID), f); err != nil {
		_ = f.Close()
		return ChunkResult{}, errs.E(errs.CodeServerBusy,
			"upload: fsync of the chunk data failed; nothing was confirmed, retry the same offset",
			"reason", "FSYNC_FAILED", "cause", err.Error())
	}
	if err := f.Close(); err != nil {
		return ChunkResult{}, fmt.Errorf("upload: close staging file: %w", err)
	}
	// The staging file's inode receipt (dev/ino observed on the fsynced
	// file) rides in the SAME ack transaction: "the bytes confirmed at this
	// offset" bind to the object, not the name — publish later proves the
	// staged file is that same object (STAGING_DRIFTED leg).
	sid, present, err := rootProbeBtime(staging, partRel)
	if err != nil {
		return ChunkResult{}, fmt.Errorf("upload: stat staging file: %w", err)
	}
	if !present {
		return ChunkResult{}, errs.E(errs.CodeServerBusy,
			"upload: the staged file vanished under the chunk write; nothing was confirmed")
	}
	// The ledger CAS IS the ack: chunk row + frontier advance at the
	// expected offset, one short transaction.
	now := jsonx.FormatTime(s.now().UTC())
	won, err := s.ledger.RecordChunk(ctx, u.UID, req.Offset, chunkRow{
		Offset: req.Offset, Length: int64(len(req.Body)), Digest: got,
	}, sid.Dev, sid.Ino, sid.BtimeNs, now)
	if err != nil {
		if errors.Is(err, errOffsetRowPresent) {
			return ChunkResult{}, errs.E(CodeChunkOffsetConflict,
				"upload: the frontier moved under the chunk write; confirmed bytes are untouched, re-read the session state",
				"offset", fmt.Sprint(req.Offset))
		}
		return ChunkResult{}, err
	}
	if !won {
		return ChunkResult{}, errs.E(CodeChunkOffsetConflict,
			"upload: the frontier moved under the chunk write; confirmed bytes are untouched, re-read the session state",
			"offset", fmt.Sprint(req.Offset))
	}
	updated, _, err := s.ledger.LoadSession(ctx, u.UID)
	if err != nil {
		return ChunkResult{}, err
	}
	return ChunkResult{UID: updated.UID, Frontier: updated.Frontier,
		State: updated.State, Revision: updated.Revision}, nil
}

// replayChunk resolves a submission whose offset is not the frontier:
// the idempotent leg first (same offset + same digest on an ALREADY
// CONFIRMED chunk replays the original ack), everything else is a typed
// conflict.
func (s *UploadService) replayChunk(ctx context.Context, u UploadSession, req ChunkRequest, digest string) (ChunkResult, error) {
	prior, present, err := s.ledger.GetChunk(ctx, u.UID, req.Offset)
	if err != nil {
		return ChunkResult{}, err
	}
	if present && req.Offset+prior.Length == u.Frontier {
		if prior.Digest == digest {
			// Same offset + same digest on confirmed content: an
			// idempotent no-op. The ack replays verbatim; the durable
			// bytes are never rewritten (已确认字节不改写).
			return ChunkResult{UID: u.UID, Frontier: u.Frontier,
				State: u.State, Revision: u.Revision}, nil
		}
		return ChunkResult{}, errs.E(CodeChunkOffsetConflict,
			"upload: the offset was already confirmed with different content",
			"offset", fmt.Sprint(req.Offset))
	}
	return ChunkResult{}, errs.E(CodeChunkOffsetConflict,
		"upload: chunk offset does not match the durable frontier; resume from the frontier returned by GET",
		"offset", fmt.Sprint(req.Offset), "frontier", fmt.Sprint(u.Frontier))
}

// rederiveFromChunk is the COMMIT_UNCERTAIN re-send-the-last-chunk
// adjudication leg (task §4 裁决入口): the client re-sends the final
// confirmed chunk; its digest must match the durable chunk row, and the
// target object must carry the declared content — only then can the lost
// ack be re-issued.
func (s *UploadService) rederiveFromChunk(ctx context.Context, u UploadSession, req ChunkRequest, digest string) (ChunkResult, error) {
	lastLen, lastDigest, err := s.lastChunk(ctx, u.UID, u.Frontier)
	if err != nil {
		return ChunkResult{}, err
	}
	if req.Offset+int64(len(req.Body)) != u.Frontier || req.Offset+lastLen != u.Frontier {
		return ChunkResult{}, errs.E(errs.CodeVersionConflict,
			"upload: the session is COMMIT_UNCERTAIN; the re-send must be the final confirmed chunk (offset = frontier - length)")
	}
	sum := sha256.Sum256(req.Body)
	if hex.EncodeToString(sum[:]) != strings.ToLower(lastDigest) {
		return ChunkResult{}, errs.E(CodeChunkOffsetConflict,
			"upload: the re-sent chunk does not match the durable chunk digest")
	}
	view, staging, releaseRoots, err := s.openSessionRoots(ctx, u.RootID)
	if err != nil {
		return ChunkResult{}, err
	}
	defer releaseRoots()
	matches, id, err := s.observeTarget(ctx, view, u)
	if err != nil {
		return ChunkResult{}, err
	}
	if !matches {
		return ChunkResult{}, errs.E(errs.CodeOperationUncertain,
			"upload: the published object cannot be (re)proved as this session's content; the session stays COMMIT_UNCERTAIN")
	}
	now := jsonx.FormatTime(s.now().UTC())
	// The source state is COMMIT_UNCERTAIN (the effect was already
	// recorded by the reconcile receipt); the CAS re-issues the lost ack
	// and consumes the quota reservation in the same Mutate.
	updated, won, err := s.ledger.AckCommitFromUncertain(ctx, u.UID, id.Dev, id.Ino, u.ReservedBytes,
		"re-derivation: the re-sent final chunk matches the durable chunk row and the published object carries the declared content",
		now)
	if err != nil {
		return ChunkResult{}, err
	}
	if !won {
		return ChunkResult{}, errs.E(errs.CodeVersionConflict,
			"upload: the session state moved during re-derivation")
	}
	// 终态归还预留(naslo-vgqt):重推导确认即结算——发布效果已落地,
	// 台账由 walker 校准收敛,预留不再占用。
	quotaReleaseWrite(QuotaWrite{Holder: u.UID})
	s.cleanupStagingDir(staging, updated.UID)
	return ChunkResult{UID: updated.UID, Frontier: updated.Frontier,
		State: updated.State, Revision: updated.Revision}, nil
}

// lastChunk locates the confirmed chunk ending at the frontier.
func (s *UploadService) lastChunk(ctx context.Context, uid string, frontier int64) (int64, string, error) {
	if frontier == 0 {
		return 0, "", nil
	}
	// The chunk rows are keyed by offset; the final chunk is the row
	// whose offset+length == frontier. With the sequential protocol every
	// chunk but the last is followed by a row at its end, so a linear
	// walk over the (small) chunk set is honest and exact.
	var bestLen int64
	var bestDigest string
	rows, err := s.ledger.chunksThrough(ctx, uid, frontier)
	if err != nil {
		return 0, "", err
	}
	for _, r := range rows {
		if r.Offset+r.Length == frontier {
			return r.Length, r.Digest, nil
		}
		bestLen, bestDigest = r.Length, r.Digest
	}
	if bestLen == 0 {
		return 0, "", errs.E(errs.CodeInternal, "upload: no chunk row ends at the frontier")
	}
	return bestLen, bestDigest, nil
}

// openStagedForWrite opens the session's staged file for one chunk write
// under the batch/extract exclusive-creation discipline (naslo-0tik:
// executor.go/extract.go stage parts O_CREAT|O_EXCL; the upload chain was
// the only O_CREAT-without-O_EXCL writer). The staging segment lives inside
// the shared tree (SMB-reachable), so a same-named object can be planted
// ahead of the first chunk:
//
//   - first build (no inode receipt, no acked chunk): O_CREAT|O_EXCL. A
//     planted same-name object is a typed STAGING_DRIFTED refusal, never an
//     overwrite — foreign material is not adopted and not touched
//     (删除资源 ≠ 删除数据). One provably-own exception (naslo-b78w): the
//     EEXIST object may be this session's own 0-byte shell from a failed
//     SetStagingIdentity leg (EXCL created it, the receipt write failed,
//     nothing was confirmed). Adoption needs three proofs together — no
//     receipt (this branch), no confirmed chunk (Frontier==0: zero bytes
//     were ever ACKed), and the occupant is an EMPTY regular file observed
//     by fstatat before the open (an O_RDWR open of an unknown type could
//     block on a FIFO — IO-03) and re-attested as the same object after the
//     open. Adoption returns freshCreate=true: the caller records the inode
//     receipt, so the takeover is exclusive and idempotent — a transient
//     receipt failure must never harden into a permanent STAGING_DRIFTED
//     (纪律 6:瞬态失败要可自愈,本会话自己的 0 字节产物不是外来对象).
//   - receipt in evidence (recorded at the exclusive creation, naslo-0tik):
//     reopen WITHOUT O_CREAT and verify the opened object IS the receipted
//     one before any byte lands — confirmed bytes are never written into a
//     swapped-in object (the publish-time identity bar, moved earlier). This
//     is also the fsync-failed retry leg: the un-acked file from the failed
//     attempt is provably this session's own object via its receipt
//     (IO-001: an unconfirmed range may be rewritten).
//   - legacy sessions whose receipts predate the identity column
//     (StagingRel in evidence, receipt empty): reopen by name; their content
//     stays gated by the publish digest verification and the one-shot
//     identity fill in Commit.
func openStagedForWrite(staging *Root, dir *dirPin, u UploadSession) (int, FileIdentity, bool, error) {
	if u.StagingIno != 0 || u.StagingRel != "" {
		flags := unix.O_RDWR
		fd, id, err := staging.openLeaf(dir, "upload.bin", flags, 0o600)
		if err != nil {
			return -1, FileIdentity{}, false, fmt.Errorf("upload: open staging file: %w", err)
		}
		if u.StagingIno != 0 && !id.SameObject(FileIdentity{Dev: u.StagingDev, Ino: u.StagingIno, BtimeNs: u.StagingBtimeNs}) {
			_ = unix.Close(fd)
			return -1, FileIdentity{}, false, errs.E(CodeStagingDrifted,
				"upload: the staged file is not the object confirmed by the chunk receipts; re-verify and resume",
				"stagedIno", fmt.Sprint(id.Ino), "receiptIno", fmt.Sprint(u.StagingIno))
		}
		return fd, id, false, nil
	}
	fd, id, err := staging.openLeaf(dir, "upload.bin", unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) && errno == syscall.EEXIST {
			if fd2, id2, ok := adoptOwnEmptyShell(staging, dir, u); ok {
				return fd2, id2, true, nil
			}
			return -1, FileIdentity{}, false, errs.E(CodeStagingDrifted,
				"upload: a foreign object occupies the session's staging name; refusing to overwrite it",
				"path", stagingFileLabel(staging, u.UID))
		}
		return -1, FileIdentity{}, false, fmt.Errorf("upload: create staging file: %w", err)
	}
	return fd, id, true, nil
}

// adoptOwnEmptyShell 收编「无回执 + 无已确认 chunk + 占位者是 0 字节普通
// 文件」三证合一的 EEXIST 占位对象(naslo-b78w,见 openStagedForWrite 注
// 释)。fstatat 先行(IO-03:不盲开未知类型——FIFO 的 O_RDWR 会阻塞),
// 打开后按 dev+ino 复核同一对象,再核 0 字节;任何一步不满足即不是可证
// 的自产物,返回 ok=false 交回 STAGING_DRIFTED 拒绝。
func adoptOwnEmptyShell(staging *Root, dir *dirPin, u UploadSession) (int, FileIdentity, bool) {
	if u.Frontier != 0 {
		return -1, FileIdentity{}, false // confirmed bytes exist: the occupant is not provably ours
	}
	st, err := fstatatFn(dir.fd, "upload.bin")
	if err != nil {
		return -1, FileIdentity{}, false
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Size != 0 {
		return -1, FileIdentity{}, false
	}
	fd, id, err := staging.openLeaf(dir, "upload.bin", unix.O_RDWR, 0o600)
	if err != nil {
		return -1, FileIdentity{}, false
	}
	if !id.SameObject(FileIdentity{Dev: int64(st.Dev), Ino: int64(st.Ino)}) || id.Size != 0 {
		_ = unix.Close(fd)
		return -1, FileIdentity{}, false
	}
	return fd, id, true
}

// ---------------------------------------------------------------------------
// Get / ownership / load helpers.
// ---------------------------------------------------------------------------

// Get returns the session's durable face — including the frontier a
// resuming client must follow (task §3: 客户端按 frontier 续,不信自报).
func (s *UploadService) Get(ctx context.Context, principal, uid string) (UploadSession, error) {
	u, err := s.loadOwned(ctx, principal, uid)
	if err != nil {
		return UploadSession{}, err
	}
	if err := s.authorizeSession(ctx, u); err != nil {
		return UploadSession{}, err
	}
	return u, nil
}

// authorizeSession rechecks the current grant on the Storage and destination
// path frozen into this owner-bound session. It runs before filesystem
// observations or writes on every principal-facing session operation.
func (s *UploadService) authorizeSession(ctx context.Context, u UploadSession) error {
	return s.cfg.Authorizer.Authorize(ctx, u.Principal, "files.write", u.RootID, u.DestRel)
}

func (s *UploadService) loadOwned(ctx context.Context, principal, uid string) (UploadSession, error) {
	if uid == "" {
		return UploadSession{}, errs.E(errs.CodeSchemaInvalid, "upload: session uid is required")
	}
	u, present, err := s.ledger.LoadSession(ctx, uid)
	if err != nil {
		return UploadSession{}, err
	}
	// Ownership is answered like absence (404): a session under someone
	// else's uid is NOT_FOUND, never a 403 that confirms existence.
	if !present || u.Principal != principal {
		return UploadSession{}, errs.E(errs.CodeNotFound, "upload: transfer session does not exist", "uid", uid)
	}
	return u, nil
}

// ---------------------------------------------------------------------------
// Commit — the atomic publish chain (task §4).
// ---------------------------------------------------------------------------

// Commit seals the transfer, verifies the staged content, and publishes
// it durably. Ordering (IO-001): verify → fsync staged file → fsync
// staging directory → RENAME_NOREPLACE → fsync destination directory →
// ledger ack. A destination-directory fsync failure publishes a VISIBLE
// but unproven effect and lands COMMIT_UNCERTAIN — never a durable
// success. The If-Match revision (req.Revision, required) binds the
// caller's view; the ledger CAS makes the commit linearizable.
func (s *UploadService) Commit(ctx context.Context, req CommitRequest) (CommitResult, error) {
	unlock := s.sessionLocks.lock(req.UID)
	defer unlock()
	u, err := s.loadOwned(ctx, req.Principal, req.UID)
	if err != nil {
		return CommitResult{}, err
	}
	if err := s.authorizeSession(ctx, u); err != nil {
		return CommitResult{}, err
	}
	// 会话根钉扎(oivm.3):staging 校验、配额归因与发布都在目标 Storage
	// 的钉扎根下——发布 rename 与 staging 同设备。
	view, staging, releaseRoots, err := s.openSessionRoots(ctx, u.RootID)
	if err != nil {
		return CommitResult{}, err
	}
	defer releaseRoots()
	switch u.State {
	case UploadStateCommitted, UploadStateAborted:
		return CommitResult{}, errs.E(errs.CodeVersionConflict,
			"upload: session is already decided", "state", u.State)
	case UploadStateCommitUncertain:
		return CommitResult{}, errs.E(errs.CodeVersionConflict,
			"upload: session is COMMIT_UNCERTAIN (published, durability unproven) — resolve via adjudication, a second publish is never attempted (不二次覆盖)")
	}
	if req.Revision == 0 {
		return CommitResult{}, errs.E(errs.CodePreconditionRequired,
			"upload: commit requires the If-Match revision")
	}
	if req.Revision != u.Revision {
		return CommitResult{}, errs.E(errs.CodeVersionConflict,
			"upload: revision mismatch — re-read the session",
			"currentRevision", fmt.Sprint(u.Revision))
	}
	// 发布 digest 权威只有声明值(naslo-gwd3/ulh6:旧面回显入参随退役删除),
	// 按实字节核验在下方 staging/零字节两腿。
	digest := u.DeclaredDigest
	if u.Frontier != u.TotalSize {
		return CommitResult{}, errs.E(errs.CodeSchemaInvalid,
			"upload: the transfer is not complete",
			"frontier", fmt.Sprint(u.Frontier), "totalSize", fmt.Sprint(u.TotalSize))
	}

	// naslo-ni9m:零字节会话(tus Upload-Length:0,Frontier==TotalSize==0)
	// 没有 PATCH 腿,staging 文件从未创建——staging 校验与 inode 回执腿对
	// 它无对象可观察(修前无条件 digestAnchored(staging) → typed
	// NOT_FOUND,零字节文件经正式协议 100% 不可发布)。它的内容校验前置为
	// 「声明摘要 == sha256(0 字节)」,不等即走与其他形状同一 VERIFY_FAILED
	// 判形(会话留未决态,可中止);发布腿 publishEmpty 在钉扎目标父目录
	// O_CREAT|O_EXCL 直接建空文件(NOREPLACE 语义,与 rename 发布同拒覆盖),
	// 其余握手(quota 再判/BeginPublish 回执/UNCERTAIN 分类/BeforeCommitAck/
	// AckCommit)与非零字节同一条链——覆盖保护与崩溃窗口不因空文件降级。
	zero := u.TotalSize == 0 && u.Frontier == 0
	if zero {
		emptySum := sha256.Sum256(nil)
		if digest != hex.EncodeToString(emptySum[:]) {
			if _, aerr := s.ledger.AnnotateLast(ctx, u.UID, "VERIFY_FAILED",
				fmt.Sprintf("zero-byte transfer declared digest %s, which is not the sha256 of empty content", digest),
				jsonx.FormatTime(s.now().UTC())); aerr != nil {
				return CommitResult{}, aerr
			}
			return CommitResult{}, errs.E(errs.CodeSchemaInvalid,
				"upload: staged content does not match the declared digest/size",
				"stagedSize", "0", "declaredSize", "0",
				"declaredDigest", digest, "emptyContentDigest", hex.EncodeToString(emptySum[:]))
		}
	} else {
		// Verify the staged content (stream digest + size) BEFORE any
		// namespace effect (写入临时文件、校验后发布). Anchored (naslo-dq6):
		// the staged file opens through the pinned staging root.
		partRel := stagingRel(u.UID)
		// naslo-axse 恢复腿:回搬被拒的发布把 staged 对象滞留在认领名
		// (.pub-<uid>)下——pre-effect、会话仍 ACTIVE。重试 commit 先按
		// token 重导出(锚 = chunk ACK 的 inode 回执,与 deleteResume/
		// moveResume 同形),把对象搬回 part 名后走正常校验→发布链。
		// 占名者未撤走时 NOREPLACE 拒绝 → typed 可重试 503(纪律 6:
		// 占名撤走后自愈);无回执(StagingIno==0,legacy 会话)则无可证
		// 自有对象,如实跳过(外来对象绝不触碰)。
		if u.StagingIno != 0 {
			if _, rerr := staging.publishResume(partRel, u.UID, FileIdentity{Dev: u.StagingDev, Ino: u.StagingIno, BtimeNs: u.StagingBtimeNs}); rerr != nil {
				return CommitResult{}, errs.E(errs.CodeServerBusy,
					"upload: recovering this session's interrupted publish claim failed; nothing was published, retry the commit",
					"reason", "CLAIM_RESUME_FAILED", "cause", rerr.Error())
			}
		}
		gotDigest, gotSize, _, err := digestAnchored(ctx, staging, partRel)
		if err != nil {
			return CommitResult{}, err
		}
		if gotSize != u.TotalSize || gotDigest != digest {
			// The staged content violates the durable receipt: the session
			// stays ACTIVE with a durable verdict; content repair is not a
			// transfer concern (chunks at confirmed offsets are immutable).
			if _, aerr := s.ledger.AnnotateLast(ctx, u.UID, "VERIFY_FAILED",
				fmt.Sprintf("staged content is %d bytes digest %s, declared %d bytes digest %s",
					gotSize, gotDigest, u.TotalSize, digest),
				jsonx.FormatTime(s.now().UTC())); aerr != nil {
				return CommitResult{}, aerr
			}
			return CommitResult{}, errs.E(errs.CodeSchemaInvalid,
				"upload: staged content does not match the declared digest/size",
				"stagedSize", fmt.Sprint(gotSize), "declaredSize", fmt.Sprint(u.TotalSize))
		}

		// 发布前一致性(Gap 1): the file standing at the staging path must be
		// the very object the chunk ACKs confirmed — same inode, not a
		// same-named replacement. Typed refusal BEFORE any namespace effect.
		sid, present, err := rootProbeBtime(staging, partRel)
		if err != nil {
			return CommitResult{}, fmt.Errorf("upload: stat staging file: %w", err)
		}
		if !present {
			return CommitResult{}, errs.E(errs.CodeServerBusy,
				"upload: the staged file vanished; nothing was published, the transfer is resumable")
		}
		if u.StagingIno != 0 && !sid.SameObject(FileIdentity{Dev: u.StagingDev, Ino: u.StagingIno, BtimeNs: u.StagingBtimeNs}) {
			return CommitResult{}, errs.E(CodeStagingDrifted,
				"upload: the staged file is not the object confirmed by the chunk receipts; re-verify and resume",
				"stagedIno", fmt.Sprint(sid.Ino), "receiptIno", fmt.Sprint(u.StagingIno))
		}
		if u.StagingIno == 0 {
			// 缺失先补记: first commit of a session whose receipts predate
			// the identity column — record the observed identity now (one-shot
			// fill, never overwrites).
			now0 := jsonx.FormatTime(s.now().UTC())
			if err := s.ledger.SetStagingIdentity(ctx, u.UID, sid.Dev, sid.Ino, sid.BtimeNs, now0); err != nil {
				return CommitResult{}, err
			}
		}
	}

	// 写面配额闸(naslo-6d0,d3z.5 裁决的执行位置):发布前最后的判定
	// ——staging 校验全过、任何命名空间效果(含 BeginPublish 台账回执)
	// 之前。拒绝 typed 透传(STORAGE_QUOTA_EXCEEDED 507 / OBSERVATION_STALE
	// 409),零效应,会话保持 ACTIVE(resumable:解除超限后重发 commit,
	// 盲重试永不自愈,纪律 6)。预留闸(naslo-vgqt)下这是再判定腿:受理
	// 腿已按声明量预留,以当前全部占用(含自己的预留)自判,不二次计数;
	// 纯判定闸维持同输入再判(6d0 既有语义不变)。失败腿不归还预留:会话
	// 保持 ACTIVE 可续,声明量仍占用中(TARGET_OCCUPIED 等拒绝后重发
	// commit 的会话不丢预留);成功腿的预留交写后腿结算(RecordWriteUsage
	// 携同一 Holder,归因完成即归还,naslo-j00j)。裁决腿(rederiveFromChunk/
	// Adjudicate CONFIRM)不重判:那是已过闸效果的 ACK 重发,不是新写入。
	if err := quotaRejudge(ctx, QuotaWrite{
		DestAbs:        destAbsLabel(view, u.DestRel),
		Principal:      u.Principal,
		RequestedBytes: u.TotalSize,
		Holder:         u.UID,
	}); err != nil {
		return CommitResult{}, err
	}

	now := jsonx.FormatTime(s.now().UTC())
	// Record the durable publish receipt BEFORE the rename (高风险回执
	// 先落盘再执行): a crash between the rename and the ack is then
	// attributable to this session at boot.
	if _, won, err := s.ledger.BeginPublish(ctx, u.UID, req.Revision, now); err != nil {
		return CommitResult{}, err
	} else if !won {
		return CommitResult{}, errs.E(errs.CodeVersionConflict,
			"upload: the session state moved during commit")
	}

	// fsync order: chunk file → staging directory (durable name) →
	// rename → destination directory. The zero-byte leg has no staged
	// object and no staging directory — its naming act is publishEmpty's
	// EXCL create, and the fresh object's fsync rides inside it.
	if !zero {
		if err := s.syncStagedFile(staging, u.UID); err != nil {
			s.clearIntent(ctx, u.UID, CodeIOError, "fsync of the staged file failed: "+err.Error())
			return CommitResult{}, errs.E(errs.CodeServerBusy,
				"upload: fsync of the staged file failed; nothing was published, the transfer is resumable",
				"reason", "FSYNC_FAILED", "cause", err.Error())
		}
		if err := s.syncStagingDir(staging, u.UID); err != nil {
			s.clearIntent(ctx, u.UID, CodeIOError, "fsync of the staging directory failed: "+err.Error())
			return CommitResult{}, errs.E(errs.CodeServerBusy,
				"upload: fsync of the staging directory failed; nothing was published",
				"reason", "FSYNC_FAILED", "cause", err.Error())
		}
	}
	destParentRel := parentRel(u.DestRel)
	if _, ok, serr := rootDirProbe(view, destParentRel); serr != nil {
		s.clearIntent(ctx, u.UID, CodeIOError, serr.Error())
		return CommitResult{}, errs.E(errs.CodeSchemaInvalid,
			"upload: the destination parent directory is not reachable",
			"path", destParentRel)
	} else if !ok {
		s.clearIntent(ctx, u.UID, CodeIOError, "destination parent directory does not exist")
		return CommitResult{}, errs.E(errs.CodeSchemaInvalid,
			"upload: the destination parent directory is not reachable",
			"path", destParentRel)
	}

	// Atomic publish: RENAME_NOREPLACE never overwrites an incumbent, and
	// the claim handshake binds the published bytes to the verified staged
	// object (writefs.go publishFrom — the staging namespace is SMB-writable,
	// so a name-swap between the digest check and the rename is closed).
	// The zero-byte leg has nothing to claim: its publish is publishEmpty's
	// EXCL create at the destination (same NOREPLACE/occupied posture).
	var id FileIdentity
	var pubErr error
	if zero {
		id, pubErr = s.publishEmpty(view, u)
	} else {
		id, pubErr = s.publishStaged(view, staging, u)
	}
	if pubErr != nil {
		if publishApplied(pubErr) {
			// The destination effect is visible; proof/durability incomplete.
			s.markUncertain(ctx, u, id, "publish effect applied with an incomplete proof leg: "+pubErr.Error())
			return CommitResult{UID: u.UID, RootID: u.RootID, State: UploadStateCommitUncertain,
				PublishedPath: u.DestRel, Uncertain: true}, errs.E(errs.CodeOperationUncertain,
				"upload: the published object is visible but its proof/durability leg failed: "+pubErr.Error())
		}
		if errors.Is(pubErr, errTargetOccupied) {
			// The loser leg of a name race (task 验收 跨 FS 竞争): a
			// typed conflict, the session keeps its staging, the
			// incumbent is untouched.
			s.clearIntent(ctx, u.UID, CodeTargetOccupied,
				"the destination name is occupied; the transfer may be aborted or retargeted")
			return CommitResult{}, errs.E(CodeTargetOccupied,
				"upload: the destination exists; NOREPLACE publish never overwrites it",
				"path", u.DestRel)
		}
		s.clearIntent(ctx, u.UID, CodeIOError, pubErr.Error())
		return CommitResult{}, errs.E(errs.CodeServerBusy,
			"upload: the publish rename failed; nothing was published",
			"reason", "RENAME_FAILED", "cause", pubErr.Error())
	}

	// Destination-directory fsync: the durable half of the publish. Its
	// failure is the exact IO-001 window: visible, not durably named.
	// (publishFrom already fsynced the destination parent; this leg runs
	// through the SyncDir seam so crash-window tests observe it.)
	if err := s.syncViewDir(view, destParentRel); err != nil {
		s.markUncertain(ctx, u, id, "fsync of the destination directory failed: "+err.Error())
		return CommitResult{UID: u.UID, RootID: u.RootID, State: UploadStateCommitUncertain,
				PublishedPath: u.DestRel, Uncertain: true},
			errs.E(errs.CodeOperationUncertain,
				"upload: the destination is visible but its directory entry is not provably durable; the session is COMMIT_UNCERTAIN — poll/adjudicate, never re-publish",
				"reason", "FSYNC_FAILED")
	}

	// Crash seam: fire AFTER every durability act, BEFORE the ack.
	if s.cfg.Hooks.BeforeCommitAck != nil {
		if err := s.cfg.Hooks.BeforeCommitAck(u.UID); err != nil {
			return CommitResult{}, err
		}
	}

	// Best-effort staging-directory re-fsync (the rename removal's
	// durability). A failure is logged in the session's evidence trail,
	// never a publish refusal — the destination is durable. The zero-byte
	// leg never renamed anything out of staging; there is no such name.
	if !zero {
		if err := s.syncStagingDir(staging, u.UID); err != nil {
			s.annotateQuiet(ctx, u.UID, CodeIOError, "staging directory re-fsync after rename failed: "+err.Error())
		}
	}

	// The ack: COMMITTED + quota consumption in one Mutate (task §5).
	updated, won, err := s.ledger.AckCommit(ctx, u.UID, id.Dev, id.Ino, u.ReservedBytes, jsonx.FormatTime(s.now().UTC()))
	if err != nil {
		// The publish effect already landed (rename + both directory fsyncs
		// completed); only the ACK transaction failed (disk full / busy
		// Mutate). Same world state as the !won leg below — settle
		// COMMIT_UNCERTAIN through the canonical markUncertain leg and
		// answer the typed uncertain code (naslo-dmrk). A bare error here
		// stranded the session ACTIVE with a live publish intent until
		// restart: Abort refuses the publish window, the retry commit
		// loops on the emptied staging, and the quota reservation hangs.
		s.markUncertain(ctx, u, id, "commit ack ledger transaction failed after the publish effect landed: "+err.Error())
		return CommitResult{UID: u.UID, RootID: u.RootID, State: UploadStateCommitUncertain,
				PublishedPath: u.DestRel, Uncertain: true},
			errs.E(errs.CodeOperationUncertain,
				"upload: the commit ack failed to record after the publish; the effect is visible, adjudicate",
				"cause", err.Error())
	}
	if !won {
		// The row moved under us between the rename and the ack: the
		// effect happened, attribution is decided by the concurrent
		// writer. Honest 503, never a fabricated success.
		return CommitResult{UID: u.UID, RootID: u.RootID, State: UploadStateCommitUncertain,
				PublishedPath: u.DestRel, Uncertain: true},
			errs.E(errs.CodeOperationUncertain,
				"upload: the session state moved between the publish and the ack; the effect is visible, adjudicate")
	}
	s.cleanupStagingDir(staging, updated.UID)
	// 写后台账校准(naslo-6d0;j00j 裁决:全树 du 移出请求路径)——本调
	// 用只做归因、USER 层记账(naslo-ii0m:发布尺寸已核实等于声明,commit
	// 前置拒绝形状,按主体记账)与预留结算(携会话 uid 持有者键,归因完
	// 成即归还),然后唤醒 walker 循环尽快对本 scope 落 du 观察;观察由
	// walker 腿异步落账,失败由装配留痕,不翻转 COMMITTED。SHARED_FOLDER
	// 台账在唤醒到落账之间保持旧值,读面按既有新鲜度预算如实裁决。
	quotaRecordWriteUsage(ctx, QuotaWrite{DestAbs: destAbsLabel(view, updated.DestRel),
		Principal: updated.Principal, RequestedBytes: updated.TotalSize,
		Holder: updated.UID})
	return CommitResult{UID: updated.UID, State: updated.State, RootID: updated.RootID,
		PublishedPath: updated.DestRel, Revision: updated.Revision}, nil
}

// syncStagedFile fsyncs the session's staged file through the seam:
// production opens the ANCHORED fd read-only and fsyncs it (the durability
// act binds to the opened object, not a swappable name).
func (s *UploadService) syncStagedFile(staging *Root, uid string) error {
	label := stagingFileLabel(staging, uid)
	if s.cfg.Hooks.SyncFile != nil {
		return s.cfg.Hooks.SyncFile(label)
	}
	dir, err := staging.walkWrite([]string{uid})
	if err != nil {
		return fmt.Errorf("upload: open staging dir: %w", err)
	}
	defer dir.Close()
	fd, _, err := staging.openLeaf(dir, "upload.bin", unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("upload: open staged file: %w", err)
	}
	f := os.NewFile(uintptr(fd), label)
	defer f.Close()
	if err := f.Sync(); err != nil {
		return fmt.Errorf("upload: fsync staged file: %w", err)
	}
	return nil
}

// publishStaged names the staged file at the destination and returns the
// destination identity receipt. Production runs the anchored claim
// handshake (writefs.go publishFrom): claim in staging, prove, name at
// destination (RENAME_NOREPLACE — never overwrites an incumbent). The
// Hooks.Rename seam keeps the crash-window tests' path-based injection.
func (s *UploadService) publishStaged(view, staging *Root, u UploadSession) (FileIdentity, error) {
	if s.cfg.Hooks.Rename != nil {
		stagedAbs := stagingFileLabel(staging, u.UID)
		targetAbs := destAbsLabel(view, u.DestRel)
		if err := s.cfg.Hooks.Rename(stagedAbs, targetAbs); err != nil {
			if occupiedErr(err) {
				return FileIdentity{}, errTargetOccupied
			}
			return FileIdentity{}, fmt.Errorf("upload: publish rename: %w", err)
		}
		id, present, err := rootProbe(view, u.DestRel)
		if err != nil {
			return FileIdentity{}, err
		}
		if !present {
			return FileIdentity{}, fmt.Errorf("upload: the published object vanished immediately after the rename")
		}
		return id, nil
	}
	return view.publishFrom(staging, stagingRel(u.UID), u.DestRel, u.UID)
}

// publishEmpty names the zero-byte session's published object directly at
// the destination (naslo-ni9m): there is no staged material to claim, so
// the publish is an O_CREAT|O_EXCL create of the empty regular file under
// the pinned destination root — the NOREPLACE posture of publishFrom's
// rename (an incumbent of ANY type, including a symlink, is refused, never
// overwritten). The fresh object is fsynced through the SyncFile seam; the
// destination directory's fsync stays in Commit's shared syncViewDir leg.
// A failure after the create took effect carries the publishApplied marker
// (the name exists, durability/proof incomplete → COMMIT_UNCERTAIN), the
// same classification the rename publish uses.
func (s *UploadService) publishEmpty(view *Root, u UploadSession) (FileIdentity, error) {
	segs, err := splitRelWrite(u.DestRel)
	if err != nil {
		return FileIdentity{}, err
	}
	base := segs[len(segs)-1]
	// 占名预判:rename NOREPLACE 对任意既有对象(含符号链接)答 EEXIST →
	// TARGET_OCCUPIED;EXCL create 对符号链接答 ELOOP。预判先把既有对象
	// (不论类型)折成同一 TARGET_OCCUPIED,EXCL 原子兜底窗口内落进来的
	// 占名者(EEXIST/ELOOP)同折——覆盖保护不因空文件降级。
	if _, present, perr := rootProbe(view, u.DestRel); perr != nil {
		return FileIdentity{}, perr
	} else if present {
		return FileIdentity{}, errTargetOccupied
	}
	parent, err := view.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return FileIdentity{}, fmt.Errorf("upload: publish destination parent: %w", err)
	}
	defer parent.Close()
	label := destAbsLabel(view, u.DestRel)
	fd, id, err := view.openLeaf(parent, base, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, syscall.EEXIST) || errors.Is(err, syscall.ELOOP) {
			return FileIdentity{}, errTargetOccupied
		}
		return FileIdentity{}, fmt.Errorf("upload: publish empty file: %w", err)
	}
	f := os.NewFile(uintptr(fd), label)
	defer f.Close()
	if err := s.syncFile(label, f); err != nil {
		return id, &publishAppliedError{
			fmt.Errorf("upload: fsync of the published empty file failed: %w", err)}
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// Abort.
// ---------------------------------------------------------------------------

// Abort closes an open transfer and releases its quota reservation.
// A session in the publish window (intent recorded) cannot be aborted —
// the effect may already be visible; reconciliation decides.
func (s *UploadService) Abort(ctx context.Context, principal, uid string) (UploadSession, error) {
	unlock := s.sessionLocks.lock(uid)
	defer unlock()
	u, err := s.loadOwned(ctx, principal, uid)
	if err != nil {
		return UploadSession{}, err
	}
	if err := s.authorizeSession(ctx, u); err != nil {
		return UploadSession{}, err
	}
	if u.PublishIntent {
		return UploadSession{}, errs.E(errs.CodeOperationUncertain,
			"upload: a session in the publish window cannot be aborted; reconcile/adjudicate it")
	}
	now := jsonx.FormatTime(s.now().UTC())
	updated, won, err := s.ledger.SettleState(ctx, u.UID, []string{UploadStatePending, UploadStateActive},
		UploadStateAborted, "", "aborted by the transfer principal", u.TargetIdentity.Dev, u.TargetIdentity.Ino,
		true, u.ReservedBytes, quotaRelease, now)
	if err != nil {
		return UploadSession{}, err
	}
	if !won {
		return UploadSession{}, errs.E(errs.CodeVersionConflict,
			"upload: the session state moved during abort")
	}
	// 终态归还预留(naslo-vgqt):中止即归还受理腿入账的声明量。
	quotaReleaseWrite(QuotaWrite{Holder: u.UID})
	// staging 清理按会话根(oivm.3):解析失败时暂存料原地保留(诚实:
	// 不可寻址的 Storage 上不动任何字节),终态残料由 SweepTerminalStaging
	// 清点腿再清(naslo-pzm1,boot/周期随 uploadSweepLoop)。
	if staging, releaseStaging, serr := s.openSessionStaging(ctx, u.RootID); serr == nil {
		s.cleanupStagingDir(staging, u.UID)
		releaseStaging()
	}
	return updated, nil
}

// ---------------------------------------------------------------------------
// GC sweep — abandoned sessions (d1a #4).
// ---------------------------------------------------------------------------

// SweepAbandoned closes abandoned transfer sessions: every PENDING/ACTIVE
// session with no durable activity for longer than cfg.AbandonAfter is
// settled to ABORTED through the canonical Abort close — quota reservation
// released in the same transaction as the state CAS, staging directory
// removed, closure recorded in last_reason. Without this sweep a crashed
// client's session pins staging bytes and quota forever: Abort requires the
// principal to act, and the principal may be gone (2026-10-05 review).
//
// Guards, each pinned by upload_gc_test.go:
//   - publish-window sessions (publish_intent=1) are never swept — they
//     belong to Reconcile/Adjudicate, the same invariant Abort enforces;
//   - the session lock is held across re-observation + CAS, so a client
//     that resumed (Chunk/Commit in flight) wins: the reloaded row's
//     updated_at/state is the authority, never the stale listing;
//   - terminal sessions are untouched; the sweep is idempotent.
func (s *UploadService) SweepAbandoned(ctx context.Context, now time.Time) (int64, error) {
	cutoff := jsonx.FormatTime(now.UTC().Add(-s.cfg.AbandonAfter))
	stale, err := s.ledger.StaleOpenSessions(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	formatted := jsonx.FormatTime(now.UTC())
	var swept int64
	for _, listed := range stale {
		unlock := s.sessionLocks.lock(listed.UID)
		// 写后必观察:锁内重读当前行,listing 只是候选名单。
		cur, ok, err := s.ledger.LoadSession(ctx, listed.UID)
		if err != nil {
			unlock()
			return swept, err
		}
		if !ok || cur.State == UploadStateCommitted || cur.State == UploadStateAborted || cur.PublishIntent {
			unlock()
			continue
		}
		reason := "abandoned: no durable activity for over " + s.cfg.AbandonAfter.String() +
			"; the GC sweep closed the session and released its quota reservation"
		_, won, err := s.ledger.SettleState(ctx, cur.UID,
			[]string{UploadStatePending, UploadStateActive}, UploadStateAborted, "", reason,
			cur.TargetIdentity.Dev, cur.TargetIdentity.Ino, true, cur.ReservedBytes, quotaRelease, formatted)
		unlock()
		if err != nil {
			return swept, err
		}
		if !won {
			continue
		}
		// 终态归还预留(naslo-vgqt):GC 收弃即归还, Crash 前的入账不随
		// 会话墓碑滞留。
		quotaReleaseWrite(QuotaWrite{Holder: cur.UID})
		if staging, releaseStaging, serr := s.openSessionStaging(ctx, cur.RootID); serr == nil {
			s.cleanupStagingDir(staging, cur.UID)
			releaseStaging()
		}
		swept++
	}
	return swept, nil
}

// ---------------------------------------------------------------------------
// Terminal-staging sweep — the reclamation leg promised by Abort's
// best-effort cleanup (naslo-pzm1).
// ---------------------------------------------------------------------------

// SweepTerminalStaging reclaims the staging directories of TERMINAL
// (COMMITTED/ABORTED) sessions. Abort's and SweepAbandoned's staging
// cleanup is deliberately best-effort: when the destination Storage is not
// addressable (unbound, empty binding path, transient GetBinding failure)
// openSessionStaging fails and the material stays in place — honest, no
// byte is touched on a storage that cannot be observed. But a terminal
// session then enters NO existing leg's work set ever again
// (StaleOpenSessions lists PENDING/ACTIVE only, Reconcile only rows with a
// publish intent), so a leftover would leak reserved-segment space inside
// the shared tree forever. This leg closes that gap with the RecoverTrash
// orphan-slot scan shape: enumerate every bound root (RootPaths), list the
// staging segment's directories, cross-check each against the ledger, and
// remove only the directories with TERMINAL ledger backing.
//
// Boundaries (which directory is whose business):
//   - PENDING/ACTIVE sessions: never touched — they belong to their own
//     Chunk/Commit/Abort lifecycle and to SweepAbandoned;
//   - COMMIT_UNCERTAIN sessions: kept — adjudication (CONFIRM/ABANDON)
//     settles them and cleans staging itself;
//   - directories with NO ledger row: kept. The staging segment also hosts
//     batch/extract/copy staging trees (executor.go/extract.go), so a
//     terminal upload-session row is the ONLY deletion evidence here; with
//     no row there is no proof the material is an upload leftover — the
//     trash orphan-slot discipline (kept, never deleted on missing
//     evidence) applies, and the directory is left to the existing legs.
//
// The leg writes NOTHING to the ledger: a terminal row is an immutable
// fact, and reclamation must not rewrite evidence. Removal is anchored and
// budgeted (removeTreeAnchored); a failed removal is not counted and does
// not stop the pass — the directory stays and the next pass retries. A
// root that cannot be pinned is a typed error (the RecoverTrash orphan-scan
// posture: an unobservable storage is reported, never scanned past).
func (s *UploadService) SweepTerminalStaging(ctx context.Context) (int64, error) {
	roots, err := s.cfg.Roots.RootPaths(ctx)
	if err != nil {
		return 0, err
	}
	var swept int64
	for rootID, hostPath := range roots {
		view, err := OpenRoot(hostPath)
		if err != nil {
			if errs.Is(err, errs.CodeNotFound) {
				continue
			}
			return swept, fmt.Errorf("upload: pin staging-sweep root %s: %w", rootID, err)
		}
		// 替身根不清扫(naslo-m3p0i):绑定路径下已不是账本登记的那个目录,
		// 其保留段不属于本系统——跳过(零计数);锚读失败照旧上抛。
		if verr := verifyRootAnchor(ctx, s.cfg.Roots, rootID, view); verr != nil {
			_ = view.Close()
			if isRootIdentityDrift(verr) {
				continue
			}
			return swept, verr
		}
		entries, lerr := listStagingSegment(view)
		if lerr != nil {
			_ = view.Close()
			if errors.Is(lerr, fs.ErrNotExist) {
				continue // a staging segment that was never created scans empty
			}
			return swept, fmt.Errorf("upload: scan staging root %s: %w", rootID, lerr)
		}
		for _, de := range entries {
			if !de.IsDir() {
				continue
			}
			uid := de.Name()
			u, present, err := s.ledger.LoadSession(ctx, uid)
			if err != nil {
				_ = view.Close()
				return swept, err
			}
			if !present {
				// ext- 残料腿(naslo-0xzny):崩溃中断的解压暂存无任何账本行
				//(extract 是同步两遍执行,res.UID 只进应答不落库),普通
				//「无行保留」政策会让它永久占据保留段(每次泄漏 ≤8 GiB,
				//反复崩溃可累积)。ext- 前缀是本进程独占铸造、与 upl-/
				// fbatch- 互斥的确定性词形——前缀 + 时龄即回收证据
				//(sweepStaleUpdateTemps 的「前缀+时长」裁决同形)。时龄取
				// 自钉扎根的 fd 锚定 probe(裸 fd ReadDir 的 DirEntry.Info
				// 会退化成相对 CWD 的路径 stat,不可用);新鲜目录留给
				// 下一轮,其余持有者命名空间零触碰。
				if !strings.HasPrefix(uid, extractUIDPrefix) {
					continue
				}
				st, perr := view.probe(stagingNamespace + "/" + uid)
				if perr != nil || !st.Present {
					continue // 不可观察的目录不动字节(best-effort,下轮再看)
				}
				if time.Since(time.Unix(0, st.ID.MtimeNs)) <= staleExtractSweepAge {
					continue // fresh residue: kept for the next pass
				}
			} else if !u.terminal() {
				continue // the session is still open/uncertain
			}
			// 终态是不可变事实:行不会再迁移,无需会话锁内重读。删除沿
			// 钉扎根走 staging 保留段(有界、拒越锚、拒计划外对象)。
			budget := maxRecursiveDeleteEntries
			if rerr := removeTreeAnchored(view, stagingNamespace+"/"+uid, &budget); rerr != nil {
				continue // best-effort: the directory stays; the next pass retries
			}
			swept++
		}
		_ = view.Close()
	}
	return swept, nil
}

// listStagingSegment reads the staging segment's entries through a fresh
// directory fd (own file description — the naslo-dq6 discipline shared with
// listTrashRoot: a shared stream offset must never drop entries).
func listStagingSegment(root *Root) ([]os.DirEntry, error) {
	fd, err := unix.Openat(root.pin.fd, stagingNamespace,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil, fs.ErrNotExist // a staging segment never created scans empty
		}
		return nil, fmt.Errorf("upload: open staging root: %w", err)
	}
	f := os.NewFile(uintptr(fd), stagingNamespace)
	defer f.Close()
	return f.ReadDir(-1)
}

// Reconcile is the boot sweep of the transfer face (architecture.md §9:
// 重启重新清点). For every PENDING/ACTIVE session carrying a durable publish
// receipt (PENDING+intent = the zero-byte publish window, naslo-ni9m) it
// re-observes the destination:
//
//	target present + content matches the declared digest/size
//	  → COMMIT_UNCERTAIN: the effect is proven, the ack was lost —
//	    first-class presentation (typed state + evidence), NOT a bug state
//	target present + content foreign
//	  → intent cleared, TARGET_OCCUPIED verdict: an external object owns
//	    the name; this session's publish is not attributable
//	target absent
//	  → intent cleared: the rename did not survive; the transfer resumes
//	    from the staging file
//
// It returns the number of sessions settled to COMMIT_UNCERTAIN.
func (s *UploadService) Reconcile(ctx context.Context) (int64, error) {
	sessions, err := s.ledger.SessionsWithIntent(ctx)
	if err != nil {
		return 0, err
	}
	now := jsonx.FormatTime(s.now().UTC())
	var settled int64
	for _, u := range sessions {
		// 会话根解析(oivm.3):目标 Storage 不可寻址(解绑/未注册)时两端
		// 世界不可观察——诚实标注保留,绝不判 DONE、绝不清理 staging。
		hostRoot, rerr := s.cfg.Roots.RootPath(ctx, u.RootID)
		if rerr != nil {
			s.annotateQuiet(ctx, u.UID, string(errs.CodeOperationUncertain),
				"reconcile: the destination storage is not addressable; the publish window stays open ("+rerr.Error()+")")
			continue
		}
		view, err := OpenRoot(hostRoot)
		if err != nil {
			s.annotateQuiet(ctx, u.UID, string(errs.CodeOperationUncertain),
				"reconcile: the destination root cannot be pinned ("+err.Error()+")")
			continue
		}
		if verr := verifyRootAnchor(ctx, s.cfg.Roots, u.RootID, view); verr != nil {
			_ = view.Close()
			if !isRootIdentityDrift(verr) {
				return 0, verr
			}
			// 替身根不可观察(naslo-m3p0i):目标根身份漂移,发布窗口两端世界
			// 不可观察——与根不可寻址同姿态,诚实标注保留,绝不判 DONE、
			// 绝不清理 staging。
			s.annotateQuiet(ctx, u.UID, string(errs.CodeOperationUncertain),
				"reconcile: the destination root identity drifted; the publish window stays open ("+verr.Error()+")")
			continue
		}
		releaseRoots := func() { _ = view.Close() }
		matches, id, err := s.observeTarget(ctx, view, u)
		switch {
		case err != nil:
			releaseRoots()
			return 0, err
		case matches:
			if _, won, err := s.ledger.MarkUncertain(ctx, u.UID, id.Dev, id.Ino,
				"restart reconcile: the published object carries this session's declared content; the commit ack was lost in the crash window",
				now); err != nil {
				releaseRoots()
				return settled, err
			} else if won {
				settled++
			}
		default:
			// The effect is not attributable to this session: drop the
			// receipt. The session stays ACTIVE/resumable; a foreign
			// incumbent is recorded as evidence, never silently adopted.
			code := ""
			reason := "restart reconcile: no published object under the destination name; the rename did not survive the crash, the transfer is resumable from staging"
			if _, present, _ := rootProbe(view, u.DestRel); present {
				code = CodeTargetOccupied
				reason = "restart reconcile: a foreign object occupies the destination name; this session's publish is unattributable"
			}
			if err := s.ledger.ClearIntent(ctx, u.UID, code, reason, now); err != nil {
				releaseRoots()
				return settled, err
			}
		}
		releaseRoots()
	}
	return settled, nil
}

// ---------------------------------------------------------------------------
// Adjudicate — the human/re-derivation settlement of COMMIT_UNCERTAIN.
// ---------------------------------------------------------------------------

// Adjudicate settles a COMMIT_UNCERTAIN session (task §4 裁决入口):
//
//	CONFIRM: re-observe the destination — if it carries the declared
//	         content, re-issue the lost ack (COMMITTED, quota consumed).
//	         Repeating CONFIRM after COMMITTED returns the durable settled row.
//	ABANDON: human decision — give up attribution. The session closes
//	         ABORTED and the quota is released; the destination object
//	         (if any) is NEVER touched (an unknown publish is never
//	         silently deleted).
func (s *UploadService) Adjudicate(ctx context.Context, principal, uid, decision string) (UploadSession, error) {
	unlock := s.sessionLocks.lock(uid)
	defer unlock()
	if decision != AdjudicationConfirm && decision != AdjudicationAbandon {
		return UploadSession{}, errs.E(errs.CodeSchemaInvalid,
			"upload: adjudication must be CONFIRM or ABANDON", "field", "decision")
	}
	u, err := s.loadOwned(ctx, principal, uid)
	if err != nil {
		return UploadSession{}, err
	}
	if err := s.authorizeSession(ctx, u); err != nil {
		return UploadSession{}, err
	}
	if u.State == UploadStateCommitted && decision == AdjudicationConfirm {
		// A client can lose the local completion write after the server has
		// durably committed. A later explicit CONFIRM is a read of that proven
		// terminal fact; it must not re-publish or change quota accounting.
		return u, nil
	}
	if u.State != UploadStateCommitUncertain {
		return UploadSession{}, errs.E(errs.CodeVersionConflict,
			"upload: only a COMMIT_UNCERTAIN session is adjudicable", "state", u.State)
	}
	// 裁决重推导沿会话根(oivm.3):目标端与 staging 双端观察都在钉扎下。
	view, staging, releaseRoots, err := s.openSessionRoots(ctx, u.RootID)
	if err != nil {
		return UploadSession{}, err
	}
	defer releaseRoots()
	now := jsonx.FormatTime(s.now().UTC())
	matches, id, err := s.observeTarget(ctx, view, u)
	if err != nil {
		return UploadSession{}, err
	}
	switch {
	case matches && decision == AdjudicationConfirm:
		// 发布前一致性同样约束裁决: the staged material must match the
		// chunk receipts before the session is settled to COMMITTED.
		if u.StagingIno != 0 {
			sid, present, serr := rootProbeBtime(staging, stagingRel(u.UID))
			if serr != nil {
				return UploadSession{}, fmt.Errorf("upload: stat staging file: %w", serr)
			}
			if present && !sid.SameObject(FileIdentity{Dev: u.StagingDev, Ino: u.StagingIno, BtimeNs: u.StagingBtimeNs}) {
				return UploadSession{}, errs.E(CodeStagingDrifted,
					"upload: the staged file is not the object confirmed by the chunk receipts")
			}
		}
		updated, won, err := s.ledger.AckCommitFromUncertain(ctx, u.UID, id.Dev, id.Ino, u.ReservedBytes,
			"adjudication CONFIRM: the published object re-derives to this session's declared content", now)
		if err != nil {
			return UploadSession{}, err
		}
		if !won {
			return UploadSession{}, errs.E(errs.CodeVersionConflict,
				"upload: the session state moved during adjudication")
		}
		// 终态归还预留(naslo-vgqt):CONFIRM 结算已过闸效果(效果已落地,
		// 台账由 walker 校准);ABANDON 放弃归因——两条终腿都归还声明量。
		quotaReleaseWrite(QuotaWrite{Holder: u.UID})
		s.cleanupStagingDir(staging, u.UID)
		return updated, nil
	case decision == AdjudicationAbandon:
		updated, won, err := s.ledger.SettleState(ctx, u.UID, []string{UploadStateCommitUncertain},
			UploadStateAborted, "", "adjudication ABANDON: attribution released, the destination is kept untouched",
			u.TargetIdentity.Dev, u.TargetIdentity.Ino, true, u.ReservedBytes, quotaRelease, now)
		if err != nil {
			return UploadSession{}, err
		}
		if !won {
			return UploadSession{}, errs.E(errs.CodeVersionConflict,
				"upload: the session state moved during adjudication")
		}
		// ABANDON 终态归还预留(naslo-vgqt)。
		quotaReleaseWrite(QuotaWrite{Holder: u.UID})
		s.cleanupStagingDir(staging, u.UID)
		return updated, nil
	case !matches && decision == AdjudicationConfirm:
		_, present, _ := rootProbe(view, u.DestRel)
		why := "adjudication CONFIRM refused: the destination has no object carrying the declared content"
		if present {
			why = "adjudication CONFIRM refused: the object under the destination name is not this session's content"
		}
		if _, err := s.ledger.AnnotateLast(ctx, u.UID, string(errs.CodeOperationUncertain), why, now); err != nil {
			return UploadSession{}, err
		}
		return UploadSession{}, errs.E(errs.CodeOperationUncertain,
			"upload: the published effect cannot be re-derived; the session stays COMMIT_UNCERTAIN")
	}
	return UploadSession{}, errs.E(errs.CodeInternal, "upload: unreachable adjudication branch")
}

// ---------------------------------------------------------------------------
// Shared file-level helpers.
// ---------------------------------------------------------------------------

// observeTarget re-derives the published effect: the object under DestRel
// must be present, regular, and carry the session's declared size AND
// digest. matches=false is the honest "cannot prove it is ours". Anchored:
// the probe and the digest stream resolve through the pinned destination
// root (opened by the caller for this session).
func (s *UploadService) observeTarget(ctx context.Context, view *Root, u UploadSession) (bool, FileIdentity, error) {
	st, present, err := rootProbe(view, u.DestRel)
	if err != nil {
		return false, FileIdentity{}, err
	}
	if !present {
		return false, FileIdentity{}, nil
	}
	gotDigest, gotSize, _, err := digestAnchored(ctx, view, u.DestRel)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return false, FileIdentity{}, nil // raced away between probe and digest
		}
		return false, FileIdentity{}, err
	}
	return gotSize == u.TotalSize && gotDigest == u.DeclaredDigest, st, nil
}

// normalizeDigest validates the 64-char hex sha256 wire shape and folds to
// lowercase (the stored form; case-insensitive on input).
func normalizeDigest(s string) (string, error) {
	if len(s) != 64 {
		return "", errs.E(errs.CodeSchemaInvalid, "upload: digest must be 64 hex characters", "field", "digest")
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return "", errs.E(errs.CodeSchemaInvalid, "upload: digest must be lowercase/uppercase hex", "field", "digest")
		}
	}
	return strings.ToLower(s), nil
}

func (s *UploadService) clearIntent(ctx context.Context, uid, code, reason string) {
	_ = s.ledger.ClearIntent(ctx, uid, code, reason, jsonx.FormatTime(s.now().UTC()))
}

func (s *UploadService) markUncertain(ctx context.Context, u UploadSession, id FileIdentity, reason string) {
	if _, _, err := s.ledger.MarkUncertain(ctx, u.UID, id.Dev, id.Ino, reason,
		jsonx.FormatTime(s.now().UTC())); err != nil {
		s.annotateQuiet(ctx, u.UID, CodeIOError, "uncertain-settlement ledger failure: "+err.Error())
	}
}

func (s *UploadService) annotateQuiet(ctx context.Context, uid, code, reason string) {
	_, _ = s.ledger.AnnotateLast(ctx, uid, code, reason, jsonx.FormatTime(s.now().UTC()))
}

// cleanupStagingDir removes the session's staging directory (after the
// publish is decided — the staging copy is the session's own material and
// is never left behind). Anchored + budgeted (naslo-dq6): the tree is
// removed through the pinned staging root, never a path-based RemoveAll
// that a planted directory/symlink could lead outside the storage.
func (s *UploadService) cleanupStagingDir(staging *Root, uid string) {
	budget := maxRecursiveDeleteEntries
	_ = removeTreeAnchored(staging, uid, &budget)
}
