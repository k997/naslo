package webdav

// WebDAV 渲染器(naslo-0t4.4;docs/architecture.md §5.2;形状照 smb
// renderer.go 裁剪)。纯函数:结构化输入(RenderInput)→ 确定性字节输出
// (Artifact.Body + SHA-256 digest),零 IO、零环境读取、零时间。
//
// 管理形态裁决:§5.2 逐字「WebDAV 使用专用协议后端,遵守同样的目录边界
// 和授权;不因此引入 Core reverse proxy」+ 票面「自研或反代」。裁决=
// 自研专用协议后端:本包自带 WebDAV 服务(golang.org/x/net/webdav 标准
// 实现,Class 1+2)以进程内监听器承载,每代 plan 一个监听面,直接打开
// 宿主文件(不经 nasd 路径检查,不经任何反向代理)。第三方依赖先例在仓
// (go.mod:x/crypto、x/sys、modernc.org/sqlite),x/net 是其同族;渲染的
// "产物"不是宿主文件而是 serving plan 的代际身份——digest 是确认基线
// (§3.2)锚:运行中的服务自证它装载的就是这一代,观察面在 observer.go。
//
// 注入纪律:值永不被"转义"。mount 名是 URL 路径段(ServeMux 模式):
// 拒绝 '/'、'%'、'?'、'#'、'{'、'}'、空白与控制字符及 "."/".." 形名;
// 路径照 smb 形状(绝对、clean、无 '..'、无结构字符);授权行主体是
// authz 行的空格 token(拒绝空白与控制字符,非 ASCII 主体名是合法数据)。
// 授权行集的准入(空集/全 NONE+DENY/重复/矛盾)在 AuthzFaceFrom typed
// 拒绝——渲染产物永远携带准入门(authz.go)。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"naslo/internal/errs"
)

// managedHeader 是 plan 体首行(渲染器与观察侧共用同一 render 核)。
const managedHeader = "# Managed by naslo (webdav provider). Do not edit: NAS-owned serving plan.\n"

// MountSpec 是一个 mount 的结构化定义(§5.2 词汇:路径/读写/逐主体授权;
// WebDAV 的公开名即 URL 段,binding 的 share_name 落在这里)。
type MountSpec struct {
	// Name 是 URL mount 段(服务面 /<Name>/)。单段、URL 可表示、
	// ServeMux 模式安全,validateMountName 钉死。
	Name string
	// Path 是宿主上被导出的绝对路径(装配层已完成内部视图根到宿主路径
	// 的解析;渲染器只接受宿主路径形态)。
	Path string
	// ReadOnly 是入口级写收窄:写族方法(PUT/MKCOL/DELETE/MOVE/COPY/
	// PROPPATCH/LOCK/UNLOCK/POST)一律 403,OPTIONS 只如实宣告 Class 1。
	// 它与授权行是合取关系(行授予的主体能力 ∧ 轴收窄),源字节不改写
	// 产品行——见 authz.go 映射语义。
	ReadOnly bool
	// Access 是本 mount 的逐主体授权行(主体 → RW/RO/NONE/DENY,
	// naslo-klu;照 smb ShareSpec.Access 形态)。空集、全 NONE/DENY、
	// 重复/矛盾行、坏主体名都是 typed 拒绝——渲染一个无准入门的 mount
	// 是 fail-open(§6.2:无法落实所承诺边界时不能开放)。映射语义见
	// authz.go。
	Access []PrincipalAccess
}

// Endpoint 是显式监听端点(plan 必须恰好携带一个:serving plan 是完整的
// 服务声明,监听面是它的一部分)。
type Endpoint struct {
	Address string
	Port    int
	// Trusted 是装配层的显式可信界面声明(naslo-klu ①;原则 7:渲染器
	// 不发明暴露面)。非 loopback 字面端点(0.0.0.0/具体地址/主机名/::)
	// 携带任何 mount 时必须显式声明可信,否则 typed 拒绝——暴露决定归
	// 装配层,渲染器拒绝默认放行任意字面地址。loopback(127.0.0.0/8、
	// ::1)无需声明。
	//
	// 选型依据:组合拒绝(非 loopback+读写一律拒)会把授权面落地后的
	// 管理网部署永久堵死——授权行的存在意义就是让非 loopback 暴露可控
	// (§5.2"遵守同样的目录边界和授权");显式声明与授权行正交:声明
	// 管「网」,授权行管「谁」,两者缺一都是 typed 拒绝。
	Trusted bool
}

// RenderInput 是渲染的完整结构化输入。
type RenderInput struct {
	// Mounts 是 mount 集;渲染前按名称字节序排序(确定性字节),名称
	// 精确重复是确定性冲突,typed 拒绝。
	Mounts []MountSpec
	// Endpoint 是唯一监听端点(必填)。
	Endpoint Endpoint
}

