package smb

// SMB 会话枚举与撤权终止面(naslo-hm4.5;docs/architecture.md §6.1:
// "协议权限变更还需分别更新实际后端规则,并在支持时结束相关会话;不能证明
// 旧连接失效时报告范围与状态")。
//
// 能力分解为两条独立的腿——交付与证明互不冒充(HOST-006 同款纪律):
//
//	交付腿  smb.session.close-share —— smbcontrol smbd close-share <share>
//	        --configfile=<path>(与 reload/shutdown 同总线姿势:目的地 "smbd"
//	        只达该配置消息总线上的实例,Samba 4.25 man page MESSAGE-TYPES:
//	        "close the client connections to the named share … doesn't affect
//	        client connections to any other shares … useful if you made
//	        changes to the access controls on the share")。SMB 面的会话终止
//	        能力就是 share 级:强断该 share 上的全部树连接(tdis),客户端
//	        重连时按新规则重新求值(valid users/write list 在树连接时刻
//	        求值)——这就是"在支持时结束相关会话"的 SMB 形状。
//	证明腿  smb.status —— smbstatus --json --configfile=<path> 的枚举。
//	        交付 ACK 从来不是生效证据(实测:Samba 4.25 对不存在的 share
//	        close-share 也 rc=0 沉默 ACK);完成证明只能是有界重观察:撤权
//	        前后各枚举一次,按 service(share 名)比对。
//
// 证据上限(写后必观察的边界,实测钉死):
//   - smbstatus 在 Samba 4.25 是 root-only(stderr 固定短语
//     "smbstatus only works as root!",stdout 仍发 JSON 前导,exit 1;
//     -f/--fast 不豁免)。非 root 宿主上枚举腿不可用:close-share 仍可
//     交付,但回执如实落 unknown(带范围),绝不谎报 drained。
//   - close-share 的语义是"断该 share 的树连接",不是"销毁 SMB 会话
//     (认证上下文)"——客户端在别的 share 上的连接按 Samba 设计不受影响;
//     同一客户端重连同一 share 会得到新连接(重新过准入)。回执 Detail
//     携带这一范围声明,不把 tdis 夸大成会话销毁。
//
// 解析纪律(D-47,docs/lessons/config-mutation.md §7;Samba 4.25 man page
// --json 格式):sessions/tcons 是 **id-keyed 对象不是数组**;server_id.pid
// 是 JSON 字符串("69650"),uid 是数字;connected_at 带非 RFC3339 的
// "+0800" 形态时区——本面原样保留字符串,不做时间解释;session_id join
// 不上的 tcon 照样上报(username 空 = 不可归因,诚实留空不猜)。

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// 本文件的命令类(smb.status / smb.session.close-share)、预算与消息词
// 声明在 commands.go(全部命令类的注册表同居一地;argv builder 与
// policy 也在本文件,与类注册互钉)。

// statusRootRefusal 是 Samba 4.25 非 root 运行 smbstatus 的固定 stderr
// 短语(实测钉死;-f/--fast 不豁免)。识别它可以让如实回执说明"为什么
// 证明不了"(能力缺席,不是实例异常),但识别失败不影响三态判定。
const statusRootRefusal = "smbstatus only works as root!"

// SmbstatusJSONArgs builds the pinned enumeration argv: exactly
// [--json --configfile=<path>]. -s 短选项与长选项同义(实测均过参数解析),
// 本类钉长形——与 smbcontrol 家族一致;smbpasswd 的 -c 是逐工具钉死的
// 反例(D-42),不是本类的先例。
func SmbstatusJSONArgs(configPath string) []string {
	return []string{"--json", "--configfile=" + configPath}
}

