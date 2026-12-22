package network

// 远程网络修改安全流程(naslo-dz8.2;architecture.md §10 逐字契约):
//
//	预览 → 保存恢复依据并安排限时回退 → 应用 → 用户从新地址确认。
//
// 裁决落地点:
//   - 回退必须在变更前安排并确认可执行——schedule 先于 apply;登记后
//     query 复核(写后必观察)证明在 pending,才允许应用。无法保证独立
//     回退(定时动作缺席/登记不能证明)= typed 拒绝该变更,零网络效应
//     (纪律 7,拒绝 fail-open)。
//   - 回退独立于 Web 连接与 nasd 存活——执行腿是宿主定时单元
//     (systemd-run transient timer,helper 介导登记;nas-a 实机钉测见
//     internal/helper/actions_rollback.go 文件头),进程内定时器不是恢
//     复保障;本域不接管外部 timer、不建常驻恢复服务。
//   - 未在限时内确认时恢复本次原配置——宿主执行回退脚本
//     (rollback_script.go:前提重验 + 纯 ip 回退行);确认动词=撤销定时
//     回退,与回退按本次变更范围协调(同一 digest 的同一登记)。
//   - 恢复前重验当前配置仍是本次变更——脚本逐条重验本批意图的结算事
//     实(与域内 intentHolds 同一判定),外部修改则停止自动覆盖并写本
//     机诊断标记(skipped-drift);nasd 侧在 pending 查询/确认时点重观察
//     结算,如实呈现。
//   - 依赖口径(用户裁决 2026-10-07;2026-10-11 扩展):只依赖首阶段
//     支持且能证明安全回退的动作族——地址/路由四词(static-address/
//     address-remove/static-route/route-remove,已入账含回退反演),加
//     dhcp-disable 的组合词形态(必须与同链路 static-address 同批配对
//     且先加后关;回退反演 = 恢复 DHCP + 撤静态地址——netplan 布局的
//     static-address 落 networkd 配置面(naslo-iikt),撤销 = 移除
//     Address= drop-in;drop-in 锚取自计划冻结时的观察台账);其余词
//     (dhcp-enable、fw 写族、链路族)在远程面 typed 拒绝,登记为后续
//     扩展(需同款回退证明)。
//
// 三态纪律:apply 的部分落地(prefix)会把定时回退改期到已证事实的反演
// (cancel 旧登记 → 以前缀重渲脚本 → 重新登记,同名互斥由 systemd 保证
// ——实机钉定),台账如实记 partial;确认/回退/漂移的每个结局都有机器
// 可分支的 reason token。全流程零后台循环、零常驻服务:台账是持久文件,
// 结算点在 apply/confirm/pending 三个动词上(pending 查询惰性对账)。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// remoteFamilyKinds 是远程修改首阶段支持的动作族(用户裁决 2026-10-07):
// 已入账且回退反演可证的地址/路由四词。dhcp-disable 由用户裁决
// (2026-10-11)以组合词形态准入——不进本表,配对门单独裁决(见
// checkRemoteDhcpDisablePairing):disable 必须与同链路 static-address
// 同批配对且先加地址后关 DHCP,回退反演(enable + 删静态地址)从计划
// 冻结时的观察事实推导,可证才放行。
var remoteFamilyKinds = map[string]bool{
	IntentKindAddrAdd: true, IntentKindAddrRemove: true,
	IntentKindRouteAdd: true, IntentKindRouteRemove: true,
}

// DefaultRollbackDelaySeconds 是确认窗的部署缺省(分钟级语义;部署可
// 覆盖,helper 词形门 10..86400 是硬边界)。
const DefaultRollbackDelaySeconds = 300

// RollbackScheduler 是宿主定时动作端口(helper 介导,回退执行独立于
// nasd 与 helper 存活——端口只管登记/撤销/查询与结局标记读取,执行
// 归宿主)。实现契约:Schedule/Cancel 返回前必须已按写后必观察复核
// (登记后 query 证明 pending;撤销后 query 证明不在 pending),不能
// 证明时 typed 拒绝。
type RollbackScheduler interface {
	// Schedule 登记限时回退:script 落盘 + 宿主定时单元登记 + 复核在
	// pending。任何一步不能证实地完成都是 typed 拒绝。
	Schedule(ctx context.Context, digest string, delaySeconds int, script string) error
	// Cancel 撤销尚未到期的定时回退;定时器已不在 pending(已触发/已
	// 被 GC/从未登记)时返回 (false, nil)——「不在」是观察事实不是失败。
	Cancel(ctx context.Context, digest string) (wasPending bool, err error)
	// Query 报告定时单元当前是否在 pending(只读)。
	Query(ctx context.Context, digest string) (TimerState, error)
	// ReadOutcome 读结局标记(不存在 = os.ErrNotExist 原样)。
	ReadOutcome(digest string) (string, error)
}

