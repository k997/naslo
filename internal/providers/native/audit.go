package native

// audit.go — 原生服务产品面的管理审计动作词(naslo-i7ou.6;
// docs/architecture.md §12)。发射缝在 instance 包的 Register/Retire 可
// 选审计参数(登记、退场事件与对应的
// SQLite 变更同事务);本包只承载选词与 details 的事实拼装。

// 动作词汇字面量(钉测逐字对 internal/domain/audit 白名单常量;漂移即红)。
const (
	// AuditActionRegister:登记一个已有原生服务(受控记录 + 登记行两个
	// 持久化面的关联声明建立)。
	AuditActionRegister = "nativesvc.register"
	// AuditActionRetire:登记退场(停止管理;resource_preserved=true 钉
	// 「保留实际资源」,绝不表示销毁——§4.1 原则 8)。
	AuditActionRetire = "nativesvc.retire"
)
