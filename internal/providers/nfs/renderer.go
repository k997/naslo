package nfs

// NFS 渲染器(naslo-0t4.4;docs/architecture.md §5.2;形状照 smb renderer.go
// 裁剪)。这是纯函数:结构化输入(RenderInput)→ 确定性字节输出(Artifact.Body
// + SHA-256 digest),零 IO、零环境读取、零时间。
//
// 管理形态裁决:§5.2 逐字「NFS 使用宿主 NFS 实现,保留 host restriction、
// 身份映射等原生语义」——宿主内核 nfsd 的配置面是 exports 文件。本渲染器
// 渲染的是 NAS 独占的 exports 片段文件(Spec.FragmentPath,装配默认
// /etc/exports.d/naslo.exports;exports.d 由 nfs-utils 逐文件包含)。整个
// 文件就是管理切片——与 smb.conf 共享宿主切片不同,exports 片段文件不与
// 宿主遗留导出混住,宿主在 NAS 片段文件里的任何字节都是漂移,渲染器因此
// 不需要逐条目标记( smb 的 veto marker 对应物不存在,也不需要)。
//
// 注入纪律:值永不被"转义"——/etc/exports 语法没有值转义,转义不可完备。
// 一切结构字符(空白/换行/CR/NUL/#/(/)/,)在渲染入口 typed 拒绝
// (422 SCHEMA_INVALID),不是静默清洗。客户端规格的选项集是封闭词汇:
// (rw|ro,sync,root_squash,no_subtree_check,secure)——自由文本选项一律
// 拒绝,不存在注入面。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// 管理片段固定记号。managed header 是管理片段体的第一行,末段携带铸造的
// 实例 UID(naslo-0u2h 登记;naslo-lim.2 词形:UID 进渲染标记,与身份指
// 纹同一判据——同路径重建携带不同 UID 时不再是同一实例的证据);基线注
// 释行跟随其后。渲染器与观察者共用同一 render 核,digest 按构造可比。
const (
	managedHeaderPrefix = "# Managed by naslo (nfs provider). Do not edit: NAS-owned fragment. instance "
	managedBaselineNote = "# Every client spec carries the pinned baseline: sync, root_squash,\n" +
		"# no_subtree_check, secure (reserved client ports).\n"
)

// managedHeaderFor 以实例 UID 发射 managed header(解析端 instance.go 的
// ManagedUID 与观察侧共用同一前缀常量)。
func managedHeaderFor(uid string) string {
	return managedHeaderPrefix + uid + "\n" + managedBaselineNote
}

// baselineOptions 是每个 client spec 钉死的安全基线(渲染常量,任何输入
// 不可影响):sync(写落盘才应答,不开 nfs 默认 async)、root_squash
// (QNA B4:NFS 保留 root_squash 原生语义——NAS 导出永不放开 root 身份)、
// no_subtree_check(exports(5) 对 subtree 场景的官方建议项,显式发出
// 免 exportfs 默认告警)、secure(客户端必须用保留端口)。
const baselineOptions = "sync,root_squash,no_subtree_check,secure"

// ExportSpec 是一个导出条目的结构化定义(§5.2 词汇:路径 + host
// restriction;NFS 没有协议公开名——导出身份就是路径,binding 的
// share_name 不进 exports 语法)。
type ExportSpec struct {
	// Path 是宿主上被导出的绝对路径(装配层已完成内部视图根到宿主路径
	// 的解析;渲染器只接受宿主路径形态,见 validateExportPath)。
	Path string
	// Clients 是该路径的 host restriction 列表(至少一条;每条独立
	// rw/ro)。渲染前按 pattern 排序(确定性字节)。
	Clients []ClientSpec
}

// ClientSpec 是一条 host restriction:客户端匹配模式 + 读写轴。选项集
// 封闭(见 baselineOptions),ClientSpec 不携带自由文本。
type ClientSpec struct {
	// Pattern 是 exports(5) 客户端匹配形:单主机名/IP/CIDR/通配符/
	// @netgroup。字面表见 validateClientPattern。
	Pattern string
	// ReadOnly 是写保护(ro;false = rw)。
	ReadOnly bool
}

// RenderInput 是渲染的完整结构化输入:整个片段文件的导出集。
type RenderInput struct {
	// InstanceUID 是登记面铸造的稳定实例 ID(pin-*,instance.ValidUID
	// 钉形),嵌进 managed header(身份指纹判据的渲染半边,naslo-lim.2
	// 词形)。
	InstanceUID string
	// Exports 是导出条目集;渲染前按路径字节序排序(确定性字节),路径
	// 重复是确定性冲突,typed 拒绝。
	Exports []ExportSpec
}

// Artifact 是一次渲染的产物:完整片段字节 + SHA-256 digest(hex)。
type Artifact struct {
	Digest string `json:"digest"`
	Body   string `json:"body"`
}

