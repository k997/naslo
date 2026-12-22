package auth

// 登录失败审计接线(naslo-226;uty.3 落审计域时登记的 auth 侧后续票)。
//
// 架构形状(audit/doc.go「登录失败窄入口」):audit.RecordLoginFailureTx
// 由登录路径在自己的 Mutate 内调用,action/result 由窄入口钉死为
// auth.login_failure/DENIED。本包是 JSON 文件 store 域,不认识 *sql.Tx
// ——文件 store 语境里的"事务"是 principals.json 的原子重写
// (persistLocked:temp+fsync+rename),而登录失败路径不改写 store:唯一
// 的持久化就是审计行本身。同事务形状由组合根闭合:cmd/nasd 把
// LoginFailureAudit 实现为「一次 sqlite Mutate + audit.RecordLoginFailureTx」
// ——该 Mutate 就是登录失败路径自己的事务,审计行与它原子共存亡。
// 本包只负责在失败分支上发出结构化事实(被尝试的登录名 + 拒绝原因),
// 不认识数据库。
//
// 限流记账(LoginLimiter)与审计同 Mutate 的形状(audit/doc.go)在本仓
// 尚无落点:limiter 的记账是内存+文件快照,而仓里没有任何登录流组装它
// ——密码登录端点不存在(内部 API 仅 /setup/bootstrap,M1 遗留)。
// limiter 的接线随登录端点票走,不在本票硬造。

import (
	"context"
	"log"
)

// LoginFailureAudit 报告一次密码登录失败:loginName 是被尝试的登录名
// (攻击者乱试的名字也是事实,原样上交),reason 是结构化拒绝原因
// (单行、不含凭据材料)。实现由组合根装配;实现内部负责把事实落进审计
// (同事务形状由实现闭合)。错误上抛给本包,由 auditLoginFailure 观察。
type LoginFailureAudit func(ctx context.Context, loginName, reason string) error

// 登录失败拒绝原因词汇:结构化、单行、逐分支钉死(成功登录不在审计
// 词汇,不发缝)。公开应答保持等成本不可区分(audit 是管理员可读的安全
// 事实,不是对攻击者的信号)。
const (
	loginFailUnknownName     = "unknown_login_name"      // 无此登录身份
	loginFailNotUsable       = "principal_not_usable"    // DISABLED/DELETING/TOMBSTONED
	loginFailNoCredential    = "no_local_credential"     // 有身份、无本地口令
	loginFailUnverifiable    = "credential_unverifiable" // 存量哈希解码失败(store 完整性事实)
	loginFailInvalidPassword = "invalid_password"        // 口令不符
	// passkey 断言的签名计数回退(§7.2 步骤 17 克隆怀疑;naslo-bnw):
	// 私钥可能存在第二份在并行使用。拒绝签发,事实留痕。
	loginFailPasskeyClone = "passkey_clone_suspected"
)

// SetLoginFailureAudit 安装登录失败审计缝(组合根装配,启动期一次)。
// nil = 未装配:登录失败跳过审计——拒绝结论本身从不依赖审计(与
// SetSessionRevoker 同一纪律:正确性不挂在可选钩子上),生产装配必须
// 安装,装配验收钉在 cmd/nasd(wiring 测试断言审计行落库)。
func (s *Store) SetLoginFailureAudit(fn LoginFailureAudit) {
	s.mu.Lock()
	s.loginFailureAudit = fn
	s.mu.Unlock()
}

// auditLoginFailure 把一次登录失败交给注入的缝。缝错误只观察不打断:
// 登录拒绝已是既定安全结论,失败路径没有可回滚的业务写,"审计失败=业务
// 回滚"(audit/doc.go)在这里的对应物是——审计行唯一,落库失败必须留痕
// (log 打点,绝不静默),但不虚构一个可回滚的变更。缝在本包锁外调用:
// 实现会进入数据库,锁内调用会反转 Store→DB 的锁序(与 sessionRevoke
// 同一纪律)。ctx 用 Background:store 不经手请求作用域。
func (s *Store) auditLoginFailure(loginName, reason string) {
	s.mu.RLock()
	fn := s.loginFailureAudit
	s.mu.RUnlock()
	if fn == nil {
		return
	}
	if err := fn(context.Background(), loginName, reason); err != nil {
		log.Printf("auth: login failure audit not persisted (login=%q reason=%s): %v",
			loginName, reason, err)
	}
}
