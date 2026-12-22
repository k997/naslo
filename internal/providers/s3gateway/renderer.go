package s3gateway

// S3 网关渲染器(naslo-lim.5;docs/architecture.md §5.2/§5.3;形状照 smb/
// webdav renderer.go 裁剪)。纯函数:结构化输入(RenderInput)→ 确定性字节
// 输出(Artifact.Body + SHA-256 digest),零 IO、零环境读取、零时间。
//
// 管理形态:VersityGW 以 CLI 旗标 + 前台进程运行(help 实机钉死,无配置
// 文件、无 daemon 旗标)。本渲染器的产物不是后端读的配置文件,而是 NAS
// 侧的 serving plan——这一代网关声明的完整字节:端点、根目录、iam 目录、
// 元数据模式、只读轴、TLS、region、逐 binding 的 bucket 映射与授权行。
// plan 落盘(Persist,control.go)是确认基线(§3.2)锚:落盘→读回→digest
// 全等才进启动腿;观察面 L3 以落盘字节重发射比对(write-after-read,
// naslo-5cq 教训:缺席参数不回填——plan 只渲染显式声明的字段,未声明的
// 可选项整行缺席,观察侧绝不补默认值)。
//
// 注入纪律:值永不被「转义」。bucket 名是严格 S3 命名(实机钉死:大写
// → InvalidBucketName);路径是宿主绝对路径(smb validateSharePath 同款);
// 授权行是 access key ID + S3 动作词,结构字符一律 typed 拒绝。授权行集
// 的准入与词汇钉在 grantVocabulary(实机验证过的 bucket policy 动作子集;
// NAS 面不发明未经实机验证的动作)。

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
	"naslo/internal/providers/instance"
)

// managedHeaderPrefix 是 plan 体首行的固定前缀,末段携带铸造的实例 UID
// (naslo-lim.2:UID 进渲染标记与身份指纹——同路径重建携带不同 UID 时
// 不再是同一实例的证据;渲染器与观察侧/身份出示共用同一前缀)。plan
// 文件的 NAS 管理锚由「前缀 + UID」整体构成。
const managedHeaderPrefix = "# Managed by naslo (s3gateway provider). Do not edit: NAS-owned serving plan. instance "

// managedHeaderFor 以实例 UID 发射 plan 首行。
func managedHeaderFor(uid string) string {
	return managedHeaderPrefix + uid + "\n"
}

// MetadataMode 是对象元数据的存放声明(实机三态:xattr 默认/user.etag 等
// xattr;nometa 零 xattr;sidecar 外置目录)。显式声明,渲染器不发明默认。
type MetadataMode string

const (
	// MetadataXattr:扩展属性存储(plan 行 metadata xattr;argv 不带旗标
	// ——网关默认即 xattr,渲染器不为默认值造参数)。
	MetadataXattr MetadataMode = "xattr"
	// MetadataSidecar:外置目录存储(plan 行 metadata sidecar <dir>;
	// argv --sidecar <dir>)。
	MetadataSidecar MetadataMode = "sidecar"
	// MetadataNometa:零元数据(plan 行 metadata nometa;argv --nometa)。
	MetadataNometa MetadataMode = "nometa"
)

// TLS 是网关级 TLS 声明。CertPath/KeyPath 同时为空 = 明文(计划行 tls off,
// argv 不带 --cert/--key);同时设置 = TLS(计划行 tls <cert> <key>)。
// 只设其一是形状错误,typed 拒绝。
type TLS struct {
	CertPath string
	KeyPath  string
}

// Endpoint 是网关 S3 端点(plan 必须恰好携带一个)。
type Endpoint struct {
	Address string
	Port    int
	// Trusted 是装配层的显式可信界面声明(webdav Endpoint.Trusted 同款,
	// naslo-klu ①):非 loopback 字面端点必须显式声明——S3 面的暴露就是
	// 网关的存在目的,授权靠 access key + SigV4 签名(每个请求都验签),
	// 但「对哪个网暴露」的决定归装配层,渲染器拒绝默认放行任意字面地址。
	Trusted bool
}