// statusArgsPolicy is the smb.status argv whitelist.
func statusArgsPolicy(args []string) error {
	if len(args) != 2 || args[0] != "--json" {
		return fmt.Errorf("argv must be [--json --configfile=CONFIG], got %q", args)
	}
	const flag = "--configfile="
	if !strings.HasPrefix(args[1], flag) {
		return fmt.Errorf("argv must carry %s<path>, got %q", flag, args[1])
	}
	return configPathArg(strings.TrimPrefix(args[1], flag))
}

// SmbcontrolCloseShareArgs builds the pinned close-share argv: exactly
// [smbd close-share <share> --configfile=<path>]。目的地与消息词与
// reload/shutdown 同一总线姿势;share 名走 validateShareName(渲染器同
// 一准入:结构字符/前导'-'/保留名拒绝——它同时是 argv 注入面)。
func SmbcontrolCloseShareArgs(configPath, share string) []string {
	return []string{smbcontrolDest, msgCloseShare, share, "--configfile=" + configPath}
}

// closeShareArgsPolicy is the smb.session.close-share argv whitelist.
func closeShareArgsPolicy(args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("argv must be [%s %s SHARE --configfile=CONFIG], got %q", smbcontrolDest, msgCloseShare, args)
	}
	if args[0] != smbcontrolDest {
		return fmt.Errorf("destination must be %q (the config's own message bus), got %q", smbcontrolDest, args[0])
	}
	if args[1] != msgCloseShare {
		return fmt.Errorf("message must be %q, got %q", msgCloseShare, args[1])
	}
	if err := validateShareName(args[2]); err != nil {
		return err
	}
	const flag = "--configfile="
	if !strings.HasPrefix(args[3], flag) {
		return fmt.Errorf("argv must carry %s<path>, got %q", flag, args[3])
	}
	return configPathArg(strings.TrimPrefix(args[3], flag))
}

// --- 枚举面(证明腿) ------------------------------------------------------

// SessionRecord 是一条 share 级客户端连接(tcon × session join)的枚举行。
// Username 空 = tcon 的 session_id join 不上会话表(D-47:空 holder=
// 不可归因)——诚实留空,不猜归属。
type SessionRecord struct {
	// SessionID 是 tcon 携带的会话键(join 键,原样字符串)。
	SessionID string `json:"sessionId"`
	// Username 是会话表 join 出的账号名(join 失败为空)。
	Username string `json:"username"`
	// Share 是 tcon 的 service(share 公开名)。
	Share string `json:"share"`
	// PID 是承载该连接的 smbd 进程 id(pinned schema:JSON 字符串)。
	PID string `json:"pid"`
	// Client 是 tcon 的 machine(客户端标识)。
	Client string `json:"client"`
	// ConnectedAt 是连接时刻的**原样**字符串(Samba 4.25 输出 "+0800"
	// 形态非 RFC3339,D-47——本面不做时间解释,解释是呈现层的事)。
	ConnectedAt string `json:"connectedAt"`
}

// SessionEnumeration 是一次枚举的三值结局:Known=false ⇔ 没有产出可担保
// 的会话表(通道失败/非零退出/解析失败);Known=true 时 Sessions 是确定
// 性序(share、username、pid 升序)的完整 tcon×session 行集。
type SessionEnumeration struct {
	Known    bool            `json:"known"`
	Sessions []SessionRecord `json:"sessions,omitempty"`
	// Detail 携带不可知时的成因(首行 stderr,如 root 拒绝短语);
	// Known=true 时为空。
	Detail string `json:"detail,omitempty"`
}

// onShare 返回枚举行中属于 share 的连接(大小写不敏感:SMB share 名与
// smb.conf 片段名同为大小写不敏感,observer.go Share 同姿势)。
func (e SessionEnumeration) onShare(share string) []SessionRecord {
	var out []SessionRecord
	for _, r := range e.Sessions {
		if strings.EqualFold(r.Share, share) {
			out = append(out, r)
		}
	}
	return out
}

