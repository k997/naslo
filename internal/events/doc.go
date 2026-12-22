// Package events 是进程内事件分发与 SSE 出口：提交后的状态变化提示，
// 用于刷新客户端；不承诺事件回放，断流/慢客户端/进程重启后客户端重新
// 读取有权限的状态（architecture.md §9）。不建持久事件表——唯一的"历史"
// 是进程内有界事件窗口，滚过即失，Last-Event-ID 过旧时明确通知 RESYNC，
// 绝不发残缺数据。
//
// # 形状
//
//   - Bus：发布/订阅核心。Publish 在锁内分配单调递增 Seq、落入有界窗口、
//     同步扇出到每个订阅者的有界队列；Subscribe 可带 topic 集合、过滤
//     函数、续传游标（ResumeAfter）、会话标识（CloseSession 的挂点，
//     session 管理在 M1）与主体标识（ClosePrincipalStreams 的挂点：
//     凭据变更/禁用传播时主体全部会话消亡，其活动流一并关闭，
//     README §4.3:149；空主体恒 0 不通配）。需要 I/O 的准入证据在
//     AdmissionPrep 钩子里于互斥量之外求值（naslo-gu7l），锁内只剩
//     廉价判定。
//   - Subscription：订阅句柄。Deliveries() 按 Seq 严格有序投递，终态以
//     一条 DeliveryResync 消息 + 通道关闭表达；Close() 幂等。
//   - Hub：text/event-stream 出口（http.Handler）。Last-Event-ID 续传、
//     每帧写超时、心跳注释帧、单连接 panic containment、CloseSession、
//     ClosePrincipalStreams、会话存续复验腿（Hub.SessionProbe，naslo-g9yb：
//     惰性到期的会话不再由下一次 HTTP 请求兜底，静默长流随会话到期拆
//     除——探针只读，由装配注入权威判定）。逐订阅可见性门
//     （Hub.EventFilter，naslo-x61j）：
//     装配按订阅的主体标注入判定，活投递与续传重放同门——载荷里的路径
//     事实只到达有权看见它的主体；门判不了 = 该订阅终止 resync，绝不
//     fail-open、绝不静默吞帧（判定语义单点在装配，本包不认识业务域）。
//     门的证据求值拆在锁外腿（naslo-gu7l）：订阅前 EventFilterPrepare、
//     发布前 Bus.SetAdmissionPrep；EventFilter 本体必须是无 I/O 的
//     廉价查表。
//
// # 并发模型（取舍见任务报告）
//
// 单 mutex 保护 Seq 分配 + 窗口 + 订阅登记，临界区内只做非阻塞操作；
// 投递是每订阅者一条有界 buffered channel，Publish 持锁做非阻塞发送——
// 慢消费者绝不阻塞发布者（队列满即断流 RESYNC），同订阅者的投递顺序
// 严格等于全局 Seq 顺序。没有常驻 goroutine，没有 goroutine 生命周期
// 管理。锁外永不调用用户代码以外的阻塞原语；准入证据（AdmissionPrep/
// EventFilterPrepare）在互斥量之外求值，慢求值只拖住自己的发布/订阅腿；
// CloseSession 关流不阻塞、不持任何库锁（concurrency.md §5/§9 同族纪律）。
//
// # 诚实语义
//
//   - 恰一次有序：每订阅者按 Seq 严格递增、不重不漏（含并发发布压力下）。
//   - 慢客户端：有界队列满 → 该订阅者收到 buffer_overflow RESYNC 并断开；
//     发布者与其他订阅者不受影响，窗口照常滚动。
//   - 窗口滚过：ResumeAfter 低于窗口下沿（或高于当前 head——典型的进程
//     重启痕迹）→ typed 拒绝（OBSERVATION_STALE），流内溢出则发 RESYNC
//     帧；客户端重读状态后重订阅。绝不静默跳号。
//   - panic containment：订阅过滤器 panic 只毒死该订阅者（RESYNC
//     filter_panic）；SSE 单连接 panic 只断该连接。发布者与进程不受影响。
//
// # 契约
//
//   - Event.Data 由发布者预编码（encoding/json 输出恒为单行；含换行的
//     数据按 SSE 规则拆成多行 data: 原样重组），发布后不得再改写（窗口
//     与各订阅者共享同一底层数组，不做防御拷贝）。
//   - Event.Name 是 SSE event 名，发布方用常量，不得含换行。
//   - Topic 由使用方以常量声明（如 operation/notify 各自定义），本包不
//     设注册表——事件是字节形态的提示，类型边界在领域服务，不在总线。
//
// 只依赖 stdlib 与 internal/errs（公共设施不得依赖业务领域，
// internal/archtest 把关）。
package events
