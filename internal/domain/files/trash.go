//go:build linux

package files

// trash.go — 回收站(naslo-d9x.6,architecture.md §6.3)。语义逐字出处:
//	「回收站按 Shared Folder 启用,记录原位置和身份,恢复时处理名称冲突;
//	 到期形成清理候选,明确配置的清理规则或用户操作授权删除范围。」
//
// 四条域裁决(票面 + §6.3 + 旧仓 MF-009/NX-0044 A11③ 证据,出处
// docs/audit/nexora/reports/files.md §4.10/§5.5、review-1.md trash-semantics):
//
//  1. 写前 PREPARED intent(MF-009):rename 是不可逆 namespace 效果,
//     intent 行在 rename 之前落库,绑定原位置 + 独占 slot 目录 inode +
//     源对象 inode 锚;恢复沿 intent 双端核对(源端、slot 端),而不是
//     猜测。ABANDONED = rename 返回错误,权威事实"什么都没动"。
//  2. 同 FS rename 保 inode:slot 内对象 inode == 钉扎 ino 即"移动已发生"
//     的对象对应证据;trash move 是单次同 FS 原子 rename(§6.2:同文件系统
//     原子 rename 可同步完成,不进 Operation),restore 同理。跨 dev(slot
//     落在嵌套挂载上)typed 拒绝(MOUNT_BOUNDARY),不做跨 FS 复制式回收。
//  3. 到期只形成候选:retention_until 过期仅进入 ExpiryCandidates 报告,
//     永不自动删;删除范围只由用户确认的清空 Operation 授权。
//  4. 清空 = 独立确认 Operation(kind files.trash.purge,DANGEROUS):
//     确认时冻结决策集(全部 ACTIVE 条目的身份事实)及其 digest;执行时
//     重导当前集合并比对 digest——确认后、执行前有任何条目进出回收站
//     (新对象进站、条目被恢复)→ TRASH_DRIFT typed 拒绝,一个都不删。
//     逐条删除前 ACTIVE→RETIRING 的 CAS 是与 restore 的串行点(restore
//     拒绝一切非 ACTIVE);中断的清空沿 purge_uid 续做已决定条目。
//
// SharedFolder 启用开关的存储裁决(票面「SharedFolder 可选启用」):开关
// 存 Files 域自管的 file_trash_policies(v018),以 sharing.Folder.UID 作
// 不透明引用——sharing 的 Folder 是薄模型(f7k.1 spec 明确不含选项列,
// 见 internal/domain/sharing/shared_folders.go 头注),启用是 Files 域自己
// 的准入事实;无策略行 = 未启用(fail-closed),启用时钉住 folder 锚路径,
// 准入只接受锚下路径。
//
// 六状态矩阵(旧仓 mf009_trash_intent_test.go 移植,词汇 = v018 DDL CHECK):
//
//	PREPARED   写前 intent,未决:不可恢复、不形成候选、永不被清理
//	ACTIVE     移动已证:可恢复;到期形成候选;清空可决定
//	RETIRING   清空决定臂:restore 拒绝;仅同 purge_uid 的执行续做
//	RESTORED   恢复完成(终态)
//	PURGED     清空完成(终态)
//	ABANDONED  rename 已失败,权威"什么都没动"(终态)

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"sort"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// 回收站 wire codes(Declare/Define 纪律,datapath.go/upload.go 先例:
// 包内 init 声明)。
const (
	// CodeTrashDisabled:该 SharedFolder 未启用回收站,或路径在启用锚外。
	CodeTrashDisabled = "TRASH_DISABLED"
	// CodeTrashUnsettled:同路径存在未决 PREPARED intent,拒绝叠放新
	// intent(一个原位对象至多一个未决 intent)。
	CodeTrashUnsettled = "TRASH_UNSETTLED"
	// CodeTrashNotActive:恢复/清空只认 ACTIVE,其余状态 typed 拒绝。
	CodeTrashNotActive = "TRASH_NOT_ACTIVE"
	// CodeTrashDrift:清空执行时重导的决策集与确认冻结的 digest 不一致
	// ——范围漂移,一个都不删,重新观察后重新确认。
	CodeTrashDrift = "TRASH_DRIFT"
)

func init() {
	errs.Declare(CodeTrashDisabled)
	errs.Define(CodeTrashDisabled, 409, errs.Blocked)
	errs.Declare(CodeTrashUnsettled)
	errs.Define(CodeTrashUnsettled, 409, errs.Blocked)
	errs.Declare(CodeTrashNotActive)
	errs.Define(CodeTrashNotActive, 409, errs.Blocked)
	errs.Declare(CodeTrashDrift)
	errs.Define(CodeTrashDrift, 409, errs.Replan)
	// SOURCE_MISSING over the wire (naslo-ibvs): the anchored source vanished
	// before the quarantine rename — same Terminal/404 class as NOT_FOUND
	// (retrying cannot resurrect the vanished object).
	errs.Declare(CodeSourceMissing)
	errs.Define(CodeSourceMissing, http.StatusNotFound, errs.Terminal)
}

// trashNamespace is the reserved view-root segment holding the quarantine
// (registered in datapath.go's reservedSegmentNames and the API layer's
// reservedReadSegments: the data plane never lists, stats or serves it).
const trashNamespace = ".naslo-trash"

// Trash states: the six-state matrix vocabulary, one spelling with the v018
// DDL CHECK (见文件头矩阵注释).
const (
	TrashPrepared  = "PREPARED"
	TrashActive    = "ACTIVE"
	TrashRetiring  = "RETIRING"
	TrashRestored  = "RESTORED"
	TrashPurged    = "PURGED"
	TrashAbandoned = "ABANDONED"
)

// DefaultTrashRetention is the retention period a zero Config.TrashRetention
// resolves to. Expiry forms candidates only (裁决 3) — the number bounds the
// candidate horizon, never an automatic deletion.
const DefaultTrashRetention = 30 * 24 * time.Hour

// trashTerminal / trashRestorable / trashDecidable are the matrix columns
// (table-pinned in trash_test.go):
//
//   - terminal: RESTORED/PURGED/ABANDONED close the row;
//   - restorable: only ACTIVE accepts a restore;
//   - decidable: only ACTIVE may be CAS'd RETIRING by a purge;
//   - candidate: only ACTIVE expiry forms a purge candidate.
func trashTerminal(s string) bool {
	return s == TrashRestored || s == TrashPurged || s == TrashAbandoned
}

func trashRestorable(s string) bool { return s == TrashActive }

func trashDecidable(s string) bool { return s == TrashActive }

func trashCandidate(r TrashRecord, now string) bool {
	return r.State == TrashActive && r.RetentionUntil <= now
}

// trashSlotObject is the deterministic name of the object inside its slot
// (recorded in the row: recovery locates by receipt, never re-derives layout).
const trashSlotObject = "entry"

// maxTrashPurgeEntries bounds one entry's bounded recursive deletion (旧仓
// purge 的有界递归:每轮列举有上限,超限 typed 拒绝保留现场,不无限递归).
const maxTrashPurgeEntries = 100000

// KindTrashPurge is the independent confirmed purge operation kind (裁决 4).
// It is NOT a batch kind (validKind stays closed); it registers on the
// operation runner alongside the batch kinds.
const KindTrashPurge = "files.trash.purge"

// ---------------------------------------------------------------------------
// Enablement (SharedFolder 可选启用).
// ---------------------------------------------------------------------------

// EnableTrash turns trash on for one SharedFolder. anchorRel is the folder's
// view-root-relative anchor ("" = the whole view root); submissions outside
// the anchor are refused. Re-enabling re-pins the anchor (锚改变需重新启用).
func (s *Service) EnableTrash(ctx context.Context, folderUID, spaceUID, anchorRel string, actor ...string) error {
	if folderUID == "" {
		return errs.E(errs.CodeSchemaInvalid, "trash: folder uid is required", "field", "folderUid")
	}
	if anchorRel != "" {
		rel, err := NormalizeRelPath(anchorRel)
		if err != nil {
			return fmt.Errorf("trash: anchor: %w", err)
		}
		anchorRel = rel
	}
	return s.trash.SetTrashPolicy(ctx, folderUID, spaceUID, anchorRel, true, actor...)
}

// DisableTrash turns trash off for one SharedFolder. Existing entries are
// kept (停止启用 ≠ 清空,更 ≠ 删除数据——原则 8:不同操作不坍缩).
func (s *Service) DisableTrash(ctx context.Context, folderUID string, actor ...string) error {
	if folderUID == "" {
		return errs.E(errs.CodeSchemaInvalid, "trash: folder uid is required", "field", "folderUid")
	}
	return s.trash.SetTrashPolicy(ctx, folderUID, "", "", false, actor...)
}

// EnabledTrashPolicyRow is one enabled-enablement row of the enumeration
// read (naslo-atbqu): the folder uid (the policy identity) and the space it
// was enabled against (the admission anchor space the submit policyGate
// re-checks). AnchorRel rides along for completeness; the subject-scoped
// face needs only (folder, space).
type EnabledTrashPolicyRow struct {
	FolderUID string
	SpaceUID  string
	AnchorRel string
}

// EnabledTrashPolicies enumerates every ENABLED trash policy (纯读枚举缝,
// naslo-atbqu;per-subject authorization filtering stays an assembly duty —
// the wire face hands the session principal to the assembly, 判定不在域的
// 这个读上). A store failure propagates typed, never an empty list.
func (s *Service) EnabledTrashPolicies(ctx context.Context) ([]EnabledTrashPolicyRow, error) {
	rows, err := s.trash.ListEnabledTrashPolicies(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EnabledTrashPolicyRow, len(rows))
	for i, r := range rows {
		out[i] = EnabledTrashPolicyRow{FolderUID: r.FolderUID, SpaceUID: r.SpaceUID, AnchorRel: r.AnchorRel}
	}
	return out, nil
}

// policyGate resolves the enablement fact and the path admission (裁决:
// 锚下路径才可入站;无策略行/未启用 = fail-closed 拒绝)。naslo-oivm.3:
// 入站寻址是 (rootId=spc-*, rel)——策略行钉的 (spaceUid, anchorRel) 必须
// 与请求根一致,锚按根内相对路径判定;folder 键仍是策略身份,根不匹配的
// 提交不因「同 folder 恰好启用过」放行。
func (s *Service) policyGate(ctx context.Context, folderUID, rootID, rel string) error {
	policySpace, anchor, enabled, found, err := s.trash.TrashPolicy(ctx, folderUID)
	if err != nil {
		return err
	}
	if !found || !enabled {
		return errs.E(CodeTrashDisabled,
			"trash: the shared folder does not have the trash enabled", "folderUid", folderUID)
	}
	if policySpace != rootID {
		return errs.E(CodeTrashDisabled,
			"trash: the submission's storage root is outside the enabled folder's anchor space",
			"folderUid", folderUID, "rootId", rootID)
	}
	if anchor != "" && rel != anchor && !hasRelPrefix(rel, anchor) {
		return errs.E(CodeTrashDisabled,
			"trash: the path is outside the enabled folder's anchor", "folderUid", folderUID, "path", rel)
	}
	return nil
}

// hasRelPrefix reports whether rel lies at or under anchor (segment-bound).
func hasRelPrefix(rel, anchor string) bool {
	return rel == anchor || len(rel) > len(anchor) && rel[:len(anchor)] == anchor && rel[len(anchor)] == '/'
}

