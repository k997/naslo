package zfs

// 动词编排面:建池/导入/导出/销毁/数据集/快照/scrub/配额,带三态诚实
// 与同池串行(意图+原生态双检)。
//
//   - 意图腿:进程内按池 GUID 的在途操作登记(占用中 typed POOL_BUSY——
//     重复请求不是可自动重试项,先让在途操作收口);建池尚未有 GUID,按
//     名字登记,效应落定后即让位(GUID 是之后的串行键)。
//   - 原生态腿:效应前重读池 GUID(与锁键/期望比对——名同非同一)与
//     池状态(scan/trim 进行中 typed 拒绝)。内核不串行 scrub↔replace
//     (行为证据:旧仓 §34.3-2,replace 会静默顶掉进行中的 scrub),
//     产品串行必须双检;原生状态读不出 = 串行证明不了,fail-closed 拒绝。
//   - 核验后提交:建池/导入/快照/配额的收据都带读回核验(读回证明不了
//     = OPERATION_UNCERTAIN,绝不结算,绝不二次效应,纪律 1/4)。
//   - 销毁确认:请求必须携带新鲜观察读回的池 GUID(CONFIRM_GUID),与
//     当场重读不符 typed POOL_IDENTITY_MISMATCH(预览→确认,与仓库
//     格式化/销毁闸同一精神);gone 复核 = 销毁后身份读失败;销毁不承诺
//     擦除,成员盘再利用前必须重新观察。
//
// 变更效应的失败分类:executil typed 错误(kill/未注册等)原样上抛;
// 观测到的非零退出 = 内核的确定性拒绝(typed DEPENDENCY_BLOCKED 带
// stderr 首行,不重试,纪律 6)。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 本面 wire 错误码:同池串行占用与池身份不符。全部 409 + Blocked:
// 拒绝是决策不是传输错误。
const (
	// CodePoolBusy:同池存在在途操作,或原生后台任务进行中。
	CodePoolBusy errs.Code = "POOL_BUSY"
	// CodePoolIdentityMismatch:名字背后的池与期望 GUID 不符(名同非同一)。
	CodePoolIdentityMismatch errs.Code = "POOL_IDENTITY_MISMATCH"
)

// 同池串行与 fence 的 typed reason 词汇(UPPER_SNAKE,details["reason"]
// 逐字上屏)。
const (
	ReasonPoolOpInFlight          = "POOL_OP_IN_FLIGHT"
	ReasonNativeMaintenanceBusy   = "NATIVE_MAINTENANCE_BUSY"
	ReasonNativeStateUnreadable   = "NATIVE_STATE_UNREADABLE"
	ReasonConfirmGUIDRequired     = "CONFIRM_GUID_REQUIRED"
	ReasonImportFenceBroken       = "IMPORT_FENCE_BROKEN"
	ReasonMountTargetShadows      = "MOUNT_TARGET_SHADOWS"
	ReasonPoolAlreadyImported     = "POOL_ALREADY_IMPORTED"
	ReasonPoolAlreadyExists       = "POOL_ALREADY_EXISTS"
	ReasonGUIDUnproven            = "GUID_UNPROVEN"
	ReasonPropertyReadbackDrift   = "PROPERTY_READBACK_DRIFT"
	ReasonScrubAcceptanceUnproven = "SCRUB_ACCEPTANCE_UNPROVEN"
)

func init() {
	errs.Declare(CodePoolBusy)
	errs.Define(CodePoolBusy, http.StatusConflict, errs.Blocked)
	errs.Declare(CodePoolIdentityMismatch)
	errs.Define(CodePoolIdentityMismatch, http.StatusConflict, errs.Blocked)
}

// PoolSerial 是同池串行的意图腿:进程内按键(GUID;建池用名字)的在途
// 操作登记。零值不可用——经 NewPoolSerial 构造。
type PoolSerial struct {
	mu   sync.Mutex
	busy map[string]bool
}

// NewPoolSerial 构造串行面。
func NewPoolSerial() *PoolSerial { return &PoolSerial{busy: map[string]bool{}} }

// Begin 登记在途操作;键已占用时 typed POOL_BUSY。返回的 release 让出
// 占用(幂等)。
func (s *PoolSerial) Begin(key string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[key] {
		return nil, errs.E(CodePoolBusy,
			fmt.Sprintf("zfs: an operation on pool %q is already in flight; settle it before retrying", key),
			"reason", ReasonPoolOpInFlight, "poolKey", key)
	}
	s.busy[key] = true
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.busy, key)
		})
	}, nil
}

// cmdRunner 是效应执行缝(生产 = executil.Run;测试注入替身)。
type cmdRunner func(ctx context.Context, class string, args []string) (executil.Result, error)

// cmdRunnerConfirmed 是携带内容确认半边的效应执行缝(naslo-hqxve):销毁
// 类的通道投递把域面已确认的对象身份带进通道 payload——helper 在 spawn
// 前独立核对(内容身份前门;disk.wipe 的写前 FSUUID 匹配门同担保强度)。
type cmdRunnerConfirmed func(ctx context.Context, class string, args []string, confirm string) (executil.Result, error)

func execRun(ctx context.Context, class string, args []string) (executil.Result, error) {
	return executil.Run(ctx, class, args, nil)
}

// ConfirmChannel 是通道化装配必须满足的第二接口(naslo-hqxve):实现
// EffectChannel 的通道还必须能把确认半边送进 helper payload,否则销毁类
// 在 helper 侧没有内容身份前门——装配期 typed 拒绝(能力不完整就拒绝,
// 不静默降级)。
type ConfirmChannel interface {
	RunClassConfirmed(ctx context.Context, class string, args []string, confirm string) (executil.Result, error)
}

// Ops 是本 Provider 的动词面。全部依赖构造期注入,零全局状态。
type Ops struct {
	run    cmdRunner
	serial *PoolSerial
	now    func() time.Time
	// runConfirmed 是内容确认半边的执行缝(naslo-hqxve;nil = 进程内
	// executil 面——执行面就是本进程,不存在被攻破 Manager 直呼 helper
	// 的通道,销毁的确认门留在域面预检;通道化装配经 ConfirmChannel 注
	// 入,销毁类投递必携确认半边)。
	runConfirmed cmdRunnerConfirmed
	// mounts 是挂载表读取端(zfs mount 的 S8 目标探针消费它——原生
	// `zfs mount` 会盲挂并遮蔽占位内容,行为证据见包注释)。
	mounts storage.MountTableReader
	// lstat/readDir 是目标存在性探针缝(测试注入)。
	lstat   func(string) (os.FileInfo, error)
	readDir func(string) ([]os.DirEntry, error)
	// absenceWording 是池身份读的 stderr 缺席词形判定缝(naslo-b4p6d;
	// nil = 生产判定 observedPoolAbsence)。测试按词形边界驱动三态;
	// 生产装配不注入——词形常量集中在 absenceWordings 一处。
	absenceWording func(stderr []byte) bool
}

