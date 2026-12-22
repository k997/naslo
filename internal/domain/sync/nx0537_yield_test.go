package sync

// NX-0537 场景钉测——apply 批间写面让路(场景自旧仓取证:
// docs/audit/nexora/reports/sync.md §5 故障 2 / ledger §56.3 实捕;
// 旧仓钉测 nx0537_apply_yield_budget_test.go 三钉,writeGate 竞争模型
// 按审计「测试思路极好」评语移植)。
//
// 现象 → 9k item 大 run,apply 循环逐 item 短事务背靠背发射,唯一写面
// 被独占;排队控制面写的 250ms 预算覆盖排队等待本身,全部答 SERVER_BUSY,
// 进度冻结 5070/9000 达 14 分钟。
// 根因 → 长任务与控制面共享单写面时没有让路窗口;吞吐压倒公平性。
// 修复 → 批边界(有后续批的)让写面空闲至少一个完整写预算;参数钉测
// 防漂移。
// 原则 → 长任务与控制面共享存储时,吞吐让位于公平性;让路窗口要 ≥ 被
// 让者的预算,否则让了也进不去。

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 竞争钉测的量级。gate 强制真实写预算(250ms);其余数字让每个准入判定
// 都有数量级余量(flake 源收敛为同一 goroutine 相邻两条语句之间 >60ms
// 的停顿)。热/冷不对称把观测到的 convoy 结局编码为确定性仲裁:run 的
// 背靠背重发赢下刚释放的写面(同 goroutine 延续,结构性快于任何被唤醒
// 的等待者);轮询的控制面写只有写面真正空闲 ≥ handoffSlack 才被接纳
// ——它的唤醒+重试在 busy 竞争中输给热重发者,正是 §56.3 日志里的预算
// 耗尽形状。
const (
	pinBudget = 250 * time.Millisecond // 引擎 DefaultApplyYieldWindow(§5 文档值)
	pinTxHold = 15 * time.Millisecond  // 负载下单条写事务的占用(慢提交成本)
	// pinHandoffSlack:冷(轮询)控制面写赢下写面所需的真实空闲;更短的
	// 窗口输给热重发者的 busy 竞争(convoy 面)。
	pinHandoffSlack = 60 * time.Millisecond
	pinPoll         = 5 * time.Millisecond // 控制面写的重试节奏
)

// 写者身份 tag:引擎路径(热)vs 控制面写者(冷)。
const (
	tagSyncWriter    = "sync-run"
	tagControlWriter = "control-plane"
)

// writeGate 建模持久化写面:一条路径、每事务占用、覆盖排队等待的调用方
// 预算——与 naslo 单写入口 Mutate 的形态一致(busy_timeout 串行化写者)。
type writeGate struct {
	real   DB
	hold   time.Duration
	budget time.Duration
	slack  time.Duration
	poll   time.Duration

	m          sync.Mutex
	occupied   bool
	hasRelease bool
	releasedAt time.Time
}

// mutateAs 以 tag 身份把一次写放进 gate。预算内无法准入的写者答出的正是
// 事故日志的形状:typed SERVER_BUSY 带预算文本。
func (g *writeGate) mutateAs(tag string, ctx context.Context, fn func(tx *sql.Tx) error) error {
	arrival := time.Now()
	for {
		g.m.Lock()
		if !g.occupied {
			admitted := tag == tagSyncWriter // 热延续:run 循环原地重发
			if !admitted {
				idle := time.Duration(1 << 62) // 从未释放:写面空闲
				if g.hasRelease {
					idle = time.Since(g.releasedAt)
				}
				admitted = idle >= g.slack
			}
			if admitted {
				g.occupied = true
				g.m.Unlock()
				err := g.runTx(ctx, fn)
				g.m.Lock()
				g.occupied = false
				g.hasRelease = true
				g.releasedAt = time.Now()
				g.m.Unlock()
				return err
			}
		}
		g.m.Unlock()
		// 预算覆盖排队等待 + 事务体 + 提交(单写入口的形态)。
		if time.Since(arrival)+g.hold > g.budget {
			return errs.E(errs.CodeServerBusy,
				fmt.Sprintf("write transaction exceeded its %s budget", g.budget))
		}
		time.Sleep(g.poll)
	}
}

func (g *writeGate) runTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if g.hold > 0 {
		time.Sleep(g.hold) // 每笔写都付的负载提交成本
	}
	return g.real.Mutate(ctx, fn)
}

// enginePathDB 是引擎看到的 gated 面:引擎发的每个 Mutate 都是热写者,
// 其余方法直通。
type enginePathDB struct {
	DB
	gate *writeGate
}

