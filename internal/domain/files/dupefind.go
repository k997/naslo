//go:build linux

package files

// dupefind.go — 重复文件查找扫描(naslo-z5cpk,设计裁决 naslo-zplfk):
// files 域读面动词族新增的一条,不建新域、不引入新框架。
//
// 分级扫描(全量哈希只发生在候选重复集上):
//
//	一次流式锚定 walk(openStorageRoot 钉扎,O_NOFOLLOW,只收 regular
//	文件;symlink/特殊对象跳过进 skippedNonRegular;保留命名空间数据面
//	不可见;跨挂载 typed 拒)→ 同尺寸预聚类(size→[]files)→ 簇内 ≥2
//	才部分哈希(头 64 KiB;≥1 MiB 加尾 64 KiB;xxh3,进程内聚类键,
//	naslo-20gmi)→ 部分哈希相同簇才全量 sha256(hex 词形与域内 digest
//	惯例一致,write_tree.go 同款)。
//
// 范围与授权:rootIds 逐根 AuthorizeRoot(files 域既有根轴,不发明独立
// 读轴)。范围外 rootId → typed 拒绝不静默跳过(诚实降级);未授权/未知
// 根同一 typed NOT_FOUND 词形,不泄露存在性(反枚举,operations 属主
// 鉴别同哲学)。授权拒绝在受理门先于任何存在性回答(c9pm 同钉)。
//
// 预算与取消:请求体可选 {maxFiles, maxHashBytes, deadlineMs},默认钉死
// (500k 文件 / 64 GiB 哈希字节 / 15 min),预算只能收紧不能放大。预算
// 触达 → 正常结算 succeeded,result_json 携带 truncated:true + 触达词形
// (maxFiles/maxHashBytes/deadline)+ counters——截断是披露不是谎报成功。
// 取消走 ctx 检查点(Runner 统一语义:handler 观察到取消请求 → 行落
// cancelled;已落库的组保留,下次 submit 的 sweep 收走)。deadline 是
// 预算不是取消:dctx 到点而父 ctx 未取消 → truncated,不落 cancelled。
//
// 进度:walk 阶段 ProgressDone=已扫文件数 / ProgressTotal=0(总量未知,
// 诚实);哈希阶段 Total=候选数(filesSizeClustered),全量腿把 Total 扩
// 到 sizeClustered+fullCandidates(候选集在部分腿结束后才可证明)。
// 进度写按 256 文件节流(每文件一次写事务会占死唯一写连接)。
//
// 结果落库:分组结果随组完成增量落库(组行+成员行一个写事务),大扫描
// 不留全内存组集;result_json 只放 summary+counters,成员绝不进
// result_json(行内无界 JSON 是雷)。
//
// 恢复:RecoveryResume——中断扫描重入时清自己的旧行再重扫(幂等,UNIQUE
// 不冲突);handler 开头按当前授权重验(OP-015),授权拒绝先于任何存在性
// 回答。
//
// 哈希时刻的诚实边界:walk 与 hash 之间文件可能变化。身份重验(ino/
// mtime/size)不一致或源已消失(NOT_FOUND 族)→ 该文件跳过本次观察
// (它不再是稳定的重复候选;counters 描述已发生的哈希工作);其余读失败
// 是证据通道失效 → typed 拒绝(fail-closed,纪律 5),绝不以「没读到」
// 冒充「不是重复」。

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"time"

	"github.com/zeebo/xxh3"
	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// KindDupefindScan is the dupefind scan's operation kind. NOT a batch kind
// (the file_op_items machinery is the copy/move/delete batch face); it
// registers on the operation runner alongside the trash kinds with the same
// runner guard. RecoveryResume: an interrupted scan re-enters the handler,
// clears its own result rows and rescans (a pure-read face, re-running is
// safe; the (scan_uid, seq) UNIQUE occupancy is cleared first).
const KindDupefindScan = "files.dupefind.scan"

// Scan budgets: request values may only TIGHTEN the defaults (0 = default;
// negative or above-default is a typed schema refusal — the defaults are the
// deployment's pinned ceiling, not a suggestion).
const (
	DefaultDupefindMaxFiles     int64 = 500_000
	DefaultDupefindMaxHashBytes int64 = 64 << 30
	DefaultDupefindDeadlineMs   int64 = 15 * 60 * 1000

	// dupefindHeadWindow / dupefindTailWindow / dupefindTailThreshold are
	// the partial-hash windows (设计裁决:头 64 KiB;≥1 MiB 加尾 64 KiB).
	dupefindHeadWindow    int64 = 64 << 10
	dupefindTailWindow    int64 = 64 << 10
	dupefindTailThreshold int64 = 1 << 20
	// dupefindProgressStride throttles progress writes (one per stride files,
	// not one per file — progress rows share the single write connection).
	dupefindProgressStride int64 = 256
	// DupefindRetention is the aged-sweep horizon: terminal scan results
	// older than this are swept by any accepted submit (submit-transaction
	// leg, no background GC job).
	DupefindRetention = 30 * 24 * time.Hour

	// DupefindPageLimit bounds one groups/members page (keyset reads).
	DupefindPageLimit = 500
)

