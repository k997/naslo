package sync

// tu32_run_budget_test.go — 单轮 pass 整体预算(naslo-tu32 第二道)的钉测。
//
// 票面缺陷:syncsftp 会话 IO 无超时,单台远端挂起使 RunSync goroutine
// 永久阻塞——全局 worker slot(一切写动词共享)永不释放,调度循环单
// goroutine 串行停摆。第一道防线在 provider(会话看门狗:ctx 取消/远端
// 静默关闭底层连接,修前红在 session_watchdog_test.go);本文件钉引擎侧
// 第二道:即使 transport 只能靠 ctx 取消解除阻塞(修后 provider 的真实
// 形状:IO 楔死、仅可取消),预算到点后 pass 必须在检查点结算退出,
// worker slot 释放、run 行不留非终态、同引擎的下一轮立即可得手。

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// hangFirstScanTransport 在第一次 Scan 上注入「挂起到 ctx 取消」:远端
// accept 后停发响应的域形状(IO 楔死,唯一解除方式是取消——与修后
// syncsftp 的行为逐字对应)。后续调用照常委派。
type hangFirstScanTransport struct {
	*fakeTransport
	hung bool
}

func (h *hangFirstScanTransport) Scan(ctx context.Context, ep EndpointSelector) (TreeScan, error) {
	if !h.hung {
		h.hung = true
		<-ctx.Done() // 静默远端:读永远不返回,直到 ctx 死亡
		return TreeScan{}, ctx.Err()
	}
	return h.fakeTransport.Scan(ctx, ep)
}

// TestRunBudgetReleasesWorkerSlotUnderHungRemote — 票面验收:挂起远端
// 注入下,run 在预算内失败(结算 BLOCKED + PASS_CANCELED)而非永久占用
// worker;同引擎的下一轮立即拿到 slot 并完整跑完(worker 释放的机器
// 可证事实)。
func TestRunBudgetReleasesWorkerSlotUnderHungRemote(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ft := newFakeTransport()
	hang := &hangFirstScanTransport{fakeTransport: ft}
	eng := NewEngine(EngineDeps{DB: db, Transport: hang, RunBudget: 300 * time.Millisecond})

	store := NewStore(db)
	job, err := store.CreateJob(context.Background(), "tu32-hung", Spec{
		Source:         EndpointRef{StorageUID: "fs-src"},
		Destination:    EndpointRef{StorageUID: "fs-dst"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}

	// 挂起 pass:调用方不带 deadline(调度循环的 loop ctx 正是这种形状),
	// 只有引擎自己的预算能终结它。
	type outcome struct {
		res RunResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, rerr := eng.RunSync(context.Background(), job.UID)
		done <- outcome{res, rerr}
	}()
	select {
	case o := <-done:
		if o.err == nil {
			t.Fatalf("a hung remote must fail the pass, got %+v", o.res)
		}
		if o.err != context.DeadlineExceeded {
			t.Fatalf("the budget expiry must surface as the pass ctx error, got %v", o.err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("RED (naslo-tu32): RunSync never returned — a hung remote holds the global worker forever when the caller carries no deadline")
	}

	// 结算事实(写后必观察):run 行必须已是终态 BLOCKED,恢复原因是
	// 协作取消,绝无滞留非终态(单 run 卫兵与崩溃租约的锁死形状)。
	var state string
	var cov sql.NullString
	err = db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT state, coverage_json FROM sync_runs WHERE job_uid = ? ORDER BY created_at, uid`, job.UID).
			Scan(&state, &cov)
	})
	if err != nil {
		t.Fatalf("read run row: %v", err)
	}
	if state != RunBlocked {
		t.Fatalf("the budget-expired pass must settle BLOCKED, got state=%s", state)
	}
	if !strings.Contains(covOrDefault(cov.String), RecoveryCauseCanceled) {
		t.Fatalf("the settled run must carry recovery cause %s, coverage=%s", RecoveryCauseCanceled, cov.String)
	}

	// worker slot 已释放(机器可证):同一引擎的下一轮立即拿到 slot 并
	// 完整跑完(hang 只注入一次,远端形状已恢复)。
	res2, err := eng.RunSync(context.Background(), job.UID)
	if err != nil {
		t.Fatalf("the next pass must acquire the released worker, got %v", err)
	}
	if res2.State != RunCompleted {
		t.Fatalf("the next pass must complete over empty trees, got %+v (%s)", res2, res2.BlockedReason)
	}
}

// hangIdentityTransport 在 driveResolution 的首个端点调用(Identity)上
// 注入「挂起到 ctx 取消」(naslo-ou06n):resolve 的 KEEP_BOTH 腿同样逐
// item 持有会话,IO 楔死形态与 RunSync 侧同源。后续调用照常委派。
type hangIdentityTransport struct {
	*fakeTransport
	hung bool
}

func (h *hangIdentityTransport) Identity(ctx context.Context, ep EndpointSelector) (EndpointIdentity, error) {
	if !h.hung {
		h.hung = true
		<-ctx.Done()
		return EndpointIdentity{}, ctx.Err()
	}
	return h.fakeTransport.Identity(ctx, ep)
}

// TestResolveRunBudgetReleasesWorkerSlotUnderHungRemote — naslo-ou06n 验收:
// 挂起远端注入下,ResolveConflicts 在预算内结算退出(Operation failed +
// PASS_CANCELED,不冒充端点词)而非永久占用 worker;同引擎的下一次
// resolve 立即拿到 slot(worker 释放的机器可证事实——若 slot 仍被占,
// 第二次调用答 OPERATION_IN_PROGRESS)。
func TestResolveRunBudgetReleasesWorkerSlotUnderHungRemote(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")
	fact := selection(v, ResolutionKeepRemote)
	// 冲突面用普通夹具引擎跑出来;决议用挂起 Identity + 收缩预算的第二
	// 引擎(同一 db、同一 transport 状态)——被测的是 resolve 入口自身。
	hang := &hangIdentityTransport{fakeTransport: f.ft}
	hung := NewEngine(EngineDeps{DB: f.db, Transport: hang, RunBudget: 300 * time.Millisecond})

	input := ResolveInput{Selections: []ConflictSelection{fact}}
	_, err := hung.ResolveConflicts(context.Background(), job, input, ResolveSubmit{Principal: "ou06n"})
	if !errs.Is(err, CodePassCanceled) {
		t.Fatalf("hung resolve err = %v, want PASS_CANCELED", err)
	}
	// worker 释放的机器证明:第二次 resolve(同幂等身份)必须接回已结算
	// 的 failed Operation(答 PASS_CANCELED),而不是 OPERATION_IN_PROGRESS
	// (slot 仍被第一次调用占有的形状)。
	_, err = hung.ResolveConflicts(context.Background(), job, input, ResolveSubmit{Principal: "ou06n"})
	if errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatal("the global worker slot was not released after the budget expired")
	}
	if !errs.Is(err, CodePassCanceled) {
		t.Fatalf("replay of the budget-settled operation = %v, want PASS_CANCELED", err)
	}
}
