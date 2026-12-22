package api

// events.go — SSE 事件端点(naslo-53j.3 B 流,architecture.md §9):
// GET /api/v1/events 把进程内状态变化提示推给已建立会话的客户端。
//
// 依赖方向(与 setup.go/files.go 同模式):api 是公共设施,只面向
// internal/events 总线与 SessionResolver 消费者小接口;发布方(harness/
// 生产装配)在总线之上闭合 topic 与 payload,本文件钉死 wire 词汇。
//
// 语义边界(internal/events/doc.go):不承诺事件回放——断流/慢客户端/
// 进程重启后客户端重新读取有权限的状态;Hub 已处理 Last-Event-ID 续传、
// RESYNC、心跳注释帧与每帧写超时,本文件只做两件事:会话门(files.go
// guard 同型)与订阅装配(流只投递 files、sharing、photos 与 notify
// 四个产品通道)。
//
// 逐主体可见性(naslo-x61j,§5.1/§6.1):files.changed 载荷携带 Storage
// 根 id——是对该 Storage 无授权者不可见的路径事实。每条订阅按主体标
// (PrincipalOf 的解析)过注入的 StorageCoverage 门(装配接线域
// EffectiveStorageRW):不可见的 files.changed 帧在投递前丢弃,Last-
// Event-ID 续传重放同门;门判不了(求值失败)按 fail-closed 处理——
// 订阅前腿拒流、发布前腿终止该主体订阅(resync),绝不 fail-open。
// 其余通道载荷无逐主体事实,不过门。
//
// 门的求值位置(naslo-gu7l 结构修复):求值(DB 读)一律在总线互斥量
// 之外,拆三条腿——
//   - 订阅前准备(hub.EventFilterPrepare,ServeHTTP 进 Subscribe 前,
//     零总线锁):该主体覆盖集一次求值入快照;失败 typed 拒绝整条流;
//   - 发布前刷新(bus.SetAdmissionPrep,Publish 进互斥量前):对每个
//     在订主体(按主体去重,同主体多订阅共享一次求值)重读覆盖集并
//     更新快照——每条 files.changed 的判定证据都在本条发布之前重读,
//     授权撤销在下一帧生效(逐发布核对,无跨帧缓存复用);求值失败
//     报告 Poison 终止该主体订阅并使快照失效;
//   - 锁内判定(hub.EventFilter,活投递与重放同路):快照查表 + 载荷
//     解码,微秒级,无 I/O(bus.Filter 契约:互斥量内必须廉价)。
// 快照只在「下一次 files.changed 发布前的重读」意义上复用;慢求值/
// 读池占满只拖住自己的发布腿,不再停顿全局发布与操作派发(claimLoop
// 派发前同步 publish TopicOperation,总线停顿即派发停顿)。
//
// 变更提示词汇:
//   - 事件名 files.changed,data 为预编码 JSON
//     {"rootId":"<根 id>","path":"<变化目录的 view-root 相对路径>"}。path 与
//     files 读面同一词汇(根相对、不带前导斜杠),根目录本身约定为 ""——
//     客户端把它直接回填 POST /api/v1/files/list 的 path 字段重新列举。
//   - 事件名 sharing.folder.created / sharing.folder.updated /
//     sharing.folder.deleted / sharing.folder.hidden_changed(naslo-rc2 ②,
//     词汇与发布点在 internal/domain/sharing/events.go),data 为预编码
//     JSON {"folderUid":"<uid>"}——最小刷新提示,客户端重读共享目录列表
//     (GET /api/v1/sharing/folders 的会话授权视图),绝不把载荷当数据合并。
//   - 事件名 photos.changed,data 为预编码空对象 {}——最小失效提示,
//     客户端重读 Photos 当前视图,绝不把载荷当媒体事实。
//   - 事件名 notify.changed(naslo-r7kf,发布词汇与发布点在
//     internal/domain/notify/events.go),data 为预编码空对象 {}——站内
//     通知记录的可观察变化提示(新记录落库/合并计数递增/恢复作废)。
//     §11.3 出站面敏感清单(凭据材料、观察令牌、文件路径与文件名)在此
//     执法:通知标题/正文恰是路径与文件名的高发地,载荷键闭集钉死为空集,
//     客户端重读站内读面 GET /api/v1/notifications 取事实,绝不把载荷当
//     记录合并。站内记录是事实源,断线重连后以重读记录为准(不丢不重由
//     站内事实源保证);SSE 只服务前台提示,不代替后台系统 Push(§11.3
//     明文,渠道投递链路零改动)。

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/jsonx"
)