// Truncation disclosure words (result_json.truncatedBy). Empty = the scan
// observed its whole scope.
const (
	dupefindTruncatedMaxFiles     = "maxFiles"
	dupefindTruncatedMaxHashBytes = "maxHashBytes"
	dupefindTruncatedDeadline     = "deadline"
)

// DupefindBudget is the optional request budget (all three axes optional;
// zero = the pinned default for that axis).
type DupefindBudget struct {
	MaxFiles     int64 `json:"maxFiles,omitempty"`
	MaxHashBytes int64 `json:"maxHashBytes,omitempty"`
	DeadlineMs   int64 `json:"deadlineMs,omitempty"`
}

// normalized applies the defaults and refuses budgets that try to widen the
// pinned ceiling (预算只能收紧——放大默认上限的请求是 typed 形状拒绝).
func (b DupefindBudget) normalized() (DupefindBudget, error) {
	out := b
	if out.MaxFiles == 0 {
		out.MaxFiles = DefaultDupefindMaxFiles
	} else if out.MaxFiles < 0 || out.MaxFiles > DefaultDupefindMaxFiles {
		return DupefindBudget{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: dupefind maxFiles budget %d must be within 1..%d", out.MaxFiles, DefaultDupefindMaxFiles),
			"field", "maxFiles")
	}
	if out.MaxHashBytes == 0 {
		out.MaxHashBytes = DefaultDupefindMaxHashBytes
	} else if out.MaxHashBytes < 0 || out.MaxHashBytes > DefaultDupefindMaxHashBytes {
		return DupefindBudget{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: dupefind maxHashBytes budget %d must be within 1..%d", out.MaxHashBytes, DefaultDupefindMaxHashBytes),
			"field", "maxHashBytes")
	}
	if out.DeadlineMs == 0 {
		out.DeadlineMs = DefaultDupefindDeadlineMs
	} else if out.DeadlineMs < 0 || out.DeadlineMs > DefaultDupefindDeadlineMs {
		return DupefindBudget{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: dupefind deadlineMs budget %d must be within 1..%d", out.DeadlineMs, DefaultDupefindDeadlineMs),
			"field", "deadlineMs")
	}
	return out, nil
}

// DupefindRequest is one scan submission: the caller-chosen,
// caller-authorized root set (spc-* Storage space UIDs).
type DupefindRequest struct {
	Principal string
	RootIDs   []string
	Budget    *DupefindBudget
	// IdempotencyKey drives the operation ledger's replay binding (same key
	// + same params → the recorded row; same key + drifted params → typed
	// IDEMPOTENCY_KEY_REUSED, operation.Store.Create 的既有判定).
	IdempotencyKey string
}

// dupefindParams is the operation's params JSON: pure data the framework
// moves verbatim (the scan is pure read; the ledger rows are the evidence).
type dupefindParams struct {
	Principal string         `json:"principal"`
	RootIDs   []string       `json:"rootIds"`
	Budget    DupefindBudget `json:"budget"`
}

// DupefindResult is the business fact of one settled scan (result_json, flat
// summary+counters; 成员绝不进 result_json).
type DupefindResult struct {
	Truncated   bool   `json:"truncated"`
	TruncatedBy string `json:"truncatedBy,omitempty"`
	// Engine is the scan engine ("builtin" | "fclones", naslo-8youc). Old
	// rows predate the field and read it back absent — 如实的版本事实,不
	// 回填冒充. The分级 process counters (filesSizeClustered/
	// filesPartiallyHashed/filesFullyHashed) are builtin-leg vocabulary:
	// the fclones leg leaves them 0 (the engine does not disclose its
	// internal stages) with the engine word carrying the difference.
	Engine         string `json:"engine,omitempty"`
	FclonesVersion string `json:"fclonesVersion,omitempty"`
	// FclonesSkipped 是 fclones 腿的诚实剔除计数:不属于任何授权根的报告
	// 路径、补 stat 失败/缺席的成员(与自研身份重验跳过同裁决;keepSeq
	// 需要 mtimeNs/ino,报告不含)。0 省略。
	FclonesSkipped       int64 `json:"fclonesSkipped,omitempty"`
	FilesWalked          int64 `json:"filesWalked"`
	FilesSizeClustered   int64 `json:"filesSizeClustered"`
	FilesPartiallyHashed int64 `json:"filesPartiallyHashed"`
	FilesFullyHashed     int64 `json:"filesFullyHashed"`
	SkippedNonRegular    int64 `json:"skippedNonRegular"`
	GroupsFound          int64 `json:"groupsFound"`
	WastedBytes          int64 `json:"wastedBytes"`
}

