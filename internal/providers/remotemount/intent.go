package remotemount

// 意图面:一次远程挂载导入的 typed 输入(§4.1:选择候选 → 确认真实身份
// 和范围 → 登记产品引用;本包承载其中"身份与范围"的词形闸)。
//
// 词表纪律(与 helper 封闭词表同一形态,扩表=代码变更):
//   - Protocol 二值封闭(nfs|cifs);未知值 SCHEMA_INVALID;
//   - 选项是每协议封闭词表,key=value 形态的值域逐项钉死——选项串直接
//     进 argv 的 -o 参数,词表是注入边界(空白/逗号/控制字符永不进入);
//   - 凭据只带引用(SecretRef),明文在本包零出现:明文由装配层从密库
//     解出后作为一次性 []byte 递给 Mount,在 executil.RunWithStdin 的
//     返回路径上原地清零(credentials.go 裁决)。

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"naslo/internal/errs"
)

// ProviderName 是登记在后端绑定行上的 Provider 实例身份(§3.2;与
// fslocal.ProviderName 同一拼写空间)。
const ProviderName = "remote-mount"

// 协议封闭词表。
const (
	ProtocolNFS  Protocol = "nfs"
	ProtocolCIFS Protocol = "cifs"
)

// Protocol 是远程挂载协议(冻结字符串)。
type Protocol string

// protocolVocabulary 冻结协议词表。
var protocolVocabulary = map[Protocol]bool{
	ProtocolNFS: true, ProtocolCIFS: true,
}

// mountinfo 里远程族文件系统的 token(观察面主键的一部分)。nfs=v3 实测
// (testdata/mountinfo-nfs3.golden);nfs4 token 的真机钉死在 tests/vm 腿
// (容器化 NFSv4 未达成,见 doc.go);cifs 实测(mountinfo-cifs.golden)。
const (
	FSTypeNFS  = "nfs"
	FSTypeNFS4 = "nfs4"
	FSTypeCIFS = "cifs"
)

// RemoteFSTypes 是远程挂载族 fstype 封闭集:观察面只把这三个 token 认作
// 远程挂载(绝不 umount/判定词表外的挂载点,哪怕它恰好叫这个名字的变体
// ——扩集是代码变更)。
var RemoteFSTypes = map[string]bool{
	FSTypeNFS: true, FSTypeNFS4: true, FSTypeCIFS: true,
}

// SecretRef 是密库引用(不透明 handle):非空、无空白、有界。明文永不进
// 本包——引用由装配层解析,解出的字节只经 credentials.go 的 stdin 面。
type SecretRef string

// Intent 是一次远程挂载的完整词形输入。
type Intent struct {
	// Protocol 在封闭词表内(nfs|cifs)。
	Protocol Protocol
	// Server 是远端地址:RFC-1123 主机名或 IPv4 字面量。拒绝 IPv6/冒号
	// 形态:冒号在 NFS 源拼写(host:path)与 UNC(//host/share)里都是
	// 结构字符,不含糊优先于支持面(要 v6 是代码变更,带 bracket 规则)。
	Server string
	// Export 对 nfs 是服务端绝对路径(/pool/ds 形态);对 cifs 是共享名
	// (单组件)。两侧词形见各自校验。
	Export string
	// UserName 仅 cifs:远端账号名。nfs 用 AUTH_SYS 主机身份,无账号。
	UserName string
	// Credential 仅 cifs:密库引用;明文永不在此。nfs 必须为空——给 NFS
	// 带凭据是调用方误解,typed 拒绝不静默丢弃(诚实拒绝语义)。
	Credential SecretRef
	// MountPoint 是本地挂载点(绝对路径;必须已存在——挂载点的创建是
	// 产品链的显式动作,Provider 不发明"顺手 mkdir"的写权限)。
	MountPoint string
	// Options 是封闭词表内的挂载选项(可空;顺序保留)。
	Options []string
}

