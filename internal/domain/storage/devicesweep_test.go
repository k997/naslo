package storage

// 扫描协调器的单飞/超时/迟到结果语义(移植自旧仓 devicegraph_test.go 的
// TestDeviceSweepCommitsLedger、TestDeviceCoordinatorSingleFlightAndTimeout
// 与 TestDeviceScanCommitBeforeQuotaRelease):结构性配额(按需与后台合并
// 进同一个在飞扫描)、超时逻辑放弃(FAILED 行)而配额保持到物理结束、迟到
// 结果丢弃、配额在台账结果落定之后才释放。台账经 DeviceScanStore 端口注入
// (内存实现)——协调器不绑定任何持久化类型。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeDeviceObserver 是设备级观察 seam:罐头图或错误,可选阻塞供协调器的
// 超时/合并测试。calls 是原子的:协调器在自己的 goroutine 上跑观察调用,
// 测试 goroutine 并发读计数。entered(非 nil 时)在每次进入观察的瞬间
// 发一记非阻塞通知——"物理扫描已启动并持有配额"的确定性同步点。
type fakeDeviceObserver struct {
	mu      chan struct{} // 非 nil 时 ObserveDeviceGraph 阻塞直到关闭(不可取消)
	entered chan struct{} // 非 nil 时每次进入观察即发一记(非阻塞,缓冲充足)
	calls   atomic.Int64
	graph   *DeviceObservation
	err     error
	scanID  int
}

func (f *fakeDeviceObserver) callCount() int64 { return f.calls.Load() }

// observe 返回罐头图,每次调用带新 scan ID(图自己的 CollectedAt 原样带过
// ——一个陈旧的罐头扫描无论重观察多少次都保持陈旧)。
func (f *fakeDeviceObserver) observe() *DeviceObservation {
	f.scanID++
	g := *f.graph
	g.ScanID = g.ScanID + string(rune('a'+f.scanID-1))
	return &g
}

// ObserveDeviceGraph 实现端口。非 nil 的 mu 刻意让读不可取消(只在通道上
// 阻塞,无视 ctx):这正是超时契约存在的情形——放弃无法强迫读结束,所以
// 配额必须保持到真正结束,迟到结果必须被丢弃。
func (f *fakeDeviceObserver) ObserveDeviceGraph(ctx context.Context) (*DeviceObservation, error) {
	f.calls.Add(1)
	if f.entered != nil {
		select {
		case f.entered <- struct{}{}:
		default:
		}
	}
	if f.mu != nil {
		<-f.mu
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.observe(), nil
}

// memScanStore 是 DeviceScanStore 的内存实现:per-boot 保序(按落账顺序),
// LatestScan 返回最后一笔。所有方法在互斥锁下执行,使并发协调器测试与
// -race 安静。
type memScanStore struct {
	mu    sync.Mutex
	scans map[string][]CommittedScan
}

func newMemScanStore() *memScanStore {
	return &memScanStore{scans: map[string][]CommittedScan{}}
}

func (s *memScanStore) RecordScan(_ context.Context, scan CommittedScan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scans[scan.BootID] = append(s.scans[scan.BootID], scan)
	return nil
}

func (s *memScanStore) LatestScan(_ context.Context, bootID string) (*CommittedScan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.scans[bootID]
	if len(rows) == 0 {
		return nil, nil
	}
	last := rows[len(rows)-1]
	return &last, nil
}

// count 返回某 boot 世代下满足谓词的行数(测试断言用)。
func (s *memScanStore) count(bootID string, keep func(CommittedScan) bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.scans[bootID] {
		if keep == nil || keep(r) {
			n++
		}
	}
	return n
}

// rows 返回某 boot 世代台账的保序快照(锁内拷贝——裸读 map 与落账
// goroutine 无同步边,naslo-8fft1)。
func (s *memScanStore) rows(bootID string) []CommittedScan {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]CommittedScan(nil), s.scans[bootID]...)
}

// lastOf 返回某 boot 世代的最后一笔(无行时 nil)。
func (s *memScanStore) lastOf(bootID string) *CommittedScan {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.scans[bootID]
	if len(rows) == 0 {
		return nil
	}
	last := rows[len(rows)-1]
	return &last
}

