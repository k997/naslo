package assembly

// sharing.go — 共享目录面的域 → api 投影(naslo-qko 收敛,cmd/nasd(已退役,naslo-mht4)/
// surfaces.go 与 cmd/nasd-e2e/storage_sharing_adapters.go 的成片复制在此
// 同源)。投影纪律:typed 拒绝逐字透传,域"未记录"不化妆。
//
// binding 启停动词的协议渲染腿按协议分派(naslo-c0x3,不是复制每协议一
// 份逻辑):生产装配注入 SMB 与 SFTP/FTP 渲染腿(naslo-lzw/naslo-gdd;
// §5.2「绑定启停:域事实切换之后立即驱动渲染路径」——登记身份闸 → 控
// 制库事实 → 渲染 → ExpectedDigest 基线上的 Apply → 写后观察,回执归一
// 三态),harness 不注入任何腿(nil)= 启停只落域事实——诚实缺席,不是
// 降级。腿表没有的协议在启停动词 typed 拒绝(禁静默不服务)。

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"naslo/internal/api"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// BindingApplyState 是启停渲染腿回执的归一三态(naslo-c0x3;域间零
// import——字面与 smb.ControlState / ftpsftp.ApplyState 对齐的纪律同
// drain 缝 revocation.go:映射单点在装配投影,词汇外状态降格 unknown,
// fail-closed):
//
//	ApplyServed  协议面已收敛到本次启停后的代际(SMB:reload 送达 + 观察
//	             全正;SFTP/FTP:渲染代际已落盘并读回复核——运行中实例
//	             的换代归宿主监督域,滞后由 Lagged 如实并行标注)。
//	ApplyFailed  确证未生效(reload 确证失败/观察确证负;事实已落库,
//	             typed 错误携带成因)。
//	ApplyUnknown 结局不可观察(只重观察,永不盲重试)。
type BindingApplyState string

const (
	ApplyServed  BindingApplyState = "served"
	ApplyFailed  BindingApplyState = "failed"
	ApplyUnknown BindingApplyState = "unknown"
)

// BindingApplyReceipt 是一次启停渲染腿的归一回执。Lagged 是滞后标注
// (§4.3「配置已提交」不谎报「变更已生效」):SFTP/FTP 无配置热加载
// (实测钉死)——渲染代际已落盘核验,运行中实例在宿主监督重启前继续
// 服务旧代际;与 SMB 即时收敛的不对称如实并行,既不折进 served 的谎,
// 也不折成 failed 的谎。
type BindingApplyReceipt struct {
	State  BindingApplyState
	Lagged bool
	Detail string
	Err    error
}

// BindingApplier 是一条协议腿:binding 启停后该协议面的渲染+Apply 生产
// 链(消费者侧小接口,按协议分派——naslo-c0x3;§5.2「域事实切换之后
// 立即驱动渲染路径」对每个有装配面的协议成立,而不是只对 SMB)。
type BindingApplier interface {
	// Protocol 是本腿服务的协议 token(binding.Protocol 落库大写归一的
	// 同一字面)。装配按它分派:腿表没有的协议不进任何腿。
	Protocol() string
	// Reconcile 重渲染本协议面(控制库事实 → 渲染 → 基线缝 Apply → 写后
	// 观察),归一三态回执。typed error 只表达「动词被拒绝、零副作用」
	// (输入形状/授权/能力缺席),由启停动词上抛——回执与错误不互相
	// 冒充。
	Reconcile(ctx context.Context) (BindingApplyReceipt, error)
}

// BindingMutationPreflighter is implemented by file-backed protocol legs
// that retain a confirmed managed-config fingerprint. The check runs before
// the binding row is changed; Reconcile repeats it under the provider lock to
// catch a shell edit that races this preflight.
type BindingMutationPreflighter interface {
	PreflightBindingMutation(ctx context.Context) error
}