// NewOps 装配动词面(进程内直跑;测试与特权身份合法的部署用);deps
// 缺席是部署错误,typed 拒绝。
func NewOps(mounts storage.MountTableReader) (*Ops, error) {
	return newOps(execRun, mounts)
}

// NewOpsVia 装配经受控通道投递的动词面(naslo-bene ZFS 放行腿;生产 =
// helperAggChannel——建池/数据集动词以 root 执行,生产身份 naslo 非
// root 对成员盘 open 即 EACCES,naslo-n1fi 法系;执行端与 argv 白名单
// 单源,通道动作类规格从 executil 编译期注册表取用)。
func NewOpsVia(ch EffectChannel, mounts storage.MountTableReader) (*Ops, error) {
	if ch == nil {
		return nil, errs.E(errs.CodeInternal, "zfs: ops via channel require the effect channel")
	}
	ops, err := newOps(ch.RunClass, mounts)
	if err != nil {
		return nil, err
	}
	if err := attachConfirmChannel(ops, ch); err != nil {
		return nil, err
	}
	return ops, nil
}

// attachConfirmChannel 是通道化装配的确认半边接线(naslo-hqxve):通道
// 必须实现 ConfirmChannel,否则销毁类投递无法携带内容身份,helper 侧的
// 前门无从核对——typed 拒绝装配(能力不完整就拒绝,纪律 7)。
func attachConfirmChannel(ops *Ops, ch EffectChannel) error {
	cc, ok := ch.(ConfirmChannel)
	if !ok {
		return errs.E(errs.CodeInternal,
			"zfs: ops via channel require a confirm-carrying channel (RunClassConfirmed); the destroy verb must ship the confirmed pool GUID to the helper's content-identity front door (naslo-hqxve)")
	}
	ops.runConfirmed = cc.RunClassConfirmed
	return nil
}

// NewOpsViaProbes 装配经受控通道投递且目标探针缝显式注入的动词面
// (naslo-rtam 两进程装配):Core 进程与宿主分进程后,S8 目标探针的
// lstat/readDir 若落 Core 进程内 os 实现就看错了世界(进程内默认实现
// 只对合一形态成立);装配把两缝投到宿主观察腿适配,Provider 的 S8 判定
// 与三态结算零改动(效应仍经通道,执行端 argv 白名单单源不变)。任一
// 探针缝缺席是装配错误——半注入的探针只能谎报目标状态,fail-closed。
func NewOpsViaProbes(ch EffectChannel, mounts storage.MountTableReader,
	lstat func(string) (os.FileInfo, error), readDir func(string) ([]os.DirEntry, error)) (*Ops, error) {
	if ch == nil {
		return nil, errs.E(errs.CodeInternal, "zfs: ops via channel require the effect channel")
	}
	if lstat == nil || readDir == nil {
		return nil, errs.E(errs.CodeInternal,
			"zfs: ops via channel with injected probes require both probe seams; a half-injected target probe can only lie about the mount target")
	}
	ops, err := newOps(ch.RunClass, mounts)
	if err != nil {
		return nil, err
	}
	if err := attachConfirmChannel(ops, ch); err != nil {
		return nil, err
	}
	ops.lstat, ops.readDir = lstat, readDir
	return ops, nil
}

func newOps(run cmdRunner, mounts storage.MountTableReader) (*Ops, error) {
	if mounts == nil {
		return nil, errs.E(errs.CodeInternal, "zfs: ops require a mount table reader (the zfs mount target probe cannot fail closed without it)")
	}
	return &Ops{
		run:     run,
		serial:  NewPoolSerial(),
		now:     time.Now,
		mounts:  mounts,
		lstat:   os.Lstat,
		readDir: os.ReadDir,
	}, nil
}

// --- 请求/收据形状 ---

// CreatePoolRequest 是建池请求(布局词 = 域侧冻结白名单;成员 = 稳定
// by-id/by-path 引用;cachefile = 受控路径,产品常量)。
type CreatePoolRequest struct {
	Name      string
	Layout    string // storage.LayoutZFSSingle|ZFSMirror|ZFSRAIDZ2
	Members   []string
	Cachefile string
}

// PoolReceipt 是建池/导入的读回收据(效应对自己的观察)。
type PoolReceipt struct {
	// GUID 是读回的池身份(十进制串)。空 = 效应没有自证——调用方绝不
	// 把这样的效应结算成已创建。
	GUID string
	Name string
	// Members 是请求成员的逐字回显(审计对账)。
	Members []string
}

// ImportPoolRequest 是身份绑定导入请求:名字 + 期望 GUID + 成员白名单 +
// 受控 cachefile(恒 -N,零自动挂载)。从不渲染 -a。
type ImportPoolRequest struct {
	Name         string
	ExpectedGUID string
	Members      []string
	Cachefile    string
}

// DestroyPoolRequest 是销毁请求:ConfirmGUID 是显式确认半边——必须来自
// 新鲜观察(预览),与当场重读比对(确认)。
type DestroyPoolRequest struct {
	Name        string
	ConfirmGUID string
}

// DestroyReceipt 是销毁收据:销毁不承诺擦除,成员盘再利用前必须重新
// 观察本面之外的设备世界(devicecandidate 的池成员签名判定)。实机残留
// 形态(VM 轮 leg9 逐字;testdata/zpool-destroy-wipefs-disk-level.txt):
// 磁盘级 wipefs 只见 GPT/PMBR 分区表,无 zfs_member 词面——zfs 标签在
// -part1 分区内层,磁盘级词面不显示;成员签名判定必须观察到分区层。
type DestroyReceipt struct {
	Name          string
	DestroyedGUID string
}

// DatasetRequest 是数据集创建请求(canmount=noauto + 受控挂载点)。
type DatasetRequest struct {
	Name       string // <pool>/<leaf>
	MountPoint string // 绝对路径
}

