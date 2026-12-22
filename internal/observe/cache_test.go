package observe

// 三态语义、单飞合并与节律纪律的钉子。形状移植自旧仓
// internal/domains/sharing/legacyobserve_test.go(读取不续期/单飞/超时
// 放弃/迟到丢弃)与 internal/domains/storage/observation_cadence_test.go
// (D-19/D-22:自调度节律,步进时钟无 sleep)。
//
// 确定性:时间经 fakeClock 注入;唯一的墙钟等待是「等某件事真的发生」
// 的调度窗口(宽裕上限 + 轮询,沿旧仓 NX-0334/NX-0417 注记的形状),
// 断言本身不依赖时序。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubProvider 是确定性 provider:逐次调用按脚本(vals/errs)作答并计数;
// block 非 nil 时,第 blockFrom 次起(blockFrom=0 即全部)的调用阻塞到
// channel 关闭——prime 调用可经 blockFrom=1 放行,在飞窗口从指定调用开
// 始;ignoreCtx 模拟物理挂死——无视取消的读姿态(旧仓同款)。
type stubProvider struct {
	mu        sync.Mutex
	vals      []string
	errs      []error
	calls     int
	returns   int
	block     chan struct{}
	blockFrom int
	ignoreCtx bool
}

func (s *stubProvider) Observe(ctx context.Context) (string, error) {
	s.mu.Lock()
	i := s.calls
	s.calls++
	block := s.block != nil && i >= s.blockFrom
	ignore := s.ignoreCtx
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.returns++
		s.mu.Unlock()
	}()
	if block {
		if ignore {
			<-s.block
		} else {
			select {
			case <-s.block:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	}
	if i < len(s.errs) && s.errs[i] != nil {
		return "", s.errs[i]
	}
	if i < len(s.vals) {
		return s.vals[i], nil
	}
	if len(s.vals) > 0 {
		return s.vals[len(s.vals)-1], nil
	}
	return "", nil
}

func (s *stubProvider) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *stubProvider) returnCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.returns
}

// fakeClock 是可步进的测试时钟。
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// waitFor 轮询 cond 直到成立或预算耗尽——「等在飞观察真的启动/落定」
// 的调度窗口,不是语义界限;预算耗尽即失败(带归因)。
func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(msg)
		}
		time.Sleep(time.Millisecond)
	}
}

// waitJoined 等到当前在飞尝试合并了 n 个等待者(白盒):释放阻塞前所有
// 读都已并入同一次观察,消除「迟到读另起新观察」的调度竞态。
func waitJoined[T any](t *testing.T, c *Cache[T], n int64, msg string) {
	t.Helper()
	waitFor(t, func() bool {
		c.mu.Lock()
		a := c.current
		c.mu.Unlock()
		return a != nil && a.waiters.Load() >= n
	}, msg)
}

// waitReleased 等在飞配额真正释放(白盒,waitJoined 的孪生):Get/
// RefreshPass 在 close(done) 处就返回,而 attempt goroutine 的 release
// 在其后还有一个调度窗。满载翻红机制(naslo-b7sb):下一位调用者落进
// 「done 已关、配额未放」的窗口时,beginLocked 把本应新起观察的一轮
// 虚假合并进死尝试("in-flight merged")——21 轮节律测试因此数出 19 次
// provider 调用。屏障等的是真实发生的事件(配额释放),不是语义预算:
// 释放永不发生即按归因失败,零断言放宽。
func waitReleased[T any](t *testing.T, c *Cache[T]) {
	t.Helper()
	waitFor(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return !c.running
	}, "the in-flight attempt quota was never released")
}

