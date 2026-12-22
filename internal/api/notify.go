package api

// notify.go — 站内通知列表 API(naslo-9ip,architecture.md §11.3:
// "站内持久记录是事实源,Push 是尽力送达提示")。事实源必须可读——
// 本文件是 mobile.go 覆盖审计表"站内通知/告警列表(事实源读面)"缺口
// 行的 API 半边(域半边在 internal/domain/notify 的查询面:List/
// CountUnread;MarkRead 已有)。单一 API,Web/Mobile 同一契约(§12),
// 没有"mobile 专属通知端点"。
//
// 端点:
//
//	GET  /api/v1/notifications?state=&severity=&limit=&cursor=
//	    列表,到达序新→旧;nextCursor 续页,complete 钉穷尽边界。
//	GET  /api/v1/notifications/unread-count
//	    未读计数(read_at 缺席的行数;徽标轮询的便宜读面)。
//	POST /api/v1/notifications/{uid}/read
//	    已读落账;幂等(已读重放 204,绝不覆盖首读时刻);204 无体。
//	POST /api/v1/notifications/{uid}/requeue   (admin,naslo-n6fcc)
//	    显式重投 FAILED/EXPIRED 记录(域 Requeue 挂传输面:EXPIRED 记录
//	    的唯一显式恢复路径,渠道误配期间的业务告警由此重开投递生命周
//	    期);404/409 LIFECYCLE_CONFLICT 逐字透传;204 无体。
//
// 分页裁决(keyset on seq,cursor = 十进制 seq 字符串;注释即裁决记录):
// files.list 的签名 cursor(NX-0388)解决的是"目录中途被替换"的代际
// 一致性问题;notifications 是 INSERT-only 表(域 store 无 DELETE,seq
// 是 AUTOINCREMENT 单调不复用,v013 DDL 注释逐字),不存在代际——一个
// 可伪造的 cursor 最多把读窗挪到别处,既不是授权边界也不是一致性边界。
// 为它引入签名 token 机器(FilesService 的 TokenKeyFile 装配)是无真实
// 需求的抽象(工程纪律 10)。用 seq 而非 created_at 做键:时间列虽定宽,
// 同刻多行(一次 fan-out 多规则)会让时间键集跳行;seq 唯一且与到达序
// 一致。词汇(state/severity)与页大小的校验单点在域查询面,本面只做
// 数值解析(非整数 422),不复制词汇知识。
//
// 呈现纪律(uty.6):lastError 逐字呈现——渠道错误文本原样透传到 wire,
// 不折叠、不改写(512 字节容量截断已由域完成,结果是原文字节前缀);
// occurrences 照实列出(合并窗吸收的次数是事实);readAt/sentAt/lastError
// 缺席 = 事实缺席(空串省略),绝不造零值冒充。
//
// 依赖方向(archtest 规则 (e),与 status.go/files.go 同模式):api 是
// 公共设施,不 import internal/domain/notify;域查询经 NotificationStore
// 消费者小接口进入,装配(cmd/nasd)在 notify.Service 之上实现它,把域
// Record 逐字段投影为这里的 DTO(时间为 jsonx.FormatTime 渲染,零值
// time → 空串)。typed 拒绝逐字透传,响应只走 errs 信封。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver 既有模式(status.go 同型);CSRF 由装配层
// CSRFMiddleware 包裹本 mux(POST read 是 unsafe 方法,门在 /api/v1 统
// 一挂一层,不在此重复);本面无请求体,错误一律 errs 信封。读写管道是
// 本面私有副本(bundle.go/status.go 同款姿势:不与并行改动中的既有文件
// 共享非导出符号)。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// NotificationListQuery 是列表查询参数的传输侧形状(域 ListQuery 的
// 镜像;词汇与页大小的校验单点在域)。
type NotificationListQuery struct {
	// State 过滤投递状态;"" = 全部。越界词汇由域 typed SCHEMA_INVALID。
	State string
	// Severity 过滤严重级别;"" = 全部。
	Severity string
	// AfterSeq 是 keyset 游标(只返回 seq < AfterSeq);0 = 从最新起。
	AfterSeq int64
	// Limit 是页大小;0 = 域缺省(100);越出 1..500 由域 typed 拒绝。
	Limit int
}

