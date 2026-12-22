package helper

// SMB 实例面受控动作族(naslo-b26o/x3ko 部署拓扑裁决落地):smbd 生命周期
// 与六目录迁出 Manager(nas-manager)写面后,本族是 Manager 对 root 属主
// SMB 实例树的唯一受控通道。裁决逐条落点:
//   - 六目录+日志目录(0700)与配置根由 smb.state.init 建树/观察(安装
//     脚本预建,本动作幂等兜底+漂移拒绝);
//   - root smbd 消费的配置字节经 smb.config.write 落盘(内容白名单门
//     naslo-lx95:渲染器发射键集 + fd 锚定原子写 0640 root:naslo),旧字节
//     备份经 smb.config.backup(0600)——业务 uid 对配置文件零直写,
//     「Manager 改写 root smbd 的配置」攻击面按构造关闭;
//   - reload/close-share 是 smbcontrol 消息总线的效果发出型 spawn
//     (Deliver:观察到的退出码即结果;死于信号/击杀 = UNCERTAIN,对齐
//     executil 非 cancel-safe 语义);smbstatus 是只读证明腿(Samba 4.25
//     root-only,providers/smb/doc.go 在案取证——Manager 身份跑不了,
//     经本通道交付)。
//   - 生命周期启停不进本族:归宿主服务管理域(ftpsftp/gerbera 同族先例,
//     svc.unit.* 既有裁决面),本族不开任何通用 root 命令接口。
//
// argv 形状与 providers/smb 的 executil 命令类逐字同形(同一 argv 构建
// 词形在本包与 smb 包各持一份——包方向 smb→helper 不允许反向 import,词
// 形同一性由 helper_test 的外部测试包对照 smb 构建器钉死,漂移在单测层红)。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SMB 实例面动作名(wire-stable)。
const (
	ActionSMBStateInit    = "smb.state.init"
	ActionSMBConfigWrite  = "smb.config.write"
	ActionSMBConfigBackup = "smb.config.backup"
	ActionSMBReload       = "smb.reload"
	ActionSMBStatus       = "smb.status"
	ActionSMBShareClose   = "smb.close-share"
	ActionSMBTestparm     = "smb.testparm"
)

// DefaultSMBRoot 是 root 属主 SMB 实例树的部署缺省(产品词形,非部署配
// 置;cmd/nas-helper 的 flag 缺省、nas-manager 装配常量、install.sh 建树、
// naslo-smb 单元、uninstall.sh 清理面共此一字面——deploy_smb_topology_
// test.go 静态钉)。树不在任何业务 uid 的数据目录内:Manager
// (/var/lib/naslo-manager)与 Core(/var/lib/naslo-content)对它零属主。
const DefaultSMBRoot = "/var/lib/naslo-smb"

// smbManagedConfigName 是受管片段在配置根内的钉死文件名(调用方零路径
// 面:两个写动作的落盘路径在注册期从 configRoot 推导,不收 caller 路径)。
const smbManagedConfigName = "smb.conf"

// smbStateSubdirName 是六目录的宿主目录名(渲染器 StateDir 钉的父级,
// managercore 装配词形同源)。
const smbStateSubdirName = "state"

// smbLogSubdirName 是 smbd -l 的日志基目录(目录缺席时 smbd 连日志都打
// 不开,nasd 实测 4.25)。
const smbLogSubdirName = "log"

// smbInstanceSubdirs 是实例隔离块的六个受控状态目录(adapters-a.md:79;
// 与 managercore 的装配词表逐字同源,parity 由外部测试钉)。
var smbInstanceSubdirs = []string{"lock", "state", "cache", "pid", "private", "ncalrpc"}

// SMBReloadTimeout / smbStatusTimeout 是效果发出型与只读动作的子进程预
// 算(providers/smb/commands.go reloadTimeout/statusTimeout 同值同源)。
const (
	SMBReloadTimeout = 15 * time.Second
	smbStatusTimeout = 30 * time.Second
)

// ReasonSMBInstanceConfigContentInvalid:实例族配置内容门的拒绝 token
// (naslo-lx95)。smb.config.write 落盘的字节由 root smbd 消费,门是**白名
// 单**:键集 = 渲染器(internal/providers/smb 的 managedGlobal/
// managedShare)实际发射的封闭键表,词表外任何键——含 root preexec/
// preexec/postexec/panic action 等 Samba 命令执行参数与 include/config
// file 等重定向参数——一律 typed 拒绝。黑名单枚举不了 Samba 的特权参数
// 面(naslo-lx95 取证:preexec 族全放行);白名单把边界钉在「渲染器能发
// 什么,root smbd 就只允许消费什么」上。
const ReasonSMBInstanceConfigContentInvalid = "SMB_INSTANCE_CONFIG_CONTENT_INVALID"

