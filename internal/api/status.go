package api

// status.go — 系统状态读面(naslo-0t4.2,architecture.md §11.2 移动端
// "状态首页"、§12 单一 API 面):GET /api/v1/status 把健康快照投给任何
// 已建立会话的客户端——Web、Mobile 和脚本同一契约,不存在"mobile 专属
// 状态端点";本文件补的是既有单一 API 对"状态查看"用例(本票验收)缺失
// 的产品对象读面。naslo-jaq 增补两轴:Disks(磁盘健康/温度观察,域
// DiskSource/平台 smart 的真机钉样词形)与 GET /api/v1/status/history
// (轻量短期资源历史,02-req §12——naslo-tcq6 起读域落库历史
// metric_samples,采样骑健康缓存节律,双轴有界保留,重启不丢)。
//
// 依赖方向(archtest 规则 (b)/(e),与 setup.go/files.go 同模式):api 是
// 公共设施,不 import internal/domain/system 或 observe;域经 StatusReader
// 消费者小接口进入,装配(cmd/nasd)在 observe.Cache[system.HealthSnapshot]
// 之上实现它,把域快照投影为这里的 DTO。typed 拒绝逐字透传,响应只走
// errs 信封。
//
// 三态纪律(工程纪律 4:三态结果):
//   - 新鲜观察(ok=true)→ 200 + 快照;
//   - 观察缺失/尚未完成/已过期(ok=false,observe.Snapshot.Known=false
//     的语义)→ typed 409 OBSERVATION_STALE——"未知观察"按 §12 单独
//     表达,绝不把零值快照化妆成健康(RETRY_READ:轮询重读是合法路径);
//   - 观察失败(err)→ 域的 typed 拒绝逐字上抛(不折叠成 INTERNAL,
//     不静默降级)。
//
// 域的缺席词汇原样投影:cpuPercent/mem 为 nil、temps 为空集、ups 为 nil
// 都是"这一轴本次不可观察"的合法形态(首样无 CPU 基线、宿主无热区、
// 未配置 UPS 观察源),绝不折叠成零值冒充读数;缺席原因走 notes(诊断
// 面,不参与任何判定)。
//
// 告警半边(票面"状态告警")不在本文件:站内通知的事实源在
// internal/domain/notify,当前域只有 Enqueue/Requeue/MarkRead/Get,没有
// 列表/查询面;API 列表面必须先有域查询(本票禁改域)——缺口如实记录在
// mobile.go 覆盖审计表,拆票补齐,不在传输层硬造。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver 既有模式;本面只读,无请求体;错误一律 errs 信封。
// 读写管道是本面私有副本(bundle.go 同款姿势:不与并行改动中的既有文件
// 共享非导出符号)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// StatusView 是一次健康快照的传输投影。字段全部是"陈述采到的事实":
// nil/空集 = 该轴本次不可观察(域的缺席词汇),不是健康也不是故障。
type StatusView struct {
	// CollectedAt 是实际采集时刻(新鲜度锚点,jsonx.FormatTime)。
	CollectedAt string `json:"collectedAt"`
	// CPUPercent 是相对上一采样的总体占用;nil = 本样不可观察(首样无
	// 基线,或采集源缺席)。
	CPUPercent *float64 `json:"cpuPercent,omitempty"`
	// Mem 是内存账;nil = 本样不可观察。
	Mem *MemView `json:"mem,omitempty"`
	// Temps 是热区读数;空集 = 宿主无传感器或读数全部缺席(合法缺席)。
	Temps []TempView `json:"temps"`
	// Disks 是磁盘健康/温度观察(naslo-jaq,§12 SMART/磁盘温度);空集
	// = 磁盘观察通道缺席(smartctl 缺席/观察尚未完成/宿主没盘)——缺席
	// 原因进 Notes。逐台字段缺席见 DiskView。
	Disks []DiskView `json:"disks"`
	// UPS 是 UPS 观察;nil = 宿主未配置 UPS 观察源(能力探测决定可用性)。
	UPS *UpsView `json:"ups,omitempty"`
	// Notes 记录缺席/局部失败原因(诊断面,不参与任何判定)。
	Notes []string `json:"notes,omitempty"`
}

