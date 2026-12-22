package storage

// 挂载持久化(naslo-te0):"设备在挂载点上"这一事实跨重启成立 =
// fstab 落盘 + v009 台账。生命周期沿导入面词汇(意图先行、终态 CAS):
//
//	PENDING ──SettleMount(探针重观察 + fstab.add 成功)──▶ APPLIED
//	PENDING ──AbandonMount(纯 DB,CAS,零效应)──────────▶ REMOVED
//	PENDING ──RetirePendingMount(fstab.remove 撤读回在场的条,CAS)▶ REMOVED
//	APPLIED ──RemoveMount(fstab.remove 成功,CAS)──────▶ REMOVED
//	APPLIED ──DetachMount(umount 成功 + fstab.remove,CAS)▶ REMOVED
//
//	  (DetachMount 是销毁链的前置卸载腿,naslo-ljv:helper 擦除门对
//	   挂载中的盘 TARGET_IN_USE typed 拒绝,产品销毁链先解除自己的
//	   挂载占用——umount 效应在撤条之前,失败如实拒绝零效应。
//	   RetirePendingMount 是 fstab.add 应答丢失窗(UNCERTAIN)的收口腿
//	   naslo-vxb3:条目已落盘时 AbandonMount 的零效应前提为假,无主行
//	   改走撤条路径。)
//
// 三条纪律:
//   - 意图先行:RecordMount 只落 PENDING 台账行,零宿主写——创建与
//     效应解耦(docs/lessons/storage.md §3);
//   - 拒绝即不写:SettleMount 的探针(MountProbe,四拒码)与读 fstab
//     的观察腿全部先于 fstab.add;探针拒绝/观察失败 → 台账保持
//     PENDING,零文件写、零状态迁移。fstab 动作面的 expectedHash 是
//     乐观并发前置(helper 落盘前重算摘要,内容已变 = FSTAB_STALE
//     拒绝,§4.3"拒绝旧提交");
//   - 终态不可逆:APPLIED/REMOVED 是终态,状态迁移全部走 CAS
//     (RowsAffected 两段式),没有"撤销终态"的旁路。
//
// 创建归属(§3.2):mount_records 行 + APPLIED 时回填的 backup_path
// 回答"NAS 在 fstab 里写了哪条、原件备份在哪"——卸载/cleanup 按归属
// 逐项移除,不动用户与外部写的行(fstab 动作族的局部编辑保证)。
// v009 的 mount_probe 表是探针观察的有界快照表(只读消费方,非生命周期
// 状态),两者互不混写。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 记录状态词汇(mount_records.state CHECK,三值封闭)。PENDING=意图
// 已登记、fstab 效应未落;APPLIED=fstab 条目已落并回填备份路径;
// REMOVED=终态(经 Abandon 无效应关闭,或经 RemoveMount 已撤条)。
const (
	MountStatePending = "PENDING"
	MountStateApplied = "APPLIED"
	MountStateRemoved = "REMOVED"
)

// MountRecord 是一条 mount_records 行。
type MountRecord struct {
	UID        string
	SpaceID    string
	Device     string
	MountPoint string
	FSType     string
	Options    string
	State      string
	BackupPath string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// MountCommandCaller 是 helper 命令面的消费方窄接口(helper.Client 满足;
// 装配层注入)。业务授权在领域,命令面只执行注册过的动作(§12)。
type MountCommandCaller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// MountApplyOptions 参数化 SettleMount/RemoveMount 的读侧端口与落点:
// 两个必填(装配方,零宿主依赖) + 两个可注入测试的 IO 缝(生产默认
// 读 /proc/self/mountinfo 与 fstab 文件)。
type MountApplyOptions struct {
	// FSTabPath 是 fstab 文件绝对路径(必填,装配方声明)。
	FSTabPath string
	// Caller 是 helper 命令面(必填)。
	Caller MountCommandCaller
	// Reader 是挂载表读取端口(必填;测试注入,生产用
	// DeviceMountTargetReader)。
	Reader MountTableReader
	// Stale 是设备扫描台账的退休缝(ScanInvalidator,必填;naslo-26k):
	// 挂载/卸载效应改变 mountinfo——设备扫描的两主源之一。效应落地即宣告
	// 既有观察全部退休,下一次 EnsureFresh 必产出效应后的重观察;没有它,
	// 销毁预检与空盘闸会在 MaxAge 窗口内原样复读「效应前」的 COMPLETE
	// (创建→销毁同世代,预检恒 404 不收敛、同盘再 create 误判
	// SIGNATURE_PRESENT_UNMOUNTED 的根因缝)。装配注入与 FreshScanSource
	// 同源的同一协调器实例(与 naslo-w10 的 ScanInvalidator 装配同规)。
	Stale ScanInvalidator
	// LstatDevice 是设备引用 lstat 缝(nil = os.Lstat)。
	LstatDevice func(string) (os.FileInfo, error)
	// StatTarget 是挂载目标 stat 缝(nil = os.Stat)。
	StatTarget func(string) (os.FileInfo, error)
	// ReadFstab 是 fstab 读取缝(nil = os.ReadFile)。
	ReadFstab func(string) ([]byte, error)
	// SpacesMountRoot 是产品空间挂载根(空 = DefaultSpacesMountRoot)。
	// 创建面(SingleDiskCreator/RedundantSpaceCreator)把请求挂载点钉在
	// 此根内(fail-closed,naslo-fe1p:API 直调不得把 fstab 结算钉到产品
	// 挂载根外);SettleMount/RemoveMount 不经此根——结算只对台账里已
	// 存在的行。显式非空必须是绝对路径(装配错误,构造期 typed 拒);
	// 测试注入临时根以让创建链竖切继续用真实临时目录作挂载点。
	SpacesMountRoot string
	// MountpointOwnerUID/MountpointOwnerGID 是产品空间挂载点的服务用户
	// 属主(数字 id 对;装配从 Core 进程运行身份注入——contentd 以
	// User=naslo 运行,os.Getuid/Getgid 即部署账号)。这是创建链挂载点
	// 的两半事实的参数:目录存在(mount(8) 落点)与挂载后 fs 根 inode 的
	// 属主(产品写面,新建 fs 根目录 root 属主,不立属主则应用写恒
	// EACCES,naslo-bt4m 缺陷2)。nil = 未装配:ensure 腿对产品挂载根内
	// 的记录 typed 拒绝(fail-closed——没有属主事实的挂载点只能拒绝,
	// 不能静默跳过);挂载根外的记录本就不在 ensure 腿辖域,不受影响。
	MountpointOwnerUID *int
	MountpointOwnerGID *int
	// ZFSDatasetMount 是 zfs 数据集显式挂载效应缝(naslo-bene ZFS 放行
	// 腿):canmount=noauto 数据集的挂载是 Provider 原生动词(zfs mount,
	// S8 目标探针前置),不走 helper mount.add 的 fstab 词表。
	// SettleZFSDatasetMount 消费它;fstab 族动词(SettleMount/RemoveMount/
	// DetachMount)不触此缝。nil = 未装配(zfs 结算腿 typed INTERNAL
	// 拒绝——该腿没有可退化形态;装配在冗余创建面注入)。
	ZFSDatasetMount ZFSDatasetMounter
}

// validate 钉必填端口:半配置 = 部署事故,拒绝执行(不猜装配)。
func (o MountApplyOptions) validate() error {
	if o.Caller == nil {
		return errs.E(errs.CodeSchemaInvalid, "mount settle requires the helper command caller", "field", "Caller")
	}
	if o.Reader == nil {
		return errs.E(errs.CodeSchemaInvalid, "mount settle requires a mount table reader (probe port)", "field", "Reader")
	}
	if o.Stale == nil {
		return errs.E(errs.CodeSchemaInvalid,
			"mount settle requires a scan invalidator; the mount effect changes the observed device graph and must retire the scan ledger",
			"field", "Stale")
	}
	if strings.TrimSpace(o.FSTabPath) == "" {
		return errs.E(errs.CodeSchemaInvalid, "mount settle requires the fstab path", "field", "FSTabPath")
	}
	return nil
}

// RecordMountSpec 是挂载意图的登记输入。Device 是设备引用(绝对路径;
// 产品侧应使用 /dev/disk/by-id/ 稳定引用,sdX 跨重启位移是旧仓教训);
// MountPoint 是挂载点;FSType 是文件系统类型;Options 是逗号分隔选项
// 串(可空 = fstab 词表的 "defaults",旧仓 normalize 规则)。
type RecordMountSpec struct {
	SpaceID    string
	Device     string
	MountPoint string
	FSType     string
	Options    string
}

// RecordMount 登记挂载意图(意图先行):校验 + 同 (device, mount_point)
// 活跃占用检查 + INSERT PENDING,全部在单一写事务。零宿主写——落盘
// 在 SettleMount,且 SettleMount 被拒时本行保持 PENDING(拒绝≠落盘,
// 也≠终态)。
func RecordMount(ctx context.Context, db ControlDB, spec RecordMountSpec) (MountRecord, error) {
	spec, err := normalizeRecordMountSpec(spec, true)
	if err != nil {
		return MountRecord{}, err
	}
	var created MountRecord
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		created, err = recordMountTx(ctx, tx, spec)
		return err
	})
	if err != nil {
		return MountRecord{}, err
	}
	return created, nil
}