// ---------------------------------------------------------------------------
// Trash move (single same-FS rename, synchronous — §6.2) with the write-ahead
// PREPARED intent (MF-009).
// ---------------------------------------------------------------------------

// TrashRequest is one trash submission。寻址(naslo-oivm.3):RootID 是
// 对象所在 Storage(spc-*),隔离槽落该根的 .naslo-trash 保留段,恢复/
// 清空按它判权(origin 锚 = (RootID, Path));FolderUID 是启用了回收站的
// 策略键(锚空间必须与 RootID 一致)。
type TrashRequest struct {
	Principal string `json:"principal"`
	FolderUID string `json:"folderUid"`
	RootID    string `json:"rootId"`
	Path      string `json:"path"`
}

// SubmitTrash moves one object into the quarantine under a write-ahead
// intent. Order is the MF-009 fix itself:
//
//	锚定源 → 建独占 slot → 落 PREPARED intent → rename → 双端目录 fsync
//	→ CAS ACTIVE
//
// Every failure before the rename leaves nothing on disk; a rename failure
// is authoritative (nothing moved) and settles the intent ABANDONED; a crash
// between rename and ACTIVE leaves PREPARED, and RecoverOnStartup-style
// reconciliation (RecoverTrash) settles it along BOTH ends.
//
// naslo-7wqby:入站可隔离集合 = regular 文件 ∪ 目录树(与删除的可删集合
// 同面,write_ops.go Delete / executor.go runDelete)——整树经单次同 FS
// rename 入槽(裁决 2 的证据面不变:槽端 inode == 源 inode);符号链接与
// 特殊对象仍按 NON_REGULAR 纪律拒绝,永不跟链。
func (s *Service) SubmitTrash(ctx context.Context, req TrashRequest) (TrashRecord, error) {
	if req.Principal == "" {
		return TrashRecord{}, errs.E(errs.CodeSchemaInvalid, "trash: principal is required", "field", "principal")
	}
	if req.FolderUID == "" {
		return TrashRecord{}, errs.E(errs.CodeSchemaInvalid, "trash: folder uid is required", "field", "folderUid")
	}
	if req.RootID == "" {
		return TrashRecord{}, errs.E(errs.CodeSchemaInvalid, "trash: root id is required", "field", "rootId")
	}
	rel, err := NormalizeRelPath(req.Path)
	if err != nil {
		return TrashRecord{}, fmt.Errorf("trash: path: %w", err)
	}
	// 授权先行(顺序即语义):授权拒绝必须先于任何策略状态回答,与
	// extract.go 授权先于存在性回答同一钉——先答 TRASH_DISABLED 会向未
	// 授权主体泄露 folder 的回收站启用状态(naslo-c9pm)。
	if err := s.authorize(ctx, opView{principal: req.Principal}, "files.trash", req.RootID, rel); err != nil {
		return TrashRecord{}, err
	}
	if err := s.policyGate(ctx, req.FolderUID, req.RootID, rel); err != nil {
		return TrashRecord{}, err
	}

	// 一个原位对象至多一个未决 intent:an adoptable PREPARED row for this
	// (folder, root, path) is COMPLETED along its original slot (续做,不铸
	// 第二个 intent —— 旧仓 "an item never owns a second intent" 的 naslo
	// 落法);any other PREPARED shape refuses until recovery settles it.
	if rec, handled, err := s.adoptIntent(ctx, req, rel); err != nil || handled {
		return rec, err
	}

	// 隔离槽与源同根(oivm.3):the whole chain runs under the addressed
	// storage's pinned root — 源锚、slot、rename 同一钉扎。
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, req.RootID)
	if err != nil {
		return TrashRecord{}, err
	}
	defer release()

	// The source anchor (naslo-dq6): lstat semantics through the pinned
	// root — a symlink is a present non-regular object (refused, never
	// followed outside the storage), and the dev revalidation binds
	// the identity to the root's device.
	srcID, present, err := s.trashSource(root, rel)
	if err != nil {
		return TrashRecord{}, err
	}
	if !present {
		return TrashRecord{}, errs.E(errs.CodeNotFound, "trash: source does not exist: "+rel, "path", rel)
	}
	return s.submitTrashAnchored(ctx, root, req.Principal, req.FolderUID, req.RootID, rel, srcID)
}

// submitTrashAnchored is the slot/intent/rename/settle core given an
// already-authorized source identity (naslo-7wqby: the batch verb shares
// this exact chain so a batch item executes the SAME quarantine legs as the
// single submit — one implementation, one crash-window vocabulary). The
// anchor argument is the identity the move handshake attests: whatever the
// caller probed is the ONLY object that can leave under the slot name.
//
// On a rename failure the FIRST return value carries the intent row as its
// evidence stands at failure (PREPARED = the MF-009 crash window, the object
// in flight/in the slot; ABANDONED = the authoritative "nothing moved";
// zero = the intent never landed) — the batch item legs read that state to
// separate 未决 from an honest failure.
func (s *Service) submitTrashAnchored(ctx context.Context, root *Root, principal, folderUID, rootID, rel string, srcID FileIdentity) (TrashRecord, error) {
	if err := ensureTrashNamespace(root); err != nil {
		return TrashRecord{}, err
	}
	uid := ids.NewUID("tr-")
	slotName := "slot-" + uid[len("tr-"):]
	slotRel := trashSlotRel(slotName)
	if err := root.mkdirAllWrite([]string{trashNamespace, slotName}, 0o700); err != nil {
		return TrashRecord{}, fmt.Errorf("trash: create slot: %w", err)
	}
	// The slot must sit on the source's device: same-FS rename is the
	// identity evidence (裁决 2). Anchored resolution proves it at open:
	// the slot probe walks the pinned chain and dev-refuses any name on a
	// nested mount (a slot on a mount under the root can never exist
	// in this tree), so the quarantine can never cross a device.
	slotID, slotPresent, err := rootLstat(root, slotRel)
	if err != nil {
		s.removeSlotDir(root, slotName)
		return TrashRecord{}, err
	}
	if !slotPresent || slotID.Dev != srcID.Dev {
		s.removeSlotDir(root, slotName)
		_ = root.fsyncDirRel(trashNamespace)
		return TrashRecord{}, errs.E(CodeMountBoundary,
			"trash: the quarantine slot does not share the source's device; cross-device trash is not taken")
	}
	if err := root.fsyncDirRel(trashNamespace); err != nil {
		return TrashRecord{}, err
	}

	now := jsonx.FormatTime(time.Now().UTC())
	rec := TrashRecord{
		UID:            uid,
		FolderUID:      folderUID,
		RootID:         rootID,
		Principal:      principal,
		OriginRel:      rel,
		SlotName:       slotName,
		SlotIno:        slotID.Ino,
		ObjectName:     trashSlotObject,
		ObjectIdentity: srcID,
		DeletedAt:      now,
		RetentionUntil: jsonx.FormatTime(time.Now().UTC().Add(s.trashRetention())),
		State:          TrashPrepared,
		UpdatedAt:      now,
	}
	// 写前持久 PREPARED intent — BEFORE the rename (MF-009: the intent is
	// the durable truth about an interrupted move).
	if err := s.trash.InsertTrash(ctx, rec); err != nil {
		s.removeSlotDir(root, slotName)
		return TrashRecord{}, err
	}

	if err := s.renameToSlot(root, rec, rel, srcID); err != nil {
		return rec, err
	}
	return s.settleActive(ctx, rec)
}

// adoptIntent completes a provably-unexecuted PREPARED intent for the same
// (folder, path): the source still carries the pinned anchor and the slot is
// intact and free — 可证未执行 + 安全条件满足 → 续做原 intent(同一 uid、
// 同一 slot),不铸第二个 intent。handled=true reports the intent adopted and
// settled (the caller returns its record); err=nil + handled=false means no
// adoptable intent existed.
func (s *Service) adoptIntent(ctx context.Context, req TrashRequest, rel string) (TrashRecord, bool, error) {
	rows, err := s.trash.ListTrashByPath(ctx, req.FolderUID, req.RootID, rel)
	if err != nil {
		return TrashRecord{}, false, err
	}
	var prepared []TrashRecord
	for _, r := range rows {
		if r.State == TrashPrepared {
			prepared = append(prepared, r)
		}
	}
	switch len(prepared) {
	case 0:
		return TrashRecord{}, false, nil
	case 1:
	default:
		return TrashRecord{}, true, errs.E(CodeTrashUnsettled,
			fmt.Sprintf("trash: %d unsettled intents name this path; settle them along recovery first", len(prepared)),
			"path", rel)
	}
	row := prepared[0]
	// 续做沿原行自己的根(origin 锚):请求根已过 policyGate 与之一致,
	// 槽与源都解析在原行钉扎的 Storage 下。
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, row.RootID)
	if err != nil {
		return TrashRecord{}, false, err
	}
	defer release()
	srcID, present, err := s.trashSource(root, rel)
	if err != nil {
		return TrashRecord{}, false, err
	}
	slotRel := trashSlotRel(row.SlotName)
	slotID, slotPresent, err := rootLstat(root, slotRel)
	if err != nil {
		return TrashRecord{}, false, err
	}
	if _, entryPresent, err := rootLstat(root, trashEntryRel(row.SlotName, row.ObjectName)); err != nil {
		return TrashRecord{}, false, err
	} else if entryPresent {
		return TrashRecord{}, true, refuseUnsettled(rel) // the slot already holds an object: recovery territory
	}
	intact := present && slotPresent &&
		srcID.equal(row.ObjectIdentity) && slotID.SameObject(FileIdentity{Dev: row.ObjectIdentity.Dev, Ino: row.SlotIno})
	if !intact {
		return TrashRecord{}, true, refuseUnsettled(rel)
	}
	if err := s.authorize(ctx, opView{principal: req.Principal}, "files.trash", row.RootID, rel); err != nil {
		return TrashRecord{}, true, err
	}
	if err := s.renameToSlot(root, row, rel, row.ObjectIdentity); err != nil {
		return TrashRecord{}, true, err
	}
	rec, err := s.settleActive(ctx, row)
	return rec, true, err
}

func refuseUnsettled(rel string) error {
	return errs.E(CodeTrashUnsettled,
		"trash: an unsettled intent names this path; it is settled along recovery, never stacked over",
		"path", rel)
}

