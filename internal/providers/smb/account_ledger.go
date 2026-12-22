package smb

// AccountLedger — 账号供给的代次门持久化(naslo-f7k.3;NX-0048 的门面,
// docs/audit/nexora/reports/adapters-a.md:76/134/186-192)。
// naslo-eo2 起落控制库 v024 smb_account_gates 表——旧版独立 JSON 文件是
// 架构 §1「SQLite 是唯一控制面数据库」/§9「控制面不分库」下的第二控制
// 面持久态,自带原子写/读改写协议与单库纪律重复;文件互斥 + 文件锁 CAS
// 双协议由 sqlite 写事务取代(迁移侧裁决见 migrations/v024 文件头)。
//
// 记录 per-uid {state, generation, updatedAt}:
//
//	placeholder  占位供给写入过(随机凭据,无人知道)
//	established  显式建立写入过(调用方递入的真实凭据)
//	uncertain    凭据写入结局不可证(EXEC_UNCERTAIN)——fail-closed 记录:
//	             一个可能已建立而未证明的凭据必须挡住占位覆盖(宁拒勿毁)
//
// 门语义(读侧在 sync.go):占位供给在 established/uncertain 前 typed 拒绝;
// 显式建立不受门拦(用户主动重置密码是意图,不是事故)。代次在每次被记账
// 的写腿上 +1——单调,永不回退。
//
// sqlite 依赖形状(选型与依据):本包声明消费侧窄接口 ControlDB(Mutate/
// Read 两方法,*sqlite.DB 满足,装配注入)而不是直接消费 *sqlite.DB 具体类
// ——与 identity/storage/sharing/system/apps 各域的 ControlDB 同一模式
// (internal/domain/identity/principal.go:33、secret_store.go 文件头):依赖
// 收敛到方法集,smb 测试可注入替身,生产装配形状由文件尾的编译期断言钉死。
// providers 不 import api 是唯一硬禁(archtest (c));platform/mount 消费
// internal/sqlite 的绿例(dependency_test.go TestViolationRedExamples)钉死
// provider 面消费 sqlite 适配器合法。
//
// 并发模型(旧文件互斥 + 读改写被 sqlite 事务取代):Record 的读-改-写
// 在单一 BEGIN IMMEDIATE 写事务内完成——同 uid 并发记账被写事务串行,
// 跨 uid 并发互不丢更新(单写者池保证);跨进程双写同样安全(busy_timeout
// 排队)。每账号互斥(per-account mutex,sync.go accountLocks)继续由调用
// 方持有:它串行的是「查门→宿主写腿→记账」整个窗口,不是账本行——账本
// 事务只保证行级一致,保证不了 smbpasswd 效应窗。CAS(UPDATE ... WHERE
// generation = prevGen)保留为 SQL 谓词:即使调用方丢了锁,失配的 prevGen
// 也写不进去。
//
// 秘密卫生:账本只存状态与代次,**永不携带任何凭据材料**(sync_test.go 的
// 表内容扫描 + 阳性对照钉死;旧面是文件字节扫描,迁移后等价物是表内容
// 扫描)。updatedAt 与行结构是唯一内容。
//
// 失败语义:Lookup 缺失行 = 诚实「未记录」(present=false,nil),不是错误;
// 任何读失败(池关闭、表缺席、驱动故障)或行损坏 = typed 拒绝 fail-closed
// ——门回答「未知」,未知门拒绝一切凭据写(adapters-a.md:124:给不了持久
// 门状态的凭据变更不许跑)。已带稳定错误码的失败(如 SERVER_BUSY)原样
// 上抛保留可重试性;其余归 typed INTERNAL。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// AccountState 是账本里的账号门态(三值封闭,表的 CHECK 同源)。
type AccountState string

const (
	AccountPlaceholder AccountState = "placeholder"
	AccountEstablished AccountState = "established"
	AccountUncertain   AccountState = "uncertain"
	AccountDisabled    AccountState = "disabled"
	AccountWithdrawn   AccountState = "withdrawn"
)

