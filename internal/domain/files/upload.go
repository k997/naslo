//go:build linux

package files

// upload.go — 可恢复传输会话:词汇与模型(naslo-d9x.4,architecture.md §6.2)。
//
// "上传使用可恢复传输会话,客户端按服务端已确认进度继续;写入临时文件、
// 校验后发布。" 本文件钉死这条句子的全部词汇:
//
//   - 会话:稳定 uid、经 NormalizeRelPath 的目标路径、声明总长、全文
//     SHA-256 摘要、staging 位置(StagingRoot/<uid>/upload.bin);
//   - 分块:8 MiB 上限(MaxUploadChunkBytes),每 chunk 以 (offset, digest)
//     寻址——offset 是字节偏移,digest 是服务端对实际 body 字节计算的
//     SHA-256(客户端自报 digest 只作一致性核对,不是内容证据);
//   - frontier:next_offset = 已 fsync+ACK 的连续前缀 offset。协议按序
//     接收(offset == frontier),所以 next_offset 天然是连续前缀;续传以
//     服务端 frontier 为准,客户端自报进度不参与任何判定;
//   - 会话状态机(与 v014 DDL 同一套拼写):
//
//     PENDING            已建会话+已预留配额,未收到任何字节
//     ACTIVE             分块接收中(首块落定即 PENDING→ACTIVE)
//     COMMITTED          全部字节收齐→校验→fsync 序→原子发布→CAS 落账(终)
//     COMMIT_UNCERTAIN   发布窗口崩溃:目的端效果已可见、ACK 丢失——
//                        一等呈现(typed 状态+证据行),非 bug 态,待裁决
//     ABORTED            已中止:预留释放、staging 清理(终)
//
// 写幂等链(任务 §2):每 chunk 的写序 write → fsync → CAS(期望
// offset)→ ACK。ACK 只发生在 fsync 成功之后——fsync 失败绝不落
// chunk 行、绝不推进 frontier;同 offset+同 digest 重复提交幂等 no-op,
// 同 offset 异 digest 拒绝(CHUNK_OFFSET_CONFLICT)。
//
// 发布 fsync 序(任务 §4):chunk 文件 fsync → staging 目录 fsync →
// rename 到目标(RENAME_NOREPLACE,绝不静默覆盖)→ 目标目录 fsync →
// CAS 落 COMMITTED。rename 成功而目录 fsync/ACK 未成 → COMMIT_UNCERTAIN
// (可见 ≠ durable,IO-001)。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// Upload session states (wire-visible strings, one vocabulary with the
// v014 DDL CHECK).
const (
	UploadStatePending         = "PENDING"
	UploadStateActive          = "ACTIVE"
	UploadStateCommitted       = "COMMITTED"
	UploadStateCommitUncertain = "COMMIT_UNCERTAIN"
	UploadStateAborted         = "ABORTED"
)

// MaxUploadChunkBytes is the per-chunk size cap (8 MiB, architecture.md
// §6.2 可恢复传输会话的分块上限). A chunk body larger than this is refused
// before any filesystem mutation.
const MaxUploadChunkBytes int64 = 8 << 20

// DefaultMaxUploadTotalBytes is the default declared-size ceiling one
// transfer session may reserve at Create (naslo-ymx1). 8 GiB,归档面的
// 同口径资源界(extract.go DefaultMaxExtractArchiveBytes /
// DefaultMaxExtractTotalBytes):配额闸是装配缝(quota_gate.go,nil =
// 直通),声明尺寸必须有二进制内建的上限,否则未装配闸的二进制里
// 已认证主体可声明任意尺寸逐块写满 staging 所在盘。
const DefaultMaxUploadTotalBytes int64 = 8 << 30

// Wire codes for the upload transport (Declare/Define discipline, see
// datapath.go precedent). TARGET_OCCUPIED / COMMIT_UNCERTAIN reuse the
// d9x.5 evidence vocabulary from model.go — one spelling across the Files
// read, batch, and transfer faces.
const (
	CodeChunkOffsetConflict = "CHUNK_OFFSET_CONFLICT"
	CodeQuotaExceeded       = "QUOTA_EXCEEDED"
	// CodeStagingDrifted: 发布前一致性——staging 路径上的文件与 chunk
	// ACK 的 inode 回执不是同一对象(被同名换出)。409 Replan:重传/重
	// 验证后恢复,绝不发布未经确认的字节。
	CodeStagingDrifted = "STAGING_DRIFTED"
)