// trashSource probes the trash source of a submission: an anchored regular
// file OR directory tree under the pinned root (naslo-7wqby: the
// quarantinable set matches the deletable set — files AND directory trees,
// the whole tree riding one same-FS rename; naslo-dq6: symlinks and other
// non-regular objects are refused at the anchor, never followed outside the
// storage; the dev revalidation binds the object to the root's device).
func (s *Service) trashSource(root *Root, rel string) (FileIdentity, bool, error) {
	ps, err := root.probe(rel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	switch ps.Mode & unix.S_IFMT {
	case unix.S_IFREG, unix.S_IFDIR:
		return ps.ID, true, nil
	default:
		return FileIdentity{}, false, errs.E(errs.CodeUnsupported,
			"trash: the source is not a regular file or directory (symlinks and non-regular objects are not quarantined)",
			"reason", "NON_REGULAR")
	}
}

// rootLstat is the anchored type-agnostic probe under the pinned root.
func rootLstat(root *Root, rel string) (FileIdentity, bool, error) {
	ps, err := root.probe(rel)
	if err != nil {
		return FileIdentity{}, false, err
	}
	if !ps.Present {
		return FileIdentity{}, false, nil
	}
	return ps.ID, true, nil
}

// trashSlotRel / trashEntryRel build the view-root-relative paths of the
// quarantine slot directory and its object name (the slot layout is
// record-specified: SlotName + ObjectName).
func trashSlotRel(slotName string) string { return trashNamespace + "/" + slotName }

func trashEntryRel(slotName, objectName string) string {
	return trashSlotRel(slotName) + "/" + objectName
}

// removeSlotDir removes an empty slot directory (the intent's exclusive
// slot) under the pinned trash root, best-effort (abandon paths).
func (s *Service) removeSlotDir(root *Root, slotName string) {
	_ = s.removeSlotDirChecked(root, slotName)
}

// removeSlotDirChecked removes an empty slot directory under the pinned
// trash root and fsyncs the trash root (the restore leg needs the durable
// removal — 可见不冒充 durable).
func (s *Service) removeSlotDirChecked(root *Root, slotName string) error {
	dir, err := root.walkWrite([]string{trashNamespace})
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := unix.Unlinkat(dir.fd, slotName, unix.AT_REMOVEDIR); err != nil {
		return fmt.Errorf("trash: remove slot dir: %w", err)
	}
	return root.fsyncDirRel(trashNamespace)
}

// renameToSlot moves the quarantined object into the slot with the move
// handshake (token = intent uid: recovery re-derives the temp name from
// the row). A pre-effect failure is authoritative: the intent settles
// ABANDONED (什么都没动) and the exclusive slot is removed — an externally
// vanished source settles with the SOURCE_MISSING evidence code and answers
// a typed SOURCE_MISSING refusal (naslo-ibvs: never a false ACTIVE over an
// empty slot). A post-claim failure (the object left the source name and
// could not be restored) is the crash-window shape: the intent stays
// PREPARED for recovery.
func (s *Service) renameToSlot(root *Root, rec TrashRecord, srcRel string, anchor FileIdentity) error {
	if s.cfg.Hooks.BeforeTrashRename != nil {
		if err := s.cfg.Hooks.BeforeTrashRename(rec.UID); err != nil {
			if aerr := s.abandonIntent(context.Background(), rec, CodeIOError, err); aerr != nil {
				return aerr
			}
			return abandonedRefusal(rec, err)
		}
	}
	_, partial, err := root.moveAnchoredFor(srcRel, trashEntryRel(rec.SlotName, rec.ObjectName), rec.UID, anchor)
	if err != nil {
		if partial {
			// The object is under the intent's token name (claim leg done):
			// moved, receipt not settled — the MF-009 crash window.
			return err
		}
		if errors.Is(err, errSourceMissing) {
			// The anchored source vanished between the anchor and the claim
			// rename (external delete): the authoritative "nothing moved"
			// (naslo-ibvs) — ABANDONED with the slot cleared, surfaced as a
			// typed refusal, never an ACTIVE over an empty slot.
			if aerr := s.abandonIntent(context.Background(), rec, CodeSourceMissing, err); aerr != nil {
				return aerr
			}
			return errs.E(CodeSourceMissing,
				"trash: the source vanished before the quarantine rename; nothing moved and the intent settled ABANDONED",
				"uid", rec.UID, "path", srcRel)
		}
		if aerr := s.abandonIntent(context.Background(), rec, CodeIOError, err); aerr != nil {
			return aerr
		}
		return abandonedRefusal(rec, err)
	}
	if s.cfg.Hooks.AfterTrashRename != nil {
		if err := s.cfg.Hooks.AfterTrashRename(rec.UID); err != nil {
			// The crash window: the object IS in the slot, the durable result
			// is not. The intent stays PREPARED; recovery settles it along
			// both ends. The error surfaces to the caller verbatim.
			return err
		}
	}
	return nil
}

// abandonIntent settles the rename-failure arm: PREPARED→ABANDONED (the
// authoritative "nothing moved") with the arm's evidence code, the slot
// removed. It returns the SETTLEMENT error only (nil = the row landed
// ABANDONED); the surfaced refusal is the caller's — the hook/IO arms wrap
// the cause, the source-missing arm answers typed SOURCE_MISSING.
func (s *Service) abandonIntent(ctx context.Context, rec TrashRecord, code string, cause error) error {
	if _, err := s.trash.TrashCAS(ctx, rec.UID, []string{TrashPrepared}, TrashAbandoned, "", code, cause.Error()); err != nil {
		return err
	}
	if root, release, rerr := openStorageRoot(ctx, s.cfg.Roots, rec.RootID); rerr == nil {
		s.removeSlotDir(root, rec.SlotName)
		release()
	}
	return nil
}

// abandonedRefusal is the surfaced wrap of a settled ABANDONED intent (the
// ledger facts drive the answer; the cause rides along verbatim).
func abandonedRefusal(rec TrashRecord, cause error) error {
	return fmt.Errorf("trash: quarantine rename failed (intent %s settled ABANDONED): %w", rec.UID, cause)
}

// settleActive settles PREPARED→ACTIVE after the quarantine rename. The
// durability of both moved directory entries was already proven INSIDE the
// move handshake (writefs.go moveAnchored fsyncs the source and slot parent
// fds — the pinned directory objects — before it returns nil; the
// AfterTrashRename crash seam fires only past that point). The former
// fsyncDirRel re-proofs here resolved the same directories by path walk and
// added no guarantee a rearranged tree could not absorb (naslo-4lr 评估:
// 冗余再证明,已移除) — the CAS records the handshake-proven fact.
func (s *Service) settleActive(ctx context.Context, rec TrashRecord) (TrashRecord, error) {
	if _, err := s.trash.TrashCAS(ctx, rec.UID, []string{TrashPrepared}, TrashActive, "", "", ""); err != nil {
		return TrashRecord{}, err
	}
	return s.rereadTrash(ctx, rec.UID)
}

func (s *Service) rereadTrash(ctx context.Context, uid string) (TrashRecord, error) {
	rec, found, err := s.trash.GetTrash(ctx, uid)
	if err != nil {
		return TrashRecord{}, err
	}
	if !found {
		return TrashRecord{}, errs.E(errs.CodeInternal, "trash: row vanished after CAS: "+uid)
	}
	return rec, nil
}

func (s *Service) trashRetention() time.Duration {
	if s.cfg.TrashRetention != 0 {
		return s.cfg.TrashRetention
	}
	return DefaultTrashRetention
}

// ensureTrashNamespace creates the reserved quarantine segment (0700) under
// the pinned storage root and fsyncs the root so the slot namespace survives
// a crash. Anchored: mkdirat relative to the root pin — the quarantine can
// never be redirected by a planted symlink (naslo-dq6)。
func ensureTrashNamespace(root *Root) error {
	if err := root.mkdirAllWrite([]string{trashNamespace}, 0o700); err != nil {
		return fmt.Errorf("trash: create quarantine root: %w", err)
	}
	return root.fsyncDirRel("")
}

// ---------------------------------------------------------------------------
// Restore.
// ---------------------------------------------------------------------------

// RestoreTrash moves one ACTIVE entry back to its original location. 冲突
// 处理(§6.3「恢复时处理名称冲突」):the destination is occupied → typed
// TARGET_OCCUPIED refusal, the entry stays ACTIVE — a no-replace rename
// never overwrites, and a silent rename-new would move the object without a
// decision. Restore is a single same-FS rename: synchronous, no Operation.
func (s *Service) RestoreTrash(ctx context.Context, principal, uid string) (TrashRecord, error) {
	rec, found, err := s.trash.GetTrash(ctx, uid)
	if err != nil {
		return TrashRecord{}, err
	}
	if !found {
		return TrashRecord{}, errs.E(errs.CodeNotFound, "trash: no such entry: "+uid, "uid", uid)
	}
	if rec.State == TrashPrepared {
		return TrashRecord{}, errs.E(CodeTrashUnsettled,
			"trash: the entry is an unsettled intent, not a restorable entry", "uid", uid)
	}
	if !trashRestorable(rec.State) {
		return TrashRecord{}, errs.E(CodeTrashNotActive,
			"trash: restore refuses any non-ACTIVE state ("+rec.State+")", "uid", uid)
	}
	// restore 按源 Storage 判权(oivm.3):origin 锚 (rec.RootID, OriginRel),
	// 槽与恢复目的地都解析在该根的钉扎下。
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, rec.RootID)
	if err != nil {
		return rec, err
	}
	defer release()
	if err := s.authorize(ctx, opView{principal: principal}, "files.restore", rec.RootID, rec.OriginRel); err != nil {
		return rec, err
	}
	if _, present, err := rootLstat(root, rec.OriginRel); err != nil {
		return rec, err
	} else if present {
		return rec, errs.E(CodeTargetOccupied,
			"trash: the original location is occupied; restore never overwrites (处理名称冲突)",
			"uid", uid, "path", rec.OriginRel)
	}
	// no-replace restore via the move handshake (token marks the restore
	// leg): the occupation check and the atomic NOREPLACE rename together
	// refuse a name that races in between (2026-10-05 审查裁决), and the
	// claim→prove→name handshake binds the restored object to the pinned
	// identity (naslo-dq6: no path-string rename, no swap window).
	_, partial, err := root.moveAnchoredFor(trashEntryRel(rec.SlotName, rec.ObjectName), rec.OriginRel, rec.UID+"-r", rec.ObjectIdentity)
	if err != nil {
		if partial {
			return TrashRecord{}, errs.E(CodeCommitUncertain,
				"trash: the restore moved the quarantined object to its handshake temp name and the destination naming failed: the object is preserved under the token name; re-observation required",
				"uid", uid, "path", rec.OriginRel)
		}
		if errors.Is(err, errTargetOccupied) {
			return rec, errs.E(CodeTargetOccupied,
				"trash: the original location became occupied during the restore; restore never overwrites",
				"uid", uid, "path", rec.OriginRel)
		}
		if errors.Is(err, errSourceMissing) {
			// The slot object is gone: not this call's move. The entry stays
			// ACTIVE; recovery re-judges it along both ends. (The move
			// handshake reports the first-leg ENOENT as errSourceMissing —
			// naslo-ibvs; the pre-fix fs.ErrNotExist branch was unreachable.)
			return rec, errs.E(CodeTrashNotActive,
				"trash: the quarantined object is missing; re-observation required", "uid", uid)
		}
		return rec, fmt.Errorf("trash: restore rename: %w", err)
	}
	// The handshake fsynced both parent directories (可见不冒充 durable).
	if err := s.removeSlotDirChecked(root, rec.SlotName); err != nil {
		return TrashRecord{}, err
	}
	won, err := s.trash.TrashCAS(ctx, uid, []string{TrashActive}, TrashRestored, "", "", "")
	if err != nil {
		return TrashRecord{}, err
	}
	if !won {
		return s.rereadTrash(ctx, uid)
	}
	return s.rereadTrash(ctx, uid)
}

// ---------------------------------------------------------------------------
// Expiry: candidates only (裁决 3).
// ---------------------------------------------------------------------------

// ExpiryCandidate is one retention-expired ACTIVE entry reported for a
// confirmed purge. Expiry never deletes.
type ExpiryCandidate struct {
	UID            string `json:"uid"`
	FolderUID      string `json:"folderUid"`
	RootID         string `json:"rootId"`
	OriginRel      string `json:"originRel"`
	DeletedAt      string `json:"deletedAt"`
	RetentionUntil string `json:"retentionUntil"`
}

