package api

// office.go — ONLYOFFICE Document Server 编辑会话面(naslo-wsgw7)。
//
// 三条路由,一个服务,一个挂载点(/api/v1/office;会话门与 DS 门分开
// 是本面的核心形状——DS 拿不到浏览器会话 cookie,凭据是签发给会话
// 的 ofc1 令牌 + DS 侧的共享密钥 JWT):
//
//	POST /api/v1/office/session   (会话门)创建一个编辑会话
//	GET  /api/v1/office/doc?ot=   (ofc1 门)DS 按会话签发的 URL 拉字节
//	POST /api/v1/office/callback?ot= (ofc1 门 + DS JWT)DS 保存回调
//
// 会话语义(naslo-98xy 的 Phase B 输入,files_update.go 头注的分工):
//   - 会话创建 = 一次服务器观察(stat + OpenObject 版本钉),全部会话
//     事实(root/path/版本四元组/主体/TTL)签进 ofc1 令牌——令牌是
//     「观察,不是授权」的同一纪律,只是观察窗拉长到编辑会话量级
//     (DefaultOfficeTokenTTL);版本四元组在场意味着任何中途漂移
//     都使令牌失效,DS 的保存打不进被第三方改过的文件;
//   - 保存回调 = 条件覆盖写(expect=令牌引用的版本),域 UpdateFile
//     的RESOURCE_VERSION_CONFLICT 路径原样生效:文件在编辑期间被
//     别处改过 → 回调应答 {"error":1}(DS 编辑器如实显示保存失败),
//     绝不静默覆盖(§6.2 重新检查目标版本);
//   - 逐请求判权不省:doc/callback 每次都按令牌绑定的主体重走
//     files.read / files.write 判定链——会话创建后权限被撤销的主体,
//     其进行中的会话打不进字节也存不进结果(能力不完整就拒绝)。
//
// 安全纪律:
//   - DS 域名不可信:ofc1 令牌只在会话应答里签发给浏览器,经
//     document.url / callbackUrl 原样回到 DS 的出站请求;令牌绑定
//     精确版本与主体,猜不出(16 字节 nonce)、改不动(HMAC);
//   - DS JWT 只证「请求来自配置了同一密钥的 DS」,不替代 ofc1 判定
//     (哪个文件/哪个版本/哪个主体,只有 ofc1 令牌知道);
//   - 回调 url(DS 缓存文件地址)只收 http(s),下载有预算
//     (MaxOfficeSaveBytes)与墙钟,不跟随重定向;
//   - 密封密钥经 Engine 按需开封,本面不落明文,错误不带密钥。

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
)

// FilesWriteAction 是写路径的逐请求判定词(域 files.write 同词,与
// FilesReadAction 同一判定链的两族词)。
const FilesWriteAction = "files.write"

const (
	// officeTokenPrefix 把 office 会话令牌隔离在 objectToken 的命名
	// 空间之外(前缀隔离 = files_token.go 的域分离纪律):ofc1 令牌
	// 不能当 files/read 的 objectToken 用,反之亦然。
	officeTokenPrefix = "ofc1."
	// DefaultOfficeTokenTTL 是一个编辑会话的观察窗。比 objectToken 的
	// 10 分钟长两个量级:编辑会话合法地跨越数小时(DS 关闭/保存回调
	// 在会话尾部才发生);版本绑定保证了"长窗"不变成"过期授权"——
	// 文件一变,令牌即死。
	DefaultOfficeTokenTTL = 24 * time.Hour
	// MaxOfficeSaveBytes 是一次保存回调的内容预算(DS 缓存文件先整体
	// 进内存再走 UpdateFile;256 MiB 是"文档"量级上界,超出 typed 413,
	// 不是成功路径的一部分)。会话创建时以同一预算拒绝超大文件——
	// 存不回去的会话不允许开始。
	MaxOfficeSaveBytes = 256 << 20
	// officeDownloadTimeout 是一次保存回调里从 DS 拉文件的墙钟预算。
	officeDownloadTimeout = 5 * time.Minute
	// MaxOfficeCallbackBodyBytes 是回调体预算(DS 回调是 KB 量级 JSON;
	// 历史携带 token 字段,预算从宽)。
	MaxOfficeCallbackBodyBytes = 256 << 10
)

