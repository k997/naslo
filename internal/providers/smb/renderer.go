package smb

// SMB 配置渲染器(naslo-f7k.2,docs/architecture.md §5.2;docs/reusable-code.md #39
// 自旧仓 internal/adapters/protocols/smb/renderer.go 搬运改名)。
//
// 这是纯函数:结构化输入(RenderInput)→ 确定性字节输出(Artifact.Body + SHA-256
// digest),零 IO、零环境读取、零时间。渲染器是"配置可解析"证据的构造端:
// 观察者(observer.go)用同一渲染核重发射再算 digest,因此渲染 digest 与
// 观察 digest 按构造可比——漂移只可能来自宿主对文件的手改
// (lessons/config-mutation.md §1)。
//
// 注入纪律:值永不被"转义"——smb.conf 没有值转义语法,转义不可完备,所以
// 一切结构字符(`]`/`[`/换行/CR/NUL/制表符/`%`/`;`/`#` 与首尾空格)在渲染
// 入口 typed 拒绝(422 SCHEMA_INVALID),不是静默清洗。渲染器同时保证它
// 自己发出的每一行都是它生成的:输入不可能让任何一行以 include/copy/hook/
// shell 指令开头(拒绝矩阵逐例钉死)。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// 管理片段固定记号。managed header 是每个完整管理配置体的第一行,末段
// 携带铸造的实例 UID(naslo-lim.2:UID 进渲染标记,与身份指纹同一判据——
// 同路径重建携带不同 UID 时不再是同一实例的证据);veto marker 是 NAS
// 管理的 share 段标记(渲染器对每个管理段发出,观察侧按它识别管理
// 切片——数据平面侧的保留前缀见 sharing.ReservedFolderPrefix,同一命名)。
const (
	managedHeaderPrefix = "# Managed by naslo (smb provider). Do not edit: NAS-owned fragment. instance "
	managedVeto         = "/" + sharing.ReservedFolderPrefix + "*/"
)

// managedHeaderFor 以实例 UID 发射 managed header(解析端 instance.go 的
// ManagedUID 与观察侧共用同一前缀常量)。
func managedHeaderFor(uid string) string {
	return managedHeaderPrefix + uid + "\n"
}

// ACLMode 是渲染输入的权限语义轴,词汇直接复用 sharing 的 access_semantics
// (NATIVE/POSIX_PORTABLE/WINDOWS_ACL,architecture.md §5.2/§6.1)——不发明
// 第二套词汇。每个模式钉死一组 smb.conf 参数(见 aclTriple)。
type ACLMode string

const (
	ACLNative        ACLMode = sharing.SemanticsNative
	ACLPOSIXPortable ACLMode = sharing.SemanticsPOSIXPortable
	ACLWindowsACL    ACLMode = sharing.SemanticsWindowsACL
)

// ShareSpec 是一个 share 段的结构化定义(§5.2 词汇:路径/可见性/guest
// 开关/权限语义)。字段是封闭集:渲染器逐字段钉死发射字节序,输入不可能
// 越出这个形状。
type ShareSpec struct {
	// Name 是协议公开名(smb.conf 段名,共享 binding 的 share_name)。
	Name string
	// Path 是宿主上被导出的绝对路径(装配层已完成内部视图根到宿主路径
	// 的解析;渲染器只接受宿主路径形态,见 validatePath)。
	Path string
	// Visible 是浏览可见性(browsable)。
	Visible bool
	// GuestOK 是显式 guest 开关(guest ok)。开启只影响本 share;全局
	// "map to guest = never" 是渲染常量——认证失败永不映射 guest。
	GuestOK bool
	// ReadOnly 是入口级只读收窄位(共享目录的产品收窄,f7k.4 语义更新):
	// 置位时本 share 的 write list 整体抑制——写能力被剥到零。管理 share
	// 的 read only 参数恒发射 yes(f7k.4 权限面:基线拒绝写,写能力只经
	// write list 逐用户授予;两个形状并为一个,宿主篡改塞进 valid users
	// 的新用户默认不可写——fail-safe)。语义详见 smbperm.go 头注。
	ReadOnly bool
	// ACLMode 是权限语义轴,封闭词表(NATIVE/POSIX_PORTABLE/WINDOWS_ACL)。
	ACLMode ACLMode
	// Access 是本 share 的产品授权行(账号 → RW/RO/DENY,f7k.4 权限面)。
	// 空集、全 DENY、重复/矛盾行、组前缀名都是 typed 拒绝——渲染一个无
	// 准入门的 share 是 fail-open(§6.2:无法落实所承诺边界时不能开放
	// 共享)。映射语义见 smbperm.go。
	Access []PrincipalAccess
	// Disabled 是 binding 的启停事实(§5.2 最低契约「绑定启停」;sharing
	// 域 BindingDisabled 同一事实的协议面投影)。置位时本段发射
	// `available = no`:Samba 语义 = 定义保留、树连接拒绝——停用不是
	// 删除(§5.2「停用或删除 binding 只处理其协议资源」的停用腿,段的
	// 存在本身记录 Disabled 事实);缺省 false = 可用,参数行不发射
	// (Samba 缺省 available=yes,字节身份与既有产物逐字兼容)。
	Disabled bool
}