// watchStore 在台账写路径(RecordScan)上挂确定性同步点(b9f2e86 在飞
// 检测腿风格):每笔落账先写进底层内存台账、再即时通知 recorded 通道——
// 测试收到通知即该行已在台账里。时序负证不再用睡眠窗口等"迟到提交自己
// 出现":接收/排空该通道得到的即是完整的落账事实流。
type watchStore struct {
	*memScanStore
	recorded chan CommittedScan
}

func newWatchStore(inner *memScanStore) *watchStore {
	return &watchStore{memScanStore: inner, recorded: make(chan CommittedScan, 8)}
}

func (w *watchStore) RecordScan(ctx context.Context, scan CommittedScan) error {
	if err := w.memScanStore.RecordScan(ctx, scan); err != nil {
		return err
	}
	select {
	case w.recorded <- scan:
	default:
	}
	return nil
}

// budgetsForTests 让协调器测试保持快速且确定。
func budgetsForTests() DeviceObserverBudgets {
	return DeviceObserverBudgets{
		Interval: time.Hour, MaxAge: time.Minute,
		Timeout: 200 * time.Millisecond, Wait: 80 * time.Millisecond,
	}
}

// TestDeviceSweepCommitsLedger 钉住台账生产入口:一次 pass 落扫描行与判定
// 候选,失败扫描落失败事实且不碰候选行,较新的失败让较旧 COMPLETE 退休。
func TestDeviceSweepCommitsLedger(t *testing.T) {
	store := newMemScanStore()
	ctx := context.Background()
	obs := &fakeDeviceObserver{graph: blankGraph()}
	coord := NewDeviceScanCoordinator(store, obs, "boot-a", budgetsForTests(),
		func() time.Time { return testNow })

	summary, err := coord.SweepPass(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if summary == "" {
		t.Fatal("sweep summary empty for a COMPLETE pass")
	}

	row := store.lastOf("boot-a")
	if row == nil {
		t.Fatal("no scan row landed")
	}
	if row.Coverage != DeviceCoverageComplete || row.BootID != "boot-a" || row.Producer != DeviceScanProducer {
		t.Fatalf("scan row = %+v, want COMPLETE/boot-a/producer", row)
	}
	if len(row.Judged) != 1 || row.Judged[0].Judgement != DeviceEligible {
		t.Fatalf("judged = %+v, want the single ELIGIBLE disk", row.Judged)
	}
	if row.CommittedAt != testNow || !row.CollectedAt.Equal(testNow) {
		t.Fatalf("timestamps = committed %v collected %v, want the injected clock", row.CommittedAt, row.CollectedAt)
	}

	// 第二次 pass 落第二行(世代内事实推进),判定刷新同一候选。
	if _, err := coord.SweepPass(ctx); err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if n := store.count("boot-a", nil); n != 2 {
		t.Fatalf("scan rows = %d, want 2", n)
	}

	// 失败扫描落失败事实,且没有候选行。
	failCoord := NewDeviceScanCoordinator(store, &fakeDeviceObserver{err: errors.New("lsblk exploded")},
		"boot-a", budgetsForTests(), func() time.Time { return testNow })
	if _, err := failCoord.SweepPass(ctx); err != nil {
		t.Fatalf("failed-observation sweep must commit the failure, not fail the pass: %v", err)
	}
	last := store.lastOf("boot-a")
	if last == nil || last.Coverage != DeviceCoverageFailed {
		t.Fatalf("latest scan = %+v, want FAILED (the newer failure retires the older COMPLETE)", last)
	}
	if len(last.Judged) != 0 {
		t.Fatalf("failed scan carried judged candidates %+v, want none", last.Judged)
	}
	if len(last.SourceErrs) != 1 || !strings.Contains(last.SourceErrs[0], "DEVICE_SCAN_SOURCE_FAILED") {
		t.Fatalf("source errs = %v, want the typed source-failure detail", last.SourceErrs)
	}
}

// TestDeviceCoordinatorSingleFlightAndTimeout 钉住结构性配额:按需与后台
// 合并进一个在飞扫描;活过超时的扫描被逻辑放弃(FAILED 行)而读继续持有
// 配额;迟到结果被丢弃;配额只在物理结束释放。
//
// 确定性纪律(时序负证零睡眠):同步点挂在观察入口(obs.entered)与台账
// 写路径(store.recorded)上。"迟到结果必须被丢弃"的负证由顺序链钉死:
// 放弃尾部的配额释放发生在迟到 goroutine 的提交尝试之后(先落账、后释放
// 的生产不变量),一次真正赢下配额、跑完并落了自己的账的 pass 即证明迟到
// 提交的确定性机会窗已关——此刻 boot 世代台账里若出现该次新鲜扫描之外的
// COMPLETE 行,就是迟到结果被提交,红。
func TestDeviceCoordinatorSingleFlightAndTimeout(t *testing.T) {
	mem := newMemScanStore()
	store := newWatchStore(mem)
	ctx := context.Background()
	obs := &fakeDeviceObserver{graph: blankGraph(), entered: make(chan struct{}, 4), mu: make(chan struct{})}
	// 合并腿用长超时、短等待:本腿不断言超时(超时是放弃腿的事),短
	// 预算在负载下提前到期会插入合成 FAILED 行污染合并观察
	// (TestDeviceScanCommitBeforeQuotaRelease 同款纪律);等待预算短于
	// 扣住物理读的时间,按需调用方会在配额仍被持有时耗尽预算返回——返回
	// 即其 begin() 已走完(等待计时在 begin 之后启动),两个调用方的合并
	// 决定就此落定,不再依赖"close 前调度到"的窗口。
	mergeBudgets := DeviceObserverBudgets{Interval: time.Hour, MaxAge: time.Minute,
		Timeout: 30 * time.Second, Wait: 50 * time.Millisecond}
	coord := NewDeviceScanCoordinator(store, obs, "boot-a", mergeBudgets,
		func() time.Time { return testNow })

	// 两个并发按需调用方:等物理扫描进入观察(阻塞在 obs.mu 上,配额被
	// 持有)是确定性的——此后任何调用方只能合并,起不了第二个扫描。
	done := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, _, _ = coord.EnsureFresh(ctx)
			done <- struct{}{}
		}()
	}
	select {
	case <-obs.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the on-demand callers never started a physical scan")
	}
	// 两个调用方都在等待预算上返回:此刻配额仍被持有(物理读还扣在
	// obs.mu 上),他们的 begin() 必然已经发生且只能合并——观察计数就此
	// 是终值:合并进同一扫描 = 1;起得了第二个扫描 = 合并被击穿 = 2。
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("on-demand callers did not return on their wait budget while the quota was held")
		}
	}
	if n := obs.callCount(); n != 1 {
		t.Fatalf("observer calls = %d, want 1 (two concurrent callers merged into the single physical scan)", n)
	}
	// 尝试持有配额时,后台 tick 也合并进去(它的 begin() 在配额被持有时
	// 运行,合并摘要即确定性证明;有界 ctx 只作挂死护栏)。
	mergeCtx, cancelMerge := context.WithTimeout(ctx, 2*time.Second)
	defer cancelMerge()
	summary, err := coord.SweepPass(mergeCtx)
	if err != nil {
		t.Fatalf("background sweep: %v", err)
	}
	if summary != "in-flight merged" {
		t.Fatalf("background summary = %q, want the in-flight merge", summary)
	}

	// 放开物理读:合并扫描落账,结果对后续按需调用方即可见。
	close(obs.mu)
	select {
	case rec := <-store.recorded:
		if rec.BootID != "boot-a" || rec.Coverage != DeviceCoverageComplete {
			t.Fatalf("merged-scan ledger write = %s/%s, want boot-a COMPLETE", rec.BootID, rec.Coverage)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the merged scan never landed its COMPLETE row")
	}
	row, fresh, err := coord.EnsureFresh(ctx)
	if err != nil || !fresh {
		t.Fatalf("post-commit EnsureFresh fresh=%v err=%v, want fresh", fresh, err)
	}
	if row.Coverage != DeviceCoverageComplete {
		t.Fatalf("committed coverage = %s, want COMPLETE", row.Coverage)
	}

	// 超时放弃:读活过预算,FAILED 行落账,迟到结果被丢弃,配额保持到
	// 物理结束。
	obs.mu = make(chan struct{})
	coord2 := NewDeviceScanCoordinator(store, obs, "boot-b", budgetsForTests(),
		func() time.Time { return testNow })
	go func() {
		_, _, _ = coord2.EnsureFresh(ctx)
	}()
	select {
	case <-obs.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the timeout-leg scan never entered the observer")
	}
	// 超时落账 FAILED:写路径同步点——收到通知即行已在台账,零轮询窗口。
	select {
	case rec := <-store.recorded:
		if rec.BootID != "boot-b" || rec.Coverage != DeviceCoverageFailed {
			t.Fatalf("post-timeout ledger write = %s/%s, want boot-b FAILED", rec.BootID, rec.Coverage)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the timed-out scan never landed its FAILED row")
	}
	if n := obs.callCount(); n != 2 {
		t.Fatalf("observer calls = %d, want exactly the one in-flight attempt of this boot", n)
	}
	// 物理读还在外面时,后台 pass 必须合并(配额保持到真正结束),
	// 从不启动第二个扫描。
	postTimeoutCtx, cancelPostTimeout := context.WithTimeout(ctx, 2*time.Second)
	defer cancelPostTimeout()
	summary, err = coord2.SweepPass(postTimeoutCtx)
	if err != nil {
		t.Fatalf("post-timeout sweep: %v", err)
	}
	if summary != "in-flight merged" {
		t.Fatalf("post-timeout summary = %q, want the merge (quota held by the abandoned read)", summary)
	}
	// 迟到的物理结果到达——必须被丢弃。泵到配额释放:放弃尾部的配额释放
	// 发生在迟到提交尝试之后,所以一轮真正赢下配额并落了自己的账的 pass
	// 即证明迟到提交的机会窗已关;合并轮立即返回、零状态变更,泵只推进
	// 到赢的那一轮(先合并后赢是正常的调度次序,不是证据)。
	close(obs.mu)
	pumpCtx, cancelPump := context.WithTimeout(ctx, 2*time.Second)
	defer cancelPump()
	for {
		summary, err = coord2.SweepPass(pumpCtx)
		if err != nil {
			t.Fatalf("post-release sweep: %v", err)
		}
		if summary != "in-flight merged" {
			break // 赢下配额的一轮:真扫描已跑完并落了自己的账
		}
	}
	// 排空写路径事实流:超时 FAILED 之后落进台账的 boot-b COMPLETE 必须
	// 恰好是释放后的那一次新扫——多出来的任何一笔都是被提交的迟到结果。
	var completes []CommittedScan
drain:
	for {
		select {
		case rec := <-store.recorded:
			if rec.BootID == "boot-b" && rec.Coverage == DeviceCoverageComplete {
				completes = append(completes, rec)
			}
		default:
			break drain
		}
	}
	if len(completes) != 1 {
		t.Fatalf("%d COMPLETE scans landed for boot-b, want exactly the one post-release scan (the late result must be dropped): %+v",
			len(completes), completes)
	}
	// 台账终态:boot-b 恰两行——超时 FAILED 在前、释放后的新鲜 COMPLETE
	// 在后(配额保持到物理结束:中间起不了第二个真扫)。
	rows := mem.scans["boot-b"]
	if len(rows) != 2 {
		t.Fatalf("boot-b ledger rows = %d, want 2 (the FAILED timeout row, then the post-release COMPLETE)", len(rows))
	}
	if rows[0].Coverage != DeviceCoverageFailed || rows[1].Coverage != DeviceCoverageComplete {
		t.Fatalf("boot-b ledger = %s then %s, want FAILED then COMPLETE", rows[0].Coverage, rows[1].Coverage)
	}
	// 配额已释放:下一次 pass 跑了真扫描(本 boot 的第二个物理观察)。
	if n := obs.callCount(); n != 3 {
		t.Fatalf("observer calls = %d, want 3 (a fresh attempt after the physical end)", n)
	}
}

// gatedStore 只扣住第一次 RecordScan(被测的在飞台账落账);之后每次
// RecordScan 直通。用 CAS 而非 sync.Once:Once 会把并发的 RecordScan
// 调用者都堵在被扣住的那个身后,恰好串行化了测试必须自由观察的落账顺序。
type gatedStore struct {
	DeviceScanStore
	entered chan struct{}
	release chan struct{}
	arrived atomic.Bool
}

func (d *gatedStore) RecordScan(ctx context.Context, scan CommittedScan) error {
	if d.arrived.CompareAndSwap(false, true) {
		close(d.entered)
		<-d.release
	}
	return d.DeviceScanStore.RecordScan(ctx, scan)
}

// TestDeviceScanCommitBeforeQuotaRelease 钉住释放顺序:在飞配额只在本次
// 尝试的台账结果落定之后释放。在落账前清 running 会让后继扫描开始——并
// 落账——而第一次尝试自己的结果还在飞行,世代内顺序就可能不同意观察顺序:
// 较旧的观察迟到,反而退休了较新的事实。
//
// 确定性化(naslo-8fft1):负断言不再挂 1s 时窗——慢速后继扫描下窗口可
// 整场空转(窗内零行,红退化为 2.4s 后的行数断言且归因丢失)。后继调用
// 方在 Wait 预算内必然返回(合并腿等到预算边界;缺陷腿自起扫描后返回),
// 它的返回就是「配额裁决已完成」的机制证据;此刻观察计数(进入即原子
// 递增)钉死「没有第二个物理扫描启动」,台账行数钉死「没有行抢先落账」。
// 缺陷(先释放后落账)下无论后继快慢,第二个物理扫描的进入计数当场抓到。
func TestDeviceScanCommitBeforeQuotaRelease(t *testing.T) {
	mem := newMemScanStore()
	store := &gatedStore{DeviceScanStore: mem, entered: make(chan struct{}), release: make(chan struct{})}
	ctx := context.Background()
	obs := &fakeDeviceObserver{graph: blankGraph()}
	// 长超时:由测试放开落账,超时噪音不会插入合成的 FAILED 行。Wait 收
	// 窄到 300ms:后继的返回屏障只需要预算边界,不必等 2s。
	budgets := DeviceObserverBudgets{Interval: time.Hour, MaxAge: time.Minute,
		Timeout: 30 * time.Second, Wait: 300 * time.Millisecond}
	coord := NewDeviceScanCoordinator(store, obs, "boot-order", budgets, func() time.Time { return testNow })

	attemptDone := make(chan struct{})
	go func() { _, _, _ = coord.EnsureFresh(ctx); close(attemptDone) }()
	select {
	case <-store.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the first attempt's commit never reached the ledger")
	}

	// 尝试的物理读已结束,落账还在飞行。后继调用方必须合并(结果还不可
	// 知)——绝不能启动可能先落账的第二个扫描。
	obs.err = errors.New("successor scan fails")
	successorDone := make(chan struct{})
	go func() { _, _, _ = coord.EnsureFresh(ctx); close(successorDone) }()
	// 确定性屏障:后继在 Wait 预算内必然完成配额裁决并返回(合并→预算
	// 边界;缺陷→自起扫描后)。返回是机制边界,不是时长运气。
	select {
	case <-successorDone:
	case <-time.After(budgets.Wait + 2*time.Second):
		t.Fatal("the successor EnsureFresh never settled its quota decision within its Wait budget")
	}
	// 后继裁决已落:此刻必须仍只有第一次尝试的那一个物理扫描、零行落账。
	if n := obs.callCount(); n != 1 {
		t.Fatalf("observer called %d time(s) while the first attempt's own commit is still in flight, want 1 — the successor started its own physical scan: quota released before commit", n)
	}
	if n := mem.count("boot-order", nil); n != 0 {
		t.Fatalf("%d scan row(s) landed while the first attempt's own commit is still in flight — quota released before commit", n)
	}

	// 放开落账:结果落定,第一次调用方返回,后继真正运行并落在后面。
	close(store.release)
	select {
	case <-attemptDone:
	case <-time.After(2 * time.Second):
		t.Fatal("the first EnsureFresh did not return after its commit landed")
	}
	// SweepPass 的合并腿立即返回(不等结果);轮到它赢下配额的那一轮才
	// 同时证明两件事:第一次尝试已完整落账并释放(先落账、后释放),
	// 后继扫描在那之后才开始、落在后面(与 boot-b 泵循环同一确定性形状)。
	pumpCtx, cancelPump := context.WithTimeout(ctx, 2*time.Second)
	defer cancelPump()
	for {
		summary, err := coord.SweepPass(pumpCtx)
		if err != nil {
			t.Fatalf("successor sweep: %v", err)
		}
		if summary != "in-flight merged" {
			break // 赢下配额:后继扫描已跑完并落了自己的 FAILED 行
		}
	}
	rows := mem.rows("boot-order")
	if len(rows) != 2 {
		t.Fatalf("scan rows = %d, want exactly the attempt then its successor", len(rows))
	}
	if rows[0].Coverage != DeviceCoverageComplete || rows[1].Coverage != DeviceCoverageFailed {
		t.Fatalf("scan rows = %v/%v, want sequence order == observation order (attempt COMPLETE, successor FAILED)",
			rows[0].Coverage, rows[1].Coverage)
	}
}

// TestEnsureFreshStaleAndZeroStates 钉住按需腿的两个诚实状态:本世代没有
// 任何扫描时不新鲜(fresh=false,无行可借),过 MaxAge 的 COMPLETE 也不
// 新鲜;扫描失败落账后按需腿拿到 FAILED 行而非错误。
func TestEnsureFreshStaleAndZeroStates(t *testing.T) {
	store := newMemScanStore()
	ctx := context.Background()
	obs := &fakeDeviceObserver{graph: blankGraph()}
	obs.err = errors.New("no topology")
	coord := NewDeviceScanCoordinator(store, obs, "boot-c", budgetsForTests(),
		func() time.Time { return testNow })

	row, fresh, err := coord.EnsureFresh(ctx)
	if err != nil {
		t.Fatalf("EnsureFresh with a failing observer must land the failure, not error: %v", err)
	}
	if fresh || row == nil || row.Coverage != DeviceCoverageFailed {
		t.Fatalf("row=%v fresh=%v, want the committed FAILED row, not fresh", row, fresh)
	}

	// 新鲜路径:换好观察者后重新扫描并命中 COMPLETE + 新鲜。
	obs.err = nil
	row, fresh, err = coord.EnsureFresh(ctx)
	if err != nil || !fresh || row.Coverage != DeviceCoverageComplete {
		t.Fatalf("row=%v fresh=%v err=%v, want a fresh COMPLETE row", row, fresh, err)
	}

	// 陈旧路径:采集时间早于 MaxAge(预算 1 分钟)。
	staleCoord := NewDeviceScanCoordinator(store, &fakeDeviceObserver{
		graph: func() *DeviceObservation {
			g := blankGraph()
			g.CollectedAt = testNow.Add(-10 * time.Minute)
			return g
		}(),
	}, "boot-d", budgetsForTests(), func() time.Time { return testNow })
	if _, err := staleCoord.SweepPass(ctx); err != nil {
		t.Fatalf("stale sweep: %v", err)
	}
	row, fresh, err = staleCoord.EnsureFresh(ctx)
	if err != nil || fresh || row == nil || row.Coverage != DeviceCoverageComplete {
		t.Fatalf("row=%v fresh=%v err=%v, want the COMPLETE row judged stale", row, fresh, err)
	}
}

// graphCollectedAt 造一张 COMPLETE 罐头图,采集时间钉在指定时刻
// (ForceRefresh 水位线测试用:裁决按采集时间,不是落账时间)。
func graphCollectedAt(at time.Time) *DeviceObservation {
	g := blankGraph()
	g.CollectedAt = at
	g.StartedAt = at.Add(-time.Second)
	return g
}

// concurrencyObserver 是「至多一个在飞扫描」不变量的确定性检测器:
// 在飞计数只增减于互斥锁下,max 记录历史峰值。调度由压力循环随机化
// (修前红复现窗口在 close(ready) 与赢者的尾部释放之间,没有可挂的
// 同步点);检测器本身是确定性的:任何时刻在飞观察数 > 1 即不变量
// 被击穿。
type concurrencyObserver struct {
	graph *DeviceObservation
	mu    sync.Mutex
	cur   int
	max   int
}

func (o *concurrencyObserver) ObserveDeviceGraph(ctx context.Context) (*DeviceObservation, error) {
	o.mu.Lock()
	o.cur++
	if o.cur > o.max {
		o.max = o.cur
	}
	o.mu.Unlock()
	g := *o.graph
	g.ScanID = newDeviceScanID()
	o.mu.Lock()
	o.cur--
	o.mu.Unlock()
	return &g, nil
}

func (o *concurrencyObserver) peak() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.max
}

