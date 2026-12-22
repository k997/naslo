package managercore

// smartnotify_test.go — SMART 磁盘预警发布器钉测(naslo-uty.12 原创钉测
// 的移植,naslo-m4m6:自退役的 cmd/nasd/smart_notify_test.go 适配包名进
// managercore,断言逐条保留)。钉住:
//   - 温度超阈/SMART 自评 FAIL/自检触发失败三类事实各恰好一条结构化
//     ALERT(标题/severity/kind/subjectRef/incidentKey/幂等键前缀逐字,
//     正文携带可回查证据:读数、生效阈值、观察时刻、拒绝原话);
//   - 边沿驱动:同一 episode 的重复观察零重发(不随观察节律/日程节律
//     轰炸);恢复关账后重演告警可达(新事实新键);
//   - 阈值可配:装配阈值逐字生效,缺省 60;
//   - 诚实缺席:轴缺席/空快照零事实;UNCERTAIN 不是失败事实;
//   - 瞬态失败同键挂起重试(at-least-once),未决事实结算前不叠加新事
//     实;typed NOT_FOUND(无规则订阅)留痕结案不重试。
// 发布缝是钉测注入的 recorder(生产装配 = alertoutbox.go 的
// publishFact,闭环钉测在那里)。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/domain/notify"
	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/observe"
)

// publishRecorder 是发布缝的罐头实现:记录每次 (key, msg),可编程为
// 前 N 次瞬态失败或持续 typed NOT_FOUND。
type publishRecorder struct {
	mu        sync.Mutex
	keys      []string
	msgs      []notify.Message
	failFirst int  // 前 N 次调用瞬态失败,之后成功
	notFound  bool // 全部返回 typed NOT_FOUND(无规则订阅)
}

func (r *publishRecorder) publish(_ context.Context, key string, msg notify.Message) (notify.EnqueueResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keys = append(r.keys, key)
	r.msgs = append(r.msgs, msg)
	switch {
	case r.notFound:
		return notify.EnqueueResult{}, errs.E(errs.CodeNotFound,
			"notify: no active notification rule subscribes this message")
	case len(r.keys) <= r.failFirst:
		return notify.EnqueueResult{}, errors.New("control db unavailable")
	default:
		return notify.EnqueueResult{Created: true, UIDs: []string{"nt-fake"}}, nil
	}
}

func (r *publishRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.keys)
}

func (r *publishRecorder) call(i int) (string, notify.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.keys[i], r.msgs[i]
}

// smartSnap 构造发布器钉测用的一轮磁盘观察。
func smartSnap(readings ...system.DiskReading) system.DiskSnapshot {
	return system.DiskSnapshot{Disks: readings}
}

func smartTempReading(device string, temp *float64, health *bool) system.DiskReading {
	return system.DiskReading{Device: device, Temperature: temp, HealthPassed: health}
}

// smartWarnAt 是钉测的固定观察时刻(证据链逐字判据)。
var smartWarnAt = time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)