// AccountOperation is the persistent SMB effect intent. An UNCERTAIN outcome
// with a non-empty operation means the host effect has not yet been observed
// and settled after its durable intent was written.
type AccountOperation string

const (
	AccountOperationSupply   AccountOperation = "SUPPLY"
	AccountOperationReset    AccountOperation = "RESET"
	AccountOperationDisable  AccountOperation = "DISABLE"
	AccountOperationEnable   AccountOperation = "ENABLE"
	AccountOperationWithdraw AccountOperation = "WITHDRAW"
)

type AccountOutcome string

const (
	AccountOutcomeSucceeded AccountOutcome = "SUCCEEDED"
	AccountOutcomeFailed    AccountOutcome = "FAILED"
	AccountOutcomeUncertain AccountOutcome = "UNCERTAIN"
)

type AccountEffect struct {
	State           AccountState
	Generation      int64
	Operation       AccountOperation
	Outcome         AccountOutcome
	Detail          string
	PreviousState   AccountState
	PreviousPresent bool
}

// AccountBlocksPlaceholder 报告该门态是否挡住占位供给:已建立(真实凭据)
// 与不确定(可能已建立)都挡;占位态与未记录不挡。
func AccountBlocksPlaceholder(st AccountState, present bool) bool {
	if !present {
		return false
	}
	return st == AccountEstablished || st == AccountDisabled || st == AccountUncertain
}

// ControlDB is the persistence surface the ledger consumes: the consumer-side
// small interface matching the control database's Mutate/Read (naslo/
// internal/sqlite.DB satisfies it; the assembly injects it). The raw query
// surface inside a transaction is sqlite.Querier.
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// The production wiring shape: the assembly injects the opened control
// database. Compile-time pinned so the interface can never silently drift
// from the adapter's method set.
var _ ControlDB = (*sqlite.DB)(nil)

// AccountLedger is the per-uid generation gate over the control database
// (v024 smb_account_gates). Construct once per process at assembly.
type AccountLedger struct {
	db  ControlDB
	now func() time.Time
}

// NewAccountLedger builds the ledger over an injected control database. A
// nil database is a programmer bug and panics here (the executil.Register
// posture: assembly mistakes fail loudly, never drift silently).
func NewAccountLedger(db ControlDB) *AccountLedger {
	if db == nil {
		panic("smb: account ledger requires a control database — a nil ledger cannot answer the gate")
	}
	return &AccountLedger{db: db, now: time.Now}
}

// Lookup returns the gate's current record for uid. present=false (missing
// row) is the honest "nothing recorded yet", not an error. Any READ failure
// is a typed error: the gate's answer is then "unknown", and an unknown gate
// refuses every credential write (fail-closed).
func (l *AccountLedger) Lookup(ctx context.Context, uid int64) (state AccountState, generation int64, present bool, err error) {
	err = l.db.Read(ctx, func(q sqlite.Querier) error {
		row, scanErr := opdb.New(sqlite.ReadOnly{Querier: q}).GetSMBAccountGateEffect(ctx, uid)
		switch {
		case errors.Is(scanErr, sql.ErrNoRows):
			return nil // 未记录:门上没有这一行,诚实作答,不是错误。
		case scanErr != nil:
			return scanErr
		}
		state, generation, present = AccountState(row.State), row.Generation, true
		// A failed first-time operation leaves a durable terminal record for
		// diagnostics, while the credential gate correctly remains logically
		// empty and therefore permits a later explicit supply.
		if row.Outcome == string(AccountOutcomeFailed) && row.PreviousPresent == 0 {
			state, present = "", false
		}
		return nil
	})
	if err != nil {
		return "", 0, false, gateRefusal("lookup", err)
	}
	return state, generation, present, nil
}

