// Package audit 落实架构裁决 §12 的审计薄边界:"审计直接记录关键管理与
// 安全事实;外部修改能识别则记录 unknown/external,不做系统调用拦截或
// SIEM"(docs/architecture.md §12)。
//
// # 同事务形状(API 钉死)
//
// 审计写入面只有两个入口,签名都收 *sql.Tx:
//
//	AppendTx(ctx, tx, Event)         — 业务变更的审计,在调用方事务内落
//	RecordLoginFailureTx(ctx, tx, LoginFailure) — 登录失败的独立窄入口
//
// 包不导出任何收 *sql.DB/ControlDB/Querier 的写函数,也不自开事务:
// 审计行与业务变更原子共存亡——审计写失败,业务写随事务回滚(验收测试
// 以 DDL 词汇 CHECK 注入失败断言这一点)。这是 docs/lessons 的教训落点:
// "持久通知和审计由业务直接写入,不能依赖易失事件才生成"(architecture.md
// §9),旧仓把审计挂到事务外的协调器/事件总线上,崩溃窗口内审计与业务
// 漂移。"审计与变更同事务"不是调用纪律,而是类型事实:没有第二条事务
// 路径可走。
//
// # 仅高危/管理事件
//
// AppendTx 的 action 是白名单枚举(Action* 常量,按破坏性/权限/凭据/
// 系统控制四类组织,与 v012 DDL 的 CHECK 词汇由测试钉一致)。白名单外
// 的 action(普通读写、状态查询、非管理事件)被 typed SCHEMA_INVALID
// 拒绝——"非白名单 API 直接拒写":想让一个事件进审计,先扩白名单常量
// 和迁移词汇,审计面不会被日常事件淹没。
//
// # actor 不可靠 = unknown/external
//
// Event.ActorID 允许为空:身份解析失败绝不阻塞审计落库——行照常写入,
// actor_id 为 NULL(读侧呈现 "unknown"),source 记录真实来源类型
// (WEB/API/CLI/SERVICE/SYSTEM/SCHEDULER/EXTERNAL/UNKNOWN)。"谁的"猜不
// 准就留空,可证的来源照记——旧仓教训:宁可 actor 缺席,不可伪造 actor
// (docs/lessons/failures.md:双事实源必漂移;identity-security.md:秘密
// 与猜测不进审计文本)。
//
// # 登录失败窄入口
//
// 登录失败发生在认证之前,没有 actor 可填,也没有业务变更可挂靠,所以
// 它不走 AppendTx:RecordLoginFailureTx 是同表同词汇下的独立窄入口,
// action/result 由函数钉死为 auth.login_failure/DENIED,调用方连伪造
// "登录成功审计"的机会都没有;它同样收 *sql.Tx,由登录路径在自己的
// Mutate 内调用(限流记账与审计同事务)。
//
// # 脱敏义务
//
// Details 是 map[string]string 的结构化事实,写面按构造拒绝密钥类键名
// (password/token/secret/credential/cookie/authorization 等),自由文本
// 字段拒控制字符(单行,不可走私换行,lessons/failures.md F-04 同族)。
// 密码、令牌、原始报文永不入审计——与旧仓 telemetry.RecordAuthDenial
// 的 "redacts by construction" 同纪律。
package audit