// NotificationRecord 是一条站内记录的传输投影(域 Record 的逐字段投
// 影)。Seq 用于续页锚推导,不进 wire(v013:对外寻址用 uid,seq 不外
// 泄)。时间为 jsonx.FormatTime 布局;ReadAt/SentAt/LastError 空串 =
// 事实缺席(未读/未发送/无错误),不是零值化妆。
type NotificationRecord struct {
	Seq         int64  `json:"-"`
	UID         string `json:"uid"`
	Kind        string `json:"kind"`
	IncidentKey string `json:"incidentKey,omitempty"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Severity    string `json:"severity"`
	SubjectRef  string `json:"subjectRef,omitempty"`
	Recipient   string `json:"recipient,omitempty"`
	Channel     string `json:"channel,omitempty"`
	State       string `json:"state"`
	Attempts    int    `json:"attempts"`
	Occurrences int    `json:"occurrences"`
	LastError   string `json:"lastError,omitempty"`
	ReadAt      string `json:"readAt,omitempty"`
	SentAt      string `json:"sentAt,omitempty"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// NotificationStore 是通知读面的消费者小接口。装配在
// internal/domain/notify 的查询面之上实现(List/CountUnread/MarkRead),
// 把域 Record 投影为本包 DTO;typed 拒绝逐字透传:
//   - ListNotifications:按到达序新→旧返回至多 limit 行;hasMore=true
//     表示还有更旧的行(续页锚 = 本页最后一行的 Seq);
//   - CountUnreadNotifications:read_at 缺席的行数;
//   - MarkNotificationRead:幂等;已读重放 no-op;未知 uid → typed
//     NOT_FOUND。
//
// 三个面都以 recipient(会话主体 UID)为个人范围(naslo-smuz,
// architecture.md §11.3 naslo-pkod 裁决:个人通知读取、已读按会话
// 主体范围处理)。recipient 由 handler 从会话 principal 注入,不是
// 查询参数——读面没有"全部主体"的合法入口。
type NotificationStore interface {
	ListNotifications(ctx context.Context, recipient string, q NotificationListQuery) (records []NotificationRecord, hasMore bool, err error)
	CountUnreadNotifications(ctx context.Context, recipient string) (int, error)
	MarkNotificationRead(ctx context.Context, uid, recipient string, at time.Time) error
}

// NotificationRequeueSurface 是显式重投动词的消费者小接口(naslo-n6fcc:
// 域 notify.Service.Requeue 收窄;typed 拒绝逐字透传——未知 uid
// NOT_FOUND,PENDING/SENDING/SENT 恒 LIFECYCLE_CONFLICT 409,FAILED/
// EXPIRED 重投并重开投递生命周期)。actor/reason 语义单点在域:actor
// 落 notify.requeue 审计行的 actor_id,reason 进审计 details。
type NotificationRequeueSurface interface {
	RequeueNotification(ctx context.Context, uid, actorUID, reason string) error
}

// NotificationDeps 是装配注入面。Store、Sessions、Requeue 与 Authorize
// 必填(构造期 fail-closed:没有会话门的通知面不允许存在;重投动词是
// EXPIRED 记录唯一显式恢复路径——naslo-n6fcc,缺席的重投面=缺席的恢复
// 路径,不存在合理缺席;admin 门缺席的管理路由不允许组装)。
type NotificationDeps struct {
	Store    NotificationStore
	Sessions SessionResolver
	Requeue  NotificationRequeueSurface
	// Authorize 是重投动词的管理角色门(逐次读 principal_roles,不缓存;
	// rules 面的 admin 门同款注入形状)。
	Authorize func(ctx context.Context, uid string) error
	Now       func() time.Time // nil → time.Now
}

// NotificationService 服务 /api/v1/notifications。
type NotificationService struct {
	store     NotificationStore
	sessions  SessionResolver
	requeue   NotificationRequeueSurface
	authorize func(ctx context.Context, uid string) error
	now       func() time.Time
}

// NewNotificationService 接线通知面。
func NewNotificationService(deps NotificationDeps) (*NotificationService, error) {
	if deps.Store == nil {
		return nil, errs.E(errs.CodeInternal, "api: notifications requires a store")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: notifications requires a session resolver")
	}
	if deps.Requeue == nil {
		return nil, errs.E(errs.CodeInternal, "api: notifications requires a requeue surface")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: notifications requires an authorization gate")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &NotificationService{
		store:     deps.Store,
		sessions:  deps.Sessions,
		requeue:   deps.Requeue,
		authorize: deps.Authorize,
		now:       now,
	}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405;
// /unread-count 是精确路径,优先于任何未来的通配段。
func (s *NotificationService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "notifications")
	mux.Handle("GET /api/v1/notifications", g.session(s.handleList))
	mux.Handle("GET /api/v1/notifications/unread-count", g.session(s.handleUnreadCount))
	mux.Handle("POST /api/v1/notifications/{uid}/read", g.session(s.handleMarkRead))
	mux.Handle("POST /api/v1/notifications/{uid}/requeue", g.admin(contextAdmin(s.authorize), s.handleRequeue))
	return mux
}

type notificationsListResponse struct {
	Notifications []NotificationRecord `json:"notifications"`
	NextCursor    string               `json:"nextCursor,omitempty"`
	Complete      bool                 `json:"complete"`
}

// handleList 回列表页。查询参数:state、severity(逐字透传给域校验)、
// limit(整数)、cursor(十进制 seq)。个人面:recipient 取会话主体
// (naslo-smuz),列表只见本人记录。
func (s *NotificationService) handleList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	params := r.URL.Query()
	q := NotificationListQuery{
		State:    params.Get("state"),
		Severity: params.Get("severity"),
	}
	if raw := params.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, "notifications", errs.E(errs.CodeSchemaInvalid,
				"notifications: limit must be an integer", "field", "limit"))
			return
		}
		q.Limit = n
	}
	if raw := params.Get("cursor"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			writeError(w, "notifications", errs.E(errs.CodeSchemaInvalid,
				"notifications: cursor must be a notification sequence number", "field", "cursor"))
			return
		}
		q.AfterSeq = n
	}
	records, hasMore, err := s.store.ListNotifications(r.Context(), principal.UID, q)
	if err != nil {
		writeError(w, "notifications", err)
		return
	}
	if records == nil {
		records = []NotificationRecord{}
	}
	out := notificationsListResponse{
		Notifications: records,
		Complete:      !hasMore,
	}
	// 续页锚 = 本页最后一行的 seq(十进制);穷尽页不带游标(complete
	// 钉边界,files.list 同纪律:Complete 页带 cursor 是契约 bug)。
	if hasMore && len(records) > 0 {
		out.NextCursor = strconv.FormatInt(records[len(records)-1].Seq, 10)
	}
	writeJSON(w, http.StatusOK, out)
}

