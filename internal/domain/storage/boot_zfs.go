package storage

// boot_zfs.go — ZFS 空间的 boot 对账腿(naslo-hrw3)。
//
// 受管 zfs 池的跨重启事实:建池钉死池根 canmount=off/mountpoint=none +
// 受控 cachefile(池永不进系统全局 zpool.cache,重启后内核不自动导入);
// 数据集 canmount=noauto,导入后也不自动挂载。因此「设备在挂载点上」
// 这一事实跨重启成立完全依赖本腿:nasd 启动期域自清点(§9「重启由各
// 领域清点自己的未完成工作」,architecture.md),不建独立 systemd unit
// (编排点裁决,主会话 2026-10-21;票面 notes 同文登记)。
//
// 逐行链序(枚举 storage_zfs_pool_records 的全部行——DDL 状态词只有
// PENDING|MOUNTED,两态皆开放):
//
//	(1) 身份:按记录池名读池 GUID;观测到缺席(Provider 词:typed
//	    OBSERVATION_STALE)→ cachefile 导入(Ops.ImportPool 词形
//	    import -N -o cachefile=<受控> -d <成员节点> <池>,身份绑定:
//	    期望 GUID==记录 GUID,收据 GUID 读回认账,-N fence 复核);
//	    在场 → GUID 必须等于记录(名字同≠身份同,不符 = typed 冲突行
//	    显式呈现,CodeDeviceIdentityMismatch——销毁预检同词)。
//	(2) 挂载观察:挂载表恰有一条 fstype=zfs 条目挂在记录挂载点
//	    (observeZFSMount——SettleZFSDatasetMount 同款观察词)。
//	(3) 恢复(SettleMount 证据缺席分支同形,mountpersist.go):观察
//	    缺席(no-evidence)→ 先尝试恢复动作(Ops.MountDataset,自带
//	    S8 目标探针 + mounted=yes 写后读回)→ 再观察结算;恢复失败 =
//	    行保持原态 + typed 拒绝记录,绝不盲 CAS。MOUNTED 行漂移同款:
//	    恢复成功行保持 MOUNTED(世界还原),无降级词(v070 DDL state
//	    CHECK 只有 PENDING|MOUNTED;fstab 链对 APPLIED 行同样没有
//	    降级动词——裁决记录见票面 notes)。
//	(4) 台账对账:观察认账 + 行 PENDING → CAS PENDING→MOUNTED
//	    (casZFSRecordToMounted,SettleZFSDatasetMount 同款结算词);
//	    行 MOUNTED → 不写台账(无事发生/世界还原,行如实)。
//
// 成员白名单:Ops.ImportPool 的 -d 白名单恒必填(never -a);v070 台账
// 无成员列,白名单取观察世界——新鲜扫描的 zfs_member 分区行(标签坐在
// 成员盘 -part1 上,devicecandidate.go 同一事实面)反解为稳定 by-id
// 引用,经 ZFSImportAllowlist 端口注入。白名单不按池归属过滤:扫描侧
// zfs_member 行的 UUID 与十进制池 GUID 的词形等价无逐字实机样本
// (destroy_zfs.go 文件头同一取证),池身份只由导入收据 GUID==台账
// GUID 钉死(身份绑定导入)。世界无 zfs_member 证据 = 池缺席的 typed
// 观察(盘不在/池被外域销毁),行不盲改。
//
// 实机词形(zpool import 经 cachefile 的跨重启行为、重启后 mountinfo
// fstype=zfs 词)归 VM 轮 naslo-pt2s 首钉;本腿消费在册 Ops.ImportPool
// 词形,方向 fail-closed。

import (
	"context"
	"fmt"
	"log"

	"naslo/internal/errs"
)