// OfficeInstanceView 是已连接 DS 实例的登记事实投影(Engine 回答;
// 无密封引用、无密钥)。
type OfficeInstanceView struct {
	BaseURL           string
	CallbackBaseURL   string
	BackendVersion    string
	SupportedContract string
}

// OfficeEditorConfig 是签发给 DS 的编辑配置对象(DS api.js 的消费形;
// 签名 = SignConfig 的 JWT 主体,payload-is-body 实机形态)。
type OfficeEditorConfig struct {
	Document     officeDocumentCfg `json:"document"`
	DocumentType string            `json:"documentType"`
	EditorConfig officeEditorCfg   `json:"editorConfig"`
}

type officeDocumentCfg struct {
	FileType    string          `json:"fileType"`
	Key         string          `json:"key"`
	Title       string          `json:"title"`
	URL         string          `json:"url"`
	Permissions map[string]bool `json:"permissions"`
}

type officeEditorCfg struct {
	CallbackURL string `json:"callbackUrl"`
	Lang        string `json:"lang,omitempty"`
	Mode        string `json:"mode"`
}

// OfficeCallbackBody 是 DS 回调体的消费投影(onlyoffice.CallbackBody
// 的传输侧镜像;Engine 验签后逐字段投回)。
type OfficeCallbackBody struct {
	Key         string
	Status      int
	URL         string
	ChangesURL  string
	FileType    string
	LastSave    string
	NotModified bool
	Users       []string
}

// OfficeEngineSurface 是 DS 集成编排的消费者侧小接口(contentcore 在
// onlyoffice.Service 之上适配;typed 拒绝逐字透传)。api 不 import
// 集成包(archtest (e))。
type OfficeEngineSurface interface {
	// Status 回答已连接实例的登记事实;未连接 = typed NOT_FOUND。
	Status(ctx context.Context) (OfficeInstanceView, error)
	// SignConfig 用共享密钥签发编辑配置(HS256 JWT,payload-is-body)。
	SignConfig(ctx context.Context, config OfficeEditorConfig) (string, error)
	// VerifyCallback 验签并解析一次保存回调(authorization 是请求的
	// Authorization 头原值;DS 头/体双携带的实测形状由 Engine 兜住)。
	VerifyCallback(ctx context.Context, authorization string, body []byte) (OfficeCallbackBody, error)
	// DocumentTypeForExt 把扩展名映到 DS documentType 词;不在编辑
	// 词表内 = false。
	DocumentTypeForExt(ext string) (string, bool)
	// Formats 回答可编辑格式词表(能力报告的 formats 轴)。
	Formats() []string
}

// OfficeCapsSurface 是能力报告的 office 轴(装配注入;nil = 本装配
// 没接 Office 集成,应答 available:false —— 诚实的缺席,不是探测
// 失败的伪装)。非 nil 时读错误 typed 上抛(证据通道失效不答
// 「不可用」冒充事实,capabilities.go 的 ProbeAvailable 同纪律)。
// OfficeCaps 的 wire 投影在 files_preview.go(与报告类型同处)。
type OfficeCapsSurface interface {
	Capabilities(ctx context.Context) (OfficeCaps, error)
}

