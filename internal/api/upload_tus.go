package api

// upload_tus.go — 上传面的 tus 开放协议桥(naslo-y9rm 服务端落点)。
//
// 裁决锚(票面):协议开放性/多端客户端。本文件把 tus v1 core + creation +
// termination 挂在 /api/v1/uploads/ 子树(tusd v2.10.1 官方 handler,MIT),
// DataStore 全部语义桥接到既有 UploadGateway(d9x.4 消费者小接口)——
// upload_ledger/writefs/upload_service 的域纪律(write→fsync→CAS→ACK、
// durable frontier 权威、staging 发布、COMMIT_UNCERTAIN 裁决、inode 回执、
// 配额预留、SweepAbandoned GC)原样保留,零重写。
//
// tusd v2.10.1 能力实测(2026-10-13,pkg/handler 全目录源码核对,记录进
// 本票与落票提交信息):
//   - checksum 扩展:不存在(源码零 checksum 命中,Upload-Checksum 不在
//     CORS AllowHeaders 词表)→ 整文件 SHA-256「先声明后校验」由
//     Upload-Metadata 的 sha256 键携带,发布校验仍在域 CommitUpload;
//   - expiration 扩展:不存在(源码零 xpiration 命中)→ 空闲回收仍是域
//     SweepAbandoned(24h 活动窗、chunk 进度续窗),强于 tus expiration;
//   - termination:实现 TerminaterDataStore 即挂 DELETE;
//   - concat / defer-length:不实现 ConcaterDataStore/LengthDeclarableUpload,
//     路由不挂(票面非目标);download 关闭(下载走 files.read 授权面);
//   - 错误面:handler.Error{ErrorCode,Message,HTTPResponse} 把 DataStore
//     错误折成指定状态的 text/plain 响应——域 typed 拒绝经 tusErr 映射,
//     状态取域 Define 的固定映射、错误词逐字保留(CHUNK_OFFSET_CONFLICT
//     409 / QUOTA_EXCEEDED 507 / OPERATION_UNCERTAIN 503 / STAGING_DRIFTED
//     409 …);UNCERTAIN 腿在消息里指名裁决通道,tus HEAD 只公开 offset/长度,
//     发布终态须由用户通过既有 adjudicate 动词显式裁决。
//
// 发布时点裁决:发布挂在「最后一块写入成功后」的同一请求里(域 Chunk→
// Commit 链内联),不挂 tusd 的 FinishUpload——tusd 在 PATCH 返回之后才
// 触发 FinishUpload,而 COMMIT_UNCERTAIN 必须在触发发布的那个 PATCH 上以
// 503 呈现(裁决词带给本次请求);HEAD 的 offset/长度不能证明发布终态,
// 客户端保留 UNCERTAIN 并经既有 adjudicate 动词显式结算。零字节会话
// (size==0)无 PATCH 腿,发布挂在 creation 应答前。
//
// 变更提示(naslo-d7jh):files.changed 的发布位与发布效果可见点逐位
// 对齐——PATCH 内联发布成功后发;UNCERTAIN 腿(效果已可见,客户端必须
// 刷新)先于 503 呈现发;零字节会话的 creation 应答前同位。发布提示经
// TusDeps.Events(nil = 合法缺席);提示绝不影响发布结果的呈现(events
// 契约:刷新信号,不是事实通道)。
//
// 会话鉴权:路由级会话门(sessionGate)先于 tus handler 解析主体,主体经
// 请求上下文进 DataStore(tusd 以 r.Context() 透传);CSRF 由装配层既有
// CSRFMiddleware 包裹(浏览器端 tus 客户端经 headers 选项回显 naslo_csrf)。
// 旧私有协议面已随 naslo-gwd3 退役:上传面为 tus + adjudicate 单面
// (分发与结算路由见 upload.go 的 NewUploadsRouter)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/tus/tusd/v2/pkg/handler"

	"naslo/internal/errs"
)

// TusUploadsBasePath 是 tus 面的挂载路径(创建 POST 与 {uid} 资源都在它下)。
const TusUploadsBasePath = "/api/v1/uploads/"

