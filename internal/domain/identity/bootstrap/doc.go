// Package bootstrap 实现首装 bootstrap 用例（architecture.md §13 首装向导、
// docs/lessons/identity-security.md §2 首装 bootstrap）：root-only 本地一次性
// 15 分钟 bootstrap token 的验证、先分类后烧（ABSENT/ESTABLISHED/INCOMPLETE）、
// 原子认领+建密与恢复世界采纳（既有管理员被采纳、不重置密码），并在建立成功
// 后签发会话。
//
// 本包是 internal/domain/identity/auth 原语（*auth.Store 的认领/补偿 API 与
// *auth.SessionStore 的会话签发）上的用例编排层：密码哈希、token 持久化、
// 会话存储全部复用 auth 的既有实现，本包不复制任何凭据逻辑，也不新增存储
// 格式——token 明文与哈希只存在于 auth 的 0600 principals.json/sessions.json
// 文件纪律之下（token 明文永不入任何 API 响应与日志）。
//
// 纪律（docs/lessons/identity-security.md §2）：
//   - 先分类后烧：Establish/Adopt 在任何持久化写入之前完成 ABSENT/ESTABLISHED/
//     INCOMPLETE 分类（Classify 只读）；密码策略失败、采纳路径被拒、token 失效
//     一律不烧 token。
//   - 原子认领：认领+设密码是单次持久化重写（auth.ClaimBootstrapWithPassword），
//     不存在"认领了却没密码"的锁死窗口；并发认领恰一赢家（store 锁内 CAS，
//     非 read-then-write）。
//   - 补偿窗口：认领成功后的建立半程（控制面落行、会话签发）失败时用
//     auth.RollbackBootstrapClaim 补偿恢复 token；建立半程 durable 后
//     MarkBootstrapClaimEstablished 关闭窗口，此后拒绝回滚（反向半态）。
//   - 恢复世界：既有管理员（凭据 epoch≥1 且生命周期可用）被采纳——token 消费、
//     会话签发给既有 uid，绝不改写其密码；生命周期不可用的主体 INCOMPLETE 拒绝，
//     认领从不向缺权威链的世界播种权限。
//   - 错误全部走 naslo/internal/errs 共享码（UNAUTHORIZED/SCHEMA_INVALID/
//     PRECONDITION_REQUIRED/INTERNAL），不新增码。
package bootstrap
