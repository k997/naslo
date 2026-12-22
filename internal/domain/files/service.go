//go:build linux

package files

// service.go — 批操作服务(naslo-d9x.5):受理(Submit)、注册进 operation
// runner 的 Handler、逐 item 批执行(批间让出写连接)、恢复判定入口
// (RedriveBatch)。
//
// linux-only(naslo-dq6):the write face resolves every object through the
// pinned root anchors (Root in datapath.go, *at primitives in writefs.go),
// which are Linux syscall semantics (openat/O_NOFOLLOW/renameat2).
//
// 生命周期与 operation 框架的接合(architecture.md §9):
//   - 受理:校验 + 冻结 items + 记录 inode 锚 + 落逐 item 证据列(短事务),
//     然后 runner.Submit 持久化 operation 行(queued)并唤醒 runner;
//     D-13 零 item 守卫在受理时 typed 拒绝,空批绝不进 queued。
//   - 执行:kind 注册 RecoveryResume — handler 从自己的持久证据恢复;
//     进程重启后 runner 清点把 running 行重排,claim 后 handler 对每个
//     非终态 item 按 §9 恢复表四分支判定(见 executor.go)。
//   - 批间让出写连接:每批(有界 batchSize)结束,写路径显式空闲
//     yieldWindow,让排在后面的独立 Mutate(控制面写)在自己的预算内
//     完成;计数可观测(Stats)。
//   - 结算:全部 item 终态(DONE/FAILED)→ succeeded,result 携带逐 item
//     业务事实;存在未决 → handler 把 operation 封为 interrupted(§9 第四
//     行:结果不明保留占用,提供重新观察/人工结算入口,永不自动猜)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// Default batch tuning: bounded batch size keeps one operation's run of
// ledger transactions short; the yield window idles the write face between
// batches so queued control-plane writers are starved for at most one batch.
const (
	DefaultBatchSize    = 8
	DefaultYieldWindow  = 25 * time.Millisecond
	defaultLedgerBudget = 4096 // items accepted per batch (bounds the frozen plan)
)

// errUnresolved marks a batch pass that ended with unresolved evidence items:
// not a false success, not a fabricated failure — 未决 (the handler seals the
// operation interrupted; the error is carried as the row's note).
var errUnresolved = errors.New("files: batch has unresolved items (COMMIT_UNCERTAIN, kept for re-observation)")

// writeFace is the persistence surface the service runs on: the production
// *sqlite.DB satisfies it; tests wrap it to model the single write path.
type writeFace interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// Config configures a Service. Roots 是写面根寻址事实源(naslo-oivm.3:
// rootId(spc-*)→ 绑定宿主路径,装配以 storage.GetBinding 闭合)——批操作
// 不再钉单一视根,源与目标根逐请求解析、逐请求钉扎(§5.1 每次访问重核)。
type Config struct {
	// Roots is the write-face root addressing source; required (nil refused
	// at construction — 没有寻址事实源的写面不允许存在).
	Roots       RootResolver
	BatchSize   int           // bounded batch size; 0 → DefaultBatchSize
	YieldWindow time.Duration // write-face idle between batches; 0 → no idle window (the red pin of the yield tests), negative → DefaultYieldWindow
	Authorizer  Authorizer    // required: 当前授权 port(OP-015);构造期拒绝 nil,没有 fail-open 的默认放行
	// Auditor is the audit emission seam (naslo-9v42): the audit-domain
	// writer injected by cmd/nasd (archtest rule (a)); nil refused at
	// construction — 审计发射缺席的写面不允许存在,没有静默无审计的降级.
	Auditor      AuditEmitter
	Hooks        Hooks
	LedgerBudget int // max items per accepted batch; 0 → defaultLedgerBudget

	// TrashRetention bounds the quarantine retention horizon (naslo-d9x.6);
	// 0 → DefaultTrashRetention. 到期只形成候选(trash.go 裁决 3),这个值
	// 不驱动任何自动删除。
	TrashRetention time.Duration

	// DupefindCancelAfterWalk is a deterministic test seam for the dupefind
	// scan (naslo-z5cpk; production nil): invoked after each walked file
	// with the operation uid — the cancel pin fires a REAL runner.Cancel
	// through it and the next walk checkpoint observes the ctx. Nil = no
	// seam, behavior unchanged.
	DupefindCancelAfterWalk func(opID string)

	// FclonesPath is the dupefind fclones engine's binary path (naslo-8youc,
	// 裁决 naslo-0eo84). Engine selection is ASSEMBLY duty: cmd/nasd probes
	// (DetectFclones) at construction and injects the result; the domain
	// does no implicit PATH probing (reproducibility — the builtin pins do
	// not drift with the host). Empty = builtin engine (the complete fallback;
	// a distribution without the binary serves dupefind normally). A
	// non-empty path that fails the --version precheck is a construction-time
	// typed refusal — a binary that cannot run is never a usable engine.
	FclonesPath string
}