// TimerState 是宿主定时单元的 pending 投影。
type TimerState struct {
	Pending   bool
	SubState  string
	LoadState string
}

// RollbackRecordStore 是待决回退台账的持久化端口(重启后确认流与对账
// 的记忆;一次一个未决变更)。实现必须原子落盘(tmp+rename)。
type RollbackRecordStore interface {
	Load() (*PendingRollback, error) // 无记录 = (nil, nil)
	Save(PendingRollback) error
	Clear() error
}

// 回退台账的状态词(封闭)。
const (
	// RollbackStateScheduled:定时回退在宿主 pending,等待确认或到期。
	RollbackStateScheduled = "scheduled"
	// RollbackStateConfirmed:操作员已从新地址确认,定时回退已撤销。
	RollbackStateConfirmed = "confirmed"
	// RollbackStateRolledBack:限时届满宿主执行了回退(结局标记佐证)。
	RollbackStateRolledBack = "rolled-back"
	// RollbackStateSkippedDrift:回退因外部修改停止自动覆盖(标记佐证)。
	RollbackStateSkippedDrift = "skipped-drift"
	// RollbackStateUnknown:定时器不在 pending 且无结局标记(重启丢
	// transient 单元/外部 stop)——结局不明,不猜。
	RollbackStateUnknown = "unknown"
)

// PendingRollback 是一次已安排限时回退的持久台账行。
type PendingRollback struct {
	PlanDigest   string    `json:"planDigest"`
	State        string    `json:"state"`
	TimerUnit    string    `json:"timerUnit"`
	ScriptPath   string    `json:"scriptPath"`
	OutcomePath  string    `json:"outcomePath"`
	Deadline     time.Time `json:"deadline"`
	DelaySeconds int       `json:"delaySeconds"`
	CreatedAt    time.Time `json:"createdAt"`
	// PartialNote 记录 apply 部分落地后的改期事实(已证前缀的反演;空
	// = 全批落地)。
	PartialNote string `json:"partialNote,omitempty"`
	// Outcome 是宿主结局标记的原文(对账时回填;空 = 未见标记)。
	Outcome string `json:"outcome,omitempty"`
	// SettledAt 是台账结算(confirmed/rolled-back/skipped-drift)时点。
	SettledAt *time.Time `json:"settledAt,omitempty"`
}

// RemoteChangeDeps 是安全流程的装配注入面(必填端口零宿主依赖,半配置
// 拒绝构造)。
type RemoteChangeDeps struct {
	// Applier 是既有执行腿(HelperApplier;逐条动作 + 强制重观察结算)。
	Applier Applier
	// Scheduler 是宿主定时动作端口。
	Scheduler RollbackScheduler
	// Source 是观察通道(预览/基线重验/对账共用一个证据世界)。
	Source Source
	// Records 是待决回退台账。
	Records RollbackRecordStore
	// Now 是时钟缝(nil = time.Now)。
	Now func() time.Time
	// DelaySeconds 是确认窗时长(0 = DefaultRollbackDelaySeconds)。
	DelaySeconds int
	// ScriptPath/OutcomePath 是回退产物路径的派生根(digest 拼接;空 =
	// 构造拒绝——路径约定单点在装配,域不猜)。
	ScriptPath  func(digest string) string
	OutcomePath func(digest string) string
}

// RemoteChange 承载远程修改安全流程。
type RemoteChange struct {
	applier     Applier
	scheduler   RollbackScheduler
	source      Source
	records     RollbackRecordStore
	now         func() time.Time
	delay       int
	scriptPath  func(digest string) string
	outcomePath func(digest string) string
}

