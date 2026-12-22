package protection

// restore_quota.go — 恢复发布腿的 NAS 写面配额闸端口(naslo-hyrb,
// architecture.md §5.1 naslo-d3z.5 裁决的执行半边):SHARED_FOLDER 层
// 限额的执行位置是 NAS 写面入口,其合取约束该层**全部**经 NAS 的写入者
// ——恢复执行面(backup restore / snapshot restore / external restore
// 三条发布腿)直接写 Storage root,同受该闸。本文件只声明消费侧小接口
// 与装配缝——archtest 规则 (a):protection 不 import files/storage,scope
// 归因、已登记层 claims 装载、纯判定、写后单 scope du 观察全部由装配
// 适配器闭合(cmd/nasd(已退役,naslo-mht4)/storage_wiring.go,与 files/quota_gate.go 同一
// storage.EvaluateWrite 判定)。
//
// 语义契约(与 files 写面入口同语义,naslo-hyrb):
//   - 判定先于任何目标侧效果:ensureTargetDir/staging 建目录/引擎抽取/
//     发布 link 全在闸后;拒绝 typed 透传(STORAGE_QUOTA_EXCEEDED /
//     OBSERVATION_STALE),目标零效果,run FAIL(确定性失败:解除超限
//     后 re-run,盲重试永不自愈,纪律 6);
//   - 声明量 = 本次发布的净增长:非覆盖恢复 = 待发布文件字节和(冲突
//     门已证发布路径缺席);覆盖恢复扣除确认范围内将被替换的占用字节,
//     下限 0(负增长如实按 0 声明,du 台账由写后观察校准);
//   - 无主体轴:恢复是基础设施动作(无 USER 层判定输入;未登记层不
//     施加限制,SHARED_FOLDER 层照常合取);
//   - 写后校准:发布落地后触发目标 scope 的台账校准(du 观察由装配唤醒
//     walker 异步落账,不在本调用的请求路径内等待,naslo-j00j 同 files
//     写面;观察是台账校准,不是写的一部分;失败由装配留痕,绝不翻转
//     已落地写入的结局);
//   - resume/重放腿不重判:已发布 item 的续做不是新写入,剩余集/覆盖
//     集已扣除已发布部分(与 files batch/upload 裁决腿同契约)。
//
// 装配缝形状沿 files.SetQuotaGate 先例:包级注入,nil = 本二进制未装配
// 写面闸,恢复写入直通——未装配闸的二进制不得宣称写面覆盖(读回面的
// NAS_WRITE_FACE 执行范围声明以同批装配为前提,naslo-6d0 同款契约)。

import "context"

// RestoreQuotaGate 是恢复发布腿的写面配额闸消费侧小接口(装配在
// storage 域配额面之上实现;typed 拒绝逐字透传)。
type RestoreQuotaGate interface {
	// EvaluateWrite 对一次待发布的恢复写入做配额判定:任何已登记适用
	// 层超限或证据失效 → typed 拒绝(调用方必须先于任何目标侧效果
	// 调用);无适用登记层 → nil。destAbs 是目标宿主绝对路径(执行面
	// 已证明等于 Join(钉扎 root, targetRel) 的展示路径)。归因/装载
	// 失败的 DB 错误原样上抛(fail-closed,不是"无限额")。
	EvaluateWrite(ctx context.Context, destAbs string, requestedBytes int64) error
	// RecordWriteUsage 在发布效果落地后触发目标 scope 的台账校准
	// (naslo-j00j:du 观察由装配唤醒 walker 异步落账,不在本调用的请求
	// 路径内等待)。不返回错误:观察失败由实现留痕(log/证据行),绝不
	// 翻转已落地写入的结局。
	RecordWriteUsage(ctx context.Context, destAbs string)
}

// restoreQuotaGate 持有装配注入的写面闸;nil 注入被忽略(拆线不换语义)。
var restoreQuotaGate RestoreQuotaGate

// SetRestoreQuotaGate 接线装配层写面闸(files.SetQuotaGate 同款装配缝)。
func SetRestoreQuotaGate(g RestoreQuotaGate) {
	if g != nil {
		restoreQuotaGate = g
	}
}

// SwapRestoreQuotaGateForTest 是包级闸的测试换装/恢复缝(naslo-a986,
// files.SwapQuotaGateForTest 同款):换入 g、返回恢复到换前值的函数
// (可回 nil = 未装配;SetRestoreQuotaGate 的 nil 忽略语义不变)。装配
// 测试(cmd/nasd)直调存储装配入口时,包级缝被钉在测试 DB 上,替身库
// 关闭后缝残留跨测试污染——出口注册恢复。生产装配只走 SetRestoreQuotaGate。
func SwapRestoreQuotaGateForTest(g RestoreQuotaGate) func() {
	prev := restoreQuotaGate
	restoreQuotaGate = g
	return func() { restoreQuotaGate = prev }
}

// restoreQuotaEvaluate 是发布腿的闸调用缝:nil 闸直通(装配缝契约见
// 文件头)。
func restoreQuotaEvaluate(ctx context.Context, destAbs string, requestedBytes int64) error {
	if restoreQuotaGate == nil {
		return nil
	}
	return restoreQuotaGate.EvaluateWrite(ctx, destAbs, requestedBytes)
}

// restoreQuotaRecord 是写后观察缝:nil 闸无台账可落,直返。
func restoreQuotaRecord(ctx context.Context, destAbs string) {
	if restoreQuotaGate == nil {
		return
	}
	restoreQuotaGate.RecordWriteUsage(ctx, destAbs)
}
