package managercore

// networkwiring.go — 网络配置面的装配(naslo-cztn Phase 2;从
// cmd/nasd(已退役,naslo-mht4)/network_wiring.go 过渡复制,改包名,纪律说明随码保留)(naslo-dz8.1,internal/api/network.go
// 的 NetworkFacade 消费者小接口在本组合根闭合)。
//
// 装配形状:
//   - 观察面:internal/domain/network 的 ObserveNetwork(HostSource 源 =
//     executil 命令类 network.link.addr.show / network.route.show + 直读
//     /proc/net/dev;防火墙 ruleset 经 nas-helper 的固定只读动作读取,使
//     非 root nasd 不直接运行需要特权的 nft)。命令类在装配期以 DefaultTools 解析注册
//     (registerAndSealCommandClasses),缺 ip 的宿主上该类不注册、观察
//     如实 typed 拒绝(诚实缺席,不是运行时 PATH 劫持面)。
//   - Apply 执行腿(§10 已入文裁决):helper 动作族执行 iproute2 命令。
//     networkFacade.ApplyChanges 构造域 HelperApplier(Caller =
//     helper.NewClient(helperSocketPath,storage_wiring.go 的装配常量),
//     Source = 同一 HostSource 观察通道——每条动作后的强制重观察与
//     helper 的 spawn 结局共用一个证据世界);helper 不可达 = typed
//     DEPENDENCY_BLOCKED 诚实降级(域 apply.go)。nas-helper 侧缺 ip
//     工具时动作族不注册,呼叫得到 typed ACTION_UNKNOWN(诚实缺席)。
//   - 预览/应用每次现采集新鲜观察(决策输入过期是域 typed 拒绝的同族
//     纪律;观察是只读命令,无副作用;Applier 内部再做基线重验,见域
//     apply.go)。
//   - 远程修改安全流程(naslo-dz8.2,§10 逐字):apply 走域
//     RemoteChange 编排(预览门 → 保存恢复依据并安排限时回退 → 应用);
//     回退经 helper rollback 介质落在宿主 systemd transient timer
//     (network.rollback 三动作族),执行独立于 nasd 与 helper 存活。
//     台账落在数据目录 network/pending-rollback.json(重启后确认流与
//     对账的记忆)。确认与 pending 查询是同编排的两个动词。
//   - 投影零逻辑:域 Observation/ApplyPreview → api DTO 逐字段搬运,
//     时间 jsonx 定宽 UTC;计数器(/proc/net/dev 的 IfaceStats)不在 api
//     wire 形状里,投影如实不携带(network.go 的视图类型无该字段位)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"naslo/internal/api"
	"naslo/internal/domain/audit"
	"naslo/internal/domain/network"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// networkRollbackRoot 是回退产物目录(与 nas-helper 的 -rollback-root
// 缺省同源:helper.DefaultRollbackRoot——两侧拼写由同值编译期引用排除)。
const networkRollbackRoot = helper.DefaultRollbackRoot

// networkHelperActionCaller is the narrow helper call port used by the
// privileged firewall observation adapter.
type networkHelperActionCaller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// helperFirewallHostSource retains HostSource's IP, /proc and link detail
// readers, while routing nft ruleset reads through the root helper. nasd does
// not run nft under its own uid.
type helperFirewallHostSource struct {
	network.HostSource
	caller networkHelperActionCaller
}

// NftRuleset uses the helper's argument-free read action. An older helper or
// one without nft reports capability absence; it is not retried locally and
// never represented as an empty ruleset.
func (s helperFirewallHostSource) NftRuleset(ctx context.Context) (string, error) {
	if s.caller == nil {
		return "", errors.New("firewall: nftables observation capability unavailable")
	}
	raw, err := s.caller.Call(ctx, helper.ActionFwRulesetShow, helper.FwRulesetPayload{})
	if errs.Is(err, helper.CodeActionUnknown) {
		return "", errors.New("firewall: nftables observation capability unavailable")
	}
	if err != nil {
		return "", err
	}
	var result struct {
		Output *string `json:"output"`
	}
	if err := jsonx.DecodeStrict(raw, &result); err != nil {
		return "", fmt.Errorf("network: helper firewall result is invalid: %w", err)
	}
	if result.Output == nil {
		return "", errors.New("network: helper firewall result omitted the ruleset output")
	}
	return *result.Output, nil
}

