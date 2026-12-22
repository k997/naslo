package identity

// 分配器验收测试(naslo-cvq):
//   - floor 测试移植(旧仓 Nexora allocator_floor_test.go,D-21 场景):
//     restore 模拟——新进程打开同一库、内存状态归零,floor 生效,
//     已发号不重发;floor 只升不降;无台账历史时纯计数器推进;
//   - 墓碑永不复用:释放/认领的号分配时跳过,已发号绝不重发;
//   - UID/GID 永不撞号:并发分配(-race)无重复、无预留段命中;
//   - 高水位回退:人为把持久 high_water 调小 → 粘滞冻结 + typed
//     ALLOCATOR_FROZEN(地板镜像与分配台账两条对账通道分别覆盖)。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// openControlDBAt opens (or bootstraps) the control database at a fixed
// path so a test can simulate a new process opening the same file.
func openControlDBAt(t *testing.T, path string, bootstrap bool) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: bootstrap})
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func allocatorDBPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "control-alloc-"+strings.ReplaceAll(t.Name(), "/", "_")+".db")
}

// setAllocatorCounter simulates a rolled-back snapshot: it overwrites the
// persisted high-water and floor directly (白盒 rollback 注入,与旧仓
// setAllocatorHighWater 同法——不重放整个分配历史)。
func setAllocatorCounter(t *testing.T, db *sqlite.DB, highWater, floor int64) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(
			`UPDATE id_allocator_state SET high_water = ?, "floor" = ? WHERE singleton = 1`,
			highWater, floor)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			t.Fatalf("set allocator counter affected %d rows, want 1", n)
		}
		return nil
	}); err != nil {
		t.Fatalf("set allocator counter: %v", err)
	}
}

// mustAllocate allocates and fails the test on any typed refusal.
func mustAllocate(t *testing.T, a *Allocator) int64 {
	t.Helper()
	id, err := a.Allocate(context.Background())
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	return id
}

// --- v006 落位与首发 ---

// TestAllocatorBootstrapStateAndFirstIssue: fresh bootstrap ships the v006
// seed row (high-water 0, floor 0, unfrozen); the first issue is 1 (no
// reserved ranges configured).
func TestAllocatorBootstrapStateAndFirstIssue(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	a, err := NewAllocator(ctx, db, AllocatorConfig{})
	if err != nil {
		t.Fatalf("new allocator: %v", err)
	}
	st, err := a.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if st.HighWater != 0 || st.Floor != 0 || st.LedgerMax != 0 || st.Frozen {
		t.Fatalf("fresh state = %+v, want all-zero unfrozen (v006 seed row)", st)
	}
	if got := mustAllocate(t, a); got != 1 {
		t.Fatalf("first issue = %d, want 1", got)
	}
	st, _ = a.State(ctx)
	if st.HighWater != 1 || st.Floor != 1 || st.LedgerMax != 1 {
		t.Fatalf("state after first issue = %+v, want high_water=1 floor=1 ledger_max=1", st)
	}
}

// --- floor 测试移植(旧仓 allocator_floor_test.go,D-21) ---