// BucketSpec 是一个 binding 的 bucket 映射(§5.3「保留 bucket/key 映射」)。
// 实机定律(真机钉死):bucket 名就是网关根下条目的名字——「All sub
// directories of the top level directory are treated as buckets」,后端没有
// 「bucket 别名」机制;DirName 与 Name 不等的形状是谎言,渲染器 typed
// 拒绝。装配层负责让根下存在同名条目(直挂目录或 --bucketlinks 符号
// 链接,后者只认根内可解析目标)。
type BucketSpec struct {
	// Name 是 S3 bucket 名(严格 S3 命名,实机 InvalidBucketName 钉死;
	// validateBucketName 与网关的校验器同形,渲染产物永不触发它)。
	Name string
	// DirName 是网关根下承载该 bucket 的条目名(单段路径;必须与 Name
	// 相等——后端定律,见类型注释)。渲染器独立接收它以显式核对映射,
	// 不从 Name 隐式推导(映射是 binding 的显式声明,不是巧合)。
	DirName string
	// Grants 是本 bucket 的逐 access key 授权行(真实 S3 语义:动作枚举;
	// §5.2 不硬套 smb/webdav 的 RW/RO/NONE/DENY)。空集 = 不渲染任何
	// grant 行 = 活体策略应缺席(GetBucketPolicy → NoSuchBucketPolicy,
	// 实机钉死)——缺席是声明的语义,观察侧按此比对,不回填。
	Grants []Grant
}

// Grant 是一行授权:一个 access key 在本 bucket 上的动作集。
type Grant struct {
	// Account 是 access key ID(validateAccount 钉形状:大写字母数字)。
	Account string
	// Actions 是授予的 S3 动作集(grantVocabulary 词汇;渲染时排序去重)。
	Actions []string
}

// RenderInput 是渲染的完整结构化输入。
type RenderInput struct {
	// InstanceUID 是登记面铸造的稳定实例 ID(pin-*),嵌进 plan 首行
	// (naslo-lim.2:UID 进渲染标记与身份指纹)。必填且形状钉死——无 UID
	// 的产物出示不了身份证据,渲染 typed 拒绝,不造"无主" plan(§3.2:
	// 路径只用于定位,UID 才把这份 plan 钉在一份登记上)。
	InstanceUID string
	// Endpoint 是唯一 S3 端点(必填)。
	Endpoint Endpoint
	// AdminEndpoint 是 admin 端口(--admin-port;可缺席——缺席 = plan 无
	// admin 行 = admin 面未声明,principal 观察如实 Unknown)。
	AdminEndpoint *Endpoint
	// Region 是网关签名 region(--region;必填——它是 SigV4 签名的一半,
	// 显式声明,不发明默认)。
	Region string
	// RootPath 是网关根(posix backend 的顶层目录;bucket = 其一级子目录)。
	RootPath string
	// IamDir 是实例 IAM 持久状态目录(--iam-dir;实例身份锚,instance.go)。
	IamDir string
	// HealthPath 是健康端点路径(--health,如 "/health";可缺席——缺席 =
	// plan 无 health 行 = L1 退化为 TCP 端口证明,如实呈现)。
	HealthPath string
	// Metadata 是元数据模式(必填,显式声明)。
	Metadata MetadataMode
	// SidecarDir 是 Metadata==sidecar 时的外置目录(其余模式必须为空)。
	SidecarDir string
	// ReadOnly 是网关级只读轴(--readonly;实机:root 也被拒 PutObject)。
	ReadOnly bool
	// VersioningDir 是版本化根(--versioning-dir;可缺席 = 版本化能力未
	// 选入。实机:必须根外目录,根内目录网关拒绝启动)。装配层负责把它
	// 放在根外;渲染器只验形状与「≠ RootPath」。
	VersioningDir string
	// TLS 是 TLS 声明(显式:off 或成对路径)。
	TLS TLS
	// BucketLinks 是 --bucketlinks 的显式声明(bucket 级符号链接是否算
	// bucket)。实机:默认拒绝 symlink bucket(404),开启后也只认根内
	// 可解析的链接。binding 经符号链接暴露 Shared Folder 时装配层显式
	// 置 true——渲染器不发明这个轴。
	BucketLinks bool
	// Buckets 是 bucket 映射集;渲染前按名称字节序排序,名称精确重复
	// typed 拒绝。可以空(纯网关实例、零 binding——合法,plan 只有实例行)。
	Buckets []BucketSpec
}

