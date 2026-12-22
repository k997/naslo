//go:build linux

package files

// quota_gate.go — NAS 写面配额闸端口(naslo-6d0,architecture.md §5.1
// naslo-d3z.5 裁决的执行半边):SHARED_FOLDER/USER 层限额的执行位置是
// NAS 写面入口。本文件只声明消费侧小接口与装配缝——archtest 规则 (a):
// files 不 import storage 域,scope 归因(注册根最长前缀,目录根命中即
// rootId 直锚目录行)、已登记层 claims 装载、纯判定 EvaluateWrite、写后
// 单 scope du 观察全部由装配适配器闭合(cmd/nasd(已退役,naslo-mht4)/storage_wiring.go)。
//
// 语义契约(纯函数面 storage.EvaluateWrite 已在库钉测,合取/证据过期/
// 台账读回/空 claims 直通四轴):
//   - 合取:一次写入须同时通过目标 scope 全部已登记适用层;未登记层
//     不施加限制——归因未命中(目标不在任何目录 scope 之内,例如 'data'
//     视根子树)与 scope 上无登记,都是直通,不是拒绝;
//   - fail-closed:证据缺席按 OBSERVATION_STALE typed 拒绝——
//     "用量不明"不是"未超限"(纪律 5);USER 层用量由登记锚定、写面
//     结算记账(naslo-ii0m:QuotaLedgerGate 记账端口,结算腿携带
//     Principal/RequestedBytes),未经登记锚定的限额行照旧如实拒绝,
//     不当作已覆盖(naslo-6d0 范围第 4 条);新鲜度预算轴只约束 du 语义
//     的 SHARED_FOLDER 层(USER 台账不因时间失真,域 EvaluateWrite 头注);
//   - 写后校准:效果落地后触发目标 scope 的台账校准,与 walker 的 5m
//     节律并存。du 观察本身不在请求路径内执行(naslo-j00j:全树 du 移出
//     请求路径,大树时分钟级阻塞后续请求)——写后腿只做归因、USER 层
//     记账与预留结算,SHARED_FOLDER 的 du 观察由装配唤醒 walker 循环
//     异步补落;唤醒到落账之间已落地字节对判定面暂不可见(与 batch 链
//     同一边界,由唤醒加速的 walker 收敛),读面按既有新鲜度预算如实
//     裁决。观察失败由实现自行留痕,绝不静默,也绝不翻转已落地写入的
//     结局——观察是台账校准,不是写的一部分(写本身的"写后必观察"归
//     各写面既有证据链);
//   - 并发串行化/声明量预留(naslo-vgqt):纯判定对 N 路并发写各读同一
//     笔 usage 逐路放行,合计可越限;预留端口(QuotaReservationGate,
//     可选实现)把受理判定升级为「判定通过 + 声明量入账」,后续判定的
//     usage 以台账数字 + 全部在途声明量裁决。未实现端口的闸维持 6d0
//     纯判定语义,并发超收边界在配额读回面如实声明。
//
// 装配缝形状沿 storage.SetSpaceQuotaCapabilities 先例:包级注入,生产
// 装配(nasd serve)在装配期一次性 SetQuotaGate。nil = 本二进制未装配
// 写面闸,写入直通——配额读回面的 NAS_WRITE_FACE 执行范围声明以同批
// 装配为前提(naslo-6d0),未装配闸的二进制不得宣称写面覆盖。

import "context"

// QuotaWrite 是一次写面闸判定输入:写入目标的宿主绝对路径与声明字节。
// 路径只用于 scope 归因(注册根上的 AttributePath 形状最长前缀),不是
// 对象解析——写面对象始终经钉扎根锚解析(naslo-dq6)。
type QuotaWrite struct {
	// DestAbs 是写入目标的宿主绝对路径(上传发布路径/解压目标目录/
	// 批写目标)。
	DestAbs string
	// SrcAbs 是增长来源的宿主绝对路径(copy/move 的源;上传/解压为空)。
	// 同 scope 移动是零增长(du 语义:inode 随 rename 移动,块不翻倍),
	// 适配器据它把同 scope 移动的请求量判 0;跨 scope 移动照
	// RequestedBytes 判目标 scope 增长。
	SrcAbs string
	// Principal 是写入主体(USER 层 subject;空 = 无 USER 层判定输入)。
	Principal string
	// RequestedBytes 是本次写入对目标 scope 的声明增长量。
	RequestedBytes int64
	// Holder 是声明量预留的持有者键(naslo-vgqt;空 = 纯判定,不预留)。
	// 语义由调用方的生命周期钉死:一次写受理booking的声明量在持有者键下
	// 累积,写结局落定(观察结算/显式归还/终态归还)时按键整笔归还——
	// 上传会话用会话 uid(终态归还),单发写链用请求内一次性键(defer
	// 归还或观察结算),批受理用确定性 batchUID(受理失败/执行出口归还)。
	Holder string
}

