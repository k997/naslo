package native

// control.go — 原生服务登记闭环的控制面（naslo-lim.6；architecture.md
// §3.2/§4.1；smb Provider 的 lim.2/lzw 装配链同构）：
//
//	Register  登记一个已有原生服务：词形门 → is-enabled 存在性门（「已
//	          有」必须观察到，不凭申报）→ 同 unit 重复声明拒绝 → 记录文
//	          件首落盘（UID 嵌入）→ instance.Register（External 归属：
//	          服务不是 NAS 创建的，§3.2 创建归属与管理关系分开）。登记
//	          零授权（§4.1：登记不授予实例级动作权）。
//	State     状态观察（is-active/is-enabled 两轴，词是事实）。读，零授
//	          权（§4.2 观察是只读刷新）。
//	Start/Stop 管理启停：实例互斥 → 身份闸（AuthorizeWrite，新鲜证据）
//	          → helper svc.unit.*（API 已核验 NAS Admin，不依赖 Process）
//	          （argv 白名单 + unit 词形门）→ is-active 重观察结算（三态
//	          回执；exit 0 不是生效证据）。管理角色/身份拒绝发生在任何宿主
//          触碰之前（零触碰）。
//	Retire    登记退场：删记录文件（幂等缺席）→ instance.Retire（同一
//	          写事务移除登记行并发射退场审计）。停止管理保留实际资源
//	          （§4.1）——绝不 stop/disable 宿主 unit；unit 继续按宿主的
//	          原样运行。
//
// helper 腿的诚实分诊（format/wipe 效应族同款三态）：
//   - helper 不可达/传输失联（非 wire 决策）→ 结算腿以 is-active 重观察
//     收口：目标态已成立按幂等收敛回执（EnableBinding 先例），不成立按
//     Unknown（结果不明，先观察，绝不盲重试）；
//   - wire 决策 INVOCATION_FAILED（systemctl 观察到的非零退出）→ 结算
//     腿照跑（词是独立事实），回执 Failed 带词与 stderr 尾巴；
//   - wire 决策 INVOCATION_UNCERTAIN（超时/收割失败）→ 结算腿收口，不
//     可证即 Unknown；
//   - 其余 wire 决策（unknown-action/词形门/身份门）= 零副作用的 typed
//     拒绝，逐字上抛（svc 族未注册 = 本宿主没有启停能力，诚实缺席）。
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
)

// HelperCaller 是启停腿的消费者侧小接口（*helper.Client 结构性满足；测
// 试注入替身）。native 不 import helper.Client 的构造——装配层注入。
type HelperCaller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// Control 是登记闭环的控制面。零值不可用；经 NewControl 铸造。
type Control struct {
	db         instance.DB
	coord      *instance.Coordinator
	recordsDir string
	// init 是宿主 init 系统（helper.DetectInit 单一定义源，装配期注入）：
	// 观察/登记门/结算按它分派（initsys.go）——systemd 走 executil
	// systemctl 类（零漂移），OpenRC/runit 走 helper svc 动作族，
	// InitUnknown 诚实缺席。
	init helper.InitKind
	// helper 是启停腿（nil = 本部署没有 nas-helper 启停能力：start/stop
	// typed DEPENDENCY_BLOCKED，登记/观察/退场照常——诚实缺席）。非
	// systemd 宿主上它同时是观察面通道。
	helper HelperCaller
	// run 是观察 spawn 缝（生产 = ExecRunFunc 的 executil 类；systemd 面
	// 消费，其余 init 不触碰）。
	run RunFunc
	now func() time.Time
}

// Config 是 Control 的装配输入。DB/RecordsDir/Run/Init 必填（缺观
// 察缝的登记面会凭申报登记不存在的服务——fail-open，构造即拒绝；Init
// 空值 = 装配没接线，构造即拒绝）；Helper 可 nil（启停腿诚实缺席）。
type Config struct {
	DB         instance.DB
	RecordsDir string
	Helper     HelperCaller
	Run        RunFunc
	// Init 是宿主 init 系统（生产 = helper.DetectInitDefault()，与
	// helper 注册 svc 词形组的是同一探测）。InitUnknown 不是装配畸形，
	// 是宿主的如实事实——面以诚实缺席运行。
	Init helper.InitKind
}

