package sharing

// 协议撤权终止缝与两条撤权动词(naslo-6en;architecture.md §6.1:"协议权限
// 变更还需分别更新实际规则,并在支持时结束相关会话;不能证明旧连接失效时
// 报告范围与状态。……不关闭无关协议,也不声称一个 SQLite 事务已经完成外部
// 撤权")。
//
// 缝的形状(消费者侧小接口,域间零 import——archtest 规则 (a);本域
// alias.go「消费者声明、装配注入」同款):域认识的是「某条 binding 的实
// 例 share 可以被撤权终止,回执三态」,不认识任何 Provider 类型。三态词汇
// 与 providers/smb 的 DrainState 字面对齐(share_bindings 的 Semantics
// 词汇同款对齐先例:字面漂移在装配投影处暴露,不静默)。
//
// 两条撤权路径(§6.1 两句的域内落点):
//   - RevokeBinding:binding 撤销 = 「停用或删除 binding 只处理其协议资源」
//     (§5.2,delete_guard.go 文件头)的会话终止半边——先对 binding 的实例
//     share 执行撤权终止(有腿时),再移除 NAS 侧引用行(DeleteBinding 的
//     CAS 语义逐字)。先断后删的裁决:binding 行是 share 名与重试信息的
//     唯一落库处,断开证据未落袋就删行等于销毁重试面;预检通过后的窄窗
//     竞态(他方 CAS 前进)让删除 typed 冲突上抛时,drain 副作用已发生
//     并随回执如实返回——不回滚也不谎称未发生。把 share 从真实后端配置
//     移除的规则半边是协议 Provider 渲染路径的写后观察(f7k.2+,§5.2),
//     本域不宣称。
//   - DrainBindingShares:用户禁用传播的协议腿(§6.1「在支持时结束相关
//     会话」)的执行体。可达性枚举(主体经 Storage 有效授权可及哪些
//     binding)是装配的组合根事实(naslo-oivm.4:枚举基础从
//     share_folder_grants 行模型换为主体对空间的有效授权,跨域组合在
//     cmd/nasd 装配层闭合——域间零 import,archtest (a));本函数只承担
//     逐条三态执行纪律,不复制枚举语义。
//
// 三态如实(纪律 5,拒绝 fail-open):腿缺席、协议不配、动词 typed 拒绝、
// 腿回执词汇外,全部折算 unknown 回执(带范围与成因),由调用方聚合; drained
// 只能来自腿自己的枚举级证明,本层任何路径都不产出它。

import (
	"context"
	"fmt"

	"naslo/internal/errs"
)

// DrainState 是协议撤权终止回执的三态词汇(字面与 smb.DrainState 对齐;
// 主题是 share 级客户端连接):
//
//	DrainDrained        share 上已无可观察连接(枚举级证明);
//	DrainStillConnected 交付后枚举仍见连接(确证未生效;注意重连竞态,
//	                    调用方只重观察,永不盲重发);
//	DrainUnknown        结局不可观察(腿缺席/协议不配/动词被拒/证明腿
//	                    缺席)——不得当成功,也不盲重试。
type DrainState string

const (
	DrainDrained        DrainState = "drained"
	DrainStillConnected DrainState = "still-connected"
	DrainUnknown        DrainState = "unknown"
)

// drainStates 是三态封闭集(腿回执的词汇门,防合同破坏状态穿透)。
var drainStates = map[DrainState]bool{
	DrainDrained:        true,
	DrainStillConnected: true,
	DrainUnknown:        true,
}

// ShareDrainReceipt 是一次按 binding 撤权终止的三态回执。Share 是本次动
// 词的作用范围(该 share 的树连接;协议级撤权按设计不影响其他 share 的
// 连接),Detail 携带不可知成因与范围声明(逐字透传腿的回执,不折算、
// 不化妆)。
type ShareDrainReceipt struct {
	State      DrainState
	Share      string
	BindingUID string
	FolderUID  string
	Detail     string
}

// ShareDrainer 是协议撤权终止缝(消费者侧小接口;装配在具体 Provider 的
// 会话终止面之上实现,域不 import providers——archtest 规则 (a))。
type ShareDrainer interface {
	// Protocol 声明本腿能终止的协议 token(大写,binding.Protocol 落库
	// 归一的同一词汇)。域按它筛撤权集:腿不认识的协议不进(诚实缺席,
	// 不是空树谎报),也不把别的协议交给不配的腿。
	Protocol() string
	// DrainBindingShare 终止一条 binding 的实例 share 上的客户端连接,
	// 三态回执如实。typed error 只表达「动词被拒绝、零副作用」(输入
	// 形状/能力缺席),由域折算 unknown 回执并携带成因——回执与错误不
	// 互相冒充。
	DrainBindingShare(ctx context.Context, b Binding) (ShareDrainReceipt, error)
}