type notificationsUnreadResponse struct {
	Unread int `json:"unread"`
}

func (s *NotificationService) handleUnreadCount(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	n, err := s.store.CountUnreadNotifications(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "notifications", err)
		return
	}
	writeJSON(w, http.StatusOK, notificationsUnreadResponse{Unread: n})
}

// handleMarkRead 落已读时刻。幂等:已读重放同答 204(域 MarkRead 的
// no-op 语义逐字透传);未知 uid 或他人记录 404 NOT_FOUND(同形答案,
// 不泄露存在性)。个人面:recipient 取会话主体(naslo-smuz)。无请求
// 体:动作在路径里,不需要载荷。CSRF 由装配层 CSRFMiddleware 把守
// (unsafe 方法)。
func (s *NotificationService) handleMarkRead(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid := r.PathValue("uid")
	if err := s.store.MarkNotificationRead(r.Context(), uid, principal.UID, s.now()); err != nil {
		writeError(w, "notifications", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRequeue 服务 POST /api/v1/notifications/{uid}/requeue(naslo-
// n6fcc):显式重投的管理动词——域 Requeue 是 FAILED/EXPIRED 记录唯一
// 显式恢复路径,渠道误配期间 EXPIRED 的业务告警(上游不会重发的事实)
// 经它回到投递生命周期。路由级 admin 门(会话门+注入的 Authorize 逐次
// 读角色),typed 拒绝逐字透传:未知 uid 404,非 FAILED/EXPIRED 态 409
// LIFECYCLE_CONFLICT(PENDING/SENDING 是活工作,SENT 是终态——已送达
// 永不复活)。请求体可选 {"reason":"…"}(≤256 单行,域校验;审计
// details.reason);actor=会话主体 UID,由域落 notify.requeue 审计行
// (审计失败 → 重投随事务回滚,同事务形状)。204 无体:状态事实经列表
// 读面读回,本面不复制投影。
func (s *NotificationService) handleRequeue(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid := r.PathValue("uid")
	if uid == "" {
		writeError(w, "notifications", errs.E(errs.CodeSchemaInvalid,
			"notifications: uid is required"))
		return
	}
	var in struct {
		Reason string `json:"reason,omitempty"`
	}
	// 可选体(sharing_ftpsftp 同款形状):无体 = 无 reason。
	if r.ContentLength > 0 {
		if !decodeJSON(w, r, "notifications", &in, MaxNotificationRequeueBodyBytes) {
			return
		}
	}
	if err := s.requeue.RequeueNotification(r.Context(), uid, principal.UID, in.Reason); err != nil {
		writeError(w, "notifications", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MaxNotificationRequeueBodyBytes 是重投请求体预算(reason ≤256 字节,
// 通用 64 KiB 档兜形状攻击)。
const MaxNotificationRequeueBodyBytes = 64 << 10
