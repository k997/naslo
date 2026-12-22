// Package notify 落实架构裁决 §11.3 的通知薄功能:"Core 保存通知内容、
// 严重级别、对象引用、时间和已读状态,基础出口为站内通知与薄发送渠道;
// 相同故障合并并控制发送频率,发送失败有界重试,不影响主要业务"
// (docs/architecture.md §11.3)。
//
// # 站内记录是事实源,Push 是尽力送达提示
//
// notifications 表(v013)一行 = 一条发给一个渠道接收方的通知投递记录。
// 业务发布事实时经订阅规则 fan-out 成站内记录;渠道发送只是把已持久
// 的记录"尽力送达"——渠道不可用不影响发布事务,记录与已读状态由本包
// 持久化,不依赖易失事件才生成(§9)。
//
// # 状态机(at-least-once)
//
//	PENDING ──claim CAS(state='PENDING' AND next_attempt_at<=now)──▶ SENDING(租约)
//	SENDING ──发送成功+落账 CAS(state='SENDING')──▶ SENT(终态,不可复活)
//	SENDING ──发送失败──▶ FAILED(attempts+1,next_attempt_at=now+backoff(attempts),退避封顶 1h)
//	SENDING ──确定性渠道拒绝──▶ EXPIRED(终态,不进入退避重试)
//	FAILED ──退避到期(Worker 重武装)──▶ PENDING
//	SENDING ──租约到期(Worker 回收)──▶ PENDING(outcome unknown,同幂等键重发)
//	FAILED/EXPIRED ──显式重投 Requeue(同事务落 notify.requeue 审计)──▶ PENDING
//	PENDING ──恢复通知作废未决告警──▶ EXPIRED(superseded by recovery)
//	PENDING/FAILED ──投递生命周期(24h)耗尽──▶ EXPIRED(自动通道永不再发;显式重投是唯一出路)
//
// at-least-once 是诚实的,不是装饰:发送发生在任何数据库事务之外。渠道
// 收下消息与落账成功之间崩溃 → 租约到期回收同一行(attempts 保留),
// 以同一幂等键重发;消费端以幂等键去重。超时不被解读为"对端没收到":
// 回收记录 outcomeUnknown(结果不明),不伪造送达。SENT 是终态——已送达
// 的消息永不复活、不重复投递(重试预算有限,发送失败有界重试:24h
// 生命周期后转 EXPIRED,只能显式重投)。
//
// # 合并窗与恢复优先(纯函数钉死)
//
// 同一 incident_key 的告警,距上一条 ALERT 记录 last_alert_at 不足 5 分钟
// 的后续 occurrence 折进同一条记录(occurrences 计数递增,不重发);
// 达到 5 分钟则作为新告警插入——"合并后窗口从新告警重新计时"由纯函数
// ShouldAlert 定义,持久层只执行它的判定。恢复通知(kind=RECOVERY)
// 不参与合并、不受退避限制:到达即作废同 incident_key 下尚未发送
// (PENDING)的告警(EXPIRED,原因记 last_error;已 SENDING 在途的无法
// 召回——at-least-once 不假装能撤回已派发),并在投递序上优先于同刻
// 到期的普通告警。
//
// # 规则校验清单(拒绝=typed,不静默丢弃)
//
// 通知规则是订阅/过滤配置,持久在 notify_rules 表(v022,naslo-04v:
// 规则是产品配置事实,§1 SQLite 是唯一控制面数据库——内存注册表重启
// 即失,发布链随重启静默断裂,持久化修复的就是这个不诚实):ValidateRule
// 逐条校验并一次性给出全部违规(name/recipient/channel 形状、selector
// 至少一个条件、词汇白名单、拒绝远程 URL 直连)。AddRule 任一条违规即
// typed SCHEMA_INVALID 拒绝,不落半条规则;RemoveRule 撤销分发(既有
// 记录是已落的事实,不随规则删除回滚);Enqueue 无任何规则订阅时返回
// typed NOT_FOUND——发布方显式知道"没人监听",绝不静默丢弃。规则的
// CRUD HTTP 面见 internal/api/rules.go(消费者小接口,装配在组合根)。
//
// # 渠道边界
//
// Notifier 是注入的小接口(uty.6 起真实渠道已落地:SMTP 见
// internal/platform/smtpmail,HTTP POST 见 internal/platform/webhook;
// FCM/APNs 见 internal/platform/push;platform 不得 import domain——
// archtest 规则 (d)——组装层把
// Notification 逐字段投影为渠道载荷并把渠道注入 Notifiers 注册表,
// 测试用 fake 记录调用)。渠道只做一次投递尝试,不做内部重试:「发送
// 失败有界重试」的唯一机制是本包 worker 的状态机(attempts/退避封顶/
// 生命周期),渠道内重试会拖破 SENDING 租约、让 attempts 失真。channel
// 名是本地连接引用,DDL 与校验层拒绝远程 URL 形状:记录只存引用,端点
// 由组装层配置,通知面从不直连任意远端。瞬态渠道错误进 FAILED 并按
// worker 封顶退避;实现 PermanentSendFailure 的错误直接转 EXPIRED,
// 不做确定性重试。push adapter 的错误文本已脱敏,写入 last_error 时
// 仍按 512 字节 rune 边界截断——「渠道不可用时显示原因」的呈现面就是
// 记录的 LastError 字段,API 呈现属后续票。
//
// # 审计同事务形状
//
// 显式重投是与业务变更同事务的管理事实:Requeue 在同一个 Mutate 内
// UPDATE + INSERT audit_events(action='notify.requeue',v013 扩的 DDL
// 词汇)。审计 INSERT 失败回滚重投——不存在"重投了但审计缺席"的漂移,
// 也不存在"审计了但没重投"的假事实。archtest 规则 (a) 禁止 domain 互
// import,本包按 §2 的跨域形状直写共享表,词汇由 v013 DDL CHECK 钉死。
//
// # 时间纪律
//
// 全部时间列定宽 30 字符 jsonx UTC(TEXT 字典序即时间序);时钟由 Config.
// Clock 注入,测试全程用注入时钟,无 sleep;测试专用注入行用独立 id 计数器
// (nextTestID)分配 seq,与生产行的 AUTOINCREMENT 序列不相交。
package notify
