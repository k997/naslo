package observe

// 通用观察缓存的实现面。节律与配额形状与两台既有单飞协调器同源
//(internal/domain/storage/devicesweep.go 与旧仓
// internal/domains/sharing/legacyobserve.go 的 NX-0146 纪律),但刻意
// 独立、互不 import——本包是公共设施,不依赖任何领域包:
//
//   - 同一在飞配额覆盖全部腿:按需读(过期读触发)、后台自调度刷新
//     (Run/RefreshPass)与并发读合并——不存在绕过配额的读通道;
//   - 一次尝试活过自己的 Timeout 预算即被逻辑放弃:等待者在预算边界
//     得到当前投影(过期读即 Unknown),物理读持有配额直到真正结束,
//     其迟到结果被丢弃——从不恢复新鲜度;
//   - 先落账、后释放:尝试的结果先写入条目,再释放在飞配额——后继
//     观察不可能在旧结果落账前开始并抢先落账;
//   - 读取不续期:新鲜度永远从实际采集时刻裁决;读操作不重置 TTL、
//     不推迟刷新(Peek 连触发都没有,Get 只走共享配额内的按需腿);
//   - 失败负缓存:按需腿观察到的 provider 失败在短窗口(Interval,与
//     后台腿周期节律对称的最小重试间隔)内直接作答,持续失败的
//     provider 不会被逐读逐打放大到请求率;后台腿节律不受此面影响,
//     成功落地即清除失败标记。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// Provider 是调用方注入的观察源:一次 Observe 采集一份完整观察。装配层
// 用适配器把具体观察者(如 platform/hw 的主机扫描器)接到本设施上;包
// 内不绑定任何具体领域类型。Observe 返回的 T 是这一次采集的事实;
// err != nil 表示观察通道本身失败——缓存如实上抛,绝不把它当成「没有
// 观察对象」或「观察为空」。
type Provider[T any] interface {
	Observe(ctx context.Context) (T, error)
}

// ProviderFunc 适配函数形状的观察源。
type ProviderFunc[T any] func(ctx context.Context) (T, error)

// Observe 实现 Provider。
func (f ProviderFunc[T]) Observe(ctx context.Context) (T, error) { return f(ctx) }

// Config 是缓存的节奏预算。数值是保守占位(legacyobserve/devicesweep
// 同款纪律:占位数值的现实校准是有意保留的后续调参事项,重校准是
// reviewed change,不是实现常量随手调)。
type Config struct {
	// TTL 是缓存条目的有效期:自实际采集时刻起算,越界即 Unknown。
	TTL time.Duration
	// Interval 是后台自调度刷新的周期。零值回落 TTL/2;显式给到
	// >= TTL 时同样钳制到 TTL/2——「周期 < TTL」是构造不变量(保证读
	// 时大多命中新鲜条目;周期压过或等于新鲜度窗口正是旧仓 D-19/D-22
	// 的根因)。
	Interval time.Duration
	// Timeout 是一次 Observe 的预算(取消上界)。越过预算的尝试被逻辑
	// 放弃:等待者得到 Unknown;物理读持有在飞配额直到真正结束,其迟
	// 到结果被丢弃。
	Timeout time.Duration
	// Wait 是按需读(过期读)对在飞观察结果的有界同步等待。越过预算
	// 即以 Unknown 作答,观察继续在它自己的 Timeout 下运行。
	Wait time.Duration
	// Tick 是自调度循环(Run)的等待 seam(测试注入确定性节律,并在
	// 注入处核对 Run 请求的周期);nil 时用 time.NewTicker。
	Tick func(d time.Duration) <-chan time.Time
}

// 预算缺省值。Interval 没有独立缺省常量:它永远从生效的 TTL 派生
// (TTL/2),「周期 < TTL」由钳制保证。
const (
	DefaultTTL     = 30 * time.Second
	DefaultTimeout = 10 * time.Second
	DefaultWait    = 2 * time.Second
)

