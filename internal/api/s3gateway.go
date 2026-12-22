package api

// s3gateway.go — S3 网关 Provider 的观察与 serving plan 产品面(naslo-ppx;
// architecture.md §5.3「S3 binding 引用 Shared Folder 与具体 gateway 实例,
// 保留 bucket/key 映射、协议凭据与访问规则等实际配置;其协议状态、授权、
// 启停及版本检查沿用第 4 节和第 5.2 节」)。
//
// 端点(全部会话门;写方法 CSRF 由装配层 CSRFMiddleware 把守,network.go
// 同姿势):
//
//	GET /api/v1/sharing/s3gateway/instances/{instanceUid}/observation
//	    对登记实例的当前 serving plan 跑三级证据链观察(L1 可达性/L2 S3
//	    协议面 + 逐 bucket 授权字节比对/L3 落盘 plan 重发射)。落盘 plan
//	    缺席(首落盘前)= planPersisted:false + availability Unknown——
//	    不可观察 ≠ 健康,面不发明观察。typed 拒绝逐字透传。
//	PUT /api/v1/sharing/s3gateway/instances/{instanceUid}/plan
//	    提交新一代 serving plan(ExpectedDigest 基线缝:期望摘要 = 调用方
//	    最后读回的落盘 digest,空 = 首落盘;漂移 = typed
//	    RESOURCE_VERSION_CONFLICT,零触碰)。管理写入要求当前 NAS Admin；
//	    影响面、实例身份、目标边界与后端能力继续在 Provider/装配核验。回执
//	    是三态裁决(serving/provably-dead/unknown)+ 三链观察 + 写后读回
//	    的落盘 digest(调用方的下一个基线)。
//
// 诚实边界(§5.3「不能仅因目录可读取就宣称具备全部 S3 语义」;providers/
// s3gateway doc.go 在册):
//   - 权限呈递真实 S3 语义:逐 access key 的 S3 动作枚举(实机验证过的
//     封闭词汇),不硬套 RW/RO/NONE/DENY;账户是网关 IAM 的 access key
//     (只发现不创建——create-user 的 argv-secret 通道边界在册,产品裁决
//     前不伪装账户供给)。
//   - 无配额面:请求与视图都没有配额字段,不假装配额存在。
//   - 版本化是显式选入(versioningDir),不是默认语义;无端点伪装
//     「对象版本」产品能力。
//   - root 凭据只随本次请求进 Provider 缝(白名单 env 进子进程、探测凭据
//     进观察客户端),不落盘、不进 plan 字节、不进任何回执。
//
// 依赖方向(archtest 规则 b:api 不 import providers):本文件是投影与
// 传输形状,证据轴/回执词汇的校验单点在 Provider 缝;wire 视图由装配
// (cmd/nasd(已退役,naslo-mht4)/s3wiring.go)逐字段搬运。会话门/严格解码/预算/错误信封与
// network.go 同姿势。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxS3GatewayPlanBodyBytes 是 plan 提交体预算(bucket/grant 行是小定形
// 对象;64 KiB 对数百 binding 仍宽裕)。
const MaxS3GatewayPlanBodyBytes = 64 << 10

// S3GatewayL1View 是可达性轴证据投影(s3gateway.L1Result 逐字段镜像)。
type S3GatewayL1View struct {
	Outcome string `json:"outcome"`
	Detail  string `json:"detail,omitempty"`
}