// TestCacheFreshnessAnchoredAndNeverRenewed pins 读取不续期(旧仓
// TestLegacyFreshnessAnchoredAndNeverRenewed 的移植):新鲜度从实际采集
// 时刻裁决,读既不延长它也不触发重观察;过期条目的锚点原样保留;只有
// 一次新观察才产生新锚点。
func TestCacheFreshnessAnchoredAndNeverRenewed(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	src := &stubProvider{vals: []string{"v1"}}
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Minute, Interval: time.Hour, Timeout: time.Second, Wait: time.Second,
	}, clk.Now)

	snap, err := c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "v1" {
		t.Fatalf("first get = (%+v, %v)", snap, err)
	}
	waitReleased(t, c) // 窗口外的按需腿必须新起观察,不得合并进冷启动尝试的释放窗
	anchor := snap.CollectedAt
	// 窗口内的读:新鲜、锚点不动、不触发观察。
	for i := 0; i < 3; i++ {
		clk.Advance(10 * time.Second)
		snap, err := c.Get(context.Background())
		if err != nil || !snap.Known || snap.Value != "v1" {
			t.Fatalf("in-window read %d = (%+v, %v)", i, snap, err)
		}
		if !snap.CollectedAt.Equal(anchor) {
			t.Fatalf("read %d re-anchored the entry: %v -> %v (读取不得续期)", i, anchor, snap.CollectedAt)
		}
		if got := src.callCount(); got != 1 {
			t.Fatalf("in-window read %d triggered observe #%d (续期即重观察)", i, got)
		}
	}
	// 窗口外:Peek 如实读出过期(锚点原样),绝不触发任何观察——读不
	// 启动任何东西。
	clk.Advance(61 * time.Second)
	stale := c.Peek()
	if stale.Known {
		t.Fatal("a past-window entry read fresh via Peek (续期)")
	}
	if stale.Value != "v1" || !stale.CollectedAt.Equal(anchor) {
		t.Fatalf("stale Peek = %+v, want the retained entry with its anchor intact", stale)
	}
	if got := src.callCount(); got != 1 {
		t.Fatalf("a stale Peek triggered observe #%d (读取不得续期)", got)
	}
	// 按需腿在窗口外启动一次新观察——答案是带新锚点的新采集,不是被
	// 续期的旧条目。
	snap, err = c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "v1" {
		t.Fatalf("post-stale get = (%+v, %v)", snap, err)
	}
	if got := src.callCount(); got != 2 {
		t.Fatalf("post-stale get did not start a new observe: calls=%d", got)
	}
	if !snap.CollectedAt.After(anchor) {
		t.Fatalf("new anchor %v not after %v", snap.CollectedAt, anchor)
	}
}

// TestCacheExpiredReadIsUnknownNeverStaleAllow pins the acceptance
// negative: 过期读作 Unknown,不 stale-allow——provider 失败时错误如实
// 上抛、provider 挂起时按 Unknown 作答,两种负例都绝不回吐过期值。
func TestCacheExpiredReadIsUnknownNeverStaleAllow(t *testing.T) {
	clk := &fakeClock{now: time.Now()}

	// 腿 A:provider 失败——错误上抛,值面零值,旧值不外泄。
	src := &stubProvider{vals: []string{"v1"}}
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Minute, Interval: time.Hour, Timeout: time.Second, Wait: time.Second,
	}, clk.Now)
	if _, err := c.Get(context.Background()); err != nil {
		t.Fatalf("prime: %v", err)
	}
	waitReleased(t, c) // 过期读必须新起观察(boom 腿),不得合并进 prime 尝试的释放窗
	clk.Advance(61 * time.Second)
	src.errs = []error{nil, errors.New("scan failed: boom")}
	snap, err := c.Get(context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expired read swallowed the provider failure: (%+v, %v)", snap, err)
	}
	if snap.Known || snap.Value != "" || !snap.CollectedAt.IsZero() {
		t.Fatalf("expired read leaked a value through the error path: %+v (stale-allow)", snap)
	}
	// 旧条目仅内部保留(诊断面);按需面拿不到。
	retained := c.Peek()
	if retained.Known || retained.Value != "v1" {
		t.Fatalf("internal retention broken after failure: %+v", retained)
	}

	// 腿 B:provider 挂起越过 Wait 预算——过期读以 Unknown 作答(不是
	// 错误),观察继续在它自己的 Timeout 下运行。blockFrom=1:prime 调
	// 用放行落账,第二次调用(过期触发的观察)才阻塞。
	src2 := &stubProvider{vals: []string{"v1"}, block: make(chan struct{}), blockFrom: 1}
	c2 := NewCache(ProviderFunc[string](src2.Observe), Config{
		TTL: time.Minute, Interval: time.Hour, Timeout: 30 * time.Second, Wait: 20 * time.Millisecond,
	}, clk.Now)
	if _, err := c2.Get(context.Background()); err != nil {
		t.Fatalf("prime 2: %v", err)
	}
	clk.Advance(61 * time.Second)
	src2.vals = []string{"v1", "v2"} // 在飞观察将回答 v2
	done := make(chan struct{})
	var gsnap Snapshot[string]
	var gerr error
	go func() {
		defer close(done)
		gsnap, gerr = c2.Get(context.Background())
	}()
	<-done // Wait=20ms 预算边界自然放行(观察仍阻塞在飞)
	if gerr != nil {
		t.Fatalf("wait-budget expiry answered with an error: %v", gerr)
	}
	if gsnap.Known || gsnap.Value != "" || !gsnap.CollectedAt.IsZero() {
		t.Fatalf("wait-budget expiry leaked %q (绝不回吐过期值)", gsnap.Value)
	}
	// 物理读放行后条目以新观察落地(先落账),下一次读受益。
	close(src2.block)
	waitFor(t, func() bool { return c2.Peek().Known }, "the released observe never landed")
	snap2, err := c2.Get(context.Background())
	if err != nil || !snap2.Known || snap2.Value != "v2" {
		t.Fatalf("post-release get = (%+v, %v)", snap2, err)
	}
}