// TestDeviceScanSingleFlightUnderContention 钉住赢者尾部的配额清写缺陷
// (2026-10-07 审查):begin() 赢下超时赛跑后,once.Do 内已释放配额并
// close(ready);goroutine 尾部又无条件把 running 清一次。被唤醒的等待者
// 重开扫描 B 之后,该尾部清写会击穿 B 的在飞标志,第三个调用方即得以
// 在 B 仍物理飞行时再起扫描 C——结构性配额「同一时刻至多一个在飞」
// 被破坏。图永远「未来采集」(负年龄 fail closed)保证每个等待者醒来
// 后必然再 begin(),循环制造该交错;峰值 > 1 即红。
func TestDeviceScanSingleFlightUnderContention(t *testing.T) {
	obs := &concurrencyObserver{graph: graphCollectedAt(testNow.Add(time.Hour))}
	budgets := DeviceObserverBudgets{
		Interval: time.Hour, MaxAge: time.Minute,
		Timeout: 5 * time.Second, Wait: 2 * time.Second,
	}
	coord := NewDeviceScanCoordinator(newMemScanStore(), obs, "boot-race", budgets,
		func() time.Time { return testNow })
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				_, _, _ = coord.EnsureFresh(ctx)
			}
		}()
	}
	wg.Wait()
	if p := obs.peak(); p > 1 {
		t.Fatalf("peak in-flight device scans = %d, want 1 (the structural single-flight quota was breached)", p)
	}
}

