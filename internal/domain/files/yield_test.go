package files

// yield_test.go — 批间让出写连接的防饿死红绿对(naslo-d9x.5 验收项 2,
// 红绿对风格同旧仓写路径让出钉;naslo-zctp 重铸为结构性准入)。
//
// 模型:writeGate 钉住"单写路径"——每个写事务在路径上持有 gateTxHold
// 时长;引擎(批操作)是热角色,永远准入;探针(控制面独立 Mutate)是
// 冷角色,只有写面正处于引擎**宣布的**让出窗口内才被放行,超过
// gateBudget 仍未放行则得到 typed SERVER_BUSY(绝不无限期饿死)。
//
// 准入只认"宣布的让出":service 在批界让 YieldWindow 前经 Hooks.AtYield
// 宣布(naslo-zctp seam),引擎下一次拿回写路径即关闭窗口。不认墙钟空闲
// 推断。教训(票 naslo-zctp,负载下约 3/8 红):旧版按"写面连续空闲 ≥
// 60ms"判准入,而引擎在两次写事务之间本就有事务外的文件 I/O 段
// (persistence 纪律:昂贵 I/O 不进写事务),宿主调度/fsync 延迟可把该段
// 拉过阈值,在没有任何让出窗口的情况下伪造准入(sync 域 nx0537 同款
// gate 的注释独立收敛到同一机制:同一 goroutine 相邻语句间 >60ms 停顿)。
//
// 语义澄清:产品对 YieldWindow=0 的承诺不是"把控制面写完全挡住"——
// 事务间 I/O 段里写面本就空闲,真实系统里控制面写可在其中落地。产品的
// 保证是批界的让出窗口。红钉钉住本模型下的事实:没有宣布的窗口,冷写者
// 没有任何被服务的保证(每个探针都死在预算上);绿钉钉住:每个批界都
// 宣布窗口并释放一个排在批后面的控制面写,它确定性地被准入并完成。
// TestBatchYieldStarvationHoldsThroughEngineStall 把归档 flaky 的机制
// (事务间 I/O 段被停顿拉长)收进测试控制,钉住"停顿不能伪造准入"。
// Stats() 计数钉住批边界数量(可观测性)。

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

const (
	gateTxHold = 15 * time.Millisecond  // simulated write-transaction duration on the path
	gateBudget = 250 * time.Millisecond // per-probe patience before typed SERVER_BUSY
	gatePoll   = 5 * time.Millisecond   // probe poll cadence
)

type gateRole int

const (
	roleHot   gateRole = iota // the batch engine: always admitted
	roleProbe                 // the control-plane writer: admitted only inside an announced yield
)

type gateRoleKey struct{}

func withRole(ctx context.Context, role gateRole) context.Context {
	return context.WithValue(ctx, gateRoleKey{}, role)
}

func roleFrom(ctx context.Context) gateRole {
	if r, ok := ctx.Value(gateRoleKey{}).(gateRole); ok {
		return r
	}
	return roleHot
}

// writeGate models the single write path over the real control database.
// The path mutex serializes every Mutate. Hot writers take the path
// unconditionally; cold writers are admitted only while an engine-announced
// yield window is open. writeGate implements writeFace.
type writeGate struct {
	db *sqlite.DB

	path sync.Mutex

	// yieldOpen marks an announced, still-open yield window: set by
	// announceYield (the service's Hooks.AtYield seam fires it at every
	// batch boundary just before the write face idles), cleared when the
	// engine re-acquires the path. Cold writers may run only while it is
	// set — the deliberate yield is the ONLY admission path, so no
	// wall-clock stretch of the engine's inter-transaction I/O can
	// counterfeit one (naslo-zctp: the archived load flake was exactly
	// such a counterfeit under the old idle-slack rule).
	// Both the flag check and the clear happen under the path mutex; the
	// announce runs on the engine goroutine between two Mutates, so it can
	// never interleave with the engine's own clear.
	yieldOpen atomic.Bool

	attempts atomic.Int64
	served   atomic.Int64
	starved  atomic.Int64
}

func newWriteGate(db *sqlite.DB) *writeGate {
	return &writeGate{db: db}
}

// announceYield opens one yield window (the AtYield seam target).
func (g *writeGate) announceYield() { g.yieldOpen.Store(true) }

// Mutate implements writeFace. The engine (hot role) takes the path
// unconditionally and its re-acquire closes any open yield window — the
// idle gap the batch deliberately granted is over.
func (g *writeGate) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if roleFrom(ctx) == roleProbe {
		return g.probeMutate(ctx, fn)
	}
	g.path.Lock()
	defer g.path.Unlock()
	g.yieldOpen.Store(false)
	time.Sleep(gateTxHold)
	return g.db.Mutate(ctx, fn)
}