// TestAllocatorFloorAfterRestore ports the old-repo scenario
// (TestAllocateNumericIDReconcilesFloorAfterRollback): the database file
// rolls back to an older snapshot whose counter says 1003 while the ledger
// and floor mirror still carry 1004 — the D-21 damage shape (dave gets
// carol's number). A new process opens the same file (in-memory state
// zero): construction reconciles floor > high-water, freezes allocation,
// and the issued number 1004 is NEVER re-sent. The freeze is persisted:
// every later open sees the same frozen state.
func TestAllocatorFloorAfterRestore(t *testing.T) {
	ctx := context.Background()
	path := allocatorDBPath(t)
	reserved := AllocatorConfig{Reserved: []IDRange{{Low: 0, High: 1000}}}

	// Process 1 issues 1001..1004 (reserved [0,1000] burns the low range).
	db1 := openControlDBAt(t, path, true)
	a1, err := NewAllocator(ctx, db1, reserved)
	if err != nil {
		t.Fatalf("process 1 new allocator: %v", err)
	}
	for want := int64(1001); want <= 1004; want++ {
		if got := mustAllocate(t, a1); got != want {
			t.Fatalf("process 1 issue = %d, want %d", got, want)
		}
	}
	if err := db1.Close(); err != nil {
		t.Fatalf("close process 1: %v", err)
	}

	// File rollback: the snapshot's counter says 1003; the floor mirror
	// survived at 1004 (it is the second source of truth).
	db2 := openControlDBAt(t, path, false)
	setAllocatorCounter(t, db2, 1003, 1004)
	if err := db2.Close(); err != nil {
		t.Fatalf("close rollback: %v", err)
	}

	// Process 2 opens the same file with zero in-memory state.
	db3 := openControlDBAt(t, path, false)
	a3, err := NewAllocator(ctx, db3, reserved)
	if err == nil {
		t.Fatal("construction accepted a regressed high-water: floor reconciliation did not fire")
	}
	if !errs.Is(err, CodeAllocatorFrozen) {
		t.Fatalf("constructor error = %v, want typed %s", err, CodeAllocatorFrozen)
	}
	if a3 == nil {
		t.Fatal("a frozen database must still return a usable (frozen) allocator")
	}
	if id, err := a3.Allocate(ctx); err == nil {
		t.Fatalf("allocation after restore issued %d; a regressed allocator must refuse, never allocate", id)
	} else if !errs.Is(err, CodeAllocatorFrozen) {
		t.Fatalf("allocate error = %v, want typed %s", err, CodeAllocatorFrozen)
	}

	st, err := a3.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if !st.Frozen {
		t.Fatal("restore self-check did not persist the sticky freeze")
	}
	if !strings.Contains(st.Reason, FreezeReasonFloorRegression) {
		t.Fatalf("freeze reason = %q, want it to name %s", st.Reason, FreezeReasonFloorRegression)
	}
	// 不重发: 1004 之外没有新号,1004 自己也没有被重新发出。
	var reissued int
	if err := db3.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM id_allocations WHERE numeric_id > 1004`).Scan(&reissued)
	}); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	if reissued != 0 {
		t.Fatalf("ledger gained %d rows above 1004 after the freeze; a frozen allocator allocated", reissued)
	}

	// 冻结粘滞: process 3 opens the same file and sees the same refusal.
	if err := db3.Close(); err != nil {
		t.Fatalf("close process 3: %v", err)
	}
	db4 := openControlDBAt(t, path, false)
	if _, err := NewAllocator(ctx, db4, reserved); !errs.Is(err, CodeAllocatorFrozen) {
		t.Fatalf("second open of a frozen database: %v, want typed %s", err, CodeAllocatorFrozen)
	}
}

// TestAllocatorFloorNeverLowersFrontier ports the old-repo scenario
// (TestAllocateNumericIDFloorNeverLowersFrontier): a floor BELOW the
// stored high-water must not drag the frontier back — the floor raises
// the frontier only, it is a monotonicity repair, never a free-list.
func TestAllocatorFloorNeverLowersFrontier(t *testing.T) {
	ctx := context.Background()
	path := allocatorDBPath(t)
	reserved := AllocatorConfig{Reserved: []IDRange{{Low: 0, High: 1000}}}

	db1 := openControlDBAt(t, path, true)
	a1, err := NewAllocator(ctx, db1, reserved)
	if err != nil {
		t.Fatalf("new allocator: %v", err)
	}
	for want := int64(1001); want <= 1004; want++ {
		mustAllocate(t, a1)
	}
	if err := db1.Close(); err != nil {
		t.Fatalf("close process 1: %v", err)
	}
	// High-water (1050) above the surviving floor (1004): not a regression.
	db2 := openControlDBAt(t, path, false)
	setAllocatorCounter(t, db2, 1050, 1004)
	if err := db2.Close(); err != nil {
		t.Fatalf("close rollback: %v", err)
	}

	db3 := openControlDBAt(t, path, false)
	a3, err := NewAllocator(ctx, db3, reserved)
	if err != nil {
		t.Fatalf("new allocator: %v (floor below high-water must not freeze)", err)
	}
	if got := mustAllocate(t, a3); got != 1051 {
		t.Fatalf("issue = %d, want 1051 (the floor only raises, never lowers)", got)
	}
	st, _ := a3.State(ctx)
	if st.HighWater != 1051 || st.Floor != 1051 {
		t.Fatalf("state = %+v, want high_water=1051 floor=1051 (allocation re-raises the mirror)", st)
	}
}

// TestAllocatorCounterOnlyWithoutLedgerHistory ports the old-repo
// "unwired floor is a no-op" scenario: with no allocation history at all,
// the persisted counter alone drives allocation — high-water 1003 issues
// 1004 (self-consistent snapshot, no second-fact to reconcile against).
func TestAllocatorCounterOnlyWithoutLedgerHistory(t *testing.T) {
	ctx := context.Background()
	path := allocatorDBPath(t)
	reserved := AllocatorConfig{Reserved: []IDRange{{Low: 0, High: 1000}}}

	db1 := openControlDBAt(t, path, true)
	setAllocatorCounter(t, db1, 1003, 1003)
	if err := db1.Close(); err != nil {
		t.Fatalf("close process 1: %v", err)
	}
	db2 := openControlDBAt(t, path, false)
	a2, err := NewAllocator(ctx, db2, reserved)
	if err != nil {
		t.Fatalf("new allocator: %v (floor == high-water is the healthy shape)", err)
	}
	if got := mustAllocate(t, a2); got != 1004 {
		t.Fatalf("issue = %d, want 1004 (counter continues from the persisted high-water)", got)
	}
}

// --- 高水位回退 → 冻结 + typed 错误 ---

// TestAllocatorHighWaterBelowLedgerFreezes: the counter is rewound below
// the ledger's max with the floor mirror reset alongside it — the second
// reconciliation channel (ledger max, not floor) must catch it.
func TestAllocatorHighWaterBelowLedgerFreezes(t *testing.T) {
	ctx := context.Background()
	path := allocatorDBPath(t)
	reserved := AllocatorConfig{Reserved: []IDRange{{Low: 0, High: 1000}}}

	db1 := openControlDBAt(t, path, true)
	a1, err := NewAllocator(ctx, db1, reserved)
	if err != nil {
		t.Fatalf("new allocator: %v", err)
	}
	mustAllocate(t, a1) // 1001
	mustAllocate(t, a1) // 1002
	if err := db1.Close(); err != nil {
		t.Fatalf("close process 1: %v", err)
	}
	// 人为把持久高水位调小: counter AND floor both rewound; the ledger
	// (1001, 1002) is the surviving second fact.
	db2 := openControlDBAt(t, path, false)
	setAllocatorCounter(t, db2, 5, 5)
	if err := db2.Close(); err != nil {
		t.Fatalf("close rollback: %v", err)
	}

	db3 := openControlDBAt(t, path, false)
	a3, err := NewAllocator(ctx, db3, reserved)
	if !errs.Is(err, CodeAllocatorFrozen) {
		t.Fatalf("new allocator error = %v, want typed %s", err, CodeAllocatorFrozen)
	}
	if a3 == nil {
		t.Fatal("a frozen database must still return a usable (frozen) allocator")
	}
	st, _ := a3.State(ctx)
	if !st.Frozen || !strings.Contains(st.Reason, FreezeReasonLedgerGap) {
		t.Fatalf("state = %+v, want frozen with a %s reason", st, FreezeReasonLedgerGap)
	}
	if _, err := a3.Allocate(ctx); !errs.Is(err, CodeAllocatorFrozen) {
		t.Fatalf("allocate on frozen ledger-regressed state = %v, want typed %s", err, CodeAllocatorFrozen)
	}
	// 不静默重发: 5..1000 区间没有新行(预留段),1001/1002 没有重复行。
	var dups int
	if err := db3.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM id_allocations WHERE numeric_id IN (1001, 1002)`).Scan(&dups)
	}); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	if dups != 2 {
		t.Fatalf("ledger carries %d rows for 1001/1002, want exactly 2 (no reissue)", dups)
	}
}

