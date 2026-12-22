package api

// sync_endpoints.go — sync 端点管理面(naslo-v6y):远端 NAS 连接事实的
// 登记/列表/删除与能力查询。挂载在 SyncService.Handler() 的 mux 内
// (Endpoints surface 注入时;装配恒注入,测试可缺席——rebaseline 同款
// 诚实缺席)。
//
// 端点裁决(最小 CRUD;依据票面「列表/登记/删除」与域面现状):
//
//	GET    /api/v1/sync/endpoints
//	    登记簿全列表。行是连接事实投影——凭据只有密封引用,本视图永不
//	    携带材料或引用值(write-only 事实)。空表如实答 []。
//	POST   /api/v1/sync/endpoints
//	    登记。形状门(名称/主机/端口/认证方式/指纹词形/凭据二选一)在
//	    域 typed 拒绝,本面零复制;uid 与密封 ref 都由服务端铸造,请求体
//	    没有 uid 字段。凭据明文只过本请求:严格解码后交 surface 密封入
//	    库,响应与日志只见密封事实(TOFU:HostKeyFingerprint 必携——操
//	    作员首连观察的钉扎;平台不盲采首连指纹,没有「先连再看」的形状)。
//	DELETE /api/v1/sync/endpoints/{uid}
//	    移除登记(未知 uid typed NOT_FOUND)。登记行与密封信封同生共死
//	    (naslo-ggo4):域面同一写事务内先清点 sync_jobs 引用——仍被任务
//	    引用的端点 typed DEPENDENCY_BLOCKED 并列出引用(删除资源 ≠ 删除
//	    数据,job 行/基线/run 史照旧保留,可用性面诚实拒绝;naslo-19a4n),
//	    无引用才删行并随行销毁密封信封(v038 时代的「密封 blob 不回删」
//	    裁决已收回)。
//	GET    /api/v1/sync/endpoints/{uid}/capabilities
//	    能力查询(只读):对真实端点跑能力探针,三态如实投影——
//	    CAPABILITIES_PROVEN(能力事实 + 模式禁用矩阵逐行)/
//	    ENDPOINT_CAPABILITY_UNSUPPORTED(可达但端点类不支持,确定性能力
//	    裁决)/ ENDPOINT_UNAVAILABLE(其余一切:不可达/凭据/宿主钥不匹配
//	    ——瞬态事实,没有能力裁决)。判定单一权威在域
//	    (CapabilityModeMatrix + EndpointCapabilities),本面只投影,不
//	    发明第二套判定。
//
// 依赖方向(sync.go 同款,archtest (b)/(e)):api 不 import
// internal/domain/sync;域事实经 SyncEndpointsSurface 消费者小接口进入,
// 视图是本文件的投影类型;typed 拒绝逐字透传。
//
// 面内纪律(sync.go 同款):会话门复用 SessionCookieName +
// SessionResolver;JSON 严格解码(unknown field/重复键=422);请求体
// 预算 16 KiB(小定形,凭据 PEM 在内);错误一律 errs 信封;CSRF 由装
// 配层既有 CSRFMiddleware 包裹(POST/DELETE 是 unsafe 方法)。
//
// 角色门(naslo-t80,2026-10-07 裁决,architecture.md §8.2):登记簿
// 管理——登记(携 SFTP 凭据密封)、删除(摘远端连接事实)——是基础设施
// 管理,admin-only,过 SyncDeps.EndpointAuthorize(certs.go 同款:会话门
// →角色门→形状门;Endpoints 注入时 nil 构造拒绝)。
//
// 读面提门(naslo-5exs,2026-10-29 审查轮 R2):列表与能力查询同过
// admin 门(与 selftest 读面 admin 门 dc4ee50 同词面判法——g.admin +
// principalAdmin,同一注入门):登记簿行是内网拓扑事实
// (host/port/username/hostKeyFingerprint/root),与登记/删除同一敏感级;
// 会话级放行等于向全体登录用户泄露内网同步拓扑。探针零写的性质不变,
// 变的是它的读者范围。

import (
	"context"
	"net/http"
)

// MaxSyncEndpointBodyBytes 是端点登记请求体预算(小定形;PEM 私钥在内,
// 超预算 413)。
const MaxSyncEndpointBodyBytes = 16 << 10

// 端点认证方式词汇(域词逐字镜像;校验单点在域)。
const (
	SyncEndpointAuthPassword   = "PASSWORD"
	SyncEndpointAuthPrivateKey = "PRIVATE_KEY"
)

// 能力查询三态词。UNSUPPORTED/UNAVAILABLE 与域 BLOCKED 词逐字一致
// (internal/domain/sync capability.go/vocab.go 的单一判定投影);
// PROVEN 是「能力经真实协议观察证实」的查询面词。
const (
	SyncEndpointVerdictProven      = "CAPABILITIES_PROVEN"
	SyncEndpointVerdictUnsupported = "ENDPOINT_CAPABILITY_UNSUPPORTED"
	SyncEndpointVerdictUnavailable = "ENDPOINT_UNAVAILABLE"
)

// SyncEndpointView 是一行 sync_endpoints 的投影。永不携带凭据材料或
// 密封引用值(登记簿的 wire 形状里凭据是 write-only 事实)。
type SyncEndpointView struct {
	UID                string `json:"uid"`
	Name               string `json:"name"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	Username           string `json:"username"`
	AuthMethod         string `json:"authMethod"`
	HostKeyFingerprint string `json:"hostKeyFingerprint"`
	Root               string `json:"root,omitempty"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
}