// TestCacheSingleFlightMergesConcurrentReads pins the single-flight merge
// (旧仓 TestLegacyCoordinatorSingleFlightSharesTheBudget 的移植):并发
// 过期读(以及后台腿)合并为一次底层 Observe;所有等待者拿到同一结果
// (或同一个错误)。
func TestCacheSingleFlightMergesConcurrentReads(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	src := &stubProvider{vals: []string{"shared"}, block: make(chan struct{})}
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Minute, Interval: time.Hour, Timeout: 30 * time.Second, Wait: 30 * time.Second,
	}, clk.Now)

	const callers = 6

	// 第一腿:冷启动(观察缺失同样是合并场景)。首个读启动在飞尝试,
	// 其余读与后台腿全部合并;provider 阻塞保证配额被持有的窗口内没人
	// 能另起观察。
	out := make([]Snapshot[string], callers)
	errs1 := make([]error, callers)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		out[0], errs1[0] = c.Get(context.Background())
	}()
	waitFor(t, func() bool { return src.callCount() == 1 }, "no observe started")
	for i := 1; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out[i], errs1[i] = c.Get(context.Background())
		}(i)
	}
	passSummary := make(chan string, 1)
	passDone := make(chan error, 1)
	go func() {
		s, err := c.RefreshPass(context.Background())
		passSummary <- s
		passDone <- err
	}()
	select {
	case s := <-passSummary:
		if !strings.Contains(s, "merged") {
			t.Fatalf("the background pass started a second observe: %q", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the refresh pass did not merge while the attempt was in flight")
	}
	waitJoined(t, c, callers, "the concurrent readers did not all join the in-flight attempt")
	close(src.block)
	wg.Wait()
	waitReleased(t, c) // 第二腿的过期读必须新起失败观察,不得合并进第一腿尝试的释放窗
	if err := <-passDone; err != nil {
		t.Fatalf("refresh pass errored: %v", err)
	}
	for i := range out {
		if errs1[i] != nil || !out[i].Known || out[i].Value != "shared" {
			t.Fatalf("caller %d = (%+v, %v), want the one shared result", i, out[i], errs1[i])
		}
	}
	if got := src.callCount(); got != 1 {
		t.Fatalf("provider invoked %d times, want exactly one shared observe", got)
	}

	// 第二腿:错误同样合并——并发过期读拿到同一个错误实例(Known=false,
	// 值面零值)。换新阻塞通道:第一次调用的通道已在第一腿放行。
	clk.Advance(2 * time.Minute) // 条目过期
	boom := errors.New("scan gone")
	src.block = make(chan struct{})
	src.blockFrom = 1 // 第二次调用(过期触发的观察)阻塞并失败
	src.errs = []error{nil, boom}
	out2 := make([]Snapshot[string], callers)
	errs2 := make([]error, callers)
	var wg2 sync.WaitGroup
	wg2.Add(1)
	go func() {
		defer wg2.Done()
		out2[0], errs2[0] = c.Get(context.Background())
	}()
	waitFor(t, func() bool { return src.callCount() == 2 }, "the failing observe did not start")
	for i := 1; i < callers; i++ {
		wg2.Add(1)
		go func(i int) {
			defer wg2.Done()
			out2[i], errs2[i] = c.Get(context.Background())
		}(i)
	}
	waitJoined(t, c, callers, "the concurrent readers did not all join the failing attempt")
	close(src.block)
	wg2.Wait()
	for i := range out2 {
		if out2[i].Known || out2[i].Value != "" {
			t.Fatalf("error-merge caller %d leaked a value: %+v", i, out2[i])
		}
		if errs2[i] == nil || !errors.Is(errs2[i], boom) {
			t.Fatalf("error-merge caller %d got %v, want the wrapped boom", i, errs2[i])
		}
		if i > 0 && errs2[i] != errs2[0] {
			t.Fatalf("caller %d received a different error instance — waiters must fold one outcome", i)
		}
	}
	if got := src.callCount(); got != 2 {
		t.Fatalf("provider invoked %d times across the error merge, want 2 total", got)
	}
}

// TestCacheAttemptTimeoutAnswersUnknownAndDropsLate pins the abandonment
// discipline (旧仓 TestLegacyCoordinatorDeadlineRecordsAbandonment 与
// TestLegacyCoordinatorHungReadHoldsSlotAndDropsLate 的移植):读因自己
// 的预算到期而结束 → 逻辑放弃,答案是 Unknown(预算诱发的 ctx 错误不得
// 化妆成 provider 失败);物理读无视取消挂死 → 配额保持到真正结束,迟到
// 结果被丢弃,绝不恢复新鲜度。
func TestCacheAttemptTimeoutAnswersUnknownAndDropsLate(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	src := &stubProvider{vals: []string{"late-value"}, block: make(chan struct{})}

	// 腿 A:provider 遵守取消。
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Hour, Interval: time.Hour, Timeout: 20 * time.Millisecond, Wait: 5 * time.Second,
	}, clk.Now)
	snap, err := c.Get(context.Background())
	if err != nil {
		t.Fatalf("abandoned attempt answered with an error: %v (不得化妆成通道失败)", err)
	}
	if snap.Known || snap.Value != "" {
		t.Fatalf("abandoned attempt leaked a value: %+v", snap)
	}
	if got := src.callCount(); got != 1 {
		t.Fatalf("provider invoked %d times", got)
	}

	// 腿 B:provider 物理挂死(无视取消)。
	src.ignoreCtx = true
	c2 := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Hour, Interval: time.Hour, Timeout: 20 * time.Millisecond, Wait: 5 * time.Second,
	}, clk.Now)
	if snap, err := c2.Get(context.Background()); err != nil || snap.Known || snap.Value != "" {
		t.Fatalf("abandoned hung attempt = (%+v, %v)", snap, err)
	}
	// 物理读仍挂死:配额被持有——新的尝试合并不再起观察(白盒)。
	if _, started := c2.begin(); started {
		t.Fatal("the abandoned attempt's slot was freed before its read ended")
	}
	if got := src.callCount(); got != 2 {
		t.Fatalf("source invoked %d times while the read was hung", got)
	}
	// 迟到的物理结果被丢弃——绝不恢复新鲜度,条目从未落账。
	close(src.block)
	waitFor(t, func() bool { return src.returnCount() >= 2 }, "the hung read never ended")
	if p := c2.Peek(); p.Known || p.Value != "" {
		t.Fatalf("late result restored validity: %+v", p)
	}
	if got := src.callCount(); got != 2 {
		t.Fatalf("late path re-invoked the provider: %d", got)
	}
}

