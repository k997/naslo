package api

// files_batch_events.go — Operation 承载写动词(files.copy/move/delete 批,
// 含跨根 move 的 202 腿)终态的 files.changed 发布(naslo-nro6f,裁决源
// naslo-3ejxi)。
//
// 终态观察缝核查结论(裁决 3 的「先核」):Operation 的终态迁移唯一发布
// 点是框架自身的总线广播——internal/operation/runner.go 的 land/publish
// 在每次提交终态写入后向 TopicOperation 发一条 operation.changed
// (EventPayload:操作 uid/kind/state/进度/revision);SSE 出口不服务该
// 通道(serveEvents 固定四产品通道),api/operations.go 的读面没有终态
// 观察钩。因此本观察者订阅 TopicOperation 的 operation.changed,发布挂
// 在终态迁移处——框架的终态集是 succeeded/failed/cancelled(§9:
// interrupted 是非终态,「结果不明,等观察或用户」;它的结算迁移会再次
// 到达本观察者,发布不在结果不明的行上发生)。
//
// 逐项证据语义(裁决钉死):终态后按 file_op_items 逐项证据对 DONE
// (SUCCEEDED 项)与 UNRESOLVED(UNCERTAIN 项——效果可见而归因未决,发布
// 窗口同款)项的受影响目录去重,每目录一帧;FAILED 项零贡献,全败(零
// DONE/UNRESOLVED 项)无帧。受影响目录按 kind:
//
//	files.copy    目标父目录(DstRootID, parentRelDir(DstRel))
//	files.move    源父目录 + 目标父目录(源 + 目标各一帧)
//	files.delete  源父目录(SrcRootID, parentRelDir(SrcRel))
//
// 目录源树腿在受理期展开为单 item(域 files 契约:调用方看到的仍是一个
// item),帧落在树根的父目录——逐项证据只承载 item 级路径事实。
//
// 词汇纪律(events 契约「topic 是使用方常量、无注册表」,sharing 先例):
// 本文件持有 operation 通道的 wire 字面量,不 import internal/operation
// (operations.go/trash.go 的依赖方向纪律:api 不 import 域与 operation
// 框架;载荷形状由己方测试钉住 golden JSON,形状漂移按「不可解码 = 跳过
// 不发」诚实降级——事件只是提示,周期扫描仍是漏项的权威修复腿)。证据
// 读取经 FilesBatchEvidence 消费者小接口(装配在域 Ledger 之上实现,
// typed 拒绝逐字);证据通道失效同样跳过不发,绝不发臆造帧。
//
// 观察者自身是尽力而为的消费者:消费在自有 goroutine(总线 fan-out 只做
// 互斥量内的入队,慢观察者被总线按溢出毒化拆订——绝不阻塞发布方);毒化
// /关闭后循环退出,错过的终态由周期扫描与客户端既有轮询兜底。

import (
	"context"
	"encoding/json"
	"log"

	"naslo/internal/errs"
	"naslo/internal/events"
)

// operation 通道的 wire 字面量(与 internal/operation/state.go 的
// TopicOperation/EventNameChanged、§9 终态集逐字一致;两侧各由己方测试
// 钉住,events 契约)。
const (
	topicOperationWire         events.Topic = "operation"
	operationChangedEventName  string       = "operation.changed"
	operationStateSucceededStr string       = "succeeded"
	operationStateFailedStr    string       = "failed"
	operationStateCancelledStr string       = "cancelled"
)

// file_op_items 状态列词汇(迁移 v011;与域 files 的 StateDone/
// StateUnresolved 字面量一致,使用方常量契约):DONE = 已证实生效,
// UNRESOLVED = 效果可见而归因未决。只有这两类对目录列举构成变化事实。
const (
	filesItemStateDone       = "DONE"
	filesItemStateUnresolved = "UNRESOLVED"
)

// operationChangedPayload 是 operation.changed 载荷的消费侧镜像
// (internal/operation/state.go EventPayload 的 wire 形状;本文件只消费
// id/kind/state 三字段)。
type operationChangedPayload struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	State string `json:"state"`
}

// FilesBatchItemEvidence is one file_op_items evidence row's transport
// projection (the assembly maps the operation onto its batch uid and
// projects the domain ledger records; api 是公共设施不 import 域).
type FilesBatchItemEvidence struct {
	// OpKind 是批 kind(files.copy/files.move/files.delete 的 wire 词汇)。
	OpKind string
	// SrcRootID/SrcRel 与 DstRootID/DstRel 是受理时冻结的路径事实
	// (delete 只有源,根是 spc-* Storage 空间 UID)。
	SrcRootID string
	SrcRel    string
	DstRootID string
	DstRel    string
	// State 是证据行的状态词汇(PENDING/STAGED/DEST_DURABLE/DELETE_PENDING/
	// DONE/FAILED/UNRESOLVED)。
	State string
}

// FilesBatchEvidence is the consumer-side view of the files batch evidence
// column (file_op_items)。装配在 internal/domain/files 的 Ledger 之上实现
// (操作行 → params $.batchUid → 证据列投影);typed 拒绝逐字透传。
type FilesBatchEvidence interface {
	// ItemsOfOperation resolves one operation's evidence rows in frozen
	// order. An unknown operation answers typed NOT_FOUND verbatim.
	ItemsOfOperation(ctx context.Context, operationUID string) ([]FilesBatchItemEvidence, error)
}