func newNetworkObservationSource() helperFirewallHostSource {
	return helperFirewallHostSource{
		HostSource: network.HostSource{},
		caller:     helper.NewClient(helperSocketPath),
	}
}

// networkFacade 实现 api.NetworkFacade:观察/预览/应用/确认/未决回退的
// 消费者侧投影。orch 携带远程修改安全流程(构造期注入,nil 是装配事故)。
// db 是 network.apply 审计落账的控制库(naslo-2ea0:apply 链在域内没有
// 任何控制库事务——台账是数据目录文件——「审计骑业务事务」在该面结构上
// 不存在;落账是装配层的事后事实缝,sessionRevocationAuditor 同款)。
type networkFacade struct {
	orch *network.RemoteChange
	db   *sqlite.DB
}

// newNetworkFacade 装配网络面(安全流程端口在此闭合:执行腿 helper
// 客户端、定时回退 helper 介导、台账文件在数据目录)。
func newNetworkFacade(dataDir string, db *sqlite.DB) (networkFacade, error) {
	orch, err := newNetworkRemoteChange(dataDir)
	if err != nil {
		return networkFacade{}, err
	}
	return networkFacade{orch: orch, db: db}, nil
}

// newNetworkRemoteChange 构造远程修改安全流程(§10:回退必须独立于
// nasd 存活——宿主定时单元承载执行,本装配只做登记/撤销/查询)。台账
// 目录是 nasd 自己的数据目录之下(0700,与控制库同域),随装配创建。
func newNetworkRemoteChange(dataDir string) (*network.RemoteChange, error) {
	applier, err := newNetworkApplier()
	if err != nil {
		return nil, err
	}
	scheduler, err := network.NewHelperRollbackScheduler(helper.NewClient(helperSocketPath), networkRollbackRoot)
	if err != nil {
		return nil, err
	}
	stateDir := filepath.Join(dataDir, "network")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	records, err := network.NewFileRollbackRecordStore(filepath.Join(stateDir, "pending-rollback.json"))
	if err != nil {
		return nil, err
	}
	return network.NewRemoteChange(network.RemoteChangeDeps{
		Applier:     applier,
		Scheduler:   scheduler,
		Source:      newNetworkObservationSource(),
		Records:     records,
		ScriptPath:  func(digest string) string { return helper.RollbackScriptPath(networkRollbackRoot, digest) },
		OutcomePath: func(digest string) string { return helper.RollbackOutcomePath(networkRollbackRoot, digest) },
	})
}

func (networkFacade) Observe(ctx context.Context) (api.NetworkObservation, error) {
	obs, err := network.ObserveNetwork(ctx, newNetworkObservationSource())
	if err != nil {
		return api.NetworkObservation{}, err
	}
	return projectNetworkObservation(obs), nil
}

func (f networkFacade) PreviewChanges(ctx context.Context, intents []api.NetworkIntentSpec) (api.NetworkPreview, error) {
	obs, err := network.ObserveNetwork(ctx, newNetworkObservationSource())
	if err != nil {
		return api.NetworkPreview{}, err
	}
	preview, err := network.PreviewApply(obs, projectNetworkIntents(intents))
	if err != nil {
		return api.NetworkPreview{}, err
	}
	return projectNetworkPreview(preview), nil
}

// newNetworkApplier 构造网络执行腿(§10 裁决:helper 动作族执行
// iproute2 命令,每条动作后经既有观察通道重读真实状态结算)。Caller 是
// helper 客户端(构造零 IO;拨号失败在域侧折成 typed
// DEPENDENCY_BLOCKED),Source 与观察面同源(HostSource)——结算证据与
// 预览证据是同一个世界,不允许两套观察方言。
func newNetworkApplier() (network.Applier, error) {
	return network.NewHelperApplier(network.HelperApplierDeps{
		Caller: helper.NewClient(helperSocketPath),
		Source: newNetworkObservationSource(),
	})
}

