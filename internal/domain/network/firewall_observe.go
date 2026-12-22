package network

// nftables 规则集枚举面(naslo-dz8.1,观察侧):`nft -a list ruleset` 的
// 解析——表/链/规则计数 + 逐规则观测记录(handle 尾注/comment 词形),
// 外加归属投影 AttributedFirewallRules:「保留其他规则/外部规则不被触
// 碰」(architecture.md §10)与外部规则保留闸(PlanFirewallChange)的
// 事实基础。
//
// 红线:本面只做枚举观察与归属归属凭证判定。本域仍没有任何防火墙写动
// 作的 helper 动作或领域意图(词表里不存在,写腿=后续批);comment 词形
// `naslo:<id>` 是 managed 的唯一凭证(写腿创建时铸造),无凭证一律
// external,永不触碰。golden 节点(trixie)无 nft userspace——枚举面在
// 该类宿主按 PARTIAL 覆盖缺口如实缺席(SourceErrs["firewall"]),写腿
// 落地后同样按能力缺席 typed 拒绝(纪律 7)。
//
// 解析纪律(原则 9):纯函数,逐字节钉在真实样本上(两件:
// netns-nft-ruleset.txt 无 -a 采集/netns-nft-ruleset-attributed.txt 带
// -a 采集,unshare -rn netns 内 nftables 逐字节,2026-10-07)。实机钉定
// 的形状事实:
//   - 表:`table <family> <name> {`;链:`chain <name> {`;命名对象
//     (set/map/counter/…):`<word>[ name] {`;行内元素表
//     (`elements = { 10.0.0.9 }`)括号按行配平,深度计数跨行正确。
//   - base chain 首行:`type filter hook input priority filter; policy
//     accept;`——priority 在 nft 1.1.7 是符号词("filter"),不是数字;
//     观测原文保留(Priority string),数字与符号两形态都不猜语义。
//   - `-a` 采集的每行带 `# handle N` 尾注(表头/链头/规则行,实采钉
//     定):文法匹配与括号计数走剥尾注后的 core,句柄作为观测事实随行。
//   - base chain 规格行的 priority 出现 `filter + 10` 复合词(-a 实采;
//     无 -a 样本是符号词 "filter")——取词到分号的观测原文,不猜语义。
//   - 规则行是链内除 base chain 规格行(type 开头)外的全部非空行:
//     逐行记录(handle/Raw/comment),不解释匹配语义。
//   - 空规则集 = 空输出(实测 exit 0 零字节)= 零表,不是错误。
//
// 证据诚实:枚举面失败(源失败/解析不动)按 PARTIAL 覆盖缺口如实携带
// (SourceErrs["firewall"]),不假装「没有防火墙」——把读不出规则集读成
// 「规则集为空」是 fail-open,禁止。

import (
	"context"
	"regexp"
	"strings"

	"naslo/internal/errs"
)

// FirewallSource 是防火墙规则集证据源的可选接口:返回 `nft -a list
// ruleset` 全文。生产实现由 cmd/nasd(已退役,naslo-mht4)/network_wiring.go 装配为 helper 只
// 读动作;测试注入 fixture。
type FirewallSource interface {
	NftRuleset(ctx context.Context) (string, error)
}

// RulesetSummary 是 nftables 规则集的枚举形状(表/链/规则计数)。
type RulesetSummary struct {
	Tables []TableSummary
}

// TableSummary 是一张表的枚举形状。
type TableSummary struct {
	Family  string // ip | ip6 | inet | arp | bridge | netdev
	Name    string
	Chains  []ChainSummary
	Objects int // 命名对象块计数(set/map/counter/quota 等,块内容不解释)
}

// ChainSummary 是一条链的枚举形状。
type ChainSummary struct {
	Name     string
	BaseType string // base chain 的 type(filter/nat/…);非 base = ""
	Hook     string // input/forward/output/…;非 base = ""
	Priority string // priority 的观测原文(符号词/数字/「filter + 10」复合词,-a 实采三形态,不猜语义)
	Policy   string // accept/drop;非 base = ""
	Rules    int    // 规则行计数(base chain 规格行不计)
	// Entries 是逐规则观测记录(-a 句柄与 comment 尾注;计数面的明细
	// 投影)。写腿的删除寻址(handle)与 managed/external 归属(comment
	// 词形)都读这里;匹配语义仍不解释。
	Entries []RuleEntry
}