func init() {
	errs.Declare(CodeChunkOffsetConflict)
	errs.Define(CodeChunkOffsetConflict, 409, errs.Replan)
	errs.Declare(CodeQuotaExceeded)
	errs.Define(CodeQuotaExceeded, 507, errs.Blocked)
	// TARGET_OCCIFIED/COMMIT_UNCERTAIN are declared by the batch vocabulary
	// in model.go as plain string constants; the transfer face attaches
	// their transport semantics here (first Declare in the binary — model.go
	// only names the evidence strings).
	errs.Declare(CodeTargetOccupied)
	errs.Define(CodeTargetOccupied, 409, errs.Replan)
	errs.Declare(CodeCommitUncertain)
	errs.Define(CodeCommitUncertain, 503, errs.Uncertain)
	errs.Declare(CodeStagingDrifted)
	errs.Define(CodeStagingDrifted, 409, errs.Replan)
}

// UploadSession is the durable face of one transfer session (the domain
// shape of upload_sessions).
type UploadSession struct {
	UID       string
	Principal string
	// RootID 是目标 Storage 空间 UID(naslo-oivm.3,spc-*):staging 落该根
	// 保留段 .naslo-staging/<session>,发布进该根,SSE 提示携带它。
	RootID    string
	DestRel   string
	TotalSize int64
	// DeclaredDigest is the full-content SHA-256 (64-char lowercase hex)
	// captured at session creation: the publish-time verification bar and
	// the adjudication re-derivation bar.
	DeclaredDigest string
	State          string
	// Frontier is next_offset: the contiguous fsync+ACK prefix. Resume
	// clients read it from GET; it is the server's authority.
	Frontier int64
	// StagingRel is the staging directory name (the session uid); ""
	// until the first chunk opens it.
	StagingRel string
	// StagingDev/StagingIno 是 staging 文件的 inode 回执:独占创建时刻
	// 观测(naslo-0tik 起;此前为首块 ACK 观测)。chunk 续传按回执锚重开
	// 自己的对象,发布前校验 staging 路径上的文件与回执同 inode——chunk
	// 行确认过的字节必须就是将要发布的那份对象(防止同名换文件;同
	// inode 原地改写保持绑定,身份粒度)。回执缺席的 legacy 会话(chunk
	// 早于 identity 列)由 Commit 一次性补记。
	StagingDev int64
	StagingIno int64
	// StagingBtimeNs 是回执对象的 statx 诞生时间(0 = 观测文件系统不报
	// STABLE 出生时间或 legacy 行):ext4 会在同名换出后立刻复用刚释放的
	// inode 号(naslo-6tbiy,GitHub runner 实证),dev+ino 判同会把换入
	// 对象误认回执对象;两侧都有 btime 时 SameObject 做复用感知判定。
	// btime 不随 chmod/utimes 变,合法续传不误伤。
	StagingBtimeNs int64
	// ReservedBytes is the quota reservation held by this session; it
	// moves to used at COMMITTED and is released at ABORTED.
	ReservedBytes int64
	// PublishIntent is the durable pre-rename receipt: 1 from the moment
	// a commit starts renaming until the session reaches a decided state.
	// The boot reconcile keys the publish-window classification off it.
	PublishIntent     bool
	TargetIdentity    FileIdentity
	HasTargetIdentity bool
	LastCode          string
	LastReason        string
	Revision          int64
	CreatedAt         string
	UpdatedAt         string
}

// terminal reports whether the session has reached a decided state.
// COMMIT_UNCERTAIN is NOT terminal: it awaits adjudication (§6.2, task §4).
func (u *UploadSession) terminal() bool {
	return u.State == UploadStateCommitted || u.State == UploadStateAborted
}

// CreateUploadRequest opens one transfer session.
type CreateUploadRequest struct {
	Principal string
	RootID    string // 目标 Storage(spc-*);staging 与发布都在该根
	Path      string // root 内相对;normalized via NormalizeRelPath
	TotalSize int64  // declared total, ≥ 0
	Digest    string // full-content sha256, 64-char hex
}

// ChunkRequest is one chunk submission. Offset is the byte offset the body
// must land at (validated against the server frontier, never trusted from
// the client). Digest is the client's own sha256 of Body (consistency check
// against the server-computed digest).
type ChunkRequest struct {
	Principal string
	UID       string
	Offset    int64
	Digest    string
	Body      []byte
}

// ChunkResult is the chunk ACK: the frontier advanced to offset+len(body).
// The ACK exists only because the write fsynced and the ledger CAS won.
type ChunkResult struct {
	UID      string `json:"uid"`
	Frontier int64  `json:"frontier"`
	State    string `json:"state"`
	Revision int64  `json:"revision"`
}

