package network

// RollbackScheduler 的 helper 介导实现(naslo-dz8.2):脚本内容随
// network.rollback.schedule payload 进 helper(内容词表门 + helper 受控
// 落盘,naslo-ktgq——nasd 对回退根零写通道),登记/撤销/查询走
// network.rollback.* 动作族(宿主 systemd transient timer;执行独立于
// nasd 与 helper 存活——见 internal/helper/actions_rollback.go 文件头的
// 实机钉测)。
//
// 写后必观察的端口契约在这里兑现:
//   - Schedule:rollback.schedule(helper 侧已证脚本可执行——内容过门且
//     落盘成功)→ rollback.query 证明在 pending——不能证明 = typed
//     拒绝,调用方(域编排)据此在应用前拒绝整个变更。
//   - Cancel:rollback.stop 的非零退出不读文本(「not loaded」exit 5
//     是观察到的终态)——紧随 rollback.query 结算:不在 pending = 已不
//     在(已触发/GC/从未登记),仍 pending = 撤销真的失败。

import (
	"context"
	"encoding/json"
	"os"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// HelperRollbackScheduler 实现 RollbackScheduler。
type HelperRollbackScheduler struct {
	caller ActionCaller
	root   string
}

// NewHelperRollbackScheduler 构造;缺端口/根的装配是部署事故,构造期
// 拒绝。
func NewHelperRollbackScheduler(caller ActionCaller, root string) (*HelperRollbackScheduler, error) {
	if caller == nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "network: rollback scheduler requires the helper command caller", "field", "Caller")
	}
	if root == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "network: rollback scheduler requires the artifact root", "field", "Root")
	}
	return &HelperRollbackScheduler{caller: caller, root: root}, nil
}

// Schedule 登记:脚本内容随 schedule payload 进 helper(naslo-ktgq:
// 内容过词表门后由 helper 受控写落盘——调用方对回退根零写通道,登记后
// 的脚本到触发前不可被改写),登记后 query 复核在 pending。
func (s *HelperRollbackScheduler) Schedule(ctx context.Context, digest string, delaySeconds int, script string) error {
	if _, err := s.caller.Call(ctx, helper.ActionRollbackSchedule, helper.RollbackSchedulePayload{
		Digest: digest, DelaySeconds: delaySeconds, Content: []byte(script),
	}); err != nil {
		return err
	}
	state, err := s.queryRaw(ctx, digest)
	if err != nil {
		return err
	}
	if !state.Pending {
		return errs.E(CodeApplyBlocked,
			"network: the rollback timer is not pending after scheduling (query is the settlement, not the systemd-run exit code)",
			"reason", ReasonRollbackScheduleUnconfirmed)
	}
	return nil
}

// Cancel 撤销:stop 的结局不凭 stderr 文本折叠,以 stop 的观察终态 +
// query 结算——stop exit 0 = 定时器在册且已停(wasPending=true,query
// 的「不再 pending」正是撤销成功的事实);stop 非零退出(已触发/已停/
// 从未登记的「not loaded」观察终态,exit 5)后 query 仍 pending = 撤销
// 真失败(typed);query 不在 pending = 本就不在(wasPending=false,非
// 失败)。永不读 stderr 文本(is8 ⑥:stderr 不是机器接口)。
func (s *HelperRollbackScheduler) Cancel(ctx context.Context, digest string) (bool, error) {
	_, stopErr := s.caller.Call(ctx, helper.ActionRollbackCancel, helper.RollbackDigestPayload{Digest: digest})
	if stopErr != nil && isDialFailure(stopErr) {
		return false, errs.E(errs.CodeDependencyBlocked,
			"network: nas-helper is unreachable; the rollback cancel cannot be dispatched: "+stopErr.Error(),
			"reason", ReasonHelperUnreachable)
	}
	state, err := s.queryRaw(ctx, digest)
	if err != nil {
		return false, err
	}
	if state.Pending {
		return true, errs.E(CodeApplyBlocked,
			"network: the rollback timer is still pending after the cancel; the re-observation, not the exit code, is the settlement",
			"reason", ReasonRollbackScheduleUnconfirmed)
	}
	return stopErr == nil, nil
}

// Query 只读查询定时单元。
func (s *HelperRollbackScheduler) Query(ctx context.Context, digest string) (TimerState, error) {
	return s.queryRaw(ctx, digest)
}

// queryRaw 发起 query 动作并投影。动作缺席(族未注册:宿主无 systemd
// 工具/未配根)= 依赖缺席 typed 上浮——远程变更在域编排处整体拒绝。
func (s *HelperRollbackScheduler) queryRaw(ctx context.Context, digest string) (TimerState, error) {
	res, err := s.caller.Call(ctx, helper.ActionRollbackQuery, helper.RollbackDigestPayload{Digest: digest})
	if err != nil {
		if isDialFailure(err) {
			return TimerState{}, errs.E(errs.CodeDependencyBlocked,
				"network: nas-helper is unreachable; the rollback timer cannot be observed: "+err.Error(),
				"reason", ReasonHelperUnreachable)
		}
		return TimerState{}, err
	}
	var state helper.RollbackTimerState
	if err := json.Unmarshal(res, &state); err != nil {
		return TimerState{}, errs.E(CodeObservationMalformed,
			"network: rollback timer query returned an unparsable result: "+err.Error())
	}
	return TimerState{Pending: state.Pending, SubState: state.SubState, LoadState: state.LoadState}, nil
}

// ReadOutcome 读结局标记(本机文件,与脚本同目录;缺失 = os.ErrNotExist
// 原样——调用方按「无标记」结算)。
func (s *HelperRollbackScheduler) ReadOutcome(digest string) (string, error) {
	raw, err := os.ReadFile(helper.RollbackOutcomePath(s.root, digest))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
