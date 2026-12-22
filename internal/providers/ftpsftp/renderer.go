package ftpsftp

// 渲染器(naslo-lim.4;形状照 smb/webdav renderer 裁剪;architecture.md
// §5.2)。纯函数:结构化输入 → 确定性字节输出(Artifact.Body + SHA-256
// digest),零 IO、零环境读取、零时间。渲染核同时被观察侧复用(语义重
// 发射做漂移诊断),digest 按构造可比。
//
// 两个 NAS 独占产物:
//
//   - RenderConfig:sftpgo.json——实例的协议监听与数据提供者声明。文件
//     是 NAS 独占的(SFTPGo 只在 Web 管理面保存配置时重写文件;本渲染把
//     Web 管理面整体关闭,实测钉死 httpd bindings 空 = "HTTP server not
//     started"):因此观察是全文件字节全等,没有 smb 的「共享配置中的管
//     理切片」问题。
//   - RenderUsers:用户 dump(data_provider memory driver 启动装载,
//     实测从 data_provider.name 路径整份装载)。凭据只进哈希/公钥形态;
//     实测一条非法记录整份拒绝(all-or-nothing)→ 渲染端镜像后端校验,
//     typed 拒绝在触盘之前。
//
// 渲染纪律(照 smb):值永不被「转义」——JSON 结构由 encoding/json 承担,
// 一切语义字段(名字/路径/哈希/公钥行)在入口形状校验 typed 拒绝;字段
// 只渲染与后端缺省不同或携带 NAS 数据的项(缺省等值行不渲染——观测诊断
// 不给「删除缺省等值行」留伪装空间;naslo-5cq 同源:不回填、不空转)。
// NAS 锚:顶层 "naslo":{"managed":true} 实测被后端忽略(未知顶层键容
// 忍),是实例出示(instance.go)与观察 L2 的 NAS 归属证据。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// managedMarker 是用户 dump 的 NAS 归属锚(渲染恒发射;观察 L2 按它识别
// NAS 管理文件,缺失 = 文件不再归 NAS,typed 拒绝)。
var managedMarker = map[string]any{"managed": true}

// managedMarkerFor 是配置产物的 NAS 归属锚:在 managed 之上携带铸造的
// 实例 UID(naslo-lim.2:UID 进渲染标记与身份指纹——同路径重建携带不同
// UID 时不再是同一实例的证据;身份出示 instance.go 与它共用同一判据)。
func managedMarkerFor(instanceUID string) map[string]any {
	return map[string]any{"managed": true, "instance": instanceUID}
}

// Artifact 是一次渲染的产物:完整字节 + SHA-256 digest(hex)。
type Artifact struct {
	Digest string `json:"digest"`
	Body   string `json:"body"`
}

// --- 配置产物 -------------------------------------------------------------

// SFTPBinding 是一个 SFTP 监听声明(§5.2 listener 配置;binding 的公开
// 名/目录映射在领域层,渲染只携带监听事实)。
type SFTPBinding struct {
	// Address 是监听地址字面量(空串 = 后端缺省全接口——渲染器不发明
	// 通配,空地址必须是显式输入;校验拒绝结构字符)。
	Address string
	// Port 是监听端口。
	Port int
}

// TLSVocabulary 是 FTP binding 的传输安全封闭词表(能力差异如实呈现:
// plain = 明文协议,凭据与数据线上可读;explicit/implicit = FTPS)。
type TLSVocabulary string

const (
	// TLSNone 是明文 FTP。风险在词表名字里,不冒充安全。
	TLSNone TLSVocabulary = "plain"
	// TLSExplicit 是显式 FTPS(控制通道 AUTH TLS 升级;实测明文登录被
	// "421 TLS is required" 拒绝)。
	TLSExplicit TLSVocabulary = "explicit"
	// TLSImplicit 是隐式 FTPS(连接即 TLS)。
	TLSImplicit TLSVocabulary = "implicit"
)

// FTPBinding 是一个 FTP/FTPS 监听声明。
type FTPBinding struct {
	Address string
	Port    int
	// TLSMode 是传输安全词表;plain 之外的值必须携带证书对。
	TLSMode TLSVocabulary
	// CertificatePath/CertificateKeyPath 是 PEM 证书与私钥的绝对路径
	// (TLS 模式必填;文件存在性归装配,实测缺失 = 后端启动失败腿)。
	CertificatePath    string
	CertificateKeyPath string
}