func normalizeRecordMountSpec(spec RecordMountSpec, requireSpaceID bool) (RecordMountSpec, error) {
	spec.SpaceID = strings.TrimSpace(spec.SpaceID)
	if requireSpaceID && spec.SpaceID == "" {
		return RecordMountSpec{}, errs.E(errs.CodeSchemaInvalid, "mount intent requires the space identity", "field", "spaceID")
	}
	device, err := normalizeDeviceRef(spec.Device)
	if err != nil {
		return RecordMountSpec{}, err
	}
	spec.Device = device
	mountPoint, err := normalizeMountPath(spec.MountPoint)
	if err != nil {
		return RecordMountSpec{}, err
	}
	spec.MountPoint = mountPoint
	spec.FSType = strings.TrimSpace(spec.FSType)
	if spec.FSType == "" {
		return RecordMountSpec{}, errs.E(errs.CodeSchemaInvalid, "mount intent requires the filesystem type", "field", "fsType")
	}
	// 落盘前置的登记侧先验(单一词表源 helper,§4.3 写前观察语义):
	// fstab 持久化只覆盖封闭词表内的类型;盲挂类型(zfs)连登记资格
	// 都没有——落盘即驱动后端盲挂,遮蔽目标内容。
	if !helper.FstabFSTypeAllowed(spec.FSType) {
		return RecordMountSpec{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("fstab persistence does not cover fsType %q (outside the closed vocabulary)", spec.FSType),
			"field", "fsType", "reason", helper.ReasonFstabFSTypeUnknown)
	}
	if helper.BlindMountForbidden(spec.FSType) {
		return RecordMountSpec{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("fsType %q is blind-mount forbidden and cannot be fstab-persisted", spec.FSType),
			"field", "fsType", "reason", helper.ReasonBlindMountForbidden)
	}
	spec.Options, err = normalizeMountOptions(spec.Options)
	if err != nil {
		return RecordMountSpec{}, err
	}
	return spec, nil
}

func recordMountTx(ctx context.Context, tx *sql.Tx, spec RecordMountSpec) (MountRecord, error) {
	queries := opdb.New(tx)
	// 同 (device, mount_point) 至多一条活跃记录(PENDING/APPLIED,
	// v009 partial UNIQUE):开放意图占用设备↔挂载点映射,新意图
	// 不得顶掉在途记录(与 OPEN 导入意图同构)。
	openID, err := queries.GetOpenMountRecordByDeviceAndPoint(ctx, opdb.GetOpenMountRecordByDeviceAndPointParams{
		Device: spec.Device, MountPoint: spec.MountPoint,
		PendingState: MountStatePending, AppliedState: MountStateApplied,
	})
	if err == nil {
		return MountRecord{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("device %s already has an active mount record for %s", spec.Device, spec.MountPoint),
			"record", openID, "hint", "settle, abandon, or remove the open record first")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return MountRecord{}, fmt.Errorf("storage: record mount: probe active: %w", err)
	}
	created := MountRecord{
		UID:        ids.NewUID("mnt-"),
		SpaceID:    spec.SpaceID,
		Device:     spec.Device,
		MountPoint: spec.MountPoint,
		FSType:     spec.FSType,
		Options:    spec.Options,
		State:      MountStatePending,
		CreatedAt:  time.Now().UTC(),
	}
	created.UpdatedAt = created.CreatedAt
	n, err := queries.InsertMountRecord(ctx, opdb.InsertMountRecordParams{
		ID: created.UID, SpaceID: created.SpaceID, Device: created.Device,
		MountPoint: created.MountPoint, FsType: created.FSType, Options: created.Options,
		State: created.State, CreatedAt: jsonx.FormatTime(created.CreatedAt),
		UpdatedAt: jsonx.FormatTime(created.UpdatedAt),
	})
	if err != nil {
		return MountRecord{}, sqlite.MapUnique(err,
			fmt.Sprintf("device %s already has an active mount record for %s", spec.Device, spec.MountPoint))
	}
	if n != 1 {
		return MountRecord{}, errsInternal(fmt.Sprintf("storage: record mount affected %d rows, want 1", n))
	}
	persisted, err := getMountRecordTx(ctx, tx, created.UID)
	if err != nil {
		return MountRecord{}, fmt.Errorf("storage: observe inserted mount record: %w", err)
	}
	if !sameMountRecord(created, persisted) {
		return MountRecord{}, errsInternal(fmt.Sprintf("storage: inserted mount record %s did not persist the accepted values", created.UID))
	}
	return created, nil
}