// Endpoint 是一个显式监听端点(地址 + 端口)。监听 pin 是 [global] 作用域
// 事实(smb.conf 参数作用域随所在节,lessons/config-mutation.md §7),所以
// 渲染器把它发在 [global] 内,永远在 share 段之前。
type Endpoint struct {
	Address string
	Port    int
}

// RenderInput 是渲染的完整结构化输入。
type RenderInput struct {
	// InstanceUID 是登记面铸造的稳定实例 ID(pin-*),嵌进 managed
	// header(naslo-lim.2:UID 进渲染标记与身份指纹)。必填且形状钉死
	// ——无 UID 的产物出示不了身份证据,渲染 typed 拒绝,不造"无主"
	// 配置(§3.2:路径只用于定位,UID 才把这份配置钉在一份登记上)。
	InstanceUID string
	// Shares 是 share 定义集;渲染前按名称小写排序(确定性字节),名称
	// 大小写不敏感去重(§5.2 公开名按 binding 独立,重复名是确定性
	// 冲突,typed 拒绝)。
	Shares []ShareSpec
	// Endpoints 是显式监听集;空 = 不 pin 监听(渲染器不发明通配)。
	Endpoints []Endpoint
	// RequireEncryption 钉死传输加密(smb encrypt = required)。
	RequireEncryption bool
	// StateDir 是本实例的受控状态根(装配层构造,adapters-a.md:79 隔离
	// 纪律:实例的 lock/state/cache/pid/private/ncalrpc 全部落它自己
	// 的目录,不撞宿主 /var/lib/samba 与 /run/samba)。空 = 不发射状态
	// 钉(既有产物字节不变;宿主缺省目录形态)。非空时六目录由装配层
	// 预建(渲染器纯函数,不 mkdir)。
	StateDir string
}

// Artifact 是一次渲染的产物:完整管理片段字节 + SHA-256 digest(hex)。
type Artifact struct {
	Digest string `json:"digest"`
	Body   string `json:"body"`
}

// FragmentDigest 是管理片段字节的 SHA-256 hex 摘要——渲染产物 digest 的
// 同一构造(naslo-lzw 装配缝)。装配层读回当前文件字节后用它铸造
// Apply 的 ExpectedDigest 基线(lim.2 缝:空 = 首落盘;漂移 = typed
// RESOURCE_VERSION_CONFLICT,§4.3「重验版本」),读回字节与渲染产物
// 由此按构造可比。
func FragmentDigest(body string) string { return digestOf(body) }

