package native

// initsys.go — native 消费面按 init 系统分派（naslo-7e95；naslo-50r §10
// 裁决「OpenRC/runit 进 v1 服务管理范围」的消费侧兑现）：
//
// 裁决落地前，helper svc 动作族三 init 全动词在册，但本 Provider 只
// spawn systemctl——非 systemd 宿主上登记被 is-enabled 门 typed 拒、启停
// 结算被 is-active 拒，产品管理面整体不可用。本文件把观察/登记门/结算
// 三条腿按 init 分派：
//
//	systemd  既有 executil 观察类（nativesvc.is-active/is-enabled）与
//	         既有 settle() 原样——词表、结算语义、通道零漂移。
//	OpenRC / helper svc 动作族（受控通道，smart.* 的消费同姿势）：
//	runit    active 轴 = svc.unit.status 状态词（封闭词表的 Known 由
//	         helper 单一定义源判定，本包不复述词表）；
//	         enabled 轴 = svc.unit.list 成员事实（openrc 的词 = runlevel
//	         节名逐字；runit 的词 = "linked"——软链使能，与 systemctl
//	         unit-file 词表的 linked 同形：软链进使能集即开机在场）；
//	         结算词表逐词三态钉定（见 settleTable）。
//
// init 检测：helper.DetectInit（internal/helper/initsys.go 是单一定义源
// ——与 helper boot 注册 svc 词形组的是同一个探测函数、同一组实机判词
// /run/{systemd,openrc,runit}…）。装配期一次性注入（Config.Init），生
// 产 = helper.DetectInitDefault()。不用 helper registry.types 能力探测
// 定身份：能力在册只陈述「有此能力」，OpenRC/runit 的在册动作集几乎重
// 合，区分二者只能靠「reload 缺席」这类缺席推理——一个工具缺席就会翻
// 转身份归类，正是 initsys.go 拒绝的「装了包 ≠ 跑着 init」的镜像陷阱；
// 且 systemd 宿主的观察面本就不依赖 helper（qna 05 B.6），身份来源挂在
// helper 上反而给零 helper 部署添了假依赖。探测不出（InitUnknown）= 分
// 派诚实缺席：观察两轴 Known=false、登记门 DEPENDENCY_BLOCKED、结算
// Unknown——绝不默认 systemd（initsys.go「整族不注册」的镜像纪律）。
//
// 记录词形：登记记录是身份锚，词形门用三 init 词形的并集
// （ValidateRecordUnitWord）——init 检测漂移不得使既有记录不可读（否则
// 连撤权清理都被堵死）；init 严格词形在各执行门前独立收口
// （validateUnitWord），错形记录的每个宿主触碰都 typed 拒绝。

import (
	"context"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
)

// ValidateRecordUnitWord 钉登记记录/身份指纹的词形：三 init 词形的并集
// （systemd unit 名或裸宿主服务名）。记录与指纹是身份锚，跨 init 稳定
// ——init 检测漂移改变的是管理面通道，不是实例身份；词形外的名字仍
// typed 拒（并集是词表加宽，不是门放开）。
func ValidateRecordUnitWord(unit string) error {
	if helper.ValidateUnitName(unit) == nil {
		return nil
	}
	if helper.ValidateOpenRCServiceName(unit) == nil {
		return nil
	}
	return errs.E(errs.CodeSchemaInvalid,
		fmt.Sprintf("native service record: unit %q is neither a systemd unit name nor a bare host service name", unit),
		"unit", unit)
}

// validateUnitWord 是执行门的 init 严格词形：名字必须与宿主 init 的服务
// 名词形逐字一致（补/剥后缀是猜测，不做——helper svc 族同一裁决）。
func (c *Control) validateUnitWord(unit string) error {
	switch c.init {
	case helper.InitSystemd:
		return helper.ValidateUnitName(unit)
	case helper.InitOpenRC:
		return helper.ValidateOpenRCServiceName(unit)
	case helper.InitRunit:
		return helper.ValidateRunitServiceName(unit)
	default:
		// InitUnknown：没有可钉的词表。观察面已诚实缺席（observe 的
		// default 分支），任何宿主触碰由通道层 typed 拒绝收口——名字
		// 本身无过错，不以词形 422 掩盖「探测不出 init」的真实原因。
		return nil
	}
}

