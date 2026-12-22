package content

// service.go — 内容索引服务(naslo-d9x.7):按 SharedFolder 的启用登记、
// 增量扫描 pass、全量重建与权限过滤查询。
//
// 纪律对齐(persistence.md):文件读取在一切写事务外;doc 行与 FTS 行
// 成对落、成对删,永远在同一个写事务里(index.go);每次写后 RowsAffected
// 两段式(policy.go);时间戳 jsonx.FormatTime 定宽 UTC;写后必观察
// (EnableIndex 落行后重读验证,ACK 不是证据)。
//
// 并发纪律:RunPass(周期腿)与 Reindex(用户重建腿)可能并发;两条腿
// 的 folder 级互斥用 busy 闸——后到者 typed SERVER_BUSY 诚实拒绝(不排队
// 盲重),绝不两个 pass 交错写同一 folder 的索引行。

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB is the persistence surface the content domain consumes (the
// consumer-side small interface matching the control database's Mutate/Read;
// the assembly injects *sqlite.DB).
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// Authorizer is the injected current-authorization port (the OP-015 files
// shape: 授权判定在域、装配在 cmd;architecture.md §6.3「查询…均按当前
// 权限检查;索引记录不授予文件访问权」).
type Authorizer interface {
	// Authorize reports whether principal may perform action on path.
	// The path is the folder-anchor-joined view-root-relative path the
	// files domain authorizes on (policy anchor joined with the indexed
	// relative path); any non-nil error is a refusal (fail-closed).
	Authorize(ctx context.Context, principal, action, path string) error
}

// ActionRead is the query-side authorization action (读取意图:全文检索
// 命中即内容读取)。装配侧的授权词表必须收录它(cmd wiring 需求);
// 缺词的 authorizer 恒拒 → 查询恒空,fail-closed。
const ActionRead = "files.read"

// FolderRoots resolves a SharedFolder uid to its real local directory (the
// scan root). The content domain never imports sharing/storage (archtest
// rule (a)); the assembly implements this port from those domains' facts.
type FolderRoots interface {
	// ResolveFolderRoot returns the absolute, real directory backing the
	// folder. A missing/unresolvable folder is a typed error — the pass
	// records it per-folder and moves on (诚实降级,不猜路径).
	ResolveFolderRoot(ctx context.Context, folderUID string) (string, error)
}

// Resource limits. Every value is a config decision pinned by tests
// (architecture.md §6.3: 全文检索与预览有资源上限); zero takes the
// default, negative is refused at construction.
const (
	// DefaultMaxFilesPerPass bounds one pass per folder: at most this many
	// candidate entries are READ per pass; a bigger tree reports
	// WindowExhausted honestly and the next pass RESUMES after the last
	// processed entry via the per-folder cursor (naslo-shoo0:名序断点续走,
	// 窗口分摊,不吞主循环——「下一拍可继续」由游标兑现).
	DefaultMaxFilesPerPass = 4096
	// DefaultMaxWalkEntriesPerPass bounds one pass's WALKED segment: at most
	// this many entries after the resume marker are processed per pass —
	// text candidates AND skipped-type alike (skipped-type never reads bytes
	// but is still walk work; 无上限的走查段会被纯类型跳过撑爆). A capped
	// segment is an honest partial: the processed sub-segment is still swept
	// (范围证明成立) and the cursor advances past it, so every pass makes
	// progress and rotation covers the whole tree at any folder size.
	DefaultMaxWalkEntriesPerPass = 8192
	// DefaultMaxFileBytes caps one file's indexed body: the reader never
	// pulls more than this many bytes into memory per file. One ingest
	// transaction's payload is bounded by IngestBatch × MaxFileBytes.
	DefaultMaxFileBytes = 1 << 20 // 1 MiB
	// DefaultIngestBatch bounds one ingest transaction (doc+FTS pairs).
	DefaultIngestBatch = 64
	// DefaultInventoryBudget bounds the per-folder inventory load (witness
	// map + deletion sweep); a folder with more indexed docs reports the
	// overflow honestly (its sweep waits for an explicit Reindex).
	DefaultInventoryBudget = 8192
	// DefaultMaxQueryResults is the per-query hit ceiling.
	DefaultMaxQueryResults = 20
	// MaxQueryResultsCap is the hard wire cap a caller cannot raise.
	MaxQueryResultsCap = 100
	// DefaultMaxQueryTerms caps one parsed query's term count.
	DefaultMaxQueryTerms = 8
	// DefaultMaxQueryTermBytes caps one term's byte length.
	DefaultMaxQueryTermBytes = 64
	// DefaultMaxQueryBytes caps the raw query string.
	DefaultMaxQueryBytes = 512
	// queryCandidateFactor is the over-fetch budget for authorization
	// filtering: at most factor×limit ranked candidates are examined per
	// query (bounded work; a query whose whole candidate budget is denied
	// returns fewer hits honestly, with DeniedCount saying so).
	queryCandidateFactor = 4
)

// Config configures a Service.
type Config struct {
	MaxFilesPerPass       int
	MaxWalkEntriesPerPass int
	MaxFileBytes          int
	IngestBatch           int
	InventoryBudget       int
	MaxQueryResults       int
	MaxQueryTerms         int
	MaxQueryTermBytes     int
	MaxQueryBytes         int
}

func (c Config) normalized() (Config, error) {
	out := c
	switch {
	case out.MaxFilesPerPass == 0:
		out.MaxFilesPerPass = DefaultMaxFilesPerPass
	case out.MaxFilesPerPass < 1:
		return out, errs.E(errs.CodeInternal, "content: MaxFilesPerPass must be >= 1")
	}
	switch {
	case out.MaxWalkEntriesPerPass == 0:
		out.MaxWalkEntriesPerPass = DefaultMaxWalkEntriesPerPass
	case out.MaxWalkEntriesPerPass < 1:
		return out, errs.E(errs.CodeInternal, "content: MaxWalkEntriesPerPass must be >= 1")
	}
	switch {
	case out.MaxFileBytes == 0:
		out.MaxFileBytes = DefaultMaxFileBytes
	case out.MaxFileBytes < 1:
		return out, errs.E(errs.CodeInternal, "content: MaxFileBytes must be >= 1")
	}
	switch {
	case out.IngestBatch == 0:
		out.IngestBatch = DefaultIngestBatch
	case out.IngestBatch < 1:
		return out, errs.E(errs.CodeInternal, "content: IngestBatch must be >= 1")
	}
	switch {
	case out.InventoryBudget == 0:
		out.InventoryBudget = DefaultInventoryBudget
	case out.InventoryBudget < 1:
		return out, errs.E(errs.CodeInternal, "content: InventoryBudget must be >= 1")
	}
	switch {
	case out.MaxQueryResults == 0:
		out.MaxQueryResults = DefaultMaxQueryResults
	case out.MaxQueryResults < 1:
		return out, errs.E(errs.CodeInternal, "content: MaxQueryResults must be >= 1")
	}
	if out.MaxQueryResults > MaxQueryResultsCap {
		out.MaxQueryResults = MaxQueryResultsCap
	}
	switch {
	case out.MaxQueryTerms == 0:
		out.MaxQueryTerms = DefaultMaxQueryTerms
	case out.MaxQueryTerms < 1:
		return out, errs.E(errs.CodeInternal, "content: MaxQueryTerms must be >= 1")
	}
	switch {
	case out.MaxQueryTermBytes == 0:
		out.MaxQueryTermBytes = DefaultMaxQueryTermBytes
	case out.MaxQueryTermBytes < 1:
		return out, errs.E(errs.CodeInternal, "content: MaxQueryTermBytes must be >= 1")
	}
	switch {
	case out.MaxQueryBytes == 0:
		out.MaxQueryBytes = DefaultMaxQueryBytes
	case out.MaxQueryBytes < 1:
		return out, errs.E(errs.CodeInternal, "content: MaxQueryBytes must be >= 1")
	}
	return out, nil
}

// Service is the content index service. All methods are safe for concurrent
// use.
type Service struct {
	db    ControlDB
	roots FolderRoots
	authz Authorizer
	// audit is the injected audit emission seam (naslo-9v42, archtest rule
	// (a)): the audit-domain writer arrives via NewService.
	audit AuditEmitter
	cfg   Config
	now   func() time.Time

	// busyGate serializes the two pass legs (periodic RunPass vs user
	// Reindex) per single busy folder claim. A full pass claims folders one
	// at a time; a concurrent leg arriving mid-pass is refused with typed
	// SERVER_BUSY on the colliding folder (诚实拒绝,不交错写).
	busyMu  sync.Mutex
	busySet map[string]bool

	// cursors is the per-folder resume state (naslo-shoo0): folderUID → the
	// last entry's rel processed by the folder's most recent pass (in
	// WalkDir order). The next pass resumes strictly after it. In-memory
	// only — a restart resets every folder to a from-root walk honestly
	// (重启重置); Reindex, DisableIndex and a completed tree walk reset it
	// too; a missing marker entry falls back to the root (标记失踪=回退).
	cursorMu sync.Mutex
	cursors  map[string]string
}

// NewService builds the service. roots, authz and audit are required —
// 构造期拒绝 nil,没有 fail-open 的默认放行或默认路径表.
func NewService(db ControlDB, roots FolderRoots, authz Authorizer, audit AuditEmitter, cfg Config) (*Service, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "content: service requires a control database")
	}
	if roots == nil {
		return nil, errs.E(errs.CodeInternal, "content: service requires a FolderRoots port (nil 不可默认)")
	}
	if authz == nil {
		return nil, errs.E(errs.CodeInternal,
			"content: Authorizer is required (授权判定在域、装配在 cmd;nil 不默认放行)")
	}
	if audit == nil {
		return nil, errs.E(errs.CodeInternal,
			"content: AuditEmitter is required (审计发射在 audit 域、装配在 cmd;nil 不默认)")
	}
	c, err := cfg.normalized()
	if err != nil {
		return nil, err
	}
	now := time.Now
	_ = now // (injected clock rides the assembly; domain time is bookkeeping only)
	return &Service{
		db:      db,
		roots:   roots,
		authz:   authz,
		audit:   audit,
		cfg:     c,
		busySet: map[string]bool{},
		cursors: map[string]string{},
	}, nil
}

