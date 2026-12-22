package helper

// SMB host-account actions. This family exposes only the fixed Unix-account
// and Samba passdb verbs needed by protocol-account management. The password
// is a one-shot JSON byte field forwarded to child stdin; it is never put in
// argv, environment, output, or persistent helper state.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	ActionSMBUnixGroupAdd   = "smb.unix.group.add"
	ActionSMBUnixUserAdd    = "smb.unix.user.add"
	ActionSMBPasswdAdd      = "smb.passwd.add"
	ActionSMBPasswdReset    = "smb.passwd.reset"
	ActionSMBPasswdDisable  = "smb.passwd.disable"
	ActionSMBPasswdEnable   = "smb.passwd.enable"
	ActionSMBPasswdWithdraw = "smb.passwd.withdraw"
	ActionSMBPasswdList     = "smb.passwd.list"
	ActionSMBPasswdStatus   = "smb.passwd.status"
)

const smbAccountTimeout = 60 * time.Second
const smbPasswordLimit = 1024

// maxSMBConfigBytes 是内容门读取的配置字节上限(NAS 管理片段是 KB 级;
// 越界 = 不是渲染器产物形状,fail-closed 拒绝,不做无界读)。
const maxSMBConfigBytes = 1 << 20

// ReasonSMBPassdbConfigContentInvalid:配置内容携带重定向参数(带路径的
// passdb backend、受限根外的私有/状态目录、include/config file/smb
// passwd file/log file)——root 的读写面被改写出受控根,naslo-sh7b。
const ReasonSMBPassdbConfigContentInvalid = "SMB_PASSDB_CONFIG_CONTENT_INVALID"

// ReasonSMBPassdbConfigSnapshotFailed:helper 无法为通过内容门的配置字节
// 建立 spawn 消费快照(私有临时文件建不出来/写不进去)——没有快照就没有
// 「子进程消费的字节 = 被校验的字节」的钉定,能力不完整就拒绝 spawn,
// 不得退回直接消费 nasd 可换字节的路径(naslo-4yt0)。
const ReasonSMBPassdbConfigSnapshotFailed = "SMB_PASSDB_CONFIG_SNAPSHOT_FAILED"

// smbSnapshotDir 是 passdb 快照落点的钉死目录(naslo-kn8a 裁决):显式
// "/tmp" 字面量传给建立 seam,不经 os.TempDir()、绝对不读 TMPDIR 环境变量。
// runit 部署脚本用 chpst(不清环境)、OpenRC 部署继承服务环境,TMPDIR 可
// 指向 naslo(nasd)属主可写目录——在那类目录里 O_EXCL 只防预植入,不防
// 创建后 unlink+同名重建:nasd uid 持有者可在快照建立与 root 子进程
// (pdbedit/smbpasswd)按名 open 之间换成自选字节,重开 naslo-4yt0 收口的
// 「校验字节≠消费字节」竞窗。/tmp 是 root 属主的 sticky 目录,非 root 不
// 能读、不能换、不能 unlink root 的快照。/tmp 缺席/不可写的宿主上快照
// 建立失败 = typed 拒绝(fail-closed),绝不退回环境漂移落点。
const smbSnapshotDir = "/tmp"

// smbSnapshotCreateTemp 是快照建立 seam(默认包装 os.CreateTemp:0600、
// O_CREAT|O_EXCL、随机不可猜名;目录实参由调用点钉死 smbSnapshotDir,
// naslo-kn8a);测试注入建立失败向量与目录实参断言。
var smbSnapshotCreateTemp = func(dir, pattern string) (*os.File, error) {
	return os.CreateTemp(dir, pattern)
}

