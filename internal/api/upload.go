package api

// upload.go — 上传会话 API 面(单面终态,naslo-gwd3/ulh6):
//
//	tus v1 core + creation + termination(internal/api/upload_tus.go,
//	挂在 /api/v1/uploads/ 子树)承担建会话/分块/发布/中止/进度;
//	POST /api/v1/uploads/{uid}/adjudicate 是 UNCERTAIN 的显式结算通道
//	(d1a #12:503 文本指名的裁决动词; tus 协议无对应词,Web/Mobile
//	一线客户端在用)。
//
// 旧私有协议面(POST create/chunk/commit/abort、GET 会话投影)已随
// naslo-gwd3 整体退役:旧词由内层 mux/tusd 以 404/405 诚实拒答,不再
// 保留兼容 shim。tus 面与结算面共用同一 UploadGateway(域 UploadService
// 之上的消费者小接口)与会话账本。
//
// 与 files.go 同模式(d9x.3):api 是公共设施,不 import
// internal/domain/files;装配(cmd/nasd)在域服务之上实现本文件声明的
// UploadGateway,把域结果投影为这里的 DTO。typed 拒绝逐字透传(§3.2:
// typed code 进信封),传输侧只做形状校验:body 限额、头部形状。
//
// 三条传输面纪律(architecture.md §6.2 / IO-001):
//
//  1. 进度权威在服务端(tus HEAD/adjudicate 投影):客户端自报的 offset
//     与 revision 都是"期望值",服务端只按 durable frontier / revision
//     裁决——不符即 typed 409/412,响应体把服务端事实回给客户端(重读,
//     不盲重试)。
//  2. 发布不可见即不可承诺:发布落在发布窗口(效果可见、ack 未证)时,
//     tus PATCH 以 503 OPERATION_UNCERTAIN 呈现——绝不渲染成成功,也
//     绝不建议重发(裁决走本文件 adjudicate 动词/人工通道)。
//  3. 会话鉴权复用 d9x.3 的 session 模式(SessionCookieName +
//     SessionResolver),principal 取会话主体 UID:传输会话按属主隔离,
//     跨属主 uid 一律 404(不泄露存在性)。
//
// 变更提示接缝(naslo-53j.3):发布成功(含 UNCERTAIN——发布窗口的
// 效果已可见,客户端必须刷新)后向 Events 发一次 files.changed,dirRel
// 为目标父目录。Events 未接线(nil)合法,提示绝不反客为主影响发布结果
// 的呈现。

import (
	"context"
	"net/http"
	"path"
	"path/filepath"
	"time"

	"naslo/internal/errs"
)

// MaxUploadChunkBytes is the transport-side chunk body budget: it mirrors
// files.MaxUploadChunkBytes (8 MiB, task §1). The tus bridge reads the
// body under this bound and refuses an oversized chunk with a typed 413
// (PAYLOAD_TOO_LARGE) before the gateway sees it (naslo-utgzi ③:此前桥上
// 只 LimitReader 截断读、无长度检查,超限块的确定性拒绝落在域的
// WriteChunk——行为安全,桥注释失实;现桥上显式拒,注释与实现一致)。
const MaxUploadChunkBytes = 8 << 20

// MaxUploadBodyBytes is the JSON body budget for adjudicate (the generic
// 64 KiB tier, files.go convention).
const MaxUploadBodyBytes = 64 << 10

// UploadSessionView is the transport projection of one transfer session
// (adjudicate 应答的会话投影; resume 权威在 tus HEAD 的服务端 offset)。
type UploadSessionView struct {
	UID string `json:"uid"`
	// RootID 是会话的目标 Storage(spc-*,oivm.3):发布位置与 files.changed
	// 提示都按它寻址。
	RootID     string `json:"rootId,omitempty"`
	Path       string `json:"path"`
	TotalSize  int64  `json:"totalSize"`
	State      string `json:"state"`
	Frontier   int64  `json:"frontier"`
	Revision   int64  `json:"revision"`
	TargetPath string `json:"targetPath,omitempty"`
	LastCode   string `json:"lastCode,omitempty"`
	LastReason string `json:"lastReason,omitempty"`
}