// TestCacheRefreshFailureDoesNotPoisonEntry pins 刷新失败不毒化旧条目:
// 失败只上抛,值与锚点原样(失败不得看起来像新鲜更新);过期后的下一次
// 重试成功即换上新事实。
func TestCacheRefreshFailureDoesNotPoisonEntry(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	src := &stubProvider{vals: []string{"v1"}}
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Minute, Interval: time.Hour, Timeout: time.Second, Wait: time.Second,
	}, clk.Now)
	if _, err := c.Get(context.Background()); err != nil {
		t.Fatalf("prime: %v", err)
	}
	waitReleased(t, c) // 后台失败腿必须新起观察,不得合并进 prime 尝试的释放窗
	anchor := c.Peek().CollectedAt

	// TTL 内的后台刷新失败:错误如实上抛给维护运行方;条目原样。
	src.errs = []error{nil, errors.New("refresh boom")}
	clk.Advance(10 * time.Second)
	if _, err := c.RefreshPass(context.Background()); err == nil || !strings.Contains(err.Error(), "refresh boom") {
		t.Fatalf("refresh pass did not raise the failure: %v", err)
	}
	waitReleased(t, c) // 过期后的重试腿必须新起观察,不得合并进失败尝试的释放窗
	if p := c.Peek(); !p.Known || p.Value != "v1" || !p.CollectedAt.Equal(anchor) {
		t.Fatalf("failed refresh poisoned the entry: %+v (want value v1, anchor intact)", p)
	}
	snap, err := c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "v1" || !snap.CollectedAt.Equal(anchor) {
		t.Fatalf("read after failed refresh = (%+v, %v)", snap, err)
	}
	if got := src.callCount(); got != 2 {
		t.Fatalf("read after failed refresh re-observed: %d", got)
	}

	// 过期后的下一次刷新重试:成功即换上新事实(新值、新锚点);随后的
	// 读命中条目,不再触发观察。
	clk.Advance(61 * time.Second)
	src.vals = []string{"v1", "v1", "v2"}
	if _, err := c.RefreshPass(context.Background()); err != nil {
		t.Fatalf("retry refresh: %v", err)
	}
	snap, err = c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "v2" || !snap.CollectedAt.After(anchor) {
		t.Fatalf("post-retry get = (%+v, %v)", snap, err)
	}
	if got := src.callCount(); got != 3 {
		t.Fatalf("post-retry read re-observed: %d", got)
	}
}