// markTruncated records the FIRST budget axis that bit (later axes would
// never have been reached — the disclosure names the binding constraint).
func (r *DupefindResult) markTruncated(by string) {
	if !r.Truncated {
		r.Truncated = true
		r.TruncatedBy = by
	}
}

// dupefindFile is one walked regular file (scan-time observation).
type dupefindFile struct {
	rootID  string
	rel     string
	size    int64
	mtimeNs int64
	ino     int64
}

// RegisterDupefindKind registers the dupefind scan verb on the operation
// runner (the trash.go sibling shape). Safe to call after RegisterKinds on
// the SAME runner; a different runner is the same wiring error RegisterKinds
// refuses.
func (s *Service) RegisterDupefindKind(r *operation.Runner) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runner != nil && s.runner != r {
		return errs.E(errs.CodeInternal, "files: service is already registered on another runner")
	}
	r.Register(KindDupefindScan, operation.RecoveryResume, s.handleDupefindScan)
	s.runner = r
	return nil
}

// SubmitDupefindScan accepts one scan. Acceptance gate, in order:
//
//	形状门(principal/rootIds/预算)→ 逐根授权(AuthorizeRoot;未授权/
//	未知同一 NOT_FOUND 词形,先于任何存在性回答)→ 保留期 sweep(同
//	subject 终态旧结果 + 老龄兜底,受理事务内)→ runner.Submit
//	(NORMAL:纯读面,无 confirm 腿)
//
// D-13 零步骤守卫:空 rootIds 是受理即 typed 拒绝——被受理的操作必须有
// 范围可扫。幂等键缺席合法(扫描是纯读报告,重复提交无害;键只是调用方
// 可选的重放把手)。
func (s *Service) SubmitDupefindScan(ctx context.Context, req DupefindRequest) (operation.Operation, error) {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "files: service is not registered on an operation runner")
	}
	if req.Principal == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "files: dupefind principal is required", "field", "principal")
	}
	if len(req.RootIDs) == 0 {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"files: a dupefind scan must carry at least one root id (D-13 零范围守卫)", "field", "rootIds")
	}
	budget := DupefindBudget{}
	if req.Budget != nil {
		budget = *req.Budget
	}
	budget, err := budget.normalized()
	if err != nil {
		return operation.Operation{}, err
	}
	// 归一 rootIds:去重(同一根两次入参自相矛盾,集合语义)后排序
	// (扫描序与 params 冻结序确定性)。
	roots := dupefindNormalizeRoots(req.RootIDs)
	// 授权先行(逐根,c9pm 同钉;未授权/未知同一 NOT_FOUND 词形,零存在性
	// 泄露;证据通道失效逐字上抛,不折成 NOT_FOUND——纪律 5)。
	for _, rootID := range roots {
		if err := s.cfg.Authorizer.AuthorizeRoot(ctx, req.Principal, "files.read", rootID); err != nil {
			if errs.Is(err, errs.CodePermissionDenied) || errs.Is(err, errs.CodeNotFound) {
				return operation.Operation{}, errs.E(errs.CodeNotFound,
					"files: dupefind scan root is not addressable", "rootId", rootID)
			}
			return operation.Operation{}, err
		}
	}
	// 保留期 sweep(受理事务内,naslo-zplfk 裁决):同 subject 终态旧结果
	// + 老龄兜底。授权拒绝先于此(未授权提交不清扫任何行)。
	if err := s.dupefind.sweepSubject(ctx, req.Principal); err != nil {
		return operation.Operation{}, err
	}
	if err := s.dupefind.sweepAged(ctx, jsonx.FormatTime(time.Now().Add(-DupefindRetention))); err != nil {
		return operation.Operation{}, err
	}
	params, err := json.Marshal(dupefindParams{Principal: req.Principal, RootIDs: roots, Budget: budget})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("files: encode dupefind params: %w", err)
	}
	domains := make([]string, 0, len(roots))
	for _, rootID := range roots {
		domains = append(domains, "files/dupefind/"+rootID)
	}
	return runner.Submit(ctx, operation.New{
		Kind:           KindDupefindScan,
		Target:         "files.dupefind/scan",
		Domains:        domains,
		Params:         params,
		Danger:         operation.DangerNormal,
		IdempotencyKey: req.IdempotencyKey,
		Subject:        req.Principal,
	})
}