// NewControl 铸生产控制面。依赖缺失 panic（装配畸形在启动即炸，observe.
// 缺少必要执行/观察能力即拒绝构造）。
func NewControl(cfg Config) *Control {
	if cfg.DB == nil {
		panic("native: nil db — the registration face has no store to persist registrations in")
	}
	if cfg.RecordsDir == "" {
		panic("native: empty records dir — the managed record anchor has no home")
	}
	if cfg.Run == nil {
		panic("native: nil run — a registration face without an observation seam would register unverified services (fail-open)")
	}
	if cfg.Init == "" {
		panic("native: init system not wired — the provider cannot dispatch the observation/presence/settlement faces without it; wire helper.DetectInitDefault() at assembly")
	}
	return &Control{
		db:         cfg.DB,
		coord:      instance.NewCoordinator(),
		recordsDir: cfg.RecordsDir,
		init:       cfg.Init,
		helper:     cfg.Helper,
		run:        cfg.Run,
		now:        time.Now,
	}
}

// registerMu 串行化登记的记录检查段（List→Save→instance.Register 的
// check-then-act 临界区）。包级互斥：同一受控目录上并存的控制面（装配
// 面与测试并存）也共用一个串行键。锁不覆盖存在性观察（Observe 在锁外
// ——观察慢而只读），也不与其它锁嵌套（instance 的 DB 事务在锁内被调
// 用,但本锁永远不在那些路径里被反向获取,无死锁边）。
var registerMu sync.Mutex