// Artifact 是一次渲染的产物:完整 plan 字节 + SHA-256 digest(hex)。
type Artifact struct {
	Digest string `json:"digest"`
	Body   string `json:"body"`
}

// Render compiles the typed input into the complete serving plan plus its
// SHA-256 digest. Deterministic: same input ⇒ identical bytes (buckets
// sorted by name, grants sorted by account then action, fixed field order,
// constant comment lines, absent optionals stay absent).
func Render(in RenderInput) (Artifact, error) {
	if err := instance.ValidUID(in.InstanceUID); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway plan: %v", err), "field", "instanceUid")
	}
	if err := validateEndpoint(in.Endpoint); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway plan: %v", err),
			"address", in.Endpoint.Address, "port", fmt.Sprint(in.Endpoint.Port))
	}
	// 可信界面门(naslo-klu ①;webdav Endpoint.Trusted 同款):非 loopback
	// 端点 ⇒ 装配层显式声明。S3 每请求验签,但暴露面决定归装配层。
	if !in.Endpoint.Trusted && !isLoopbackLiteral(in.Endpoint.Address) {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			"s3gateway plan: a non-loopback endpoint requires the assembly's explicit trust declaration (the renderer does not invent exposure)",
			"address", in.Endpoint.Address, "port", fmt.Sprint(in.Endpoint.Port))
	}
	if in.AdminEndpoint != nil {
		if err := validateEndpoint(*in.AdminEndpoint); err != nil {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("s3gateway plan: admin endpoint: %v", err),
				"address", in.AdminEndpoint.Address, "port", fmt.Sprint(in.AdminEndpoint.Port))
		}
	}
	if err := validateRegion(in.Region); err != nil {
		return Artifact{}, err
	}
	if err := validateAbsPath("root", in.RootPath); err != nil {
		return Artifact{}, err
	}
	if err := validateAbsPath("iam dir", in.IamDir); err != nil {
		return Artifact{}, err
	}
	if err := validateHealthPath(in.HealthPath); err != nil {
		return Artifact{}, err
	}
	if err := validateMetadata(in.Metadata, in.SidecarDir); err != nil {
		return Artifact{}, err
	}
	if err := validateTLS(in.TLS); err != nil {
		return Artifact{}, err
	}
	if in.VersioningDir != "" {
		if err := validateAbsPath("versioning dir", in.VersioningDir); err != nil {
			return Artifact{}, err
		}
		// 实机钉死:--versioning-dir 在网关根内 → 网关拒绝启动。渲染器
		// 在渲染层拒绝同一组合(路径字面比较;别名归装配层解析——注释
		// 如实声明这条边界,不做目录解析猜测)。
		if in.VersioningDir == in.RootPath {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				"s3gateway plan: the versioning dir must sit outside the gateway root (the backend refuses to start otherwise)",
				"versioningDir", in.VersioningDir)
		}
	}

	buckets := make([]managedBucket, 0, len(in.Buckets))
	seen := make(map[string]string, len(in.Buckets))
	for _, b := range in.Buckets {
		if err := validateBucketName(b.Name); err != nil {
			return Artifact{}, err
		}
		if prev, dup := seen[b.Name]; dup {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				"render input holds a duplicate bucket name (the bucket identity is the S3 name)",
				"nameKey", b.Name, "collidesWith", prev)
		}
		seen[b.Name] = b.Name
		if err := validateDirName(b.DirName); err != nil {
			return Artifact{}, err
		}
		// 后端定律(实机钉死):bucket 名 = 根下条目名,无别名机制。
		if b.DirName != b.Name {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("bucket %q maps to dir %q: the gateway has no bucket aliasing — the bucket name IS the name of the root entry (pinned live)", b.Name, b.DirName),
				"nameKey", b.Name)
		}
		grants, err := grantsFace(b.Grants)
		if err != nil {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("bucket %q: %v", b.Name, err), "nameKey", b.Name)
		}
		buckets = append(buckets, managedBucket{Name: b.Name, DirName: b.DirName, Grants: grants})
	}
	// 确定性输出:bucket 按名称字节序,digest 是这一代 plan 的身份。
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].Name < buckets[j].Name })

	var w planWriter
	w.raw(managedHeaderFor(in.InstanceUID))
	fmt.Fprintf(&w.b, "gateway %s:%d\n", in.Endpoint.Address, in.Endpoint.Port)
	if in.AdminEndpoint != nil {
		fmt.Fprintf(&w.b, "admin %s:%d\n", in.AdminEndpoint.Address, in.AdminEndpoint.Port)
	}
	fmt.Fprintf(&w.b, "root %s\n", in.RootPath)
	fmt.Fprintf(&w.b, "iam %s\n", in.IamDir)
	fmt.Fprintf(&w.b, "region %s\n", in.Region)
	if in.HealthPath != "" {
		fmt.Fprintf(&w.b, "health %s\n", in.HealthPath)
	}
	if in.TLS.CertPath == "" && in.TLS.KeyPath == "" {
		w.b.WriteString("tls off\n")
	} else {
		fmt.Fprintf(&w.b, "tls %s %s\n", in.TLS.CertPath, in.TLS.KeyPath)
	}
	fmt.Fprintf(&w.b, "metadata %s", in.Metadata)
	switch in.Metadata {
	case MetadataSidecar:
		fmt.Fprintf(&w.b, " %s", in.SidecarDir)
	case MetadataXattr, MetadataNometa:
		// 无后缀参数;SidecarDir 在 validateMetadata 已钉空。
	}
	w.b.WriteString("\n")
	fmt.Fprintf(&w.b, "readonly %t\n", in.ReadOnly)
	fmt.Fprintf(&w.b, "bucketlinks %t\n", in.BucketLinks)
	if in.VersioningDir != "" {
		fmt.Fprintf(&w.b, "versioning-dir %s\n", in.VersioningDir)
	}
	for _, b := range buckets {
		fmt.Fprintf(&w.b, "bucket %s -> %s\n", b.Name, b.DirName)
		for _, g := range b.Grants {
			fmt.Fprintf(&w.b, "grant %s %s", b.Name, g.Account)
			for _, a := range g.Actions {
				fmt.Fprintf(&w.b, " %s", a)
			}
			w.b.WriteString("\n")
		}
	}
	body := w.b.String()
	if err := assertRenderedShape(body); err != nil {
		return Artifact{}, err
	}
	sum := sha256.Sum256([]byte(body))
	return Artifact{Digest: hex.EncodeToString(sum[:]), Body: body}, nil
}