// PortRange 是 FTP 被动模式端口区间(可选;零值 = 不渲染,后端缺省
// 50000-50100)。
type PortRange struct {
	Start int
	End   int
}

// ConfigInput 是配置产物的完整结构化输入。
type ConfigInput struct {
	// InstanceUID 是登记面铸造的稳定实例 ID(pin-*),嵌进 naslo 标记
	// (naslo-lim.2:UID 进渲染标记与身份指纹)。必填且形状钉死——无 UID
	// 的产物出示不了身份证据,渲染 typed 拒绝,不造"无主"配置(§3.2:
	// 路径只用于定位,UID 才把这份配置钉在一份登记上)。
	InstanceUID string
	// SFTP 是 SFTP 监听集;渲染前按 (address,port) 排序。空 = 本代际不
	// 暴露 SFTP(移除 binding = 渲染输入的进出,nfs 先例)。
	SFTP []SFTPBinding
	// FTP 是 FTP/FTPS 监听集。空 = 不暴露 FTP。
	FTP []FTPBinding
	// HostKeys 是 SFTP 主机私钥的显式绝对路径集(可选;实测:显式路径
	// 缺失时后端拒绝创建并启动失败,生成归装配;缺省不渲染 = 后端在配置
	// 目录自动生成,实测日志钉死)。
	HostKeys []string
	// UsersDumpPath 是用户 dump 的绝对路径(data_provider.name;memory
	// driver 实测从它装载)。
	UsersDumpPath string
	// TemplatesPath 是后端模板目录的绝对路径(smtp.templates_path;实测
	// 缺省相对路径解析到配置目录,缺目录 = 启动即退,故必填绝对形态)。
	TemplatesPath string
	// PassivePortRange 可选;设置时渲染(Start<End,1..65535)。
	PassivePortRange PortRange
}

// renderedConfig 是配置产物的发射形状(json 字段序 = 字节序)。字段只
// 携带与后端缺省不同或 NAS 专有的数据;nil/空切片字段不发射
// (omitempty)。诊断重发射用同一结构。
type renderedConfig struct {
	Naslo map[string]any `json:"naslo"`
	SFTPD *renderedSFTPD `json:"sftpd,omitempty"`
	FTPD  *renderedFTPD  `json:"ftpd,omitempty"`
	// HTTPD 整体关闭是恒发射的安全基线(后端缺省开 8080 Web 管理面,
	// 实测钉死):渲染空 bindings = "HTTP server not started"。
	HTTPD *renderedHTTPD `json:"httpd,omitempty"`
	SMTP  *renderedSMTP  `json:"smtp,omitempty"`
	Data  *renderedData  `json:"data_provider,omitempty"`
}

type renderedSFTPD struct {
	// EnabledSSHCommands 恒空切片(渲染 null?否——JSON 数组空 → [];
	// 后端缺省 [md5sum sha1sum sha256sum cd pwd scp],实测钉死渲染空 =
	// "enabled SSH commands []")。指针形态保证空数组发射(非 nil)。
	EnabledSSHCommands *[]string      `json:"enabled_ssh_commands"`
	Bindings           []renderedBind `json:"bindings,omitempty"`
	HostKeys           []string       `json:"host_keys,omitempty"`
}

type renderedBind struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	// ApplyProxyConfig 恒 false(PROXY 协议是装配显式声明的面,后端缺省
	// true,实测渲染 false 后监听照常)。指针形态保证 false 发射。
	ApplyProxyConfig *bool `json:"apply_proxy_config"`
}

type renderedFTPBind struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	// TLSMode 是后端整数词汇(0 明文 / 1 explicit / 2 implicit,实测)。
	TLSMode            int    `json:"tls_mode,omitempty"`
	CertificateFile    string `json:"certificate_file,omitempty"`
	CertificateKeyFile string `json:"certificate_key_file,omitempty"`
	ApplyProxyConfig   *bool  `json:"apply_proxy_config"`
}

type renderedFTPD struct {
	Bindings         []renderedFTPBind `json:"bindings,omitempty"`
	PassivePortRange *renderedRange    `json:"passive_port_range,omitempty"`
}

type renderedRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type renderedHTTPD struct {
	Bindings []renderedBind `json:"bindings"`
}

type renderedSMTP struct {
	TemplatesPath string `json:"templates_path"`
}