// Effect reads the full gate row, including any outstanding durable intent.
func (l *AccountLedger) Effect(ctx context.Context, uid int64) (effect AccountEffect, present bool, err error) {
	err = l.db.Read(ctx, func(q sqlite.Querier) error {
		row, scanErr := opdb.New(sqlite.ReadOnly{Querier: q}).GetSMBAccountGateEffect(ctx, uid)
		switch {
		case errors.Is(scanErr, sql.ErrNoRows):
			return nil
		case scanErr != nil:
			return scanErr
		}
		effect = AccountEffect{
			State: AccountState(row.State), Generation: row.Generation,
			Operation: AccountOperation(row.Operation), Outcome: AccountOutcome(row.Outcome),
			Detail: row.Detail, PreviousState: AccountState(row.PreviousState),
			PreviousPresent: row.PreviousPresent != 0,
		}
		present = true
		return nil
	})
	if err != nil {
		return AccountEffect{}, false, gateRefusal("effect lookup", err)
	}
	return effect, present, nil
}

// BeginIntent persists the next generation before any host write. It refuses
// to replace an unresolved intent; callers must observe and settle it first.
func (l *AccountLedger) BeginIntent(ctx context.Context, uid int64, operation AccountOperation) (int64, error) {
	switch operation {
	case AccountOperationSupply, AccountOperationReset, AccountOperationDisable, AccountOperationEnable, AccountOperationWithdraw:
	default:
		return 0, errs.E(errs.CodeSchemaInvalid, "smb account ledger: unsupported effect operation", "operation", string(operation))
	}
	if uid <= 0 {
		return 0, errs.E(errs.CodeSchemaInvalid, "smb account ledger: uid must be a positive integer")
	}
	var generation int64
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		current, err := q.GetSMBAccountGateEffect(ctx, uid)
		rowExists := err == nil
		previousPresent := true
		var previousState AccountState
		switch {
		case errors.Is(err, sql.ErrNoRows):
			previousPresent = false
			err = nil
		case err != nil:
			return err
		default:
			if current.Outcome == string(AccountOutcomeUncertain) && current.Operation != "" {
				return errs.E(errs.CodeVersionConflict, fmt.Sprintf("smb account ledger: uid %d has unresolved %s generation %d; observe it before starting another effect", uid, current.Operation, current.Generation), "uid", strconv.FormatInt(uid, 10))
			}
			previousPresent = current.Outcome != string(AccountOutcomeFailed) || current.PreviousPresent != 0
			if previousPresent {
				previousState = AccountState(current.State)
			}
			generation = current.Generation + 1
		}
		if !rowExists {
			generation = 1
		}
		updated := jsonx.FormatTime(l.now())
		if rowExists {
			n, uerr := q.UpdateSMBAccountGateIntentCAS(ctx, opdb.UpdateSMBAccountGateIntentCASParams{
				Generation: generation, UpdatedAt: updated, Operation: string(operation),
				PreviousState: string(previousState), PreviousPresent: boolInt(previousPresent),
				Uid: uid, ExpectedGeneration: generation - 1,
			})
			if uerr != nil {
				return uerr
			}
			if n != 1 {
				return errs.E(errs.CodeVersionConflict, fmt.Sprintf("smb account ledger: begin intent affected %d rows", n), "uid", strconv.FormatInt(uid, 10))
			}
		} else {
			n, ierr := q.InsertSMBAccountGateIntent(ctx, opdb.InsertSMBAccountGateIntentParams{
				Uid: uid, Generation: generation, UpdatedAt: updated, Operation: string(operation),
				PreviousState: "", PreviousPresent: 0,
			})
			if ierr != nil {
				return ierr
			}
			if n != 1 {
				return errs.E(errs.CodeInternal, fmt.Sprintf("smb account ledger: insert intent affected %d rows", n))
			}
		}
		observed, err := q.GetSMBAccountGateEffect(ctx, uid)
		if err != nil {
			return err
		}
		if observed.Generation != generation || observed.Operation != string(operation) || observed.Outcome != string(AccountOutcomeUncertain) {
			return errs.E(errs.CodeInternal, "smb account ledger: durable effect intent failed readback")
		}
		return nil
	})
	if err != nil {
		return 0, gateRefusal("begin intent", err)
	}
	return generation, nil
}