// planWriter 是 plan 字节的累积器(assertRenderedShape 之前只属于渲染核)。
type planWriter struct{ b strings.Builder }

func (w *planWriter) raw(s string) { w.b.WriteString(s) }

// managedBucket 是一个 bucket 的发射字段(渲染核与观察侧共用)。Grants 是
// grantsFace 的产物(确定性序、形状已验):渲染与观察重发射共用,digest
// 按构造可比。
type managedBucket struct {
	Name    string
	DirName string
	Grants  []Grant
}

// grantsFace 冻结一个 bucket 的授权行集:账户去重(同账户两行 = 确定性
// 矛盾,typed 拒绝——合并不是渲染器的沉默职责)、动作词出词汇表、动作
// 排序去重。空集合法(= 活体策略缺席的声明)。
func grantsFace(in []Grant) ([]Grant, error) {
	seenAccount := make(map[string]bool, len(in))
	out := make([]Grant, 0, len(in))
	for _, g := range in {
		if err := validateAccount(g.Account); err != nil {
			return nil, err
		}
		if seenAccount[g.Account] {
			return nil, fmt.Errorf("duplicate grant for account %s (merge the action sets; the renderer never emits two rows for one account)", g.Account)
		}
		seenAccount[g.Account] = true
		if len(g.Actions) == 0 {
			return nil, fmt.Errorf("grant for account %s carries no actions (an empty grant is not a declarable row; drop it or grant an action)", g.Account)
		}
		seen := map[string]bool{}
		acts := make([]string, 0, len(g.Actions))
		for _, a := range g.Actions {
			if !grantVocabulary[a] {
				return nil, fmt.Errorf("action %q is not in the verified grant vocabulary (%s); the NAS surface grants only actions pinned live on the real gateway", a, grantVocabularyList())
			}
			if !seen[a] {
				seen[a] = true
				acts = append(acts, a)
			}
		}
		sort.Strings(acts)
		out = append(out, Grant{Account: g.Account, Actions: acts})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Account < out[j].Account })
	return out, nil
}