// TestSmartWarnTempEdgePublishesOnceAndRearms:超温边沿发布一条 ALERT,
// 同 episode 重复观察零重发;回落后 RECOVERY 关账;再次超温是新事实、
// 新键(重演告警可达)。
func TestSmartWarnTempEdgePublishesOnceAndRearms(t *testing.T) {
	rec := &publishRecorder{}
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{})
	hot, cool := 63.0, 55.0
	hotSnap := smartSnap(smartTempReading("/dev/sda", &hot, nil))
	coolSnap := smartSnap(smartTempReading("/dev/sda", &cool, nil))

	pub.onDiskSnapshot(hotSnap, smartWarnAt)
	pub.onDiskSnapshot(hotSnap, smartWarnAt)
	pub.onDiskSnapshot(hotSnap, smartWarnAt)
	if n := rec.count(); n != 1 {
		t.Fatalf("publish calls = %d, want exactly 1 (edge-driven, 不随观察节律重发)", n)
	}
	key, msg := rec.call(0)
	if !usesPrefix(key, smartWarnKeyPrefix) {
		t.Fatalf("idempotency key %q lacks the %s producer prefix", key, smartWarnKeyPrefix)
	}
	if msg.Title != "Disk temperature above threshold: /dev/sda" {
		t.Fatalf("title %q, want stable single line", msg.Title)
	}
	if msg.Severity != notify.SeverityWarning || msg.Kind != notify.KindAlert {
		t.Fatalf("severity/kind = %s/%s, want WARNING/ALERT", msg.Severity, msg.Kind)
	}
	if msg.SubjectRef != "disk-/dev/sda" {
		t.Fatalf("subjectRef %q, want disk-/dev/sda (disk- 前缀=磁盘轴对象词汇)", msg.SubjectRef)
	}
	if msg.IncidentKey != "smart-temp/dev/sda" {
		t.Fatalf("incidentKey %q, want smart-temp/dev/sda", msg.IncidentKey)
	}
	for _, fact := range []string{"63", "60", "2026-10-07T12:00:00Z"} {
		if !strings.Contains(msg.Body, fact) {
			t.Fatalf("body %q lacks the evidence fact %q (读数/生效阈值/观察时刻)", msg.Body, fact)
		}
	}

	// 降温:RECOVERY 与告警同 incident(域按 incident 作废未决告警),
	// episode 关账;重复降温零发布。
	pub.onDiskSnapshot(coolSnap, smartWarnAt)
	pub.onDiskSnapshot(coolSnap, smartWarnAt)
	if n := rec.count(); n != 2 {
		t.Fatalf("publish calls after recovery = %d, want exactly 2 (alert+recovery)", n)
	}
	rKey, rMsg := rec.call(1)
	if !usesPrefix(rKey, smartRecoveryKeyPrefix) {
		t.Fatalf("recovery key %q lacks the %s prefix", rKey, smartRecoveryKeyPrefix)
	}
	if rMsg.Kind != notify.KindRecovery || rMsg.Severity != notify.SeverityInfo {
		t.Fatalf("recovery severity/kind = %s/%s, want INFO/RECOVERY", rMsg.Severity, rMsg.Kind)
	}
	if rMsg.IncidentKey != "smart-temp/dev/sda" {
		t.Fatalf("recovery incidentKey %q, want the alert's incident", rMsg.IncidentKey)
	}

	// 再次超温:新事实、新键。
	pub.onDiskSnapshot(hotSnap, smartWarnAt)
	if n := rec.count(); n != 3 {
		t.Fatalf("publish calls after re-heat = %d, want 3", n)
	}
	k2, _ := rec.call(0)
	k3, _ := rec.call(2)
	if k2 == k3 {
		t.Fatalf("re-heat reused key %q (第二 episode 被域幂等接回旧行,重演告警哑掉)", k2)
	}
}

// TestSmartWarnConfiguredThresholdHonored:装配阈值逐字生效——45 的配
// 置在 45 触发(≥ 含等号)、44 不触发;同读数在缺省阈值(60)下不触发。
func TestSmartWarnConfiguredThresholdHonored(t *testing.T) {
	rec := &publishRecorder{}
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{TempC: 45})
	warm, cool := 45.0, 44.0
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", &warm, nil)), smartWarnAt)
	if rec.count() != 1 {
		t.Fatalf("configured threshold 45 did not trigger at 45 (calls=%d)", rec.count())
	}
	if _, msg := rec.call(0); !strings.Contains(msg.Body, "45") {
		t.Fatalf("body %q lacks the effective threshold evidence", msg.Body)
	}
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", &cool, nil)), smartWarnAt)
	if rec.count() != 2 {
		t.Fatalf("44 should close the episode with a recovery (calls=%d)", rec.count())
	}
	if _, msg := rec.call(1); msg.Kind != notify.KindRecovery {
		t.Fatalf("msg kind %s, want RECOVERY", msg.Kind)
	}

	rec3 := &publishRecorder{}
	pub3 := newSmartWarnPublisher(rec3.publish, system.DiskWarnThresholds{})
	pub3.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", &warm, nil)), smartWarnAt)
	if rec3.count() != 0 {
		t.Fatalf("default threshold 60 triggered at 45 (calls=%d)", rec3.count())
	}
}