// SyncEndpointCreate 是登记请求体。凭据字段 PASSWORD/PRIVATE_KEY 二选
// 一(组合违规在域 typed 拒绝);HostKeyFingerprint 必携(TOFU 钉扎,
// SHA256: 词形)。
type SyncEndpointCreate struct {
	Name               string `json:"name"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	Username           string `json:"username"`
	AuthMethod         string `json:"authMethod"`
	Password           string `json:"password,omitempty"`
	PrivateKeyPem      string `json:"privateKeyPem,omitempty"`
	KeyPassphrase      string `json:"keyPassphrase,omitempty"`
	HostKeyFingerprint string `json:"hostKeyFingerprint"`
	Root               string `json:"root,omitempty"`
}

// SyncModeGate 是模式禁用矩阵的一行投影(域 ModeGate 的逐字段镜像)。
type SyncModeGate struct {
	Mode    string `json:"mode"`
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"`
}

// SyncEndpointCapabilityFacts 是端点能力四轴的投影(域
// EndpointCapabilities 的逐字段镜像)。
type SyncEndpointCapabilityFacts struct {
	Enumeration         bool `json:"enumeration"`
	FencedWrite         bool `json:"fencedWrite"`
	ContentIdentity     bool `json:"contentIdentity"`
	ConditionalDeletion bool `json:"conditionalDeletion"`
}

// SyncEndpointCapabilitiesView 是能力查询的应答:三态裁决 + (证实时的)
// 能力事实与模式禁用矩阵 + (未证实时的)原因词。Detail 携带未证实的
// typed 原因(如 SFTP_HOST_KEY_MISMATCH);PROVEN 时省略。
type SyncEndpointCapabilitiesView struct {
	UID          string                       `json:"uid"`
	Verdict      string                       `json:"verdict"`
	Capabilities *SyncEndpointCapabilityFacts `json:"capabilities,omitempty"`
	ModeGates    []SyncModeGate               `json:"modeGates,omitempty"`
	Detail       string                       `json:"detail,omitempty"`
}

// SyncEndpointAuthorizer 是端点登记簿(登记/删除/列表/能力查询)的管理
// 授权门(naslo-t80 裁决:登记携 SFTP 凭据密封、远端连接是基础设施事实,
// admin-only;naslo-5exs 把列表与能力查询提进门——登记簿行是内网拓扑
// 事实,与登记同敏感级)。装配接 RBAC 事实,返回 typed 拒绝逐字透传。
// Endpoints surface 注入时 nil 构造参数是装配错误(fail-open 禁止,
// certs.go 同裁决)。
type SyncEndpointAuthorizer func(principal SessionPrincipal) error

// SyncEndpointsSurface 是端点管理面的消费者侧小接口(装配在域 store +
// transport 之上实现;typed 拒绝逐字透传)。
type SyncEndpointsSurface interface {
	ListEndpoints(ctx context.Context) ([]SyncEndpointView, error)
	RegisterEndpoint(ctx context.Context, principal string, in SyncEndpointCreate) (SyncEndpointView, error)
	DeleteEndpoint(ctx context.Context, principal, uid string) error
	EndpointCapabilities(ctx context.Context, uid string) (SyncEndpointCapabilitiesView, error)
}

type syncEndpointsListResponse struct {
	Endpoints []SyncEndpointView `json:"endpoints"`
}

// handleListEndpoints 回登记簿全列表(空表是 [] 不是 null;零写路径)。
// admin 门在路由层(naslo-5exs:连接事实是内网拓扑,与登记同门)。
func (s *SyncService) handleListEndpoints(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	views, err := s.endpoints.ListEndpoints(r.Context())
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	if views == nil {
		views = []SyncEndpointView{}
	}
	writeJSON(w, http.StatusOK, syncEndpointsListResponse{Endpoints: views})
}

// handleRegisterEndpoint 受理登记。管理角色门先于形状门(naslo-t80)。
// 形状门在域 typed 拒绝(本面零复制);uid/密封 ref 服务端铸造;201 回
// 写后必观察的重读行。
func (s *SyncService) handleRegisterEndpoint(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in SyncEndpointCreate
	if !decodeJSON(w, r, "sync", &in, MaxSyncEndpointBodyBytes) {
		return
	}
	view, err := s.endpoints.RegisterEndpoint(r.Context(), principal.UID, in)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

// handleDeleteEndpoint 移除登记。登记簿管理角色门(naslo-t80)。未知
// uid typed NOT_FOUND 逐字透传;成功 204(rules.go 同款)。
func (s *SyncService) handleDeleteEndpoint(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	if err := s.endpoints.DeleteEndpoint(r.Context(), principal.UID, r.PathValue("uid")); err != nil {
		writeError(w, "sync", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleEndpointCapabilities 回能力三态查询。只读:探针非破坏性(握手
// + realpath + 枚举首页),不写端点。admin 门在路由层(naslo-5exs:能力
// 查询的判定材料是端点连接事实,与列表同门)。矩阵空档是 [] 不是 null;
// PROVEN 必携能力事实与矩阵(域单一判定),未证实必携原因词。
func (s *SyncService) handleEndpointCapabilities(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.endpoints.EndpointCapabilities(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	if view.ModeGates == nil {
		view.ModeGates = []SyncModeGate{}
	}
	writeJSON(w, http.StatusOK, view)
}