// TopicFiles 是 files 读/写面的事件通道。topic 由使用方以常量声明
// (events 包不设注册表,internal/events/doc.go 契约)。
const TopicFiles events.Topic = "files"

// TopicSharing 是共享目录变更的事件通道(naslo-rc2 ②)。发布点在
// internal/domain/sharing 的写路径(该包自带同字面量常量——events 契约:
// topic 是使用方常量、无注册表,两侧字面量各由己方测试钉住)。
const TopicSharing events.Topic = "sharing"

// TopicPhotos 是 Photos 读/写面的刷新提示通道。
const TopicPhotos events.Topic = "photos"

// TopicNotify 是站内通知记录变更的事件通道(naslo-r7kf)。发布点在
// internal/domain/notify 的 Enqueue(记录事务提交后,该包自带同字面量
// 常量——events 契约:topic 是使用方常量、无注册表,两侧字面量各由己方
// 测试钉住)。
const TopicNotify events.Topic = "notify"

// filesChangedEventName 是 SSE event 名(Event.Name 契约:发布方用常量,
// 不含换行)。
const filesChangedEventName = "files.changed"

const photosChangedEventName = "photos.changed"

// FileChangedEvent 是 files.changed 的载荷形状(与 EncodeFileChanged/
// busChangePublisher 的 wire 输出一字不差)。
type FileChangedEvent struct {
	// RootID 是发生变化的文件根 id(api.FileRoot.ID)。
	RootID string `json:"rootId"`
	// Path 是发生变化目录的 view-root 相对路径;根目录本身为 ""。
	Path string `json:"path"`
}

// encodeFileChanged 预编码一条 files.changed 载荷(Event.Data 契约:发布
// 方预编码、发布后不得改写;CanonicalJSON 恒单行)。
func encodeFileChanged(rootID, dirRel string) []byte {
	b, err := jsonx.CanonicalJSON(FileChangedEvent{RootID: rootID, Path: dirRel})
	if err != nil {
		// 载荷只有两个 string 字段,编码不可能失败;落到这里是不变量
		// 破坏——发空对象保持 SSE 帧形状,绝不 panic 进请求路径(事件是
		// 刷新提示,不是事实通道)。
		return []byte("{}")
	}
	return b
}

// encodePhotosChanged 是最小失效提示:载荷不包含资产事实,客户端必须重读。
func encodePhotosChanged() []byte {
	b, err := jsonx.CanonicalJSON(struct{}{})
	if err != nil {
		// 空对象编码不可能失败;保持 SSE data 为合法 JSON,不让刷新提示
		// 破坏已经完成的写请求。
		return []byte("{}")
	}
	return b
}

// ChangePublisher 声明在 upload.go(传输发布后的变更提示接缝,nil = 不
// 发布);本文件的 busChangePublisher 是它在事件总线之上的标准实现。

// busChangePublisher 把变更提示发布到总线的 TopicFiles 通道。topic 与事件
// 名在此闭合;rootId 由调用方携带(发布结果中的真实 Storage 根 ID)。
// Publish 永不失败(events.Bus 契约:无订阅者/总线关闭时事件仍
// 记入窗口)——提示是尽力而为的刷新信号。
type busChangePublisher struct{ bus *events.Bus }

// NewBusPublisher 把事件总线包成传输面可用的 ChangePublisher。
func NewBusPublisher(bus *events.Bus) (ChangePublisher, error) {
	if bus == nil {
		return nil, errs.E(errs.CodeInternal, "api: change publisher requires a bus")
	}
	return busChangePublisher{bus: bus}, nil
}

// PublishFileChanged 实现 ChangePublisher:向 TopicFiles 发布一条
// files.changed。
func (p busChangePublisher) PublishFileChanged(rootID, dirRel string) {
	p.bus.Publish(TopicFiles, filesChangedEventName, encodeFileChanged(rootID, dirRel))
}

type busPhotosChangedPublisher struct{ bus *events.Bus }

