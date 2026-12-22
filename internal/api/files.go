package api

// files.go — Files 读 API(naslo-d9x.3,naslo-oivm.2 重锚;
// architecture.md §6.2):Storage(spc-*)直寻之上的 roots 枚举 / list /
// stat / read / preview / thumbnail。
//
// 寻址与判定(naslo-oivm.2):rootId 的唯一词形是 Storage 空间 UID
// (roots 枚举面签发);授权链=主体 → rootId 归属空间 → EffectiveStorageRW
// (装配注入,Files 只见有效授权覆盖的 Storage)。注册根列表('data' 视根
// 与 shf-* 共享目录根)整体退役,api 面不再持有注册表;虚拟聚合根
// (FilesVirtualRootID)只在 roots 枚举可列出,动词一律 typed 拒。
//
// 依赖方向(archtest 规则 (b)/(e),与 setup.go 同模式):api 是公共设施,
// 不 import internal/domain/files;域经 FileGateway 消费者小接口进入,
// 装配(cmd/nasd)在 internal/domain/files/datapath.go 的真 fd 原语
// (OpenRoot 钉扎 → 逐段 openat 复验 → list/stat/open)上实现本文件声明的
// 接口。typed 拒绝逐字透传,响应只走 errs 信封(448.1/2j9 模式)。
//
// 三条读面纪律(docs/lessons/failures.md B6/B8、旧仓 files.md §4):
//
//  1. 比较轴 = 打开的句柄(NX-0446),粒度 = 版本(naslo-hgxs):objectToken
//     引用对象自身的版本证据(dev/ino/mtime/size,签发时 stat 观察)。
//     read 以 OpenObject 打开后的 fstat(ObjectHandle.Observe)为比较轴 —
//     stat→open 之间的路径替换窗被关闭(NX-0372/DATA-007):被换出的
//     inode 落 410 OBJECT_DRIFTED,替换内容绝不流出;同 inode 原地改写
//     是不同版本(§6.2「文件改变时重新开始而非拼接不同版本」),旧
//     token 同样落 OBJECT_DRIFTED — 客户端重新 stat、整读重启,绝不把
//     Range 前后段拼成两个版本。
//  2. 分页绑定代际(NX-0388):续页 cursor 绑定签发时的 (rootID, path,
//     分页目录 dev/ino)。装配重注册产生的新根(同 ID、新目录身份)或
//     中途被替换的目录,重放旧 cursor 一律 410 RESCAN_REQUIRED —
//     绝不把旧 cursor 拼到新一代上假装列举完整。任何无法兑现的 cursor
//     (伪造 MAC、垃圾、异目录)同一回答:客户端从头全量重扫是合法路径。
//  3. 观察非授权:objectToken 是服务端签名(密钥文件 0600)的观察证据,
//     TTL(默认 10 分钟)界定观察有效期;过期 / 对象消失 / 身份漂移分别
//     落 OBJECT_TOKEN_EXPIRED / OBJECT_GONE / OBJECT_DRIFTED(皆 410,
//     typed 可区分),绝不静默降级为成功。
//
// 会话鉴权复用 api 既有 session 模式(SessionCookieName + SessionResolver,
// 参考 setup.go);根寻址面无注册表:rootId 是否为有效空间、主体是否覆盖,
// 都是装配授权门的逐请求判定(非空间 404、未覆盖 403),本面只持虚拟根
// 词形门(requireRoot)。

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/errs"
)

// The files read-surface wire codes. RESCAN_REQUIRED carries the one answer
// a pagination continuation gets when it cannot be honored: re-list from the
// first page (RetryRead — a full rescan is the legal path, never a stale
// stitched page). The three objectToken refusals are 410 GONE-shaped: the
// reference quotes an observation that no longer holds; the client re-stats
// (REPLAN) — the token is an observation, not a grant.
const (
	CodeRescanRequired      errs.Code = "RESCAN_REQUIRED"
	CodeObjectTokenExpired  errs.Code = "OBJECT_TOKEN_EXPIRED"
	CodeObjectGone          errs.Code = "OBJECT_GONE"
	CodeObjectDrifted       errs.Code = "OBJECT_DRIFTED"
	CodeRangeNotSatisfiable errs.Code = "RANGE_NOT_SATISFIABLE"
)

func init() {
	errs.Declare(CodeRescanRequired)
	errs.Define(CodeRescanRequired, http.StatusGone, errs.RetryRead)
	errs.Declare(CodeObjectTokenExpired)
	errs.Define(CodeObjectTokenExpired, http.StatusGone, errs.Replan)
	errs.Declare(CodeObjectGone)
	errs.Define(CodeObjectGone, http.StatusGone, errs.Terminal)
	errs.Declare(CodeObjectDrifted)
	errs.Define(CodeObjectDrifted, http.StatusGone, errs.Replan)
	errs.Declare(CodeRangeNotSatisfiable)
	errs.Define(CodeRangeNotSatisfiable, http.StatusRequestedRangeNotSatisfiable, errs.Terminal)
}

// MaxFilesBodyBytes is the request body budget for every files endpoint
// (generic 64 KiB tier — the read endpoint takes a JSON request; bytes
// flow on the response side, bounded by the range).
const MaxFilesBodyBytes = 64 << 10

// List limit: default 100, capped at 500 (files.md §1 discipline inherited
// from the old repo; an over-cap limit is a schema refusal, never a silent
// clamp).
const (
	defaultListLimit = 100
	MaxListLimit     = 500
)