// SMB 族 Validate/Gate 拒绝的 reason token(naslo-ymz1,封闭词表):词形与
// 前置门拒绝是策略决策,一律 gateRefuse(HELPER_GATE_REFUSED → wire
// decision=GATE_REFUSED),不以裸 error/域码折成 INTERNAL。NSS 观察失败
// 腿复用包内 STATE_UNREADABLE(证据读不到 = 拒绝,同一词义)。
const (
	// ReasonSMBAccountNameInvalid:账号/组名不在钉死字母表内。
	ReasonSMBAccountNameInvalid = "SMB_ACCOUNT_NAME_INVALID"
	// ReasonSMBAccountIDRange:UID/GID 越出正 32 位范围。
	ReasonSMBAccountIDRange = "SMB_ACCOUNT_ID_RANGE"
	// ReasonSMBUnixNamePresent:组名/账号名已在主机 NSS 上存在——重名是
	// 确定性冲突(原域码 VERSION_CONFLICT 的词义收编)。
	ReasonSMBUnixNamePresent = "SMB_UNIX_NAME_PRESENT"
	// ReasonSMBUnixIDBound:GID/UID 已绑定到别的主机身份——数字先行、
	// 名字对号的创建会造出 name-only 匹配的歧义账号。
	ReasonSMBUnixIDBound = "SMB_UNIX_ID_BOUND"
	// ReasonSMBPrimaryGroupMismatch:主组未观察或解析到不同组名——用户
	// 创建必须先有同名同 GID 的组。
	ReasonSMBPrimaryGroupMismatch = "SMB_PRIMARY_GROUP_MISMATCH"
	// ReasonSMBPasswordInvalid:密码字节不在钉死词形上(空/越限/行框
	// 字节),或本动作不吃密码却带了密码——一次性 stdin 词形门(naslo-ymz1)。
	ReasonSMBPasswordInvalid = "SMB_PASSWORD_INVALID"
	// ReasonSMBConfigPathInvalid:passdb 配置路径不在「绝对且 clean」
	// 词形上(naslo-ymz1)。
	ReasonSMBConfigPathInvalid = "SMB_CONFIG_PATH_INVALID"
	// ReasonSMBConfigPathUnobservable:配置路径解析不出真实路径(EvalSymlinks
	// 失败:缺席/权限/环)——证据读不到 = 拒绝,不猜(naslo-ymz1)。
	ReasonSMBConfigPathUnobservable = "SMB_CONFIG_PATH_UNOBSERVABLE"
	// ReasonSMBConfigPathOutsideRoot:配置路径解析后落在受限配置根之外
	// ——root 的读写面不得被改写出受控根(naslo-ymz1)。
	ReasonSMBConfigPathOutsideRoot = "SMB_CONFIG_PATH_OUTSIDE_ROOT"
	// ReasonSMBConfigPathNotRegular:配置路径不是现存常规文件(目录/特殊
	// 文件/竞窗消失)(naslo-ymz1)。
	ReasonSMBConfigPathNotRegular = "SMB_CONFIG_PATH_NOT_REGULAR"
	// ReasonNSSBeyondFiles:host 的 passwd/group NSS 源不止 files(SSSD/
	// LDAP/winbind/mymachines/systemd…)——本二进制构建钉死
	// CGO_ENABLED=0(Makefile),os/user 只读 /etc/passwd,/etc/group,
	// files 之外源里的身份看不见,「名字/ID 未占用」的缺席证明做不出来;
	// useradd/groupadd 经 libc NSS 看得见,创建会确定性冲突——前置门
	// typed 拒绝,不烧身份后让供给恒失败(NSS 无法证明时拒绝,naslo-ecg1)。
	ReasonNSSBeyondFiles = "NSS_BEYOND_FILES"
	// ReasonSMBAccountNameReserved(naslo-u9m6c):账号名落在保留宿主系统
	// 账户名集内——passdb 凭据永不为此类身份铸造(纵深腿;主防线是
	// Manager 出射面的台账核验 + Core 台账行,Helper 侧按同名集独立拒绝)。
	ReasonSMBAccountNameReserved = "SMB_ACCOUNT_NAME_RESERVED"
)