// NewBusPhotosChangedPublisher 把事件总线包装成 Photos 面的刷新提示发布器。
func NewBusPhotosChangedPublisher(bus *events.Bus) (PhotosChangePublisher, error) {
	if bus == nil {
		return nil, errs.E(errs.CodeInternal, "api: photos change publisher requires a bus")
	}
	return busPhotosChangedPublisher{bus: bus}, nil
}

// PublishPhotosChanged 发布一条 photos.changed 提示。
func (p busPhotosChangedPublisher) PublishPhotosChanged() {
	p.bus.Publish(TopicPhotos, photosChangedEventName, encodePhotosChanged())
}

// StorageCoverage 求值一个主体的 files 可见覆盖集(naslo-x61j 的消费者侧
// 小接口,naslo-gu7l 起为覆盖集形状:重放/刷新都以一次全量求值服务任意
// rootId 的逐帧判定):api 是公共设施不 import 业务域(archtest 规则
// (e)),装配在 internal/domain/storage 的 EffectiveStorageRW 求值器之上
// 接线,语义单点在域。返回主体当前有效 RW 覆盖的根 id 集;err 非 nil =
// 证据通道失效,调用方按 fail-closed 处理(订阅前腿拒流、发布前腿终止
// 该主体订阅),绝不以「不可见」或旧快照静默顶替。
type StorageCoverage func(ctx context.Context, principal string) (map[string]struct{}, error)

// visibilityEvalTimeout 约束每一次覆盖集求值(naslo-gu7l:旧结构
// ctx=context.Background() 无界,读池占满时求值可以永久挂起)。求值现
// 已移出总线互斥量,超时只终结自己的腿(订阅前拒流/发布前终止对应主体
// 订阅),不再放大为全局停顿。
const visibilityEvalTimeout = 5 * time.Second

// visibilityGateResyncReason 是求值失败终止订阅的 resync 原因(SSE
// resync 帧 reason 字段;客户端重读授权状态后重连)。
const visibilityGateResyncReason = "visibility gate unavailable"

// EventsDeps carries the injected surfaces; assembly supplies every one of
// them in production.
type EventsDeps struct {
	// Bus 是事件源(必需,events.NewBus 产出)。
	Bus *events.Bus
	// Sessions 复用 setup.go 的会话模式(同包 SessionResolver)。
	Sessions SessionResolver
	// TokenHash 把原始会话 cookie 值哈希为持久化形态(auth.TokenHashHex,
	// 组合根注入——api 是公共设施不 import 域,archtest 规则 (e))。每条
	// SSE 订阅以此打标;持久撤销(OnRevoke → CloseSession)凭同一哈希
	// 拆流。必需:缺席是装配错误(fail-closed;不打标的面撤销拆不了流,
	// 违反 architecture.md §7 会话失效关闭对应活动流)。
	TokenHash func(raw string) string
	// SessionProbe 复验一条活动 SSE 流所骑会话的存续(naslo-g9yb;
	// architecture.md §7「NAS 会话失效、退出或用户禁用时关闭对应活动流」
	// 的到期半边):显式撤销走 OnRevoke→CloseSession 的推式腿,会话自
	// 然过期在域内是惰性的(只在下一次 HTTP 请求 Resolve 时标 EXPIRED),
	// 静默长流永远等不来那次判定——Hub 在订阅起点与每个心跳节拍上经本
	// 缝复验订阅打标的会话 token 哈希(与 TokenHash 同词)。装配接只读
	// 权威面(哈希行读,不滑 idle 窗、不标终态——复验不是续命);已验
	// 证的会话消亡 → 非 nil error(流写 RESYNC 归还客户端重读状态),
	// 基础设施读失败按 sweepExpiredStreams 同裁决由装配记日志留流下一拍
	// 重验。必需:缺席是装配错误(fail-closed;过期会话的活动流拆不
	// 掉,违反 §7)。TokenHash 同裁决。
	SessionProbe func(sessionID string) error
	// StorageCoverage 求值主体的 files 可见覆盖集(naslo-x61j;必需,构造
	// 期 nil 拒绝——可见性门 fail-open 会把未授权空间的路径事实推给每个
	// 会话)。装配接线域 EffectiveStorageRW:可见 ⟺ rootId ∈ 主体有效
	// RW 覆盖集。求值位置在锁外(见文件头):订阅前准备、每条
	// files.changed 发布前逐主体重读——授权撤销在下一帧生效,无跨帧
	// 缓存复用;锁内判定只查快照。
	StorageCoverage StorageCoverage
	// Now 是会话鉴权的时钟(nil → time.Now)。
	Now func() time.Time
}