// List sort/order wire words (naslo-nub6p,裁决源 naslo-gdevv). The empty
// word IS the default — "name" asc — so every pre-sort request, response
// and cursor keeps its exact wire shape. Non-default sorts ride the
// FileListSorter face; the continuation word form gains one key-value echo
// (afterValue / nextCursorValue) beside the existing name cursor.
const (
	ListSortName  = "name"
	ListSortSize  = "size"
	ListSortMtime = "mtime"
	ListOrderAsc  = "asc"
	ListOrderDesc = "desc"
)

// Read-surface path limits (byte-exact, no folding). The domain datapath
// re-enforces the same shape at the fd level (defense in depth).
const (
	maxPathSegments  = 256
	maxSegmentBytes  = 255
	maxRelPathBytes  = 4096
	streamBufferSize = 128 << 10
)

// reservedReadSegments are invisible to the read API at every depth: the ZFS
// snapshot namespace (.zfs, snapshot), the Files staging namespace, and the
// trash quarantine namespace (naslo-d9x.6: the quarantine lives inside the
// view root for same-FS rename; the read face never lists/serves it).
var reservedReadSegments = map[string]bool{
	".zfs":           true,
	"snapshot":       true,
	".naslo-staging": true,
	".naslo-trash":   true,
}

// FileRoot 与注册根列表已随 naslo-oivm.2 退役:读面 rootId 的唯一词形是
// Storage 空间 UID(spc-*,roots 枚举面签发),装配不再注入客户端根列表;
// 枚举面见 files_roots.go(FilesRootsSource + 虚拟聚合根标记)。

// ObjectIdentity is the object anchor a token quotes: the dev/ino pair.
type ObjectIdentity struct {
	Dev, Ino int64
	// BtimeNs 是 statx 诞生时间纳秒;0 = 文件系统不报或旧词形 cursor
	// (无 bt 域)——same 对 0 按既有 dev+ino 落回(naslo-6tbiy:ext4 快速
	// 复用同号 inode 时,目录中途被换在 dev+ino 判同下不可见,410
	// RESCAN 不发;btime 随新目录必然变化,补上这半边)。
	BtimeNs int64
}

// same 报告两次身份观察是否同一对象:dev+ino 相同,且两侧都有 btime 时
// btime 也必须相同(0 = 未知半边,永不构成失配)。
func (a ObjectIdentity) same(b ObjectIdentity) bool {
	if a.Dev != b.Dev || a.Ino != b.Ino {
		return false
	}
	if a.BtimeNs != 0 && b.BtimeNs != 0 && a.BtimeNs != b.BtimeNs {
		return false
	}
	return true
}

// ObjectVersion is the full version evidence the download face pins:
// object identity plus the mutability axes (mtime, size) — the same tuple
// the domain FileIdentity records for write-side evidence. NX-0446 pinned
// the AXIS (the opened handle); naslo-hgxs pins the GRANULARITY: a
// same-inode in-place rewrite is a different version, and every download
// continuation channel (objectToken, strong ETag + If-Range, the streaming
// recheck) refuses or restarts on it (§6.2 重新开始而非拼接不同版本).
type ObjectVersion struct {
	Dev     int64
	Ino     int64
	MtimeNs int64
	Size    int64
}

func (a ObjectVersion) same(b ObjectVersion) bool { return a == b }

// DirEntry is one gateway-listed entry. Dev/Ino/MtimeNs are the entry's
// observed identity anchors (the API mints per-entry objectTokens from
// them); they are internal to the transport DTO and never serialized to
// clients.
type DirEntry struct {
	Name    string
	IsDir   bool
	Size    int64
	ModTime string
	Dev     int64
	Ino     int64
	MtimeNs int64
}

// ObjectInfo is the stat projection (transport DTO). MtimeNs is internal
// version evidence (never serialized); Size/ModTime are the product fields.
type ObjectInfo struct {
	Name    string
	IsDir   bool
	Size    int64
	ModTime string
	MtimeNs int64
}

// ObjectHandle is an opened, identity-anchored file. Identity() MUST be the
// fstat taken on the opened fd (the comparison axis, NX-0446); implementations
// that substitute a stat-by-path value re-open the replacement window.
// Observe() re-reads the opened fd's full version evidence — the streaming
// download pins the open-time observation and rechecks it per chunk
// (naslo-hgxs): drift truncates the body short of Content-Length instead of
// completing a version-mixed stream.
type ObjectHandle interface {
	ReadAt(p []byte, off int64) (int, error)
	Identity() ObjectIdentity
	Observe() (ObjectVersion, error)
	Size() (int64, error)
	Close() error
}

// FileGateway is the consumer-side view of the Files read datapath. The
// assembly implements it over internal/domain/files (OpenRoot-pinned roots,
// per-segment openat revalidation, real-fd list/stat/open). All three calls
// judge rootID against the registered root set; a missing object answers
// errs.CodeNotFound; a token-bearing read maps that to OBJECT_GONE at this
// layer (the token's observed object is gone).
type FileGateway interface {
	// StatObject stats rel ("" = the root itself) under rootID.
	StatObject(ctx context.Context, rootID, rel string) (ObjectInfo, ObjectIdentity, error)
	// OpenObject opens rel under rootID; the returned handle's Identity is
	// read off the opened fd.
	OpenObject(ctx context.Context, rootID, rel string) (ObjectHandle, error)
	// ListDir lists rel ("" = root) strictly after the cursor name, at most
	// limit entries. It returns the page's continuation name (empty at the
	// end), completeness, and the listed directory's own identity — the
	// anchor a continuation cursor binds to (NX-0388).
	ListDir(ctx context.Context, rootID, rel, after string, limit int) (
		entries []DirEntry, nextAfter string, complete bool, dirID ObjectIdentity, err error)
}

