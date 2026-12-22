package api

// files_write.go — Files 写面 HTTP 面(naslo-tijz,architecture.md §6.2):
// 新建文件夹、新建空文件、重命名、单对象删除(同步完成,200 + 生效后重读
// 观察),以及移动/复制/批操作(已接纳的异步 Operation,202 + 操作行视图)。
// 与回收站(trash.go:删除进回收站是独立动词)、TUS 上传(upload.go:文件
// 内容写入)分工明确,不混淆语义:
//
//	POST /api/v1/files/mkdir    {rootId, path}                      200
//	POST /api/v1/files/create   {rootId, path}                      200
//	POST /api/v1/files/rename   {rootId, src, dst, objectToken?}    200
//	POST /api/v1/files/delete   {rootId, path, objectToken?}        200
//	POST /api/v1/files/move     {rootId, src, dstRootId?, dst}      200|202
//	POST /api/v1/files/copy     {rootId, src, dstRootId, dst}       202
//	POST /api/v1/files/batch    {kind, rootId, dstRootId?, items[]} 202
//
// 同步动词与异步批操作的边界(域裁决的传输投影):
//   - mkdir/create/rename(同根)/delete(单对象)是可同步证明结局的动词:
//     域内经锚定 fd 链执行(token 握手/原子创建/有界树删),生效后重读观察,
//     答 200;效果已发生而持久性未证 → 域 typed OPERATION_UNCERTAIN(503),
//     本面逐字透传,绝不把"已接纳"当"已完成";
//   - move 同根走同步 rename 握手(200),跨根走批 Operation(202)——跨空间
//     移动必须"先复制并校验,删除源前重新核对"(§6.2),这是 Operation 框架
//     的逐 item 证据腿,不是一次同步调用能证明的;
//   - copy(文件及目录树)与多选批操作一律是 Operation(202):逐 item 证据
//     账本 + 崩溃恢复 + 部分成功逐项报告。DANGEROUS 的 files.delete 批在
//     queued/PENDING 等待确认(POST /api/v1/operations/{uid}/confirm)。
//
// 授权模型:全部动词只过会话门——它们是个人对象动词,逐请求的 Storage 有效
// 授权在域内判定(files.write/move/delete 动作词,OP-015),API 不持角色门
// (与 trash submit/restore 同款;purge 那种全账本破坏性动词才 admin)。
// 会话门后的 principal 逐字交给域,身份判定不在 wire 上。
//
// 变更提示(naslo-nro6f):同步动词在生效重读处发布 files.changed(父目录
// 帧;UNCERTAIN 发布窗口先于 503 呈现发布,upload.go 同款),发布缝与去重
// 形状见 files_changed.go;202 批动词(copy/move/batch)的目录帧挂在
// Operation 终态的逐项证据观察(files_batch_events.go),本面的 202 腿不发。
//
// 条件写入依据:rename/delete 接受可选 objectToken(list/stat 签发的对象
// 版本凭据)。令牌与生效前的新鲜观察不符 → OBJECT_DRIFTED(调用方缓存过时,
// 重新观察),这是客户端缓存守卫;权威的并发保护在域的锚定握手(外来对象
// 绝不更名/删除)与批受理的身份锚定。
//
// 依赖方向(archtest 规则 (b)/(e)):api 不 import internal/domain/files 与
// internal/operation;域事实经 FilesWriteGateway/FilesBatchGateway 消费者
// 小接口进入,视图是本文件的投影类型(装配适配器搬运)。

import (
	"context"
	"net/http"
	"strconv"

	"naslo/internal/errs"
)

// FilesWriteKinds 是批操作面接受的 kind 词汇(域词汇的 wire 投影;域是权威,
// 非法 kind 由域 typed 拒绝,本面的形状检查只是提前给干净 422)。
const (
	FilesKindCopy   = "files.copy"
	FilesKindMove   = "files.move"
	FilesKindDelete = "files.delete"
)