// BindingRenderPreflighter is implemented by protocol legs that can predict
// the renderer's deterministic rejection for a prospective binding mutation
// with a zero-side-effect dry-run of their pure render chain (render input
// assembly + render, control-library reads only, no host touch). It runs next
// to the fingerprint preflight on the create/enable faces (naslo-1jq9): a
// binding whose landing would make the protocol's whole render input
// unrenderable (a ConfigJSON key outside the protocol's closed key table, a
// folder whose space carries no backend binding row, an export with zero
// client restrictions) is refused typed before any domain fact is written —
// otherwise it lands Enabled and poisons every later render of that protocol
// until an operator locates and disables it by hand.
//
// Contract: folder is the binding's folder row; b carries the facts the row
// will hold after the write (create hands the normalized spec with Status
// empty — the binding is not yet on record; enable hands the current row with
// its current status). The dry-run may also fail when the protocol face is
// ALREADY unrenderable through some other binding: the create/enable would
// land a fact no render can serve, so it is refused fail-closed with the
// existing damage named in the error. The dry-run is advisory only in timing:
// Reconcile re-runs the whole chain after the domain write under the provider
// lock, so a racing mutation changes outcomes, not guarantees. disable never
// consults it — withdrawing render surface cannot introduce renderer
// rejection.
type BindingRenderPreflighter interface {
	PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error
}

// SharingSurface 实现 api.SharingSurface:域 internal/domain/sharing 的
// 动词逐字透传(typed 拒绝零改写),行结构与告警投影为 api DTO(逐字段
// 搬运)。Config 投影纪律:域"未记录"是空串——json.RawMessage 只在非空
// 时携带,空串进 RawMessage 会渲染成非法 JSON 字面量(空串不是 JSON 值),
// 响应编码 500;缺席就是缺席(omitempty)。
type SharingSurface struct {
	DB *sqlite.DB
	// Appliers 是按协议分派的 binding 启停渲染腿(naslo-c0x3;生产装配
	// 注入 SMB 与 SFTP/FTP 腿,cmd/nasd(已退役,naslo-mht4)/sharingbindlegs_wiring.go)。
	// nil = 本装配声明没有任何协议面(启停只落域事实的诚实缺席,e2e
	// harness);非空时,腿表没有的协议在启停动词 typed 拒绝(装配声明
	// 了协议面而该协议不在其中——渲染腿缺席不是「落了事实就算数」,禁
	// 静默不服务)。
	Appliers []BindingApplier
	// Bus 是进程事件总线(naslo-rc2 ②):folder 写动词提交成功后的变更
	// 提示经它发布(sharing.WithEvents)。nil = 诚实缺席——写照常提交,
	// 不发提示(e2e harness 无总线的诚实形态)。
	Bus *events.Bus
	// Drainers 是按协议分派的协议撤权终止腿(naslo-allv;§6.1 删除
	// binding 的会话终止半边,sharing.RevokeBinding 消费)。nil 表或表
	// 中无该协议 = 腿缺席,域按 unknown 回执如实陈述(腿缺席不是降级,
	// 也不是删除被拒的理由——§6.1「不能证明旧连接失效时报告范围与状
	// 态」)。生产装配注入 SMB 腿(cmd/nasd(已退役,naslo-mht4)/sharingdrain_wiring.go)。
	Drainers []sharing.ShareDrainer
	// ProtocolInstanceKinds 把协议 token 映射到服务它的 Provider 类别词
	// (naslo-allv;最后 binding 移除的 §5.2 实例处置评估需要从登记簿找
	// 到实例行)。映射单一事实源在 cmd/nasd 装配(与渲染腿表同处组合);
	// 缺词 = 本装配对该协议没有登记实例面,处置评估如实陈述缺席。
	ProtocolInstanceKinds map[string]string
}

