package storage

// ZFS 池-数据集空间的身份台账与挂载意图(naslo-bene ZFS 放行腿,
// architecture.md §5.1「Btrfs/ZFS:使用原生结构及身份」)。
//
// 与 fstab 挂载链(mountpersist.go)的分工:zfs 在 fstab 词表外且属
// 盲挂禁止落盘类型(internal/helper/fstab.go/mountvocab.go——落盘即
// 驱动后端盲挂,遮蔽目标内容),数据集以 canmount=noauto 创建,挂载是
// 显式原生动词(zfs mount,Provider 面 S8 目标探针前置)。因此 zfs 的
// 「设备在挂载点上」事实跨重启成立不走 fstab 台账,走本表:
//
//	PENDING ──SettleZFSDatasetMount(数据集显式 mount 效应 + 挂载表
//	           观察认账)──▶ MOUNTED(终态,CAS)
//
// 三条纪律与 mountpersist.go 同法系:
//   - 意图先行:CreateManagedSpaceWithZFSIntent 同一事务落空间、审计、
//     绑定(Provider=zfs,FsUUID=池 GUID;mergerfs fsname 先例,身份
//     语义由审计 details identity_kind=zfs.pool_guid 承载)与 PENDING
//     意图行,零宿主写;
//   - 拒绝即不写:结算腿的挂载效应失败/观察不认账 → 行保持 PENDING,
//     显式 SettleZFSDatasetMount 重试(创建链的恢复语义与 fstab 链
//     SettleMount 同形);
//   - 终态不可逆:MOUNTED 是终态,CAS 迁移,RowsAffected 两段式。
//
// 身份纪律(Provider 面 doc.go 同文):池身份 = 池 GUID(zpool get
// -H -p -o value guid 的十进制串,VM 轮 2026-10-16 leg2 逐字;名字
// 同≠身份同)。pool_name 是产品铸造的寻址词,不参与身份判定。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// zfs 记录状态词汇(storage_zfs_pool_records.state CHECK,三值封闭
// (v073 扩 EXPORTED);DDL 是单一事实源,此处常量与其同表)。
const (
	// ZFSMountStatePending:意图已登记,数据集显式挂载未结算。
	ZFSMountStatePending = "PENDING"
	// ZFSMountStateMounted:数据集显式挂载已落并经观察认账(服务态)。
	ZFSMountStateMounted = "MOUNTED"
	// ZFSMountStateExported:池已从内核导出(暂时下线,naslo-rir3
	// 2026-10-22 裁决):Managed 归属保持,成员盘数据原样保留可再导入
	// (显式动词 ImportExportedPool);boot 对账对 EXPORTED 行绝不自动
	// 导入——缺席=正常保持,在场=typed 冲突『被外部导入』呈现。
	ZFSMountStateExported = "EXPORTED"
)

// ZFSMountFSType 是 zfs 数据集挂载在挂载表(mountinfo)里的内核类型词
// (fstype 字段;与 helper.BlindMountFSTypes 的 "zfs" 同词——盲挂禁止
// 词表钉的就是这个后端类型)。域侧独立常量:跨包不互 import 是仓内
// 既有纪律。
const ZFSMountFSType = "zfs"

// ZFSMemberFSType 是设备扫描世界里 zfs 池成员的签名词(devicecandidate.go
// 判定面消费的同词:标签坐在成员盘的 -part1 分区上,整盘行经事实面提升
// 同样携带;旧仓台账 §43.3-1 证据)。写后必观察按它确认效应抵达每个
// 成员;boot 对账腿(boot_zfs.go)的导入白名单按它从观察世界收集成员
// (跨包消费,导出词形;字面单点在本常量)。
const ZFSMemberFSType = "zfs_member"