func (d enginePathDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return d.gate.mutateAs(tagSyncWriter, ctx, fn)
}

// probeAttempt 是控制面写的一次尝试。
type probeAttempt struct {
	start time.Time
	err   error
}

// applyStartTransport 标记 apply 阶段首个源读(apply 循环第一件逐 item
// 工作)——竞争判定的窗口。
type applyStartTransport struct {
	*fakeTransport
	first *atomic.Int64
}

func (t *applyStartTransport) Read(ctx context.Context, ep EndpointSelector, rel string) (SourceContent, error) {
	t.first.CompareAndSwap(0, time.Now().UnixNano())
	return t.fakeTransport.Read(ctx, ep, rel)
}

// TestApplyBudgetCompetitionLetsControlPlaneWriteBetweenBatches——AC1 钉。
// 多批 run 在负载写面上 apply,控制面写者持续重试自己的写。批间让路窗口
// 存在时,apply 阶段饥饿段(其剩余占用超过一个写预算、只有批界窗口能
// 服务的那段)内的控制面写在预算内落地,同时 run 以精确 coverage 完成。
func TestApplyBudgetCompetitionLetsControlPlaneWriteBetweenBatches(t *testing.T) {
	f := newEngineFixture(t)
	const items = 40 // 10 批 × 4 → 9 个批界
	for i := 0; i < items; i++ {
		f.ft.src.put(fmt.Sprintf("big%02d.txt", i), fmt.Sprintf("content-%02d", i))
	}
	job := f.createJob("competition", "data", "mirror")

	gate := &writeGate{real: f.db, hold: pinTxHold, budget: pinBudget,
		slack: pinHandoffSlack, poll: pinPoll}
	var applyStart atomic.Int64
	ft := &applyStartTransport{fakeTransport: f.ft, first: &applyStart}
	eng := NewEngine(EngineDeps{
		DB: enginePathDB{DB: f.db, gate: gate}, Transport: ft,
		// §5 批旋钮收缩成钉的形状;让路窗口保持生产默认(一个完整写预算
		// ——被钉的面)。
		MaxBatchItems: 4,
	})

	// 竞争者:run 在飞期间持续重试自己写的控制面写者。
	var (
		mu       sync.Mutex
		attempts []probeAttempt
		seq      atomic.Int64
		runOver  atomic.Bool
	)
	competitorDone := make(chan struct{})
	go func() {
		defer close(competitorDone)
		for !runOver.Load() {
			seq.Add(1)
			start := time.Now()
			err := gate.mutateAs(tagControlWriter, context.Background(),
				func(tx *sql.Tx) error {
					// 探针行 = 一个普通控制面写(更新任务行的时间戳)。
					_, eerr := tx.Exec(`UPDATE sync_jobs SET updated_at = ? WHERE uid = ?`,
						jsonx.FormatTime(time.Now().UTC()), job)
					return eerr
				})
			mu.Lock()
			attempts = append(attempts, probeAttempt{start: start, err: err})
			mu.Unlock()
			time.Sleep(pinPoll)
		}
	}()

	runStart := time.Now()
	res, runErr := passTransient(t, "RunSync (budget competition)", func() (RunResult, error) {
		return eng.RunSync(context.Background(), job)
	})
	runDone := time.Now()
	runOver.Store(true)
	<-competitorDone

	if runErr != nil {
		t.Fatalf("the run itself must not fail under the competition: %v", runErr)
	}
	start := time.Unix(0, applyStart.Load())
	if start.IsZero() || start.Before(runStart) || start.After(runDone) {
		t.Fatalf("harness: the apply stage marker is missing (start=%v run=[%v,%v])",
			start, runStart, runDone)
	}

	// run 自身语义不被 pacing 触碰:全量复制、终态 COMPLETED、精确 coverage。
	if res.State != RunCompleted || res.Coverage.Created != items {
		t.Fatalf("run = %s %+v, want COMPLETED with created=%d", res.State, res.Coverage, items)
	}
	if res.Coverage.DeletionsExecuted != 0 || res.Coverage.DeletionsPlanned != 0 {
		t.Fatalf("MVP run planned/executed deletions: %+v", res.Coverage)
	}
	if res.BaselineHead == "" {
		t.Fatal("completed run must record a baseline head")
	}

	mu.Lock()
	defer mu.Unlock()
	// 饥饿段:apply 阶段减去其末尾一个预算长的尾巴(落进尾巴的尝试由
	// run 结束服务——不需要窗口,也不声称窗口)。
	stretchEnd := runDone.Add(-pinBudget)
	var during []probeAttempt
	for _, a := range attempts {
		if a.start.After(start) && a.start.Before(stretchEnd) {
			during = append(during, a)
		}
	}
	if len(during) == 0 {
		t.Fatal("harness: the control-plane writer made no attempt inside the apply stage's starved stretch")
	}
	successes := 0
	for i, a := range during {
		switch {
		case a.err == nil:
			successes++
		case errs.Is(a.err, errs.CodeServerBusy):
			// 事故日志的预算应答——只有至少一笔写经批界窗口穿过时才可接受
		default:
			t.Fatalf("attempt %d: unexpected control-plane error: %v", i, a.err)
		}
	}
	if successes == 0 {
		t.Fatalf("NX-0537: all %d control-plane writes inside the starved stretch answered SERVER_BUSY — "+
			"the batch-boundary window is missing or shorter than one write budget", len(during))
	}

	// item 账本精确就是本轮自己的:每 item 恰提交一次,零冲突。
	ledger, _, open := f.itemCounts(job)
	if len(ledger) != items || open != 0 {
		t.Fatalf("items=%d open=%d, want the full committed ledger without conflicts", len(ledger), open)
	}
	for key, row := range ledger {
		if row.State != ItemSynced || row.LastSuccessRun != res.RunUID {
			t.Fatalf("item %s not committed by this run: %+v", key, row)
		}
	}
}