// ReasonSMBConfigBackupMismatch 是 smb.config.backup 内容身份门的拒绝
// token(naslo-semx1 ①):payload 与受控配置根内当前落盘的 smb.conf 不逐
// 字节相等(含空载与超长上限)——备份语义是「留存被替换前的现状」,任
// 何其他字节都是把本动作当 root 属主树(0600 root 属主文件)的数据投放
// 面,typed 拒绝零效应。
const ReasonSMBConfigBackupMismatch = "SMB_CONFIG_BACKUP_IDENTITY_MISMATCH"

// ReasonSMBConfigBackupUnprovable 是 smb.config.backup 现状读出腿的拒绝
// token(naslo-semx1 ①):当前配置读不出(缺席/权限/IO)——备份一个读不
// 到的现状无从核对,fail-closed 拒绝(看不见的现状不是可以留存的现状)。
const ReasonSMBConfigBackupUnprovable = "SMB_CONFIG_BACKUP_UNREADABLE"

// SMBInstanceGlobalKeys / SMBInstanceShareKeys 是实例族内容白名单的键表
// ([global] 段与 share 段各一份,均已排序)。来源:internal/providers/smb
// /renderer.go 的 managedGlobal.render / managedShare.render 发射集——包
// 方向 smb→helper(providers/smb import helper),helper 不得反向 import,
// 键表在 helper 侧手工钉一份;两侧键集合的逐字同一性由
// actions_smb_instance_parity_test.go 对照钉死(渲染器加键而本表没跟、或
// 本表多出渲染器永不发射的键,都在单测层红)。导出即钉面:parity 钉测
// 消费同一份表(ValidateRollbackScript 同一模式)。
var (
	SMBInstanceGlobalKeys = []string{
		"bind interfaces only",
		"cache directory",
		"disable spoolss",
		"guest ok",
		"interfaces",
		"load printers",
		"lock directory",
		"map to guest",
		"ncalrpc dir",
		"null passwords",
		"pid directory",
		"printcap name",
		"printing",
		"private dir",
		"server max protocol",
		"server min protocol",
		"server role",
		"smb encrypt",
		"smb ports",
		"state directory",
		"usershare allow guests",
		"usershare max shares",
	}
	SMBInstanceShareKeys = []string{
		"acl map full control",
		"acl_xattr:ignore system acls",
		"available",
		"browsable",
		"guest ok",
		"invalid users",
		"nt acl support",
		"path",
		"read only",
		"valid users",
		"veto files",
		"write list",
	}
)

// smbInstanceGlobalKeySet / smbInstanceShareKeySet 是两张键表的查询面
// (由导出表派生,单一字面来源)。
var (
	smbInstanceGlobalKeySet = smbInstanceKeySet(SMBInstanceGlobalKeys)
	smbInstanceShareKeySet  = smbInstanceKeySet(SMBInstanceShareKeys)
)

// smbInstanceStateDirKeys 是六目录键(渲染器 StateDir 隔离钉的发射面):
// 白名单键的值仍必须解析进受限配置根——键合法不等于允许把 root 的状态
// 写面改写出受控根(naslo-sh7b 词表在白名单下的保留腿)。
var smbInstanceStateDirKeys = map[string]bool{
	"private dir":     true,
	"lock directory":  true,
	"state directory": true,
	"cache directory": true,
	"pid directory":   true,
	"ncalrpc dir":     true,
}

func smbInstanceKeySet(keys []string) map[string]bool {
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[k] = true
	}
	return set
}

