package api

// selftest.go — SMART 自检执行/查询 HTTP 面(naslo-uty.8,
// architecture.md §10「System 提供……SMART/自检」;02-requirements §12
// 「磁盘自检」「磁盘温度/故障告警」的执行半边)。
//
// 端点裁决(读域面后定;System 模块面在 /api/v1/system 树下首挂):
//
//	GET    /api/v1/system/selftest/devices    smartctl --scan 投影
//	POST   /api/v1/system/selftest/trigger    触发短/长自检(写,admin)
//	GET    /api/v1/system/selftest/log        读回设备自检日志(?device=)
//	GET    /api/v1/system/selftest/schedules  周期自检日程列表
//	POST   /api/v1/system/selftest/schedules  登记日程(写,admin)
//	DELETE /api/v1/system/selftest/schedules/{id}  注销日程(写,admin)
//
// 三态的 wire 词汇(errs 码,域面语义逐字透传):触发被接受 = 200;
// 确定性拒绝(CLI/open)= 502 HOST_COMMAND_FAILED;结果不明 =
// 503 OPERATION_UNCERTAIN;smartctl 缺席 = 422 UNSUPPORTED(§10 运行
// 能力探测决定可用性,客户端以此隐藏入口)。不设幂等账本:双触发的
// 设备层语义(拒绝/顶替)属 VM 真盘金样本事实,发明重放语义先于设备
// 语义是不诚实抽象;UNCERTAIN 纪律(绝不盲重试)+ log 读回即观察。
//
// 风扇等主动控制:零入口(§10 逐字「硬件主动控制仅在已验证支持时显示」;
// 当前无已验证风扇控制实现,本面不存在任何风扇词汇——不是隐藏,是
// 词汇面缺席)。自检触发不属 §11.2 Web-only 危险操作家族(格式化/
// 销毁存储/高级 RAID/ACL/网络管理),Mobile 可用,不登记 webOnly。
//
// 授权裁决(naslo-ptcm A 提门;原裁决「读=会话即可」随宿主枚举分类
// 收回):全面(devices/log/schedules/trigger/schedules 变更)= 注入的
// Authorize 门,装配接 admin 角色——SMART 序列号/型号/自检日志是宿主
// 硬件枚举与硬件事实,与 naslo-59xg 家族(host-users/apps external 容器
// 枚举)同判,普通用户不得枚举宿主硬件;managercore 装配的
// managerSelftestAdmin 同一裁决(nil 是装配错误,不默认放行)。
//
// 日程持久化(域裁决,selftest.go 文件头):SELFTEST 任务直接落 v027
// maintenance_tasks 宿主(uty.9),本面零存储代码;到期派发经装配注册
// 的 SELFTEST pass handler(域 SelftestPassHandler),登记面与宿主
// 在同一装配闭合。
//
// 依赖方向(archtest 规则 (b)/(e),certs.go 同模式):api 是公共设施,
// 不 import internal/domain/system 或 platform/smart;域事实经
// SelftestSurface 消费者小接口进入,视图是本文件的投影类型。typed
// 拒绝逐字透传。面内纪律(identity-security.md §4):会话门复用
// SessionCookieName + SessionResolver;JSON 严格解码;错误一律 errs
// 信封;CSRF 由装配层既有 CSRFMiddleware 包裹本 mux(POST/DELETE 是
// unsafe 方法)。读写管道是本面私有副本(bundle.go 同款姿势:不与并行
// 改动中的既有文件共享非导出符号)。

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode"

	"naslo/internal/errs"
)

// MaxSelftestBodyBytes 是本面请求体预算(trigger 一个 kind + device,
// schedule 两个词;64 KiB 通用档之下再收紧,413 报告有效值)。
const MaxSelftestBodyBytes = 8 << 10