// RevokeBinding 撤销一条协议 binding:先协议腿(对实例 share 撤权终止,
// 腿的缺席/不配/拒绝按 unknown 回执如实),后行移除(DeleteBinding 的
// CAS 语义逐字:行不存在 NOT_FOUND,版本竞态 RESOURCE_VERSION_CONFLICT
// 并携带当前版本)。expectedVersion 是调用方读到的 entity_version;stale
// 提交在 drain 之前 typed 拒绝(版本不符的撤销不先打断客户端连接)。
//
// drain 与删除是两段事实(§6.1「不声称一个 SQLite 事务已经完成外部撤
// 权」):回执只陈述协议腿的三态结局,行删除由 typed error 单独表达;
// 调用方拿到的 (回执, nil) = 行已移除 + 协议腿结局如实,(回执, err) =
// drain 副作用已发生且行移除未完成(窄窗竞态),两者都不冒充对方。
func RevokeBinding(ctx context.Context, db ControlDB, drainer ShareDrainer, uid string, expectedVersion int64) (ShareDrainReceipt, error) {
	b, err := GetBinding(ctx, db, uid)
	if err != nil {
		return ShareDrainReceipt{}, err
	}
	if b.EntityVersion != expectedVersion {
		return ShareDrainReceipt{}, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("share binding %s changed under the caller: expected entity_version %d, current %d",
				uid, expectedVersion, b.EntityVersion),
			"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(b.EntityVersion))
	}
	receipt := drainBinding(ctx, drainer, b)
	if err := DeleteBinding(ctx, db, uid, expectedVersion); err != nil {
		return receipt, err
	}
	return receipt, nil
}

// DrainBindingShares 对给定 binding 集逐条撤权终止(§6.1「在支持时结束
// 相关会话」),回执按入参序逐条返回。
//
// 单条失败不阻断兄弟(§5.2 逐腿独立同款):一条 share 的 drain 被拒或
// 不可证,其余照常执行,逐条回执如实,聚合归调用方。nil drainer 带非空
// binding 集是装配 bug(缺席腿在装配处按缺席跳过,与集成腿 nil 同纪律,
// 不进本函数),typed INTERNAL 拒绝;nil drainer 带空集 = 无事可做的诚实
// 空回执。空 binding 集如实返回空回执集——没有可终止的连接不是错误。
func DrainBindingShares(ctx context.Context, drainer ShareDrainer, bindings []Binding) ([]ShareDrainReceipt, error) {
	if len(bindings) == 0 {
		// 空集 = 没有可终止的连接,诚实空回执(不是错误);drainer 缺席
		// 与否不改变空集的结局。
		return []ShareDrainReceipt{}, nil
	}
	if drainer == nil {
		return nil, errs.E(errs.CodeInternal,
			"sharing: principal share drain requires a wired protocol drain leg (absent legs are skipped by the assembly)")
	}
	out := make([]ShareDrainReceipt, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, drainBinding(ctx, drainer, b))
	}
	return out, nil
}

// drainBinding 执行单条 binding 的协议腿:腿缺席、协议不配、动词 typed
// 拒绝、腿回执词汇外,一律 unknown 回执(带范围与成因);腿产出如实透
// 传(Share 缺席补 binding 的公开名,身份列由本层落齐——腿只认识 share
// 动词,不认识行身份)。drained 绝不在本层产出(fail-closed,纪律 5)。
func drainBinding(ctx context.Context, drainer ShareDrainer, b Binding) ShareDrainReceipt {
	r := ShareDrainReceipt{
		State:      DrainUnknown,
		Share:      b.ShareName,
		BindingUID: b.UID,
		FolderUID:  b.FolderUID,
	}
	switch {
	case drainer == nil:
		r.Detail = fmt.Sprintf("no protocol drain leg is wired in this assembly; scope: client connections on share %q (protocol %s)",
			b.ShareName, b.Protocol)
		return r
	case drainer.Protocol() != b.Protocol:
		r.Detail = fmt.Sprintf("the wired drain leg handles protocol %s, not %s; scope: client connections on share %q",
			drainer.Protocol(), b.Protocol, b.ShareName)
		return r
	}
	got, err := drainer.DrainBindingShare(ctx, b)
	if err != nil {
		r.Detail = fmt.Sprintf("the drain verb was refused with no side effect: %v; scope: client connections on share %q",
			err, b.ShareName)
		return r
	}
	if got.Share == "" {
		got.Share = b.ShareName
	}
	got.BindingUID, got.FolderUID = b.UID, b.FolderUID
	if !drainStates[got.State] {
		got.Detail = joinDetail(got.Detail,
			fmt.Sprintf("the drain leg reported state %q outside the three-state vocabulary; degraded to unknown (fail-closed)", string(got.State)))
		got.State = DrainUnknown
	}
	return got
}

// joinDetail 拼接成因段(空段跳过)。
func joinDetail(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	default:
		return a + "; " + b
	}
}
