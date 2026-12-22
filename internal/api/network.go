package api

// network.go — 网络配置域的 API 面(naslo-dz8.1,architecture.md §10
// 「网络只覆盖 NIC、DHCP/静态地址、路由、Bond/VLAN/Bridge 和 NAS 相关
// 防火墙规则」,§12 同一 API 契约)。只读观察 + 变更预览 + 变更应用;
// 真实改 NIC 的执行腿是 VM 票,域 Applier 缺席时 apply 是 typed 501
// (fail-closed 透传,绝不静默装成功)。
//
// 端点(全部会话门;写方法 CSRF 由装配层 CSRFMiddleware 把守,rules.go
// 同姿势):
//
//	GET  /api/v1/network
//	    网络观察投影:链路/地址/路由/计数器 + 覆盖度(FULL/PARTIAL)
//	    与证据源缺口(SourceErrs)。观察源失败是 typed
//	    NETWORK_SOURCE_FAILED / NETWORK_OBSERVATION_MALFORMED 逐字透传。
//	POST /api/v1/network/changes/preview
//	    对新鲜观察预览一批配置意图(静态地址/路由的增删 + Bond/VLAN/
//	    Bridge 设备的创建/删除/收编/脱离),零变更。逐条裁决 + 管理面
//	    存活判定(配置变更不得锁死管理面,fail-closed)。
//	POST /api/v1/network/changes/apply
//	    远程修改安全流程(naslo-dz8.2,architecture.md §10 逐字「预览 →
//	    保存恢复依据并安排限时回退 → 应用 → 用户从新地址确认」):预览
//	    门 → 保存恢复依据并安排限时回退(宿主定时动作;登记后复核在
//	    pending 才放行,「变更前安排并确认可执行」)→ 应用。请求体
//	    confirm 门(域 428);预检拒绝是 typed NETWORK_APPLY_BLOCKED;首
//	    阶段词族外的意图 typed NETWORK_REMOTE_FAMILY_UNSUPPORTED;回退
//	    不能安排 = 变更拒绝(零效应)。成功回答携带回退安排事实
//	    (deadline/定时单元/脚本路径)。
//	POST /api/v1/network/changes/confirm
//	    「用户从新地址确认」动词:按 planDigest 撤销定时回退。已执行的
//	    回退拒绝确认(409 NETWORK_ROLLBACK_ALREADY_EXECUTED);外部修改
//	    导致的跳过按知情接受回答(drift-acknowledged);结局不明是
//	    UNCERTAIN(不猜)。
//	GET  /api/v1/network/changes/pending
//	    未决回退状态(倒计时/宿主定时器在否/结局标记的惰性对账投影;
//	    无未决 = pending:null;最近一次已结算的回退也如实呈现)。
//
// 依赖方向(archtest 规则 (e)):api 不 import internal/domain/network;
// 域面经 NetworkFacade 消费者小接口进入,装配在 domain/network 动词
// 之上实现并投影 DTO(时间 jsonx.FormatTime)。形状校验单点在域
// (NETWORK_INTENT_INVALID 逐字透传,transport 零词汇知识)。
//
// 角色门(naslo-t80,2026-10-07 裁决,architecture.md §10/§11.2):变更族
// (changes/preview + changes/apply)是高级网络管理——admin-only,过注入
// 的 Authorizer(certs.go 同款:构造期 nil 拒绝,会话门→角色门→形状门)。
// GET 观察是读面,保持会话门。

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// MaxNetworkBodyBytes 是意图批请求体预算(意图是小对象,64KiB 已是
// 宽裕上界)。
const MaxNetworkBodyBytes = 64 << 10

// NetworkAddress 是一条观察到的地址投影。
type NetworkAddress struct {
	Family  string   `json:"family"` // inet | inet6
	CIDR    string   `json:"cidr"`
	Scope   string   `json:"scope"`
	Dynamic bool     `json:"dynamic"`
	Attrs   []string `json:"attrs,omitempty"`
}