func dupefindNormalizeRoots(rootIDs []string) []string {
	seen := make(map[string]bool, len(rootIDs))
	out := make([]string, 0, len(rootIDs))
	for _, id := range rootIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// dupefindStop is the internal unwind sentinel for a budget-touched scan:
// NOT an error — the scan settles succeeded with its truncated disclosure.
var errDupefindStop = errors.New("files: dupefind scan budget reached (honest truncation)")

// dupefindAuthorizeRoot 是扫描授权的单一词形:未授权/未知根同一 typed
// NOT_FOUND(反枚举,不泄露存在性);证据通道失效逐字上抛,不折成
// NOT_FOUND(纪律 5)。受理门与 handler 重验共用。
func dupefindAuthorizeRoot(ctx context.Context, a Authorizer, principal, rootID string) error {
	if err := a.AuthorizeRoot(ctx, principal, "files.read", rootID); err != nil {
		if errs.Is(err, errs.CodePermissionDenied) || errs.Is(err, errs.CodeNotFound) {
			return errs.E(errs.CodeNotFound,
				"files: dupefind scan root is not addressable", "rootId", rootID)
		}
		return err
	}
	return nil
}

// handleDupefindScan drives one accepted scan (RecoveryResume: re-entry
// clears its own rows and rescans). Terminal discipline: budget touch →
// succeeded + truncated disclosure; cancel observed at a checkpoint → the
// runner lands cancelled (统一语义); any other failure → failed (typed).
func (s *Service) handleDupefindScan(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p dupefindParams
	if err := json.Unmarshal(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: operation params are not a dupefind scan plan")
	}
	if p.Principal == "" || len(p.RootIDs) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: the dupefind scan plan is incomplete")
	}
	budget, err := p.Budget.normalized()
	if err != nil {
		return nil, err
	}
	// OP-015:恢复续做按当前授权重验(授权拒绝先于任何存在性回答;同一
	// 反枚举词形)。
	for _, rootID := range p.RootIDs {
		if err := dupefindAuthorizeRoot(ctx, s.cfg.Authorizer, p.Principal, rootID); err != nil {
			return nil, err
		}
	}
	// resume 幂等:清自己的旧结果(中断重入从干净台账重扫)。
	if err := s.dupefind.clearScan(ctx, op.ID); err != nil {
		return nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, time.Duration(budget.DeadlineMs)*time.Millisecond)
	defer cancel()

	res := DupefindResult{}
	// 引擎分发(裁决①:装配注入的 fclones 优先,缺席 builtin——域内零
	// 隐式探测)。两引擎同一授权腿/同一台账/同一组语义;差异词形见
	// dupefind_fclones.go 头注。
	if s.dupefindEngineFor() != nil {
		if err := s.dupefindFclonesScan(ctx, dctx, op, p.RootIDs, &res); err != nil {
			if errors.Is(err, errDupefindInterrupted) {
				if ierr := s.interruptDupefindScan(ctx, op.ID,
					"files: the dupefind scan was killed at its budget deadline (fclones engine); re-running is safe"); ierr != nil {
					return nil, ierr
				}
				return nil, nil
			}
			return nil, err
		}
		data, err := json.Marshal(res)
		if err != nil {
			return nil, fmt.Errorf("files: encode dupefind result: %w", err)
		}
		return data, nil
	}
	files, err := s.dupefindWalkPhase(ctx, dctx, op, p.RootIDs, budget.MaxFiles, &res)
	if err != nil && !errors.Is(err, errDupefindStop) {
		return nil, err
	}
	if err := s.dupefindHashPhase(ctx, dctx, op, files, budget.MaxHashBytes, &res); err != nil &&
		!errors.Is(err, errDupefindStop) {
		return nil, err
	}
	data, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("files: encode dupefind result: %w", err)
	}
	return data, nil
}

// dupefindCheckpoint is the per-unit observation point: a parent-ctx cancel
// is the Runner 统一语义 (return ctx.Err(), the row lands cancelled); the
// deadline ctx is a BUDGET, not a cancel — it marks the honest truncation and
// unwinds the scan for a succeeded settle.
func dupefindCheckpoint(ctx, dctx context.Context, res *DupefindResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if dctx.Err() != nil {
		res.markTruncated(dupefindTruncatedDeadline)
		return errDupefindStop
	}
	return nil
}

// dupefindWalkPhase anchors and streams every root once (分级扫描第 1 级).
// Only regular files are collected; symlinks and special objects are skipped
// into SkippedNonRegular (honest disclosure); reserved namespaces are data-
// plane invisible (skipped, not counted — they are not part of the space's
// file universe); a nested mount is a typed refusal (DATA-006: outside the
// imported tree, never served). maxFiles touch marks the truncation and
// unwinds (errDupefindStop).
func (s *Service) dupefindWalkPhase(ctx, dctx context.Context, op operation.Operation, rootIDs []string, maxFiles int64, res *DupefindResult) ([]dupefindFile, error) {
	files := make([]dupefindFile, 0, 64)
	for _, rootID := range rootIDs {
		if err := dupefindCheckpoint(ctx, dctx, res); err != nil {
			return files, err
		}
		root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
		if err != nil {
			return nil, err
		}
		err = s.dupefindWalkDir(ctx, dctx, op.ID, root, rootID, &root.pin, "", maxFiles, res, &files)
		release()
		if err != nil {
			if errors.Is(err, errDupefindStop) {
				return files, err
			}
			return nil, err
		}
	}
	return files, nil
}