// Register 登记一个已有原生服务（operator 显式提交；§4.1 导入语义）。
// 登记零授权：启停由 NAS Admin 管理角色授权，不依赖实例 Process 记录。
// 审计（naslo-i7ou.6）：caller 经 instance.RegisterAudit 骑登记事务发射
// nativesvc.register（details: unit + identity_ref=登记时核实的指纹锚）；
// 两个持久化面按各自实际效果分阶段结算——记录文件先落盘（文件面），
// 登记行+审计行同事务（SQLite 面）；SQLite 腿失败时尽力清掉刚落的记录
// （零宿主效果的干净失败），清不掉则如实报告记录仍在盘上，绝不谎报
// 回滚了文件面效果。
func (c *Control) Register(ctx context.Context, caller instance.AuditContext, unit, binary string) (Record, error) {
	if err := c.validateUnitWord(unit); err != nil {
		return Record{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service register: %v", err), "field", "unit", "unit", unit)
	}
	if err := ValidateBinaryPath(binary); err != nil {
		return Record{}, err
	}
	// 存在性门：「已有原生服务」必须观察到——systemd 读 is-enabled 词，
	// OpenRC/runit 读宿主服务列表成员（initsys.go helperListLeg）。判序：
	// not-found 事实先于通道缺席——退出码/列表缺席是 not-found 的独立证
	// 据（observe.go 头注），词形漂移不得把它盖成「无法观察」。通道缺席
	// = 无法验证 = typed 拒绝（诚实降级，绝不凭申报登记）。
	obs, err := c.observe(ctx, unit)
	if err != nil {
		return Record{}, err
	}
	presence := obs.Enabled.Word
	if presence == "" {
		presence = obs.Enabled.Detail
	}
	if obs.Enabled.NotFound || obs.Enabled.Word == "not-found" || obs.Enabled.Word == "bad" {
		return Record{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("native service register: no service %s exists on this host (presence reads %q); only an existing native service can be registered", unit, presence),
			"unit", unit)
	}
	if !obs.Enabled.Known {
		return Record{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("native service register: the presence of %s cannot be observed on this host (%s); registration of an existing service requires the presence observation", unit, obs.Enabled.Detail),
			"unit", unit)
	}
	// 记录检查段（同 unit 重复声明拒绝 → 落盘 → 登记行）整体持包级
	// 互斥:List→Save 是 check-then-act,无锁时两并发 Register 都读到
	// 空记录集、双双落盘——两个 UID 驱动同一真实进程。
	registerMu.Lock()
	defer registerMu.Unlock()
	// 同 unit 重复声明拒绝：受控记录是 NAS 自有的关联声明，两份声明指
	// 同一宿主服务 = 两个 UID 驱动同一真实进程（授权/互斥都按 UID 分
	// 裂）。先显式 Retire 旧声明，再重新登记。
	records, err := ListRecords(c.recordsDir)
	if err != nil {
		return Record{}, err
	}
	for _, have := range records {
		if have.Unit == unit {
			return Record{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("native service register: unit %s is already registered (instance %s); retire that registration before re-registering", unit, have.UID),
				"unit", unit, "existingUid", have.UID)
		}
	}
	// 记录首落盘（身份锚）→ instance.Register（UID 进指纹；登记行与
	// nativesvc.register 审计行同事务落库）。Register 失败时尽力清掉刚
	// 落的记录（孤儿记录在下次装配会被重新登记，自愈路径存在，但正常
	// 路径不留半个事实）；清不掉就如实报告记录仍在——文件面效果不随
	// SQLite 事务回滚，结算不得谎报。
	uid := instance.MintUID()
	rec := NewRecord(uid, unit, binary, c.now())
	if err := SaveRecord(c.recordsDir, rec); err != nil {
		return Record{}, err
	}
	fp, err := InstanceFingerprint(rec.Unit, rec.Binary, uid)
	if err != nil {
		_ = DeleteRecord(c.recordsDir, uid)
		return Record{}, err
	}
	if _, _, err := instance.Register(ctx, c.db, instance.Spec{
		UID:             uid,
		Provider:        ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationExternal,
	}, instance.RegisterAudit{
		Caller: caller,
		Action: AuditActionRegister,
		Details: map[string]string{
			"unit":         rec.Unit,
			"identity_ref": fp,
		},
	}); err != nil {
		if cleanErr := DeleteRecord(c.recordsDir, uid); cleanErr != nil {
			return Record{}, fmt.Errorf("native service register: %w (the managed record for %s could not be removed after the failed registration and remains on disk: %v; retire it before re-registering)", err, uid, cleanErr)
		}
		return Record{}, fmt.Errorf("native service register: %w", err)
	}
	return rec, nil
}

// Resolve 读一份登记（缺行 typed NOT_FOUND）。
func (c *Control) Resolve(ctx context.Context, uid string) (instance.Record, error) {
	return instance.Resolve(ctx, c.db, uid)
}

// List 读全部本 Provider 登记（确定性序，登记面单点）。
func (c *Control) List(ctx context.Context) ([]instance.Record, error) {
	all, err := instance.List(ctx, c.db)
	if err != nil {
		return nil, err
	}
	var out []instance.Record
	for _, rec := range all {
		if rec.Provider == ProviderKind {
			out = append(out, rec)
		}
	}
	return out, nil
}

// LoadRecord 读一份受控记录（视图与闸共用；typed 透传）。
func (c *Control) LoadRecord(uid string) (Record, error) {
	return LoadRecord(c.recordsDir, uid)
}

// State 观察一个登记实例的状态（两轴词事实，按 init 分派）。读，零授权。
func (c *Control) State(ctx context.Context, uid string) (Record, Observation, error) {
	rec, err := LoadRecord(c.recordsDir, uid)
	if err != nil {
		return Record{}, Observation{}, err
	}
	obs, err := c.observe(ctx, rec.Unit)
	if err != nil {
		return Record{}, Observation{}, err
	}
	return rec, obs, nil
}

// ControlState 是启停回执的三态（原则 4：SUCCEEDED/FAILED/UNCERTAIN）。
type ControlState string

const (
	// ControlSucceeded:结算观察证明目标态成立（或幂等收敛已成立）。
	ControlSucceeded ControlState = "Succeeded"
	// ControlFailed:观察到的确定性失败（systemctl 非零退出 / 结算词与
	// 目标态相悖）。不重试——确定性失败永不自愈（原则 6）。
	ControlFailed ControlState = "Failed"
	// ControlUnknown:结果不明（结算通道缺席/词不可解析/job 结局不可
	// 证明）。先观察（GET state），绝不盲重试。
	ControlUnknown ControlState = "Unknown"
)

// ControlReceipt 是一次启停的三态回执。ActiveWord/ActiveKnown 是 is-
// active 重观察的读回事实（结算依据，逐字呈现）。
type ControlReceipt struct {
	Executed    bool         `json:"-"`
	UnitType    string       `json:"-"`
	Verb        string       `json:"verb"`
	UID         string       `json:"uid"`
	Unit        string       `json:"unit"`
	State       ControlState `json:"state"`
	ActiveWord  string       `json:"activeWord"`
	ActiveKnown bool         `json:"activeKnown"`
	// Detail 携带 helper 腿的如实细节（失败终态的 stderr 尾巴/结果不明
	// 的原因）；空 = 结算观察独立成立，无需补述。
	Detail string `json:"detail,omitempty"`
}

// Start 管理启动（NAS Admin + 身份闸 + 实例互斥，然后 helper 腿 +
// is-active 重观察结算）。
func (c *Control) Start(ctx context.Context, uid string) (ControlReceipt, error) {
	return c.drive(ctx, uid, "start", helper.ActionSvcUnitStart)
}

// Stop 管理停止（同 Start 的门序，结算词表相逆）。
func (c *Control) Stop(ctx context.Context, uid string) (ControlReceipt, error) {
	return c.drive(ctx, uid, "stop", helper.ActionSvcUnitStop)
}

// drive 是 start/stop 的共同门序与结算（verb 动词、action helper 动作
// 名、impact 实例级动作词汇）。门序：互斥 → 记录/证据 → 身份闸 → 受控
// helper 腿 → 重观察（API 核验 NAS Admin）。
func (c *Control) drive(ctx context.Context, uid, verb, action string) (receipt ControlReceipt, resultErr error) {
	var verifiedUnit string
	var entered bool
	defer func() {
		receipt.Executed = entered
		if receipt.Unit == "" {
			receipt.Unit = verifiedUnit
		}
		if entered && receipt.State == "" {
			receipt.State = ControlUnknown
		}
	}()
	if _, err := c.Resolve(ctx, uid); err != nil {
		return ControlReceipt{}, err
	}
	unlock, err := c.coord.Lock(uid)
	if err != nil {
		return ControlReceipt{}, err
	}
	defer unlock()
	// 身份证据（受控记录锚）：记录缺席/损坏 → 拒绝出示 → 写闸 fail-
	// closed（§3.2 无法重验时拒绝管理写入）。
	rec, err := LoadRecord(c.recordsDir, uid)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ControlReceipt{}, errs.E(instance.CodeIdentityUnverified,
				fmt.Sprintf("native service %s: the managed record for %s is absent; the provider refuses to attest this deployment's identity", verb, uid),
				"uid", uid)
		}
		return ControlReceipt{}, err
	}
	ev, err := AttestRecord(rec)
	if err != nil {
		return ControlReceipt{}, err
	}
	if _, err := instance.AuthorizeWrite(ctx, c.db, uid, ev); err != nil {
		return ControlReceipt{}, err
	}
	verifiedUnit = rec.Unit
	// NAS Admin 角色由 API 入口核验；启停不消费实例 Process 授权。
	// helper 腿（启停能力缺席 = 诚实 typed 缺席）。
	if c.helper == nil {
		return ControlReceipt{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("native service %s: this deployment has no helper start/stop leg (nas-helper without the svc.unit action family); the host service cannot be driven", verb),
			"uid", uid, "unit", rec.Unit)
	}
	jobErr, herr := c.callHelper(ctx, action, rec.Unit)
	if herr != nil {
		// 零副作用的决策（svc 族未注册/词形门/身份门）：逐字上抛，重发
		// 同一个动作没有意义（原则 6），结算腿不跑。
		return ControlReceipt{}, herr
	}
	entered = true
	// 写后必观察：目标态重观察是唯一结算依据（helper 的 exit 0 不是生效
	// 证据，原则 1）。结算面按 init 分派：systemd=is-active 词，OpenRC/
	// runit=svc.unit.status 词（initsys.go settleByInit；结算只读 active
	// 轴，observeActive）。
	obs, oerr := c.observeActive(ctx, rec.Unit)
	if oerr != nil {
		return ControlReceipt{}, oerr
	}
	// naslo-ug0d：systemd 的 start+inactive 是二义词（oneshot 完成态 vs
	// 启动即退出的守护尸态），按需补一条单元类型证据腿把推定收窄成证明；
	// 其他词形/init 不多打一次宿主通道。
	var unitType WordFact
	if c.init == helper.InitSystemd && verb == "start" && jobErr == nil &&
		obs.Active.Known && obs.Active.Word == "inactive" {
		unitType = observeUnitType(ctx, c.run, rec.Unit)
	}
	receipt = settleByInit(c.init, verb, uid, rec.Unit, jobErr, obs, unitType)
	if unitType.Known {
		receipt.UnitType = unitType.Word
	}
	return receipt, nil
}