func isLoopbackLiteral(address string) bool {
	ip := net.ParseIP(address)
	return ip != nil && ip.IsLoopback()
}

// validateEndpoint pins the listener shape(webdav validateEndpoint 同款)。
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

// validateRegion pins the SigV4 region token: the plan renders it verbatim
// into argv (--region) and the probe client signs with it — whitespace or
// flag-shaped values are refused pre-render.
func validateRegion(r string) error {
	switch {
	case r == "":
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: region must be declared explicitly (it is half of every SigV4 signature)", "region", r)
	case len(r) > 128:
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: region exceeds 128 bytes", "region", r)
	case strings.ContainsAny(r, " \t\r\n\x00"):
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: region must be a plain token (no whitespace)", "region", r)
	case strings.HasPrefix(r, "-"):
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: region %q is flag-shaped", r, "region", r)
	}
	return nil
}

// validateAbsPath enforces the host path shape(smb validateSharePath 同款:
// 绝对、clean、逃逸自由、结构字符拒绝;路径内部空格是合法路径字节)。
func validateAbsPath(what, p string) error {
	const maxPathBytes = 4096
	switch {
	case p == "":
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s must be a non-empty absolute path", what), "path", p)
	case len(p) > maxPathBytes:
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s exceeds the 4096-byte path budget", what), "path", p)
	case !strings.HasPrefix(p, "/"):
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s must be an absolute path", what), "path", p)
	case strings.ContainsAny(p, "\r\n\x00\t"):
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s carries a line-structure character (injection refused)", what), "path", p)
	case strings.ContainsRune(p, '%'):
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s carries '%%' (percent data is not path-safe in this render)", what), "path", p)
	case strings.ContainsAny(p, "#"):
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s carries a comment/plan-structural character ('#')", what), "path", p)
	case strings.HasPrefix(p, " ") || strings.HasSuffix(p, " "):
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s must not have leading/trailing whitespace (parsers trim it)", what), "path", p)
	}
	if filepath.Clean(p) != p {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s must be the clean absolute path (no dot-dot escape, no double slashes)", what), "path", p)
	}
	if strings.Contains(p, "..") {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s must not contain '..'", what), "path", p)
	}
	if p == "/" {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("s3gateway plan: %s must not be the filesystem root", what), "path", p)
	}
	return nil
}