// SettleMount 落 fstab 条并把意图 CAS 到 APPLIED(意图先行+效应后置
// 的结算腿,对齐 JudgeImport 的相分离:NX-0439 写事务零宿主 I/O——
// 本函数全部宿主观察/命令调用发生在打开事务之前,落账 CAS 在事务内)。
//
// 顺序钉死(拒绝即不写):
//  1. 读记录,校验 PENDING(非 PENDING = lifecycle 冲突,typed);
//  2. 探针设备→挂载目标(四拒码——拒绝即返回,零写);
//  3. 目标一致性:解析出的挂载点必须等于记录 mount_point(设备已挂到
//     别处 = MOUNT_TARGET_MISMATCH 拒绝,不猜);
//  4. 读 fstab,计算 expectedHash(乐观并发前置:helper 落盘前比对
//     摘要,内容已变 = FSTAB_STALE 拒绝,调用方重新观察后重提交);
//  5. fstab.add 命令(fstab.go 纯函数保证局部写保留未知行;helper
//     侧备份先行 + 原子写 + 读回复核);
//  6. CAS PENDING→APPLIED,回填 backup_path;CAS 输家(并发 settle)
//     零副作用返回——fstab 条目已落且内容正确,重复落条目被 fstab
//     语义挡下(第二次 settle 的 FSTAB_STALE 就是护栏)。
//
// coMountedRefs 是聚合设备的共同成员引用(可变参;单盘链零传参零漂移):
// 多设备文件系统的挂载证据按「记录设备 ∪ 成员集」判定,见
// mountProbe.ProbeDeviceMountTarget(naslo-tr4p)。
func SettleMount(ctx context.Context, db ControlDB, uid string, opts MountApplyOptions, coMountedRefs ...string) (MountRecord, string, error) {
	if err := opts.validate(); err != nil {
		return MountRecord{}, "", err
	}
	rec, err := GetMountRecord(ctx, db, uid)
	if err != nil {
		return MountRecord{}, "", err
	}
	if rec.State != MountStatePending {
		return MountRecord{}, "", mountLifecycleConflict(rec, "settle")
	}
	// 2-3:探针(写前强制观察,§4.2)。lstat/stat 缝由 opts 提供——
	// 本方法不触全局 seam,并发安全。证据腿按记录类型分派
	// (probeRecordWithOpts:fuse.mergerfs 走 mountpoint+source 腿)。
	target, err := probeRecordWithOpts(ctx, opts, rec, coMountedRefs...)
	if err != nil {
		// 挂载效应腿(naslo-w10 复跑取证,缺陷④):证据缺席 = 目标尚未
		// 挂载——创建链的挂载效应经 helper mount.add 补上(与 fstab.add
		// 同一命令面同一姿势;挂载点目录由 ensure 腿链内先立,naslo-bt4m
		// 之前"宿主备好"的假设正是首盘链不自足的缺陷面)。
		// 其余探针拒绝(挂载点漂移/设备缺席/不可读)照旧 typed 上抛:
		// 挂载效应补不了漂移,更补不了缺席。效应失败台账保持 PENDING
		// (拒绝≠落盘≠终态,重试经本腿显式受控重发)。
		if !isMountTargetNoEvidence(err) {
			return MountRecord{}, "", err
		}
		if rec.FSType == MergerfsFSType {
			// mergerfs 的挂载效应是聚合创建链的 Provider 动词(helper
			// storage.agg 通道,分支表 argv 词形),mount.add 的 fstab 词表
			// 不覆盖它——结算腿不在这里二次发明挂载路径:缺失的挂载经完整
			// 创建流显式重发(或操作员手动恢复),台账保持 PENDING 如实
			// 等待(拒绝≠落盘≠终态)。
			return MountRecord{}, "", errs.E(CodeMountTargetUnresolved,
				fmt.Sprintf("mergerfs record %s has no mount evidence at %s: the aggregate mount is the create chain's effect verb and is not re-driven by settle; re-issue the creation flow or restore the mount before settling",
					rec.UID, rec.MountPoint),
				"reason", ReasonMountTargetNoEvidence)
		}
		// 挂载点目录是 mount(8) 的落点事实(naslo-bt4m 缺陷1):缺席是
		// mount 的确定性失败——ensure 腿先立目录再发效应;typed 拒绝
		// (建不成/立不了属主)零效应零状态迁移,绝不当作成功继续。
		if mountpointEnsureApplies(opts, rec) {
			if err := ensureMountpoint(ctx, opts, rec); err != nil {
				return MountRecord{}, "", err
			}
		}
		if err := applyMountEffect(ctx, opts, rec); err != nil {
			return MountRecord{}, "", err
		}
		// 写后必观察:mount(8) 没有可解析的 stdout 契约,效应没有自带
		// 身份收据——效应结果由重探针的挂载表读回闭合;仍无证据 = 结果
		// 不明,PENDING 保持(纪律 4:先观察,绝不盲结算)。
		target, err = probeRecordWithOpts(ctx, opts, rec, coMountedRefs...)
		if err != nil {
			return MountRecord{}, "", err
		}
	}
	if target.MountPoint != rec.MountPoint {
		return MountRecord{}, "", errs.E(CodeMountTargetUnresolved,
			fmt.Sprintf("device %s currently mounts at %s, not the recorded %s", rec.Device, target.MountPoint, rec.MountPoint),
			"reason", ReasonMountTargetMismatch)
	}
	// 挂载证据已确认:挂载点此刻承载的 fs 根 inode 是产品空间的写面前
	// 提——freshly mkfs 的文件系统根目录 root 属主,不立服务用户属主则
	// 应用写恒 EACCES(naslo-bt4m 缺陷2)。ensure 腿在此重跑一次(幂等):
	// 已挂载形状落到挂载文件系统的根目录上;挂载效应前那半保证的是目录
	// 存在,属主这一半在挂载证据确认后才闭合。聚合计(mount/fstab 效应
	// 不由结算腿重驱)与挂载根外的记录不在 ensure 腿辖域(不越权)。
	if mountpointEnsureApplies(opts, rec) {
		if err := ensureMountpoint(ctx, opts, rec); err != nil {
			return MountRecord{}, "", err
		}
	}
	// 4:读 fstab,摘要。
	readFstab := opts.ReadFstab
	if readFstab == nil {
		readFstab = os.ReadFile
	}
	raw, err := readFstab(opts.FSTabPath)
	if err != nil {
		return MountRecord{}, "", errs.E(CodeMountTargetUnresolved,
			fmt.Sprintf("cannot observe fstab at %s (base observation missing): %v", opts.FSTabPath, err),
			"reason", helper.ReasonFstabUnreadable)
	}
	// 5:fstab.add 命令(payload 形状由 helper Validate 再钉一次,
	// 领域侧先验给可读归因)。
	options, err := splitMountOptions(rec.Options)
	if err != nil {
		return MountRecord{}, "", err
	}
	if !helper.FstabFSTypeAllowed(rec.FSType) || helper.BlindMountForbidden(rec.FSType) {
		return MountRecord{}, "", errs.E(errs.CodeUnsupported,
			fmt.Sprintf("fstab persistence does not cover fsType %q (outside the closed vocabulary, or blind-mount forbidden)", rec.FSType),
			"reason", helper.ReasonBlindMountForbidden)
	}
	payload := helper.FstabAddPayload{
		Path:         opts.FSTabPath,
		Device:       rec.Device,
		MountPoint:   rec.MountPoint,
		FSType:       rec.FSType,
		Options:      options,
		ExpectedHash: helper.FstabHash(string(raw)),
	}
	resultRaw, err := opts.Caller.Call(ctx, helper.ActionFstabAdd, payload)
	if err != nil {
		return MountRecord{}, "", fmt.Errorf("storage: settle mount %s: fstab add: %w", uid, err)
	}
	var result helper.FstabResult
	if err := jsonx.DecodeStrict(resultRaw, &result); err != nil {
		return MountRecord{}, "", errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mount %s: fstab add returned an unparseable result", uid))
	}
	// 6:CAS 落账(终态不可逆)。
	var settled MountRecord
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := time.Now().UTC()
		n, err := opdb.New(tx).SettleMountCAS(ctx, opdb.SettleMountCASParams{
			State: MountStateApplied, BackupPath: result.BackupPath, UpdatedAt: jsonx.FormatTime(updatedAt),
			ID: uid, ExpectedState: MountStatePending,
		})
		if err != nil {
			return err
		}
		switch n {
		case 1:
			var err error
			settled, err = getMountRecordTx(ctx, tx, uid)
			if err != nil {
				return err
			}
			if settled.State != MountStateApplied || settled.BackupPath != result.BackupPath || !settled.UpdatedAt.Equal(updatedAt) {
				return errsInternal(fmt.Sprintf("storage: settled mount record %s did not persist the accepted values", uid))
			}
			return nil
		case 0:
			cur, err := getMountRecordTx(ctx, tx, uid)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload mount record %s: %w", uid, err)
			}
			return mountLifecycleConflict(cur, "settle")
		default:
			return errsInternal(fmt.Sprintf("storage: settle mount affected %d rows, want 1", n))
		}
	})
	if err != nil {
		return MountRecord{}, "", err
	}
	return settled, result.BackupPath, nil
}