// RuleEntry 是一条规则的观测记录(逐字节,匹配语义不解释)。
type RuleEntry struct {
	// Handle 是 `nft -a` 的句柄尾注(`# handle N`,观测原文;无 -a 的
	// 采集缺席 = "")。写腿按句柄删除,句柄只在 -a 面可证。
	Handle string
	// Raw 是剥掉 handle 尾注后的规则行原文(comment 词形原样保留)。
	Raw string
	// Comment 是规则 `comment "<text>"` 的原文(缺席 = "")——managed
	// 归属的唯一凭证(`naslo:<id>` 前缀,写腿创建时铸造)。
	Comment string
}

// ParseNftRuleset 解析 `nft list ruleset` 全文为枚举形状。行级状态机 +
// 括号深度:深度 0 只认 `table <family> <name> {`(其他非空行是钉定
// 协议偏差);表深度认 `chain`/命名对象块/`}`;链深度认 base chain 规格
// 行(type 开头)/规则行/`}`;命名对象块内容(set 的 elements 等)只做
// 深度配平,不解释。括号不配平或形态漂出钉定文法 = typed 协议偏差
// (重试永不自愈)。
func ParseNftRuleset(raw string) (RulesetSummary, error) {
	var out RulesetSummary
	var table *TableSummary
	var chain *ChainSummary
	chainOpen := false
	depth := 0
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// `-a` 采集的每一行都带 `# handle N` 尾注(表/链头与规则行,实
		// 采钉定):文法匹配与括号计数走剥尾注后的 core,尾注作为观测
		// 事实随行携带(规则行的 handle 是写腿的删除寻址)。
		core, handle := splitHandleSuffix(trimmed)
		opens := strings.Count(trimmed, "{")
		closes := strings.Count(trimmed, "}")
		switch {
		case core == "}" && opens == 0:
			depth--
			if depth == 1 {
				chain, chainOpen = nil, false // 收链或收命名对象块,两者同此
			}
			if depth == 0 {
				table = nil
			}
			if depth < 0 {
				return RulesetSummary{}, malformedLine("nft ruleset braces do not balance", line)
			}
		case depth == 0:
			family, name, ok := parseTableHeader(core)
			if !ok {
				return RulesetSummary{}, errs.E(CodeObservationMalformed,
					"network: nft ruleset top level does not match the pinned table header",
					"line", truncateForDetail(line))
			}
			out.Tables = append(out.Tables, TableSummary{Family: family, Name: name})
			table = &out.Tables[len(out.Tables)-1]
			depth = 1
		case depth == 1 && strings.HasPrefix(core, "chain ") && strings.HasSuffix(core, "{"):
			table.Chains = append(table.Chains, ChainSummary{Name: chainNameWord(core)})
			chain = &table.Chains[len(table.Chains)-1]
			chainOpen = true
			depth += opens
		case depth == 1 && opens > 0:
			// 命名对象块(set/map/counter/quota/…):整块计数后只配平深度。
			table.Objects++
			depth += opens - closes
			if depth < 1 {
				return RulesetSummary{}, malformedLine("nft ruleset braces do not balance", line)
			}
		case depth == 1:
			// 表深度上的其他形态(链外规则行/样本外属性行):钉定文法里
			// 不存在——静默跳过会把漂移的输出读成空枚举(fail-open),按
			// 协议偏差拒绝,文法漂移在重采时钉新形状。
			return RulesetSummary{}, malformedLine("nft ruleset line at table level does not match the pinned grammar", line)
		case chainOpen:
			if strings.HasPrefix(core, "type ") && !strings.Contains(core, "{") {
				// base chain 规格行:type <t> hook <h> priority <p>; policy <pol>;
				chain.BaseType, chain.Hook, chain.Priority, chain.Policy = parseBaseChainSpec(core)
			} else {
				chain.Rules++
				chain.Entries = append(chain.Entries, RuleEntry{
					Handle: handle, Raw: core, Comment: extractRuleComment(core),
				})
			}
			depth += opens - closes
			if depth < 1 {
				return RulesetSummary{}, malformedLine("nft ruleset braces do not balance", line)
			}
		default:
			// 命名对象块内容(set 的 type/elements 等):只配平深度。
			depth += opens - closes
			if depth < 1 {
				return RulesetSummary{}, malformedLine("nft ruleset braces do not balance", line)
			}
		}
	}
	if depth != 0 {
		return RulesetSummary{}, errs.E(CodeObservationMalformed,
			"network: nft ruleset braces do not balance at end of input")
	}
	return out, nil
}