// OfficeDeps 是装配注入面。
type OfficeDeps struct {
	Gateway FileGateway
	// Sessions 是会话门(session 路由)。
	Sessions SessionResolver
	// RootsSource 是根词形门的事实源(requireRoot 同宽)。
	RootsSource FilesRootsSource
	// ReadAuthorizer / WriteAuthorizer 是逐请求 files.read / files.write
	// 判定门。没有授权门的字节面不允许存在(fail-open 禁止)。
	ReadAuthorizer  FilesReadAuthorizer
	WriteAuthorizer FilesReadAuthorizer
	// WriteGateway 是条件覆盖写面(保存回调的唯一落笔通道)。
	// nil = 本装配没有写面 → session 路由不挂载(没有写面就不能
	// 兑现保存,开会话是假能力)。
	WriteGateway FilesWriteGateway
	// Engine 是 DS 集成面(Status/SignConfig/VerifyCallback)。
	// nil = 本装配没接 Office 集成 → 整个服务不挂载。
	Engine       OfficeEngineSurface
	TokenKeyFile string
	// TokenTTL 是 office 会话令牌的观察窗;<=0 → DefaultOfficeTokenTTL。
	TokenTTL time.Duration
	Now      func() time.Time
}

// OfficeService serves /api/v1/office.
type OfficeService struct {
	gateway   FileGateway
	sessions  SessionResolver
	rootsSrc  FilesRootsSource
	readAuth  FilesReadAuthorizer
	writeAuth FilesReadAuthorizer
	write     FilesWriteGateway
	engine    OfficeEngineSurface
	key       *tokenKey
	ttl       time.Duration
	now       func() time.Time
}

// NewOfficeService 接线编辑会话面(构造期 fail-closed)。
func NewOfficeService(deps OfficeDeps) (*OfficeService, error) {
	if deps.Engine == nil {
		return nil, errs.E(errs.CodeInternal, "api: office requires an engine (未接 Office 集成的装配不挂本面)")
	}
	if deps.Gateway == nil {
		return nil, errs.E(errs.CodeInternal, "api: office requires a gateway")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: office requires a session resolver")
	}
	if deps.ReadAuthorizer == nil || deps.WriteAuthorizer == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: office requires read and write authorizers (逐请求授权门缺席的会话面不允许存在)")
	}
	if deps.WriteGateway == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: office requires a write gateway (存不回结果的会话是假能力,不开)")
	}
	key, err := loadTokenKey(deps.TokenKeyFile)
	if err != nil {
		return nil, err
	}
	ttl := deps.TokenTTL
	if ttl <= 0 {
		ttl = DefaultOfficeTokenTTL
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &OfficeService{
		gateway:   deps.Gateway,
		sessions:  deps.Sessions,
		rootsSrc:  deps.RootsSource,
		readAuth:  deps.ReadAuthorizer,
		writeAuth: deps.WriteAuthorizer,
		write:     deps.WriteGateway,
		engine:    deps.Engine,
		key:       key,
		ttl:       ttl,
		now:       now,
	}, nil
}

// Handler 构建本面路由。session 路由走会话门;doc/callback 是 DS 面,
// 注册为显式 public(凭据是 ofc1 令牌 + DS JWT,不是浏览器 cookie;
// 认证在 handler 内部第一步发生),middleware.go 的 .public 语义:
// 故意无会话的路由必须显式说出来。
func (s *OfficeService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "office")
	if s.write != nil {
		mux.Handle("POST /api/v1/office/session", g.session(s.handleSession))
	}
	mux.Handle("GET /api/v1/office/doc", g.public(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleDoc(w, r)
	})))
	mux.Handle("POST /api/v1/office/callback", g.public(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleCallback(w, r)
	})))
	return mux
}

// --- session face ---------------------------------------------------------------

// officeSessionRequest 是会话创建请求(路径以 wire 展示形给出,服务
// 端 normalize;lang 投影给 DS 编辑器界面语言)。
type officeSessionRequest struct {
	RootID string `json:"rootId"`
	Path   string `json:"path"`
	Lang   string `json:"lang,omitempty"`
}