func (c *Config) normalized() (Config, error) {
	out := *c
	if out.Roots == nil {
		return out, errs.E(errs.CodeInternal, "files: Config.Roots is required (写面根寻址事实源缺席不允许存在)")
	}
	if out.Authorizer == nil {
		return out, errs.E(errs.CodeInternal,
			"files: Config.Authorizer is required (授权判定在域、装配在 cmd;nil 不再默认放行)")
	}
	if out.Auditor == nil {
		return out, errs.E(errs.CodeInternal,
			"files: Config.Auditor is required (审计发射接缝由 cmd/nasd 注入;nil 不默认)")
	}
	if out.BatchSize == 0 {
		out.BatchSize = DefaultBatchSize
	}
	if out.BatchSize < 1 {
		return out, errs.E(errs.CodeInternal, "files: BatchSize must be >= 1")
	}
	switch {
	case out.YieldWindow == 0:
		// Zero means "no explicit window" only in tests that pin the red
		// (no-yield) contrast; production assembly sets it. Kept literal.
	case out.YieldWindow < 0:
		out.YieldWindow = DefaultYieldWindow
	}
	if out.LedgerBudget == 0 {
		out.LedgerBudget = defaultLedgerBudget
	}
	if out.LedgerBudget < 1 {
		return out, errs.E(errs.CodeInternal, "files: LedgerBudget must be >= 1")
	}
	return out, nil
}

// Service is the Files batch-operation service. All methods are safe for
// concurrent use.
//
// 写面锚(naslo-dq6,oivm.3 重锚):不再有构造期钉死的单一视根——每条
// 链路按其寻址(rootId)逐请求/逐批经 Roots 解析宿主路径后 OpenRoot
// 钉扎(O_NOFOLLOW + identity fstat),用毕即释。每一次解析仍走锚定 fd
// 链逐段 openat,没有按路径字符串解析对象的写面代码路径,锚上打开的
// 子项逐段 dev 复验。
type Service struct {
	db     writeFace
	ledger *Ledger
	// trash is the trash ledger face (naslo-d9x.6, v018 tables); nil-free:
	// built alongside the batch ledger in newService.
	trash *trashLedger
	// dupefind is the dupefind result ledger face (naslo-z5cpk, v085
	// tables); built alongside the other ledgers in newService.
	dupefind *dupefindLedger
	// audit is the injected audit emission seam (naslo-9v42, archtest rule
	// (a)): the audit-domain writer arrives via Config.Auditor.
	audit AuditEmitter
	cfg   Config

	mu        sync.Mutex
	runner    *operation.Runner
	kindsOnce bool

	// purgeTreeRemover is a deterministic failure seam for purge tests.
	// Production leaves it nil and uses removeTreeAnchored directly.
	purgeTreeRemover func(*Root, string, *int) error
	// purgePreRemove is a deterministic seam for the rename-swap window
	// between the identity probe and the tree removal (naslo-1rv0n):
	// production leaves it nil; tests land a stand-in swap here and let the
	// production removal (with its own identity leg) run.
	purgePreRemove func()
	// These seams cover failures after the tree has already been removed.
	purgeSlotRemover func(*Root, string) error
	purgeTrashCAS    func(context.Context, string, []string, string, string, string, string) (bool, error)

	stats batchStats

	// fclones is the dupefind fclones engine (naslo-8youc; nil = builtin).
	fclones *fclonesEngine
}

type batchStats struct {
	batches atomic.Int64
	yields  atomic.Int64
	applied atomic.Int64
}

// Stats is the observable batch/yield counters (防饿死 assertions read these).
type Stats struct {
	Batches      int64
	Yields       int64
	ItemsApplied int64
}

func (s *Service) Stats() Stats {
	return Stats{
		Batches:      s.stats.batches.Load(),
		Yields:       s.stats.yields.Load(),
		ItemsApplied: s.stats.applied.Load(),
	}
}

// NewService builds the service over the control database.
func NewService(db *sqlite.DB, cfg Config) (*Service, error) {
	return newService(db, cfg)
}

// newService is the injection point: production passes a *sqlite.DB, tests
// pass a gated write face implementing the same surface (the yield pins model
// the single write path with it).
//
// Construction pins the write-face anchors (naslo-dq6): the staging root is
// created if absent (it is the service's own namespace), and both roots are
// opened O_NOFOLLOW with their identity fstat'ed off the opened fds. A root
// that is a symlink (ELOOP) or not a directory is a construction-time typed
// refusal — the service never runs on an unanchored view.
func newService(db writeFace, cfg Config) (*Service, error) {
	c, err := cfg.normalized()
	if err != nil {
		return nil, err
	}
	// naslo-d9x.6 最小增量:the trash ledger face rides the same write face
	// (v018 tables). 锚随链路逐请求钉扎(roots.go),构造期不再持根。
	// naslo-z5cpk:the dupefind result ledger rides the same write face
	// (v085 tables).
	svc := &Service{db: db, ledger: newLedger(db), trash: newTrashLedger(db, c.Auditor),
		dupefind: newDupefindLedger(db), audit: c.Auditor, cfg: c}
	if c.FclonesPath != "" {
		engine, err := newFclonesEngine(c.FclonesPath)
		if err != nil {
			return nil, err
		}
		svc.fclones = engine
	}
	return svc, nil
}

// batchParams is the operation's params JSON — pure data the framework moves
// verbatim (the ledger is the evidence, params carry the frozen plan).
type batchParams struct {
	BatchUID  string `json:"batchUid"`
	Kind      string `json:"kind"`
	Principal string `json:"principal,omitempty"`
	Items     []Item `json:"items"`
}

