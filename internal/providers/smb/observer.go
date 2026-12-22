package smb

// SMB 观察器(naslo-f7k.2,docs/architecture.md §5.2;docs/reusable-code.md #39
// 自旧仓 internal/adapters/protocols/smb/observer.go 搬运改名)。
//
// 三级证据链,各自 typed、互不冒充(§5.2:配置可解析、reload 成功和服务
// 可用是三种不同证据;lessons/config-mutation.md §1:写后必观察,观察不
// 重放):
//
//	L1 网络可达 — 真实 `ping -c 1 -W 3 <addr>`(命令类 smb.ping,
//	   commands.go)。证明网络层到地址有应答;不证明 SMB 服务在听、
//	   不证明配置正确。
//	L2 配置可解析 — 真实 `testparm -s -v <config>`(命令类 smb.testparm)。
//	   只验证配置文件语法(testparm 官方语义);不读取 smbd 内存中的
//	   加载状态,不证明本次变更已加载,更不证明协议行为。
//	L3 渲染重发射 — 读回配置 → 解析成结构 → 渲染器重发射 → digest 比较。
//	   重发射用与渲染同一渲染核,所以 digest 按构造可比:漂移 = 宿主
//	   对管理切片的手改(含注释);渲染器自身的输入错误是 typed 拒绝,
//	   不进证据层。
//
// 汇总落 availability 词汇(Available/Unavailable/Unknown,存储域既有
// 词汇 v005/§3.2,不发明第二套):任一轴 Unknown → Unknown(不可观察
// ≠ 健康);任一轴确证负 → Unavailable;全正 → Available。折叠是呈现
// 层的一次性映射,三级证据在 Observation 中逐轴保留,永不互相折叠掉。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// --- L1:网络可达(证据:ICMP 应答) --------------------------------------

// L1Outcome 是一次网络可达探测的三态结局。
type L1Outcome string

const (
	NetworkReachable   L1Outcome = "Reachable"
	NetworkUnreachable L1Outcome = "Unreachable"
	NetworkUnknown     L1Outcome = "Unknown"
)

// L1Result 是 L1 证据。Reachable/Unreachable 都是观察到的事实;
// Unknown 是证据通道本身没产结果(命令没跑成/被杀/非预期退出码)——
// Unknown 不是"不可达",Unavailable 才是(§5.2 词汇纪律)。
type L1Result struct {
	Outcome L1Outcome `json:"outcome"`
	Detail  string    `json:"detail,omitempty"`
}