// Source 渲染挂载源: nfs → server:/export; cifs → //server/share。
// 该拼写即 mountinfo 源字段的书写形态(实测:nfs 源保留主机名原样)。
func (i Intent) Source() string {
	if i.Protocol == ProtocolCIFS {
		return "//" + i.Server + "/" + i.Export
	}
	return i.Server + ":" + i.Export
}

// Validate 是意图的词形闸:全部在效果之前拒绝(SCHEMA_INVALID 是调用方
// 错误,不是远端状态)。跨字段裁决(凭据↔协议)也在这里。
func (i Intent) Validate() error {
	if !protocolVocabulary[i.Protocol] {
		return errs.E(errs.CodeSchemaInvalid,
			"remote mount protocol is not in the product vocabulary (nfs/cifs)",
			"field", "protocol", "protocol", string(i.Protocol))
	}
	if err := validateHost(i.Server); err != nil {
		return err
	}
	if i.Protocol == ProtocolNFS {
		if err := validateNFSExport(i.Export); err != nil {
			return err
		}
		if i.UserName != "" {
			return errs.E(errs.CodeSchemaInvalid,
				"nfs mounts carry no user name (AUTH_SYS host identity); set user name only for cifs",
				"field", "userName")
		}
		if i.Credential != "" {
			return errs.E(errs.CodeSchemaInvalid,
				"nfs mounts carry no secret material (AUTH_SYS); a credential reference on an nfs intent is a caller error",
				"field", "credentialRef")
		}
	} else {
		if err := validateCIFSShare(i.Export); err != nil {
			return err
		}
		if err := validateUserName(i.UserName); err != nil {
			return err
		}
		if err := i.Credential.validate(); err != nil {
			return err
		}
	}
	if _, err := normalizeMountPoint(i.MountPoint); err != nil {
		return err
	}
	return validateOptions(i.Protocol, i.Options)
}

// SecretValidated 报告该意图在词形上是否有资格携带密钥字节(cifs 且引用
// 已过闸)。Mount 的执行腿以此为前置。
func (i Intent) SecretValidated() bool {
	return i.Protocol == ProtocolCIFS && i.Credential != ""
}

