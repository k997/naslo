package network

// Apply 执行腿(naslo-dz8.1,architecture.md §10 已入文裁决):网络配置
// 执行腿经 nas-helper 受控动作族执行 iproute2 命令,每条动作后必须经
// 既有观察通道重读真实状态作为唯一结算依据——iproute2 写命令成功退出
// (含 exit 0)不承诺实际生效,一律重观察结算。
//
// 编排形状(HelperApplier 实现 intent.go 的 Applier 端口,端口形状零改动):
//
//	决策锚重验  提交批的 canonical digest 必须等于操作员确认过的
//	            PlanDigest(ExpectedDigest 形态,参照 naslo-lim.2 的
//	            expected/observed digest 对比);不等的提交是旧批/被改批,
//	            typed 拒绝(§4.3 拒绝旧提交)。
//	基线重验    新鲜观察 + 全批 PreviewApply 重跑。操作员预览之后、
//	            执行之前的世界漂移在这里拦截(零执行,零静默覆盖)。
//	逐条执行    canonical 化后的意图逐条渲染 helper 动作(network.*
//	            动作族,精确 argv),Call 一条 → ObserveNetwork 一次。
//	三态结算    结算只看重观察事实:确认(事实成立)/未生效如实(事实
//	            不成立,含 exit 0 亦然)/执行中断 UNCERTAIN(重观察
//	            本身拿不到答案——证据缺口 fail-closed,不把"未知"读成
//	            "缺席")。helper 的 UNCERTAIN 结局先重观察再回答,禁盲
//	            重试(纪律 4/6)。
//	步进预检    每条动作之前对当前观察重跑剩余批预览:剩余意图的事实
//	            前提漂移(外部变更或批内级联,如删地址连带内核回收直连
//	            路由)即停止执行——无法区分外部漂移与自身级联时停止而非
//	            猜测,fail-closed;操作员重观察后重规划。
//	依赖缺席    helper socket 拨号失败 = typed DEPENDENCY_BLOCKED,诚实
//	            降级(效应未发出;恢复后走完整 预览→确认→应用 重入)。
//
// netplan 布局的 static-address 落点(naslo-iikt;ftlq 真机三向钉定
// 2026-10-12):netplan 布局上任何配置变更的 networkctl reload 都清掉
// 链路上的内核级外来地址(DHCP 保持 yes 时也一样),故 static-address
// 词在 netplan 布局改落 networkd 配置面(Address= drop-in,与 dhcp 词
// 的 drop-in 同锚),使 reload 后静态地址是 networkd 自己的配置而存活
// ——btz6 的组合词批由此真正满足「静态先落保管理连续」的裁决意图;
// 非 netplan 布局(无 networkd 台账或生效文件非 netplan 生成器布局)
// 既有内核词形保持不变(以布局探测为界)。回退反演与限时脚本的前提
// 锚随该词形重推(见 InvertPlan/RenderTimedRollbackScript)。
//
// 回退产物:InvertPlan/RenderRollbackScript 是纯函数——反演意图批
// (逆序 + 词表互换;route-remove 的反演从变更前观察取回完整路由轴),
// 每条反演意图必须在变更前观察中成立(恢复依据锚定在观察事实上,不锚
// 定在计划的乐观假设上)。产物是可人审计的纯 ip 脚本;落盘与宿主定时
// 登记的接缝归 naslo-dz8.2(§10 逐字:不接管外部 timer,回退独立于
// nasd 与 helper 的存活)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/netip"
	"path"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// ActionCaller 是 helper 命令面的消费方窄接口(*helper.Client 满足;
// 装配注入,测试注入替身——storage 域 MountCommandCaller 同型)。业务
// 授权在本域,helper 只执行注册动作(architecture.md §12)。
type ActionCaller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// HelperApplierDeps 是执行腿的装配注入面(必填端口零宿主依赖,半配置
// 拒绝构造)。
type HelperApplierDeps struct {
	// Caller 是 helper 命令面(必填)。
	Caller ActionCaller
	// Source 是既有观察通道(必填):每条动作后的重观察与回退依据的
	// 证据锚都走它,生产装配 network.HostSource。
	Source Source
	// Now 是结算时钟缝(nil = time.Now)。
	Now func() time.Time
}

// HelperApplier 是 Applier 端口的 helper 动作族实现。
type HelperApplier struct {
	caller ActionCaller
	source Source
	now    func() time.Time
}

// NewHelperApplier 构造执行腿;缺端口的装配是部署事故,构造期拒绝。
func NewHelperApplier(deps HelperApplierDeps) (*HelperApplier, error) {
	if deps.Caller == nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "network applier requires the helper command caller", "field", "Caller")
	}
	if deps.Source == nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "network applier requires an observation source (settlement channel)", "field", "Source")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &HelperApplier{caller: deps.Caller, source: deps.Source, now: now}, nil
}

