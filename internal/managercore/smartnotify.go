package managercore

// smartnotify.go — SMART 磁盘预警的 notify 发布器(naslo-uty.12,通知
// 发布面的第二个真实生产者;发布形状照 naslo-4md power_notify.go 先例)。
// naslo-m4m6:自退役的 cmd/nasd(已退役,naslo-mht4)/smart_notify.go 移植进 managercore——
// 两进程裁决下磁盘观察归管理面,发布经 Core 的 /api/v1/service/alerts
// 事实摄入面(publish 缝由装配注入:HTTP 投递,失败入 manager 库 outbox
// 重试);边沿判定/消息构造/流身份语义与原实现逐字同源。
// qna/03 §B2(磁盘温度/故障预警→Core)、§B24(Hardware Event→统一
// Notification)的兑现面。
//
// 触发源(不发明节律,工程纪律 10):
//   - 温度/SMART 健康:磁盘观察缓存(observe.Cache[system.DiskSnapshot])
//     的新鲜快照。观察节律本就是磁盘轴的产品契约(diskObservationTTL,
//     磁盘温度是慢变量)——diskWarnLoop 以同一节律读缓存,预警是观察的
//     消费者,不另设采集;Get 与后台刷新/按需读单飞合并,零第二条
//     smartctl 通道。判定词汇与阈值归一在 system 域(diskwarn.go),本面
//     只做边沿与发布翻译。
//   - 自检失败:uty.8 日程 pass 的逐台结局(system.SelftestPassOutcome)
//     ——触发源是日程宿主的 pass 边沿,不是任何轮询。
//
// 流身份裁决(idempotencyKey 语义,照 power_notify.go):
//   - 幂等键是「同一事实」的身份:每个 episode 边沿铸新键(dwa-/dwr-
//     前缀),重复观察零发布。恒定键是错的:第二次超温会被域幂等接回
//     旧行,重演告警哑掉。
//   - incident 是「同一故障」的稳定合并身份(smart-temp/<dev>、
//     smart-health/<dev>、smart-selftest/<dev>):同键告警的合并窗折叠、
//     RECOVERY 作废同 incident 未决告警,全部是 store.go/worker.go 的
//     域语义,本面零复制。
//   - 瞬态失败挂起未决事实,下一次触发按同键重试(at-least-once:同键
//     重放被域接回原行,零新副作用);挂起期长于本轮时由下一次观察拍/
//     自检回调兜底,不设后台重试循环(不发明节律)。
//   - typed NOT_FOUND(无规则订阅)是装配事实不是故障:留痕结案。
//
// 诚实缺席(验收标准「无 SMART 能力设备诚实缺席不报警」):
//   - smartctl 二进制缺席 = 观察通道整轮 UNSUPPORTED(diskCache.Get 以
//     error 上抛),diskWarnLoop 只留痕,不发布任何事实;
//   - 宿主无盘 = 合法缺席(空快照),零事实;
//   - 单台轴缺席(Temperature/HealthPassed 为 nil,如非 root 拒绝/设备
//     不支持)= 判定缺席(diskwarn.go),该轴不告警也不恢复——缺席证据
//     不开账也不关账(fail-closed:恢复需要新鲜的反面证据)。
//   - 自检结局 UNCERTAIN(结果不明)/UNSUPPORTED(能力缺席)不是失败
//     事实:纪律 4,结果不明不冒充失败告警,留痕即可。
//
// 词汇对齐:SubjectRef 用 "disk-" 前缀(对象词汇:st- 归存储空间、
// ups- 归 system 电源域、disk- 归磁盘轴,rules.go Selector.SubjectPrefix
// 的前缀订阅语义);severity/kind 全部取自域既有词汇表(WARNING/INFO ×
// ALERT/RECOVERY),零词汇扩展、零迁移。

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"sync"
	"time"

	"naslo/internal/domain/notify"
	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/observe"
)

// 幂等键前缀(ids.NewUID 的域前缀词汇,单 token+连字符):发布方身份在
// 键里可回查。dwa-=disk warn alert 事实,dwr-=disk warn recovery 事实。
const (
	smartWarnKeyPrefix     = "dwa-"
	smartRecoveryKeyPrefix = "dwr-"
)

// smartNotifyPublishBudget 给一次磁盘事实发布(站内写事务)的墙钟预算:
// 照 powerNotifyPublishBudget 同款独立预算形态——预警回调不经循环 ctx,
// 发布不随循环取消半途而废;超时按瞬态失败处理,同键挂起重试。
const smartNotifyPublishBudget = 5 * time.Second