// ZFSRecord 是一条 storage_zfs_pool_records 行。
type ZFSRecord struct {
	UID        string
	SpaceID    string
	PoolName   string
	PoolGUID   string
	Dataset    string
	MountPoint string
	State      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ZFSRecordSpec 是 zfs 意图的登记输入。PoolName/PoolGUID/Dataset 是效应
// 收据的投影(池身份自证半边),MountPoint 是挂载意图目标。SpaceID 由
// 创建事务内赋值(外部提交非空 = 词形拒绝,RecordMountSpec 同规)。
type ZFSRecordSpec struct {
	PoolName   string
	PoolGUID   string
	Dataset    string
	MountPoint string
	SpaceID    string
}

// validate 冻结最小充分性:身份字段非空,数据集词形与池名自洽
// (<pool>/<leaf> 前缀一致——数据集坐在自己的池上),挂载点是绝对路径
// 的归一词形。
func (s ZFSRecordSpec) validate() (ZFSRecordSpec, error) {
	s.PoolName = strings.TrimSpace(s.PoolName)
	s.PoolGUID = strings.TrimSpace(s.PoolGUID)
	s.Dataset = strings.TrimSpace(s.Dataset)
	if s.PoolName == "" || s.PoolGUID == "" {
		return s, errs.E(errs.CodeSchemaInvalid,
			"zfs record requires the minted pool name and the receipt pool guid", "field", "poolName")
	}
	if !strings.HasPrefix(s.Dataset, s.PoolName+"/") {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("zfs dataset %q does not sit on its pool %q (want <pool>/<leaf>)", s.Dataset, s.PoolName),
			"field", "dataset", "dataset", s.Dataset, "pool", s.PoolName)
	}
	mountPoint, err := normalizeMountPath(s.MountPoint)
	if err != nil {
		return s, err
	}
	s.MountPoint = mountPoint
	return s, nil
}

// CreateManagedSpaceWithZFSIntent writes the product row, creation audit,
// managed binding (provider=zfs, fs_uuid=pool GUID), and PENDING zfs mount
// intent in one database transaction. The dataset mount remains the separate
// SettleZFSDatasetMount effect; if that effect fails, the complete ledger and
// PENDING intent stay available for an explicit settle retry.
func CreateManagedSpaceWithZFSIntent(ctx context.Context, db ControlDB, spaceSpec SpaceSpec,
	audit SpaceAuditFact, bindingSpec BindingSpec, zfsSpec ZFSRecordSpec) (Space, Binding, ZFSRecord, error) {
	spaceSpec, err := spaceSpec.validate()
	if err != nil {
		return Space{}, Binding{}, ZFSRecord{}, err
	}
	if spaceSpec.Management != ManagementExternal {
		return Space{}, Binding{}, ZFSRecord{}, errs.E(errs.CodeSchemaInvalid,
			"managed space creation must start from External before its atomic adoption", "field", "management")
	}
	bindingSpec, err = bindingSpec.validate()
	if err != nil {
		return Space{}, Binding{}, ZFSRecord{}, err
	}
	zfsSpec, err = zfsSpec.validate()
	if err != nil {
		return Space{}, Binding{}, ZFSRecord{}, err
	}
	if zfsSpec.SpaceID != "" {
		return Space{}, Binding{}, ZFSRecord{}, errs.E(errs.CodeSchemaInvalid,
			"zfs intent spaceID is assigned by managed space creation", "field", "spaceID")
	}
	var space Space
	var binding Binding
	var record ZFSRecord
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		created, err := createSpaceTx(ctx, tx, spaceSpec)
		if err != nil {
			return err
		}
		if err := appendSpaceAuditTx(ctx, tx, audit, auditActionStorageCreate, created.UID); err != nil {
			return err
		}
		binding, err = adoptSpaceTx(ctx, tx, created.UID, created.EntityVersion, bindingSpec)
		if err != nil {
			return err
		}
		zfsSpec.SpaceID = created.UID
		record, err = recordZFSTx(ctx, tx, zfsSpec)
		if err != nil {
			return err
		}
		space, err = getSpace(ctx, tx, created.UID)
		return err
	})
	if err != nil {
		return Space{}, Binding{}, ZFSRecord{}, err
	}
	return space, binding, record, nil
}