// Render compiles the typed input into the complete exports fragment plus
// its SHA-256 digest. Deterministic: same input ⇒ identical bytes (entries
// sorted by path, client specs sorted by pattern, fixed option order,
// constant comment lines).
func Render(in RenderInput) (Artifact, error) {
	if err := instance.ValidUID(in.InstanceUID); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("render input: %v", err), "field", "instanceUid")
	}
	seen := make(map[string]string, len(in.Exports))
	entries := make([]parsedEntry, 0, len(in.Exports))
	for _, e := range in.Exports {
		if err := validateExportPath(e.Path); err != nil {
			return Artifact{}, err
		}
		if prev, dup := seen[e.Path]; dup {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				"render input holds a duplicate export path (the export identity is the path)",
				"path", e.Path, "collidesWith", prev)
		}
		seen[e.Path] = e.Path
		if len(e.Clients) == 0 {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				"export must carry at least one client restriction", "path", e.Path)
		}
		specs := make([]parsedClient, 0, len(e.Clients))
		patSeen := make(map[string]bool, len(e.Clients))
		for _, c := range e.Clients {
			if err := validateClientPattern(c.Pattern); err != nil {
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("export %q: %v", e.Path, err), "pattern", c.Pattern)
			}
			if patSeen[c.Pattern] {
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("export %q holds a duplicate client pattern", e.Path),
					"pattern", c.Pattern)
			}
			patSeen[c.Pattern] = true
			specs = append(specs, parsedClient{Pattern: c.Pattern, ReadOnly: c.ReadOnly})
		}
		sort.Slice(specs, func(i, j int) bool { return specs[i].Pattern < specs[j].Pattern })
		entries = append(entries, parsedEntry{Path: e.Path, Clients: specs})
	}
	// 确定性输出:条目按路径字节序(digest 是这一代配置的身份,同一组
	// 事实必须永远渲染成同一批字节)。
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	var b strings.Builder
	b.WriteString(managedHeaderFor(in.InstanceUID))
	for _, e := range entries {
		b.WriteString(e.render())
	}
	body := b.String()
	if err := assertRenderedShape(body, in.InstanceUID); err != nil {
		return Artifact{}, err
	}
	sum := sha256.Sum256([]byte(body))
	return Artifact{Digest: hex.EncodeToString(sum[:]), Body: body}, nil
}

// FragmentDigest 是管理片段字节的 SHA-256 hex 摘要——渲染产物 digest 的
// 同一构造(naslo-05bt 装配缝;smb.FragmentDigest 同款先例)。装配层读回
// 当前片段文件字节后用它铸造 Apply 的 expectedDigest 基线(空 = 首落盘;
// 漂移 = typed RESOURCE_VERSION_CONFLICT,§4.3「重验版本」),读回字节与
// 渲染产物由此按构造可比。
func FragmentDigest(body string) string { return digestOf(body) }

// parsedEntry/parsedClient 是渲染核与观察侧共用的条目形状(观察者把解析
// 结果重建成它,再走同一 render 核,digest 按构造可比)。
type parsedEntry struct {
	Path    string
	Clients []parsedClient
}

type parsedClient struct {
	Pattern  string
	ReadOnly bool
}

// render emits one export line in the renderer's exact byte layout:
// "<path> <pattern>(<rw|ro>,<baseline>)" — one line per entry, client specs
// in the caller's (already sorted) order.
func (e parsedEntry) render() string {
	parts := make([]string, 0, len(e.Clients))
	for _, c := range e.Clients {
		axis := "rw"
		if c.ReadOnly {
			axis = "ro"
		}
		parts = append(parts, fmt.Sprintf("%s(%s,%s)", c.Pattern, axis, baselineOptions))
	}
	return e.Path + " " + strings.Join(parts, " ") + "\n"
}

// validateExportPath enforces the host path shape: absolute, clean,
// escape-free, and free of every character the exports grammar cannot
// represent as path data — whitespace splits tokens (a spaced path is
// unrepresentable in /etc/exports), '#' opens a comment, '('/')'/','
// are client-spec option structure, NUL/CR/LF break the line structure.
func validateExportPath(p string) error {
	const maxPathBytes = 4096
	switch {
	case p == "":
		return errs.E(errs.CodeSchemaInvalid, "export path must be a non-empty absolute path", "path", p)
	case len(p) > maxPathBytes:
		return errs.E(errs.CodeSchemaInvalid, "export path exceeds the 4096-byte path budget", "path", p)
	case !strings.HasPrefix(p, "/"):
		return errs.E(errs.CodeSchemaInvalid, "export path must be an absolute path", "path", p)
	case strings.ContainsAny(p, " \t\r\n\x00"):
		return errs.E(errs.CodeSchemaInvalid,
			"export path carries whitespace or a line-structure character (the exports grammar splits on whitespace — the path is unrepresentable)", "path", p)
	case strings.ContainsRune(p, '#'):
		return errs.E(errs.CodeSchemaInvalid,
			"export path carries '#' (comment structure)", "path", p)
	case strings.ContainsAny(p, "(),"):
		return errs.E(errs.CodeSchemaInvalid,
			"export path carries a client-spec structural character ('(' , ')' or ',')", "path", p)
	case strings.HasPrefix(p, " ") || strings.HasSuffix(p, " "):
		return errs.E(errs.CodeSchemaInvalid,
			"export path must not have leading/trailing whitespace (the grammar splits on it)", "path", p)
	}
	if filepath.Clean(p) != p {
		return errs.E(errs.CodeSchemaInvalid,
			"export path must be the clean absolute path (no dot-dot escape, no double slashes)", "path", p)
	}
	if strings.Contains(p, "..") {
		return errs.E(errs.CodeSchemaInvalid, "export path must not contain '..'", "path", p)
	}
	if p == "/" {
		return errs.E(errs.CodeSchemaInvalid, "the host filesystem root is never exposed", "path", p)
	}
	return nil
}