// validate 报告密钥引用词形:非空、≤256 字节、字符集
// [A-Za-z0-9._:/-](密库自身的引用形态,不带空白/控制字符)。
func (r SecretRef) validate() error {
	s := string(r)
	switch {
	case s == "":
		return errs.E(errs.CodeSchemaInvalid,
			"cifs mount requires a credential reference; plaintext credentials never enter the intent",
			"field", "credentialRef")
	case len(s) > 256:
		return errs.E(errs.CodeSchemaInvalid, "credential reference exceeds 256 bytes", "field", "credentialRef")
	}
	for j := 0; j < len(s); j++ {
		c := s[j]
		ok := c == '.' || c == '_' || c == ':' || c == '/' || c == '-' ||
			(c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !ok {
			return errs.E(errs.CodeSchemaInvalid,
				"credential reference contains a character outside the reference alphabet",
				"field", "credentialRef")
		}
	}
	return nil
}

// hostPattern:IPv4 字面量或 RFC-1123 主机名(字母/数字开头,点与连字符
// 在内)。无冒号(v6/端口)、无斜杠、无 flag 形——server 只做一个 argv
// 元素的组成部分,结构字符由 Source 渲染统一添加。
var hostPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

// validateHost 钉远端地址词形:非空、≤253 字节、无空白/控制字符、字符集
// 白名单(与 nfs 包探针地址同一保守形态,去掉冒号——见 Server 字段注释)。
func validateHost(server string) error {
	switch {
	case strings.TrimSpace(server) == "":
		return errs.E(errs.CodeSchemaInvalid, "remote mount requires the server address", "field", "server")
	case len(server) > 253:
		return errs.E(errs.CodeSchemaInvalid, "server address exceeds 253 bytes", "field", "server")
	case strings.ContainsAny(server, " \t\n\r\x00"):
		return errs.E(errs.CodeSchemaInvalid, "server address contains whitespace or a control character", "field", "server")
	case !hostPattern.MatchString(server):
		return errs.E(errs.CodeSchemaInvalid,
			"server address %q is not a hostname or IPv4 literal (IPv6 and port suffixes are not in the vocabulary)",
			server, "field", "server", "server", server)
	}
	return nil
}

// remotePathComponent 是导出/共享路径组件字符集:字母数字与 ._-。
// 空白、斜杠内注入字符、引号、通配符都不在词表内(远端路径进 argv 与
// mountinfo,保守字符集是注入边界)。
var remotePathComponent = regexp.MustCompile(`^[A-Za-z0-9._\-]+$`)

// validateNFSExport 钉服务端导出路径:必须以 "/" 起,组件非空且不含
// "." / ".."(相对段在服务端导出词表里没有合法含义,拒绝优于清洗——
// 清洗会改写远端身份)。长度 ≤4096(内核路径预算)。
func validateNFSExport(export string) error {
	if export == "" {
		return errs.E(errs.CodeSchemaInvalid, "nfs mount requires the export path", "field", "export")
	}
	if len(export) > 4096 {
		return errs.E(errs.CodeSchemaInvalid, "export path exceeds the 4096-byte path budget", "field", "export")
	}
	if !strings.HasPrefix(export, "/") {
		return errs.E(errs.CodeSchemaInvalid, "nfs export path must be absolute on the server", "field", "export", "export", export)
	}
	for _, comp := range strings.Split(strings.TrimPrefix(export, "/"), "/") {
		if !remotePathComponent.MatchString(comp) || comp == "." || comp == ".." {
			return errs.E(errs.CodeSchemaInvalid,
				"nfs export path component %q is outside the vocabulary (no dots-only, whitespace, or injection characters)", comp,
				"field", "export")
		}
	}
	return nil
}

// validateCIFSShare 钉共享名:单组件、字符集内、≤255 字节、非 "."/".."。
func validateCIFSShare(share string) error {
	switch {
	case share == "":
		return errs.E(errs.CodeSchemaInvalid, "cifs mount requires the share name", "field", "export")
	case share == "." || share == "..":
		return errs.E(errs.CodeSchemaInvalid, "share name %q is not a share", share, "field", "export")
	case len(share) > 255:
		return errs.E(errs.CodeSchemaInvalid, "share name exceeds 255 bytes", "field", "export")
	case !remotePathComponent.MatchString(share):
		return errs.E(errs.CodeSchemaInvalid,
			"share name %q is outside the vocabulary (single component, no whitespace or injection characters)", share,
			"field", "export")
	}
	return nil
}

// userNamePattern 是 cifs 账号名词形(保守字符集;远端账号进 argv 的
// -o user= 参数,词表是注入边界)。
var userNamePattern = regexp.MustCompile(`^[A-Za-z0-9._@\-]{1,128}$`)

func validateUserName(user string) error {
	if !userNamePattern.MatchString(user) {
		return errs.E(errs.CodeSchemaInvalid,
			"cifs mount requires a user name within the vocabulary (1..128 of letters, digits, . _ @ -)",
			"field", "userName")
	}
	return nil
}

// normalizeMountPoint 冻结挂载点形态(与 domain/storage 的挂载点同一
// 词形纪律:TrimSpace、绝对、Clean;两侧收敛到同一字符串)。
func normalizeMountPoint(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "mount point must not be empty", "field", "mountPoint")
	}
	if !filepath.IsAbs(trimmed) {
		return "", errs.E(errs.CodeSchemaInvalid, "mount point must be an absolute path",
			"field", "mountPoint", "mountPoint", path)
	}
	return filepath.Clean(trimmed), nil
}