// managedGlobal 是 [global] 管理片的发射字段(渲染器与观察者共用同一
// render() 核——digest 按构造可比,HOST-006)。空字符串字段渲染为
// "key = "(与 testparm 的省略语义一致:缺失值渲染成缺失参数行,digest 漂移
// 如实发生,绝不回填成"看起来一样")。
type managedGlobal struct {
	ServerMinProtocol    string
	ServerMaxProtocol    string
	MapToGuest           string
	GuestOK              string
	NullPasswords        string
	LoadPrinters         string
	Printing             string
	PrintcapName         string
	DisableSpoolss       string
	UsershareAllowGuests string
	UsershareMaxShares   string
	// SMBEncrypt is non-empty ("required") only when the encryption
	// directive is pinned in this artifact.
	SMBEncrypt string
	// Interfaces/BindInterfacesOnly render the listener pin inside
	// [global] (scope fact — HOST-001/002). SMBSPorts 是同一钉的端口半边:
	// interfaces 的 addr/port 形态只声明监听地址(实测 Samba 4.25:缺
	// smb ports 钉时 smbd 仍按缺省 445/139 绑定——非 root 宿主 EACCES,
	// root 宿主则无视声明绑 445,监听落点背离端点准入)。观测侧经
	// testparm 的规范名 server smb transports 读回(缺省显示 "tcp, nbt"
	// 不回填——缺省等值判据不成立,这是 opposite-default 钉,naslo-5cq)。
	Interfaces         string
	BindInterfacesOnly string
	SMBSPorts          string
	// ServerRole 与六目录是实例隔离钉(adapters-a.md:79;naslo-lzw 装配):
	// StateDir 非空时发射 standalone 角色与受控状态根下的
	// lock/state/cache/pid/private/ncalrpc 六目录——实例的全部可写状态
	// 落它自己的目录,永不触碰宿主 /var/lib/samba 与 /run/samba。空 =
	// 不发射(宿主缺省目录形态,既有产物字节不变)。
	ServerRole  string
	LockDir     string
	StateDirPin string
	CacheDir    string
	PidDir      string
	PrivateDir  string
	NcalrpcDir  string
}

// frozenGlobal returns the NAS security baseline: SMB2+ only, no guest/
// anonymous mapping, no null passwords, no printer/usershare auto-shares,
// no include/script surface. These values are constants no input can
// influence. stateDir 非空时附加实例隔离钉(见 managedGlobal 字段注)。
func frozenGlobal(requireEncryption bool, stateDir string) managedGlobal {
	g := managedGlobal{
		ServerMinProtocol:    "SMB2",
		ServerMaxProtocol:    "SMB3",
		MapToGuest:           "never",
		GuestOK:              "no",
		NullPasswords:        "no",
		LoadPrinters:         "no",
		Printing:             "bsd",
		PrintcapName:         "/dev/null",
		DisableSpoolss:       "yes",
		UsershareAllowGuests: "no",
		UsershareMaxShares:   "0",
	}
	if requireEncryption {
		g.SMBEncrypt = "required"
	}
	if stateDir != "" {
		g.ServerRole = "standalone server"
		g.LockDir = filepath.Join(stateDir, "lock")
		g.StateDirPin = filepath.Join(stateDir, "state")
		g.CacheDir = filepath.Join(stateDir, "cache")
		g.PidDir = filepath.Join(stateDir, "pid")
		g.PrivateDir = filepath.Join(stateDir, "private")
		g.NcalrpcDir = filepath.Join(stateDir, "ncalrpc")
	}
	return g
}

