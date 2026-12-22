package identity

// 外部身份发现与导入(naslo-hm4.4;architecture.md §4.1/§6.1、
// 02-requirements §7/§20)。CLI 创建的 OS 用户(getent/passwd 域)作为
// External Identity 发现:发现是只读观察,发现 ≠ 导入——本包没有任何
// 自动导入路径:观察与建议两个面只读,ImportExternalUser 是导入的唯一
// 入口(显式动词,唯一的调用方是 api 的 POST 导入端点),迁移 v42 也
// 不产生任何 LINUX_LOCAL 行。系统账号(uid<1000,Debian 政策:0-99 基础
// 系统账户、100-999 服务账户,首个人类账户 1000)只观察不建议:
// requirements §7「root、daemon、www-data 等系统账号默认不出现在普通
// 用户列表」、§6.1「系统账号和应用身份默认不混入普通人类用户列表」。
//
// 宿主观察通道:直接读 /etc/passwd(passwd(5) 权威事实,世界可读的普通
// 文件读,不需要 helper 特权步骤;smb/sync.go lookupOSUser 的 os/user
// 单点查询是同一权威数据的另一条读腿,先例)。NSS 后面的目录账户
// (LDAP/AD)不是本面范围——AD/LDAP 当前不要求完整实现(requirements
// §7)。解析失败是证据通道失效:typed 拒绝整份观察,绝不带着残缺名单
// 继续(诚实降级,拒绝 fail-open;skipping 坏行并把残表当完整呈现,正
// 是 lessons 第 5 条禁止的静默降级)。
//
// 凭据纪律(§6.1 契约):导入的外部身份没有 NAS 口令凭据——导入路径
// 从不触碰 identity_credentials 与密封材料;无凭据行即
// AuthenticatePassword 的 loginFailNoCredential 拒绝,加上登录解析只查
// LOCAL 来源,「不能密码登录」是结构事实。产品角色(ADMIN/USER)是
// 可选的显式授予(role 参数走 SetPrincipalRole 既有动词),默认无角色
// ——导入是登记,不是授权(§4.1「纳管是明确授予修改权」)。

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// Host account classes（HostUser.Class）:uid<1000 是系统账户(只观察,
// 不建议、不可导入),uid>=1000 是普通人类用户候选。词汇 UPPER_SNAKE。
const (
	HostUserClassNormal = "NORMAL"
	HostUserClassSystem = "SYSTEM"
)

// systemUIDCeiling / systemUIDFloor 是系统/人类账户的 uid 分界:
// uid<=999 或 uid>=60000 → SYSTEM。依据 Debian 政策(基础系统 0-99、
// 动态服务账户 100-999,首个可分配人类账户 1000)加上历史 overflow 段
// (nobody/nogroup 65534 及 60000+ 预留——不设下界,nobody 会被当成
// 人类用户候选建议导入)。root/daemon/www-data/nobody 全部落入 SYSTEM。
const (
	systemUIDCeiling = 999
	systemUIDFloor   = 60000
)

// HostUser is one observed OS account (one /etc/passwd row).
type HostUser struct {
	Name  string
	UID   int64
	GID   int64
	Home  string
	Shell string
	Class string // HostUserClassNormal | HostUserClassSystem
}

// HostUserSource is the host-account observation port (注入缝:生产实现
// 读 /etc/passwd,测试注入罐头)。观察是只读的;任何失败都从本口上抛,
// 绝不折成空名单。
type HostUserSource interface {
	ObserveHostUsers(ctx context.Context) ([]HostUser, error)
}

// PasswdFilePath 是生产观察源的权威文件(passwd(5))。
const PasswdFilePath = "/etc/passwd"

// PasswdFileSource is the production HostUserSource: it reads the local
// passwd database. Path 空即 PasswdFilePath。
type PasswdFileSource struct {
	Path string
}

// ObserveHostUsers reads and parses the passwd file. 读失败与解析失败都
// 是 typed INTERNAL(证据通道失效——环境事实,不是调用方错误;同
// scanPrincipal 对损坏行的裁决),错误消息点名来源,不携带文件内容。
func (s PasswdFileSource) ObserveHostUsers(ctx context.Context) ([]HostUser, error) {
	path := s.Path
	if path == "" {
		path = PasswdFilePath
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("identity: host user observation unavailable (%s unreadable)", path))
	}
	users, err := ParseHostUsers(data)
	if err != nil {
		return nil, err
	}
	return users, nil
}

// ImportSuggestion is one import-candidate presentation row: a NORMAL-class
// host user with its import status. Imported=true 的行不是建议,是「已在
// 产品身份体系中」的观察事实(principalUid 指向已导入主体);导入永远
// 由用户对照这份呈现显式触发。
type ImportSuggestion struct {
	User         HostUser
	Imported     bool
	PrincipalUID string // Imported 时非空
}