// callHelper 发一次启停呼叫并按文件头的分诊折叠：job 终局类决策
// （INVOCATION_FAILED/UNCERTAIN）与传输层失联折成 jobErr 交给结算腿；
// 零副作用的决策作为 herr 原样上抛（不进结算）。
func (c *Control) callHelper(ctx context.Context, action, unit string) (jobErr error, herr error) {
	_, err := c.helper.Call(ctx, action, helper.UnitPayload{Unit: unit})
	if err == nil {
		return nil, nil
	}
	// A failed connection establishment proves no request reached the helper.
	// Use the transport operation fact, never an error-text match.
	var dialError *net.OpError
	if errors.As(err, &dialError) && dialError.Op == "dial" {
		return nil, errs.E(errs.CodeDependencyBlocked, "native service helper connection could not be established")
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		// 传输层（拨号失败/呼叫发出后失联/应答不可解析）：job 是否发生
		// 不可证——交给结算腿按观察收口。
		return fmt.Errorf("helper call %s: %w", action, err), nil
	}
	switch e.Code {
	case helper.CodeInvocationFailed, helper.CodeInvocationUncertain:
		// 观察到的失败终态 / 结果不明：结算腿以 is-active 收口。
		return err, nil
	default:
		// unknown-action（本部署无 svc 族）/词形门/身份门：零副作用的
		// 决策，逐字上抛。
		return nil, err
	}
}