// NewRemoteChange 构造安全流程;缺端口的装配是部署事故,构造期拒绝。
func NewRemoteChange(deps RemoteChangeDeps) (*RemoteChange, error) {
	switch {
	case deps.Applier == nil:
		return nil, errs.E(errs.CodeSchemaInvalid, "network: remote change requires the applier", "field", "Applier")
	case deps.Scheduler == nil:
		return nil, errs.E(errs.CodeSchemaInvalid, "network: remote change requires the rollback scheduler", "field", "Scheduler")
	case deps.Source == nil:
		return nil, errs.E(errs.CodeSchemaInvalid, "network: remote change requires an observation source", "field", "Source")
	case deps.Records == nil:
		return nil, errs.E(errs.CodeSchemaInvalid, "network: remote change requires the rollback record store", "field", "Records")
	case deps.ScriptPath == nil || deps.OutcomePath == nil:
		return nil, errs.E(errs.CodeSchemaInvalid, "network: remote change requires the artifact path functions", "field", "ScriptPath/OutcomePath")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	delay := deps.DelaySeconds
	if delay == 0 {
		delay = DefaultRollbackDelaySeconds
	}
	return &RemoteChange{
		applier: deps.Applier, scheduler: deps.Scheduler, source: deps.Source,
		records: deps.Records, now: now, delay: delay,
		scriptPath: deps.ScriptPath, outcomePath: deps.OutcomePath,
	}, nil
}

// RemoteApplyReceipt 是一次成功应用并已安排限时回退的事实。
type RemoteApplyReceipt struct {
	PlanDigest    string    `json:"planDigest"`
	AppliedAt     time.Time `json:"appliedAt"`
	Deadline      time.Time `json:"deadline"`
	DelaySeconds  int       `json:"delaySeconds"`
	TimerUnit     string    `json:"timerUnit"`
	ScriptPath    string    `json:"scriptPath"`
	PartialNote   string    `json:"partialNote,omitempty"`
	PartialPrefix int       `json:"partialPrefix,omitempty"`
}

// Apply 执行一次远程变更:确认门 → 词族门 → 台账门(先对账)→ 预览 →
// 登记限时回退(复核 pending)→ 应用 → 台账落盘。任一前置拒绝零网络
// 效应;apply 部分落地时把定时回退改期到已证前缀的反演并 typed 如实
// 回答。deadline 是 confirmedAt 的判据(到期未确认宿主回退)。
func (r *RemoteChange) Apply(ctx context.Context, intents []Intent, confirm bool) (RemoteApplyReceipt, error) {
	if !confirm {
		return RemoteApplyReceipt{}, errs.E(errs.CodePreconditionRequired,
			"network: applying network changes requires explicit confirmation",
			"action", "network-apply", "confirm", "required")
	}
	if len(intents) == 0 {
		return RemoteApplyReceipt{}, errs.E(CodeIntentInvalid, "network: intent batch is empty", "field", "intents")
	}

	// canonical 化(与 Apply 执行腿同一条单点):远程面的词形、前提拼
	// 写与回退脚本从此同一域。
	canonical := make([]Intent, len(intents))
	for i, raw := range intents {
		if err := validateIntent(raw); err != nil {
			return RemoteApplyReceipt{}, errs.E(CodeIntentInvalid, err.Error(), "index", strconv.Itoa(i))
		}
		c, err := canonicalIntent(raw)
		if err != nil {
			return RemoteApplyReceipt{}, errs.E(CodeIntentInvalid, err.Error(), "index", strconv.Itoa(i))
		}
		canonical[i] = c
		if !remoteFamilyKinds[c.Kind] && c.Kind != IntentKindDHCPDisable {
			return RemoteApplyReceipt{}, errs.E(CodeApplyBlocked,
				"network: remote changes are limited to the address/route families whose safe rollback is proven (first-stage scope, user ruling 2026-10-07); kind "+
					c.Kind+" stays refused for remote changes until an equally proven rollback exists",
				"reason", ReasonRemoteFamilyUnsupported, "index", strconv.Itoa(i), "kind", c.Kind)
		}
	}
	// dhcp-disable 组合词门(用户裁决 2026-10-11):关闭 DHCP 必须同时
	// 设置静态地址——netplan 布局下 DHCP=no 会使 networkd 移除一切地址
	// (naslo-t55k 实钉),裸 disable 是必然断联批。配对词 = 同批同链路的
	// static-address,且必须先于 disable(静态地址先落地,租约地址才被
	// 移除——管理连续性;netplan 布局的 static-address 由 naslo-iikt 落
	// networkd 配置面,批后 reload 清不掉,裁决意图由此真正成立)。不配对
	// (或不完整:validateIntent 已拒非 CIDR 地址轴)在计划校验期 typed
	// 拒绝,零网络效应。
	if err := checkRemoteDhcpDisablePairing(canonical); err != nil {
		return RemoteApplyReceipt{}, err
	}

	// 台账门:未决变更同一时刻至多一个(本次变更范围协调)。先对账:
	// 定时器已不在 pending 的旧台账在此结算腾位;仍 pending 则拒绝。
	if rec, err := r.records.Load(); err != nil {
		return RemoteApplyReceipt{}, err
	} else if rec != nil {
		if _, rerr := r.reconcile(ctx, *rec); rerr != nil {
			return RemoteApplyReceipt{}, rerr
		}
		if live, lerr := r.records.Load(); lerr == nil && live != nil && live.State == RollbackStateScheduled {
			return RemoteApplyReceipt{}, errs.E(CodeApplyBlocked,
				"network: a remote change is already pending a time-limited rollback (deadline "+
					live.Deadline.UTC().Format(time.RFC3339)+"); confirm it or let it roll back first",
				"reason", ReasonRollbackPending, "pendingDigest", live.PlanDigest)
		}
	}

	obs, err := ObserveNetwork(ctx, r.source)
	if err != nil {
		return RemoteApplyReceipt{}, err // 证据通道失败原样上浮
	}
	preview, err := PreviewApply(obs, canonical)
	if err != nil {
		return RemoteApplyReceipt{}, err
	}
	if preview.Blocked {
		reason := ReasonAdminPathLost
		msg := "projected change leaves no management path alive"
		if preview.Survives {
			for _, v := range preview.Intents {
				if v.Status == VerdictRefused {
					reason = v.Reason
					msg = v.Message
					break
				}
			}
		}
		return RemoteApplyReceipt{}, errs.E(CodeApplyBlocked,
			"network: change batch refused by the safety precheck: "+msg, "reason", reason)
	}

	digest := PlanDigest(canonical)
	now := r.now()
	deadline := now.Add(time.Duration(r.delay) * time.Second)
	script, err := RenderTimedRollbackScript(ApplyPlan{Intents: canonical, PlanDigest: digest}, obs, TimedScriptOptions{
		ScriptPath: r.scriptPath(digest), OutcomePath: r.outcomePath(digest),
		GeneratedAt: now, Deadline: deadline, DelaySeconds: r.delay,
	})
	if err != nil {
		// 回退依据不能证明(锚缺失/词族不可渲染)= 该远程变更拒绝
		// (§10:无法保证回退时不做该变更;拒绝零效应)。
		return RemoteApplyReceipt{}, err
	}
	if err := r.scheduler.Schedule(ctx, digest, r.delay, script); err != nil {
		if isDialFailure(err) {
			return RemoteApplyReceipt{}, errs.E(errs.CodeDependencyBlocked,
				"network: nas-helper is unreachable; the time-limited rollback cannot be scheduled: "+err.Error(),
				"reason", ReasonHelperUnreachable)
		}
		var e *errs.Error
		if errors.As(err, &e) && e.Code == errs.CodeDependencyBlocked {
			return RemoteApplyReceipt{}, err
		}
		return RemoteApplyReceipt{}, wrapScheduleFailure(err)
	}

	plan := ApplyPlan{Intents: canonical, PlanDigest: digest, CreatedAt: now}
	receipt, applyErr := r.applier.Apply(ctx, plan)
	if applyErr == nil {
		if err := r.records.Save(PendingRollback{
			PlanDigest: digest, State: RollbackStateScheduled,
			TimerUnit:  timerUnitOf(digest),
			ScriptPath: r.scriptPath(digest), OutcomePath: r.outcomePath(digest),
			Deadline: deadline, DelaySeconds: r.delay, CreatedAt: now,
		}); err != nil {
			return RemoteApplyReceipt{}, err
		}
		return RemoteApplyReceipt{
			PlanDigest: digest, AppliedAt: receipt.AppliedAt,
			Deadline: deadline, DelaySeconds: r.delay,
			TimerUnit: timerUnitOf(digest), ScriptPath: r.scriptPath(digest),
		}, nil
	}
	return RemoteApplyReceipt{}, r.applyFailed(ctx, plan, obs, canonical, applyErr, deadline)
}

// checkRemoteDhcpDisablePairing 是远程批的 dhcp-disable 组合词门(纯形状
// 校验,零观察零效应):每个 dhcp-disable 必须能在同批更早的位置找到同
// 链路的 static-address(关闭 DHCP 必须同时设置静态地址,用户裁决
// 2026-10-11)。地址事实的成立性(在否/管理路径存活)归后续预检按观察
// 裁决,这里只收口词的配对形状。
func checkRemoteDhcpDisablePairing(canonical []Intent) error {
	for i, c := range canonical {
		if c.Kind != IntentKindDHCPDisable {
			continue
		}
		paired := false
		for j := 0; j < i; j++ {
			if canonical[j].Kind == IntentKindAddrAdd && canonical[j].Link == c.Link {
				paired = true
				break
			}
		}
		if !paired {
			return errs.E(CodeApplyBlocked,
				"network: remote dhcp-disable on "+c.Link+" has no paired static-address in the same plan ordered before it; closing DHCP removes the lease address (DHCP=no makes networkd drop every address on the netplan layout), so a disable without a static address is a guaranteed-management-loss batch — pair it with a static-address on the same link (user ruling 2026-10-11)",
				"reason", ReasonRemoteDhcpDisableUnpaired, "index", strconv.Itoa(i), "link", c.Link)
		}
	}
	return nil
}

// applyFailed 是 apply 失败的诚实结算路径:已证前缀(prefix)的反演改
// 期接管定时回退;零前缀的拒绝撤销登记原样上浮。
func (r *RemoteChange) applyFailed(ctx context.Context, plan ApplyPlan, before Observation, canonical []Intent, applyErr error, deadline time.Time) error {
	prefixLen := confirmedPrefixOf(applyErr, len(canonical))
	if prefixLen == 0 {
		// 零效应(执行前的 typed 拒绝/拨号失败):撤销登记,变更不成立。
		if _, cerr := r.scheduler.Cancel(ctx, plan.PlanDigest); cerr != nil && !errors.Is(cerr, os.ErrNotExist) {
			// 撤销不能证实:原错误优先,但如实携带(定时器由 systemd 的
			// 同名互斥兜底;脚本前提对未落地的批必然 drift-stop,零网络
			// 效应可证)。
			applyErr = withDetail(applyErr, "rollbackCancelError", cerr.Error())
		}
		return applyErr
	}
	// 部分落地:旧登记的脚本前提按全批推导,对未落地部分必然 drift-stop
	// ——不能保护已落地前缀。改期:撤旧 → 前缀重渲(前提=前缀事实)→
	// 重登(同名互斥由 systemd 保证,实机钉定 stop 后名字立即可复用)。
	if _, cerr := r.scheduler.Cancel(ctx, plan.PlanDigest); cerr != nil {
		return withDetail(applyErr, "rollbackRescheduleError",
			"cancel of the stale rollback failed: "+cerr.Error())
	}
	prefix := canonical[:prefixLen]
	cur, oerr := ObserveNetwork(ctx, r.source)
	if oerr != nil {
		return withDetail(applyErr, "rollbackRescheduleError",
			"re-observation after the partial apply failed: "+oerr.Error()+
				"; local console action may be required (script: "+r.scriptPath(plan.PlanDigest)+")")
	}
	// 前缀反演必须在当前观察中成立(已证前缀的结算事实)——不成立说明
	// 世界又不是执行腿结算时的样子,改期依据不可证,如实交给本机途径。
	// dhcp-disable 在已证前缀内时,结算锚是同一观察锚(无 dynamic 租约
	// = disable 事实成立);其反演(dhcp-enable)的回退行由渲染器从
	// before 观察的 networkd 台账取 drop-in 锚。
	for i, in := range prefix {
		switch in.Kind {
		case IntentKindAddrAdd, IntentKindAddrRemove, IntentKindRouteAdd, IntentKindRouteRemove, IntentKindDHCPDisable:
		default:
			return withDetail(applyErr, "rollbackRescheduleError",
				"prefix intent "+strconv.Itoa(i)+" is outside the remote vocabulary")
		}
		if !intentHolds(cur, in) {
			return withDetail(applyErr, "rollbackRescheduleError",
				"confirmed prefix intent "+strconv.Itoa(i)+" no longer holds per the re-observation; local console action may be required")
		}
	}
	prefixPlan := ApplyPlan{Intents: prefix, PlanDigest: PlanDigest(prefix), CreatedAt: plan.CreatedAt}
	now := r.now()
	newDeadline := now.Add(time.Duration(r.delay) * time.Second)
	script, serr := RenderTimedRollbackScript(prefixPlan, before, TimedScriptOptions{
		ScriptPath: r.scriptPath(plan.PlanDigest), OutcomePath: r.outcomePath(plan.PlanDigest),
		GeneratedAt: now, Deadline: newDeadline, DelaySeconds: r.delay,
	})
	if serr != nil {
		return withDetail(applyErr, "rollbackRescheduleError",
			"the confirmed prefix has no provable rollback basis: "+serr.Error()+
				"; local console action may be required")
	}
	if rerr := r.scheduler.Schedule(ctx, plan.PlanDigest, r.delay, script); rerr != nil {
		return withDetail(applyErr, "rollbackRescheduleError",
			"rescheduling the rollback for the confirmed prefix failed: "+rerr.Error()+
				"; local console action may be required (script: "+r.scriptPath(plan.PlanDigest)+")")
	}
	note := "partial apply: intents 0.." + strconv.Itoa(prefixLen-1) + " confirmed; rollback rescheduled for the confirmed prefix"
	if serr := r.records.Save(PendingRollback{
		PlanDigest: plan.PlanDigest, State: RollbackStateScheduled,
		TimerUnit:  timerUnitOf(plan.PlanDigest),
		ScriptPath: r.scriptPath(plan.PlanDigest), OutcomePath: r.outcomePath(plan.PlanDigest),
		Deadline: newDeadline, DelaySeconds: r.delay, CreatedAt: now,
		PartialNote: note,
	}); serr != nil {
		return withDetail(applyErr, "rollbackRescheduleError", "record persist failed: "+serr.Error())
	}
	return withDetail(applyErr, "rollback", "rescheduled:"+newDeadline.UTC().Format(time.RFC3339))
}

// confirmedPrefixOf 从 apply 的 typed 错误提取已证前缀长度(执行腿在
// Details["confirmedCount"] 携带;缺席 = 零前缀)。
func confirmedPrefixOf(err error, total int) int {
	var e *errs.Error
	if !errors.As(err, &e) {
		return 0
	}
	n, cerr := strconv.Atoi(e.Details["confirmedCount"])
	if cerr != nil || n < 0 || n > total {
		return 0
	}
	return n
}

// ConfirmResponse 是确认动词的结算事实。
type ConfirmResponse struct {
	PlanDigest string    `json:"planDigest"`
	Outcome    string    `json:"outcome"` // rollback-cancelled | drift-acknowledged
	At         time.Time `json:"at"`
}

// 确认结局词表。
const (
	ConfirmOutcomeCancelled  = "rollback-cancelled"
	ConfirmOutcomeDriftKnown = "drift-acknowledged"
)

// Confirm 是「用户从新地址确认」动词:撤销定时回退(确认=回退按本次
// 变更范围协调的另一半)。到期已执行的回退拒绝确认(变更已不成立);
// 外部修改导致的 drift 跳过按操作员知情接受结算;结局拿不到证据时
// UNCERTAIN(不猜,先本机诊断)。
func (r *RemoteChange) Confirm(ctx context.Context, digest string) (ConfirmResponse, error) {
	rec, err := r.records.Load()
	if err != nil {
		return ConfirmResponse{}, err
	}
	if rec == nil || rec.PlanDigest != digest {
		return ConfirmResponse{}, errs.E(errs.CodeNotFound,
			"network: no pending rollback for this digest", "planDigest", digest)
	}
	if rec.State != RollbackStateScheduled {
		return ConfirmResponse{}, errs.E(CodeApplyBlocked,
			"network: the pending rollback is not in a confirmable state ("+rec.State+")",
			"planDigest", digest, "state", rec.State)
	}
	state, qerr := r.scheduler.Query(ctx, digest)
	if qerr != nil {
		return ConfirmResponse{}, qerr
	}
	now := r.now()
	if state.Pending {
		wasPending, cerr := r.scheduler.Cancel(ctx, digest)
		if cerr != nil {
			return ConfirmResponse{}, cerr
		}
		if !wasPending {
			// cancel 与 query 之间定时器消失(到期触发的窄窗):结局不明
			// 是唯一诚实回答——绝不把「确认了」写在回退可能已执行的世
			// 界上。
			return ConfirmResponse{}, errs.E(errs.CodeOperationUncertain,
				"network: the rollback timer vanished between the pending check and the cancel; its outcome must be re-observed before confirming",
				"reason", ReasonRollbackStateUnproven, "planDigest", digest)
		}
		settled := now
		rec.State = RollbackStateConfirmed
		rec.SettledAt = &settled
		if err := r.records.Save(*rec); err != nil {
			return ConfirmResponse{}, err
		}
		return ConfirmResponse{PlanDigest: digest, Outcome: ConfirmOutcomeCancelled, At: now}, nil
	}
	// 不在 pending:结局以标记与观察结算(§10:恢复前重验/结局如实)。
	marker, merr := r.scheduler.ReadOutcome(digest)
	switch {
	case errors.Is(merr, os.ErrNotExist):
		settled := now
		rec.State = RollbackStateUnknown
		rec.SettledAt = &settled
		if err := r.records.Save(*rec); err != nil {
			return ConfirmResponse{}, err
		}
		return ConfirmResponse{}, errs.E(errs.CodeOperationUncertain,
			"network: the rollback timer is gone and no outcome marker exists (host reboot or external stop); the outcome cannot be proven from here",
			"reason", ReasonRollbackStateUnproven, "planDigest", digest)
	case merr != nil:
		return ConfirmResponse{}, merr
	}
	outcome, perr := ParseRollbackOutcome(marker)
	if perr != nil {
		return ConfirmResponse{}, perr
	}
	settled := now
	rec.Outcome = marker
	rec.SettledAt = &settled
	switch outcome.Kind {
	case RollbackOutcomeRolledBack:
		rec.State = RollbackStateRolledBack
		if err := r.records.Save(*rec); err != nil {
			return ConfirmResponse{}, err
		}
		return ConfirmResponse{}, errs.E(CodeApplyBlocked,
			"network: the time-limited rollback already executed before confirmation; the change no longer holds (re-plan from a fresh observation)",
			"reason", ReasonRollbackAlreadyExecuted, "planDigest", digest,
			"failedLines", strconv.Itoa(outcome.FailedLines))
	default: // skipped-drift:回退按外部修改停止;变更事实仍在场。
		rec.State = RollbackStateSkippedDrift
		if err := r.records.Save(*rec); err != nil {
			return ConfirmResponse{}, err
		}
		return ConfirmResponse{PlanDigest: digest, Outcome: ConfirmOutcomeDriftKnown, At: now}, nil
	}
}

// PendingStatus 是 pending 查询的投影(惰性对账:宿主证据先于台账词)。
type PendingStatus struct {
	Record           PendingRollback
	SecondsRemaining int  // scheduled 态的倒计时(<=0 = 已到期未触发)
	TimerPending     bool // 查询时点的宿主事实
}

// Pending 查询未决回退并按宿主证据对账(定时器不在 pending 时以结局
// 标记结算台账;结局拿不到证据如实 unknown,不猜)。无台账 = nil。
func (r *RemoteChange) Pending(ctx context.Context) (*PendingStatus, error) {
	rec, err := r.records.Load()
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	return r.reconcile(ctx, *rec)
}

// reconcile 把一条台账行对齐宿主证据(只对 scheduled 态行动;结算态是
// 已证事实,原样投影)。对账会持久化结算(腾位/如实呈现的依据)。
func (r *RemoteChange) reconcile(ctx context.Context, rec PendingRollback) (*PendingStatus, error) {
	now := r.now()
	status := &PendingStatus{Record: rec}
	if rec.State != RollbackStateScheduled {
		return status, nil
	}
	state, qerr := r.scheduler.Query(ctx, rec.PlanDigest)
	if qerr != nil {
		return nil, qerr
	}
	status.TimerPending = state.Pending
	if state.Pending {
		status.SecondsRemaining = int(rec.Deadline.Sub(now) / time.Second)
		if status.SecondsRemaining < 0 {
			status.SecondsRemaining = 0
		}
		return status, nil
	}
	// 不在 pending:以结局标记结算(无标记 = unknown,不猜)。
	marker, merr := r.scheduler.ReadOutcome(rec.PlanDigest)
	settled := now
	switch {
	case errors.Is(merr, os.ErrNotExist):
		rec.State = RollbackStateUnknown
		rec.SettledAt = &settled
	default:
		if merr != nil {
			return nil, merr
		}
		if _, perr := ParseRollbackOutcome(marker); perr != nil {
			return nil, perr
		}
		rec.Outcome = marker
		o, _ := ParseRollbackOutcome(marker)
		if o.Kind == RollbackOutcomeRolledBack {
			rec.State = RollbackStateRolledBack
		} else {
			rec.State = RollbackStateSkippedDrift
		}
		rec.SettledAt = &settled
	}
	if err := r.records.Save(rec); err != nil {
		return nil, err
	}
	status.Record = rec
	return status, nil
}

// timerUnitOf 是单元名的域侧拼写(与 helper.RollbackTimerUnit 同表;
// 域不 import helper 的导出符号面之外的东西,helper 侧钉测对齐)。
func timerUnitOf(digest string) string {
	return "naslo-net-rollback-" + digest + ".timer"
}

// wrapTyped 把底层错误折进指定的 wire 码与 reason(保留原消息;拒绝是
// 决策,词形归调用方语境)。
func wrapTyped(err error, code errs.Code, reason, msg string) error {
	return errs.E(code, msg+": "+err.Error(), "reason", reason, "cause", errText(err))
}

// wrapScheduleFailure 包装 Schedule(登记限时回退)失败(naslo-ynh2):
// wire 契约码与 reason 不动(CodeApplyBlocked/ReasonRollbackSchedule-
// Unconfirmed——"无法保证回退时不做该变更"的分类不因善后改写),但底层
// typed 拒绝的码与 reason 逐字透传进 Details(causeCode/causeReason)。
// 修前 Schedule 的整个失败面(helper 词表门拒绝
// NETWORK_ROLLBACK_SCRIPT_CONTENT_INVALID、同 digest 字节冲突
// NETWORK_ROLLBACK_SCRIPT_CONFLICT、登记后 query 非 pending 等)全被
// 折成同一个 UNCONFIRMED——实机复钉失败时 wire 只剩一个字,归因只能
// 靠猜;Details 经 errs Envelope 逐字投影到响应体,排障面由此可归因。
// 非 typed 底层错误(cause 只有消息文本)不造 causeReason:没有机器可读
// 的 reason 可透传,不发明。
func wrapScheduleFailure(err error) error {
	wrapped := wrapTyped(err, CodeApplyBlocked, ReasonRollbackScheduleUnconfirmed,
		"network: the time-limited rollback could not be scheduled; refusing the remote change (no rollback, no change)")
	var cause *errs.Error
	if !errors.As(err, &cause) {
		return wrapped
	}
	var out *errs.Error
	if !errors.As(wrapped, &out) {
		return wrapped // wrapTyped 恒产 typed;不到此处
	}
	out.Details["causeCode"] = string(cause.Code)
	if reason := cause.Details["reason"]; reason != "" {
		out.Details["causeReason"] = reason
	}
	return wrapped
}

// withDetail 复制一个 typed 错误并追加 detail(apply 原错误携带改期事
// 实;原码与 reason 不动——失败的分类不因善后改写)。
func withDetail(err error, key, val string) error {
	var e *errs.Error
	if !errors.As(err, &e) {
		return err
	}
	cp := *e
	cp.Details = make(map[string]string, len(e.Details)+1)
	for k, v := range e.Details {
		cp.Details[k] = v
	}
	cp.Details[key] = val
	return &cp
}

func errText(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		if e.Details["reason"] != "" {
			return e.Details["reason"]
		}
		return string(e.Code)
	}
	return err.Error()
}

