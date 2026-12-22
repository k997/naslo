package network

// 回退产物:限时回退脚本(naslo-dz8.2,architecture.md §10)。两段式:
//
//	前提重验  §10 逐字「恢复前重验当前配置仍是本次变更,出现外部修改
//	          则停止自动覆盖并提供本机诊断」。核对的是本次变更承诺的
//	          事实(逐条 canonical 意图的结算锚,与域内 intentHolds 同
//	          一判定)加触碰链路的在场——范围内任何前提不成立或证据拿
//	          不到(ip 查询失败)都按漂移处理(fail-closed,纪律 5),写
//	          下 drift 结局标记后零动作退出;绝不盲覆盖。范围 = 本次
//	          变更的事实面(§10「确认与回退按本次变更范围协调」「网络
//	          领域负责判断恢复范围」),不比较全表状态:链路上与本批无
//	          关的外部事实(如 DHCP 续租的 dynamic 地址)不构成漂移。
//	回退行    纯 ip 命令(rollbackLine 渲染,dz8.1 RenderRollbackScript
//	          同一拼写来源),逐行尽力执行,逐行失败计数进结局标记;脚
//	          本的退出状态不是生效证据,结局以观察复核为准(纪律 1)。
//
// 执行主体是宿主定时机制(systemd-run transient timer 经 nas-helper
// rollback 族登记),独立于 nasd 与 nas-helper 的存活;本脚本不接管
// timer、不依赖本仓任何二进制。本机人工途径:跳过/失败时,脚本与结局
// 标记都在回退根下,可人工审查后手工执行——「无法自动保证时的本机操
// 作途径」(§10)。
//
// 渲染是纯函数:时钟(generatedAt/deadline)由调用方注入;每条反演在
// before 观察中核证(InvertPlan 锚),每条前提从 canonical 意图推导——
// 恢复依据锚定在观察事实上,不锚定在计划的乐观假设上。

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
)

// TimedScriptOptions 是渲染的注入面(产物路径与时间事实)。
type TimedScriptOptions struct {
	// ScriptPath 是脚本自身的落盘路径(头注自述用)。
	ScriptPath string
	// OutcomePath 是结局标记路径(脚本写、nasd 读)。
	OutcomePath string
	// GeneratedAt 是渲染时点(纯函数,无内部时钟)。
	GeneratedAt time.Time
	// Deadline 是限时回退的到期时点(GeneratedAt + 确认窗)。
	Deadline time.Time
	// DelaySeconds 是确认窗时长(人读头注用)。
	DelaySeconds int
}