// Apply 执行一次变更计划:决策锚重验 → 基线重验 → 逐条(执行 → 重观察
// 结算)。全部意图经重观察确认才回答收据;任一未确认/不能结算,typed
// 拒绝并如实携带已确认前缀(重跑路径:重观察 → 重预览 → 重确认 → 重
// 应用;已确认的意图在新预览里按事实裁决,操作员据此裁剪剩余批)。
func (a *HelperApplier) Apply(ctx context.Context, plan ApplyPlan) (ApplyReceipt, error) {
	// 决策锚重验(ExpectedDigest 形态):digest 在原始提交批上复核——
	// canonical 化之前,锚定的是操作员确认过的那一份字节。
	if plan.PlanDigest == "" || plan.PlanDigest != PlanDigest(plan.Intents) {
		return ApplyReceipt{}, errs.E(CodeApplyBlocked,
			"network: plan does not match its confirmed digest; refusing a stale or mutated batch",
			"reason", ReasonPlanDigestMismatch)
	}
	if len(plan.Intents) == 0 {
		return ApplyReceipt{}, errs.E(CodeIntentInvalid, "network: intent batch is empty", "field", "intents")
	}

	// canonical 化(单点):IPv6 大写/非压缩拼写在此归一,argv 渲染与
	// 重观察结算从此同一拼写;语义等价,决策锚不受影响(锚在原批上)。
	intents := make([]Intent, len(plan.Intents))
	for i, raw := range plan.Intents {
		if err := validateIntent(raw); err != nil {
			return ApplyReceipt{}, errs.E(CodeIntentInvalid, err.Error(), "index", itoa(i))
		}
		c, err := canonicalIntent(raw)
		if err != nil {
			return ApplyReceipt{}, errs.E(CodeIntentInvalid, err.Error(), "index", itoa(i))
		}
		intents[i] = c
	}

	// 基线重验:新鲜观察 + 全批预览重跑(零执行门槛)。configFace 记
	// 录已确认前缀落进 networkd 配置面的地址(执行腿自身的落地知识,
	// 步进预检的存活推演消费——观察面证明不了的配置面事实,如实继承)。
	configFace := map[string]map[string]bool{}
	obs, err := ObserveNetwork(ctx, a.source)
	if err != nil {
		return ApplyReceipt{}, err // 证据通道失败原样上浮,不在残缺证据上行动
	}
	if err := verifyPremises(obs, intents, 0, configFace); err != nil {
		return ApplyReceipt{}, err
	}

	confirmed := 0
	for i, in := range intents {
		if i > 0 {
			// 步进预检:当前观察已含已确认前缀的事实;剩余批的前提
			// 漂移(外部变更或批内级联)即停止,绝不静默覆盖。
			if err := verifyPremises(obs, intents[i:], i, configFace); err != nil {
				return ApplyReceipt{}, err
			}
		}
		if in.Kind == IntentKindAddrAdd && addrLandsInConfigFace(obs, in) {
			// netplan 布局:Address= drop-in + networkctl reload(naslo-iikt;
			// ftlq 真机钉定:内核级 ip addr add 的地址活不过任何配置变更
			// 的 reload,配置面地址才存活)。结算 = 有界重观察窗内的内核
			// 读回在场(networkd 把地址编程到链路的读回事实,写后必观察)。
			var aerr error
			obs, aerr = a.applyAddrDropIn(ctx, obs, in)
			if aerr == nil {
				// 每个 CIDR 有独立累加的 Address= drop-in。reload 会重配整条
				// 链路,结算必须同时看见本地址、此前确认的配置面前缀,以及
				// 变更前已存在的非 DHCP 全局地址。
				required := netplanStaticAddressRequirements(obs, in.Link, configFace)
				obs, aerr = a.settleInWindow(ctx, obs, in, i, confirmed,
					" (the Address= drop-in and preserved static-address prefix require networkd to program the link)", required...)
			}
			if aerr != nil {
				return ApplyReceipt{}, withPrefix(aerr, i, confirmed)
			}
			confirmed++
			if configFace[in.Link] == nil {
				configFace[in.Link] = map[string]bool{}
			}
			configFace[in.Link][in.Addr] = true
			continue
		}
		if in.Kind == IntentKindFirewallRuleAdd {
			// 防火墙铸造的幂等 bootstrap 前置:观察证明表/链缺席才发
			// (nft 无 upsert,对已存在对象 spawn 是内核确定性失败);
			// 每件 bootstrap 独立重观察结算(表/链在场即过),结算贡献
			// 为零——规则在场才是意图的结算事实。
			var berr error
			obs, berr = a.ensureFirewallInfra(ctx, obs, fwChainByDirection[in.Rule.Direction])
			if berr != nil {
				return ApplyReceipt{}, berr
			}
		}
		if dhcpKinds[in.Kind] {
			// DHCP 编排:file.write 幂等 drop-in + networkctl reload;
			// 结算 = 有界重观察窗内的 addr.Dynamic(租约获取需要时间,
			// 单次读回会假阴——真机竖切钉定的窗口事实)。
			var derr error
			obs, derr = a.applyDHCPDropIn(ctx, obs, in)
			if derr == nil {
				obs, derr = a.settleInWindow(ctx, obs, in, i, confirmed,
					" (a dynamic lease requires a reachable DHCP server)")
			}
			if derr != nil {
				// 编排的失败结局(依赖缺席/deterministic 拒绝/未生效/
				// UNCERTAIN)如实携带下标与已确认前缀——远程批的已落地
				// 前缀由在册定时回退接管,前缀事实不因本词失败而消失
				// (组合词批的半落地形态)。
				return ApplyReceipt{}, withPrefix(derr, i, confirmed)
			}
			confirmed++
			continue
		}
		action, payload, err := renderAction(in, obs)
		if err != nil {
			return ApplyReceipt{}, errs.E(CodeIntentInvalid, err.Error(), "index", itoa(i))
		}
		_, callErr := a.caller.Call(ctx, action, payload)
		if callErr != nil {
			if isDialFailure(callErr) {
				// 效应未发出:依赖缺席,诚实降级;恢复后整批重入
				// (重观察→重预览→重确认→重应用),绝不半批静默续跑。
				return ApplyReceipt{}, errs.E(errs.CodeDependencyBlocked,
					"network: nas-helper is unreachable: "+callErr.Error(),
					"reason", ReasonHelperUnreachable,
					"index", itoa(i), "confirmedCount", itoa(confirmed))
			}
			if isDeterministicRefusal(callErr) {
				// 零效应的确定性决策(门/未知动作/形状/身份):wire 码
				// 逐字透传(拒绝是决策,不二次包装)。已确认前缀如实携带
				// ——远程批的前缀由在册定时回退接管,前缀事实不因本词被
				// 拒而消失(组合词批的半落地形态尤其如此)。
				return ApplyReceipt{}, withPrefix(callErr, i, confirmed)
			}
			// 已派发效应的失败/不明结局(INVOCATION_FAILED/UNCERTAIN
			// 或未分类):不凭 exit code 折叠,重观察结算(纪律 1)。
		}

		obs, err = ObserveNetwork(ctx, a.source)
		if err != nil {
			return ApplyReceipt{}, errs.E(errs.CodeOperationUncertain,
				"network: intent "+itoa(i)+" was dispatched but re-observation failed; the effect may have landed ("+err.Error()+")",
				"reason", ReasonSettleUnproven,
				"index", itoa(i), "confirmedCount", itoa(confirmed))
		}
		if settlementBlocked(obs, in) {
			return ApplyReceipt{}, errs.E(errs.CodeOperationUncertain,
				"network: intent "+itoa(i)+" cannot be settled: the observation lacks the evidence plane this intent reads",
				"reason", ReasonSettleUnproven,
				"index", itoa(i), "confirmedCount", itoa(confirmed))
		}
		if !intentHolds(obs, in) {
			// 未生效如实:动作已执行(可能 exit 0)而重观察证明意图事实
			// 不成立。绝不折成成功,也不盲重试——重观察后重规划。
			return ApplyReceipt{}, errs.E(CodeApplyBlocked,
				"network: intent "+itoa(i)+" did not take effect per the mandatory re-observation; the observed state, not the exit code, is the settlement",
				"reason", ReasonIntentNotEffective,
				"index", itoa(i), "confirmedCount", itoa(confirmed))
		}
		confirmed++
		if in.Kind == IntentKindAddrRemove {
			// 前缀知识随删除收敛(少算存活路径的保守方向:drop-in 仍在场
			// 时 networkd 会在 reload 重配该地址,但内核删词成功即不再把它
			// 记为本批配置面事实)。
			delete(configFace[in.Link], in.Addr)
		}
	}
	return ApplyReceipt{PlanDigest: plan.PlanDigest, AppliedAt: a.now()}, nil
}

// verifyPremises 对 obs 重跑 remaining 批的预览,拒绝即计划前提漂移。
// offset 是 remaining[0] 在整批中的下标(拒绝细节回位用);零执行门槛
// (offset=0)与步进预检(offset>0)共用同一条判定。证据缺口 fail-closed:
// 剩余批要读路由面而观察只有 PARTIAL 覆盖时,拒绝在残缺证据上预检;
// 剩余批要创建链路设备而 -d 明细面缺席时同理(设备存在性只有明细面
// 可证)。configFace 是执行腿已确认前缀落进 networkd 配置面的地址
// (nil = 无前缀知识)——reload 清外来地址的世界里(naslo-iikt),存活
// 推演对观察证明不了的配置面事实按执行腿知识如实继承。
func verifyPremises(obs Observation, remaining []Intent, offset int, configFace map[string]map[string]bool) error {
	needRoutes := false
	needLinkDetail := false
	needFirewall := false
	for _, in := range remaining {
		if in.Kind == IntentKindRouteAdd || in.Kind == IntentKindRouteRemove {
			needRoutes = true
		}
		if needsLinkDetail(in.Kind) {
			needLinkDetail = true
		}
		if firewallKinds[in.Kind] {
			needFirewall = true
		}
	}
	if needFirewall && obs.Firewall == nil {
		return errs.E(CodeApplyBlocked,
			"network: refusing to act on incomplete evidence: the firewall ruleset ledger is missing from the current observation",
			"reason", ReasonEvidenceIncomplete,
			"index", itoa(offset))
	}
	needNetworkd := false
	for _, in := range remaining {
		if dhcpKinds[in.Kind] {
			needNetworkd = true
			break
		}
	}
	if needNetworkd && !obs.HaveNetworkd {
		return errs.E(CodeApplyBlocked,
			"network: refusing to act on incomplete evidence: the networkd config plane is missing from the current observation",
			"reason", ReasonEvidenceIncomplete,
			"index", itoa(offset))
	}
	if needRoutes && obs.SourceErrs["route"] != "" {
		return errs.E(CodeApplyBlocked,
			"network: refusing to act on incomplete evidence: the route plane is missing from the current observation",
			"reason", ReasonEvidenceIncomplete,
			"index", itoa(offset))
	}
	if needLinkDetail && !obs.HaveLinkDetail {
		return errs.E(CodeApplyBlocked,
			"network: refusing to act on incomplete evidence: the link detail plane is missing from the current observation",
			"reason", ReasonEvidenceIncomplete,
			"index", itoa(offset))
	}
	preview, err := previewApply(obs, remaining, configFace)
	if err != nil {
		return err
	}
	if !preview.Blocked {
		return nil
	}
	reason := ReasonAdminPathLost
	msg := "projected change leaves no management path alive"
	underlying := reason
	if preview.Survives {
		for _, v := range preview.Intents {
			if v.Status == VerdictRefused {
				reason = v.Reason
				msg = v.Message
				underlying = v.Reason
				break
			}
		}
	}
	return errs.E(CodeApplyBlocked,
		"network: plan premises drifted from the current observation at intent "+itoa(offset+firstRefused(preview))+": "+msg+
			" — stopping instead of guessing (external drift or in-batch cascade); re-observe and re-plan",
		"reason", ReasonPlanDrift, "intentReason", underlying, "index", itoa(offset))
}

// firstRefused 返回预览里第一条拒绝的下标(全批被存活预检拒绝时 0)。
func firstRefused(p ApplyPreview) int {
	for _, v := range p.Intents {
		if v.Status == VerdictRefused {
			return v.Index
		}
	}
	return 0
}