// ActiveTrashEntries reports every ACTIVE entry, unfiltered — the client
// trash view's listing face (naslo-5ms8: a recycle bin a user cannot see
// is not a recycle bin; the ledger read already existed via
// ListTrashByState, this only EXPORTS it). Per-subject authorization
// stays an assembly duty (naslo-jalr 同款), exactly like ExpiryCandidates.
func (s *Service) ActiveTrashEntries(ctx context.Context) ([]TrashRecord, error) {
	return s.trash.ListTrashByState(ctx, TrashActive)
}

// ExpiryCandidates reports every ACTIVE entry whose retention elapsed. A
// pure read: 到期只形成候选,不自动删(§6.3),删除范围只由确认的清空
// Operation 授权.
func (s *Service) ExpiryCandidates(ctx context.Context) ([]ExpiryCandidate, error) {
	rows, err := s.trash.ListTrashByState(ctx, TrashActive)
	if err != nil {
		return nil, err
	}
	now := jsonx.FormatTime(time.Now().UTC())
	var out []ExpiryCandidate
	for _, r := range rows {
		if trashCandidate(r, now) {
			out = append(out, ExpiryCandidate{
				UID: r.UID, FolderUID: r.FolderUID, RootID: r.RootID, OriginRel: r.OriginRel,
				DeletedAt: r.DeletedAt, RetentionUntil: r.RetentionUntil,
			})
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Boot recovery: reconcile every PREPARED/ACTIVE row along BOTH ends
// (MF-009), report quarantine orphans. 未核清的隔离物只报告保留,绝不清理.
// ---------------------------------------------------------------------------

// TrashRecoveryReport is the boot reconciliation classification.
type TrashRecoveryReport struct {
	// Settled: PREPARED intents whose move is proven (slot object inode ==
	// pinned ino, source end free or rebuilt) → ACTIVE.
	Settled []string
	// RestoredEquiv: ACTIVE entries whose restore provably completed (slot
	// object gone, source carries the pinned anchor) → RESTORED (补记).
	RestoredEquiv []string
	// Intact: kept PREPARED — provably never executed; source preserved;
	// left for adoption on re-submission.
	Intact []string
	// Uncertain: kept unsettled — identity unprovable; content preserved,
	// never cleaned, never judged.
	Uncertain []string
	// Orphans: quarantine slots with no ledger row — kept and reported,
	// never deleted, never adopted.
	Orphans []string
}

// RecoverTrash is the trash-side boot reconciliation. It runs outside any
// transaction: every arm stats the real ends before CASing the ledger.
func (s *Service) RecoverTrash(ctx context.Context) (TrashRecoveryReport, error) {
	rep := TrashRecoveryReport{}

	// 根解析失败的空间诚实跳过(oivm.3):row 沿 origin 锚 (root_id) 解析
	// 钉扎根;无绑定/不可寻址的 Storage 上,两端世界无法观察——标注保留,
	// 绝不判 DONE、绝不清理。
	openRowRoot := func(rec TrashRecord) (*Root, func(), error) {
		return openStorageRoot(ctx, s.cfg.Roots, rec.RootID)
	}

	prepared, err := s.trash.ListTrashByState(ctx, TrashPrepared)
	if err != nil {
		return rep, err
	}
	for _, rec := range prepared {
		root, release, err := openRowRoot(rec)
		if err != nil {
			if _, aerr := s.trash.AnnotateTrash(ctx, rec.UID, CodeCommitUncertain,
				"the origin storage is not addressable; both ends are unobservable and the intent stays unsettled"); aerr != nil {
				return rep, aerr
			}
			rep.Uncertain = append(rep.Uncertain, rec.UID)
			continue
		}
		entryID, entryPresent, err := rootLstat(root, trashEntryRel(rec.SlotName, rec.ObjectName))
		if err != nil {
			release()
			return rep, err
		}
		srcID, srcPresent, err := s.trashSource(root, rec.OriginRel)
		if err != nil {
			release()
			return rep, err
		}
		// The move-handshake crash arm (naslo-dq6): the source name is
		// gone, the slot is empty, and this intent's token temp name in
		// the source's parent carries the pinned identity — the object is
		// in flight between the claim and the destination naming. The
		// attribution is exact (uid-derived token + identity), so the
		// second leg can be completed.
		if !entryPresent && !srcPresent {
			id, resumed, err := root.moveResume(rec.OriginRel, trashEntryRel(rec.SlotName, rec.ObjectName), rec.UID, rec.ObjectIdentity)
			if err != nil {
				release()
				return rep, err
			}
			if resumed {
				_ = id
				if err := root.fsyncDirRel(trashSlotRel(rec.SlotName)); err != nil {
					release()
					return rep, err
				}
				if err := root.fsyncDirRel(parentRel(rec.OriginRel)); err != nil {
					release()
					return rep, err
				}
				won, err := s.trash.TrashCAS(ctx, rec.UID, []string{TrashPrepared}, TrashActive, "", "", "")
				if err != nil {
					release()
					return rep, err
				}
				if won {
					rep.Settled = append(rep.Settled, rec.UID)
				}
				release()
				continue
			}
		}
		switch {
		case entryPresent && entryID.SameObject(rec.ObjectIdentity):
			// slot 端就是钉扎对象:the move happened. The source end is free
			// or holds a rebuilt name (never re-moved over it) — settle.
			// A same-inode twin at the origin (hardlink) leaves attribution
			// unprovable → 未决.
			if srcPresent && srcID.SameObject(rec.ObjectIdentity) {
				if _, err := s.trash.AnnotateTrash(ctx, rec.UID, CodeCommitUncertain,
					"the pinned object is provable in the slot AND at the origin; the move's attribution is unprovable"); err != nil {
					release()
					return rep, err
				}
				rep.Uncertain = append(rep.Uncertain, rec.UID)
				release()
				continue
			}
			if err := root.fsyncDirRel(trashSlotRel(rec.SlotName)); err != nil {
				release()
				return rep, err
			}
			if err := root.fsyncDirRel(parentRel(rec.OriginRel)); err != nil {
				release()
				return rep, err
			}
			won, err := s.trash.TrashCAS(ctx, rec.UID, []string{TrashPrepared}, TrashActive, "", "", "")
			if err != nil {
				release()
				return rep, err
			}
			if won {
				rep.Settled = append(rep.Settled, rec.UID)
			}
		case !entryPresent && srcPresent && srcID.equal(rec.ObjectIdentity):
			// 源仍在原位且锚一致:the move provably never ran. 未决保留
			//(留给再提交时 adoption 续做),不执行、不清理 slot。
			rep.Intact = append(rep.Intact, rec.UID)
		case !entryPresent && !srcPresent:
			if _, err := s.trash.AnnotateTrash(ctx, rec.UID, CodeCommitUncertain,
				"neither end holds the pinned object; the intent stays unsettled"); err != nil {
				release()
				return rep, err
			}
			rep.Uncertain = append(rep.Uncertain, rec.UID)
		case !entryPresent:
			if _, err := s.trash.AnnotateTrash(ctx, rec.UID, CodeSourceChanged,
				"the object under the original name is not the pinned one; the intent can never execute and stays unsettled"); err != nil {
				release()
				return rep, err
			}
			rep.Intact = append(rep.Intact, rec.UID)
		default:
			// The slot holds SOMEONE's object: content preserved, never
			// cleaned, never judged (旧仓 uncertain 臂).
			if _, err := s.trash.AnnotateTrash(ctx, rec.UID, CodeCommitUncertain,
				"the slot holds a foreign object; the quarantined content is preserved"); err != nil {
				release()
				return rep, err
			}
			rep.Uncertain = append(rep.Uncertain, rec.UID)
		}
		release()
	}

	// ACTIVE rows: the restore crash window (rename happened, receipt did
	// not) is settled from the same dual-end evidence.
	active, err := s.trash.ListTrashByState(ctx, TrashActive)
	if err != nil {
		return rep, err
	}
	for _, rec := range active {
		root, release, err := openRowRoot(rec)
		if err != nil {
			if _, aerr := s.trash.AnnotateTrash(ctx, rec.UID, CodeCommitUncertain,
				"the origin storage is not addressable; both ends are unobservable and the entry is kept"); aerr != nil {
				return rep, aerr
			}
			rep.Uncertain = append(rep.Uncertain, rec.UID)
			continue
		}
		_, entryPresent, err := rootLstat(root, trashEntryRel(rec.SlotName, rec.ObjectName))
		if err != nil {
			release()
			return rep, err
		}
		if entryPresent {
			release()
			continue // healthy quarantined entry
		}
		srcID, srcPresent, err := s.trashSource(root, rec.OriginRel)
		if err != nil {
			release()
			return rep, err
		}
		switch {
		case srcPresent && srcID.equal(rec.ObjectIdentity):
			// 补记: slot empty + source carries the full pinned anchor — the
			// restore provably completed (零文件变更,只记事实).
			won, err := s.trash.TrashCAS(ctx, rec.UID, []string{TrashActive}, TrashRestored, "", "", "")
			if err != nil {
				release()
				return rep, err
			}
			if won {
				rep.RestoredEquiv = append(rep.RestoredEquiv, rec.UID)
			}
		default:
			if _, err := s.trash.AnnotateTrash(ctx, rec.UID, CodeCommitUncertain,
				"the quarantined object is gone and the origin end is unprovable; kept for re-observation"); err != nil {
				release()
				return rep, err
			}
			rep.Uncertain = append(rep.Uncertain, rec.UID)
		}
		release()
	}

	// Quarantine orphans: slots with no ledger row are kept and reported.
	// 逐有绑定 Storage 扫描各自保留段(oivm.3:隔离区 per Storage)。
	known, err := s.trash.ListTrashSlots(ctx)
	if err != nil {
		return rep, err
	}
	roots, err := s.cfg.Roots.RootPaths(ctx)
	if err != nil {
		return rep, err
	}
	for rootID, hostPath := range roots {
		root, err := OpenRoot(hostPath)
		if err != nil {
			if errs.Is(err, errs.CodeNotFound) {
				// 根缺席是被证明的缺席(2026-10-21 VM 取证同 upload/batch
				// 面:已建空间的挂载不在 boot 时打开即 NOT_FOUND):该
				// root 此刻没有可扫的隔离区,跳过(零孤儿);不可读
				// (权限/IO)依旧 typed 上抛。
				continue
			}
			return rep, fmt.Errorf("trash: pin orphan-scan root %s: %w", rootID, err)
		}
		// 替身根不扫隔离区(naslo-m3p0i):绑定路径下已不是账本登记的那个
		// 目录,其保留段不属于本系统——跳过(零孤儿),不触碰替身的任何
		// 东西;锚读失败照旧上抛。
		if verr := verifyRootAnchor(ctx, s.cfg.Roots, rootID, root); verr != nil {
			_ = root.Close()
			if isRootIdentityDrift(verr) {
				continue
			}
			return rep, verr
		}
		// The quarantine listing opens a FRESH directory fd (own file
		// description — naslo-dq6: F_DUPFD-style sharing of the walk chain's
		// stream offset must never make a concurrent scan drop entries).
		dirEntries, err := listTrashRoot(root)
		_ = root.Close()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // a quarantine that was never created scans empty
			}
			return rep, fmt.Errorf("trash: scan quarantine root %s: %w", rootID, err)
		}
		for _, de := range dirEntries {
			if !de.IsDir() || known[de.Name()] {
				continue
			}
			rep.Orphans = append(rep.Orphans, rootID+"/"+de.Name())
		}
	}
	return rep, nil
}

// listTrashRoot reads the quarantine segment through a fresh directory fd.
func listTrashRoot(root *Root) ([]os.DirEntry, error) {
	fd, err := unix.Openat(root.pin.fd, trashNamespace,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil, fs.ErrNotExist // a quarantine that was never created scans empty
		}
		return nil, fmt.Errorf("open quarantine root: %w", err)
	}
	f := os.NewFile(uintptr(fd), trashNamespace)
	defer f.Close()
	return f.ReadDir(-1)
}