// resumeMarker reads the folder's resume cursor ("" = walk from the root).
func (s *Service) resumeMarker(folderUID string) string {
	s.cursorMu.Lock()
	defer s.cursorMu.Unlock()
	return s.cursors[folderUID]
}

// setCursor writes the folder's resume cursor; an empty marker clears it.
func (s *Service) setCursor(folderUID, marker string) {
	s.cursorMu.Lock()
	defer s.cursorMu.Unlock()
	if marker == "" {
		delete(s.cursors, folderUID)
		return
	}
	s.cursors[folderUID] = marker
}

// ---------------------------------------------------------------------------
// Per-folder enable register (architecture.md §6.3: 索引按目录开启).
// ---------------------------------------------------------------------------

// EnableIndex turns content indexing on for one SharedFolder. Re-enable
// re-pins the anchor (anchor 改变需重新启用,trash 同款);the next pass
// (or an explicit Reindex) fills the index.
func (s *Service) EnableIndex(ctx context.Context, folderUID, spaceUID, anchorRel string, actor ...string) error {
	if folderUID == "" {
		return errs.E(errs.CodeSchemaInvalid, "content: folder uid is required", "field", "folderUid")
	}
	caller, err := contentAuditContext(actor)
	if err != nil {
		return err
	}
	anchor, err := normalizeAnchor(anchorRel)
	if err != nil {
		return err
	}
	now := jsonx.FormatTime(time.Now())
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		before, err := contentPolicyEnabledTx(ctx, tx, folderUID)
		if err != nil {
			return err
		}
		n, err := opdb.New(tx).EnableContentIndexPolicy(ctx, opdb.EnableContentIndexPolicyParams{
			FolderUid: folderUID,
			SpaceUid:  spaceUID,
			AnchorRel: anchor,
			UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("content: enable policy: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("content: enable policy affected %d rows, want 1", n))
		}
		if err := observePolicyTx(ctx, tx, folderPolicy{
			FolderUID: folderUID,
			SpaceUID:  spaceUID,
			AnchorRel: anchor,
			enabled:   true,
			found:     true,
		}); err != nil {
			return err
		}
		return s.audit.AppendSearchAuditTx(ctx, tx, SearchAuditEvent{
			Source: caller.source, ActorID: caller.actor, Action: auditActionSearchPolicySet,
			Target: folderUID, Result: auditResultOK,
			Details: map[string]string{"enabled_before": strconv.FormatBool(before), "enabled_after": "true"},
		})
	})
	if err != nil {
		return err
	}
	// 写后必观察:the upsert ACK is not evidence; the committed row is.
	return s.observePolicy(ctx, folderPolicy{
		FolderUID: folderUID,
		SpaceUID:  spaceUID,
		AnchorRel: anchor,
		enabled:   true,
		found:     true,
	})
}

