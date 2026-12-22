package system

// PowerGuard 决策面(naslo-uty.1,docs/architecture.md §10 "UPS 安全
// 关机通过现有 UPS 后端获取可信状态,在策略达到时通知、尽量结束相关
// 写入并关机";docs/reusable-code.md #49:旧仓 cmd/nasd(已退役,naslo-mht4)/power_guard.go
// 的决策真值表搬运)。
//
// 本文件是 UPS 条件 → 停止动作的联动半边:nut.go 把 ups.status 转成
// typed Condition;Guard 按固定周期观察它,达到 critical 时触发消费方
// 注入的停止序列(装配层把 OnStop 接到既有的关停路径)。不发明新动作
// 族:没有 executor 动作、没有任意命令面。
//
// 决策真值表(Decide,纯函数,全组合钉死):
//
//	fresh=true:
//	  FORCED_SHUTDOWN(FSD)         → Stop   "UPS 全员关机令"
//	  LOW_BATTERY + OnBattery      → Stop   "电池供电且电量低=剩余续航告急"
//	  LOW_BATTERY + !OnBattery     → Warn   "市电上的低电量=电池健康告警"
//	  ON_BATTERY                   → Warn   "正常电池供电只告警"
//	  ONLINE                       → None
//	  UNKNOWN                      → None   "fail-closed:证据缺失不动作"
//	fresh=false(观察过期/失败无章):
//	  任何条件(包括 FSD)          → None   "stale 读数可能是事件丢失后的
//	                                          陈旧回放,宁不动作不误停"
//
// 硬姿态:critical 只实例化上表的判定;任何未确证的 fresh 读数(FSD
// 过期、UNKNOWN、零时刻)都不动作。进程停止后没有自动恢复写入的路径,
// 因此也绝不因 ONLINE 恢复而"撤销"已触发的停止。
//
// 诚实边界(本切片不宣称的部分):
//   - 宿主 poweroff 的执行接线不在这里——OnStop 是注入回调,装配层接
//     什么就是什么;
//   - 已认证 critical 策略机器(候选/审批/收据)不存在;当前 critical
//     判定是无策略机器下的最小 fail-safe 形态(FSD,或 OB+LB);
//   - 告警/恢复 leg 是注入回调(log/通知由装配层决定),告警 Event 面
//     不在本切片;
//   - 跨 boot 时间基被阻断:新鲜度只在进程内用单调钟判定。

import (
	"context"
	"log"
	"sync"
	"time"
)

// 默认节律常量。数值是保守占位(旧仓 power_guard 同族):poll 周期
// 约束决策延迟,不承诺检测;新鲜度窗是进程内 stale 判定上界。现实
// 校准(对真实 upsd 的推送延迟与驱动刷新率)是有意的后续调参事项,
// 重校准是 reviewed change。
const (
	// DefaultPollInterval 是观察周期。
	DefaultPollInterval = 5 * time.Second
	// DefaultFreshnessWindow 是进程内新鲜度上界:超过这个年龄的读数
	// 过期,过期一律退回 observe-only(fail-closed 负例)。
	DefaultFreshnessWindow = 15 * time.Second
)

// Action 是一次观察驱动的动作决策。
type Action int

const (
	// ActionNone 是观察-only(包括 stale 与 Unknown:fail-closed)。
	ActionNone Action = iota
	// ActionWarn 是告警 leg,绝不停止。
	ActionWarn
	// ActionStop 是 critical:触发消费方注入的停止序列。
	ActionStop
)

// String 渲染动作用于状态边沿日志。
func (a Action) String() string {
	switch a {
	case ActionWarn:
		return "warn"
	case ActionStop:
		return "stop"
	default:
		return "none"
	}
}

// Decide 把一次观察(及其新鲜度)映射到动作——本函数就是决策真值表
// 本体:刻意全定义(每个条件都有一行)、刻意保守(只有 FSD,或"电池
// 供电且低电量"才停;正常电池供电只告警)。
func Decide(obs Observation, fresh bool) (Action, string) {
	if !fresh {
		// 观察过期 = 不误动作:新鲜度只在进程内判定,过期一律退回
		// observe-only——过期的 FSD 读数可能是事件丢失后的陈旧回放,
		// 拿它停机就是"宁不动作不误停"禁止的误动作。
		return ActionNone, "stale observation (fail-closed)"
	}
	switch obs.Condition {
	case ConditionForcedShutdown:
		// FSD:UPS master 下达的全员关机令——判定不依赖任何策略机器
		// 的在场或缺席,是最小 fail-safe 形态。
		return ActionStop, "UPS forced shutdown (FSD)"
	case ConditionLowBattery:
		if obs.OnBattery {
			return ActionStop, "on battery with low battery (remaining runtime critical)"
		}
		// 市电上的 LB:电池健康告警,市电仍在——停在这里是 fail-closed
		// 姿态禁止的误动作。
		return ActionWarn, "low battery on mains (battery health, not an emergency)"
	case ConditionOnBattery:
		// 正常电池供电只告警。
		return ActionWarn, "on battery (warn-only)"
	case ConditionOnline:
		return ActionNone, ""
	default:
		// typed Unknown:无 NUT/事件丢失/未知状态 = 不动作。
		return ActionNone, "unknown condition (fail-closed: " + obs.Reason + ")"
	}
}

