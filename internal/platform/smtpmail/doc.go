// Package smtpmail — 通知薄发送渠道的 SMTP 实现(§11.3「薄发送渠道」,
// naslo-uty.6)。它是一个宿主交互层适配器:从装配层拿全部配置(中继
// host/port/发件人/AUTH 凭据/传输策略),把一条已渲染的消息经 SMTP
// 投给中继。域通知面从不 import 本包——archtest 规则 (d) 禁止 platform
// import domain,适配方向是组装层把 notify.Notification 逐字段投影为
// 本包的 Message 并注入 notify.Notifier 注册表(照 files↔api 的消费者
// 侧小接口缝:域声明 Notifier,组装层实现它)。
//
// # 渠道与凭据的注入形状
//
// 端点(host/port/from/凭据)全部由 cmd/nasd 装配层注入,记录与规则只存
// 本地渠道引用(§11.3「渠道供应方、凭据和部署位置属于通知集成的局部
// 选择」;domain/notify 的 validChannelRef 拒绝 URL 形状)。凭据形状
// (Password)不出现在任何错误文本、日志或载荷里——秘密卫生纪律
// (docs/lessons/identity-security.md §3「秘密不明文进错误消息」)。
//
// 每次 Send 先核验全部 DNS A/AAAA，再通过 Dialer.Control 在 connect
// 前复核实际 socket 地址。裸 IP 只授权自身；hostname 的 RelayIPs
// 允许列表只接受确切 IP，全部 DNS 答案及实际地址都须命中。未配置列表
// 的 hostname 拒绝回环、私网和 CGNAT。无论授权方式，unspecified、
// multicast、limited broadcast、link-local、带 zone IPv6 永远拒绝；
// 比较前规范化 IPv4-mapped IPv6。策略拒绝实现 Permanent，DNS 故障
// 与无答案保留瞬态分类，均不连接。地址获准不改变 TLS hostname 身份
// 或明文 AUTH 仅限显式裸 loopback IP 的边界。
//
// # STARTTLS 裁决(本包钉死,identity-security 精神)
//
// 缺省策略 PolicyRequireStartTLS(零值,安全缺省):服务器必须宣告
// STARTTLS 且 TLS 握手成功(TLS ≥1.2,下限行为级钉死),否则 typed 拒绝
// 并携带原因——绝不静默明文发送。依据:identity-security「诚实降级,
// 拒绝 fail-open」「明文面纪律(PLT-01:明文静默 boot 成功曾出事故)」;
// SMTP 会话携带通知内容与可能的 AUTH 凭据,静默明文就是把凭据当没见过。
// PolicyAllowPlaintext 是装配层的显式运营选择(如 loopback 本地中继),
// 不是降级通道:即便在该策略下,服务器宣告 STARTTLS 时仍然照常升级
// (能用加密就加密);差别只是不宣告时放行明文。
//
// 凭据面永不降级,独立于传输策略:配置了凭据而服务器不宣告 AUTH →
// typed 拒绝(不悄悄匿名发送);非加密连接且目标不是 loopback → 拒绝
// AUTH(凭据只在 STARTTLS 之后上路;loopback 豁免对应「明文面仅裸
// loopback IP」的同一条纪律)。
//
// # 重试语义的落点
//
// 本包不做任何内部重试:一次 Send 恰好一次投递尝试。§11.3「发送失败
// 有界重试」的唯一机制住在 notify 域 worker 的状态机里(attempts 计账、
// 指数退避封顶 1h、24h 投递生命周期后 EXPIRED)。渠道内再套一层重试会
// (a) 让 attempts 记账失真,(b) 拖破 5 分钟 SENDING 租约(结果不明回收
// → 同幂等键重发 → 人为制造重复投递),(c) 违背「不造第二套重试」。
// 表驱动测试钉死:一次 Send = 恰好一条连接。
//
// at-least-once:同一 IdempotencyKey 的第二次 Send 是重发不是新通知。
// 本包把它同时编码为 SMTP 原生身份:Message-ID = sha256(key) 前缀
// (同键同 Message-ID,服务端可据此去重)+ X-Naslo-Idempotency-Key 头。
//
// 参见 docs/architecture.md §11.3、docs/lessons/identity-security.md、
// internal/domain/notify/doc.go。
package smtpmail