// isMountTargetNoEvidence 把探针拒绝分类出「目标尚未挂载」这一种:它是
// 挂载效应的触发条件(缺证据才补效应,别的拒绝补不了)。
func isMountTargetNoEvidence(err error) bool {
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeMountTargetUnresolved {
		return false
	}
	return e.Details["reason"] == ReasonMountTargetNoEvidence
}

// applyMountEffect 执行挂载效应(helper mount.add,与 fstab.add 同一
// 命令面同一姿势)。选项映射:rec.Options 是 fstab 词汇,"defaults" 是
// fstab 对「无选项」的拼写——mount(8) 的封闭词表没有它,按空选项下发
// (语义相同);其余裸旗标逐字透传(helper 侧再过一次词表门)。效应
// 结果由调用方的重探针观察闭合,这里只上抛 typed 错误。
func applyMountEffect(ctx context.Context, opts MountApplyOptions, rec MountRecord) error {
	fstabOptions, err := splitMountOptions(rec.Options)
	if err != nil {
		return err
	}
	mountOptions := make([]string, 0, len(fstabOptions))
	for _, o := range fstabOptions {
		if o == "defaults" {
			continue
		}
		mountOptions = append(mountOptions, o)
	}
	if _, err := opts.Caller.Call(ctx, helper.ActionMount, helper.MountPayload{
		Source:  rec.Device,
		Target:  rec.MountPoint,
		FSType:  rec.FSType,
		Options: mountOptions,
	}); err != nil {
		// 效应已尝试即宣告世界变更(mountinfo 是设备扫描的两主源之一;
		// UNCERTAIN 应答下世界同样可能已变):既有观察全部退休,下一次
		// EnsureFresh 必是效应后的重观察(naslo-26k——没有这一步,销毁
		// 预检在 MaxAge 窗口内复读挂载前的 COMPLETE,恒 404 不收敛)。
		opts.Stale.ForceRefresh()
		return fmt.Errorf("storage: settle mount %s: mount add: %w", rec.UID, err)
	}
	opts.Stale.ForceRefresh()
	return nil
}

// AbandonMount 无效应关闭意图:PENDING→REMOVED(CAS)。fstab 从未被
// 触碰(PENDING 记录零落盘,这是 SettleMount 被拒后的清理路径);
// 终态不可逆。
func AbandonMount(ctx context.Context, db ControlDB, uid string) (MountRecord, error) {
	var abandoned MountRecord
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := time.Now().UTC()
		n, err := opdb.New(tx).AbandonMountCAS(ctx, opdb.AbandonMountCASParams{
			State: MountStateRemoved, UpdatedAt: jsonx.FormatTime(updatedAt), ID: uid,
			ExpectedState: MountStatePending,
		})
		if err != nil {
			return err
		}
		switch n {
		case 1:
			var err error
			abandoned, err = getMountRecordTx(ctx, tx, uid)
			if err != nil {
				return err
			}
			if abandoned.State != MountStateRemoved || !abandoned.UpdatedAt.Equal(updatedAt) {
				return errsInternal(fmt.Sprintf("storage: abandoned mount record %s did not persist the accepted values", uid))
			}
			return nil
		case 0:
			cur, err := getMountRecordTx(ctx, tx, uid)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload mount record %s: %w", uid, err)
			}
			return mountLifecycleConflict(cur, "abandon")
		default:
			return errsInternal(fmt.Sprintf("storage: abandon mount affected %d rows, want 1", n))
		}
	})
	if err != nil {
		return MountRecord{}, err
	}
	return abandoned, nil
}

