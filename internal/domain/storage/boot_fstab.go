package storage

// boot_fstab.go — fstab 族挂载意图的 boot 对账腿(naslo-vxb3)。
//
// 缺陷面(票面):创建链事务落 PENDING 挂载意图后事务外 SettleMount;
// 失败/结果不明时台账注释承诺「PENDING 意图可通过 SettleMount 明确恢复」,
// 但修前 API 面与 boot 对账面均无重入口——重试整条 create 被
// mount_records_active 部分唯一索引挡死,DeleteSpace 被活跃挂载腿永久
// 阻塞,PENDING 行对 FORMAT 动词持续计为引用且无解除手段;最坏窗
// (fstab.add 实际落盘而应答丢失)下无主 fstab 行每次 boot 自动挂载。
//
// 本腿对齐 zfs 族先例(ZFSBootReconciler,boot_zfs.go;§9「重启由
// 各领域清点自己的未完成工作」):boot 时枚举 PENDING 挂载记录逐行
// 对账,把承诺的恢复面变成可达。逐行链序:
//
//	(1) 挂载观察(与 SettleMount 同一探针缝,证据腿按记录类型分派):
//	    已挂载 → SettleMount 补结算(台账与 fstab 一致收口到 APPLIED;
//	    挂载证据在场时挂载效应不重发,fstab.add 幂等补条)。
//	(2) 证据缺席(设备未挂载/设备引用缺席,探针 NO_EVIDENCE)→ 按
//	    两组读回事实分流:
//	    a. fstab 条目在场 + 设备引用在场:意图仍可实现 → SettleMount
//	      重试(其证据缺席分支补挂载效应——这是台账注释承诺的显式
//	      恢复,绝不在设备在场时撤它的产品条目)。
//	    b. fstab 条目在场 + 设备引用可证明缺席(fs.ErrNotExist):意图
//	      永不可达且行是无主足迹(每次 boot 自动挂载失败)→
//	      RetirePendingMount 撤条收口(撤无主行 + CAS REMOVED,引用腿
//	      随之解除)。
//	    c. fstab 条目缺席 + 设备引用可证明缺席:AbandonMount 的
//	      「fstab 从未被触碰」前提已由读回证明,零效应关闭意图。
//	    d. fstab 条目缺席 + 设备引用在场:SettleMount 重试(补挂载
//	      效应 + fstab.add)。
//	(3) 其余探针拒绝(歧义/不可观察/权限)与 fstab 读不出:fail-closed
//	    逐字拒绝,行保持 PENDING。
//
// 设备引用在场性按 opts.LstatDevice 判定(与探针同一缝):ErrNotExist
// 是可证明缺席,其余错误 = 不可观察(fail-closed,纪律 5)。fuse.
// mergerfs 记录的 device 字段是分支表词形,不是可 lstat 的单一引用
// ——缺席判定无证据腿,恒按「在场」分流到结算重试腿如实拒绝
// (mountpersist.go SettleMount 的 mergerfs 分支拒绝词)。
//
// 逐行拒绝不阻断其余行(每行是独立空间的事实);观察通道类失败除外
// (naslo-mbln7):通道失灵是本轮对账的环境事实,不是任何一行的独立事实
// ——立即停轮,其余行原态保持,假死宿主下的启动延迟上界 ≈ 一个观察预算
// 而不是行数 × 预算。台账读取失败 = 观察通道失灵,整体 typed 上抛(不当
// 作空台账)。结局词汇与 ZFSBoot 同构(SETTLED/REFUSED 之外按本域收口动
// 词增设 RETIRED/ABANDONED),报告消费方(装配 Start 腿)按词留痕。

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// boot 对账逐行结局词汇(封闭;报告消费方按词投影,不解读错误以外的
// 事实)。
const (
	// FstabBootRowSettled:PENDING 行经 SettleMount 补结算/重试收口到
	// APPLIED(挂载与 fstab 两半事实都由动词自身闭合)。
	FstabBootRowSettled = "SETTLED"
	// FstabBootRowRetired:无主 fstab 行撤条收口(fstab 条目在场 +
	// 设备可证明缺席,RetirePendingMount)。
	FstabBootRowRetired = "RETIRED"
	// FstabBootRowAbandoned:零足迹意图关闭(fstab 条目缺席 + 设备
	// 可证明缺席,AbandonMount 的前提已由读回证明)。
	FstabBootRowAbandoned = "ABANDONED"
	// FstabBootRowRefused:typed 拒绝(探针/ fstab 观察/动词自身的
	// 拒绝词),行保持 PENDING;Err 携带 typed 拒绝逐字。
	FstabBootRowRefused = "REFUSED"
)