// FileRollbackRecordStore 是 RollbackRecordStore 的文件实现(nasd 数据
// 目录之下;tmp+rename 原子落盘,与受控文件写同一条纪律)。
type FileRollbackRecordStore struct {
	path string
}

// NewFileRollbackRecordStore 构造文件台账;目录必须已存在(部署事实,
// 不隐式 mkdir——mount 探针族同一边界)。
func NewFileRollbackRecordStore(path string) (*FileRollbackRecordStore, error) {
	if path == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "network: rollback record store requires a path")
	}
	if fi, err := os.Stat(filepath.Dir(path)); err != nil || !fi.IsDir() {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"network: rollback record store directory is missing", "dir", filepath.Dir(path))
	}
	return &FileRollbackRecordStore{path: path}, nil
}

// Load 读台账;文件缺席 = 无记录(nil, nil)——不是错误。
func (s *FileRollbackRecordStore) Load() (*PendingRollback, error) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, errs.E(CodeSourceFailed, "network: rollback record unreadable: "+err.Error())
	}
	var rec PendingRollback
	if err := jsonx.DecodeStrict(raw, &rec); err != nil {
		return nil, errs.E(CodeObservationMalformed,
			"network: rollback record is not the pinned shape: "+err.Error())
	}
	return &rec, nil
}

