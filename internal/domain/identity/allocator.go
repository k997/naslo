package identity

// 数字身份分配器(naslo-cvq,docs/architecture.md §6.1、
// docs/lessons/persistence.md §4):NAS-managed UID/GID 的单调号分配。
// 自旧仓 Nexora internal/domains/identity/allocator.go 搬运重命名
// (docs/reusable-code.md #6:高水位+墓碑+地板),按 naslo 单库模型简化
// (§4:「新项目单库时简化为:restore 后自检(高水位 < max(已分配) 即
// 冻结并告警)」),旧仓 floor 场景测试移植为 allocator_test.go 验收证据。
//
// 五条纪律:
//   - 单调高水位:计数器是 id_allocator_state.high_water,每次分配在
//     同一写事务内 UPDATE ... high_water = high_water + 1 ... RETURNING
//     (docs/lessons/persistence.md §4)。回滚烧掉的号直接消失(单调性
//     允许空洞);同进程内严格递增由单写事务序列化保证;
//   - 墓碑永不复用:发出的号在 id_allocations 台账留永久行(单表,
//     不做通用回收池);分配跳过台账上已存在的号,「释放」主体也不
//     删台账行,已发号永不重发;
//   - 预留段:构造时声明保留区间(如系统账号段 [0,1000]),分配器
//     永不发出区间内的号(分配经过即烧号);
//   - kind-blind:UID 与 GID 共用同一分配机制与同一序列——API 没有
//     kind 参数,一个共享前沿保证每个号全进程只发一次,UID 与 GID
//     永不撞号(旧仓「探测 kind-blind」裁决的 naslo 形态);
//   - 外部地板对账:high_water 是分配前沿,floor 是持久化的「已发出
//     最大号」镜像(D-21 第二事实源,单调计数器的对账锚)。restore
//     场景(新进程打开同一库、内存状态归零)构造自检:
//     floor > high_water 或 MAX(id_allocations) > high_water 即高水位
//     被回退——连续性无法证明,粘滞冻结并返回 typed ALLOCATOR_FROZEN,
//     绝不静默重发(诚实降级,拒绝 fail-open,docs/lessons 原则 5)。
//     冻结与观察在同一写事务内落盘:后续打开的进程看到同一冻结状态。
//
// 昂贵计算不进写事务(§3):本表面只有行级 SQL。时间戳 jsonx 定宽
// UTC;写后 RowsAffected 两段式。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// CodeAllocatorFrozen extends the wire vocabulary: numeric-id allocation is
// frozen because the allocator's continuity cannot be proven (a restored or
// rolled-back database whose high-water sits below its own floor mirror or
// allocation ledger). Frozen is sticky; the wire answer is 503 + BLOCKED —
// waiting alone never heals it, a human recovery decision does
// (docs/lessons/persistence.md §4, D-21; 原则 5/6: typed 拒绝、不做无望重试).
const CodeAllocatorFrozen errs.Code = "ALLOCATOR_FROZEN"

// Freeze reason vocabulary: machine-comparable prefixes recorded in
// id_allocator_state.freeze_reason.
const (
	// FreezeReasonFloorRegression: persisted floor (已发出最大号的镜像)
	// exceeds the stored high-water — the counter was rewound (restore of
	// an older snapshot over a newer ledger).
	FreezeReasonFloorRegression = "HIGH_WATER_BELOW_FLOOR"
	// FreezeReasonLedgerGap: the allocation ledger's max exceeds the
	// stored high-water — numbers were handed out that the counter has
	// forgotten (the D-21 reissue shape: dave gets carol's number).
	FreezeReasonLedgerGap = "HIGH_WATER_BELOW_LEDGER"
)

func init() {
	errs.Declare(CodeAllocatorFrozen)
	errs.Define(CodeAllocatorFrozen, 503, errs.Blocked)
}

// allocatorFrozen builds the typed refusal.
func allocatorFrozen(reason string) error {
	return errs.E(CodeAllocatorFrozen,
		"identity: numeric id allocation is frozen: allocator continuity is unproven",
		"freezeReason", reason)
}

// IDRange is a closed integer interval [Low, High] used for reserved
// ranges. Reserved numbers are never issued by the allocator.
type IDRange struct {
	Low  int64
	High int64
}