// TestCacheRefreshCadenceKeepsFactsFresh 是 D-19/D-22 的移植钉子(旧仓
// observation_cadence_test.go 的步进时钟形状):周期 < TTL 的自调度节律
// 让事实在新鲜度窗口关闭之前重赚——任何时刻的读都命中新鲜条目,读侧
// 永远找不到一笔过期事实去钉 Unknown(D-22 的有值↔Unknown 摆动);
// 现实变化在一个周期内收敛,驱动是自调度出的一轮,不是任何读(D-19
// 的可见性缺口)。节律停下时,过期如实浮出——读侧 fail-closed 不变。
func TestCacheRefreshCadenceKeepsFactsFresh(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	src := &stubProvider{vals: []string{"v1"}}
	// 2s 周期 / 10s TTL:旧仓 STORAGE_OBSERVER_INTERVAL_MS <
	// OBSERVER_MAX_AGE_MS 的生产关系。
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: 10 * time.Second, Interval: 2 * time.Second, Timeout: time.Second, Wait: time.Second,
	}, clk.Now)

	// 第 1 轮:落第一笔事实。
	if _, err := c.RefreshPass(context.Background()); err != nil {
		t.Fatalf("round 1: %v", err)
	}
	waitReleased(t, c) // 节律轮必须每轮新起观察,不得合并进上一轮的释放窗
	if snap, err := c.Get(context.Background()); err != nil || !snap.Known || snap.Value != "v1" {
		t.Fatalf("round 1 read = (%+v, %v)", snap, err)
	}

	// 节律运转:20 轮 = 40s ≫ 10s TTL,含多次窗口交叠。每一轮都把事实
	// 重赚在窗口关闭之前——若节律不刷新(或周期被配到 >= TTL),跨过
	// 10s 后的读必然撞到 Unknown 而失败。
	for i := 0; i < 20; i++ {
		clk.Advance(2 * time.Second)
		if _, err := c.RefreshPass(context.Background()); err != nil {
			t.Fatalf("cadence round %d: %v", i, err)
		}
		// 轮间屏障:上一轮的 attempt goroutine 在 close(done) 之后还有
		// release 未跑;不等到配额真正释放,下一轮 RefreshPass 会在满载下
		// 落进「done 已关、配额未放」的窗口被虚假合并,该轮零 provider
		// 调用(满载实证:21 轮只数出 19 次,naslo-b7sb)。
		waitReleased(t, c)
		if snap, err := c.Get(context.Background()); err != nil || !snap.Known {
			t.Fatalf("cadence round %d read = (%+v, %v) — a fact lapsed between rounds (D-22)", i, snap, err)
		}
	}
	if got := src.callCount(); got != 21 {
		t.Fatalf("cadence invoked the provider %d times, want one per round (21)", got)
	}

	// D-19:现实变化在一个周期内收敛——不需要任何读来触发观察。
	src.vals = []string{"changed"}
	callsBefore := src.callCount()
	clk.Advance(2 * time.Second)
	if _, err := c.RefreshPass(context.Background()); err != nil {
		t.Fatalf("reality-change round: %v", err)
	}
	waitReleased(t, c) // 节律停下后的按需腿必须新起观察,不得合并进本轮的释放窗
	snap, err := c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "changed" {
		t.Fatalf("reality change did not converge within one interval: (%+v, %v)", snap, err)
	}
	if got := src.callCount(); got != callsBefore+1 {
		t.Fatalf("convergence needed a read-triggered observe: %d -> %d", callsBefore, got)
	}

	// 节律停下时:过期如实浮出(读侧 fail-closed),按需腿重新观察。
	clk.Advance(11 * time.Second) // > TTL
	if p := c.Peek(); p.Known {
		t.Fatal("a lapsed fact still read fresh — the read-side rule must stay fail-closed")
	}
	callsBefore = src.callCount()
	snap, err = c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "changed" {
		t.Fatalf("post-lapse get = (%+v, %v)", snap, err)
	}
	if got := src.callCount(); got != callsBefore+1 {
		t.Fatalf("post-lapse get did not re-observe: %d -> %d", callsBefore, got)
	}
}