// Save 原子落盘(tmp+rename+目录 fsync;rename 后不复核——本地文件写
// 的失败在 err 里,读回复核归下一次 Load 的严格解码)。
func (s *FileRollbackRecordStore) Save(rec PendingRollback) error {
	blob, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return writeFileSync(s.path, blob)
}

// Clear 移除台账行(确认/回退结算后的腾位;缺席即已清,幂等)。
func (s *FileRollbackRecordStore) Clear() error {
	err := os.Remove(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errs.E(CodeSourceFailed, "network: rollback record removal failed: "+err.Error())
	}
	return nil
}

// writeFileSync 是 tmp+rename+目录 fsync 的本地原子写(fstab 族同款
// 纪律的最小形态)。
func writeFileSync(path string, blob []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".naslo-netrb-*")
	if err != nil {
		return errs.E(CodeSourceFailed, "network: rollback record tmp write failed: "+err.Error())
	}
	name := tmp.Name()
	if _, err := tmp.Write(blob); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return errs.E(CodeSourceFailed, "network: rollback record tmp write failed: "+err.Error())
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return errs.E(CodeSourceFailed, "network: rollback record tmp sync failed: "+err.Error())
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return errs.E(CodeSourceFailed, "network: rollback record tmp close failed: "+err.Error())
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return errs.E(CodeSourceFailed, "network: rollback record rename failed: "+err.Error())
	}
	if handle, err := os.Open(dir); err == nil {
		_ = handle.Sync()
		_ = handle.Close()
	}
	return nil
}