// observePolicy re-reads the policy row after a write and refuses if the
// committed state does not show the accepted policy values.
func (s *Service) observePolicy(ctx context.Context, want folderPolicy) error {
	p, err := s.policy(ctx, want.FolderUID)
	if err != nil {
		return fmt.Errorf("content: observe policy %s: %w", want.FolderUID, err)
	}
	if !p.found || p.enabled != want.enabled || (want.enabled && (p.SpaceUID != want.SpaceUID || p.AnchorRel != want.AnchorRel)) {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("content: policy %s did not persist with the requested values (写后必观察)", want.FolderUID))
	}
	return nil
}

// DisableIndex turns indexing off for one SharedFolder and DROPS the
// folder's derived rows (doc+FTS 同事务删空):索引是可重建派生内容,
// 禁用即删空——查询侧不再有可命中面,文件本体不动(与回收站「停用保留
// 条目」相反:条目是事实,索引不是)。重新启用由下一次 pass 或显式
// Reindex 重建。未启用过的 folder 的禁用也是幂等成功(删空零行 = 目标
// 状态已达成,不是错误)。
func (s *Service) DisableIndex(ctx context.Context, folderUID string, actor ...string) error {
	if folderUID == "" {
		return errs.E(errs.CodeSchemaInvalid, "content: folder uid is required", "field", "folderUid")
	}
	caller, err := contentAuditContext(actor)
	if err != nil {
		return err
	}
	now := jsonx.FormatTime(time.Now())
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		before, err := contentPolicyEnabledTx(ctx, tx, folderUID)
		if err != nil {
			return err
		}
		n, err := opdb.New(tx).DisableContentIndexPolicy(ctx, opdb.DisableContentIndexPolicyParams{
			FolderUid: folderUID,
			UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("content: disable policy: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("content: disable policy affected %d rows, want 1", n))
		}
		if err := observePolicyTx(ctx, tx, folderPolicy{FolderUID: folderUID}); err != nil {
			return err
		}
		if err := deleteFolderIndexTx(ctx, tx, folderUID); err != nil {
			return err
		}
		return s.audit.AppendSearchAuditTx(ctx, tx, SearchAuditEvent{
			Source: caller.source, ActorID: caller.actor, Action: auditActionSearchPolicySet,
			Target: folderUID, Result: auditResultOK,
			Details: map[string]string{"enabled_before": strconv.FormatBool(before), "enabled_after": "false"},
		})
	})
	if err != nil {
		return err
	}
	// The derived rows are gone — the resume cursor would point into a
	// cleared index; reset it so a re-enable walks from the root.
	s.setCursor(folderUID, "")
	return s.observePolicy(ctx, folderPolicy{FolderUID: folderUID})
}

