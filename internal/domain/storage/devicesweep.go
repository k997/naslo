// 设备级观察的节奏与配额(可复用清单 #9:旧仓 devicesweep.go 的扫描协调器)。
//
// 结构性配额:同一时刻至多一个在飞(in-flight)设备图扫描。后台兜底轮与
// 按需腿共享并合并到同一个在飞配额——不存在绕过配额、coverage 或 scanID
// 的即时读通道。一个扫描活过自己的 Timeout 预算即被逻辑放弃(落 FAILED
// 行),而物理读持有在飞配额直到它真正结束——迟到结果被丢弃,从不恢复
// 新鲜度。在飞配额只在该次尝试的台账结果落定之后释放(先落账、后释放:
// 先清 running 会让后继扫描更早开始并先落账,per-boot 的事实顺序就可能
// 与观察顺序相反——旧的观察迟到反而退休了新的事实)。这里的一切从不写
// 宿主:唯一的"变更"是通过 DeviceScanStore 端口落账的扫描事实。
//
// DB 纪律:协调器只依赖 DeviceScanStore 接口(architecture.md §2 领域声明
// 消费侧小接口,装配层注入实现),不绑定任何具体持久化类型。naslo 尚无
// device_scans / device_candidates 表——内存/回调实现先行,表迁移留给
// 后续任务(见任务报告)。
package storage

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"naslo/internal/ids"
)

// DeviceObserverBudgets 是扫描节奏的四个预算。它们是任务给定的数值红线:
// Interval 划分后台兜底轮,MaxAge 限定扫描有效性,Timeout 限定一次扫描,
// Wait 限定按需同步等待。
type DeviceObserverBudgets struct {
	// Interval 是后台兜底轮的节奏。
	Interval time.Duration
	// MaxAge 是扫描有效性的截止年龄。
	MaxAge time.Duration
	// Timeout 是一次扫描的预算。
	Timeout time.Duration
	// Wait 是按需腿的有界等待。
	Wait time.Duration
}

// 预算缺省值(旧仓 DEVICE_OBSERVER_* 家族的基线;现实校准是有意保留的
// 后续调参事项)。零值字段由构造函数回落到缺省——部分配置不得因未填而
// 解除一个界限。
const (
	DefaultDeviceSweepInterval = 60 * time.Second
	DefaultDeviceScanMaxAge    = 300 * time.Second
	DefaultDeviceScanTimeout   = 30 * time.Second
	DefaultDeviceScanWait      = 10 * time.Second
)

// DeviceScanProducer 是每笔扫描行上盖的可信生产者身份(控制面的进程内
// 设备观察者)。
const DeviceScanProducer = "storage/device-observer"

// CommittedScan 是一笔已结算扫描(成功或失败)落账的最小事实集。FAILED
// 行也是事实:较新的失败本身就是让较旧 COMPLETE 退休的证据。
type CommittedScan struct {
	// json 标签(naslo-ca0d):本结构同时是跨进程编排缝(storage-host 观察
	// 腿)的 wire 形状单源——Core 侧编排器消费 Manager 扫描腿的应答,两侧
	// 同构建、词形同源(与 8rsl 台账协调 wire 复用域形状同裁决)。仅注解,
	// 零行为变更。
	ScanID      string         `json:"scanId"`
	BootID      string         `json:"bootId"`
	Coverage    DeviceCoverage `json:"coverage"`
	Producer    string         `json:"producer"`
	StartedAt   time.Time      `json:"startedAt"`
	CollectedAt time.Time      `json:"collectedAt"`
	CommittedAt time.Time      `json:"committedAt"`
	SourceErrs  []string       `json:"sourceErrs,omitempty"`
	Judged      []JudgedDevice `json:"judged,omitempty"`
	// Devices 是观察向量的全设备行(分区/holder 节点在内,原样携带自
	// obs.Devices):破坏性闸的闭包与销毁/迁移的身份证据集从这里取分区
	// 行——绑定与挂载记录可能坐在分区上,判定候选集(只有顶层盘)对它们
	// 结构性失明(naslo-gf3e)。FAILED 扫描为 nil。行形状早于本字段的
	// 台账(测试手造扫描)缺席时,消费面回退判定行。
	Devices []ObservedDevice `json:"devices,omitempty"`
	// Mounts 是本次扫描的当前用途证据(原样携带自观察向量):身份判定
	// 的位置证据与"绑定对象此刻挂在哪里"的消费方(销毁闸)从这里取,
	// 不从上一次扫描重构。FAILED 扫描为 nil。
	Mounts []ObservedDeviceMount `json:"mounts,omitempty"`
}