// TestApplyYieldWindowDocumentedValue:让路窗口是文档值(§5),不是悄悄
// 可漂移的字面量——参数钉防漂移(naslo 无 kernel WriteTxBudget 可绑定,
// 钉的是文档常数本身与「负值=显式零窗口仅供测试」的旋钮语义)。
func TestApplyYieldWindowDocumentedValue(t *testing.T) {
	if DefaultApplyYieldWindow != pinBudget {
		t.Fatalf("DefaultApplyYieldWindow = %s, want the documented %s", DefaultApplyYieldWindow, pinBudget)
	}
	// 0 = 生产默认(装配漏配不重新引入饥饿);负值 = 显式零窗口(红面对照)。
	if q := normalizeQuotas(0, 0, 0, 0); q.yieldWindow != DefaultApplyYieldWindow {
		t.Fatalf("unset yield = %s, want the default", q.yieldWindow)
	}
	if q := normalizeQuotas(0, 0, -time.Millisecond, 0); q.yieldWindow != 0 {
		t.Fatalf("negative yield = %s, want the explicit zero window", q.yieldWindow)
	}
}

// writeCountTransport 在第 N 次目的端写时取消 pass context——崩溃窗口
// 注入点(批界形状:批 1 已 checkpoint,批界 item 意图未核清)。
type writeCountTransport struct {
	*fakeTransport
	n      atomic.Int64
	fireAt int64
	cancel func()
}

func (t *writeCountTransport) WriteNoReplace(ctx context.Context, ep EndpointSelector, rel string, src SourceContent) (DestWriteResult, error) {
	if t.cancel != nil && t.n.Add(1) == t.fireAt {
		cancel := t.cancel
		t.cancel = nil
		cancel()
	}
	return t.fakeTransport.WriteNoReplace(ctx, ep, rel, src)
}