// RenderTimedRollbackScript 渲染限时回退脚本:前提重验段(本批意图的
// 结算事实)+ 纯 ip 回退行(InvertPlan 反演,锚定 before 观察)。plan 的
// digest 先验与 Apply/InvertPlan 同一条;意图必须已 canonical 化(执行
// argv、前提拼写与观察结算同域)。
func RenderTimedRollbackScript(plan ApplyPlan, before Observation, opt TimedScriptOptions) (string, error) {
	if plan.PlanDigest == "" || plan.PlanDigest != PlanDigest(plan.Intents) {
		return "", errs.E(CodeApplyBlocked,
			"network: plan does not match its confirmed digest; refusing to derive a timed rollback from a stale or mutated batch",
			"reason", ReasonPlanDigestMismatch)
	}
	if len(plan.Intents) == 0 {
		return "", errs.E(CodeIntentInvalid, "network: intent batch is empty", "field", "intents")
	}
	for i, in := range plan.Intents {
		if err := validateIntent(in); err != nil {
			return "", errs.E(CodeIntentInvalid, err.Error(), "index", strconv.Itoa(i))
		}
	}
	inverted, sources, err := invertPlanWithSource(plan, before)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# naslo 网络限时回退脚本(naslo-dz8.2;architecture.md §10)。\n")
	b.WriteString("#\n")
	b.WriteString("# plan digest: " + plan.PlanDigest + "\n")
	b.WriteString("# generated:   " + opt.GeneratedAt.UTC().Format(time.RFC3339) + "\n")
	b.WriteString("# deadline:    " + opt.Deadline.UTC().Format(time.RFC3339) +
		" (确认窗 " + strconv.Itoa(opt.DelaySeconds) + "s,到期未确认由宿主定时单元执行本脚本)\n")
	b.WriteString("# script:      " + opt.ScriptPath + "\n")
	b.WriteString("# outcome:     " + opt.OutcomePath + "\n")
	b.WriteString("#\n")
	b.WriteString("# 两段式:先逐条重验本次变更承诺的事实(§10「恢复前重验当前配置\n")
	b.WriteString("# 仍是本次变更」)——任一前提不成立或证据拿不到,写 skipped-drift\n")
	b.WriteString("# 结局标记后零动作退出(外部修改不自动覆盖,本标记+本脚本即本机\n")
	b.WriteString("# 诊断与人工途径);前提全成立才执行第二段纯 ip 回退行(逐行尽力,\n")
	b.WriteString("# 失败计数进结局标记;退出状态不是生效证据,以观察复核为准)。\n")
	b.WriteString("# 执行主体是宿主定时单元(systemd-run transient timer),独立于\n")
	b.WriteString("# nasd 与 nas-helper 的存活;本脚本不接管 timer。\n")

	b.WriteString("\n")
	b.WriteString("out=\"" + opt.OutcomePath + "\"\n")
	b.WriteString("drift() { printf 'skipped-drift premise=%s\\n' \"$1\" > \"$out\"; exit 0; }\n")
	b.WriteString("finish() { printf 'rolled-back failed-lines=%s\\n' \"$1\" > \"$out\"; exit 0; }\n")
	b.WriteString("# 前提谓词:与领域结算同一判定(addr 精确 CIDR 字段匹配;route 按\n")
	b.WriteString("# 意图声明的轴匹配,未声明轴为通配——routeMatchesIntent 同语义)。族\n")
	b.WriteString("# 同宽于远程词表(naslo-3ag5):地址谓词认 inet/inet6 双族行,路由谓词\n")
	b.WriteString("# 喂 v4+v6 双表(ip route show + ip -6 route show,awk 词形不变)——\n")
	b.WriteString("# v4-only 谓词会让 v6 批的回退到期必然 skipped-drift(安全网静默失效)。\n")
	b.WriteString("addr_present() {\n")
	b.WriteString("  ip -o addr show dev \"$1\" 2>/dev/null | awk -v a=\"$2\" '($3 == \"inet\" || $3 == \"inet6\") && $4 == a {f=1} END {exit !f}'\n")
	b.WriteString("}\n")
	b.WriteString("route_present() {\n")
	b.WriteString("  { ip route show 2>/dev/null; ip -6 route show 2>/dev/null; } | awk -v d=\"$1\" -v v=\"$2\" -v e=\"$3\" '\n")
	b.WriteString("    $1 == d {\n")
	b.WriteString("      via = \"\"; dev = \"\"\n")
	b.WriteString("      for (i = 2; i <= NF; i++) { if ($i == \"via\") via = $(i+1); if ($i == \"dev\") dev = $(i+1) }\n")
	b.WriteString("      if ((v == \"\" || via == v) && (e == \"\" || dev == e)) f=1\n")
	b.WriteString("    }\n")
	b.WriteString("    END { exit !f }'\n")
	b.WriteString("}\n")
	// DHCP 租约谓词:与域内结算锚同一判定(linkHasDynamicAddr——global
	// 作用域 + dynamic 旗标,双族;`ip -o addr show` 每地址一行,属性
	// 令牌逐词扫描)。disable 的承诺事实=本谓词为假;enable 的承诺事实
	// =本谓词为真。
	b.WriteString("dhcp_lease_present() {\n")
	b.WriteString("  ip -o addr show dev \"$1\" 2>/dev/null | awk '\n")
	b.WriteString("    $3 == \"inet\" || $3 == \"inet6\" {\n")
	b.WriteString("      g = 0; d = 0\n")
	b.WriteString("      for (i = 4; i <= NF; i++) { if ($i == \"global\") g = 1; if ($i == \"dynamic\") d = 1 }\n")
	b.WriteString("      if (g && d) f = 1\n")
	b.WriteString("    }\n")
	b.WriteString("    END { exit !f }'\n")
	b.WriteString("}\n")

	// 触碰链路的在场守卫:链路消失是范围内的事实变化(外部或其他变更),
	// 地址/路由前提的取证面随之残缺——fail-closed 按漂移停止。
	b.WriteString("\n")
	seen := map[string]bool{}
	for _, l := range touchedLinks(plan.Intents) {
		if seen[l] {
			continue
		}
		seen[l] = true
		// drift 标签同按 %q 插值(naslo-ehjgv):裸 %s 在 ifname 含引号/
		// 分号时把注入字节直接拼进 root 执行的 /bin/sh 行(helper 词表门
		// 会拒,但渲染器自身不得发射词表外形状)。
		b.WriteString(fmt.Sprintf("ip link show dev %q >/dev/null 2>&1 || drift %q\n", l, "link:"+l))
	}

	// 前提段:逐条 canonical 意图的结算事实(在场/缺席)。netplan 布局
	// 的 static-address 词前提锚在配置面证据(naslo-iikt:内核地址是
	// networkd 的读回效应,任何后续 reload 都会重编它——ftlq R1 钉定
	// reload 清内核级外来地址;变更自身可持久的证据是我们落下的
	// Address= drop-in,撤销也作用于同一锚)。
	b.WriteString("\n")
	for i, in := range plan.Intents {
		label := strconv.Itoa(i)
		switch in.Kind {
		case IntentKindAddrAdd:
			if addrLandsInConfigFace(before, in) {
				p, _ := addrDropInWith(before.NetworkdConfigs[in.Link], in)
				b.WriteString(fmt.Sprintf("test -f %q || drift %q\n",
					p, label+":addr-config:"+in.Link+":"+in.Addr))
				continue
			}
			b.WriteString(fmt.Sprintf("addr_present %q %q || drift %q\n",
				in.Link, in.Addr, label+":addr-present:"+in.Link+":"+in.Addr))
		case IntentKindAddrRemove:
			b.WriteString(fmt.Sprintf("addr_present %q %q && drift %q\n",
				in.Link, in.Addr, label+":addr-absent:"+in.Link+":"+in.Addr))
		case IntentKindRouteAdd:
			b.WriteString(fmt.Sprintf("route_present %q %q %q || drift %q\n",
				in.Dst, in.Via, in.Dev, label+":route-present:"+in.Dst))
		case IntentKindRouteRemove:
			b.WriteString(fmt.Sprintf("route_present %q %q %q && drift %q\n",
				in.Dst, in.Via, in.Dev, label+":route-absent:"+in.Dst))
		case IntentKindDHCPDisable:
			// disable 的承诺事实 = 链路已无 dynamic 全局地址(netplan 布局:
			// DHCP=no 使 networkd 移除租约地址——与执行腿的结算窗同一锚,
			// 写后必观察的事实,不是 reload ACK)。
			b.WriteString(fmt.Sprintf("dhcp_lease_present %q && drift %q\n",
				in.Link, label+":dhcp-active:"+in.Link))
		default:
			// 远程面词表门已在入口拒绝其余 kind(dhcp-enable 仍在词表外);
			// 到不了这里是装配事故。
			return "", errs.E(CodeIntentInvalid,
				"network: intent kind outside the remote-change vocabulary", "kind", in.Kind)
		}
	}

	// 回退段:纯 ip 行(反演序),逐行失败计数;DHCP 反演词是文件写+
	// reload 两段编排(dhcpRollbackLine,drop-in 锚取自 before 观察的
	// networkd 台账);netplan 布局的 static-address 反演词只移除该 CIDR
	// 的独立 drop-in + reload(addrDropInRollbackLine,撤销落在配置面)。
	b.WriteString("\n")
	b.WriteString("failed=0\n")
	for k, inv := range inverted {
		src := plan.Intents[sources[k]]
		var line string
		var err error
		switch {
		case dhcpKinds[inv.Kind]:
			line, err = dhcpRollbackLine(inv, before)
		case inv.Kind == IntentKindAddrRemove && src.Kind == IntentKindAddrAdd && addrLandsInConfigFace(before, src):
			line, err = addrDropInRollbackLine(src, before)
		default:
			line, err = rollbackLine(inv)
		}
		if err != nil {
			return "", err
		}
		b.WriteString(line + " || failed=$((failed+1))\n")
	}
	b.WriteString("finish \"$failed\"\n")
	return b.String(), nil
}