// FileListSorter is the ordered-listing face (naslo-nub6p): a gateway whose
// datapath can order by size/mtime implements it. handleList keeps the
// name/asc leg on FileGateway.ListDir — the default shape answers through
// the same call as before, and gateways (and test stubs) that never grow
// the ordered face keep their exact contract.
type FileListSorter interface {
	ListDirOrdered(ctx context.Context, rootID, rel, after string, afterValue int64, limit int, sort, order string) (
		entries []DirEntry, nextAfter string, nextValue int64, complete bool, dirID ObjectIdentity, err error)
}

// FilesDeps carries every injected surface; production assembly supplies
// all of them. Preview and ReadAuthorizer are the naslo-d9x.8 preview
// face: 没有授权门或生成面的预览路由不允许存在(fail-closed 构造,
// bundle.go 的 Authorize 同纪律)。
type FilesDeps struct {
	Gateway        FileGateway
	Sessions       SessionResolver  // the wizard's session pattern, shared
	RootsSource    FilesRootsSource // roots 枚举事实源(EffectiveStorageRW 投影,files_roots.go)
	TokenKeyFile   string           // HMAC key file, mode 0600 (密钥文件 0600)
	TokenTTL       time.Duration    // objectToken lifetime; <=0 → 10 minutes
	Now            func() time.Time
	Preview        PreviewSurface      // preview/thumbnail generation face (domain engine via cmd adapter)
	ReadAuthorizer FilesReadAuthorizer // per-request files.read authorization gate (逐请求授权,不得旁路)
	// ExtractGateway 是归档解压面(naslo-d9x.9,域内逐请求授权+路径逃逸
	// 拒绝+资源上限)。nil = 未接线 → 路由不存在(§2 无能力时不显示入口;
	// 构造不拒绝,挂载与否是装配的裁决)。
	ExtractGateway FilesExtractGateway
	ArchiveGateway FilesArchiveGateway
	// WriteGateway 是同步写面(naslo-tijz:mkdir/create/rename/delete;
	// 域内逐请求授权 + 锚定执行)。nil = 未接线 → 写路由不存在(§2 无能
	// 力时不显示入口;构造不拒绝,挂载与否是装配的裁决)。
	WriteGateway FilesWriteGateway
	// BatchGateway 是批操作面(naslo-tijz:copy/move/delete 多选,已接纳
	// 的异步 Operation)。与 WriteGateway 同批接线。
	BatchGateway FilesBatchGateway
	// Events 是写动词生效后的变更提示接缝(naslo-nro6f;nil = 不发布,客户端
	// 以既有轮询/手动刷新兜底)。同步写动词(mkdir/create/rename/delete/
	// update)与 move 同根腿在本层观察结果处发布 files.changed;批操作
	// (202 Operation)的终态发布走 files_batch_events.go 的终态观察缝,
	// 共用同一 ChangePublisher 接口(upload.go 的 Events 同一实现)。发布
	// 门(逐主体 StorageCoverage fail-closed)在 SSE 出口的过滤腿,与发布
	// 点无关;Events 未接线合法——提示绝不反客为主影响写结果呈现。
	Events ChangePublisher
	// Streams and TokenHash connect archive byte streams to session revocation.
	// Both are required whenever the archive gateway is mounted, and must be
	// supplied as a pair even in isolated compositions.
	Streams   *appstream.Registry
	TokenHash func(string) string
	// OfficeCaps 是能力报告 office 轴的注入面(naslo-wsgw7;office.go
	// 的 OfficeCapsSurface)。nil = 本装配没接 Office 集成,能力应答
	// available 如实为假——缺席不是探测失败的伪装。
	OfficeCaps OfficeCapsSurface
}

// FilesService serves /api/v1/files.
type FilesService struct {
	gateway    FileGateway
	sessions   SessionResolver
	rootsSrc   FilesRootsSource
	key        *tokenKey
	ttl        time.Duration
	now        func() time.Time
	preview    PreviewSurface
	readAuth   FilesReadAuthorizer
	extract    FilesExtractGateway
	archives   FilesArchiveGateway
	write      FilesWriteGateway
	batch      FilesBatchGateway
	streams    *appstream.Registry
	tokenHash  func(string) string
	officeCaps OfficeCapsSurface
	// events 是写动词的变更提示接缝(nil = 不发布,files_changed.go 契约)。
	events ChangePublisher
}