// RetireReceipt 是登记退场的回执：Row 是被退场的登记行（RowExisted=
// false 时为零值——只清理了记录，登记行本就缺席），RecordRemoved 如实
// 报告记录文件是否在本次被删，Unit 携带记录里的 unit 名（记录缺席时为
// 空——回执不猜）。
type RetireReceipt struct {
	Row           instance.Record `json:"row"`
	Unit          string          `json:"unit"`
	RowExisted    bool            `json:"rowExisted"`
	RecordRemoved bool            `json:"recordRemoved"`
}

// Retire 登记退场：删记录文件（幂等缺席）→ instance.Retire（同一写事
// 务移除登记行，并发射 nativesvc.retire 审计）。
// 停止管理保留实际资源（§4.1）——宿主 unit 不被停止、不改写。行与记录
// 都缺席 = typed NOT_FOUND（没有可撤的东西）。
// 审计与分期结算（naslo-i7ou.6）：两个持久化面按各自实际效果结算——
//   - 文件面先行（身份锚先撤，撤到一半崩溃的孤儿行重发 DELETE 即完成
//     清理）；文件删除不随 SQLite 事务回滚，
//   - SQLite 面 = 登记行 + nativesvc.retire 审计行同事务
//     （details: unit、identity_ref=删除前核实的登记指纹、removed_scopes=
//     兼容空串、resource_preserved=true——保留资源，
//     不表示销毁），
//   - SQLite 腿失败：错误如实上抛（行仍在、可重发完成），绝不谎报文
//     件面效果被回滚；事件随事务回滚，不留半张账，
//   - 登记行缺席（仅剩孤儿记录的清理）是既有退场的幂等重放完成，没有
//     新的 SQLite 事实，不重复记事件（§12「幂等重放不重复记事件」）。
func (c *Control) Retire(ctx context.Context, caller instance.AuditContext, uid string) (RetireReceipt, error) {
	if err := instance.ValidUID(uid); err != nil {
		return RetireReceipt{}, err
	}
	row, rowErr := c.Resolve(ctx, uid)
	rowExisted := rowErr == nil
	if rowErr != nil && !errs.Is(rowErr, errs.CodeNotFound) {
		return RetireReceipt{}, rowErr
	}
	unlock, err := c.coord.Lock(uid)
	if err != nil {
		return RetireReceipt{}, err
	}
	defer unlock()
	// 记录先行（身份锚先撤——撤到一半崩溃时残留的登记行是出示不了证据
	// 的孤儿：观察/启停 fail-closed，重发 DELETE 即完成清理；反向次序
	// 会让下次装配把已退场的登记重新捞起来）。
	recRemoved := true
	unit := ""
	rec, loadErr := LoadRecord(c.recordsDir, uid)
	switch {
	case loadErr == nil:
		unit = rec.Unit
		if err := DeleteRecord(c.recordsDir, uid); err != nil {
			return RetireReceipt{}, err
		}
	case errors.Is(loadErr, fs.ErrNotExist):
		recRemoved = false
	default:
		return RetireReceipt{}, loadErr
	}
	if !rowExisted && !recRemoved {
		return RetireReceipt{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("native service retire: instance %s has no registration row and no managed record", uid),
			"uid", uid)
	}
	if rowExisted {
		// nativesvc.retire 的事实拼装：unit 来自删除前读到的记录（孤儿
		// 行清理时记录缺席 → 如实缺席该键，不猜）；identity_ref 与
		// Keep the historical audit field; no scope store remains after v063.

		audits := []instance.RetireAudit{{
			Caller: caller,
			Action: AuditActionRetire,
			Details: func(retired instance.Record) map[string]string {
				d := map[string]string{
					"identity_ref":       retired.BackendIdentity,
					"removed_scopes":     "",
					"resource_preserved": "true",
				}
				if unit != "" {
					d["unit"] = unit
				}
				return d
			},
		}}
		if _, err := instance.Retire(ctx, c.db, uid, audits...); err != nil {
			return RetireReceipt{}, fmt.Errorf("native service retire: %w", err)
		}
	}
	return RetireReceipt{Row: row, Unit: unit, RowExisted: rowExisted, RecordRemoved: recRemoved}, nil
}