// TestCacheRunLoopSelfSchedules pins Run 的自调度循环:首轮立即执行
// (boot 预热),每 tick 一轮并核对请求的周期;失败不停摆(下个周期
// 照常重试并恢复);ctx 取消即退出。
func TestCacheRunLoopSelfSchedules(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	src := &stubProvider{vals: []string{"v1"}}
	ticks := make(chan time.Time, 8)
	const iv = 2 * time.Second
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: 10 * time.Second, Interval: iv, Timeout: time.Second, Wait: time.Second,
		Tick: func(d time.Duration) <-chan time.Time {
			if d != iv {
				t.Errorf("run requested a %s tick, want the configured %s", d, iv)
			}
			return ticks
		},
	}, clk.Now)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx)
	}()

	// 首轮立即执行并落账(boot 预热——缓存不持久化,启动时条目缺失)。
	waitFor(t, func() bool { return c.Peek().Known }, "the boot round did not land")
	waitReleased(t, c) // 下一 tick 必须新起观察,不得合并进 boot 轮的释放窗

	// 每 tick 一轮:周期推进与 tick 同步,锚点推进即本轮已落账。锚点在
	// 发 tick 前取样(naslo-6tbiy):停摆时钟下每轮 CollectedAt 都是同一
	// 瞬时,若轮落在锚取样之前,After(anchor1) 永假——发 tick 前取样使
	// 「锚早于任何可能的落账」成为确定事实。
	anchor1 := c.Peek().CollectedAt
	clk.Advance(iv)
	ticks <- clk.Now()
	waitFor(t, func() bool { return c.Peek().CollectedAt.After(anchor1) }, "tick 1 did not schedule a round")
	waitReleased(t, c) // 下一 tick 必须新起观察,不得合并进 tick 1 轮的释放窗

	// 失败不停摆:第 3 轮失败,条目原样(值、锚点都不被失败触碰)。
	src.errs = []error{nil, nil, errors.New("tick boom")}
	clk.Advance(iv)
	ticks <- clk.Now()
	anchor2 := c.Peek().CollectedAt
	waitFor(t, func() bool { return src.returnCount() == 3 }, "the failing round did not run")
	waitReleased(t, c) // 恢复 tick 必须新起观察,不得合并进失败轮尝试的释放窗
	if p := c.Peek(); !p.Known || p.Value != "v1" || !p.CollectedAt.Equal(anchor2) {
		t.Fatalf("failed round poisoned the entry: %+v (want v1, anchor intact)", p)
	}

	// 下个周期照常重试并恢复。
	src.errs = nil
	src.vals = []string{"v2"}
	clk.Advance(iv)
	ticks <- clk.Now()
	waitFor(t, func() bool { p := c.Peek(); return p.Known && p.Value == "v2" }, "the recovery round did not land")
	if snap, err := c.Get(context.Background()); err != nil || !snap.Known || snap.Value != "v2" {
		t.Fatalf("post-recovery get = (%+v, %v)", snap, err)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("run did not stop on context cancellation")
	}
}