// NewFilesService wires the Files read surface. Gateway and Sessions are
// required; the token key file must exist, be a regular file, and be readable
// only by its owner (mode 0600) — a world-readable signing key is refused at
// construction, fail-closed.
func NewFilesService(deps FilesDeps) (*FilesService, error) {
	if deps.Gateway == nil {
		return nil, errs.E(errs.CodeInternal, "api: files requires a gateway")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: files requires a session resolver")
	}
	if deps.Preview == nil {
		return nil, errs.E(errs.CodeInternal, "api: files requires a preview surface")
	}
	if deps.ReadAuthorizer == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: files requires a read authorizer (逐请求授权门缺席的读面/预览面不允许存在)")
	}
	if deps.RootsSource == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: files requires a roots source (roots 枚举面没有事实源不允许存在)")
	}
	if (deps.Streams == nil) != (deps.TokenHash == nil) {
		return nil, errs.E(errs.CodeInternal, "api: files archive streams require a registry and session token-hash pair")
	}
	if deps.ArchiveGateway != nil && deps.Streams == nil {
		return nil, errs.E(errs.CodeInternal, "api: files archive gateway requires revocable byte streams")
	}
	key, err := loadTokenKey(deps.TokenKeyFile)
	if err != nil {
		return nil, err
	}
	ttl := deps.TokenTTL
	if ttl <= 0 {
		ttl = DefaultObjectTokenTTL
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &FilesService{
		gateway:    deps.Gateway,
		sessions:   deps.Sessions,
		rootsSrc:   deps.RootsSource,
		key:        key,
		ttl:        ttl,
		now:        now,
		preview:    deps.Preview,
		readAuth:   deps.ReadAuthorizer,
		extract:    deps.ExtractGateway,
		archives:   deps.ArchiveGateway,
		write:      deps.WriteGateway,
		batch:      deps.BatchGateway,
		streams:    deps.Streams,
		tokenHash:  deps.TokenHash,
		officeCaps: deps.OfficeCaps,
		events:     deps.Events,
	}, nil
}

// Handler builds the Files routing. Go's method+path patterns answer
// wrong-method requests with 405 for every registered path.
func (s *FilesService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "files")
	// naslo-oivm.2 roots 枚举面(files_roots.go):当前主体有效授权覆盖的
	// Storage 集合 + 嵌套标注 + 虚拟聚合根标记。
	mux.Handle("GET /api/v1/files/roots", g.session(s.handleRoots))
	mux.Handle("POST /api/v1/files/list", g.session(s.handleList))
	mux.Handle("POST /api/v1/files/stat", g.session(s.handleStat))
	mux.Handle("POST /api/v1/files/read", g.session(s.handleRead))
	// naslo-d9x.8 预览/缩略图竖切:能力应答、预览、缩略图(files_preview.go)。
	mux.Handle("POST /api/v1/files/preview/capabilities", g.session(s.handlePreviewCapabilities))
	mux.Handle("POST /api/v1/files/preview", g.session(s.handlePreview))
	mux.Handle("POST /api/v1/files/thumbnail", g.session(s.handleThumbnail))
	// naslo-d9x.9 归档解压竖切(files_extract.go):gateway 未接线时路由
	// 不存在(无能力不显示入口,绝不挂一个必然失败的口)。
	if s.extract != nil {
		mux.Handle("POST /api/v1/files/extract", g.session(s.handleExtract))
	}
	if s.archives != nil {
		mux.Handle("POST /api/v1/files/archive-create", g.session(s.handleArchiveCreate))
		mux.Handle("GET /api/v1/files/archives/{uid}", g.session(s.handleArchiveDownload))
		// naslo-i3wz(b):interrupted 归档的领域级重新观察/结算动作
		// (§9「具体领域的重新观察/恢复动作」)。
		mux.Handle("POST /api/v1/files/archives/{uid}/recover", g.session(s.handleArchiveRecover))
	}
	// naslo-tijz 写面:同步单对象动词(mkdir/create/rename/delete)与
	// move/copy/batch(异步 Operation)。WriteGateway 未接线时整族路由
	// 不存在——没有写面的二进制不挂写入口(与 extract/archive 同款条件
	// 挂载纪律)。
	if s.write != nil {
		mux.Handle("POST /api/v1/files/mkdir", g.session(s.handleMkdir))
		mux.Handle("POST /api/v1/files/create", g.session(s.handleCreate))
		mux.Handle("POST /api/v1/files/rename", g.session(s.handleRename))
		mux.Handle("POST /api/v1/files/delete", g.session(s.handleDelete))
		// naslo-98xy 条件覆盖写(既有普通文件的内容替换;Web 轻量编辑的
		// 保存通道)。与写面同批条件挂载:没有写面的二进制同样不挂它。
		mux.Handle("POST /api/v1/files/update", g.session(s.handleUpdate))
		if s.batch != nil {
			mux.Handle("POST /api/v1/files/move", g.session(s.handleMove))
			mux.Handle("POST /api/v1/files/copy", g.session(s.handleCopy))
			mux.Handle("POST /api/v1/files/batch", g.session(s.handleBatch))
		}
	}
	return mux
}

// --- endpoints ---------------------------------------------------------------