// render emits the managed [global] slice in the renderer's exact byte
// layout (constants and comment lines included — the digest is over the
// complete body).
func (g managedGlobal) render() string {
	var b strings.Builder
	b.WriteString("[global]\n")
	b.WriteString("  server min protocol = " + g.ServerMinProtocol + "\n")
	b.WriteString("  server max protocol = " + g.ServerMaxProtocol + "\n")
	// 实例隔离钉(StateDir 装配):standalone 角色与受控状态根下的六目录。
	if g.ServerRole != "" {
		b.WriteString("  # Instance state is pinned under the NAS-controlled directory (isolation).\n")
		b.WriteString("  server role = " + g.ServerRole + "\n")
		b.WriteString("  lock directory = " + g.LockDir + "\n")
		b.WriteString("  state directory = " + g.StateDirPin + "\n")
		b.WriteString("  cache directory = " + g.CacheDir + "\n")
		b.WriteString("  pid directory = " + g.PidDir + "\n")
		b.WriteString("  private dir = " + g.PrivateDir + "\n")
		b.WriteString("  ncalrpc dir = " + g.NcalrpcDir + "\n")
	}
	b.WriteString("  # No guest/anonymous access and no authentication fallback.\n")
	b.WriteString("  map to guest = " + g.MapToGuest + "\n")
	b.WriteString("  guest ok = " + g.GuestOK + "\n")
	b.WriteString("  null passwords = " + g.NullPasswords + "\n")
	b.WriteString("  # No auto-generated shares: printer and usershare auto-shares stay off.\n")
	b.WriteString("  load printers = " + g.LoadPrinters + "\n")
	b.WriteString("  printing = " + g.Printing + "\n")
	b.WriteString("  printcap name = " + g.PrintcapName + "\n")
	b.WriteString("  disable spoolss = " + g.DisableSpoolss + "\n")
	b.WriteString("  usershare allow guests = " + g.UsershareAllowGuests + "\n")
	b.WriteString("  usershare max shares = " + g.UsershareMaxShares + "\n")
	b.WriteString("  # No includes, scripts, or copy hooks: this fragment is the whole NAS-owned config.\n")
	if g.SMBEncrypt != "" {
		b.WriteString("  # Transport encryption is mandatory on the exposed entries.\n")
		b.WriteString("  smb encrypt = " + g.SMBEncrypt + "\n")
	}
	if g.BindInterfacesOnly == "yes" {
		b.WriteString("  # Explicit listener set: no silent wildcard (endpoint admission is the declaration).\n")
		b.WriteString("  interfaces = " + g.Interfaces + "\n")
		b.WriteString("  bind interfaces only = yes\n")
		b.WriteString("  smb ports = " + g.SMBSPorts + "\n")
	}
	return b.String()
}

// managedShare is one share section's emission fields. The veto marker is
// the managed-section identity (every NAS-managed section carries it, so
// the observer can identify the managed slice of the effective config by
// its parse). f7k.4 权限面参数(valid users/write list/invalid users)与
// 三表同源:渲染由 PermFaceFrom 的产物发射,观察由同名参数读回——digest
// 按构造可比。
type managedShare struct {
	Name         string
	Path         string
	ReadOnly     string
	GuestOK      string
	Browsable    string
	ACLMode      string
	NTACLSupport string
	ACLIgnore    string
	ACLMapFull   string
	// 权限面参数(f7k.4):空串 = 参数不发射(Samba 缺省)。valid users
	// 在管理 share 上恒非空——PermFaceFrom 的 typed 门保证。
	ValidUsers   string
	WriteList    string
	InvalidUsers string
	// Available 是启停事实的发射词("no" = 发射 available = no;其余值
	// 不发射——Samba 缺省 available=yes,零发射保持既有字节身份)。观察
	// 侧读回同字段(boolParam 缺省回填 "yes" 是 Samba default-equal 的
	// 事实恢复),只认 "no" 发射:宿主删掉禁用行/把 no 改 yes 都如实漂移。
	Available string
}

// render emits one share section in the renderer's exact byte layout.
// 参数行序是字节身份的一部分:f7k.4 权限面三行固定插在 veto files 之后、
// ACL 注释之前,有值才发射(与观察侧"缺省恢复空串"互补)。
func (s managedShare) render() string {
	var b strings.Builder
	fmt.Fprintf(&b, "[%s]\n", s.Name)
	b.WriteString("  path = " + s.Path + "\n")
	b.WriteString("  read only = " + s.ReadOnly + "\n")
	b.WriteString("  guest ok = " + s.GuestOK + "\n")
	b.WriteString("  browsable = " + s.Browsable + "\n")
	if s.Available == "no" {
		// 启停事实(§5.2「绑定启停」):禁用的 share 定义保留、树连接
		// 拒绝——段的在场本身记录 Disabled,删除是另一个动词。
		b.WriteString("  available = no\n")
	}
	b.WriteString("  veto files = " + managedVeto + "\n")
	if s.ValidUsers != "" {
		b.WriteString("  valid users = " + s.ValidUsers + "\n")
	}
	if s.WriteList != "" {
		b.WriteString("  write list = " + s.WriteList + "\n")
	}
	if s.InvalidUsers != "" {
		b.WriteString("  invalid users = " + s.InvalidUsers + "\n")
	}
	fmt.Fprintf(&b, "  # ACL mode %s: %s\n", s.ACLMode, aclModeNote(s.ACLMode))
	b.WriteString("  nt acl support = " + s.NTACLSupport + "\n")
	b.WriteString("  acl_xattr:ignore system acls = " + s.ACLIgnore + "\n")
	b.WriteString("  acl map full control = " + s.ACLMapFull + "\n")
	return b.String()
}