// validateHealthPath pins the health endpoint shape: empty = absent (the
// plan renders no health line), otherwise a single absolute path segment
// chain starting with '/' (the backend's own --health contract, help 逐字:
// 「the path has to be specified with '/'」).
func validateHealthPath(p string) error {
	if p == "" {
		return nil
	}
	switch {
	case len(p) > 256:
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: health path exceeds 256 bytes", "path", p)
	case !strings.HasPrefix(p, "/"):
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: health path must start with '/' (the backend requires it)", "path", p)
	case strings.ContainsAny(p, " \t\r\n\x00#%"):
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: health path carries a structural character (injection refused)", "path", p)
	case strings.Contains(p, ".."):
		return errs.E(errs.CodeSchemaInvalid, "s3gateway plan: health path must not contain '..'", "path", p)
	}
	return nil
}

// validateMetadata pins the metadata declaration: sidecar requires a dir,
// the others forbid one.
func validateMetadata(m MetadataMode, sidecarDir string) error {
	switch m {
	case MetadataXattr, MetadataNometa:
		if sidecarDir != "" {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("s3gateway plan: metadata %s takes no sidecar dir", m), "sidecarDir", sidecarDir)
		}
		return nil
	case MetadataSidecar:
		if err := validateAbsPath("sidecar dir", sidecarDir); err != nil {
			return err
		}
		return nil
	case "":
		return errs.E(errs.CodeSchemaInvalid,
			"s3gateway plan: metadata mode must be declared explicitly (xattr/sidecar/nometa; the renderer never invents the backend default)")
	default:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway plan: metadata mode %q is not in the vocabulary (xattr/sidecar/nometa)", m))
	}
}

// validateTLS pins the TLS declaration: both paths or none.
func validateTLS(t TLS) error {
	switch {
	case t.CertPath == "" && t.KeyPath == "":
		return nil
	case t.CertPath == "" || t.KeyPath == "":
		return errs.E(errs.CodeSchemaInvalid,
			"s3gateway plan: TLS requires both the cert and the key path (a half pair is not a declarable shape)")
	}
	if err := validateAbsPath("tls cert", t.CertPath); err != nil {
		return err
	}
	return validateAbsPath("tls key", t.KeyPath)
}

// validateBucketName enforces the strict S3 bucket naming the gateway
// enforces (实机钉死:大写名 → InvalidBucketName;strict 模式是默认)。AWS
// 规则逐条:3..63 字节;小写字母/数字/连字符/点;首尾必须字母数字;不许
// 连续点、不许「-.」/「.-」;不许形如 IP。渲染产物永不触发网关的
// InvalidBucketName。
func validateBucketName(name string) error {
	const (
		minBucketName = 3
		maxBucketName = 63
	)
	switch {
	case name == "":
		return errs.E(errs.CodeSchemaInvalid, "bucket name must not be empty", "nameKey", name)
	case len(name) < minBucketName || len(name) > maxBucketName:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("bucket name must be %d..%d bytes (strict S3 naming, pinned live: uppercase names answer InvalidBucketName)", minBucketName, maxBucketName),
			"nameKey", name)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("bucket name carries %q (strict S3 naming allows lowercase letters, digits, hyphens and dots only)", string(c)),
				"nameKey", name)
		}
	}
	first, last := name[0], name[len(name)-1]
	if !(first >= 'a' && first <= 'z' || first >= '0' && first <= '9') ||
		!(last >= 'a' && last <= 'z' || last >= '0' && last <= '9') {
		return errs.E(errs.CodeSchemaInvalid,
			"bucket name must start and end with a letter or digit", "nameKey", name)
	}
	if strings.Contains(name, "..") || strings.Contains(name, "-.") || strings.Contains(name, ".-") {
		return errs.E(errs.CodeSchemaInvalid,
			"bucket name must not contain '..', '-.' or '.-' sequences", "nameKey", name)
	}
	if isIPv4Shape(name) {
		return errs.E(errs.CodeSchemaInvalid,
			"bucket name must not be formatted as an IP address", "nameKey", name)
	}
	return nil
}