// TestSmartWarnHealthEdge:设备自评 FAIL 是一次 ALERT;自评恢复 PASSED
// 关账 RECOVERY;从未告警的 PASSED 观察零发布。
func TestSmartWarnHealthEdge(t *testing.T) {
	rec := &publishRecorder{}
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{})
	failed, passed := false, true

	// 从未告警的 PASSED:零发布。
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", nil, &passed)), smartWarnAt)
	if rec.count() != 0 {
		t.Fatalf("healthy observation published %d facts, want 0", rec.count())
	}

	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", nil, &failed)), smartWarnAt)
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", nil, &failed)), smartWarnAt)
	if n := rec.count(); n != 1 {
		t.Fatalf("health alert calls = %d, want exactly 1", n)
	}
	key, msg := rec.call(0)
	if !usesPrefix(key, smartWarnKeyPrefix) {
		t.Fatalf("key %q lacks the alert prefix", key)
	}
	if msg.Title != "SMART health assessment failed: /dev/sda" {
		t.Fatalf("title %q", msg.Title)
	}
	if msg.IncidentKey != "smart-health/dev/sda" || msg.SubjectRef != "disk-/dev/sda" {
		t.Fatalf("incident/subject = %q/%q", msg.IncidentKey, msg.SubjectRef)
	}
	if !strings.Contains(msg.Body, "smart_status.passed=false") {
		t.Fatalf("body %q lacks the pinned evidence key", msg.Body)
	}

	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", nil, &passed)), smartWarnAt)
	if n := rec.count(); n != 2 {
		t.Fatalf("health recovery calls = %d, want 2 (alert+recovery)", n)
	}
	if _, rMsg := rec.call(1); rMsg.Kind != notify.KindRecovery || rMsg.IncidentKey != "smart-health/dev/sda" {
		t.Fatalf("recovery msg = %+v, want RECOVERY on the alert incident", rMsg)
	}
}

// TestSmartWarnAbsenceIsHonest:轴缺席(温度/健康 nil)= 零事实;空快照
// (宿主无盘)= 零事实;混合快照里可观察轴照常判定、缺席轴静默。
func TestSmartWarnAbsenceIsHonest(t *testing.T) {
	rec := &publishRecorder{}
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{})
	// 非 root 宿主逐台 open denied:两轴全 nil(diskobs 的缺席词汇)。
	pub.onDiskSnapshot(smartSnap(
		smartTempReading("/dev/sda", nil, nil),
		smartTempReading("/dev/sdb", nil, nil),
	), smartWarnAt)
	pub.onDiskSnapshot(smartSnap(), smartWarnAt) // 宿主无盘 = 合法缺席
	if rec.count() != 0 {
		t.Fatalf("absence produced %d facts, want 0 (无 SMART 能力诚实缺席不报警)", rec.count())
	}

	// 混合:sda 温度可观察且超阈(照常告警),sdb 轴缺席(静默)。
	hot := 70.0
	pub.onDiskSnapshot(smartSnap(
		smartTempReading("/dev/sda", &hot, nil),
		smartTempReading("/dev/sdb", nil, nil),
	), smartWarnAt)
	if n := rec.count(); n != 1 {
		t.Fatalf("mixed snapshot calls = %d, want exactly 1 (仅可观察轴判定)", n)
	}
	if _, msg := rec.call(0); msg.IncidentKey != "smart-temp/dev/sda" {
		t.Fatalf("incident %q, want the observable device only", msg.IncidentKey)
	}
}