// ApplyChanges 应用意图批。远程修改走安全流程编排(§10):预览门 →
// 保存恢复依据并安排限时回退(登记后复核在 pending)→ 应用;预检拒绝
// 是 NETWORK_APPLY_BLOCKED,依赖缺席是 typed DEPENDENCY_BLOCKED,词族
// 外是 NETWORK_REMOTE_FAMILY_UNSUPPORTED(信封里的 preview 由 api 面
// 自行渲染错误,本面不携带)。应用成功后落一条 network.apply 审计行
// (naslo-2ea0:actor=会话主体,target=plan digest;事后事实缝——审计
// 写失败 loudly 记日志,不吞也不伪装动作失败,sessionRevocationAuditor
// 同款)。
func (f networkFacade) ApplyChanges(ctx context.Context, intents []api.NetworkIntentSpec, confirm bool, actor string) (api.NetworkApplyResult, error) {
	receipt, err := f.orch.Apply(ctx, projectNetworkIntents(intents), confirm)
	if err != nil {
		return api.NetworkApplyResult{}, err
	}
	if err := recordNetworkApplyAudit(ctx, f.db, actor, receipt.PlanDigest, len(intents)); err != nil {
		log.Printf("nas-manager: network apply audit write failed (actor=%s digest=%s): %v",
			actor, receipt.PlanDigest, err)
	}
	rollback := &api.NetworkRollbackSchedule{
		PlanDigest:   receipt.PlanDigest,
		Deadline:     jsonx.FormatTime(receipt.Deadline),
		DelaySeconds: receipt.DelaySeconds,
		TimerUnit:    receipt.TimerUnit,
		ScriptPath:   receipt.ScriptPath,
		PartialNote:  receipt.PartialNote,
	}
	return api.NetworkApplyResult{
		PlanDigest: receipt.PlanDigest,
		AppliedAt:  jsonx.FormatTime(receipt.AppliedAt),
		Rollback:   rollback,
	}, nil
}

// ConfirmChange 确认动词(§10「用户从新地址确认」):按 digest 撤销定时
// 回退;结局三态逐字透传。
func (f networkFacade) ConfirmChange(ctx context.Context, planDigest string) (api.NetworkConfirmResult, error) {
	got, err := f.orch.Confirm(ctx, planDigest)
	if err != nil {
		return api.NetworkConfirmResult{}, err
	}
	return api.NetworkConfirmResult{
		PlanDigest: got.PlanDigest,
		Outcome:    got.Outcome,
		At:         jsonx.FormatTime(got.At),
	}, nil
}

// PendingChange 未决回退状态(惰性对账在域;nil = 无未决)。
func (f networkFacade) PendingChange(ctx context.Context) (*api.NetworkPendingRollback, error) {
	got, err := f.orch.Pending(ctx)
	if err != nil || got == nil {
		return nil, err
	}
	rec := got.Record
	out := &api.NetworkPendingRollback{
		State:       rec.State,
		PlanDigest:  rec.PlanDigest,
		TimerUnit:   rec.TimerUnit,
		ScriptPath:  rec.ScriptPath,
		Outcome:     rec.Outcome,
		PartialNote: rec.PartialNote,
	}
	if !rec.Deadline.IsZero() {
		out.Deadline = jsonx.FormatTime(rec.Deadline)
	}
	if rec.SettledAt != nil {
		out.SettledAt = jsonx.FormatTime(*rec.SettledAt)
	}
	if rec.State == network.RollbackStateScheduled {
		secs := got.SecondsRemaining
		out.SecondsRemaining = &secs
		tp := got.TimerPending
		out.TimerPending = &tp
	}
	return out, nil
}

// recordNetworkApplyAudit 在独立事务内落一条 network.apply 审计行
// (naslo-2ea0;动作词汇经 audit.AppendTx 白名单回底——cmd 装配层直接
// import audit 域,词汇单点在域,白名单外 typed 拒绝绝不落行)。actor
// 为空 = 无主体不发射(无主体无账,票面纪律 2)。调用方对返回错误只记
// 日志:宿主网络变更已发生,审计失败不得伪装成动作失败。
func recordNetworkApplyAudit(ctx context.Context, db *sqlite.DB, actor, planDigest string, intentCount int) error {
	if actor == "" {
		return nil
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source:  audit.SourceAPI,
			ActorID: actor,
			Action:  audit.ActionNetworkApply,
			Target:  planDigest,
			Result:  audit.ResultOK,
			Details: map[string]string{"intents": fmt.Sprint(intentCount)},
		})
	})
}