// FstabBootRowReport 是一条记录的对账结局(拒绝逐字携带,显式呈现)。
type FstabBootRowReport struct {
	Record  MountRecord
	Outcome string
	// Err 是 typed 拒绝原文(SETTLED/RETIRED/ABANDONED 为 nil)。
	Err error
}

// FstabBootReport 是一次 boot 对账的完整事实(逐行;消费方按词留痕)。
type FstabBootReport struct {
	Rows []FstabBootRowReport
}

// Facts 数结局事实总数(0 = 无事发生的安静 boot)。
func (r FstabBootReport) Facts() int { return len(r.Rows) }

// Count 数某结局词的行数。
func (r FstabBootReport) Count(outcome string) int {
	n := 0
	for _, row := range r.Rows {
		if row.Outcome == outcome {
			n++
		}
	}
	return n
}

// FstabBootReconciler 编排 fstab 族挂载台账的 boot 对账。端口构造期
// fail-closed(纪律 7);台账读取失败 = 通道失灵,整体 typed 上抛
// (不当作空台账)。
type FstabBootReconciler struct {
	db    ControlDB
	mount MountApplyOptions
}

// NewFstabBootReconciler 装配 boot 对账器;db 缺席或挂载参数不完整是
// 部署错误,typed 拒绝(探针/命令面/退休缝全部随 MountApplyOptions 注入,
// 与 SettleMount 同一形态)。
func NewFstabBootReconciler(db ControlDB, mount MountApplyOptions) (*FstabBootReconciler, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: fstab boot reconciler requires the control db")
	}
	if err := mount.validate(); err != nil {
		return nil, err
	}
	return &FstabBootReconciler{db: db, mount: mount}, nil
}

// Reconcile 枚举全部挂载记录,对 PENDING 行逐行对账(APPLIED/REMOVED
// 不在对账面:APPLIED 是台账与 fstab 的既成一致,REMOVED 是终态死信;
// fstab 族对 APPLIED 行没有降级动词——boot 不发明它)。逐行拒绝不阻断
// 其余行;观察通道类失败立即停轮(naslo-mbln7:其余行只会撞同一通道,
// 每行再耗一个预算——行原态保持,下次 boot 再对账);台账读取失败整体
// 上抛。
func (r *FstabBootReconciler) Reconcile(ctx context.Context) (FstabBootReport, error) {
	records, err := ListMountRecords(ctx, r.db)
	if err != nil {
		return FstabBootReport{}, err
	}
	report := FstabBootReport{}
	for _, rec := range records {
		if rec.State != MountStatePending {
			continue
		}
		row := r.reconcileRow(ctx, rec)
		report.Rows = append(report.Rows, row)
		if isObservationChannelFailure(row.Err) {
			log.Printf("storage: fstab boot reconcile stopped at %s: the observation channel is unavailable (%v); the remaining rows keep their states until the next boot",
				rec.UID, row.Err)
			break
		}
	}
	return report, nil
}

// isObservationChannelFailure 判定一次行对账的拒绝是否观察通道类失败
// (naslo-mbln7):typed 通道词(SERVER_BUSY=证据通道暂不可用/DEPENDENCY_
// BLOCKED=依赖缺席/OPERATION_UNCERTAIN=呼叫已发出通道失灵——boot 对账
// 的效应腿经同一通道,假死宿主下同样只该付一次代价)与探针/fstab 的
// 「不可观察」折叠词(CodeMountTargetUnresolved 的 UNOBSERVABLE/FSTAB_
// UNREADABLE reason——折叠用 %v 不保留错误链,通道事实按 reason 识别,
// 纪律 5:读不到不是「没有」)。行级事实词(缺席观察/歧义/权限/身份
// 冲突)不在此类,不阻断其余行(每行是独立空间的事实)。
func isObservationChannelFailure(err error) bool {
	if err == nil {
		return false
	}
	if errs.Is(err, errs.CodeServerBusy) ||
		errs.Is(err, errs.CodeDependencyBlocked) ||
		errs.Is(err, errs.CodeOperationUncertain) {
		return true
	}
	var e *errs.Error
	if errors.As(err, &e) && e.Code == CodeMountTargetUnresolved {
		switch e.Details["reason"] {
		case ReasonMountTargetUnobservable, helper.ReasonFstabUnreadable:
			return true
		}
	}
	return false
}