// DeviceScanStore 是设备扫描台账的消费侧端口。实现由装配层注入;契约:
//
//   - RecordScan 落一笔已结算扫描(实现自由选择持久化或在内存保序);
//   - LatestScan 返回该 boot 世代的最新一笔扫描,"最新"由实现内建的
//     世代内单调序决定;该世代还没有任何扫描时返回 (nil, nil)——新 boot
//     永不把上一 boot 的行当作自己的最新事实。
type DeviceScanStore interface {
	RecordScan(ctx context.Context, scan CommittedScan) error
	LatestScan(ctx context.Context, bootID string) (*CommittedScan, error)
}

// DeviceScanCoordinator 持有唯一的在飞扫描配额与台账的生产入口。bootID
// 是本控制面 boot 的世代:重启的控制面得到新的世代——这正是"重启不得
// 借旧 COMPLETE 结果恢复放行"规则;旧世代的扫描行自然不再成为最新事实。
type DeviceScanCoordinator struct {
	store   DeviceScanStore
	obs     DeviceGraphObserver
	budgets DeviceObserverBudgets
	bootID  string
	clock   func() time.Time

	mu            sync.Mutex
	running       bool          // 一次尝试占用在飞配额
	ready         chan struct{} // 在飞尝试的台账结果可知(落账或超时放弃)时关闭——不是物理读结束的时刻
	invalidatedAt time.Time     // 效应退休水位线(ForceRefresh;零值 = 没有宣告过世界变更)
}

// NewDeviceScanCoordinator 构造协调器。budgets 的零值字段回落到缺省值
// (WithDefaults 纪律:部分配置不得解除界限);clock 为 nil 时回落 time.Now。
func NewDeviceScanCoordinator(store DeviceScanStore, obs DeviceGraphObserver,
	bootID string, budgets DeviceObserverBudgets, clock func() time.Time) *DeviceScanCoordinator {
	if budgets.Interval <= 0 {
		budgets.Interval = DefaultDeviceSweepInterval
	}
	if budgets.MaxAge <= 0 {
		budgets.MaxAge = DefaultDeviceScanMaxAge
	}
	if budgets.Timeout <= 0 {
		budgets.Timeout = DefaultDeviceScanTimeout
	}
	if budgets.Wait <= 0 {
		budgets.Wait = DefaultDeviceScanWait
	}
	if clock == nil {
		clock = time.Now
	}
	return &DeviceScanCoordinator{store: store, obs: obs, budgets: budgets, bootID: bootID, clock: clock}
}

// MaxAge 把有效性截止暴露给未来的消费闸门。
func (c *DeviceScanCoordinator) MaxAge() time.Duration { return c.budgets.MaxAge }

// BootID 暴露本协调器盖的世代。
func (c *DeviceScanCoordinator) BootID() string { return c.bootID }

// ForceRefresh 是破坏性效应后的重观察缝(naslo-w10):调用方在效应落盘
// 之后宣告「世界已在本时刻被改变」——本世代既有观察全部退休,任何采集
// 时刻不晚于退休水位线的扫描,即使 COMPLETE 且年龄合格也不再判新鲜;
// 下一次 EnsureFresh 必须重观察。返回退休水位线,调用方可据此核验后续
// 观察确实采集于效应之后(与 FreshScanSource 消费侧的 ScanInvalidator
// 端口同形,生产装配注入同一协调器实例)。
//
// 在飞扫描不被中断(结构性配额不动),但其结果若采集不晚于水位线同样
// 不判新鲜——按需腿会在配额内再起一次扫描。裁决按采集时间而非落账时间:
// 一个效应进行中采集、效应后才落账的观察描述的仍是效应前的世界。
func (c *DeviceScanCoordinator) ForceRefresh() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalidatedAt = c.clock()
	return c.invalidatedAt
}