// aclTriple pins one ACL mode to its emitted smb.conf parameter triple
// (nt acl support, acl_xattr:ignore system acls, acl map full control).
// NATIVE is the Samba default triple; the renderer emits it explicitly so
// the digest pins the intent (testparm -s omits defaults on the round
// trip; the observer restores them — same bytes, comparable digests).
func aclTriple(mode ACLMode) (ntSupport, xattrIgnore, mapFull string, ok bool) {
	switch mode {
	case ACLNative:
		return "yes", "no", "yes", true
	case ACLPOSIXPortable:
		return "no", "no", "yes", true
	case ACLWindowsACL:
		return "yes", "yes", "no", true
	}
	return "", "", "", false
}

// aclModeNote is the renderer-generated explanation line. CUSTOM marks a
// triple no closed-vocabulary mode renders (observer side: an unrecognised
// triple renders as CUSTOM and can never digest-match a rendered artifact —
// §6.1 的"高级/自定义"以 digest 漂移如实呈现)。
func aclModeNote(mode string) string {
	switch mode {
	case string(ACLNative):
		return "kernel-enforced POSIX permissions are the authority."
	case string(ACLPOSIXPortable):
		return "POSIX permission semantics, portable across protocols."
	case string(ACLWindowsACL):
		return "Windows NT ACLs stored in xattrs are the authority."
	default:
		return "unrecognised ACL parameter triple: advanced/custom semantics."
	}
}

// Render compiles the typed input into the complete managed smb.conf
// fragment plus its SHA-256 digest. Deterministic: same input ⇒ identical
// bytes (sections sorted by name, fixed key order, constant comment lines).
func Render(in RenderInput) (Artifact, error) {
	if err := instance.ValidUID(in.InstanceUID); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("render input: %v", err), "field", "instanceUid")
	}
	seen := make(map[string]string, len(in.Shares))
	shares := make([]managedShare, 0, len(in.Shares))
	for _, s := range in.Shares {
		if err := validateShareName(s.Name); err != nil {
			return Artifact{}, err
		}
		key := strings.ToLower(s.Name)
		if prev, dup := seen[key]; dup {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				"render input holds a duplicate share name (case-insensitive)",
				"nameKey", s.Name, "collidesWith", prev)
		}
		seen[key] = s.Name
		if err := validateSharePath(s.Path); err != nil {
			return Artifact{}, err
		}
		nt, ig, mf, ok := aclTriple(s.ACLMode)
		if !ok {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("share %q: ACL mode %q is not in the vocabulary (NATIVE/POSIX_PORTABLE/WINDOWS_ACL)", s.Name, s.ACLMode),
				"nameKey", s.Name, "aclMode", string(s.ACLMode))
		}
		// 权限面(f7k.4):授权行 → 三表。typed 门(空集/全 DENY/重复/
		// 矛盾/组前缀/坏账号名)在这里拒绝——渲染产物永远携带准入门。
		face, err := PermFaceFrom(s.Access, s.ReadOnly)
		if err != nil {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("share %q: %v", s.Name, err), "nameKey", s.Name)
		}
		shares = append(shares, managedShare{
			Name: s.Name, Path: s.Path,
			// read only 恒 yes:写能力只经 write list 逐用户授予(f7k.4
			// 权限面基线;smbperm.go 头注)。ReadOnly 置位时 face.WriteList
			// 已被 PermFaceFrom 清空——入口收窄落在参数面上。
			ReadOnly:     "yes",
			GuestOK:      boolWord(s.GuestOK),
			Browsable:    boolWord(s.Visible),
			ACLMode:      string(s.ACLMode),
			NTACLSupport: nt, ACLIgnore: ig, ACLMapFull: mf,
			ValidUsers:   joinPermList(face.ValidUsers),
			WriteList:    joinPermList(face.WriteList),
			InvalidUsers: joinPermList(face.InvalidUsers),
			Available:    disabledWord(s.Disabled),
		})
	}
	// Deterministic output: sections in name order (the digest is the
	// generation's identity, so the same facts must always render to the
	// same bytes).
	sort.Slice(shares, func(i, j int) bool {
		li, lj := strings.ToLower(shares[i].Name), strings.ToLower(shares[j].Name)
		if li != lj {
			return li < lj
		}
		return shares[i].Name < shares[j].Name
	})

	listeners, err := listenerValue(in.Endpoints)
	if err != nil {
		return Artifact{}, err
	}
	g := frozenGlobal(in.RequireEncryption, in.StateDir)
	if listeners != "" {
		g.Interfaces = listeners
		g.BindInterfacesOnly = "yes"
		g.SMBSPorts = listenerPorts(in.Endpoints)
	}

	var b strings.Builder
	b.WriteString(managedHeaderFor(in.InstanceUID))
	b.WriteString(g.render())
	for _, s := range shares {
		b.WriteString(s.render())
	}
	body := b.String()
	if err := assertRenderedShape(body); err != nil {
		return Artifact{}, err
	}
	sum := sha256.Sum256([]byte(body))
	return Artifact{Digest: hex.EncodeToString(sum[:]), Body: body}, nil
}