// UploadChunkReceipt is the transport projection of one confirmed chunk:
// the server-side frontier after the ack (task §3 — the authoritative
// resume point for the next chunk).
type UploadChunkReceipt struct {
	UID      string `json:"uid"`
	Frontier int64  `json:"frontier"`
	State    string `json:"state"`
	Revision int64  `json:"revision"`
}

// UploadCommitResult is the transport projection of a commit attempt.
// Uncertain=true (with State COMMIT_UNCERTAIN) is the first-class
// presentation of the publish window: the effect is visible, its
// durability is unproven, adjudication is the path forward.
type UploadCommitResult struct {
	UID           string `json:"uid"`
	State         string `json:"state"`
	RootID        string `json:"rootId,omitempty"`
	PublishedPath string `json:"publishedPath,omitempty"`
	Revision      int64  `json:"revision"`
	Uncertain     bool   `json:"uncertain"`
}

// UploadGateway is the consumer-side view of the transfer service. The
// assembly implements it over internal/domain/files.UploadService:
// CreateUpload/WriteChunk/CommitUpload/GetUpload map one-for-one onto
// Create/Chunk/Commit/Get, projecting domain structs to the DTOs above;
// AbortUpload/AdjudicateUpload map onto the domain Abort/Adjudicate
// verbs. All typed refusals flow through verbatim.
//
// CommitUpload 无 digest 入参(naslo-gwd3/ulh6 裁决):整文件 digest 的
// 唯一词形是 CreateUpload 的必填声明值,域按实字节核验;曾有的客户端
// 回显参数(空串兜底)随旧私有上传面退役删除。
type UploadGateway interface {
	CreateUpload(ctx context.Context, principal, rootID, path string, totalSize int64, digest string) (UploadSessionView, error)
	WriteChunk(ctx context.Context, principal, uid string, offset int64, digest string, body []byte) (UploadChunkReceipt, error)
	CommitUpload(ctx context.Context, principal, uid string, revision int64) (UploadCommitResult, error)
	GetUpload(ctx context.Context, principal, uid string) (UploadSessionView, error)
	AbortUpload(ctx context.Context, principal, uid string) (UploadSessionView, error)
	AdjudicateUpload(ctx context.Context, principal, uid, decision string) (UploadSessionView, error)
}

// ChangePublisher 是传输发布后的变更提示接缝(nil = 不发布)。
type ChangePublisher interface {
	// PublishFileChanged 报告 targetPath 的父目录内容已变;
	// rootID 与 topic 由装配实现闭合,api 层不知道根集合。
	PublishFileChanged(rootID, dirRel string)
}

// UploadDeps carries the injected surfaces; production assembly supplies
// both. Sessions reuses the wizard session pattern (d9x.3).
type UploadDeps struct {
	Gateway  UploadGateway
	Sessions SessionResolver
	// Events 是发布后的变更提示接缝(nil = 不发布,客户端以既有轮询/手动
	// 刷新兜底)。事件携带的文件根 id 来自会话行(oivm.3:真实 spc-*),
	// 本面不持有根常量。
	Events ChangePublisher
	Now    func() time.Time
}

