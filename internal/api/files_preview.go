package api

// files_preview.go — Files 预览/缩略图 HTTP 面(naslo-d9x.8,
// architecture.md §6.3「全文检索与预览有资源上限。查询、摘要、缩略图和
// 下载均按当前权限检查;索引记录不授予文件访问权」;§2「无能力时不显示
// 入口」)。挂在 FilesService 既有路由表上,与 read 同一读面纪律:
//
//	POST /api/v1/files/preview/capabilities
//	    能力应答(静态,本构建事实):image/text/thumbnail 是否可用、
//	    video 是否可用(本构建无宿主视频能力探测缝 → false),以及
//	    资源预算数值。前端据此渲染入口——无能力不显示入口,前端绝不
//	    自行猜测服务端能力。
//	POST /api/v1/files/preview
//	    预览:图片字节流(嗅探类型,预算内流式转发)/ 文本抽样
//	    (首段 + UTF-8 尾界修剪)/ 视频字节流(能力位置位时)。超预算
//	    typed PAYLOAD_TOO_LARGE;不可预览类型 typed UNSUPPORTED。
//	POST /api/v1/files/thumbnail
//	    缩略图:png/jpeg/gif → 服务端生成的 PNG。生成失败是 typed 失败
//	    并如实呈现(SERVER_BUSY / PAYLOAD_TOO_LARGE / UNSUPPORTED /
//	    TIMEOUT),绝不把失败伪装成"无缩略图"。
//
// 逐请求权限(不得旁路):每个预览/缩略图请求先过 ReadAuthorizer(装配
// 注入 files.read 判定链——词汇门 → 主体门 → principals 行门 → 根授权
// 门,判定词形带 rootId(naslo-cqq9:§6.2 逐对象判权的对象锚含所在根)),
// 再开对象;拒绝 403,不泄露任何内容。会话门复用 guard 模式;objectToken
// 漂移核对与 read 同一比较轴(naslo-cj52:打开句柄 Observe() 的版本四元组
// dev/ino/mtime/size,复用 claimsVersion,NX-0446+naslo-hgxs)。
//
// 响应面纪律:字节响应一律 X-Content-Type-Options: nosniff +
// Content-Disposition: inline(用户内容永不以可执行类型出本面:可服务
// 类型白名单在域 Classify,文本永远 text/plain)。失败走 errs 信封
// (writeFilesError 同一管道)。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"naslo/internal/errs"
)

// FilesReadAction is the authorization action every read-path request is
// judged on — preview/thumbnail AND the list/stat/read verbs (naslo-5gl②:
// 同一判定链,不是第二套词汇;the files.read vocabulary the content search
// face already uses; the assembly's authorizer owns the word list).
const FilesReadAction = "files.read"

// FilesReadAuthorizer is the per-request read authorization gate (the
// consumer-side narrow interface; the assembly injects the same judgment
// chain the content search face uses). nil is a construction error —
// 没有授权门的读面/预览面不允许存在(fail-open 禁止,bundle.go 同纪律).
type FilesReadAuthorizer interface {
	// Authorize reports whether principal may read the object at rel under
	// rootID. The root is part of the judged word (naslo-cqq9: §6.2 判定
	// 轴是「当前 NAS 主体、操作类型、空间或目录及相对对象引用」——根盲
	// 词形对复数根集合产生假裁决); any non-nil error is a refusal
	// (fail-closed).
	Authorize(ctx context.Context, principal, action, rootID, rel string) error
}

// PreviewKindCaps / ThumbnailKindCaps / PreviewLimits are the capability
// report's wire projection (无能力不显示入口: the frontend renders
// entries strictly from this answer).
type PreviewKindCaps struct {
	Image bool `json:"image"`
	Text  bool `json:"text"`
	Video bool `json:"video"`
}

type ThumbnailKindCaps struct {
	Image bool `json:"image"`
}

type PreviewLimits struct {
	MaxPreviewBytes         int64 `json:"maxPreviewBytes"`
	MaxTextSampleBytes      int   `json:"maxTextSampleBytes"`
	MaxThumbnailSourceBytes int64 `json:"maxThumbnailSourceBytes"`
}

// OfficeCaps 是能力报告的 office 轴(naslo-wsgw7):DS 已连接时
// available=true 且 formats 携带可编辑词表——前端 planOpen 据此把
// 轻量只读预览(docx/xlsx)与 officeMissing(doc/ppt/…)升级到引擎
// 编辑;未连接时 available=false,前端沿用既有轻量判定。装配注入见
// office.go 的 OfficeCapsSurface(nil = 本装配没接 Office 集成,
// available 如实为假)。
type OfficeCaps struct {
	Available bool     `json:"available"`
	Formats   []string `json:"formats"`
}