// ReasonZFSBootPoolAbsent 是 boot 对账腿的 typed reason token(Details
// ["reason"]):观察世界携带零 zfs_member 签名——受管池的设备不在
// (盘拔走/池被外域销毁)。这是池缺席的 typed 观察,不是错误归因:
// 台账行保持原态,等世界变化后下次 boot/显式动词再对账。
const ReasonZFSBootPoolAbsent = "ZFS_BOOT_POOL_ABSENT"

// ReasonZFSBootExportedPoolPresent 是 EXPORTED 行的在场冲突 reason token
// (naslo-rir3 裁决 4):行说池已暂时下线,内核却观测到同名池在场
// (被外部导入,或名字背后换了身份)——『暂时下线』与世界矛盾,typed
// 冲突显式呈现,绝不自动接管。
const ReasonZFSBootExportedPoolPresent = "ZFS_BOOT_EXPORTED_POOL_PRESENT"

// ZFSBootOps 是 boot 对账腿消费的 Provider 动词面(窄端口;装配注入
// providers/zfs 适配,测试注入替身)。两个动词都必须三态诚实。
type ZFSBootOps interface {
	// ReadPoolGUID 按池名读池身份;池缺席 = typed OBSERVATION_STALE
	// (观测到缺席),transport 错误原样上抛(证明不了任何事)。
	ReadPoolGUID(ctx context.Context, name string) (string, error)
	// ImportPool 身份绑定导入:期望 GUID + 成员白名单(稳定 by-id 引用)
	// + 受控 cachefile(装配常量);收据 GUID 必须等于期望(名同≠身份同),
	// 导入 fence(-N 后零数据集挂载)复核在 Provider 面。
	ImportPool(ctx context.Context, name, expectedGUID string, members []string) (string, error)
}

// ZFSImportAllowlist 是导入成员白名单的来源端口(装配注入观察世界适配:
// 新鲜扫描的 zfs_member 分区行 → 稳定引用;测试注入替身)。读取失败 =
// 观察通道失灵,typed 上抛(白名单证明不了「没有」,fail-closed)。
type ZFSImportAllowlist interface {
	ImportMemberRefs(ctx context.Context) ([]string, error)
}

// boot 对账逐行结局词汇(封闭;报告消费方按词投影,不解读错误以外的事实)。
const (
	// ZFSBootRowSettled:PENDING 行经观察认账 CAS 到 MOUNTED(含恢复后
	// 结算)。
	ZFSBootRowSettled = "SETTLED"
	// ZFSBootRowRestored:MOUNTED 行漂移经恢复动作还原(世界还原,台账
	// 行本就 MOUNTED,零写)。
	ZFSBootRowRestored = "RESTORED"
	// ZFSBootRowIntact:MOUNTED 行观察认账,无事发生(零效应零写)。
	ZFSBootRowIntact = "INTACT"
	// ZFSBootRowRefused:typed 拒绝(池缺席/导入失败/挂载失败/观察拒绝/
	// CAS 冲突),行保持原态;Err 携带 typed 拒绝逐字。
	ZFSBootRowRefused = "REFUSED"
	// ZFSBootRowConflict:名字背后的池 GUID 与台账不符(名字同≠身份同),
	// 显式冲突行;行保持原态,人工/显式动词处置。
	ZFSBootRowConflict = "CONFLICT"
	// ZFSBootRowExportedKept:EXPORTED 行池缺席(暂时下线的正常世界,
	// naslo-rir3 裁决 4)——零效应零写,行保持 EXPORTED 等显式
	// ImportExportedPool。
	ZFSBootRowExportedKept = "EXPORTED_KEPT"
)

// ZFSBootRowReport 是一条记录的对账结局(拒绝逐字携带,显式呈现)。
type ZFSBootRowReport struct {
	Record  ZFSRecord
	Outcome string
	// Err 是 typed 拒绝原文(SETTLED/RESTORED/INTACT 为 nil)。
	Err error
}

// ZFSBootReport 是一次 boot 对账的完整事实(逐行;消费方按词留痕)。
type ZFSBootReport struct {
	Rows []ZFSBootRowReport
}