type renderedData struct {
	Driver string `json:"driver"`
	// Name 是 memory driver 的 dump 路径(实测:memory driver 从 name
	// 装载 dump;绝对路径渲染)。
	Name string `json:"name"`
}

// RenderConfig 编译配置产物。确定性:同输入 ⇒ 同字节(监听按地址/端口
// 序,json.MarshalIndent 固定缩进,结尾换行)。
func RenderConfig(in ConfigInput) (Artifact, error) {
	if err := instance.ValidUID(in.InstanceUID); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config render: %v", err), "field", "instanceUid")
	}
	if err := validateConfigPathArg(in.UsersDumpPath); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config render: users dump path: %v", err), "path", in.UsersDumpPath)
	}
	if err := validateConfigPathArg(in.TemplatesPath); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config render: templates path: %v", err), "path", in.TemplatesPath)
	}
	out := renderedConfig{
		Naslo: managedMarkerFor(in.InstanceUID),
		HTTPD: &renderedHTTPD{Bindings: []renderedBind{}},
		SMTP:  &renderedSMTP{TemplatesPath: in.TemplatesPath},
		Data:  &renderedData{Driver: "memory", Name: in.UsersDumpPath},
	}
	// SFTP 监听:确定性序(地址,端口);渲染恒携带空 enabled_ssh_commands
	// (安全基线:后端缺省暴露 md5sum/sha1sum/sha256sum/cd/pwd/scp 服务端
	// 命令面,NAS 恒关——§5.2「不将 SFTP 的提供等同于授予宿主 shell 访问」)。
	if len(in.SFTP) > 0 {
		binds := make([]renderedBind, 0, len(in.SFTP))
		seen := make(map[string]bool, len(in.SFTP))
		for _, b := range in.SFTP {
			if err := validateEndpoint(b.Address, b.Port); err != nil {
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("config render: sftp binding: %v", err),
					"address", b.Address, "port", fmt.Sprint(b.Port))
			}
			key := fmt.Sprintf("%s/%d", b.Address, b.Port)
			if seen[key] {
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					"config render holds a duplicate sftp binding",
					"address", b.Address, "port", fmt.Sprint(b.Port))
			}
			seen[key] = true
			binds = append(binds, renderedBind{Address: b.Address, Port: b.Port, ApplyProxyConfig: boolPtr(false)})
		}
		sortBinds(binds)
		empty := []string{}
		out.SFTPD = &renderedSFTPD{EnabledSSHCommands: &empty, Bindings: binds}
		// HostKeys:显式路径集(存在性归装配;实测缺失 = 启动失败腿)。
		if len(in.HostKeys) > 0 {
			keys := make([]string, 0, len(in.HostKeys))
			keySeen := make(map[string]bool, len(in.HostKeys))
			for _, k := range in.HostKeys {
				if err := validateConfigPathArg(k); err != nil {
					return Artifact{}, errs.E(errs.CodeSchemaInvalid,
						fmt.Sprintf("config render: host key path: %v", err), "path", k)
				}
				if keySeen[k] {
					return Artifact{}, errs.E(errs.CodeSchemaInvalid,
						"config render holds a duplicate host key path", "path", k)
				}
				keySeen[k] = true
				keys = append(keys, k)
			}
			sortStrings(keys)
			out.SFTPD.HostKeys = keys
		}
	}
	// FTP 监听。
	if len(in.FTP) > 0 {
		binds := make([]renderedFTPBind, 0, len(in.FTP))
		seen := make(map[string]bool, len(in.FTP))
		for _, b := range in.FTP {
			if err := validateEndpoint(b.Address, b.Port); err != nil {
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("config render: ftp binding: %v", err),
					"address", b.Address, "port", fmt.Sprint(b.Port))
			}
			key := fmt.Sprintf("%s/%d", b.Address, b.Port)
			if seen[key] {
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					"config render holds a duplicate ftp binding",
					"address", b.Address, "port", fmt.Sprint(b.Port))
			}
			seen[key] = true
			fb := renderedFTPBind{Address: b.Address, Port: b.Port, ApplyProxyConfig: boolPtr(false)}
			switch b.TLSMode {
			case TLSNone:
				fb.TLSMode = 0
			case TLSExplicit:
				if b.CertificatePath == "" || b.CertificateKeyPath == "" {
					return Artifact{}, errs.E(errs.CodeSchemaInvalid,
						"config render: an explicit-TLS ftp binding requires its certificate and key paths (TLS without a certificate would fail the boot; refusing the capability lie)",
						"address", b.Address, "port", fmt.Sprint(b.Port))
				}
				fb.TLSMode = 1
			case TLSImplicit:
				if b.CertificatePath == "" || b.CertificateKeyPath == "" {
					return Artifact{}, errs.E(errs.CodeSchemaInvalid,
						"config render: an implicit-TLS ftp binding requires its certificate and key paths",
						"address", b.Address, "port", fmt.Sprint(b.Port))
				}
				fb.TLSMode = 2
			default:
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("config render: ftp binding TLS mode %q is not in the vocabulary (plain/explicit/implicit)", b.TLSMode),
					"address", b.Address, "port", fmt.Sprint(b.Port))
			}
			if b.TLSMode != TLSNone {
				if err := validateConfigPathArg(b.CertificatePath); err != nil {
					return Artifact{}, errs.E(errs.CodeSchemaInvalid,
						fmt.Sprintf("config render: ftp certificate path: %v", err), "path", b.CertificatePath)
				}
				if err := validateConfigPathArg(b.CertificateKeyPath); err != nil {
					return Artifact{}, errs.E(errs.CodeSchemaInvalid,
						fmt.Sprintf("config render: ftp certificate key path: %v", err), "path", b.CertificateKeyPath)
				}
				fb.CertificateFile = b.CertificatePath
				fb.CertificateKeyFile = b.CertificateKeyPath
			}
			binds = append(binds, fb)
		}
		sortFTPBinds(binds)
		out.FTPD = &renderedFTPD{Bindings: binds}
		if in.PassivePortRange.Start != 0 || in.PassivePortRange.End != 0 {
			r := in.PassivePortRange
			if r.Start < 1 || r.End > 65535 || r.Start > r.End {
				return Artifact{}, errs.E(errs.CodeSchemaInvalid,
					"config render: passive port range must be 1..65535 with start <= end",
					"start", fmt.Sprint(r.Start), "end", fmt.Sprint(r.End))
			}
			out.FTPD.PassivePortRange = &renderedRange{Start: r.Start, End: r.End}
		}
	}
	return artifactOf(out)
}