// RegisterKinds registers the three batch kinds on the operation runner with
// RecoveryResume (the handler resumes from its own persisted evidence — the
// §9 row "可以证明未派发或安全续做 → 按声明的恢复能力继续原工作").
func (s *Service) RegisterKinds(r *operation.Runner) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runner != nil {
		if s.runner == r {
			return nil // idempotent re-registration of the same runner
		}
		return errs.E(errs.CodeInternal, "files: service is already registered on another runner")
	}
	r.Register(KindCopy, operation.RecoveryResume, s.handle)
	r.Register(KindMove, operation.RecoveryResume, s.handle)
	r.Register(KindDelete, operation.RecoveryResume, s.handle)
	// naslo-d9x.6 最小增量:清空 = 独立确认 Operation(trash.go 裁决 4),
	// RecoveryResume — 中断的清空沿自己的持久证据(决策 digest 门 + 已决定
	// 的 RETIRING 行)续做。
	r.Register(KindTrashPurge, operation.RecoveryResume, s.handlePurge)
	s.runner = r
	return nil
}

// handle is the operation Handler: it resolves the batch uid from params and
// drives the per-item pass. Unresolved items seal the operation interrupted
// (kept for re-observation), never a fabricated terminal.
func (s *Service) handle(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p batchParams
	if err := json.Unmarshal(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: operation params are not a batch plan")
	}
	// 批执行出口整批归还受理预留(naslo-vgqt):终态结算/失败/interrupted
	// 之后声明量不再占用;已落地未观察字节的覆盖空窗由 walker 节律收敛
	//(与证据新鲜度预算同一边界)。幂等:重启后在途注册表为空,归还缺席
	// 键是空操作。
	defer quotaReleaseWrite(QuotaWrite{Holder: p.BatchUID})
	result, rerr := s.RedriveBatch(ctx, p.BatchUID)
	data, merr := json.Marshal(result)
	if merr != nil {
		return nil, fmt.Errorf("files: encode result: %w", merr)
	}
	if rerr != nil {
		if errors.Is(rerr, errUnresolved) {
			// §9 row four: 结果不明 → interrupted,保留占用。The write goes
			// through the framework's own store CAS from running; on shutdown
			// the runner seals the row, so the ctx is detached from the
			// handler's cancellation (终态不可丢). Gated test services have
			// no framework store — the batch pass result is the answer.
			gdb := s.sqliteDB()
			if gdb == nil {
				return data, rerr
			}
			dctx := context.WithoutCancel(ctx)
			if _, won, err := operation.NewStore(gdb).InterruptFrom(dctx, op.ID, operation.StateRunning, rerr.Error()); err != nil {
				return data, fmt.Errorf("files: seal interrupted: %w", err)
			} else if !won {
				return data, nil // moved concurrently: first writer wins
			}
			return data, nil
		}
		return data, rerr
	}
	return data, nil
}

// sqliteDB returns the underlying handle when this service runs on the real
// database (registration/handler path); gated test services have none.
func (s *Service) sqliteDB() *sqlite.DB {
	if gdb, ok := s.db.(*sqlite.DB); ok {
		return gdb
	}
	return nil
}