// AllocatorConfig configures NewAllocator.
type AllocatorConfig struct {
	// Reserved declares intervals the allocator never issues (e.g. the
	// host/system account range [0,1000]). Ranges must be non-negative,
	// Low <= High, and pairwise non-overlapping; New normalizes them to
	// sorted, merged, disjoint order.
	Reserved []IDRange
}

// Allocation ledger reason vocabulary (id_allocations.reason CHECK in
// migrations v006). ALLOCATED is minted by Allocate; the other three are
// declared through TombstoneID for numbers consumed outside the counter.
const (
	AllocationAllocated  = "ALLOCATED"
	AllocationTombstoned = "TOMBSTONED"
	AllocationImported   = "IMPORTED"
	AllocationHistoryGap = "HISTORY_GAP"
)

var tombstoneReasons = map[string]bool{
	AllocationTombstoned: true,
	AllocationImported:   true,
	AllocationHistoryGap: true,
}

// Allocator mints NAS-managed numeric ids (UID and GID share one sequence,
// kind-blind). It is safe for concurrent use: every allocation runs in its
// own write transaction (the control database's single writer serializes
// them), and the in-memory frozen latch is mutex-guarded.
type Allocator struct {
	db       ControlDB
	reserved []IDRange // normalized: sorted, disjoint, non-overlapping

	mu           sync.Mutex
	frozen       bool
	freezeReason string
}