// --- 用户 dump 产物 ---------------------------------------------------------

// UserSpec 是一条授权行:账号 → 产品三值(rights.ProductAccess,RW/RO/
// DENY——不发明第二套授权词汇)+ 凭据材料(哈希/公钥形态)。
type UserSpec struct {
	// Username 是 SFTPGo 账号名(保守字母表,见 validateUsername)。
	Username string
	// SecretHash 是 SFTPGo 接受的口令哈希($2a$/$2b$/$2y$/argon2id/
	// $5$/$6$ 形态;实测 $5$ unixcrypt 全腿通过)。明文口令在渲染入口
	// typed 拒绝:dump 是落盘物,digest 是读回锚,秘密绝不进两者。空串
	// = 无口令凭据,必须携带公钥。
	SecretHash string
	// PublicKeys 是 SSH 公钥行(每行一条;实测 ed25519 公钥登录全腿通过)。
	PublicKeys []string
	// Access 是产品三值;映射语义见 permface.go。
	Access rights.ProductAccess
	// Dir 是本行的被导出宿主绝对路径(空 = UsersInput.Dir 的全实例缺省;
	// naslo-gdd 多目录绑定的最小开口:一个账号一个 home_dir,两个目录的
	// 授权经两个账号兑现,不发明虚拟目录映射面)。
	Dir string
}

// UsersInput 是用户 dump 产物的完整结构化输入:一个实例 dump 承载该实例
// 的用户面(naslo-gdd 起支持多目录绑定:逐行 Dir 覆盖缺省;SFTPGo 用户
// 记录的 home_dir 是数据面边界,实测钉死 ../ 归一化与 symlink 逃逸都出
// 不去)。
type UsersInput struct {
	// Dir 是全实例缺省的被导出宿主绝对路径(未携带逐行 Dir 的行的
	// home_dir;装配层已完成内部视图根到宿主路径的解析)。空串合法,当
	// 且仅当每一行都自带 Dir——没有目录就没有可兑现的导出承诺,渲染
	// typed 拒绝,不造无主 home。
	Dir string
	// Users 是授权行集;渲染前按用户名字节序排序。
	Users []UserSpec
}