// ProbeNetwork 经 smb.ping 命令类对 address 做一次 ICMP 可达探测。
// 返回的 error 只在证据通道失败时非 nil(参数形状非法 422,或 executil
// 的 EXEC_* 结局);探测跑成但无应答是观察事实,进 Outcome,不是 error。
func ProbeNetwork(ctx context.Context, address string) (L1Result, error) {
	if err := ValidatePingAddress(address); err != nil {
		return L1Result{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb L1 probe: %v", err), "address", address)
	}
	res, err := executil.Run(ctx, ClassPing, PingArgs(address), nil)
	if err != nil {
		return L1Result{Outcome: NetworkUnknown, Detail: fmt.Sprintf("probe channel failed: %v", err)}, err
	}
	switch res.ExitCode {
	case 0:
		return L1Result{Outcome: NetworkReachable, Detail: "ICMP echo reply observed"}, nil
	case 1:
		return L1Result{Outcome: NetworkUnreachable, Detail: "no ICMP echo reply within the probe budget"}, nil
	default:
		// 任何其它退出码(ping 自身出错:接口缺失、权限不足等)都只
		// 说明证据没赚到,不授权把它读成"不可达"。
		return L1Result{Outcome: NetworkUnknown,
			Detail: fmt.Sprintf("ping exited %d: %s", res.ExitCode, firstLine(res.Stderr))}, nil
	}
}

// --- L2:配置可解析(证据:testparm 语法核验) ----------------------------

// L2Outcome 是一次配置可解析探测的三态结局。
type L2Outcome string

const (
	ConfigParsable L2Outcome = "Parsable"
	ConfigInvalid  L2Outcome = "Invalid"
	ConfigUnknown  L2Outcome = "Unknown"
)

// L2Result 是 L2 证据。Parsable 携带解析出的结构(喂给 L3 与上层呈现);
// Invalid 是 testparm 以非零退出明确拒绝的配置文件(确证负);Unknown 是
// 证据通道没产结果(命令没跑成/输出解析不出结构)。Unknown 不得被
// 读成"配置有效"或"配置无效"。
type L2Result struct {
	Outcome L2Outcome     `json:"outcome"`
	Detail  string        `json:"detail,omitempty"`
	Parsed  *ParsedConfig `json:"-"`
}

// ParseConfigFunc 是 L2 腿的调用缝:生产 = 进程内 testparm 命令类;
// Manager 形态(naslo-b26o 拓扑)配置在 root 属主树内,非 root 的
// testparm 对 0700 六目录报「does not exist」退出 1(VM 实钉)——该形态
// 的 L2 腿经 helper 以 root 交付,词形与结论折叠不变。
type ParseConfigFunc func(ctx context.Context, configPath string) (L2Result, error)

// ParseConfigFile 经 smb.testparm 命令类对 configPath 做一次解析核验
// (testparm -s -v:只验证配置文件,不证明任何实例已加载它——§5.2)。
func ParseConfigFile(ctx context.Context, configPath string) (L2Result, error) {
	if err := configPathArg(configPath); err != nil {
		return L2Result{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb L2 probe: %v", err), "path", configPath)
	}
	res, err := executil.Run(ctx, ClassTestparm, TestparmArgs(configPath), nil)
	if err != nil {
		return L2Result{Outcome: ConfigUnknown, Detail: fmt.Sprintf("probe channel failed: %v", err)}, err
	}
	return ParseTestparmOutput(res.ExitCode, res.Stdout, res.Stderr)
}

// ParseTestparmOutput 把一次 testparm 调用(退出码 + 有界双捕获)折叠成
// L2 证据:非零退出 = 确证负(Invalid),输出解不出结构 = Unknown,解析成
// 功 = Parsable。进程内腿与 helper 交付腿共用同一折叠(结论不随交付路
// 径漂移)。
func ParseTestparmOutput(exitCode int, stdout, stderr []byte) (L2Result, error) {
	if exitCode != 0 {
		return L2Result{Outcome: ConfigInvalid,
			Detail: fmt.Sprintf("testparm exited %d: %s", exitCode, firstLine(stderr))}, nil
	}
	parsed, perr := parseConfig(string(stdout))
	if perr != nil {
		return L2Result{Outcome: ConfigUnknown,
			Detail: fmt.Sprintf("testparm succeeded but its output did not form a parseable config: %v", perr)}, nil
	}
	return L2Result{Outcome: ConfigParsable, Parsed: &parsed}, nil
}

// --- 解析形状 -----------------------------------------------------------

// ParsedConfig 是一份 smb.conf/testparm -v 输出的解析形状:全局参数与
// 全部命名片段。参数键名逐字保留(渲染核与多键 lookup 各自做规范化)。
type ParsedConfig struct {
	global map[string]string
	shares []ParsedSection
}

// ParsedSection 是一个非 global 片段。
type ParsedSection struct {
	Name   string
	Params map[string]string
}

// Share 按公开名定位片段(一个配置多 share 按名定位)。smb.conf 名称
// 大小写不敏感:先精确匹配,再大小写折叠匹配,首个命中返回。ok=false
// 是"配置里没有这个名字"的事实,不是错误。
func (p *ParsedConfig) Share(name string) (map[string]string, bool) {
	for _, s := range p.shares {
		if s.Name == name {
			return s.Params, true
		}
	}
	lower := strings.ToLower(name)
	for _, s := range p.shares {
		if strings.ToLower(s.Name) == lower {
			return s.Params, true
		}
	}
	return nil, false
}

// LookupParam 在一个片段的参数集上做多键 lookup(testparm 跨版本会改写
// 键名——`smb encrypt` 规范成 `server smb encrypt`;lessons §7)。返回
// 第一个在场键的值;全缺 → ok=false。
func LookupParam(params map[string]string, keys ...string) (string, bool) {
	for _, k := range keys {
		if v, ok := params[k]; ok {
			return v, true
		}
	}
	return "", false
}

// parseConfig parses `testparm -s -v` (and the renderer's own fragment
// shape) into sections. Lines are "key = value" inside "[section]" scopes;
// the first " = " splits key from value (keys may contain spaces, values
// may contain "="). `#`/`;` comment lines carry no parameters.
func parseConfig(out string) (ParsedConfig, error) {
	p := ParsedConfig{global: map[string]string{}}
	section := p.global
	sectionName := ""
	seenGlobal := false
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";"):
			continue
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			sectionName = strings.TrimSpace(line[1 : len(line)-1])
			if sectionName == "" {
				return ParsedConfig{}, fmt.Errorf("config has an empty section header: %q", raw)
			}
			if strings.EqualFold(sectionName, "global") {
				section, seenGlobal = p.global, true
				continue
			}
			p.shares = append(p.shares, ParsedSection{Name: sectionName, Params: map[string]string{}})
			section = p.shares[len(p.shares)-1].Params
		default:
			// "key = value"; an empty value prints as "key =" (the trailing
			// space disappears with line trimming — both forms carry the
			// parameter with an empty value).
			key, value, found := strings.Cut(line, " = ")
			if !found {
				if rest, ok := strings.CutSuffix(line, "="); ok {
					key, value, found = strings.TrimSpace(rest), "", true
				}
			}
			if !found {
				return ParsedConfig{}, fmt.Errorf("config line is not a parameter assignment: %q", raw)
			}
			key = strings.TrimSpace(key)
			if key == "" {
				return ParsedConfig{}, fmt.Errorf("config line has an empty parameter key: %q", raw)
			}
			section[key] = strings.TrimSpace(value)
		}
	}
	if !seenGlobal {
		return ParsedConfig{}, fmt.Errorf("config carries no [global] section")
	}
	return p, nil
}

