package contentcore

// managerwatchdog.go — Core 独立监测可选 Manager 的可用性(naslo-m4m6
// 用户裁决:「Manager 进程停止:Core 连续探测失败且超过宽限时间后报警;
// Manager 恢复:关闭对应故障并发送恢复通知;Manager 未安装:正常配置
// 状态,不产生离线告警」)。capability 探针(managerHealthProbe)服务
// 能力发现;本循环以自己的节律(30s)探测,宽限(2×间隔)内不告——升级
// 重启与短时抖动不轰炸。
//
// 不可达 ≠ 业务故障:告警词形只说「Manager 不可达,无法观察其内部状
// 态」,不断言磁盘/服务状态;恢复事实只说「重新可达」。Core 自身停止
// 无法自我告警,归外部监控(裁决原文)。

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"naslo/internal/domain/notify"
)

const (
	managerWatchInterval = 30 * time.Second
	managerWatchGrace    = 2 * time.Minute
	managerIncidentKey   = "manager:unreachable"
	managerSubjectRef    = "manager"
)

type managerWatchdog struct {
	probe  func(ctx context.Context) (bool, error)
	ingest func(ctx context.Context, fact notify.ManagementFact, floor []string) (notify.EnqueueResult, error)
	// floor 在每次告警时刻解析活跃管理员(与 servicealerts 的 HTTP 摄入
	// 面同款)。ingest 的契约是「调用层保证管理员在册」:零通知规则的
	// 部署下底线是告警落地的唯一通道,nil floor 会让 ALERT/RECOVERY
	// 拿到 typed NOT_FOUND 且零行落库——「Manager 停止由 Core 告警」的
	// 裁决静默落空。
	floor    func(ctx context.Context) ([]string, error)
	interval time.Duration
	grace    time.Duration
	timeNow  func() time.Time

	mu           sync.Mutex
	firstFailure time.Time // 零值 = 健康
	alerted      bool
}

func newManagerWatchdog(probe *managerHealthProbe,
	ingest func(context.Context, notify.ManagementFact, []string) (notify.EnqueueResult, error),
	floor func(context.Context) ([]string, error)) *managerWatchdog {
	return &managerWatchdog{
		probe:    probe.probeAvailable,
		ingest:   ingest,
		floor:    floor,
		interval: managerWatchInterval,
		grace:    managerWatchGrace,
		timeNow:  time.Now,
	}
}

func (w *managerWatchdog) loop(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.check(ctx)
		}
	}
}

func (w *managerWatchdog) check(ctx context.Context) {
	ok, err := w.probe(ctx)
	if err != nil {
		// 探针内部错误按不可达同一事实处理:探测本身就是可用性证据;
		// capabilities 面的错误上抛语义不适用于可用性裁决。
		ok = false
	}
	w.mu.Lock()
	if ok {
		alerted := w.alerted
		w.firstFailure = time.Time{}
		w.alerted = false
		w.mu.Unlock()
		if alerted {
			w.emit(ctx, notify.KindRecovery, notify.SeverityInfo, "manager reachable again")
		}
		return
	}
	now := w.timeNow()
	if w.firstFailure.IsZero() {
		w.firstFailure = now
	}
	graced := !w.alerted && now.Sub(w.firstFailure) >= w.grace
	if graced {
		w.alerted = true
	}
	w.mu.Unlock()
	if graced {
		w.emit(ctx, notify.KindAlert, notify.SeverityError,
			fmt.Sprintf("manager unreachable since %s (cannot observe its internal state)", w.firstFailure.UTC().Format(time.RFC3339)))
	}
}

// emit 摄入一条看门狗事实:底线收件人按事实时刻解析(解析失败留痕并
// 继续按空底线投递——规则 fan-out 仍可能命中;零规则零管理员时 ingest
// 的 typed NOT_FOUND 如实留痕)。ingest 失败只记日志不中断循环:告警
// 失败这一事实本身必须可回查,而看门狗要活着报下一次。
func (w *managerWatchdog) emit(ctx context.Context, kind notify.Kind, severity notify.Severity, reason string) {
	var floor []string
	if w.floor != nil {
		admins, err := w.floor(ctx)
		if err != nil {
			log.Printf("managerwatchdog: resolve admin floor for %s fact: %v (proceeding with rule fan-out only)", kind, err)
		} else {
			floor = admins
		}
	}
	if _, err := w.ingest(ctx, w.fact(kind, severity, reason), floor); err != nil {
		log.Printf("managerwatchdog: ingest %s fact: %v", kind, err)
	}
}

func (w *managerWatchdog) fact(kind notify.Kind, severity notify.Severity, reason string) notify.ManagementFact {
	return notify.ManagementFact{
		EventID:     fmt.Sprintf("mgr-watch-%d", w.timeNow().UnixNano()),
		Producer:    "core",
		IncidentKey: managerIncidentKey,
		Kind:        kind,
		Severity:    severity,
		SubjectRef:  managerSubjectRef,
		Reason:      reason,
		Summary:     reason,
	}
}