// canonicalIntent 归一一条意图的拼写(Addr/Dst/Via 走 netip canonical
// 形;bond 模式与 bridge STP 的缺省词归一到内核观测词——执行 argv 与
// 重观察结算从此与内核的观测词同域)。形状已过 validateIntent;此处只
// 做拼写归一,解析失败是防御性 422。
func canonicalIntent(in Intent) (Intent, error) {
	out := in
	switch in.Kind {
	case IntentKindAddrAdd, IntentKindAddrRemove:
		p, err := netip.ParsePrefix(in.Addr)
		if err != nil {
			return Intent{}, errs.E(CodeIntentInvalid,
				"network: addr must be a CIDR prefix (address and mask length)",
				"field", "addr", "addr", in.Addr)
		}
		out.Addr = p.String()
	case IntentKindRouteAdd, IntentKindRouteRemove:
		if in.Dst != routeDstDefault {
			p, err := netip.ParsePrefix(in.Dst)
			if err != nil {
				return Intent{}, errs.E(CodeIntentInvalid,
					`network: dst must be "default" or a CIDR prefix`,
					"field", "dst", "dst", in.Dst)
			}
			out.Dst = p.String()
		}
		if in.Via != "" {
			via, err := netip.ParseAddr(in.Via)
			if err != nil {
				return Intent{}, errs.E(CodeIntentInvalid,
					"network: via must be an IP address", "field", "via", "via", in.Via)
			}
			out.Via = via.String()
		}
	case IntentKindBondCreate:
		if in.Mode == "" {
			out.Mode = bondModeDefault // 内核缺省模式,实机钉定(净 bond 的 -d 回显 balance-rr)
		}
	case IntentKindBridgeCreate:
		if in.STP == "" {
			out.STP = stpDefault // 内核缺省 stp_state 0,实机钉定
		}
	case IntentKindFirewallRuleAdd:
		// 规则轴拼写归一:Source/Dest 走 netip canonical 形(与 addr 轴
		// 同门;helper 词形门同样拒绝非 canonical,归一让预览 argv 与
		// 结算同域),端口十进制化("0800" → 800;渲染/门/内核同一拼写)。
		// Rule 深拷贝:canonical 化不触碰提交批(canonical 在锚复核之后,
		// 但共享可变状态是纪律 2 同族的账,不欠)。
		rule := *in.Rule
		for field, v := range map[string]*string{"source": &rule.Source, "dest": &rule.Dest} {
			_ = field
			if *v == "" {
				continue
			}
			if p, err := netip.ParsePrefix(*v); err == nil {
				*v = p.String()
				continue
			}
			if a, err := netip.ParseAddr(*v); err == nil {
				*v = a.String()
			}
		}
		if rule.Port != "" {
			low, high, ranged := strings.Cut(rule.Port, "-")
			l, lerr := strconv.Atoi(low)
			if lerr != nil || l < 1 || l > 65535 {
				return Intent{}, errs.E(CodeIntentInvalid,
					"network: fw rule port must be within 1..65535", "field", "rule.port", "port", rule.Port)
			}
			if ranged {
				h, herr := strconv.Atoi(high)
				if herr != nil || h < 1 || h > 65535 || l > h {
					return Intent{}, errs.E(CodeIntentInvalid,
						"network: fw rule port range must be within 1..65535 and ordered",
						"field", "rule.port", "port", rule.Port)
				}
				rule.Port = strconv.Itoa(l) + "-" + strconv.Itoa(h)
			} else {
				rule.Port = strconv.Itoa(l)
			}
		}
		out.Rule = &rule
		out.RuleID = rule.ID // canonical 形统一携带 ID(结算锚的键)
	}
	return out, nil
}

// bondModeDefault / stpDefault 是内核缺省词(实测:净 bond 的 -d 明细
// 回显 mode balance-rr;净 bridge 回显 stp_state 0)。canonical 化把
// 意图的「缺省」摆到与观测同域,结算按相等判定。
const (
	bondModeDefault = "balance-rr"
	stpDefault      = "off"
)

// renderAction 把一条 canonical 意图渲染成 helper 动作呼叫(动作名与
// payload 形状单点在 helper 包,领域只消费)。链路创建类意图一条呼叫
// 一次成形(实机钉定:mode/miimon/stp_state 都在 link add 词表内);
// 成员收编/脱离与设备删除各一词一动作。
func renderAction(in Intent, obs Observation) (string, any, error) {
	switch in.Kind {
	case IntentKindAddrAdd:
		return helper.ActionAddrAdd, helper.AddrPayload{Link: in.Link, Addr: in.Addr}, nil
	case IntentKindAddrRemove:
		return helper.ActionAddrDel, helper.AddrPayload{Link: in.Link, Addr: in.Addr}, nil
	case IntentKindRouteAdd:
		return helper.ActionRouteAdd, helper.RoutePayload{Dst: in.Dst, Via: in.Via, Dev: in.Dev, Metric: in.Metric}, nil
	case IntentKindRouteRemove:
		return helper.ActionRouteDel, helper.RoutePayload{Dst: in.Dst, Via: in.Via, Dev: in.Dev}, nil
	case IntentKindBondCreate:
		return helper.ActionLinkAdd, helper.LinkPayload{Name: in.Link, Kind: "bond", Mode: in.Mode, Miimon: in.Miimon}, nil
	case IntentKindVLANCreate:
		return helper.ActionLinkAdd, helper.LinkPayload{Name: in.Link, Kind: "vlan", Parent: in.Parent, VlanID: in.VlanID}, nil
	case IntentKindBridgeCreate:
		return helper.ActionLinkAdd, helper.LinkPayload{Name: in.Link, Kind: "bridge", STP: in.STP}, nil
	case IntentKindLinkRemove:
		return helper.ActionLinkDel, helper.LinkDelPayload{Name: in.Link}, nil
	case IntentKindLinkMaster:
		return helper.ActionLinkMaster, helper.LinkMasterPayload{Dev: in.Link, Master: in.Parent}, nil
	case IntentKindLinkUnmaster:
		return helper.ActionLinkNomaster, helper.LinkNomasterPayload{Dev: in.Link}, nil
	case IntentKindBondPrimary:
		return helper.ActionLinkPrimary, helper.LinkPrimaryPayload{Dev: in.Link, Primary: in.Parent}, nil
	case IntentKindMTUSet:
		return helper.ActionLinkMTU, helper.LinkMTUPayload{Dev: in.Link, MTU: in.MTU}, nil
	case IntentKindFirewallRuleAdd:
		return helper.ActionFwAdd, helper.FwAddPayload{
			Chain:  fwChainByDirection[in.Rule.Direction],
			ID:     in.Rule.ID,
			Action: in.Rule.Action,
			Proto:  in.Rule.Proto,
			Port:   in.Rule.Port,
			Source: in.Rule.Source,
			Dest:   in.Rule.Dest,
		}, nil
	case IntentKindFirewallRuleRemove:
		chainName, entry, ok := FindFirewallRule(*obs.Firewall, in.RuleID)
		if !ok || !validateNetFwHandleShape(entry.Handle) {
			return "", nil, errs.E(CodeApplyBlocked,
				"network: firewall rule "+in.RuleID+" has no resolvable handle in the current observation",
				"reason", ReasonEvidenceIncomplete)
		}
		return helper.ActionFwDel, helper.FwDelPayload{Chain: fwChain(chainName), Handle: entry.Handle}, nil
	}
	return "", nil, errs.E(CodeIntentInvalid,
		"network: intent kind outside the closed vocabulary", "kind", in.Kind)
}

// fwChain 是本域 base 链词的防御性收口(预检与验证已保证词表内;词表外
// 返回空串让 helper 词形门拒绝,双层不猜)。
func fwChain(chain string) string {
	switch chain {
	case "input", "output":
		return chain
	}
	return ""
}

// validateNetFwHandleShape 是领域侧的句柄词形检查(数字,1..16 位,非
// 零首;helper 词形门同表对齐)。
func validateNetFwHandleShape(h string) bool {
	if h == "" || len(h) > 16 || h[0] == '0' {
		return false
	}
	for i := 0; i < len(h); i++ {
		if h[i] < '0' || h[i] > '9' {
			return false
		}
	}
	return true
}