// Facts 数结局事实总数(0 = 无事发生的安静 boot)。
func (r ZFSBootReport) Facts() int { return len(r.Rows) }

// Count 数某结局词的行数。
func (r ZFSBootReport) Count(outcome string) int {
	n := 0
	for _, row := range r.Rows {
		if row.Outcome == outcome {
			n++
		}
	}
	return n
}

// ZFSBootReconciler 编排 zfs 台账的 boot 对账。端口构造期 fail-closed
// (纪律 7);台账读取失败 = 通道失灵,整体 typed 上抛(不当作空台账)。
type ZFSBootReconciler struct {
	db        ControlDB
	pools     ZFSBootOps
	allowlist ZFSImportAllowlist
	mount     MountApplyOptions
}

// NewZFSBootReconciler 装配 boot 对账器;端口缺席是部署错误,typed 拒绝。
// mount 必须过 MountApplyOptions.validate 且携带 ZFSDatasetMount 缝
// (恢复腿的挂载动词没有可退化形态,SettleZFSDatasetMount 同词)。
func NewZFSBootReconciler(db ControlDB, pools ZFSBootOps, allowlist ZFSImportAllowlist,
	mount MountApplyOptions) (*ZFSBootReconciler, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: zfs boot reconciler requires the control db")
	}
	if pools == nil {
		return nil, errs.E(errs.CodeInternal, "storage: zfs boot reconciler requires the pool ops (identity read + import)")
	}
	if allowlist == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: zfs boot reconciler requires the import allowlist source; the import verb never runs without a device allowlist")
	}
	if err := mount.validate(); err != nil {
		return nil, err
	}
	if mount.ZFSDatasetMount == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: zfs boot reconciler requires the dataset mount effect port; the canmount=noauto recovery has no fallback")
	}
	return &ZFSBootReconciler{db: db, pools: pools, allowlist: allowlist, mount: mount}, nil
}

// Reconcile 枚举全部 zfs 记录行逐行对账。逐行拒绝不阻断其余行(每行是
// 独立空间的事实);观察通道类失败立即停轮(naslo-mbln7:身份读/导入/
// 挂载效应经 agg 通道、观察经宿主腿,通道失灵是本轮的环境事实——其余行
// 只会撞同一通道,每行再耗一个预算;行原态保持,下次 boot 再对账);
// 台账读取失败整体上抛(诚实拒绝,不冒充空报告)。
func (r *ZFSBootReconciler) Reconcile(ctx context.Context) (ZFSBootReport, error) {
	records, err := ListZFSRecords(ctx, r.db)
	if err != nil {
		return ZFSBootReport{}, err
	}
	report := ZFSBootReport{Rows: make([]ZFSBootRowReport, 0, len(records))}
	for _, rec := range records {
		row := r.reconcileRow(ctx, rec)
		report.Rows = append(report.Rows, row)
		if isObservationChannelFailure(row.Err) {
			log.Printf("storage: zfs boot reconcile stopped at %s: the observation channel is unavailable (%v); the remaining rows keep their states until the next boot",
				rec.UID, row.Err)
			break
		}
	}
	return report, nil
}