type PreviewCapabilities struct {
	Preview   PreviewKindCaps   `json:"preview"`
	Thumbnail ThumbnailKindCaps `json:"thumbnail"`
	Limits    PreviewLimits     `json:"limits"`
	Office    OfficeCaps        `json:"office"`
	// Extract 是 files 面的装配事实(naslo-9o28c):ExtractGateway 未接线
	// 的二进制不挂解压路由,UI 据此不渲染解压入口(§2 无能力不显示入口;
	// 与 extract 路由的条件挂载同源,s.extract != nil 即真)。放在能力
	// 应答面上是因为它是 UI 唯一的能力探测面;可加字段不破坏旧客户端。
	Extract bool `json:"extract"`
}

// PreviewKind mirrors the engine's content classes (the cmd adapter maps
// field-for-field; the api layer never imports the domain — archtest (e)).
type PreviewKind string

const (
	PreviewKindImage PreviewKind = "image"
	PreviewKindText  PreviewKind = "text"
	PreviewKindVideo PreviewKind = "video"
	PreviewKindOther PreviewKind = "other"
)

// PreviewSource is one opened object handed to the preview surface. The
// FilesService owns the underlying handle (opened through the gateway's
// verified segment chain, token-checked) and closes it; the surface only
// reads through ReadAt.
type PreviewSource struct {
	Size   int64
	ReadAt func(p []byte, off int64) (int, error)
}

// PreviewSurface is the consumer-side view of the content preview engine
// (internal/domain/content; the assembly adapts). All calls carry the
// engine's typed refusals verbatim.
type PreviewSurface interface {
	// Capabilities reports this build's static capability answer.
	Capabilities() PreviewCapabilities
	// Classify sniffs the opened object's content (content is the
	// authority, never the file name) and answers the servable media type.
	Classify(ctx context.Context, src PreviewSource) (PreviewKind, string, error)
	// Thumbnail generates the PNG thumbnail (the engine's typed refusals
	// for over-budget / unsupported / busy / timeout).
	Thumbnail(ctx context.Context, src PreviewSource) ([]byte, error)
	// TextSample answers the bounded head sample of a text source.
	TextSample(ctx context.Context, src PreviewSource) ([]byte, error)
}

// filesPreviewRequest is the preview/thumbnail request shape (the read
// shape minus the range field; the token stays optional and revalidates
// against the OPENED handle — the read endpoint's discipline).
type filesPreviewRequest struct {
	RootID      string `json:"rootId"`
	Path        string `json:"path"`
	ObjectToken string `json:"objectToken,omitempty"`
}

// previewEnv is one opened, token-checked object with its closer. The
// handle was opened through the gateway's verified segment chain; the
// authorization and drift checks already passed when the handlers see it.
// pinned/observe 是流式预览的版本轴(naslo-v1hij):pinned 钉开桶时刻的
// Observe() 四元组(token 在场时同时核对 claims),流式拷贝逐块经 observe
// 复检——原地改写落地即截断,与 read 面同一比较轴,不依赖 token 在场。
type previewEnv struct {
	src     PreviewSource
	close   func()
	pinned  ObjectVersion
	observe func() (ObjectVersion, bool)
}

// observeOf adapts the handle's Observe to the env's boolean closure
// (an unreadable version is "cannot prove same" → truncate, fail closed).
func observeOf(h ObjectHandle) func() (ObjectVersion, bool) {
	return func() (ObjectVersion, bool) {
		v, err := h.Observe()
		return v, err == nil
	}
}