// 磁盘预警的 incident 词汇:同一故障的稳定合并身份(≤256 单行),按
// 设备逐台开账。设备路径自带前导斜杠,直接拼接(smart-temp + /dev/sda
// = smart-temp/dev/sda),不重复加分隔符。
const (
	smartTempIncidentPrefix     = "smart-temp"
	smartHealthIncidentPrefix   = "smart-health"
	smartSelftestIncidentPrefix = "smart-selftest"
)

// smartPending 是一条未被发布面接受的事实(同键 at-least-once 重试)。
type smartPending struct {
	key string
	msg notify.Message
}

// smartWarnPublisher 把磁盘观察与自检 pass 的预警判定翻译成 notify 域
// 事实。publish 是 notify.Service.Enqueue 的消费者侧投影(装配绑定;
// 测试注入 fake)。状态被磁盘观察循环与自检日程宿主两个 goroutine 触
// 及,锁护;发布在锁内(与 power 先例同形:站内写快,串行化无争议)。
type smartWarnPublisher struct {
	publish func(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error)
	th      system.DiskWarnThresholds

	mu      sync.Mutex
	open    map[string]bool // 在册 incident(边沿抑制与恢复关账的唯一事实源)
	pending []smartPending  // 未被发布面接受的事实:同键重试
}

func newSmartWarnPublisher(publish func(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error), th system.DiskWarnThresholds) *smartWarnPublisher {
	return &smartWarnPublisher{publish: publish, th: th, open: make(map[string]bool)}
}

// onDiskSnapshot 消费一轮新鲜磁盘观察(CollectedAt 是实际采集时刻,通
// 知正文的时间锚):先结算未决事实,再对每台盘做温度/健康两族边沿判定。
func (p *smartWarnPublisher) onDiskSnapshot(snap system.DiskSnapshot, at time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), smartNotifyPublishBudget)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.flushLocked(ctx) {
		return // 未决事实仍未结算:本轮让位,下一拍同键重试
	}
	for _, d := range snap.Disks {
		j := system.JudgeDiskWarn(d, p.th)
		p.tempEdgeLocked(ctx, j, at)
		p.healthEdgeLocked(ctx, j, at)
	}
}

// tempEdgeLocked 是温度族的边沿:超阈开账告警,可观察且回到阈下才关账
// 恢复;轴缺席不动在册账目(缺席证据不开账也不关账,见文件头)。
func (p *smartWarnPublisher) tempEdgeLocked(ctx context.Context, j system.DiskWarnJudgment, at time.Time) {
	incident := smartTempIncidentPrefix + j.Device
	switch {
	case j.TempObserved && j.TempOverThreshold:
		if p.open[incident] {
			return // 同一超温 episode 的重复观察:边沿驱动,不随观察节律重发
		}
		p.open[incident] = true
		p.acceptLocked(ctx, ids.NewUID(smartWarnKeyPrefix), smartTempAlertMessage(j, at))
	case j.TempObserved:
		if !p.open[incident] {
			return // 无在册告警就没有恢复事实
		}
		delete(p.open, incident)
		p.acceptLocked(ctx, ids.NewUID(smartRecoveryKeyPrefix), smartTempRecoveryMessage(j, at))
	default:
		// 温度轴缺席:诚实缺席不报警(也不恢复)。
	}
}

// healthEdgeLocked 是 SMART 健康族的边沿:设备自评 FAIL 开账告警,自评
// 恢复 PASSED 才关账;轴缺席不动在册账目。
func (p *smartWarnPublisher) healthEdgeLocked(ctx context.Context, j system.DiskWarnJudgment, at time.Time) {
	incident := smartHealthIncidentPrefix + j.Device
	switch {
	case j.HealthObserved && j.HealthFailed:
		if p.open[incident] {
			return
		}
		p.open[incident] = true
		p.acceptLocked(ctx, ids.NewUID(smartWarnKeyPrefix), smartHealthAlertMessage(j, at))
	case j.HealthObserved:
		if !p.open[incident] {
			return
		}
		delete(p.open, incident)
		p.acceptLocked(ctx, ids.NewUID(smartRecoveryKeyPrefix), smartHealthRecoveryMessage(j, at))
	default:
		// 健康轴缺席:诚实缺席不报警(也不恢复)。
	}
}