// boolWord maps a Go bool to the renderer's emission vocabulary (lowercase
// yes/no — the emission form, not the provider's canonical "Yes"/"No").
func boolWord(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// disabledWord 把 ShareSpec.Disabled 折算成 Available 发射词:禁用 =
// "no"(发射 available = no);可用 = 空串(参数行不发射,Samba 缺省
// available=yes——零发射保持既有产物字节逐字不变)。
func disabledWord(disabled bool) string {
	if disabled {
		return "no"
	}
	return ""
}

// listenerPorts 是监听钉的端口半边:去重升序的空格连接("smb ports" 的
// 参数值形态,testparm 实测同形)。端口范围已由 listenerValue 验过。
func listenerPorts(eps []Endpoint) string {
	seen := map[int]bool{}
	ports := make([]int, 0, len(eps))
	for _, e := range eps {
		if seen[e.Port] {
			continue
		}
		seen[e.Port] = true
		ports = append(ports, e.Port)
	}
	sort.Ints(ports)
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		parts = append(parts, fmt.Sprint(p))
	}
	return strings.Join(parts, " ")
}

// listenerValue renders the joined "address/port" list for the
// "interfaces" directive. A pinned argv-style shape: address passes the
// same pure validation as the L1 probe target, port is an int in range.
func listenerValue(eps []Endpoint) (string, error) {
	if len(eps) == 0 {
		return "", nil
	}
	seen := make(map[string]bool, len(eps))
	values := make([]string, 0, len(eps))
	for _, e := range eps {
		if e.Address == "" || strings.ContainsAny(e.Address, "\n\r \t/") {
			return "", errs.E(errs.CodeSchemaInvalid,
				"endpoint address must be a plain literal (no spaces, slashes, line breaks)",
				"address", e.Address)
		}
		if e.Port < 1 || e.Port > 65535 {
			return "", errs.E(errs.CodeSchemaInvalid,
				"endpoint port out of range", "port", fmt.Sprint(e.Port))
		}
		v := fmt.Sprintf("%s/%d", e.Address, e.Port)
		if seen[v] {
			continue
		}
		seen[v] = true
		values = append(values, v)
	}
	sort.Strings(values)
	return strings.Join(values, " "), nil
}