// observe 观察一个服务的两轴状态（按 init 分派；观察永不改写，§4.2）。
func (c *Control) observe(ctx context.Context, unit string) (Observation, error) {
	if err := c.validateUnitWord(unit); err != nil {
		return Observation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service observe: %v", err), "unit", unit)
	}
	switch c.init {
	case helper.InitSystemd:
		// systemd 面原样：executil 观察类是唯一结算面（qna 05 B.6）。
		return Observe(ctx, c.run, unit)
	case helper.InitOpenRC, helper.InitRunit:
		return c.observeViaHelper(ctx, unit), nil
	default:
		d := unknownInitDetail
		return Observation{Active: WordFact{Detail: d}, Enabled: WordFact{Detail: d}}, nil
	}
}

// observeActive 是结算腿的读回：结算唯一依据是 active 轴。systemd 保持
// 既有 Observe 双腿原样（零漂移优先）；OpenRC/runit 只打 svc.unit.status
// ——结算不需要列表事实，不多打一次宿主通道。
func (c *Control) observeActive(ctx context.Context, unit string) (Observation, error) {
	if err := c.validateUnitWord(unit); err != nil {
		return Observation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service observe: %v", err), "unit", unit)
	}
	switch c.init {
	case helper.InitSystemd:
		return Observe(ctx, c.run, unit)
	case helper.InitOpenRC, helper.InitRunit:
		if c.helper == nil {
			return Observation{Active: WordFact{Detail: noHelperDetail}}, nil
		}
		return Observation{Active: c.helperStatusLeg(ctx, unit)}, nil
	default:
		return Observation{Active: WordFact{Detail: unknownInitDetail}}, nil
	}
}

// unknownInitDetail 是 InitUnknown 的诚实缺席陈词（两轴/结算共用）。
const unknownInitDetail = "the host init system is undetectable; no native service observation channel can be interpreted"

// noHelperDetail 是 helper 面缺席的诚实陈词（观察/结算共用）。
const noHelperDetail = "this deployment has no helper face (nas-helper without the svc.unit action family); no native service observation channel exists"

// observeViaHelper 是 OpenRC/runit 的观察面：两轴各走一次 helper 只读
// 动作（svc.unit.status / svc.unit.list），与启停写动词同一受控通道。
func (c *Control) observeViaHelper(ctx context.Context, unit string) Observation {
	if c.helper == nil {
		return Observation{Active: WordFact{Detail: noHelperDetail}, Enabled: WordFact{Detail: noHelperDetail}}
	}
	return Observation{Active: c.helperStatusLeg(ctx, unit), Enabled: c.helperListLeg(ctx, unit)}
}

// helperStatusLeg 是 active 轴：svc.unit.status 的状态词读回。词的封闭
// 词表判定单点在 helper（SvcStatusResult.Known），本侧只搬运事实；wire
// 决策（INVOCATION_FAILED=服务缺席等观察到的失败终态、ACTION_UNKNOWN=
// 宿主 helper 无此族）与传输失联同折——证据通道没产出一个可解释的状
// 态词，Known=false 如实呈现（observeLeg 同一折叠语义）。
func (c *Control) helperStatusLeg(ctx context.Context, unit string) WordFact {
	raw, err := c.helper.Call(ctx, helper.ActionSvcUnitStatus, helper.UnitPayload{Unit: unit})
	if err != nil {
		return WordFact{Detail: fmt.Sprintf("status channel failed: %v", err)}
	}
	var res helper.SvcStatusResult
	if err := jsonx.DecodeStrict(raw, &res); err != nil {
		return WordFact{Detail: fmt.Sprintf("status readback does not parse as a status fact: %v", err)}
	}
	if res.Unit != unit {
		return WordFact{Word: res.Word,
			Detail: fmt.Sprintf("status readback carries unit %q, want %q; refusing to attribute it", res.Unit, unit)}
	}
	if !res.Known {
		return WordFact{Word: res.Word,
			Detail: fmt.Sprintf("state word %q (helper svc.unit.status) is outside the vocabulary; refusing to guess", res.Word)}
	}
	return WordFact{Word: res.Word, Known: true}
}