// TestBatchedApplyInterruptRecoversPerItemLedger——批处理 apply 的崩溃
// 恢复面(NX-0501 在批界之下原样成立)。pass 死在批 2 的首个目的端写:
// 批 1 完整提交且已 checkpoint,批界 item 是未核清 ITEM_PREPARED 意图。
// 超租约后恢复归档孤儿 run BLOCKED,新 run 按 item 账本继续——批 1 已
// 提交项绝不重做,在途 item 保持 fail-closed——任务继续同步。
func TestBatchedApplyInterruptRecoversPerItemLedger(t *testing.T) {
	f := newEngineFixture(t)
	const items = 7 // 批 1:a-d(已 checkpoint),批 2:e-g
	rels := []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt", "f.txt", "g.txt"}
	for i, rel := range rels {
		f.ft.src.put(rel, fmt.Sprintf("content-%c", 'a'+i))
	}
	job := f.createJob("batched-crash", "data", "mirror")

	ctx, cancel := context.WithCancel(context.Background())
	ft := &writeCountTransport{fakeTransport: f.ft, fireAt: 5, cancel: cancel} // item e = 第 5 次写
	eng := NewEngine(EngineDeps{DB: f.db, Transport: ft, MaxBatchItems: 4,
		ApplyYieldWindow: -1}) // 红面对照的零窗口:本钉不测 pacing

	// Pass 1 死在批 2 中途:a-d 已提交(批 1 界 checkpoint 留下持久进度),
	// item e 的副本已 durable 但账本提交没跑。
	if _, err := eng.RunSync(ctx, job); err == nil {
		cancel()
		t.Fatal("the interrupted pass must surface its fault, got success")
	}
	cancel()

	stuck, ok := f.activeRunRow(job)
	if !ok || stuck.State != RunApplying {
		t.Fatalf("run row after the fault: state = %s (found=%v), want the stranded APPLYING", stuck.State, ok)
	}
	if stuck.Coverage.Created != 4 {
		t.Fatalf("stranded run coverage = %+v, want the batch-1 boundary checkpoint (created=4)", stuck.Coverage)
	}
	if got := f.ft.writesNoReplace; got != 5 {
		t.Fatalf("destination writes = %d, want 5 (batch 1 + the interrupted batch-2 item)", got)
	}

	// 租约内单 run 卫兵仍拒绝(恢复所倚仗的安全钉)。
	if _, err := eng.RunSync(context.Background(), job); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("err = %v, want OPERATION_IN_PROGRESS behind the stranded run", err)
	}

	// 恢复:超租约的行可证明无主——归档并继续。
	f.backdateActiveRun(job, time.Hour)
	res, err := passTransient(t, "RunSync (recovery)", func() (RunResult, error) {
		return eng.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("the batched apply's crash window must recover per the item ledger: %v", err)
	}
	if res.State != RunConflicted {
		t.Fatalf("recovery run = %s, want CONFLICTED (the in-flight item stays fail-closed)", res.State)
	}
	if res.Coverage.Created != 2 || res.Coverage.Conflicts != 1 {
		t.Fatalf("recovery coverage = %+v, want created=2 (f,g) + the one fail-closed in-flight item", res.Coverage)
	}
	// 批 1 的已提交项从未被重做(5 + f,g = 7 次写)。
	if got := f.ft.writesNoReplace; got != 7 {
		t.Fatalf("destination writes after recovery = %d, want 7 (batch-1 items not re-applied)", got)
	}

	// 孤儿行以恢复原因归档在冻结状态词旁——且无重新准入原因(基础设施
	// 故障不是历史判定)。
	var archived RunRow
	for _, r := range f.runsOfJob(job) {
		if r.UID == stuck.UID {
			archived = r
		}
	}
	if archived.State != RunBlocked || archived.Coverage.RecoveryCause != RecoveryCauseStaleRun {
		t.Fatalf("stranded run %s state = %s/%s, want the BLOCKED/%s archive",
			stuck.UID, archived.State, archived.Coverage.RecoveryCause, RecoveryCauseStaleRun)
	}
	if archived.Coverage.ReadmissionCause != "" {
		t.Fatalf("archived readmissionCause = %q, want empty", archived.Coverage.ReadmissionCause)
	}

	// 账本判决恰是 §8.2/§9 的:a-d 保持 pass 1 的 SYNCED,被中断的 e 是
	// fail-closed 冲突,f-g 由恢复 run 提交。
	ledger, conflicts, open := f.itemCounts(job)
	if conflicts != 1 || open != 1 {
		t.Fatalf("conflicts=%d open=%d, want exactly the interrupted item's conflict", conflicts, open)
	}
	for i, rel := range rels {
		row, ok := ledger["data/"+rel]
		if !ok {
			t.Fatalf("item %s missing from the ledger", rel)
		}
		want := ItemSynced
		if i == 4 { // 被中断的批界 item:fail-closed
			want = ItemConflict
		}
		if row.State != want {
			t.Fatalf("item %s state = %s, want %s", rel, row.State, want)
		}
		if i < 4 && row.LastSuccessRun == res.RunUID {
			t.Fatalf("batch-1 item %s re-committed by the recovery run %s", rel, res.RunUID)
		}
		if i > 4 && row.LastSuccessRun != res.RunUID {
			t.Fatalf("item %s not committed by the recovery run", rel)
		}
	}
	if got := string(f.ft.dst.Files["e.txt"].Content); got != "content-e" {
		t.Fatalf("interrupted item's durable copy = %q, want it retained for explicit settlement (never overwritten)", got)
	}

	// 任务继续同步:后续 pass 到达自己的终态且零新写。
	before := f.ft.writesNoReplace
	res2, err := passTransient(t, "RunSync (follow-up)", func() (RunResult, error) {
		return eng.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("follow-up run: %v", err)
	}
	if res2.State != RunConflicted {
		t.Fatalf("follow-up run = %s, want CONFLICTED (continuous syncing, honest report)", res2.State)
	}
	if f.ft.writesNoReplace != before {
		t.Fatal("the follow-up pass must not re-write settled items")
	}
}