// SnapshotRequest 是快照请求(@ 由两字段拼装,永不接受调用方自带 @)。
type SnapshotRequest struct {
	Dataset  string
	Snapshot string
}

// QuotaRequest 是配额请求:LimitBytes nil = 移除(none)。
type QuotaRequest struct {
	Dataset    string
	LimitBytes *int64
}

// --- 事件动词 ---

// CreatePool 建池:域布局闸 → 串行(名字键)→ 原生同名缺席核 → 效应 →
// GUID 读回认账。任何拒绝零效应;效应后读回证明不了 = OPERATION_UNCERTAIN。
func (o *Ops) CreatePool(ctx context.Context, req CreatePoolRequest) (PoolReceipt, error) {
	if err := storage.ValidateRedundantLayout(req.Layout, storage.BackendZFS, len(req.Members)); err != nil {
		return PoolReceipt{}, err
	}
	release, err := o.serial.Begin("create:" + req.Name)
	if err != nil {
		return PoolReceipt{}, err
	}
	defer release()

	// 原生态腿:同名池已存在 = 请求被世界拒绝(效应前 typed 拒,零效应)。
	// 三态:仅「观测到缺席」放行;身份读 transport 错误证明不了缺席,
	// fail-closed 拒绝(refuseNativeBusy 同款)。
	_, absent, err := o.poolGUIDProbe(ctx, req.Name)
	switch {
	case err != nil:
		return PoolReceipt{}, refuseIdentityUnreadable(req.Name, "create", err)
	case !absent:
		return PoolReceipt{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("zfs: pool %q already exists; creation refused", req.Name),
			"reason", ReasonPoolAlreadyExists, "pool", req.Name)
	}

	var args []string
	switch req.Layout {
	case storage.LayoutZFSSingle:
		args, err = poolCreateArgs(req.Name, req.Cachefile, req.Members)
	case storage.LayoutZFSMirror:
		args, err = poolCreateLayoutArgs(req.Name, req.Cachefile, "mirror", req.Members)
	case storage.LayoutZFSRAIDZ2:
		args, err = poolCreateLayoutArgs(req.Name, req.Cachefile, "raidz2", req.Members)
	}
	if err != nil {
		return PoolReceipt{}, err
	}
	if err := o.effect(ctx, ClassPoolCreate, args); err != nil {
		return PoolReceipt{}, err
	}
	guid, err := o.readPoolGUID(ctx, req.Name)
	if err != nil {
		return PoolReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: pool %q create exited 0 but the GUID read-back is unprovable; the effect is not settled", req.Name),
			"reason", ReasonGUIDUnproven, "pool", req.Name, "cause", err.Error())
	}
	return PoolReceipt{GUID: guid, Name: req.Name, Members: append([]string(nil), req.Members...)}, nil
}

// ImportPool 身份绑定导入(恒 -N):串行(期望 GUID 键)→ 已导入核 →
// 效应 → GUID 认账(必须等于期望——名同非同一)→ fence 复核(零数据集
// 挂载)。
func (o *Ops) ImportPool(ctx context.Context, req ImportPoolRequest) (PoolReceipt, error) {
	if strings.TrimSpace(req.ExpectedGUID) == "" {
		return PoolReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"zfs: import requires the expected pool GUID (identity-bound import; a name is never an identity)",
			"field", "expectedGuid")
	}
	release, err := o.serial.Begin("pool:" + req.ExpectedGUID)
	if err != nil {
		return PoolReceipt{}, err
	}
	defer release()

	// 原生态腿:同名池已导入 = 重复导入拒绝(发现≠导入,§4.1)。内核对
	// 重复导入的诚实回答(实机 2.3.9 逐字,VM 轮 leg8;testdata/
	// zpool-import-stderr-forms.txt):cannot import '<name>': a pool with
	// that name already exists——本面在效应前以 GUID 读拒绝,内核 stderr
	// 只是竞态窗内的第二道防线,不作为判据。三态:仅「观测到缺席」放行;
	// 身份读 transport 错误证明不了未导入,fail-closed 拒绝。
	_, absent, err := o.poolGUIDProbe(ctx, req.Name)
	switch {
	case err != nil:
		return PoolReceipt{}, refuseIdentityUnreadable(req.Name, "import", err)
	case !absent:
		return PoolReceipt{}, errs.E(CodePoolBusy,
			fmt.Sprintf("zfs: pool %q is already imported; import refused", req.Name),
			"reason", ReasonPoolAlreadyImported, "pool", req.Name)
	}
	args, err := poolImportArgs(req.Name, req.Cachefile, req.Members)
	if err != nil {
		return PoolReceipt{}, err
	}
	if err := o.effect(ctx, ClassPoolImport, args); err != nil {
		return PoolReceipt{}, err
	}
	guid, err := o.readPoolGUID(ctx, req.Name)
	if err != nil {
		return PoolReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: pool %q import exited 0 but the GUID read-back is unprovable; the effect is not settled", req.Name),
			"reason", ReasonGUIDUnproven, "pool", req.Name, "cause", err.Error())
	}
	if guid != req.ExpectedGUID {
		return PoolReceipt{}, errs.E(CodePoolIdentityMismatch,
			fmt.Sprintf("zfs: imported pool %q carries GUID %s, not the expected %s; refusing to settle a foreign identity", req.Name, guid, req.ExpectedGUID),
			"reason", "GUID_MISMATCH", "pool", req.Name, "expected", req.ExpectedGUID, "observed", guid)
	}
	// fence 复核:-N 导入后任何数据集 mounted=yes(或报告形态异常)都
	// 证明不了「零自动挂载」——效应已发生,UNCERTAIN 交观察收口。
	rep, err := o.datasetFenceReport(ctx, req.Name)
	if err != nil {
		return PoolReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: import fence of pool %q is unprovable; re-observe before any use", req.Name),
			"reason", ReasonImportFenceBroken, "pool", req.Name, "cause", err.Error())
	}
	for _, row := range rep.Rows {
		if row.Mounted == "yes" {
			return PoolReceipt{}, errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("zfs: dataset %q is mounted after a -N import of pool %q; the import fence is broken", row.Name, req.Name),
				"reason", ReasonImportFenceBroken, "pool", req.Name, "dataset", row.Name)
		}
	}
	return PoolReceipt{GUID: guid, Name: req.Name, Members: append([]string(nil), req.Members...)}, nil
}