// --- 墓碑永不复用 ---

// TestAllocatorTombstoneNeverReused: a released (tombstoned) number is
// skipped forever, an externally claimed (imported) number above the
// frontier raises the frontier so allocation continues past it without
// ever issuing the claimed number, and tombstoning is idempotent (the
// first reason stands).
func TestAllocatorTombstoneNeverReused(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	a, err := NewAllocator(ctx, db, AllocatorConfig{Reserved: []IDRange{{Low: 0, High: 1000}}})
	if err != nil {
		t.Fatalf("new allocator: %v", err)
	}
	if got := mustAllocate(t, a); got != 1001 {
		t.Fatalf("issue = %d, want 1001", got)
	}
	if got := mustAllocate(t, a); got != 1002 {
		t.Fatalf("issue = %d, want 1002", got)
	}

	// 释放已发号:分配本身已留永久台账行,下一个号跳过已发号。
	if got := mustAllocate(t, a); got == 1001 || got == 1002 {
		t.Fatalf("issue = %d, want a fresh number (issued numbers are consumed forever)", got)
	} else if got != 1003 {
		t.Fatalf("issue = %d, want 1003 (sequence continues past the issued 1001/1002)", got)
	}

	// 外部认领高于前沿的号:前沿抬过它,分配从其后继续,永不发出它。
	if err := a.TombstoneID(ctx, 1006, AllocationImported); err != nil {
		t.Fatalf("import 1006: %v", err)
	}
	if got := mustAllocate(t, a); got != 1007 {
		t.Fatalf("issue = %d, want 1007 (frontier raised past the imported 1006; 1004/1005 burned)", got)
	}
	if err := a.TombstoneID(ctx, 1003, AllocationTombstoned); err != nil {
		t.Fatalf("tombstone 1003: %v", err)
	}
	if got := mustAllocate(t, a); got == 1003 {
		t.Fatal("allocation re-issued the tombstoned number 1003")
	}

	// 幂等: 重复墓碑保留首个 reason(IMPORTED 先记录,后续 TOMBSTONED 不覆盖)。
	if err := a.TombstoneID(ctx, 1006, AllocationTombstoned); err != nil {
		t.Fatalf("re-tombstone 1006: %v", err)
	}
	var reason string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT reason FROM id_allocations WHERE numeric_id = 1006`).Scan(&reason)
	}); err != nil {
		t.Fatalf("read tombstone reason: %v", err)
	}
	if reason != AllocationImported {
		t.Fatalf("ledger reason = %q, want %q (first record stands)", reason, AllocationImported)
	}

	// 参数面: 负数与非法 reason 是 typed SCHEMA_INVALID。
	if err := a.TombstoneID(ctx, -1, AllocationTombstoned); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative id error = %v, want SCHEMA_INVALID", err)
	}
	if err := a.TombstoneID(ctx, 50, AllocationAllocated); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("ALLOCATED-as-tombstone error = %v, want SCHEMA_INVALID", err)
	}
}

// --- 预留段 ---

// TestAllocatorReservedRangeSkipped: a mid-sequence reservation burns the
// numbers inside it — allocation jumps 1002 → 1007, never issuing 1003
// through 1006.
func TestAllocatorReservedRangeSkipped(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	a, err := NewAllocator(ctx, db, AllocatorConfig{Reserved: []IDRange{
		{Low: 0, High: 1000},
		{Low: 1003, High: 1006},
	}})
	if err != nil {
		t.Fatalf("new allocator: %v", err)
	}
	want := []int64{1001, 1002, 1007, 1008}
	for i, w := range want {
		if got := mustAllocate(t, a); got != w {
			t.Fatalf("issue %d = %d, want %d (reserved [1003,1006] must be skipped)", i, got, w)
		}
	}
	var inRange int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM id_allocations WHERE numeric_id BETWEEN 1003 AND 1006`).Scan(&inRange)
	}); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	if inRange != 0 {
		t.Fatalf("ledger carries %d reserved-range rows; reserved numbers must never be issued", inRange)
	}
}