// tus metadata 键(creation 请求携带;键名逐字即 wire 契约)。
const (
	tusMetaRootID = "rootId"
	tusMetaPath   = "path"
	tusMetaDigest = "sha256"
)

// tusPrincipalKey 携带会话门解析出的传输主体(DataStore 侧读取)。
type tusPrincipalKey struct{}

func withTusPrincipal(ctx context.Context, principal string) context.Context {
	return context.WithValue(ctx, tusPrincipalKey{}, principal)
}

func tusPrincipal(ctx context.Context) string {
	p, _ := ctx.Value(tusPrincipalKey{}).(string)
	return p
}

// TusDeps 是 tus 面的装配注入面:网关与结算面(adjudicate)同一个
// UploadGateway 实例(同一会话账本);Events 是与上传面同词的变更提示
// 接缝。
type TusDeps struct {
	Gateway UploadGateway
	// Events 是发布后的变更提示接缝(nil = 不发布,合法缺席):PATCH
	// 内联发布与零字节 creation 内联发布的效果可见点(commit 成功或
	// UNCERTAIN)各发一次 files.changed(naslo-d7jh),客户端
	// (SSE files.changed 重列)有同一刷新语义。
	Events ChangePublisher
}

// NewTusUploadHandler 构建 tus handler 本体(core+creation+termination;
// download/concat/defer-length 关闭)。MaxSize 不设:声明长度的真门在域
// CreateUpload——传输面主体预留(QUOTA_EXCEEDED 507)与 NAS 写面配额闸的
// 受理腿(STORAGE_QUOTA_EXCEEDED 507,naslo-8sys:staging 与目标同盘,
// 声明尺寸必须在任何 staging 字节之前过已登记限额层)都在 Create 即拒,
// handler 层重复设限会出现两套不一致的上限词。
func NewTusUploadHandler(deps TusDeps) (http.Handler, error) {
	if deps.Gateway == nil {
		return nil, errs.E(errs.CodeInternal, "api: tus upload face requires a gateway")
	}
	store := &tusDataStore{gateway: deps.Gateway, events: deps.Events}
	composer := handler.NewStoreComposer()
	store.UseIn(composer)
	h, err := handler.NewHandler(handler.Config{
		BasePath:                   TusUploadsBasePath,
		StoreComposer:              composer,
		DisableDownload:            true,
		DisableConcatenation:       true,
		EnableExperimentalProtocol: false,
		// naslo-qbuz:tusd 缺省 CORS 反射任意 Origin 并放行宽泛
		// Methods/Headers——同源 SPA 不需要 CORS,凭据边界不再单点依赖
		// cookie SameSite=Strict;跨源部署由反向代理统一处理。

	})
	if err != nil {
		return nil, errs.E(errs.CodeInternal, "api: tus handler construction failed: "+err.Error())
	}
	// tusd 的内部路由按 BasePath 相对路径分派(creation = "" / 资源 = uid):
	// 挂载时剥掉前缀,与会 tusd 独立进程的部署形状逐字同构。
	return http.StripPrefix(TusUploadsBasePath, h), nil
}

// WrapTusWithSession 把会话门与主体验体套在 tus handler 外(DataStore 经
// ctx 拿主体)。401 词与 fallback 词与上传面一致。
func WrapTusWithSession(g *sessionGate, tus http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := g.authenticate(w, r)
		if !ok {
			return
		}
		tus.ServeHTTP(w, r.WithContext(withTusPrincipal(r.Context(), p.UID)))
	})
}

// tusErr 把域 typed 拒绝映射成 tusd handler.Error:状态取域 Define 的固定
// 映射,错误词逐字保留;UNCERTAIN 腿在消息里指名裁决通道。非 typed 错误
// 折成稳定 INTERNAL(与 respond.go 同纪律)。
func tusErr(err error) error {
	var e *errs.Error
	if !errors.As(err, &e) {
		return handler.NewError("INTERNAL", "upload: internal error", http.StatusInternalServerError)
	}
	msg := e.Message
	if e.Code == errs.CodeOperationUncertain {
		// 发布窗口:tus 的 PATCH 错误通道带不下结果体;HEAD 只给 offset/长度,
		// 不能证明发布终态。客户端保留 UNCERTAIN,仅用户显式 adjudicate。
		msg = "COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/{uid}/adjudicate"
	}
	return handler.NewError(string(e.Code), msg, e.Code.HTTPStatus())
}