// MemView 是内存账的传输投影(available 口径:used = total - available)。
type MemView struct {
	TotalBytes     uint64 `json:"totalBytes"`
	AvailableBytes uint64 `json:"availableBytes"`
	UsedBytes      uint64 `json:"usedBytes"`
}

// TempView 是一个热区读数的传输投影。
type TempView struct {
	// Name 是热区稳定身份(sysfs 目录名)。
	Name string `json:"name"`
	// Type 是热区类型描述,缺失为空串。
	Type string `json:"type,omitempty"`
	// Celsius 是摄氏读数(可为负:零下读数合法)。
	Celsius float64 `json:"celsius"`
}

// UpsView 是一次 UPS 观察的传输投影。任何观察失败都以 Condition=UNKNOWN
// + Reason 呈现(域的 typed Unknown),绝不零值猜健康。
type UpsView struct {
	// Condition 是原始 status 的分类(ONLINE/ON_BATTERY/LOW_BATTERY/
	// FORCED_SHUTDOWN/UNKNOWN 的域词汇逐字透传)。
	Condition string `json:"condition"`
	// OnBattery 是 OB token 的原始事实。
	OnBattery bool `json:"onBattery"`
	// UpsName 是读数来源的 UPS 名(unknown 时为空)。
	UpsName string `json:"upsName,omitempty"`
	// Reason 是 UNKNOWN 的原因(已知条件为空)。
	Reason string `json:"reason,omitempty"`
}

// DiskView 是一台盘的观察投影(naslo-jaq,域 DiskReading 逐字段;缺席
// 词汇:temperatureCelsius/healthPassed 为 nil = 该轴本次不可观察,
// 原因在 detail——0 是设备自报的读数不是缺席,缺席只能是字段不在)。
type DiskView struct {
	// Device 是设备路径(scan 枚举词,逐字透传)。
	Device string `json:"device"`
	// TemperatureCelsius 是设备自报的摄氏读数;nil = 本次不可观察。
	TemperatureCelsius *float64 `json:"temperatureCelsius,omitempty"`
	// HealthPassed 是 SMART 整体健康判定;nil = 本次不可观察。
	HealthPassed *bool `json:"healthPassed,omitempty"`
	// Detail 是不可观察的原因(诊断面;两轴齐全时为空)。
	Detail string `json:"detail,omitempty"`
}

// StatusReader 是状态读面的消费者小接口。装配在 observe.Cache
// (健康快照缓存)之上实现:
//   - view, true, nil:有新鲜观察;
//   - view 为零值, false, nil:当前没有新鲜观察(观察缺失/尚未完成/
//     已过期——Unknown,不是错误),api 层落 typed OBSERVATION_STALE;
//   - err:观察失败,typed 拒绝逐字透传。
//
// (view, ok, err) 三态一一对应三态纪律,装配不得把三态互相化妆。
type StatusReader interface {
	ReadStatus(ctx context.Context) (view StatusView, ok bool, err error)
}

// StatusHistoryReader 是轻量短期资源历史读面的消费者小接口(naslo-jaq,
// 02-req §12)。装配在域落库历史(system.ListHistory 读 metric_samples;
// naslo-tcq6 接线,有界读视界)之上适配:失败 typed 拒绝逐字透传;空表
// 是合法缺席(空集,不是错误)。
type StatusHistoryReader interface {
	ReadHistory(ctx context.Context) (StatusHistoryView, error)
}

// StatusHistoryView 是短期历史的传输投影(升序;落库持久,重启不丢;
// 视界有界,超视界的更早样本不投影)。
type StatusHistoryView struct {
	// Samples 是历史样本(最老→最新);空集 = 尚无历史。
	Samples []StatusSampleView `json:"samples"`
}

