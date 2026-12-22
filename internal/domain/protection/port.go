package protection

// port.go — 备份引擎的消费方窄接口(naslo-lrj.2)。
//
// 分层裁决(restic 包 doc.go):Provider 只拥有引擎事实(仓库/chunk/
// 传输内部),恢复点台账、保留策略与验收判定属产品层(本域)。本域
// 因此像 storage.MountCommandCaller 一样
// 声明自己的消费端口与自己的事实类型,生产装配在 cmd/nasd 把
// restic.Repo 适配进来;领域永不 import Provider 包(architecture.md
// §2:领域服务 → 功能 Provider 的协作经装配注入的小接口)。
//
// 端口契约的每一条都对应 §8.1 最低契约的一个动词,错误语义在本域
// 词汇内约定:
//
//   - 引擎结局"无法证明"(被杀的破坏类操作等)必须包 ErrUncertain
//     返回——三态纪律:SUCCEEDED/FAILED 之外,UNCERTAIN 绝不折叠成
//     伪终态,handler 据此把运行封存 interrupted 等重观察;
//   - 捕获的双事实(restic exit 3:快照已建 + 部分源不可读)以
//     "回执有效 + 错误包 ErrSourceErrors"返回——双事实是两个真事实,
//     不许折成一个。
//
// 每个方法都是"读回优先"的:返回的facts 必须来自引擎自身的观察面
// (列表/清单),安静的 stdout 回执不自证成功(§8.1 成功以数据读回
// 复核为准)。

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrUncertain marks an engine outcome that cannot be proven (a killed
// destructive run, an interrupted repository mutation). Implementations
// wrap it; the run handler seals the operation interrupted instead of
// landing a fabricated terminal (永不盲重试,先重观察).
var ErrUncertain = errors.New("protection: engine outcome cannot be proven (uncertain)")

// ErrSourceErrors marks the dual-fact capture (restic exit 3): the
// snapshot WAS created and some source data was unreadable. The receipt
// is valid; both facts travel (失败项不能默默漏过,§8.1).
var ErrSourceErrors = errors.New("protection: capture completed with source read errors")

// ErrReadbackRefuted marks a read-back that COMPLETED and refuted the
// anchor: absent/ambiguous tag re-list, or a re-derived manifest that does
// not digest to the ledger anchor. It is the concrete-evidence class the
// verify flow upgrades to the integrity axis (NX-0476 producer face);
// errors outside it (the read-back itself failed — engine unavailable,
// spawn refused, IO broken) are MECHANISM failures and must never upgrade
// anything (机制失败不升级). Implementations wrap it via errors.Join so
// both facts stay inspectable.
var ErrReadbackRefuted = errors.New("protection: read-back completed and refuted the anchored point")

// CaptureFacts is the engine capture summary the ledger records verbatim.
// SnapshotID is mandatory when the capture produced a snapshot: an absent
// id is a failed capture, never an invented one.
type CaptureFacts struct {
	SnapshotID          string `json:"snapshotId,omitempty"`
	FilesNew            int64  `json:"filesNew,omitempty"`
	FilesChanged        int64  `json:"filesChanged,omitempty"`
	FilesUnmodified     int64  `json:"filesUnmodified,omitempty"`
	TotalFilesProcessed int64  `json:"totalFilesProcessed,omitempty"`
	TotalBytesProcessed int64  `json:"totalBytesProcessed,omitempty"`
	DataAdded           int64  `json:"dataAdded,omitempty"`
	SourceErrors        bool   `json:"sourceErrors,omitempty"`
}

// ReadbackFacts is the acceptance manifest derivation for one tagged
// snapshot: the provider re-derives its inventory from the engine's own
// read-back (tag 重读唯一 + 清单重推导) and Digest anchors it — the same
// read-back digests identically at acceptance and at every later
// re-derivation (digest 锚定,§8.1).
type ReadbackFacts struct {
	SnapshotID     string `json:"snapshotId"`
	Root           string `json:"root"`
	ManifestDigest string `json:"manifestDigest"`
	Items          int    `json:"items"`
}

// RemovalReceipt is the OBSERVED removal fact: requested − remaining after
// the run (the post-run snapshot re-list is the authority — "删了什么"以
// 事后重列为准). StillPresent surfaces a partial application; the ledger
// never records a still-present point as removed.
type RemovalReceipt struct {
	Removed      []string `json:"removed"`
	StillPresent []string `json:"stillPresent,omitempty"`
}

// ManifestItem is one component of the anchored read-back manifest
// (naslo-lrj.3). RelativePath is relative to the capture root; Type is the
// engine node word ("file"/"dir" are the only words the restore face will
// publish — NAMES_CONTENTS_ONLY: 恢复只携带名字与内容,特权属性/特殊
// 节点永不激活).
type ManifestItem struct {
	RelativePath string `json:"relativePath"`
	Type         string `json:"type"`
	Size         int64  `json:"size"`
	// Mode is the snapshot's ordinary rwx mode, included in the manifest
	// digest. A pointer distinguishes an anchored mode=000 from absent
	// metadata in test/legacy adapters; special bits are never published.
	Mode *uint32 `json:"mode,omitempty"`
}

// AnchoredManifest is the anchored read-back manifest of one recovery
// point: Root is the capture root the items hang under, Items are sorted
// by RelativePath. The digest over this document is what AnchoredItems
// gates against the ledger anchor (JSON tags pin the canonical shape —
// the same document digests identically at every face).
type AnchoredManifest struct {
	Root  string         `json:"root"`
	Items []ManifestItem `json:"items"`
}

// RestoreFacts is the engine's own extraction summary (restic restore
// receipt totals). It is a TALLY, never a proof: the engine can exit 0
// having extracted nothing (real restic 0.19 behavior for an include that
// matches nothing — pinned by the vertical), so per-item proof is the
// caller's staged read-back, never this receipt.
type RestoreFacts struct {
	FilesRestored int64 `json:"filesRestored,omitempty"`
	TotalFiles    int64 `json:"totalFiles,omitempty"`
	BytesRestored int64 `json:"bytesRestored,omitempty"`
	TotalBytes    int64 `json:"totalBytes,omitempty"`
}

// Engine is the backup engine port: one opened repository session (the
// qualification leg — version probe and series lock — belongs to session
// opening, the assembly's adaptation).
type Engine interface {
	// RepositoryLocation is the deployment-level single repository's real
	// location as the engine itself holds it (naslo-mjeb: 部署级单仓库 +
	// 引擎位置为隔离事实源). It is the fact source the restore isolation
	// gate and the run admission gate reconcile task.Target against — the
	// declared string alone proved forgeable (an imported task declares its
	// script's repository while every capture silently lands in the wired
	// deployment repository). 空串 = the engine does not disclose its
	// location: consumers treat that as "cannot prove" and NEVER pass an
	// isolation gate on it (fail-closed; the production restic engine
	// always discloses).
	RepositoryLocation() string

	// FindByTag re-lists snapshots carrying the point tag:
	//   - exactly one → (id, true, nil);
	//   - none        → ("", false, nil) — the artifact is absent;
	//   - ambiguous (more than one) → typed error (读回歧义,never a pick);
	//   - read failure → error.
	FindByTag(ctx context.Context, tag string) (snapshotID string, found bool, err error)

	// Capture runs one tagged backup of the absolute source. The dual fact
	// (ErrSourceErrors) returns a VALID receipt AND a non-nil error; a
	// cancel-safe kill answers a typed error and creates no snapshot; an
	// unprovable outcome wraps ErrUncertain.
	Capture(ctx context.Context, source, tag string) (CaptureFacts, error)

	// AcceptCapture derives the acceptance manifest for the tagged
	// snapshot (first derivation = the anchor event): tag 重读唯一,清单
	// 重推导,digest 由调用方落账。Absent/ambiguous/escape read-backs are
	// typed refusals — never a silent pick.
	AcceptCapture(ctx context.Context, tag, wantID string) (ReadbackFacts, error)

	// VerifyAnchored re-derives the manifest and gates it against the
	// anchored digest: the read-back is provably the ledger's point, or a
	// typed refusal (digest 漂移 → 重新观察,never proceed).
	VerifyAnchored(ctx context.Context, tag, wantID, anchorDigest string) error

	// AnchoredItems is the item-returning leg of the same read-back
	// discipline (naslo-lrj.3): re-derive the manifest from the engine's
	// own read-back, gate it against the anchored digest, and return the
	// items. Every restore/verify consumer re-derives ITS OWN read-back
	// and re-checks the anchor here — the digest recorded at derivation
	// time proves nothing about THIS read (NX-0307: the derivation→
	// execution window is exactly where a swapped manifest used to pass).
	// Digest drift is a typed refusal; the caller never proceeds on it.
	AnchoredItems(ctx context.Context, tag, wantID, anchorDigest string) (AnchoredManifest, error)

	// RestoreItem extracts ONE manifest path (the absolute snapshot path
	// root+"/"+rel) of the snapshot into the caller's private staging
	// directory (恢复默认隔离: the engine never sees the final target —
	// extraction lands in run-owned staging and publication is the
	// domain's per-item act). The receipt is a tally only: a path the
	// engine matched nothing for is a quiet exit 0, so the caller proves
	// every item by stat-ing the staged bytes against the anchored
	// manifest. A killed extraction wraps ErrUncertain.
	RestoreItem(ctx context.Context, snapshotID, stagingDir, include string) (RestoreFacts, error)

	// RestoreExtract extracts the WHOLE snapshot into the caller's private
	// staging directory (the RESTORE_DRILL verify leg: 真走 restore 缝,
	// then the caller reads the staged bytes back item by item — §8.1
	// 成功以数据读回复核为准). Same tally-not-proof contract as
	// RestoreItem; a killed extraction wraps ErrUncertain.
	RestoreExtract(ctx context.Context, snapshotID, stagingDir string) (RestoreFacts, error)

	// PresentSnapshots re-lists the repository's snapshot-id set (the
	// 执行前重验 face: the frozen decided set is filtered through it).
	PresentSnapshots(ctx context.Context) (map[string]bool, error)

	// Remove forgets EXACTLY the approved full snapshot ids — no policy
	// flag ever crosses this face — and folds the post-run re-list into
	// the receipt. A killed remove wraps ErrUncertain (the removed set is
	// unproven).
	Remove(ctx context.Context, snapshotIDs []string) (RemovalReceipt, error)
}

// BatchRestorer is the OPTIONAL batch-extraction extension of the Engine
// port (naslo-267): ONE engine spawn extracting MANY manifest paths into
// the caller's private staging directory. The restore face uses it when
// the engine carries it (N spawns → 1) and keeps the per-item RestoreItem
// path when it does not — the two paths are semantically identical, they
// differ only in spawn count, and both stay green while they coexist.
//
// The multi-include semantics are pinned against the REAL binary
// (TestRestoreMultiIncludeProbeRealRestic, restic 0.19.1): one spawn with
// several --include paths extracts the UNION (unselected paths never
// leak), nested includes build the full parent chain, empty directories
// restore inside the union, partially unmatched includes do not poison
// the spawn (quiet exit 0), and an all-unmatched set writes nothing.
//
// The proof discipline is UNCHANGED from RestoreItem: the receipt is a
// tally, never a proof — the engine can exit 0 having extracted nothing,
// so every item is proven by the caller's staged read-back against the
// anchored manifest. A killed extraction wraps ErrUncertain. includes
// carries ABSOLUTE snapshot paths (root+"/"+rel, the provider grammar);
// an empty include set is a zero-spawn no-op, NEVER a whole-snapshot
// restore.
type BatchRestorer interface {
	RestoreItems(ctx context.Context, snapshotID, stagingDir string, includes []string) (RestoreFacts, error)
}

// Pruner is the OPTIONAL repository-pack-maintenance extension of the
// Engine port (naslo-8dct.21): after forget settled REMOVED, prune rewrites
// the repository packs so the reclaimed space is real. The retention
// maintenance stage uses it when the engine carries it and stays
// forget-only when it does not (能力组合门: the capability gates the stage,
// both worlds stay green — the BatchRestorer precedent).
//
// Prune is NOT cancel-safe: an interrupted prune leaves the repository
// index in need of rebuild, so an unprovable outcome wraps ErrUncertain
// and the caller must seal interrupted and re-observe via RepoHealthChecker
// BEFORE any retry — never a blind resubmit.
type Pruner interface {
	Prune(ctx context.Context) (PruneFacts, error)
}

// RepoHealthChecker is the structural observation leg the prune stage
// consumes (naslo-8dct.21): it proves (or refuses to prove) that the
// repository index is healthy enough for pack rewrite. The prune stage
// ALWAYS runs it first — before the first prune and especially before any
// retry after an UNCERTAIN one (观察先于重试). A receipt carrying errors or
// an index-repair suggestion is a typed refusal, never a "probably fine".
type RepoHealthChecker interface {
	Check(ctx context.Context) (CheckFacts, error)
}

// PruneFacts is the prune receipt (engine's own words; exit 0 does not
// prove repository completeness — health evidence stays with Check).
type PruneFacts struct {
	CommandSucceeded bool
	Duration         time.Duration
}

// CheckFacts is the structural check receipt the prune stage gates on.
type CheckFacts struct {
	NumErrors          int64
	SuggestRepairIndex bool
}

// DumpStream is one untrusted restic dump output stream. Callers must either
// drain it to EOF or close it, then call Wait to reap the child and observe
// its typed exit result before treating any staged bytes as complete.
type DumpStream interface {
	io.Reader
	io.Closer
	Wait() error
}

// StreamDumper exposes restic's one-path dump stdout face. A directory path
// yields a tar stream; a file path yields raw bytes. The consumer supplies the
// manifest-derived expected shape and never gives the engine a destination
// path to write.
type StreamDumper interface {
	Dump(ctx context.Context, snapshotID, path string) (DumpStream, error)
}
