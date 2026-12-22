package api

// push_devices.go — 推送设备关联自助面(naslo-uty.10,architecture.md
// §11.3「移动端在已登录 NAS 登记通知关联……设备注销时撤销」)。
//
// 端点(全部会话门,principal 一律取会话 UID——自助面:调用方永远
// 只能读写自己的关联,请求体里没有 principal 字段,transport 不收伪造
// 身份;这是与 notification-rules「recipient 是声明字段」的关键区别,
// 设备关联是主体私有数据,规则是产品配置):
//
//	GET    /api/v1/push-devices
//	    本主体已登记设备,登记顺序;空集回 [] 不是 null。
//	POST   /api/v1/push-devices
//	    登记一块设备:请求体 {token, label},服务端铸造 id 与时间;
//	    同 token 重登记 = 所有权转移(重装登录,域 upsert 裁决)。
//	    成功 201 + 设备投影;形状违规 typed SCHEMA_INVALID 逐字透传
//	    (校验单点在域,transport 零词汇知识)。
//	DELETE /api/v1/push-devices/{id}
//	    注销撤销。204 无体;未知 id 与越权注销他人设备同为 404
//	    NOT_FOUND(不泄露存在性,域裁决逐字透传)。
//
// 依赖方向(archtest 规则 (e)):api 不 import internal/domain/notify;
// 域设备面经 PushDeviceStore 消费者小接口进入,装配在 notify.Service
// 动词之上实现并投影 DTO(时间 jsonx.FormatTime)。写方法 CSRF 由装配
// 层 CSRFMiddleware 把守(rules.go 同姿势)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxPushDeviceBodyBytes 是设备登记请求体预算(token ≤512 + label
// ≤128 + JSON 外壳,4 KiB 远够)。
const MaxPushDeviceBodyBytes = 4 << 10

// PushDeviceSpec 是设备登记请求体:提交面形状(无 id、无时间、无
// principal——三者都由服务端裁决:身份来自会话,id/时间服务端铸造)。
type PushDeviceSpec struct {
	Token string `json:"token"`
	Label string `json:"label"`
}

// PushDevice 是一条已登记设备关联的投影(域 Device 的逐字段镜像)。
// Token 完整回显:设备行归登记它的主体,自助面把路由事实回给自己的
// 设备是契约内语义(token 是设备标识不是凭据,§11.3);CreatedAt/
// UpdatedAt 为 jsonx 布局字符串。
type PushDevice struct {
	ID        string `json:"id"`
	Principal string `json:"principal"`
	Token     string `json:"token"`
	Label     string `json:"label"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// PushDeviceStore 是设备面的消费者小接口(装配在 notify.Service 的
// RegisterDevice/ListDevices/DeregisterDevice 动词之上实现,typed 拒绝
// 逐字透传;principal-scoped:List/Deregister 只触达该主体的行)。
type PushDeviceStore interface {
	ListPushDevices(ctx context.Context, principal string) ([]PushDevice, error)
	RegisterPushDevice(ctx context.Context, principal string, spec PushDeviceSpec) (PushDevice, error)
	DeregisterPushDevice(ctx context.Context, principal, id string) error
}

// PushDevicesDeps 是装配注入面。Store 与 Sessions 必填(构造期
// fail-closed:没有会话门的设备面不允许存在)。
type PushDevicesDeps struct {
	Store    PushDeviceStore
	Sessions SessionResolver
	Now      func() time.Time // nil → time.Now
}

// PushDevicesService 服务 /api/v1/push-devices。
type PushDevicesService struct {
	store    PushDeviceStore
	sessions SessionResolver
	now      func() time.Time
}

// NewPushDevicesService 接线设备自助面。
func NewPushDevicesService(deps PushDevicesDeps) (*PushDevicesService, error) {
	if deps.Store == nil {
		return nil, errs.E(errs.CodeInternal, "api: push devices require a store")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: push devices require a session resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &PushDevicesService{store: deps.Store, sessions: deps.Sessions, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *PushDevicesService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "push devices")
	mux.Handle("GET /api/v1/push-devices", g.session(s.handleList))
	mux.Handle("POST /api/v1/push-devices", g.session(s.handleRegister))
	mux.Handle("DELETE /api/v1/push-devices/{id}", g.session(s.handleDeregister))
	return mux
}

// handleList 回本主体设备(登记顺序)。空集是 [] 不是 null(集合契约)。
func (s *PushDevicesService) handleList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	devices, err := s.store.ListPushDevices(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "push devices", err)
		return
	}
	if devices == nil {
		devices = []PushDevice{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

// handleRegister 受理设备登记:会话门 → 严格解码(unknown field/重复
// 键/预算)→ 域(形状校验单点、id/时间服务端铸造)。成功 201。
func (s *PushDevicesService) handleRegister(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var spec PushDeviceSpec
	if !decodeJSON(w, r, "push devices", &spec, MaxPushDeviceBodyBytes) {
		return
	}
	device, err := s.store.RegisterPushDevice(r.Context(), principal.UID, spec)
	if err != nil {
		writeError(w, "push devices", err)
		return
	}
	writeJSON(w, http.StatusCreated, device)
}

// handleDeregister 注销一块设备。未知 id/越权 = 404 NOT_FOUND 透传
// (域裁决,transport 零复制)。
func (s *PushDevicesService) handleDeregister(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	if err := s.store.DeregisterPushDevice(r.Context(), principal.UID, r.PathValue("id")); err != nil {
		writeError(w, "push devices", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
