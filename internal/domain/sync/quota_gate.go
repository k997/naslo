package sync

// quota_gate.go — sync 写面的 NAS 配额闸端口(naslo-hyrb,architecture.md
// §5.1 naslo-d3z.5 裁决的执行半边):SHARED_FOLDER 层限额的执行位置是
// NAS 写面入口,其合取约束该层全部经 NAS 的写入者——applyItem 的
// CREATE/UPDATE 腿经 transport 写目的端(本地 Storage 端点时即经 NAS 的
// 写入),同受该闸。本文件只声明消费侧小接口与装配缝——archtest 规则
// (a):sync 不 import files/storage,端点 selector → 宿主绝对路径解析、
// scope 归因、已登记层 claims 装载、纯判定全部由装配适配器闭合
// (cmd/nasd(已退役,naslo-mht4)/storage_wiring.go,与 files/quota_gate.go 同一
// storage.EvaluateWrite 判定)。远端端点(注册表 uid,无 storage 绑定)
// 不是 NAS 写面:适配器按归因未命中直通。
//
// 语义契约(与 files 写面入口同语义,naslo-hyrb):
//   - 受理腿判定先于意图行(ITEM_PREPARED)与 durable 写:拒绝不留在途
//     意图(在途意图会被下一轮 fail-closed 成 CONFLICT,配额拒绝是
//     确定性失败,不该升级成冲突),也先于读窗口;
//   - 拒绝按逐 item 确定性失败入账(reason = typed 码,STORAGE_QUOTA_
//     EXCEEDED / OBSERVATION_STALE),run 继续其余 item,终态 PARTIAL
//     ——与 SOURCE_UNSTABLE 同面(确定性失败不盲重试,下一轮重新计划;
//     仍超限则再失败,自愈只来自限额或用量变化);
//   - 声明量 = 扫描钉扎的复制源尺寸(写目标侧按源尺寸判增长;sync 无
//     同 scope 移动轴——CREATE/UPDATE 永远是新增字节,不是 rename);
//   - 删除/保留/冲突项零闸(删除侧不增长 scope,files 入口盘点同裁决);
//   - 无写后台账腿:逐 item du 观察对批写面不可负担,台账校准归 walker
//     5m 节律(files 批受理面同款缺省;并发串行化/预留是 naslo-vgqt)。
//
// 装配缝形状沿 files.SetQuotaGate 先例:包级注入,nil = 本二进制未装配
// 写面闸,sync 写入直通——未装配闸的二进制不得宣称写面覆盖。

import "context"

// QuotaGate 是 sync 写面的配额闸消费侧小接口(装配在 storage 域配额面
// 之上实现;typed 拒绝逐字透传)。dest 是写/删目标端点 selector,rel 是
// 端点 scope 下的相对路径——适配器把它们解析成宿主绝对路径做 scope
// 归因(嵌套目录 scope 按逐 item 路径归因)。
type QuotaGate interface {
	// EvaluateWrite 对一次待落写入做配额判定:任何已登记适用层超限或
	// 证据失效 → typed 拒绝(调用方必须先于意图行与 durable 写调用);
	// 无适用登记层(含远端端点)→ nil。归因/装载失败的 DB 错误原样
	// 上抛(fail-closed,不是"无限额")。
	EvaluateWrite(ctx context.Context, dest EndpointSelector, rel string, requestedBytes int64) error
}

// quotaGate 持有装配注入的写面闸;nil 注入被忽略(拆线不换语义)。
var quotaGate QuotaGate

// SetQuotaGate 接线装配层写面闸(files.SetQuotaGate 同款装配缝)。
func SetQuotaGate(g QuotaGate) {
	if g != nil {
		quotaGate = g
	}
}

// SwapQuotaGateForTest 是包级闸的测试换装/恢复缝(naslo-a986,files 同款):
// 换入 g、返回恢复到换前值的函数(可回 nil = 未装配;SetQuotaGate 的 nil
// 忽略语义不变)。装配测试(cmd/nasd)直调存储装配入口时,包级缝被钉在
// 测试 DB 上,替身库关闭后缝残留跨测试污染——出口注册恢复。生产装配只走
// SetQuotaGate。
func SwapQuotaGateForTest(g QuotaGate) func() {
	prev := quotaGate
	quotaGate = g
	return func() { quotaGate = prev }
}

// quotaEvaluate 是写面入口的闸调用缝:nil 闸直通(装配缝契约见文件头)。
func quotaEvaluate(ctx context.Context, dest EndpointSelector, rel string, requestedBytes int64) error {
	if quotaGate == nil {
		return nil
	}
	return quotaGate.EvaluateWrite(ctx, dest, rel, requestedBytes)
}
