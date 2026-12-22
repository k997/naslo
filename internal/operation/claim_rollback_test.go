package operation

// claim_rollback_test.go — 钉住 claim 回滚分支的 ctx 释放(2026-10-07
// 审查修复):claimNext 的 register 钩子在 claim 事务内创建
// context.WithCancel(r.runCtx);当事务在钩子之后回滚(mapRow 失败等),
// claimLoop 的回滚分支必须不仅从 r.cancels 删除条目,还必须调用 cancel——
// 否则每次回滚的 claim 都把一个未取消的 ctx 节点钉在 r.runCtx 上,直到
// Stop 才释放(泄漏)。
//
// 复现机制(确定性,非时序):种一行 conflict_domains_json='[1,2]' 的
// queued 行——它过 DDL CHECK(json_valid + json_type='array'),但
// parseDomains 的 json.Unmarshal 到 []string 失败;失败发生在 register
// 钩子之后(CAS 已在事务内赢)、提交之前,事务整体回滚,claimNext 返回
// err!=nil 且 regID!=""——正是回滚分支的入口。claimLoop 每 100ms 重试,
// 修复前每次尝试给 r.runCtx 增加一个永不取消的子 ctx。

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// lockedBuffer 并发安全的日志缓冲:claimLoop 在自己的 goroutine 里写,
// 测试 goroutine 读。
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// insertPoisonRow 种下"过 DDL CHECK、炸 parseDomains"的 queued 行:
// conflict_domains_json 是合法 JSON 数组但元素是数字,claimNext 事务内
// mapRow 必失败,register 钩子已先运行。
func insertPoisonRow(t *testing.T, r *Runner) {
	t.Helper()
	ctx := context.Background()
	err := r.store.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO operations (
				id, kind, target, conflict_domains_json, params_json, state, danger, confirm_state,
				progress_done, progress_total, result_json, request_hash, revision, created_at, updated_at)
			 VALUES ('op-poison-domains', 'poisonkind', 'pool-poison', '[1,2]', 'null', 'queued',
				'NORMAL', 'NOT_REQUIRED', 0, 0, 'null', 'seed', 1,
				'2026-10-07T00:00:00.000000000Z', '2026-10-07T00:00:00.000000000Z')`)
		return err
	})
	if err != nil {
		t.Fatalf("seed poison row: %v", err)
	}
}

// TestClaimRollbackReleasesFlightCtx 钉住回滚分支必须调用 cancel:
// ≥2 次"钩子已运行、事务已回滚"的 claim 之后,每次回滚都经释放缝上报
// 了自己的 regID(onFlightRelease,在 cancel 之后触发)。修复前该断言
// 红(回滚漏 cancel,缝永不触发);修复后绿。claim 失败日志行是回滚分
// 支已执行的正证据(该行仅在 err!=nil 时打印,而本场景 err!=nil 必然
// 伴随 regID!="")。
//
// 断言面说明(naslo-6tbiy):释放事实走 onFlightRelease 缝收集,不再反
// 射读 cancelCtx 未导出的 children 映射——该映射的写方包括每次 claim
// 尝试的驱动级子 ctx 派生,与活环上的任何反射读在 -race 下都构成并发,
// 旧白盒读因此被 race detector 判红(读数语义本身没错,读法无法无并发)。
func TestClaimRollbackReleasesFlightCtx(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	var releasedMu sync.Mutex
	releases := 0
	r.onFlightRelease = func(id string) {
		releasedMu.Lock()
		releases++
		releasedMu.Unlock()
	}
	r.Register("poisonkind", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	insertPoisonRow(t, r)

	// 正证据:等 claimLoop 记录 ≥2 次失败 claim(钩子在事务内先运行,
	// 回滚分支在日志行之前执行)。
	lb := &lockedBuffer{}
	log.SetOutput(lb)
	defer log.SetOutput(os.Stderr)
	deadline := time.Now().Add(8 * time.Second)
	for {
		if strings.Count(lb.String(), "claim failed") >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("claim loop never hit the rolled-back claim path; log = %q", lb.String())
		}
		time.Sleep(5 * time.Millisecond)
	}

	// 每次回滚必须经释放缝上报自己的 regID(cancel 之后的缝位使上报与
	// 释放同序):少于 2 = 有回滚漏了 cancel(泄漏即红)。
	releasedMu.Lock()
	defer releasedMu.Unlock()
	if releases < 2 {
		t.Fatalf("got %d flight-release reports after ≥2 rolled-back claims, want ≥2 (a rolled-back claim skipped cancel: ctx leak)", releases)
	}
}