// NetworkLinkDetail 是 Bond/VLAN/Bridge 型设备的 -d 明细键值投影(域
// LinkDetail 的逐字段镜像;只在自己的设备类型上有值)。bond primary 只
// 在 primary 成员已收编后由内核回显(实机 quirk),缺席如实缺字段。
type NetworkLinkDetail struct {
	BondMode    string `json:"bondMode,omitempty"`
	BondMiimon  int    `json:"bondMiimon,omitempty"`
	BondPrimary string `json:"bondPrimary,omitempty"`
	VLANID      int    `json:"vlanId,omitempty"`
	VLANProto   string `json:"vlanProto,omitempty"`
	BridgeSTP   bool   `json:"bridgeStp,omitempty"`
}

// NetworkLink 是一条观察到的链路投影。devKind/detail 来自 `ip -d link
// show` 明细面(可选证据面,Source 未实现/失败时如实缺席)。
type NetworkLink struct {
	Index     int                `json:"index"`
	Name      string             `json:"name"`
	Flags     []string           `json:"flags"`
	State     string             `json:"state"`
	MTU       int                `json:"mtu"`
	Master    string             `json:"master,omitempty"`
	LinkKind  string             `json:"linkKind,omitempty"`
	MAC       string             `json:"mac,omitempty"`
	AltNames  []string           `json:"altNames,omitempty"`
	DevKind   string             `json:"devKind,omitempty"`
	Detail    *NetworkLinkDetail `json:"detail,omitempty"`
	Addresses []NetworkAddress   `json:"addresses"`
}

// NetworkRoute 是一条观察到的路由投影。
type NetworkRoute struct {
	Default  bool   `json:"default"`
	Dst      string `json:"dst,omitempty"`
	Via      string `json:"via,omitempty"`
	Dev      string `json:"dev"`
	Proto    string `json:"proto,omitempty"`
	Scope    string `json:"scope,omitempty"`
	Src      string `json:"src,omitempty"`
	Metric   int    `json:"metric"`
	LinkDown bool   `json:"linkDown,omitempty"`
}

// NetworkObservation 是一次网络观察的投影(域 Observation 的逐字段
// 镜像;时间 jsonx 布局)。
type NetworkObservation struct {
	Links          []NetworkLink     `json:"links"`
	Routes         []NetworkRoute    `json:"routes"`
	Coverage       string            `json:"coverage"`
	SourceErrs     map[string]string `json:"sourceErrs,omitempty"`
	ObservedAt     string            `json:"observedAt"`
	HaveLinkDetail bool              `json:"haveLinkDetail"`
	HaveNetworkd   bool              `json:"haveNetworkd"`
}

// NetworkFirewallRule 是防火墙规则的提交面形状(与域 FirewallRule 的
// json 拼写同域;Origin/Handle/Chain 是证据轴,提交面不携带——铸造规则
// 由定义归 managed,句柄由领域从台账解析)。
type NetworkFirewallRule struct {
	ID        string `json:"id"`
	Direction string `json:"direction"` // in | out
	Action    string `json:"action"`    // accept | drop | reject
	Proto     string `json:"proto"`     // tcp | udp | any
	Port      string `json:"port,omitempty"`
	Source    string `json:"source,omitempty"`
	Dest      string `json:"dest,omitempty"`
	Comment   string `json:"comment,omitempty"`
}