// ValidateSMBInstanceConfigContent 是 smb.config.write 的内容白名单门
// (naslo-lx95)。导出:外部测试包的 parity 钉测消费同一词表——渲染器产
// 物必须过本门(双向漂移都有单测红,ValidateRollbackScript 同一模式)。
//
// 消费方与理由:落盘字节由 root smbd 消费,调用方是被威胁模型假定为可
// 攻破的非特权 Manager——门按段钉死封闭键集:[global] 只允许
// managedGlobal 发射的键,share 段只允许 managedShare 发射的键(键名大
// 小写不敏感,Samba 参数名如此);段头之前的参数行、空段名、解不出
// 「注释/空行/段头/参数行」四形的行同属词表外(渲染器产物不以这些形状
// 出现,malformed = 拒绝,不猜)。六目录键的值必须(EvalSymlinks 后)严
// 格落在受限配置根内。passdb 族(smb.passwd.*)的内容门是另一道门
// (validateSMBAccountConfigContent,黑名单):那边的消费者是 pdbedit/
// smbpasswd,读面窄;两门各自独立演进,不得复用。
func ValidateSMBInstanceConfigContent(root string, content []byte) error {
	refuse := func(format string, args ...any) error {
		return gateRefuse(ReasonSMBInstanceConfigContentInvalid, format, args...)
	}
	if len(content) == 0 || len(content) > maxSMBConfigBytes {
		return refuse("SMB config content of %d bytes is empty or over the %d byte budget",
			len(content), maxSMBConfigBytes)
	}
	seenSection, inGlobal := false, false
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
			name := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			if name == "" {
				return refuse("SMB config section line %q carries an empty section name", truncateSMBConfigLine(line))
			}
			seenSection, inGlobal = true, strings.EqualFold(name, "global")
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			return refuse("SMB config line %q is neither comment, section nor parameter",
				truncateSMBConfigLine(line))
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if !seenSection {
			return refuse("SMB config parameter %q appears before any section header; renderer output opens with [global]",
				truncateSMBConfigLine(key))
		}
		value = strings.TrimSpace(value)
		allowed := smbInstanceShareKeySet
		if inGlobal {
			allowed = smbInstanceGlobalKeySet
		}
		if !allowed[key] {
			return refuse("SMB config parameter %q is outside the renderer emission vocabulary; the consumer is root smbd and only renderer-emitted keys pass",
				truncateSMBConfigLine(key))
		}
		// share 段 path 值形状门(naslo-uakee ①机械层):逐谓词镜像
		// providers/smb renderer 的 validateSharePath(跨包不互 import 是
		// 既有纪律,parity 钉测双向防漂移)——path=/ 逐字过键表门会把宿主
		// 全文件系统交给 root smbd。渲染器产物天然满足全部谓词,零合法
		// 成本;残余(任意「干净」绝对路径仍可过形状门)需可共享根裁决,
		// 见 naslo-uakee ②。
		if key == "path" && !smbSharePathShapeOK(value) {
			return refuse("SMB share path %q is not a renderer-shaped host path (absolute, clean, escape-free, never the filesystem root)",
				truncateSMBConfigLine(value))
		}
		if smbInstanceStateDirKeys[key] && !smbStateDirInsideRoot(root, value) {
			return refuse("SMB config %q = %q redirects a root-owned state directory outside the controlled root",
				key, truncateSMBConfigLine(value))
		}
	}
	return nil
}

// gateSMBConfigBackupIdentity 是 smb.config.backup 的内容身份门
// (naslo-semx1 ①):payload 必须逐字节等于受控配置根内当前落盘的
// smb.conf(helper 当场自读核对),长度上限与写门同表(maxSMBConfigBytes)。
// 备份语义是「留存被替换前的现状」——任何其他字节(超长/空载/与落盘现
// 状不符)都是把本动作当 root 属主树(0600 root 属主文件)的数据投放面,
// typed 拒绝零效应;现状读不出 fail-closed 拒绝(看不见的现状不是可以留
// 存的现状)。本门不复制写面的键表白名单:备份字节不是将被消费的字节,
// 恢复走 smb.config.write 重新过门——旧代渲染词形的落盘字节照常可备份
// (升级流不被词表演进卡死)。
func gateSMBConfigBackupIdentity(configPath string, content []byte) error {
	if len(content) == 0 || len(content) > maxSMBConfigBytes {
		return gateRefuse(ReasonSMBConfigBackupMismatch,
			"backup payload of %d bytes is empty or over the %d byte budget; the backup carries the replaced bytes and nothing else",
			len(content), maxSMBConfigBytes)
	}
	current, err := os.ReadFile(configPath)
	if err != nil {
		return gateRefuse(ReasonSMBConfigBackupUnprovable,
			"the current managed config %q could not be read for the backup identity check: %v (backing up a state that cannot be read is an unverifiable drop; fail closed)",
			configPath, err)
	}
	if string(current) != string(content) {
		return gateRefuse(ReasonSMBConfigBackupMismatch,
			"backup payload carries %d bytes but the on-disk config is %d bytes: the backup must be byte-identical to the config being replaced (the caller may only re-assert the state it just observed, not drop arbitrary bytes)",
			len(content), len(current))
	}
	return nil
}

