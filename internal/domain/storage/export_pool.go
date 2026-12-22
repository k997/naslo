package storage

// export_pool.go — ZFS export 腿的显式产品动词(naslo-rir3,2026-10-22
// 裁决):export=暂时下线(Managed 归属保持,池从内核导出,成员盘数据
// 原样保留可再导入);ImportExportedPool=显式再导入(按台账 GUID 身份钉
// 导入→EXPORTED→PENDING→挂载观察→MOUNTED,复用既有 SettleZFSDataset-
// Mount 结算词)。与 §4.1 既有两动词互补:release 停止管理不断服务不卸载;
// destroy 销毁数据。删除资源≠删除数据。
//
// 可用性(裁决 2):export 是确证下线事实非观察缺失——收据直接写
// Unavailable(与 IOErrorsObserved 覆盖同向);观察循环对 EXPORTED 行的
// 投影钉 Unavailable(空承载挂载集不得把确证下线折成 Unknown,接线在
// cmd/nasd 折叠入口)。
//
// 占用闸(裁决 5):不发明额外闸。挂载中数据集的 zpool export 被内核拒,
// typed 透传内核拒绝词形(Provider 面 Ops.ExportPool 已在册;实机词形按
// 纪律 9 归 VM 轮竖切钉死)。
//
// boot 对账(裁决 4,承重墙):EXPORTED 行绝不自动导入——缺席=正常保持,
// 在场=typed 冲突『被外部导入』呈现(boot_zfs.go reconcileExportedRow)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ReasonZFSPoolMembersAbsent 是导入动词的 typed reason token(Details
// ["reason"]):观察世界携带零 zfs_member 签名——被导出的池的设备不在,
// 导入不了(boot 对账腿同款观察事实的显式动词侧词)。
const ReasonZFSPoolMembersAbsent = "ZFS_POOL_MEMBERS_ABSENT"

// zfsPoolVerbOpts 是 export/import 动词的可选缝载荷(WithQuotaAudit 同款
// 形状):不带选项 = 无审计(种子/内部维护语义),产品面必带主体。
type zfsPoolVerbOpts struct {
	audit *ManagementAuditActor
}

// ZFSPoolVerbOption 携带经认证的 API 主体进入 export/import 的结算事务。
type ZFSPoolVerbOption func(*zfsPoolVerbOpts)

// WithZFSPoolAudit 声明本次动词在台账结算事务内落一条 §12 审计行
// (naslo-f0sv:export 是断服务动词,import 是拓扑变更,应有账)。
func WithZFSPoolAudit(actorUID string) ZFSPoolVerbOption {
	return func(o *zfsPoolVerbOpts) { o.audit = &ManagementAuditActor{ActorUID: actorUID} }
}

// zfsPoolVerbAuditClosure 构造骑在 CAS 结算事务上的审计发射(onSettle 缝):
// winner 腿(n==1)且带主体时发射 storage.export/storage.import-exported 行,
// details 是 storage.destroy zfs 腿同族键形态(backend/pool/pool_guid)。
func zfsPoolVerbAuditClosure(ctx context.Context, opts zfsPoolVerbOpts, action string, record ZFSRecord) func(*sql.Tx) error {
	if opts.audit == nil {
		return nil
	}
	actor := *opts.audit
	details := map[string]string{
		"backend":   BackendZFS,
		"pool":      record.PoolName,
		"pool_guid": record.PoolGUID,
	}
	return func(tx *sql.Tx) error {
		return appendStorageManagementAuditTx(ctx, tx, actor, action, "OK", record.SpaceID, details)
	}
}

// ZFSExportPoolOps 是 export 动词消费的 Provider 动词面(窄端口;装配
// 注入 providers/zfs 适配,测试注入替身)。动词三态诚实:ReadPoolGUID
// 池缺席 = typed OBSERVATION_STALE;ExportPool 自带串行与 gone 复核
// (导出后身份读必须观测到缺席)。
type ZFSExportPoolOps interface {
	// ReadPoolGUID 按池名读池身份(效应前的身份重验半边)。
	ReadPoolGUID(ctx context.Context, name string) (string, error)
	// ExportPool 受控卸出(内核拒绝词形 typed 透传)。
	ExportPool(ctx context.Context, name string) error
}

// ZFSImportPoolOps 是再导入动词消费的 Provider 动词面(窄端口)。
// ImportPool 身份绑定导入:期望 GUID + 成员白名单 + 受控 cachefile
// (装配常量);收据 GUID 必须等于期望(名同≠身份同),-N fence 复核
// 在 Provider 面(boot 对账腿同一动词)。
type ZFSImportPoolOps interface {
	ImportPool(ctx context.Context, name, expectedGUID string, members []string) (string, error)
}