// TestForceRefreshRetiresPreWatermarkScans 钉住效应退休水位线(naslo-w10):
// ForceRefresh 宣告世界被改变之后——
//
//   - 效应前的 COMPLETE 即使 COMPLETE 且年龄合格也不再判新鲜,EnsureFresh
//     必须真的重观察(不借效应前的行放行破坏性动词);
//   - 水位线取自协调器时钟,返回给调用方作后续核验锚;
//   - 裁决按采集时间而非落账时间:效应进行中采集、效应后才落账的观察
//     (迟到的合并扫描)同样不判新鲜——配额内会再起一次扫描。
func TestForceRefreshRetiresPreWatermarkScans(t *testing.T) {
	ctx := context.Background()
	clockNow := testNow
	obs := &fakeDeviceObserver{graph: blankGraph()}
	coord := NewDeviceScanCoordinator(newMemScanStore(), obs, "boot-fr", budgetsForTests(),
		func() time.Time { return clockNow })

	// 基线:效应前观察 COMPLETE 且新鲜。
	row1, fresh, err := coord.EnsureFresh(ctx)
	if err != nil || !fresh || row1 == nil {
		t.Fatalf("row=%v fresh=%v err=%v, want a fresh pre-effect row", row1, fresh, err)
	}
	if n := obs.callCount(); n != 1 {
		t.Fatalf("observer calls = %d, want 1", n)
	}

	// 效应落盘:宣告退休,水位线是协调器时钟的当下读数。
	if wm := coord.ForceRefresh(); !wm.Equal(testNow) {
		t.Fatalf("watermark = %v, want the coordinator clock reading %v", wm, testNow)
	}

	// 重观察:年龄合格的效应前行不得再作答——必须真的再扫一次,且新
	// 观察采集于水位线之后,重新判新鲜。
	clockNow = testNow.Add(time.Second)
	obs.graph = graphCollectedAt(testNow.Add(time.Second))
	row2, fresh, err := coord.EnsureFresh(ctx)
	if err != nil {
		t.Fatalf("post-effect EnsureFresh: %v", err)
	}
	if n := obs.callCount(); n != 2 {
		t.Fatalf("observer calls = %d, want 2 (the pre-effect row must not answer after ForceRefresh)", n)
	}
	if !fresh || row2 == nil || row2.ScanID == row1.ScanID {
		t.Fatalf("row=%v fresh=%v, want a new fresh observation collected after the watermark", row2, fresh)
	}
	if !row2.CollectedAt.After(testNow) {
		t.Fatalf("collected at %v, want after the watermark %v", row2.CollectedAt, testNow)
	}

	// 采集时间裁决:效应进行中采集、效应后才落账的观察(CollectedAt 早于
	// 水位线)即使刚落账也不判新鲜——下一轮按需腿再起一次扫描。
	late := &fakeDeviceObserver{graph: graphCollectedAt(testNow.Add(-20 * time.Second))}
	lateCoord := NewDeviceScanCoordinator(newMemScanStore(), late, "boot-fr-late",
		budgetsForTests(), func() time.Time { return testNow })
	if _, fresh, err := lateCoord.EnsureFresh(ctx); err != nil || !fresh {
		t.Fatalf("baseline late-observation scan: fresh=%v err=%v, want fresh by age", fresh, err)
	}
	_ = lateCoord.ForceRefresh()
	// 迟到的合并扫描落账:观察内容不变(采集仍是效应前的 -20s)。
	if _, fresh, err := lateCoord.EnsureFresh(ctx); err != nil || fresh {
		t.Fatalf("late (pre-watermark collection) scan: fresh=%v err=%v, want retired by the watermark", fresh, err)
	}
	if n := late.callCount(); n != 2 {
		t.Fatalf("observer calls = %d, want 2 (the watermark forces a second attempt)", n)
	}
}