// withDefaults 回落零值字段(部分配置不得因未填而解除一个界限),并把
// Interval 钳制到严格小于 TTL。
func (cfg Config) withDefaults() Config {
	if cfg.TTL <= 0 {
		cfg.TTL = DefaultTTL
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.Wait <= 0 {
		cfg.Wait = DefaultWait
	}
	if cfg.Interval <= 0 || cfg.Interval >= cfg.TTL {
		cfg.Interval = cfg.TTL / 2
	}
	return cfg
}

// Snapshot 是一次读取的三态投影。Known=false 时 Value 是零值、
// CollectedAt 是零时刻——旧条目绝不从这里外泄(不 stale-allow)。
type Snapshot[T any] struct {
	// Value 是观察到的值;仅 Known 时有意义。
	Value T
	// CollectedAt 是实际采集时刻(新鲜度锚点)。读取永不续期它;只有
	// 一次新的观察才产生新的锚点。
	CollectedAt time.Time
	// Known 报告投影是否为新鲜观察。false 是观察缺失/尚未完成/已过期
	// (Unknown,不是错误)——观察失败经 Get 的 error 通道如实上抛。
	Known bool
}

// attempt 是一次在飞观察尝试。done 关闭即尝试结果可知(成功落值、失败
// 上抛或超时逻辑放弃)——不是物理读结束的时刻;结果字段在 done 关闭前
// 写定,关闭后读取(happens-before 由 close 提供),所有等待者读到的
// 是同一个结果(或同一个错误)。
type attempt[T any] struct {
	done      chan struct{}
	value     T
	err       error
	at        time.Time
	abandoned bool
	once      sync.Once
	// waiters 是合并到本次尝试的等待者计数。消费方是包内白盒测试的
	// waitJoined 同步原语(cache_test.go:确定性 interleaving——等全部读
	// 并入同一在飞观察后再释放,消除调度竞态);生产面不读。
	waiters atomic.Int64
}

// Cache 是一台进程内观察缓存。boot 即空(不持久化):重启的控制面不带
// 任何旧观察,无迁移表。条目即使过期也仅在内部保留(诊断/下次重试);
// 对外投影永远只放行未过期观察。
type Cache[T any] struct {
	prov  Provider[T]
	cfg   Config
	clock func() time.Time

	mu      sync.Mutex
	have    bool        // 条目在场(即使已过期——仅内部保留)
	val     T           // 最近一次成功观察的值
	at      time.Time   // 该值的实际采集时刻
	failErr error       // 最近一次 provider 失败(负缓存;成功即清)
	failAt  time.Time   // 该失败的落账时刻
	running bool        // 一次尝试占用在飞配额
	current *attempt[T] // 该尝试;等待者合并到同一指针
}

// NewCache 构造缓存。prov 为 nil 是装配期程序错误——观察源缺失的缓存
// 没有存在意义,构造即 panic(fail fast,启动期拒绝,不等第一次读才
// 爆)。clock 为 nil 时回落 time.Now(注入 seam,测试用确定性时钟)。
func NewCache[T any](prov Provider[T], cfg Config, clock func() time.Time) *Cache[T] {
	if prov == nil {
		panic("observe: nil provider — the cache has no observation source to draw from")
	}
	if f, ok := any(prov).(ProviderFunc[T]); ok && f == nil {
		panic("observe: nil provider func — the cache has no observation source to draw from")
	}
	if clock == nil {
		clock = time.Now
	}
	return &Cache[T]{prov: prov, cfg: cfg.withDefaults(), clock: clock}
}

// TTL 暴露生效的条目有效期(构造钳制后的值),供上层闸门对齐语义。
func (c *Cache[T]) TTL() time.Duration { return c.cfg.TTL }

// Interval 暴露生效的自调度刷新周期(钳制后,严格小于 TTL)。
func (c *Cache[T]) Interval() time.Duration { return c.cfg.Interval }

// Get 是读时投影的按需腿:命中未过期直接返回缓存;失败负缓存窗口内
// 直接返回该次失败(见 freshOrBegin);过期或缺失时合并进(或启动)
// 一次观察,并至多等待 Wait 预算内的结果。三态:
//
//   - Known=true:新鲜观察(含实际采集时刻);
//   - Known=false、err=nil:Unknown——观察缺失、尚未完成(等待预算或
//     观察预算到期)或刚被逻辑放弃;不是错误;
//   - Known=false、err!=nil:观察失败,如实上抛——等待者与负缓存命中者
//     拿到同一个错误,且绝不回吐过期值(不 stale-allow)。
//
// 调用方的 ctx 只取消本次等待,不取消观察本身:尝试活在自己的 Timeout
// 预算下,晚到的结果照常落账。读取不续期——新鲜命中既不重置 TTL 也不
// 触发任何观察。
func (c *Cache[T]) Get(ctx context.Context) (Snapshot[T], error) {
	snap, a, fail := c.freshOrBegin()
	if fail != nil {
		return Snapshot[T]{}, fail
	}
	if a == nil {
		return snap, nil
	}
	a.waiters.Add(1)
	timer := time.NewTimer(c.cfg.Wait)
	defer timer.Stop()
	select {
	case <-a.done:
	case <-timer.C:
		// 等待预算到期:观察继续在它自己的 Timeout 下运行。本次读按
		// Unknown 作答——过期读不 stale-allow,旧条目绝不经此外泄。
		return Snapshot[T]{}, nil
	case <-ctx.Done():
		return Snapshot[T]{}, ctx.Err()
	}
	if a.abandoned {
		// 逻辑放弃:观察未完成——不是错误,也不是失败。
		return Snapshot[T]{}, nil
	}
	if a.err != nil {
		// 观察失败:同一个错误交给所有等待者。
		return Snapshot[T]{}, a.err
	}
	return Snapshot[T]{Value: a.value, CollectedAt: a.at, Known: true}, nil
}

// Peek 是只读投影:返回内部保留的最新条目与其新鲜裁决,绝不触发任何
// 观察、绝不续期(新鲜度从实际采集时刻重新裁决)。过期条目原样返回
// (Known=false 如实标记)——「无新鲜证据时保留上次显示及时间」的诊断
// 面;它绝不进入 Get 的按需投影。
func (c *Cache[T]) Peek() Snapshot[T] {
	c.mu.Lock()
	defer c.mu.Unlock()
	if snap, ok := c.freshLocked(); ok {
		return snap
	}
	// 过期或缺失:原样返回内部保留的条目(Known=false 如实标记)。
	// 从无条目时 val/at 是零值——观察缺失如实呈现。
	return Snapshot[T]{Value: c.val, CollectedAt: c.at}
}

// RefreshPass 是后台自调度刷新的一轮(维护入口):已有在飞尝试(按需
// 启动的,或上一轮仍持有配额的)时合并进去;否则启动一轮观察并等待其
// 结果(受 Timeout 预算约束,从不等一个挂死的物理读)。无论条目是否
// 新鲜都重新观察——后台腿的职责是把事实在新鲜度窗口关闭之前重赚。
// 返回值是本轮摘要(维护日志用);provider 失败作为错误返回,交运行方
// 记录留痕——条目不毒化,机制下个周期照常重试。
func (c *Cache[T]) RefreshPass(ctx context.Context) (string, error) {
	a, started := c.begin()
	if !started {
		return "in-flight merged", nil
	}
	a.waiters.Add(1)
	select {
	case <-a.done:
		switch {
		case a.abandoned:
			return "observe abandoned (timeout budget)", nil
		case a.err != nil:
			// 失败如实上抛;条目保持原样(失败不得看起来像新鲜更新)。
			return "", a.err
		default:
			return "observed at " + a.at.Format(time.RFC3339), nil
		}
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// Run 运行后台自调度刷新循环直到 ctx 结束:首轮立即执行(boot 预热——
// 缓存不持久化,启动时条目缺失),之后每 Interval 周期一轮(周期由构造
// 钳制保证严格小于 TTL)。本调用阻塞,由装配层在自己的 goroutine 里
// 启动。轮失败只记日志、不退避、不停摆——下个周期照常重试;节律中断
// 才是 D-19(故障可见性等一轮大周期)的根因。
func (c *Cache[T]) Run(ctx context.Context) {
	if c.cfg.Tick != nil {
		c.runLoop(ctx, c.cfg.Tick(c.cfg.Interval))
		return
	}
	tk := time.NewTicker(c.cfg.Interval)
	defer tk.Stop()
	c.runLoop(ctx, tk.C)
}

// runLoop 是 Run 的循环体;ticks 由调用分支供给(注入 seam 或真 ticker)。
func (c *Cache[T]) runLoop(ctx context.Context, ticks <-chan time.Time) {
	if _, err := c.RefreshPass(ctx); err != nil {
		log.Printf("observe: refresh pass: %v", err)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			if _, err := c.RefreshPass(ctx); err != nil {
				// 刷新失败记录留痕;节律不停摆(失败不毒化旧条目,机制
				// 下个周期重试)。
				log.Printf("observe: refresh pass: %v", err)
			}
		}
	}
}

// freshOrBegin 在同一把锁下裁决新鲜度、失败负缓存或获取(加入)在飞
// 配额——三步判定与配额获取原子,一个并发完成的观察不会在这些步骤之间
// 漏进一次冗余观察。返回 (新鲜投影, nil, nil)、(零投影, 要等待的尝试,
// nil) 或 (零投影, nil, 失败负缓存直接作答的错误)。
func (c *Cache[T]) freshOrBegin() (Snapshot[T], *attempt[T], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if snap, ok := c.freshLocked(); ok {
		return snap, nil, nil
	}
	if c.running {
		return Snapshot[T]{}, c.current, nil
	}
	if err := c.failWindowLocked(); err != nil {
		return Snapshot[T]{}, nil, err
	}
	a, _ := c.beginLocked()
	return Snapshot[T]{}, a, nil
}

// failWindowLocked 裁决失败负缓存:最近一次观察到的 provider 失败在
// cfg.Interval 内直接作答,不启动新物理观察(naslo-irze)。窗口取
// Interval——与后台腿周期节律对称的最小重试间隔:后台腿本就以该节律
// 重试失败的 provider,按需腿失败后的重试不得快过它;构造钳制保证
// Interval < TTL,失败证据因此永远活不过新鲜窗口。负年龄(时钟回拨)
// 与 freshLocked 同款 fail closed:回拨不能让失败证据重新生效,按需腿
// 重新观察。后台腿(RefreshPass/begin)不经此面——它的节律就是
// Interval,失败不停摆、下个周期照常重试。
func (c *Cache[T]) failWindowLocked() error {
	if c.failErr == nil {
		return nil
	}
	age := c.clock().Sub(c.failAt)
	if age < 0 || age > c.cfg.Interval {
		return nil
	}
	return c.failErr
}

// freshLocked 裁决条目新鲜度:实际采集时刻 + TTL 之内。负年龄(时钟
// 回拨)fail closed——回拨永远不能把旧条目重新变新鲜。调用方持锁。
func (c *Cache[T]) freshLocked() (Snapshot[T], bool) {
	if !c.have {
		return Snapshot[T]{}, false
	}
	age := c.clock().Sub(c.at)
	if age < 0 || age > c.cfg.TTL {
		return Snapshot[T]{}, false
	}
	return Snapshot[T]{Value: c.val, CollectedAt: c.at, Known: true}, true
}

// begin 获取在飞配额或加入在飞尝试(供 RefreshPass:后台腿无论条目是否
// 新鲜都重新观察)。
func (c *Cache[T]) begin() (*attempt[T], bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.beginLocked()
}

// beginLocked 在持锁下启动一次尝试。尝试刻意不携带调用方的 context:在
// Wait 处放弃的按需调用方不得取消观察,Timeout 预算才是它必须遵守的
// 取消。调用方持锁。
func (c *Cache[T]) beginLocked() (*attempt[T], bool) {
	if c.running {
		return c.current, false
	}
	c.running = true
	a := &attempt[T]{done: make(chan struct{})}
	c.current = a
	obsCtx, cancel := context.WithTimeout(context.Background(), c.cfg.Timeout)
	timer := time.AfterFunc(c.cfg.Timeout, func() {
		// 逻辑放弃:等待者在预算边界得到当前投影(过期读即 Unknown)。
		// 物理读持有配额直到真正结束,其迟到结果将被丢弃。
		a.once.Do(func() {
			a.abandoned = true
			cancel()
			close(a.done)
		})
	})
	go func() {
		v, err := c.prov.Observe(obsCtx)
		timer.Stop()
		resolved := false
		a.once.Do(func() {
			resolved = true
			if errors.Is(obsCtx.Err(), context.DeadlineExceeded) {
				// 读是因自己的 Timeout 预算到期而结束:结果是逻辑放弃
				// ——预算诱发的 ctx 错误不得化妆成 provider 失败上抛。
				a.abandoned = true
			} else {
				at := c.clock()
				if err == nil {
					// 先落账、后释放:结果先写入条目,配额稍后才释放。
					c.setEntry(v, at)
				}
				a.value, a.at = v, at
				if err != nil {
					// 失败同样先落账:错误与负缓存标记都在配额释放前写定
					// ——后继读要么合并在飞尝试,要么命中负缓存,不存在
					// 既无尝试又无失败记录的窗口。
					a.err = fmt.Errorf("observe: provider failed: %w", err)
					c.noteFailure(a.err, at)
				}
			}
			cancel()
			close(a.done)
		})
		if !resolved {
			// 超时路径已消费掉 once:本结果迟到,被丢弃——绝不回写,
			// 绝不恢复新鲜度。
			log.Printf("observe: late observation result dropped (attempt resolved at its timeout budget)")
		}
		cancel()
		c.release()
	}()
	return a, true
}

// release 释放在飞配额。放弃路径刻意晚于此调用之前保持配额:物理读未
// 结束前,后继尝试不得开始。
func (c *Cache[T]) release() {
	c.mu.Lock()
	c.running = false
	c.mu.Unlock()
}

// setEntry 落一次成功观察(自取 mu;调用方是尝试的胜者 goroutine)。
// 成功同时清除失败负缓存标记——新鲜事实在场,失败证据失效。
func (c *Cache[T]) setEntry(v T, at time.Time) {
	c.mu.Lock()
	c.val, c.at, c.have = v, at, true
	c.failErr, c.failAt = nil, time.Time{}
	c.mu.Unlock()
}

// noteFailure 落一次失败观察(自取 mu;调用方是尝试的胜者 goroutine,
// 先于 release 执行)。与 setEntry 对称,后写者胜。
func (c *Cache[T]) noteFailure(err error, at time.Time) {
	c.mu.Lock()
	c.failErr, c.failAt = err, at
	c.mu.Unlock()
}