// TestCacheFailingProviderCooldownBoundedObservations pins naslo-irze: a
// persistently failing provider is not re-observed per read — the on-demand
// leg's failure entry is a short negative cache (the retry floor symmetric
// with the background cadence), so N sequential gets within the window cost
// exactly one physical observe and every blocked get receives the same
// failure. Cooldown expiry, clock rollback (negative age must not keep
// serving the failure — fail-closed like freshLocked) and the background
// leg's untouched cadence are pinned as the boundary semantics.
func TestCacheFailingProviderCooldownBoundedObservations(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	boom := errors.New("scan down")
	src := &stubProvider{errs: []error{boom, boom, boom, boom, boom, boom}}
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Minute, Interval: 5 * time.Second, Timeout: time.Second, Wait: time.Second,
	}, clk.Now)

	// 6 sequential failing gets inside the 5s cooldown window: one physical
	// observe answers all of them (before the fix: 6 observes — the failure
	// amplified to request rate), and every blocked get gets the same error
	// instance the attempt's waiters received.
	errs6 := make([]error, 6)
	for i := range errs6 {
		_, err := c.Get(context.Background())
		if err == nil || !errors.Is(err, boom) {
			t.Fatalf("cooldown get %d = %v, want the provider failure verbatim", i, err)
		}
		errs6[i] = err
		waitReleased(t, c)       // 后继 get 走负缓存作答,不得撞上前一尝试的释放窗被虚假合并
		clk.Advance(time.Second) // t = 0..5s, all inside the window
	}
	if got := src.callCount(); got != 1 {
		t.Fatalf("provider invoked %d times for 6 failing gets inside the cooldown window, want 1 (failure amplified to request rate)", got)
	}
	for i := 1; i < len(errs6); i++ {
		if errs6[i] != errs6[0] {
			t.Fatalf("cooldown get %d returned a different error instance (%v vs %v) — the negative cache must answer one outcome", i, errs6[i], errs6[0])
		}
	}

	// Cooldown expiry: the retry floor lifts, the next get re-observes (and
	// records a fresh failure). The new failure's error is its own instance.
	clk.Advance(time.Second) // age 6s > 5s
	_, err := c.Get(context.Background())
	if err == nil || !errors.Is(err, boom) || err == errs6[0] {
		t.Fatalf("post-cooldown get = %v, want a fresh failing observe (new outcome instance)", err)
	}
	if got := src.callCount(); got != 2 {
		t.Fatalf("post-cooldown get did not re-observe: calls=%d, want 2", got)
	}
	waitReleased(t, c) // 回拨腿必须新起观察,不得合并进本尝试的释放窗

	// Clock rollback must not keep serving the failure (fail-closed: negative
	// age makes the failure evidence unusable, the on-demand leg re-observes).
	clk.Advance(-time.Hour)
	if _, err := c.Get(context.Background()); err == nil || !errors.Is(err, boom) {
		t.Fatalf("post-rollback get = %v, want a fresh observe (rollback must not resurrect the cached failure)", err)
	}
	if got := src.callCount(); got != 3 {
		t.Fatalf("post-rollback get did not re-observe: calls=%d, want 3", got)
	}
	waitReleased(t, c) // 后台腿第一轮必须新起观察,不得合并进回拨尝试的释放窗

	// The background leg keeps its own cadence — RefreshPass is not gated by
	// the on-demand negative cache (节律不停摆).
	for i := 0; i < 2; i++ {
		clk.Advance(10 * time.Second)
		if _, err := c.RefreshPass(context.Background()); err == nil || !errors.Is(err, boom) {
			t.Fatalf("background pass %d = %v, want its own failing observe", i, err)
		}
		waitReleased(t, c) // 第二轮后台腿必须新起观察,不得合并进第一轮的释放窗
	}
	if got := src.callCount(); got != 5 {
		t.Fatalf("background passes were gated by the on-demand cooldown: calls=%d, want 5", got)
	}

	// Recovery: once a observe succeeds, the failure marker is gone and reads
	// serve the fresh fact (cooldown can never outlive freshness:
	// Interval < TTL by construction).
	src.errs = nil
	src.vals = []string{"ok"}
	clk.Advance(10 * time.Second)
	snap, err := c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "ok" {
		t.Fatalf("recovery get = (%+v, %v), want the fresh observation", snap, err)
	}
	waitReleased(t, c)            // 过期后的重读必须新起观察,不得合并进恢复尝试的释放窗
	clk.Advance(61 * time.Second) // entry stale, cooldown long expired
	snap, err = c.Get(context.Background())
	if err != nil || !snap.Known || snap.Value != "ok" {
		t.Fatalf("post-stale get = (%+v, %v), want a fresh observe — a stale failure must never resurface", snap, err)
	}
	if got := src.callCount(); got != 7 {
		t.Fatalf("recovery re-observed unexpectedly: calls=%d, want 7", got)
	}
}