// smbShareNameMaxBytes 是 share 名的字节预算(Samba share-name 上限)。
const smbShareNameMaxBytes = 80

// smbRootGroup 是配置根目录的组词形:组 naslo 是业务面(Manager)的组可
// 达通道(组读 0640 配置/组遍历 0750 根),与 nas-helper 单元 Group=naslo
// 的既有裁决同源。缺席 = 建树腿 typed 拒绝(部署词形残缺,不猜)。
const smbRootGroup = "naslo"

// SMBInstanceTools 是本族解析到绝对路径的工具集(空 = 对应动作不注册,
// 诚实缺席)。
type SMBInstanceTools struct {
	SmbcontrolTool string
	SmbstatusTool  string
	TestparmTool   string
	// Authority 是签名路径授权围栏的验签面(naslo-hdexl):smb.config.write
	// 的每条 share path= 必须被 Core 当前签发的 smb.share token 覆盖。
	// nil = 部署未配置信任锚,写动作 fail-closed 拒绝(围栏缺席不是放行
	// 理由);backup 的内容身份门与 reload/close-share 的消息总线动作不受
	// 本面约束(它们不引入新的可共享路径)。
	Authority *SharingAuthority
}

// SMBStateInitPayload 是 smb.state.init 的 typed payload:空对象(树的
// 形状全部由部署词形钉死,调用方零路径零模式面)。
type SMBStateInitPayload struct{}

// SMBDirFact 是一个受控目录的读回事实(写后必观察的证据行)。
type SMBDirFact struct {
	Path string `json:"path"`
	Mode uint32 `json:"mode"`
	UID  uint32 `json:"uid"`
	GID  uint32 `json:"gid"`
}

// SMBStateInitResult 是建树/观察回执:全部受控目录的读回事实。
type SMBStateInitResult struct {
	Dirs []SMBDirFact `json:"dirs"`
}

// SMBConfigPayload 是配置写/备份的 typed payload:内容沿 JSON base64
// 传输,落盘路径注册期钉死(调用方零路径面)。AuthorityTokens 是 Core 签发
// 的路径授权 token 集,只对 smb.config.write 有意义(backup 的内容身份门
// 只认落盘现状,不消费授权材料)。
type SMBConfigPayload struct {
	Content         []byte   `json:"content"`
	AuthorityTokens []string `json:"authorityTokens,omitempty"`
}

// SMBConfigWriteResult 是配置写回执(读回复核通过后)。
type SMBConfigWriteResult struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

// SMBShareClosePayload 是 smb.close-share 的 typed payload:share 名是
// 唯一输入(配置身份注册期钉死)。
type SMBShareClosePayload struct {
	Share string `json:"share"`
}

// SMBStatusResult 是只读会话枚举的回执:smbstatus --json 的 stdout 原样
// 交付(截断按 StdoutTruncatedMark 前缀如实携带,消费方按读失败处理)。
type SMBStatusResult struct {
	Output string `json:"output"`
}