// ---------------------------------------------------------------------------
// Purge: the independent confirmed Operation (裁决 4).
// ---------------------------------------------------------------------------

// purgeEntry is one frozen decision-set row. RootID 入 digest:决策集绑定
// origin 锚 (rootID, rel),执行腿沿它重解析钉扎根(oivm.3)。
type purgeEntry struct {
	UID         string `json:"uid"`
	RootID      string `json:"rootId"`
	OriginalRel string `json:"originalRel"`
	ObjectIno   int64  `json:"objectIno"`
}

// purgeParams is the operation's params JSON: the frozen decision set and
// its digest (the framework moves params verbatim; the ledger rows are the
// evidence).
type purgeParams struct {
	Principal string       `json:"principal,omitempty"`
	Digest    string       `json:"digest"`
	Entries   []purgeEntry `json:"entries"`
}

// PurgeResult is the business fact of one purge pass (result_json).
type PurgeResult struct {
	Digest       string      `json:"digest"`
	Total        int         `json:"total"`
	Purged       int         `json:"purged"`
	Skipped      []PurgeSkip `json:"skipped,omitempty"`
	Uncertain    []PurgeSkip `json:"uncertain,omitempty"`
	Remaining    int         `json:"remaining"`
	AuditWarning string      `json:"auditWarning,omitempty"`
}