// handleSuffixRe 是 `-a` 采集的行尾句柄尾注:` # handle <N>`(实采钉定
// 形态;尾注锚定行尾,规则文本内的 "#" 不构成尾注)。
var handleSuffixRe = regexp.MustCompile(`^(.*) # handle ([0-9]+)$`)

// splitHandleSuffix 剥行尾 `# handle N` 尾注:core 是尾注前的原文
// (文法匹配面),handle 是观测句柄(无尾注 = "")。
func splitHandleSuffix(trimmed string) (core, handle string) {
	if m := handleSuffixRe.FindStringSubmatch(trimmed); m != nil {
		return strings.TrimSpace(m[1]), m[2]
	}
	return trimmed, ""
}

// extractRuleComment 取规则行的 `comment "<text>"` 原文(缺席 = "")。
// 只取词形不做语义解释;comment 文本里的引号转义是样本外语形,出现时
// 截取到首个闭引号(归属凭证是受控词形 naslo:<id>,不含引号)。
func extractRuleComment(core string) string {
	i := strings.Index(core, ` comment "`)
	if i < 0 {
		return ""
	}
	rest := core[i+len(` comment "`):]
	if j := strings.IndexByte(rest, '"'); j >= 0 {
		return rest[:j]
	}
	return rest
}

// parseTableHeader 钉表头形态:`table <family> <name> {`(family/name
// 都不是括号词;词形外一切拒绝)。
func parseTableHeader(line string) (family, name string, ok bool) {
	rest, ok := strings.CutPrefix(line, "table ")
	if !ok || !strings.HasSuffix(rest, "{") {
		return "", "", false
	}
	words := strings.Fields(strings.TrimSuffix(rest, "{"))
	if len(words) != 2 {
		return "", "", false
	}
	return words[0], words[1], true
}

// chainNameWord 取 `chain <name> {` 的链名。
func chainNameWord(line string) string {
	rest, _ := strings.CutPrefix(line, "chain ")
	rest = strings.TrimSuffix(rest, "{")
	return strings.TrimSpace(rest)
}

// parseBaseChainSpec 解析 base chain 规格行的四轴:type/hook/priority/
// policy。实采三形态:`priority filter`(符号词,1.1.7)、`priority
// filter + 10`(-a 复合词,符号+偏移)、数字形态——priority/policy 取
// 词到下一个分号的观测原文(复合词与分号尾都如实保留,不猜语义)。
// 未给的轴按 ""(观测缺席)。
func parseBaseChainSpec(line string) (baseType, hook, priority, policy string) {
	fields := strings.Fields(line)
	for i, w := range fields {
		if i+1 >= len(fields) {
			break
		}
		switch w {
		case "type":
			baseType = fields[i+1]
		case "hook":
			hook = fields[i+1]
		case "priority", "policy":
			// 值可能含空格("filter + 10"):取到本行下一个分号为止。
			rest := strings.Join(fields[i+1:], " ")
			if s := strings.IndexByte(rest, ';'); s >= 0 {
				rest = rest[:s]
			}
			v := strings.TrimSpace(rest)
			if w == "priority" {
				priority = v
			} else {
				policy = v
			}
		}
	}
	return baseType, hook, priority, policy
}

// AttributedFirewallRules 把规则集枚举投影为归属台账(FirewallRule 的
// 最小事实形状:ID/Origin/Comment + 回填的 Handle/Chain 证据轴;匹配
// 语义轴不在观察面解释)。managed = comment 前缀 naslo:(ID = 前缀后缀);
// external = 无凭证的一切规则(复合标识 <family>/<table>/<chain>#<handle>,
// 只读保留)。PlanFirewallChange 的外部规则保留闸与写腿的句柄解析都
// 消费本台账。
func AttributedFirewallRules(rs RulesetSummary) []FirewallRule {
	var out []FirewallRule
	for _, t := range rs.Tables {
		for _, c := range t.Chains {
			for _, e := range c.Entries {
				r := FirewallRule{Comment: e.Comment, Handle: e.Handle, Chain: c.Name}
				if id, ok := strings.CutPrefix(e.Comment, fwRuleMarker); ok && id != "" {
					r.ID = id
					r.Origin = FirewallOriginManaged
				} else {
					r.ID = t.Family + "/" + t.Name + "/" + c.Name + "#handle-" + e.Handle
					r.Origin = FirewallOriginExternal
				}
				out = append(out, r)
			}
		}
	}
	return out
}