// officeSessionResponse 是会话应答:前端 new DocsAPI.DocEditor(el, cfg)
// 的全部事实。editor 配置对象与 token 逐字透传给 api.js,前端不做
// 任何再加工(所有安全事实——key/URL/JWT——都由本面决定)。
type officeSessionResponse struct {
	// ApiScriptUrl 是 DS 的 api.js 加载地址(跨源 script,DS 基址来自
	// 实例行登记事实)。
	ApiScriptUrl string `json:"apiScriptUrl"`
	// Editor 是 DS 编辑配置对象(document/fileType/key/url +
	// editorConfig/callbackUrl;文档键与两个 URL 由本面构造)。
	Editor OfficeEditorConfig `json:"editor"`
	// Token 是签给 DS 的配置 JWT(编辑配置对象的 HS256 签名;DS 用
	// 它核对配置未被篡改)。
	Token string `json:"token"`
	// DocumentServerVersion 是连接时实测的 DS 版本(诊断呈现)。
	DocumentServerVersion string `json:"documentServerVersion"`
}

// handleSession 创建一个编辑会话(会话门 → 形状 → 根/路径词形 →
// 逐请求 read+write 判定 → 打开并钉版本 → 签发令牌与配置)。
func (s *OfficeService) handleSession(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req officeSessionRequest
	if !decodeJSON(w, r, "office", &req, MaxFilesBodyBytes) {
		return
	}
	if req.RootID == "" || req.Path == "" {
		writeError(w, "office", errs.E(errs.CodeSchemaInvalid,
			"office: session requires the storage root and the file path",
			"field", "rootId"))
		return
	}
	if len(req.Lang) > 16 {
		writeError(w, "office", errs.E(errs.CodeSchemaInvalid,
			"office: session lang exceeds the budget", "field", "lang"))
		return
	}
	if !officeRequireRoot(w, req.RootID) {
		return
	}
	rel, err := normalizeReadPath(req.Path)
	if err != nil {
		writeError(w, "office", err)
		return
	}
	if rel == "" {
		writeError(w, "office", errs.E(errs.CodeSchemaInvalid,
			"office: session requires a file path", "field", "path"))
		return
	}
	ext := extOfName(rel)
	documentType, ok := s.engine.DocumentTypeForExt(ext)
	if !ok {
		writeError(w, "office", errs.E(errs.CodeUnsupported,
			"office: this format has no document server editing session", "ext", ext))
		return
	}
	// 逐请求判权:读与写都过链——能开编辑会话的主体必须两者兼备
	// (只读主体开"编辑会话"是假能力;拒绝如实落在权限轴)。
	if err := s.readAuth.Authorize(r.Context(), principal.UID, FilesReadAction, req.RootID, rel); err != nil {
		writeError(w, "office", err)
		return
	}
	if err := s.writeAuth.Authorize(r.Context(), principal.UID, FilesWriteAction, req.RootID, rel); err != nil {
		writeError(w, "office", err)
		return
	}
	// 实例登记事实(未连接 = Engine 的 typed NOT_FOUND → DEPENDENCY_
	// BLOCKED 投影:动作被缺位的外部服务挡住,不是对象缺席)。
	st, err := s.engine.Status(r.Context())
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			writeError(w, "office", errs.E(errs.CodeDependencyBlocked,
				"office: no document server is connected; connect one in Settings"))
			return
		}
		writeError(w, "office", err)
		return
	}
	// 打开并钉版本(会话创建 = 一次服务器观察;打开句柄的 Observe
	// 是版本轴,handleRead 同一比较轴)。
	h, oerr := s.gateway.OpenObject(r.Context(), req.RootID, rel)
	if oerr != nil {
		writeError(w, "office", oerr)
		return
	}
	defer func() { _ = h.Close() }()
	pinned, verr := h.Observe()
	if verr != nil {
		writeError(w, "office", errs.E(errs.CodeInternal,
			"office: observe the opened object for version pinning"))
		return
	}
	size, serr := h.Size()
	if serr != nil {
		writeError(w, "office", serr)
		return
	}
	if size > MaxOfficeSaveBytes {
		writeError(w, "office", errs.E(errs.CodePayloadTooLarge,
			"office: the file exceeds the document server editing budget",
			"maxBytes", strconv.FormatInt(MaxOfficeSaveBytes, 10)))
		return
	}
	// 会话令牌:全部事实签进令牌(主体在 actor 字段;版本四元组让
	// 中途漂移即时失效)。
	tok, terr := s.mintOfficeToken(req.RootID, rel, pinned, principal.UID)
	if terr != nil {
		writeError(w, "office", terr)
		return
	}
	// URL 基址:实例行的 callback_base_url 优先(DS 网络视图与浏览器
	// 不同时的显式操作员事实);空 = 按本次请求推导(同网部署的缺省)。
	// 协议取请求传输面:r.TLS 在场即 https(naslo-semx1 腿⑥①,硬编码
	// http:// 曾让 TLS 部署下 DS 拉取仍走 http)。X-Forwarded-Proto 不
	// 读——可转发 header 不是事实(全仓 login_limit/webdav 出站同纪律),
	// 本面也没有受信反代概念;TLS 由反代终结的部署,诚实出路是操作员
	// 登记 callback_base_url 显式事实,不是读客户端可伪造的头。
	base := strings.TrimRight(st.CallbackBaseURL, "/")
	if base == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	docURL := base + "/api/v1/office/doc?ot=" + url.QueryEscape(tok)
	callbackURL := base + "/api/v1/office/callback?ot=" + url.QueryEscape(tok)
	name := rel
	if idx := strings.LastIndex(rel, "/"); idx >= 0 {
		name = rel[idx+1:]
	}
	config := OfficeEditorConfig{
		DocumentType: documentType,
		Document: officeDocumentCfg{
			FileType: ext,
			Key:      s.documentKey(req.RootID, rel, pinned),
			Title:    name,
			URL:      docURL,
			Permissions: map[string]bool{
				"edit": true,
			},
		},
		EditorConfig: officeEditorCfg{
			CallbackURL: callbackURL,
			Lang:        req.Lang,
			Mode:        "edit",
		},
	}
	token, serr2 := s.engine.SignConfig(r.Context(), config)
	if serr2 != nil {
		writeError(w, "office", serr2)
		return
	}
	writeJSON(w, http.StatusOK, officeSessionResponse{
		ApiScriptUrl:          strings.TrimRight(st.BaseURL, "/") + "/web-apps/apps/api/documents/api.js",
		Editor:                config,
		Token:                 token,
		DocumentServerVersion: st.BackendVersion,
	})
}