// onSelftestOutcome 消费一次日程 pass 的单台触发结局(自检失败事实)。
// FAILED 开账告警;其后同台 SUCCEEDED 关账恢复(重复自检失败不随日程
// 节律重发——同一故障一个 episode;日程重跑失败的再告警由关账后的新
// episode 承载)。UNCERTAIN/UNSUPPORTED 不是失败事实(文件头裁决),
// 留痕、不动账目。
func (p *smartWarnPublisher) onSelftestOutcome(o system.SelftestPassOutcome) {
	ctx, cancel := context.WithTimeout(context.Background(), smartNotifyPublishBudget)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.flushLocked(ctx) {
		return
	}
	incident := smartSelftestIncidentPrefix + o.Device
	switch o.State {
	case system.SelftestFailed:
		if p.open[incident] {
			return
		}
		p.open[incident] = true
		p.acceptLocked(ctx, ids.NewUID(smartWarnKeyPrefix), smartSelftestAlertMessage(o))
	case system.SelftestSucceeded:
		if !p.open[incident] {
			return
		}
		delete(p.open, incident)
		p.acceptLocked(ctx, ids.NewUID(smartRecoveryKeyPrefix), smartSelftestRecoveryMessage(o))
	default:
		log.Printf("nasd smart notify: selftest %s ended %s (detail %q); not a failure fact, nothing published",
			o.Device, o.State, o.Detail)
	}
}

// smartTempAlertMessage 把一次温度超阈铸成结构化告警事实:标题稳定单
// 行,正文携带可回查证据(设备、逐字读数、生效阈值、观察时刻)。
func smartTempAlertMessage(j system.DiskWarnJudgment, at time.Time) notify.Message {
	return notify.Message{
		Title: "Disk temperature above threshold: " + j.Device,
		Body: fmt.Sprintf("Disk %s reports %s °C at %s, at or above the warning threshold (%s °C). Sustained heat shortens drive life; check airflow and workload.",
			j.Device, formatC(j.TempC), formatAt(at), formatC(j.ThresholdC)),
		Severity:    notify.SeverityWarning,
		Kind:        notify.KindAlert,
		SubjectRef:  smartSubjectRef(j.Device),
		IncidentKey: smartTempIncidentPrefix + j.Device,
	}
}

// smartTempRecoveryMessage 把一次确认降温铸成 RECOVERY 事实(域按
// incident 作废未决告警)。
func smartTempRecoveryMessage(j system.DiskWarnJudgment, at time.Time) notify.Message {
	return notify.Message{
		Title: "Disk temperature back below threshold: " + j.Device,
		Body: fmt.Sprintf("Disk %s reports %s °C at %s, back below the warning threshold (%s °C); the over-temperature warning is resolved.",
			j.Device, formatC(j.TempC), formatAt(at), formatC(j.ThresholdC)),
		Severity:    notify.SeverityInfo,
		Kind:        notify.KindRecovery,
		SubjectRef:  smartSubjectRef(j.Device),
		IncidentKey: smartTempIncidentPrefix + j.Device,
	}
}

// smartHealthAlertMessage 把一次设备自评 FAIL 铸成告警事实。
func smartHealthAlertMessage(j system.DiskWarnJudgment, at time.Time) notify.Message {
	body := fmt.Sprintf("Disk %s FAILED its SMART overall-health self-assessment (smart_status.passed=false, observed %s). The device is reporting its own failing condition; verify backups and plan replacement.",
		j.Device, formatAt(at))
	if j.Detail != "" {
		body += " smartctl detail: " + j.Detail
	}
	return notify.Message{
		Title:       "SMART health assessment failed: " + j.Device,
		Body:        body,
		Severity:    notify.SeverityWarning,
		Kind:        notify.KindAlert,
		SubjectRef:  smartSubjectRef(j.Device),
		IncidentKey: smartHealthIncidentPrefix + j.Device,
	}
}

// smartHealthRecoveryMessage 把一次设备自评恢复铸成 RECOVERY 事实。
func smartHealthRecoveryMessage(j system.DiskWarnJudgment, at time.Time) notify.Message {
	return notify.Message{
		Title: "SMART health assessment passed again: " + j.Device,
		Body: fmt.Sprintf("Disk %s reports SMART overall-health PASSED at %s; the earlier FAILED assessment is resolved. Attrition warnings from a drive that has failed once deserve scrutiny — check its self-test log.",
			j.Device, formatAt(at)),
		Severity:    notify.SeverityInfo,
		Kind:        notify.KindRecovery,
		SubjectRef:  smartSubjectRef(j.Device),
		IncidentKey: smartHealthIncidentPrefix + j.Device,
	}
}

// smartSelftestAlertMessage 把一次日程自检触发失败铸成告警事实。
func smartSelftestAlertMessage(o system.SelftestPassOutcome) notify.Message {
	body := fmt.Sprintf("The scheduled short self-test for %s did not start: smartctl refused the request at %s.",
		o.Device, formatAt(o.At))
	if o.Detail != "" {
		body += " smartctl: " + o.Detail
	}
	return notify.Message{
		Title:       "Scheduled SMART self-test failed: " + o.Device,
		Body:        body,
		Severity:    notify.SeverityWarning,
		Kind:        notify.KindAlert,
		SubjectRef:  smartSubjectRef(o.Device),
		IncidentKey: smartSelftestIncidentPrefix + o.Device,
	}
}