// tusDataStore 是 tusd 的 DataStore 桥:全部语义落在 UploadGateway。
type tusDataStore struct {
	gateway UploadGateway
	events  ChangePublisher
}

// UseIn 把本 store 注册进 composer:core + termination;不注册 concat/
// length-declarer(路由面缺席 = 能力诚实缺席)。
func (s *tusDataStore) UseIn(composer *handler.StoreComposer) {
	composer.UseCore(s)
	composer.UseTerminater(s)
}

// tusUpload 是单个会话的 tus Upload 视图。
type tusUpload struct {
	gateway UploadGateway
	events  ChangePublisher
	uid     string
}

// NewUpload 处理 creation:Upload-Length 是声明总长,Upload-Metadata 携带
// rootId/path/sha256(整文件 SHA-256 先声明,发布校验在域)。配额预留与
// 目标形状门都在 gateway.CreateUpload。零字节会话在此内联发布(无 PATCH
// 腿;UNCERTAIN 同样以 503 呈现在 POST 上)。
func (s *tusDataStore) NewUpload(ctx context.Context, info handler.FileInfo) (handler.Upload, error) {
	principal := tusPrincipal(ctx)
	view, err := s.gateway.CreateUpload(ctx, principal,
		info.MetaData[tusMetaRootID], info.MetaData[tusMetaPath], info.Size, info.MetaData[tusMetaDigest])
	if err != nil {
		return nil, tusErr(err)
	}
	u := &tusUpload{gateway: s.gateway, events: s.events, uid: view.UID}
	if info.Size == 0 {
		res, err := s.gateway.CommitUpload(ctx, principal, view.UID, view.Revision)
		if err != nil {
			// UNCERTAIN 腿的效果已可见(发布窗口),变更提示先于 503 呈现
			// 发出——与旧面 handleCommit 的 UNCERTAIN 位同位同理由
			// (naslo-d7jh):事件是刷新提示不是事实通道,不承诺耐久。
			if errs.Is(err, errs.CodeOperationUncertain) {
				publishUploadChanged(s.events, res.RootID, res.PublishedPath)
			}
			mapped := tusErr(err)
			var tusFailure handler.Error
			if errors.As(mapped, &tusFailure) {
				// tusd has allocated the session but has not yet emitted Location.
				// Preserve the resource address on any post-allocation failure so
				// the client can retain an uncertain session or terminate it.
				tusFailure.HTTPResponse.Header["Location"] = TusUploadsBasePath + view.UID
				return nil, tusFailure
			}
			return nil, mapped
		}
		publishUploadChanged(s.events, res.RootID, res.PublishedPath)
	}
	return u, nil
}

// GetUpload fetches the session (the durable ledger row is the authority;
// the client's self-report never participates).
func (s *tusDataStore) GetUpload(ctx context.Context, id string) (handler.Upload, error) {
	principal := tusPrincipal(ctx)
	view, err := s.gateway.GetUpload(ctx, principal, id)
	if err != nil {
		return nil, tusErr(err)
	}
	if view.State == "ABORTED" {
		// tus termination removes the resource from the protocol surface. The
		// domain keeps its ABORTED ledger row for audit and quota evidence, so
		// project that terminal row as the tusd-style missing resource.
		return nil, handler.NewError("ERR_UPLOAD_TERMINATED", "upload: transfer session was terminated", http.StatusNotFound)
	}
	return &tusUpload{gateway: s.gateway, events: s.events, uid: id}, nil
}