// CommitRequest closes the transfer and publishes the staged file.
// Revision carries the If-Match precondition (0 = missing → 428).
// 无 digest 入参(naslo-gwd3/ulh6 裁决,旧私有上传面退役同批):整文件
// digest 的唯一词形是 Create 的必填 DeclaredDigest,发布校验按实字节
// 对它进行;曾有的客户端回显入参(空串兜底声明值)是旧面的双语义温床,
// tus 单面下唯一调用方恒传空串,参数即死重。
type CommitRequest struct {
	Principal string
	UID       string
	Revision  int64 // If-Match
}

// CommitResult is the commit answer. State COMMITTED is the durable ack;
// State COMMIT_UNCERTAIN (with Uncertain=true) means the effect is visible
// but durability is unproven — poll/resolve via adjudication, never a
// blind re-commit.
type CommitResult struct {
	UID   string `json:"uid"`
	State string `json:"state"`
	// RootID 是发布目标 Storage(oivm.3):SSE 变更提示与客户端刷新定位
	// 都按它寻址,'data' 常量词形退役。
	RootID        string `json:"rootId,omitempty"`
	PublishedPath string `json:"publishedPath,omitempty"`
	Revision      int64  `json:"revision"`
	Uncertain     bool   `json:"uncertain,omitempty"`
}

// Adjudication is the settlement decision for a COMMIT_UNCERTAIN session.
const (
	AdjudicationConfirm = "CONFIRM" // 重推导:效果可证 → 补记 COMMITTED
	AdjudicationAbandon = "ABANDON" // 人工:效果不可证/放弃 → ABORTED(目标保留)
)

// DefaultUploadAbandonAfter is the default idle window for SweepAbandoned
// (d1a #4): 24h without any durable activity closes a session as ABORTED.
// Chunk progress renews the window (updated_at moves), so a long upload of
// a large file is never swept mid-flight.
const DefaultUploadAbandonAfter = 24 * time.Hour

// UploadConfig configures the transfer service.
type UploadConfig struct {
	// Roots is the root addressing source (naslo-oivm.3): 目标根逐会话
	// 解析(rootId → 绑定宿主路径),staging 落目标 Storage 自己的保留段。
	// Required; nil refused at construction.
	Roots RootResolver
	// Authorizer checks the current Storage grant for every principal request
	// touching a session. Nil is a construction error (fail closed).
	Authorizer Authorizer
	// AbandonAfter is the idle window after which SweepAbandoned treats
	// a PENDING/ACTIVE session as abandoned and closes it (d1a #4:
	// crash-abandoned sessions must not pin staging space and quota
	// reservations forever). Zero selects DefaultUploadAbandonAfter;
	// negative is a typed schema refusal at construction.
	AbandonAfter time.Duration
	// MaxUploadTotalBytes caps the DECLARED totalSize one session may
	// reserve at Create (naslo-ymx1): the acceptance-face resource bound
	// that holds even when the write-face quota gate is not wired (the
	// gate is an assembly seam, nil = pass-through). Zero selects
	// DefaultMaxUploadTotalBytes; negative is a typed schema refusal at
	// construction (ExtractConfig 同款缺省注入).
	MaxUploadTotalBytes int64
	// Now is the time source (tests pin it); nil → time.Now.
	Now func() time.Time
	// Hooks are the test seams for the IO-001 crash windows; production
	// leaves them nil.
	Hooks UploadHooks
}

// UploadHooks are the crash-window injection seams (mirror of Hooks in
// executor.go, scoped to the transfer path). Production leaves every seam
// nil; tests inject failures at the exact durability step.
type UploadHooks struct {
	// WriteChunk wraps the chunk body write (pwrite on the pinned staging
	// fd, naslo-krxqe). The injected function receives the payload, the
	// offset and the real write closure; its return value IS the write's
	// outcome. A non-nil error OR n < len(p) both mean the chunk bytes
	// were not fully placed — nothing may ACK: no chunk row, frontier
	// untouched, the confirmed prefix is never extended by an incomplete
	// write (IO-001; the client retries the same unconfirmed range).
	// Production leaves it nil (the real closure is called directly).
	WriteChunk func(p []byte, off int64, real func([]byte, int64) (int, error)) (int, error)
	// SyncFile overrides the fsync of the staged file by path (chunk-write
	// fsync and the publish re-fsync). Returning a non-nil error simulates
	// an fsync failure at the seam — the ACK must not happen (IO-001).
	SyncFile func(path string) error
	// SyncDir overrides one directory fsync by path.
	SyncDir func(dir string) error
	// Rename overrides the publish rename (src staging path → dst target
	// path). Returning a non-nil error simulates a rename failure; the
	// staging bytes stay in place.
	Rename func(src, dst string) error
	// BeforeCommitAck fires after every publish fsync completed and the
	// rename succeeded — immediately BEFORE the ledger CAS that acks
	// COMMITTED. Returning a non-nil error aborts the commit at exactly the
	// crash point: the destination is visible, the session row is
	// ACTIVE with the publish receipt, no ack happened (task 验收:
	// "全 fsync 完成、rename 后 ACK 前崩溃").
	BeforeCommitAck func(uid string) error
	// SetStagingIdentity fires in the exclusive-creation leg, immediately
	// BEFORE the ledger write that records the staging file's inode receipt
	// (naslo-b78w). Returning a non-nil error simulates that receipt write
	// failing at the seam: the freshly created 0-byte upload.bin is left
	// behind with NO receipt — the exact world a retry must recover from
	// instead of misreading its own artifact as a foreign object.
	SetStagingIdentity func(uid string) error
}