// statusTable 是 smbstatus --json 的解析形状(pinned schema 的最小面:
// 只解 join 所需字段,其余原样忽略)。sessions/tcons 是 id-keyed 对象
// (D-47);任一 section 缺席 = 空表(实例空闲是合法事实,不是错误)。
type statusTable struct {
	Sessions map[string]statusSession `json:"sessions"`
	Tcons    map[string]statusTcon    `json:"tcons"`
}

type statusServerID struct {
	PID string `json:"pid"`
}

type statusSession struct {
	SessionID string         `json:"session_id"`
	ServerID  statusServerID `json:"server_id"`
	Username  string         `json:"username"`
	Hostname  string         `json:"hostname"`
}

type statusTcon struct {
	Service     string         `json:"service"`
	ServerID    statusServerID `json:"server_id"`
	TconID      string         `json:"tcon_id"`
	SessionID   string         `json:"session_id"`
	Machine     string         `json:"machine"`
	ConnectedAt string         `json:"connected_at"`
}

// parseStatusJSON 解析 smbstatus --json 的输出为会话行。坏 JSON 或解不出
// service 的 tcon 都返回错误(证据表解不出完整行集 = 表不可担保,
// fail-closed;调用方折算 Known=false,绝不拿半个表当证据)。
func parseStatusJSON(out []byte) ([]SessionRecord, error) {
	var t statusTable
	if err := json.Unmarshal(out, &t); err != nil {
		return nil, fmt.Errorf("smbstatus output is not the pinned JSON shape: %w", err)
	}
	rows := make([]SessionRecord, 0, len(t.Tcons))
	for k, tc := range t.Tcons {
		if tc.Service == "" {
			return nil, fmt.Errorf("smbstatus tcon %q carries no service: the row cannot name its share", k)
		}
		row := SessionRecord{
			SessionID:   tc.SessionID,
			Share:       tc.Service,
			PID:         tc.ServerID.PID,
			Client:      tc.Machine,
			ConnectedAt: tc.ConnectedAt,
		}
		// session 键:tcon 自带 session_id 缺席时退回对象键(D-47 实测:
		// id 键与 session_id 字段同值;两者都空就按不可 join 处理,
		// username 诚实留空)。
		if row.SessionID == "" {
			row.SessionID = k
		}
		if s, ok := t.Sessions[tc.SessionID]; ok {
			row.Username = s.Username
		}
		rows = append(rows, row)
	}
	// 确定性序(证据面不做抖动输出)。
	sort.Slice(rows, func(i, j int) bool { return lessRecord(rows[i], rows[j]) })
	return rows, nil
}

// lessRecord 按 (share, username, pid, sessionID) 升序钉死行序。
func lessRecord(a, b SessionRecord) bool {
	if a.Share != b.Share {
		return a.Share < b.Share
	}
	if a.Username != b.Username {
		return a.Username < b.Username
	}
	if a.PID != b.PID {
		return a.PID < b.PID
	}
	return a.SessionID < b.SessionID
}

// EnumerateSessions 经 smb.status 命令类枚举实例的会话连接表(证明腿)。
// 返回的 error 只在输入形状非法或证据通道不可用(工具缺席)时非 nil——
// 那是 typed 拒绝;跑成但拿不到表(非零退出/解析失败/EXEC_* 结局)折算
// Known=false 的枚举值,成因进 Detail,不是 error(观察事实不冒充异常)。
func (c *Control) EnumerateSessions(ctx context.Context, spec Spec) (SessionEnumeration, error) {
	if err := spec.Validate(); err != nil {
		return SessionEnumeration{}, err
	}
	if !c.classRegistered(ClassStatus) {
		return SessionEnumeration{}, classAbsent(ClassStatus)
	}
	res, rerr := c.run(ctx, ClassStatus, SmbstatusJSONArgs(spec.ConfigPath), nil)
	switch {
	case rerr != nil:
		return SessionEnumeration{Detail: fmt.Sprintf("enumeration channel failed: %v", rerr)}, nil
	case res.ExitCode != 0:
		detail := fmt.Sprintf("smbstatus exited %d: %s", res.ExitCode, firstLine(res.Stderr))
		if strings.Contains(string(res.Stderr), statusRootRefusal) {
			detail = fmt.Sprintf("smbstatus refused (%s); session enumeration needs a privileged caller on this host", statusRootRefusal)
		}
		return SessionEnumeration{Detail: detail}, nil
	}
	rows, perr := parseStatusJSON(res.Stdout)
	if perr != nil {
		return SessionEnumeration{Detail: perr.Error()}, nil
	}
	return SessionEnumeration{Known: true, Sessions: rows}, nil
}