// DeleteBinding 是 binding 移除的装配实现(naslo-allv;§5.2「停用或删除
// binding 只处理其协议资源」+§6.1 会话终止半边):域 RevokeBinding 先
// 协议腿(撤权终止,腿缺席/不配/被拒按 unknown 回执如实)后行移除
// (DeleteBinding 的 CAS 语义;NOT_FOUND/版本竞态逐字透传),成功后该
// 协议的渲染腿在场时立即驱动生产渲染路径(share 段从协议面实际消失,
// 与启停动词同链——「行删了但配置还服务」是 fail-open,禁)。
//
// 重连窗口收口(naslo-jchs):先断后删的首 drain 发生在旧 share 段与
// valid users 仍现行时,断开的客户端可在删行→重渲染完成的结构性窗口内
// 按旧准入规则重连成功。渲染 settled served 之后本面再执行恰好一次有界
// drain 收口该窗口(DrainBindingShares 逐条三态纪律复用;只此一次,仍
// 连着/不可观察 → 回执如实,永不盲重发);渲染未 settled、渲染腿或
// drain 腿缺席时收口不可达,回执 Detail 明确声明窗口范围,不谎称收口
// (§6.1「不能证明旧连接失效时报告范围与状态」)。
//
// 回执携带 drain 三态(有收口时是收口后的最新观察)与最后 binding 场
// 景的 §5.2 实例处置评估(NAS-created 默认保留实例 / External 仅移除引
// 用保留外部实例——两分支都不自动产生停止或删除授权,处置是陈述不是动
// 作)。
//
// 错误面:域 typed 拒绝(版本竞态/NOT_FOUND)零副作用透传;窄窗竞态
// (drain 副作用已发生、行移除未完成)如实按错误结算——binding 行仍可
// 读,重试按 RevokeBinding 设计重新走先断后删;渲染腿失败以 typed 错
// 误随行上抛(行已移除的事实不回滚,调用方重读)。
func (s SharingSurface) DeleteBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (api.SharingBindingDeleteView, error) {
	// binding 归属是路径事实(toggleBinding 同裁决):跨 folder 的
	// bindingUid 按不存在处理(typed NOT_FOUND),不泄漏其它 folder 的行。
	cur, err := sharing.GetBinding(ctx, s.DB, bindingUID)
	if err != nil {
		return api.SharingBindingDeleteView{}, err
	}
	if cur.FolderUID != folderUID {
		return api.SharingBindingDeleteView{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("share binding %s is not attached to shared folder %s", bindingUID, folderUID),
			"bindingUid", bindingUID, "folderUid", folderUID)
	}
	// 预检先于域写(toggleBinding 同裁决):文件基线协议腿在移除行之前
	// 重验指纹,外部漂移零副作用拒绝。
	if leg := s.legFor(cur.Protocol); leg != nil {
		if preflight, ok := leg.(BindingMutationPreflighter); ok {
			if err := preflight.PreflightBindingMutation(ctx); err != nil {
				return api.SharingBindingDeleteView{}, err
			}
		}
	}
	receipt, err := sharing.RevokeBinding(ctx, s.DB, s.drainerFor(cur.Protocol), bindingUID, expectedVersion)
	if err != nil {
		return api.SharingBindingDeleteView{}, err
	}
	out := api.SharingBindingDeleteView{
		BindingUID: bindingUID,
		FolderUID:  folderUID,
		Drain:      projectSharingDrain(receipt),
	}
	// 域事实(行移除)落库后立即驱动该协议渲染腿(naslo-75dv 同链):
	// 不驱动 = share 段留在协议面继续服务已删除的 binding。回执三态
	// 如实上抛——行移除不回滚;渲染未 settled served 时重连窗口未关,
	// 回执声明范围(下述窗口注记)。
	renderSettled := false
	if leg := s.legFor(cur.Protocol); leg != nil {
		if rerr := driveBindingLeg(ctx, leg, bindingUID, cur.Protocol); rerr != nil {
			out.Drain.Detail = appendDrainNote(out.Drain.Detail,
				fmt.Sprintf("the protocol re-render did not settle served, so the deleted share's old admission rules may still be current: a disconnected client can reconnect until a later render converges — the reconnect window is open, re-observe before asserting the share closed (%v)", rerr))
			out.LastBindingDisposition, _ = s.lastBindingDisposition(ctx, cur.Protocol)
			return out, rerr
		}
		renderSettled = true
	} else {
		out.Drain.Detail = appendDrainNote(out.Drain.Detail,
			fmt.Sprintf("no render leg is wired for protocol %s in this assembly, so the share segment was not re-rendered by this deletion and the reconnect window is not closed here", cur.Protocol))
	}
	// 收口 drain(naslo-jchs):渲染已 settled served(share 段/valid
	// users 已从协议面撤下)后,恰好一次有界 drain 终止窗口内按旧准入重
	// 连的树连接;回执切换为收口后的最新观察。腿缺席/收口不可观察 → 首
	// 回执如实保留并声明窗口未被本面收口。
	if renderSettled {
		if drainer := s.drainerFor(cur.Protocol); drainer != nil {
			seconds, derr := sharing.DrainBindingShares(ctx, drainer, []sharing.Binding{cur})
			if derr != nil {
				out.Drain.Detail = appendDrainNote(out.Drain.Detail,
					fmt.Sprintf("the post-render bounded drain could not run: %v; the reconnect window opened by the first drain is not proven closed — re-observe", derr))
			} else if len(seconds) == 1 {
				sec := seconds[0]
				sec.Detail = appendDrainNote(sec.Detail,
					"a bounded second drain ran after the re-render settled served, closing the reconnect window left open by the first drain (it executed while the deleted share's old admission rules were still in force)")
				out.Drain = projectSharingDrain(sec)
			}
		} else {
			out.Drain.Detail = appendDrainNote(out.Drain.Detail,
				"no drain leg is wired for this protocol in this assembly, so the post-render bounded drain could not run; the reconnect window opened by the first drain is not proven closed — re-observe")
		}
	}
	if out.LastBindingDisposition, err = s.lastBindingDisposition(ctx, cur.Protocol); err != nil {
		return out, err
	}
	return out, nil
}