// RetireObservedUncertain closes the pending marker only after the caller has
// re-observed the host state. The durable row keeps the UNCERTAIN outcome and
// diagnostic; a later explicit admin operation may start a new generation.
func (l *AccountLedger) RetireObservedUncertain(ctx context.Context, uid, generation int64, operation AccountOperation, detail string) error {
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		cur, err := q.GetSMBAccountGateEffect(ctx, uid)
		if err != nil {
			return err
		}
		if cur.Generation != generation || cur.Operation != string(operation) || cur.Outcome != string(AccountOutcomeUncertain) {
			return errs.E(errs.CodeVersionConflict, "smb account ledger: uncertain effect moved before observed retirement", "uid", strconv.FormatInt(uid, 10))
		}
		n, err := q.SettleSMBAccountGateIntentCAS(ctx, opdb.SettleSMBAccountGateIntentCASParams{
			State: cur.State, UpdatedAt: jsonx.FormatTime(l.now()), Operation: "",
			Outcome: string(AccountOutcomeUncertain), Detail: detail, Uid: uid, Generation: generation,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeVersionConflict, fmt.Sprintf("smb account ledger: observed retirement affected %d rows", n))
		}
		got, err := q.GetSMBAccountGateEffect(ctx, uid)
		if err != nil {
			return err
		}
		if got.Generation != generation || got.Operation != "" || got.Outcome != string(AccountOutcomeUncertain) || got.Detail != detail {
			return errs.E(errs.CodeInternal, "smb account ledger: observed retirement failed readback")
		}
		return nil
	})
	if err != nil {
		return gateRefusal("retire observed effect", err)
	}
	return nil
}

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// SettleIntent commits an observed outcome for the matching generation. A
// definite failure restores the prior gate, or removes a first-time row.
func (l *AccountLedger) SettleIntent(ctx context.Context, uid, generation int64, operation AccountOperation, state AccountState, outcome AccountOutcome, detail string) error {
	if outcome != AccountOutcomeSucceeded && outcome != AccountOutcomeFailed && outcome != AccountOutcomeUncertain {
		return errs.E(errs.CodeSchemaInvalid, "smb account ledger: invalid effect outcome", "outcome", string(outcome))
	}
	if outcome == AccountOutcomeUncertain {
		state = AccountUncertain
	}
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		cur, err := q.GetSMBAccountGateEffect(ctx, uid)
		if err != nil {
			return err
		}
		if cur.Generation != generation || cur.Operation != string(operation) || cur.Outcome != string(AccountOutcomeUncertain) {
			return errs.E(errs.CodeVersionConflict, "smb account ledger: effect intent moved before settlement", "uid", strconv.FormatInt(uid, 10))
		}
		if outcome == AccountOutcomeFailed {
			if cur.PreviousPresent == 0 {
				// Preserve a durable FAILED result and its generation, while the
				// gate lookup treats it as logically empty.
				state = AccountUncertain
			} else {
				state = AccountState(cur.PreviousState)
			}
		}
		n, uerr := q.SettleSMBAccountGateIntentCAS(ctx, opdb.SettleSMBAccountGateIntentCASParams{
			State: string(state), UpdatedAt: jsonx.FormatTime(l.now()), Operation: string(operation),
			Outcome: string(outcome), Detail: detail, Uid: uid, Generation: generation,
		})
		if uerr != nil {
			return uerr
		}
		if n != 1 {
			return errs.E(errs.CodeVersionConflict, fmt.Sprintf("smb account ledger: intent settlement affected %d rows", n))
		}
		got, rerr := q.GetSMBAccountGateEffect(ctx, uid)
		if rerr != nil {
			return rerr
		}
		if got.Generation != generation || got.State != string(state) || got.Outcome != string(outcome) || got.Detail != detail {
			return errs.E(errs.CodeInternal, "smb account ledger: settled effect failed readback")
		}
		return nil
	})
	if err != nil {
		return gateRefusal("settle intent", err)
	}
	return nil
}