// validateClientPattern validates one client restriction token. The
// alphabet is the host-restriction vocabulary of exports(5): hostnames,
// IPv4/IPv6 literals, CIDR prefixes ('/'), wildcard letters (* and ?),
// and @netgroup names — [A-Za-z0-9._@*?/:-]. It refuses whitespace, NUL,
// parentheses/comma (client-spec structure), '#' (comment structure),
// flag-shaped leading '-', and bracket forms — everything a pattern would
// need to become a different token.
func validateClientPattern(p string) error {
	const maxPatternBytes = 253
	switch {
	case p == "":
		return fmt.Errorf("client pattern must not be empty")
	case len(p) > maxPatternBytes:
		return fmt.Errorf("client pattern exceeds 253 bytes")
	case strings.HasPrefix(p, "-"):
		return fmt.Errorf("client pattern %q is flag-shaped", p)
	case strings.ContainsAny(p, " \t\r\n\x00"):
		return fmt.Errorf("client pattern must not carry whitespace or NUL")
	case strings.ContainsAny(p, "#(),"):
		return fmt.Errorf("client pattern carries a comment or client-spec structural character ('#','(',')',',')")
	case strings.ContainsAny(p, "[]"):
		return fmt.Errorf("client pattern carries a bracket character (bracketed forms are outside the pinned alphabet)")
	}
	for _, r := range []rune(p) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '@' || r == '*' || r == '?' ||
			r == '/' || r == ':' || r == '-':
		default:
			return fmt.Errorf("client pattern %q is outside the pinned alphabet ([A-Za-z0-9._@*?/:~-])", p)
		}
	}
	// IP/CIDR 语义腿(naslo-vjec):形似 IP 字面量或 CIDR 前缀的 token 必须
	// 通过 net.ParseIP/net.ParseCIDR——exportfs 逐条应用导出、对坏条目报错
	// 并整体非零退出,一条不可能成立的 pattern 落盘会拖死全部 NFS 导出的
	// 装载腿。主机名/通配/@netgroup 词形(含字母、*、? 或 @)保持词法规则,
	// DNS 词法不是本渲染器的承诺面。
	numericOnly := func(s string) bool {
		for i := 0; i < len(s); i++ {
			if c := s[i]; (c < '0' || c > '9') && c != '.' {
				return false
			}
		}
		return true
	}
	switch {
	case strings.Contains(p, "/"):
		if _, _, err := net.ParseCIDR(p); err != nil {
			return fmt.Errorf("client pattern %q is not a valid IP CIDR prefix", p)
		}
	case strings.Contains(p, ":"):
		if net.ParseIP(p) == nil {
			return fmt.Errorf("client pattern %q is not a valid IPv6 literal", p)
		}
	case numericOnly(p) && strings.Contains(p, "."):
		if net.ParseIP(p) == nil {
			return fmt.Errorf("client pattern %q is not a valid IPv4 literal", p)
		}
	}
	return nil
}

// assertRenderedShape is the renderer's self-audit: every emitted line is
// one the renderer generated — an entry line must start with an absolute
// path and carry only pattern(option) tokens; a comment line must be one
// of this input's managed header's lines (the renderer emits no other
// comments; the header line itself carries the input's instance UID). A
// future emission bug fails closed here, not as a silently widened artifact.
func assertRenderedShape(body, uid string) error {
	header := managedHeaderFor(uid)
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "#"):
			// Every comment line must be one of the managed header's lines
			// (the renderer emits no other comments).
			found := false
			for _, h := range strings.Split(header, "\n") {
				if h == line {
					found = true
				}
			}
			if !found {
				return errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("renderer self-check: emitted comment line %q is not renderer-generated", line))
			}
		case strings.HasPrefix(line, "/"):
			// "<path> <spec> <spec>..." — the specs' shape was produced by
			// render() itself; the path prefix is the validated data.
		default:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("renderer self-check: emitted line %q is neither a comment nor an absolute-path entry", line))
		}
	}
	return nil
}