// ---------------------------------------------------------------------------
// Scanning passes.
// ---------------------------------------------------------------------------

// FolderPass is one folder's pass report (the honest business fact of one
// scan leg; WindowExhausted/WalkCapped mean the tree was NOT fully walked —
// the pass covers the segment after the resume cursor only, and the next
// pass continues from there).
type FolderPass struct {
	FolderUID       string `json:"folderUid"`
	Indexed         int    `json:"indexed"`
	Unchanged       int    `json:"unchanged"`
	SkippedType     int    `json:"skippedType"`
	SkippedOversize int    `json:"skippedOversize"`
	Removed         int    `json:"removed"`
	Swept           bool   `json:"swept"`
	WindowExhausted bool   `json:"windowExhausted"`
	// WalkCapped reports that the walk-entry limit (not the read window)
	// stopped this pass's segment: the processed sub-segment was still
	// swept and the cursor advanced past it (诚实 partial,进度不断).
	WalkCapped bool `json:"walkCapped"`
	// Error is the per-folder failure text; "" = the folder pass completed
	// without reservation. A folder failure never fails the whole pass
	// (notifyWorker 纪律:typed 失败记事实、不停摆,下一拍可继续).
	Error string `json:"error,omitempty"`
}

// PassReport is one RunPass/Reindex outcome across folders.
type PassReport struct {
	Folders      []FolderPass `json:"folders"`
	AuditWarning string       `json:"auditWarning,omitempty"`
}