// Record advances the gate: state is written with generation = observed+1.
// prevGen is the generation the caller observed under the per-account lock;
// a mismatch means the gate moved outside the locking discipline — a typed
// conflict, never a silent overwrite (the CAS predicate keeps the door honest
// even against a caller that lost the lock). The read-modify-write runs in a
// single immediate write transaction, so concurrent records for DIFFERENT
// uids never lose updates and same-uid records serialize.
//
// 与旧 JSON 面逐字同语义:未记录行不携带代次、无从失配,首记按
// prevGen+1 落行(Lookup 对未记录账号答 generation=0)。
func (l *AccountLedger) Record(ctx context.Context, uid int64, st AccountState, prevGen int64) (int64, error) {
	switch st {
	case AccountPlaceholder, AccountEstablished, AccountUncertain, AccountDisabled, AccountWithdrawn:
	default:
		return 0, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb account ledger: %q is not a recordable gate state", st), "state", string(st))
	}
	// NAS 数字身份是正整数(AccountSpec.Validate 同形;表 CHECK uid > 0
	// 同源)。越形是调用方 bug:typed 422 在事务前拒绝,不落成驱动约束
	// 错误再误分类。
	if uid <= 0 {
		return 0, errs.E(errs.CodeSchemaInvalid,
			"smb account ledger: uid must be a positive integer", "uid", strconv.FormatInt(uid, 10))
	}
	var recorded int64
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		cur, err := queries.GetSMBAccountGateGeneration(ctx, uid)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			// 首记:门上没有这一行。按观察值 +1 落行。
			recorded = prevGen + 1
			n, iErr := queries.InsertSMBAccountGate(ctx, opdb.InsertSMBAccountGateParams{
				Uid: uid, State: string(st), Generation: recorded, UpdatedAt: jsonx.FormatTime(l.now()),
			})
			if iErr != nil {
				return iErr
			}
			return gateRowsAffected(uid, "insert", n)
		case err != nil:
			return err
		case cur != prevGen:
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("smb account ledger: gate for uid %d moved under the caller (generation %d, observed %d) — locking discipline violated, refusing to record blind", uid, cur, prevGen),
				"uid", strconv.FormatInt(uid, 10))
		}
		// CAS 命中:同一 BEGIN IMMEDIATE 事务内读改写,行不可能在
		// SELECT 与 UPDATE 之间移动;WHERE generation = prevGen 是把
		// CAS 钉进 SQL 的双保险,RowsAffected 两段式是纪律不是乐观。
		recorded = prevGen + 1
		n, uErr := queries.UpdateSMBAccountGateCAS(ctx, opdb.UpdateSMBAccountGateCASParams{
			State: string(st), Generation: recorded, UpdatedAt: jsonx.FormatTime(l.now()),
			Uid: uid, ExpectedGeneration: prevGen,
		})
		if uErr != nil {
			return uErr
		}
		return gateRowsAffected(uid, "update", n)
	})
	if err != nil {
		return 0, gateRefusal("record", err)
	}
	return recorded, nil
}

// gateRowsAffected is the two-step rows-affected discipline: err first, then
// n != 1 is a package invariant breach (uid is the PRIMARY KEY, and inside
// the write transaction the row cannot move between SELECT and UPDATE) —
// typed INTERNAL, never a silent success.
func gateRowsAffected(uid int64, verb string, n int64) error {
	if n != 1 {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("smb account ledger: gate %s for uid %d affected %d rows, want 1", verb, uid, n))
	}
	return nil
}

// gateRefusal folds an infrastructure failure into the typed fail-closed
// refusal. Errors that already carry a stable code pass through untouched
// (SERVER_BUSY stays retryable; RESOURCE_VERSION_CONFLICT / SCHEMA_INVALID
// are decisions, not infrastructure); everything else (closed pool, missing
// table, driver fault) lands in typed INTERNAL — the gate answers "unknown",
// and an unknown gate refuses every credential write.
func gateRefusal(what string, err error) error {
	var te *errs.Error
	if errors.As(err, &te) {
		return err
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("smb account ledger: %s failed (fail closed): %v", what, err))
}