// appendDrainNote 拼接回执 Detail 的窗口范围注记段(空段跳过;域内
// joinDetail 同款,装配侧单点)。
func appendDrainNote(detail, note string) string {
	switch {
	case detail == "":
		return note
	default:
		return detail + "; " + note
	}
}

// lastBindingDisposition 评估 §5.2 的「删除最后一个 binding」实例处置:
// 该协议已无任何 binding 时返回处置评估(NAS-created → instance-retained,
// External → reference-removed,逐登记行陈述;两分支都不产生停止/删除
// 授权);仍有 binding 时返回 nil(实例处置无从谈起,omitted ≠ 评估过
// 为空)。协议→Provider 类别词缺席 = 本装配对该协议没有登记实例面,
// 如实陈述(诚实缺席,不是「无处置」的谎)。
func (s SharingSurface) lastBindingDisposition(ctx context.Context, protocol string) (*api.SharingLastBindingDispositionView, error) {
	folders, err := sharing.ListFolders(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	remaining := 0
	for _, f := range folders {
		bindings, err := sharing.ListBindings(ctx, s.DB, f.UID)
		if err != nil {
			return nil, err
		}
		for _, b := range bindings {
			if b.Protocol == protocol {
				remaining++
			}
		}
	}
	if remaining > 0 {
		return nil, nil
	}
	kind := s.ProtocolInstanceKinds[protocol]
	out := &api.SharingLastBindingDispositionView{
		Protocol:     protocol,
		ProviderKind: kind,
		Instances:    []api.SharingInstanceDispositionItem{},
	}
	if kind == "" {
		out.Detail = fmt.Sprintf("this assembly wires no registered instance face for protocol %s; removing the reference is the whole effect of the deletion", protocol)
		return out, nil
	}
	regs, err := instance.List(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	for _, r := range regs {
		if r.Provider != kind {
			continue
		}
		item := api.SharingInstanceDispositionItem{
			InstanceUID: r.UID,
			Provider:    r.Provider,
			Creation:    string(r.Creation),
		}
		switch r.Creation {
		case instance.CreationNASCreated:
			item.Disposition = "instance-retained"
			item.Detail = "the last binding of this protocol is removed; the NAS-created instance is retained by default and no stop or cleanup authorization is generated (cleanup waits on an explicit user-confirmed verb)"
		case instance.CreationExternal:
			item.Disposition = "reference-removed"
			item.Detail = "the NAS reference leaves with the binding and the management relationship ends; the external instance itself is retained (import or ending management is not deletion authorization)"
		default:
			// 登记面 CHECK/validate 把 Creation 封闭在两词;词汇外值不
			// 猜处置(fail-closed),如实降格 unknown 并携带原词。
			item.Disposition = "unknown"
			item.Detail = fmt.Sprintf("the registered instance carries creation %q outside the disposition vocabulary; no disposition is asserted", string(r.Creation))
		}
		out.Instances = append(out.Instances, item)
	}
	if len(out.Instances) == 0 {
		out.Detail = fmt.Sprintf("no registered instance of kind %s is on record; the reference removal is the whole effect of the deletion", kind)
	}
	return out, nil
}

// drainerFor 返回该协议的撤权终止腿(表 nil 或无此协议 = nil;域对 nil
// 腿按 unknown 回执如实陈述,缺席不是删除被拒的理由)。
func (s SharingSurface) drainerFor(protocol string) sharing.ShareDrainer {
	for _, d := range s.Drainers {
		if d.Protocol() == protocol {
			return d
		}
	}
	return nil
}

// projectSharingDrain 是域 drain 回执 → API 投影的逐字段搬运(三态词汇
// 域内封闭,字面透传;Detail 逐字,不折叠成因)。
func projectSharingDrain(r sharing.ShareDrainReceipt) api.SharingDrainView {
	return api.SharingDrainView{State: string(r.State), Share: r.Share, Detail: r.Detail}
}

func (s SharingSurface) ListFolders(ctx context.Context) ([]api.SharingFolderView, error) {
	rows, err := sharing.ListFolders(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	out := make([]api.SharingFolderView, len(rows))
	for i, r := range rows {
		out[i] = projectSharingFolder(r)
	}
	return out, nil
}

func (s SharingSurface) GetFolder(ctx context.Context, uid string) (api.SharingFolderView, error) {
	r, err := sharing.GetFolder(ctx, s.DB, uid)
	if err != nil {
		return api.SharingFolderView{}, err
	}
	return projectSharingFolder(r), nil
}

func (s SharingSurface) CreateFolder(ctx context.Context, in api.SharingFolderCreate) (api.SharingFolderView, error) {
	r, err := sharing.CreateFolder(ctx, s.DB, sharing.FolderSpec{
		Name:           in.Name,
		SpaceUID:       in.SpaceUID,
		Path:           in.Path,
		ReadOnly:       in.ReadOnly,
		ProtocolHidden: in.ProtocolHidden,
		UIHidden:       in.UIHidden,
	}, sharing.WithEvents(s.Bus))
	if err != nil {
		return api.SharingFolderView{}, err
	}
	return projectSharingFolder(r), nil
}

func (s SharingSurface) DeleteFolder(ctx context.Context, uid string, expectedVersion int64, actor string) error {
	return sharing.DeleteFolder(ctx, s.DB, uid, expectedVersion, actor, sharing.WithEvents(s.Bus))
}

// UpdateFolder 是 folder 更新的装配实现(naslo-75dv):PUT 全量替换的
// 渲染输入(Path/ReadOnly/ProtocolHidden)发生变化时,域事实落库之后
// 驱动该 folder 全部 Enabled binding 的协议渲染腿(与 binding 启停
// 同形的「域事实 → 渲染 → Apply → 写后观察」链;§4.3 配置已提交不谎报
// 变更已生效,域事实绝不回滚)。渲染输入未变化(仅 Name/UIHidden)时
// 不触碰协议面——重渲染无变化也要走 Apply/reload,纯改名不应扩大写面。
// 腿表 nil(harness 诚实缺席)= 只落域事实,零腿调用。
func (s SharingSurface) UpdateFolder(ctx context.Context, uid string, expectedVersion int64, in api.SharingFolderUpdate) (api.SharingFolderView, error) {
	old, err := sharing.GetFolder(ctx, s.DB, uid)
	if err != nil {
		return api.SharingFolderView{}, err
	}
	renderInputsChanged := in.Path != old.Path || in.ReadOnly != old.ReadOnly || in.ProtocolHidden != old.ProtocolHidden
	// 受影响腿 = 该 folder 上 Enabled 且本装配有腿的协议(按协议去重:
	// 腿渲染的是整个协议面,两条同协议 binding 不重复驱动)。Disabled
	// binding 不被服务,没有可收敛的渲染面。
	var legs []BindingApplier
	if renderInputsChanged && s.Appliers != nil {
		bindings, err := sharing.ListBindings(ctx, s.DB, uid)
		if err != nil {
			return api.SharingFolderView{}, err
		}
		seen := map[string]bool{}
		for _, b := range bindings {
			if b.Status != sharing.BindingEnabled || seen[b.Protocol] {
				continue
			}
			if leg := s.legFor(b.Protocol); leg != nil {
				seen[b.Protocol] = true
				legs = append(legs, leg)
			}
		}
	}
	// 预检先于域写(toggleBinding 同裁决):文件基线协议腿在改行之前
	// 重验指纹,外部漂移零副作用拒绝。
	for _, leg := range legs {
		if preflight, ok := leg.(BindingMutationPreflighter); ok {
			if err := preflight.PreflightBindingMutation(ctx); err != nil {
				return api.SharingFolderView{}, err
			}
		}
	}
	r, err := sharing.UpdateFolder(ctx, s.DB, uid, sharing.FolderUpdateSpec{
		Name:           in.Name,
		Path:           in.Path,
		ReadOnly:       in.ReadOnly,
		ProtocolHidden: in.ProtocolHidden,
		UIHidden:       in.UIHidden,
	}, expectedVersion, sharing.WithEvents(s.Bus))
	if err != nil {
		return api.SharingFolderView{}, err
	}
	// 逐协议收敛(§4.3:一个协议失败不阻断其他协议);首个 typed 失败
	// 随行上抛,事实已落库,调用方重读 folder 行。
	var firstErr error
	for _, leg := range legs {
		if err := driveBindingLeg(ctx, leg, uid, leg.Protocol()); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return projectSharingFolder(r), firstErr
	}
	return projectSharingFolder(r), nil
}

func (s SharingSurface) ListBindings(ctx context.Context, folderUID string) ([]api.SharingBindingView, error) {
	rows, err := sharing.ListBindings(ctx, s.DB, folderUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.SharingBindingView, len(rows))
	for i, r := range rows {
		out[i] = projectSharingBinding(r)
	}
	return out, nil
}

func (s SharingSurface) CreateBinding(ctx context.Context, folderUID string, in api.SharingBindingCreate) (api.SharingBindingView, []api.SharingConflictWarning, error) {
	// 产品面约束协议目录(naslo-abq9,c0x3 enable 门同型):CreateBinding
	// 落 Enabled 事实,而本装配声明了协议面(Appliers 非空)却没有该协议
	// 的渲染腿 = binding 出生即 Enabled 且永不参与任何渲染(挂上即静默
	// 不服务的 fail-open 形状,禁)。腿缺席检查在落任何域事实之前(零副
	// 作用,c0x3 同裁决——不需要也不发明「回滚域事实」路径)。协议 token
	// 归一与域 validate 同式(大写;小写 token 同拒)。空 token 不在本门
	// 拦:形状缺陷归域的形状门(「requires a protocol」精确 422 文案单点
	// 在域),能力门不冒充形状门。腿表 nil(harness 诚实缺席)= 域事实
	// 照常落,零腿调用。
	token := strings.ToUpper(strings.TrimSpace(in.Protocol))
	if token != "" && s.Appliers != nil && s.legFor(token) == nil {
		return api.SharingBindingView{}, nil, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("a %s share binding cannot be created: this assembly wires no protocol render leg for %s, so the enabled binding would be born served by nothing; the create was refused with zero side effects (protocol faces are wired by the assembly, not implied by the binding token)", token, token),
			"protocol", token)
	}
	// 预检先于域写(toggleBinding 同裁决,naslo-75dv):文件基线协议腿在
	// 落 Enabled 事实之前重验指纹,外部漂移零副作用拒绝。
	if s.Appliers != nil {
		if leg := s.legFor(token); leg != nil {
			if preflight, ok := leg.(BindingMutationPreflighter); ok {
				if err := preflight.PreflightBindingMutation(ctx); err != nil {
					return api.SharingBindingView{}, nil, err
				}
			}
			// 可渲染性 dry-run(naslo-1jq9,与指纹预检并列):必然被渲染器
			// 拒绝的输入(键表外键/空间无绑定行/零 clients)在落库前 typed
			// 零效应拒绝——一条不可渲染 binding 落库 Enabled 会拖死该协议
			// 的全量渲染。leg 不实现本缝 = 该协议没有可判定的渲染输入面
			// (诚实缺席,不是跳过检查的许可;Reconcile 的渲染链仍是最终
			// 裁决)。prospective 行按域 validate 同式归一(token/名称/语义
			// 大写去边空,config 去边空),Status 留空 = 尚未在册。
			if rp, ok := leg.(BindingRenderPreflighter); ok {
				folder, ferr := sharing.GetFolder(ctx, s.DB, folderUID)
				if ferr != nil {
					return api.SharingBindingView{}, nil, ferr
				}
				prospective := sharing.Binding{
					FolderUID:       folderUID,
					Protocol:        token,
					ShareName:       strings.TrimSpace(in.ShareName),
					AccessSemantics: strings.ToUpper(strings.TrimSpace(in.AccessSemantics)),
					ConfigJSON:      strings.TrimSpace(string(in.Config)),
				}
				if rerr := rp.PreflightBindingRender(ctx, folder, prospective); rerr != nil {
					return api.SharingBindingView{}, nil, rerr
				}
			}
		}
	}
	b, warnings, err := sharing.CreateBinding(ctx, s.DB, folderUID, sharing.BindingSpec{
		Protocol:        in.Protocol,
		ShareName:       in.ShareName,
		AccessSemantics: in.AccessSemantics,
		ConfigJSON:      strings.TrimSpace(string(in.Config)),
	})
	if err != nil {
		return api.SharingBindingView{}, nil, err
	}
	out := make([]api.SharingConflictWarning, len(warnings))
	for i, w := range warnings {
		out[i] = api.SharingConflictWarning{
			FolderUID: w.FolderUID, ProtocolA: w.ProtocolA, ProtocolB: w.ProtocolB,
			Kind: w.Kind, Detail: w.Detail,
		}
	}
	// 域事实(Enabled)落库后立即驱动该协议渲染腿(naslo-75dv,§5.2
	// 与启停动词同链):不驱动 = binding 出生即报 Enabled 而后端从未
	// 导出。回执三态如实上抛——事实已落库,协议面失败以 typed 错误
	// 随行(调用方重读 binding 行),域事实绝不回滚。
	if s.Appliers != nil {
		if leg := s.legFor(b.Protocol); leg != nil {
			if rerr := driveBindingLeg(ctx, leg, b.UID, b.Protocol); rerr != nil {
				return projectSharingBinding(b), out, rerr
			}
		}
	}
	return projectSharingBinding(b), out, nil
}

// EnableBinding/DisableBinding 是 binding 启停动词的装配实现(naslo-lzw;
// §5.2「绑定启停」):域事实切换(CAS/幂等/NOT_FOUND 单点在域)之后,
// 该 binding 协议的渲染腿在场时立即驱动生产渲染路径(naslo-c0x3 按协议
// 分派)。协议交付的失败以 typed 错误如实上抛——事实已落库,调用方重读
// binding 行获取落库事实(§4.3:配置已提交不等于变更已生效,也绝不回滚
// 已落库的事实)。
func (s SharingSurface) EnableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (api.SharingBindingView, error) {
	return s.toggleBinding(ctx, folderUID, bindingUID, expectedVersion, true)
}

func (s SharingSurface) DisableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (api.SharingBindingView, error) {
	return s.toggleBinding(ctx, folderUID, bindingUID, expectedVersion, false)
}

func (s SharingSurface) toggleBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64, enable bool) (api.SharingBindingView, error) {
	// binding 归属是路径事实:跨 folder 的 bindingUid 按不存在处理
	// (typed NOT_FOUND),不泄漏其它 folder 的行。
	cur, err := sharing.GetBinding(ctx, s.DB, bindingUID)
	if err != nil {
		return api.SharingBindingView{}, err
	}
	if cur.FolderUID != folderUID {
		return api.SharingBindingView{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("share binding %s is not attached to shared folder %s", bindingUID, folderUID),
			"bindingUid", bindingUID, "folderUid", folderUID)
	}
	// 按协议分派(naslo-c0x3):启停动词驱动「该 binding 协议」的渲染腿,
	// 不再一律驱动 SMB 链。腿表非空而该协议没有腿 = 本装配不服务这个协
	// 议——enable 在落任何域事实之前 typed 拒绝(挂上即静默不服务的
	// fail-open 形状,禁);disable 照常落事实(从未被服务的协议面没有
	// 可收敛的渲染腿,撤下它的动词不被 trapping)。腿表 nil = 无协议面
	// 的诚实装配(harness),启停只落域事实。
	leg := s.legFor(cur.Protocol)
	if enable && s.Appliers != nil && leg == nil {
		return api.SharingBindingView{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("share binding %s (protocol %s) cannot be enabled: this assembly wires no protocol render leg for %s, so the enabled fact would be served by nothing; the toggle was refused with zero side effects (protocol faces are wired by the assembly, not implied by the binding token)", bindingUID, cur.Protocol, cur.Protocol),
			"bindingUid", bindingUID, "protocol", cur.Protocol)
	}
	if preflight, ok := leg.(BindingMutationPreflighter); ok {
		if err := preflight.PreflightBindingMutation(ctx); err != nil {
			return api.SharingBindingView{}, err
		}
	}
	// 可渲染性 dry-run(naslo-1jq9):enable 把一条 binding 带回渲染输入,
	// 必然被渲染器拒绝的行(键表外键/零 clients/空间失绑)在落库前 typed
	// 零效应拒绝;disable 不咨询——撤下渲染面不会引入渲染拒绝。
	if enable {
		if rp, ok := leg.(BindingRenderPreflighter); ok {
			folder, ferr := sharing.GetFolder(ctx, s.DB, cur.FolderUID)
			if ferr != nil {
				return api.SharingBindingView{}, ferr
			}
			if rerr := rp.PreflightBindingRender(ctx, folder, cur); rerr != nil {
				return api.SharingBindingView{}, rerr
			}
		}
	}
	var row sharing.Binding
	if enable {
		row, err = sharing.EnableBinding(ctx, s.DB, bindingUID, expectedVersion)
	} else {
		row, err = sharing.DisableBinding(ctx, s.DB, bindingUID, expectedVersion)
	}
	if err != nil {
		return api.SharingBindingView{}, err
	}
	if leg != nil {
		if rerr := driveBindingLeg(ctx, leg, bindingUID, cur.Protocol); rerr != nil {
			return projectSharingBinding(row), rerr
		}
	}
	return projectSharingBinding(row), nil
}

// driveBindingLeg 驱动一条渲染腿并归一回执语义(naslo-75dv 从 toggle
// 内联块提取,启停/CreateBinding/UpdateFolder 同链):写后必观察的三态
// 如实上抛(§4.3:「配置已提交」不谎报「变更已生效」)——served = 零错
// 误;failed/unknown = 确证未生效/结局不可观察,typed 错误携带成因
// (事实已落库,协议面没跟上,携带归一状态与成因;域事实绝不回滚)。
// 滞后标注如实留痕:渲染代际已落盘核验,运行中实例在宿主监督重启前继
// 续服务旧代际(SFTP/FTP 无热加载,实测钉死);滞后由观察面 L3 如实
// 呈现,与 SMB 即时收敛的不对称不折叠。
func driveBindingLeg(ctx context.Context, leg BindingApplier, bindingUID, protocol string) error {
	receipt, rerr := leg.Reconcile(ctx)
	if rerr != nil {
		return rerr
	}
	if receipt.State != ApplyServed {
		applyErr := receipt.Err
		if applyErr == nil {
			applyErr = errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("protocol apply outcome for binding %s (%s): %s (%s)", bindingUID, protocol, receipt.State, receipt.Detail),
				"bindingUid", bindingUID, "protocol", protocol, "state", string(receipt.State))
		}
		return applyErr
	}
	if receipt.Lagged {
		log.Printf("nasd: binding %s (%s) rendered a new protocol generation; the running instance keeps serving the previous generation until the host-supervised restart", bindingUID, protocol)
	}
	return nil
}