// TestAllocatorConfigValidation pins the constructor's configuration
// refusals: negative bounds, inverted ranges and overlaps are typed
// SCHEMA_INVALID (a doubled reservation is a wiring bug, not a silent
// merge), while adjacent ranges merge cleanly.
func TestAllocatorConfigValidation(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)

	cases := []struct {
		name  string
		rnges []IDRange
	}{
		{"overlap", []IDRange{{Low: 0, High: 1000}, {Low: 500, High: 600}}},
		{"inverted", []IDRange{{Low: 100, High: 50}}},
		{"negative", []IDRange{{Low: -1, High: 10}}},
	}
	for _, tc := range cases {
		if _, err := NewAllocator(ctx, db, AllocatorConfig{Reserved: tc.rnges}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: NewAllocator error = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}

	// Adjacent ranges merge: [0,1000]+[1001,1050] behaves as [0,1050].
	a, err := NewAllocator(ctx, db, AllocatorConfig{Reserved: []IDRange{
		{Low: 1001, High: 1050},
		{Low: 0, High: 1000},
	}})
	if err != nil {
		t.Fatalf("adjacent ranges must merge: %v", err)
	}
	if got := mustAllocate(t, a); got != 1051 {
		t.Fatalf("first issue = %d, want 1051 (merged reservation [0,1050])", got)
	}
}