// recordZFSTx 在事务内落一条 PENDING 意图行(开放挂载点占用检查 +
// INSERT + 读回复核,recordMountTx 同法系)。
func recordZFSTx(ctx context.Context, tx *sql.Tx, spec ZFSRecordSpec) (ZFSRecord, error) {
	queries := opdb.New(tx)
	// 同挂载点至多一条开放记录(PENDING/MOUNTED,部分唯一索引):开放
	// 意图占用挂载点,新意图不得顶掉在途记录。
	openID, err := queries.GetOpenZFSRecordByMountPoint(ctx, opdb.GetOpenZFSRecordByMountPointParams{
		MountPoint: spec.MountPoint, PendingState: ZFSMountStatePending, MountedState: ZFSMountStateMounted,
	})
	if err == nil {
		return ZFSRecord{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("mount point %s already has an open zfs record", spec.MountPoint),
			"record", openID, "hint", "settle or remove the open record first")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ZFSRecord{}, fmt.Errorf("storage: record zfs intent: probe open: %w", err)
	}
	created := ZFSRecord{
		UID:        ids.NewUID("zfsr-"),
		SpaceID:    spec.SpaceID,
		PoolName:   spec.PoolName,
		PoolGUID:   spec.PoolGUID,
		Dataset:    spec.Dataset,
		MountPoint: spec.MountPoint,
		State:      ZFSMountStatePending,
		CreatedAt:  time.Now().UTC(),
	}
	created.UpdatedAt = created.CreatedAt
	n, err := queries.InsertZFSRecord(ctx, opdb.InsertZFSRecordParams{
		ID:         created.UID,
		SpaceUid:   created.SpaceID,
		PoolName:   created.PoolName,
		PoolGuid:   created.PoolGUID,
		Dataset:    created.Dataset,
		MountPoint: created.MountPoint,
		State:      created.State,
		CreatedAt:  jsonx.FormatTime(created.CreatedAt),
		UpdatedAt:  jsonx.FormatTime(created.UpdatedAt),
	})
	if err != nil {
		return ZFSRecord{}, sqlite.MapUnique(err,
			fmt.Sprintf("mount point %s (or its pool/space) already carries a zfs record", spec.MountPoint))
	}
	if n != 1 {
		return ZFSRecord{}, errsInternal(fmt.Sprintf("storage: record zfs intent affected %d rows, want 1", n))
	}
	persisted, err := getZFSRecordTx(ctx, tx, created.UID)
	if err != nil {
		return ZFSRecord{}, fmt.Errorf("storage: observe inserted zfs record: %w", err)
	}
	if !sameZFSRecord(created, persisted) {
		return ZFSRecord{}, errsInternal(fmt.Sprintf("storage: inserted zfs record %s did not persist the accepted values", created.UID))
	}
	return created, nil
}

// ZFSDatasetMounter 是数据集显式挂载效应端口(canmount=noauto 的挂载
// 是 Provider 原生动词 zfs mount,S8 目标探针前置;实现必须自带写后必
// 观察——挂载后数据集 mounted 读回认账,读回证明不了 = typed
// OPERATION_UNCERTAIN)。装配注入通道化 Provider 面;测试注入替身。
type ZFSDatasetMounter interface {
	MountDataset(ctx context.Context, dataset string) error
}

// SettleZFSDatasetMount 落数据集显式挂载并把意图 CAS 到 MOUNTED(与
// SettleMount 同法系:全部宿主观察/效应调用先于落账事务,拒绝即行保持
// PENDING):
//
//  1. 读记录,校验 PENDING(非 PENDING = lifecycle 冲突,typed);
//  2. 挂载效应(经 opts.ZFSDatasetMount 注入的 Provider 动词;缺席 =
//     部署错误 typed INTERNAL——zfs 创建链的结算腿没有可退化形态);
//  3. 写后必观察:挂载表必须恰有一条 fstype=zfs 的条目挂在记录挂载点
//     (观察词与 VM 轮 leg3 的 findmnt TARGET 确认同轴;多条 = 歧义,
//     零条 = 效应未获观察确认),挂载点本身可 stat;
//  4. CAS PENDING→MOUNTED,读回复核。
func SettleZFSDatasetMount(ctx context.Context, db ControlDB, uid string, opts MountApplyOptions) (ZFSRecord, error) {
	if err := opts.validate(); err != nil {
		return ZFSRecord{}, err
	}
	if opts.ZFSDatasetMount == nil {
		return ZFSRecord{}, errs.E(errs.CodeInternal,
			"zfs settle requires the dataset mount effect port; the canmount=noauto mount is a provider verb with no fallback")
	}
	rec, err := GetZFSRecord(ctx, db, uid)
	if err != nil {
		return ZFSRecord{}, err
	}
	if rec.State != ZFSMountStatePending {
		return ZFSRecord{}, zfsLifecycleConflict(rec, "settle")
	}
	if err := opts.ZFSDatasetMount.MountDataset(ctx, rec.Dataset); err != nil {
		// 挂载效应已尝试即宣告世界变更(mountinfo 是设备扫描的两主源
		// 之一;UNCERTAIN 应答下世界同样可能已变):既有观察全部退休
		// (applyMountEffect 同规,naslo-26k)。
		opts.Stale.ForceRefresh()
		return ZFSRecord{}, fmt.Errorf("storage: settle zfs record %s: dataset mount: %w", uid, err)
	}
	opts.Stale.ForceRefresh()
	if err := observeZFSMount(ctx, opts, rec); err != nil {
		return ZFSRecord{}, err
	}
	return casZFSRecordToMounted(ctx, db, uid)
}