// visSnapshot 是一个主体的覆盖集快照(排序键 = 读事务起点:并发求值下
// 只保留读起点最新的快照,旧读晚到不回卷——撤销后的状态不会被撤销前
// 的慢读翻回来)。
type visSnapshot struct {
	covered map[string]struct{}
	readAt  time.Time
}

// EventsService serves GET /api/v1/events.
type EventsService struct {
	bus      *events.Bus
	sessions SessionResolver
	now      func() time.Time
	hub      *events.Hub
	coverage StorageCoverage

	// visMu 守护 visSnap(主体 → 最新覆盖集快照)。所有读写都是短临界
	// 区;锁内判定腿(hub.EventFilter)在此只做查表——绝不求值。
	visMu   sync.Mutex
	visSnap map[string]visSnapshot
}

// NewEventsService wires the SSE exit. Bus and Sessions are required
// (fail-closed at construction, setup.go convention).
func NewEventsService(deps EventsDeps) (*EventsService, error) {
	if deps.Bus == nil {
		return nil, errs.E(errs.CodeInternal, "api: events requires a bus")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: events requires a session resolver")
	}
	if deps.TokenHash == nil {
		return nil, errs.E(errs.CodeInternal, "api: events requires a session token-hash (fail-closed; untagged streams could not be closed on revocation)")
	}
	if deps.SessionProbe == nil {
		// 会话存续复验缝必填(naslo-g9yb:到期半边缺缝 = 过期会话的活
		// 动流永生,撤销观察者只覆盖显式撤销的推式腿)。
		return nil, errs.E(errs.CodeInternal, "api: events requires a session probe (fail-closed; streams of expired sessions could not be closed)")
	}
	if deps.StorageCoverage == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: events requires a storage coverage gate (fail-closed; files.changed carries Storage path facts)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	hub := events.NewHub(deps.Bus)
	s := &EventsService{
		bus:      deps.Bus,
		sessions: deps.Sessions,
		now:      now,
		hub:      hub,
		coverage: deps.StorageCoverage,
		visSnap:  map[string]visSnapshot{},
	}
	hub.SessionIDOf = func(r *http.Request) string {
		c, err := r.Cookie(SessionCookieName)
		if err != nil || c.Value == "" {
			return ""
		}
		return deps.TokenHash(c.Value)
	}
	// 主体打标(naslo-6xx.9):与 SessionIDOf 同型,cookie → 会话解析 →
	// 主体 UID。serveEvents 已先鉴权,这里是同一会话的第二取;任何失败
	// 防御性返回 "":未打标流不属于任何主体,主体维度拆不到它(仍受会话
	// 维度 CloseSession 保护),绝不因打标失败被误归入某个"全关闭"。
	// ClosePrincipalStreams 凭它闭环 README §4.3:149(用户禁用:立即
	// 拒绝全部新请求并关闭活动流)与 OnRevoke 空 tokenHash 契约
	// (sessions.go:695-698:空哈希 = 该主体全部会话消亡)。
	hub.PrincipalOf = func(r *http.Request) string {
		c, err := r.Cookie(SessionCookieName)
		if err != nil || c.Value == "" {
			return ""
		}
		p, err := deps.Sessions.ResolveSession(c.Value, now())
		if err != nil {
			return ""
		}
		return p.UID
	}
	// 逐订阅可见性门(naslo-x61j),按求值成本拆腿(naslo-gu7l):
	// 订阅前准备(锁外求值)→ 发布前刷新(锁外重读)→ 锁内廉价判定。
	hub.EventFilterPrepare = s.prepareVisibility
	hub.EventFilter = s.fileChangedVisible
	// 会话存续复验缝(naslo-g9yb):Hub 在订阅起点与心跳节拍上逐拍复验
	// 流所骑会话;到期/消亡 → 终止 RESYNC 拆流(显式撤销的推式腿仍在
	// 组合根的 OnRevoke 观察者)。
	hub.SessionProbe = deps.SessionProbe
	deps.Bus.SetAdmissionPrep(s.refreshVisibility)
	return s, nil
}