// ExportSpace 执行 export 链(同步;按空间寻址,前置全拒即零效应):
//
//	(1) 台账前置:空间/zfs 记录/绑定自洽(Managed + provider=zfs +
//	    绑定 FsUUID==记录 PoolGUID,销毁预检同款台账自洽核);
//	    记录 State∈{PENDING,MOUNTED}(EXPORTED 行再 export = typed
//	    lifecycle 冲突);
//	(2) 池身份 GUID 复核:ReadPoolGUID 必须读到台账 GUID(名字同≠身份同;
//	    读失败/观测缺席逐字上抛,fail-closed——世界与台账不符时先观察
//	    后裁决,不猜);
//	(3) 效应 ExportPool(自带 gone 复核;挂载中数据集的内核拒绝 typed
//	    透传,不发明额外闸)。效应落地即退休既有观察(卸出改变挂载世界);
//	(4) 台账 CAS {PENDING,MOUNTED}→EXPORTED(读回复核;并发赢家已落
//	    同一事实时幂等返回);
//	(5) availability 写 Unavailable(确证下线收据,observeFlip 同款有界
//	    CAS 重读)。
//
// Managed 保持:export 不是 release(归属不动、绑定不动、记录行不退役,
// 只换状态词)。
func ExportSpace(ctx context.Context, db ControlDB, pools ZFSExportPoolOps, stale ScanInvalidator, spaceUID string, opts ...ZFSPoolVerbOption) (ZFSRecord, Space, error) {
	var verbOpts zfsPoolVerbOpts
	for _, opt := range opts {
		opt(&verbOpts)
	}
	if pools == nil {
		return ZFSRecord{}, Space{}, errs.E(errs.CodeInternal,
			"storage: zfs export requires the pool ops port; the export verb has no fallback")
	}
	if stale == nil {
		return ZFSRecord{}, Space{}, errs.E(errs.CodeInternal,
			"storage: zfs export requires a scan invalidator; the export effect changes the observed mount world and must retire the scan ledger")
	}
	if strings.TrimSpace(spaceUID) == "" {
		return ZFSRecord{}, Space{}, errs.E(errs.CodeSchemaInvalid,
			"zfs export requires the space identity", "field", "spaceUID")
	}
	// (1) 台账前置:记录 + 空间 + 绑定自洽。
	record, err := getZFSRecordBySpace(ctx, db, spaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return ZFSRecord{}, Space{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no zfs pool record: export owns zfs pool spaces only", spaceUID),
				"uid", spaceUID)
		}
		return ZFSRecord{}, Space{}, err
	}
	switch record.State {
	case ZFSMountStatePending, ZFSMountStateMounted:
	default:
		return ZFSRecord{}, Space{}, zfsLifecycleConflictFor(record, "export", ZFSMountStatePending+"|"+ZFSMountStateMounted)
	}
	space, err := GetSpace(ctx, db, spaceUID)
	if err != nil {
		return ZFSRecord{}, Space{}, err
	}
	if space.Management != ManagementManaged {
		return ZFSRecord{}, Space{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s is %s: exporting a pool keeps the managed ownership; release/destroy own the other verbs", spaceUID, space.Management),
			"uid", spaceUID, "management", space.Management)
	}
	binding, err := GetBinding(ctx, db, spaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return ZFSRecord{}, Space{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no backend binding: nothing to export", spaceUID), "uid", spaceUID)
		}
		return ZFSRecord{}, Space{}, err
	}
	if binding.Provider != BackendZFS {
		return ZFSRecord{}, Space{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("space %s is a %s space: the zfs export chain owns zfs pool spaces only", spaceUID, binding.Provider),
			"uid", spaceUID, "provider", binding.Provider)
	}
	if record.PoolGUID != binding.FsUUID {
		return ZFSRecord{}, Space{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("space %s ledger conflict: binding fs uuid %q != pool record guid %q", spaceUID, binding.FsUUID, record.PoolGUID),
			"uid", spaceUID, "fsUuid", binding.FsUUID, "poolGuid", record.PoolGUID)
	}
	// (2) 池身份 GUID 复核(效应前;fail-closed)。
	guid, err := pools.ReadPoolGUID(ctx, record.PoolName)
	if err != nil {
		return ZFSRecord{}, Space{}, fmt.Errorf("storage: zfs export %s: pool identity read: %w", record.UID, err)
	}
	if guid != record.PoolGUID {
		return ZFSRecord{}, Space{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("pool %q carries GUID %s, not the ledger %s: a name match is never an identity", record.PoolName, guid, record.PoolGUID),
			"reason", ReasonGateIdentityFieldsChanged, "pool", record.PoolName,
			"expected", record.PoolGUID, "observed", guid)
	}
	// (3) 效应:受控卸出(内核拒绝 typed 透传,零台账)。
	if err := pools.ExportPool(ctx, record.PoolName); err != nil {
		// 结果不明(效应已尝试即宣告世界可能变更)→ 退休既有观察;
		// 确定性拒绝(内核 busy 等)零世界变更,不退休。
		if errs.Is(err, errs.CodeOperationUncertain) {
			stale.ForceRefresh()
		}
		return ZFSRecord{}, Space{}, fmt.Errorf("storage: zfs export %s: pool export: %w", record.UID, err)
	}
	stale.ForceRefresh()
	// (4) 台账 CAS →EXPORTED(读回复核;幂等于并发赢家)+ §12 审计行骑
	//     同一结算事务(naslo-f0sv;幂等输家腿不发射——事实行由赢家的事务
	//     携带)。
	exported, err := casZFSRecordState(ctx, db, record.UID, record.State, ZFSMountStateExported, "export", true,
		zfsPoolVerbAuditClosure(ctx, verbOpts, auditActionStorageExport, record))
	if err != nil {
		return ZFSRecord{}, Space{}, err
	}
	// (5) availability:确证下线收据直接写 Unavailable(有界 CAS 重读,
	// observeFlip 同法系:并发写面移动行时按新基线重提交,不盲重试)。
	final, err := observeSpaceUnavailable(ctx, db, spaceUID)
	if err != nil {
		return exported, Space{}, fmt.Errorf("storage: zfs export %s: record is EXPORTED but the availability receipt failed: %w", record.UID, err)
	}
	return exported, final, nil
}