// userRecord 是 dump 里的单条用户记录(实测最小可装载形状:username/
// password/public_keys/home_dir/permissions/status;后端校验其余缺省)。
type userRecord struct {
	ID          int              `json:"id"`
	Username    string           `json:"username"`
	Password    string           `json:"password,omitempty"`
	PublicKeys  []string         `json:"public_keys,omitempty"`
	HomeDir     string           `json:"home_dir"`
	Permissions map[string][]any `json:"permissions"`
	Status      int              `json:"status"`
}

// renderedUsers 是 dump 产物形状(naslo 锚 + 用户/文件夹/组)。
type renderedUsers struct {
	Naslo   map[string]any `json:"naslo"`
	Users   []userRecord   `json:"users"`
	Folders []any          `json:"folders"`
	Groups  []any          `json:"groups"`
}

// RenderUsers 编译用户 dump 产物。零行集 = 合法空代际(naslo-inkb:末位
// 退出——最后一条 binding 停用/最后一个供给撤回——的「不再导出」必须可
// 落盘,否则旧代际含已撤凭据继续占据协议面)。其余准入(全 DENY/重复/
// 矛盾/坏名字/无凭据/无目录)typed 拒绝——渲染一个无人能认证的非空
// dump 是 fail-open(§6.2)。确定性:用户按名字节序。
func RenderUsers(in UsersInput) (Artifact, error) {
	if in.Dir != "" {
		if err := validateExportPath(in.Dir); err != nil {
			return Artifact{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("users render: %v", err), "path", in.Dir)
		}
	}
	face, err := UserFaceFrom(in.Users)
	if err != nil {
		return Artifact{}, err
	}
	// id 按用户名字节序派生(naslo-nvzj):face 是 UserFaceFrom 排序后的
	// 副本——迭代 face 而非 in.Users,同一事实集不因输入序改变 id↔username
	// 映射,digest 是输入序无关的基线身份。
	records := make([]userRecord, 0, len(face))
	for i, row := range face {
		rec, rerr := userRecordFrom(row, in.Dir, i+1)
		if rerr != nil {
			return Artifact{}, rerr
		}
		records = append(records, rec)
	}
	sortRecords(records)
	out := renderedUsers{
		Naslo:   managedMarker,
		Users:   records,
		Folders: []any{},
		Groups:  []any{},
	}
	return artifactOf(out)
}

// userRecordFrom 把一条授权行编译为用户记录(映射语义的渲染端;观察读回
// 用同一形状,见 permface.go)。dir 是全实例缺省 home;行自带 Dir 时以行
// 为准(naslo-gdd 多目录绑定)。
func userRecordFrom(row UserSpec, dir string, id int) (userRecord, error) {
	if err := validateUsername(row.Username); err != nil {
		return userRecord{}, err
	}
	home := row.Dir
	if home == "" {
		home = dir
	}
	if home == "" {
		return userRecord{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("users render: %q carries no export directory (neither a per-row dir nor the input-wide default): a record without a home cannot be rendered", row.Username),
			"username", row.Username)
	}
	if err := validateExportPath(home); err != nil {
		return userRecord{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("users render: %q export dir: %v", row.Username, err), "username", row.Username, "path", home)
	}
	if err := validateSecretHash(row.SecretHash); err != nil {
		return userRecord{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("users render: %q secret: %v", row.Username, err), "username", row.Username)
	}
	keys := make([]string, 0, len(row.PublicKeys))
	for _, k := range row.PublicKeys {
		if err := validatePublicKeyLine(k); err != nil {
			return userRecord{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("users render: %q public key: %v", row.Username, err), "username", row.Username)
		}
		keys = append(keys, k)
	}
	if row.SecretHash == "" && len(keys) == 0 {
		return userRecord{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("users render: %q carries no credential material (neither a password hash nor a public key): the record could never authenticate", row.Username),
			"username", row.Username)
	}
	rec := userRecord{
		ID:       id,
		Username: row.Username,
		Password: row.SecretHash,
		HomeDir:  home,
		Status:   1,
	}
	if len(keys) > 0 {
		rec.PublicKeys = keys
	}
	// 权限映射(实测钉死;语义详见 permface.go 头注)。
	switch row.Access {
	case rights.AccessReadWrite:
		rec.Permissions = map[string][]any{"/": {"*"}}
	case rights.AccessReadOnly:
		rec.Permissions = map[string][]any{"/": {"list", "download"}}
	case rights.AccessDeny:
		// 实测:空 permissions 记录被后端整份拒绝("no permissions granted
		// for the directory")→ DENY = 显式 disabled 记录(status=0)+ 最小
		// 合法权限;wire 上 530/Login denied,服务端日志逐字
		// "user \"X\" is disabled"(connection_failed)。
		rec.Permissions = map[string][]any{"/": {"list"}}
		rec.Status = 0
	default:
		return userRecord{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("users render: access for %q is not in the product vocabulary (RW/RO/DENY)", row.Username),
			"username", row.Username, "access", string(row.Access))
	}
	return rec, nil
}

