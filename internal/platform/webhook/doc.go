// Package webhook — 通知薄发送渠道的 HTTP POST(JSON)实现(§11.3
// 「薄发送渠道」,naslo-uty.6)。第二个渠道,与 internal/platform/smtpmail
// 并列成包:两个渠道是两条独立传输面(net/http 对 net/smtp+crypto/tls),
// 各自的配置形状、失败原因与测试装置互不相干;合包只会让 doc 边界与
// 依赖面互相污染。platform 不 import domain(archtest 规则 d)——组装层
// 把 notify.Notification 逐字段投影为 Payload 并注入 notify.Notifier
// 注册表(消费者侧小接口缝,照 files↔api 的形状)。
//
// # 端点与凭据的注入形状
//
// Endpoint 由 cmd/nasd 装配层配置,规则与站内记录只存本地渠道引用
// (§11.3「渠道供应方、凭据和部署位置属于通知集成的局部选择」;
// domain/notify 的 validChannelRef 拒绝 URL 形状,本包是那个"由组装层
// 配置的端点"本身)。URL 内嵌 userinfo(http://user:pass@…)= typed
// 拒绝:凭据不进 URL(秘密卫生,identity-security §3);本包不携带任何
// 认证头——目标若是需要鉴权的官方集成,鉴权属那个集成的局部装配,
// 不在本渠道预建。
//
// # 出站反 SSRF 目的校验
//
// 缺省客户端(Config.Client == nil,生产装配)的每次出站都先过目的校验
// (吸收 beszel notification_client 模式,MIT,登记见
// THIRD_PARTY_NOTICES.md):Send 期拨号前解析端点主机全部 A/AAAA 记录
// 逐个核验,拨号期 Dialer.Control 对实际连接地址复核同一份高危段清单
// (预核与拨号之间 DNS rebinding 换答案也拒)。环回/私网/CGNAT/链路
// 本地/多播/未指定/IPv4 广播/带 zone 的目的 typed 拒绝
// (SCHEMA_INVALID + Permanent:确定性失败,worker 记终态不重试);
// hostname 解析失败拒绝出站不 fail-open(瞬态,worker 有界重试);
// 环境代理显式禁用(代理侧解析会绕过本机校验)。注入 Client 的替身
// 路径不做出站目的校验——seam 契约与可达性论证见 Config.Client。
//
// # 请求形状与失败语义
//
// POST application/json,体是 Payload 的 canonical JSON(同键同字节,
// 接收端可按 idempotencyKey 做字节级缓存去重);非 2xx 与传输失败都以
// 携带原因的 error 上抛,由 notify worker 逐字记入站内记录的 last_error
// (§11.3「渠道不可用时显示原因」)。响应超时绝不被解读为"对端没收到"
// ——那是 worker 租约回收同族的结果不明,at-least-once 同键重发、接收
// 端按键去重。重定向一律拒绝:钉死的端点不悄悄改道(改道即另一个
// 接收方,fail-open)。
//
// # 重试语义的落点
//
// 本包不做任何内部重试:一次 Send 恰好一次 HTTP 请求。§11.3「发送失败
// 有界重试」的唯一机制住在 notify 域 worker(attempts/退避封顶 1h/
// 24h 生命周期);渠道内重试会拖破 SENDING 租约、让 attempts 失真——
// 裁决与钉测同 internal/platform/smtpmail/doc.go「重试语义的落点」。
package webhook