// nfsOptionVocabulary 是 nfs 挂载选项封闭词表:裸旗标 + 逐项值域。
// 全集进 argv 的单个 -o 参数(逗号连接),词表即注入边界。
var nfsOptionVocabulary = optionTable{
	bare: set("ro", "hard", "soft", "nosuid", "nodev", "noexec",
		"noatime", "nodiratime", "relatime", "proto=tcp"),
	keyed: map[string]*valueRange{
		"vers":      enum("3", "4.1", "4.2"),
		"timeo":     number(1, 1000000),
		"retrans":   number(0, 100000),
		"retry":     number(0, 100000),
		"port":      number(1, 65535),
		"mountport": number(1, 65535),
	},
}

// cifsOptionVocabulary 是 cifs 挂载选项封闭词表(凭据永不在此:user=
// 由意图的 UserName 渲染,pass=/cred= 词表内根本没有——执行腿从 stdin
// 喂密码,credentials.go 裁决)。
var cifsOptionVocabulary = optionTable{
	bare: set("ro", "hard", "soft", "nosuid", "nodev", "noexec",
		"noatime", "iocharset=utf8"),
	keyed: map[string]*valueRange{
		"vers":          enum("2.1", "3.0", "3.1.1"),
		"uid":           number(0, 4294967294),
		"gid":           number(0, 4294967294),
		"file_mode":     octalMode(),
		"dir_mode":      octalMode(),
		"echo_interval": number(1, 65535),
	},
}

// optionTable 是一个协议的选项词表:bare 是裸旗标集合,keyed 是
// key=value 形态的值域表(键封闭,值域逐项钉死)。
type optionTable struct {
	bare  map[string]bool
	keyed map[string]*valueRange
}

type valueRange struct {
	check func(value string) bool
	desc  string
}

func set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

func enum(values ...string) *valueRange {
	allowed := set(values...)
	return &valueRange{check: func(v string) bool { return allowed[v] },
		desc: "one of " + strings.Join(values, "|")}
}

func number(min, max int64) *valueRange {
	return &valueRange{check: func(v string) bool {
		var n int64
		if len(v) == 0 || len(v) > 10 {
			return false
		}
		for j := 0; j < len(v); j++ {
			if v[j] < '0' || v[j] > '9' {
				return false
			}
			n = n*10 + int64(v[j]-'0')
		}
		return n >= min && n <= max
	}, desc: fmt.Sprintf("integer %d..%d", min, max)}
}

var octalModePattern = regexp.MustCompile(`^0?[0-7]{3,4}$`)

func octalMode() *valueRange {
	return &valueRange{check: func(v string) bool { return octalModePattern.MatchString(v) },
		desc: "octal mode like 0755"}
}

// validateOptions 过封闭词表:未知成员/越值域 = SCHEMA_INVALID(词表是
// 安全面,不是纠错面;拒绝优于猜测)。
func validateOptions(p Protocol, options []string) error {
	var table optionTable
	switch p {
	case ProtocolNFS:
		table = nfsOptionVocabulary
	case ProtocolCIFS:
		table = cifsOptionVocabulary
	default:
		return errs.E(errs.CodeSchemaInvalid, "unknown protocol", "field", "protocol")
	}
	for _, opt := range options {
		if opt == "" {
			return errs.E(errs.CodeSchemaInvalid, "mount options contain an empty member", "field", "options")
		}
		if table.bare[opt] {
			continue
		}
		key, value, hasValue := strings.Cut(opt, "=")
		if hasValue {
			if vr, ok := table.keyed[key]; ok && vr.check(value) {
				continue
			}
			if _, ok := table.keyed[key]; ok {
				return errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("mount option %q has a value outside the vocabulary (want %s)", opt, table.keyed[key].desc),
					"field", "options", "option", opt)
			}
		}
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mount option %q is outside the closed vocabulary", opt),
			"field", "options", "option", opt)
	}
	return nil
}

// renderOptions 把已过闸的选项列表逗号连接成 -o 参数值(空表 = 无 -o;
// 顺序保留——选项顺序是 mount 的语义一部分)。
func renderOptions(options []string) string {
	return strings.Join(options, ",")
}