// RemoveMount 撤 fstab 条并落终态:观察 fstab → fstab.remove(命令面
// 双字段精确命中删除,局部写保留其余全部行)→ CAS APPLIED→REMOVED。
// 与 SettleMount 同构:全部宿主观察/调用先于落账事务。PENDING 记录
// 走 AbandonMount(fstab 从未写过,没有条可撤)——除非 fstab 读回
// 证明条目在场(UNCERTAIN 窗,见 RetirePendingMount)。
func RemoveMount(ctx context.Context, db ControlDB, uid string, opts MountApplyOptions) (MountRecord, string, error) {
	if err := opts.validate(); err != nil {
		return MountRecord{}, "", err
	}
	rec, err := GetMountRecord(ctx, db, uid)
	if err != nil {
		return MountRecord{}, "", err
	}
	if rec.State != MountStateApplied {
		return MountRecord{}, "", mountLifecycleConflict(rec, "remove")
	}
	return removeFstabLineAndClose(ctx, db, rec, opts, MountStateApplied)
}

// removeFstabLineAndClose 是撤条腿的共享实现(RemoveMount 与
// RetirePendingMount 同一姿势,源状态不同):读 fstab → fstab.remove
// (双字段精确命中;无命中 = 幂等 no-op,撤条零副作用)→ CAS
// fromState→REMOVED(回填撤条备份)。全部宿主观察/调用先于落账事务
// (NX-0439 写事务零宿主 I/O)。
func removeFstabLineAndClose(ctx context.Context, db ControlDB, rec MountRecord,
	opts MountApplyOptions, fromState string) (MountRecord, string, error) {
	readFstab := opts.ReadFstab
	if readFstab == nil {
		readFstab = os.ReadFile
	}
	raw, err := readFstab(opts.FSTabPath)
	if err != nil {
		return MountRecord{}, "", errs.E(CodeMountTargetUnresolved,
			fmt.Sprintf("cannot observe fstab at %s (base observation missing): %v", opts.FSTabPath, err),
			"reason", helper.ReasonFstabUnreadable)
	}
	payload := helper.FstabRemovePayload{
		Path:         opts.FSTabPath,
		Device:       rec.Device,
		MountPoint:   rec.MountPoint,
		ExpectedHash: helper.FstabHash(string(raw)),
	}
	resultRaw, err := opts.Caller.Call(ctx, helper.ActionFstabRemove, payload)
	if err != nil {
		return MountRecord{}, "", fmt.Errorf("storage: remove mount %s: fstab remove: %w", rec.UID, err)
	}
	var result helper.FstabResult
	if err := jsonx.DecodeStrict(resultRaw, &result); err != nil {
		return MountRecord{}, "", errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mount %s: fstab remove returned an unparseable result", rec.UID))
	}
	var removed MountRecord
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := time.Now().UTC()
		n, err := opdb.New(tx).RemoveMountCAS(ctx, opdb.RemoveMountCASParams{
			State: MountStateRemoved, BackupPath: result.BackupPath, UpdatedAt: jsonx.FormatTime(updatedAt),
			ID: rec.UID, ExpectedState: fromState,
		})
		if err != nil {
			return err
		}
		switch n {
		case 1:
			var err error
			removed, err = getMountRecordTx(ctx, tx, rec.UID)
			if err != nil {
				return err
			}
			if removed.State != MountStateRemoved || removed.BackupPath != result.BackupPath || !removed.UpdatedAt.Equal(updatedAt) {
				return errsInternal(fmt.Sprintf("storage: removed mount record %s did not persist the accepted values", rec.UID))
			}
			return nil
		case 0:
			cur, err := getMountRecordTx(ctx, tx, rec.UID)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload mount record %s: %w", rec.UID, err)
			}
			return mountLifecycleConflict(cur, "remove")
		default:
			return errsInternal(fmt.Sprintf("storage: remove mount affected %d rows, want 1", n))
		}
	})
	if err != nil {
		return MountRecord{}, "", err
	}
	return removed, result.BackupPath, nil
}

// ReasonFstabEntryPresent 是 fstab 读回事实的 typed reason token(Details
// ["reason"]):PENDING 记录名下的 (device, mount_point) managed 行在场
// ——SettleMount 的 fstab.add 应答丢失窗(UNCERTAIN)里条目可能已实际
// 落盘,「fstab 从未被触碰」的零效应前提不成立,收口必须走撤条路径。
const ReasonFstabEntryPresent = "FSTAB_ENTRY_PRESENT"

// fstabContainsEntry 判定 fstab 内容里是否有 (device, mountPoint) 双字段
// 精确命中的 managed 行(判定词表与编辑面同源:helper.FstabEntries,
// 不在第二处重写解析;opaque 行永不命中)。
func fstabContainsEntry(content, device, mountPoint string) bool {
	for _, entry := range helper.FstabEntries(content) {
		if entry.Device == device && entry.MountPoint == mountPoint {
			return true
		}
	}
	return false
}

// observeFstabHasEntry 读 fstab 并判定记录名下的条目是否在场。fstab
// 读不出 = 观察通道失灵,typed 拒绝(fail-closed:读不到不是「没有条」,
// 纪律 5)。
func observeFstabHasEntry(ctx context.Context, opts MountApplyOptions, rec MountRecord) (bool, error) {
	readFstab := opts.ReadFstab
	if readFstab == nil {
		readFstab = os.ReadFile
	}
	raw, err := readFstab(opts.FSTabPath)
	if err != nil {
		return false, errs.E(CodeMountTargetUnresolved,
			fmt.Sprintf("cannot observe fstab at %s (base observation missing): %v", opts.FSTabPath, err),
			"reason", helper.ReasonFstabUnreadable)
	}
	return fstabContainsEntry(string(raw), rec.Device, rec.MountPoint), nil
}