// ensureFirewallInfra 是 fw-rule-add 编排的幂等 bootstrap:观察证明表/
// 链缺席才发 init(每件一次 helper 呼叫 + 强制重观察结算——表/链在场
// 即过;观察失败/结算拿不到答案如实 typed 上浮,绝不盲发)。已在场的
// 件零呼叫零重观察(节内预算)。
func (a *HelperApplier) ensureFirewallInfra(ctx context.Context, obs Observation, chain string) (Observation, error) {
	if obs.Firewall == nil {
		return Observation{}, errs.E(CodeApplyBlocked,
			"network: the firewall ruleset ledger is absent from the current observation; refusing to bootstrap on incomplete evidence",
			"reason", ReasonEvidenceIncomplete)
	}
	tableReady, chainReady := FirewallInfraReady(*obs.Firewall, chain)
	if tableReady && chainReady {
		return obs, nil
	}
	call := func(action string, payload any, what string) (Observation, error) {
		_, callErr := a.caller.Call(ctx, action, payload)
		if callErr != nil {
			if isDialFailure(callErr) {
				return Observation{}, errs.E(errs.CodeDependencyBlocked,
					"network: nas-helper is unreachable during firewall bootstrap: "+callErr.Error(),
					"reason", ReasonHelperUnreachable, "bootstrap", what)
			}
			// 已派发效应的结局不凭 exit code 折叠,重观察结算(纪律 1):
			// init 的效应是表/链在场与否,重观察给出唯一答案。
		}
		next, err := ObserveNetwork(ctx, a.source)
		if err != nil {
			return Observation{}, errs.E(errs.CodeOperationUncertain,
				"network: firewall bootstrap ("+what+") was dispatched but re-observation failed ("+err.Error()+")",
				"reason", ReasonSettleUnproven)
		}
		if next.Firewall == nil {
			return Observation{}, errs.E(errs.CodeOperationUncertain,
				"network: firewall bootstrap ("+what+") cannot be settled: the ruleset ledger is missing from the re-observation",
				"reason", ReasonSettleUnproven)
		}
		t, c := FirewallInfraReady(*next.Firewall, chain)
		if (what == "table" && !t) || (what == "chain" && !c) {
			return Observation{}, errs.E(CodeApplyBlocked,
				"network: firewall bootstrap ("+what+") did not take effect per the mandatory re-observation",
				"reason", ReasonIntentNotEffective)
		}
		return next, nil
	}
	if !tableReady {
		var cerr error
		if obs, cerr = call(helper.ActionFwInit, helper.FwInitPayload{Object: "table"}, "table"); cerr != nil {
			return Observation{}, cerr
		}
		// 表结算后的新观察里链可能已随模板就位(本域 bootstrap 一次成
		// 形的宿主形态)——链的在场判定必须在新鲜观察上重做,陈旧标记
		// 会多发幂等 init(对已存在对象 spawn 是内核确定性失败)。
		tableReady, chainReady = FirewallInfraReady(*obs.Firewall, chain)
	}
	if !chainReady {
		var cerr error
		if obs, cerr = call(helper.ActionFwInit, helper.FwInitPayload{Object: "chain", Chain: chain}, "chain "+chain); cerr != nil {
			return Observation{}, cerr
		}
	}
	return obs, nil
}

// dhcpDefaultWord 是 enable 词的现状缺省(原生效文件无 DHCP= 词,或观察
// 源无文件读取能力时的既有词形;naslo-ptcm G 之前恒为此词)。
const dhcpDefaultWord = "ipv4"

// netdDHCPWords 是 systemd.network(5) DHCP= 标量的封闭词表(yes|no|ipv4|
// ipv6;netplan 生成的 .network 同词形)。词表外的冻结词 = 台账事实不可
// 用,消费面 typed 拒绝,不猜。
func netdDHCPWordOK(w string) bool {
	switch w {
	case "yes", "no", "ipv4", "ipv6":
		return true
	}
	return false
}

// dhcpDropInContent 是 DHCP drop-in 的内容词拼写单点(一词一动作):
// disable 覆写词恒 DHCP=no;enable 词由调用方携带(apply 面 = 现状词
// ipv4;回退面 = 计划冻结的原词,naslo-ptcm G——原 DHCP=yes 的链路回退
// 后 v6 租约也要回来,architecture.md §10「恢复词取自计划冻结时的观察
// 台账」)。drop-in 标量键后写胜,双向对称。
func dhcpDropInContent(kind string, word string) string {
	if kind == IntentKindDHCPDisable {
		return "[Network]\nDHCP=no\n"
	}
	return "[Network]\nDHCP=" + word + "\n"
}

// dhcpDropInWith 是 DHCP drop-in 的产物拼写(apply 面;路径一词一动作):
// 路径 = <生效 .network 文件同目录>/<basename>.d/naslo-dhcp.conf(drop-in
// 贴着生效文件——naslo-t55k 实机重钉:systemd 257.13 的 networkd 对
// /run 常驻的 .network 不合并 /etc 侧 drop-in,硬编码 /etc 的写面在
// netplan 布局上落进 networkd 无视的目录;basename 从观察台账回填);
// 内容 = enable 现状词 `DHCP=ipv4` / disable `DHCP=no`(覆写词——disable
// 无需「移除文件」语义)。回退面的冻结原词走 dhcpRollbackLine。
func dhcpDropInWith(networkFile string, in Intent) (dropinPath, content string) {
	dir, base := path.Dir(networkFile), path.Base(networkFile)
	dropinPath = dir + "/" + base + ".d/naslo-dhcp.conf"
	return dropinPath, dhcpDropInContent(in.Kind, dhcpDefaultWord)
}

// frozenDHCPWord 取计划冻结时观察台账里链路的原 DHCP= 词:词条在词表内
// 原样返回;词条缺席(原生效文件无 DHCP= 词,或源无文件读取能力——词面
// 整表缺席)= 现状词 ipv4(行为不回退);词条在 systemd.network(5) 词表
// 外 = 台账事实不可用,typed 拒绝(ReasonRollbackAnchorMissing 同族:
// 回退词不可证就不产出脚本,不猜)。
func frozenDHCPWord(before Observation, link string) (string, error) {
	w, ok := before.NetworkdDHCP[link]
	if !ok || w == "" {
		return dhcpDefaultWord, nil
	}
	if !netdDHCPWordOK(w) {
		return "", errs.E(CodeApplyBlocked,
			"network: the frozen DHCP word "+strconv.Quote(w)+" for link "+link+" is outside the systemd.network DHCP vocabulary (yes|no|ipv4|ipv6); the restore word is not provable",
			"reason", ReasonRollbackAnchorMissing)
	}
	return w, nil
}

// netplanLayoutFile 判定生效 .network 文件是否为 netplan 生成器布局:
// /run/systemd/network/<idx>-netplan-<name>.network(nas-a golden 实采
// 词形 10-netplan-enp1s0.network;netplan 的 systemd generator 统一写
// /run 侧该命名形)。这是 naslo-iikt 布局探测的界:netplan 布局的
// reload 清内核级外来地址被真机三向钉定,词形改道只在此界内发生;
// 非 netplan 布局的既有内核词形保持不变(不凭想象扩大)。
func netplanLayoutFile(networkFile string) bool {
	if networkFile == "" || path.Dir(networkFile) != "/run/systemd/network" {
		return false
	}
	base := path.Base(networkFile)
	return strings.Contains(base, "netplan") && strings.HasSuffix(base, ".network")
}

// addrLandsInConfigFace 报告一条 addr-add 意图在该观察世界里落 networkd
// 配置面(Address= drop-in)还是内核地址面:链路有生效 .network 文件且
// 为 netplan 生成器布局(naslo-iikt;该布局上内核级 ip addr add 的地址
// 活不过任何配置变更的 reload——ftlq 真机三向钉定)。addr-remove 不在
// 此列:移除词仍按内核地址面执行(删除外来地址的语义不变)。
func addrLandsInConfigFace(obs Observation, in Intent) bool {
	if in.Kind != IntentKindAddrAdd || !obs.HaveNetworkd || obs.NetworkdConfigs == nil {
		return false
	}
	f, ok := obs.NetworkdConfigs[in.Link]
	return ok && netplanLayoutFile(f)
}

// addrDropInWith 是 static-address 在 netplan 布局的 drop-in 产物拼写
// (与 dhcp 词同锚纪律:生效 .network 同目录的 <basename>.d/ 下;每个
// CIDR 使用自己的稳定文件名,避免第二个 file.write 覆写第一个地址);
// 内容 = `Address=<CIDR>`(systemd.network 允许重复 Address= 累加多个
// 静态地址)。反演 = 仅移除此 CIDR 的 drop-in,见 addrDropInRollbackLine。
func addrDropInWith(networkFile string, in Intent) (dropinPath, content string) {
	dir, base := path.Dir(networkFile), path.Base(networkFile)
	digest := sha256.Sum256([]byte(in.Addr))
	name := "naslo-addr-" + hex.EncodeToString(digest[:]) + ".conf"
	return dir + "/" + base + ".d/" + name, "[Network]\nAddress=" + in.Addr + "\n"
}