// openPreviewEnv is the shared prelude of the preview/thumbnail handlers:
// (session 由路由级会话门解析,主体作参数传入) → schema → root → path →
// 逐请求授权 → open → token 漂移核对. Every step is a typed refusal;
// ok=false means the answer is written.
func (s *FilesService) openPreviewEnv(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) (previewEnv, bool) {
	var req filesPreviewRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesBodyBytes) {
		return previewEnv{}, false
	}
	if !s.requireRoot(w, req.RootID) {
		return previewEnv{}, false
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok {
		return previewEnv{}, false
	}
	if rel == "" {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: preview requires a file path", "field", "path"))
		return previewEnv{}, false
	}
	// 逐请求权限:the files.read judgment chain runs BEFORE any open —
	// a refused principal never moves a byte(§6.3: 查询、摘要、缩略图和
	// 下载均按当前权限检查).
	if err := s.readAuth.Authorize(r.Context(), principal.UID, FilesReadAction, req.RootID, rel); err != nil {
		writeError(w, "files", err)
		return previewEnv{}, false
	}
	h, oerr := s.gateway.OpenObject(r.Context(), req.RootID, rel)
	if oerr != nil {
		if req.ObjectToken != "" && errs.Is(oerr, errs.CodeNotFound) {
			writeError(w, "files", errs.E(CodeObjectGone,
				"files: the object the token observed no longer exists"))
			return previewEnv{}, false
		}
		writeError(w, "files", oerr)
		return previewEnv{}, false
	}
	closeOnce := func() {
		if h != nil {
			_ = h.Close()
			h = nil
		}
	}
	fail := func(err error) (previewEnv, bool) {
		closeOnce()
		writeError(w, "files", err)
		return previewEnv{}, false
	}
	// 版本轴无条件建立(naslo-v1hij):token 在场时与 claims 核对
	// (NX-0446 axis + naslo-hgxs granularity,naslo-cj52: 与 read 面同轴,
	// 复用 claimsVersion——the token quotes the VERSION it observed; a
	// same-inode in-place rewrite is a different version,§6.2 重新开始
	// 而非拼接不同版本);无 token 的预览也持有开桶时刻的 pinned,流式
	// 拷贝逐块复检——原地改写落地即截断,而不是混版本响应体。
	pinned, verr := h.Observe()
	if verr != nil {
		return fail(errs.E(errs.CodeInternal,
			"files: observe the opened object for version pinning"))
	}
	if req.ObjectToken != "" {
		c, e := s.parseObjectToken(req.ObjectToken)
		if e != nil {
			return fail(e)
		}
		if c.Root != req.RootID || c.Path != rel || !claimsVersion(c).same(pinned) {
			return fail(errs.E(CodeObjectDrifted,
				"files: the opened object is not the version the token observed"))
		}
	}
	size, serr := h.Size()
	if serr != nil {
		return fail(serr)
	}
	return previewEnv{
		src:     PreviewSource{Size: size, ReadAt: h.ReadAt},
		close:   closeOnce,
		pinned:  pinned,
		observe: observeOf(h),
	}, true
}

// handlePreviewCapabilities answers the static capability report
// (session-gated; no per-path authorization — the report names no object).
// office 轴(naslo-wsgw7)按装配注入的 OfficeCapsSurface 求值:nil =
// 本装配没接 Office 集成,available 如实为假(formats 恒空数组,wire
// 形状稳定);非 nil 时读错误 typed 上抛——证据通道失效不答「不可用」
// 冒充事实(ProbeAvailable 同纪律)。
func (s *FilesService) handlePreviewCapabilities(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	caps := s.preview.Capabilities()
	// 解压路由按装配条件挂载(files.go 同款纪律),这里如实报告装配事实。
	caps.Extract = s.extract != nil
	if s.officeCaps != nil {
		office, err := s.officeCaps.Capabilities(r.Context())
		if err != nil {
			writeError(w, "files", err)
			return
		}
		caps.Office = office
	} else {
		caps.Office = OfficeCaps{Available: false, Formats: []string{}}
	}
	writeJSON(w, http.StatusOK, caps)
}

// handlePreview serves one object's preview: image bytes (streamed within
// the budget), a text head sample, or a video byte stream when the
// capability flag is on. Everything else is a typed UNSUPPORTED — 失败
// 如实呈现,绝不伪装成空内容.
func (s *FilesService) handlePreview(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	env, ok := s.openPreviewEnv(w, r, principal)
	if !ok {
		return
	}
	defer env.close()
	kind, mime, err := s.preview.Classify(r.Context(), env.src)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	switch kind {
	case PreviewKindImage:
		s.streamPreview(w, r, principal, env.src, mime, env.pinned, env.observe)
	case PreviewKindText:
		s.serveTextSample(w, r, env.src, mime)
	case PreviewKindVideo:
		if !s.preview.Capabilities().Preview.Video {
			// 无能力 = 如实不支持(422),绝不静默降级成空内容或猜测。
			writeError(w, "files", errs.E(errs.CodeUnsupported,
				"files: video preview is not available on this host",
				"contentType", mime))
			return
		}
		s.streamPreview(w, r, principal, env.src, mime, env.pinned, env.observe)
	default:
		writeError(w, "files", errs.E(errs.CodeUnsupported,
			"files: this content type has no preview", "contentType", mime))
	}
}