// dhcpRollbackLine 把反演出的 DHCP 词渲染成定时车的回退行:drop-in 文件
// 写 + networkctl reload(裸 ip 表达不了;定时车独立于 nasd 与 nas-helper
// 存活——§10,故不经 helper,直接 shell 原语)。drop-in 路径取自 before
// 观察的 networkd 台账(生效 .network 同目录/<base>.d/naslo-dhcp.conf,
// naslo-t55k 实钉:netplan 布局的生效文件在 /run)——回退词由计划冻结
// 时的观察事实推导,不凭计划输入想象;台账缺席该链路 = drop-in 锚不可
// 证,拒绝产出(ReasonRollbackAnchorMissing 同族)。内容词:enable 反演
// (dhcp-disable 的回退)= 计划冻结时观察台账的原 DHCP= 词
// (frozenDHCPWord;§10 逐字「恢复词取自计划冻结时的观察台账」——原
// DHCP=yes 的链路回退后 v6 租约也要回来,恒 ipv4 会把双栈链路回退成单
// 栈,naslo-ptcm G);disable 反演恒 DHCP=no。drop-in 标量键后写胜。
func dhcpRollbackLine(in Intent, before Observation) (string, error) {
	if !before.HaveNetworkd || before.NetworkdConfigs == nil {
		return "", errs.E(CodeApplyBlocked,
			"network: the networkd config plane is absent from the pre-change observation; the dhcp drop-in anchor is not provable",
			"reason", ReasonRollbackAnchorMissing)
	}
	base, ok := before.NetworkdConfigs[in.Link]
	if !ok {
		return "", errs.E(CodeApplyBlocked,
			"network: link "+in.Link+" has no networkd configuration file in the pre-change observation; the dhcp drop-in anchor is not provable",
			"reason", ReasonRollbackAnchorMissing)
	}
	dropinPath, content := dhcpDropInWith(base, in)
	if in.Kind != IntentKindDHCPDisable {
		word, werr := frozenDHCPWord(before, in.Link)
		if werr != nil {
			return "", werr
		}
		content = dhcpDropInContent(in.Kind, word)
	}
	return fmt.Sprintf("printf %q > %q && networkctl reload", content, dropinPath), nil
}