// NetworkIntentSpec 是一条配置意图的提交面形状(与域 Intent 的 json
// 拼写一致:kind/link/addr/dst/via/dev/metric + 链路轴 mode/miimon/
// parent/vlanId/stp/mtu + 防火墙轴 ruleId/rule——它同时是 PlanDigest 决策
// 锚的稳定契约,拼写在域 intent.go 的 json tag 逐字钉定)。轴只在自己的
// kind 上合法(bond-create:mode/miimon;vlan-create:parent/vlanId;
// bridge-create:stp;link-master/link-unmaster/bond-primary:parent;
// mtu-set:link/mtu;fw-rule-add:rule;fw-rule-del:ruleId),错位由域形状
// 校验 typed 拒绝。
type NetworkIntentSpec struct {
	Kind   string               `json:"kind"`
	Link   string               `json:"link,omitempty"`
	Addr   string               `json:"addr,omitempty"`
	Dst    string               `json:"dst,omitempty"`
	Via    string               `json:"via,omitempty"`
	Dev    string               `json:"dev,omitempty"`
	Metric int                  `json:"metric,omitempty"`
	Mode   string               `json:"mode,omitempty"`
	Miimon int                  `json:"miimon,omitempty"`
	Parent string               `json:"parent,omitempty"`
	VlanID int                  `json:"vlanId,omitempty"`
	STP    string               `json:"stp,omitempty"`
	MTU    int                  `json:"mtu,omitempty"`
	RuleID string               `json:"ruleId,omitempty"`
	Rule   *NetworkFirewallRule `json:"rule,omitempty"`
}