// WriteChunk 把 PATCH body 桥成域 Chunk(offset 由 tusd 按 HEAD 权威核过,
// body ≤ MaxUploadChunkBytes;tus 无逐块 digest 头,桥接对实际字节自算
// SHA-256 填满域的 64-hex 词形门——域仍自算核对,客户端 digest 语义不降)。
// 写后读 frontier:到达声明长度即在同一请求内发布(域 Commit,发布
// 校验按 Create 的声明 digest 核实字节、读取时的 revision 作 CAS 基线);
// UNCERTAIN 折 503。
func (u *tusUpload) WriteChunk(ctx context.Context, offset int64, src io.Reader) (int64, error) {
	principal := tusPrincipal(ctx)
	body, err := io.ReadAll(io.LimitReader(src, MaxUploadChunkBytes+1))
	if err != nil {
		return 0, tusErr(errs.E(errs.CodeMalformedBody, "upload: chunk body unreadable"))
	}
	if len(body) > MaxUploadChunkBytes {
		return 0, tusErr(errs.E(errs.CodePayloadTooLarge,
			fmt.Sprintf("upload: chunk body exceeds the %d-byte budget", MaxUploadChunkBytes)))
	}
	sum := sha256.Sum256(body)
	if _, err := u.gateway.WriteChunk(ctx, principal, u.uid, offset, hex.EncodeToString(sum[:]), body); err != nil {
		return 0, tusErr(err)
	}
	view, err := u.gateway.GetUpload(ctx, principal, u.uid)
	if err != nil {
		return 0, tusErr(err)
	}
	if view.Frontier >= view.TotalSize {
		res, err := u.gateway.CommitUpload(ctx, principal, u.uid, view.Revision)
		if err != nil {
			// UNCERTAIN 腿的效果已可见(发布窗口),变更提示先于 503 呈现
			// 发出——与旧面 handleCommit 的 UNCERTAIN 位同位同理由
			// (naslo-d7jh):事件是刷新提示不是事实通道,不承诺耐久。
			if errs.Is(err, errs.CodeOperationUncertain) {
				publishUploadChanged(u.events, res.RootID, res.PublishedPath)
			}
			return 0, tusErr(err)
		}
		publishUploadChanged(u.events, res.RootID, res.PublishedPath)
	}
	return int64(len(body)), nil
}

// GetInfo 是 HEAD 的权威:session 行的 frontier/总长照实投影(COMMITTED
// 与 COMMIT_UNCERTAIN 的 offset 都等于总长—— tus 侧不再接受补写,UNCERTAIN
// 的裁决在域)。
func (u *tusUpload) GetInfo(ctx context.Context) (handler.FileInfo, error) {
	principal := tusPrincipal(ctx)
	view, err := u.gateway.GetUpload(ctx, principal, u.uid)
	if err != nil {
		return handler.FileInfo{}, tusErr(err)
	}
	return handler.FileInfo{ID: view.UID, Size: view.TotalSize, Offset: view.Frontier}, nil
}

// GetReader 关闭:下载不经本面(DisableDownload),域无 staging 读回语义
// (发布后的内容走 files 读授权面)。
func (u *tusUpload) GetReader(ctx context.Context) (io.ReadCloser, error) {
	return nil, handler.NewError("UNSUPPORTED", "upload: download is served by the files read face", http.StatusNotImplemented)
}

// FinishUpload 无附加动作:发布已在最后一块的同一请求内完成(fsync 序与
// CAS 落账都在域),这里没有第二个发布者。
func (u *tusUpload) FinishUpload(ctx context.Context) error { return nil }

// Terminate 桥域 Abort:关会话、释放配额预留、清理 staging。发布窗口的
// abort 由域 typed 拒绝(OPERATION_UNCERTAIN→503)——abort 绝不与发布竞争。
func (u *tusUpload) Terminate(ctx context.Context) error {
	principal := tusPrincipal(ctx)
	if _, err := u.gateway.AbortUpload(ctx, principal, u.uid); err != nil {
		return tusErr(err)
	}
	return nil
}

// AsTerminatableUpload 声明 termination 能力(upload 本身实现了 Terminate)。
func (s *tusDataStore) AsTerminatableUpload(upload handler.Upload) handler.TerminatableUpload {
	return upload.(handler.TerminatableUpload)
}