// --- doc face (DS fetches the bytes) ---------------------------------------------

// handleDoc 服务 DS 的 document.url 拉取(ofc1 令牌 = 版本绑定观察;
// 实测 DS 10:GET,无 Range,携带自己的 Bearer JWT——本面不收 DS 的
// JWT,令牌本身就是这份 URL 的凭据)。
func (s *OfficeService) handleDoc(w http.ResponseWriter, r *http.Request) {
	claims, e := s.parseOfficeToken(r.URL.Query().Get("ot"))
	if e != nil {
		writeError(w, "office", e)
		return
	}
	// 逐请求判权(令牌绑定的主体;会话创建后撤销的主体打不走字节)。
	if err := s.readAuth.Authorize(r.Context(), claims.Actor, FilesReadAction, claims.Root, claims.Path); err != nil {
		writeError(w, "office", err)
		return
	}
	h, oerr := s.gateway.OpenObject(r.Context(), claims.Root, claims.Path)
	if oerr != nil {
		if errs.Is(oerr, errs.CodeNotFound) {
			writeError(w, "office", errs.E(CodeObjectGone,
				"office: the object the session observed no longer exists"))
			return
		}
		writeError(w, "office", oerr)
		return
	}
	defer func() { _ = h.Close() }()
	pinned, verr := h.Observe()
	if verr != nil {
		writeError(w, "office", errs.E(errs.CodeInternal,
			"office: observe the opened object for version pinning"))
		return
	}
	if !claimsVersion(claims.objectClaims).same(pinned) {
		writeError(w, "office", errs.E(CodeObjectDrifted,
			"office: the opened object is not the version the session observed"))
		return
	}
	size, serr := h.Size()
	if serr != nil {
		writeError(w, "office", serr)
		return
	}
	ext := extOfName(claims.Path)
	w.Header().Set("Content-Type", officeContentType(ext))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("inline; filename=%q", officeFileName(claims.Path)))
	w.Header().Set("ETag", strongObjectETag(pinned))
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	// 全量流式拷贝,逐块版本复检(copyVersionedRange 与 read 面同一
	// 机器:中途被改写即截断,不拼接跨版本响应体)。
	copyVersionedRange(r.Context(), w, h, 0, size, pinned)
}

