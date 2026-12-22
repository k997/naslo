// Package auth 提供身份域的认证三件套（naslo-8zi，自 Nexora
// internal/domains/identity/auth 搬运；naslo-avp 迁库）：
//
//   - password.go：Argon2id 口令散列（PHC 串内嵌参数）、等成本防枚举、
//     进程级 2-worker 信号量与测试降参开关；
//   - login_limit.go：登录限速（滚动窗+指数退避）与防喷雾淘汰（永不淘汰
//     调用者自己的 key），可选重启存活快照；
//   - login_audit.go：登录失败审计缝（naslo-226）——密码登录失败分支经
//     注入的 LoginFailureAudit 发出结构化事实（登录名+拒绝原因），同事务
//     形状由组合根的实现闭合（audit.RecordLoginFailureTx 在登录路径自己的
//     sqlite Mutate 内）；
//   - dbstore.go：凭据行的 SQL 面（naslo-avp）——identity_credentials 行
//     读写与密封 TOTP 记录往返；材料本体经 identity.SealSecret/OpenSecret
//     密封落 v004 secret_blobs（确定性 ref，purpose 绑进信封 AD）；
//   - credential.go：凭据变更（派生事务外 D-12、密封先于行写、epoch 门
//     两段式）、口令登录（LookupLoginPrincipal 唯一解析）、首装 bootstrap
//     一次性凭据原子认领（文件窗认领 + DB 密封，CONCERN-B 补偿窗）；
//   - store.go：principals.json 存储脚手架——naslo-avp 起收缩为纯
//     bootstrap 窗口（uid/name/loginName/token/numericId/tokenIssuedAt/
//     bootstrapClaimed），遗留 state/rights/credential/totp 字段装载容忍、
//     解析后丢弃、绝不再写回；
//   - sessions.go：登录会话（naslo-gek，extract 自 Nexora sessions.go 会话
//     半边）：DB 即权威（v034 sessions 表，token 只存 SHA-256、idle 30min
//     滑动+绝对 12h 双 TTL、每请求查身份权威（主体行存在+state+凭据代次；
//     读失败 typed 拒绝 fail-closed，NX-0505④）、恢复场景全灭（AllRevoke）
//     与改密吊销旧会话（credential 变更钩）；死行按全局保留上限在终态
//     标记同一事务内修剪；reauth 机制裁掉（naslo 无此机制，文件头注明
//     重立路径）；
//   - totp.go：TOTP 第二因子（naslo-hm4.2；naslo-avp 起双槽整记录密封落
//     secret_blobs）：RFC 6238 兼容、绑定/确认/轮换/解除、重放门水位
//     同 ref 重密封、判定面四值答案。
//
// 构造（naslo-avp）：auth.Bootstrap(dir, db, mk) 装配文件窗 + DB 背书
// （db/mk 缺一拒绝装配）；auth.NewSessionStore(authority, db)——
// sessions.json 不复存在。纪律与设计依据：docs/lessons/identity-security.md
// §2；架构依据 docs/architecture.md §6.1/§9/§12（口令、限速、首装
// bootstrap、凭据密封、会话查看/撤销）。
package auth