// addrDropInRollbackLine 把 netplan 布局落配置面的 static-address 词渲染
// 成定时车的回退行:rm 本域 drop-in + networkctl reload(撤销落在配置面
// ——地址的配置权回到 .network 自身,内核面随 networkd 配置收敛;直接
// ip addr del 挡不住配置面,naslo-iikt)。drop-in 路径取自 before 观察
// 的 networkd 台账(dhcpRollbackLine 同锚纪律);台账缺席 = 锚不可证,
// 拒绝产出(ReasonRollbackAnchorMissing 同族)。
func addrDropInRollbackLine(in Intent, before Observation) (string, error) {
	if !before.HaveNetworkd || before.NetworkdConfigs == nil {
		return "", errs.E(CodeApplyBlocked,
			"network: the networkd config plane is absent from the pre-change observation; the static-address drop-in anchor is not provable",
			"reason", ReasonRollbackAnchorMissing)
	}
	base, ok := before.NetworkdConfigs[in.Link]
	if !ok {
		return "", errs.E(CodeApplyBlocked,
			"network: link "+in.Link+" has no networkd configuration file in the pre-change observation; the static-address drop-in anchor is not provable",
			"reason", ReasonRollbackAnchorMissing)
	}
	dropinPath, _ := addrDropInWith(base, in)
	return fmt.Sprintf("rm -f %q && networkctl reload", dropinPath), nil
}