// --- callback face (DS saves) -----------------------------------------------------

// officeCallbackResponse 是回调应答(DS 契约:error=0 收到,error!=0
// 保存失败——DS 编辑器如实显示,底稿不动)。
type officeCallbackResponse struct {
	Error int `json:"error"`
}

func (s *OfficeService) handleCallback(w http.ResponseWriter, r *http.Request) {
	claims, e := s.parseOfficeToken(r.URL.Query().Get("ot"))
	if e != nil {
		writeError(w, "office", e)
		return
	}
	body := readLimitedOrClose(w, r, MaxOfficeCallbackBodyBytes)
	if body == nil {
		return
	}
	cb, err := s.engine.VerifyCallback(r.Context(), r.Header.Get("Authorization"), body)
	if err != nil {
		writeError(w, "office", err)
		return
	}
	// 文档键核对:回调必须属于本会话(令牌签发的 key;DS 重放别的
	// 会话的回调打不进本会话绑定的对象)。
	if cb.Key != "" && cb.Key != s.documentKey(claims.Root, claims.Path, claimsVersion(claims.objectClaims)) {
		writeError(w, "office", errs.E(errs.CodeSchemaInvalid,
			"office: the callback does not belong to this document session"))
		return
	}
	switch cb.Status {
	case onlyofficeCallbackEditing, onlyofficeCallbackClosed, onlyofficeCallbackSaveError:
		// 进入编辑 / 无更改关闭 / DS 侧保存出错:纯知会,应答收到。
		writeJSON(w, http.StatusOK, officeCallbackResponse{Error: 0})
		return
	case onlyofficeCallbackSaveReady, onlyofficeCallbackForceSave:
		s.handleCallbackSave(w, r, claims, cb)
		return
	default:
		// 未知状态:不假装成功(实机钉死的词表外都是异常;DS 侧
		// 如实得到失败应答)。
		writeJSON(w, http.StatusOK, officeCallbackResponse{Error: 1})
	}
}