// legFor 返回该协议的渲染腿(腿表 nil 或无此协议 = nil)。
func (s SharingSurface) legFor(protocol string) BindingApplier {
	for _, a := range s.Appliers {
		if a.Protocol() == protocol {
			return a
		}
	}
	return nil
}

func (s SharingSurface) FolderConflicts(ctx context.Context, folderUID string) ([]api.SharingConflictWarning, error) {
	warnings, err := sharing.FolderConflicts(ctx, s.DB, folderUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.SharingConflictWarning, len(warnings))
	for i, w := range warnings {
		out[i] = api.SharingConflictWarning{
			FolderUID: w.FolderUID, ProtocolA: w.ProtocolA, ProtocolB: w.ProtocolB,
			Kind: w.Kind, Detail: w.Detail,
		}
	}
	return out, nil
}

// projectSharingFolder 是域 Folder → api.SharingFolderView 的逐字段投影
// (时间为 jsonx 定宽 UTC,词汇按 string 透传;隐藏两维独立搬运,零派生)。
func projectSharingFolder(r sharing.Folder) api.SharingFolderView {
	return api.SharingFolderView{
		UID: r.UID, Name: r.Name, SpaceUID: r.SpaceUID, Path: r.Path,
		ReadOnly: r.ReadOnly, ProtocolHidden: r.ProtocolHidden, UIHidden: r.UIHidden,
		Status: r.Status, EntityVersion: r.EntityVersion,
		CreatedAt: jsonx.FormatTime(r.CreatedAt), UpdatedAt: jsonx.FormatTime(r.UpdatedAt),
	}
}

// projectSharingBinding 是域 Binding → api.SharingBindingView 的逐字段投影
// (Config 纪律见 SharingSurface 头注)。
func projectSharingBinding(r sharing.Binding) api.SharingBindingView {
	view := api.SharingBindingView{
		UID: r.UID, FolderUID: r.FolderUID, Protocol: r.Protocol,
		ShareName: r.ShareName, AccessSemantics: r.AccessSemantics,
		Status: r.Status, EntityVersion: r.EntityVersion,
		CreatedAt: jsonx.FormatTime(r.CreatedAt), UpdatedAt: jsonx.FormatTime(r.UpdatedAt),
	}
	if cfg := strings.TrimSpace(r.ConfigJSON); cfg != "" {
		view.Config = json.RawMessage(cfg)
	}
	return view
}