// dupefindWalkDir recurses one pinned directory (anchored fd chain: the
// pin's OWN fd streams entries, children resolve O_NOFOLLOW from that pin
// with dev revalidation, walkTreeFrom 同族纪律 — the recursion descends the
// CHILD pins, never re-lists the root). The caller owns pin and closes it.
func (s *Service) dupefindWalkDir(ctx, dctx context.Context, opID string, root *Root, rootID string, pin *dirPin, prefix string, maxFiles int64, res *DupefindResult, files *[]dupefindFile) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	streamFd, oerr := unix.Openat(pin.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if oerr != nil {
		return fmt.Errorf("files: dupefind walk open stream %s: %w", prefix, oerr)
	}
	sf := os.NewFile(uintptr(streamFd), prefix)
	entries, rerr := sf.ReadDir(-1)
	sf.Close()
	if rerr != nil {
		return fmt.Errorf("files: dupefind walk read dir %s: %w", prefix, rerr)
	}
	for _, de := range entries {
		// 逐条目检查点:父 ctx 取消 = Runner 统一语义;dctx 到点 = 预算
		// 截断(诚实停机,不是取消)。
		if err := dupefindCheckpoint(ctx, dctx, res); err != nil {
			return err
		}
		if IsReservedSegment(de.Name()) {
			continue // 数据面不可见的保留命名空间(.zfs/staging/.naslo-trash)
		}
		st, serr := fstatAtNoFollow(pin.fd, de.Name())
		if serr != nil {
			return fmt.Errorf("files: dupefind walk probe %s/%s: %w", prefix, de.Name(), serr)
		}
		if int64(st.Dev) != root.pin.id.Dev {
			return mountBoundary(de.Name(), int64(st.Dev), root.pin.id.Dev)
		}
		rel := de.Name()
		if prefix != "" {
			rel = prefix + "/" + rel
		}
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			child, cerr := root.openDirSegment(pin, de.Name())
			if cerr != nil {
				// 竞态消失(目录在本轮遍历中被删)是诚实缺席,跳过;
				// 其余(含嵌套挂载 MOUNT_BOUNDARY)逐字上抛。
				if errs.Is(cerr, errs.CodeNotFound) {
					continue
				}
				return fmt.Errorf("files: dupefind walk open dir %s: %w", rel, cerr)
			}
			if werr := s.dupefindWalkDir(ctx, dctx, opID, root, rootID, child, rel, maxFiles, res, files); werr != nil {
				child.Close()
				return werr
			}
			child.Close()
		case unix.S_IFREG:
			if res.FilesWalked >= maxFiles {
				res.markTruncated(dupefindTruncatedMaxFiles)
				return errDupefindStop
			}
			res.FilesWalked++
			*files = append(*files, dupefindFile{
				rootID:  rootID,
				rel:     rel,
				size:    st.Size,
				mtimeNs: st.Mtim.Sec*1e9 + st.Mtim.Nsec,
				ino:     int64(st.Ino),
			})
			// 测试缝(生产 nil):确定性取消钉测借它发出真实的
			// runner.Cancel;下一个检查点观察 ctx,行为不变。
			if s.cfg.DupefindCancelAfterWalk != nil {
				s.cfg.DupefindCancelAfterWalk(opID)
			}
			if res.FilesWalked%dupefindProgressStride == 0 {
				if err := s.dupefindReportProgress(ctx, opID, res.FilesWalked, 0); err != nil {
					return err
				}
			}
		default:
			// symlink / FIFO / device / socket:跳过并诚实计数(设计裁决)。
			res.SkippedNonRegular++
		}
	}
	return nil
}

// dupefindReportProgress writes one progress row (walk 阶段 Total=0 诚实;
// hash 阶段 Total=候选数)。SetProgress 的 refused write 是行已离开本
// claim cycle 的 logged no-op(Runner 语义),error 才是证据通道失效。
// 进度读经 runner.Get 取当前行的 ClaimEpoch(进度写钉 claim cycle,
// naslo-t9rc)。
func (s *Service) dupefindReportProgress(ctx context.Context, opID string, done, total int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return nil
	}
	op, err := runner.Get(ctx, opID)
	if err != nil {
		return fmt.Errorf("files: dupefind progress read: %w", err)
	}
	return runner.SetProgress(ctx, opID, op.ClaimEpoch, done, total)
}

// ---------------------------------------------------------------------------
// Hash phases (分级扫描第 2/3 级) 与结果落库.
// ---------------------------------------------------------------------------