// RunPass is the periodic-scan leg: for every ENABLED folder, walk the
// tree's segment after the folder's resume cursor within the bounded read
// window and walk-entry limit, upsert changed/new docs, and sweep docs
// whose file is gone — bounded to the walked segment (naslo-shoo0:范围界定
// 清腿;前缀段轮转到时再判,绝不越范围判缺席). A completed walk wraps the
// cursor back to the root; every pass advances it, so any folder size is
// covered by rotation. An empty registry is zero folders of work (the cmd
// loop drives this on a bounded ticker, notifyWorkerLoop 同款纪律).
func (s *Service) RunPass(ctx context.Context) (PassReport, error) {
	policies, err := s.enabledPolicies(ctx)
	if err != nil {
		return PassReport{}, err
	}
	report := PassReport{Folders: []FolderPass{}}
	for _, p := range policies {
		select {
		case <-ctx.Done():
			return report, ctx.Err()
		default:
		}
		report.Folders = append(report.Folders, s.passFolder(ctx, p, false))
	}
	return report, nil
}

// Reindex is the rebuild leg (索引丢失可重建):clear the folder's derived
// rows, reset its resume cursor, and re-scan from the filesystem root.
// folderUID "" rebuilds every enabled folder. An interrupted rebuild leaves
// an honestly partial index that the next pass continues to fill (deletes
// happen once up front, upserts are idempotent on the (folder, rel) key).
func (s *Service) Reindex(ctx context.Context, folderUID string, actor ...string) (PassReport, error) {
	caller, err := contentAuditContext(actor)
	if err != nil {
		return PassReport{}, err
	}
	policies, err := s.enabledPolicies(ctx)
	if err != nil {
		return PassReport{}, err
	}
	selected := make([]folderPolicy, 0, len(policies))
	if folderUID == "" {
		selected = append(selected, policies...)
	} else {
		for _, p := range policies {
			if p.FolderUID == folderUID {
				selected = append(selected, p)
				break
			}
		}
		if len(selected) == 0 {
			return PassReport{}, errs.E(errs.CodeNotFound,
				"content: folder does not have indexing enabled; nothing to rebuild", "folderUid", folderUID)
		}
	}
	folderUIDs := make([]string, 0, len(selected))
	for _, p := range selected {
		folderUIDs = append(folderUIDs, p.FolderUID)
	}
	sort.Strings(folderUIDs)
	auditTarget := folderUID
	if folderUID == "" {
		auditTarget = "search:enabled_folders"
	}
	report := PassReport{Folders: []FolderPass{}}
	var runErr error
	for _, p := range selected {
		select {
		case <-ctx.Done():
			runErr = ctx.Err()
			goto auditResult
		default:
		}
		if err := s.clearFolder(ctx, p.FolderUID); err != nil {
			report.Folders = append(report.Folders, FolderPass{FolderUID: p.FolderUID, Error: "index clear failed"})
			if folderUID != "" {
				runErr = err
				break
			}
			continue
		}
		// Rows cleared → the walk restarts from the root (清游标全量走);
		// the cursor only resets after the clear committed (失败的清空不
		// 丢旧游标,现状仍是可续走的诚实状态).
		s.setCursor(p.FolderUID, "")
		report.Folders = append(report.Folders, s.passFolder(ctx, p, true))
	}

auditResult:
	result, details, detailErr := contentReindexAuditDetails(folderUIDs, report)
	if detailErr != nil {
		report.AuditWarning = "audit_event_not_committed"
	} else {
		if runErr != nil {
			result = auditResultFailed
			if ctx.Err() != nil {
				details["reason"] = "request_cancelled"
			} else {
				details["reason"] = "index_clear_failed"
			}
		}
		auditCtx := ctx
		if ctx.Err() != nil {
			auditCtx = context.WithoutCancel(ctx)
		}
		err := s.db.Mutate(auditCtx, func(tx *sql.Tx) error {
			return s.audit.AppendSearchAuditTx(auditCtx, tx, SearchAuditEvent{
				Source: caller.source, ActorID: caller.actor, Action: auditActionSearchReindex,
				Target: auditTarget, Result: result, Details: details,
			})
		})
		if err != nil {
			report.AuditWarning = "audit_event_not_committed"
		}
	}
	if runErr != nil {
		return report, runErr
	}
	return report, nil
}

// clearFolder drops one folder's derived rows (doc+FTS pairs, one
// transaction).
func (s *Service) clearFolder(ctx context.Context, folderUID string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		return deleteFolderIndexTx(ctx, tx, folderUID)
	})
}