// netplanStaticAddressRequirements 收集下一次 networkctl reload 后必须
// 继续存在的地址:当前观察面上的非 DHCP global 地址,以及本批之前已确认
// 落到配置面的地址(后者可能在内核观察中短暂缺席,但配置职责仍在)。
func netplanStaticAddressRequirements(obs Observation, link string, configFace map[string]map[string]bool) []Intent {
	addresses := map[string]bool{}
	for _, observed := range obs.Links {
		if observed.Name != link {
			continue
		}
		for _, addr := range observed.Addrs {
			if addr.Scope == "global" && !addr.Dynamic {
				addresses[addr.CIDR] = true
			}
		}
		break
	}
	for addr := range configFace[link] {
		addresses[addr] = true
	}

	cidrs := make([]string, 0, len(addresses))
	for addr := range addresses {
		cidrs = append(cidrs, addr)
	}
	sort.Strings(cidrs)
	required := make([]Intent, 0, len(cidrs))
	for _, addr := range cidrs {
		required = append(required, Intent{Kind: IntentKindAddrAdd, Link: link, Addr: addr})
	}
	return required
}

// applyAddrDropIn 是 netplan 布局 static-address 的编排:file.write 幂等
// drop-in + networkctl reload(applyDHCPDropIn 同款错误形状)。file.write
// 的非拨号失败是 helper typed 结局(文件未落地,无观察可折叠)原样上浮;
// reload 的非拨号失败效应可能已部分发生——不凭错误折叠,落到结算窗。
func (a *HelperApplier) applyAddrDropIn(ctx context.Context, obs Observation, in Intent) (Observation, error) {
	if !obs.HaveNetworkd || obs.NetworkdConfigs == nil {
		return Observation{}, errs.E(CodeApplyBlocked,
			"network: the networkd config plane is absent from the current observation; refusing to act on incomplete evidence",
			"reason", ReasonEvidenceIncomplete)
	}
	base, ok := obs.NetworkdConfigs[in.Link]
	if !ok {
		return Observation{}, errs.E(CodeApplyBlocked,
			"network: link "+in.Link+" has no networkd configuration file (unmanaged link)",
			"reason", ReasonEvidenceIncomplete)
	}
	dropinPath, content := addrDropInWith(base, in)
	if _, cerr := a.caller.Call(ctx, helper.ActionFileWrite, helper.FileWritePayload{
		Path:    dropinPath,
		Content: []byte(content),
		Mode:    0o644,
	}); cerr != nil {
		if isDialFailure(cerr) {
			return Observation{}, errs.E(errs.CodeDependencyBlocked,
				"network: nas-helper is unreachable during the static-address drop-in write: "+cerr.Error(),
				"reason", ReasonHelperUnreachable)
		}
		return Observation{}, cerr
	}
	if _, rerr := a.caller.Call(ctx, helper.ActionNetworkctlReload, helper.NetworkctlReloadPayload{}); rerr != nil {
		if isDialFailure(rerr) {
			return Observation{}, errs.E(errs.CodeDependencyBlocked,
				"network: nas-helper is unreachable during the networkctl reload: "+rerr.Error(),
				"reason", ReasonHelperUnreachable)
		}
		// 效应可能已部分发生:不折叠,落到结算窗。
	}
	return obs, nil
}

// applyDHCPDropIn 是 DHCP 意图的编排:file.write 幂等 drop-in +
// networkctl reload。file.write 的非拨号失败是 helper typed 结局(文件
// 未落地,无观察可折叠)原样上浮;reload 的非拨号失败效应可能已部分
// 发生——不凭错误折叠,落到有界结算窗让观察给唯一答案。
func (a *HelperApplier) applyDHCPDropIn(ctx context.Context, obs Observation, in Intent) (Observation, error) {
	if !obs.HaveNetworkd || obs.NetworkdConfigs == nil {
		return Observation{}, errs.E(CodeApplyBlocked,
			"network: the networkd config plane is absent from the current observation; refusing to act on incomplete evidence",
			"reason", ReasonEvidenceIncomplete)
	}
	base, ok := obs.NetworkdConfigs[in.Link]
	if !ok {
		return Observation{}, errs.E(CodeApplyBlocked,
			"network: link "+in.Link+" has no networkd configuration file (unmanaged link)",
			"reason", ReasonEvidenceIncomplete)
	}
	dropinPath, content := dhcpDropInWith(base, in)
	if _, cerr := a.caller.Call(ctx, helper.ActionFileWrite, helper.FileWritePayload{
		Path:    dropinPath,
		Content: []byte(content),
		Mode:    0o644,
	}); cerr != nil {
		if isDialFailure(cerr) {
			return Observation{}, errs.E(errs.CodeDependencyBlocked,
				"network: nas-helper is unreachable during the dhcp drop-in write: "+cerr.Error(),
				"reason", ReasonHelperUnreachable)
		}
		return Observation{}, cerr
	}
	if _, rerr := a.caller.Call(ctx, helper.ActionNetworkctlReload, helper.NetworkctlReloadPayload{}); rerr != nil {
		if isDialFailure(rerr) {
			return Observation{}, errs.E(errs.CodeDependencyBlocked,
				"network: nas-helper is unreachable during the networkctl reload: "+rerr.Error(),
				"reason", ReasonHelperUnreachable)
		}
		// 效应可能已部分发生:不折叠,落到结算窗。
	}
	return obs, nil
}

// settleInWindow 是 networkd 介导效应(DHCP 词与 netplan 布局的
// static-address 词)的有界结算窗:租约获取/drop-in 地址编程需要时间,
// 单次重观察会把「还在路上」读成「未生效」(假阴)。窗口内逐轮重观察,
// 事实成立即结算;窗口耗尽如实 NotEffective(租约需要可达的 DHCP 服务
// 器/drop-in 需要 networkd 编程——操作员的诊断入口,不盲重试,纪律
// 4/6)。两种失败结局都携带 index 与已确认前缀(远程批的已落地前缀由
// 在册定时回退接管——组合词批里 disable 之前落地的静态地址不能因
// disable 失败而失去回退保护)。hint 是词形专属的诊断后缀。
func (a *HelperApplier) settleInWindow(ctx context.Context, obs Observation, in Intent, index, confirmed int, hint string, required ...Intent) (Observation, error) {
	deadline := a.now().Add(netdSettleWindow)
	for {
		next, err := ObserveNetwork(ctx, a.source)
		if err != nil {
			return Observation{}, errs.E(errs.CodeOperationUncertain,
				"network: intent "+itoa(index)+" ("+in.Kind+") was dispatched but re-observation failed; the effect may have landed ("+err.Error()+")",
				"reason", ReasonSettleUnproven,
				"index", itoa(index), "confirmedCount", itoa(confirmed))
		}
		obs = next
		holds := intentHolds(obs, in)
		if holds {
			for _, preserved := range required {
				if !intentHolds(obs, preserved) {
					holds = false
					break
				}
			}
		}
		if holds {
			return obs, nil
		}
		if !a.now().Before(deadline) {
			return Observation{}, errs.E(CodeApplyBlocked,
				"network: intent "+itoa(index)+" ("+in.Kind+") did not take effect within the settle window; the observed state, not the exit code, is the settlement"+hint,
				"reason", ReasonIntentNotEffective,
				"index", itoa(index), "confirmedCount", itoa(confirmed))
		}
		time.Sleep(netdSettlePoll)
	}
}

// settlementBlocked 报告结算 in 所需的证据面在 obs 里是否缺席(纪律 5:
// 诚实降级——路由证据缺口的 PARTIAL 观察不得把"未知"读成"缺席";
// 链路创建类意图的设备类型/键值与 bond-primary 的 primary 键只有 -d
// 明细面可证,明细面缺席时「设备没建成/primary 未生效」不可证)。
// 地址/链路面是 fail-closed 证据(ObserveNetwork 对源失败整次报错),
// 到得了这里即完整;路由面与 -d 明细面是 PARTIAL 降级面,必须显式检查。
func settlementBlocked(obs Observation, in Intent) bool {
	if in.Kind == IntentKindRouteAdd || in.Kind == IntentKindRouteRemove {
		return obs.SourceErrs["route"] != ""
	}
	if needsLinkDetail(in.Kind) {
		return !obs.HaveLinkDetail
	}
	return false
}