// projectNetworkIntents 是 api.NetworkIntentSpec → network.Intent 的逐字段
// 搬运(json 拼写一致——PlanDigest 决策锚的稳定契约;链路轴 mode/miimon/
// parent/vlanId/stp/mtu 同批携带,词形错位由域形状校验 typed 拒绝)。
func projectNetworkIntents(in []api.NetworkIntentSpec) []network.Intent {
	out := make([]network.Intent, len(in))
	for i, s := range in {
		out[i] = network.Intent{
			Kind: s.Kind, Link: s.Link, Addr: s.Addr,
			Dst: s.Dst, Via: s.Via, Dev: s.Dev, Metric: s.Metric,
			Mode: s.Mode, Miimon: s.Miimon,
			Parent: s.Parent, VlanID: s.VlanID, STP: s.STP,
			MTU:    s.MTU,
			RuleID: s.RuleID,
		}
		if s.Rule != nil {
			out[i].Rule = &network.FirewallRule{
				ID: s.Rule.ID, Direction: s.Rule.Direction,
				Action: s.Rule.Action, Proto: s.Rule.Proto,
				Port: s.Rule.Port, Source: s.Rule.Source,
				Dest: s.Rule.Dest, Comment: s.Rule.Comment,
			}
		}
	}
	return out
}

// projectNetworkObservation 是域 Observation → api.NetworkObservation 的
// 逐字段投影(Links/Routes nil 由 api 面 [] 化;SourceErrs 是覆盖缺口
// 清单,HaveLinkDetail/HaveNetworkd 是对应可选观察面的原始证据位,如实携带)。
func projectNetworkObservation(obs network.Observation) api.NetworkObservation {
	out := api.NetworkObservation{
		Coverage:       string(obs.Coverage),
		SourceErrs:     obs.SourceErrs,
		ObservedAt:     jsonx.FormatTime(obs.ObservedAt),
		HaveLinkDetail: obs.HaveLinkDetail,
		HaveNetworkd:   obs.HaveNetworkd,
	}
	if len(obs.SourceErrs) == 0 {
		out.SourceErrs = nil
	}
	out.Links = make([]api.NetworkLink, len(obs.Links))
	for i, l := range obs.Links {
		link := api.NetworkLink{
			Index: l.Index, Name: l.Name, Flags: l.Flags,
			State: l.OperState, MTU: l.MTU, Master: l.Master,
			LinkKind: l.LinkKind, MAC: l.MAC, AltNames: l.AltNames,
			DevKind:   l.DevKind,
			Addresses: make([]api.NetworkAddress, len(l.Addrs)),
		}
		if l.Detail != nil {
			link.Detail = &api.NetworkLinkDetail{
				BondMode:    l.Detail.BondMode,
				BondMiimon:  l.Detail.BondMiimon,
				BondPrimary: l.Detail.BondPrimary,
				VLANID:      l.Detail.VLANID,
				VLANProto:   l.Detail.VLANProto,
				BridgeSTP:   l.Detail.BridgeSTP,
			}
		}
		for j, a := range l.Addrs {
			link.Addresses[j] = api.NetworkAddress{
				Family: a.Family, CIDR: a.CIDR, Scope: a.Scope,
				Dynamic: a.Dynamic, Attrs: a.Attrs,
			}
		}
		out.Links[i] = link
	}
	out.Routes = make([]api.NetworkRoute, len(obs.Routes))
	for i, r := range obs.Routes {
		out.Routes[i] = api.NetworkRoute{
			Default: r.Default, Dst: r.Dst, Via: r.Via, Dev: r.Dev,
			Proto: r.Proto, Scope: r.Scope, Src: r.Src,
			Metric: r.Metric, LinkDown: r.LinkDown,
		}
	}
	return out
}

// projectNetworkPreview 是域 ApplyPreview → api.NetworkPreview 的逐字段
// 投影(拒绝 reason token 与存活路径逐字;空集由 api 面 [] 化)。
func projectNetworkPreview(p network.ApplyPreview) api.NetworkPreview {
	out := api.NetworkPreview{
		Intents:  make([]api.NetworkIntentVerdict, len(p.Intents)),
		Blocked:  p.Blocked,
		Refusals: p.Refusals,
		Survives: p.Survives,
	}
	for i, v := range p.Intents {
		out.Intents[i] = api.NetworkIntentVerdict{
			Index: v.Index, Kind: v.Kind, Status: v.Status,
			Reason: v.Reason, Message: v.Message,
		}
	}
	out.SurvivingPaths = make([]api.NetworkAdminPath, len(p.SurvivingPaths))
	for i, path := range p.SurvivingPaths {
		out.SurvivingPaths[i] = api.NetworkAdminPath{Link: path.Link, Addr: path.Addr}
	}
	return out
}