// handleCallbackSave 是 status 2/6 的保存腿:DS 缓存文件 → 预算内
// 下载 → 条件覆盖写(expect=会话版本)→ 应答。typed 拒绝(冲突/
// 权限/对象消失)一律 {"error":1}:DS 编辑器如实显示保存失败,
// 底稿保持别的版本——绝不静默覆盖(§6.2)。
func (s *OfficeService) handleCallbackSave(w http.ResponseWriter, r *http.Request, claims officeClaims, cb OfficeCallbackBody) {
	fail := func() {
		writeJSON(w, http.StatusOK, officeCallbackResponse{Error: 1})
	}
	if cb.NotModified || cb.URL == "" {
		// notmodified 实测在场于无实际更改的强制保存;url 缺席的
		// 保存请求无处取文件——按失败答(DS 会重试/提示)。
		fail()
		return
	}
	// 判权在字节之前(§6.3 纪律:被拒主体一个字节都不动;会话创建后
	// 撤销的主体存不进结果)。
	if err := s.writeAuth.Authorize(r.Context(), claims.Actor, FilesWriteAction, claims.Root, claims.Path); err != nil {
		fail()
		return
	}
	u, err := url.Parse(cb.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fail()
		return
	}
	// 下载 URL 钉登记实例 host(naslo-semx1 腿⑥②,纵深防御——主门仍是
	// DS 共享密 JWT):DS 只会让 Naslo 拉它自己的缓存文件,登记 BaseURL
	// 是操作员声明的 DS 网络事实;URL host 不落在该主机 = 别的网络位置,
	// 即使 JWT 验签通过也不出站(SSRF 撒网面收口)。比较取 hostname 不含
	// 端口且大小写不敏感:钉的是「哪台机器」,DS 自渲染 URL 与登记基址
	// 的端口形态差(缺省端口/显式端口)不构成位置漂移。实例事实读失败
	// 或实例已断开 = 无法钉,fail-closed 按契约应 {"error":1}(typed 细
	// 节留服务端日志,不进 DS 应答)。
	st, serr := s.engine.Status(r.Context())
	if serr != nil {
		log.Printf("office: save callback unverifiable, registered instance fact unread: %v", serr)
		fail()
		return
	}
	regHost := ""
	if reg, perr := url.Parse(st.BaseURL); perr == nil {
		regHost = reg.Hostname()
	}
	if regHost == "" || !strings.EqualFold(u.Hostname(), regHost) {
		log.Printf("office: save callback URL host %q is not the registered document server host %q; fetch refused",
			u.Hostname(), regHost)
		fail()
		return
	}
	content, ok := s.downloadFromDS(w, r, cb.URL)
	if !ok {
		return
	}
	expect := claimsVersion(claims.objectClaims)
	if _, err := s.write.UpdateFile(r.Context(), claims.Actor, claims.Root, claims.Path, content, &expect); err != nil {
		// 冲突/权限/消失/预算……全部 typed 拒绝逐字吞进 {"error":1}
		// (DS 契约只有一个错误词;typed 细节留在服务端日志/事件面,
		// 不进 DS 应答)。
		fail()
		return
	}
	writeJSON(w, http.StatusOK, officeCallbackResponse{Error: 0})
}

// downloadFromDS 从回调 url 拉 DS 缓存文件(预算 + 墙钟 + 不跟随
// 重定向;超出预算 = 保存失败,半截内容绝不落盘——三态纪律:取不全
// 就是 FAILED,不是"存一部分")。
func (s *OfficeService) downloadFromDS(w http.ResponseWriter, r *http.Request, rawURL string) ([]byte, bool) {
	fail := func() ([]byte, bool) {
		writeJSON(w, http.StatusOK, officeCallbackResponse{Error: 1})
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), officeDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fail()
	}
	// 不跟随重定向(naslo-keg72):注释承诺必须由 CheckRedirect 兑现——
	// 缺省跟随会让 3xx 把取数改道到重定向目标(回调 URL 是 DS 持密钥
	// 签发的,但改道目标不受任何登记约束)。
	client := &http.Client{
		Timeout: officeDownloadTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fail()
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fail()
	}
	content, err := io.ReadAll(io.LimitReader(resp.Body, MaxOfficeSaveBytes+1))
	if err != nil || len(content) > MaxOfficeSaveBytes {
		return fail()
	}
	return content, true
}

// --- office token machinery (files_token.go 同机器,前缀隔离) ----------------------

// officeClaims 是 ofc1 令牌的 claims:objectClaims 全部版本事实 +
// actor(会话主体)。嵌入内联序列化;前缀隔离见 officeTokenPrefix。
type officeClaims struct {
	objectClaims
	Actor string `json:"ac,omitempty"`
}

// mintOfficeToken 签发一个编辑会话观察(主体 + 版本四元组 + TTL)。
func (s *OfficeService) mintOfficeToken(rootID, path string, v ObjectVersion, actor string) (string, error) {
	nonce, err := randomNonce()
	if err != nil {
		return "", errs.E(errs.CodeInternal, "office: mint session token: randomness unavailable")
	}
	return s.key.seal(officeTokenPrefix, officeClaims{
		objectClaims: objectClaims{
			V: 1, Root: rootID, Path: path,
			Dev: v.Dev, Ino: v.Ino, Mt: v.MtimeNs, Sz: v.Size,
			Exp: s.now().Add(s.ttl).UnixNano(), Nonce: nonce,
		},
		Actor: actor,
	})
}