// evaluateCoverage 跑一次带超时上限的覆盖集求值(唯一的 DB 读入口,
// 只在锁外腿被调用)。返回读事务的起点时刻——快照的排序键:并发求值下
// 「读得晚」的快照永远不输给「读得早」的,慢腿晚到不回卷撤销。
func (s *EventsService) evaluateCoverage(principal string) (covered map[string]struct{}, readAt time.Time, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), visibilityEvalTimeout)
	defer cancel()
	readAt = time.Now()
	covered, err = s.coverage(ctx, principal)
	return covered, readAt, err
}

// storeSnapshot 记录主体的覆盖集快照,按读起点单调守恒:并发求值下只保留
// 读起点最新的快照(naslo-gu7l——慢腿的旧读晚到不得把快照翻回撤销前)。
func (s *EventsService) storeSnapshot(principal string, covered map[string]struct{}, readAt time.Time) {
	s.visMu.Lock()
	defer s.visMu.Unlock()
	if prev, ok := s.visSnap[principal]; ok && prev.readAt.After(readAt) {
		return
	}
	s.visSnap[principal] = visSnapshot{covered: covered, readAt: readAt}
}

// snapshotFor 取主体的当前快照(ok=false = 无证据:未准备或已失效)。
func (s *EventsService) snapshotFor(principal string) (map[string]struct{}, bool) {
	s.visMu.Lock()
	defer s.visMu.Unlock()
	snap, ok := s.visSnap[principal]
	return snap.covered, ok
}

// dropSnapshot 使主体的快照失效(求值失败的 fail-closed 腿:绝不以旧
// 证据继续投递)。
func (s *EventsService) dropSnapshot(principal string) {
	s.visMu.Lock()
	defer s.visMu.Unlock()
	delete(s.visSnap, principal)
}

// prepareVisibility 是可见性门的订阅前腿(naslo-gu7l):Hub 在进入
// Bus.Subscribe 之前调用(零总线锁),对该主体做一次覆盖集求值并入快照
// ——Last-Event-ID 重放的逐帧判定因此是快照查表,而不是「窗口大小 ×
// DB 读」在 Subscribe 的互斥量内串行。失败 = 证据通道失效:typed 拒绝
// 整条流(客户端重读状态/重试),绝不带半开的门进流。未打标主体没有
// files.changed 授权词形,无需证据。
func (s *EventsService) prepareVisibility(principalID string) error {
	if principalID == "" {
		return nil
	}
	covered, readAt, err := s.evaluateCoverage(principalID)
	if err != nil {
		// 内部错误原文与主体 UID 只进服务端日志,绝不出网(respond.go
		// 「Non-typed errors never leak」同款纪律;refreshVisibility 的
		// poison 原因恒为固定词 visibilityGateResyncReason)。
		log.Printf("api/events: storage visibility gate failed for principal %s: %v", principalID, err)
		return errs.E(errs.CodeInternal,
			"events: the storage visibility gate is unavailable; retry the stream")
	}
	s.storeSnapshot(principalID, covered, readAt)
	return nil
}

// refreshVisibility 是可见性门的发布前刷新腿(naslo-gu7l):总线在
// Publish 进入互斥量之前调用(非 files.changed 直通零成本),对每个在
// 订主体(总线侧按主体去重,同主体多订阅共享一次求值)重读覆盖集并更
// 新快照——每条 files.changed 的判定证据都在本条发布之前重读,授权撤
// 销在下一帧生效。求值失败 = 证据通道失效:报告 Poison 终止该主体的
// (对 files 通道有订阅的)订阅——终止 resync,客户端重读授权状态后
// 重连——并使快照失效,绝不以旧快照继续投递、绝不 fail-open。
func (s *EventsService) refreshVisibility(ev events.Event, principals []string) events.Admission {
	if ev.Topic != TopicFiles || ev.Name != filesChangedEventName {
		return events.Admission{}
	}
	var poison map[string]string
	for _, p := range principals {
		if p == "" {
			continue // 未打标主体无授权词形,锁内判定自然丢弃。
		}
		covered, readAt, err := s.evaluateCoverage(p)
		if err != nil {
			if poison == nil {
				poison = make(map[string]string, len(principals))
			}
			poison[p] = visibilityGateResyncReason
			s.dropSnapshot(p)
			continue
		}
		s.storeSnapshot(p, covered, readAt)
	}
	return events.Admission{Poison: poison}
}