// UploadService serves resumable transfer sessions over the control
// database. All methods are safe for concurrent use: every durable fact
// moves through a single short Mutate with a state-guarded CAS (persistence
// .md §3), and every filesystem mutation happens outside write transactions
// (persistence.md §2).
type UploadService struct {
	db     writeFace
	ledger *uploadLedger
	cfg    UploadConfig
	now    func() time.Time

	// sessionLocks serializes the staging mutations of one session
	// (Chunk/Commit/Abort/Adjudicate):the chunk 写→fsync→CAS 序列不得与
	// 同会话的并发 chunk/commit 交错——两个同 frontier 的并发 chunk 里,
	// 输者的 WriteAt 会覆写赢者已确认的字节区间,赢者的 ACK digest 从此
	// 不再描述 staging 文件(2026-10-05 审查裁决)。锁条目按在飞引用
	// 计数淘汰(naslo-b78w):最后一个使用者释放即回收,「会话数受配额
	// 约束」的旧注释前提不成立(SeedQuota 未接线即无限,upload_service.go
	// 如实改口),只插不删会让已认证主体随时间留下无界锁条目。
	sessionLocks keyedLocks
}

// keyedLocks is a per-key mutex map (lock returns the unlock func). The
// base shape lives in apps/lifecycle.go (verbLocks) — 跨域不共享非导出
// 工具,逐字裁剪是仓库既定约定;本副本额外带在飞引用计数淘汰
// (naslo-b78w):lock 递增条目的在飞计数,unlock 递减,最后一个递减者
// 在表内回收条目。淘汰只发生在「无人在飞」时——在飞计数保证任何已取
// 得条目指针的调用方仍与后续同 key 调用方互斥(指针只在表内可取,回收
// 时无人再能取到旧条目),锁表上界 = 在飞会话数。
type keyedLocks struct {
	mu    sync.Mutex
	locks map[string]*keyedLockEntry
}

type keyedLockEntry struct {
	mu      sync.Mutex
	waiters int // 已取条目、尚未释放的调用方数(含持锁者与等待者)
}

func (l *keyedLocks) lock(key string) func() {
	l.mu.Lock()
	if l.locks == nil {
		l.locks = map[string]*keyedLockEntry{}
	}
	e, ok := l.locks[key]
	if !ok {
		e = &keyedLockEntry{}
		l.locks[key] = e
	}
	e.waiters++
	l.mu.Unlock()
	e.mu.Lock()
	return func() {
		// 先在表内结算再放锁:最后一个在飞者在自己仍持锁时回收条目,
		// 此刻无人持有旧指针,新调用方只会取到新条目。
		l.mu.Lock()
		e.waiters--
		if e.waiters == 0 {
			delete(l.locks, key)
		}
		l.mu.Unlock()
		e.mu.Unlock()
	}
}

// NewUploadService builds the service over the control database.
func NewUploadService(db *sqlite.DB, cfg UploadConfig) (*UploadService, error) {
	return newUploadService(db, cfg)
}