// NewAllocator loads the allocator against an existing control database
// (schema ≥ v006) and performs the post-restore self-check
// (docs/lessons/persistence.md §4): the persisted floor mirror and the
// allocation ledger's max are reconciled against the stored high-water.
// A regressed high-water (floor > high_water, or ledger max > high_water)
// is persisted as a sticky freeze and reported as typed ALLOCATOR_FROZEN
// — allocation never silently re-issues a number the database already
// handed out.
//
// A database that is already frozen returns a usable (frozen) allocator
// AND the typed error: boot wiring is expected to observe State and alarm
// before serving (旧仓 boot admission 的 naslo 形态), and the allocator
// refuses every allocation. A clean database returns a nil error.
func NewAllocator(ctx context.Context, db ControlDB, cfg AllocatorConfig) (*Allocator, error) {
	reserved, err := normalizeRanges(cfg.Reserved)
	if err != nil {
		return nil, err
	}
	a := &Allocator{db: db, reserved: reserved}

	var hw, floor, ledgerMax int64
	var dbReason string
	var frozen int64
	err = db.Read(ctx, func(q sqlite.Querier) error {
		queries := opdb.New(sqlite.ReadOnly{Querier: q})
		state, err := queries.GetAllocatorState(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return errsInternal("identity: allocator state row missing; migration v006 not applied")
		}
		if err != nil {
			return fmt.Errorf("identity: read allocator state: %w", err)
		}
		hw, floor, frozen, dbReason = state.HighWater, state.Floor, state.Frozen, state.FreezeReason
		ledgerMax, err = queries.GetAllocatorLedgerMax(ctx)
		if err != nil {
			return fmt.Errorf("identity: read allocation ledger max: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if frozen == 1 {
		a.setFrozen(dbReason)
		return a, allocatorFrozen(dbReason)
	}
	if floor > hw || ledgerMax > hw {
		reason := regressionReason(hw, floor, ledgerMax)
		if err := a.persistFreeze(ctx, reason); err != nil {
			return nil, err
		}
		a.setFrozen(reason)
		return a, allocatorFrozen(reason)
	}
	return a, nil
}

// Allocate issues the next numeric id: high_water advances atomically
// (UPDATE ... + 1 ... RETURNING, 同事务), the drawn number is burned if
// it lands in a reserved range or is already consumed in the ledger, and
// the issued number is recorded as an ALLOCATED ledger row so it can
// never be handed out again. Every number (uid or gid, kind-blind) comes
// from this one sequence, so a UID and a GID can never share a value.
//
// On a database whose persisted state is (or becomes) frozen, Allocate
// refuses with typed ALLOCATOR_FROZEN and allocates nothing.
func (a *Allocator) Allocate(ctx context.Context) (int64, error) {
	if reason, frozen := a.frozenStatus(); frozen {
		return 0, allocatorFrozen(reason)
	}

	var issued int64
	var sawFrozen bool
	var frozenReason string
	err := a.db.Mutate(ctx, func(tx *sql.Tx) error {
		var hw, floor int64
		var frozen int64
		var dbReason string
		queries := opdb.New(tx)
		state, err := queries.GetAllocatorState(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return errsInternal("identity: allocator state row missing; migration v006 not applied")
		}
		if err != nil {
			return fmt.Errorf("identity: read allocator state: %w", err)
		}
		hw, floor, frozen, dbReason = state.HighWater, state.Floor, state.Frozen, state.FreezeReason
		if frozen == 1 {
			sawFrozen, frozenReason = true, dbReason
			return nil // read-only path: nothing to commit
		}

		// 第二事实源对账(§4/D-21):the ledger's max is allocation
		// history the counter must have absorbed; the floor mirror is
		// the counter's own high-water watermark from the last allocation.
		// Either exceeding the stored high-water means the counter was
		// rewound (restore over an older snapshot) — freeze, never reissue.
		var ledgerMax int64
		ledgerMax, err = queries.GetAllocatorLedgerMax(ctx)
		if err != nil {
			return fmt.Errorf("identity: read allocation ledger max: %w", err)
		}
		if floor > hw || ledgerMax > hw {
			reason := regressionReason(hw, floor, ledgerMax)
			if err := freezeTx(ctx, tx, reason); err != nil {
				return err
			}
			sawFrozen, frozenReason = true, reason
			return nil // commit the freeze; refuse the allocation
		}

		// Draw: advance the frontier one step per probe. Reserved and
		// already-consumed numbers are burned (the frontier skips them;
		// holes are legal, reuse is not). The bounded skip guards
		// against a pathological reserved configuration, not against
		// normal operation.
		const maxSkips = 1 << 20
		candidate := hw
		for skips := 0; skips < maxSkips; skips++ {
			if hw >= math.MaxInt64 {
				return errsInternal("identity: allocator high-water exhausted")
			}
			candidate, err = queries.AdvanceAllocatorHighWater(ctx)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return errsInternal("identity: allocator state row missing; migration v006 not applied")
				}
				return fmt.Errorf("identity: advance high-water: %w", err)
			}
			hw = candidate
			observed, err := queries.GetAllocatorState(ctx)
			if errors.Is(err, sql.ErrNoRows) {
				return errsInternal("identity: allocator state row missing; migration v006 not applied")
			}
			if err != nil {
				return fmt.Errorf("identity: observe advanced high-water: %w", err)
			}
			if observed.HighWater != candidate || observed.Floor < candidate {
				return errsInternal(fmt.Sprintf(
					"identity: allocator advance observed high_water=%d floor=%d, want high_water=%d floor >= %d",
					observed.HighWater, observed.Floor, candidate, candidate))
			}
			if a.isReserved(candidate) {
				continue
			}
			_, err = queries.GetAllocatorID(ctx, candidate)
			if err == nil {
				continue // consumed number: skip forever
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("identity: probe allocation ledger: %w", err)
			}
			break
		}
		if a.isReserved(candidate) {
			return errsInternal(fmt.Sprintf(
				"identity: allocator skip budget exhausted (reserved ranges cover the remaining space, high-water %d)", hw))
		}

		n, err := queries.InsertAllocatedID(ctx, opdb.InsertAllocatedIDParams{
			NumericID: candidate,
			CreatedAt: jsonx.FormatTime(time.Now()),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("identity: ledger insert affected %d rows, want 1", n))
		}
		storedReason, err := queries.GetAllocatorIDReason(ctx, candidate)
		if err != nil {
			return fmt.Errorf("identity: observe allocation ledger insert: %w", err)
		}
		if storedReason != AllocationAllocated {
			return errsInternal(fmt.Sprintf("identity: allocation ledger reason is %q, want %q", storedReason, AllocationAllocated))
		}
		issued = candidate
		return nil
	})
	if err != nil {
		return 0, err
	}
	if sawFrozen {
		a.setFrozen(frozenReason)
		return 0, allocatorFrozen(frozenReason)
	}
	return issued, nil
}

// TombstoneID permanently records a numeric id as consumed outside the
// counter — a reclaimed number being retired (TOMBSTONED) or an external
// id claimed against future collision (IMPORTED / HISTORY_GAP). The
// allocator will never issue it again. Idempotent: re-tombstoning an
// existing number keeps its first record (the ledger row outlives every
// principal row, so a tombstone's reason is the original decision).
// A number above the frontier raises the frontier and the floor: the
// high-water must cover every consumed number, or the ledger's max would
// look like a regression to the next allocator.
func (a *Allocator) TombstoneID(ctx context.Context, id int64, reason string) error {
	if id < 0 {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("identity: numeric id %d is negative", id), "field", "id")
	}
	if !tombstoneReasons[reason] {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("identity: allocation reason %q is not a tombstone reason (TOMBSTONED/IMPORTED/HISTORY_GAP)", reason),
			"field", "reason")
	}
	return a.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		priorReason, priorErr := queries.GetAllocatorIDReason(ctx, id)
		hadPrior := priorErr == nil
		if priorErr != nil && !errors.Is(priorErr, sql.ErrNoRows) {
			return fmt.Errorf("identity: read existing tombstone: %w", priorErr)
		}
		n, err := queries.InsertTombstoneIDIfAbsent(ctx, opdb.InsertTombstoneIDIfAbsentParams{
			NumericID: id,
			Reason:    reason,
			CreatedAt: jsonx.FormatTime(time.Now()),
		})
		if err != nil {
			return fmt.Errorf("identity: tombstone numeric id: %w", err)
		}
		if n > 1 {
			return errsInternal(fmt.Sprintf("identity: tombstone insert affected %d rows, want 0 or 1", n))
		}
		storedReason, err := queries.GetAllocatorIDReason(ctx, id)
		if err != nil {
			return fmt.Errorf("identity: observe tombstone ledger row: %w", err)
		}
		if (n == 1 && storedReason != reason) || (hadPrior && storedReason != priorReason) {
			expectedReason := reason
			if hadPrior {
				expectedReason = priorReason
			}
			return errsInternal(fmt.Sprintf("identity: tombstone reason observed as %q, want first reason %q", storedReason, expectedReason))
		}
		// n == 0: already recorded — idempotent, first reason stands.
		// Raise the frontier (and the floor mirror) over the consumed
		// number so allocation continues past it.
		n, err = queries.RaiseAllocatorHighWaterForTombstone(ctx, id)
		if err != nil {
			return fmt.Errorf("identity: raise high-water for tombstone: %w", err)
		}
		if n != 1 {
			return errsInternal("identity: allocator state row missing; migration v006 not applied")
		}
		state, err := queries.GetAllocatorState(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return errsInternal("identity: allocator state row missing; migration v006 not applied")
		}
		if err != nil {
			return fmt.Errorf("identity: observe tombstone high-water: %w", err)
		}
		if state.HighWater < id || state.Floor < id {
			return errsInternal(fmt.Sprintf("identity: tombstone high-water observed high_water=%d floor=%d, want both >= %d", state.HighWater, state.Floor, id))
		}
		return nil
	})
}