// intentHolds 判定一条 canonical 意图承诺的事实是否被观察支持(唯一
// 结算依据):增=事实在场,删=事实缺席。链路整体缺席时地址事实按缺席
// 处理(删意图成立;后续意图的前提由步进预检拦截)。链路级意图按内核
// 设备名(BaseName)匹配;bond/vlan/bridge 的键值事实(mode/miimon/
// vlan id+母口/stp)与 bond 的 primary 键读 -d 明细面,创建参数与观测
// 词同域(canonical 化保证)。vlan 的母口事实在观测名的 '@' 后缀(实机
// 钉定形态)。
func intentHolds(obs Observation, in Intent) bool {
	switch in.Kind {
	case IntentKindAddrAdd:
		for _, l := range obs.Links {
			if l.Name != in.Link {
				continue
			}
			for _, a := range l.Addrs {
				if a.CIDR == in.Addr {
					return true
				}
			}
		}
		return false
	case IntentKindAddrRemove:
		for _, l := range obs.Links {
			if l.Name != in.Link {
				continue
			}
			for _, a := range l.Addrs {
				if a.CIDR == in.Addr {
					return false
				}
			}
		}
		return true
	case IntentKindRouteAdd:
		for _, r := range obs.Routes {
			if routeMatchesIntent(r, in.Dst, in.Via, in.Dev) {
				return true
			}
		}
		return false
	case IntentKindRouteRemove:
		for _, r := range obs.Routes {
			if routeMatchesIntent(r, in.Dst, in.Via, in.Dev) {
				return false
			}
		}
		return true
	case IntentKindBondCreate:
		l, ok := linkByBaseName(obs, in.Link)
		if !ok || l.DevKind != "bond" || l.Detail == nil {
			return false
		}
		return l.Detail.BondMode == in.Mode && l.Detail.BondMiimon == in.Miimon
	case IntentKindVLANCreate:
		l, ok := linkByBaseName(obs, in.Link)
		if !ok || l.DevKind != "vlan" || l.Detail == nil {
			return false
		}
		return l.Detail.VLANID == in.VlanID && strings.HasSuffix(l.Name, "@"+in.Parent)
	case IntentKindBridgeCreate:
		l, ok := linkByBaseName(obs, in.Link)
		if !ok || l.DevKind != "bridge" || l.Detail == nil {
			return false
		}
		return l.Detail.BridgeSTP == (in.STP == "on")
	case IntentKindLinkRemove:
		_, ok := linkByBaseName(obs, in.Link)
		return !ok
	case IntentKindLinkMaster:
		l, ok := linkByBaseName(obs, in.Link)
		return ok && l.Master == in.Parent
	case IntentKindLinkUnmaster:
		l, ok := linkByBaseName(obs, in.Link)
		// 链路整体缺席时「未收编」按缺席事实成立(AddrRemove 的「链路
		// 缺席时地址事实按缺席处理」同一形态;回退反演依赖此形态:对
		// before 不存在的设备,脱离是可证的空事实)。
		return !ok || l.Master == ""
	case IntentKindBondPrimary:
		// 结算锚 = -d 明细的 primary 键(实机钉定:只在主成员已收编后
		// 回显;canonical 化不涉及——成员名按内核名逐字比对)。
		l, ok := linkByBaseName(obs, in.Link)
		if !ok || l.DevKind != "bond" || l.Detail == nil {
			return false
		}
		return l.Detail.BondPrimary == in.Parent
	case IntentKindMTUSet:
		// 结算锚 = addr 面链路头的 mtu 值(fail-closed 证据;canonical 化
		// 不涉及——数值轴,读回值与意图值整数比对)。链路整体缺席 =
		// 事实不成立(设备在动作与重观察之间消失;后续意图由步进预检拦)。
		l, ok := linkByBaseName(obs, in.Link)
		return ok && l.MTU == in.MTU
	case IntentKindFirewallRuleAdd:
		// 结算锚:台账里以本 ID 在场的 managed 规则(comment 凭证精确
		// 匹配;handle 无关——重铸后句柄必换)。ID 双形取键(提交形
		// Rule.ID/反演形 RuleID;canonical 化统一回填,兜底防呆)。
		if obs.Firewall == nil {
			return false
		}
		id := in.RuleID
		if id == "" && in.Rule != nil {
			id = in.Rule.ID
		}
		_, _, ok := FindFirewallRule(*obs.Firewall, id)
		return ok
	case IntentKindFirewallRuleRemove:
		// 结算锚:台账里本 ID 不在场。台账缺席由 settlementBlocked 先拦
		// (UNCERTAIN),到得了这里即台账完整、缺席即成立。
		if obs.Firewall == nil {
			return false
		}
		_, _, ok := FindFirewallRule(*obs.Firewall, in.RuleID)
		return !ok
	case IntentKindDHCPEnable:
		// 结算锚 = 观察面 addr.Dynamic(真机竖切钉定:租约事实)。
		// 链路整体缺席 = 无租约 = disable 形成立/enable 形不成立
		// (缺席语义与 link-unmaster 同形)。
		return linkHasDynamicAddr(obs, in.Link)
	case IntentKindDHCPDisable:
		return !linkHasDynamicAddr(obs, in.Link)
	}
	return false
}

// linkByBaseName 是按内核设备名的观察查找。
func linkByBaseName(obs Observation, name string) (Link, bool) {
	for _, l := range obs.Links {
		if l.BaseName == name {
			return l, true
		}
	}
	return Link{}, false
}

// isDialFailure 判定 helper 呼叫错误是否为拨号失败(socket 缺席/未监听
// /权限)——效应未发出的依赖缺席;与 cmd/nasd 装配层的 isDialFailure 同
// 一规则,域侧独立实现(域不 import 装配层私有符号)。
func isDialFailure(err error) bool {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return true
	}
	return errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.ENOENT)
}

// isDeterministicRefusal 判定 helper 呼叫错误是否为零效应的确定性决策
// (pre-spawn 门/未知动作/payload 形状/身份门/启动配置)——这些结局在
// spawn 之前判定,零效应可证,逐字透传;INVOCATION_*(已派发效应)与
// 未分类结局不在此列,一律重观察结算。
func isDeterministicRefusal(err error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	switch e.Code {
	case helper.CodeHelperGateRefused, helper.CodeActionUnknown,
		helper.CodeHelperIdentityRefused, helper.CodeHelperConfigInvalid,
		errs.CodeSchemaInvalid:
		return true
	}
	return false
}

// withPrefix 给执行腿错误补下标与已确认前缀 detail(远程批的部分落地
// 结算读 Details["confirmedCount"];已携带同键的错误原样返回——结算窗
// 路径自己携带,不二次覆写)。非 typed 错误原样上浮(无账可记,调用方
// 按零前缀裁决)。
func withPrefix(err error, index, confirmed int) error {
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["confirmedCount"] != "" {
		return err
	}
	return withDetail(withDetail(err, "index", itoa(index)), "confirmedCount", itoa(confirmed))
}

// InvertPlan 反演一次变更计划为恢复依据(纯函数):逆序逐条词表互换
// (AddrAdd↔AddrRemove、RouteAdd↔RouteRemove)。route-remove 的反演从
// 变更前观察取回完整路由轴(删除意图允许缺省轴,重加意图必须携带观察
// 到的 via/dev/metric);每条反演意图必须在 before 观察中成立——恢复
// 依据锚定在变更前的观察事实上,计划与观察矛盾的批拒绝产出回退依据。
// 决策锚先验:与 Apply 同一条 digest 复核,旧批/被改批不给回退依据。
func InvertPlan(plan ApplyPlan, before Observation) ([]Intent, error) {
	inverted, _, err := invertPlanWithSource(plan, before)
	return inverted, err
}