// NetworkIntentVerdict 是预览里一条意图的裁决投影。
type NetworkIntentVerdict struct {
	Index   int    `json:"index"`
	Kind    string `json:"kind"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// NetworkAdminPath 是一条管理路径投影。
type NetworkAdminPath struct {
	Link string `json:"link"`
	Addr string `json:"addr"`
}

// NetworkPreview 是一次意图批预览的投影。
type NetworkPreview struct {
	Intents        []NetworkIntentVerdict `json:"intents"`
	Blocked        bool                   `json:"blocked"`
	Refusals       int                    `json:"refusals"`
	Survives       bool                   `json:"survives"`
	SurvivingPaths []NetworkAdminPath     `json:"survivingPaths"`
}

// NetworkApplyResult 是一次成功应用的事实投影(含限时回退安排)。
type NetworkApplyResult struct {
	PlanDigest string                   `json:"planDigest"`
	AppliedAt  string                   `json:"appliedAt"`
	Rollback   *NetworkRollbackSchedule `json:"rollback,omitempty"`
}

// NetworkRollbackSchedule 是随应用安排的限时回退事实(§10:应用前安排
// 并确认可执行;deadline 前未确认由宿主定时单元执行回退,独立于 nasd
// 存活)。
type NetworkRollbackSchedule struct {
	PlanDigest   string `json:"planDigest"`
	Deadline     string `json:"deadline"`
	DelaySeconds int    `json:"delaySeconds"`
	TimerUnit    string `json:"timerUnit"`
	ScriptPath   string `json:"scriptPath"`
	// PartialNote 记录 apply 部分落地后的改期事实(空 = 全批落地)。
	PartialNote string `json:"partialNote,omitempty"`
}

// NetworkConfirmResult 是确认动词的结算投影。
type NetworkConfirmResult struct {
	PlanDigest string `json:"planDigest"`
	// Outcome:rollback-cancelled(定时回退已撤销,变更成立)|
	// drift-acknowledged(回退因外部修改已跳过,操作员知情接受现状态)。
	Outcome string `json:"outcome"`
	At      string `json:"at"`
}

// NetworkPendingRollback 是未决回退的状态投影(惰性对账:宿主定时器与
// 结局标记先于台账词)。
type NetworkPendingRollback struct {
	State            string `json:"state"` // scheduled|confirmed|rolled-back|skipped-drift|unknown
	PlanDigest       string `json:"planDigest"`
	Deadline         string `json:"deadline,omitempty"`
	SecondsRemaining *int   `json:"secondsRemaining,omitempty"`
	TimerPending     *bool  `json:"timerPending,omitempty"`
	TimerUnit        string `json:"timerUnit,omitempty"`
	ScriptPath       string `json:"scriptPath,omitempty"`
	Outcome          string `json:"outcome,omitempty"`
	PartialNote      string `json:"partialNote,omitempty"`
	SettledAt        string `json:"settledAt,omitempty"`
}

// NetworkFacade 是网络域的消费者小接口(装配在 domain/network 的
// ObserveNetwork/PreviewApply/RemoteChange 动词之上实现并投影 DTO;
// typed 拒绝逐字透传)。ApplyChanges 的 actor 是发起应用的会话主体
// (naslo-2ea0:network.apply 审计行的 actor;域 apply 链无控制库事务,
// 落账是装配层的事后事实缝,sessionRevocationAuditor 同款)。
type NetworkFacade interface {
	Observe(ctx context.Context) (NetworkObservation, error)
	PreviewChanges(ctx context.Context, intents []NetworkIntentSpec) (NetworkPreview, error)
	ApplyChanges(ctx context.Context, intents []NetworkIntentSpec, confirm bool, actor string) (NetworkApplyResult, error)
	ConfirmChange(ctx context.Context, planDigest string) (NetworkConfirmResult, error)
	PendingChange(ctx context.Context) (*NetworkPendingRollback, error)
}

// NetworkAuthorizer 是网络变更族(预览/应用)的管理授权门(naslo-t80
// 裁决:§10/§11.2 高级网络管理是产品管理动作,admin-only;观察读面保持
// 会话门)。装配接 RBAC 事实,返回 typed 拒绝逐字透传。nil 构造参数是
// 装配错误——没有角色门的网络变更面不允许存在(fail-open 禁止,certs.go
// 同裁决)。
type NetworkAuthorizer func(principal SessionPrincipal) error

// NetworkDeps 是装配注入面。Facade、Sessions 与 Authorize 必填(构造期
// fail-closed:没有会话门或角色门的网络面不允许存在)。
type NetworkDeps struct {
	Facade    NetworkFacade
	Sessions  SessionResolver
	Authorize NetworkAuthorizer
	Now       func() time.Time // nil → time.Now
}

// NetworkService 服务网络观察与变更面。
type NetworkService struct {
	facade    NetworkFacade
	sessions  SessionResolver
	authorize NetworkAuthorizer
	now       func() time.Time
}

// NewNetworkService 接线网络面。
func NewNetworkService(deps NetworkDeps) (*NetworkService, error) {
	if deps.Facade == nil {
		return nil, errs.E(errs.CodeInternal, "api: network service requires a facade")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: network service requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: network service requires an authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &NetworkService{facade: deps.Facade, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *NetworkService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "network")
	mux.Handle("GET /api/v1/network", g.session(s.handleObserve))
	mux.Handle("POST /api/v1/network/changes/preview", g.admin(principalAdmin(s.authorize), s.handlePreview))
	mux.Handle("POST /api/v1/network/changes/apply", g.admin(principalAdmin(s.authorize), s.handleApply))
	mux.Handle("POST /api/v1/network/changes/confirm", g.admin(principalAdmin(s.authorize), s.handleConfirm))
	// pending 属变更族状态(naslo-82lfn):携带宿主回退脚本路径/systemd
	// 单元名/变更摘要——管理面事实,与 preview/apply/confirm 同轴 admin 门
	//(t80 的『网络观察读面会话门』不覆盖变更族状态)。
	mux.Handle("GET /api/v1/network/changes/pending", g.admin(principalAdmin(s.authorize), s.handlePending))
	return mux
}

// handleObserve 回当前网络观察。空集合是 [] 不是 null(集合契约)。
func (s *NetworkService) handleObserve(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	obs, err := s.facade.Observe(r.Context())
	if err != nil {
		writeError(w, "network", err)
		return
	}
	if obs.Links == nil {
		obs.Links = []NetworkLink{}
	}
	if obs.Routes == nil {
		obs.Routes = []NetworkRoute{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"observation": obs})
}

// handlePreview 受理意图批预览:管理角色门(naslo-t80)→ 严格解码 →
// 域(零变更)。预览是变更流的成员:裁决呈现是管理事实。
func (s *NetworkService) handlePreview(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	intents, ok := s.decodeIntents(w, r)
	if !ok {
		return
	}
	preview, err := s.facade.PreviewChanges(r.Context(), intents)
	if err != nil {
		writeError(w, "network", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preview": preview})
}

// handleApply 受理意图批应用:管理角色门(naslo-t80)→ 严格解码
// (intents + confirm 一次解码,body 只读一遍)→ 域(confirm 门与安全预检
// 单点在域,transport 透传 typed 裁决)。会话主体随 Facade 透传
// (naslo-2ea0:network.apply 审计的 actor)。
func (s *NetworkService) handleApply(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	env, ok := s.decodeApply(w, r)
	if !ok {
		return
	}
	result, err := s.facade.ApplyChanges(r.Context(), env.Intents, env.Confirm, p.UID)
	if err != nil {
		writeError(w, "network", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

// applyEnvelope 是 apply 请求体外壳(intents + confirm)。
type applyEnvelope struct {
	Intents []NetworkIntentSpec `json:"intents"`
	Confirm bool                `json:"confirm"`
}

// confirmEnvelope 是 confirm 请求体外壳(planDigest 决策锚寻址)。
type confirmEnvelope struct {
	PlanDigest string `json:"planDigest"`
}

// handleConfirm 受理确认动词:管理角色门(naslo-t80;确认=变更族动作,
// 撤销定时回退)→ 严格解码 → 域(按 digest 撤销;结局三态)。
func (s *NetworkService) handleConfirm(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	env, ok := s.decodeConfirm(w, r)
	if !ok {
		return
	}
	if env.PlanDigest == "" {
		writeError(w, "network", errs.E(errs.CodeSchemaInvalid,
			"network: confirm requires planDigest", "field", "planDigest"))
		return
	}
	result, err := s.facade.ConfirmChange(r.Context(), env.PlanDigest)
	if err != nil {
		writeError(w, "network", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

// handlePending 回未决回退状态(读面:会话门;惰性对账在域)。
func (s *NetworkService) handlePending(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	pending, err := s.facade.PendingChange(r.Context())
	if err != nil {
		writeError(w, "network", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending": pending})
}

// decodeIntents 严格解码意图批(preview 外壳 {intents:[...]})。
func (s *NetworkService) decodeIntents(w http.ResponseWriter, r *http.Request) ([]NetworkIntentSpec, bool) {
	env, ok := s.decodeEnvelope(w, r)
	if !ok {
		return nil, false
	}
	return env.Intents, true
}

// decodeApply 严格解码 apply 外壳(intents + confirm)。
func (s *NetworkService) decodeApply(w http.ResponseWriter, r *http.Request) (applyEnvelope, bool) {
	return s.decodeEnvelope(w, r)
}

// decodeConfirm 严格解码 confirm 外壳(planDigest;intents 轴不在本端点)。
func (s *NetworkService) decodeConfirm(w http.ResponseWriter, r *http.Request) (confirmEnvelope, bool) {
	var env confirmEnvelope
	if !s.decodeBody(w, r, &env) {
		return confirmEnvelope{}, false
	}
	return env, true
}

// decodeEnvelope 是 preview/apply 共享的一次性严格解码(body 只读一遍:
// Content-Type、预算上限、unknown field/重复键拒绝)。
func (s *NetworkService) decodeEnvelope(w http.ResponseWriter, r *http.Request) (applyEnvelope, bool) {
	var env applyEnvelope
	if !s.decodeBody(w, r, &env) {
		return applyEnvelope{}, false
	}
	return env, true
}

// decodeBody 是写端点共享的读取与严格解码(content-type/预算/形状门;
// body 只读一遍)。
func (s *NetworkService) decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		writeError(w, "network", errs.E(errs.CodeUnsupportedMediaType,
			"network: request body must be application/json"))
		return false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(MaxNetworkBodyBytes)+1))
	if err != nil {
		writeError(w, "network", errs.E(errs.CodeMalformedBody, "network: request body unreadable"))
		return false
	}
	if len(body) > MaxNetworkBodyBytes {
		writeError(w, "network", errs.E(errs.CodePayloadTooLarge,
			"network: request body exceeds the limit",
			"limitBytes", strconv.Itoa(MaxNetworkBodyBytes)))
		return false
	}
	if err := jsonx.DecodeStrict(body, dst); err != nil {
		writeError(w, "network", err)
		return false
	}
	return true
}
