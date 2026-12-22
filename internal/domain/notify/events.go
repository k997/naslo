package notify

// events.go — 站内记录落库的伴生 SSE 提示(naslo-r7kf,architecture.md
// §11.3:"前台使用 SSE,后台系统 Push 使用薄通知渠道";"站内持久记录是
// 事实源,Push 是尽力送达提示。……重连后查询站内记录;不以 SSE 代替后台
// 系统推送")。照 internal/domain/sharing/events.go 的先例形状:topic 由
// 使用方以常量声明(internal/events 不设注册表);事件名发布方用常量;
// 载荷发布方预编码,CanonicalJSON 恒单行。语义边界(internal/events/
// doc.go):事件是提交后的状态变化提示、刷新信号,不是事实通道——不承诺
// 回放,客户端收到后重新读取有权限的状态(GET /api/v1/notifications 与
// /unread-count 的会话授权读面),绝不把事件载荷当数据合并。
//
// # 词汇
//
//	topic  "notify"(SSE 端点 internal/api/events.go 的固定投递通道之一;
//	       api 侧常量与侧字面量各自钉测——events 契约:topic 是使用方
//	       常量,无注册表,两侧以同字面量对齐)。
//	事件名(一词):
//	  notify.changed  站内记录集发生了可观察变化(新记录落库/合并窗
//	                  计数递增/恢复作废未决告警)——客户端动作恒同:
//	                  重读通知列表与未读计数。
//	载荷:{}(空对象,键闭集 = 空集)——§11.3 出站面敏感清单(凭据
//	材料、观察令牌、文件路径与文件名)在 SSE 出站面执法:通知的标题/
//	正文/对象引用恰是文件路径与文件名的高发地,收件人是投递身份,一概
//	不进提示载荷。fan-out 下一次发布对应多条按规则定向的收件人记录,
//	SSE 流按会话建立,连 uid 都不携带——载荷多一个字段只会诱导客户端
//	把提示当事实合并、跳过重读(事件不是事实通道)。字段若确有必要,
//	先改 internal/domain/notify/events_test.go 与 internal/api/
//	events_test.go 的键闭集钉测,再对照 §11.3 清单逐项过。
//
// # 发布缝
//
// Service 由 Config.Bus 注入事件总线(零值 nil = 诚实缺席,ChangePublisher
// 与 sharing WithEvents 先例):站内记录照常落库,不发提示——事实源不
// 依赖提示面,既有装配零改动。发布点在 Enqueue 的站内记录事务成功提交
// 之后(提交后的状态变化提示,sharing 同款);Publish 永不失败也永不
// 阻塞(events.Bus 契约),发布不影响 Enqueue 的返回值。SSE 只服务前台
// 提示,不代替后台系统 Push(§11.3 明文)——渠道投递链路零改动。

import (
	"naslo/internal/events"
	"naslo/internal/jsonx"
)

// TopicNotify 是站内通知记录变更的事件通道(见文件头词汇注)。
const TopicNotify events.Topic = "notify"

// EventRecordChanged 是站内记录集可观察变化的 SSE 事件名(Event.Name
// 契约:发布方用常量,不含换行)。
const EventRecordChanged = "notify.changed"

// encodeRecordChanged 预编码一条变更提示(Event.Data 契约:发布方预编码、
// 发布后不得改写;CanonicalJSON 恒单行)。载荷是字面空对象,编码不可能
// 失败;落到兜底分支是编码器不变量破坏——发空对象保持 SSE 帧形状,绝不
// panic 进发布路径(事件是刷新提示,不是事实通道;sharing/files 同款
// 裁决)。
func encodeRecordChanged() []byte {
	b, err := jsonx.CanonicalJSON(struct{}{})
	if err != nil {
		return []byte("{}")
	}
	return b
}

// publishRecordChanged 在站内记录事务成功提交后发布一词,nil 总线是诚实
// 缺席。Publish 永不失败也永不阻塞(events.Bus 契约),本函数无返回值
// ——事件是提示,不是第二事实源。
func publishRecordChanged(bus *events.Bus) {
	if bus == nil {
		return
	}
	bus.Publish(TopicNotify, EventRecordChanged, encodeRecordChanged())
}