// Fresh 以进程内单调钟裁决一个读年龄:ObservedAt 为零(失败的读没有
// 盖章)即 stale;年龄超过 window 即 stale。now 由调用方注入(Guard 用
// 自己的时钟 seam,测试用固定时钟)。
func Fresh(obs Observation, now time.Time, window time.Duration) bool {
	if obs.ObservedAt.IsZero() {
		return false
	}
	age := now.Sub(obs.ObservedAt)
	return age >= 0 && age <= window
}

// Guard 按固定节律观察 UPS 并在 critical 条件上触发注入的动作。结构
// 不携带全局状态;装配层把 Observer/Audit/OnStop 接到具体宿主。
type Guard struct {
	// Observer 是 UPS 观察源(nut.go 的 Client 是最常用实现)。
	Observer Observer
	// Interval 是观察周期;零值用 DefaultPollInterval。
	Interval time.Duration
	// Freshness 是新鲜度窗;零值用 DefaultFreshnessWindow。
	Freshness time.Duration
	// Now 是时钟 seam(测试注入;nil 用 time.Now)。
	Now func() time.Time
	// Audit 在停止动作发射前记录 typed critical 决策(一行审计,
	// 含条件/原始读数/理由)。按契约尽力而为:记录失败只记日志,
	// 停止照常执行——记录失败不得换走 fail-safe 动作(§10 "数据库
	// 写入失败不能阻止已明确必要的本机安全动作")。nil 时跳过记录。
	Audit func(ctx context.Context, obs Observation, reason string) error
	// OnWarn 是告警 leg(每次 warn 观察调用;日志渠道由装配层决定)。
	// nil 时静默。
	OnWarn func(obs Observation, reason string)
	// OnRecover 是恢复 leg(naslo-4md):warn 在册期间第一次「fresh 且
	// Condition==ONLINE」的观察调用恰好一次,携带该确认观察。Unknown
	// (NUT 消失)与 stale(证据过期)都不是恢复——fail-closed 不谎报
	// 来电,恢复事实必须由合格证据确证,同 Decide 的保守姿态。恢复是
	// 边沿事实不是节律事实:重复 ONLINE 轮不重发。nil 时静默。
	OnRecover func(obs Observation)
	// OnStop 触发消费方的停止序列。每个 Guard 生命周期恰好调用一次
	// ——第二次 critical 会看到停止已在途中。
	OnStop func(obs Observation, reason string)

	// warnOpen 锁存「warn 在册」:ActionWarn 置位,确认恢复清位。只被
	// poll/Run 的单一 goroutine 触及(直驱 poll 的测试同栈),无需锁。
	warnOpen bool
	once     sync.Once
	clock    func() time.Time
}

func (g *Guard) interval() time.Duration {
	if g.Interval > 0 {
		return g.Interval
	}
	return DefaultPollInterval
}

func (g *Guard) freshness() time.Duration {
	if g.Freshness > 0 {
		return g.Freshness
	}
	return DefaultFreshnessWindow
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Run 按节律轮询直到 ctx 结束,或 critical 条件发射一次性停止。状态
// 变化边沿才记日志——持续的 Unknown 或持续的 ONLINE 不刷屏。本调用
// 阻塞,由装配层在自己的 goroutine 里启动(observe.Cache 同款姿势)。
func (g *Guard) Run(ctx context.Context) {
	ticker := time.NewTicker(g.interval())
	defer ticker.Stop()
	last, ok := g.poll(ctx)
	if !ok {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			action, ok := g.poll(ctx)
			if !ok {
				return
			}
			if action != last {
				log.Printf("system-powerguard: power condition changed: %s -> %s", last, action)
			}
			last = action
		}
	}
}

// poll 执行一轮 observe→decide→act。ok=false 表示停止已发射,
// 守卫的工作结束。
func (g *Guard) poll(ctx context.Context) (Action, bool) {
	obs := g.Observer.Observe(ctx)
	action, reason := Decide(obs, Fresh(obs, g.now(), g.freshness()))
	switch action {
	case ActionStop:
		g.once.Do(func() {
			log.Printf("system-powerguard: CRITICAL %s ups=%s raw=%q: %s",
				obs.Condition, obs.UpsName, obs.RawStatus, reason)
			if g.Audit != nil {
				if err := g.Audit(ctx, obs, reason); err != nil {
					// 记录失败如实记日志;停止不被取消——fail-safe
					// 动作优先于自己的记录。
					log.Printf("system-powerguard: could not audit the critical decision: %v (the stop proceeds)", err)
				}
			}
			if g.OnStop != nil {
				g.OnStop(obs, reason)
			}
		})
		return ActionStop, false
	case ActionWarn:
		// 告警在册:恢复 leg 的锁存输入(跨 Unknown 轮存活——NUT 消失
		// 不解除在册告警,恢复要等合格证据)。
		g.warnOpen = true
		if g.OnWarn != nil {
			g.OnWarn(obs, reason)
		}
		return ActionWarn, true
	default:
		// 恢复 leg(naslo-4md):warn 在册期间第一次 fresh 且确认 ONLINE
		// 的观察是恢复。Unknown/stale 走到这里但过不了下面的证据门——
		// 「没消息」与「读数过期」都不是来电。
		if g.warnOpen && obs.Condition == ConditionOnline && Fresh(obs, g.now(), g.freshness()) {
			g.warnOpen = false
			if g.OnRecover != nil {
				g.OnRecover(obs)
			}
		}
		return ActionNone, true
	}
}