// reconcileRow 跑单行的 (1)挂载观察→(2)读回事实分流→(3)收口 链;
// 任何 typed 拒绝 = 行保持 PENDING + 结局逐字携带(绝不盲 CAS)。
func (r *FstabBootReconciler) reconcileRow(ctx context.Context, rec MountRecord) FstabBootRowReport {
	_, probeErr := probeRecordWithOpts(ctx, r.mount, rec)
	switch {
	case probeErr == nil:
		// (1) 已挂载:补结算(挂载点一致性、fstab 腿、CAS 全由动词
		// 自身闭合;挂载点漂移时 SettleMount 按其一致性比对拒绝)。
		return r.settleRow(ctx, rec)
	case isMountTargetNoEvidence(probeErr):
		return r.reconcileAbsentEvidence(ctx, rec)
	default:
		// (3) 歧义/不可观察/权限:fail-closed 逐字拒绝(SettleMount
		// 的证据缺席分支只补得了「未挂载」,补不了这些)。
		return fstabBootRefused(rec, probeErr)
	}
}

// reconcileAbsentEvidence 是 (2) 证据缺席分流:fstab 读回事实 × 设备
// 引用在场性决定收口方向(文件头 a-d 四腿)。
func (r *FstabBootReconciler) reconcileAbsentEvidence(ctx context.Context, rec MountRecord) FstabBootRowReport {
	linePresent, err := observeFstabHasEntry(ctx, r.mount, rec)
	if err != nil {
		// fstab 读不出 = 观察通道失灵:行保持 PENDING(fail-closed,
		// 纪律 5——读不到不是「没有条」)。
		return fstabBootRefused(rec, err)
	}
	present, err := r.deviceRefPresent(rec)
	if err != nil {
		return fstabBootRefused(rec, err)
	}
	if present {
		// 意图仍可实现(条目在场与否都交结算重试:在场 = fstab.add
		// 幂等补条,缺席 = 正常落条)——设备在场的活意图绝不被收口。
		return r.settleRow(ctx, rec)
	}
	if linePresent {
		// 无主 fstab 行 + 意图永不可达:撤条收口(引用腿随之解除)。
		retired, _, err := RetirePendingMount(ctx, r.db, rec.UID, r.mount)
		if err != nil {
			return fstabBootRefused(rec, err)
		}
		return FstabBootRowReport{Record: retired, Outcome: FstabBootRowRetired}
	}
	// 零足迹 + 意图永不可达:AbandonMount 的前提已由读回证明,零效应
	// 关闭(没有条可撤,撤条腿零调用)。
	abandoned, err := AbandonMount(ctx, r.db, rec.UID)
	if err != nil {
		return fstabBootRefused(rec, err)
	}
	return FstabBootRowReport{Record: abandoned, Outcome: FstabBootRowAbandoned}
}

// settleRow 是补结算/结算重试腿:域动词 SettleMount 原样驱动(探针 →
// 缺席补挂载效应 → fstab.add → CAS),拒绝逐字携带,行保持 PENDING。
func (r *FstabBootReconciler) settleRow(ctx context.Context, rec MountRecord) FstabBootRowReport {
	settled, _, err := SettleMount(ctx, r.db, rec.UID, r.mount)
	if err != nil {
		return fstabBootRefused(rec, err)
	}
	return FstabBootRowReport{Record: settled, Outcome: FstabBootRowSettled}
}

// deviceRefPresent 判定记录的设备引用在场性:ErrNotExist = 可证明
// 缺席;其余错误 = 不可观察(fail-closed)。fuse.mergerfs 记录的
// device 是分支表词形,缺席判定无证据腿——恒按「在场」交结算重试腿
// 如实拒绝(不猜缺席,纪律 5)。
func (r *FstabBootReconciler) deviceRefPresent(rec MountRecord) (bool, error) {
	if rec.FSType == MergerfsFSType {
		return true, nil
	}
	lstat := r.mount.LstatDevice
	if lstat == nil {
		lstat = os.Lstat
	}
	if _, err := lstat(rec.Device); err == nil {
		return true, nil
	} else if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else {
		return false, err
	}
}

// fstabBootRefused 折成拒绝结局(行保持 PENDING,typed 拒绝逐字)。
func fstabBootRefused(rec MountRecord, err error) FstabBootRowReport {
	return FstabBootRowReport{Record: rec, Outcome: FstabBootRowRefused, Err: err}
}