// RetirePendingMount 是 PENDING 记录的 fstab 读回事实收口腿(naslo-vxb3):
// AbandonMount 的「fstab 从未被触碰」前提在 fstab.add 应答丢失窗
// (UNCERTAIN)里可能是假的——条目已实际落盘时零效应关闭会留下每次
// boot 自动挂载的无主行。本腿按读回事实撤条收口:fstab.remove(双字段
// 精确命中,无命中 = 幂等 no-op)→ CAS PENDING→REMOVED(回填撤条
// 备份)。与 RemoveMount 同构(共享 removeFstabLineAndClose),差别仅
// 在源状态:台账如实记录「条目曾落地、已被撤走」的终态,不伪造
// APPLIED 中转态。调用方须先以 observeFstabHasEntry(或等价观察)证明
// 条目在场——本腿不再自证前提。
func RetirePendingMount(ctx context.Context, db ControlDB, uid string, opts MountApplyOptions) (MountRecord, string, error) {
	if err := opts.validate(); err != nil {
		return MountRecord{}, "", err
	}
	rec, err := GetMountRecord(ctx, db, uid)
	if err != nil {
		return MountRecord{}, "", err
	}
	if rec.State != MountStatePending {
		return MountRecord{}, "", mountLifecycleConflict(rec, "retire")
	}
	return removeFstabLineAndClose(ctx, db, rec, opts, MountStatePending)
}

// ReasonMountStillMounted 是卸载效应后的重观察拒绝 token(Details
// ["reason"]):mount.remove 命令已答成功而挂载表仍见该设备的挂载证据
// ——效应与观察互斥,如实拒绝,绝不把"可能没卸掉"的目标交给后续
// 破坏性步骤。
const ReasonMountStillMounted = "MOUNT_TARGET_STILL_MOUNTED"

// DetachMount 是 APPLIED 记录的卸载腿(naslo-ljv 销毁链前置卸载;mount
// .remove 动作的域级消费缝):先卸载后撤条——
//
//  1. 探针观察记录设备当前的挂载状态:未挂载(无证据)幂等跳过 umount
//     (重入的销毁链直达撤条);挂在别处 = 记录过期,typed 拒绝不猜;
//     歧义/不可观察/权限照探针四拒码逐字拒绝(fail-closed)。
//  2. 卸载效应(helper mount.remove,目标=记录挂载点):busy(运行中的
//     服务/打开的文件)是 helper 观察到的失败,typed 逐字上抛——本腿
//     绝不强制卸载,lazy/force 不在词表,"销毁 ≠ 赶走正在用它的进程"。
//  3. 写后必观察:mount(8) 没有可解析的 stdout 契约,效应由重探针闭合
//     (SettleMount 挂载效应同一姿势);仍见挂载证据 = 效应未获观察
//     确认,typed 拒绝。
//  4. 撤条:复用 RemoveMount(fstab.remove + 终态 CAS,APPLIED→REMOVED)
//     ——卸载成功而撤条失败时,盘已卸下、fstab 条仍在(重启原样回挂,
//     状态自洽),重入本腿幂等收敛。
//
// coMountedRefs 是聚合设备的共同成员引用(可变参;单盘链零传参零漂移),
// 与 SettleMount 同一形状(naslo-2bot):多设备文件系统的挂载行设备号
// 字段是匿名 0:N,by-uuid 引用按 udev 事件序指向任意成员,单成员 rdev
// 匹配天然带竞态(tr4p run 7/8 命中 8:0、run 11 同一世界命中 8:32;
// VM 红轮逐字在案:销毁预检 LOCATION_UNOBSERVED,卸载腿探针同一盲区)
// ——销毁链把闸核验过的聚合成员集一并交予探针,挂载证据按「记录设备 ∪
// 成员集」判定。
func DetachMount(ctx context.Context, db ControlDB, uid string, opts MountApplyOptions, coMountedRefs ...string) (MountRecord, error) {
	if err := opts.validate(); err != nil {
		return MountRecord{}, err
	}
	rec, err := GetMountRecord(ctx, db, uid)
	if err != nil {
		return MountRecord{}, err
	}
	if rec.State != MountStateApplied {
		return MountRecord{}, mountLifecycleConflict(rec, "detach")
	}
	if err := umountAppliedTarget(ctx, opts, rec, coMountedRefs...); err != nil {
		return MountRecord{}, err
	}
	removed, _, err := RemoveMount(ctx, db, uid, opts)
	return removed, err
}

// umountAppliedTarget 执行 APPLIED 记录的物理卸载效应(仅步骤 1-3;
// 撤条归 RemoveMount)。挂载在别处/多挂载点/不可观察一律 typed 拒绝
// ——卸载腿对"设备此刻挂在哪"不猜,拒绝即零效应。coMountedRefs 见
// DetachMount(聚合成员集;单盘链零传参零漂移)。
func umountAppliedTarget(ctx context.Context, opts MountApplyOptions, rec MountRecord, coMountedRefs ...string) error {
	target, err := probeRecordWithOpts(ctx, opts, rec, coMountedRefs...)
	switch {
	case err == nil:
		if target.MountPoint != rec.MountPoint {
			return errs.E(CodeMountTargetUnresolved,
				fmt.Sprintf("device %s currently mounts at %s, not the recorded %s", rec.Device, target.MountPoint, rec.MountPoint),
				"reason", ReasonMountTargetMismatch)
		}
	case isMountTargetNoEvidence(err):
		// 未挂载:umount 无活可干(helper 门对非挂载点 umount 按
		// 调用方 bug 拒),幂等跳过。
		return nil
	default:
		return err // 歧义/不可观察/权限:fail-closed 逐字拒绝。
	}
	if _, err := opts.Caller.Call(ctx, helper.ActionUmount, helper.UmountPayload{Target: rec.MountPoint}); err != nil {
		// 效应已尝试即宣告世界变更(与 applyMountEffect 的退休缝同规,
		// naslo-26k:挂载证据的退场与登场对称)。
		opts.Stale.ForceRefresh()
		return fmt.Errorf("storage: detach mount %s: umount: %w", rec.UID, err)
	}
	opts.Stale.ForceRefresh()
	// 写后必观察:重探针必须证明挂载证据缺席;证据仍在(或观察面自身
	// 失灵)都不放行。证据腿与进场同款(fuse.mergerfs 记录走
	// mountpoint+source 腿)。
	if _, err := probeRecordWithOpts(ctx, opts, rec, coMountedRefs...); err == nil {
		return errs.E(CodeMountTargetUnresolved,
			fmt.Sprintf("umount of %s answered but the mount table still shows evidence for device %s", rec.MountPoint, rec.Device),
			"reason", ReasonMountStillMounted)
	} else if !isMountTargetNoEvidence(err) {
		return err
	}
	return nil
}