// passFolder runs ONE folder's scan inside the per-folder busy gate.
// alreadyClear (the Reindex leg) skips the unchanged-witness comparison —
// after a clear everything is an upsert.
func (s *Service) passFolder(ctx context.Context, p folderPolicy, alreadyClear bool) FolderPass {
	if !s.claimFolder(p.FolderUID) {
		return FolderPass{FolderUID: p.FolderUID,
			Error: errs.E(errs.CodeServerBusy,
				"content: a pass is already running for this folder", "folderUid", p.FolderUID).Error()}
	}
	defer s.releaseFolder(p.FolderUID)

	fp := FolderPass{FolderUID: p.FolderUID}
	root, err := s.roots.ResolveFolderRoot(ctx, p.FolderUID)
	if err != nil {
		fp.Error = err.Error()
		return fp
	}

	// Walk OUTSIDE any transaction (persistence.md §2): the scan is pure
	// filesystem reading; only ingest touches the database. The walker
	// resumes strictly after this folder's cursor (naslo-shoo0), applies
	// the text-type gate (type skips don't consume read budget) and the
	// read window (candidate READS are the bounded resource); the walked
	// segment is additionally bounded by the walk-entry limit.
	marker := s.resumeMarker(p.FolderUID)
	walk, err := walkFolder(ctx, root, marker, s.cfg.MaxFilesPerPass, s.cfg.MaxWalkEntriesPerPass)
	if err != nil {
		fp.Error = err.Error()
		return fp
	}
	fp.SkippedType = walk.skippedType
	fp.WindowExhausted = walk.exhausted
	fp.WalkCapped = walk.walkCapped

	if !walk.resumed {
		// The marker entry never showed up (deleted/renamed away): the
		// cursor is stale. Honest self-heal — drop it and let the next
		// pass restart from the root; this pass processed nothing, so
		// nothing is provable and no sweep runs (判不了就不判,可接受丢
		// 一轮进度).
		s.setCursor(p.FolderUID, "")
		return fp
	}

	witness := map[string]docWitness{}
	witnessOverflow := false
	if !alreadyClear {
		witness, witnessOverflow, err = s.folderWitness(ctx, p.FolderUID)
		if err != nil {
			fp.Error = err.Error()
			return fp
		}
	}

	ups := make([]docUp, 0, len(walk.entries))
	seen := make(map[string]bool, len(walk.entries))
	for _, e := range walk.entries {
		seen[e.rel] = true
		select {
		case <-ctx.Done():
			fp.Error = ctx.Err().Error()
			return fp
		default:
		}
		if w, ok := witness[e.rel]; ok && w.mtimeNs == e.mtimeNs && w.size == e.size {
			fp.Unchanged++
			continue
		}
		body, oversize, err := readBounded(root, e, s.cfg.MaxFileBytes)
		if err != nil {
			fp.Error = err.Error()
			return fp
		}
		if oversize {
			fp.SkippedOversize++
			continue
		}
		ups = append(ups, docUp{rel: e.rel, mtimeNs: e.mtimeNs, size: e.size, body: body})
	}

	// Ingest in bounded batches (one write transaction per batch; the
	// batch payload is bounded by IngestBatch × MaxFileBytes).
	for lo := 0; lo < len(ups); lo += s.cfg.IngestBatch {
		hi := lo + s.cfg.IngestBatch
		if hi > len(ups) {
			hi = len(ups)
		}
		if err := s.ingestUpserts(ctx, p.FolderUID, ups[lo:hi]); err != nil {
			fp.Error = err.Error()
			return fp
		}
	}
	fp.Indexed = len(ups)

	// Deletion sweep bounded to THIS pass's walked segment (naslo-shoo0
	// 不变量 1):every entry in (marker → last processed] was seen by the
	// walk, so absence is decidable exactly there — rows at or before the
	// marker and rows beyond the walk's stop point are never judged here
	// (判不了就不判;前缀段由后续轮转覆盖). The inventory budget still
	// gates the sweep: an over-budget inventory cannot be enumerated, so
	// no absence claim is made at all (不变量 3,现状如实).
	if witnessOverflow {
		// The segment WAS processed (upserts landed) — the cursor still
		// advances (不变量 2:任何规模 folder 每 pass 必有进度);only the
		// sweep is refused, reported honestly (不变量 3,现状如实).
		if walk.exhausted || walk.walkCapped {
			s.setCursor(p.FolderUID, walk.lastRel)
		} else {
			s.setCursor(p.FolderUID, "")
		}
		fp.Error = fmt.Sprintf("content: inventory budget %d exceeded; deletion sweep skipped (run Reindex to rebuild)", s.cfg.InventoryBudget)
		return fp
	}
	hi := walk.lastRel
	if !walk.exhausted && !walk.walkCapped {
		hi = "" // the walk reached the tree end: the range is (marker, ∞)
	}
	removed, err := s.sweepMissing(ctx, p.FolderUID, witness, seen, marker, hi)
	if err != nil {
		fp.Error = err.Error()
		return fp
	}
	fp.Swept = true
	fp.Removed = removed

	// Cursor advance (不变量 2:任何规模 folder 每 pass 必有进度):a
	// partial walk leaves the cursor at the last processed entry so the
	// next pass resumes there; a completed walk has covered the whole
	// suffix — wrap back to the root so the prefix segment gets its turn
	// (a walk that completed from the root is already sitting there).
	if walk.exhausted || walk.walkCapped {
		s.setCursor(p.FolderUID, walk.lastRel)
	} else {
		s.setCursor(p.FolderUID, "")
	}
	return fp
}