// NewUploadsRouter 装配上传面:tus 词(creation/HEAD/PATCH/DELETE/
// OPTIONS)进 tus 桥,UNCERTAIN 结算词(adjudicate)进显式裁决面。
// 两者同一会话门与同一网关实例;旧私有协议词(POST create/chunk/
// commit/abort、GET 会话投影)无注册路由,以 404/405 拒答
// (naslo-gwd3 退役,支持边界见该票)。
func NewUploadsRouter(deps UploadDeps) (http.Handler, error) {
	if deps.Gateway == nil {
		return nil, errs.E(errs.CodeInternal, "api: uploads router requires a gateway")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: uploads router requires a session resolver")
	}
	tusHandler, err := NewTusUploadHandler(TusDeps{Gateway: deps.Gateway, Events: deps.Events})
	if err != nil {
		return nil, err
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	gate := newSessionGate(deps.Sessions, now, "upload")
	tus := WrapTusWithSession(gate, tusHandler)
	settlement := &uploadSettlement{gateway: deps.Gateway}
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/uploads/{uid}/adjudicate", gate.session(settlement.handleAdjudicate))
	mux.Handle("/api/v1/uploads/", tus)
	// 旧私有协议词显式注册 typed 404(naslo-gwd3):精确 pattern 压过
	// "/api/v1/uploads/" 前缀,旧词不再落入 tus 面——否则无 Tus-Resumable
	// 的旧 POST 会被 tusd 版本门折成 412(暗示「补协议头重试」,对旧私有
	// 客户端是误导),无斜杠 create 会被 mux 子树隐式重定向折到 tus
	// creation。404 是诚实的「面已退役」。
	// 注意旧 GET 会话词不在此列:Go mux 的 GET pattern 同时匹配 HEAD,
	// 显式注册会遮蔽 tus HEAD(offset 权威)。GET 落 tus 面由 tusd 以
	// 404 拒答(下载已关,GET 不是 tus 词),同样是诚实拒绝。
	for _, pattern := range []string{
		"POST /api/v1/uploads",
		"POST /api/v1/uploads/{uid}/chunk",
		"POST /api/v1/uploads/{uid}/commit",
		"POST /api/v1/uploads/{uid}/abort",
	} {
		mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, "upload", errs.E(errs.CodeNotFound,
				"upload: the legacy upload face was retired; use the tus protocol (POST /api/v1/uploads/)"))
		}))
	}
	return mux, nil
}

// uploadSettlement serves the UNCERTAIN settlement verb on the shared
// session ledger (the tus protocol has no word for it; the 503 answer
// names this route).
type uploadSettlement struct {
	gateway UploadGateway
}

// uploadAdjudicateRequest carries the settlement decision for a
// COMMIT_UNCERTAIN session. The vocabulary (CONFIRM/ABANDON) is validated
// by the domain (AdjudicationConfirm/AdjudicationAbandon) — this layer
// decodes shape only, it never re-lists the vocabulary.
type uploadAdjudicateRequest struct {
	Decision string `json:"decision"`
}

// handleAdjudicate renders the settled session state (COMMITTED on
// CONFIRM with proven effect, ABORTED on ABANDON). The body is strict
// JSON — an empty body is SCHEMA_INVALID, same discipline as every other
// endpoint.
func (s *uploadSettlement) handleAdjudicate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid := r.PathValue("uid")
	if uid == "" {
		writeError(w, "upload", errs.E(errs.CodeSchemaInvalid, "upload: session uid is required", "field", "uid"))
		return
	}
	var req uploadAdjudicateRequest
	if !decodeJSON(w, r, "upload", &req, MaxUploadBodyBytes) {
		return
	}
	view, err := s.gateway.AdjudicateUpload(r.Context(), principal.UID, uid, req.Decision)
	if err != nil {
		writeError(w, "upload", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// --- shared plumbing -----------------------------------------------------------

// publishUploadChanged 是上传面的发布守卫:发布效果可见(commit 成功或
// UNCERTAIN)后向 Events 发一次变更提示——rootID 是发布目标 Storage
// (会话行的真实根,oivm.3),dirRel = 发布目标的父目录(根下目标约定
// "",见 parentRelDir)。Create/Chunk 不发布——staging 不可见,没有可
// 刷新的状态。
// Events 未接线(nil)跳过:提示是尽力而为的刷新信号,绝不影响发布本身
// 的结果呈现;PublishedPath 为空(gateway 契约破坏)同样跳过——猜一个
// 目录比少一条提示更糟,绝不发布臆造的变化位置。
func publishUploadChanged(events ChangePublisher, rootID, publishedPath string) {
	if events == nil || rootID == "" || publishedPath == "" {
		return
	}
	events.PublishFileChanged(rootID, parentRelDir(publishedPath))
}

// parentRelDir returns the view-root-relative directory containing rel
// (slash-separated, the domain DestRel vocabulary): "docs/a.bin" → "docs";
// a target at the root maps to "" (约定:目标在根下时 dirRel="").
func parentRelDir(rel string) string {
	dir := path.Dir(filepath.ToSlash(rel))
	if dir == "." || dir == "/" {
		return ""
	}
	return dir
}