// SelftestDeviceView 是 smartctl --scan 一行的传输投影。
type SelftestDeviceView struct {
	Device      string `json:"device"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

// SelftestLogView 是一次自检日志读回的传输投影。Output 是 smartctl
// 原文(结构化解析归 VM 真盘金样本,域面裁决;v1 呈现文本)。
type SelftestLogView struct {
	Device     string `json:"device"`
	Output     string `json:"output"`
	ExitCode   int    `json:"exitCode"`
	ObservedAt string `json:"observedAt"`
}

// SelftestRunView 是一次成功触发的传输投影(触发被设备接受,exit 0)。
// Readback 是写后必观察的重读;nil = 重读不可用(触发事实不受影响,
// 域面裁决)。FAILED/UNCERTAIN 不走本视图——typed 错误信封即状态。
type SelftestRunView struct {
	Device     string           `json:"device"`
	Kind       string           `json:"kind"`
	ExitCode   int              `json:"exitCode"`
	Output     string           `json:"output,omitempty"`
	Readback   *SelftestLogView `json:"readback,omitempty"`
	ObservedAt string           `json:"observedAt"`
}

// SelftestScheduleView 是一条已登记周期自检日程(maintenance_tasks 行
// 的 SELFTEST 投影)。DailyAtUTC 恒非空(本面拒绝手动任务——永不自排
// 的自检日程是死登记)。LastSlot 是最近消费的调度窗口(” = 从未)。
type SelftestScheduleView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	DailyAtUTC string `json:"dailyAtUtc"`
	LastSlot   string `json:"lastScheduledSlot"`
}

// SelftestSurface 是本面的消费者小接口(装配在域面 + maintenance
// 登记宿主之上适配;typed 拒绝逐字透传)。
type SelftestSurface interface {
	Devices(ctx context.Context) ([]SelftestDeviceView, error)
	Trigger(ctx context.Context, device, kind string) (SelftestRunView, error)
	Results(ctx context.Context, device string) (SelftestLogView, error)
	ListSchedules(ctx context.Context) ([]SelftestScheduleView, error)
	AddSchedule(ctx context.Context, name, dailyAtUTC string) (SelftestScheduleView, error)
	DeleteSchedule(ctx context.Context, id string) error
}

// SelftestAuthorizer 是写腿授权门(硬件触发与日程变更):装配接 RBAC
// 事实(admin 角色),返回 typed 拒绝逐字透传。nil 构造参数是装配错误
// ——没有授权门的自检写面不允许存在(fail-open 禁止)。
type SelftestAuthorizer func(ctx context.Context, principal SessionPrincipal) error

// SelftestDeps 是装配注入面。
type SelftestDeps struct {
	Surface   SelftestSurface
	Sessions  SessionResolver
	Authorize SelftestAuthorizer
	Now       func() time.Time // nil → time.Now
}

// SelftestService 服务 /api/v1/system/selftest。
type SelftestService struct {
	surface   SelftestSurface
	sessions  SessionResolver
	authorize SelftestAuthorizer
	now       func() time.Time
}

// NewSelftestService 接线自检面。Surface/Sessions/Authorize 全部必填
// (与 certs 同款 fail-closed 构造)。
func NewSelftestService(deps SelftestDeps) (*SelftestService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: selftest requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: selftest requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: selftest requires a write authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &SelftestService{
		surface:   deps.Surface,
		sessions:  deps.Sessions,
		authorize: deps.Authorize,
		now:       now,
	}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
// 全端点统一 admin 门(naslo-ptcm A:读面是宿主硬件枚举,naslo-59xg
// 家族同判)。
func (s *SelftestService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "selftest")
	mux.Handle("GET /api/v1/system/selftest/devices", g.admin(contextPrincipalAdmin(s.authorize), s.handleDevices))
	mux.Handle("POST /api/v1/system/selftest/trigger", g.admin(contextPrincipalAdmin(s.authorize), s.handleTrigger))
	mux.Handle("GET /api/v1/system/selftest/log", g.admin(contextPrincipalAdmin(s.authorize), s.handleLog))
	mux.Handle("GET /api/v1/system/selftest/schedules", g.admin(contextPrincipalAdmin(s.authorize), s.handleListSchedules))
	mux.Handle("POST /api/v1/system/selftest/schedules", g.admin(contextPrincipalAdmin(s.authorize), s.handleAddSchedule))
	mux.Handle("DELETE /api/v1/system/selftest/schedules/{id}", g.admin(contextPrincipalAdmin(s.authorize), s.handleDeleteSchedule))
	return mux
}

func (s *SelftestService) handleDevices(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	devices, err := s.surface.Devices(r.Context())
	if err != nil {
		writeError(w, "selftest", err)
		return
	}
	if devices == nil {
		devices = []SelftestDeviceView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

type selftestTriggerRequest struct {
	Device string `json:"device"`
	Kind   string `json:"kind"`
}

func (s *SelftestService) handleTrigger(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	var req selftestTriggerRequest
	if !decodeJSON(w, r, "selftest", &req, MaxSelftestBodyBytes) {
		return
	}
	// 设备形状在 schema 边界预检(非空/无控制字符/≤256);选项走私
	// ('-' 开头)与词汇校验(short|long)的单点在域命令构造前
	// (platform/smart 裁决),这里只挡明显畸形,不重复域词汇。
	if !selftestDeviceParamOK(req.Device) {
		writeError(w, "selftest", errs.E(errs.CodeSchemaInvalid,
			"selftest: device is required, at most 256 characters and must not contain control characters",
			"field", "device"))
		return
	}
	run, err := s.surface.Trigger(r.Context(), req.Device, req.Kind)
	if err != nil {
		writeError(w, "selftest", err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *SelftestService) handleLog(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	device := r.URL.Query().Get("device")
	if !selftestDeviceParamOK(device) {
		writeError(w, "selftest", errs.E(errs.CodeSchemaInvalid,
			"selftest: the device query parameter is required, at most 256 characters and must not contain control characters",
			"field", "device"))
		return
	}
	entry, err := s.surface.Results(r.Context(), device)
	if err != nil {
		writeError(w, "selftest", err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *SelftestService) handleListSchedules(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	schedules, err := s.surface.ListSchedules(r.Context())
	if err != nil {
		writeError(w, "selftest", err)
		return
	}
	if schedules == nil {
		schedules = []SelftestScheduleView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": schedules})
}

type selftestScheduleRequest struct {
	Name       string `json:"name"`
	DailyAtUTC string `json:"dailyAtUtc"`
}

func (s *SelftestService) handleAddSchedule(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	var req selftestScheduleRequest
	if !decodeJSON(w, r, "selftest", &req, MaxSelftestBodyBytes) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 128 || strings.ContainsFunc(name, unicode.IsControl) {
		writeError(w, "selftest", errs.E(errs.CodeSchemaInvalid,
			"selftest: schedule name is required and must be 1-128 printable characters",
			"field", "name"))
		return
	}
	// dailyAtUtc 必填:手动({})日程永不自排,登记它 = 死任务(域
	// 词汇允许 manual,是宿主通用词汇;本产品面只登记会跑的日程)。
	// "HH:MM" 词形的单点判定在域(ParseSchedule/Validate)。
	if strings.TrimSpace(req.DailyAtUTC) == "" {
		writeError(w, "selftest", errs.E(errs.CodeSchemaInvalid,
			"selftest: dailyAtUtc is required (\"HH:MM\" in UTC); a manual self-test schedule would never run",
			"field", "dailyAtUtc"))
		return
	}
	schedule, err := s.surface.AddSchedule(r.Context(), name, strings.TrimSpace(req.DailyAtUTC))
	if err != nil {
		writeError(w, "selftest", err)
		return
	}
	writeJSON(w, http.StatusOK, schedule)
}

func (s *SelftestService) handleDeleteSchedule(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, "selftest", errs.E(errs.CodeSchemaInvalid,
			"selftest: schedule id is required", "field", "id"))
		return
	}
	if err := s.surface.DeleteSchedule(r.Context(), id); err != nil {
		writeError(w, "selftest", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

// selftestDeviceParamOK 是设备参数的传输面形状:非空、≤256、无控制
// 字符(与域 validateDevice 同族预检;选项走私拒绝的单点仍在域)。
func selftestDeviceParamOK(device string) bool {
	if device == "" || len(device) > 256 {
		return false
	}
	return !strings.ContainsFunc(device, unicode.IsControl)
}