// SweepPass 是后台兜底轮(维护入口):每 tick 至多一次扫描;已有在飞尝试
// (按需启动的,或上一 tick 仍持有配额的)时合并进去。维护运行方传入自己
// 的长命 context 且不设超时——扫描在协调器自己的 Timeout 预算下运行,
// 本调用只等台账结果(受该预算约束),从不等一个挂死的物理读。
func (c *DeviceScanCoordinator) SweepPass(ctx context.Context) (string, error) {
	ready, started := c.begin()
	if !started {
		return "in-flight merged", nil
	}
	select {
	case <-ready:
		return c.passSummary(ctx)
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// EnsureFresh 是按需腿:最新扫描 COMPLETE 且新鲜时直接作答;否则合并进
// (或在共享配额内启动)一次扫描,并至多等待 Wait 预算内的台账结果。越过
// 预算后调用方得到"不新鲜"的事实,而扫描继续在它自己的 Timeout 下运行
// ——不存在绕过配额、coverage 或 scanID 的同步读旁路。
//
// 结构化台账日志(naslo-wijl):每次裁决落一行 key=value 日志——谁(调用
// 点)在什么世界态(最新行 coverage/age/水位线)下拿到/未拿到新鲜观察。
// 修前 nasd 对扫描提交/失败/放弃零日志,"进程内扫描为何在该窗口不
// COMMIT" 无证据可查(排障盲点);现在每次 requireFreshScan 的拒绝都能
// 在 journald 里归因到具体判定轴,提交与未提交同样可见。
func (c *DeviceScanCoordinator) EnsureFresh(ctx context.Context) (*CommittedScan, bool, error) {
	row, fresh, reason, err := c.judgeLatestFresh(ctx)
	if err != nil || fresh {
		if err == nil {
			logScanVerdict("fresh", row, callerTag(2), "")
		}
		return row, fresh, err
	}
	logScanVerdict("not-fresh", row, callerTag(2), reason)
	// 启动或合并:两条路径等的是同一个结果通道。
	ready, merged := c.begin()
	log.Printf("storage: device scan attempt caller=%s %s", callerTag(2), mergeTag(merged))
	timer := time.NewTimer(c.budgets.Wait)
	defer timer.Stop()
	select {
	case <-ready:
		return c.latestFreshLogged(ctx, callerTag(2))
	case <-timer.C:
		// 等待预算到期:如实回答 Unknown/过期;扫描继续运行并守自己的
		// 超时(配额保持,若已放弃则迟到结果被丢弃)。
		logScanVerdict("wait-budget-expired", row, callerTag(2), reason)
		return c.latestFreshLogged(ctx, callerTag(2))
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}

// latestFreshLogged 是裁决的日志包装:结果(含不新鲜的原因轴)随调用点
// 一并落账,供排障回查。
func (c *DeviceScanCoordinator) latestFreshLogged(ctx context.Context, caller string) (*CommittedScan, bool, error) {
	row, fresh, reason, err := c.judgeLatestFresh(ctx)
	if err != nil {
		return row, fresh, err
	}
	if fresh {
		logScanVerdict("fresh", row, caller, "")
	} else {
		logScanVerdict("not-fresh", row, caller, reason)
	}
	return row, fresh, err
}

// logScanVerdict 落一行扫描裁决结构化日志。row 为 nil = 本世代还没有
// 任何扫描;reason 是 judgeLatestFresh 展开的判定轴(空 = 新鲜)。
func logScanVerdict(verdict string, row *CommittedScan, caller, reason string) {
	detail := "scan=none"
	if row != nil {
		detail = fmt.Sprintf("scan=%s coverage=%s collected_at=%s committed_at=%s source_errs=%q",
			row.ScanID, row.Coverage,
			row.CollectedAt.UTC().Format(time.RFC3339Nano),
			row.CommittedAt.UTC().Format(time.RFC3339Nano),
			row.SourceErrs)
	}
	log.Printf("storage: device scan verdict=%s caller=%s reason=%q %s", verdict, caller, reason, detail)
}

// mergeTag 描述本次 EnsureFresh 是启动了新扫描还是合并进在飞扫描。
func mergeTag(merged bool) string {
	if merged {
		return "quota=merged"
	}
	return "quota=started"
}

// callerTag 取调用点(file:line)作日志的"谁":跳过本包与 assembly 的
// 转发帧,落到域链的真实调用行(销毁/初始化/创建/precheck 各自可辨)。
func callerTag(skip int) string {
	for i := skip + 1; i < skip+6; i++ {
		_, file, line, ok := runtime.Caller(i)
		if !ok {
			break
		}
		base := filepath.Base(file)
		if base == "devicesweep.go" || base == "storage_wiring.go" {
			continue
		}
		return fmt.Sprintf("%s:%d", base, line)
	}
	return "unknown"
}

// begin 获取配额或加入在飞尝试。返回的 ready 通道关闭即该尝试的台账结果
// 可知。尝试刻意不携带调用方的 context:扫描活得比在 Wait 处放弃的按需
// 调用方更久(配额保持到真正结束),Timeout 预算才是它必须遵守的取消。
func (c *DeviceScanCoordinator) begin() (<-chan struct{}, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return c.ready, false
	}
	c.running = true
	ready := make(chan struct{})
	c.ready = ready
	scanCtx, cancel := context.WithTimeout(context.Background(), c.budgets.Timeout)
	abandoned := false
	var once sync.Once
	markAbandoned := func() {
		once.Do(func() {
			abandoned = true
			// 逻辑放弃:现在就落 FAILED 行;物理读持有配额直到结束,
			// 其迟到结果将被丢弃。
			if err := c.recordAbandoned(); err != nil {
				log.Printf("storage: device scan abandonment record failed: %v", err)
			}
			cancel()
			close(ready)
		})
	}
	timer := time.AfterFunc(c.budgets.Timeout, markAbandoned)
	go func() {
		obs, err := c.obs.ObserveDeviceGraph(scanCtx)
		timer.Stop()
		once.Do(func() {
			// 该尝试赢下了与自己超时的赛跑:台账结果先落,然后才释放
			// 配额(先落账、后释放)。提前清 running 会让后继扫描开始
			// ——并落账——而本次结果还在飞行,世代内的事实顺序就可能
			// 与观察顺序相反:较旧的观察迟到反而退休了较新的事实。
			c.commit(obs, err)
			cancel()
			c.mu.Lock()
			c.running = false
			c.mu.Unlock()
			close(ready)
		})
		// 超时路径(markAbandoned)已消费掉 once:它落了 FAILED 行,并刻意
		// 把配额保持到物理结束。迟到的结果被丢弃,配额现在释放——在该
		// 尝试可能落的一切账(并没有)之后。赢者路径不出手:once.Do 内已
		// 释放并 close(ready),此处再清一次会击穿被唤醒等待者刚开出的
		// 下一个扫描的在飞标志(2026-10-07 审查钉测
		// TestDeviceScanSingleFlightUnderContention)。
		if abandoned {
			log.Printf("storage: device scan %s late result dropped (timeout already recorded)",
				scanIDOrUnknown(obs))
			c.mu.Lock()
			c.running = false
			c.mu.Unlock()
		}
	}()
	return ready, true
}

// commit 把一次物理完成的扫描(或其源失败)落进台账。每笔落账(含失败)
// 落结构化日志(naslo-wijl):"谁在什么世界态下提交/未提交 COMMIT" 的
// 台账事实面——修前这里零日志,进程内扫描不 COMMIT 的现象无证据可查。
func (c *DeviceScanCoordinator) commit(obs *DeviceObservation, err error) {
	switch {
	case err != nil:
		c.recordFailure("DEVICE_SCAN_SOURCE_FAILED: " + err.Error())
	case obs == nil:
		c.recordFailure("DEVICE_SCAN_SOURCE_FAILED: device observation absent")
	default:
		scan := CommittedScan{
			ScanID:      obs.ScanID,
			BootID:      c.bootID,
			Coverage:    obs.Coverage,
			Producer:    DeviceScanProducer,
			StartedAt:   obs.StartedAt,
			CollectedAt: obs.CollectedAt,
			CommittedAt: c.clock(),
			SourceErrs:  obs.SourceErrs,
			Judged:      JudgeCandidates(obs),
			Devices:     obs.Devices,
			Mounts:      obs.Mounts,
		}
		log.Printf("storage: device scan committed scan=%s boot=%s coverage=%s collected_at=%s source_errs=%q devices=%d mounts=%d",
			scan.ScanID, scan.BootID, scan.Coverage,
			scan.CollectedAt.UTC().Format(time.RFC3339Nano), scan.SourceErrs,
			len(scan.Devices), len(scan.Mounts))
		if err := c.store.RecordScan(context.Background(), scan); err != nil {
			log.Printf("storage: device scan commit failed: %v", err)
		}
	}
}

// recordAbandoned 落超时的"逻辑放弃"FAILED 行。物理扫描没有产出任何可信
// 的东西,所以这里合成一笔扫描行——FAILED 行本身就是让任何较旧 COMPLETE
// 退休的事实。放弃同样落结构化日志(与提交对称:未 COMMIT 的世界态)。
func (c *DeviceScanCoordinator) recordAbandoned() error {
	now := c.clock()
	log.Printf("storage: device scan abandoned boot=%s timeout=%s (the physical read keeps the quota until it truly ends)",
		c.bootID, c.budgets.Timeout)
	return c.store.RecordScan(context.Background(), CommittedScan{
		ScanID:      newDeviceScanID(),
		BootID:      c.bootID,
		Coverage:    DeviceCoverageFailed,
		Producer:    DeviceScanProducer,
		StartedAt:   now.Add(-c.budgets.Timeout),
		CollectedAt: now,
		CommittedAt: now,
		SourceErrs:  []string{"DEVICE_SCAN_TIMEOUT: scan exceeded its budget and was logically abandoned"},
	})
}

// recordFailure 落源失败的 FAILED 行(结构化日志与提交/放弃同族)。
func (c *DeviceScanCoordinator) recordFailure(detail string) {
	now := c.clock()
	log.Printf("storage: device scan failed boot=%s detail=%q", c.bootID, detail)
	err := c.store.RecordScan(context.Background(), CommittedScan{
		ScanID:      newDeviceScanID(),
		BootID:      c.bootID,
		Coverage:    DeviceCoverageFailed,
		Producer:    DeviceScanProducer,
		StartedAt:   now,
		CollectedAt: now,
		CommittedAt: now,
		SourceErrs:  []string{detail},
	})
	if err != nil {
		log.Printf("storage: device scan failure record failed: %v", err)
	}
}

// latestFresh 读取本世代的最新扫描并裁决新鲜度(COMPLETE 且实际采集时间
// 在 MaxAge 之内、且严格晚于效应退休水位线)。落账时间戳必然是墙钟——有
// 效性横跨进程重启,那里没有单调读数可活;MaxAge 预算就是对这一暴露的审
// 阅基线答案。负年龄(时钟回拨)一律 fail closed。
func (c *DeviceScanCoordinator) latestFresh(ctx context.Context) (*CommittedScan, bool, error) {
	row, fresh, _, err := c.judgeLatestFresh(ctx)
	return row, fresh, err
}

// judgeLatestFresh 是 latestFresh 的归因版:额外返回不新鲜的原因轴
// (naslo-wijl 结构化台账日志的事实源)。裁决逻辑仍只有这一份,日志不
// 复制判定——两处各写一遍必然漂移,漂移的日志比没有日志更坏。
func (c *DeviceScanCoordinator) judgeLatestFresh(ctx context.Context) (*CommittedScan, bool, string, error) {
	c.mu.Lock()
	watermark := c.invalidatedAt
	c.mu.Unlock()
	row, err := c.store.LatestScan(ctx, c.bootID)
	if err != nil {
		return nil, false, "", fmt.Errorf("storage: latest device scan: %w", err)
	}
	if row == nil {
		return nil, false, "no-scan-in-generation", nil
	}
	if row.Coverage != DeviceCoverageComplete {
		return row, false, "coverage-not-complete", nil
	}
	age := c.clock().Sub(row.CollectedAt)
	if age < 0 || age > c.budgets.MaxAge {
		return row, false, fmt.Sprintf("age-out-of-window(age=%s,max=%s)", age, c.budgets.MaxAge), nil
	}
	// 效应退休水位线:采集不晚于水位线瞬间的观察证明不了自己见过效应后
	// 的世界(与效应同瞬间采集的读数两边都可能是)——fail closed,不得
	// 当新鲜作答;下一次 EnsureFresh 会在配额内再起一次采集严格晚于水位
	// 线的扫描(naslo-w10)。
	if !watermark.IsZero() && !row.CollectedAt.After(watermark) {
		return row, false, fmt.Sprintf("collected-before-effect-watermark(wm=%s)", watermark.UTC().Format(time.RFC3339Nano)), nil
	}
	return row, true, "", nil
}

// passSummary 在结果落定后渲染维护摘要。
func (c *DeviceScanCoordinator) passSummary(ctx context.Context) (string, error) {
	row, _, err := c.latestFresh(ctx)
	if err != nil {
		return "", err
	}
	if row == nil {
		return "scan=none", nil
	}
	// FAILED/PARTIAL 结果是已落账的事实,不是 sweep 错误:维护机制下个
	// tick 重试。
	return fmt.Sprintf("scan=%s coverage=%s", row.ScanID, row.Coverage), nil
}

// newDeviceScanID 铸台账的扫描句柄(物理扫描存在时用观察者自己的 ID;
// 合成行在这里取一个)。
func newDeviceScanID() string {
	return ids.NewUID("devscan-")
}

func scanIDOrUnknown(obs *DeviceObservation) string {
	if obs == nil {
		return "unknown"
	}
	return obs.ScanID
}
