package sharing

// events.go — 共享目录变更提示的发布词汇与发布缝(naslo-rc2 ②,照
// internal/api/events.go 的 files 词汇先例形状:topic 由使用方以常量声明
// ——internal/events 不设注册表;事件名发布方用常量;载荷发布方预编码,
// CanonicalJSON 恒单行)。语义边界(internal/events/doc.go、architecture.md
// §9):事件是提交后的状态变化提示、刷新信号,不是事实通道——不承诺回放,
// 客户端收到后重新读取有权限的状态(GET /api/v1/sharing/folders 的会话
// 授权视图),绝不把事件载荷当数据合并。
//
// # 词汇
//
//	topic  "sharing"(SSE 端点 internal/api/events.go 的固定投递通道之一;
//	       api 侧常量与侧字面量各自钉测——events 契约:topic 是使用方常量,
//	       无注册表,两侧以同字面量对齐)。
//	事件名(四词,对应 folder 的四类可观察变更):
//	  sharing.folder.created        创建(=导入既有目录)
//	  sharing.folder.updated        更新(隐藏两维未变的普通更新)
//	  sharing.folder.deleted        删除(Active → 墓碑)
//	  sharing.folder.hidden_changed 隐藏维度变更(ProtocolHidden/UIHidden
//	                                任一翻转;与 updated 互斥,一次成功
//	                                写只发一词——客户端动作相同:重读列表)
//	载荷:{"folderUid":"<uid>"}——最小提示。路径/名称等事实不进事件:消费
//	方重读授权列表获取,事件载荷携带更多只会诱导客户端跳过重读(事件不是
//	事实通道)。
//
// # 发布缝
//
// 写动词(CreateFolder/UpdateFolder/DeleteFolder)是包级函数,签名被域外
// 调用方冻结(internal/providers 验收竖切等),事件总线以变参选项注入:
// WithEvents(bus)。nil 总线 = 诚实缺席(ChangePublisher 先例):写照常
// 提交,不发提示——harness 与旧调用方零改动。发布点在写事务成功提交之后
// (提交后的状态变化提示);Publish 永不失败(events.Bus 契约),发布不
// 影响写动词的返回值。

import (
	"naslo/internal/events"
	"naslo/internal/jsonx"
)

// TopicSharing 是共享目录变更的事件通道(见文件头词汇注)。
const TopicSharing events.Topic = "sharing"

// 共享目录变更的 SSE 事件名(Event.Name 契约:发布方用常量,不含换行)。
const (
	EventFolderCreated       = "sharing.folder.created"
	EventFolderUpdated       = "sharing.folder.updated"
	EventFolderDeleted       = "sharing.folder.deleted"
	EventFolderHiddenChanged = "sharing.folder.hidden_changed"
)

// FolderChangeEvent 是共享目录变更事件的载荷形状(最小刷新提示,见文件头)。
type FolderChangeEvent struct {
	// FolderUID 是发生变更的 shared_folders 行 id。删除后该 uid 只剩墓碑
	// 行,消费方重读列表即得事实(名字保留、路径释放)。
	FolderUID string `json:"folderUid"`
}

// encodeFolderChange 预编码一条变更载荷(Event.Data 契约:发布方预编码、
// 发布后不得改写;CanonicalJSON 恒单行)。载荷只有一个 string 字段,编码
// 不可能失败;落到兜底分支是编码器不变量破坏——发空对象保持 SSE 帧形状,
// 绝不 panic 进请求路径(事件是刷新提示,不是事实通道;encodeFileChanged
// 同款裁决)。
func encodeFolderChange(folderUID string) []byte {
	b, err := jsonx.CanonicalJSON(FolderChangeEvent{FolderUID: folderUID})
	if err != nil {
		return []byte("{}")
	}
	return b
}

// FolderWriteOption 是共享目录写动词的可选装配缝(变参,既有调用方零改动;
// 现仅承载事件总线)。零值 = 不发布。
type FolderWriteOption func(*folderWriteOpts)

type folderWriteOpts struct {
	bus *events.Bus
}

// WithEvents 把进程事件总线交给写动词:提交成功后按变更种类发布一词
// (词汇见文件头)。nil 总线 = 诚实缺席,写照常提交、不发提示。
func WithEvents(bus *events.Bus) FolderWriteOption {
	return func(o *folderWriteOpts) { o.bus = bus }
}

// optsWithEvents 折叠变参选项(调用方至多传一个 WithEvents;多传时后一个
// 覆盖前一个——选项语义,不是错误)。
func optsWithEvents(opts []FolderWriteOption) folderWriteOpts {
	var o folderWriteOpts
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	return o
}

// publishFolderChange 在写事务成功提交后发布一词,nil 总线是诚实缺席。
// Publish 永不失败也永不阻塞(events.Bus 契约),本函数无返回值——事件是
// 提示,不是第二事实源。
func publishFolderChange(bus *events.Bus, eventName, folderUID string) {
	if bus == nil {
		return
	}
	bus.Publish(TopicSharing, eventName, encodeFolderChange(folderUID))
}