// helperListLeg 是 enabled 轴：svc.unit.list 成员事实。
//
//   - OpenRC：词 = 条目所在 runlevel 节名（rc-status --all 输出逐字）；
//     default 节优先（rc-update add default 即开机自启），多节在场确定性
//     取节。runlevel 名是宿主事实，非封闭词表——Known 声明的是「成员事
//     实形状完整」，词本身逐字呈现不折算。
//   - runit：词 = "linked"。runit 没有自己的使能词——svc.unit.enable 的
//     效应就是服务目录软链，systemctl unit-file 词表的 linked 恰是软链
//     使能的同形成员；本词是通道观察词（宿主工具不产出它），来源钉在
//     本函数。
//
// 名字不在列表 = NotFound 的如实缺席（登记门的 NOT_FOUND 证据）。
func (c *Control) helperListLeg(ctx context.Context, unit string) WordFact {
	raw, err := c.helper.Call(ctx, helper.ActionSvcUnitList, helper.ListPayload{})
	if err != nil {
		return WordFact{Detail: fmt.Sprintf("list channel failed: %v", err)}
	}
	var res helper.SvcUnitListResult
	if err := jsonx.DecodeStrict(raw, &res); err != nil {
		return WordFact{Detail: fmt.Sprintf("service list does not parse: %v", err)}
	}
	found := false
	runlevel := ""
	for _, e := range res.Units {
		if e.Name != unit {
			continue
		}
		if !found || e.Runlevel == "default" {
			found = true
			runlevel = e.Runlevel
		}
		if e.Runlevel == "default" {
			break // default 节即最高优先事实，后面的同名词条目不再看
		}
	}
	if !found {
		return WordFact{NotFound: true,
			Detail: fmt.Sprintf("service %q is not present in the host service list (helper %s)", unit, helper.ActionSvcUnitList)}
	}
	if c.init == helper.InitRunit {
		return WordFact{Word: "linked", Known: true}
	}
	if runlevel == "" {
		return WordFact{Detail: fmt.Sprintf("service %q is listed without a runlevel; the persistence fact is unshaped", unit)}
	}
	return WordFact{Word: runlevel, Known: true}
}

// ---- 结算（is-active 等价的三态收口，按 init 词表） --------------------

// settleTable 是一个 init 的启停结算词表（词全部来自该 init 实机钉死的
// 状态词表——openrcStatusWords/runitStatusWords 的子集，naslo-50r VM 竖
// 切逐字采；词表外的词由 !known 折叠进 Unknown，不入表）。语义与
// systemd settle() 同构：
//
//	start:成功词（幂等收敛，腿干净与否不推翻观察）→ Succeeded；失败词
//	  （观察到的相悖终态）→ Failed；瞬态词（job 未收敛）→ Unknown；
//	  oneshot 完成词 + 腿干净 → Succeeded 带词、腿不干净 → Unknown。
//	stop:离开 active 的词 → Succeeded（幂等收敛）；相悖终态 → Failed；
//	  瞬态词 → Unknown。
type settleTable struct {
	startSuccess   map[string]bool
	startFailed    map[string]bool
	startTransient map[string]bool
	// startOneshot 是「运行完成」态的词（OpenRC 的 inactive——服务按
	// 定义跑完即退的类型；runit 服务由 runsv 监督常驻，无此词，置空）。
	startOneshot  string
	stopSuccess   map[string]bool
	stopFailed    map[string]bool
	stopTransient map[string]bool
}

// openrcSettle 钉 rc-service 的结算词表。
var openrcSettle = settleTable{
	startSuccess:   map[string]bool{"started": true},
	startFailed:    map[string]bool{"crashed": true, "stopped": true},
	startTransient: map[string]bool{"starting": true, "stopping": true},
	startOneshot:   "inactive",
	stopSuccess:    map[string]bool{"stopped": true, "inactive": true, "crashed": true},
	stopFailed:     map[string]bool{"started": true, "starting": true},
	stopTransient:  map[string]bool{"stopping": true},
}