// GetMountRecord 按稳定 UID 读一行;缺席 = typed NOT_FOUND。
func GetMountRecord(ctx context.Context, db ControlDB, uid string) (MountRecord, error) {
	var out MountRecord
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getMountRecordTx(ctx, q, uid)
		return err
	})
	return out, err
}

// ListMountRecords 列出全部挂载记录(created_at、id 排序;台账消费方
// 按状态投影)。
func ListMountRecords(ctx context.Context, db ControlDB) ([]MountRecord, error) {
	var out []MountRecord
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListMountRecords(ctx)
		if err != nil {
			return fmt.Errorf("storage: list mount records: %w", err)
		}
		for _, row := range rows {
			rec, err := mountRecordFromValues(row.Uid, row.SpaceID, row.Device, row.MountPoint, row.FsType,
				row.Options, row.State, row.BackupPath, row.CreatedAt, row.UpdatedAt)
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

// probeWithOpts 以 opts 的注入缝执行设备→挂载点探针(零全局态;
// 缝缺省落 os 生产实现)。
func probeWithOpts(ctx context.Context, opts MountApplyOptions, device string, coMountedRefs ...string) (MountTarget, error) {
	probe := &mountProbe{Reader: opts.Reader}
	lstat := opts.LstatDevice
	if lstat == nil {
		lstat = os.Lstat
	}
	stat := opts.StatTarget
	if stat == nil {
		stat = os.Stat
	}
	return probe.ProbeDeviceMountTarget(ctx, device, lstat, stat, coMountedRefs...)
}

// probeMergerfsWithOpts 是 fuse.mergerfs 记录的挂载证据腿(naslo-bene):
// 分支表(冒号连接的目录路径)不是块设备,devNumber 探针必然无证据
// (resolveDevNumber 对目录与合成词形拒)——mergerfs 的挂载证据按
// 「fstype=fuse.mergerfs + 挂载点」观察(2026-10-06/16 实机钉死:默认
// source 是内部序号、设 fsname= 才换写,挂载表不可见分支),再以记录
// 选项里的 fsname 与挂载表 source 逐字比对(身份换写是产品铸造词的
// 读回面)。四拒码同表复用:无证据/歧义/不可观察/权限;身份漂移按
// MISMATCH 拒(挂的是别的聚合,不是记录声明的那个)。
func probeMergerfsWithOpts(ctx context.Context, opts MountApplyOptions, rec MountRecord) (MountTarget, error) {
	if opts.Reader == nil {
		return MountTarget{}, errs.E(errs.CodeSchemaInvalid, "mount probe requires a mount table reader", "field", "Reader")
	}
	raw, err := opts.Reader.ReadMountTable(ctx)
	if err != nil {
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetUnobservable,
			"mount table unreadable: %v", err)
	}
	// fsname 提取自记录选项(创建链写入的产品词形;缺席 = 无身份可核,
	// 只按 fstype+挂载点判定)。
	fsname := ""
	for _, opt := range strings.Split(rec.Options, ",") {
		if v, ok := strings.CutPrefix(opt, "fsname="); ok {
			fsname = v
		}
	}
	matches := 0
	source := ""
	devNumber := ""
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
		// 边界守卫钉到 sep+2(与 mergerfs/remotemount/mountprobe 三个同族
		// 解析器同形):行以 fstype 收尾(分隔符后无 source 字段)是畸形
		// 观察噪声,跳过,绝不越界(naslo-d3xmz)。
		if sep < 0 || sep+2 >= len(fields) || fields[sep+1] != MergerfsFSType {
			continue
		}
		if unescapeMountField(fields[4]) != rec.MountPoint {
			continue
		}
		matches++
		source = unescapeMountField(fields[sep+2])
		devNumber = fields[2]
	}
	switch matches {
	case 0:
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetNoEvidence,
			"no %s entry mounts at %s", MergerfsFSType, rec.MountPoint)
	case 1:
	default:
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetAmbiguous,
			"%d %s entries mount at %s; refusing to pick one", matches, MergerfsFSType, rec.MountPoint)
	}
	if fsname != "" && source != fsname {
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetMismatch,
			"fuse.mergerfs entry at %s carries source %q, not the recorded identity %q", rec.MountPoint, source, fsname)
	}
	// 观察腿的最后一站:挂载点本身必须可 stat(与设备探针同规;表说
	// 挂着而文件系统上看不到,是观察互斥;权限挡下是权限类别)。
	stat := opts.StatTarget
	if stat == nil {
		stat = os.Stat
	}
	fi, err := stat(rec.MountPoint)
	if err != nil {
		if isPermissionError(err) {
			return MountTarget{}, mountTargetRefuse(ReasonMountTargetPermission,
				"mount point %s cannot be observed: %v", rec.MountPoint, err)
		}
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetUnobservable,
			"mount point %s is not observable (%v): the mount table and the filesystem disagree", rec.MountPoint, err)
	}
	if !fi.IsDir() {
		return MountTarget{}, mountTargetRefuse(ReasonMountTargetUnobservable,
			"mount point %s is not a directory (%s)", rec.MountPoint, fi.Mode())
	}
	return MountTarget{DeviceRef: rec.Device, DevNumber: devNumber,
		MountPoint: rec.MountPoint, FSType: MergerfsFSType}, nil
}

// probeRecordWithOpts 按记录的文件系统类型选证据腿:fuse.mergerfs 走
// mountpoint+source 腿(分支表不是块设备,devNumber 探针必然无证据;
// coMountedRefs 是聚合成员盘引用,对分支表无意义,不进该腿),
// 其余走既有设备号腿(成员集随转,语义不变)。
func probeRecordWithOpts(ctx context.Context, opts MountApplyOptions, rec MountRecord, coMountedRefs ...string) (MountTarget, error) {
	if rec.FSType == MergerfsFSType {
		return probeMergerfsWithOpts(ctx, opts, rec)
	}
	return probeWithOpts(ctx, opts, rec.Device, coMountedRefs...)
}

// normalizeMountOptions 冻结选项串形态:空 → "defaults";去首尾空白,
// 逗号拆分的每个 token 必须过 fstab 封闭词表(helper.FstabOptionAllowed
// ——与落盘同一词表,域侧先验,命令面再钉),按输入顺序重组为
// 逗号串(选项顺序是 fstab 语义的一部分)。
func normalizeMountOptions(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "defaults", nil
	}
	parts := strings.Split(raw, ",")
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if !helper.FstabOptionAllowed(part) {
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("mount option %q is outside the fstab closed vocabulary", part), "field", "options")
		}
		normalized = append(normalized, part)
	}
	return strings.Join(normalized, ","), nil
}