// PurgeSkip reports one decided-but-not-deleted entry with its typed reason
// (the row stays RETIRING and occupies: 计划外对象绝不删,未决条目绝不冒充
// 已清空).
type PurgeSkip struct {
	UID    string `json:"uid"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// SubmitPurge freezes the current ACTIVE set as the purge's decision set and
// submits the DANGEROUS purge operation (queued until Confirm). An empty
// trash is refused at acceptance (D-13 零步骤守卫: an accepted operation with
// no step to run is a false success).
func (s *Service) SubmitPurge(ctx context.Context, principal, idempotencyKey string) (operation.Operation, error) {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "files: service is not registered on an operation runner")
	}
	if principal == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "trash: principal is required", "field", "principal")
	}
	rows, err := s.trash.ListTrashByState(ctx, TrashActive)
	if err != nil {
		return operation.Operation{}, err
	}
	if len(rows) == 0 {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"trash: the trash holds no active entries to purge (D-13 零步骤守卫)")
	}
	entries := make([]purgeEntry, 0, len(rows))
	for _, r := range rows {
		entries = append(entries, purgeEntry{UID: r.UID, RootID: r.RootID, OriginalRel: r.OriginRel, ObjectIno: r.ObjectIdentity.Ino})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].UID < entries[j].UID })
	digest, err := purgeDigest(entries)
	if err != nil {
		return operation.Operation{}, err
	}
	params, err := jsonx.CanonicalJSON(purgeParams{
		Principal: principal,
		Digest:    digest,
		Entries:   entries,
	})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("trash: encode purge params: %w", err)
	}
	return runner.Submit(ctx, operation.New{
		Kind:           KindTrashPurge,
		Target:         "files/trash/purge",
		Domains:        []string{"files/trash"},
		Params:         params,
		Danger:         operation.DangerDangerous,
		IdempotencyKey: idempotencyKey,
		Subject:        principal,
	})
}

// ConfirmPurge persists the confirmer's authorization fact in the same
// transaction as the operation confirmation CAS. Replayed confirmations do
// not invoke the audit hook and therefore do not duplicate authorization.
func (s *Service) ConfirmPurge(ctx context.Context, actor, id string) (operation.Operation, error) {
	if actor == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "trash: confirmation requires an authenticated actor")
	}
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "files: service is not registered on an operation runner")
	}
	return runner.ConfirmWith(ctx, id, func(ctx context.Context, tx *sql.Tx, op operation.Operation) error {
		if op.Kind != KindTrashPurge || op.Target != "files/trash/purge" || op.Danger != operation.DangerDangerous ||
			op.Confirm != operation.ConfirmConfirmed || op.State.Terminal() {
			return errs.E(errs.CodeSchemaInvalid, "trash: operation is not a confirmable purge")
		}
		var p purgeParams
		if err := json.Unmarshal(op.Params, &p); err != nil || p.Digest == "" || len(p.Entries) == 0 {
			return errs.E(errs.CodeSchemaInvalid, "trash: operation params are not a frozen purge set")
		}
		for i := range p.Entries {
			if p.Entries[i].UID == "" || (i > 0 && p.Entries[i-1].UID >= p.Entries[i].UID) {
				return errs.E(errs.CodeSchemaInvalid, "trash: frozen purge set is not uniquely ordered")
			}
		}
		digest, err := purgeDigest(p.Entries)
		if err != nil || digest != p.Digest {
			return errs.E(errs.CodeSchemaInvalid, "trash: frozen purge set digest does not match its entries")
		}
		auditDigest, err := purgeAuditDigest(p.Entries)
		if err != nil {
			return err
		}
		return s.audit.AppendTrashAuditTx(ctx, tx, TrashAuditEvent{
			Source: auditSourceAPI, ActorID: actor, Action: auditActionTrashPurge,
			Target: op.ID, Result: auditResultOK,
			Details: map[string]string{
				"phase": "authorized", "operation_id": op.ID,
				"set_digest": auditDigest, "set_count": strconv.Itoa(len(p.Entries)),
				"confirmed_by": actor,
			},
		})
	})
}

// purgeDigest binds the decision set: sha256 over the canonical JSON of the
// uid-sorted entries. Any membership or identity change re-derives a
// different digest (the drift gate).
func purgeDigest(entries []purgeEntry) (string, error) {
	b, err := jsonx.CanonicalJSON(entries)
	if err != nil {
		return "", fmt.Errorf("trash: encode decision set: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// handlePurge is the purge Handler (RecoveryResume: an interrupted purge
// re-enters the SAME gate, then continues its decided RETIRING rows).
func (s *Service) handlePurge(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p purgeParams
	if err := json.Unmarshal(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "trash: operation params are not a purge decision set")
	}
	// --- 决策集 digest 门:重导当前集合,任何漂移 = 一个都不删。 ---
	uids := make([]string, 0, len(p.Entries))
	for _, e := range p.Entries {
		uids = append(uids, e.UID)
	}
	rows, err := s.trash.ListTrashByUIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(p.Entries) {
		return nil, s.drift(p, "a decided uid is missing from the ledger")
	}
	byUID := make(map[string]TrashRecord, len(rows))
	current := make([]purgeEntry, 0, len(rows))
	for _, r := range rows {
		switch r.State {
		case TrashActive:
			// ours to decide
		case TrashRetiring, TrashPurged:
			if r.PurgeUID != op.ID {
				return nil, s.drift(p, "a decided row belongs to another purge operation")
			}
		default:
			return nil, s.drift(p, "a decided row settled outside this purge ("+r.State+")")
		}
		byUID[r.UID] = r
		current = append(current, purgeEntry{UID: r.UID, RootID: r.RootID, OriginalRel: r.OriginRel, ObjectIno: r.ObjectIdentity.Ino})
	}
	// No unplanned ACTIVE entry may exist (清空确认后、执行前有新对象进
	// 回收站 → drift 拒).
	actives, err := s.trash.ListTrashByState(ctx, TrashActive)
	if err != nil {
		return nil, err
	}
	for _, a := range actives {
		if _, ok := byUID[a.UID]; !ok {
			return nil, s.drift(p, "the trash gained an unplanned entry after confirmation")
		}
	}
	sort.Slice(current, func(i, j int) bool { return current[i].UID < current[j].UID })
	dg, err := purgeDigest(current)
	if err != nil {
		return nil, err
	}
	if dg != p.Digest {
		return nil, s.drift(p, "the re-derived decision set digest differs from the confirmed one")
	}

	// --- 逐条决定 + 删除(frozen uid order)。 ---
	res := PurgeResult{Digest: p.Digest, Total: len(p.Entries)}
	for _, e := range p.Entries {
		if err := ctx.Err(); err != nil {
			if len(res.Uncertain) > 0 {
				break
			}
			return nil, err
		}
		row := byUID[e.UID]
		if row.State == TrashPurged {
			res.Purged++ // resumed pass: already settled by an earlier flight
			continue
		}
		// 清空逐条按源 Storage 判权(oivm.3):admin 管理门(t80)在传输面,
		// 逐行 files.delete 沿 origin 锚 (root, rel) 判定——根不可寻址的
		// 条目如实拒绝保留,绝不因「admin 曾有全量」而放行。
		if err := s.authorize(ctx, opView{principal: p.Principal}, "files.delete", row.RootID, row.OriginRel); err != nil {
			s.annotatePurge(ctx, e.UID, CodePermissionDenied,
				"the purge delete is not authorized by the current policy", &res)
			continue
		}
		// ACTIVE→RETIRING: the serial point vs restore (restore refuses any
		// non-ACTIVE; an interrupted purge resumes its decided rows). A row
		// already RETIRING under this op IS the resumed decision — it skips
		// the decide CAS and goes straight to the verified deletion.
		if row.State != TrashRetiring {
			won, err := s.trash.TrashCAS(ctx, e.UID, []string{TrashActive}, TrashRetiring, op.ID, "", "")
			if err != nil {
				latest, found, readErr := s.trash.GetTrash(ctx, e.UID)
				if readErr == nil && found && latest.State == TrashRetiring && latest.PurgeUID == op.ID {
					s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
						"the purge decision was committed but its write result was uncertain; the same operation retains the row", &res)
					continue
				}
				if readErr != nil {
					s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
						"the purge decision could not be read back after its write failed: "+readErr.Error(), &res)
					continue
				}
				return nil, err
			}
			if !won {
				latest, found, err := s.trash.GetTrash(ctx, e.UID)
				if err != nil {
					return nil, err
				}
				if found && latest.State == TrashRestored {
					// A restore won the race mid-purge: the scope changed under
					// the confirmed decision — stop deleting, report drift.
					return nil, s.drift(p, "an entry was restored while the purge was running")
				}
				s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
					"the row moved concurrently during the purge decision", &res)
				continue
			}
		}
		if err := s.purgeDelete(ctx, op.ID, row, e, &res); err != nil {
			return nil, err
		}
	}
	remaining, err := s.trash.ListTrashByState(ctx, TrashActive)
	if err != nil {
		return nil, err
	}
	res.Remaining = len(remaining)
	if len(res.Uncertain) > 0 {
		data, err := json.Marshal(res)
		if err != nil {
			return nil, fmt.Errorf("trash: encode interrupted purge result: %w", err)
		}
		// The frozen operation and RETIRING rows remain the durable resume
		// evidence. Do not write a completed audit event for this pass.
		if err := s.interruptUncertainPurge(ctx, op.ID); err != nil {
			return data, err
		}
		return data, nil
	}
	if err := s.appendPurgeCompletionAudit(ctx, op, p, &res); err != nil {
		// Filesystem deletion has already been observed and settled per item.
		// An audit write failure cannot truthfully turn that effect into a
		// failed purge result; expose a stable warning while preserving counts.
		res.AuditWarning = "audit_event_not_committed"
	}
	data, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("trash: encode purge result: %w", err)
	}
	return data, nil
}

func (s *Service) appendPurgeCompletionAudit(ctx context.Context, op operation.Operation, p purgeParams, res *PurgeResult) error {
	skipped, uncertain := 0, 0
	skipped = len(res.Skipped)
	uncertain = len(res.Uncertain)
	auditDigest, err := purgeAuditDigest(p.Entries)
	if err != nil {
		return err
	}
	result := auditResultOK
	details := map[string]string{
		"phase": "completed", "operation_id": op.ID,
		"set_digest": auditDigest, "set_count": strconv.Itoa(len(p.Entries)),
		"purged_count": strconv.Itoa(res.Purged), "skipped_count": strconv.Itoa(skipped),
		"uncertain_count": strconv.Itoa(uncertain),
	}
	if uncertain > 0 {
		result = auditResultUncertain
		details["reason"] = "item_outcome_uncertain"
	} else if skipped > 0 {
		result = auditResultFailed
		details["reason"] = "items_not_purged"
	}
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM audit_events WHERE action = ? AND target = ?
			AND json_extract(details_json, '$.phase') = 'completed'
			AND json_extract(details_json, '$.operation_id') = ?
		)`, auditActionTrashPurge, op.ID, op.ID).Scan(&exists); err != nil {
			return fmt.Errorf("trash: observe purge completion audit: %w", err)
		}
		if exists != 0 {
			return nil
		}
		var confirmer sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT actor_id FROM audit_events
			WHERE action = ? AND target = ?
			AND json_extract(details_json, '$.phase') = 'authorized'
			AND json_extract(details_json, '$.operation_id') = ?
			ORDER BY at DESC LIMIT 1`, auditActionTrashPurge, op.ID, op.ID).Scan(&confirmer); err != nil {
			return fmt.Errorf("trash: observe purge confirmer: %w", err)
		}
		if !confirmer.Valid || confirmer.String == "" {
			return errs.E(errs.CodeInternal, "trash: confirmed purge has no persisted confirmer")
		}
		details["confirmed_by"] = confirmer.String
		return s.audit.AppendTrashAuditTx(ctx, tx, TrashAuditEvent{
			Source: auditSourceScheduler, Action: auditActionTrashPurge,
			Target: op.ID, Result: result, Details: details,
		})
	})
}

// purgeDelete re-verifies the slot object against the pinned inode (逐条名
// +inode 复核) and deletes it with a bounded recursion, then removes the
// exclusive slot and settles RETIRING→PURGED. A foreign or missing object is
// NEVER deleted (清空不删计划外对象): the row stays RETIRING, annotated.
func (s *Service) purgeDelete(ctx context.Context, operationID string, row TrashRecord, e purgeEntry, res *PurgeResult) error {
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, row.RootID)
	if err != nil {
		s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
			"the pinned storage root could not be re-opened while this purge decision remains unsettled", res)
		return nil
	}
	defer release()
	entryID, present, err := rootLstat(root, trashEntryRel(row.SlotName, row.ObjectName))
	if err != nil {
		s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
			"the decided slot could not be observed; its deletion outcome is unresolved", res)
		return nil
	}
	if !present {
		slotPresent, slotEmpty, slotErr := purgeSlotEmpty(root, row)
		if slotErr == nil && slotEmpty {
			if slotPresent {
				if err := s.removePurgeSlot(root, row.SlotName); err != nil {
					s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
						"the pinned object is absent and its slot is empty, but slot cleanup could not be verified: "+err.Error(), res)
					return nil
				}
			}
			// 恢复效应探针(naslo-ii812):槽对象缺席不必然是删除效应——
			// restore 可能在 purge 的 decide CAS 之前入口读到 ACTIVE 行、
			// 完成物理 move + slot 清扫之后,其账本 CAS 才输给 decide CAS
			// (串行点只覆盖「restore 的启动读」,不覆盖其效果窗)。origin
			// 携带行的钉定身份(move 保 inode)= 恢复效应已发生:结算
			// RESTORED(物理事实),绝不记 PURGED——确认式销毁的结算行不
			// 冒充已删除一个在 origin 存活的对象。
			if probeRestoredOrigin(root, row) {
				return s.settleRestoredRow(ctx, e.UID, res)
			}
			return s.settlePurgedRow(ctx, operationID, e.UID, res)
		}
		reason := "the pinned object is absent from its decided slot and the remaining slot contents cannot be verified"
		if slotErr != nil {
			reason += ": " + slotErr.Error()
		}
		s.annotatePurge(ctx, e.UID, CodeCommitUncertain, reason, res)
		return nil
	}
	if !entryID.SameObject(row.ObjectIdentity) {
		s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
			"the slot holds a foreign object; unplanned content is never deleted and the entry is kept", res)
		return nil
	}
	// Anchored, budgeted tree removal (naslo-dq6): every child resolves
	// through the pinned chain; a budget overflow refuses with the scene
	// intact, never a partial sweep reported as complete. The top-level
	// entry re-proves its identity at the pinned parent fd inside the
	// removal (naslo-1rv0n): the earlier rootLstat probe and this effect
	// are separate observations, and a rename-swap in between must not
	// delete a stand-in tree — the attested variant refuses with
	// errForeignObject, scene intact (write_ops/executor 的同款握手)。
	budget := maxTrashPurgeEntries
	removeTree := func(root *Root, rel string, budget *int) error {
		return root.removeTreeAnchoredAttested(rel, budget, row.ObjectIdentity)
	}
	if s.purgeTreeRemover != nil {
		removeTree = s.purgeTreeRemover
	}
	if s.purgePreRemove != nil {
		s.purgePreRemove()
	}
	if err := removeTree(root, trashEntryRel(row.SlotName, row.ObjectName), &budget); err != nil {
		if errors.Is(err, errForeignObject) {
			s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
				"the slot's object changed identity before removal; a stand-in tree is never deleted", res)
			return nil
		}
		s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
			"anchored tree removal failed after it may have unlinked child entries: "+err.Error(), res)
		return nil
	}
	if err := s.removePurgeSlot(root, row.SlotName); err != nil {
		s.annotatePurge(ctx, e.UID, CodeCommitUncertain,
			"the pinned object was removed but slot cleanup/durability could not be verified: "+err.Error(), res)
		return nil
	}
	return s.settlePurgedRow(ctx, operationID, e.UID, res)
}

func purgeSlotEmpty(root *Root, row TrashRecord) (present, empty bool, err error) {
	slotID, present, err := rootLstat(root, trashSlotRel(row.SlotName))
	if err != nil || !present {
		return present, !present, err
	}
	expected := FileIdentity{Dev: row.ObjectIdentity.Dev, Ino: row.SlotIno}
	if !slotID.SameObject(expected) {
		return true, false, nil
	}
	dir, err := root.walkWrite([]string{trashNamespace, row.SlotName})
	if err != nil {
		return true, false, err
	}
	defer dir.Close()
	if !dir.id.SameObject(expected) {
		return true, false, nil
	}
	streamFD, err := unix.Openat(dir.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return true, false, fmt.Errorf("trash: open slot stream: %w", err)
	}
	stream := os.NewFile(uintptr(streamFD), row.SlotName)
	entries, readErr := stream.ReadDir(-1)
	closeErr := stream.Close()
	if readErr != nil {
		return true, false, fmt.Errorf("trash: read slot: %w", readErr)
	}
	if closeErr != nil {
		return true, false, fmt.Errorf("trash: close slot stream: %w", closeErr)
	}
	return true, len(entries) == 0, nil
}

// probeRestoredOrigin 观察 origin 是否携带行的钉定身份——restore 的
// move 是同文件系统 rename,inode 不变;origin 处的同一 (dev,ino) 即是
// 「恢复效应已发生」的可区分证据(槽对象缺席的另一种解释)。观察失败或
// 身份不符按「非恢复」处理,落回既有 PURGED 结算语义(fail-closed 方向
// 是不改变既有行为,不是猜恢复)。
func probeRestoredOrigin(root *Root, row TrashRecord) bool {
	id, present, err := rootLstat(root, row.OriginRel)
	if err != nil || !present {
		return false
	}
	return id.SameObject(row.ObjectIdentity)
}

// settleRestoredRow 把恢复效应结算进账本(RETIRING→RESTORED 的 CAS)并把
// 该行记为 skip——结局已知:对象在 origin 存活,本轮未删,不进 Purged 计
// 数也不进 Uncertain。CAS 失败(restore 的账本腿先行置 RESTORED,或行被
// 其它终结)按读回事实呈报;两种已 RESTORED 的到达都是同一诚实答案。
func (s *Service) settleRestoredRow(ctx context.Context, uid string, res *PurgeResult) error {
	cas := s.trash.TrashCAS
	if s.purgeTrashCAS != nil {
		cas = s.purgeTrashCAS
	}
	won, err := cas(ctx, uid, []string{TrashRetiring}, TrashRestored, "", "", "")
	if err == nil && won {
		s.annotatePurge(ctx, uid, CodeTrashNotActive,
			"the quarantined object was restored to its origin while this purge was in flight; the entry survives at its origin and was not deleted", res)
		return nil
	}
	latest, found, readErr := s.trash.GetTrash(ctx, uid)
	if readErr == nil && found && latest.State == TrashRestored {
		s.annotatePurge(ctx, uid, CodeTrashNotActive,
			"the entry was restored while the purge was settling it; the object survives at its origin", res)
		return nil
	}
	reason := "the origin holds the pinned identity but the row could not be settled RESTORED"
	if err != nil {
		reason += ": " + err.Error()
	}
	if readErr != nil {
		reason += " (ledger observation failed: " + readErr.Error() + ")"
	}
	s.annotatePurge(ctx, uid, CodeCommitUncertain, reason, res)
	return nil
}

func (s *Service) settlePurgedRow(ctx context.Context, operationID, uid string, res *PurgeResult) error {
	cas := s.trash.TrashCAS
	if s.purgeTrashCAS != nil {
		cas = s.purgeTrashCAS
	}
	won, err := cas(ctx, uid, []string{TrashRetiring}, TrashPurged, "", "", "")
	if err != nil || !won {
		latest, found, readErr := s.trash.GetTrash(ctx, uid)
		if readErr == nil && found && latest.State == TrashPurged && latest.PurgeUID == operationID {
			res.Purged++
			return nil
		}
		reason := "the object and slot were removed but the RETIRING row could not be proven PURGED"
		if err != nil {
			reason += ": " + err.Error()
		}
		if readErr != nil {
			reason += " (ledger observation failed: " + readErr.Error() + ")"
		}
		s.annotatePurge(ctx, uid, CodeCommitUncertain, reason, res)
		return nil
	}
	res.Purged++
	return nil
}

func (s *Service) removePurgeSlot(root *Root, slotName string) error {
	if s.purgeSlotRemover != nil {
		return s.purgeSlotRemover(root, slotName)
	}
	return s.removeSlotDirChecked(root, slotName)
}

// annotatePurge records a per-entry verdict on the decided row and reports
// it in the result (a lost annotate is recorded in the skip list too —
// silence is how false success is born).
func (s *Service) annotatePurge(ctx context.Context, uid, code, reason string, res *PurgeResult) {
	if _, err := s.trash.AnnotateTrash(ctx, uid, code, reason); err != nil {
		reason = reason + " (annotate failed: " + err.Error() + ")"
	}
	item := PurgeSkip{UID: uid, Code: code, Reason: reason}
	if code == CodeCommitUncertain {
		res.Uncertain = append(res.Uncertain, item)
		return
	}
	res.Skipped = append(res.Skipped, item)
}

func (s *Service) interruptUncertainPurge(ctx context.Context, operationID string) error {
	gdb := s.sqliteDB()
	if gdb == nil {
		return errs.E(errs.CodeOperationUncertain,
			"trash: purge has unresolved item effects and cannot persist an interrupted operation without the control database")
	}
	dctx := context.WithoutCancel(ctx)
	_, _, err := operation.NewStore(gdb).InterruptFrom(dctx, operationID, operation.StateRunning,
		"trash: purge has unresolved item effects; rows remain bound to this operation for observation and safe requeue")
	if err != nil {
		return fmt.Errorf("trash: interrupt unresolved purge: %w", err)
	}
	return nil
}

// drift is the typed drift refusal: NOTHING has been decided or deleted.
func (s *Service) drift(p purgeParams, reason string) error {
	return errs.E(CodeTrashDrift,
		"trash: the purge decision set drifted after confirmation ("+reason+"); nothing was deleted — re-observe and re-confirm",
		"digest", p.Digest)
}

// (bounded recursive deletion lives in writefs.go: removeTreeAnchored —
// anchored end to end, budgeted, scene-intact refusal on overflow.)

// ---------------------------------------------------------------------------
// Batch trash verb: the Operation-ledger bulk quarantine (35lga 裁决票 B).
// ---------------------------------------------------------------------------

// KindTrashBatch is the batch trash verb's operation kind. It is NOT a batch
// kind (validKind stays closed — the file_op_items machinery is the
// copy/move/delete batch face); it registers on the operation runner
// alongside the purge kind, and the TRASH LEDGER is its per-item evidence
// column: every accepted item's quarantine lands its own file_trash_items
// row (PREPARED→ACTIVE/ABANDONED), the operation params carry the frozen
// plan (paths + acceptance anchors), and the handler's verdicts carry the
// per-item terminal states. Recovery policy RecoveryResume: the handler
// re-adjudicates every item along the trash-row evidence — never a second
// quarantine of a proven one.
const KindTrashBatch = "files.trash.batch"

// TrashBatchRequest is one bulk quarantine submission: a caller-chosen,
// caller-authorized path set under one storage root, quarantined through
// one trash-enabled shared folder's policy.
type TrashBatchRequest struct {
	Principal string
	FolderUID string
	RootID    string
	// Paths 是逐项的根内相对路径;受理时归一、查重、拒嵌套,并逐项锚定
	// 身份冻结进操作 params(frozen plan:恢复沿它重证,替身绝不隔离)。
	Paths          []string
	IdempotencyKey string
}

// trashBatchAnchor is the acceptance-time identity of one item's source,
// frozen into the operation params (wire shape stable across restarts).
type trashBatchAnchor struct {
	Dev     int64 `json:"dev"`
	Ino     int64 `json:"ino"`
	MtimeNs int64 `json:"mtimeNs"`
	Size    int64 `json:"size"`
}

func (a trashBatchAnchor) identity() FileIdentity {
	return FileIdentity{Dev: a.Dev, Ino: a.Ino, MtimeNs: a.MtimeNs, Size: a.Size}
}

func fileAnchor(id FileIdentity) trashBatchAnchor {
	return trashBatchAnchor{Dev: id.Dev, Ino: id.Ino, MtimeNs: id.MtimeNs, Size: id.Size}
}

// trashBatchItem is one frozen plan entry.
type trashBatchItem struct {
	Path   string           `json:"path"`
	Anchor trashBatchAnchor `json:"anchor"`
}

// trashBatchParams is the operation's params JSON: the frozen plan the
// framework moves verbatim (the trash rows are the evidence).
type trashBatchParams struct {
	Principal string           `json:"principal"`
	FolderUID string           `json:"folderUid"`
	RootID    string           `json:"rootId"`
	Items     []trashBatchItem `json:"items"`
}

// TrashBatchVerdict projects one non-DONE item with its typed reason (the
// lists are bounded like the batch-delete projection; counts never are).
type TrashBatchVerdict struct {
	Path   string `json:"path"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// TrashBatchResult is the business fact of one batch pass (result_json).