// TestSmartWarnSelftestFacts:自检触发失败开账 ALERT(携带拒绝原话),
// 同台重复失败零重发,其后 SUCCEEDED 关账 RECOVERY;UNCERTAIN 不是失败
// 事实(零发布、不动账目)。
func TestSmartWarnSelftestFacts(t *testing.T) {
	rec := &publishRecorder{}
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{})
	failed := system.SelftestPassOutcome{
		Device: "/dev/sda", State: system.SelftestFailed,
		At: smartWarnAt, Detail: "Smartctl open device: /dev/sda failed: Permission denied",
	}
	pub.onSelftestOutcome(failed)
	pub.onSelftestOutcome(failed)
	if n := rec.count(); n != 1 {
		t.Fatalf("selftest alert calls = %d, want exactly 1 (同一故障一个 episode)", n)
	}
	key, msg := rec.call(0)
	if !usesPrefix(key, smartWarnKeyPrefix) {
		t.Fatalf("key %q lacks the alert prefix", key)
	}
	if msg.Title != "Scheduled SMART self-test failed: /dev/sda" {
		t.Fatalf("title %q", msg.Title)
	}
	if msg.IncidentKey != "smart-selftest/dev/sda" || msg.SubjectRef != "disk-/dev/sda" {
		t.Fatalf("incident/subject = %q/%q", msg.IncidentKey, msg.SubjectRef)
	}
	if !strings.Contains(msg.Body, "Smartctl open device: /dev/sda failed: Permission denied") {
		t.Fatalf("body %q lacks the refusal evidence", msg.Body)
	}

	// UNCERTAIN:结果不明不是失败事实——零发布、不开账。
	pub.onSelftestOutcome(system.SelftestPassOutcome{Device: "/dev/sdb", State: system.SelftestUncertain, At: smartWarnAt})
	if rec.count() != 1 {
		t.Fatalf("uncertain outcome published facts, want 0 (纪律 4:结果不明不冒充失败)")
	}

	// 同台 SUCCEEDED:关账 RECOVERY,同 incident;其后再 FAILED 是新事实。
	ok := system.SelftestPassOutcome{Device: "/dev/sda", State: system.SelftestSucceeded, At: smartWarnAt}
	pub.onSelftestOutcome(ok)
	pub.onSelftestOutcome(ok)
	if n := rec.count(); n != 2 {
		t.Fatalf("selftest recovery calls = %d, want 2", n)
	}
	if _, rMsg := rec.call(1); rMsg.Kind != notify.KindRecovery || rMsg.Severity != notify.SeverityInfo {
		t.Fatalf("recovery msg = %+v, want INFO/RECOVERY", rMsg)
	}
	pub.onSelftestOutcome(failed)
	if n := rec.count(); n != 3 {
		t.Fatalf("re-failed selftest calls = %d, want 3 (关账后重演告警可达)", n)
	}
}

// TestSmartWarnTransientFailureRetriesSameKey:瞬态失败挂起同键,下一
// 次观察结算(at-least-once:同键同消息重放,域接回原行);未决事实结
// 算前不叠加新事实(先清旧账再开新账)。
func TestSmartWarnTransientFailureRetriesSameKey(t *testing.T) {
	rec := &publishRecorder{failFirst: 2} // 前两次发布瞬态失败,之后成功
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{})
	hot := 63.0
	hotSnap := smartSnap(smartTempReading("/dev/sda", &hot, nil))

	// 第一拍:sda 事实发布失败,挂起。
	pub.onDiskSnapshot(hotSnap, smartWarnAt)
	if rec.count() != 1 {
		t.Fatalf("calls = %d, want the failed attempt", rec.count())
	}
	key, first := rec.call(0)

	// 第二拍:同键同消息重试仍失败——本轮让位,sdb 的新事实不开账。
	hotter := 75.0
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sdb", &hotter, nil)), smartWarnAt)
	if rec.count() != 2 {
		t.Fatalf("calls = %d, want exactly one pending retry", rec.count())
	}
	if k, msg := rec.call(1); k != key || msg.Title != first.Title {
		t.Fatalf("retry drifted from the pending fact: %q %+v (want same key, same message)", k, msg)
	}

	// 第三拍:发布面恢复——未决事实同键结算,随后本轮的新观察照常开账
	// (sdb 超温是新事实、新键)。
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sdb", &hotter, nil)), smartWarnAt)
	if n := rec.count(); n != 4 {
		t.Fatalf("calls = %d, want settled retry + new sdb fact", n)
	}
	if k, _ := rec.call(2); k != key {
		t.Fatalf("settled key %q, want the original %q (at-least-once)", k, key)
	}
	if _, msg := rec.call(3); msg.IncidentKey != "smart-temp/dev/sdb" {
		t.Fatalf("incident %q, want the sdb fact", msg.IncidentKey)
	}
}