// --- L3:渲染重发射(证据:digest 漂移) ---------------------------------

// L3Outcome 是一次渲染重发射比对的三态结局。
type L3Outcome string

const (
	RenderedMatch   L3Outcome = "Match"
	RenderedDrift   L3Outcome = "Drift"
	RenderedUnknown L3Outcome = "Unknown"
)

// L3Result 是 L3 证据。L3 断言的是管理片段的字节身份:渲染器是唯一写入
// 面,读回字节与渲染产物逐字节相等 → Match;任何字节差异(含注释与
// 空白)→ Drift——"渲染后手改一个字节(注释也算)必须判漂移"。
// Diagnosis 记录漂移诊断:
//   - "fragment bytes are empty: nothing was read back"——证据缺失;
//   - "fragment no longer forms a parseable config: the host damaged it"
//     ——片段已损坏;
//   - "…outside the managed slice…re-emission matches"——只动了注释/
//     空白等结构外字节(渲染语义等价);
//   - "…managed slice values changed"——管理参数值变了(最危险的一类)。
//
// 诊断是呈现素材,不改变 Drift 本身:渲染语义等价仍是漂移,消费者据
// 诊断分级,观察器不替消费者降级。
type L3Result struct {
	Outcome        L3Outcome `json:"outcome"`
	Diagnosis      string    `json:"diagnosis,omitempty"`
	ExpectedDigest string    `json:"expectedDigest,omitempty"`
	ObservedDigest string    `json:"observedDigest,omitempty"`
}