// dupefindHashPhase runs the partial-hash and full-hash legs over the walked
// files. Clustering: same-size clusters (≥2 members) enter the partial leg;
// partial-identical sub-clusters enter the full leg; full-identical
// sub-clusters ARE the groups, persisted incrementally as they complete
// (组行+成员行一个写事务,大扫描不留全内存组集).
//
// 确定性序:尺寸簇按 size 降序(最大浪费先落库,seq=完成序),簇内成员按
// (rootID, relPath) 升序;部分子簇按部分摘要升序;全量组按全量摘要升序。
// maxHashBytes 触达 → 截断披露 + 停止哈希腿(诚实停机,已落库组保留)。
func (s *Service) dupefindHashPhase(ctx, dctx context.Context, op operation.Operation, files []dupefindFile, maxHashBytes int64, res *DupefindResult) error {
	opID := op.ID
	// 同尺寸预聚类:只有 ≥2 的簇是候选(单例文件没有重复可能性)。
	bySize := make(map[int64][]dupefindFile)
	for _, f := range files {
		bySize[f.size] = append(bySize[f.size], f)
	}
	sizes := make([]int64, 0, len(bySize))
	for size, cluster := range bySize {
		if len(cluster) >= 2 {
			sizes = append(sizes, size)
		}
	}
	sort.Slice(sizes, func(i, j int) bool { return sizes[i] > sizes[j] }) // size 降序
	for _, size := range sizes {
		cluster := bySize[size]
		sort.Slice(cluster, func(i, j int) bool {
			if cluster[i].rootID != cluster[j].rootID {
				return cluster[i].rootID < cluster[j].rootID
			}
			return cluster[i].rel < cluster[j].rel
		})
		res.FilesSizeClustered += int64(len(cluster))
	}
	if res.FilesSizeClustered == 0 {
		return nil
	}

	// 部分哈希腿(头 64 KiB;≥1 MiB 加尾 64 KiB)。簇按 size 降序、成员按
	// (rootID, relPath) 序处理;部分摘要相同 → 全量候选队列(确定性序)。
	hashBytes := int64(0)
	type fullCandidate struct {
		size    int64
		partial string
		files   []dupefindFile
	}
	fullQueue := make([]fullCandidate, 0, 8)
	for _, size := range sizes {
		cluster := bySize[size]
		byPartial := make(map[string][]dupefindFile, len(cluster))
		for _, f := range cluster {
			if err := dupefindCheckpoint(ctx, dctx, res); err != nil {
				return err
			}
			cost := dupefindPartialCost(f.size)
			if hashBytes+cost > maxHashBytes {
				res.markTruncated(dupefindTruncatedMaxHashBytes)
				return errDupefindStop
			}
			digest, ok, err := s.dupefindHashOne(ctx, f.rootID, f, dupefindLegPartial, &hashBytes)
			if err != nil {
				return err
			}
			if !ok {
				continue // walk 与 hash 之间身份漂移/源消失:跳过本次观察
			}
			res.FilesPartiallyHashed++
			byPartial[digest] = append(byPartial[digest], f)
			if res.FilesPartiallyHashed%dupefindProgressStride == 0 {
				if err := s.dupefindReportProgress(ctx, opID, res.FilesPartiallyHashed, res.FilesSizeClustered); err != nil {
					return err
				}
			}
		}
		partials := make([]string, 0, len(byPartial))
		for digest := range byPartial {
			partials = append(partials, digest)
		}
		sort.Strings(partials)
		for _, digest := range partials {
			members := byPartial[digest]
			if len(members) < 2 {
				continue
			}
			fullQueue = append(fullQueue, fullCandidate{size: size, partial: digest, files: members})
		}
		if err := s.dupefindReportProgress(ctx, opID, res.FilesPartiallyHashed, res.FilesSizeClustered); err != nil {
			return err
		}
	}

	// 全量候选集此时才可证明:进度 Total 扩到 sizeClustered+fullCandidates。
	fullCandidateCount := int64(0)
	for _, c := range fullQueue {
		fullCandidateCount += int64(len(c.files))
	}
	if err := s.dupefindReportProgress(ctx, opID, res.FilesSizeClustered, res.FilesSizeClustered+fullCandidateCount); err != nil {
		return err
	}

	// 全量 sha256 腿:部分相同簇才进入(设计裁决);全量摘要相同 ≥2 → 组。
	for _, c := range fullQueue {
		byDigest := make(map[string][]dupefindFile, len(c.files))
		for _, f := range c.files {
			if err := dupefindCheckpoint(ctx, dctx, res); err != nil {
				return err
			}
			if hashBytes+f.size > maxHashBytes {
				res.markTruncated(dupefindTruncatedMaxHashBytes)
				return errDupefindStop
			}
			digest, ok, err := s.dupefindHashOne(ctx, f.rootID, f, dupefindLegFull, &hashBytes)
			if err != nil {
				return err
			}
			if !ok {
				continue // 身份漂移/源消失:跳过本次观察
			}
			res.FilesFullyHashed++
			byDigest[digest] = append(byDigest[digest], f)
			if err := s.dupefindReportProgress(ctx, opID, res.FilesSizeClustered+res.FilesFullyHashed,
				res.FilesSizeClustered+fullCandidateCount); err != nil {
				return err
			}
		}
		digests := make([]string, 0, len(byDigest))
		for digest := range byDigest {
			digests = append(digests, digest)
		}
		sort.Strings(digests)
		for _, digest := range digests {
			members := byDigest[digest]
			if len(members) < 2 {
				continue
			}
			if err := s.dupefindPersistGroup(ctx, opID, digest, c.size, members, res); err != nil {
				return err
			}
		}
	}
	return nil
}