type filesListRequest struct {
	RootID string `json:"rootId"`
	Path   string `json:"path,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	// Sort/Order are the client's listing choice, echoed verbatim on EVERY
	// page (naslo-nub6p: 续页 sort/order 逐页一致). Empty = the default
	// (name asc); a continuation must word them exactly as the cursor
	// recorded — a mismatch is a schema refusal, not a rescan (the client's
	// own state is inconsistent; nothing on the server went away).
	Sort  string `json:"sort,omitempty"`
	Order string `json:"order,omitempty"`
	// AfterValue is the echo of nextCursorValue — the key half of the
	// continuation anchor (size/mtime sorts only). Pointer on purpose: an
	// explicit 0 (empty files are a real anchor) must stay distinguishable
	// from an absent field.
	AfterValue *int64 `json:"afterValue,omitempty"`
}

type fileEntryWire struct {
	Name        string `json:"name"`
	IsDir       bool   `json:"isDir"`
	Size        int64  `json:"size"`
	ModTime     string `json:"modTime"`
	ObjectToken string `json:"objectToken,omitempty"`
}

type filesListResponse struct {
	Entries    []fileEntryWire `json:"entries"`
	NextCursor string          `json:"nextCursor,omitempty"`
	// NextCursorValue is the window edge's sort-key value for the size/mtime
	// sorts — the client echoes it back as afterValue alongside the cursor
	// and the sort/order words. A name-sort page carries none (the name IS
	// the whole anchor there); pointer on purpose so a 0 anchor (empty
	// files) still serializes.
	NextCursorValue *int64 `json:"nextCursorValue,omitempty"`
	Complete        bool   `json:"complete"`
}

func (s *FilesService) handleList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesListRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok {
		return
	}
	if !s.authorizeRead(w, r, principal, req.RootID, rel) {
		return
	}
	limit := req.Limit
	if limit == 0 {
		limit = defaultListLimit
	}
	if limit < 1 || limit > MaxListLimit {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: limit must be between 1 and 500", "field", "limit", "max", strconv.Itoa(MaxListLimit)))
		return
	}
	// Sort/order word form (naslo-nub6p): normalized and shape-checked
	// BEFORE the cursor — every refusal below is the same code the over-cap
	// limit refusal answers with (CodeSchemaInvalid; no new wire code).
	sortKey, orderKey, serr := normalizeListSort(req.Sort, req.Order, req.AfterValue, req.Cursor != "")
	if serr != nil {
		writeError(w, "files", serr)
		return
	}
	// Continuation binding (NX-0388): the cursor names the root, path and
	// paged-directory identity it was issued under. A binding mismatch
	// refuses RESCAN before any directory is opened.
	var cur *cursorClaims
	if req.Cursor != "" {
		c, e := s.parseCursor(req.Cursor)
		if e != nil {
			writeError(w, "files", e)
			return
		}
		if c.Root != req.RootID || c.Path != rel {
			writeError(w, "files", rescanRequired("CURSOR_ROOT_PATH_MISMATCH",
				"the cursor was issued for a different root or path"))
			return
		}
		// 续页词形逐页一致(naslo-nub6p):the cursor records the sort/order
		// it was issued under (pre-sort cursors decode as name/asc) and the
		// key half of its anchor; the request must echo them exactly. These
		// are schema refusals, NOT rescans — the client's own state is
		// inconsistent, nothing on the server went away.
		if cursorSortOf(c) != sortKey {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: the cursor was issued under a different sort", "field", "sort"))
			return
		}
		if cursorOrderOf(c) != orderKey {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: the cursor was issued under a different order", "field", "order"))
			return
		}
		if sortKey != ListSortName {
			if req.AfterValue == nil {
				writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
					"files: the size/mtime continuation requires the echoed afterValue", "field", "afterValue"))
				return
			}
			if *req.AfterValue != c.Val {
				writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
					"files: afterValue does not match the anchor the cursor was issued with", "field", "afterValue"))
				return
			}
		}
		cur = &c
	}
	after := ""
	var afterValue int64
	if cur != nil {
		after = cur.After
		afterValue = cur.Val // the SIGNED anchor value, never the raw echo
	}
	var (
		entries   []DirEntry
		nextAfter string
		nextValue int64
		complete  bool
		dirID     ObjectIdentity
		err       error
	)
	if sortKey == ListSortName && orderKey == ListOrderAsc {
		// The default shape answers through the historical face (naslo-nub6p
		// byte-compat: pre-sort gateways and stubs keep their exact contract).
		entries, nextAfter, complete, dirID, err = s.gateway.ListDir(r.Context(), req.RootID, rel, after, limit)
	} else {
		sorter, ok := s.gateway.(FileListSorter)
		if !ok {
			// 能力不完整就拒绝:an ordered request against a gateway without
			// the ordered face is an assembly fault, not a client error.
			writeError(w, "files", errs.E(errs.CodeInternal,
				"api: files gateway does not support ordered listing"))
			return
		}
		entries, nextAfter, nextValue, complete, dirID, err =
			sorter.ListDirOrdered(r.Context(), req.RootID, rel, after, afterValue, limit, sortKey, orderKey)
	}
	if err != nil {
		writeError(w, "files", err)
		return
	}
	// Directory generation: the same path resolving to a DIFFERENT pinned
	// identity (re-registered root, mid-walk directory replacement) means the
	// paged directory is gone — restart the listing, never stitch pages
	// across generations.
	if cur != nil && !(ObjectIdentity{Dev: cur.Dev, Ino: cur.Ino, BtimeNs: cur.Bt}).same(dirID) {
		writeError(w, "files", rescanRequired("DIRECTORY_INCARNATION_CHANGED",
			"the paged directory was replaced mid-walk"))
		return
	}
	out := filesListResponse{
		Entries:  make([]fileEntryWire, 0, len(entries)),
		Complete: complete,
	}
	for i := range entries {
		e := entries[i]
		wire := fileEntryWire{Name: e.Name, IsDir: e.IsDir, Size: e.Size, ModTime: e.ModTime}
		tok, terr := s.mintObjectToken(req.RootID, joinRel(rel, e.Name),
			ObjectVersion{Dev: e.Dev, Ino: e.Ino, MtimeNs: e.MtimeNs, Size: e.Size}, e.IsDir)
		if terr != nil {
			writeError(w, "files", terr)
			return
		}
		wire.ObjectToken = tok
		out.Entries = append(out.Entries, wire)
	}
	// The continuation re-binds the NEXT page to this walk's directory
	// identity; a page that exhausted the listing carries none (Complete
	// pins the boundary — a Complete page with a cursor is a contract bug).
	// The cursor also records the listing word form (sort/order + the key
	// half of the anchor) so per-page consistency is checkable against
	// signed evidence (naslo-nub6p).
	if !complete && nextAfter != "" {
		nt, terr := s.issueCursor(req.RootID, rel, dirID, nextAfter, sortKey, orderKey, nextValue)
		if terr != nil {
			writeError(w, "files", terr)
			return
		}
		out.NextCursor = nt
		if sortKey != ListSortName {
			v := nextValue
			out.NextCursorValue = &v
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// normalizeListSort validates the request's sort/order words and the anchor
// echo's shape. Every refusal is the SAME code the over-cap limit refusal
// answers with (CodeSchemaInvalid — naslo-nub6p reuses the word form, no
// new wire code). Empty words normalize to the defaults (name asc); a key
// value is only shapely as a continuation echo of a size/mtime anchor.
func normalizeListSort(sort, order string, afterValue *int64, hasCursor bool) (string, string, *errs.Error) {
	switch sort {
	case "":
		sort = ListSortName
	case ListSortName, ListSortSize, ListSortMtime:
	default:
		return "", "", errs.E(errs.CodeSchemaInvalid,
			"files: sort must be one of name, size, mtime", "field", "sort")
	}
	switch order {
	case "":
		order = ListOrderAsc
	case ListOrderAsc, ListOrderDesc:
	default:
		return "", "", errs.E(errs.CodeSchemaInvalid,
			"files: order must be asc or desc", "field", "order")
	}
	if afterValue != nil {
		if sort == ListSortName {
			return "", "", errs.E(errs.CodeSchemaInvalid,
				"files: afterValue only accompanies the size/mtime sorts", "field", "afterValue")
		}
		if !hasCursor {
			return "", "", errs.E(errs.CodeSchemaInvalid,
				"files: afterValue echoes a continuation; a first page carries none", "field", "afterValue")
		}
	}
	return sort, order, nil
}

// cursorSortOf normalizes a cursor's recorded sort (pre-sort cursors carry
// the empty word, which IS the name default).
func cursorSortOf(c cursorClaims) string {
	if c.Sort == "" {
		return ListSortName
	}
	return c.Sort
}

// cursorOrderOf normalizes a cursor's recorded order (empty = asc).
func cursorOrderOf(c cursorClaims) string {
	if c.Order == "" {
		return ListOrderAsc
	}
	return c.Order
}

type filesStatRequest struct {
	RootID      string `json:"rootId"`
	Path        string `json:"path,omitempty"`
	ObjectToken string `json:"objectToken,omitempty"`
}

type filesStatResponse struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	IsDir       bool   `json:"isDir"`
	Size        int64  `json:"size"`
	ModTime     string `json:"modTime"`
	ObjectToken string `json:"objectToken"`
}

func (s *FilesService) handleStat(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesStatRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok {
		return
	}
	if !s.authorizeRead(w, r, principal, req.RootID, rel) {
		return
	}
	info, id, err := s.gateway.StatObject(r.Context(), req.RootID, rel)
	if err != nil {
		// Typed refusals (NOT_FOUND for an absent object, PERMISSION_DENIED
		// from the gateway's own authorization, SCHEMA_INVALID) flow verbatim.
		writeError(w, "files", err)
		return
	}
	// A presented token is revalidated against the FRESH observation: the
	// token quotes the OBJECT's version (Stat's axis — the stat'ed node;
	// naslo-hgxs granularity — dev/ino/mtime/size); mismatch is
	// OBJECT_DRIFTED (the caller's cache is stale, and stat never silently
	// refreshes a stale binding).
	fresh := ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: info.MtimeNs, Size: info.Size}
	if req.ObjectToken != "" {
		c, e := s.parseObjectToken(req.ObjectToken)
		if e != nil {
			writeError(w, "files", e)
			return
		}
		if c.Root != req.RootID || c.Path != rel || !claimsVersion(c).same(fresh) {
			writeError(w, "files", errs.E(CodeObjectDrifted,
				"files: the object at this path is not the version the token observed"))
			return
		}
	}
	tok, err := s.mintObjectToken(req.RootID, rel, fresh, info.IsDir)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	writeJSON(w, http.StatusOK, filesStatResponse{
		Name: info.Name, Path: rel, IsDir: info.IsDir, Size: info.Size,
		ModTime: info.ModTime, ObjectToken: tok,
	})
}

type filesReadRequest struct {
	RootID      string `json:"rootId"`
	Path        string `json:"path"`
	ObjectToken string `json:"objectToken,omitempty"`
	Range       string `json:"range,omitempty"`
	// IfRange is the JSON mirror of the If-Range header (the same way
	// Range mirrors the Range header): the strong ETag a previous read
	// answered with. It is consulted ONLY alongside a range — a validator
	// that no longer matches restarts the download at byte 0 (full 200),
	// never a stitched partial (naslo-hgxs).
	IfRange string `json:"ifRange,omitempty"`
}

// strongObjectETag mints the read face's strong validator off the pinned
// version tuple (dev/ino/mtime/size — the same evidence shape the domain
// FileIdentity records and Apache-style strong ETags are made of). It is
// quoted and never weak; it changes exactly when the observed version does.
func strongObjectETag(v ObjectVersion) string {
	return `"f-` + strconv.FormatInt(v.Dev, 10) + `-` + strconv.FormatInt(v.Ino, 10) +
		`-` + strconv.FormatInt(v.MtimeNs, 10) + `-` + strconv.FormatInt(v.Size, 10) + `"`
}