// S3GatewayBucketProbeView 是单 bucket 协议面探测投影(s3gateway.BucketProbe
// 逐字段镜像;Verdict/PolicyMatch 是封闭证据词汇,不是散文)。
type S3GatewayBucketProbeView struct {
	Bucket      string `json:"bucket"`
	Verdict     string `json:"verdict"`
	Present     string `json:"present,omitempty"`
	PolicyMatch string `json:"policyMatch,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// S3GatewayL2View 是协议面轴证据投影(s3gateway.L2Result 逐字段镜像)。
type S3GatewayL2View struct {
	Outcome string                     `json:"outcome"`
	Detail  string                     `json:"detail,omitempty"`
	Probes  []S3GatewayBucketProbeView `json:"probes,omitempty"`
}

// S3GatewayL3View 是落盘 plan 重发射轴证据投影(s3gateway.L3Result 逐字段
// 镜像)。
type S3GatewayL3View struct {
	Outcome        string `json:"outcome"`
	Diagnosis      string `json:"diagnosis,omitempty"`
	ExpectedDigest string `json:"expectedDigest,omitempty"`
	ObservedDigest string `json:"observedDigest,omitempty"`
}

// S3GatewayEvidenceView 是一次三链观察的投影(Availability 落 storage 既有
// availability 词汇 Available/Unavailable/Unknown;逐轴保留,折叠不改写轴)。
type S3GatewayEvidenceView struct {
	Availability string           `json:"availability"`
	Reachability *S3GatewayL1View `json:"reachability,omitempty"`
	Face         *S3GatewayL2View `json:"face,omitempty"`
	Plan         *S3GatewayL3View `json:"plan,omitempty"`
}

// S3GatewayObservationView 是观察端点的应答形状。PlanPersisted=false =
// 首落盘前(实例已登记但还没有 NAS 渲染面):Evidence 缺席、Detail 说明,
// 不发明观察。
type S3GatewayObservationView struct {
	InstanceUID   string                 `json:"instanceUid"`
	PlanPersisted bool                   `json:"planPersisted"`
	PlanDigest    string                 `json:"planDigest,omitempty"`
	Evidence      *S3GatewayEvidenceView `json:"evidence,omitempty"`
	Detail        string                 `json:"detail,omitempty"`
}

// S3GatewayEndpointSpec 是端点声明。Trusted 是装配/提交方的显式可信界面
// 声明:非 loopback 字面端点必须显式声明(渲染门 typed 拒绝默认放行)。
type S3GatewayEndpointSpec struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	Trusted bool   `json:"trusted"`
}

// S3GatewayTLSSpec 是网关级 TLS 声明(成对路径或全空 = off;半对是形状
// 错误,Provider 渲染门 typed 拒绝)。
type S3GatewayTLSSpec struct {
	CertPath string `json:"certPath,omitempty"`
	KeyPath  string `json:"keyPath,omitempty"`
}

// S3GatewayGrantSpec 是一行授权:一个 access key 在一个 bucket 上的 S3
// 动作集(实机验证过的封闭词汇;词汇外动作 Provider 渲染门 typed 422)。
type S3GatewayGrantSpec struct {
	Account string   `json:"account"`
	Actions []string `json:"actions"`
}

// S3GatewayBucketSpec 是一个 binding 的 bucket 映射声明。bucket 名就是
// 网关根下条目的名字(后端定律,无别名机制)——wire 面不携带第二个名字,
// 映射由装配按名字兑现(直挂目录;名字即声明)。
type S3GatewayBucketSpec struct {
	Name   string               `json:"name"`
	Grants []S3GatewayGrantSpec `json:"grants,omitempty"`
}

// S3GatewayPlanRequest 是新一代 serving plan 的提交体。ExpectedPlanDigest
// 是基线缝(空 = 首落盘);root 凭据随本次提交进 Provider 缝(白名单 env),
// 绝不落盘。网关根与 IAM 目录是装配自有管理事实,不在提交面(操作方不
// 选 NAS 受控目录的落点)。
type S3GatewayPlanRequest struct {
	ExpectedPlanDigest string                 `json:"expectedPlanDigest"`
	RootAccessKey      string                 `json:"rootAccessKey"`
	RootSecretKey      string                 `json:"rootSecretKey"`
	ProbeTLSInsecure   bool                   `json:"probeTLSInsecure"`
	Endpoint           S3GatewayEndpointSpec  `json:"endpoint"`
	AdminEndpoint      *S3GatewayEndpointSpec `json:"adminEndpoint,omitempty"`
	Region             string                 `json:"region"`
	HealthPath         string                 `json:"healthPath,omitempty"`
	Metadata           string                 `json:"metadata"`
	SidecarDir         string                 `json:"sidecarDir,omitempty"`
	ReadOnly           bool                   `json:"readOnly"`
	BucketLinks        bool                   `json:"bucketLinks"`
	VersioningDir      string                 `json:"versioningDir,omitempty"`
	TLS                S3GatewayTLSSpec       `json:"tls"`
	Buckets            []S3GatewayBucketSpec  `json:"buckets"`
}

// S3GatewayPlanReceiptView 是 plan 提交的三态回执。State 落
// serving/provably-dead/unknown 词汇(§4 服务控制);PlanDigest 是提交后
// 写后读回的落盘 digest(调用方的下一个基线;读失败如实缺席)。Err 腿的
// 逐字成因在 Provider 缝内,本面透传 typed 拒绝、不复制错误分类。
type S3GatewayPlanReceiptView struct {
	State      string                 `json:"state"`
	LoadKnown  bool                   `json:"loadKnown"`
	Addr       string                 `json:"addr,omitempty"`
	PlanDigest string                 `json:"planDigest,omitempty"`
	Detail     string                 `json:"detail,omitempty"`
	Evidence   *S3GatewayEvidenceView `json:"evidence,omitempty"`
}

// S3GatewaySurface 是 S3 网关观察/plan 面的消费者小接口(装配在 providers/
// s3gateway 的 Control/Observe 之上实现并投影;typed 拒绝逐字透传)。
type S3GatewaySurface interface {
	// Observation 对登记实例的当前落盘 plan 跑三级证据链观察。
	Observation(ctx context.Context, instanceUID string) (S3GatewayObservationView, error)
	// ApplyPlan 提交新一代 serving plan(基线缝/影响面/身份闸单点在缝)。
	// actor 是发起提交的会话主体 UID(sharing.s3gateway.plan_apply 审计行
	// 的 actor,§12;装配层落账,network.apply 的装配缝同款);空 = 无主体
	// 的内部调用,不落账(无主体无账)。
	ApplyPlan(ctx context.Context, instanceUID string, req S3GatewayPlanRequest, actor string) (S3GatewayPlanReceiptView, error)
}

// S3GatewayAuthorizer checks the current NAS Admin role for plan writes.
// Bucket/key policy declarations govern actual protocol use independently.
type S3GatewayAuthorizer func(principal SessionPrincipal) error

// S3GatewayDeps 是装配注入面。Surface、Sessions 与 Authorize 必填(构造期
// fail-closed:没有会话门或 plan 角色门的网关面不允许存在)。
type S3GatewayDeps struct {
	Surface   S3GatewaySurface
	Sessions  SessionResolver
	Authorize S3GatewayAuthorizer // plan 提交的管理角色门(naslo-guj1)
}

// S3GatewayService 服务 S3 网关观察与 plan 面。
type S3GatewayService struct {
	surface   S3GatewaySurface
	sessions  SessionResolver
	authorize S3GatewayAuthorizer
}

// NewS3GatewayService 接线 S3 网关面。
func NewS3GatewayService(deps S3GatewayDeps) (*S3GatewayService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: s3gateway service requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: s3gateway service requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: s3gateway service requires a plan authorizer")
	}
	return &S3GatewayService{surface: deps.Surface, sessions: deps.Sessions, authorize: deps.Authorize}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *S3GatewayService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, time.Now, "s3gateway")
	mux.Handle("GET /api/v1/sharing/s3gateway/instances/{instanceUid}/observation", g.session(s.handleObservation))
	mux.Handle("PUT /api/v1/sharing/s3gateway/instances/{instanceUid}/plan", g.admin(principalAdmin(s.authorize), s.handleApplyPlan))
	return mux
}

// handleObservation 回三级证据链观察(只读;不存在实例 = 登记面 typed
// NOT_FOUND 逐字透传)。
func (s *S3GatewayService) handleObservation(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.Observation(r.Context(), r.PathValue("instanceUid"))
	if err != nil {
		writeError(w, "s3gateway", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleApplyPlan 受理新一代 serving plan:会话门 → 角色门(naslo-guj1,
// 未授权 403 且 provider surface 零触达)→ 严格解码 → Provider 缝(基线
// 缝/授权闸/身份闸单点在缝)。
func (s *S3GatewayService) handleApplyPlan(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in S3GatewayPlanRequest
	if !decodeJSON(w, r, "s3gateway", &in, MaxS3GatewayPlanBodyBytes) {
		return
	}
	view, err := s.surface.ApplyPlan(r.Context(), r.PathValue("instanceUid"), in, principal.UID)
	if err != nil {
		writeError(w, "s3gateway", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