// Bucket discipline is the batch-delete projection's (naslo-lg7w): the
// buckets are exclusive — Done+Failed+Unresolved == Total. An
// authorization-refused item belongs to the Unresolved bucket ALONE (an
// authorization fact is not a resume candidate the runner may retry).
type TrashBatchResult struct {
	Total                    int                 `json:"total"`
	Done                     int                 `json:"done"`
	Failed                   int                 `json:"failed"`
	Unresolved               int                 `json:"unresolved"`
	FailedItems              []TrashBatchVerdict `json:"failedItems,omitempty"`
	FailedItemsTruncated     bool                `json:"failedItemsTruncated,omitempty"`
	UnresolvedItems          []TrashBatchVerdict `json:"unresolvedItems,omitempty"`
	UnresolvedItemsTruncated bool                `json:"unresolvedItemsTruncated,omitempty"`
	Errors                   []string            `json:"errors,omitempty"`
}

func (res *TrashBatchResult) settleFailed(path, code, reason string) {
	res.Failed++
	res.FailedItems = append(res.FailedItems, TrashBatchVerdict{Path: path, Code: code, Reason: reason})
}

func (res *TrashBatchResult) settleUnresolved(path, code, reason string) {
	res.Unresolved++
	res.UnresolvedItems = append(res.UnresolvedItems, TrashBatchVerdict{Path: path, Code: code, Reason: reason})
}

// truncateTrashBatchVerdicts bounds the detail lists at 100 with a
// truncation flag (the projectResult discipline: 投影截断必须可辨,计数不截断).
func truncateTrashBatchVerdicts(res *TrashBatchResult) {
	const bound = 100
	if len(res.FailedItems) > bound {
		res.FailedItems = res.FailedItems[:bound]
		res.FailedItemsTruncated = true
	}
	if len(res.UnresolvedItems) > bound {
		res.UnresolvedItems = res.UnresolvedItems[:bound]
		res.UnresolvedItemsTruncated = true
	}
}

// RegisterTrashBatchKind registers the batch trash verb on the operation
// runner (the trash.go sibling of RegisterKinds' purge registration). Safe
// to call after RegisterKinds on the SAME runner; a different runner is the
// same wiring error RegisterKinds refuses.
func (s *Service) RegisterTrashBatchKind(r *operation.Runner) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runner != nil && s.runner != r {
		return errs.E(errs.CodeInternal, "files: service is already registered on another runner")
	}
	r.Register(KindTrashBatch, operation.RecoveryResume, s.handleTrashBatch)
	s.runner = r
	return nil
}

// SubmitTrashBatch accepts one bulk quarantine. The acceptance gate mirrors
// SubmitTrash per item, in the same order (授权先行 — c9pm):
//
//	逐项归一+查重+拒嵌套 → 逐项 files.trash 判权 → 逐项策略准入 → 逐项
//	锚定身份(缺源 NOT_FOUND;非文件/目录 UNSUPPORTED)→ 冻结 params →
//	runner.Submit(NORMAL:入站是可逆隔离,范围由调用方逐项授权)
//
// D-13 零项守卫: an empty submission is a typed refusal at acceptance —
// an accepted operation with no step to run is a false success.
func (s *Service) SubmitTrashBatch(ctx context.Context, req TrashBatchRequest) (operation.Operation, error) {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "files: service is not registered on an operation runner")
	}
	if req.Principal == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "trash: principal is required", "field", "principal")
	}
	if req.FolderUID == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "trash: folder uid is required", "field", "folderUid")
	}
	if req.RootID == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "trash: root id is required", "field", "rootId")
	}
	if len(req.Paths) == 0 {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"trash: a batch quarantine must carry at least one path (D-13 零项守卫)")
	}
	if len(req.Paths) > s.cfg.LedgerBudget {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("trash: batch of %d items exceeds the accepted ledger budget %d", len(req.Paths), s.cfg.LedgerBudget))
	}
	rels := make([]string, 0, len(req.Paths))
	seen := make(map[string]bool, len(req.Paths))
	for i, raw := range req.Paths {
		rel, err := NormalizeRelPath(raw)
		if err != nil {
			return operation.Operation{}, fmt.Errorf("trash: item %d path: %w", i, err)
		}
		if seen[rel] {
			return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "trash: duplicate batch path: "+rel)
		}
		seen[rel] = true
		rels = append(rels, rel)
	}
	// 嵌套选择拒绝:父目录与其子孙同时入批自相矛盾(父项隔离后子项源必
	// 消失)——受理即 typed 拒绝,不落任何行。
	sorted := append([]string(nil), rels...)
	sort.Strings(sorted)
	for i := 1; i < len(sorted); i++ {
		if hasRelPrefix(sorted[i], sorted[i-1]) {
			return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("trash: batch paths nest (%s is inside %s); submit the covering tree alone", sorted[i], sorted[i-1]),
				"path", sorted[i])
		}
	}
	// 授权先行(逐项,先于任何策略状态回答 — naslo-c9pm 同钉)。
	for _, rel := range rels {
		if err := s.authorize(ctx, opView{principal: req.Principal}, "files.trash", req.RootID, rel); err != nil {
			return operation.Operation{}, err
		}
	}
	// 策略准入(逐项):无启用行/锚外路径 fail-closed,一个都不受理。
	for _, rel := range rels {
		if err := s.policyGate(ctx, req.FolderUID, req.RootID, rel); err != nil {
			return operation.Operation{}, err
		}
	}
	// 锚定受理(单根一趟钉扎):every accepted item is evidenced — a source
	// that cannot be anchored is a typed refusal, never a booked row.
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, req.RootID)
	if err != nil {
		return operation.Operation{}, err
	}
	defer release()
	items := make([]trashBatchItem, 0, len(rels))
	for _, rel := range rels {
		id, present, err := s.trashSource(root, rel)
		if err != nil {
			return operation.Operation{}, fmt.Errorf("trash: item %s: %w", rel, err)
		}
		if !present {
			return operation.Operation{}, errs.E(errs.CodeNotFound,
				"trash: batch source does not exist: "+rel, "path", rel)
		}
		items = append(items, trashBatchItem{Path: rel, Anchor: fileAnchor(id)})
	}
	params, err := json.Marshal(trashBatchParams{
		Principal: req.Principal, FolderUID: req.FolderUID, RootID: req.RootID, Items: items,
	})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("trash: encode batch params: %w", err)
	}
	domains := make([]string, 0, len(items))
	for _, it := range items {
		domains = append(domains, "files/path/"+req.RootID+"/"+it.Path)
	}
	return runner.Submit(ctx, operation.New{
		Kind:           KindTrashBatch,
		Target:         "files/trash/batch",
		Domains:        domains,
		Params:         params,
		Danger:         operation.DangerNormal,
		IdempotencyKey: req.IdempotencyKey,
		Subject:        req.Principal,
	})
}

