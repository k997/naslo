package appnet

// rules.go — 跨应用隔离规则集的纯合成与读回对账(零 IO,全部单测可钉)。
//
// 形状出处:实机钉死(2026-10-07,nas-a rootless podman 5.4.2 + nftables
// 1.1.x,经 `podman unshare nsenter --net=<rootless-netns> nft` 采样)——
// `nft -f` 接受本包渲染的整批脚本;`nft list table` 对同一批的回显形如
// chain 体逐行 `ip saddr <A> ip daddr <B> drop`(制表符缩进、rule 行内单
// 空格),hook 行 `type filter hook forward priority filter + 10; policy
// accept;`。VerifyReadback 只按此实测形态对账,不猜 nft 方言漂移:任何
// 解析不开或行序/内容不符都是 typed 不符(fail-closed),不是"当作通过"。

import (
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// Table / Chain 是本包在转发 netns 内自有 nftables 面的命名:独立表
// (绝不触碰 netavark/docker 的表),chain 挂 FORWARD,优先级 filter+10
// ——在引擎自有 FORWARD 规则之后评估;同 hook 的 drop 是终判,引擎规则
// 的 accept 不短路本表。
const (
	Table = "naslo_app_iso"
	Chain = "forward"
	// HookPriority 是 chain 声明里的优先级词(nft 符号形式,实机读回
	// 逐字:`priority filter + 10`)。
	HookPriority = "filter + 10"
)

// Rule 是一条有序的跨应用 drop:源在 Src 网、目的在 Dst 网的转发一律
// 丢弃。Plan 对每对有序不同子网各铸一条(A→B 与 B→A 是两条)。
type Rule struct {
	Src netip.Prefix
	Dst netip.Prefix
}

// String 渲染 rule 行(nft 语言,与 list 读回逐字同形;行内恰好单空格)。
func (r Rule) String() string {
	return fmt.Sprintf("ip saddr %s ip daddr %s drop", r.Src, r.Dst)
}

// Plan 从全部应用网子网重铸成对 drop 规则集(纯函数、确定性:同输入
// 同序同字节)。<2 个子网 = 无跨应用对,规则集为空(表与 chain 仍建,
// 隔离面"恒在场"是可对账的事实)。只收 IPv4 前缀(策展网络 v4-only
// IPAM;v6 是本模型未覆盖的面,typed 拒绝,fail-closed 不虚设覆盖);
// 掩码归一(Masked)后重叠的子网拒绝——成对模型的成立前提。
func Plan(subnets []netip.Prefix) ([]Rule, error) {
	masked := make([]netip.Prefix, 0, len(subnets))
	for i, p := range subnets {
		if !p.IsValid() {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"appnet: an app network subnet is not a valid prefix", "index", strconv.Itoa(i))
		}
		if !p.Addr().Is4() {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"appnet: only IPv4 app network subnets are covered by the pairwise model",
				"index", strconv.Itoa(i), "subnet", p.String())
		}
		masked = append(masked, p.Masked())
	}
	for i := range masked {
		for j := i + 1; j < len(masked); j++ {
			if masked[i].Overlaps(masked[j]) {
				return nil, errs.E(errs.CodeSchemaInvalid,
					"appnet: overlapping app network subnets break the pairwise isolation model",
					"a", masked[i].String(), "b", masked[j].String())
			}
		}
	}
	sort.Slice(masked, func(i, j int) bool {
		if c := masked[i].Addr().Compare(masked[j].Addr()); c != 0 {
			return c < 0
		}
		return masked[i].Bits() < masked[j].Bits()
	})
	rules := make([]Rule, 0, len(masked)*(len(masked)-1))
	for _, a := range masked {
		for _, b := range masked {
			if a != b {
				rules = append(rules, Rule{Src: a, Dst: b})
			}
		}
	}
	return rules, nil
}

// Ruleset 渲染一次整批应用的 nft 脚本(经 `nft -f` 的 stdin 投放;
// 确定性:同规则同字节)。链声明把 policy 钉在 accept——拒绝面只有
// 成对 drop 规则,保留面(栈内/私有通路/出网)由"不匹配"成立,不写
// 任何 accept 规则去放大承诺。
func Ruleset(rules []Rule) string {
	var b strings.Builder
	fmt.Fprintf(&b, "table inet %s {\n", Table)
	fmt.Fprintf(&b, "\tchain %s {\n", Chain)
	fmt.Fprintf(&b, "\t\ttype filter hook forward priority %s; policy accept;\n", HookPriority)
	for _, r := range rules {
		fmt.Fprintf(&b, "\t\t%s\n", r)
	}
	b.WriteString("\t}\n}\n")
	return b.String()
}

// VerifyReadback 把 `nft list table inet naslo_app_iso` 的输出与期望规则
// 集逐字对账:chain 声明行与每条规则(按 Plan 确定序)必须恰等;多余、
// 缺席、序异、方言解析不开都是 typed 不符——调用方必须把本函数的错误
// 当作"隔离未确认"消费(拒启),绝不折算通过。
func VerifyReadback(rules []Rule, listOutput string) error {
	lines := chainLines(listOutput)
	if len(lines) == 0 {
		return errs.E(errs.CodeDependencyBlocked,
			"appnet: the isolation table read-back is empty or unparseable; isolation is unconfirmed",
			"table", Table)
	}
	wantHook := fmt.Sprintf("type filter hook forward priority %s; policy accept;", HookPriority)
	if lines[0] != wantHook {
		return errs.E(errs.CodeDependencyBlocked,
			"appnet: the isolation chain hook does not match the declared shape; isolation is unconfirmed",
			"want", wantHook, "got", lines[0])
	}
	got := lines[1:]
	if len(got) != len(rules) {
		return errs.E(errs.CodeDependencyBlocked,
			"appnet: the isolation read-back has a different rule count; isolation is unconfirmed",
			"want", strconv.Itoa(len(rules)), "got", strconv.Itoa(len(got)),
			"rules", strings.Join(got, " | "))
	}
	for i, r := range rules {
		if got[i] != r.String() {
			return errs.E(errs.CodeDependencyBlocked,
				"appnet: the isolation read-back diverges from the declared ruleset; isolation is unconfirmed",
				"index", strconv.Itoa(i), "want", r.String(), "got", got[i])
		}
	}
	return nil
}

// chainLines 提取 list 输出里本包 chain 体的行(首行 = hook 声明,其后
// = 规则行):缩进归一为无、行内空白折叠为单空格;空行与 chain/table 的
// 包裹行丢弃。读回形态以外的任何输入(别的表、别的 chain)解析为空 =
// typed 不符,由 VerifyReadback 判。
func chainLines(listOutput string) []string {
	var out []string
	inChain := false
	for _, raw := range strings.Split(listOutput, "\n") {
		line := strings.Join(strings.Fields(raw), " ")
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "table "):
			continue
		case strings.HasPrefix(line, "chain "+Chain+" {"):
			inChain = true
		case line == "}":
			inChain = false
		default:
			if inChain {
				out = append(out, line)
			}
		}
	}
	return out
}