// dupefindPersistGroup persists one completed group with its members in one
// transaction and advances the counters (seq = 完成序; wastedBytes =
// size×(count−1); keepSeq = 最旧 mtime,并列取 (rootId, relPath) 字典序
// 最小——纯展示标记).
func (s *Service) dupefindPersistGroup(ctx context.Context, scanUID, digest string, size int64, members []dupefindFile, res *DupefindResult) error {
	// 成员稳定序 (rootID, relPath)(hash 腿已按簇序排序;此处再排序一次
	// 防御未来的调用形状变化)。
	sorted := append([]dupefindFile(nil), members...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].rootID != sorted[j].rootID {
			return sorted[i].rootID < sorted[j].rootID
		}
		return sorted[i].rel < sorted[j].rel
	})
	keepSeq := int64(1)
	oldest := sorted[0].mtimeNs
	for i, m := range sorted {
		if m.mtimeNs < oldest {
			oldest = m.mtimeNs
			keepSeq = int64(i + 1)
		}
	}
	records := make([]DupefindMemberRecord, 0, len(sorted))
	for i, m := range sorted {
		records = append(records, DupefindMemberRecord{
			ScanUID: scanUID, GroupSeq: res.GroupsFound + 1, Seq: int64(i + 1),
			RootID: m.rootID, RelPath: m.rel, Size: m.size, MtimeNs: m.mtimeNs, Ino: m.ino,
		})
	}
	group := DupefindGroupRecord{
		UID:         ids.NewUID("dpg-"),
		ScanUID:     scanUID,
		Seq:         res.GroupsFound + 1,
		Digest:      digest,
		Size:        size,
		Count:       int64(len(sorted)),
		WastedBytes: size * (int64(len(sorted)) - 1),
		KeepSeq:     keepSeq,
		CreatedAt:   jsonx.FormatTime(time.Now()),
	}
	if err := s.dupefind.insertGroup(ctx, group, records); err != nil {
		return err
	}
	res.GroupsFound++
	res.WastedBytes += group.WastedBytes
	return nil
}

// dupefindPartialCost is the bytes a partial hash reads for one file
// (head 64 KiB; ≥1 MiB adds the tail window) — the budget axis for the
// partial leg.
func dupefindPartialCost(size int64) int64 {
	cost := size
	if cost > dupefindHeadWindow {
		cost = dupefindHeadWindow
	}
	if size >= dupefindTailThreshold {
		cost += dupefindTailWindow
	}
	return cost
}

// dupefindHashKind selects the digest leg for one file: full=false is the
// partial leg (head/tail windows), full=true streams the whole file.
type dupefindHashKind bool

const (
	dupefindLegPartial dupefindHashKind = false
	dupefindLegFull    dupefindHashKind = true
)

// dupefindPartialDigestFile hashes head 64 KiB (plus the tail window for
// ≥1 MiB files) — the cheap discriminator of the same-size clusters. The
// partial leg rides zeebo/xxh3 (naslo-20gmi, BSD-2, go.mod 钉 v1.1.0):
// a partial digest is an IN-MEMORY cluster key only — it never reaches the
// wire, the ledger rows, or the full-identity digest (dupefind_groups.digest
// stays the full SHA-256 hex), so its word form is a process-internal
// detail: xxh3.Hash is uint64 → 16 hex 定宽 big-endian(v1.1.0 API 名
// Hash;旧票面词 Sum64 是更名前形状)。同长度窗拼接后一次 Hash;固定
// 宽度十六进制保持 partials 的 sort.Strings 确定性序不变。
func dupefindPartialDigestFile(file *os.File, size int64) (string, int64, error) {
	head := make([]byte, min64(size, dupefindHeadWindow))
	if _, err := io.ReadFull(file, head); err != nil {
		return "", 0, fmt.Errorf("files: dupefind partial read head: %w", err)
	}
	buf := head
	cost := int64(len(head))
	if size >= dupefindTailThreshold {
		tail := make([]byte, dupefindTailWindow)
		if _, err := file.ReadAt(tail, size-dupefindTailWindow); err != nil {
			return "", 0, fmt.Errorf("files: dupefind partial read tail: %w", err)
		}
		buf = append(head, tail...) // head 的 cap==len,append 必新分配
		cost += dupefindTailWindow
	}
	sum := xxh3.Hash(buf)
	return hex.EncodeToString(binary.BigEndian.AppendUint64(nil, sum)), cost, nil
}