// Submit accepts one batch operation. Validation is the 受理 gate:
//
//   - kind must be a batch kind;
//   - D-13 零 item 守卫: an empty batch is refused with a typed
//     SCHEMA_INVALID at acceptance — it never reaches the queue;
//   - every item path normalizes (view-root relative, no traversal, no
//     staging namespace), sources are unique, destinations (copy/move) are
//     unique and distinct from sources;
//   - every source is anchored at acceptance: a real stat records dev/ino/
//     mtime/size into the evidence row (missing source = typed NOT_FOUND —
//     acceptance never books an item it cannot evidence).
//
// The ledger lands before the operation row (the handler must always see the
// full evidence set; a crash in between leaves orphan rows that the boot
// prune deletes). Idempotency keys map to deterministic batch uids so a
// replay lands on the same evidence rows.
func (s *Service) Submit(ctx context.Context, req BatchRequest) (operation.Operation, error) {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "files: service is not registered on an operation runner")
	}
	items, err := s.validate(req)
	if err != nil {
		return operation.Operation{}, err
	}
	// Authorization is a request gate, not only an execution gate. It runs
	// before root binding reads, source existence probes, and quota evaluation
	// so an uncovered caller cannot use acceptance as an observation oracle.
	for _, it := range items {
		switch req.Kind {
		case KindDelete:
			if err := s.cfg.Authorizer.Authorize(ctx, req.Principal, "files.delete", req.RootID, it.Src); err != nil {
				return operation.Operation{}, err
			}
		case KindCopy:
			if err := s.cfg.Authorizer.Authorize(ctx, req.Principal, "files.copy", req.RootID, it.Src); err != nil {
				return operation.Operation{}, err
			}
			if err := s.cfg.Authorizer.Authorize(ctx, req.Principal, "files.write", req.DstRootID, it.Dst); err != nil {
				return operation.Operation{}, err
			}
		case KindMove:
			if err := s.cfg.Authorizer.Authorize(ctx, req.Principal, "files.move", req.RootID, it.Src); err != nil {
				return operation.Operation{}, err
			}
			if err := s.cfg.Authorizer.Authorize(ctx, req.Principal, "files.write", req.DstRootID, it.Dst); err != nil {
				return operation.Operation{}, err
			}
		}
	}
	batchUID := newBatchUID(req.Principal, req.IdempotencyKey)
	// 整批预留(naslo-vgqt)的出口守卫:受理失败即归还,受理完成移交
	// 执行生命周期。
	batchBooked := false

	// 寻址解析(受理门先于任何锚定/持久化):源与目标根各自 typed 解析
	//(非空间/无绑定 = NOT_FOUND,不泄露存在性);解析出的宿主路径用于
	// 锚定钉扎与配额归因的绝对路径拼装。
	srcPath, err := s.cfg.Roots.RootPath(ctx, req.RootID)
	if err != nil {
		return operation.Operation{}, err
	}
	dstPath := ""
	if req.Kind != KindDelete {
		dstPath, err = s.cfg.Roots.RootPath(ctx, req.DstRootID)
		if err != nil {
			return operation.Operation{}, err
		}
	}

	// Anchor every source (file I/O outside any transaction). The anchor is
	// taken through the pinned source root (naslo-dq6): lstat semantics — a
	// symlink source is a present non-regular object and refused, never
	// followed outside the storage — with dev revalidation against the
	// root anchor, so the recorded identity provably lives inside the root.
	srcRoot, err := OpenRoot(srcPath)
	if err != nil {
		return operation.Operation{}, fmt.Errorf("files: pin batch source root: %w", err)
	}
	// 受理门核对源根身份(naslo-m3p0i):钉扎到的必须是账本登记的那个目录,
	// 替身根 typed 拒绝——受理不为替身目录锚定任何源、不预留配额。目标根
	// 在执行期经 openStorageRoot 同款核对(受理期不为它额外开根,既有
	// 「目标根缺席由执行期如实报告」的行为不变)。
	if verr := verifyRootAnchor(ctx, s.cfg.Roots, req.RootID, srcRoot); verr != nil {
		_ = srcRoot.Close()
		return operation.Operation{}, verr
	}
	defer func() { _ = srcRoot.Close() }()
	// 跨根判定(受理期只影响树源的配额归因:同根 move 是零增长 rename,
	// 跨根 copy/move 的树源按整树内容尺寸归因)。
	crossRoot := req.Kind != KindDelete && srcPath != dstPath
	records := make([]ItemRecord, 0, len(items))
	reserveSizes := make([]int64, 0, len(items))
	for _, it := range items {
		id, present, mode, err := s.probeSource(srcRoot, it.Src)
		if err != nil {
			return operation.Operation{}, err
		}
		if !present {
			return operation.Operation{}, errs.E(errs.CodeNotFound,
				"files: batch source does not exist: "+it.Src, "src", it.Src)
		}
		isDir := mode&unix.S_IFMT == unix.S_IFDIR
		// copy/move 的源保持 regular-file 要求(符号链接/特殊对象不当作
		// 文件内容服务);delete 的可删集合是"名字下的对象"(正规文件/符号
		// 链接/目录树)。目录源(含同根 move)走 lstat 形状——树腿在执行期
		// 按同一探测分流。
		if !isDir && mode&unix.S_IFMT != unix.S_IFREG && req.Kind != KindDelete {
			return operation.Operation{}, nonRegularRefusal(it.Src)
		}
		size := id.Size
		if isDir && crossRoot {
			// 跨根 copy/move 的树源:锚定遍历收集总尺寸(配额归因),含
			// 符号链接/特殊对象的树在受理即 typed 拒绝(逃逸面,不进队列)。
			budget := maxTreeWalkEntries
			_, members, werr := treeWalk(srcRoot, it.Src, &budget, false)
			if werr != nil {
				return operation.Operation{}, werr
			}
			var total int64
			for _, m := range members {
				total += m.Size
			}
			size = total
		}
		reserveSizes = append(reserveSizes, size)
		records = append(records, ItemRecord{
			Seq:            len(records),
			OpKind:         req.Kind,
			Principal:      req.Principal,
			SrcRel:         it.Src,
			DstRel:         it.Dst,
			SrcRootID:      req.RootID,
			DstRootID:      req.DstRootID,
			State:          StatePending,
			SrcIdentity:    id,
			HasSrcIdentity: true,
		})
	}
	// 写面配额闸(naslo-6d0 判定,naslo-vgqt 判定+预留):受理即按逐
	// item 目标装载已登记层判定并入账(此时源已锚定,声明增长 = 源尺寸;
	// move 的同 scope 零增长由适配器按 SrcAbs 判,跨 scope 照源尺寸判
	// 目标 scope 增长)。拒绝 typed 透传,证据行与 operation 行都不落
	//(受理闸先于任何持久化)。持有者键 = 确定性 batchUID:整批声明量
	// 从受理到执行结束全程占用在途(排队不流失),执行出口(handle)与
	// 受理失败路径整批归还。恢复腿不重判、不预留:已受理批的续做不是
	// 新写入(与上传裁决腿同一契约)。delete-only 批零闸(删除侧不增长
	// scope,naslo-6d0 入口盘点)。
	defer func() {
		if !batchBooked {
			quotaReleaseWrite(QuotaWrite{Holder: batchUID})
		}
	}()
	for i, rec := range records {
		if rec.OpKind == KindDelete {
			continue
		}
		// 预留按 (batchUID, claim) 累积入账;单 item 的 release 闭包是
		// 整批语义,这里统一由 batchBooked 守卫的出口归还,不用闭包。
		// 树源的声明量是受理期遍历收集的整树内容尺寸(目录本身的 inode
		// 尺寸不是内容增长)。
		if _, rerr := quotaReserve(ctx, QuotaWrite{
			DestAbs:        filepath.Join(dstPath, filepath.FromSlash(rec.DstRel)),
			SrcAbs:         filepath.Join(srcPath, filepath.FromSlash(rec.SrcRel)),
			Principal:      req.Principal,
			RequestedBytes: reserveSizes[i],
			Holder:         batchUID,
		}); rerr != nil {
			return operation.Operation{}, rerr
		}
	}
	if err := s.ledger.InsertItems(ctx, batchUID, records); err != nil {
		return operation.Operation{}, err
	}

	params, err := json.Marshal(batchParams{BatchUID: batchUID, Kind: req.Kind, Principal: req.Principal, Items: items})
	if err != nil {
		s.rollbackLedger(ctx, batchUID)
		return operation.Operation{}, fmt.Errorf("files: encode batch params: %w", err)
	}
	op, err := runner.Submit(ctx, operation.New{
		Kind:           req.Kind,
		Target:         fmt.Sprintf("files/batch/%s", batchUID),
		Domains:        domainsOf(items, req.RootID, req.DstRootID),
		Params:         params,
		Danger:         dangerFor(req.Kind),
		IdempotencyKey: req.IdempotencyKey,
		Subject:        req.Principal,
	})
	if err != nil {
		s.rollbackLedger(ctx, batchUID)
		return operation.Operation{}, err
	}
	// 批受理完成:整批预留移交执行生命周期(handle 出口归还,naslo-vgqt)。
	batchBooked = true
	return op, nil
}