// claimFolder claims the per-folder busy gate; releaseFolder lets it go.
func (s *Service) claimFolder(folderUID string) bool {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	if s.busySet[folderUID] {
		return false
	}
	s.busySet[folderUID] = true
	return true
}

func (s *Service) releaseFolder(folderUID string) {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	delete(s.busySet, folderUID)
}

// ---------------------------------------------------------------------------
// Search (query side — authorization-filtered full-text).
// ---------------------------------------------------------------------------

// Query is one search request.
type Query struct {
	Principal  string   // required: 授权判定的主体(只取会话,不取 wire 透传)
	Raw        string   // the raw query string (parsed, never into SQL)
	FolderUIDs []string // optional scope; empty = every enabled folder
	Limit      int      // 0 → cfg default; hard-capped at MaxQueryResultsCap
}

// Hit is one authorized search hit.
type Hit struct {
	FolderUID string `json:"folderUid"`
	// Rel is the folder-relative path of the hit (the folder-joined
	// view-relative path is what authorization judged; the client opens
	// files through the Files surface by folder + rel).
	Rel     string `json:"rel"`
	Snippet string `json:"snippet"`
	// FolderPath is the hit's folder anchor (view-root-relative, the value
	// pinned at enable — SearchPolicyRequest.anchorRel, required to equal
	// the sharing row's canonical path) folded server-side (naslo-rc2 ①:
	// the client no longer rebuilds it from a sharing-list snapshot, which
	// went stale between list and query). An authorized hit PROVES the
	// fold: the authorization kernel leg resolves viewRoot/join(anchor,
	// rel) — a stale anchor cannot survive as a hit.
	FolderPath string `json:"folderPath"`
	// Anchored reports the fold honestly (折算不到的如实标记,不伪造):
	// true = FolderPath is the authoritative anchor; false = no anchor was
	// available for this hit's folder and FolderPath is NOT usable — the
	// client drops the hit and counts it, never fabricates a path.
	Anchored bool `json:"anchored"`
}

// SearchResult is one query's honest outcome.
type SearchResult struct {
	Hits []Hit `json:"hits"`
	// DeniedCount counts candidates the CURRENT authorization refused
	// (逐条过滤的诚实计数;folder 范围过滤不计数——那发生在 SQL 内).
	DeniedCount int `json:"deniedCount"`
	// CandidatesExamined is the ranked-candidate budget actually read from
	// the index (授权过滤之前;资源上限的可见面).
	CandidatesExamined int `json:"candidatesExamined"`
	// Limited reports whether the candidate budget ran out before the hit
	// list was full (there may be further authorized hits beyond budget).
	Limited bool `json:"limited"`
}