// ExportPool 受控卸出(导入的逆动词;销毁链的前置)。
func (o *Ops) ExportPool(ctx context.Context, name string) error {
	_, release, err := o.lockByName(ctx, name)
	if err != nil {
		return err
	}
	defer release()
	if err := o.effect(ctx, ClassPoolExport, []string{"export", name}); err != nil {
		return err
	}
	// gone 复核:导出后身份读必须「观测到缺席」(transport 错误证明不了)。
	if err := o.goneVerify(ctx, name); err != nil {
		return err
	}
	return nil
}

// ReadPoolGUID 按池名读池身份(公开只读面;zfs 销毁链预检的身份重验
// 半边——名字是寻址,GUID 才是身份。池缺席 = typed OBSERVATION_STALE,
// 消费方按「证明不了在场」fail-closed)。
func (o *Ops) ReadPoolGUID(ctx context.Context, name string) (string, error) {
	return o.readPoolGUID(ctx, name)
}

// PoolMemberPaths 读池成员盘的稳定引用(销毁链的作用域证据:naslo-yoj9
// —擦除范围必须来自池自身的成员表,不是扫描世界的 zfs_member 猜测)。
// 解析面 ParsePoolMemberPaths(事实面钉实机逐字 golden);零成员解析 =
// typed OBSERVATION_STALE,成员证据不完整即零效应,绝不猜成员。
func (o *Ops) PoolMemberPaths(ctx context.Context, pool string) ([]string, error) {
	res, err := o.run(ctx, ClassPoolStatus, []string{"status", "-j", "--json-int", pool})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("zfs: pool %q member read failed (exit %d): %s", pool, res.ExitCode, firstLine(res.Stderr)),
			"pool", pool)
	}
	paths := ParsePoolMemberPaths(pool, string(res.Stdout))
	if len(paths) == 0 {
		return nil, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("zfs: pool %q status read resolved no disk vdev; the member evidence is incomplete", pool),
			"pool", pool)
	}
	return paths, nil
}

// DestroyPool 销毁(显式确认):确认门 → 串行 → 身份重核 → 原生安静核 →
// 效应(恒 ["destroy", <pool>],无 -f)→ gone 复核。
func (o *Ops) DestroyPool(ctx context.Context, req DestroyPoolRequest) (DestroyReceipt, error) {
	if strings.TrimSpace(req.ConfirmGUID) == "" {
		return DestroyReceipt{}, errs.E(errs.CodePreconditionRequired,
			"zfs: destroy requires confirmGuid read from a fresh pool observation (preview then confirm)",
			"reason", ReasonConfirmGUIDRequired, "field", "confirmGuid")
	}
	release, err := o.serial.Begin("pool:" + req.ConfirmGUID)
	if err != nil {
		return DestroyReceipt{}, err
	}
	defer release()

	// 身份重核:名字背后的池必须就是确认过的那个 GUID。
	guid, err := o.readPoolGUID(ctx, req.Name)
	if err != nil {
		return DestroyReceipt{}, err
	}
	if guid != req.ConfirmGUID {
		return DestroyReceipt{}, errs.E(CodePoolIdentityMismatch,
			fmt.Sprintf("zfs: pool %q carries GUID %s, not the confirmed %s; destroy refused (a name match is never an identity)", req.Name, guid, req.ConfirmGUID),
			"reason", "GUID_MISMATCH", "pool", req.Name, "expected", req.ConfirmGUID, "observed", guid)
	}
	// 原生态腿:后台任务进行中拒绝销毁。
	if err := o.refuseNativeBusy(ctx, req.Name); err != nil {
		return DestroyReceipt{}, err
	}
	// 效应投递(naslo-hqxve):确认半边随 payload 走——通道化装配下 helper
	// 在 spawn destroy 前经只读探针核对本 GUID 与在场池身份,不符/缺席
	// typed 拒绝零 spawn(内容身份前门;域面预检只是上半边)。
	if err := o.effectConfirmed(ctx, ClassPoolDestroy, []string{"destroy", req.Name}, req.ConfirmGUID); err != nil {
		return DestroyReceipt{}, err
	}
	// gone 复核:销毁后身份读必须「观测到缺席」(销毁方向的核验后提交;
	// transport 错误证明不了 gone)。
	if err := o.goneVerify(ctx, req.Name); err != nil {
		return DestroyReceipt{}, err
	}
	return DestroyReceipt{Name: req.Name, DestroyedGUID: guid}, nil
}

// CreateDataset 创建未发布数据集(canmount=noauto fence 随模板落盘)。
func (o *Ops) CreateDataset(ctx context.Context, req DatasetRequest) (string, error) {
	if err := validMountPoint(req.MountPoint); err != nil {
		return "", err
	}
	guid, release, err := o.lockByDatasetPool(ctx, req.Name)
	if err != nil {
		return "", err
	}
	defer release()
	_ = guid
	args := []string{"create", "-o", "canmount=noauto", "-o", "mountpoint=" + req.MountPoint,
		"-o", "sharenfs=off", "-o", "sharesmb=off", "-o", "devices=off",
		"-o", "setuid=off", "-o", "acltype=posix", "-o", "xattr=sa", req.Name}
	if err := o.effect(ctx, ClassDatasetCreate, args); err != nil {
		return "", err
	}
	// fence 读回:canmount 必须就是 noauto(数据集侧 fence 的落盘证明)。
	cm, err := o.datasetProperty(ctx, req.Name, "canmount")
	if err != nil {
		return "", errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: dataset %q create exited 0 but the canmount read-back is unprovable; the effect is not settled", req.Name),
			"reason", ReasonGUIDUnproven, "dataset", req.Name, "cause", err.Error())
	}
	if cm != "noauto" {
		return "", errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: dataset %q reads canmount=%q after create; the noauto fence did not land", req.Name, cm),
			"reason", ReasonPropertyReadbackDrift, "dataset", req.Name, "want", "noauto", "observed", cm)
	}
	return cm, nil
}