// dangerFor classes the batch by hazard (architecture.md §9: 危险操作使用
// 明确范围、版本和用户确认). Delete of a bounded accepted scope is a
// data-destructive batch → DANGEROUS (parks queued until Confirm; the confirm
// path and the execution path land as one change in the runner).
func dangerFor(kind string) operation.Danger {
	if kind == KindDelete {
		return operation.DangerDangerous
	}
	return operation.DangerNormal
}

// rollbackLedger removes evidence rows after a refused submission; the error
// is returned to the caller, the best-effort cleanup only logs on failure.
// The removal is ownership-guarded: a refused submission under a REUSED
// idempotency key re-derived the deterministic uid of an existing operation,
// so its rows belong to that operation and must survive the refusal.
func (s *Service) rollbackLedger(ctx context.Context, batchUID string) {
	dctx := context.WithoutCancel(ctx)
	if _, err := s.ledger.DeleteUnownedBatch(dctx, batchUID); err != nil {
		// An orphan batch uid with no operation is pruned at boot; record
		// nothing more — the submission failure is the caller's answer.
		_ = err
	}
}

// validate is the acceptance gate. D-13 零 item 守卫: an empty batch is a
// typed refusal here, before any persistence — 空批绝不进 queued, the queue
// never books a success with no step to run.
func (s *Service) validate(req BatchRequest) ([]Item, error) {
	if !validKind(req.Kind) {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: not a batch operation kind: "+req.Kind)
	}
	if req.RootID == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: batch requires a source root", "field", "rootId")
	}
	if req.Kind == KindDelete {
		if req.DstRootID != "" {
			return nil, errs.E(errs.CodeSchemaInvalid, "files: delete batches take no destination root", "field", "dstRootId")
		}
	} else if req.DstRootID == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: copy/move batches require a destination root", "field", "dstRootId")
	}
	if len(req.Items) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"files: a batch operation must carry at least one item (D-13 零 item 守卫: an accepted batch with no step to run is a false success)")
	}
	if len(req.Items) > s.cfg.LedgerBudget {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: batch of %d items exceeds the accepted ledger budget %d", len(req.Items), s.cfg.LedgerBudget))
	}
	seenSrc := make(map[string]bool, len(req.Items))
	seenDst := make(map[string]bool, len(req.Items))
	out := make([]Item, 0, len(req.Items))
	for i, raw := range req.Items {
		src, err := NormalizeRelPath(raw.Src)
		if err != nil {
			return nil, fmt.Errorf("files: item %d source: %w", i, err)
		}
		dst := ""
		if req.Kind != KindDelete {
			if raw.Dst == "" {
				return nil, errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("files: item %d requires a destination", i))
			}
			if dst, err = NormalizeRelPath(raw.Dst); err != nil {
				return nil, fmt.Errorf("files: item %d destination: %w", i, err)
			}
			if dst == src {
				return nil, errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("files: item %d source equals destination", i))
			}
			if seenDst[dst] {
				return nil, errs.E(errs.CodeSchemaInvalid, "files: duplicate batch destination: "+dst)
			}
			seenDst[dst] = true
		} else if raw.Dst != "" {
			return nil, errs.E(errs.CodeSchemaInvalid, "files: delete items take no destination")
		}
		if seenSrc[src] {
			return nil, errs.E(errs.CodeSchemaInvalid, "files: duplicate batch source: "+src)
		}
		seenSrc[src] = true
		out = append(out, Item{Src: src, Dst: dst})
	}
	return out, nil
}

// domainsOf maps the frozen item set to conflict domains: every affected
// path (source and destination) registers "files/path/<rootId>/<rel>" —
// 根是寻址的一段(oivm.3),不同根的同名路径互不冲突;the
// framework's hierarchical ancestor matching (internal/operation/domain.go)
// serializes batches whose trees overlap.
func domainsOf(items []Item, rootID, dstRootID string) []string {
	domains := make([]string, 0, 2*len(items))
	for _, it := range items {
		domains = append(domains, "files/path/"+rootID+"/"+it.Src)
		if it.Dst != "" {
			domains = append(domains, "files/path/"+dstRootID+"/"+it.Dst)
		}
	}
	return domains
}