// AllocatorState is the allocator's persisted facts for status/audit
// (mirrors the old repo's AllocatorState surface).
type AllocatorState struct {
	HighWater int64
	// Floor is the persisted mirror of the highest number ever issued —
	// the monotonic counter's second source of truth.
	Floor int64
	// LedgerMax is the allocation ledger's highest consumed number
	// (0 when the ledger is empty).
	LedgerMax int64
	Frozen    bool
	// Reason is the recorded freeze reason; empty when not frozen.
	Reason string
}

// State reports the allocator's persisted state (read side). It reflects
// the database, not the in-memory latch, so it reads the same from any
// process opening the same file.
func (a *Allocator) State(ctx context.Context) (AllocatorState, error) {
	var s AllocatorState
	err := a.db.Read(ctx, func(q sqlite.Querier) error {
		queries := opdb.New(sqlite.ReadOnly{Querier: q})
		state, err := queries.GetAllocatorState(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return errsInternal("identity: allocator state row missing; migration v006 not applied")
		}
		if err != nil {
			return fmt.Errorf("identity: read allocator state: %w", err)
		}
		s.HighWater, s.Floor = state.HighWater, state.Floor
		s.Frozen, s.Reason = state.Frozen == 1, state.FreezeReason
		s.LedgerMax, err = queries.GetAllocatorLedgerMax(ctx)
		return err
	})
	if err != nil {
		return AllocatorState{}, err
	}
	return s, nil
}