// dupefindFullDigestFile streams the whole file through SHA-256 (hex 词形与
// write_tree.go digestOpenLeaf 同款).
func dupefindFullDigestFile(file *os.File, size int64) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, file)
	if err != nil {
		return "", 0, fmt.Errorf("files: dupefind full read: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// dupefindHashOne opens the file anchored under its root (per-call pin:
// openRead = 逐段 openat O_NOFOLLOW + dev 复验,不跨哈希阶段持锚),
// revalidates the walk-time identity, runs the selected digest leg and
// closes everything. ok=false is the honest skip (source vanished
// NOT_FOUND-family, or the identity drifted between walk and hash);
// ok=true carries the digest. Any other failure is an evidence-channel
// refusal (fail-closed).
func (s *Service) dupefindHashOne(ctx context.Context, rootID string, f dupefindFile, leg dupefindHashKind, hashBytes *int64) (string, bool, error) {
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return "", false, err
	}
	defer release()
	file, id, err := root.openRead(f.rel)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", false, nil // walk 与 hash 之间消失:诚实缺席
		}
		return "", false, fmt.Errorf("files: dupefind open %s/%s: %w", f.rootID, f.rel, err)
	}
	defer file.Close()
	if id.Ino != f.ino || id.MtimeNs != f.mtimeNs || id.Size != f.size {
		return "", false, nil // 身份漂移:不再是稳定的重复候选
	}
	digest, cost, err := runDupefindLeg(leg, file, f.size)
	if err != nil {
		return "", false, fmt.Errorf("files: dupefind hash %s/%s: %w", f.rootID, f.rel, err)
	}
	if leg == dupefindLegFull && cost != f.size {
		return "", false, nil // 读取量与观察尺寸不符:文件在读中变化
	}
	*hashBytes += cost
	return digest, true, nil
}

// runDupefindLeg dispatches one digest leg.
func runDupefindLeg(leg dupefindHashKind, file *os.File, size int64) (string, int64, error) {
	if leg == dupefindLegFull {
		return dupefindFullDigestFile(file, size)
	}
	return dupefindPartialDigestFile(file, size)
}

// ---------------------------------------------------------------------------
// Result read faces (分组结果读取面).
// ---------------------------------------------------------------------------

// DupefindScanGroups pages one scan's groups (keyset on (scan_uid, seq),
// seq ascending = 完成序). The ownership gate answers the ONE typed
// NOT_FOUND for unknown uid / non-dupefind kind / foreign subject
// (non-admin) — no second answer shape to enumerate against (operations
// 属主鉴别同词形). admin=true is the deployment-level fact face.
func (s *Service) DupefindScanGroups(ctx context.Context, principal string, admin bool, scanUID string, afterSeq int64, limit int) ([]DupefindGroupRecord, bool, error) {
	if err := s.dupefindScanVisible(ctx, principal, admin, scanUID); err != nil {
		return nil, false, err
	}
	if limit <= 0 || limit > DupefindPageLimit {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: dupefind groups limit must be within 1..%d", DupefindPageLimit), "field", "limit")
	}
	if afterSeq < 0 {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"files: dupefind groups cursor must be a group continuation anchor", "field", "cursor")
	}
	return s.dupefind.listGroups(ctx, scanUID, afterSeq, int64(limit))
}

// DupefindScanMembers pages one group's members (keyset on
// (scan_uid, group_seq, seq), seq ascending = (root_id, rel_path) 稳定序).
func (s *Service) DupefindScanMembers(ctx context.Context, principal string, admin bool, scanUID string, groupSeq, afterSeq int64, limit int) ([]DupefindMemberRecord, bool, error) {
	if err := s.dupefindScanVisible(ctx, principal, admin, scanUID); err != nil {
		return nil, false, err
	}
	if groupSeq <= 0 {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"files: dupefind group seq must be positive", "field", "groupSeq")
	}
	if limit <= 0 || limit > DupefindPageLimit {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("files: dupefind members limit must be within 1..%d", DupefindPageLimit), "field", "limit")
	}
	if afterSeq < 0 {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"files: dupefind members cursor must be a member continuation anchor", "field", "cursor")
	}
	return s.dupefind.listMembers(ctx, scanUID, groupSeq, afterSeq, int64(limit))
}

// dupefindGroupCount is the ledger-counting probe (the sweep/resume pins
// read it).
func (s *Service) dupefindGroupCount(ctx context.Context, scanUID string) (int64, error) {
	return s.dupefind.groupCount(ctx, scanUID)
}