// batchUIDPrefix names the batch staging namespace: a batch's staging parts
// live in the staging segment under a directory named after the batch uid
// (executor.go stageFile), and every batch uid carries this prefix.
const batchUIDPrefix = "fbatch-"

// newBatchUID derives the batch uid: deterministic under an idempotency key
// (replay lands on the same evidence rows — same principal derives the same
// uid; cross-principal same-key is refused by the ledger's principal-bound
// plan check), random otherwise. The derivation salts with the principal
// (naslo-exke3, archive face same form): the staging path of a keyed batch
// is not predictable from the key alone — a principal who knows the key
// still cannot pre-plant material at the batch's staging location.
func newBatchUID(principal, idempotencyKey string) string {
	if idempotencyKey == "" {
		return ids.NewUID(batchUIDPrefix)
	}
	sum := sha256.Sum256([]byte("files-batch:" + principal + "\x00" + idempotencyKey))
	return batchUIDPrefix + hex.EncodeToString(sum[:12])
}

// RedriveBatch runs the per-item evidence pass over one batch: items in
// frozen order, grouped into bounded batches; between batches the write face
// is yielded (Stats().Yields counts every boundary). Terminal items are left
// untouched — recovery never re-runs a settled fact.
//
// 根随证据行重解析(oivm.3):源/目标根从首行证据的冻结列恢复——恢复
// 绝不重推寻址;解析(无绑定/非空间)typed 失败上抛,不把整批判死。
func (s *Service) RedriveBatch(ctx context.Context, batchUID string) (Result, error) {
	items, err := s.ledger.Items(ctx, batchUID)
	if err != nil {
		return Result{}, err
	}
	if len(items) == 0 {
		return Result{}, errs.E(errs.CodeNotFound, "files: batch "+batchUID+" has no evidence rows")
	}
	view, release, err := s.openBatchRoots(ctx, items[0])
	if err != nil {
		return Result{}, err
	}
	defer release()
	view.batchUID, view.kind, view.principal = batchUID, items[0].OpKind, items[0].Principal
	rs := &runState{}
	// 取消在 item 边界生效(naslo-f1zhx):被观察到之后不再起跑新 item——
	// item 是原子工作单元,在途 item 把自己已经落地的效果结算完(落定写走
	// settleCtx 分离 ctx)才交还控制权;这是本批 handler 的「安全停止点」,
	// runner 据此结算 cancelled(§9)。
	cancelled := false
	for lo := 0; lo < len(items) && !cancelled; lo += s.cfg.BatchSize {
		hi := lo + s.cfg.BatchSize
		if hi > len(items) {
			hi = len(items)
		}
		for i := lo; i < hi; i++ {
			if ctx.Err() != nil {
				cancelled = true
				break
			}
			it := items[i]
			if terminalState(it.State) {
				continue
			}
			s.runItem(ctx, view, &it, rs)
			s.stats.applied.Add(1)
			// USER 层写面台账结算记账(naslo-ii0m):落地的 copy/move 条目
			// 按锚定源尺寸记账。batch 没有写后 du 观察腿(SHARED_FOLDER 的
			// 覆盖空窗由 walker 收敛),USER 台账没有收敛腿、落地一笔记一
			// 笔;记账失败由装配留痕,绝不翻转已落地条目的结局。delete 条
			// 目零记账(删除侧不增长);同 scope move 的零增长由装配按
			// SrcAbs/DestAbs 归因裁决(受理判定同款)。请求内记账键 = 批
			// uid + 序号,与预留 Holder 分离(记账不归还预留)。记账与落定
			// 同走分离 ctx(naslo-f1zhx):效果已落地,记账不因取消而漏。
			if it.State == StateDone && it.OpKind != KindDelete {
				bctx, bcancel := settleCtx(ctx)
				quotaBookWriteUsage(bctx, QuotaWrite{
					DestAbs:        filepath.Join(view.dst.Path(), filepath.FromSlash(it.DstRel)),
					SrcAbs:         filepath.Join(view.src.Path(), filepath.FromSlash(it.SrcRel)),
					Principal:      it.Principal,
					RequestedBytes: it.bookedBytes(),
					Holder:         view.batchUID + "-book-" + strconv.Itoa(it.Seq),
				})
				bcancel()
			}
		}
		// 取消多半在在途 item 执行中被观察到的(item 边界即记录点):不再
		// 起跑后续 item,直接进退出判词。
		if ctx.Err() != nil {
			cancelled = true
			break
		}
		s.stats.batches.Add(1)
		if hi < len(items) {
			// 批间让出写连接: the write face idles at the batch boundary so a
			// control-plane write queued behind the batch completes inside its
			// own budget (防饿死, lessons/operations.md §9: 批量工作控制并发
			// 并让出公共持久化资源).
			s.stats.yields.Add(1)
			if s.cfg.YieldWindow > 0 {
				if s.cfg.Hooks.AtYield != nil {
					s.cfg.Hooks.AtYield()
				}
				timer := time.NewTimer(s.cfg.YieldWindow)
				select {
				case <-ctx.Done():
					timer.Stop()
					cancelled = true
				case <-timer.C:
				}
			}
		}
	}

	// 退出判词(naslo-f1zhx):取消/停机不再裸返 ctx.Err()——账本以分离 ctx
	// 重读,按事实判词。效果命运未明的行(UNRESOLVED,或效果已落地却停在
	// 中间态)存在时归 errUnresolved(操作 interrupted,占用保留给重新
	// 观察),绝不封进 cancelled;未起跑的 PENDING 行是取消的常态,取消
	// 收尾、真实事实随行。
	dctx, dcancel := settleCtx(ctx)
	defer dcancel()
	final, err := s.ledger.Items(dctx, batchUID)
	if err != nil {
		return Result{}, err
	}
	res := projectResult(batchUID, view.kind, final, rs.errors)
	if open := unresolvedEffects(final); open > 0 {
		return res, fmt.Errorf("%w: %d item(s) with an unproven or unsettled effect", errUnresolved, open)
	}
	if cancelled {
		return res, ctx.Err()
	}
	if res.Unresolved > 0 {
		return res, fmt.Errorf("%w: %d item(s)", errUnresolved, res.Unresolved)
	}
	if res.Pending > 0 {
		// Nothing ran and nothing was proven: report 未决 rather than a
		// success with unfinished steps.
		return res, fmt.Errorf("%w: %d item(s) not authorized for resume", errUnresolved, res.Pending)
	}
	return res, nil
}