// splitMountOptions 把存储的选项串拆回 token 列表("defaults" →
// ["defaults"];空串 = 历史空值,补 defaults)。
func splitMountOptions(stored string) ([]string, error) {
	if stored == "" {
		return []string{"defaults"}, nil
	}
	parts := strings.Split(stored, ",")
	for _, part := range parts {
		if !helper.FstabOptionAllowed(part) {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("stored mount option %q is outside the fstab closed vocabulary", part), "field", "options")
		}
	}
	return parts, nil
}

// getMountRecordTx 经任意 querier 读一行;缺席 = typed NOT_FOUND。
func getMountRecordTx(ctx context.Context, q sqlite.Querier, uid string) (MountRecord, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetMountRecord(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return MountRecord{}, errs.E(errs.CodeNotFound, "mount record not found")
	}
	if err != nil {
		return MountRecord{}, fmt.Errorf("storage: get mount record: %w", err)
	}
	return mountRecordFromValues(row.Uid, row.SpaceID, row.Device, row.MountPoint, row.FsType,
		row.Options, row.State, row.BackupPath, row.CreatedAt, row.UpdatedAt)
}

// mountRecordFromValues 显式映射生成查询的列;存储时间戳不可解析 = 行损坏。
func mountRecordFromValues(uid, spaceID, device, mountPoint, fsType, options, state, backupPath, created, updated string) (MountRecord, error) {
	r := MountRecord{UID: uid, SpaceID: spaceID, Device: device, MountPoint: mountPoint,
		FSType: fsType, Options: options, State: state, BackupPath: backupPath}
	var err error
	if r.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return MountRecord{}, errsInternal(fmt.Sprintf("storage: mount record %s has corrupt created_at %q", r.UID, created))
	}
	if r.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return MountRecord{}, errsInternal(fmt.Sprintf("storage: mount record %s has corrupt updated_at %q", r.UID, updated))
	}
	return r, nil
}

func sameMountRecord(want, got MountRecord) bool {
	return want.UID == got.UID && want.SpaceID == got.SpaceID && want.Device == got.Device &&
		want.MountPoint == got.MountPoint && want.FSType == got.FSType && want.Options == got.Options &&
		want.State == got.State && want.BackupPath == got.BackupPath &&
		want.CreatedAt.Equal(got.CreatedAt) && want.UpdatedAt.Equal(got.UpdatedAt)
}

// mountLifecycleConflict 构造对非预期状态记录的迁移拒绝(typed
// OPERATION_IN_PROGRESS 词形:动词 + 当前状态,不静默改写)。
func mountLifecycleConflict(rec MountRecord, verb string) error {
	return errs.E(errs.CodeOperationInProgress,
		fmt.Sprintf("mount record %s is %s: %s expects %s", rec.UID, rec.State, verb, expectedStateFor(verb)),
		"uid", rec.UID, "state", rec.State)
}

// expectedStateFor 给出各动词要求的源状态(与状态机注释同源)。
func expectedStateFor(verb string) string {
	switch verb {
	case "settle", "retire":
		return MountStatePending
	case "remove", "detach":
		return MountStateApplied
	default:
		return MountStatePending
	}
}

// normalizeMountPath 冻结挂载点形态(与设备引用同一词形纪律:
// TrimSpace、绝对路径、Clean)。这是全域共享的形态词形——migration 暂挂
// 点与既有绑定路径(外部纳管空间可合法挂在 /mnt 等任意绝对路径)都经
// 它;产品创建面的挂载根钉扎在 normalizeSpaceMountPath。
func normalizeMountPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "mount point must not be empty", "field", "mountPoint")
	}
	if !filepath.IsAbs(path) {
		return "", errs.E(errs.CodeSchemaInvalid, "mount point must be an absolute path", "field", "mountPoint", "mountPoint", path)
	}
	return filepath.Clean(path), nil
}

// DefaultSpacesMountRoot 是产品空间挂载根:产品创建的空间一律落在
// <root>/<name> 之下(前端派生式 /srv/spaces/<name> 的域面锚)。这是
// 产品词形,不是部署配置——装配留空即得默认,不为它发明配置面。
const DefaultSpacesMountRoot = "/srv/spaces"

// spacesMountRoot 解析创建面的挂载根:选项字段空 = 产品默认;显式非空
// 必须是绝对路径(装配错误 typed 拒,不猜)。
func spacesMountRoot(opts MountApplyOptions) (string, error) {
	root := strings.TrimSpace(opts.SpacesMountRoot)
	if root == "" {
		return DefaultSpacesMountRoot, nil
	}
	if !filepath.IsAbs(root) {
		return "", errs.E(errs.CodeSchemaInvalid,
			"spaces mount root must be an absolute path", "field", "SpacesMountRoot", "SpacesMountRoot", root)
	}
	return filepath.Clean(root), nil
}

// normalizeSpaceMountPath 是产品创建面的挂载点词形:normalizeMountPath
// 的形态之外,再钉「严格在挂载根内」——Clean 后等于根或位于根外一律
// typed SCHEMA_INVALID(naslo-fe1p:/srv/spaces/../etc 这类穿越提交在
// 任何观察消费/破坏性效应之前拒绝;API 直调不得绕过前端 ar8u 的 UI
// 准入)。
func normalizeSpaceMountPath(path, root string) (string, error) {
	clean, err := normalizeMountPath(path)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(clean, root+"/") {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mount point %q must stay strictly inside the spaces mount root %s", clean, root),
			"field", "mountPoint", "mountPoint", clean)
	}
	return clean, nil
}

// requireDisjointMountPaths 钉两条挂载路径互为不相交的根:相等,或一方
// 严格位于另一方之内(Clean 后仍带对方前缀)都算重叠,typed
// SCHEMA_INVALID。两侧都假定已过 normalizeMountPath(绝对路径、Clean,
// 无尾随斜杠)。迁移暂挂点与产品挂载点用它互斥(naslo-lgec,照创建面
// normalizeSpaceMountPath 的前缀钉法):嵌套的两条挂载子树让复制读窗
// 读到自己的写入、也让写入窗口「先卸源再挂目标」的语义失去意义——
// 两根必须互不包含。
func requireDisjointMountPaths(a, b string) error {
	if a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mount points %s and %s overlap: the staging mount must be a disjoint root from the product mount point; nesting them defeats the write window", a, b),
			"field", "stagingMountPoint", "stagingMountPoint", a)
	}
	return nil
}