var smbAccountName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._-]{0,31}$`)

// smbReservedAccountNames 是保留宿主系统账户名集(naslo-u9m6c 纵深腿):
// 命中者永不获得 passdb 凭据。集合出处:Debian base-passwd「Debian Base
// System Users and Groups」文档列出的基础系统静态账户(root、daemon、bin、
// sys、sync、games、man、lp、mail、news、uucp、proxy、www-data、backup、
// list、irc、gnats、nobody)——基础系统的既定系统身份,任何部署形态都
// 不该被协议账号占用或铸造凭据;sshd 是本工程的追加判断(OpenSSH 特权
// 分离账户,服务器宿主普遍在场,uid<1000)。名字比较大小写不敏感
// (工程判断:Samba 侧用户名匹配存在大小写不敏感路径,凡形同即拒)。
// uid==0 的数字腿由 validateSMBUnixUser 的正 32 位区间门拒绝(0 非正);
// passdb 动作只按名字寻址、载荷无 uid 字段,故本名集门是这一侧的纵深。
var smbReservedAccountNames = map[string]struct{}{
	"root": {}, "daemon": {}, "bin": {}, "sys": {}, "sync": {}, "games": {},
	"man": {}, "lp": {}, "mail": {}, "news": {}, "uucp": {}, "proxy": {},
	"www-data": {}, "backup": {}, "list": {}, "irc": {}, "gnats": {},
	"nobody": {}, "sshd": {},
}

// IsReservedSMBAccountName 报告名字是否落在保留宿主系统账户名集内
// (大小写不敏感)。导出为单一词表源:Manager 的 SMB 账号出射面
// (sharingsmbaccounts.go)在本地先拒腿复用同一集合,避免两份词表各自
// 漂移。
func IsReservedSMBAccountName(name string) bool {
	_, reserved := smbReservedAccountNames[strings.ToLower(name)]
	return reserved
}

// gateSMBReservedAccountName 是 passdb 动作的保留名纵深腿(naslo-u9m6c):
// 命中保留集 typed GATE_REFUSED,拒绝词不回显载荷。
func gateSMBReservedAccountName(name string) error {
	if IsReservedSMBAccountName(name) {
		return gateRefuse(ReasonSMBAccountNameReserved,
			"SMB account name falls inside the reserved host system account set; passdb credentials are never minted for it")
	}
	return nil
}

type SMBAccountTools struct {
	UseraddTool   string
	GroupaddTool  string
	SmbpasswdTool string
	PdbeditTool   string
}

type SMBUnixGroupPayload struct {
	Name string `json:"name"`
	GID  int64  `json:"gid"`
}
type SMBUnixUserPayload struct {
	Name string `json:"name"`
	UID  int64  `json:"uid"`
	GID  int64  `json:"gid"`
}
type SMBPasswdPayload struct {
	ConfigPath string `json:"configPath"`
	Name       string `json:"name"`
	Password   []byte `json:"password,omitempty"`
}
type SMBPasswdListPayload struct {
	ConfigPath string `json:"configPath"`
}
type SMBPasswdStatusPayload struct {
	ConfigPath string `json:"configPath"`
	Name       string `json:"name"`
}
type SMBPasswdStatus struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// RegisterSMBAccountFamily adds closed typed actions. Passdb actions are
// registered only when their config root and smbpasswd binary are available.
func (r *Registry) RegisterSMBAccountFamily(configRoot string, tools SMBAccountTools) ([]string, error) {
	var registered []string
	resolve := func(path string) (string, error) {
		if path == "" {
			return "", nil
		}
		return resolveTool(path)
	}
	useradd, err := resolve(tools.UseraddTool)
	if err != nil {
		return nil, err
	}
	groupadd, err := resolve(tools.GroupaddTool)
	if err != nil {
		return nil, err
	}
	smbpasswd, err := resolve(tools.SmbpasswdTool)
	if err != nil {
		return nil, err
	}
	pdbedit, err := resolve(tools.PdbeditTool)
	if err != nil {
		return nil, err
	}
	if groupadd != "" {
		register(r, TypedSpec[SMBUnixGroupPayload]{Name: ActionSMBUnixGroupAdd, Tool: groupadd, Timeout: smbAccountTimeout,
			Validate: validateSMBUnixGroup,
			Gates:    []func(*SMBUnixGroupPayload) error{gateSMBGroupAbsent},
			Plan: func(p *SMBUnixGroupPayload) (effect, error) {
				return effect{subject: p.Name, spawn: &spawnEffect{Tool: groupadd, Args: []string{"--system", "--gid", strconv.FormatInt(p.GID, 10), p.Name}, Timeout: smbAccountTimeout}}, nil
			},
		})
		registered = append(registered, ActionSMBUnixGroupAdd)
	}
	if useradd != "" {
		register(r, TypedSpec[SMBUnixUserPayload]{Name: ActionSMBUnixUserAdd, Tool: useradd, Timeout: smbAccountTimeout,
			Validate: validateSMBUnixUser,
			Gates:    []func(*SMBUnixUserPayload) error{gateSMBUserAbsent},
			Plan: func(p *SMBUnixUserPayload) (effect, error) {
				return effect{subject: p.Name, spawn: &spawnEffect{Tool: useradd, Args: []string{"--system", "--uid", strconv.FormatInt(p.UID, 10), "--gid", strconv.FormatInt(p.GID, 10), "--no-create-home", "--shell", "/usr/sbin/nologin", p.Name}, Timeout: smbAccountTimeout}}, nil
			},
		})
		registered = append(registered, ActionSMBUnixUserAdd)
	}
	if smbpasswd != "" && pdbedit != "" && configRoot != "" {
		root, err := filepath.Abs(configRoot)
		if err != nil {
			return nil, err
		}
		if fi, statErr := os.Stat(root); statErr != nil {
			if os.IsNotExist(statErr) {
				return registered, nil
			}
			return nil, fmt.Errorf("SMB config root is unreadable: %w", statErr)
		} else if !fi.IsDir() {
			return nil, fmt.Errorf("SMB config root must be a directory")
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		register(r, TypedSpec[SMBPasswdListPayload]{Name: ActionSMBPasswdList, Tool: pdbedit, Timeout: smbAccountTimeout,
			Validate: func(p *SMBPasswdListPayload) error { return validateSMBPasswdConfig(root, p.ConfigPath) },
			Plan: func(p *SMBPasswdListPayload) (effect, error) {
				snap, err := pinSMBConfigForSpawn(root, p.ConfigPath)
				if err != nil {
					return effect{}, err
				}
				return effect{spawn: &spawnEffect{Tool: pdbedit, Args: []string{"-L", "--configfile=" + snap}, Timeout: smbAccountTimeout,
					Read: &readParse{Parse: parseSMBPassdbNames}, Cleanup: removeSMBConfigSnapshot(snap)}}, nil
			},
		})
		registered = append(registered, ActionSMBPasswdList)
		register(r, TypedSpec[SMBPasswdStatusPayload]{Name: ActionSMBPasswdStatus, Tool: pdbedit, Timeout: smbAccountTimeout,
			Validate: func(p *SMBPasswdStatusPayload) error {
				if !smbAccountName.MatchString(p.Name) {
					return gateRefuse(ReasonSMBAccountNameInvalid,
						"SMB account name %q is outside the pinned alphabet", p.Name)
				}
				return validateSMBPasswdConfig(root, p.ConfigPath)
			},
			Plan: func(p *SMBPasswdStatusPayload) (effect, error) {
				snap, err := pinSMBConfigForSpawn(root, p.ConfigPath)
				if err != nil {
					return effect{}, err
				}
				return effect{subject: p.Name, spawn: &spawnEffect{Tool: pdbedit,
					Args: []string{"-L", "-v", "-u", p.Name, "--configfile=" + snap}, Timeout: smbAccountTimeout,
					Read: &readParse{Parse: parseSMBPassdbStatus}, Cleanup: removeSMBConfigSnapshot(snap)}}, nil
			},
		})
		registered = append(registered, ActionSMBPasswdStatus)
		register(r, TypedSpec[SMBPasswdPayload]{Name: ActionSMBPasswdAdd, Tool: smbpasswd, Timeout: smbAccountTimeout,
			Validate: func(p *SMBPasswdPayload) error {
				if err := validateSMBPasswdPayload(root, p, true); err != nil {
					clearSMBPassword(p)
					return err
				}
				return nil
			},
			Plan: func(p *SMBPasswdPayload) (effect, error) { return smbPasswdEffect(smbpasswd, root, p, "add") },
		})
		register(r, TypedSpec[SMBPasswdPayload]{Name: ActionSMBPasswdReset, Tool: smbpasswd, Timeout: smbAccountTimeout,
			Validate: func(p *SMBPasswdPayload) error {
				if err := validateSMBPasswdPayload(root, p, true); err != nil {
					clearSMBPassword(p)
					return err
				}
				return nil
			},
			Plan: func(p *SMBPasswdPayload) (effect, error) { return smbPasswdEffect(smbpasswd, root, p, "reset") },
		})
		for _, spec := range []struct{ name, flag string }{{ActionSMBPasswdDisable, "-d"}, {ActionSMBPasswdEnable, "-e"}, {ActionSMBPasswdWithdraw, "-x"}} {
			spec := spec
			register(r, TypedSpec[SMBPasswdPayload]{Name: spec.name, Tool: smbpasswd, Timeout: smbAccountTimeout,
				Validate: func(p *SMBPasswdPayload) error { return validateSMBPasswdPayload(root, p, false) },
				Plan: func(p *SMBPasswdPayload) (effect, error) {
					snap, err := pinSMBConfigForSpawn(root, p.ConfigPath)
					if err != nil {
						return effect{}, err
					}
					return effect{subject: p.Name, spawn: &spawnEffect{Tool: smbpasswd, Args: []string{"-c", snap, spec.flag, p.Name}, Timeout: smbAccountTimeout, Cleanup: removeSMBConfigSnapshot(snap)}}, nil
				},
			})
			registered = append(registered, spec.name)
		}
		registered = append(registered, ActionSMBPasswdAdd, ActionSMBPasswdReset)
	}
	return registered, nil
}

func parseSMBPassdbNames(output string) (any, error) {
	if strings.HasPrefix(output, StdoutTruncatedMark) {
		return nil, fmt.Errorf("pdbedit account list was truncated")
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		name, _, ok := strings.Cut(line, ":")
		if !ok || !smbAccountName.MatchString(name) {
			return nil, fmt.Errorf("pdbedit returned a malformed account record")
		}
		names = append(names, name)
	}
	return names, nil
}

func parseSMBPassdbStatus(output string) (any, error) {
	if strings.HasPrefix(output, StdoutTruncatedMark) {
		return nil, fmt.Errorf("pdbedit account status was truncated")
	}
	var name, flags string
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "Unix username":
			name = value
		case "Account Flags":
			left, right, ok := strings.Cut(value, "[")
			_ = left
			if ok {
				flags, _, ok = strings.Cut(right, "]")
				if !ok {
					return nil, fmt.Errorf("pdbedit account flags were malformed")
				}
			}
		}
	}
	if !smbAccountName.MatchString(name) || flags == "" {
		return nil, fmt.Errorf("pdbedit returned an incomplete account status")
	}
	return SMBPasswdStatus{Name: name, Enabled: !strings.Contains(flags, "D")}, nil
}

func validateSMBUnixGroup(p *SMBUnixGroupPayload) error {
	if !smbAccountName.MatchString(p.Name) {
		return gateRefuse(ReasonSMBAccountNameInvalid,
			"SMB Unix group name %q is outside the pinned alphabet", p.Name)
	}
	if p.GID <= 0 || p.GID > 1<<31-1 {
		return gateRefuse(ReasonSMBAccountIDRange,
			"SMB Unix GID %d must be a positive 32-bit integer", p.GID)
	}
	return nil
}

func validateSMBUnixUser(p *SMBUnixUserPayload) error {
	if !smbAccountName.MatchString(p.Name) {
		return gateRefuse(ReasonSMBAccountNameInvalid,
			"SMB Unix account name %q is outside the pinned alphabet", p.Name)
	}
	if p.UID <= 0 || p.UID > 1<<31-1 || p.GID <= 0 || p.GID > 1<<31-1 {
		return gateRefuse(ReasonSMBAccountIDRange,
			"SMB Unix UID %d / GID %d must be positive 32-bit integers", p.UID, p.GID)
	}
	return nil
}

// nsswitchConfPath 是 NSS 源探测的读取点(生产 /etc/nsswitch.conf;
// 测试注入固定 fixture,钉测不随宿主漂移)。
var nsswitchConfPath = "/etc/nsswitch.conf"

// NSSScope 是 /etc/nsswitch.conf 中 passwd/group 两库的 NSS 源观察
// (naslo-ecg1)。Services 保留行内源序(小写原词);行缺席 = 空切片,
// glibc 对 passwd/group 的无配置默认就是 files——与本二进制纯 Go
// os/user 的读面(/etc/passwd,/etc/group)一致,不是降级。
type NSSScope struct {
	PasswdServices []string
	GroupServices  []string
}

// FilesOnly 报告两库是否都只经 files 解析(空切片按 glibc 默认 files
// 计)。files 之外的任何源(sss/ldap/winbind/mymachines/systemd/compat…)
// 都使本二进制的缺席证明失效——不做源词白名单:白名单会随 NSS 模块
// 生态漂移,「看得见」的举证责任在宿主配置,不在本进程猜。
func (s NSSScope) FilesOnly() bool {
	return servicesFilesOnly(s.PasswdServices) && servicesFilesOnly(s.GroupServices)
}

// BeyondFilesServices 列出两库里 files 之外的源(去重,保序;拒绝
// details 用)。
func (s NSSScope) BeyondFilesServices() []string {
	var out []string
	seen := map[string]bool{}
	for _, svc := range append(append([]string(nil), s.PasswdServices...), s.GroupServices...) {
		if svc == "files" || seen[svc] {
			continue
		}
		seen[svc] = true
		out = append(out, svc)
	}
	return out
}

func servicesFilesOnly(services []string) bool {
	for _, s := range services {
		if s != "files" {
			return false
		}
	}
	return true
}

// ReadNSSScope 读并解析 nsswitch.conf 的 passwd/group 行。文件缺席按
// glibc 默认(两库 files)如实报告且零错误;读得到但读失败(权限/IO)是
// 证据通道失败,err 非 nil——NSS 无法证明时拒绝,不猜「当作 files」。
// 解析取每库行的全部服务词;`[STATUS=action]` 动作词修饰其前的源,不是
// 源本身,跳过后继续收集。
func ReadNSSScope(path string) (NSSScope, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return NSSScope{}, nil
		}
		return NSSScope{}, err
	}
	var scope NSSScope
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		db, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		var dst *[]string
		switch strings.ToLower(strings.TrimSpace(db)) {
		case "passwd":
			dst = &scope.PasswdServices
		case "group":
			dst = &scope.GroupServices
		default:
			continue
		}
		var services []string
		for _, field := range strings.Fields(rest) {
			if strings.HasPrefix(field, "[") {
				// 动作词段([STATUS=action] 修饰其前的源)不是源;其
				// 后仍可继续列源(glibc:`files [SUCCESS=merge] systemd`
				// 里 systemd 是源)。
				continue
			}
			services = append(services, strings.ToLower(field))
		}
		*dst = services
	}
	return scope, nil
}

// gateNSSFilesOnly 是 SMB Unix 账号创建前置门的 NSS 证明腿:宿主
// passwd/group 解析超出 files 即拒绝——本二进制(CGO_ENABLED=0)的
// os/user 与 useradd/groupadd(libc NSS)在这类宿主上看的是两个身份
// 世界,缺席证明与创建查重会互相说谎。配置读不到同样拒绝
// (STATE_UNREADABLE),不当作 files-only 继续。
func gateNSSFilesOnly() error {
	scope, err := ReadNSSScope(nsswitchConfPath)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"host NSS configuration %q cannot be observed: %v", nsswitchConfPath, err)
	}
	if !scope.FilesOnly() {
		return gateRefuse(ReasonNSSBeyondFiles,
			"host NSS resolves passwd/group through %s; this binary observes /etc/passwd and /etc/group only (CGO_ENABLED=0), so name/ID absence cannot be proven",
			strings.Join(scope.BeyondFilesServices(), ","))
	}
	return nil
}

func gateSMBGroupAbsent(p *SMBUnixGroupPayload) error {
	if err := gateNSSFilesOnly(); err != nil {
		return err
	}
	if _, err := user.LookupGroup(p.Name); err == nil {
		return gateRefuse(ReasonSMBUnixNamePresent,
			"SMB Unix group name %q is already present; observe its numeric identity before retry", p.Name)
	} else if _, ok := err.(user.UnknownGroupError); !ok {
		return gateRefuse(ReasonStateUnreadable,
			"SMB Unix group name %q cannot be observed: %v", p.Name, err)
	}
	if g, err := user.LookupGroupId(strconv.FormatInt(p.GID, 10)); err == nil {
		return gateRefuse(ReasonSMBUnixIDBound,
			"SMB Unix GID %d is already bound to group %s; refusing a name-only match", p.GID, g.Name)
	} else if _, ok := err.(user.UnknownGroupIdError); !ok {
		return gateRefuse(ReasonStateUnreadable,
			"SMB Unix GID %d cannot be observed: %v", p.GID, err)
	}
	return nil
}

func gateSMBUserAbsent(p *SMBUnixUserPayload) error {
	if err := gateNSSFilesOnly(); err != nil {
		return err
	}
	g, err := user.LookupGroupId(strconv.FormatInt(p.GID, 10))
	if err != nil {
		return gateRefuse(ReasonSMBPrimaryGroupMismatch,
			"SMB primary group for GID %d must be observed before creating its user", p.GID)
	}
	if g.Name != p.Name {
		return gateRefuse(ReasonSMBPrimaryGroupMismatch,
			"SMB primary GID %d resolves to group %q, not the account name %q", p.GID, g.Name, p.Name)
	}
	if _, err := user.Lookup(p.Name); err == nil {
		return gateRefuse(ReasonSMBUnixNamePresent,
			"SMB Unix account name %q is already present; observe its numeric identity before retry", p.Name)
	} else if _, ok := err.(user.UnknownUserError); !ok {
		return gateRefuse(ReasonStateUnreadable,
			"SMB Unix account name %q cannot be observed: %v", p.Name, err)
	}
	if u, err := user.LookupId(strconv.FormatInt(p.UID, 10)); err == nil {
		return gateRefuse(ReasonSMBUnixIDBound,
			"SMB Unix UID %d is already bound to account %s; refusing a name-only match", p.UID, u.Username)
	} else if _, ok := err.(user.UnknownUserIdError); !ok {
		return gateRefuse(ReasonStateUnreadable,
			"SMB Unix UID %d cannot be observed: %v", p.UID, err)
	}
	return nil
}

func validateSMBPasswdPayload(root string, p *SMBPasswdPayload, hasPassword bool) error {
	if !smbAccountName.MatchString(p.Name) {
		return gateRefuse(ReasonSMBAccountNameInvalid,
			"SMB account name %q is outside the pinned alphabet", p.Name)
	}
	// 保留名纵深腿(naslo-u9m6c):保留宿主系统账户(root/nobody 等)永不
	// 获得 passdb 凭据——主防线在 Manager 出射面的台账核验,本腿按同一词
	// 表独立拒绝(纵深防御:任何一层被绕过,下一层仍拒)。
	if err := gateSMBReservedAccountName(p.Name); err != nil {
		return err
	}
	if err := validateSMBPasswdConfig(root, p.ConfigPath); err != nil {
		return err
	}
	if hasPassword {
		if len(p.Password) == 0 || len(p.Password) > smbPasswordLimit {
			return gateRefuse(ReasonSMBPasswordInvalid,
				"SMB password must be 1..1024 bytes")
		}
		for _, b := range p.Password {
			if b == '\n' || b == '\r' || b == 0 {
				return gateRefuse(ReasonSMBPasswordInvalid,
					"SMB password contains a line framing byte")
			}
		}
	} else if len(p.Password) != 0 {
		return gateRefuse(ReasonSMBPasswordInvalid,
			"this SMB action does not accept a password")
	}
	return nil
}

func validateSMBPasswdConfig(root, configPath string) error {
	real, err := resolveSMBConfigFile(root, configPath)
	if err != nil {
		return err
	}
	// 内容不变量门(naslo-sh7b 词表,naslo-4yt0 收口竞窗):配置根由 nasd
	// 持有(smb.conf 是 nasd 直写字节),smbpasswd/pdbedit 却以 root 消费它
	// ——内容里的重定向参数(passdb backend 带路径/私有目录外指/include
	// 等)就是把 root 读写面改写出受控根的通道。路径在根内只是必要条件,
	// 内容钉死受控值才是边界。本腿是 Validate 期 fail-fast 早拒;子进程
	// 实际消费的字节由 Plan 期 pinSMBConfigForSpawn 单次读取、按同一词表
	// 重校验后钉进 helper 私有快照——「校验的字节 == 消费的字节」按构造
	// 成立,nasd 在校验与子进程 open 之间换字节不再可达子进程(naslo-sh7b
	// 残差关闭)。
	content, err := os.ReadFile(real)
	if err != nil {
		return gateRefuse(ReasonSMBPassdbConfigContentInvalid,
			"SMB config %s is not readable for the content invariants: %v", configPath, err)
	}
	return validateSMBAccountConfigContent(root, content)
}

// resolveSMBConfigFile 钉配置路径的 pre-spawn 词形四腿:绝对且 clean、
// 可观察(EvalSymlinks)、严格落在受限配置根内、现存常规文件。返回解析
// 后的真实路径;拒绝词形与 reason token 由各腿自持。
func resolveSMBConfigFile(root, configPath string) (string, error) {
	if !filepath.IsAbs(configPath) || filepath.Clean(configPath) != configPath {
		return "", gateRefuse(ReasonSMBConfigPathInvalid,
			"SMB config path must be absolute and clean")
	}
	real, err := filepath.EvalSymlinks(configPath)
	if err != nil {
		return "", gateRefuse(ReasonSMBConfigPathUnobservable,
			"SMB config path is not observable: %v", err)
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", gateRefuse(ReasonSMBConfigPathOutsideRoot,
			"SMB config path is outside the configured root")
	}
	fi, err := os.Stat(real)
	if err != nil || !fi.Mode().IsRegular() {
		return "", gateRefuse(ReasonSMBConfigPathNotRegular,
			"SMB config path must be an existing regular file")
	}
	return real, nil
}

// pinSMBConfigForSpawn 把「子进程将要消费的配置字节」钉成「内容门校验过
// 的字节」(naslo-4yt0,收口 naslo-sh7b 残差):单次 ReadFile → 就这批字节
// 跑 validateSMBAccountConfigContent → 原字节写入 helper 私有快照。
// 快照由 smbSnapshotCreateTemp 建立(O_CREAT|O_EXCL、0600、随机不可猜
// 名、属主 = helper euid 即 root),落点钉死 smbSnapshotDir("/tmp"
// 字面量,不经 os.TempDir()、不读 TMPDIR——naslo-kn8a):runit(chpst
// 不清环境)/OpenRC 部署下 TMPDIR 可指向 naslo(nasd)属主可写目录,
// 空目录参数会让快照随环境漂移进可换字节的写面。/tmp 是 root 属主的
// sticky 目录,不在 nasd 属主的配置根写面内——非 root 不能读(0600 +
// 属主 root)、不能换、不能 unlink root 的快照(filewrite_linux.go 对
// sticky root 属主祖先的同一分析,naslo-gd7h)。spawn argv 以既有 -c/
// --configfile 词形指向快照,特权子进程 open 的不再是 nasd 可换字节的
// 路径:校验与消费是同一份字节,「pre-spawn 校验读」与「子进程 open」
// 之间的换字节竞窗按构造消除(不是缩小)。快照经 spawnEffect.Cleanup 在
// spawn 收尾后无条件清走。
func pinSMBConfigForSpawn(root, configPath string) (string, error) {
	real, err := resolveSMBConfigFile(root, configPath)
	if err != nil {
		return "", err
	}
	content, err := os.ReadFile(real)
	if err != nil {
		return "", gateRefuse(ReasonSMBPassdbConfigContentInvalid,
			"SMB config %s is not readable for the content invariants: %v", configPath, err)
	}
	if err := validateSMBAccountConfigContent(root, content); err != nil {
		return "", err
	}
	f, err := smbSnapshotCreateTemp(smbSnapshotDir, "naslo-smb-passdb-*.conf")
	if err != nil {
		return "", gateRefuse(ReasonSMBPassdbConfigSnapshotFailed,
			"the pinned spawn snapshot for SMB config %s could not be created: %v", configPath, err)
	}
	name := f.Name()
	if _, wErr := f.Write(content); wErr != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", gateRefuse(ReasonSMBPassdbConfigSnapshotFailed,
			"the pinned spawn snapshot for SMB config %s could not be written: %v", configPath, wErr)
	}
	if cErr := f.Close(); cErr != nil {
		_ = os.Remove(name)
		return "", gateRefuse(ReasonSMBPassdbConfigSnapshotFailed,
			"the pinned spawn snapshot for SMB config %s could not be closed: %v", configPath, cErr)
	}
	return name, nil
}

// removeSMBConfigSnapshot 渲染快照的用后清理闭包(spawnEffect.Cleanup)。
// 清理失败不上抛:0600 属主私有的非机密配置副本,残留不是安全面。
func removeSMBConfigSnapshot(path string) func() {
	return func() { _ = os.Remove(path) }
}

// validateSMBAccountConfigContent 钉配置内容的重定向参数(逐行、键名
// 大小写不敏感——Samba 参数名不区分大小写)。**消费方**:pdbedit/
// smbpasswd(本族 smb.passwd.* 动作的 root 子进程,经 --configfile/-c 快
// 照消费)——读面窄,黑名单只收窄这类消费的 root 效应面,故继续黑名单:
//   - passdb backend:缺席(= Samba 缺省 tdbsam)或裸 `tdbsam`;任何带
//     路径/其他后端(tdbsam:/x、smbpasswd、ldapsam…)typed 拒绝;
//   - private/lock/state/cache/pid/ncalrpc 目录:必须严格落在受限配置
//     根内(渲染器的 StateDir 隔离钉形状),EvalSymlinks 后判定;
//   - include / config file / smb passwd file / log file:渲染器永不发
//     射,任何值一律拒绝(外拉配置与 root 读/写重定向面)。
//
// 其余参数(share 段、协议基线)不进词表:smbpasswd/pdbedit 不消费它
// 们。解不出「注释/空行/段头/参数行」四形的行也是词表外(malformed =
// 拒绝,不猜)。
//
// 注意:这道黑名单**只**归 passdb 族。smb.config.write 的字节由 root
// smbd 消费(命令执行参数面远宽于 pdbedit 读面,黑名单枚举不了——
// naslo-lx95 取证 preexec 族全放行),实例族用的是另一道白名单门
// (ValidateSMBInstanceConfigContent,键集=渲染器发射键表);两门各自
// 独立演进,不得互相复用。
func validateSMBAccountConfigContent(root string, content []byte) error {
	refuse := func(format string, args ...any) error {
		return gateRefuse(ReasonSMBPassdbConfigContentInvalid, format, args...)
	}
	if len(content) == 0 || len(content) > maxSMBConfigBytes {
		return refuse("SMB config content of %d bytes is empty or over the %d byte budget",
			len(content), maxSMBConfigBytes)
	}
	for _, line := range strings.Split(string(content), "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		trimmed = strings.TrimRight(trimmed, " \t\r")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			if !strings.HasSuffix(trimmed, "]") {
				return refuse("SMB config section line %q is malformed", truncateSMBConfigLine(line))
			}
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			return refuse("SMB config line %q is neither comment, section nor parameter",
				truncateSMBConfigLine(line))
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		switch key {
		case "passdb backend":
			if !strings.EqualFold(value, "tdbsam") {
				return refuse("SMB config passdb backend %q is outside the pinned bare tdbsam value",
					truncateSMBConfigLine(value))
			}
		case "smb passwd file", "include", "config file", "log file":
			return refuse("SMB config parameter %q is never emitted by the renderer and redirects root reads/writes", key)
		case "panic action":
			// naslo-lxy3e:Samba 崩溃时按 [global] panic action 以 root 经
			// /bin/sh 执行命令(pdbedit/smbpasswd 共享 lp_load+fault_setup);
			// 主防线(smb.config.write 白名单不含该键+配置根 root 属主)已
			// 排除该字节进入配置,本黑名单是纵深防御层——渲染器永不发射,
			// 收词零合法成本。
			return refuse("SMB config parameter %q is never emitted by the renderer and would run a root shell command on Samba crash", key)
		case "private dir", "lock directory", "state directory", "cache directory", "pid directory", "ncalrpc dir":
			if !smbStateDirInsideRoot(root, value) {
				return refuse("SMB config %q = %q redirects a root-owned state directory outside the controlled root",
					key, truncateSMBConfigLine(value))
			}
		}
	}
	return nil
}

// smbStateDirInsideRoot:值必须是绝对、clean、且(EvalSymlinks 后)严格
// 落在受限配置根内的现存目录。
func smbStateDirInsideRoot(root, value string) bool {
	if !filepath.IsAbs(value) || filepath.Clean(value) != value {
		return false
	}
	real, err := filepath.EvalSymlinks(value)
	if err != nil {
		return false // 目录缺席/不可观察:fail-closed,不猜
	}
	rel, err := filepath.Rel(root, real)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// truncateSMBConfigLine 把拒绝样收进有界单行。
func truncateSMBConfigLine(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}

func smbPasswdEffect(tool, root string, p *SMBPasswdPayload, verb string) (effect, error) {
	snap, err := pinSMBConfigForSpawn(root, p.ConfigPath)
	if err != nil {
		clearSMBPassword(p) // 一次性密码字节:任何出路上都先清零
		return effect{}, err
	}
	flag := ""
	if verb == "add" {
		flag = "-a"
	}
	stdin := make([]byte, 0, 2*len(p.Password)+2)
	stdin = append(stdin, p.Password...)
	stdin = append(stdin, '\n')
	stdin = append(stdin, p.Password...)
	stdin = append(stdin, '\n')
	clearSMBPassword(p)
	return effect{subject: p.Name, spawn: &spawnEffect{Tool: tool, Args: append([]string{"-c", snap}, append(nonEmpty(flag), "-s", p.Name)...), Timeout: smbAccountTimeout, Stdin: stdin, Cleanup: removeSMBConfigSnapshot(snap)}}, nil
}

func clearSMBPassword(p *SMBPasswdPayload) {
	for i := range p.Password {
		p.Password[i] = 0
	}
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

// ObserveSMBUnixBinding checks that name, UID and primary GID all resolve to
// the same host identity. The helper repeats this at the privileged boundary.
func ObserveSMBUnixBinding(name string, uid, gid int64) (bool, error) {
	u, err := user.Lookup(name)
	if err != nil {
		if _, ok := err.(user.UnknownUserError); ok {
			return false, nil
		}
		return false, err
	}
	gotUID, e1 := strconv.ParseInt(u.Uid, 10, 32)
	gotGID, e2 := strconv.ParseInt(u.Gid, 10, 32)
	if e1 != nil || e2 != nil {
		return false, fmt.Errorf("host NSS returned invalid numeric identity")
	}
	if gotUID != uid || gotGID != gid {
		return false, fmt.Errorf("host account name exists with a different UID/GID")
	}
	byID, err := user.LookupId(strconv.FormatInt(uid, 10))
	if err != nil || byID.Username != name {
		return false, fmt.Errorf("host UID resolves to another account or is unreadable")
	}
	return true, nil
}