// unresolvedEffects 数出命运未明的条目:UNRESOLVED(效果发生、结局未证)与
// 停在中间态的非终态行(效果已落地而结算没写进去——STAGED/DEST_DURABLE/
// DELETE_PENDING 等)。PENDING 行不计:未起跑,无效果可言。
func unresolvedEffects(items []ItemRecord) int {
	n := 0
	for _, it := range items {
		if it.State == StateUnresolved || (!terminalState(it.State) && it.State != StatePending) {
			n++
		}
	}
	return n
}

// projectResult folds the ledger facts into the operation result (business
// facts live in the result column, never in the state history —
// lessons/operations.md §1). Non-DONE detail lists are bounded at 100 with a
// truncation flag; counts are never truncated.
func projectResult(batchUID, kind string, items []ItemRecord, runErrors []string) Result {
	res := Result{BatchUID: batchUID, Kind: kind, Total: len(items)}
	for _, it := range items {
		switch it.State {
		case StateDone:
			res.Done++
		case StateFailed:
			res.Failed++
			res.FailedItems = append(res.FailedItems, failedItemOf(it))
		case StateUnresolved:
			res.Unresolved++
			res.UnresolvedItems = append(res.UnresolvedItems, failedItemOf(it))
		default: // PENDING
			if it.ErrorCode == CodePermissionDenied {
				// An authorization fact, not a resume candidate: the
				// denied item belongs to the Unresolved bucket ALONE
				// (buckets are exclusive — Done+Failed+Unresolved+Pending
				// must equal Total, naslo-lg7w).
				res.Unresolved++
				res.UnresolvedItems = append(res.UnresolvedItems, failedItemOf(it))
			} else {
				res.Pending++
			}
		}
	}
	if len(res.FailedItems) > 100 {
		res.FailedItems = res.FailedItems[:100]
		res.FailedItemsTruncated = true
	}
	if len(res.UnresolvedItems) > 100 {
		res.UnresolvedItems = res.UnresolvedItems[:100]
		res.UnresolvedItemsTruncated = true
	}
	res.Errors = runErrors
	return res
}

func failedItemOf(it ItemRecord) FailedItem {
	return FailedItem{Seq: it.Seq, Src: it.SrcRel, Dst: it.DstRel, Code: it.ErrorCode, Reason: it.ErrorReason}
}

// openBatchRoots resolves and pins one batch's roots from its frozen evidence
// columns: the source root always; the destination root and its staging
// namespace for copy/move (staging lives on the DESTINATION storage — the
// publish rename into the destination must be same-device, oivm.3 ⑤).
// release closes every opened anchor.
func (s *Service) openBatchRoots(ctx context.Context, first ItemRecord) (opView, func(), error) {
	view := opView{}
	var releases []func()
	release := func() {
		for _, r := range releases {
			r()
		}
	}
	src, rel, err := openStorageRoot(ctx, s.cfg.Roots, first.SrcRootID)
	if err != nil {
		release()
		return opView{}, nil, err
	}
	view.src = src
	view.srcRootID = first.SrcRootID
	releases = append(releases, rel)
	if first.OpKind == KindDelete {
		return view, release, nil
	}
	dst, rel, err := openStorageRoot(ctx, s.cfg.Roots, first.DstRootID)
	if err != nil {
		release()
		return opView{}, nil, err
	}
	view.dst = dst
	view.dstRootID = first.DstRootID
	releases = append(releases, rel)
	staging, srel, err := ensureReservedRoot(dst.Path(), stagingNamespace)
	if err != nil {
		release()
		return opView{}, nil, err
	}
	view.staging = staging
	releases = append(releases, srel)
	return view, release, nil
}

// Ledger exposes the evidence column (the domain's durable face; tests
// read/construct crash states through it — the API layer does not consume
// it today, 2026-10-07 审查如实改口).
func (s *Service) Ledger() *Ledger { return s.ledger }