// claimsVersion projects one parsed token's claims onto the version tuple.
// Tokens minted before the version pin (naslo-hgxs) decode with zero
// mtime/size, which never equals a live version — they answer
// OBJECT_DRIFTED (an honest replan), never a silently loosened binding.
func claimsVersion(c objectClaims) ObjectVersion {
	return ObjectVersion{Dev: c.Dev, Ino: c.Ino, MtimeNs: c.Mt, Size: c.Sz}
}

func (s *FilesService) handleRead(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesReadRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok {
		return
	}
	if rel == "" {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: read requires a file path", "field", "path"))
		return
	}
	if !s.authorizeRead(w, r, principal, req.RootID, rel) {
		return
	}
	rs, perr := parseRangeSpec(req.Range)
	if perr != nil {
		writeError(w, "files", perr)
		return
	}
	// The open happens FIRST, on the verified segment chain; the version
	// comparison then runs against the OPENED handle. Ordering matters:
	// the opened fd is the object the stream will carry.
	h, oerr := s.gateway.OpenObject(r.Context(), req.RootID, rel)
	if oerr != nil {
		if req.ObjectToken != "" && errs.Is(oerr, errs.CodeNotFound) {
			// The token's observed object is gone (typed distinctly from a
			// plain path 404 and from drift).
			writeError(w, "files", errs.E(CodeObjectGone,
				"files: the object the token observed no longer exists"))
			return
		}
		writeError(w, "files", oerr)
		return
	}
	defer func() { _ = h.Close() }()
	// The pinned version is the opened handle's fresh observation (NX-0446
	// axis, naslo-hgxs granularity): the fd the stream will carry, read
	// now. Every continuation channel below is judged against THIS tuple.
	pinned, verr := h.Observe()
	if verr != nil {
		writeError(w, "files", errs.E(errs.CodeInternal,
			"files: observe the opened object for version pinning"))
		return
	}
	if req.ObjectToken != "" {
		c, e := s.parseObjectToken(req.ObjectToken)
		if e != nil {
			writeError(w, "files", e)
			return
		}
		// NX-0446 axis + naslo-hgxs granularity: the token quotes the
		// VERSION it observed. A path replacement landing between the
		// caller's observation and this open puts a different inode in the
		// fd and refuses here; a same-inode in-place rewrite is a different
		// version and refuses the same way — the caller re-stats and
		// restarts the download whole, never stitches range legs across
		// the edit (§6.2).
		if c.Root != req.RootID || c.Path != rel || !claimsVersion(c).same(pinned) {
			writeError(w, "files", errs.E(CodeObjectDrifted,
				"files: the opened object is not the version the token observed"))
			return
		}
	}
	etag := strongObjectETag(pinned)
	// If-Range (evaluated only alongside a range, HTTP semantics): a
	// validator that no longer matches — stale ETag, weak validator,
	// garbage — drops the range and the WHOLE new version streams: the
	// client restarts at byte 0 instead of stitching onto a body it cannot
	// prove is the same version.
	if req.Range != "" {
		if ir := strings.TrimSpace(req.IfRange); ir != "" && ir != etag {
			rs = rangeSpec{kind: rangeNone}
		}
	}
	size := pinned.Size
	start, end, rerr := rs.resolve(size)
	if rerr != nil {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
		writeError(w, "files", rerr)
		return
	}
	// 在途流撤销联动(naslo-hy2a/nyvk):字节拷贝开始前把本请求登记进活动
	// 流注册表(键 = 持久化 token 哈希 + 主体 UID),拷贝全程由派生
	// context 驱动——单会话撤销/主体全撤/会话到期取消匹配登记即断流;
	// 流结束 defer 注销;登记失败在写出任何字节前 typed 拒绝。
	streamReq, unregister, err := trackRequestStream(r, s.streams, s.tokenHash, sessionToken(r), principal.UID)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	defer unregister()
	status := http.StatusOK
	if rs.kind == rangeSingle {
		status = http.StatusPartialContent
		w.Header().Set("Content-Range",
			"bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10)+
				"/"+strconv.FormatInt(size, 10))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(status)
	copyVersionedRange(streamReq.Context(), w, h, start, end-start+1, pinned)
}

// copyVersionedRange streams [off, off+remaining) from the opened handle in
// bounded chunks, re-observing the version before every chunk read: an
// in-place edit landing mid-stream truncates the response short of
// Content-Length (the client's truncation signal — a body that would
// straddle two versions is never completed). An observation failure aborts
// the same way: an unverifiable stream is not continued (三态结果 —
// uncertain truncates, never silently succeeds). The pinned fd lives
// exactly as long as the stream (closed by the handler's defer). ctx is the
// stream-registration derived context (naslo-nyvk): a cancelled session
// revocation aborts the copy between chunks, same shape as copyArchiveRange.
func copyVersionedRange(ctx context.Context, dst io.Writer, h ObjectHandle, off, remaining int64, pinned ObjectVersion) {
	buf := make([]byte, streamBufferSize)
	for remaining > 0 {
		if ctx.Err() != nil {
			return
		}
		if v, err := h.Observe(); err != nil || !v.same(pinned) {
			return
		}
		p := buf
		if remaining < int64(len(p)) {
			p = p[:remaining]
		}
		n, rerr := h.ReadAt(p, off)
		if n > 0 {
			written, werr := dst.Write(p[:n])
			off += int64(written)
			remaining -= int64(written)
			if werr != nil || written != n {
				return
			}
		}
		if rerr != nil || n == 0 {
			return
		}
	}
}

// --- shared plumbing -----------------------------------------------------------

// authorizeRead runs the per-request files.read judgment for a read verb
// (list/stat/read):refusal surfaces typed and no gateway open happens
// (§6.2/§6.3——查询与下载均按当前权限检查;与 preview 的 gate 同一链).
// 判定词形带 rootID(naslo-cqq9:授权对象锚含所在根,装配按根接授权行)。
func (s *FilesService) authorizeRead(w http.ResponseWriter, r *http.Request, principal SessionPrincipal, rootID, rel string) bool {
	if err := s.readAuth.Authorize(r.Context(), principal.UID, FilesReadAction, rootID, rel); err != nil {
		writeError(w, "files", err)
		return false
	}
	return true
}

// requireRoot 是动词面的根词形门(naslo-oivm.2:注册根列表退役,本方法
// 只剩一条必须在本面回答的词形)。虚拟聚合根只可列出——它在 roots 枚举
// 里恒在场,却不是可寻址根(没有目录身份):任何动词以它为 rootId 一律
// typed 403,先于授权门与网关。其余 rootId 交由授权门按 Storage 判定
// (非空间 id → NOT_FOUND,未覆盖 → PERMISSION_DENIED,均为逐请求事实,
// 本面不再持有注册表)。方法名保留:extract 面(独立切片在途)仍以
// 既有名字调用同一词形门。
func (s *FilesService) requireRoot(w http.ResponseWriter, id string) bool {
	if id == FilesVirtualRootID {
		writeError(w, "files", errs.E(errs.CodePermissionDenied,
			"files: the aggregate root is a listing marker only; address a storage root", "rootId", id))
		return false
	}
	return true
}

// resolveRel validates and normalizes the request path. The root ("") is
// addressable by list/stat; the byte-exact path is carried through (the
// gateway re-validates every segment at the fd level).
func (s *FilesService) resolveRel(w http.ResponseWriter, p string) (string, bool) {
	rel, err := normalizeReadPath(p)
	if err != nil {
		writeError(w, "files", err)
		return "", false
	}
	return rel, true
}

// normalizeReadPath is the transport-side mirror of the domain datapath's
// validation (defense in depth: the fd-level checks stay authoritative,
// the API refuses malformed shapes with typed 422s before any open).
func normalizeReadPath(p string) (string, error) {
	if p == "" {
		return "", nil // the root itself
	}
	if len(p) > maxRelPathBytes {
		return "", errs.E(errs.CodeSchemaInvalid,
			"files: path exceeds the length budget", "field", "path")
	}
	if strings.HasPrefix(p, "/") {
		return "", errs.E(errs.CodeSchemaInvalid,
			"files: path must be root-relative, not absolute", "field", "path")
	}
	if strings.HasSuffix(p, "/") {
		return "", errs.E(errs.CodeSchemaInvalid,
			"files: path must not end with a slash", "field", "path")
	}
	if strings.IndexByte(p, 0) >= 0 {
		return "", errs.E(errs.CodeSchemaInvalid,
			"files: path must not contain NUL", "field", "path")
	}
	segs := strings.Split(p, "/")
	if len(segs) > maxPathSegments {
		return "", errs.E(errs.CodeSchemaInvalid,
			"files: path exceeds the segment budget", "field", "path")
	}
	for _, seg := range segs {
		switch {
		case seg == "" || seg == "." || seg == "..":
			return "", errs.E(errs.CodeSchemaInvalid,
				"files: path segments must be plain names: "+seg, "field", "path")
		case len(seg) > maxSegmentBytes:
			return "", errs.E(errs.CodeSchemaInvalid,
				"files: path segment exceeds the length budget", "field", "path")
		case reservedReadSegments[seg]:
			return "", errs.E(errs.CodeSchemaInvalid,
				"files: reserved namespace is not part of the exported tree: "+seg, "field", "path")
		}
	}
	return p, nil
}

// joinRel appends one entry name to a listing path (root-relative join).
func joinRel(rel, name string) string {
	if rel == "" {
		return name
	}
	return rel + "/" + name
}

// rescanRequired is the single answer for a continuation cursor the server
// cannot honor (NX-0388: 不能继续时返回"重扫"而非拼页). The reason slot
// carries an UPPER_SNAKE token (§4.2: reason 词汇只保留一套拼写) that
// distinguishes the causes for the operator log; the wire code is uniform.
func rescanRequired(reason, detail string) *errs.Error {
	return errs.E(CodeRescanRequired,
		"files: the pagination cursor cannot be honored for the current listing; restart from the first page ("+detail+")",
		"reason", reason)
}