// streamPreview forwards the object's bytes with the sniffed media type.
// The budget check happens BEFORE the first byte: an oversize object is a
// typed PAYLOAD_TOO_LARGE refusal, never a truncated stream pretending to
// be the picture. Streaming keeps the memory bounded at the copy buffer.
//
// 在途流撤销联动(naslo-hy2a/nyvk):字节拷贝开始前把本请求登记进活动流注
// 册表(键 = 持久化 token 哈希 + 主体 UID),拷贝全程由派生 context 逐块
// 驱动——单会话撤销/主体全撤/会话到期取消匹配登记即断流;流结束 defer
// 注销;登记失败在写出任何字节前 typed 拒绝。
func (s *FilesService) streamPreview(w http.ResponseWriter, r *http.Request, principal SessionPrincipal,
	src PreviewSource, mime string, pinned ObjectVersion, observe func() (ObjectVersion, bool)) {
	caps := s.preview.Capabilities()
	if src.Size > caps.Limits.MaxPreviewBytes {
		writeError(w, "files", errs.E(errs.CodePayloadTooLarge,
			"files: the object exceeds the preview size budget",
			"limitBytes", strconv.FormatInt(caps.Limits.MaxPreviewBytes, 10),
			"sizeBytes", strconv.FormatInt(src.Size, 10)))
		return
	}
	streamReq, unregister, err := trackRequestStream(r, s.streams, s.tokenHash, sessionToken(r), principal.UID)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	defer unregister()
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Content-Length", strconv.FormatInt(src.Size, 10))
	w.WriteHeader(http.StatusOK)
	buf := make([]byte, streamBufferSize)
	copyPreviewRange(streamReq.Context(), w, &previewSectionReader{src: src, remaining: src.Size}, buf, pinned, observe)
}

// copyPreviewRange forwards the bounded preview bytes chunk by chunk under
// the stream-registration derived context: a cancelled session revocation
// aborts between chunks (naslo-nyvk; copyArchiveRange 同款形状), never
// streams a revoked session's object to completion.
func copyPreviewRange(ctx context.Context, dst io.Writer, src io.Reader, buf []byte,
	pinned ObjectVersion, observe func() (ObjectVersion, bool)) {
	for {
		if ctx.Err() != nil {
			return
		}
		// 逐块版本复检(naslo-v1hij,read 面 copyVersionedRange 同款):
		// 原地改写在流中落地 = 该块起截断(短于 Content-Length 的诚实
		// 短体),绝不拼接不同版本的字节;观察不可得同样截断(fail
		// closed,与 read 面一致)。
		if v, ok := observe(); !ok || !v.same(pinned) {
			return
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			written, werr := dst.Write(buf[:n])
			if werr != nil || written != n {
				return
			}
		}
		if rerr != nil || n == 0 {
			return
		}
	}
}

// serveTextSample answers the bounded text sample with the sniffed plain
// type (the charset label stays the sniffer's honest answer).
func (s *FilesService) serveTextSample(w http.ResponseWriter, r *http.Request, src PreviewSource, mime string) {
	sample, err := s.preview.TextSample(r.Context(), src)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Content-Length", strconv.Itoa(len(sample)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(sample)
}

// handleThumbnail serves the generated PNG thumbnail. Generation failures
// are the engine's typed refusals, forwarded verbatim (visible failure
// states client-side — never a fabricated placeholder).
func (s *FilesService) handleThumbnail(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	env, ok := s.openPreviewEnv(w, r, principal)
	if !ok {
		return
	}
	defer env.close()
	kind, mime, err := s.preview.Classify(r.Context(), env.src)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	if kind != PreviewKindImage {
		// 缩略图生成只面向图片;其他类型是 honest UNSUPPORTED(不是空图)。
		writeError(w, "files", errs.E(errs.CodeUnsupported,
			"files: thumbnails are generated for images only", "contentType", mime))
		return
	}
	png, err := s.preview.Thumbnail(r.Context(), env.src)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Content-Length", strconv.Itoa(len(png)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

// previewSectionReader streams [0, remaining) from the preview source —
// the same bounded shape as the read endpoint's sectionReader, without a
// range offset (the preview face answers whole-object bytes within budget).
type previewSectionReader struct {
	src       PreviewSource
	off       int64
	remaining int64
}

func (sr *previewSectionReader) Read(p []byte) (int, error) {
	if sr.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > sr.remaining {
		p = p[:sr.remaining]
	}
	n, err := sr.src.ReadAt(p, sr.off)
	sr.off += int64(n)
	sr.remaining -= int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, err
	}
	if sr.remaining <= 0 {
		return n, io.EOF
	}
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}