// RegisterSMBInstanceFamily 登记本族。configRoot 必须可解析为现存目录
// (root 属主树由部署预建;缺席 = 整族不注册,诚实缺席与 passdb 族同姿
// 势)。
func (r *Registry) RegisterSMBInstanceFamily(configRoot string, tools SMBInstanceTools) ([]string, error) {
	var registered []string
	resolve := func(path string) (string, error) {
		if path == "" {
			return "", nil
		}
		return resolveTool(path)
	}
	smbcontrol, err := resolve(tools.SmbcontrolTool)
	if err != nil {
		return nil, err
	}
	smbstatus, err := resolve(tools.SmbstatusTool)
	if err != nil {
		return nil, err
	}
	testparm, err := resolve(tools.TestparmTool)
	if err != nil {
		return nil, err
	}
	if configRoot == "" {
		return nil, nil
	}
	root, err := filepath.Abs(configRoot)
	if err != nil {
		return nil, err
	}
	if fi, statErr := os.Stat(root); statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("SMB instance root is unreadable: %w", statErr)
	} else if !fi.IsDir() {
		return nil, fmt.Errorf("SMB instance root must be a directory")
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	// 写根交叠守卫(naslo-pd0yf):写根覆盖本配置根时,通用写面可绕过
	// 内容白名单门直接落任意 smb.conf 字节(含 root preexec)——启动配置
	// 错误,typed 拒绝;另一方向(file.write 先登记)在 RegisterFileWrite
	// Family 内核,与注册顺序无关。
	if err := refuseRootOverlap(r.writeRoots, []string{root}, "write", "smb"); err != nil {
		return nil, err
	}
	r.smbRoots = append(r.smbRoots, root)
	configPath := filepath.Join(root, smbManagedConfigName)
	backupPath := configPath + ".bak"

	// smb.state.init:建树/观察(direct,零 spawn)。幂等:在 = 核对属主/
	// 位形,漂移 typed 拒绝;缺 = 创建。属主期望 = helper 自身 euid(生产
	// root;非 root 测试环境同词形自洽)。
	register(r, TypedSpec[SMBStateInitPayload]{Name: ActionSMBStateInit,
		Plan: func(p *SMBStateInitPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				return smbStateInit(root)
			}}, nil
		},
	})
	registered = append(registered, ActionSMBStateInit)

	// smb.config.write:root smbd 将消费的配置字节。内容白名单门
	// (naslo-lx95:键集=渲染器发射键表,词表外一律 typed 拒绝;六目录键
	// 的值仍严格钉在受限根内)+ fd 锚定原子写 0640 root:naslo(Manager
	// 以组 naslo 读回做基线/L3 观察,写面唯一归 helper)。内容门要求六目
	// 录已存在(EvalSymlinks 失败即拒)——state.init 先行是门的结构前提,
	// 不是调用方礼貌。
	register(r, TypedSpec[SMBConfigPayload]{Name: ActionSMBConfigWrite,
		Gates: []func(*SMBConfigPayload) error{
			func(p *SMBConfigPayload) error {
				return ValidateSMBInstanceConfigContent(root, p.Content)
			},
			// 签名路径授权围栏(naslo-hdexl 约束①-④):每条 share path= 必须
			// 被 Core 当前签发的 smb.share token 覆盖(验签+验窗+验范围+验
			// nonce+真实路径包含)。键表白名单只钉「root smbd 能消费什么键」,
			// 本门钉「哪些宿主目录可进协议面」——词表门在,残余(任意干净绝
			// 对路径过形状门)在权威层收口(naslo-uakee ②的运行时方案)。
			func(p *SMBConfigPayload) error {
				return tools.Authority.Verify(SharingScopeSMBShare,
					p.AuthorityTokens, smbShareEntryPaths(p.Content))
			},
		},
		Plan: func(p *SMBConfigPayload) (effect, error) {
			content := append([]byte(nil), p.Content...)
			return effect{subject: configPath, direct: func(context.Context) (any, error) {
				res, werr := writeFileAtomicSecure([]string{root}, configPath, content, 0o640)
				if werr != nil {
					return SMBConfigWriteResult{}, werr
				}
				return SMBConfigWriteResult{Path: res.Path, Bytes: res.Bytes}, nil
			}}, nil
		},
	})
	registered = append(registered, ActionSMBConfigWrite)

	// smb.config.backup:变更前旧字节的留存(0600)。备份内容身份门
	// (naslo-semx1 ①):payload 必须逐字节等于受控配置根内当前落盘的
	// smb.conf(helper 当场自读核对),长度上限与写门同表
	// (maxSMBConfigBytes)——备份语义是「留存被替换前的现状」,任何其他
	// 字节(超长/空载/与落盘现状不符)typed 拒绝零效应,被攻破的调用方
	// 不能把本动作当 root 属主树的数据投放面;现状读不出 fail-closed 拒
	// 绝。门不复制写面的键表白名单(备份字节不是将被消费的字节——恢复
	// 走 smb.config.write 重新过门;两门各自独立演进,旧代渲染词形的落
	// 盘字节照常可备份)。
	register(r, TypedSpec[SMBConfigPayload]{Name: ActionSMBConfigBackup,
		Gates: []func(*SMBConfigPayload) error{
			func(p *SMBConfigPayload) error { return gateSMBConfigBackupIdentity(configPath, p.Content) },
		},
		Plan: func(p *SMBConfigPayload) (effect, error) {
			content := append([]byte(nil), p.Content...)
			return effect{subject: backupPath, direct: func(context.Context) (any, error) {
				res, werr := writeFileAtomicSecure([]string{root}, backupPath, content, 0o600)
				if werr != nil {
					return SMBConfigWriteResult{}, werr
				}
				return SMBConfigWriteResult{Path: res.Path, Bytes: res.Bytes}, nil
			}}, nil
		},
	})
	registered = append(registered, ActionSMBConfigBackup)

	if smbcontrol != "" {
		// smb.reload:该配置消息总线的 reload-config(效果发出型)。argv
		// 词形与 smb.SmbcontrolReloadArgs 逐字同形(外部测试对照钉死)。
		register(r, TypedSpec[SMBStateInitPayload]{Name: ActionSMBReload,
			Plan: func(p *SMBStateInitPayload) (effect, error) {
				return effect{subject: configPath, spawn: &spawnEffect{
					Tool:    smbcontrol,
					Args:    SMBReloadArgs(configPath),
					Timeout: SMBReloadTimeout, Deliver: &deliverOutcome{UncertainOnSignal: true},
				}}, nil
			},
		})
		registered = append(registered, ActionSMBReload)
		// smb.close-share:断开一个 share 上的全部树连接(效果发出型;
		// Samba 4.25 对不存在 share 也 rc=0——沉默投递,ACK 不是证据,
		// 证明腿归调用方的 smb.status)。
		register(r, TypedSpec[SMBShareClosePayload]{Name: ActionSMBShareClose,
			Validate: func(p *SMBShareClosePayload) error { return validateSMBShareName(p.Share) },
			Plan: func(p *SMBShareClosePayload) (effect, error) {
				return effect{subject: p.Share, spawn: &spawnEffect{
					Tool:    smbcontrol,
					Args:    SMBCloseShareArgs(configPath, p.Share),
					Timeout: SMBReloadTimeout, Deliver: &deliverOutcome{UncertainOnSignal: true},
				}}, nil
			},
		})
		registered = append(registered, ActionSMBShareClose)
	}
	if testparm != "" {
		// smb.testparm:L2 配置可解析腿的 root 交付(VM 实钉:非 root
		// testparm 对 0700 root:root 六目录报 does not exist 退出 1)。
		// 只读类 Deliver(UncertainOnSignal=false):观察到的退出码即结
		// 果(0=可解析/非 0=确证拒绝),信号死亡 = 读失败。
		register(r, TypedSpec[SMBStateInitPayload]{Name: ActionSMBTestparm,
			Plan: func(p *SMBStateInitPayload) (effect, error) {
				return effect{subject: configPath, spawn: &spawnEffect{
					Tool: testparm, Args: SMBTestparmArgs(configPath),
					Timeout: smbStatusTimeout, Deliver: &deliverOutcome{UncertainOnSignal: false},
				}}, nil
			},
		})
		registered = append(registered, ActionSMBTestparm)
	}
	if smbstatus != "" {
		// smb.status:只读会话枚举证明腿(smbstatus --json;root-only
		// 已实测,Manager 身份跑不了)。stdout 原样交付,解析归调用方。
		register(r, TypedSpec[SMBStateInitPayload]{Name: ActionSMBStatus,
			Plan: func(p *SMBStateInitPayload) (effect, error) {
				return effect{subject: configPath, spawn: &spawnEffect{
					Tool:    smbstatus,
					Args:    SMBStatusArgs(configPath),
					Timeout: smbStatusTimeout,
					Read: &readParse{Parse: func(stdout string) (any, error) {
						return SMBStatusResult{Output: stdout}, nil
					}},
				}}, nil
			},
		})
		registered = append(registered, ActionSMBStatus)
	}
	return registered, nil
}