// handleTrashBatch drives one accepted bulk quarantine (RecoveryResume: an
// interrupted batch re-enters the SAME gate and re-adjudicates every item
// along the trash-row evidence). Terminal discipline mirrors the batch-delete
// pass (RedriveBatch): FAILED-only passes settle succeeded with the per-item
// verdicts; UNRESOLVED/PENDING-class items seal the operation interrupted
// (结果不明保留占用,永不自动猜).
func (s *Service) handleTrashBatch(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p trashBatchParams
	if err := json.Unmarshal(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "trash: operation params are not a batch trash plan")
	}
	if p.Principal == "" || p.FolderUID == "" || p.RootID == "" || len(p.Items) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "trash: the batch trash plan is incomplete")
	}
	res := TrashBatchResult{Total: len(p.Items)}
	for i := range p.Items {
		if err := ctx.Err(); err != nil {
			if res.Unresolved > 0 {
				break // unproven item effects: interrupted, never a fabricated terminal
			}
			return nil, err
		}
		s.runTrashBatchItem(ctx, &p, p.Items[i], &res)
	}
	truncateTrashBatchVerdicts(&res)
	if res.Unresolved > 0 {
		data, err := json.Marshal(res)
		if err != nil {
			return nil, fmt.Errorf("trash: encode interrupted batch result: %w", err)
		}
		if err := s.interruptTrashBatch(ctx, op.ID); err != nil {
			return data, err
		}
		return data, nil
	}
	data, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("trash: encode batch result: %w", err)
	}
	return data, nil
}

// interruptTrashBatch seals a pass with unresolved item effects as
// interrupted (the trash sibling of the purge's interrupt arm; the same
// InterruptFrom CAS — first writer wins, a row moved concurrently is left
// alone).
func (s *Service) interruptTrashBatch(ctx context.Context, operationID string) error {
	gdb := s.sqliteDB()
	if gdb == nil {
		return errs.E(errs.CodeOperationUncertain,
			"trash: the batch has unresolved item effects and cannot persist an interrupted operation without the control database")
	}
	dctx := context.WithoutCancel(ctx)
	_, _, err := operation.NewStore(gdb).InterruptFrom(dctx, operationID, operation.StateRunning,
		"trash: the batch quarantine has unresolved item effects; rows remain bound to this operation for re-observation")
	if err != nil {
		return fmt.Errorf("trash: interrupt unresolved batch: %w", err)
	}
	return nil
}

// runTrashBatchItem executes/judges ONE item. Order is the evidence bar:
// first the trash-row adjudication (a matching non-terminal row is the
// durable truth about what already happened — 补记/续做/未决, never a second
// quarantine), then the fresh-execution legs under CURRENT authorization
// (OP-015: 恢复续做按当前授权重验,授权拒绝先于任何存在性回答).
func (s *Service) runTrashBatchItem(ctx context.Context, p *trashBatchParams, it trashBatchItem, res *TrashBatchResult) {
	anchor := it.Anchor.identity()
	rows, err := s.trash.ListTrashByPath(ctx, p.FolderUID, p.RootID, it.Path)
	if err != nil {
		res.settleUnresolved(it.Path, CodeCommitUncertain,
			"the trash evidence for this item could not be read: "+err.Error())
		return
	}
	for _, r := range rows {
		if r.State != TrashPrepared && r.State != TrashActive {
			continue // terminal rows are settled facts, not evidence to re-adjudicate
		}
		if !r.ObjectIdentity.equal(anchor) {
			continue // not this item's object at this path
		}
		s.adjudicateTrashRow(ctx, p, it.Path, r, res)
		return
	}
	if err := s.authorize(ctx, opView{principal: p.Principal}, "files.trash", p.RootID, it.Path); err != nil {
		res.settleUnresolved(it.Path, CodePermissionDenied,
			"the quarantine is not authorized by the current policy; the item is kept for re-observation")
		return
	}
	if err := s.policyGate(ctx, p.FolderUID, p.RootID, it.Path); err != nil {
		res.settleFailed(it.Path, CodeTrashDisabled, err.Error())
		return
	}
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, p.RootID)
	if err != nil {
		res.settleUnresolved(it.Path, CodeCommitUncertain,
			"the origin storage is not addressable; the item is kept for re-observation: "+err.Error())
		return
	}
	defer release()
	srcID, present, err := rootLstat(root, it.Path)
	if err != nil {
		res.settleUnresolved(it.Path, CodeCommitUncertain, "the source could not be observed: "+err.Error())
		return
	}
	if !present {
		res.settleUnresolved(it.Path, CodeCommitUncertain,
			"the source vanished after acceptance with no trash evidence row; the quarantine's attribution is unprovable")
		return
	}
	if !srcID.equal(anchor) {
		res.settleFailed(it.Path, CodeSourceChanged,
			"the object under the name is not the accepted one; a stand-in object is never quarantined")
		return
	}
	rec, err := s.submitTrashAnchored(ctx, root, p.Principal, p.FolderUID, p.RootID, it.Path, srcID)
	if err != nil {
		s.settleTrashBatchItemError(ctx, it.Path, rec, err, res)
		return
	}
	if rec.State != TrashActive {
		res.settleUnresolved(it.Path, CodeCommitUncertain,
			"the quarantine settled "+rec.State+" instead of ACTIVE; kept for re-observation")
		return
	}
	res.Done++
}

// settleTrashBatchItemError folds one quarantine-core failure into the
// item's verdict along the intent row's own state (the MF-009 vocabulary):
// the row ABANDONED is the authoritative "nothing moved" → honest FAILED
// with the typed cause; the row still PREPARED is the crash window (the
// object in flight or in its slot) → 未决; no row (the intent never landed)
// → the cause decides, defaulting to the item's typed IO failure.
func (s *Service) settleTrashBatchItemError(ctx context.Context, path string, rec TrashRecord, err error, res *TrashBatchResult) {
	if rec.UID != "" && rec.State == TrashPrepared {
		res.settleUnresolved(path, CodeCommitUncertain,
			"the object is in flight between the quarantine rename and its durable receipt; re-observation required: "+err.Error())
		return
	}
	switch {
	case errs.Is(err, CodeSourceMissing):
		res.settleFailed(path, CodeSourceMissing, err.Error())
	case errs.Is(err, CodeMountBoundary):
		res.settleFailed(path, CodeMountBoundary, err.Error())
	default:
		res.settleFailed(path, CodeIOError, err.Error())
	}
}

// adjudicateTrashRow judges one item along a MATCHING non-terminal trash row
// (identity-anchored): the dual-end evidence bar of RecoverTrash's arms,
// scoped to one item and settling the ITEM verdict (the row legs mirror
// RecoverTrash exactly — 补记/续做 legs CAS the row the same way, a lost CAS
// is re-read, never overwritten).
func (s *Service) adjudicateTrashRow(ctx context.Context, p *trashBatchParams, rel string, r TrashRecord, res *TrashBatchResult) {
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, p.RootID)
	if err != nil {
		res.settleUnresolved(rel, CodeCommitUncertain,
			"the origin storage is not addressable; both ends are unobservable: "+err.Error())
		return
	}
	defer release()
	entryID, entryPresent, err := rootLstat(root, trashEntryRel(r.SlotName, r.ObjectName))
	if err != nil {
		res.settleUnresolved(rel, CodeCommitUncertain, "the slot could not be observed: "+err.Error())
		return
	}
	srcID, srcPresent, err := rootLstat(root, rel)
	if err != nil {
		res.settleUnresolved(rel, CodeCommitUncertain, "the origin end could not be observed: "+err.Error())
		return
	}
	if r.State == TrashActive {
		switch {
		case entryPresent && entryID.SameObject(r.ObjectIdentity):
			// 补记:对象已在隔离槽(移动已证)——零文件变更,项 DONE。
			res.Done++
		case entryPresent:
			res.settleUnresolved(rel, CodeCommitUncertain,
				"the slot holds a foreign object; the quarantined content is preserved and the attribution is unprovable")
		case srcPresent && srcID.equal(r.ObjectIdentity):
			// 恢复效应已发生(同 FS rename 保 inode):沿 RecoverTrash 同一
			// 补记腿把行结算 RESTORED;项按不可判保留——恢复是显式用户动词,
			// 批动词不与之对抗(清空面的 restore-race 同一裁决)。
			if _, casErr := s.trash.TrashCAS(ctx, r.UID, []string{TrashActive}, TrashRestored, "", "", ""); casErr != nil {
				res.settleUnresolved(rel, CodeCommitUncertain,
					"the restore's completion could not be settled into the ledger: "+casErr.Error())
				return
			}
			res.settleUnresolved(rel, CodeTrashNotActive,
				"the quarantined object was restored to its origin while this batch was in flight; the entry settled RESTORED and the item is kept for re-observation")
		case !srcPresent:
			res.settleUnresolved(rel, CodeCommitUncertain,
				"the quarantined object is gone from the slot and the origin end is empty; kept for re-observation")
		default:
			res.settleUnresolved(rel, CodeCommitUncertain,
				"the slot is empty and the origin holds a different object; the pinned object is unaccounted for")
		}
		return
	}
	// PREPARED intent: the move's execution state is unproven on the row.
	switch {
	case entryPresent && entryID.SameObject(r.ObjectIdentity):
		if srcPresent && srcID.SameObject(r.ObjectIdentity) {
			res.settleUnresolved(rel, CodeCommitUncertain,
				"the pinned object is provable in the slot AND at the origin; the move's attribution is unprovable")
			return
		}
		// 补记:移动已证(slot 端携带钉定身份)。先补双端持久性证明
		// (RecoverTrash 同款),再 CAS ACTIVE——CAS 输给并发结算按读回
		// 事实呈现,项终局一致(DONE)。
		if err := root.fsyncDirRel(trashSlotRel(r.SlotName)); err != nil {
			res.settleUnresolved(rel, CodeCommitUncertain, "the slot's durability proof failed: "+err.Error())
			return
		}
		if err := root.fsyncDirRel(parentRel(rel)); err != nil {
			res.settleUnresolved(rel, CodeCommitUncertain, "the origin parent's durability proof failed: "+err.Error())
			return
		}
		rec, err := s.settleActive(ctx, r)
		if err != nil {
			res.settleUnresolved(rel, CodeCommitUncertain, "the proven move could not be settled ACTIVE: "+err.Error())
			return
		}
		if rec.State != TrashActive {
			res.settleUnresolved(rel, CodeCommitUncertain,
				"the proven move settled "+rec.State+" instead of ACTIVE; kept for re-observation")
			return
		}
		res.Done++
	case !entryPresent && srcPresent && srcID.equal(r.ObjectIdentity):
		// 可证未执行:沿原 intent 续做(同一 uid 同一槽,不铸第二条 intent)。
		if err := s.renameToSlot(root, r, rel, r.ObjectIdentity); err != nil {
			if row, found, rerr := s.trash.GetTrash(ctx, r.UID); rerr == nil && found && row.State == TrashPrepared {
				res.settleUnresolved(rel, CodeCommitUncertain,
					"the adopted quarantine is in flight between the rename and its durable receipt: "+err.Error())
				return
			}
			s.settleTrashBatchItemError(ctx, rel, r, err, res)
			return
		}
		rec, err := s.settleActive(ctx, r)
		if err != nil {
			res.settleUnresolved(rel, CodeCommitUncertain,
				"the quarantine rename landed but its receipt could not be settled: "+err.Error())
			return
		}
		if rec.State != TrashActive {
			res.settleUnresolved(rel, CodeCommitUncertain,
				"the adopted quarantine settled "+rec.State+" instead of ACTIVE; kept for re-observation")
			return
		}
		res.Done++
	case !entryPresent && !srcPresent:
		res.settleUnresolved(rel, CodeCommitUncertain,
			"neither end holds the pinned object; the intent stays unsettled")
	case !entryPresent:
		res.settleFailed(rel, CodeSourceChanged,
			"the object under the original name is not the intent's pinned one; the intent can never execute")
	default:
		res.settleUnresolved(rel, CodeCommitUncertain,
			"the slot holds a foreign object; the quarantined content is preserved and the attribution is unprovable")
	}
}