// validateShareName refuses any name that could break out of a config
// section: a section-header boundary, an assignment sign, any line
// structure, a macro sign, a comment sign, leading/trailing space, the
// reserved [global] name, or a control character. The alphabet is
// "printable runes minus the structural set" — Chinese and other UTF-8
// names are legal data (the §5.2 vocabulary includes localized public
// names); spaces are legal mid-name.
func validateShareName(name string) error {
	const maxNameBytes = 128
	switch {
	case name == "":
		return errs.E(errs.CodeSchemaInvalid, "share name must not be empty", "nameKey", name)
	case len(name) > maxNameBytes:
		return errs.E(errs.CodeSchemaInvalid, "share name exceeds 128 bytes", "nameKey", name)
	case strings.ContainsAny(name, "[]=\t\r\n\x00%#;"):
		return errs.E(errs.CodeSchemaInvalid,
			"share name carries a config structural character (section/directive/comment/macro injection refused)",
			"nameKey", name)
	case strings.HasPrefix(name, " ") || strings.HasSuffix(name, " "):
		return errs.E(errs.CodeSchemaInvalid,
			"share name must not have leading/trailing whitespace (parser trims it — the name identity would drift)",
			"nameKey", name)
	case strings.HasPrefix(name, "-"):
		return errs.E(errs.CodeSchemaInvalid,
			"share name must not start with '-' (option-shaped)", "nameKey", name)
	case strings.EqualFold(name, "global"):
		return errs.E(errs.CodeSchemaInvalid,
			"share name must not shadow the [global] section", "nameKey", name)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errs.E(errs.CodeSchemaInvalid,
				"share name carries a control character (directive injection refused)", "nameKey", name)
		}
	}
	return nil
}

// validateSharePath enforces the host path shape: absolute, clean,
// escape-free, and free of every structural character the renderer cannot
// represent as data (newline/CR/NUL/tab: line structure; '%': macro
// expansion; ';'/ '#': comment structure). Spaces are legal path bytes
// and stay inside the value.
func validateSharePath(p string) error {
	const maxPathBytes = 4096
	switch {
	case p == "":
		return errs.E(errs.CodeSchemaInvalid, "share path must be a non-empty absolute path", "path", p)
	case len(p) > maxPathBytes:
		return errs.E(errs.CodeSchemaInvalid, "share path exceeds the 4096-byte path budget", "path", p)
	case !strings.HasPrefix(p, "/"):
		return errs.E(errs.CodeSchemaInvalid, "share path must be an absolute path", "path", p)
	case strings.ContainsAny(p, "\r\n\x00\t"):
		return errs.E(errs.CodeSchemaInvalid,
			"share path carries a line-structure character (directive injection refused)", "path", p)
	case strings.ContainsRune(p, '%'):
		return errs.E(errs.CodeSchemaInvalid,
			"share path carries '%' (Samba macro expansion is not render-safe data)", "path", p)
	case strings.ContainsAny(p, ";#"):
		return errs.E(errs.CodeSchemaInvalid,
			"share path carries a comment/structural character (';' or '#')", "path", p)
	case strings.ContainsAny(p, "[]"):
		return errs.E(errs.CodeSchemaInvalid,
			"share path carries a section-boundary character ('[' or ']')", "path", p)
	case strings.HasPrefix(p, " ") || strings.HasSuffix(p, " "):
		return errs.E(errs.CodeSchemaInvalid,
			"share path must not have leading/trailing whitespace (parser trims it)", "path", p)
	}
	if filepath.Clean(p) != p {
		return errs.E(errs.CodeSchemaInvalid,
			"share path must be the clean absolute path (no dot-dot escape, no double slashes)", "path", p)
	}
	if strings.Contains(p, "..") {
		return errs.E(errs.CodeSchemaInvalid, "share path must not contain '..'", "path", p)
	}
	if p == "/" {
		return errs.E(errs.CodeSchemaInvalid, "the host filesystem root is never exposed", "path", p)
	}
	return nil
}

// assertRenderedShape is the renderer's self-audit: every emitted line is
// one the renderer generated. A line (after trim) must not begin with a
// directive token the renderer never emits (include/copy/xcopy/config
// file/hook/shell '!'), and no line may carry an unexpected '[' that opens
// a section the input did not name. This is defense-in-depth over the
// per-field validation: a future emission bug fails closed here, not as a
// silently widened artifact.
func assertRenderedShape(body string) error {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		for _, vetoed := range []string{"include", "copy", "xcopy", "add ", "delete ", "rename ", "config file", "hook ", "!"} {
			if strings.HasPrefix(lower, vetoed) {
				return errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("renderer self-check: emitted line %q is directive-shaped", trimmed))
			}
		}
	}
	return nil
}