// SMBReloadArgs 钉 reload 的 argv(与 providers/smb 的 SmbcontrolReloadArgs
// 逐字同形;D-42:--configfile= 长选项是 smbcontrol 定位消息总线的唯一
// 词形)。跨包同一性由 actions_smb_instance_parity_test.go 对照钉死。
func SMBReloadArgs(configPath string) []string {
	return []string{"smbd", "reload-config", "--configfile=" + configPath}
}

// SMBCloseShareArgs 钉 close-share 的 argv(与 smb.SmbcontrolCloseShareArgs
// 逐字同形;share 名已过词形门,是 argv 的唯一自由位)。
func SMBCloseShareArgs(configPath, share string) []string {
	return []string{"smbd", "close-share", share, "--configfile=" + configPath}
}

// SMBTestparmArgs 钉 L2 配置可解析的 argv(与 smb.TestparmArgs 逐字同形)。
func SMBTestparmArgs(configPath string) []string {
	return []string{"-s", "-v", configPath}
}

// SMBStatusArgs 钉会话枚举的 argv(与 smb.SmbstatusJSONArgs 逐字同形)。
func SMBStatusArgs(configPath string) []string {
	return []string{"--json", "--configfile=" + configPath}
}

// validateSMBShareName 钉 close-share 的 share 名词形:非空、≤80 字节、
// 无 NUL/控制字节/路径分隔符、永不 flag 形。空白与非 ASCII 是合法 share
// 名字节,保持单 argv 元素。
func validateSMBShareName(name string) error {
	switch {
	case name == "":
		return gateRefuse(ReasonSMBAccountNameInvalid, "share name must not be empty")
	case len(name) > smbShareNameMaxBytes:
		return gateRefuse(ReasonSMBAccountNameInvalid, "share name exceeds %d bytes", smbShareNameMaxBytes)
	case strings.HasPrefix(name, "-"):
		return gateRefuse(ReasonSMBAccountNameInvalid, "share name %q is flag-shaped", name)
	case strings.ContainsAny(name, "/\\"):
		return gateRefuse(ReasonSMBAccountNameInvalid, "share name %q carries a path separator", name)
	case strings.ContainsRune(name, 0):
		return gateRefuse(ReasonSMBAccountNameInvalid, "share name must not contain NUL")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return gateRefuse(ReasonSMBAccountNameInvalid, "share name %q carries a control byte", name)
		}
	}
	return nil
}