// FilesBatchChangeDeps 是终态观察者的注入面。Bus、Events 与 Evidence
// 必填(构造期 fail-closed:接线了发布缝却接不出证据列的观察者不允许
// 存在——那会静默丢掉全部批终态帧)。
type FilesBatchChangeDeps struct {
	// Bus 是事件源(operation.changed 的发布方)。
	Bus *events.Bus
	// Events 是 files.changed 发布缝(与 FilesDeps.Events 同一接口)。
	Events ChangePublisher
	// Evidence 是逐项证据面。
	Evidence FilesBatchEvidence
	// Buffer 是订阅队列上界(0 = 总线缺省)。观察者是慢消费者宽容设计:
	// 溢出由总线毒化拆订(诚实降级),绝不阻塞发布方。
	Buffer int
}

// FilesBatchChangeNotifier observes the operation framework's terminal
// transitions and publishes one deduped files.changed frame per affected
// directory. Run consumes until the subscription closes or ctx is done.
type FilesBatchChangeNotifier struct {
	sub      *events.Subscription
	events   ChangePublisher
	evidence FilesBatchEvidence
}

// NewFilesBatchChangeNotifier subscribes the notifier to the operation
// channel. Construction fails typed when any dependency is missing.
func NewFilesBatchChangeNotifier(deps FilesBatchChangeDeps) (*FilesBatchChangeNotifier, error) {
	if deps.Bus == nil {
		return nil, errs.E(errs.CodeInternal, "api: files batch change notifier requires a bus")
	}
	if deps.Events == nil {
		return nil, errs.E(errs.CodeInternal, "api: files batch change notifier requires a change publisher")
	}
	if deps.Evidence == nil {
		return nil, errs.E(errs.CodeInternal, "api: files batch change notifier requires a batch evidence face")
	}
	sub, err := deps.Bus.Subscribe(events.SubOptions{
		Topics: []events.Topic{topicOperationWire},
		Buffer: deps.Buffer,
	})
	if err != nil {
		return nil, err
	}
	return &FilesBatchChangeNotifier{sub: sub, events: deps.Events, evidence: deps.Evidence}, nil
}

// Run consumes deliveries until the subscription closes (poison/bus close)
// or ctx is done; it then closes the subscription and returns. Blocking
// work (the evidence read) happens here, on the notifier's own goroutine —
// never on the bus mutex.
func (n *FilesBatchChangeNotifier) Run(ctx context.Context) {
	defer n.sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case d, ok := <-n.sub.Deliveries():
			if !ok {
				return // 终态 resync 之后的收尾闭包:诚实退出,错过的帧由周期扫描兜底
			}
			if d.Kind != events.DeliveryEvent {
				continue // DeliveryResync:通道随后的 close 由下一轮 !ok 收敛
			}
			n.observe(d.Event)
		}
	}
}

// observe judges one bus event: only operation.changed terminal migrations
// of the files batch kinds reach the evidence read and the publish leg.
func (n *FilesBatchChangeNotifier) observe(ev events.Event) {
	if ev.Name != operationChangedEventName {
		return
	}
	var p operationChangedPayload
	if err := json.Unmarshal(ev.Data, &p); err != nil {
		// 载荷形状漂移 = 发布方契约破坏:跳过不发(臆造目录比少一条提示
		// 更糟),服务端日志留痕。
		log.Printf("api/files-batch-events: operation.changed payload is not decodable (seq %d): %v", ev.Seq, err)
		return
	}
	switch p.Kind {
	case FilesKindCopy, FilesKindMove, FilesKindDelete:
	default:
		return // files.trash.purge 不发(回收站命名空间不可浏览);其余 kind 不是本缝的事实
	}
	switch p.State {
	case operationStateSucceededStr, operationStateFailedStr, operationStateCancelledStr:
	default:
		return // 只在终态发布(§9:queued/running 进度与 interrupted 结果不明都不是目录变化证据)
	}
	items, err := n.evidence.ItemsOfOperation(context.Background(), p.ID)
	if err != nil {
		// 证据通道失效:跳过不发(诚实降级),绝不用半份证据猜目录。
		log.Printf("api/files-batch-events: evidence read for %s (%s) failed, no change hint: %v", p.ID, p.Kind, err)
		return
	}
	publishChangedDirs(n.events, affectedDirsOfItems(items))
}

// affectedDirsOfItems folds one operation's evidence rows into its affected
// directories: DONE/UNRESOLVED items contribute, FAILED items contribute
// nothing (全败无帧);the result is deduped in first-seen order (每目录一
// 帧,单操作节流)。An empty path fact on a contributing row is a contract
// break for THAT leg and is skipped, never guessed.
func affectedDirsOfItems(items []FilesBatchItemEvidence) []changedPath {
	out := []changedPath{}
	seen := make(map[changedPath]struct{}, len(items))
	add := func(rootID, rel string) {
		if d, ok := changedDirOf(rootID, rel); ok {
			if _, dup := seen[d]; !dup {
				seen[d] = struct{}{}
				out = append(out, d)
			}
		}
	}
	for _, it := range items {
		switch it.State {
		case filesItemStateDone, filesItemStateUnresolved:
		default:
			continue // FAILED/PENDING 等中间态不构成已发生的目录变化
		}
		switch it.OpKind {
		case FilesKindCopy:
			add(it.DstRootID, it.DstRel)
		case FilesKindMove:
			add(it.SrcRootID, it.SrcRel)
			add(it.DstRootID, it.DstRel)
		case FilesKindDelete:
			add(it.SrcRootID, it.SrcRel)
		}
	}
	return out
}