// parseOfficeToken 验签 + 形状 + TTL(签名/形状失败 = SCHEMA_INVALID;
// 过期 = OBJECT_TOKEN_EXPIRED,与 objectToken 同词形)。
func (s *OfficeService) parseOfficeToken(raw string) (officeClaims, *errs.Error) {
	var c officeClaims
	ok, err := s.key.open(officeTokenPrefix, raw, &c)
	if err != nil || !ok || c.V != 1 || c.Root == "" || c.Path == "" {
		return officeClaims{}, errs.E(errs.CodeSchemaInvalid,
			"office: session token is not a token this service issued", "field", "ot")
	}
	if s.now().UnixNano() >= c.Exp {
		return officeClaims{}, errs.E(CodeObjectTokenExpired,
			"office: the editing session observation expired; start a new session")
	}
	return c, nil
}

// documentKey 从版本四元组派生 DS 文档键(确定于 (root, path, version):
// 同一版本重开会话得到同一键 = DS 缓存/协作会话连续;保存生效后版本
// 变 → 键变 → 下一会话是全新文档)。HMAC(token key)使键不可伪造,
// 40 个 hex 字符在 DS 键长预算内(实机 10.0.0.169 接受)。
func (s *OfficeService) documentKey(rootID, path string, v ObjectVersion) string {
	mac := hmac_sha256(s.key.key, []byte(fmt.Sprintf("office-key\x00%s\x00%s\x00%d:%d:%d:%d",
		rootID, path, v.Dev, v.Ino, v.MtimeNs, v.Size)))
	return hex.EncodeToString(mac[:20])
}

// --- shared helpers ----------------------------------------------------------------

func officeRequireRoot(w http.ResponseWriter, id string) bool {
	if id == FilesVirtualRootID {
		writeError(w, "office", errs.E(errs.CodePermissionDenied,
			"office: the aggregate root is a listing marker only; address a storage root", "rootId", id))
		return false
	}
	return true
}

func extOfName(name string) string {
	idx := strings.LastIndex(name, ".")
	if idx <= 0 || idx == len(name)-1 {
		return ""
	}
	return strings.ToLower(name[idx+1:])
}

func officeFileName(path string) string {
	idx := strings.LastIndex(path, "/")
	if idx >= 0 {
		return path[idx+1:]
	}
	return path
}

// officeContentType 是 doc 面的内容类型词表(白名单;词表外一律
// application/octet-stream——用户内容永不以猜测类型出本面)。
func officeContentType(ext string) string {
	switch ext {
	case "docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case "doc":
		return "application/msword"
	case "odt":
		return "application/vnd.oasis.opendocument.text"
	case "rtf":
		return "application/rtf"
	case "xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "xls":
		return "application/vnd.ms-excel"
	case "xlsm":
		return "application/vnd.ms-excel.sheet.macroEnabled.12"
	case "ods":
		return "application/vnd.oasis.opendocument.spreadsheet"
	case "pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case "ppt":
		return "application/vnd.ms-powerpoint"
	case "odp":
		return "application/vnd.oasis.opendocument.presentation"
	default:
		return "application/octet-stream"
	}
}

// readLimitedOrClose 有界读体(超预算 = 413 + 断连,慢速体不再喂)。
// 返回 nil = 已应答。
func readLimitedOrClose(w http.ResponseWriter, r *http.Request, limit int64) []byte {
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		writeError(w, "office", errs.E(errs.CodeMalformedBody,
			"office: the callback body is unreadable"))
		return nil
	}
	if int64(len(body)) > limit {
		writeError(w, "office", errs.E(errs.CodePayloadTooLarge,
			"office: the callback body exceeds the budget"))
		return nil
	}
	return body
}

// DS 回调状态词(api 面的分诊词表;数字语义由 onlyoffice 包实测钉死,
// 这里只写分诊——词表外的数字 = 异常)。
const (
	onlyofficeCallbackEditing   = 1
	onlyofficeCallbackSaveReady = 2
	onlyofficeCallbackSaveError = 3
	onlyofficeCallbackClosed    = 4
	onlyofficeCallbackForceSave = 6
)