// MountDataset 显式挂载数据集(S8 目标探针前置:遮蔽非目录/已有挂载/
// 占位内容的目标是 typed 拒绝,零效应)。目标探针在池锁内、效应前执行
// (含 mountpoint 读):锁外探针与 mount 之间存在竞态窗——本进程内并发
// 已被池锁串行 + 内核二次 mount 拒绝,窗口只剩外部行为者,探针必须离
// 效应最近。写后必观察:mounted=yes 读回认账(exit 0 不是证据,CreatePool
// 的 GUID 读回同法系;mounted 列词面 no/yes,testdata/zfs-list-rows.txt
// 钉 no 侧,词表内无第三词)。
func (o *Ops) MountDataset(ctx context.Context, name string) error {
	_, release, err := o.lockByDatasetPool(ctx, name)
	if err != nil {
		return err
	}
	defer release()
	mp, err := o.datasetProperty(ctx, name, "mountpoint")
	if err != nil {
		return err
	}
	if err := o.probeMountTarget(ctx, mp); err != nil {
		return err
	}
	if err := o.effect(ctx, ClassDatasetMount, []string{"mount", name}); err != nil {
		return err
	}
	// 写后必观察(挂载结算腿的消费契约:调用方按 nil 结算 MOUNTED)。
	mounted, err := o.datasetProperty(ctx, name, "mounted")
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: dataset %q mount exited 0 but the mounted read-back is unprovable; the effect is not settled", name),
			"reason", ReasonGUIDUnproven, "dataset", name, "cause", err.Error())
	}
	if mounted != "yes" {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: dataset %q reads mounted=%q after mount; the effect is not settled", name, mounted),
			"reason", ReasonPropertyReadbackDrift, "dataset", name, "want", "yes", "observed", mounted)
	}
	return nil
}

// UnmountDataset 卸载数据集(无 -f/-l:busy 是内核的诚实回答)。写后
// 必观察(naslo-3a5h):mounted=no 读回认账(exit 0 不是证据),与
// MountDataset 的 mounted=yes 读回对称;读不回或读回仍挂 = typed
// OPERATION_UNCERTAIN,效应不结算。
func (o *Ops) UnmountDataset(ctx context.Context, name string) error {
	_, release, err := o.lockByDatasetPool(ctx, name)
	if err != nil {
		return err
	}
	defer release()
	if err := o.effect(ctx, ClassDatasetUnmount, []string{"unmount", name}); err != nil {
		return err
	}
	// 写后必观察(卸载结算腿:调用方按 nil 结算;mounted 列词面 no/yes,
	// MountDataset 同词表)。
	mounted, err := o.datasetProperty(ctx, name, "mounted")
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: dataset %q unmount exited 0 but the mounted read-back is unprovable; the effect is not settled", name),
			"reason", ReasonGUIDUnproven, "dataset", name, "cause", err.Error())
	}
	if mounted != "no" {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: dataset %q reads mounted=%q after unmount; the effect is not settled", name, mounted),
			"reason", ReasonPropertyReadbackDrift, "dataset", name, "want", "no", "observed", mounted)
	}
	return nil
}

// SnapshotCreate 创建快照;收据 = ds@snap 的 GUID 读回。
// 暂存记账(naslo-3pkb):需求票 naslo-0t4.3(快照;§8.1 快照引擎端口
// 待接 zfs);无生产接线。
func (o *Ops) SnapshotCreate(ctx context.Context, req SnapshotRequest) (string, error) {
	target := req.Dataset + "@" + req.Snapshot
	_, release, err := o.lockByDatasetPool(ctx, req.Dataset)
	if err != nil {
		return "", err
	}
	defer release()
	if err := o.effect(ctx, ClassSnapshotCreate, []string{"snapshot", target}); err != nil {
		return "", err
	}
	guid, err := o.datasetProperty(ctx, target, "guid")
	if err != nil {
		return "", errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: snapshot %s create exited 0 but the GUID read-back is unprovable; the effect is not settled", target),
			"reason", ReasonGUIDUnproven, "target", target, "cause", err.Error())
	}
	return guid, nil
}

// SnapshotDestroy 销毁恰一个 ds@snap(单对象;无 -r/-R/-d/-f)。
// 暂存记账(naslo-3pkb):需求票 naslo-0t4.3(快照;§8.1 快照引擎端口
// 待接 zfs);无生产接线。
func (o *Ops) SnapshotDestroy(ctx context.Context, req SnapshotRequest) error {
	target := req.Dataset + "@" + req.Snapshot
	_, release, err := o.lockByDatasetPool(ctx, req.Dataset)
	if err != nil {
		return err
	}
	defer release()
	if err := o.effect(ctx, ClassSnapshotDestroy, []string{"destroy", target}); err != nil {
		return err
	}
	// gone 复核:目标 guid 读必须「观测到缺席」。transport 错误证明不了
	// gone;观测到的非零退出也不直接等于缺席(naslo-3pkb)——读不到可能
	// 是权限类原因,快照仍可能在场;把「证明不了」读成「已删除」是唯一
	// 不可证的结算方向。stderr 最小词形分诊(实机 OpenZFS 词形,实机
	// 钉死,VM 竖测可补):
	//   - "does not exist" 族("cannot open 'tank/x@y': dataset does not
	//     exist")= 观测到缺席,结算 gone;
	//   - "permission denied" 族(zfs get 对无权读取的 ds@snap 的 EACCES
	//     面)与其余一切非零词形 = 证明不了,UNCERTAIN(与 transport
	//     错误臂同形状,fail-closed 兜底)。
	res, rerr := o.run(ctx, ClassDatasetGet, []string{"get", "-H", "-p", "-o", "value", "guid", target})
	switch {
	case rerr != nil:
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: gone verify of snapshot %s is unprovable (transport error: %v)", target, rerr),
			"reason", ReasonGUIDUnproven, "target", target, "cause", rerr.Error())
	case res.ExitCode == 0:
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: snapshot %s still answers after destroy; the effect is not settled", target),
			"reason", ReasonGUIDUnproven, "target", target)
	case !observedSnapshotAbsence(res.Stderr):
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: gone verify of snapshot %s is unprovable (exit %d: %s); a failed read does not prove the snapshot is gone", target, res.ExitCode, firstLine(res.Stderr)),
			"reason", ReasonGUIDUnproven, "target", target, "cause", firstLine(res.Stderr))
	}
	return nil
}

// observedSnapshotAbsence 分诊 gone 复核非零退出的 stderr:只认实机缺席
// 词形 "does not exist"(TestSnapshotVerbs 销毁腿逐字钉住);permission
// denied 及其余一切词形都不是缺席证据——默认 fail-closed(UNCERTAIN)。
func observedSnapshotAbsence(stderr []byte) bool {
	return strings.Contains(string(stderr), "does not exist")
}