// reconcileRow 跑单行的 (1)身份→(2)观察→(3)恢复→(4)对账 链;任何
// typed 拒绝 = 行保持原态 + 结局逐字携带(绝不盲 CAS)。EXPORTED 行
// 走独立分叉(naslo-rir3 裁决 4 承重墙):缺席=正常保持,在场=typed
// 冲突——现行缺席→自动导入腿绝不覆盖 EXPORTED 行(『暂时下线』不得在
// 下次 boot 被自动复活)。
func (r *ZFSBootReconciler) reconcileRow(ctx context.Context, rec ZFSRecord) ZFSBootRowReport {
	if rec.State == ZFSMountStateExported {
		return r.reconcileExportedRow(ctx, rec)
	}
	if err := r.ensurePoolIdentity(ctx, rec); err != nil {
		return r.rowOutcome(rec, err)
	}
	// (2) 挂载观察(SettleZFSDatasetMount 同款观察词)。
	observeErr := observeZFSMount(ctx, r.mount, rec)
	switch {
	case observeErr == nil:
		// (4) 观察认账:PENDING 行结算;MOUNTED 行无事发生。
		if rec.State != ZFSMountStatePending {
			return ZFSBootRowReport{Record: rec, Outcome: ZFSBootRowIntact}
		}
		if _, err := casZFSRecordToMounted(ctx, r.db, rec.UID); err != nil {
			return r.rowOutcome(rec, err)
		}
		settled, err := GetZFSRecord(ctx, r.db, rec.UID)
		if err != nil {
			return r.rowOutcome(rec, err)
		}
		return ZFSBootRowReport{Record: settled, Outcome: ZFSBootRowSettled}
	case isMountTargetNoEvidence(observeErr):
		// (3) 恢复:SettleMount 证据缺席分支同形——先挂载效应再重观察
		// (MountDataset 自带 S8 目标探针 + mounted=yes 写后读回);失败 =
		// 行保持原态 + typed 拒绝记录。
		if err := r.mount.ZFSDatasetMount.MountDataset(ctx, rec.Dataset); err != nil {
			// 挂载效应已尝试即宣告世界变更(mountinfo 是设备扫描的两
			// 主源之一;SettleZFSDatasetMount 同规)。
			r.mount.Stale.ForceRefresh()
			return r.rowOutcome(rec, fmt.Errorf("storage: zfs boot reconcile %s: dataset mount: %w", rec.UID, err))
		}
		r.mount.Stale.ForceRefresh()
		// 写后必观察:效应由挂载表读回闭合(exit 0 不是证据)。
		if err := observeZFSMount(ctx, r.mount, rec); err != nil {
			return r.rowOutcome(rec, err)
		}
		if rec.State != ZFSMountStatePending {
			// MOUNTED 行漂移恢复:世界还原,台账行本就 MOUNTED,零写。
			return ZFSBootRowReport{Record: rec, Outcome: ZFSBootRowRestored}
		}
		if _, err := casZFSRecordToMounted(ctx, r.db, rec.UID); err != nil {
			return r.rowOutcome(rec, err)
		}
		settled, err := GetZFSRecord(ctx, r.db, rec.UID)
		if err != nil {
			return r.rowOutcome(rec, err)
		}
		return ZFSBootRowReport{Record: settled, Outcome: ZFSBootRowSettled}
	default:
		// 歧义/不可观察/权限:fail-closed 逐字拒绝(观察缺席之外的
		// 拒绝补不了,SettleMount isMountTargetNoEvidence 分支同判)。
		return r.rowOutcome(rec, observeErr)
	}
}