// runitSettle 钉 sv 的结算词表。down 在 start 腿后是相悖终态（sv start
// 的 exit 0 只在服务 up 时给出；读回 down = 起来后又死了，确定性失败）。
var runitSettle = settleTable{
	startSuccess:   map[string]bool{"run": true},
	startFailed:    map[string]bool{"down": true},
	startTransient: map[string]bool{"finish": true},
	startOneshot:   "",
	stopSuccess:    map[string]bool{"down": true},
	stopFailed:     map[string]bool{"run": true},
	stopTransient:  map[string]bool{"finish": true},
}

// settleByInit 按宿主 init 选结算面：systemd 走既有 settle()（零漂移），
// OpenRC/runit 走各自词表，InitUnknown 的观察轴恒 Known=false、由既有
// !known 分支折成 Unknown（结果不明，先观察）。unitType 是 systemd 结算
// 腿的按需类型证据（naslo-ug0d）；OpenRC/runit 没有单元文件 Type 通道，
// 词表的 oneshot 完成语保持既有钉定语义（OpenRC 的 inactive 需服务脚本
// 显式 opt-in，实机词表钉于 naslo-50r），参数在此被忽略。
func settleByInit(kind helper.InitKind, verb, uid, unit string, jobErr error, obs Observation, unitType WordFact) ControlReceipt {
	switch kind {
	case helper.InitOpenRC:
		return settleByTable(openrcSettle, verb, uid, unit, jobErr, obs)
	case helper.InitRunit:
		return settleByTable(runitSettle, verb, uid, unit, jobErr, obs)
	default:
		return settle(verb, uid, unit, jobErr, obs, unitType)
	}
}

// settleByTable 是词表驱动的结算（settle() 的 OpenRC/runit 同构体；三态
// 判序：成功词 → 失败词 → 瞬态词 → oneshot 完成词 → 词表外 Unknown）。
func settleByTable(tbl settleTable, verb, uid, unit string, jobErr error, obs Observation) ControlReceipt {
	word, known := obs.Active.Word, obs.Active.Known
	rc := ControlReceipt{Verb: verb, UID: uid, Unit: unit, ActiveWord: word, ActiveKnown: known}
	if jobErr != nil {
		rc.Detail = jobErr.Error()
	}
	if !known {
		rc.State = ControlUnknown
		if rc.Detail == "" {
			rc.Detail = obs.Active.Detail
		} else {
			rc.Detail = rc.Detail + "; " + obs.Active.Detail
		}
		return rc
	}
	var success, failed, transient map[string]bool
	oneshot := ""
	switch verb {
	case "start":
		success, failed, transient, oneshot = tbl.startSuccess, tbl.startFailed, tbl.startTransient, tbl.startOneshot
	case "stop":
		success, failed, transient = tbl.stopSuccess, tbl.stopFailed, tbl.stopTransient
	}
	switch {
	case success[word]:
		rc.State = ControlSucceeded
	case failed[word]:
		rc.State = ControlFailed
		if rc.Detail == "" {
			rc.Detail = "the unit reads " + word + " after a completed " + verb + " leg"
		}
	case transient[word]:
		rc.State = ControlUnknown
		if rc.Detail == "" {
			rc.Detail = "the unit still reads " + word + " after the " + verb + " leg; the job has not settled"
		}
	case verb == "start" && oneshot != "" && word == oneshot:
		if jobErr == nil {
			rc.State = ControlSucceeded
			if rc.Detail == "" {
				rc.Detail = "the start leg completed; the unit reads " + word + " (the completion state of a run-and-exit service)"
			}
		} else {
			rc.State = ControlUnknown
			if rc.Detail == "" {
				rc.Detail = "the start leg did not report success and the unit reads " + word + "; whether the job ran is unprovable"
			}
		}
	default:
		rc.State = ControlUnknown
	}
	return rc
}