// smartSelftestRecoveryMessage 把同台自检触发恢复铸成 RECOVERY 事实。
func smartSelftestRecoveryMessage(o system.SelftestPassOutcome) notify.Message {
	return notify.Message{
		Title: "Scheduled SMART self-test started again: " + o.Device,
		Body: fmt.Sprintf("The scheduled short self-test for %s was accepted by the device at %s; the earlier trigger failure is resolved.",
			o.Device, formatAt(o.At)),
		Severity:    notify.SeverityInfo,
		Kind:        notify.KindRecovery,
		SubjectRef:  smartSubjectRef(o.Device),
		IncidentKey: smartSelftestIncidentPrefix + o.Device,
	}
}

// acceptLocked 发布一条事实并按结果归类:接受(含「没人监听」)即结
// 案;瞬态失败挂起同键重试(照 power_notify.go acceptLocked 同款裁决)。
func (p *smartWarnPublisher) acceptLocked(ctx context.Context, key string, msg notify.Message) {
	if _, err := p.publish(ctx, key, msg); err == nil {
		return
	} else if errs.Is(err, errs.CodeNotFound) {
		// 没人监听是装配事实(发布面显式回答,不静默丢弃):留痕并结案。
		log.Printf("nasd smart notify: no notification rule subscribes the disk fact (incident %s, subject %s); not retried",
			msg.IncidentKey, msg.SubjectRef)
		return
	} else {
		p.pending = append(p.pending, smartPending{key: key, msg: msg})
		log.Printf("nasd smart notify: publish failed, retrying with the same idempotency key on the next observation: %v", err)
	}
}

// flushLocked 结算未决事实(同键同消息 at-least-once:同键重放被域接
// 回原行,零新副作用)。返回 false = 仍有未决(本轮让位,不叠加新事实
// ——先清旧账,再开新账)。
func (p *smartWarnPublisher) flushLocked(ctx context.Context) bool {
	if len(p.pending) == 0 {
		return true
	}
	rest := p.pending[:0]
	settled := true
	for _, pf := range p.pending {
		_, err := p.publish(ctx, pf.key, pf.msg)
		if err == nil || errs.Is(err, errs.CodeNotFound) {
			continue
		}
		rest = append(rest, pf)
		settled = false
		log.Printf("nasd smart notify: publish still failing, keeping the pending fact (incident %s): %v", pf.msg.IncidentKey, err)
	}
	p.pending = rest
	return settled
}

// smartSubjectRef 是磁盘轴的对象词汇:disk- 前缀(rules.Selector.
// SubjectPrefix 的前缀订阅语义,与 st-/ups- 同族)。
func smartSubjectRef(device string) string {
	return "disk-" + device
}

// formatC 以最短十进制形渲染摄氏读数(62 → "62",62.5 → "62.5"):读数
// 是设备自报事实,渲染不添小数位、不四舍五入改值。
func formatC(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// formatAt 定宽 UTC 渲染观察时刻(证据链,照 power 先例)。
func formatAt(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

// diskWarnLoop 是磁盘预警的生产驱动(naslo-uty.12):以磁盘观察 TTL 的
// 有界节律读磁盘观察缓存的新鲜投影,把每轮新鲜快照交给预警发布器做边
// 沿判定。三态纪律:
//   - Known=true:新鲜观察,判定;
//   - Known=false(Unknown,观察未完成/预算边界):无新鲜证据,不判定
//     不报警(缺席证据不是告警事实),也不刷日志噪音;
//   - err(provider 失败,含 smartctl 缺席的 typed UNSUPPORTED):只留
//     痕——诚实缺席不报警,节律不停摆(下一拍照常)。
//
// 首轮立即执行(boot 即判一轮:缓存已在 Run 腿预热,通常即刻新鲜);
// 之后每 interval 一拍,经循环组 ctx 随 SIGTERM/Close 退出。
func diskWarnLoop(ctx context.Context, disks *observe.Cache[system.DiskSnapshot], pub *smartWarnPublisher, interval time.Duration) {
	evaluate := func() {
		snap, err := disks.Get(ctx)
		switch {
		case err != nil:
			log.Printf("nasd smart warn: disk observation unavailable, nothing judged: %v", err)
		case !snap.Known:
			// Unknown:无新鲜证据,不判定不报警(不是错误,不刷日志)。
		default:
			pub.onDiskSnapshot(snap.Value, snap.CollectedAt)
		}
	}
	evaluate()
	tk := time.NewTicker(interval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			evaluate()
		}
	}
}
