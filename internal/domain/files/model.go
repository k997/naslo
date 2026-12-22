package files

// model.go — 批操作模型(naslo-d9x.5):kind 词汇、逐 item 证据状态词汇、
// 路径归一与对象身份锚。纯数据,无 I/O(archtest 纪律:域间零 import,
// 协作经注入)。
//
// 词汇与 internal/sqlite/migrations/v011_files.go 的 DDL CHECK 同一套
// 拼写:operation kind 即 op_kind;证据状态即 file_items 状态机。

import (
	"path"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
)

// Operation kinds registered with the operation framework. A batch operation
// carries one kind for its whole item set.
const (
	KindCopy   = "files.copy"
	KindMove   = "files.move"
	KindDelete = "files.delete"
)

// validKind reports whether kind is one of the three batch kinds.
func validKind(kind string) bool {
	return kind == KindCopy || kind == KindMove || kind == KindDelete
}

// Item evidence states (the 逐 item 证据列 vocabulary, architecture.md §9
// 恢复表 + lessons/operations.md §4). Recovery judges every accepted item
// row-by-row along its state, path and identity anchor:
//
//	PENDING       accepted, never started (source anchor recorded at accept)
//	STAGED        staging copy durable at the destination side + digest receipt
//	DEST_DURABLE  destination entry published, visible+durable, identity receipt
//	DELETE_PENDING cross-FS move: destination durable, conditional source
//	              delete window open (pre-delete re-attestation in progress)
//	DONE          full effect proven (terminal)
//	FAILED      honest terminal failure with a typed code (terminal)
//	UNRESOLVED  effect unprovable — 未决,保留占用,等重新观察/人工,永不自动猜
//
// The 4-branch recovery mapping onto these states (task §2):
//
//	补记  → STAGED/DEST_DURABLE/PENDING(move) 的"目标存在+digest/身份匹配"
//	部分  → FAILED(部分效果:如目的端已发布而源不可证,记 PARTIAL 事实:
//	        dest 保留、源保留、UNRESOLVED/SOURCE_CHANGED 证据)与
//	        STAGING_LOST 清理后由续做分支重做
//	续做  → PENDING/STAGED 的可证未执行项,按冻结顺序从断点继续
//	未决  → UNRESOLVED(+ PERMISSION_DENIED 的 PENDING 挂起)
const (
	StatePending       = "PENDING"
	StateStaged        = "STAGED"
	StateDestDurable   = "DEST_DURABLE"
	StateDeletePending = "DELETE_PENDING"
	StateDone          = "DONE"
	StateFailed        = "FAILED"
	StateUnresolved    = "UNRESOLVED"
)

// terminalState reports whether an item state closes the item. UNRESOLVED is
// terminal for the batch pass (the item is sealed for human settlement) even
// though the *operation* keeps occupancy via interrupted.
func terminalState(s string) bool {
	switch s {
	case StateDone, StateFailed, StateUnresolved:
		return true
	}
	return false
}

// Item evidence codes recorded on FAILED/UNRESOLVED rows. Wire-visible
// strings, one vocabulary with the v011 DDL.
const (
	CodeSourceChanged    = "SOURCE_CHANGED"    // object under the name is not the pinned one
	CodeSourceMissing    = "SOURCE_MISSING"    // source gone before the effect started
	CodeTargetOccupied   = "TARGET_OCCUPIED"   // destination exists; overwrite needs a fresh version check
	CodeStagingLost      = "STAGING_LOST"      // staging evidence gone and nothing published
	CodeDigestMismatch   = "DIGEST_MISMATCH"   // staged content violates its durable digest receipt
	CodeCommitUncertain  = "COMMIT_UNCERTAIN"  // effect happened; attribution unprovable → 未决
	CodePermissionDenied = "PERMISSION_DENIED" // resume refused by CURRENT authorization (OP-015)
	CodeIOError          = "IO_ERROR"          // filesystem operation failed (item's real failure)
)

// FileIdentity is the object anchor recorded in the evidence row: dev+ino
// identifies the object; mtime+size witness that its content has not changed
// — a cheap witness, NOT a proof: an owner-level writer can rewrite the
// content in place and restore the exact mtimeNs. The cross-FS conditional
// delete therefore re-attests all four AND re-verifies the staged digest
// before unlinking the source (architecture.md §6.2
// 「删除源前重新核对源身份和内容」; naslo-7td3).
type FileIdentity struct {
	Dev, Ino, MtimeNs, Size int64
	// BtimeNs 是 statx 诞生时间(纳秒);0 = 本文件系统不报 STABLE 出生
	// 时间(tmpfs 等)或该观测点未补读——同对象判定对 0 按既有 dev+ino
	// 落回(naslo-6tbiy:runner 的 ext4 会在同名换出后立刻复用刚释放的
	// inode 号,dev+ino 判同会把换入对象误认回执对象;btime 在 ext4/xfs
	// 上随新对象必然变化,补上这半边;tmpfs 本就不复用 inode 号,0 回落
	// 不弱化)。btime 不随 chmod/utimes 变,合法续传/合法在位不动不误伤。
	BtimeNs int64
}