// smbStateInit 建树/观察:配置根下六个状态目录 + 日志目录(0700,属主 =
// 本进程 euid,生产 root)。配置根自身缺席时受控创建(0750,组钉
// smbRootGroup——Manager 的组读通道);已存在则核对:真实目录、非符号链
// 接、属主 = euid、组/他者零写位。任何一步失败 typed 上抛;成功后全部
// 目录事实读回(写后必观察)。
func smbStateInit(root string) (SMBStateInitResult, error) {
	fi, err := os.Lstat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		gid, lookupErr := lookupGroupGID(smbRootGroup)
		if lookupErr != nil {
			return SMBStateInitResult{}, gateRefuse(ReasonStateUnreadable,
				"SMB instance root %s is absent and the pinned group %q cannot be resolved: %v",
				root, smbRootGroup, lookupErr)
		}
		if mkdirErr := os.MkdirAll(root, 0o750); mkdirErr != nil {
			return SMBStateInitResult{}, gateRefuse(ReasonStateUnreadable,
				"SMB instance root %s could not be created: %v", root, mkdirErr)
		}
		// 属主已是 euid;组可达位交给 chown(生产 root 可改组;非 root 环境
		// chown 失败即 typed 拒绝——组词形残缺的部署本就不该静默继续)。
		if chownErr := os.Chown(root, -1, int(gid)); chownErr != nil {
			return SMBStateInitResult{}, gateRefuse(ReasonStateUnreadable,
				"SMB instance root %s group could not be set to %s: %v", root, smbRootGroup, chownErr)
		}
	case err != nil:
		return SMBStateInitResult{}, gateRefuse(ReasonStateUnreadable,
			"SMB instance root %s cannot be inspected: %v", root, err)
	default:
		if err := refuseUnprotectedRootDir(root, fi); err != nil {
			return SMBStateInitResult{}, err
		}
	}
	targets := make([]string, 0, len(smbInstanceSubdirs)+2)
	targets = append(targets, filepath.Join(root, smbStateSubdirName))
	targets = append(targets, filepath.Join(root, smbLogSubdirName))
	for _, sub := range smbInstanceSubdirs {
		targets = append(targets, filepath.Join(root, smbStateSubdirName, sub))
	}
	for _, dir := range targets {
		if err := ensureSMBStateDir(dir); err != nil {
			return SMBStateInitResult{}, err
		}
	}
	var out SMBStateInitResult
	for _, dir := range append([]string{root}, targets...) {
		fi, err := os.Stat(dir)
		if err != nil {
			return SMBStateInitResult{}, gateRefuse(ReasonStateUnreadable,
				"SMB instance directory %s cannot be read back after ensure: %v", dir, err)
		}
		uid, gid, ownErr := fileOwnerIDs(fi)
		if ownErr != nil {
			return SMBStateInitResult{}, gateRefuse(ReasonStateUnreadable,
				"SMB instance directory %s ownership is not observable: %v", dir, ownErr)
		}
		out.Dirs = append(out.Dirs, SMBDirFact{Path: dir, Mode: uint32(fi.Mode().Perm()), UID: uid, GID: gid})
	}
	return out, nil
}