// QuotaGate 是写面配额闸的消费侧小接口(装配在 storage 域配额面之上
// 实现;typed 拒绝逐字透传)。
type QuotaGate interface {
	// EvaluateWrite 对一次待落写入做配额判定:任何已登记适用层超限或
	// 证据失效 → typed 拒绝(调用方必须先于任何命名空间效果调用);
	// 无适用登记层 → nil。归因/装载失败的 DB 错误原样上抛(fail-closed,
	// 不是"无限额")。
	EvaluateWrite(ctx context.Context, w QuotaWrite) error
	// RecordWriteUsage 在效果落地后触发目标 scope 的台账校准(naslo-j00j:
	// du 观察由装配唤醒 walker 异步落账,不在本调用的请求路径内等待)。
	// 不返回错误:观察失败由实现留痕(log/证据行),绝不翻转已落地
	// 写入的结局。
	RecordWriteUsage(ctx context.Context, w QuotaWrite)
}

// QuotaReservationGate 是写面闸的可选预留端口(naslo-vgqt):在
// EvaluateWrite 的纯判定之上补「声明量占用」语义,封并发超收边界——
// 纯判定下 N 路并发写各读同一笔 usage 逐路放行,合计可越限;预留端口
// 把「判定通过」变成「判定通过 + 声明量入账」,后续判定的 usage 以
// 台账数字 + 全部在途声明量裁决,已受理未观察的字节不再隐形。实现方
// 契约:判定语义与 EvaluateWrite 全同(合取/证据过期/typed 拒绝逐字
// 一致),通过即按 (Holder, claim 自然键) 累积入账,拒绝零入账;归因
// 未命中/无登记层直通且不入账(无适用限额就无占用);ReleaseWrite 按
// Holder 整笔归还,缺席键幂等。未实现本端口的闸保持 6d0 纯判定语义
// (并发超收边界在配额读回面如实声明,不由本缝谎称已闭合)。
type QuotaReservationGate interface {
	// ReserveWrite 判定并预留:usage(台账)+ 在途声明量(全部持有者)+
	// RequestedBytes 超过任一已登记适用层限额 → typed 拒绝零入账;通过
	// 即入账。RequestedBytes=0 是再判定腿:只以当前占用(含调用方自己
	// 已预留的声明量)重判,不新增占用。
	ReserveWrite(ctx context.Context, w QuotaWrite) error
	// ReleaseWrite 按 Holder 归还该持有者的全部声明量;缺席键幂等。
	ReleaseWrite(w QuotaWrite)
}

// QuotaLedgerGate 是写面闸的可选记账端口(naslo-ii0m):USER 层写面台账
// 的结算记账腿。与 RecordWriteUsage 的 du 观察腿分离——batch 链没有写
// 后 du 观察(预留覆盖空窗由 walker 节律收敛,storage_quota_reserve.go
// 头注),而 USER 台账没有 walker 收敛腿,漏记即永久欠账,落地一笔记一
// 笔。实现方契约:按写入主体把已落地字节记入 (USER, 主体, scope) 台账;
// 归因未命中/台账缺席由实现留痕,绝不翻转已落地写入的结局(记账是台账
// 校准,不是写的一部分);不实现本端口的闸维持原状(无 USER 台账可记)。
type QuotaLedgerGate interface {
	// BookWriteFaceUsage 结算记账一笔已落地写入;Principal 空或
	// RequestedBytes<=0 的调用是纯观察腿,不记账。
	BookWriteFaceUsage(ctx context.Context, w QuotaWrite)
}