// BootSweep runs the Files-side boot reconciliation: drop evidence rows that
// no operation references (the crash window between the ledger insert and
// the operation insert). Operation-side reconciliation is the runner's
// (Reconcile re-queues this kind's running rows via RecoveryResume).
func (s *Service) BootSweep(ctx context.Context) (int64, error) {
	return s.ledger.PruneOrphans(ctx)
}

// ---------------------------------------------------------------------------
// Terminal batch-staging sweep — the reclamation leg of cancelled/terminal
// batches (naslo-89kj, the batch-side sibling of upload's
// SweepTerminalStaging).
// ---------------------------------------------------------------------------

// SweepTerminalBatchStaging reclaims the batch staging directories
// (.naslo-staging/<batchUID>/) whose owning operation row is TERMINAL
// (succeeded/failed/cancelled). While a batch runs, its staged parts are
// retired per item (executor.go retireStagedPart — only on item progress);
// but a batch whose operation row settles terminal WITHOUT driving every
// item to its own retire leg leaves its parts behind with NO remaining
// owner: RedriveBatch's only driver is the operation row, a Cancelled row is
// never re-queued (Reconcile re-queues running rows only) and a Cancelled
// mid-batch leaves items STAGED-unpublished (executor.go stageFile wrote the
// part; the publish never ran). Every such cancellation leaked staged bytes
// into the destination storage's reserved segment forever.
//
// The leg follows the RecoverTrash orphan-slot scan shape: enumerate every
// bound root (RootPaths), list the staging segment's fbatch-* directories,
// cross-check each against the owning operation row, and remove only the
// directories whose operation evidence is terminal. Boundaries (which
// directory is whose business):
//   - non-terminal operations (queued/running/interrupted): never touched —
//     the runner (or re-observation settlement) still owns the resume, and
//     interrupted batches keep their material for adjudication;
//   - directories with NO operation row: kept. The staging segment also
//     hosts upload/extract/archive session trees, and without an owning row
//     there is no proof the material is a dead batch's — the trash
//     orphan-slot discipline (kept, never deleted on missing evidence);
//   - non-batch directories (no fbatch- prefix): someone else's namespace.
//
// The leg writes NOTHING to the ledger: terminal rows are immutable facts,
// and reclamation must not rewrite evidence. Removal is anchored and
// budgeted (removeTreeAnchored); a failed removal is not counted and does
// not stop the pass — the directory stays and the next pass retries. A root
// that cannot be pinned is a typed error (the RecoverTrash orphan-scan
// posture: an unobservable storage is reported, never scanned past).
func (s *Service) SweepTerminalBatchStaging(ctx context.Context) (int64, error) {
	// Ownership map first: states are read before the directories are
	// enumerated, so a batch that terminalled in between can only appear
	// STALE (less terminal than the row now shows) — terminal is absorbing,
	// so the stale read keeps the directory for the next pass; a live batch
	// is never removed.
	states, err := s.ledger.BatchOperationStates(ctx)
	if err != nil {
		return 0, err
	}
	roots, err := s.cfg.Roots.RootPaths(ctx)
	if err != nil {
		return 0, err
	}
	var swept int64
	for rootID, hostPath := range roots {
		view, err := OpenRoot(hostPath)
		if err != nil {
			if errs.Is(err, errs.CodeNotFound) {
				// 根缺席是被证明的缺席(2026-10-21 VM 取证同 upload 面:
				// 已建空间的挂载不在 boot 时打开即 NOT_FOUND):该 root
				// 此刻没有可清扫的对象,跳过(零计数);不可读(权限/
				// IO)依旧 typed 上抛。
				continue
			}
			return swept, fmt.Errorf("files: pin batch staging-sweep root %s: %w", rootID, err)
		}
		// 替身根不清扫(naslo-m3p0i):绑定路径下已不是账本登记的那个目录,
		// 其保留段不属于本系统——跳过(零计数),不触碰替身的任何东西;锚
		// 读失败照旧上抛(证据通道失效不是「可以清」)。
		if verr := verifyRootAnchor(ctx, s.cfg.Roots, rootID, view); verr != nil {
			_ = view.Close()
			if isRootIdentityDrift(verr) {
				continue
			}
			return swept, verr
		}
		entries, lerr := listStagingSegment(view)
		if lerr != nil {
			_ = view.Close()
			if errors.Is(lerr, fs.ErrNotExist) {
				continue // a staging segment that was never created scans empty
			}
			return swept, fmt.Errorf("files: scan staging root %s: %w", rootID, lerr)
		}
		for _, de := range entries {
			if !de.IsDir() || !strings.HasPrefix(de.Name(), batchUIDPrefix) {
				continue // not a batch staging directory: another holder's namespace
			}
			uid := de.Name()
			rows, owned := states[uid]
			if !owned {
				continue // no deletion evidence: kept (the orphan-slot discipline)
			}
			terminal := true
			for _, st := range rows {
				if !operation.State(st).Terminal() {
					terminal = false
					break
				}
			}
			if !terminal {
				continue // a live/interrupted batch still owns its staging
			}
			// 终态是不可变事实:行不会再迁移,RedriveBatch 不再有驱动者。
			// 删除沿钉扎根整棵回收(有界、拒越锚、拒计划外对象)。
			budget := maxRecursiveDeleteEntries
			if rerr := removeTreeAnchored(view, stagingNamespace+"/"+uid, &budget); rerr != nil {
				continue // best-effort: the directory stays; the next pass retries
			}
			swept++
		}
		_ = view.Close()
	}
	return swept, nil
}