// --- 终止面(交付腿 + 重观察裁决) ----------------------------------------

// DrainState 是撤权终止回执的三态(§6.1"不能证明旧连接失效时报告范围
// 与状态";三值合同与 ControlState 同构,主题是 share 级连接):
//
//	DrainDrained        share 上已无可观察连接(枚举级证明);
//	DrainStillConnected 交付后枚举仍见连接(确证未生效);
//	DrainUnknown        结局不可观察(枚举腿缺席)——Known 恒 false。
type DrainState string

const (
	DrainDrained        DrainState = "drained"
	DrainStillConnected DrainState = "still-connected"
	DrainUnknown        DrainState = "unknown"
)

// DrainReceipt 是一次撤权终止的三值回执。Before/After 是撤权前后两次
// 枚举的**全部**行(nil = 该次枚举不可用,成因进 Detail)——范围面由
// 消费者自行核对(诚实呈报,不预折叠);Share 字段钉本次动词的作用范围。
type DrainReceipt struct {
	State DrainState `json:"state"`
	// Share 是本次终止的作用范围(该 share 上的树连接;Samba close-share
	// 按设计不影响其他 share 的连接——Detail 携带范围声明)。
	Share  string          `json:"share"`
	Before []SessionRecord `json:"before,omitempty"`
	After  []SessionRecord `json:"after,omitempty"`
	// DeliveryKnown: close-share 投递产出了可观察结局(ACK 或确证失败)。
	// ACK 只是 drained 判定的必要非充分条件(沉默投递,实测未知 share
	// 也 rc=0)——完成判定只认 After 枚举。
	DeliveryKnown bool   `json:"deliveryKnown"`
	Err           error  `json:"-"`
	Detail        string `json:"detail,omitempty"`
}

// Known: State=unknown ⇔ Known=false(与 ControlReceipt 的三值合同同构)。
func (r DrainReceipt) Known() bool { return r.State != DrainUnknown }