// casZFSRecordToMounted 把 PENDING 行 CAS 结算到 MOUNTED(结算动词的
// 唯一入口——SettleZFSDatasetMount 与 boot 对账腿(boot_zfs.go)共用
// 同一结算词,不存在第二条 CAS 路径)。
func casZFSRecordToMounted(ctx context.Context, db ControlDB, uid string) (ZFSRecord, error) {
	return casZFSRecordState(ctx, db, uid, ZFSMountStatePending, ZFSMountStateMounted, "settle", false)
}

// casZFSRecordState 是 zfs 记录状态迁移的唯一 CAS 实现(读回复核;
// RowsAffected 两段式):from 不符的输家行重载后按 idempotent 决断——
// 已是目标态 = 同一事实已落账,幂等返回;否则 typed lifecycle 冲突。
// SettleZFSDatasetMount/boot 对账(PENDING→MOUNTED)与 export/import
// 动词(export_pool.go:MOUNTED|PENDING→EXPORTED、EXPORTED→PENDING)
// 都走本词。onSettle 在本事务内、CAS 读回复核之后调用(仅 n==1 的赢家
// 腿;幂等输家的事实行由赢家的事务携带)——export/import 借此把 §12
// 审计行骑进同一结算事务(审计失败=结算回滚,naslo-f0sv)。
func casZFSRecordState(ctx context.Context, db ControlDB, uid, from, to, verb string, idempotent bool, onSettle ...func(*sql.Tx) error) (ZFSRecord, error) {
	var settled ZFSRecord
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := time.Now().UTC()
		n, err := opdb.New(tx).SettleZFSRecordCAS(ctx, opdb.SettleZFSRecordCASParams{
			State: to, UpdatedAt: jsonx.FormatTime(updatedAt),
			ID: uid, ExpectedState: from,
		})
		if err != nil {
			return err
		}
		switch n {
		case 1:
			var err error
			settled, err = getZFSRecordTx(ctx, tx, uid)
			if err != nil {
				return err
			}
			if settled.State != to || !settled.UpdatedAt.Equal(updatedAt) {
				return errsInternal(fmt.Sprintf("storage: settled zfs record %s did not persist the accepted values", uid))
			}
			for _, fn := range onSettle {
				if fn == nil {
					continue
				}
				if err := fn(tx); err != nil {
					return err
				}
			}
			return nil
		case 0:
			cur, err := getZFSRecordTx(ctx, tx, uid)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload zfs record %s: %w", uid, err)
			}
			if idempotent && cur.State == to {
				settled = cur
				return nil
			}
			return zfsLifecycleConflictFor(cur, verb, from)
		default:
			return errsInternal(fmt.Sprintf("storage: settle zfs record affected %d rows, want 1", n))
		}
	})
	if err != nil {
		return ZFSRecord{}, err
	}
	return settled, nil
}

// observeZFSMount 是结算腿的写后必观察:挂载表恰有一条 fstype=zfs 条目
// 挂在记录挂载点,且挂载点本身可 stat(表说挂着而文件系统上看不到,
// 是观察互斥;probeMergerfsWithOpts 末腿同规)。
func observeZFSMount(ctx context.Context, opts MountApplyOptions, rec ZFSRecord) error {
	if opts.Reader == nil {
		return errs.E(errs.CodeSchemaInvalid, "zfs settle requires a mount table reader", "field", "Reader")
	}
	raw, err := opts.Reader.ReadMountTable(ctx)
	if err != nil {
		return mountTargetRefuse(ReasonMountTargetUnobservable,
			"zfs settle: mount table unreadable after the mount effect: %v", err)
	}
	matches := 0
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		sep := -1
		for i := 4; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+1 >= len(fields) || fields[sep+1] != ZFSMountFSType {
			continue
		}
		if unescapeMountField(fields[4]) == rec.MountPoint {
			matches++
		}
	}
	switch matches {
	case 0:
		return mountTargetRefuse(ReasonMountTargetNoEvidence,
			"zfs settle: no %s entry mounts at %s; the dataset mount is not observation-confirmed", ZFSMountFSType, rec.MountPoint)
	case 1:
	default:
		return mountTargetRefuse(ReasonMountTargetAmbiguous,
			"zfs settle: %d %s entries mount at %s; refusing to pick one", matches, ZFSMountFSType, rec.MountPoint)
	}
	stat := opts.StatTarget
	if stat == nil {
		stat = os.Stat
	}
	fi, err := stat(rec.MountPoint)
	if err != nil {
		if isPermissionError(err) {
			return mountTargetRefuse(ReasonMountTargetPermission,
				"zfs settle: mount point %s cannot be observed: %v", rec.MountPoint, err)
		}
		return mountTargetRefuse(ReasonMountTargetUnobservable,
			"zfs settle: mount point %s is not observable (%v): the mount table and the filesystem disagree", rec.MountPoint, err)
	}
	if !fi.IsDir() {
		return mountTargetRefuse(ReasonMountTargetUnobservable,
			"zfs settle: mount point %s is not a directory (%s)", rec.MountPoint, fi.Mode())
	}
	return nil
}