// --- 导出判定面(装配的运行时账号供给缝)-------------------------------------

// ValidateUsername 钉账号名形状(validateUsername 的导出面):运行时账号
// 供给端点在触库/触盘之前用与渲染入口同一判定拒绝越形名字,不复制词表。
func ValidateUsername(name string) error { return validateUsername(name) }

// ValidatePublicKeyLine 钉公钥行形状(validatePublicKeyLine 的导出面):
// 供给端点入库前用同一判定,密钥类型的真实性归后端装载校验(实测:非法
// 记录整份 dump 拒载,准入在 typed 门)。
func ValidatePublicKeyLine(key string) error { return validatePublicKeyLine(key) }

// --- 公共底座 --------------------------------------------------------------

// artifactOf 把发射结构序列化为确定性字节并摘要。缩进固定、结尾换行:
// 这些字节是文件身份,digest 是确认基线锚(§3.2)。
func artifactOf(v any) (Artifact, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return Artifact{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("ftpsftp render: marshaling a typed shape cannot fail: %v", err))
	}
	body := string(raw) + "\n"
	sum := sha256.Sum256([]byte(body))
	return Artifact{Digest: hex.EncodeToString(sum[:]), Body: body}, nil
}

func boolPtr(v bool) *bool { return &v }

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func sortBinds(b []renderedBind) {
	for i := 1; i < len(b); i++ {
		for j := i; j > 0 && bindLess(b[j], b[j-1]); j-- {
			b[j], b[j-1] = b[j-1], b[j]
		}
	}
}

func bindLess(a, b renderedBind) bool {
	if a.Address != b.Address {
		return a.Address < b.Address
	}
	return a.Port < b.Port
}

func sortFTPBinds(b []renderedFTPBind) {
	for i := 1; i < len(b); i++ {
		for j := i; j > 0 && ftpLess(b[j], b[j-1]); j-- {
			b[j], b[j-1] = b[j-1], b[j]
		}
	}
}

func ftpLess(a, b renderedFTPBind) bool {
	if a.Address != b.Address {
		return a.Address < b.Address
	}
	return a.Port < b.Port
}

func sortRecords(r []userRecord) {
	for i := 1; i < len(r); i++ {
		for j := i; j > 0 && r[j].Username < r[j-1].Username; j-- {
			r[j], r[j-1] = r[j-1], r[j]
		}
	}
}

// validateEndpoint 钉监听端点形状:plain 字面地址(无空白/斜杠/行结构,
// 拒旗形首字符)+ 端口区间。空地址是合法输入(= 后端全接口缺省),必须
// 显式传空串,渲染器不替调用方发明暴露面。
func validateEndpoint(address string, port int) error {
	switch {
	case len(address) > 253:
		return fmt.Errorf("endpoint address exceeds 253 bytes")
	case strings.HasPrefix(address, "-"):
		return fmt.Errorf("endpoint address %q is flag-shaped", address)
	case strings.ContainsAny(address, " \t\r\n\x00/"):
		return fmt.Errorf("endpoint address must be a plain literal (no whitespace, slashes, line breaks)")
	case port < 1 || port > 65535:
		return fmt.Errorf("endpoint port out of range: %d", port)
	}
	for _, r := range address {
		if unicode.IsControl(r) {
			return fmt.Errorf("endpoint address carries a control character")
		}
	}
	return nil
}

// validateConfigPathArg 钉绝对路径槽形状(smb configPathArg 同款)。
func validateConfigPathArg(v string) error {
	switch {
	case v == "":
		return fmt.Errorf("path must be a non-empty absolute path")
	case strings.HasPrefix(v, "-"):
		return fmt.Errorf("path %q is flag-shaped", v)
	case strings.ContainsRune(v, 0):
		return fmt.Errorf("path must not contain NUL")
	case len(v) > 4096:
		return fmt.Errorf("path exceeds the 4096-byte path budget")
	case !strings.HasPrefix(v, "/"):
		return fmt.Errorf("path must be an absolute path, got %q", v)
	}
	return nil
}