// isIPv4Shape reports whether s is four dot-separated numeric labels.
func isIPv4Shape(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 3 {
			return false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}

// validateDirName pins the gateway-root child segment: one path segment,
// no separators/dot segments/structural characters, no leading '-' (argv
// shape), whitespace and control characters refused. Localized names are
// legal data (the §5.2 vocabulary includes localized public names).
func validateDirName(name string) error {
	const maxDirNameBytes = 128
	switch {
	case name == "":
		return errs.E(errs.CodeSchemaInvalid, "bucket dir name must not be empty", "dir", name)
	case len(name) > maxDirNameBytes:
		return errs.E(errs.CodeSchemaInvalid, "bucket dir name exceeds 128 bytes", "dir", name)
	case name == "." || name == "..":
		return errs.E(errs.CodeSchemaInvalid, "bucket dir name must not be a dot segment", "dir", name)
	case strings.ContainsAny(name, "/\\%?#`\"'^|"):
		return errs.E(errs.CodeSchemaInvalid, "bucket dir name carries a path/plan structural character (injection refused)", "dir", name)
	case strings.ContainsAny(name, " \t\r\n\x00"):
		return errs.E(errs.CodeSchemaInvalid, "bucket dir name carries whitespace or a control character", "dir", name)
	case strings.HasPrefix(name, "-"):
		return errs.E(errs.CodeSchemaInvalid, "bucket dir name must not start with '-' (option-shaped)", "dir", name)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errs.E(errs.CodeSchemaInvalid, "bucket dir name carries a control character (injection refused)", "dir", name)
		}
	}
	return nil
}

// validateAccount pins the access key ID shape: uppercase letters and
// digits, 3..128 bytes (the gateway's own account namespace is access-key
// IDs — 实机 root key 与 IAM 用户 key 均为此形状)。
func validateAccount(a string) error {
	switch {
	case a == "":
		return fmt.Errorf("grant account must not be empty")
	case len(a) < 3 || len(a) > 128:
		return fmt.Errorf("grant account %q must be 3..128 bytes", a)
	}
	for i := 0; i < len(a); i++ {
		c := a[i]
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return fmt.Errorf("grant account %q carries %q (access key IDs are uppercase letters and digits)", a, string(c))
		}
	}
	return nil
}

// assertRenderedShape is the renderer's self-audit: every emitted line is
// one the renderer generated. A future emission bug fails closed here.
func assertRenderedShape(body string) error {
	// plan 的唯一注释行是首行 managed header,且必须携带铸造的实例 UID
	// (naslo-lim.2;ManagedUID 与观察侧/身份出示共用同一判据)。
	if _, ok := ManagedUID(body); !ok {
		return errs.E(errs.CodeSchemaInvalid,
			"renderer self-check: the plan header does not carry the NAS-managed marker with a minted instance id")
	}
	for i, line := range strings.Split(body, "\n") {
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "gateway "),
			strings.HasPrefix(line, "admin "),
			strings.HasPrefix(line, "root "),
			strings.HasPrefix(line, "iam "),
			strings.HasPrefix(line, "region "),
			strings.HasPrefix(line, "health "),
			strings.HasPrefix(line, "tls "),
			strings.HasPrefix(line, "metadata "),
			strings.HasPrefix(line, "readonly "),
			strings.HasPrefix(line, "bucketlinks "),
			strings.HasPrefix(line, "versioning-dir "),
			strings.HasPrefix(line, "bucket "),
			strings.HasPrefix(line, "grant "):
			// produced by the render core itself
		case strings.HasPrefix(line, "#"):
			if i != 0 {
				return errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("renderer self-check: emitted comment line %q is not renderer-generated", line))
			}
		default:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("renderer self-check: emitted line %q matches no plan grammar production", line))
		}
	}
	return nil
}