// CompareRendered 读回 fragment(调用方从磁盘读取的当前管理片段字节),
// 与渲染产物做 digest 比较;漂移时再用与渲染同一渲染核的重发射做诊断
// 分级(重发射 digest 按构造可比)。RenderInput 自身渲染失败是输入形状
// bug(typed 422 上抛)——坏输入不得伪装成证据结局。
func CompareRendered(in RenderInput, fragment []byte) (L3Result, error) {
	artifact, err := Render(in)
	if err != nil {
		return L3Result{}, err
	}
	observed := digestOf(string(fragment))
	if observed == artifact.Digest {
		return L3Result{Outcome: RenderedMatch, Diagnosis: "fragment bytes are byte-identical to the rendered artifact",
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	if len(fragment) == 0 {
		return L3Result{Outcome: RenderedUnknown,
			Diagnosis:      "fragment bytes are empty: nothing was read back",
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	parsed, perr := parseConfig(string(fragment))
	if perr != nil {
		return L3Result{Outcome: RenderedDrift,
			Diagnosis:      fmt.Sprintf("fragment no longer forms a parseable config: %v", perr),
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	// 重发射携带观察片段自己的 header 实例 UID(naslo-lim.2:UID 是管理
	// 面的一部分——宿主改了 UID 就是改了管理值,如实漂移,不回填输入侧
	// 的 UID 掩盖)。
	markerUID, _ := ManagedUID(string(fragment))
	remitted := digestOf(observedManagedBody(parsed, markerUID))
	if remitted == artifact.Digest {
		return L3Result{Outcome: RenderedDrift,
			Diagnosis:      "fragment bytes changed outside the managed slice (comments/whitespace): re-emission through the renderer reproduces the artifact",
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	return L3Result{Outcome: RenderedDrift,
		Diagnosis:      "fragment re-emits to a different managed digest: the host changed managed values",
		ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
}

// digestOf is the managed-body digest: the same SHA-256 hex encoding the
// renderer applies to its artifact body, so observed and rendered bodies
// are comparable by equality of their digests.
func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// listParam 读回一个列表参数(渲染侧只发空格,testparm 实测规范化为
// 空格;值原样保留大小写与顺序)。缺省参数返回空串(与渲染侧"空 = 不
// 发射"互补;
// 不回填 Samba 的开放缺省——回填会把"拔了准入门"读成健康)。
func listParam(params map[string]string, key string) string {
	return params[key]
}

// observedGlobal reconstructs the managed [global] slice from the parse.
// An unexpected value flows through (it becomes digest drift, the honest
// outcome); a structurally absent [global] was refused by the parser.
// Absence backfill is factual only where Samba's built-in default EQUALS
// the pinned value (guest ok, null passwords, usershare allow guests):
// testparm omits default-equal parameters, so restoring the pin there
// reproduces what is actually in force (and the testparm round trip needs
// it). The two pins whose Samba default is the OPPOSITE (load printers,
// disable spoolss) are never backfilled — see the comment on their
// assignments (naslo-5cq).
func observedGlobal(g map[string]string) managedGlobal {
	out := managedGlobal{
		ServerMinProtocol:  g["server min protocol"],
		ServerMaxProtocol:  g["server max protocol"],
		Printing:           g["printing"],
		PrintcapName:       g["printcap name"],
		UsershareMaxShares: g["usershare max shares"],
		// 实例隔离钉(naslo-lzw 装配):整块以「server role 被钉成
		// standalone server」为在判据读回——testparm -v 的 verbose 转储
		// 对未钉参数也印宿主缺省(fixture 实测:role=auto、lock=/var/
		// cache/samba),按"键在场"回填会把宿主缺省目录当成管理钉。渲染器
		// 只在 StateDir 非空时发射整块且角色恒 standalone server;文件里
		// 角色缺失或为其他值 = 宿主动了管理值(或本就无此钉),六目录一律
		// 不回填——与渲染产物 digest 的等与漂移都按构造成立。
		ServerRole: standaloneRolePin(g),
	}
	if v, ok := LookupParam(g, "map to guest"); ok {
		out.MapToGuest = strings.ToLower(v)
	}
	out.GuestOK = boolParam(g, "no", "guest ok")
	out.NullPasswords = boolParam(g, "no", "null passwords")
	// The two pins whose Samba built-in defaults run the opposite way
	// (load printers: Samba yes / pin no; disable spoolss: Samba no / pin
	// yes) never backfill on absence (naslo-5cq): the renderer always
	// emits these lines, so a missing line means the host deleted the pin
	// and the effective value flipped to the Samba default. Backfilling
	// the pin would reproduce the rendered artifact and grade the deletion
	// as benign comments/whitespace drift. Same argument as valid users
	// below (listParam): absence = the host moved the managed face, the
	// digest must surface it — the empty value lands in the most dangerous
	// diagnosis bucket, "managed values changed".
	out.LoadPrinters = boolParam(g, "", "load printers")
	out.DisableSpoolss = boolParam(g, "", "disable spoolss")
	out.UsershareAllowGuests = boolParam(g, "no", "usershare allow guests")
	// The transport-encryption directive: testparm -v renames it
	// (`smb encrypt` → `server smb encrypt`), so the observer pins the
	// emission only when the effective config really requires encryption
	// — a weaker observed value renders no line and digests as drift.
	if v, ok := LookupParam(g, "server smb encrypt", "smb encrypt"); ok && strings.EqualFold(v, "required") {
		out.SMBEncrypt = "required"
	}
	if standaloneRolePin(g) != "" {
		out.LockDir = g["lock directory"]
		out.StateDirPin = g["state directory"]
		out.CacheDir = g["cache directory"]
		out.PidDir = g["pid directory"]
		out.PrivateDir = g["private dir"]
		out.NcalrpcDir = g["ncalrpc dir"]
	}
	out.Interfaces = g["interfaces"]
	if strings.EqualFold(g["bind interfaces only"], "yes") {
		out.BindInterfacesOnly = "yes"
		// 监听钉的端口半边(naslo-lzw 实测缝):interfaces 的 addr/port
		// 形态不驱动绑定端口,smb ports 钉才是;testparm 把它规范为
		// server smb transports 显示,且**缺省显示是 "tcp, nbt" 不是端
		// 口值**——opposite-default 钉(naslo-5cq):缺省显示不回填(回
		// 填会把"宿主删了端口钉、监听落回 445/139"读成健康);文件级
		// 解析(Apply 读回/L3)键名就是 smb ports,两个键名都认。
		if v, ok := LookupParam(g, "server smb transports", "smb ports"); ok &&
			v != "" && !strings.EqualFold(v, "tcp, nbt") {
			out.SMBSPorts = v
		}
	}
	return out
}

// boolParam normalizes the provider's canonical boolean form ("Yes"/"No")
// to the renderer's emission form ("yes"/"no"). def is only legal where
// Samba's built-in default equals the pinned value, so an absent parameter
// factually restores what is in force (what testparm omits); callers pass
// "" for the opposite-default pins (load printers, disable spoolss,
// naslo-5cq), whose absence must flow through as digest drift.
// keys is a multi-key lookup list: Samba renames some parameters to
// canonical forms (the alias `browsable` prints as `browseable`), and the
// observation must recognize both spellings (reusable-code.md #39 键名兼容).
func boolParam(params map[string]string, def string, keys ...string) string {
	if v, ok := LookupParam(params, keys...); ok {
		return strings.ToLower(v)
	}
	return def
}

// observedShares reconstructs the managed share sections: every non-global
// section carrying the managed veto marker. A section without the marker
// is a host legacy share — it belongs to the effective config, not to the
// NAS-managed slice, and is never re-emitted (evidence boundaries: L3
// speaks only about the managed slice). Every boolean backfill below is
// Samba-default-equal (factual restore; the testparm round trip needs it)
// — no opposite-default pin exists at share scope, so the naslo-5cq
// no-backfill rule does not reach here.
func observedShares(p ParsedConfig) []managedShare {
	out := make([]managedShare, 0, len(p.shares))
	for _, s := range p.shares {
		if s.Params["veto files"] != managedVeto {
			continue
		}
		nt := boolParam(s.Params, "yes", "nt acl support")
		ig := boolParam(s.Params, "no", "acl_xattr:ignore system acls")
		mf := boolParam(s.Params, "yes", "acl map full control")
		out = append(out, managedShare{
			Name:      s.Name,
			Path:      s.Params["path"],
			ReadOnly:  boolParam(s.Params, "yes", "read only"),
			GuestOK:   boolParam(s.Params, "no", "guest ok"),
			Browsable: boolParam(s.Params, "yes", "browsable", "browseable"),
			// 启停事实读回(naslo-lzw):缺省回填 "yes" 是 Samba
			// default-equal 的事实恢复(share 作用域既有规则);渲染核只认
			// "no" 发射——宿主删掉禁用行(available=no → 缺省 yes)或手改
			// 成 yes 都读成可用,与渲染产物(带行)digest 不等,漂移如实
			// 浮出,绝不把"重新启用"读成健康。
			Available: boolParam(s.Params, "yes", "available"),
			// f7k.4 权限面读回:缺省 = 空串(参数不发射的形状,Samba 的
			// valid users 缺省"全员放行"不在这里回填——管理 share 恒带
			// 准入门,读回为空 = 宿主拔了门,digest 漂移如实浮出)。
			ValidUsers:   listParam(s.Params, "valid users"),
			WriteList:    listParam(s.Params, "write list"),
			InvalidUsers: listParam(s.Params, "invalid users"),
			ACLMode:      deriveACLMode(nt, ig, mf),
			NTACLSupport: nt,
			ACLIgnore:    ig,
			ACLMapFull:   mf,
		})
	}
	return out
}

// standaloneRolePin reports the pinned standalone role when the observed
// [global] really carries it (case-insensitive; empty otherwise). It is the
// presence gate for the whole instance-isolation block: testparm -v prints
// host-default directory pins even for configs that never pinned them, so
// only the pinned role proves the block is managed (renderer emits the six
// directories iff it pins the role — same gate on both sides).
func standaloneRolePin(g map[string]string) string {
	if strings.EqualFold(g["server role"], "standalone server") {
		return g["server role"]
	}
	return ""
}

// deriveACLMode maps an observed (nt acl support, acl_xattr:ignore system
// acls, acl map full control) triple back to the closed vocabulary. An
// unrecognised triple renders as CUSTOM: it can never digest-match a
// rendered artifact, so "advanced/custom" (architecture.md §6.1) surfaces
// as honest digest drift, never as a silent match.
func deriveACLMode(nt, ig, mf string) string {
	for _, mode := range []ACLMode{ACLNative, ACLPOSIXPortable, ACLWindowsACL} {
		n, i, m, ok := aclTriple(mode)
		if ok && n == nt && i == ig && m == mf {
			return string(mode)
		}
	}
	return "CUSTOM"
}

// observedManagedBody re-emits the MANAGED slice of the parsed effective
// configuration through the renderer's exact byte layout (header carrying
// the marker's instance id, global with the listener pin inside it,
// marker-marked share sections in the renderer's sorted order). The
// returned string digests comparably to a rendered artifact BY
// CONSTRUCTION: both sides pass through the same render() core. The
// instance id comes from the observed fragment's own header (instance.go
// ManagedUID) — a host-tampered id re-emits as-is and honestly drifts
// against the rendered artifact instead of being silently papered over.
func observedManagedBody(p ParsedConfig, instanceUID string) string {
	var b strings.Builder
	b.WriteString(managedHeaderFor(instanceUID))
	b.WriteString(observedGlobal(p.global).render())
	entries := make([]string, 0, len(p.shares))
	for _, s := range observedShares(p) {
		entries = append(entries, s.render())
	}
	sortRenderedSections(p, entries)
	for _, e := range entries {
		b.WriteString(e)
	}
	return b.String()
}

// sortRenderedSections sorts the re-emitted section bodies with the exact
// key Render uses (lowercased name, then verbatim name), so a config that
// loaded exactly the rendered artifact reproduces the artifact's bytes.
func sortRenderedSections(p ParsedConfig, entries []string) {
	keyOf := make(map[string]int, len(p.shares))
	for i, s := range p.shares {
		keyOf[s.Name] = i
	}
	// Entries are rendered blocks "[Name]\n..."; recover the name to sort
	// with the renderer's key.
	nameOf := make([]string, len(entries))
	for i, e := range entries {
		line, _, _ := strings.Cut(e, "\n")
		nameOf[i] = strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
	}
	sort.SliceStable(entries, func(i, j int) bool {
		li, lj := strings.ToLower(nameOf[i]), strings.ToLower(nameOf[j])
		if li != lj {
			return li < lj
		}
		return nameOf[i] < nameOf[j]
	})
}

// --- 汇总:availability 词汇(不发明第二套) -----------------------------

// Observation is one three-evidence observation of an SMB binding's host
// surface. Each axis keeps its own verdict — folding into availability
// never rewrites an axis (a config that parses is not "available", a
// reachable address is not "loaded").
type Observation struct {
	Network      L1Result `json:"network"`
	Config       L2Result `json:"config"`
	Rendered     L3Result `json:"rendered"`
	Availability string   `json:"availability"`
}

// Observe runs the full three-level chain against one host surface:
// L1 pings address, L2 testparm-parses configPath, L3 compares the
// current fragment bytes to the rendered artifact.
//
// Input-shape refusals (bad address, bad config path, malformed
// RenderInput) are typed 422s returned as the error — no observation is
// formed from malformed input. Probe-channel failures (EXEC_* / a killed
// probe) fold into their own axis as Unknown, never poisoning the
// siblings (三证据互不冒充:缺证据的轴不得替别的轴作健康声明)。
func Observe(ctx context.Context, address, configPath string, fragment []byte, in RenderInput) (Observation, error) {
	return observeChain(ctx, address, configPath, fragment, in, ParseConfigFile)
}

// observeChain 是三级证据链的执行体;parse 腿可注入(Manager 形态的
// helper 交付腿),L1/L3 与折叠逻辑零变化。
func observeChain(ctx context.Context, address, configPath string, fragment []byte, in RenderInput, parse ParseConfigFunc) (Observation, error) {
	if err := ValidatePingAddress(address); err != nil {
		return Observation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb observe: %v", err), "address", address)
	}
	if err := configPathArg(configPath); err != nil {
		return Observation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb observe: %v", err), "path", configPath)
	}
	if _, err := Render(in); err != nil {
		return Observation{}, err
	}
	l1, _ := ProbeNetwork(ctx, address)
	l2, _ := parse(ctx, configPath)
	l3, err := CompareRendered(in, fragment)
	if err != nil {
		return Observation{}, err
	}
	return Observation{
		Network:      l1,
		Config:       l2,
		Rendered:     l3,
		Availability: FoldAvailability(l1.Outcome, l2.Outcome, l3.Outcome),
	}, nil
}

// FoldAvailability folds configuration evidence. ICMP remains a diagnostic
// axis: its absence or refusal says nothing about SMB service availability.
// Apply still requires reload ACK, service state and SMB2+ NEGOTIATE before
// claiming service-normal; access verification stays optional (naslo-tll1).
func FoldAvailability(_ L1Outcome, l2 L2Outcome, l3 L3Outcome) string {
	switch {
	case l2 == ConfigUnknown || l3 == RenderedUnknown:
		return storage.AvailabilityUnknown
	case l2 == ConfigInvalid || l3 == RenderedDrift:
		return storage.AvailabilityUnavailable
	case l2 == ConfigParsable && l3 == RenderedMatch:
		return storage.AvailabilityAvailable
	default:
		return storage.AvailabilityUnknown
	}
}

// firstLine extracts the first non-empty line of a bounded stderr capture
// for evidence details (full stderr rides executil's bounded capture;
// the observation line carries the headline).
func firstLine(b []byte) string {
	for _, line := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