// Artifact 是一次渲染的产物:完整 plan 字节 + SHA-256 digest(hex)。
type Artifact struct {
	Digest string `json:"digest"`
	Body   string `json:"body"`
}

// Render compiles the typed input into the complete serving plan plus its
// SHA-256 digest. Deterministic: same input ⇒ identical bytes (mounts
// sorted by name, fixed field order, constant comment lines).
func Render(in RenderInput) (Artifact, error) {
	if err := validateEndpoint(in.Endpoint); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webdav plan: %v", err),
			"address", in.Endpoint.Address, "port", fmt.Sprint(in.Endpoint.Port))
	}
	// 可信界面门(naslo-klu ①):非 loopback 端点 + 任一 mount ⇒ 需要
	// 装配层的显式声明。空 plan(零 mount = 零暴露)无需声明。放在逐
	// mount 校验之前:门拒绝的是端点×暴露的组合,不是某个 mount 的形状。
	if len(in.Mounts) > 0 && !in.Endpoint.Trusted && !isLoopbackLiteral(in.Endpoint.Address) {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			"webdav plan: a non-loopback endpoint carrying mounts requires the assembly's explicit trust declaration (the renderer does not invent exposure)",
			"address", in.Endpoint.Address, "port", fmt.Sprint(in.Endpoint.Port))
	}
	seen := make(map[string]string, len(in.Mounts))
	mounts := make([]managedMount, 0, len(in.Mounts))
	for _, m := range in.Mounts {
		if err := validateMountName(m.Name); err != nil {
			return Artifact{}, err
		}
		if prev, dup := seen[m.Name]; dup {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				"render input holds a duplicate mount name (the mount identity is the URL segment)",
				"nameKey", m.Name, "collidesWith", prev)
		}
		seen[m.Name] = m.Name
		if err := validateMountPath(m.Path); err != nil {
			return Artifact{}, err
		}
		// 授权面(naslo-klu ②):授权行 → 渲染面。typed 门(空集/全
		// NONE+DENY/重复/矛盾/坏主体名/词汇外值)在这里拒绝——渲染产物
		// 永远携带准入门(fail-open 拒绝,PermFaceFrom 对称)。
		rows, err := AuthzFaceFrom(m.Access)
		if err != nil {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("mount %q: %v", m.Name, err), "nameKey", m.Name)
		}
		mounts = append(mounts, managedMount{Name: m.Name, Path: m.Path, ReadOnly: m.ReadOnly, Access: rows})
	}
	// 确定性输出:mount 按名称字节序(digest 是这一代 plan 的身份)。
	sort.Slice(mounts, func(i, j int) bool { return mounts[i].Name < mounts[j].Name })

	var b strings.Builder
	b.WriteString(managedHeader)
	fmt.Fprintf(&b, "listen %s:%d\n", in.Endpoint.Address, in.Endpoint.Port)
	for _, m := range mounts {
		b.WriteString(m.render())
	}
	body := b.String()
	if err := assertRenderedShape(body); err != nil {
		return Artifact{}, err
	}
	sum := sha256.Sum256([]byte(body))
	return Artifact{Digest: hex.EncodeToString(sum[:]), Body: body}, nil
}

// isLoopbackLiteral reports whether the endpoint address is a loopback IP
// literal (127.0.0.0/8, ::1). A non-literal (hostname) is never loopback:
// the conservative default requires the trust declaration.
func isLoopbackLiteral(address string) bool {
	ip := net.ParseIP(address)
	return ip != nil && ip.IsLoopback()
}

// managedMount 是一个 mount 的发射字段(渲染核与观察侧共用)。Access 是
// AuthzFaceFrom 的产物(确定性序、形状已验):渲染与观察重发射共用,
// digest 按构造可比。
type managedMount struct {
	Name     string
	Path     string
	ReadOnly bool
	Access   []PrincipalAccess
}

// render emits one mount and its authorization rows in the renderer's exact
// byte layout. authz 行紧随其 mount 行(行归组是语法的一部分:解析端据此
// 拒绝孤儿 authz 行);行序 = 主体名字节序(AuthzFaceFrom 的确定性序)。
func (m managedMount) render() string {
	axis := "no"
	if m.ReadOnly {
		axis = "yes"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "mount %s -> %s (read-only=%s)\n", m.Name, m.Path, axis)
	for _, row := range m.Access {
		fmt.Fprintf(&b, "authz %s %s %s\n", m.Name, row.Principal, row.Access)
	}
	return b.String()
}

// validateEndpoint pins the listener shape: a plain literal address and a
// port in range (the plan is the serving declaration; there is no wildcard
// default the renderer invents).
func validateEndpoint(e Endpoint) error {
	switch {
	case e.Address == "":
		return fmt.Errorf("endpoint address must not be empty")
	case len(e.Address) > 253:
		return fmt.Errorf("endpoint address exceeds 253 bytes")
	case strings.HasPrefix(e.Address, "-"):
		return fmt.Errorf("endpoint address %q is flag-shaped", e.Address)
	case strings.ContainsAny(e.Address, " \t\r\n\x00"):
		return fmt.Errorf("endpoint address must be a plain literal (no whitespace)")
	case e.Port < 1 || e.Port > 65535:
		return fmt.Errorf("endpoint port out of range: %d", e.Port)
	}
	return nil
}