// probeMutate is the control-plane write's admission loop: it may take the
// path only inside an announced yield window; everything else is waiting,
// and waiting past gateBudget answers the typed SERVER_BUSY of the
// starvation shape (never an indefinite hang).
func (g *writeGate) probeMutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	g.attempts.Add(1)
	deadline := time.Now().Add(gateBudget)
	for {
		if g.path.TryLock() {
			if g.yieldOpen.Load() {
				time.Sleep(gateTxHold)
				err := g.db.Mutate(ctx, fn)
				g.path.Unlock()
				if err == nil {
					g.served.Add(1)
				}
				return err
			}
			g.path.Unlock()
		}
		if !time.Now().Before(deadline) {
			g.starved.Add(1)
			return errs.E(errs.CodeServerBusy,
				"control-plane write transaction exceeded its 250ms budget behind a batch operation")
		}
		time.Sleep(gatePoll)
	}
}

func (g *writeGate) Read(ctx context.Context, fn func(q sqlite.Querier) error) error {
	return g.db.Read(ctx, fn)
}

// probeWrite is one control-plane write the test injects: a ledger insert
// on its own batch uid, independent of the engine's batch.
func (g *writeGate) probeWrite(ctx context.Context, seq int) error {
	return g.Mutate(withRole(ctx, roleProbe), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO file_op_items (batch_uid, seq, op_kind, principal, src_rel, src_root, state, updated_at)
			 VALUES (?, ?, 'files.delete', 'probe', ?, ?, 'PENDING', ?)`,
			"fbatch-probe", seq, fmt.Sprintf("probe/probe-%02d.bin", seq), testRootID, jsonx.FormatTime(time.Now()))
		return err
	})
}

type probeOutcome struct {
	launchAt   time.Duration // relative to engine start
	finishAt   time.Duration // relative to engine start
	err        error
	succeeded  bool
	atBoundary bool // released by the engine's AtYield announcement (the queued-writer shape)
}

// runYieldPair runs one engine pass over the given number of copy items
// with probes injected on a fixed cadence, and returns the engine result
// and stats, the cadence probes whose launch fell inside the engine stretch
// (start+50ms .. end-2*cadence — the "while the batch is running" window),
// and the boundary writers released at every announced yield. extraHooks
// (nil for the plain pins) lets a test overlay additional Hooks seams on
// the gated service.
func runYieldPair(t *testing.T, yieldWindow time.Duration, items int, probeEvery time.Duration, extraHooks func(*writeGate) Hooks) (Result, error, Stats, []probeOutcome, []probeOutcome) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	gate := newWriteGate(db)
	root := t.TempDir()

	var (
		mu       sync.Mutex
		outcomes []probeOutcome
		seqGen   atomic.Int64
		t0       time.Time
	)
	record := func(err error, launch time.Duration, atBoundary bool) {
		mu.Lock()
		outcomes = append(outcomes, probeOutcome{
			launchAt: launch, finishAt: time.Since(t0), err: err, succeeded: err == nil, atBoundary: atBoundary,
		})
		mu.Unlock()
	}

	// AtYield is the product's announcement that the write face is about to
	// idle for the configured window. Each announcement also releases one
	// control-plane writer queued behind the batch — the green pin's
	// subject: it runs on the engine goroutine inside the announced window,
	// so its admission is structural (announce → TryLock → in-window), with
	// no scheduling luck involved.
	hooks := Hooks{AtYield: func() {
		gate.announceYield()
		seq := int(seqGen.Add(1))
		launch := time.Since(t0)
		err := gate.probeWrite(context.Background(), seq)
		record(err, launch, true)
	}}
	if extraHooks != nil {
		xh := extraHooks(gate)
		hooks.StatFile = xh.StatFile
		hooks.BeforeSourceDelete = xh.BeforeSourceDelete
	}
	svc, err := newService(gate, Config{Roots: mapRootResolver{testRootID: root}, BatchSize: 4, YieldWindow: yieldWindow, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{}, Hooks: hooks})
	if err != nil {
		t.Fatalf("newService: %v", err)
	}
	f := &filesFixture{t: t, svc: svc, root: root, staging: filepath.Join(root, stagingNamespace)}
	f.mkdirRel(t, "out")

	records := make([]ItemRecord, 0, items)
	for i := range items {
		src := fmt.Sprintf("in/f%02d.bin", i)
		f.writeRel(t, src, fmt.Sprintf("payload-%02d", i))
		records = append(records, ItemRecord{
			Seq: i, OpKind: KindCopy, Principal: "alice",
			SrcRel: src, DstRel: fmt.Sprintf("out/f%02d.bin", i), SrcRootID: testRootID, DstRootID: testRootID,
			State: StatePending, HasSrcIdentity: true, SrcIdentity: f.identity(t, src),
		})
	}
	batchUID := testBatchUID()
	if err := svc.Ledger().InsertItems(withRole(t.Context(), roleHot), batchUID, records); err != nil {
		t.Fatalf("seed ledger: %v", err)
	}

	var wg sync.WaitGroup
	t0 = time.Now()
	stop := make(chan struct{})
	// spawner 自身也要 join(naslo-b7sb 终局 race 轮实证):wg 只跟踪探针,
	// close(stop) 后 select 在 stop 与 time.After 同时就绪时随机选择,可能
	// 再 spawn 一个探针——该探针与 spawner 的后续动作在 runYieldPair 返回
	// 之后仍触碰 closure 捕获的 gate/db/t0(TempDir 清理与库关闭之后),
	// -race 判数据竞争。先等 spawner 退出(它可能刚 wg.Add(1)),再等全部
	// 探针,runYieldPair 返回后不再有任何测试 goroutine 存活。
	spawnerDone := make(chan struct{})
	go func() {
		defer close(spawnerDone)
		for {
			select {
			case <-stop:
				return
			case <-time.After(probeEvery):
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				seq := int(seqGen.Add(1))
				launch := time.Since(t0)
				err := gate.probeWrite(context.Background(), seq)
				record(err, launch, false)
			}()
		}
	}()

	engineCtx := withRole(t.Context(), roleHot)
	res, engineErr := svc.RedriveBatch(engineCtx, batchUID)
	engineDur := time.Since(t0)
	close(stop)
	<-spawnerDone
	wg.Wait()

	// A cadence probe counts as "mid-stretch" only if its ENTIRE budget fits
	// inside the engine's busy window (start after the 50ms ramp, expiry
	// before the engine is certainly done). Probes launched at the very tail
	// of the stretch would legally catch the path idle right after the batch
	// ends — outside the starvation window under test.
	var during, boundary []probeOutcome
	mu.Lock()
	for _, p := range outcomes {
		if p.atBoundary {
			boundary = append(boundary, p)
			continue
		}
		if p.launchAt >= 50*time.Millisecond && p.launchAt+gateBudget <= engineDur-probeEvery {
			during = append(during, p)
		}
	}
	mu.Unlock()
	return res, engineErr, svc.Stats(), during, boundary
}

// assertFullStarvation pins the red face: with no announced yield window,
// every mid-stretch cadence probe dies on its budget with a typed
// SERVER_BUSY. Under announced-yield admission this is structural — no
// engine-side scheduling or I/O stall can counterfeit an admission.
func assertFullStarvation(t *testing.T, during []probeOutcome) {
	t.Helper()
	succeeded := 0
	for _, p := range during {
		if p.succeeded {
			succeeded++
			t.Errorf("probe launched at %v completed WITHOUT the yield window (starvation pin broken)",
				p.launchAt.Round(time.Millisecond))
			continue
		}
		if !errs.Is(p.err, errs.CodeServerBusy) {
			t.Errorf("probe launched at %v failed with %v, want typed SERVER_BUSY",
				p.launchAt.Round(time.Millisecond), p.err)
		}
	}
	if succeeded != 0 {
		t.Fatalf("%d of %d mid-stretch probes succeeded with YieldWindow=0; the red pin must show full starvation",
			succeeded, len(during))
	}
}

// TestBatchYieldStarvesControlPlaneWriteWhenDisabled is the RED pin: with
// no yield window the product never announces one, so admission is
// structurally impossible and every control-plane probe injected
// mid-stretch dies on the budget with a typed SERVER_BUSY — regardless of
// host scheduling. This is the starvation the batch-boundary yield prevents.
func TestBatchYieldStarvesControlPlaneWriteWhenDisabled(t *testing.T) {
	res, engineErr, stats, during, boundary := runYieldPair(t, 0, 36, 80*time.Millisecond, nil)
	if engineErr != nil {
		t.Fatalf("engine pass failed: %v", engineErr)
	}
	if stats.Batches != 9 || stats.Yields != 8 {
		t.Fatalf("stats = %+v, want Batches 9 / Yields 8 for 36 items at batch size 4", stats)
	}
	if len(boundary) != 0 {
		t.Fatalf("boundary writers released = %d, want 0 — AtYield must never fire without a window", len(boundary))
	}
	if len(during) < 4 {
		t.Fatalf("red pin: only %d probes launched inside the stretch, want >= 4 (timing model broken?)", len(during))
	}
	assertFullStarvation(t, during)
	if res.Done != 36 {
		t.Fatalf("engine Done = %d, want 36 (starvation must not corrupt the batch itself)", res.Done)
	}
}

// TestBatchYieldAdmitsControlPlaneWriteBetweenBatches is the GREEN pin:
// with a 400ms window at every batch boundary, each boundary announces the
// idle and releases one control-plane writer queued behind the batch, which
// is admitted and completes — deterministically, the announcement precedes
// the release on the same goroutine. The same 250ms budget that starves in
// red succeeds in green — the difference is the yield window alone. The
// engine lands every item.
func TestBatchYieldAdmitsControlPlaneWriteBetweenBatches(t *testing.T) {
	res, engineErr, stats, during, boundary := runYieldPair(t, 400*time.Millisecond, 12, 60*time.Millisecond, nil)
	if engineErr != nil {
		t.Fatalf("engine pass failed: %v", engineErr)
	}
	if stats.Batches != 3 || stats.Yields != 2 {
		t.Fatalf("stats = %+v, want Batches 3 / Yields 2 for 12 items at batch size 4", stats)
	}
	if len(boundary) != int(stats.Yields) {
		t.Fatalf("boundary writers released = %d, want %d (one per yield boundary)", len(boundary), stats.Yields)
	}
	for _, p := range boundary {
		if !p.succeeded {
			t.Errorf("boundary-released control-plane write (launched at %v, finished at %v) failed: %v — the yield window must admit the queued writer",
				p.launchAt.Round(time.Millisecond), p.finishAt.Round(time.Millisecond), p.err)
		}
	}
	// Cadence probes are observational: one whose polls land inside an open
	// window is admitted too, but that is not a guarantee this pin claims
	// (a host-stalled probe goroutine may sleep through the whole window).
	for _, p := range during {
		if p.succeeded {
			t.Logf("cadence probe launched at %v also caught an open window", p.launchAt.Round(time.Millisecond))
		}
	}
	if res.Done != 12 {
		t.Fatalf("engine Done = %d, want 12", res.Done)
	}
	if res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("engine result = %+v, want zero failed/unresolved", res)
	}
}

// TestBatchYieldStarvationHoldsThroughEngineStall — naslo-zctp 修前红的
// 确定性复现机制,现为常驻回归钉:票内归档的 flaky 是"引擎在两次写事务
// 之间的文件 I/O 段被宿主调度/IO 停顿拉长,墙钟空闲越过旧 gateIdleSlack
// 阈值,让探针在没有任何让出窗口的情况下被准入"。本钉把那个停顿收进
// 测试自己的控制:StatFile seam(引擎 goroutine 上逐 item 的源/目标探针)
// 在首个在飞探针出现后停住引擎,直到有探针被准入(旧实现的伪造窗口)或
// 600ms 上限——不靠负载巧合、不靠 busy-loop 饱和,循环以 5ms 节奏轮询
// 原子计数并自终止。旧实现下本钉以与票面同签名的断言失败(修前红证据
// 见提交信息);结构性准入下,受控停顿不再能伪造准入,完全饥饿仍然成立。
func TestBatchYieldStarvationHoldsThroughEngineStall(t *testing.T) {
	hooksFor := func(gate *writeGate) Hooks {
		engaged := false // StatFile 只在引擎 goroutine 上被调(RedriveBatch 同步执行)
		return Hooks{StatFile: func(rootPath, rel string) (os.FileInfo, error) {
			st, err := os.Stat(filepath.Join(rootPath, rel))
			if err != nil {
				return nil, err
			}
			if !engaged && gate.attempts.Load() > 0 {
				engaged = true
				servedBase := gate.served.Load()
				deadline := time.Now().Add(600 * time.Millisecond)
				for gate.served.Load() == servedBase && time.Now().Before(deadline) {
					time.Sleep(gatePoll)
				}
			}
			return st, err
		}}
	}
	res, engineErr, stats, during, boundary := runYieldPair(t, 0, 36, 80*time.Millisecond, hooksFor)
	if engineErr != nil {
		t.Fatalf("engine pass failed: %v", engineErr)
	}
	if stats.Batches != 9 || stats.Yields != 8 {
		t.Fatalf("stats = %+v, want Batches 9 / Yields 8 for 36 items at batch size 4", stats)
	}
	if len(boundary) != 0 {
		t.Fatalf("boundary writers released = %d, want 0 — the stall must not counterfeit an announcement", len(boundary))
	}
	if len(during) < 4 {
		t.Fatalf("stall pin: only %d probes launched inside the stretch, want >= 4 (timing model broken?)", len(during))
	}
	assertFullStarvation(t, during)
	if res.Done != 36 {
		t.Fatalf("engine Done = %d, want 36 (the stall must not corrupt the batch itself)", res.Done)
	}
}