// MaxFilesWriteBodyBytes 是写动词请求体预算(rootId/path/src/dst 四个短
// 字段的小定形;与 trash submit 同款源档)。
const MaxFilesWriteBodyBytes = 16 << 10

// FilesWriteResult 是一个同步写动词生效后的重读观察(域 WriteResult 的
// 逐字段镜像)。Path 是生效后对象的路径(重命名是目标路径),SrcPath 仅重
// 命名携带(改名前的路径事实)。
type FilesWriteResult struct {
	RootID  string `json:"rootId"`
	Path    string `json:"path"`
	SrcPath string `json:"srcPath,omitempty"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
}

// FilesWriteGateway 是同步写面(mkdir/create/rename/delete/update)的消费者
// 侧小接口(装配在 internal/domain/files 之上实现)。域拥有逐请求授权、
// 保留命名空间拒绝、锚定执行与 UNCERTAIN 判定;typed 拒绝逐字透传。
type FilesWriteGateway interface {
	Mkdir(ctx context.Context, principal, rootID, rel string) (FilesWriteResult, error)
	CreateFile(ctx context.Context, principal, rootID, rel string) (FilesWriteResult, error)
	Rename(ctx context.Context, principal, rootID, srcRel, dstRel string) (FilesWriteResult, error)
	Delete(ctx context.Context, principal, rootID, rel string) (FilesWriteResult, error)
	// UpdateFile 是条件覆盖写(naslo-98xy):整体替换既有普通文件内容;
	// expect 非 nil 时是硬版本前置条件,漂移 typed RESOURCE_VERSION_CONFLICT。
	UpdateFile(ctx context.Context, principal, rootID, rel string, content []byte, expect *ObjectVersion) (FilesUpdateResult, error)
}

// FilesBatchItemWire 是批操作的一项(src 必需;copy/move 另需 dst)。
type FilesBatchItemWire struct {
	Src string `json:"src"`
	Dst string `json:"dst,omitempty"`
}

// FilesBatchSubmitRequest 是批操作提交(域 BatchRequest 的 wire 投影)。
// 目录源的 copy/move 由域在受理期展开为树腿(暂存整树 + 清单收据 + 原子
// 发布),调用方看到的仍是一个 item;源身份在受理时锚定(服务端条件写入
// 依据),批内逐 item 报告成功/失败/不确定。
type FilesBatchSubmitRequest struct {
	Kind           string               `json:"kind"`
	RootID         string               `json:"rootId"`
	DstRootID      string               `json:"dstRootId,omitempty"`
	Items          []FilesBatchItemWire `json:"items"`
	IdempotencyKey string               `json:"idempotencyKey,omitempty"`
}

// FilesBatchGateway 是批操作面的消费者侧小接口(装配在 internal/domain/
// files.Service.Submit 之上实现;返回已接纳的 Operation 行视图)。
type FilesBatchGateway interface {
	SubmitBatch(ctx context.Context, principal string, req FilesBatchSubmitRequest) (OperationView, error)
}

// --- endpoint handlers --------------------------------------------------------

type filesWritePathRequest struct {
	RootID      string `json:"rootId"`
	Path        string `json:"path"`
	ObjectToken string `json:"objectToken,omitempty"`
}

type filesRenameRequest struct {
	RootID      string `json:"rootId"`
	Src         string `json:"src"`
	Dst         string `json:"dst"`
	ObjectToken string `json:"objectToken,omitempty"`
}

type filesMoveRequest struct {
	RootID    string `json:"rootId"`
	Src       string `json:"src"`
	DstRootID string `json:"dstRootId,omitempty"`
	Dst       string `json:"dst"`
}

// handleMkdir lands POST /api/v1/files/mkdir (synchronous; 200 + observation).
func (s *FilesService) handleMkdir(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesWritePathRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesWriteBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok || rel == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: mkdir requires a path below the root", "field", "path"))
		}
		return
	}
	res, err := s.write.Mkdir(r.Context(), principal.UID, req.RootID, rel)
	if err != nil {
		// OPERATION_UNCERTAIN 是发布窗口(效果已可见):先发刷新提示再呈现
		// 503(upload UNCERTAIN 腿同裁决);其余 typed 拒绝零效果,不发。
		if errs.Is(err, errs.CodeOperationUncertain) {
			publishWriteFrames(s.events, req.RootID, rel)
		}
		writeError(w, "files", err)
		return
	}
	// 新目录出现在其父目录的列举里:一帧父目录(生效重读之后发布)。
	publishWriteFrames(s.events, res.RootID, res.Path)
	writeJSON(w, http.StatusOK, res)
}

// handleCreate lands POST /api/v1/files/create (synchronous; atomic
// O_EXCL semantics — an existing target refuses ALREADY_EXISTS).
func (s *FilesService) handleCreate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesWritePathRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesWriteBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok || rel == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: create requires a path below the root", "field", "path"))
		}
		return
	}
	res, err := s.write.CreateFile(r.Context(), principal.UID, req.RootID, rel)
	if err != nil {
		if errs.Is(err, errs.CodeOperationUncertain) {
			publishWriteFrames(s.events, req.RootID, rel)
		}
		writeError(w, "files", err)
		return
	}
	// 新文件出现在其父目录的列举里:一帧父目录。
	publishWriteFrames(s.events, res.RootID, res.Path)
	writeJSON(w, http.StatusOK, res)
}

// handleRename lands POST /api/v1/files/rename (synchronous, same root; the
// token temp-name handshake never overwrites an occupied destination).
func (s *FilesService) handleRename(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesRenameRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesWriteBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	src, ok := s.resolveRel(w, req.Src)
	if !ok || src == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: rename requires the source path", "field", "src"))
		}
		return
	}
	dst, ok := s.resolveRel(w, req.Dst)
	if !ok || dst == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: rename requires the destination path", "field", "dst"))
		}
		return
	}
	if !s.checkWriteToken(w, r, principal, req.RootID, src, req.ObjectToken) {
		return
	}
	res, err := s.write.Rename(r.Context(), principal.UID, req.RootID, src, dst)
	if err != nil {
		if errs.Is(err, errs.CodeOperationUncertain) {
			// 发布窗口:源与目标两侧的列举都可能已变(源 + 目标各一帧,
			// 同目录去重)。
			publishWriteFrames(s.events, req.RootID, src, dst)
		}
		writeError(w, "files", err)
		return
	}
	// 改名/移动离开源父目录、进入目标父目录:源 + 目标各一帧;同目录
	// 改名由单操作去重收敛为一帧。
	publishWriteFrames(s.events, res.RootID, res.SrcPath, res.Path)
	writeJSON(w, http.StatusOK, res)
}

// handleDelete lands POST /api/v1/files/delete (synchronous single-object
// permanent delete; the trash verb is a separate endpoint — the two
// semantics are never conflated).
func (s *FilesService) handleDelete(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesWritePathRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesWriteBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok || rel == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: delete requires a path below the root", "field", "path"))
		}
		return
	}
	if !s.checkWriteToken(w, r, principal, req.RootID, rel, req.ObjectToken) {
		return
	}
	res, err := s.write.Delete(r.Context(), principal.UID, req.RootID, rel)
	if err != nil {
		// OPERATION_UNCERTAIN 含「unlink 已落地而持久性未证」与「对象在
		// 窗口内消失」两形——效果(可能)已可见,发刷新提示。
		if errs.Is(err, errs.CodeOperationUncertain) {
			publishWriteFrames(s.events, req.RootID, rel)
		}
		writeError(w, "files", err)
		return
	}
	// 被删对象离开其父目录的列举:一帧父目录(目录树删的是树根的父)。
	publishWriteFrames(s.events, res.RootID, res.Path)
	writeJSON(w, http.StatusOK, res)
}

// handleMove lands POST /api/v1/files/move. Same root: the synchronous
// rename handshake answers 200. Cross root: a files.move Operation answers
// 202 (the copy+verify+conditional-delete legs are the async evidence
// machinery — acceptance is never reported as completion).
func (s *FilesService) handleMove(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesMoveRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesWriteBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	src, ok := s.resolveRel(w, req.Src)
	if !ok || src == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: move requires the source path", "field", "src"))
		}
		return
	}
	dst, ok := s.resolveRel(w, req.Dst)
	if !ok || dst == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: move requires the destination path", "field", "dst"))
		}
		return
	}
	dstRoot := req.DstRootID
	if dstRoot == "" {
		dstRoot = req.RootID
	}
	if dstRoot != req.RootID && !s.requireRoot(w, dstRoot) {
		return
	}
	if dstRoot == req.RootID {
		res, err := s.write.Rename(r.Context(), principal.UID, req.RootID, src, dst)
		if err != nil {
			if errs.Is(err, errs.CodeOperationUncertain) {
				// 同步 move 的发布窗口:源 + 目标两侧(发布缝沿 rename 腿)。
				publishWriteFrames(s.events, req.RootID, src, dst)
			}
			writeError(w, "files", err)
			return
		}
		// 同步 move 200 直接发布(裁决 3):源父目录 + 目标父目录各一帧。
		publishWriteFrames(s.events, res.RootID, res.SrcPath, res.Path)
		writeJSON(w, http.StatusOK, res)
		return
	}
	idemKey, ok := s.forwardBatchIdempotencyKey(w, r)
	if !ok {
		return
	}
	view, err := s.batch.SubmitBatch(r.Context(), principal.UID, FilesBatchSubmitRequest{
		Kind: FilesKindMove, RootID: req.RootID, DstRootID: dstRoot,
		Items: []FilesBatchItemWire{{Src: src, Dst: dst}}, IdempotencyKey: idemKey,
	})
	if err != nil {
		writeError(w, "files", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handleCopy lands POST /api/v1/files/copy: always a files.copy Operation
// (202) — a copy has no atomic primitive, and the staged+publish legs with
// digest verification are the machinery that makes it honest.
func (s *FilesService) handleCopy(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesMoveRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesWriteBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	src, ok := s.resolveRel(w, req.Src)
	if !ok || src == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: copy requires the source path", "field", "src"))
		}
		return
	}
	dst, ok := s.resolveRel(w, req.Dst)
	if !ok || dst == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: copy requires the destination path", "field", "dst"))
		}
		return
	}
	dstRoot := req.DstRootID
	if dstRoot == "" {
		dstRoot = req.RootID
	}
	if dstRoot != req.RootID && !s.requireRoot(w, dstRoot) {
		return
	}
	idemKey, ok := s.forwardBatchIdempotencyKey(w, r)
	if !ok {
		return
	}
	view, err := s.batch.SubmitBatch(r.Context(), principal.UID, FilesBatchSubmitRequest{
		Kind: FilesKindCopy, RootID: req.RootID, DstRootID: dstRoot,
		Items: []FilesBatchItemWire{{Src: src, Dst: dst}}, IdempotencyKey: idemKey,
	})
	if err != nil {
		writeError(w, "files", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handleBatch lands POST /api/v1/files/batch: the multi-select surface.
// Every accepted item reports its own verdict (done/failed/unresolved) in
// the operation's result; a partially failed batch is never a whole success.
// A DANGEROUS files.delete batch parks queued until confirmed through
// POST /api/v1/operations/{uid}/confirm.
func (s *FilesService) handleBatch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req FilesBatchSubmitRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesWriteBodyBytes) {
		return
	}
	switch req.Kind {
	case FilesKindCopy, FilesKindMove, FilesKindDelete:
	default:
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: not a batch operation kind: "+req.Kind, "field", "kind"))
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	if req.Kind == FilesKindDelete {
		if req.DstRootID != "" {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: delete batches take no destination root", "field", "dstRootId"))
			return
		}
	} else if req.DstRootID == "" {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: copy/move batches require a destination root", "field", "dstRootId"))
		return
	}
	if len(req.Items) == 0 {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: a batch operation must carry at least one item", "field", "items"))
		return
	}
	for i := range req.Items {
		if _, ok := s.resolveRel(w, req.Items[i].Src); !ok {
			return
		}
		if req.Kind != FilesKindDelete {
			if _, ok := s.resolveRel(w, req.Items[i].Dst); !ok {
				return
			}
		}
	}
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "files", errs.E(errs.CodePreconditionRequired,
			"files: batch submission requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: Idempotency-Key must be at most "+strconv.Itoa(MaxIdempotencyKeyBytes)+" bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	req.IdempotencyKey = key
	view, err := s.batch.SubmitBatch(r.Context(), principal.UID, req)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// forwardBatchIdempotencyKey 是批族单发动词(跨根 move/copy)的幂等键
// 读取腿(naslo-o37rq):同一 SubmitBatch 面,handleBatch 对该 header 是
// 「缺席 428、超长 422」的强制纪律——单发动词不强制(存量客户端合法
// 无键),但「在场即转发+同形状门」,客户端按批端点惯例携带的键不再被
// 静默忽略(重试产生重复批操作行与大树重复暂存)。返回 ok=false 表示
// 应答已写好。
func (s *FilesService) forwardBatchIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		return "", true
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: Idempotency-Key must be at most "+strconv.Itoa(MaxIdempotencyKeyBytes)+" bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return "", false
	}
	return key, true
}

// checkWriteToken validates an optional object token against a FRESH
// observation before the write verb runs (the client-cache guard: a stale
// listing refuses OBJECT_DRIFTED and the caller re-observes). The
// authoritative concurrency protection is the domain's anchored handshake.
//
// 验签与 claims 绑定先于 StatObject(naslo-a62nq):HMAC 验签零 I/O,而
// StatObject 是无授权判定的文件系统触碰——先 stat 后验签会让伪造 token
// 的探测得到「存在 → 验签失败词形 / 缺席 → OBJECT_GONE」两个可区分答案
// (跨主体存在性 oracle)。先裁 token 合法性并核 claims 绑定(root/path),
// OBJECT_GONE 只保留给「合法且路径匹配的 token + 对象缺席」——与
// handleUpdate 同序,读面 authorizeRead-先于-open 纪律的写面投影。
//
// authorizeRead 同样先于 StatObject(naslo-xcvtn):stat 本身就是文件系统
// 观察,读权限撤销后的 TTL 窗口内,合法 token 的「成功 vs GONE vs
// DRIFTED」三分答案仍是存在性与版本 oracle——stat 前先过与
// handleStat/handleRead 同款的读门,拒绝词形与读面逐字同源。
func (s *FilesService) checkWriteToken(w http.ResponseWriter, r *http.Request, principal SessionPrincipal, rootID, rel, token string) bool {
	if token == "" {
		return true
	}
	c, e := s.parseObjectToken(token)
	if e != nil {
		writeError(w, "files", e)
		return false
	}
	if c.Root != rootID || c.Path != rel {
		writeError(w, "files", errs.E(CodeObjectDrifted,
			"files: the object at this path is not the version the token observed"))
		return false
	}
	if !s.authorizeRead(w, r, principal, rootID, rel) {
		return false
	}
	info, id, err := s.gateway.StatObject(r.Context(), rootID, rel)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			writeError(w, "files", errs.E(CodeObjectGone,
				"files: the object the token observed no longer exists"))
			return false
		}
		writeError(w, "files", err)
		return false
	}
	fresh := ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: info.MtimeNs, Size: info.Size}
	if !claimsVersion(c).same(fresh) {
		writeError(w, "files", errs.E(CodeObjectDrifted,
			"files: the object at this path is not the version the token observed"))
		return false
	}
	return true
}