// StatusSampleView 是一条历史样本(与 StatusView 的单轴缺席词汇一致:
// nil = 该轴该样不可观察;TempMax 是当样热区读数的最大值,无热区缺席)。
type StatusSampleView struct {
	CollectedAt string   `json:"collectedAt"`
	CPUPercent  *float64 `json:"cpuPercent,omitempty"`
	Mem         *MemView `json:"mem,omitempty"`
	TempMax     *float64 `json:"tempMax,omitempty"`
}

// StatusDeps 是装配注入面。Reader/History/Sessions 必填(构造期
// fail-closed;历史环缺席的装配没有「无历史的 status 面」这种合法形
// 状——面在,历史轴缺席是读时的空集,不是装配缺角)。
type StatusDeps struct {
	Reader   StatusReader
	History  StatusHistoryReader
	Sessions SessionResolver
	Now      func() time.Time // nil → time.Now
	// Authorize 是可选的路由级管理门(nil = 仅会话门;principal 形,
	// 与 managerPrincipalAdmin 适配器同形)。Manager 装配注入之
	// (naslo-7z3y0:§1.1「Manager 每个 API 仍独立鉴权」的纵深腿)。
	Authorize func(SessionPrincipal) error
}

// StatusService serves GET /api/v1/status and GET /api/v1/status/history.
type StatusService struct {
	reader    StatusReader
	history   StatusHistoryReader
	sessions  SessionResolver
	now       func() time.Time
	authorize func(SessionPrincipal) error
}

// NewStatusService 接线状态读面。
func NewStatusService(deps StatusDeps) (*StatusService, error) {
	if deps.Reader == nil {
		return nil, errs.E(errs.CodeInternal, "api: status requires a reader")
	}
	if deps.History == nil {
		return nil, errs.E(errs.CodeInternal, "api: status requires a history reader")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: status requires a session resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &StatusService{reader: deps.Reader, history: deps.History, sessions: deps.Sessions, now: now, authorize: deps.Authorize}, nil
}

// Handler builds the routing. GET only; Go's method+path pattern answers
// wrong-method requests with 405.
func (s *StatusService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "status")
	statusGate, historyGate := g.session(s.serveStatus), g.session(s.serveHistory)
	if s.authorize != nil {
		gate := func(_ *http.Request, p SessionPrincipal) error { return s.authorize(p) }
		statusGate, historyGate = g.admin(gate, s.serveStatus), g.admin(gate, s.serveHistory)
	}
	mux.Handle("GET /api/v1/status", statusGate)
	mux.Handle("GET /api/v1/status/history", historyGate)
	return mux
}

// serveStatus answers the health snapshot. 无请求体:本面是纯读面,一切
// 参数缺省(轮询节奏归客户端,服务端新鲜度纪律归 observe.Cache)。
func (s *StatusService) serveStatus(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, ok, err := s.reader.ReadStatus(r.Context())
	if err != nil {
		writeError(w, "status", err)
		return
	}
	if !ok {
		writeError(w, "status", errs.E(errs.CodeObservationStale,
			"status: no fresh health observation is available yet; poll again shortly"))
		return
	}
	if view.Temps == nil {
		view.Temps = []TempView{}
	}
	if view.Disks == nil {
		view.Disks = []DiskView{}
	}
	writeJSON(w, http.StatusOK, view)
}

// serveHistory answers the short-term resource history. 空环是合法缺席
// (空集 200),不是 OBSERVATION_STALE——历史是攒出来的流水,「还没有」
// 就是它的诚实形态;typed 失败逐字上抛。
func (s *StatusService) serveHistory(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.history.ReadHistory(r.Context())
	if err != nil {
		writeError(w, "status", err)
		return
	}
	if view.Samples == nil {
		view.Samples = []StatusSampleView{}
	}
	writeJSON(w, http.StatusOK, view)
}