// ensureSMBStateDir 创建/核对一个受控目录:缺席以 0700 建立并核对读回;
// 在场核对真实目录、非符号链接、属主 = euid、组/他者零访问位(0700 词
// 形:业务 uid 对六目录连遍历都没有——x3ko 关闭面的部署事实)。
func ensureSMBStateDir(dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		if mkdirErr := os.MkdirAll(dir, 0o700); mkdirErr != nil {
			return gateRefuse(ReasonStateUnreadable,
				"SMB instance directory %s could not be created: %v", dir, mkdirErr)
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"SMB instance directory %s cannot be inspected: %v", dir, err)
	}
	return refuseUnprotectedStateDir(dir, fi)
}

// refuseUnprotectedRootDir 钉配置根的失格词形:符号链接(指外重定向)、
// 非目录、属主非本进程 euid(生产 root;他人属主可事后换入条目——x3ko
// 的攻击形状)、组/他者写位。组读/遍历位(0750)是 Manager 组读通道的
// 部署词形,不拒绝。
func refuseUnprotectedRootDir(dir string, fi fs.FileInfo) error {
	if err := refuseForeignDirShape(dir, fi); err != nil {
		return err
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return gateRefuse(ReasonRootUnprotected,
			"SMB instance root %s is group/world writable (%04o); the controlled shape is 0750",
			dir, fi.Mode().Perm())
	}
	return nil
}

// refuseUnprotectedStateDir 钉六目录/日志目录的失格词形:同上,且组/他
// 者读/写/遍历位一律拒绝(0700 隔离是部署词形,宽一位即漂移)。
func refuseUnprotectedStateDir(dir string, fi fs.FileInfo) error {
	if err := refuseForeignDirShape(dir, fi); err != nil {
		return err
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return gateRefuse(ReasonRootUnprotected,
			"SMB instance directory %s carries group/world access bits (%04o); the controlled shape is 0700",
			dir, fi.Mode().Perm())
	}
	return nil
}

// refuseForeignDirShape 是两类目录共有的失格腿:符号链接、非目录、属主
// 非 helper 自身 euid。
func refuseForeignDirShape(dir string, fi fs.FileInfo) error {
	if fi.Mode()&fs.ModeSymlink != 0 {
		return gateRefuse(ReasonPathSymlink,
			"SMB instance directory %s is a symlink; refusing to follow it out of the controlled root", dir)
	}
	if !fi.IsDir() {
		return gateRefuse(ReasonPathNotRegularFile,
			"SMB instance directory %s exists and is not a directory", dir)
	}
	uid, _, err := fileOwnerIDs(fi)
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"SMB instance directory %s ownership is not observable: %v", dir, err)
	}
	if int(uid) != os.Geteuid() {
		return gateRefuse(ReasonRootUnprotected,
			"SMB instance directory %s is not owned by the helper identity (uid %d); a foreign-owned state tree cannot be trusted",
			dir, os.Geteuid())
	}
	return nil
}

// lookupGroupGID 是组名词形解析缝(os/user 的 /etc/group 读面;测试注入)。
var lookupGroupGID = defaultLookupGroupGID

func defaultLookupGroupGID(name string) (uint32, error) {
	g, err := user.LookupGroup(name)
	if err != nil {
		return 0, err
	}
	gid, err := strconv.ParseUint(g.Gid, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("group %q carries a non-numeric GID %q", name, g.Gid)
	}
	return uint32(gid), nil
}

// smbSharePathShapeOK 是 share 段 path 值的形状门(naslo-uakee ①机械层):
// 逐谓词镜像 providers/smb renderer 的 validateSharePath——非空、≤4096、
// 绝对、无行结构字符(换行/CR/NUL/tab)、无 '%'(Samba 宏展开)、无注释/段界
// 字符(';'/'#'/'['/']')、无首尾空格、Clean 后等于自身(无 ../ 与双斜杠)、
// 不含 '..'、绝不是文件系统根 '/'。跨包不互 import 是仓内既有纪律;
// 词形同一性由 parity 钉测(actions_smb_instance_parity_test)双向保证。
func smbSharePathShapeOK(p string) bool {
	switch {
	case p == "", len(p) > 4096, !strings.HasPrefix(p, "/"),
		strings.ContainsAny(p, "\r\n\x00\t"),
		strings.ContainsRune(p, '%'),
		strings.ContainsAny(p, ";#[]"),
		strings.HasPrefix(p, " ") || strings.HasSuffix(p, " "),
		strings.Contains(p, ".."),
		p == "/":
		return false
	}
	return filepath.Clean(p) == p
}