// invertPlanWithSource 是 InvertPlan 的出处版:并行返回每条反演意图在
// 批内的来源下标(回退渲染按来源词的落地形态选回退车——netplan 布局
// 的 addr-add 落配置面,其反演 addr-remove 的撤销=移除 drop-in 而非
// 内核 ip addr del,naslo-iikt)。
func invertPlanWithSource(plan ApplyPlan, before Observation) ([]Intent, []int, error) {
	if plan.PlanDigest == "" || plan.PlanDigest != PlanDigest(plan.Intents) {
		return nil, nil, errs.E(CodeApplyBlocked,
			"network: plan does not match its confirmed digest; refusing to derive a rollback basis from a stale or mutated batch",
			"reason", ReasonPlanDigestMismatch)
	}
	if len(plan.Intents) == 0 {
		return nil, nil, errs.E(CodeIntentInvalid, "network: intent batch is empty", "field", "intents")
	}
	out := make([]Intent, 0, len(plan.Intents))
	sources := make([]int, 0, len(plan.Intents))
	for i := len(plan.Intents) - 1; i >= 0; i-- {
		invs, err := invertOne(plan.Intents[i], before)
		if err != nil {
			return nil, nil, errs.E(CodeApplyBlocked, err.Error(),
				"reason", ReasonRollbackAnchorMissing, "index", itoa(i))
		}
		for _, inv := range invs {
			if !intentHolds(before, inv) {
				return nil, nil, errs.E(CodeApplyBlocked,
					"network: rollback intent "+itoa(i)+" does not hold against the pre-change observation; the rollback basis is anchored to evidence, not the plan's assumptions",
					"reason", ReasonRollbackAnchorMissing, "index", itoa(i))
			}
			sources = append(sources, i)
		}
		out = append(out, invs...)
	}
	return out, sources, nil
}

// invertOne 反演单条意图。RouteRemove 允许按声明轴缺省匹配,反演时从
// before 取回每条被匹配路由的完整轴(可能多条:同目的不同出口/度量),
// 逐条产出重加意图(逆序)。link-remove 的反演从 before 的 -d 明细面取
// 回创建轴(bond 的 mode/miimon、vlan 的母口+id、bridge 的 stp);明细
// 面缺席或类型不在创建词表(物理口等)的删除没有可证的重建依据,拒绝
// 产出回退依据。bond-primary 的反演从 before 的 -d 明细面取回原主成员
// (改回原 primary);before 不可证 primary 时拒绝产出(词表没有清空
// primary 的词,见 case 内注)。
func invertOne(in Intent, before Observation) ([]Intent, error) {
	switch in.Kind {
	case IntentKindAddrAdd:
		// 意图层反演 = address-remove;回退车按来源词的落地形态在渲染
		// 侧选:netplan 布局 add 落配置面(Address= drop-in),撤销 =
		// 移除 drop-in + reload(内核地址是 networkd 的读回效应,直接
		// ip addr del 挡不住配置面),见 addrDropInRollbackLine。
		return []Intent{{Kind: IntentKindAddrRemove, Link: in.Link, Addr: in.Addr}}, nil
	case IntentKindAddrRemove:
		return []Intent{{Kind: IntentKindAddrAdd, Link: in.Link, Addr: in.Addr}}, nil
	case IntentKindRouteAdd:
		return []Intent{{Kind: IntentKindRouteRemove, Dst: in.Dst, Via: in.Via, Dev: in.Dev}}, nil
	case IntentKindRouteRemove:
		var out []Intent
		for i := len(before.Routes) - 1; i >= 0; i-- {
			r := before.Routes[i]
			if !routeMatchesIntent(r, in.Dst, in.Via, in.Dev) {
				continue
			}
			dst := r.Dst
			if r.Default {
				dst = routeDstDefault
			}
			out = append(out, Intent{Kind: IntentKindRouteAdd, Dst: dst, Via: r.Via, Dev: r.Dev, Metric: r.Metric})
		}
		if len(out) == 0 {
			return nil, errors.New("network: route to restore is not present in the pre-change observation")
		}
		return out, nil
	case IntentKindBondCreate, IntentKindVLANCreate, IntentKindBridgeCreate:
		return []Intent{{Kind: IntentKindLinkRemove, Link: in.Link}}, nil
	case IntentKindLinkRemove:
		l, ok := linkByBaseName(before, in.Link)
		if !ok {
			return nil, errors.New("network: link to restore is not present in the pre-change observation")
		}
		switch {
		case l.DevKind == "bond" && l.Detail != nil:
			return []Intent{{Kind: IntentKindBondCreate, Link: l.BaseName,
				Mode: l.Detail.BondMode, Miimon: l.Detail.BondMiimon}}, nil
		case l.DevKind == "vlan" && l.Detail != nil:
			_, parentName, found := strings.Cut(l.Name, "@")
			if !found {
				return nil, errors.New("network: vlan parent is not visible in the pre-change observation")
			}
			return []Intent{{Kind: IntentKindVLANCreate, Link: l.BaseName,
				Parent: parentName, VlanID: l.Detail.VLANID}}, nil
		case l.DevKind == "bridge" && l.Detail != nil:
			stp := "off"
			if l.Detail.BridgeSTP {
				stp = "on"
			}
			return []Intent{{Kind: IntentKindBridgeCreate, Link: l.BaseName, STP: stp}}, nil
		default:
			return nil, errors.New("network: link kind " + l.DevKind + " is not expressible in the rollback creation vocabulary")
		}
	case IntentKindLinkMaster:
		return []Intent{{Kind: IntentKindLinkUnmaster, Link: in.Link}}, nil
	case IntentKindLinkUnmaster:
		l, ok := linkByBaseName(before, in.Link)
		if !ok || l.Master == "" {
			return nil, errors.New("network: the master to restore is not visible in the pre-change observation")
		}
		return []Intent{{Kind: IntentKindLinkMaster, Link: in.Link, Parent: l.Master}}, nil
	case IntentKindBondPrimary:
		// primary 轴的回退=改回变更前观察证明的那一个 primary。变更前
		// 观察没有可证的 primary(键只在主成员已收编后回显——创建/预设
		// 时点不可证,实机钉定)时,本词表没有「清空 primary」的词(内核
		// 缺省的主成员不是设备名,不凭想象造词)——回退依据拒绝产出
		// (ReasonRollbackAnchorMissing),保守方向:带 bond-primary 的批
		// 要么变更前已有可证 primary,要么整批没有回退依据,操作员知情
		// 选择,不给「回退后 primary 悬空」的脚本。
		l, ok := linkByBaseName(before, in.Link)
		if !ok || l.DevKind != "bond" || l.Detail == nil || l.Detail.BondPrimary == "" {
			return nil, errors.New("network: the primary to restore is not visible in the pre-change observation (the primary key is only echoed once the member is enslaved)")
		}
		return []Intent{{Kind: IntentKindBondPrimary, Link: in.Link, Parent: l.Detail.BondPrimary}}, nil
	case IntentKindFirewallRuleAdd:
		// 反演 = 删除该 ID。删除寻址是 ID(句柄在执行时点由领域从当前
		// 观察解析——变更前句柄不存在,nft 删除只认 handle 实机钉定,
		// 脚本车对 fw-add 批的裁决见 rollbackLine)。反演在 before 成立:
		// ID 缺席 = 删除事实可证。
		return []Intent{{Kind: IntentKindFirewallRuleRemove, RuleID: in.Rule.ID}}, nil
	case IntentKindFirewallRuleRemove:
		// 反演 = 从 before 台账取回规则原文逐字节重铸(comment 凭证随
		// 字节恢复,归属不变;句柄必换——重铸是新规则,结算锚是 ID 在场,
		// 与句柄无关)。before 台账缺席该 ID = 反演不可证,拒绝。
		if before.Firewall == nil {
			return nil, errors.New("network: the firewall ruleset ledger is absent from the pre-change observation")
		}
		chain, entry, ok := FindFirewallRule(*before.Firewall, in.RuleID)
		if !ok {
			return nil, errors.New("network: the firewall rule to restore is not present in the pre-change observation")
		}
		return []Intent{{Kind: IntentKindFirewallRuleAdd, RuleID: in.RuleID,
			Rule:     &FirewallRule{Direction: fwDirectionByChain[chain]},
			RuleSpec: entry.Raw}}, nil
	case IntentKindDHCPEnable, IntentKindDHCPDisable:
		// 反演 = 对侧词(同为覆写词 drop-in,双向对称可证):enable 的
		// 反演在 before 无动态租约时成立(缺席可证),disable 的反演在
		// before 有动态租约时成立(在场可证)——预检已按同锚裁决,这里
		// 的 holds 复核天然一致。
		inv := IntentKindDHCPDisable
		if in.Kind == IntentKindDHCPDisable {
			inv = IntentKindDHCPEnable
		}
		return []Intent{{Kind: inv, Link: in.Link}}, nil
	case IntentKindMTUSet:
		// 反演 = 改回变更前观察证明的 MTU 值(addr 面链路头逐字回读;
		// mtu 值在链路在场时恒可证——addr 头行无 mtu 是解析期协议偏差,
		// 到不了观察产物)。before 缺席该链路 = 无可证恢复依据,拒绝
		// 产出(ReasonRollbackAnchorMissing 同族)。
		l, ok := linkByBaseName(before, in.Link)
		if !ok {
			return nil, errors.New("network: the link whose mtu to restore is not present in the pre-change observation")
		}
		return []Intent{{Kind: IntentKindMTUSet, Link: in.Link, MTU: l.MTU}}, nil
	}
	return nil, errs.E(CodeIntentInvalid,
		"network: intent kind outside the closed vocabulary", "kind", in.Kind)
}