// TestSmartWarnNotFoundSettles:无规则订阅(typed NOT_FOUND)= 留痕结案,
// 不进挂起、不随下一拍重试。
func TestSmartWarnNotFoundSettles(t *testing.T) {
	rec := &publishRecorder{notFound: true}
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{})
	hot := 63.0
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", &hot, nil)), smartWarnAt)
	pub.onDiskSnapshot(smartSnap(smartTempReading("/dev/sda", &hot, nil)), smartWarnAt)
	if rec.count() != 1 {
		t.Fatalf("calls = %d, want exactly 1 (NOT_FOUND 结案,不重试也不重复)", rec.count())
	}
}

// TestDiskWarnLoopJudgesFreshSnapshotsOnly:生产驱动只判新鲜投影——
// 已知快照交给发布器;Unknown(无新鲜证据)与 provider 失败(含
// smartctl 缺席)零发布;ctx 取消即退。间隔取 5ms 让钉测确定化;生产装
// 配用 diskObservationTTL。
func TestDiskWarnLoopJudgesFreshSnapshotsOnly(t *testing.T) {
	rec := &publishRecorder{}
	pub := newSmartWarnPublisher(rec.publish, system.DiskWarnThresholds{})
	hot := 63.0
	hotSnap := smartSnap(smartTempReading("/dev/sda", &hot, nil))
	prov := observe.ProviderFunc[system.DiskSnapshot](func(_ context.Context) (system.DiskSnapshot, error) {
		return hotSnap, nil
	})
	cache := observe.NewCache[system.DiskSnapshot](prov, observe.Config{
		TTL: time.Hour, Timeout: time.Second, Wait: 100 * time.Millisecond,
	}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		diskWarnLoop(ctx, cache, pub, 5*time.Millisecond)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for rec.count() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("diskWarnLoop did not judge the fresh snapshot within 2s")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, msg := rec.call(0); msg.IncidentKey != "smart-temp/dev/sda" {
		t.Fatalf("incident %q, want the hot disk fact", msg.IncidentKey)
	}

	// 观察通道失败(smartctl 缺席的宿主形状):零新增事实,节律不停摆,
	// ctx 取消即退。确定性化(naslo-8fft1):「失败零发布」不再以 50ms
	// 时窗作证(慢失败通道下窗内可零轮空转,回归假绿)——观察缓存的
	// 失败负缓存窗口收窄到 Interval=20ms(TTL 40ms 钳制保证 Interval<
	// TTL),provider 按节律重试,每次物理重试都是一轮真实观察的证据;
	// 等到 ≥3 次重试后再断言零发布,负断言挂在已发生的轮次上。
	var providerCalls atomic.Int64
	dead := observe.NewCache[system.DiskSnapshot](
		observe.ProviderFunc[system.DiskSnapshot](func(_ context.Context) (system.DiskSnapshot, error) {
			providerCalls.Add(1)
			return system.DiskSnapshot{}, errs.E(errs.CodeUnsupported, "smartctl is not available on this host")
		}),
		observe.Config{TTL: 40 * time.Millisecond, Interval: 20 * time.Millisecond, Timeout: time.Second, Wait: 100 * time.Millisecond}, nil)
	rec2 := &publishRecorder{}
	pub2 := newSmartWarnPublisher(rec2.publish, system.DiskWarnThresholds{})
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		diskWarnLoop(ctx2, dead, pub2, 5*time.Millisecond)
	}()
	// 轮次屏障:≥3 次真实观察重试已发生(每次 provider 调用都由一轮
	// diskWarnLoop 的 Get 触发),此后「零发布」才是有轮次证据的负断言。
	deadline2 := time.Now().Add(2 * time.Second)
	for providerCalls.Load() < 3 {
		if time.Now().After(deadline2) {
			t.Fatalf("diskWarnLoop only attempted %d observation(s) in 2s, want >= 3 (rhythm stalled?)", providerCalls.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if rec2.count() != 0 {
		t.Fatalf("unavailable observation published %d facts over %d failed observations, want 0 (诚实缺席不报警)", rec2.count(), providerCalls.Load())
	}
	cancel2()
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("diskWarnLoop did not exit after context cancel")
	}
	cancel()
	<-done
}

// usesPrefix 报告键是否以给定生产者前缀开头。
func usesPrefix(key, prefix string) bool {
	return len(key) >= len(prefix) && key[:len(prefix)] == prefix
}