// newUploadService pins the write-face anchors (naslo-dq6): the staging
// root is created if absent (the service's own namespace), and both roots
// are opened O_NOFOLLOW with their identity fstat'ed off the opened fd.
func newUploadService(db writeFace, cfg UploadConfig) (*UploadService, error) {
	c, err := normalizeUploadConfig(cfg)
	if err != nil {
		return nil, err
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	// 锚随会话逐请求钉扎(oivm.3,roots.go):目标根与其保留段在每次
	// Chunk/Commit/Abort 打开,用毕即释——没有构造期钉死的单一视根。
	return &UploadService{db: db, ledger: newUploadLedger(db), cfg: c, now: now}, nil
}

// openSessionRoots pins one session's destination root and its reserved
// staging segment (the staging directory IS the session uid; same-device
// rename into the destination is the publish's atomicity — oivm.3 ①).
// release closes both anchors. The root is anchor-verified BEFORE the
// staging segment is located (naslo-m3p0i): a stand-in directory under the
// binding path gets nothing created inside it — the typed refusal answers
// and the release never runs.
func (s *UploadService) openSessionRoots(ctx context.Context, rootID string) (*Root, *Root, func(), error) {
	view, hostRoot, releaseView, err := resolveStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return nil, nil, nil, err
	}
	staging, _, err := ensureReservedRoot(hostRoot, stagingNamespace)
	if err != nil {
		releaseView()
		return nil, nil, nil, err
	}
	return view, staging, func() {
		_ = staging.Close()
		releaseView()
	}, nil
}

// openSessionStaging pins only the session's staging root (the chunk leg
// never resolves the destination tree). The destination root is still
// anchor-verified first (naslo-m3p0i): chunk bytes never land in a stand-in
// directory's reserved segment.
func (s *UploadService) openSessionStaging(ctx context.Context, rootID string) (*Root, func(), error) {
	_, hostRoot, release, err := resolveStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	staging, releaseStaging, err := ensureReservedRoot(hostRoot, stagingNamespace)
	if err != nil {
		return nil, nil, err
	}
	return staging, releaseStaging, nil
}

// syncFile fsyncs the staged file through the seam. Production fsyncs the
// ANCHORED fd the caller holds — the durability act binds to the opened
// object, never a name that can be swapped underneath (naslo-dq6).
// writeChunk 走分块体写的唯一路径:真实 pwrite 经注入缝包装(naslo-krxqe
// 的 WriteChunk 缝)。生产缝为 nil 时直调真实写;注入缝的返回值就是写的
// 结局,错误与短写同罪——调用方必须以非 ACK 结局处理(未完整落盘不确认)。
func (s *UploadService) writeChunk(f *os.File, p []byte, off int64) (int, error) {
	if s.cfg.Hooks.WriteChunk != nil {
		return s.cfg.Hooks.WriteChunk(p, off, f.WriteAt)
	}
	return f.WriteAt(p, off)
}

func (s *UploadService) syncFile(label string, f *os.File) error {
	if s.cfg.Hooks.SyncFile != nil {
		return s.cfg.Hooks.SyncFile(label)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("files: fsync %s: %w", label, err)
	}
	return nil
}

// syncStagingDir fsyncs the session's staging directory (staging-relative)
// through the seam. label 是绝对路径(缝的观察词;生产 fsync 绑打开的目录
// fd,naslo-dq6)。
func (s *UploadService) syncStagingDir(staging *Root, uid string) error {
	label := staging.Path() + string(filepath.Separator) + uid
	if s.cfg.Hooks.SyncDir != nil {
		return s.cfg.Hooks.SyncDir(label)
	}
	return staging.fsyncDirRel(uid)
}

// syncViewDir fsyncs the destination directory (root-relative) through
// the seam.
func (s *UploadService) syncViewDir(view *Root, dirRel string) error {
	label := filepath.Join(view.Path(), filepath.FromSlash(dirRel))
	if s.cfg.Hooks.SyncDir != nil {
		return s.cfg.Hooks.SyncDir(label)
	}
	return view.fsyncDirRel(dirRel)
}

// normalizeUploadConfig resolves defaults and validates the config shape
// (mirrors Config.normalized in service.go).
func normalizeUploadConfig(cfg UploadConfig) (UploadConfig, error) {
	out := cfg
	if out.Roots == nil {
		return out, errs.E(errs.CodeInternal, "files: upload Roots is required (寻址事实源缺席不允许存在)")
	}
	if out.Authorizer == nil {
		return out, errs.E(errs.CodeInternal, "files: upload Authorizer is required (Storage 授权门缺席不允许存在)")
	}
	if out.AbandonAfter < 0 {
		return out, errs.E(errs.CodeSchemaInvalid,
			"files: upload AbandonAfter must be >= 0 (0 selects the default)")
	}
	if out.AbandonAfter == 0 {
		out.AbandonAfter = DefaultUploadAbandonAfter
	}
	if out.MaxUploadTotalBytes < 0 {
		return out, errs.E(errs.CodeSchemaInvalid,
			"files: upload MaxUploadTotalBytes must be >= 0 (0 selects the default)")
	}
	if out.MaxUploadTotalBytes == 0 {
		out.MaxUploadTotalBytes = DefaultMaxUploadTotalBytes
	}
	return out, nil
}