// RenderRollbackScript 渲染回退产物:可人审计的纯 ip 脚本(逐行一条
// ip 命令,无 shell 逻辑——宿主定时机制直接执行,独立于 nasd 与
// nas-helper 的存活;§10 逐字「不接管外部 timer」)。恢复依据经
// InvertPlan 锚定在 before 观察上。执行结局不归脚本自证:回退落地后
// 的核实仍以观察面复核为准(纪律 1);逐行失败不阻断其余行(尽力恢复,
// 结局由观察复核)。generatedAt 由调用方注入(纯函数,无内部时钟)。
func RenderRollbackScript(plan ApplyPlan, before Observation, generatedAt time.Time) (string, error) {
	// netplan 布局的 static-address 词(naslo-iikt):落地在配置面
	// (Address= drop-in),撤销 = drop-in 移除 + reload——非纯 ip 单命令,
	// 裸脚本车表达不了(dhcp 词同款裁决);其回退车是宿主定时车脚本。
	for _, in := range plan.Intents {
		if addrLandsInConfigFace(before, in) {
			return "", errs.E(CodeApplyBlocked,
				"network: a static-address on the netplan layout lands in the networkd config face (Address= drop-in) and its undo is a drop-in removal plus a networkctl reload — not expressible as a raw ip script line; the rollback vehicle is the host timed rollback script (the naslo-dz8.2 renderer, architecture.md §10)",
				"reason", ReasonRollbackAnchorMissing)
		}
	}
	inverted, err := InvertPlan(plan, before)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# naslo 网络回退脚本(naslo-dz8.1;architecture.md §10)。\n")
	b.WriteString("#\n")
	b.WriteString("# plan digest: " + plan.PlanDigest + "\n")
	b.WriteString("# generated:   " + generatedAt.UTC().Format(time.RFC3339) + "\n")
	b.WriteString("#\n")
	b.WriteString("# 恢复依据:逆序反演上述计划批的全部意图,每条反演已在变更前\n")
	b.WriteString("# 观察中核证。逐行一条 ip 命令,可人审计;登记前必须逐行审查。\n")
	b.WriteString("# 执行主体是宿主定时机制(systemd-run/at 类登记,归 naslo-dz8.2),\n")
	b.WriteString("# 独立于 nasd 与 nas-helper 的存活;本脚本不接管 timer。\n")
	b.WriteString("# 逐行失败不阻断其余行(尽力恢复);回退落地后的核实以观察面\n")
	b.WriteString("# 复核为准,脚本的退出状态不是生效证据。\n")
	for _, in := range inverted {
		line, err := rollbackLine(in)
		if err != nil {
			return "", err
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String(), nil
}

// rollbackLine 把一条反演意图渲染成纯 ip 命令行(argv 渲染函数与
// helper 动作族同源——脚本与执行腿的拼写单一来源)。
func rollbackLine(in Intent) (string, error) {
	var args []string
	switch in.Kind {
	case IntentKindAddrAdd:
		args = helper.AddrAddArgs(in.Addr, in.Link)
	case IntentKindAddrRemove:
		args = helper.AddrDelArgs(in.Addr, in.Link)
	case IntentKindRouteAdd:
		args = helper.RouteAddArgs(in.Dst, in.Via, in.Dev, in.Metric)
	case IntentKindRouteRemove:
		args = helper.RouteDelArgs(in.Dst, in.Via, in.Dev)
	case IntentKindBondCreate, IntentKindVLANCreate, IntentKindBridgeCreate:
		kind := map[string]string{
			IntentKindBondCreate: "bond", IntentKindVLANCreate: "vlan", IntentKindBridgeCreate: "bridge",
		}[in.Kind]
		args = helper.LinkAddArgs(helper.LinkPayload{
			Name: in.Link, Kind: kind, Mode: in.Mode, Miimon: in.Miimon,
			Parent: in.Parent, VlanID: in.VlanID, STP: in.STP,
		})
	case IntentKindLinkRemove:
		args = helper.LinkDelArgs(in.Link)
	case IntentKindLinkMaster:
		args = helper.LinkMasterArgs(in.Link, in.Parent)
	case IntentKindLinkUnmaster:
		args = helper.LinkNomasterArgs(in.Link)
	case IntentKindBondPrimary:
		args = helper.LinkPrimaryArgs(in.Link, in.Parent)
	case IntentKindFirewallRuleAdd:
		// 重铸形(反演产物):观察原文逐 token 重加,凭证随字节恢复,
		// 产物行是 nft 命令(脚本双族:ip 行 + nft 行,各自逐行可审计)。
		// 操作员提交形(Rule 语义轴)不进回退产物——它的反演是删除,
		// 走下一条(句柄裁决)。
		if in.RuleSpec != "" && in.Rule != nil {
			// 重铸 token 词形门(naslo-sk8o6):comment 是规则作者任意串,
			// 观察原文可能携带引号/分号/反引号等 shell 语法字节——产物
			// 行要进 root 执行的回退脚本,词表外字节 typed 拒绝(渲染器
			// 不发射,helper 词表门是第二道)。
			if !helper.FwRawTokensOK(in.RuleSpec) {
				return "", errs.E(CodeApplyBlocked,
					"network: the observed firewall rule text carries bytes outside the re-mintable token vocabulary (comment text is author-controlled); the rollback line is refused rather than rendered with shell metacharacters",
					"reason", ReasonExternalRuleUnsafe)
			}
			return "nft " + strings.Join(helper.FwAddRawArgs(fwChainByDirection[in.Rule.Direction], in.RuleSpec), " "), nil
		}
		return "", errs.E(CodeApplyBlocked,
			"network: a firewall rule addition has no pre-renderable rollback line: nft deletion is handle-only (pinned grammar: expected any of: handle) and the handle does not exist before the change; the rollback vehicle for rule additions is the helper-mediated timer action (naslo-dz8.2 seam)",
			"reason", ReasonRollbackAnchorMissing)
	case IntentKindFirewallRuleRemove:
		return "", errs.E(CodeApplyBlocked,
			"network: a firewall rule removal inverts to a re-mint (no line here), but an addition in this batch leaves its deletion unrenderable: nft deletion is handle-only and the handle does not exist before the change; the helper-mediated timer vehicle is the naslo-dz8.2 seam",
			"reason", ReasonRollbackAnchorMissing)
	case IntentKindDHCPEnable, IntentKindDHCPDisable:
		// DHCP 的反演是对侧 drop-in 词——产物是 file.write+reload 两段
		// 编排,裸脚本行表达不了(写文件不是 ip/nft 单命令);回退车=
		// 宿主定时车脚本(naslo-dz8.2 的 RenderTimedRollbackScript 渲染
		// 文件写+reload 行,drop-in 锚取自 before 观察台账;§10 逐字「复
		// 用宿主支持的 NAS 关联定时动作或 helper」)。本渲染器(dz8.1 纯
		// ip 脚本车)typed 拒绝。
		return "", errs.E(CodeApplyBlocked,
			"network: a dhcp change inverts to the opposite drop-in word, but its vehicle is a file write plus a networkctl reload — not expressible as a raw ip script line; the rollback vehicle is the host timed rollback script (the naslo-dz8.2 renderer, architecture.md §10)",
			"reason", ReasonRollbackAnchorMissing)
	case IntentKindMTUSet:
		// MTU 的反演是纯 ip 单命令(改回 before 值),裸脚本行可表达
		// (link 族渲染函数同源拼写)。
		args = helper.LinkMTUArgs(in.Link, in.MTU)
	default:
		return "", errs.E(CodeIntentInvalid,
			"network: intent kind outside the closed vocabulary", "kind", in.Kind)
	}
	return "ip " + strings.Join(args, " "), nil
}

// netdSettleWindow / netdSettlePoll 是 networkd 介导效应(DHCP 词与
// netplan 布局 static-address 词)的结算窗参数(包级变量,钉测可收窄:
// 租约获取与 drop-in 地址编程的墙钟时间无法在单测里真等)。
var (
	netdSettleWindow = 15 * time.Second
	netdSettlePoll   = time.Second
)