// ExternalUserImportSuggestions 观察宿主账户并与产品身份交叉:返回全部
// NORMAL 类宿主用户,已导入的标注 Imported(不再重复建议),未导入的
// 即导入建议。系统账户不出现在建议面(它们不可导入,出现在建议里就是
// 说谎);高级观察走 ObserveHostUsers 的完整分类呈现。读失败上抛——
// 建议面是纯读,任何一半失效都不产出半个答案。观察源缺席是装配破坏
// (InvalidateExternalUser 同型守卫,naslo-3o0i:未装配源曾被直接解引
// 用,panic 杀连接),typed INTERNAL 拒绝。
func ExternalUserImportSuggestions(ctx context.Context, db ControlDB, src HostUserSource) ([]ImportSuggestion, error) {
	if src == nil {
		return nil, errsInternal("identity: external identity source is not configured; no host observation source is wired")
	}
	users, err := src.ObserveHostUsers(ctx)
	if err != nil {
		return nil, err
	}
	principals, err := ListPrincipals(ctx, db)
	if err != nil {
		return nil, err
	}
	imported := make(map[string]string)
	for _, p := range principals {
		if p.Source == SourceLinuxLocal && p.Type == TypeUser {
			imported[p.Name] = p.UID
		}
	}
	out := make([]ImportSuggestion, 0, len(users))
	for _, u := range users {
		if u.Class != HostUserClassNormal {
			continue
		}
		s := ImportSuggestion{User: u}
		if uid, ok := imported[u.Name]; ok {
			s.Imported = true
			s.PrincipalUID = uid
		}
		out = append(out, s)
	}
	return out, nil
}

// ImportExternalUser is the EXPLICIT import verb — the only path that
// turns an observed OS user into a principal(发现 ≠ 导入:没有观察器、
// 调度器或首装流程会调用本函数)。导入锚定在当下观察上:先重新观察
// 宿主(写前观察——登记用的证据是此刻的,不是上次呈现缓存的),名字
// 精确匹配(OS 用户名区分大小写);缺席 = typed NOT_FOUND,系统账户 =
// typed UNSUPPORTED(建议面不给、导入面不收——系统账号不进人类身份
// 体系)。角色先于任何写入校验(不做半导入);主体创建走 CreatePrincipal
// 既有路径(LINUX_LOCAL/USER,服务端铸新稳定 uid——NAS 稳定身份从不
// 借用 OS uid),同源同名已存在是 typed ALREADY_EXISTS,不是幂等重导。
// 观察源缺席是装配破坏(InvalidateExternalUser 同型守卫),typed
// INTERNAL 拒绝,先于任何写入。
func ImportExternalUser(ctx context.Context, db ControlDB, src HostUserSource, name, role string) (Principal, error) {
	if src == nil {
		return Principal{}, errsInternal("identity: external identity source is not configured; no host observation source is wired")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Principal{}, errs.E(errs.CodeSchemaInvalid,
			"identity: import requires a host user name", "field", "name")
	}
	if role != "" && !roleVocabulary[role] {
		return Principal{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("role %q is not in the vocabulary (ADMIN/USER)", role), "field", "role")
	}
	users, err := src.ObserveHostUsers(ctx)
	if err != nil {
		return Principal{}, err
	}
	var observed *HostUser
	for i := range users {
		if users[i].Name == name {
			observed = &users[i]
			break
		}
	}
	if observed == nil {
		return Principal{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("identity: host user %q is not present in the current observation; import anchors on fresh discovery, not on a stale suggestion", name),
			"name", name)
	}
	if observed.Class != HostUserClassNormal {
		return Principal{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("identity: host user %q is a system account; system accounts are observation-only and never join the human identity surface", name),
			"name", name)
	}
	p, err := CreatePrincipal(ctx, db, PrincipalSpec{
		Source: SourceLinuxLocal,
		Type:   TypeUser,
		Name:   name,
	})
	if err != nil {
		return Principal{}, err
	}
	if role != "" {
		if _, err := SetPrincipalRole(ctx, db, p.UID, role); err != nil {
			return Principal{}, err
		}
	}
	return p, nil
}

// ParseHostUsers parses passwd(5) content: name:passwd:uid:gid:gecos:home:
// shell, seven colon-separated fields. 空行与 # 注释行跳过(glibc
// getpwent 同语义);任何其它不可解析行 = 文件形态破坏 = 整份观察拒绝
// (typed INTERNAL,行号进消息)——残缺名单绝不冒充完整发现。uid/gid
// 必须是十进制整数;分类按 systemUIDCeiling。shadow 字段(passwd 位)
// 是宿主事实,本面不消费、不呈现。
func ParseHostUsers(data []byte) ([]HostUser, error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var out []HostUser
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) != 7 {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("identity: host user observation malformed (%s line %d: %d fields, want 7)",
					PasswdFilePath, lineNo, len(fields)))
		}
		name := fields[0]
		if name == "" {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("identity: host user observation malformed (%s line %d: empty account name)",
					PasswdFilePath, lineNo))
		}
		uid, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || uid < 0 {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("identity: host user observation malformed (%s line %d: bad uid %q)",
					PasswdFilePath, lineNo, fields[2]))
		}
		gid, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil || gid < 0 {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("identity: host user observation malformed (%s line %d: bad gid %q)",
					PasswdFilePath, lineNo, fields[3]))
		}
		class := HostUserClassNormal
		if uid <= systemUIDCeiling || uid >= systemUIDFloor {
			class = HostUserClassSystem
		}
		out = append(out, HostUser{
			Name:  name,
			UID:   uid,
			GID:   gid,
			Home:  fields[5],
			Shell: fields[6],
			Class: class,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("identity: host user observation unreadable (%s: %v)", PasswdFilePath, err))
	}
	return out, nil
}