// isReserved reports whether id falls in a normalized reserved interval.
// The slice is tiny (constructor-declared), so a linear scan over the
// sorted ranges is the right shape.
func (a *Allocator) isReserved(id int64) bool {
	for _, r := range a.reserved {
		if id < r.Low {
			break
		}
		if id <= r.High {
			return true
		}
	}
	return false
}

func (a *Allocator) setFrozen(reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.frozen = true
	if a.freezeReason == "" {
		a.freezeReason = reason
	}
}

func (a *Allocator) frozenStatus() (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.freezeReason, a.frozen
}

// persistFreeze writes the sticky freeze in its own write transaction
// (used by the constructor's self-check, where there is no allocation
// transaction to join).
func (a *Allocator) persistFreeze(ctx context.Context, reason string) error {
	return a.db.Mutate(ctx, func(tx *sql.Tx) error {
		return freezeTx(ctx, tx, reason)
	})
}

// freezeTx stamps frozen=1 with the reason inside the caller's
// transaction. RowsAffected 两段式: the singleton row is the allocator's
// own state, a 0-row update is an invariant violation (missing seed row),
// never a silent success.
func freezeTx(ctx context.Context, tx *sql.Tx, reason string) error {
	queries := opdb.New(tx)
	n, err := queries.FreezeAllocator(ctx, reason)
	if err != nil {
		return fmt.Errorf("identity: persist allocator freeze: %w", err)
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("identity: allocator freeze update affected %d rows, want 1", n))
	}
	state, err := queries.GetAllocatorState(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return errsInternal("identity: allocator state row missing; migration v006 not applied")
	}
	if err != nil {
		return fmt.Errorf("identity: observe allocator freeze: %w", err)
	}
	if state.Frozen != 1 || state.FreezeReason != reason {
		return errsInternal(fmt.Sprintf("identity: allocator freeze observed frozen=%d reason=%q, want frozen=1 reason=%q", state.Frozen, state.FreezeReason, reason))
	}
	return nil
}

// regressionReason renders the machine-comparable freeze reason for a
// high-water that sits below its second source of truth.
func regressionReason(hw, floor, ledgerMax int64) string {
	if floor > hw {
		return fmt.Sprintf("%s: high_water=%d floor=%d ledger_max=%d",
			FreezeReasonFloorRegression, hw, floor, ledgerMax)
	}
	return fmt.Sprintf("%s: high_water=%d floor=%d ledger_max=%d",
		FreezeReasonLedgerGap, hw, floor, ledgerMax)
}

// normalizeRanges validates and sorts reserved ranges: non-negative,
// Low <= High, pairwise disjoint (adjacent ranges merge). Overlaps are
// rejected as a configuration bug — a silently doubled reservation hides
// a wiring mistake, and the allocator's job is to refuse, not to guess.
func normalizeRanges(in []IDRange) ([]IDRange, error) {
	ranges := make([]IDRange, len(in))
	copy(ranges, in)
	for _, r := range ranges {
		if r.Low < 0 {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("identity: reserved range [%d,%d] starts below zero", r.Low, r.High),
				"field", "reserved")
		}
		if r.Low > r.High {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("identity: reserved range [%d,%d] is inverted (low > high)", r.Low, r.High),
				"field", "reserved")
		}
	}
	sort.Slice(ranges, func(i, j int) bool {
		if ranges[i].Low != ranges[j].Low {
			return ranges[i].Low < ranges[j].Low
		}
		return ranges[i].High < ranges[j].High
	})
	var out []IDRange
	for _, r := range ranges {
		if len(out) > 0 {
			last := &out[len(out)-1]
			switch {
			case r.Low <= last.High:
				return nil, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("identity: reserved ranges [%d,%d] and [%d,%d] overlap",
						last.Low, last.High, r.Low, r.High),
					"field", "reserved")
			case r.Low <= last.High+1:
				r.Low = last.Low // adjacent: merge
				out[len(out)-1] = r
				continue
			}
		}
		out = append(out, r)
	}
	return out, nil
}