// equal compares two recorded anchors on the persisted four-tuple shape
// (dev/ino/mtime/size). BtimeNs is excluded on purpose: it is an auxiliary
// live-observation half (0 on btime-less filesystems and in anchors that a
// non-enriched face observed) and only SameObject's known-on-both clause
// consumes it — folding it into anchor equality would flip compares whose
// two sides came from faces of different enrichment (a receipt written from
// a probe vs the same object re-observed through an opened fd), naslo-6tbiy.
func (a FileIdentity) equal(b FileIdentity) bool {
	return a.Dev == b.Dev && a.Ino == b.Ino && a.MtimeNs == b.MtimeNs && a.Size == b.Size
}

// SameObject reports whether both identities name the same object: dev+ino,
// plus the birth time when BOTH sides observed one (0 = unknown falls back
// to the legacy dev+ino comparison — a missing half is never a mismatch).
func (a FileIdentity) SameObject(b FileIdentity) bool {
	if a.Dev != b.Dev || a.Ino != b.Ino {
		return false
	}
	if a.BtimeNs != 0 && b.BtimeNs != 0 && a.BtimeNs != b.BtimeNs {
		return false
	}
	return true
}

// Item is one batch entry as submitted (pure data; Paths are view-root
// relative and normalized at acceptance).
type Item struct {
	Src string `json:"src"`
	Dst string `json:"dst,omitempty"` // required for copy/move, forbidden for delete
}

// BatchRequest is one batch submission. The item order is frozen at
// acceptance (ledger seq) — recovery follows the same order and never
// widens the scope (lessons/operations.md §3).
//
// 寻址(naslo-oivm.3):RootID 是源根(spc-* Storage 空间 UID,全部 item
// 共源);copy/move 另带 DstRootID 目标根——源与目标分别归因、分别判权
// (§6.1/§6.2 逐次核对),delete 无目标根。跨根 move 一律走复制+条件删
// 源腿(§6.2「跨空间移动先复制并校验,删除源前重新核对」),同根 move
// 保持 rename 握手。
type BatchRequest struct {
	Kind           string `json:"kind"`
	Principal      string `json:"principal"`
	RootID         string `json:"rootId"`
	DstRootID      string `json:"dstRootId,omitempty"`
	Items          []Item `json:"items"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
}

// FailedItem projects one non-DONE item into the operation result. The list
// is bounded (failedItems截断 100 条 + truncated 标志;计数不截断,
// lessons/operations.md §4).
type FailedItem struct {
	Seq    int    `json:"seq"`
	Src    string `json:"src"`
	Dst    string `json:"dst,omitempty"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// Result is the business fact of one batch pass, stored verbatim as the
// operation's result_json.
type Result struct {
	BatchUID             string       `json:"batchUid"`
	Kind                 string       `json:"kind"`
	Total                int          `json:"total"`
	Done                 int          `json:"done"`
	Failed               int          `json:"failed"`
	Unresolved           int          `json:"unresolved"`
	Pending              int          `json:"pending"`
	FailedItems          []FailedItem `json:"failedItems,omitempty"`
	FailedItemsTruncated bool         `json:"failedItemsTruncated,omitempty"`
	UnresolvedItems      []FailedItem `json:"unresolvedItems,omitempty"`
	// UnresolvedItemsTruncated 与 FailedItemsTruncated 同义(naslo-7c46i):
	// 投影截断必须可辨——「恰 100 条未决」与「已截断」在消费面不可混同。
	UnresolvedItemsTruncated bool     `json:"unresolvedItemsTruncated,omitempty"`
	Errors                   []string `json:"errors,omitempty"`
}

// stagingNamespace is the reserved view-root segment holding staging evidence;
// submissions naming it are refused (拒绝路径逃逸到 staging 区).
const stagingNamespace = ".naslo-staging"

// NormalizeRelPath validates and normalizes a view-root-relative path.
// Rejected: empty, absolute, "." (the root itself), any ".." segment,
// leading/trailing slashes, and the reserved namespaces — all four of them
// (".zfs"/"snapshot"/staging/trash, naslo-yida): the read datapath and the
// extractor already refuse every reserved segment, so accepting "snapshot/x"
// or ".zfs/x" here would create a write face that can store data the read
// face can never list back (data written into a black box). The write face
// owns staging and trash; ".zfs" belongs to ZFS; "snapshot" is the child
// convention.
func NormalizeRelPath(p string) (string, error) {
	if p == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "files: item path must not be empty")
	}
	if strings.HasPrefix(p, "/") {
		return "", errs.E(errs.CodeSchemaInvalid, "files: item path must be view-root relative, not absolute: "+p)
	}
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		switch seg {
		case "..":
			return "", errs.E(errs.CodeSchemaInvalid, "files: item path must not traverse upward: "+p)
		}
	}
	clean := path.Clean("/" + filepath.ToSlash(p))[1:]
	if clean == "" || clean == "." {
		return "", errs.E(errs.CodeSchemaInvalid, "files: item path must name an object below the view root: "+p)
	}
	for _, seg := range strings.Split(clean, "/") {
		if IsReservedSegment(seg) {
			return "", errs.E(errs.CodeSchemaInvalid,
				"files: path crosses a reserved namespace segment ("+seg+"): "+p)
		}
	}
	return clean, nil
}

// ValidKind reports whether kind is an accepted batch kind (exported for the
// API layer).
func ValidKind(kind string) bool { return validKind(kind) }