// observeSpaceUnavailable 把空间行可用性写为 Unavailable(CAS 有界三次;
// 调用方持有确证事实——export 收据或 EXPORTED 行的投影钉)。
func observeSpaceUnavailable(ctx context.Context, db ControlDB, uid string) (Space, error) {
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		space, err := GetSpace(ctx, db, uid)
		if err != nil {
			return Space{}, err
		}
		if space.Availability == AvailabilityUnavailable {
			return space, nil
		}
		if err := ObserveSpace(ctx, db, uid, space.ObservedRevision+1, AvailabilityUnavailable, space.EntityVersion); err != nil {
			if !errs.Is(err, errs.CodeVersionConflict) {
				return Space{}, err
			}
			last = err
			continue
		}
		return GetSpace(ctx, db, uid)
	}
	return Space{}, last
}

// ImportExportedPool 执行显式再导入链(同步;按空间寻址):
//
//	(1) 台账前置:记录 State==EXPORTED(其余 = typed lifecycle 冲突);
//	    空间 Managed;
//	(2) 开放挂载点占用预检:EXPORTED 行不占用开放挂载点(v073 部分唯一
//	    索引只覆盖 PENDING/MOUNTED);导出期间挂载点被另一条开放记录
//	    占用 = 效应前 typed ALREADY_EXISTS(先拒绝后效应,不靠索引
//	    事后报错);
//	(3) 成员白名单:观察世界零 zfs_member 证据 = typed 观察
//	    (ZFS_POOL_MEMBERS_ABSENT),零导入效应;
//	(4) 效应 ImportPool(身份绑定:名字+台账 GUID+白名单逐字;收据 GUID
//	    必须等于台账,保险带核);
//	(5) 台账 CAS EXPORTED→PENDING(读回复核);
//	(6) 挂载观察结算:复用既有 SettleZFSDatasetMount(挂载效应+挂载表
//	    认账+CAS MOUNTED)。结算失败 → 行保持 PENDING,显式 settle 重试/
//	    boot 对账恢复(创建链同款恢复语义)。
func ImportExportedPool(ctx context.Context, db ControlDB, pools ZFSImportPoolOps, allowlist ZFSImportAllowlist,
	spaceUID string, opts MountApplyOptions, auditOpts ...ZFSPoolVerbOption) (ZFSRecord, error) {
	var verbOpts zfsPoolVerbOpts
	for _, opt := range auditOpts {
		opt(&verbOpts)
	}
	if pools == nil {
		return ZFSRecord{}, errs.E(errs.CodeInternal,
			"storage: zfs import requires the pool ops port; the import verb has no fallback")
	}
	if allowlist == nil {
		return ZFSRecord{}, errs.E(errs.CodeInternal,
			"storage: zfs import requires the import allowlist source; the import verb never runs without a device allowlist")
	}
	if err := opts.validate(); err != nil {
		return ZFSRecord{}, err
	}
	if opts.ZFSDatasetMount == nil {
		return ZFSRecord{}, errs.E(errs.CodeInternal,
			"storage: zfs import requires the dataset mount effect port; the canmount=noauto settle has no fallback")
	}
	if strings.TrimSpace(spaceUID) == "" {
		return ZFSRecord{}, errs.E(errs.CodeSchemaInvalid,
			"zfs import requires the space identity", "field", "spaceUID")
	}
	// (1) 台账前置。
	record, err := getZFSRecordBySpace(ctx, db, spaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return ZFSRecord{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no zfs pool record: the import verb owns exported zfs pool spaces only", spaceUID),
				"uid", spaceUID)
		}
		return ZFSRecord{}, err
	}
	if record.State != ZFSMountStateExported {
		return ZFSRecord{}, zfsLifecycleConflictFor(record, "import", ZFSMountStateExported)
	}
	space, err := GetSpace(ctx, db, spaceUID)
	if err != nil {
		return ZFSRecord{}, err
	}
	if space.Management != ManagementManaged {
		return ZFSRecord{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s is %s: importing an exported pool requires the managed ownership", spaceUID, space.Management),
			"uid", spaceUID, "management", space.Management)
	}
	// (2) 开放挂载点占用预检(效应前;本行是 EXPORTED 不在开放集内,
	// 任何命中都是外来的占用)。
	var occupiedBy string
	err = db.Read(ctx, func(q sqlite.Querier) error {
		openID, probeErr := opdb.New(sqlite.ReadOnly{Querier: q}).GetOpenZFSRecordByMountPoint(ctx,
			opdb.GetOpenZFSRecordByMountPointParams{
				MountPoint: record.MountPoint, PendingState: ZFSMountStatePending, MountedState: ZFSMountStateMounted,
			})
		if probeErr != nil {
			return probeErr
		}
		occupiedBy = openID
		return nil
	})
	if occupiedBy != "" {
		return ZFSRecord{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("mount point %s is held by open zfs record %s while %s is exported; adjudicate the occupant first",
				record.MountPoint, occupiedBy, record.UID),
			"record", occupiedBy, "mountPoint", record.MountPoint,
			"hint", "settle or remove the open record, or export the occupying pool")
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ZFSRecord{}, fmt.Errorf("storage: zfs import %s: probe open mount point: %w", record.UID, err)
	}
	// (3) 成员白名单(白名单读取失败 = 观察通道失灵,fail-closed)。
	members, err := allowlist.ImportMemberRefs(ctx)
	if err != nil {
		return ZFSRecord{}, fmt.Errorf("storage: zfs import %s: import allowlist: %w", record.UID, err)
	}
	if len(members) == 0 {
		return ZFSRecord{}, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("the observed world carries no zfs member signature; pool %q (guid %s) cannot be imported — the row keeps EXPORTED until the world changes",
				record.PoolName, record.PoolGUID),
			"reason", ReasonZFSPoolMembersAbsent, "pool", record.PoolName, "guid", record.PoolGUID)
	}
	// (4) 效应:身份绑定导入(收据 GUID 认账)。
	imported, err := pools.ImportPool(ctx, record.PoolName, record.PoolGUID, members)
	if err != nil {
		return ZFSRecord{}, fmt.Errorf("storage: zfs import %s: pool import: %w", record.UID, err)
	}
	if imported != record.PoolGUID {
		return ZFSRecord{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("import of %q reported guid %s, not the ledger %s; refusing to settle a foreign identity",
				record.PoolName, imported, record.PoolGUID),
			"reason", ReasonGateIdentityFieldsChanged, "pool", record.PoolName,
			"expected", record.PoolGUID, "observed", imported)
	}
	// (5) 台账 CAS EXPORTED→PENDING(读回复核)+ §12 审计行骑同一结算
	//     事务(naslo-f0sv:导入效应已发生,行记 storage.import-exported;
	//     后续挂载结算失败不撤销本事实——行保持 PENDING,重试语义同创建链)。
	pending, err := casZFSRecordState(ctx, db, record.UID, ZFSMountStateExported, ZFSMountStatePending, "import", false,
		zfsPoolVerbAuditClosure(ctx, verbOpts, auditActionStorageImportExported, record))
	if err != nil {
		return ZFSRecord{}, err
	}
	// (6) 挂载观察结算(SettleZFSDatasetMount 同词;失败行保持 PENDING)。
	return SettleZFSDatasetMount(ctx, db, pending.UID, opts)
}