// --- UID/GID 永不撞号 ---

// TestAllocatorUIDGIDConcurrentNoCollision is the acceptance proof for
// kind-blind safety under concurrency: 16 goroutines share one allocator
// (UID 与 GID 消费同一序列——分配器 API 没有 kind 参数,这就是 kind-blind
// 的证据). Every id handed out is unique, none lands in the reserved
// range, and the sequence is dense above the reservation. Run under -race.
func TestAllocatorUIDGIDConcurrentNoCollision(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	a, err := NewAllocator(ctx, db, AllocatorConfig{Reserved: []IDRange{{Low: 0, High: 1000}}})
	if err != nil {
		t.Fatalf("new allocator: %v", err)
	}

	const workers, perWorker = 16, 8
	const total = workers * perWorker
	ids := make([]int64, total)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				id, err := a.Allocate(ctx)
				if err != nil {
					t.Errorf("worker %d allocate %d: %v", w, i, err)
					return
				}
				ids[w*perWorker+i] = id
			}
		}(w)
	}
	wg.Wait()

	seen := make(map[int64]bool, total)
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("duplicate id %d issued (UID/GID collision: every number must be handed out exactly once)", id)
		}
		seen[id] = true
		if id <= 1000 {
			t.Fatalf("id %d landed in the reserved range [0,1000]", id)
		}
	}
	st, err := a.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if st.Frozen {
		t.Fatalf("concurrent allocation tripped the freeze: %+v", st)
	}
	if st.HighWater != 1000+total || st.LedgerMax != 1000+total {
		t.Fatalf("state = %+v, want high_water=ledger_max=%d (dense sequence above the reservation)",
			st, 1000+total)
	}
	var ledgerRows int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM id_allocations`).Scan(&ledgerRows)
	}); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	if ledgerRows != total {
		t.Fatalf("ledger has %d rows, want %d (one row per issued number)", ledgerRows, total)
	}
}

// --- 错误码注册 ---

// TestAllocatorErrorCodeWired pins the errs registration contract: the
// code has its status/retry mapping (Validate passes with identity
// imported) and the frozen refusal carries it.
func TestAllocatorErrorCodeWired(t *testing.T) {
	if got := CodeAllocatorFrozen.HTTPStatus(); got != 503 {
		t.Fatalf("ALLOCATOR_FROZEN status = %d, want 503", got)
	}
	if got := CodeAllocatorFrozen.RetryClass(); got != errs.Blocked {
		t.Fatalf("ALLOCATOR_FROZEN retry = %q, want BLOCKED (waiting alone never heals)", got)
	}
	if err := errs.Validate(); err != nil {
		t.Fatalf("errs.Validate with identity imported: %v", err)
	}
}