// QuotaSet 写数据集配额(nil = 移除);写后读回逐字核验。
// 暂存记账(naslo-3pkb):需求票 naslo-0t4.3(SPACE 层原生配额,§5.1/
// naslo-d3z.5 语义;quota_caps 未接线=产品路径 UNSUPPORTED,装配随
// §10 装配票)。
func (o *Ops) QuotaSet(ctx context.Context, req QuotaRequest) error {
	value := "none"
	// 未设值在 -p 渲染下的词面 = "0"(实机 OpenZFS 2.3.9 逐字,VM 轮
	// leg7;testdata/zfs-get-p-quota-word-forms.txt。旧台账的 "-" 词面
	// 不符实机——按它核验,真机移除永远读漂,红测先行更正)。
	want := "0"
	if req.LimitBytes != nil {
		if *req.LimitBytes <= 0 {
			return errs.E(errs.CodeSchemaInvalid, "zfs: quota limit must be positive",
				"field", "limitBytes")
		}
		value = fmt.Sprintf("%d", *req.LimitBytes)
		want = value
	}
	_, release, err := o.lockByDatasetPool(ctx, req.Dataset)
	if err != nil {
		return err
	}
	defer release()
	if err := o.effect(ctx, ClassQuotaSet, []string{"set", "quota=" + value, req.Dataset}); err != nil {
		return err
	}
	got, err := o.datasetProperty(ctx, req.Dataset, "quota")
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: quota write on %s exited 0 but the read-back is unprovable; the effect is not settled", req.Dataset),
			"reason", ReasonGUIDUnproven, "dataset", req.Dataset, "cause", err.Error())
	}
	if got != want {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: quota on %s reads %q after write, want %q; the effect is not settled", req.Dataset, got, want),
			"reason", ReasonPropertyReadbackDrift, "dataset", req.Dataset, "want", want, "observed", got)
	}
	return nil
}

// ScrubStart 启动 scrub:受理 = 确认轴读回 SCRUB 进行中(或已在小池上
// 跑完的 FINISHED/CANCELED);exit 与受理是两种证据,「开始过不冒充完成过」。
// 暂存记账(naslo-3pkb):需求票 naslo-0t4.3(scrub 三态);无生产接线。
func (o *Ops) ScrubStart(ctx context.Context, pool string) (PoolFacts, error) {
	_, release, err := o.lockByName(ctx, pool)
	if err != nil {
		return PoolFacts{}, err
	}
	defer release()
	// 原生态腿:已有 scan/trim 进行中拒绝再起。
	if err := o.refuseNativeBusy(ctx, pool); err != nil {
		return PoolFacts{}, err
	}
	if err := o.effect(ctx, ClassScrubStart, []string{"scrub", pool}); err != nil {
		return PoolFacts{}, err
	}
	facts, err := o.readFacts(ctx, pool)
	if err != nil {
		return PoolFacts{}, err
	}
	if !(facts.Scan.Confirmed && facts.Scan.Kind == ScanScrub &&
		(facts.Scan.Phase == ScanActive || facts.Scan.Phase == ScanFinished || facts.Scan.Phase == ScanCanceled)) {
		return facts, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: scrub on %q exited 0 but the native scan axis does not confirm acceptance (kind=%q phase=%q confirmed=%v)",
				pool, facts.Scan.Kind, facts.Scan.Phase, facts.Scan.Confirmed),
			"reason", ReasonScrubAcceptanceUnproven, "pool", pool)
	}
	return facts, nil
}

// ScrubStop 停止 scrub(已修复数据不逆转);受理 = 确认轴不再 ACTIVE。
// 未确认轴(缺键/词形漂移)与仍 ACTIVE 同判 OPERATION_UNCERTAIN——
// 「证明不了已停」不能读成「已停」,与 ScrubStart 的受理要求对称
// (naslo-9b16c;facts.go「缺键≠无」纪律)。
// 暂存记账(naslo-3pkb):需求票 naslo-0t4.3(scrub 三态);无生产接线。
func (o *Ops) ScrubStop(ctx context.Context, pool string) (PoolFacts, error) {
	_, release, err := o.lockByName(ctx, pool)
	if err != nil {
		return PoolFacts{}, err
	}
	defer release()
	if err := o.effect(ctx, ClassScrubStop, []string{"scrub", "-s", pool}); err != nil {
		return PoolFacts{}, err
	}
	facts, err := o.readFacts(ctx, pool)
	if err != nil {
		return PoolFacts{}, err
	}
	if !facts.Scan.Confirmed || facts.Scan.Phase == ScanActive || facts.Scan.Phase == ScanPaused {
		return facts, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: scrub stop on %q exited 0 but the native scan axis does not confirm it stopped (kind=%q phase=%q confirmed=%v)",
				pool, facts.Scan.Kind, facts.Scan.Phase, facts.Scan.Confirmed),
			"reason", ReasonScrubAcceptanceUnproven, "pool", pool)
	}
	return facts, nil
}

// ScrubState 读 scrub 三态观察(启动/进行/完成的确认事实;进度 nil = 未报,
// 不补零)。暂存记账(naslo-3pkb):需求票 naslo-0t4.3(scrub 三态);
// 无生产接线。
func (o *Ops) ScrubState(ctx context.Context, pool string) (PoolFacts, error) {
	return o.readFacts(ctx, pool)
}

// --- 内部:身份/状态/效应原语 ---

// lockByName 以池 GUID 为串行键锁定(名字先解析成身份)。
func (o *Ops) lockByName(ctx context.Context, name string) (string, func(), error) {
	guid, err := o.readPoolGUID(ctx, name)
	if err != nil {
		return "", nil, err
	}
	release, err := o.serial.Begin("pool:" + guid)
	if err != nil {
		return "", nil, err
	}
	return guid, release, nil
}

// lockByDatasetPool 以数据集所属池的 GUID 为串行键锁定(数据集级动词
// 同样串行在池上——失败域是池)。
func (o *Ops) lockByDatasetPool(ctx context.Context, dataset string) (string, func(), error) {
	pool, _, ok := strings.Cut(dataset, "/")
	if !ok || pool == "" {
		return "", nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("zfs: dataset %q does not carry the <pool>/<leaf> form", dataset),
			"field", "dataset", "dataset", dataset)
	}
	return o.lockByName(ctx, pool)
}