// TestCacheClockRollbackFailsClosed pins the negative-age refusal: 时钟
// 回拨不能把旧条目重新变新鲜;回拨后的读按需腿重新观察(新锚点)。
func TestCacheClockRollbackFailsClosed(t *testing.T) {
	clk := &fakeClock{now: time.Now()}
	src := &stubProvider{vals: []string{"v1"}}
	c := NewCache(ProviderFunc[string](src.Observe), Config{
		TTL: time.Minute, Interval: time.Hour, Timeout: time.Second, Wait: time.Second,
	}, clk.Now)
	if _, err := c.Get(context.Background()); err != nil {
		t.Fatalf("prime: %v", err)
	}
	waitReleased(t, c) // 回拨后的按需腿必须新起观察,不得合并进 prime 尝试的释放窗
	anchor := c.Peek().CollectedAt

	clk.Advance(-time.Minute) // 回拨到锚点之前:负年龄
	if p := c.Peek(); p.Known {
		t.Fatal("a negative age read fresh (clock rollback re-freshened the entry)")
	}
	if p := c.Peek(); !p.CollectedAt.Equal(anchor) || p.Value != "v1" {
		t.Fatalf("rollback mutated the retained entry: %+v", p)
	}
	snap, err := c.Get(context.Background())
	if err != nil || !snap.Known {
		t.Fatalf("post-rollback get = (%+v, %v)", snap, err)
	}
	if snap.CollectedAt.Equal(anchor) {
		t.Fatal("the re-observe did not produce a new anchor")
	}
}

// TestConfigClampsIntervalBelowTTL pins the construction invariant: 周期
// < TTL。零值回落 TTL/2,显式给大一样钳制——部分/错误配置不得解除该
// 界限(旧仓 D-19/D-22 的根因正是观察周期压过新鲜度窗口的反面)。
func TestConfigClampsIntervalBelowTTL(t *testing.T) {
	cfg := Config{}.withDefaults()
	if cfg.TTL != DefaultTTL || cfg.Timeout != DefaultTimeout || cfg.Wait != DefaultWait {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.Interval != DefaultTTL/2 {
		t.Fatalf("default interval = %s, want TTL/2", cfg.Interval)
	}
	if cfg = (Config{TTL: 10 * time.Second}).withDefaults(); cfg.Interval != 5*time.Second {
		t.Fatalf("partial config interval = %s, want 5s (derived from the given TTL)", cfg.Interval)
	}
	if cfg = (Config{TTL: 10 * time.Second, Interval: 10 * time.Second}).withDefaults(); cfg.Interval != 5*time.Second {
		t.Fatalf("interval == TTL survived: %s, want the TTL/2 clamp", cfg.Interval)
	}
	if cfg = (Config{TTL: 10 * time.Second, Interval: time.Hour}).withDefaults(); cfg.Interval != 5*time.Second {
		t.Fatalf("oversized interval survived: %s, want the TTL/2 clamp", cfg.Interval)
	}
	if cfg = (Config{TTL: 10 * time.Second, Interval: 2 * time.Second}).withDefaults(); cfg.Interval != 2*time.Second {
		t.Fatalf("a legitimate sub-TTL interval was rewritten: %s", cfg.Interval)
	}
}

// TestNewCacheRefusesNilProvider pins the fail-fast assembly contract:
// 观察源缺失的缓存没有存在意义——构造即拒绝,不等第一次读才爆。
func TestNewCacheRefusesNilProvider(t *testing.T) {
	mustPanic := func(name string, build func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s: construction did not panic", name)
			}
		}()
		build()
	}
	mustPanic("nil interface provider", func() {
		NewCache[string](nil, Config{}, nil)
	})
	mustPanic("nil provider func", func() {
		var f ProviderFunc[string]
		NewCache[string](f, Config{}, nil)
	})
}