// fileChangedVisible 是 hub.EventFilter 的锁内判定腿(naslo-gu7l 后只剩
// 廉价查表):只有 files.changed 携带 Storage 路径事实(rootId),只有它
// 们过门;sharing/photos/notify 载荷无逐主体事实,直通。失败语义
// (fail-closed 全向):
//   - 未打标主体 / 快照缺席(主体未准备或证据刚失效)没有授权词形,
//     不投递;
//   - rootId 为空的帧没有授权词形,不投递;
//   - 载荷不可解码 = 发布方破坏载荷契约——panic,由总线的 safeFilter
//     收敛为本订阅的 filter_panic 终止 resync:客户端重读授权状态后
//     重连,绝不静默吞帧(偏置流是谎言),绝不投递。
//
// 本方法不做任何 I/O(求值在 prepareVisibility/refreshVisibility 的锁外
// 腿;bus.Filter 契约:互斥量内必须廉价)。
func (s *EventsService) fileChangedVisible(principalID string, ev events.Event) bool {
	if ev.Topic != TopicFiles || ev.Name != filesChangedEventName {
		return true
	}
	if principalID == "" {
		return false
	}
	var payload FileChangedEvent
	if err := json.Unmarshal(ev.Data, &payload); err != nil {
		panic(fmt.Sprintf("events: files.changed payload is not decodable: %v", err))
	}
	if payload.RootID == "" {
		return false
	}
	covered, ok := s.snapshotFor(principalID)
	if !ok {
		return false
	}
	_, ok = covered[payload.RootID]
	return ok
}

// CloseSession ends every live stream whose subscription carries the given
// session token hash (the persisted form; composition roots wire
// SessionStore.OnRevoke here). Reports how many streams were closed; a
// revocation never blocks on I/O (events.Bus.CloseSession 契约)。
func (s *EventsService) CloseSession(tokenHash string) int {
	return s.hub.CloseSession(tokenHash)
}

// ClosePrincipalStreams 关闭 principalUID 名下的全部活动流并返回关闭数
// (README §4.3:149「用户禁用:立即……关闭活动流」;§11.2:308「已有流按
// 设计关闭」)。组合根把它接到 SessionStore.OnRevoke 的空 tokenHash 分支
// (sessions.go:695-698 契约:空哈希 = 该主体全部会话消亡,与之相对,
// 单会话撤销走 CloseSession 的哈希分支)。principalUID 为空恒返回 0、
// 永不通配;撤销永不阻塞在 I/O 上(events.Bus.ClosePrincipalStreams 契约)。
func (s *EventsService) ClosePrincipalStreams(principalUID string) int {
	return s.hub.ClosePrincipalStreams(principalUID)
}

// Handler builds the routing. GET only; Go's method+path pattern answers
// wrong-method requests with 405.
func (s *EventsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "events").withFallbackFace("setup")
	mux.Handle("GET /api/v1/events", g.session(s.serveEvents))
	return mux
}

// serveEvents authenticates the session cookie (files.go guard 同型:无
// cookie → 401 信封;会话无效 → resolver 的 typed 拒绝逐字),然后把连接
// 交给 Hub。Hub 承担订阅、hello 帧、Last-Event-ID 续传、RESYNC 与心跳;
// 这里唯一的加工是固定订阅词汇:端点只投递 files、sharing、photos 与
// notify 四个产品通道(naslo-rc2 ② 起 notify 见 naslo-r7kf),客户端不得
// 自选 topic——Hub 从 ?topics= 读取过滤集,进 Hub 前覆写查询串(保留
// last_event_id 等其余参数),events_test 钉死该行为。
func (s *EventsService) serveEvents(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	q := r.URL.Query()
	q.Set("topics", string(TopicFiles)+","+string(TopicSharing)+","+string(TopicPhotos)+","+string(TopicNotify))
	r.URL.RawQuery = q.Encode()
	s.hub.ServeHTTP(w, r)
}