// readPoolGUID 读池身份(核验后提交/身份绑定的读回半边)。词形证实的池
// 缺席 = typed OBSERVATION_STALE(消费方按「证明不了在场」处理,不冒充
// 空值);非缺席的读失败 = typed DEPENDENCY_BLOCKED 原样上抛(naslo-b4p6d
// ——两者不得共用同一语义:缺席折叠只有词形分诊一个出口)。
func (o *Ops) readPoolGUID(ctx context.Context, name string) (string, error) {
	guid, absent, err := o.poolGUIDProbe(ctx, name)
	if err != nil {
		return "", err
	}
	if absent {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("zfs: pool %q identity read observed absence (the no-such-pool wording was observed)", name),
			"pool", name)
	}
	return guid, nil
}

// poolGUIDProbe 是池身份读的三态原语:transport 错误证明不了任何事
// (原样上抛);观测到的非零退出按 stderr 词形分诊——词形证实缺席 =
// absent=true;其余一切非零退出(权限类/池损坏/未知诊断)= 证明不了,
// typed DEPENDENCY_BLOCKED 上抛(非缺席,消费方不得读成「池已不在」);
// 退出 0 = 身份串。
//
// 词形分诊(naslo-b4p6d;边界注记 naslo-m3cep 的兑现):本原语的可注入
// 判定缝 absenceWording 集中在 absenceWordings,只认实机缺席词形族
// (testdata/zpool-import-stderr-forms.txt:「no such pool available」
// 的 cannot-open / cannot-get-properties 两形)。其余词形默认 fail-closed
// ——与 SnapshotDestroy 的 observedSnapshotAbsence 同一法系(缺席词形是
// 唯一放行出口)。
//
// 残余登记:本环境无 zpool 二进制,词形常量为既有 VM 轮实机捕获词形
// + 同族前缀;完整字面族待 tests/vm 腿对 `zpool get -H -p -o value guid
// <不存在池>` 的 stderr 逐字复核后收紧(纪律 9)。
func (o *Ops) poolGUIDProbe(ctx context.Context, name string) (string, bool, error) {
	res, rerr := o.run(ctx, ClassPoolGet, []string{"get", "-H", "-p", "-o", "value", "guid", name})
	if rerr != nil {
		return "", false, rerr
	}
	if res.ExitCode != 0 {
		triage := o.absenceWording
		if triage == nil {
			triage = observedPoolAbsence
		}
		if triage(res.Stderr) {
			return "", true, nil
		}
		return "", false, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: pool %q identity read exited %d without the no-such-pool wording; a failed read is not absence (fail closed)", name, res.ExitCode),
			"pool", name, "reason", ReasonGUIDUnproven, "exit", fmt.Sprint(res.ExitCode), "stderr", firstLine(res.Stderr))
	}
	v, verr := propertyValue(string(res.Stdout))
	if verr != nil {
		return "", false, verr
	}
	return v, false, nil
}

// absenceWordings 是池缺席的 stderr 词形族(实机逐字,集中一处;待 VM
// 腿复核收紧,见 poolGUIDProbe 注记)。只收「池不存在」的实机形态:
// open/get 两条读路对缺席池的同义诊断(testdata/zpool-import-stderr-forms.txt)。
var absenceWordings = []string{
	"no such pool",
}

// observedPoolAbsence 是池身份读的 stderr 最小词形分诊:只认 absenceWordings
// 里的缺席族,permission denied / I/O 错误 / 未知诊断全部 false(fail-closed)。
func observedPoolAbsence(stderr []byte) bool {
	msg := strings.ToLower(string(stderr))
	for _, w := range absenceWordings {
		if strings.Contains(msg, w) {
			return true
		}
	}
	return false
}

// goneVerify 是销毁方向的核验后提交:身份读必须「观测到缺席」才算 gone。
// transport 错误证明不了 gone(UNCERTAIN);池仍应答同样 UNCERTAIN。
func (o *Ops) goneVerify(ctx context.Context, name string) error {
	_, absent, err := o.poolGUIDProbe(ctx, name)
	switch {
	case err != nil:
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: gone verify of %q is unprovable (identity read transport error: %v)", name, err),
			"reason", ReasonGUIDUnproven, "pool", name, "cause", err.Error())
	case !absent:
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("zfs: pool %q still answers after the effect; the effect is not settled", name),
			"reason", ReasonGUIDUnproven, "pool", name)
	}
	return nil
}

// readFacts 读池状态并解析(原生态腿与 scrub 观察共用)。
func (o *Ops) readFacts(ctx context.Context, pool string) (PoolFacts, error) {
	res, err := o.run(ctx, ClassPoolStatus, []string{"status", "-j", "--json-int", pool})
	if err != nil {
		return PoolFacts{}, err
	}
	if res.ExitCode != 0 {
		return PoolFacts{}, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("zfs: pool %q status read failed (exit %d): %s", pool, res.ExitCode, firstLine(res.Stderr)),
			"pool", pool)
	}
	return ParsePoolStatus(pool, string(res.Stdout), o.now()), nil
}

// refuseIdentityUnreadable 是建池/导入效应前身份前检的 fail-closed 腿:
// 放行条件是「观测到同名缺席」,transport 错误证明不了缺席(缺席读不出
// 不是缺席),typed 拒绝零效应(refuseNativeBusy 同款形状)。
func refuseIdentityUnreadable(name, verb string, cause error) error {
	return errs.E(CodePoolBusy,
		fmt.Sprintf("zfs: the identity of pool %q could not be read before %s; absence of a same-name pool cannot be proven, so the effect is refused", name, verb),
		"reason", ReasonNativeStateUnreadable, "pool", name, "cause", cause.Error())
}

// refuseNativeBusy 是同池串行的原生态腿判据:后台任务进行中或状态读不
// 出都 typed 拒绝(串行证明不了 = 拒绝,纪律 5)。
func (o *Ops) refuseNativeBusy(ctx context.Context, pool string) error {
	facts, err := o.readFacts(ctx, pool)
	if err != nil {
		return errs.E(CodePoolBusy,
			fmt.Sprintf("zfs: the native maintenance state of pool %q could not be read; the same-pool serial cannot be proven", pool),
			"reason", ReasonNativeStateUnreadable, "pool", pool, "cause", err.Error())
	}
	if facts.Live() {
		kind, phase := "TRIM", string(facts.Trim.Phase)
		if facts.Scan.Confirmed && (facts.Scan.Phase == ScanActive || facts.Scan.Phase == ScanPaused) {
			kind, phase = string(facts.Scan.Kind), string(facts.Scan.Phase)
		}
		return errs.E(CodePoolBusy,
			fmt.Sprintf("zfs: pool %q has a live native task (%s %s); the same-pool serial refuses a new effect", pool, kind, phase),
			"reason", ReasonNativeMaintenanceBusy, "pool", pool, "kind", kind, "phase", phase)
	}
	return nil
}