// ensurePoolIdentity 是 (1) 身份腿:在场 → GUID==台账(不符 = typed 冲突);
// 观测到缺席 → cachefile 导入(身份绑定:期望 GUID=台账 GUID);transport
// 错误/导入失败 = typed 拒绝,行不盲改。
func (r *ZFSBootReconciler) ensurePoolIdentity(ctx context.Context, rec ZFSRecord) error {
	guid, err := r.pools.ReadPoolGUID(ctx, rec.PoolName)
	switch {
	case err == nil:
		if guid != rec.PoolGUID {
			return errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("zfs boot reconcile: pool %q carries GUID %s, not the ledger %s: a name match is never an identity",
					rec.PoolName, guid, rec.PoolGUID),
				"reason", ReasonGateIdentityFieldsChanged, "pool", rec.PoolName,
				"expected", rec.PoolGUID, "observed", guid)
		}
		return nil
	case errs.Is(err, errs.CodeObservationStale):
		// 观测到缺席 → 导入腿。白名单先行:世界零 zfs_member 证据 =
		// 池缺席的 typed 观察(不是导入失败归因),行保持原态。
		members, merr := r.allowlist.ImportMemberRefs(ctx)
		if merr != nil {
			return fmt.Errorf("storage: zfs boot reconcile %s: import allowlist: %w", rec.UID, merr)
		}
		if len(members) == 0 {
			return errs.E(errs.CodeObservationStale,
				fmt.Sprintf("zfs boot reconcile: the observed world carries no zfs member signature; pool %q (guid %s) is absent — the row keeps its state until the world changes",
					rec.PoolName, rec.PoolGUID),
				"reason", ReasonZFSBootPoolAbsent, "pool", rec.PoolName, "guid", rec.PoolGUID)
		}
		imported, ierr := r.pools.ImportPool(ctx, rec.PoolName, rec.PoolGUID, members)
		if ierr != nil {
			return fmt.Errorf("storage: zfs boot reconcile %s: pool import: %w", rec.UID, ierr)
		}
		// 保险带:Provider 面已按期望 GUID 认账,收据不符 = 名字背后换
		// 了世界,typed 冲突显式呈现。
		if imported != rec.PoolGUID {
			return errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("zfs boot reconcile: import of %q reported guid %s, not the ledger %s",
					rec.PoolName, imported, rec.PoolGUID),
				"reason", ReasonGateIdentityFieldsChanged, "pool", rec.PoolName,
				"expected", rec.PoolGUID, "observed", imported)
		}
		return nil
	default:
		// 身份读 transport 错误:证明不了在场也证明不了缺席,fail-closed。
		return fmt.Errorf("storage: zfs boot reconcile %s: pool identity read: %w", rec.UID, err)
	}
}

// rowOutcome 把 typed 错误折成冲突/拒绝结局(词按错误面:身份不符 =
// CONFLICT,其余 = REFUSED;行保持原态)。
func (r *ZFSBootReconciler) rowOutcome(rec ZFSRecord, err error) ZFSBootRowReport {
	outcome := ZFSBootRowRefused
	if errs.Is(err, CodeDeviceIdentityMismatch) {
		outcome = ZFSBootRowConflict
	}
	return ZFSBootRowReport{Record: rec, Outcome: outcome, Err: err}
}

// reconcileExportedRow 是 EXPORTED 行的对账分叉(naslo-rir3 裁决 4):
// 池缺席 = 暂时下线的正常世界(EXPORTED_KEPT,零效应零写);池在场 =
// typed 冲突『被外部导入』呈现(无论身份相符与否——在场本身与『暂时
// 下线』矛盾;身份词随行携带);身份读 transport 错误 = fail-closed
// REFUSED。绝不自动导入、绝不自动挂载。
func (r *ZFSBootReconciler) reconcileExportedRow(ctx context.Context, rec ZFSRecord) ZFSBootRowReport {
	guid, err := r.pools.ReadPoolGUID(ctx, rec.PoolName)
	switch {
	case err == nil:
		return ZFSBootRowReport{Record: rec, Outcome: ZFSBootRowConflict,
			Err: errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("zfs boot reconcile: exported pool %q is present in the kernel (observed guid %s, ledger %s): imported by an outside actor — the row keeps EXPORTED for explicit adjudication",
					rec.PoolName, guid, rec.PoolGUID),
				"reason", ReasonZFSBootExportedPoolPresent, "pool", rec.PoolName,
				"expected", rec.PoolGUID, "observed", guid)}
	case errs.Is(err, errs.CodeObservationStale):
		// 缺席 = 正常:行保持 EXPORTED,零效应。
		return ZFSBootRowReport{Record: rec, Outcome: ZFSBootRowExportedKept}
	default:
		// transport 错误:证明不了在场也证明不了缺席,fail-closed。
		return r.rowOutcome(rec, fmt.Errorf("storage: zfs boot reconcile %s: exported pool identity read: %w", rec.UID, err))
	}
}
