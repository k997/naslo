package operation

// 状态与分级词汇(architecture.md §9 最小充分集)。六态是方案表达,不是
// 通用状态机框架:每类任务的执行与证据留在自己的领域,本包只统一状态、
// 进度、取消、结果与可选恢复信息。
//
// 终态集是 succeeded|failed|cancelled。interrupted 是非终态——"结果不明,
// 等观察或用户":它保留占用(同目标围栏与冲突域都把它算作持有者),提供
// 重新观察入口,直到 Settle/取消才离开。每个状态都能指出谁终结它:
//
//	queued      → running(claim)/ cancelled(取消:能当场完成的就当场完成,
//	                不设 CANCELLING 中间态)/ interrupted(kind 未注册,
//	                永不能执行——liveness 缺口按结果不明封存)
//	running     → succeeded|failed(handler 终态)/ cancelled(取消请求被
//	                handler 观察到)/ queued(boot 恢复:证明未派发或安全
//	                续做,按声明恢复能力重排)/ interrupted(boot 清点:
//	                无法确定是否产生效果)
//	interrupted → succeeded|failed(重新观察结算)/ cancelled(显式放弃,
//	                释放占用)/ queued(按声明恢复能力重跑)
//
// 终态不可达出(succeeded|failed|cancelled 拒绝取消、拒绝复活)。

import "naslo/internal/events"

// State is one of the six §9 vocabulary words. The DDL CHECK in migration
// v004 pins the same set; the words are wire-visible.
type State string

const (
	StateQueued      State = "queued"
	StateRunning     State = "running"
	StateSucceeded   State = "succeeded"
	StateFailed      State = "failed"
	StateCancelled   State = "cancelled"
	StateInterrupted State = "interrupted"
)

// NonTerminalStates is every state boot reconciliation must account for
// (NX-0554: the boot enumeration must cover ALL non-terminal classes, not a
// hand-picked subset).
func NonTerminalStates() []State {
	return []State{StateQueued, StateRunning, StateInterrupted}
}

// Terminal reports whether s closes the operation. A terminal operation
// refuses cancel and confirm and never re-enters the machine.
func (s State) Terminal() bool {
	switch s {
	case StateSucceeded, StateFailed, StateCancelled:
		return true
	}
	return false
}

// transitionLegal is the machine the comments above pin. Writes go through
// guarded UPDATEs (state/revision CAS); this map is the readable statement
// of which moves exist at all.
var transitionLegal = map[State][]State{
	StateQueued:      {StateRunning, StateCancelled, StateInterrupted},
	StateRunning:     {StateSucceeded, StateFailed, StateCancelled, StateQueued, StateInterrupted},
	StateInterrupted: {StateSucceeded, StateFailed, StateCancelled, StateQueued},
}

// legalTransition reports whether from→to exists in the machine.
func legalTransition(from, to State) bool {
	for _, to2 := range transitionLegal[from] {
		if to2 == to {
			return true
		}
	}
	return false
}

// Danger is the hazard class of one operation (§9: 危险操作需要明确范围、
// 版本和用户确认;普通操作正常提交). Only two words: the graduated approval
// machinery of the old repo (multi-dimension plans, reauth fingerprints) was
// explicitly rejected — see docs/lessons/operations.md §8.
type Danger string

const (
	// DangerNormal submits straight to execution.
	DangerNormal Danger = "NORMAL"
	// DangerDangerous parks the operation in queued until Confirm is called;
	// the claim path refuses to dispatch it before that.
	DangerDangerous Danger = "DANGEROUS"
)

// ConfirmState tracks the confirmation fact. NORMAL operations carry
// NOT_REQUIRED for their whole life; DANGEROUS ones move PENDING → CONFIRMED
// exactly once, and the same change that records CONFIRMED drives execution
// (批准路径与执行路径同一变更落地 — the wiring-gap discipline).
type ConfirmState string

const (
	ConfirmNotRequired ConfirmState = "NOT_REQUIRED"
	ConfirmPending     ConfirmState = "PENDING"
	ConfirmConfirmed   ConfirmState = "CONFIRMED"
)

// Event topic and names. Consumers subscribe on TopicOperation; the payload
// of every event is the single-line JSON of EventPayload.
const (
	// TopicOperation is this package's channel on the event bus. Declared
	// here (the publisher owns its topic), not in a central registry.
	TopicOperation events.Topic = "operation"
	// EventNameChanged is published after every committed state transition.
	EventNameChanged = "operation.changed"
)

// EventPayload is the wire shape of one operation.changed event: a state
// change hint for refreshing clients, never a promise of replay.
type EventPayload struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Target        string `json:"target"`
	State         State  `json:"state"`
	ProgressDone  int64  `json:"progressDone"`
	ProgressTotal int64  `json:"progressTotal"`
	Revision      int64  `json:"revision"`
}