// quotaGate 持有装配注入的写面闸;nil 注入被忽略(拆线不换语义)。
var quotaGate QuotaGate

// SetQuotaGate 接线装配层写面闸(storage.SetSpaceQuotaCapabilities 同款
// 装配缝)。
func SetQuotaGate(g QuotaGate) {
	if g != nil {
		quotaGate = g
	}
}

// SwapQuotaGateForTest 是包级闸的测试换装/恢复缝(naslo-a986):换入 g、
// 返回恢复到换前值的函数(可回 nil = 未装配;SetQuotaGate 的 nil 忽略
// 语义不变)。装配测试(cmd/nasd)直调存储装配入口时,包级缝被钉在测试
// DB 上,替身库关闭后缝残留跨测试污染同进程后续测试——出口注册恢复。
// 生产装配只走 SetQuotaGate。
func SwapQuotaGateForTest(g QuotaGate) func() {
	prev := quotaGate
	quotaGate = g
	return func() { quotaGate = prev }
}

// quotaRecordWriteUsage 是写后观察缝:nil 闸无台账可落,直返。
func quotaRecordWriteUsage(ctx context.Context, w QuotaWrite) {
	if quotaGate == nil {
		return
	}
	quotaGate.RecordWriteUsage(ctx, w)
}

// quotaBookWriteUsage 是 USER 层台账的结算记账缝(naslo-ii0m):nil 闸或
// 未实现记账端口的闸无台账可记,直返。
func quotaBookWriteUsage(ctx context.Context, w QuotaWrite) {
	if quotaGate == nil {
		return
	}
	if lg, ok := quotaGate.(QuotaLedgerGate); ok {
		lg.BookWriteFaceUsage(ctx, w)
	}
}

// quotaReserve 是受理腿的判定+预留缝(naslo-vgqt):实现预留端口的闸
// 原子地「判定 + 声明量入账」,返回的 release 在写结局落定后归还(调用
// 方必须保证成功腿交给观察结算——RecordWriteUsage 携带同一 Holder——
// 或失败腿显式归还,二选一,绝不两头都不管);未实现端口的闸退回 6d0
// 纯判定(release 为空操作,并发超收边界如实维持现状,不由本缝谎称
// 闭合);nil 闸直通。
func quotaReserve(ctx context.Context, w QuotaWrite) (func(), error) {
	if quotaGate == nil {
		return func() {}, nil
	}
	if rg, ok := quotaGate.(QuotaReservationGate); ok {
		if err := rg.ReserveWrite(ctx, w); err != nil {
			return nil, err
		}
		holder := w.Holder
		return func() { rg.ReleaseWrite(QuotaWrite{Holder: holder}) }, nil
	}
	return func() {}, quotaGate.EvaluateWrite(ctx, w)
}

// quotaRejudge 是终闸的再判定腿(naslo-vgqt):受理腿已按声明量预留的
// 闸,以「当前全部占用(含调用方自己的预留)」自判,请求量归零、不新增
// 占用——已确认的受理不因自己预留的字节被二次计数而假性超限;纯判定
// 闸(未实现预留端口)维持 naslo-6d0 同输入再判(声明量原样)。
func quotaRejudge(ctx context.Context, w QuotaWrite) error {
	if quotaGate == nil {
		return nil
	}
	if _, ok := quotaGate.(QuotaReservationGate); ok {
		re := w
		re.RequestedBytes = 0
		return quotaGate.(QuotaReservationGate).ReserveWrite(ctx, re)
	}
	return quotaGate.EvaluateWrite(ctx, w)
}

// quotaReleaseWrite 是显式归还缝(naslo-vgqt):写结局落定且不经观察
// 结算的腿(Abort/Sweep/裁决放弃/受理失败)按 Holder 整笔归还。缺席键
// 幂等——进程重启后在途注册表为空,恢复腿的归还是空操作。
func quotaReleaseWrite(w QuotaWrite) {
	if quotaGate == nil || w.Holder == "" {
		return
	}
	if rg, ok := quotaGate.(QuotaReservationGate); ok {
		rg.ReleaseWrite(w)
	}
}