// Search runs one authorization-filtered full-text query.
//
// Order of operations (the NX-0507 blueprint discipline):
//  1. parse the raw query into literal terms (query.go — the raw string
//     never reaches SQL);
//  2. resolve the folder scope: requested uids must be enabled policies
//     (unknown/disabled → typed refusal, NOT a silent empty result), empty
//     scope = all enabled folders;
//  3. fetch ranked candidates with the folder filter pushed into the SQL
//     WHERE, before LIMIT;
//  4. authorize EVERY candidate for the CURRENT principal — 被拒候选丢弃
//     并计数,绝不因索引里有就放行;
//  5. generate snippets for survivors only (授权过滤先于 snippet 生成).
func (s *Service) Search(ctx context.Context, q Query) (SearchResult, error) {
	if q.Principal == "" {
		return SearchResult{}, errs.E(errs.CodeUnauthorized, "content: search requires a principal")
	}
	limit := q.Limit
	if limit == 0 {
		limit = s.cfg.MaxQueryResults
	}
	if limit < 0 || limit > MaxQueryResultsCap {
		limit = MaxQueryResultsCap
	}
	match, err := parseQuery(q.Raw, s.cfg.MaxQueryBytes, s.cfg.MaxQueryTerms, s.cfg.MaxQueryTermBytes)
	if err != nil {
		return SearchResult{}, err
	}
	scopes, err := s.resolveScope(ctx, q.FolderUIDs)
	if err != nil {
		return SearchResult{}, err
	}

	candidateBudget := limit * queryCandidateFactor
	cands, err := s.candidates(ctx, match, scopes, candidateBudget)
	if err != nil {
		return SearchResult{}, err
	}

	anchors := make(map[string]string, len(scopes))
	for _, sc := range scopes {
		anchors[sc.FolderUID] = sc.AnchorRel
	}

	res := SearchResult{Hits: []Hit{}}
	authorized := make([]candidateRow, 0, limit)
	for _, c := range cands {
		res.CandidatesExamined++
		joined := joinAnchorPath(anchors[c.FolderUID], c.Rel)
		if err := s.authz.Authorize(ctx, q.Principal, ActionRead, joined); err != nil {
			res.DeniedCount++
			continue
		}
		authorized = append(authorized, c)
		if len(authorized) >= limit {
			break
		}
	}
	if res.CandidatesExamined >= candidateBudget && len(authorized) < limit {
		res.Limited = true
	}

	for _, c := range authorized {
		snippet, err := s.snippetFor(ctx, match, c.Rowid)
		if err != nil {
			return SearchResult{}, err
		}
		// 锚路径折算(ok-lookup):折算得到即随带;折算不到如实标
		// Anchored=false、FolderPath 不携带可用值(naslo-rc2 ①:候选的
		// folder 被 SQL 作用域过滤钉在同一 scopes 集合里,当前路径下折算
		// 恒可得——标记的诚实形状在,未来改作用域来源时不会静默伪造)。
		anchor, anchored := anchors[c.FolderUID]
		res.Hits = append(res.Hits, Hit{
			FolderUID:  c.FolderUID,
			Rel:        c.Rel,
			Snippet:    snippet,
			FolderPath: anchor,
			Anchored:   anchored,
		})
	}
	return res, nil
}

// resolveScope maps the requested folder uids onto enabled policies:
// unknown/disabled uid → typed refusal (不静默收缩成空集——那会把
// "查了"伪装成"没查到");empty scope = every enabled folder.
func (s *Service) resolveScope(ctx context.Context, uids []string) ([]folderPolicy, error) {
	enabled, err := s.enabledPolicies(ctx)
	if err != nil {
		return nil, err
	}
	if len(uids) == 0 {
		return enabled, nil
	}
	byUID := make(map[string]folderPolicy, len(enabled))
	for _, p := range enabled {
		byUID[p.FolderUID] = p
	}
	out := make([]folderPolicy, 0, len(uids))
	for _, uid := range uids {
		if uid == "" {
			return nil, errs.E(errs.CodeSchemaInvalid, "content: folder uid must not be empty", "field", "folderUids")
		}
		p, ok := byUID[uid]
		if !ok {
			return nil, errs.E(errs.CodeNotFound,
				"content: folder does not have indexing enabled", "folderUid", uid)
		}
		out = append(out, p)
	}
	return out, nil
}

// joinAnchorPath joins the folder anchor with the indexed relative path —
// the axis the files-shaped authorizer judges (view-root relative).
// anchor "" means the folder spans the whole view root.
func joinAnchorPath(anchor, rel string) string {
	if anchor == "" {
		return rel
	}
	return path.Join(anchor, rel)
}

// normalizeAnchor validates a policy anchor the same way the files domain
// normalizes view-root-relative paths (no absolute, no ".." segments; empty
// = the whole root).
func normalizeAnchor(anchor string) (string, error) {
	anchor = strings.TrimSpace(anchor)
	if anchor == "" {
		return "", nil
	}
	if strings.HasPrefix(anchor, "/") {
		return "", errs.E(errs.CodeSchemaInvalid, "content: anchor must be view-root relative, not absolute: "+anchor, "field", "anchorRel")
	}
	for _, seg := range strings.Split(anchor, "/") {
		if seg == ".." {
			return "", errs.E(errs.CodeSchemaInvalid, "content: anchor must not traverse upward: "+anchor, "field", "anchorRel")
		}
	}
	clean := path.Clean(anchor)
	if clean == "." || clean == "/" {
		return "", nil
	}
	return clean, nil
}