// validateMountName refuses any name that could break out of a URL path
// segment or a ServeMux pattern: separators, percent/signature chars,
// wildcard-brace pattern syntax, whitespace, control characters, and the
// dot segment names. The alphabet is "printable runes minus the structural
// set" — Chinese and other UTF-8 names are legal data (the §5.2 vocabulary
// includes localized public names; net/http matches on the decoded path).
func validateMountName(name string) error {
	const maxNameBytes = 128
	switch {
	case name == "":
		return errs.E(errs.CodeSchemaInvalid, "mount name must not be empty", "nameKey", name)
	case len(name) > maxNameBytes:
		return errs.E(errs.CodeSchemaInvalid, "mount name exceeds 128 bytes", "nameKey", name)
	case name == "." || name == "..":
		return errs.E(errs.CodeSchemaInvalid,
			"mount name must not be a dot segment (URL path confusion)", "nameKey", name)
	case strings.ContainsAny(name, "/%?#{}`\\^|\"'`"):
		return errs.E(errs.CodeSchemaInvalid,
			"mount name carries a URL/mux structural character (segment injection refused)", "nameKey", name)
	case strings.ContainsAny(name, " \t\r\n\x00"):
		return errs.E(errs.CodeSchemaInvalid,
			"mount name carries whitespace or a control character (clients encode spaces inconsistently; the segment is refused)", "nameKey", name)
	case strings.HasPrefix(name, "-"):
		return errs.E(errs.CodeSchemaInvalid,
			"mount name must not start with '-' (option-shaped)", "nameKey", name)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errs.E(errs.CodeSchemaInvalid,
				"mount name carries a control character (injection refused)", "nameKey", name)
		}
	}
	return nil
}

// validateMountPath enforces the host path shape (smb validateSharePath 同
// 款:绝对、clean、逃逸自由、渲染器无法表示为数据的结构字符一律拒绝;
// 路径内部的空格是合法路径字节)。
func validateMountPath(p string) error {
	const maxPathBytes = 4096
	switch {
	case p == "":
		return errs.E(errs.CodeSchemaInvalid, "mount path must be a non-empty absolute path", "path", p)
	case len(p) > maxPathBytes:
		return errs.E(errs.CodeSchemaInvalid, "mount path exceeds the 4096-byte path budget", "path", p)
	case !strings.HasPrefix(p, "/"):
		return errs.E(errs.CodeSchemaInvalid, "mount path must be an absolute path", "path", p)
	case strings.ContainsAny(p, "\r\n\x00\t"):
		return errs.E(errs.CodeSchemaInvalid,
			"mount path carries a line-structure character (injection refused)", "path", p)
	case strings.ContainsRune(p, '%'):
		return errs.E(errs.CodeSchemaInvalid,
			"mount path carries '%' (percent data is not path-safe in this render)", "path", p)
	case strings.ContainsAny(p, "#"):
		return errs.E(errs.CodeSchemaInvalid,
			"mount path carries a comment/plan-structural character ('#')", "path", p)
	case strings.HasPrefix(p, " ") || strings.HasSuffix(p, " "):
		return errs.E(errs.CodeSchemaInvalid,
			"mount path must not have leading/trailing whitespace (parsers trim it)", "path", p)
	}
	if filepath.Clean(p) != p {
		return errs.E(errs.CodeSchemaInvalid,
			"mount path must be the clean absolute path (no dot-dot escape, no double slashes)", "path", p)
	}
	if strings.Contains(p, "..") {
		return errs.E(errs.CodeSchemaInvalid, "mount path must not contain '..'", "path", p)
	}
	if p == "/" {
		return errs.E(errs.CodeSchemaInvalid, "the host filesystem root is never exposed", "path", p)
	}
	return nil
}

// assertRenderedShape is the renderer's self-audit: every emitted line is
// one the renderer generated — listen lines, mount lines, authz rows, or
// the managed header's own comment. A future emission bug fails closed here.
func assertRenderedShape(body string) error {
	for _, line := range strings.Split(body, "\n") {
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "listen "):
			// produced by the render core itself
		case strings.HasPrefix(line, "mount "):
			// produced by the render core itself
		case strings.HasPrefix(line, "authz "):
			// produced by the render core itself
		case strings.HasPrefix(line, "#"):
			if line != strings.TrimSuffix(managedHeader, "\n") {
				return errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("renderer self-check: emitted comment line %q is not renderer-generated", line))
			}
		default:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("renderer self-check: emitted line %q is neither listen, mount, authz, nor the managed header", line))
		}
	}
	return nil
}