// DrainShare 请求断开 share 上的全部客户端连接,并以有界重观察裁决成败
// (§6.1"在支持时结束相关会话;不能证明旧连接失效时报告范围与状态"):
//
//	前枚举(尽力而为)→ close-share 交付(ACK 不是证据)→ 后枚举(尽力
//	而为)→ 三态裁决:
//
//	后枚举可用:
//	  share 零连接 → drained(交付失败且零连接同样落 drained——目标态
//	    成立与本次动词无关,Stop 的 port-refused 臂同款,Detail 说明);
//	  仍有连接   → still-connected(Err;注意重连竞态:close 与枚举之间
//	    客户端可重连,Detail 提示重观察,永不盲重发——SH-19)。
//	后枚举不可用 → unknown(Known=false):交付了什么、范围多大如实
//	  在案,失效与否不谎报。
//
// 输入形状错误以 (zero, typedErr) 返回;close-share 类缺席是动Effect前
// 的 typed 拒绝(EXEC_CLASS_UNREGISTERED,零副作用)。枚举类缺席不拒绝
// 动词——交付与证明是两条腿,证明腿缺席时动词照跑、回执如实 unknown
// (能力缺席降级,不 fail-open 成 drained)。
func (c *Control) DrainShare(ctx context.Context, spec Spec, share string) (DrainReceipt, error) {
	if err := spec.Validate(); err != nil {
		return DrainReceipt{}, err
	}
	if err := validateShareName(share); err != nil {
		return DrainReceipt{}, err
	}
	if !c.classRegistered(ClassCloseShare) {
		return DrainReceipt{}, classAbsent(ClassCloseShare)
	}
	r := DrainReceipt{Share: share}

	// 前枚举(尽力而为;缺席记因,不拒绝动词)。
	if c.classRegistered(ClassStatus) {
		before, berr := c.EnumerateSessions(ctx, spec)
		switch {
		case berr != nil:
			r.Detail = fmt.Sprintf("pre-drain enumeration refused: %v", berr)
		case !before.Known:
			r.Detail = "pre-drain enumeration unavailable: " + before.Detail
		default:
			r.Before = before.Sessions
		}
	} else {
		r.Detail = "pre-drain enumeration unavailable: smbstatus command class is not registered on this host"
	}

	// 交付腿。
	res, lerr := c.run(ctx, ClassCloseShare, SmbcontrolCloseShareArgs(spec.ConfigPath, share), nil)
	switch {
	case lerr == nil && res.ExitCode == 0:
		// 沉默投递(未知 share 也 ACK):必要非充分。
		r.DeliveryKnown = true
	case unobservableLeg(lerr):
		r.Detail = joinDetail(r.Detail,
			fmt.Sprintf("close-share delivery outcome unobservable (%s); adjudicating by re-observation", causeCode(lerr)))
	default:
		// 确证失败:消息确定未送达(非零退出/pre-spawn 拒绝)。
		r.DeliveryKnown = true
		r.Err = legDefiniteFailure(ClassCloseShare, res, lerr)
		r.Detail = joinDetail(r.Detail, "close-share delivery failed; no disconnect message was delivered")
	}

	// 后枚举 + 三态裁决(完成证明只认这里)。
	if !c.classRegistered(ClassStatus) {
		r.State = DrainUnknown
		r.Detail = joinDetail(r.Detail,
			"the drain cannot be proven: smbstatus command class is not registered on this host; scope: tree connections on share "+strconv.Quote(share))
		return r, nil
	}
	after, aerr := c.EnumerateSessions(ctx, spec)
	if aerr != nil {
		r.State = DrainUnknown
		r.Detail = joinDetail(r.Detail,
			fmt.Sprintf("post-drain enumeration refused: %v; the drain cannot be proven; scope: tree connections on share %s", aerr, strconv.Quote(share)))
		return r, nil
	}
	if !after.Known {
		r.State = DrainUnknown
		r.Detail = joinDetail(r.Detail,
			"the drain cannot be proven: "+after.Detail+"; scope: tree connections on share "+strconv.Quote(share))
		return r, nil
	}
	r.After = after.Sessions
	remaining := after.onShare(share)
	switch {
	case len(remaining) == 0 && r.Err != nil:
		// 交付确证失败 + 零连接:目标态成立,非本次动词之功(Stop 同款)。
		r.State = DrainDrained
		r.Detail = joinDetail(r.Detail,
			"the enumeration shows no remaining connections on the share — the goal state holds (not this verb's doing)")
		return r, nil
	case len(remaining) == 0:
		r.State = DrainDrained
		r.Detail = joinDetail(r.Detail,
			"the enumeration shows no remaining connections on the share; close-share terminates the tree connections of the named share only — client connections to other shares are untouched by design, and a reconnecting client re-evaluates the current rules")
		return r, nil
	default:
		r.State = DrainStillConnected
		r.Err = errs.E(errs.CodeInternal,
			fmt.Sprintf("smb drain: %d connection(s) remain on the share after the close-share delivery; a client may have reconnected between the delivery and the enumeration — re-observe, never blind re-drain", len(remaining)),
			"share", share)
		r.Detail = joinDetail(r.Detail, "connections remain on the share after the delivery")
		return r, nil
	}
}