// GetZFSRecord 按稳定 UID 读一行;缺席 = typed NOT_FOUND。
func GetZFSRecord(ctx context.Context, db ControlDB, uid string) (ZFSRecord, error) {
	var out ZFSRecord
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getZFSRecordTx(ctx, q, uid)
		return err
	})
	return out, err
}

// ListZFSRecords 列出全部 zfs 记录(created_at、id 排序)。
func ListZFSRecords(ctx context.Context, db ControlDB) ([]ZFSRecord, error) {
	var out []ZFSRecord
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListZFSRecords(ctx)
		if err != nil {
			return fmt.Errorf("storage: list zfs records: %w", err)
		}
		for _, row := range rows {
			rec, err := zfsRecordFromValues(row.Uid, row.SpaceUid, row.PoolName, row.PoolGuid,
				row.Dataset, row.MountPoint, row.State, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, rec)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func getZFSRecordTx(ctx context.Context, q sqlite.Querier, uid string) (ZFSRecord, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetZFSRecord(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return ZFSRecord{}, errs.E(errs.CodeNotFound, "zfs record not found")
	}
	if err != nil {
		return ZFSRecord{}, fmt.Errorf("storage: get zfs record: %w", err)
	}
	return zfsRecordFromValues(row.Uid, row.SpaceUid, row.PoolName, row.PoolGuid,
		row.Dataset, row.MountPoint, row.State, row.CreatedAt, row.UpdatedAt)
}

// zfsRecordFromValues 显式映射生成查询的列;存储时间戳不可解析 = 行损坏。
func zfsRecordFromValues(uid, spaceID, poolName, poolGUID, dataset, mountPoint, state, created, updated string) (ZFSRecord, error) {
	r := ZFSRecord{UID: uid, SpaceID: spaceID, PoolName: poolName, PoolGUID: poolGUID,
		Dataset: dataset, MountPoint: mountPoint, State: state}
	var err error
	if r.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return ZFSRecord{}, errsInternal(fmt.Sprintf("storage: zfs record %s has corrupt created_at %q", r.UID, created))
	}
	if r.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return ZFSRecord{}, errsInternal(fmt.Sprintf("storage: zfs record %s has corrupt updated_at %q", r.UID, updated))
	}
	return r, nil
}

func sameZFSRecord(want, got ZFSRecord) bool {
	return want.UID == got.UID && want.SpaceID == got.SpaceID && want.PoolName == got.PoolName &&
		want.PoolGUID == got.PoolGUID && want.Dataset == got.Dataset && want.MountPoint == got.MountPoint &&
		want.State == got.State && want.CreatedAt.Equal(got.CreatedAt) && want.UpdatedAt.Equal(got.UpdatedAt)
}

// zfsLifecycleConflict 构造对非预期状态记录的结算拒绝(mountLifecycle-
// Conflict 同词形:动词 + 当前状态,不静默改写)。
func zfsLifecycleConflict(rec ZFSRecord, verb string) error {
	return zfsLifecycleConflictFor(rec, verb, ZFSMountStatePending)
}

// zfsLifecycleConflictFor 是显式期望态变体(export/import 动词的期望态
// 不是 PENDING,词面如实)。
func zfsLifecycleConflictFor(rec ZFSRecord, verb, expected string) error {
	return errs.E(errs.CodeOperationInProgress,
		fmt.Sprintf("zfs record %s is %s: %s expects %s", rec.UID, rec.State, verb, expected),
		"uid", rec.UID, "state", rec.State)
}