// settle 是 systemd 宿主的启停结算（三态；词是唯一依据；OpenRC/runit
// 的词表结算见 initsys.go settleByTable，语义与此同构）：
//
//	start:active/reloading → Succeeded；failed → Failed；activating →
//	  Unknown（job 未收敛）；inactive → 二义词，按单元类型证据收窄
//	  （naslo-ug0d，systemd 262 实测 start exit 0 + inactive 同为 oneshot
//	  完成态与启动即退出的 simple 守护尸态）：Type=oneshot → Succeeded
//	  带词；Type 已知非 oneshot → Failed（观察到的确定性相悖终态——该
//	  类型没有 inactive 完成态，进程已退出）；类型证据缺席 → Unknown
//	  （oneshot 完成故事不可证，诚实降级，不回退成推定）；helper 腿不
//	  干净 → Unknown（job 没跑与跑了又死不可分辨）。
//	stop:inactive/failed → Succeeded（已离开 active；幂等收敛——重复停
//	  止同目标态是成功，EnableBinding 先例）；active/reloading/activating
//	  → Failed（观察到的相悖终态）；deactivating → Unknown；通道缺席 →
//	  Unknown。
func settle(verb, uid, unit string, jobErr error, obs Observation, unitType WordFact) ControlReceipt {
	word, known := obs.Active.Word, obs.Active.Known
	rc := ControlReceipt{Verb: verb, UID: uid, Unit: unit, ActiveWord: word, ActiveKnown: known}
	if jobErr != nil {
		rc.Detail = jobErr.Error()
	}
	switch {
	case !known:
		rc.State = ControlUnknown
		if rc.Detail == "" {
			rc.Detail = obs.Active.Detail
		} else {
			rc.Detail = rc.Detail + "; " + obs.Active.Detail
		}
		return rc
	}
	switch verb {
	case "start":
		switch {
		case activeSettled(word):
			rc.State = ControlSucceeded
		case word == "failed":
			rc.State = ControlFailed
		case word == "activating":
			rc.State = ControlUnknown
			if rc.Detail == "" {
				rc.Detail = "the unit still reads activating after the start leg; the job has not settled"
			}
		case word == "inactive":
			if jobErr == nil {
				switch {
				case unitType.Known && unitType.Word == "oneshot":
					rc.State = ControlSucceeded
					if rc.Detail == "" {
						rc.Detail = "the start job completed (systemctl exit 0); the unit reads inactive and Type=oneshot proves the run-and-exit completion state"
					}
				case unitType.Known:
					rc.State = ControlFailed
					if rc.Detail == "" {
						rc.Detail = "the start job completed (systemctl exit 0) but the unit reads inactive; Type=" + unitType.Word +
							" has no inactive completion state — the process exited right after the start leg"
					}
				default:
					rc.State = ControlUnknown
					if rc.Detail == "" {
						rc.Detail = "the start job completed (systemctl exit 0) and the unit reads inactive; the oneshot-completion reading is unprovable while the unit type is unreadable"
						if unitType.Detail != "" {
							rc.Detail += " (" + unitType.Detail + ")"
						}
					}
				}
			} else {
				rc.State = ControlUnknown
				if rc.Detail == "" {
					rc.Detail = "the start leg did not report success and the unit reads inactive; whether the job ran is unprovable"
				}
			}
		default: // deactivating / unknown 词
			rc.State = ControlUnknown
		}
	case "stop":
		switch {
		case word == "inactive" || word == "failed":
			rc.State = ControlSucceeded
		case activeSettled(word) || word == "activating":
			rc.State = ControlFailed
			if rc.Detail == "" {
				rc.Detail = "the unit still reads " + word + " after a completed stop job"
			}
		default: // deactivating / unknown 词
			rc.State = ControlUnknown
		}
	}
	return rc
}