// datasetProperty 读数据集/ds@snap 的单值属性。
func (o *Ops) datasetProperty(ctx context.Context, target, property string) (string, error) {
	res, err := o.run(ctx, ClassDatasetGet, []string{"get", "-H", "-p", "-o", "value", property, target})
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("zfs: property %s of %s read failed (exit %d): %s", property, target, res.ExitCode, firstLine(res.Stderr)),
			"target", target, "property", property)
	}
	return propertyValue(string(res.Stdout))
}

// datasetFenceReport 读数据集行报告(fence 复核;形态异常即错误——省略行
// 会让复核假绿)。
func (o *Ops) datasetFenceReport(ctx context.Context, pool string) (DatasetListReport, error) {
	res, err := o.run(ctx, ClassDatasetList,
		[]string{"list", "-H", "-p", "-r", "-o", "name,mounted,canmount,mountpoint", pool})
	if err != nil {
		return DatasetListReport{}, err
	}
	if res.ExitCode != 0 {
		return DatasetListReport{}, fmt.Errorf("dataset list exited %d: %s", res.ExitCode, firstLine(res.Stderr))
	}
	rep := ParseDatasetList(string(res.Stdout))
	if rep.MalformedN > 0 {
		return rep, fmt.Errorf("dataset report carries %d malformed line(s)", rep.MalformedN)
	}
	return rep, nil
}

// effect 执行一个变更类:executil typed 错误原样上抛;观测到的非零退出
// = 内核确定性拒绝(typed DEPENDENCY_BLOCKED,不重试)。
func (o *Ops) effect(ctx context.Context, class string, args []string) error {
	res, err := o.run(ctx, class, args)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: %s exited %d: %s", class, res.ExitCode, firstLine(res.Stderr)),
			"class", class)
	}
	return nil
}

// effectConfirmed 是销毁类效应的投递腿(naslo-hqxve):确认缝在场(通道化
// 装配)时,把域面已确认的池 GUID 带进通道 payload——helper 的内容身份
// 前门在 spawn 前独立核对,不符/缺席 typed 拒绝零 spawn。缝缺席(进程内
// executil 面:执行面就是本进程,不存在被攻破 Manager 直呼 helper 的通
// 道)按原样投递,确认门留在域面预检;两个面的三态结算同形(非零退出 =
// DEPENDENCY_BLOCKED)。
func (o *Ops) effectConfirmed(ctx context.Context, class string, args []string, confirm string) error {
	if o.runConfirmed == nil {
		return o.effect(ctx, class, args)
	}
	res, err := o.runConfirmed(ctx, class, args, confirm)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: %s exited %d: %s", class, res.ExitCode, firstLine(res.Stderr)),
			"class", class)
	}
	return nil
}

// probeMountTarget 是 zfs mount 的 S8 目标探针:非目录、已是挂载点、
// 带占位内容的目标 typed 拒绝——原生 zfs mount 会盲挂并遮蔽目标内容,
// 无回退(实机行为证据:VM 轮 leg3 盲挂成功逐字,testdata/
// zfs-mount-s8-blind-shadow.txt;mountinfo 挂载点字段是内核八进制转义
// 形态,比对前经 unescapeMountField 反转义;fail-closed:目标状态读不出
// 同样拒绝)。
func (o *Ops) probeMountTarget(ctx context.Context, mountPoint string) error {
	if err := validMountPoint(mountPoint); err != nil {
		return err
	}
	fi, err := o.lstat(mountPoint)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // 不存在的目标:zfs 创建之,零遮蔽
		}
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: mount target %q state unreadable; a target the probe cannot see is a target it must not shadow", mountPoint),
			"reason", ReasonMountTargetShadows, "mountpoint", mountPoint)
	}
	if !fi.IsDir() {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: mount target %q exists and is not a directory", mountPoint),
			"reason", ReasonMountTargetShadows, "mountpoint", mountPoint)
	}
	entries, err := o.readDir(mountPoint)
	if err != nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: mount target %q contents unreadable; refusing to shadow the unknown", mountPoint),
			"reason", ReasonMountTargetShadows, "mountpoint", mountPoint)
	}
	if len(entries) > 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: mount target %q holds content; mounting would shadow it (no fallback, no blind overwrite)", mountPoint),
			"reason", ReasonMountTargetShadows, "mountpoint", mountPoint)
	}
	table, err := o.mounts.ReadMountTable(ctx)
	if err != nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("zfs: mount table unreadable; cannot prove %q is not itself a mount point", mountPoint),
			"reason", ReasonMountTargetShadows, "mountpoint", mountPoint)
	}
	for _, line := range strings.Split(table, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && unescapeMountField(fields[4]) == mountPoint {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("zfs: mount target %q is itself a mount point; mounting would shadow it", mountPoint),
				"reason", ReasonMountTargetShadows, "mountpoint", mountPoint)
		}
	}
	return nil
}

// unescapeMountField 解码 mountinfo 路径字段的内核八进制转义(\040 空格、
// \011 tab、\012 换行、\134 反斜杠;通用三位八进制形态)——挂载点字段
// 以转义形态回报,含空白路径必须先反转义再比对,否则 shadow 探针漏检。
// 语义对照 domain/storage/mountprobe.go 的同名实现(跨包不 import,独立
// 实现):不足三位八进制数字的孤立反斜杠原样保留。
func unescapeMountField(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctalDigits(s[i+1:i+4]) {
			v := 0
			for j := i + 1; j < i+4; j++ {
				v = v*8 + int(s[j]-'0')
			}
			b.WriteByte(byte(v))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// isOctalDigits 报告 s 是否恰为三位八进制数字。
func isOctalDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '7' {
			return false
		}
	}
	return len(s) == 3
}

// validMountPoint 钉挂载点词形(绝对路径;词形不符 = 请求侧 typed 拒绝)。
func validMountPoint(p string) error {
	if !validCachefile(p) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("zfs: mountpoint %q must be an absolute bounded path", p),
			"field", "mountpoint")
	}
	return nil
}

// firstLine 取 stderr 首行(诊断;封顶 256 字节)。
func firstLine(b []byte) string {
	msg := strings.TrimSpace(string(b))
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if len(msg) > 256 {
		msg = msg[:256]
	}
	return msg
}