// touchedLinks 列出意图批触碰的链路名(地址意图的 Link、路由意图的
// Dev、DHCP 意图的 Link——链路消失时 dhcp 前提谓词空输入会假阴通过,
// 在场守卫必须先拦,守卫顺序按批序,稳定可审计)。
func touchedLinks(intents []Intent) []string {
	var out []string
	for _, in := range intents {
		switch in.Kind {
		case IntentKindAddrAdd, IntentKindAddrRemove:
			out = append(out, in.Link)
		case IntentKindRouteAdd, IntentKindRouteRemove:
			if in.Dev != "" {
				out = append(out, in.Dev)
			}
		case IntentKindDHCPEnable, IntentKindDHCPDisable:
			out = append(out, in.Link)
		}
	}
	return out
}

// 回退结局标记的封闭词形(脚本写、nasd 读;一行 key=value 风格)。
const (
	// RollbackOutcomeRolledBack:回退行已执行,failed-lines = 失败计数
	// (0 = 全部行成功退出;逐行失败不阻断,结局以观察复核为准)。
	RollbackOutcomeRolledBack = "rolled-back"
	// RollbackOutcomeSkippedDrift:前提重验不成立/证据残缺——零动作退
	// 出,premise 携带首个失败前提(本机诊断的入口词形)。
	RollbackOutcomeSkippedDrift = "skipped-drift"
)

// RollbackOutcome 是结局标记的 typed 投影。
type RollbackOutcome struct {
	Kind        string // rolled-back | skipped-drift
	FailedLines int    // rolled-back:失败的回退行数
	Premise     string // skipped-drift:首个不成立的前提(label)
}

// ParseRollbackOutcome 解析结局标记的一行文本;解不出承诺形状 = typed
// 失败(标记被外部改写/截断都是要声明的证据残缺,不猜)。
func ParseRollbackOutcome(line string) (RollbackOutcome, error) {
	line = strings.TrimSpace(line)
	kind, rest, found := strings.Cut(line, " ")
	if !found {
		return RollbackOutcome{}, errs.E(CodeObservationMalformed,
			"network: rollback outcome marker "+strconv.Quote(line)+" is not KEY VALUE form")
	}
	switch kind {
	case RollbackOutcomeRolledBack:
		key, val, ok := strings.Cut(strings.TrimSpace(rest), "=")
		if !ok || key != "failed-lines" {
			return RollbackOutcome{}, errs.E(CodeObservationMalformed,
				"network: rolled-back marker carries no failed-lines count")
		}
		n, err := strconv.Atoi(val)
		if err != nil || n < 0 {
			return RollbackOutcome{}, errs.E(CodeObservationMalformed,
				"network: rolled-back marker failed-lines "+strconv.Quote(val)+" is not a count")
		}
		return RollbackOutcome{Kind: kind, FailedLines: n}, nil
	case RollbackOutcomeSkippedDrift:
		key, val, ok := strings.Cut(strings.TrimSpace(rest), "=")
		if !ok || key != "premise" || val == "" {
			return RollbackOutcome{}, errs.E(CodeObservationMalformed,
				"network: skipped-drift marker carries no premise label")
		}
		return RollbackOutcome{Kind: kind, Premise: val}, nil
	default:
		return RollbackOutcome{}, errs.E(CodeObservationMalformed,
			"network: rollback outcome kind "+strconv.Quote(kind)+" is outside the vocabulary")
	}
}