// validateExportPath 钉导出目录形状(smb validateSharePath 同款:绝对、
// clean、逃逸自由、渲染器无法表示为数据的结构字符一律拒绝)。
func validateExportPath(p string) error {
	if err := validateConfigPathArg(p); err != nil {
		return err
	}
	switch {
	case strings.ContainsAny(p, "\r\n\t"):
		return fmt.Errorf("path carries a line-structure character")
	case strings.ContainsRune(p, '%'):
		return fmt.Errorf("path carries '%%' (percent data is not path-safe in this render)")
	case strings.ContainsAny(p, "[]{}"):
		return fmt.Errorf("path carries a JSON/bracket structural character")
	case strings.HasPrefix(p, " ") || strings.HasSuffix(p, " "):
		return fmt.Errorf("path must not have leading/trailing whitespace")
	}
	if filepath.Clean(p) != p {
		return fmt.Errorf("path must be the clean absolute path (no dot-dot escape, no double slashes)")
	}
	if strings.Contains(p, "..") {
		return fmt.Errorf("path must not contain '..'")
	}
	if p == "/" {
		return fmt.Errorf("the host filesystem root is never exposed")
	}
	return nil
}

// usernamePattern 是账号名保守字母表(smb accountNamePattern 同款交集
// 哲学:后端缺省命名规则更宽,渲染面取保守子集;投影自身份域的名字先按
// 身份域规则成形)。
const maxUsernameBytes = 64

// validateUsername 钉账号名形状:首字符字母/下划线,随后字母/数字/./_/-,
// ≤64 字节。'-'/空白/控制字符开头的名字、冒号(JSON 与协议转义的麻烦
// 面)被形状排除。
func validateUsername(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("username must not be empty")
	case len(name) > maxUsernameBytes:
		return fmt.Errorf("username exceeds %d bytes", maxUsernameBytes)
	case strings.ContainsAny(name, " \t\r\n\x00:@/\\\"'`"):
		return fmt.Errorf("username %q carries a structural character (whitespace, separators, quotes)", name)
	case strings.HasPrefix(name, "-") || strings.HasPrefix(name, "."):
		return fmt.Errorf("username %q must not start with '-' or '.' (option/dot-segment shaped)", name)
	}
	for i, r := range name {
		ok := r == '_' || r == '.' || r == '-' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return fmt.Errorf("username %q is outside the pinned alphabet ([A-Za-z_] then [A-Za-z0-9._-])", name)
		}
		if unicode.IsControl(r) {
			return fmt.Errorf("username carries a control character")
		}
	}
	return nil
}

// validateSecretHash 钉口令材料形状:必须是哈希形态($ 前缀的 crypt/
// bcrypt/argon2 家族;实测 $5$ 全腿通过)。明文在渲染入口 typed 拒绝:
// dump 是落盘物,明文永不进盘、不进 digest。
func validateSecretHash(hash string) error {
	if hash == "" {
		return nil // 无口令凭据;调用方保证至少一把公钥
	}
	switch {
	case len(hash) > 256:
		return fmt.Errorf("secret hash exceeds 256 bytes")
	case !strings.HasPrefix(hash, "$"):
		return fmt.Errorf("secret material must be a hashed form ('$…'); plaintext passwords are refused at the render boundary")
	case strings.ContainsAny(hash, " \t\r\n\x00"):
		return fmt.Errorf("secret hash carries whitespace or a control character")
	}
	return nil
}

// validatePublicKeyLine 钉公钥行形状:单行、非空、≤8192 字节、无控制
// 字符。密钥类型的真实性归后端校验(实测:非法记录整份 dump 拒载,渲染
// 端镜像的准入在 typed 门,不在密钥算法表)。
func validatePublicKeyLine(key string) error {
	switch {
	case strings.TrimSpace(key) == "":
		return fmt.Errorf("public key line must not be empty")
	case len(key) > 8192:
		return fmt.Errorf("public key line exceeds 8192 bytes")
	case strings.ContainsAny(key, "\r\n\x00"):
		return fmt.Errorf("public key must be a single line")
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return fmt.Errorf("public key line carries a control character")
		}
	}
	return nil
}
