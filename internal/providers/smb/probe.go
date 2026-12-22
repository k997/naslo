package smb

// SMB 运行时协议验证(naslo-tll1 最终裁决;architecture.md §5.2):配置、
// Apply/reload、服务状态分别保留证据;SMB2+ NEGOTIATE 是服务正常的必要
// 运行时证据。指定共享访问效果作为可选 L4 诊断单独报告。
//
// 必要的运行时协议证据与观察器三链互不冒充——ICMP、testparm、配置摘要
// 或 TCP listener 单独均不足以证明 SMB 协议服务。访问效果由可选 L4 诊断
// 单独报告:
//
//	L3 服务协议行为 — 真 SMB2 NEGOTIATE(negotiateRequest 构造真实协商报文,
//	    应答逐字节做 MS-SMB2 头与结构校验:协议签名、server-to-redirect
//	    方向位、命令字、NT 状态、应答结构 65、协商出的 dialect ≥ 0x0202)。
//	    无需凭据;TCP listener 单独不构成证据——一个回显/哑监听者的应答
//	    (缺方向位/结构 36≠65)判 NotServed,沉默判 Unknown。
//	L4 可选访问诊断 — 对本次 RenderInput 声明的具体共享面逐项实连
//	    (smbclient):启用 share 必须可树连接并完成临时文件读写往返,
//	    停用 share(available=no)必须拒绝树连接。在册性(-L 清单)只
//	    约束声明可见(browsable)的启用 share;隐藏 share(Visible=false
//	    → browseable = no)不进实例清单,树连接+读写往返成立即 Verified
//	    (naslo-gyv2)。
//	    凭据缺失或探测不可用只影响诊断结果,不影响必要的服务结论。
//
// 必要的服务证据 Served → serving;服务确证负 → provably-dead;必要
// 证据不足 → unknown。可选访问诊断的结局单独记录,不改变服务结论。
//
// 报文来源纪律(lessons 工程纪律 #9:后端行为实机钉死,不凭文档或想象):
// negotiateTemplate 的报文字节取自本票竖切真机实验——Samba 4.25.0
// smbclient 对隔离 smbd 的真实 NEGOTIATE 帧逐字捕获(含 3.1.1 协商上下文;
// 纯 2.x 无上下文形态的报文在 Samba 4.25 上被 RST,实机钉死),仅
// ClientGuid 每次随机(实机验证过随机化不改变应答)。应答侧的裁决字段
// 全部按 MS-SMB2 头/结构语义解析。竖切(probevertical_test.go)在真 smbd
// 上持续钉住;凭据的 stdin 交付通道(smbclient 非交互读 stdin 首行)同机
// 钉死(Samba 4.25.0,prompt 走 stderr、share 列表走 stdout)。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// --- L3:SMB 协议行为(NEGOTIATE) ---------------------------------------

// negotiateTimeout 是单次协商探测的连接+读写预算(有界证据)。
const negotiateTimeout = 3 * time.Second

// maxNegotiateResponse 是应答帧的长度上限(协商应答远小于此;超限即
// 非 SMB 形态)。
const maxNegotiateResponse = 8192

// smb2HeaderSize / negotiateResponseStructure 是 MS-SMB2 的定长形状:
// 64 字节头 + 协商应答体首字段 65。应答逐字段校验,不靠签名前缀猜。
const (
	smb2HeaderSize             = 64
	negotiateResponseStructure = 65
)

// ProtocolOutcome 是一次 SMB 协议行为探测的三态结局。
type ProtocolOutcome string

const (
	// ProtocolServed:对端完成了 SMB2+ 协商(协议行为得到运行时证明)。
	ProtocolServed ProtocolOutcome = "Served"
	// ProtocolNotServed:确证负——无监听者、应答不是 SMB2+、方向/结构
	// 字段不符(回显或外来协议)、协商被拒、dialect 低于 SMB2。
	ProtocolNotServed ProtocolOutcome = "NotServed"
	// ProtocolUnknown:证据没赚到(超时/沉默/截断)。不可观察 ≠ 健康。
	ProtocolUnknown ProtocolOutcome = "Unknown"
)

// ProtocolResult 是 L4 证据。Dialect/SigningRequired 只在 Served 臂有值
// (呈现素材)。
type ProtocolResult struct {
	Outcome         ProtocolOutcome `json:"outcome"`
	Detail          string          `json:"detail,omitempty"`
	Dialect         string          `json:"dialect,omitempty"`
	SigningRequired bool            `json:"signingRequired,omitempty"`
}

// negotiateRequest 构造一次真实的 SMB2 NEGOTIATE 报文:NBSS 前导(0x00 +
// 3B 大端帧长,覆盖整个 SMB2 消息)+ 256B 模板帧。只有 ClientGuid 每次随机
// (帧内 76..92 字节 = 报文体内偏移 12..28;实机验证过随机化不改变应答;
// 偏移钉死——错误区域会踩掉帧 92..96 的 NegotiateContextOffset,真实 smbd
// 以 STATUS_INVALID_PARAMETER 拒绝,竖切钉住这一偏移)。
func negotiateRequest() ([]byte, error) {
	req := make([]byte, 4+len(negotiateTemplate))
	req[0] = 0x00
	req[1] = 0x00
	req[2] = 0x01
	req[3] = 0x00 // NBSS:帧长 256(0x000100),大端三字节
	copy(req[4:], negotiateTemplate[:])
	if _, err := rand.Read(req[4+76 : 4+92]); err != nil {
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("smb negotiate probe: client guid: %v", err))
	}
	return req, nil
}

// negotiateTemplate 是一帧完整的 SMB2 NEGOTIATE 请求(Samba 4.25.0
// smbclient 真实捕获;逐字段语义与来源边界见文件头)。MessageId=0(协商
// 帧必须 0——实机钉死:非零 MessageId 的协商被 Samba 4.25 静默忽略);
// 协商方言 0x0202/0x0210/0x0300/0x0302/0x0311;帧尾携带 3.1.1 协商上下文
// (PREAUTH_INTEGRITY + ENCRYPTION + NETNAME;纯 2.x 无上下文形态在
// Samba 4.25 上被 RST)。实例地址/端口不进报文(NETNAME 上下文是客户端
// 通告,不是探测目标)。
var negotiateTemplate = [256]byte{
	0xfe, 0x53, 0x4d, 0x42, 0x40, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x1f, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x24, 0x00, 0x05, 0x00, 0x01, 0x00, 0x00, 0x00, 0x7f, 0x00, 0x00, 0x00, 0xc7, 0x15, 0x19, 0x0a,
	0x6d, 0x91, 0x27, 0x4e, 0xb9, 0x42, 0x47, 0x54, 0x5e, 0x18, 0xbc, 0xe4, 0x70, 0x00, 0x00, 0x00,
	0x05, 0x00, 0x00, 0x00, 0x02, 0x02, 0x10, 0x02, 0x00, 0x03, 0x02, 0x03, 0x11, 0x03, 0x00, 0x00,
	0x01, 0x00, 0x26, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x20, 0x00, 0x01, 0x00, 0xbb, 0xf4,
	0xb4, 0x41, 0x35, 0xb8, 0x98, 0x39, 0x3f, 0x34, 0x72, 0x2a, 0x77, 0x51, 0x51, 0x72, 0xef, 0x47,
	0xc3, 0xef, 0x43, 0xe3, 0x72, 0xb6, 0x82, 0xf4, 0x89, 0x0c, 0x44, 0xcd, 0xef, 0x6d, 0x00, 0x00,
	0x02, 0x00, 0x0a, 0x00, 0x00, 0x00, 0x00, 0x00, 0x04, 0x00, 0x02, 0x00, 0x01, 0x00, 0x04, 0x00,
	0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x08, 0x00, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x03, 0x00, 0x02, 0x00, 0x01, 0x00, 0x00, 0x00, 0x05, 0x00, 0x12, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x31, 0x00, 0x32, 0x00, 0x37, 0x00, 0x2e, 0x00, 0x30, 0x00, 0x2e, 0x00, 0x30, 0x00, 0x2e, 0x00,
	0x31, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x10, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x93, 0xad, 0x25, 0x50, 0x9c, 0xb4, 0x11, 0xe7, 0xb4, 0x23, 0x83, 0xde, 0x96, 0x8b, 0xcd, 0x7c,
}

// Negotiate 对 (address, port) 做一次真实 SMB 协议行为探测。返回的 error
// 只在输入形状非法(422)时非 nil;探测跑成但无定论是观察事实,进
// Outcome,不是 error。
func Negotiate(ctx context.Context, address string, port int) (ProtocolResult, error) {
	if err := ValidatePingAddress(address); err != nil {
		return ProtocolResult{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb negotiate probe: %v", err), "address", address)
	}
	if port < 1 || port > 65535 {
		return ProtocolResult{}, errs.E(errs.CodeSchemaInvalid,
			"smb negotiate probe: port out of range", "port", strconv.Itoa(port))
	}
	req, err := negotiateRequest()
	if err != nil {
		return ProtocolResult{Outcome: ProtocolUnknown, Detail: "probe construction failed: " + err.Error()}, nil
	}
	target := net.JoinHostPort(address, strconv.Itoa(port))
	d := net.Dialer{Timeout: negotiateTimeout}
	conn, err := d.DialContext(ctx, "tcp", target)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) {
			return ProtocolResult{Outcome: ProtocolNotServed,
				Detail: "connection refused (no listener at " + target + ")"}, nil
		}
		return ProtocolResult{Outcome: ProtocolUnknown,
			Detail: fmt.Sprintf("dial %s did not decide: %v", target, err)}, nil
	}
	defer conn.Close()
	deadline := time.Now().Add(negotiateTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write(req); err != nil {
		return ProtocolResult{Outcome: ProtocolUnknown,
			Detail: fmt.Sprintf("negotiate write to %s failed: %v", target, err)}, nil
	}
	// NBSS 前导:类型字节 0x00 + 3B 大端帧长。首字节或长度畸形 = 对端
	// 在讲别的协议(确证负);没等到 = 证据没赚到(Unknown)。
	pre := make([]byte, 4)
	if _, err := readFull(conn, pre); err != nil {
		return ProtocolResult{Outcome: ProtocolUnknown,
			Detail: fmt.Sprintf("no negotiate answer from %s within the budget: %v", target, err)}, nil
	}
	if pre[0] != 0x00 {
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("first bytes from %s are not a NetBIOS session message (not SMB): %s", target, excerpt(pre))}, nil
	}
	n := int(pre[1])<<16 | int(pre[2])<<8 | int(pre[3])
	switch {
	case n == 0:
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s answered with an empty session message (not SMB2)", target)}, nil
	case n > maxNegotiateResponse:
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s answered with a %d-byte frame (beyond any negotiate response shape; not SMB)", target, n)}, nil
	}
	frame := make([]byte, n)
	got, err := readFull(conn, frame)
	if err != nil {
		return ProtocolResult{Outcome: ProtocolUnknown,
			Detail: fmt.Sprintf("negotiate response from %s truncated after %d of %d bytes: %v", target, got, n, err)}, nil
	}
	return judgeNegotiate(target, frame), nil
}

// judgeNegotiate 对完整应答帧做 MS-SMB2 语义裁决:协议签名(协议代标记
// 在帧头前 4 字节,先于长度门——一个只到一半的 SMB1 应答也足以证明该端
// 点讲的是 SMB1)、方向位(SERVER_TO_REDIR——回显探测请求的字节没有这一
// 位,正是"TCP listener 单独不构成 SMB 证据"的判据)、命令字、NT 状态、
// 应答结构 65、dialect。
func judgeNegotiate(target string, f []byte) ProtocolResult {
	switch {
	case len(f) < 4:
		return ProtocolResult{Outcome: ProtocolUnknown,
			Detail: fmt.Sprintf("%s answered with a %d-byte frame too short for an SMB protocol signature", target, len(f))}
	case string(f[0:4]) == "\xffSMB":
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s negotiated SMB1 only; an SMB1-only endpoint cannot serve the pinned SMB2+ baseline", target)}
	case string(f[0:4]) != "\xfeSMB":
		head := f
		if len(head) > 32 {
			head = head[:32]
		}
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s answered %s — not SMB", target, excerpt(head))}
	case len(f) < smb2HeaderSize:
		return ProtocolResult{Outcome: ProtocolUnknown,
			Detail: fmt.Sprintf("%s answered with a %d-byte frame too short for an SMB2 header", target, len(f))}
	}
	flags := le32(f[16:20])
	if flags&0x00000001 == 0 {
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s answered SMB2-shaped bytes without the server-to-redirect flag: the wire carried our own request echoed (or a foreign protocol), not an SMB server response", target)}
	}
	if command := le16(f[12:14]); command != 0 {
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s answered command %d to a NEGOTIATE (not an SMB negotiate response)", target, command)}
	}
	if status := le32(f[8:12]); status != 0 {
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s refused the negotiate with NT status 0x%08x", target, status)}
	}
	if len(f) < smb2HeaderSize+4 {
		return ProtocolResult{Outcome: ProtocolUnknown,
			Detail: fmt.Sprintf("%s negotiate response carries no body (%d bytes)", target, len(f))}
	}
	if structure := le16(f[64:66]); structure != negotiateResponseStructure {
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s answered structure size %d (a negotiate response is %d): not an SMB server's answer", target, structure, negotiateResponseStructure)}
	}
	dialect := le16(f[68:70])
	if dialect < 0x0202 {
		return ProtocolResult{Outcome: ProtocolNotServed,
			Detail: fmt.Sprintf("%s negotiated dialect 0x%04x (below SMB 2.0.2): cannot serve the pinned baseline", target, dialect)}
	}
	securityMode := le16(f[70:72])
	return ProtocolResult{
		Outcome:         ProtocolServed,
		Detail:          fmt.Sprintf("SMB2+ negotiate answered by %s (dialect 0x%04x)", target, dialect),
		Dialect:         fmt.Sprintf("0x%04x", dialect),
		SigningRequired: securityMode&0x0002 != 0,
	}
}

func le16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// readFull reads exactly len(b) bytes (bounded by the connection deadline).
func readFull(conn net.Conn, b []byte) (int, error) {
	total := 0
	for total < len(b) {
		n, err := conn.Read(b[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// excerpt 是线字节摘录(证据摘录,不是解析面):可打印 ASCII 保留,
// 其余折点号,截 32 字节。
func excerpt(b []byte) string {
	out := make([]rune, 0, 32)
	for _, c := range b {
		if len(out) >= 32 {
			break
		}
		if c >= 0x20 && c < 0x7f {
			out = append(out, rune(c))
		} else {
			out = append(out, '.')
		}
	}
	return strconv.Quote(string(out))
}

// --- L4:可选声明访问面的运行时验证 -------------------------------------

// AccessCredentials 是 L4 探测的验证材料。探测定案后调用方手里的副本仍
// 归调用方(探测只消费各自调用的一次性拷贝,凭据绝不进 argv/日志/回执);
// 凭据从何取得是产品面的事——本 Provider 不保留任何 SMB 密码(账本秘密
// 卫生由 sync_test 钉死)。nil = 不请求可选访问诊断。
type AccessCredentials struct {
	Username string
	Password []byte
}

// AccessOutcome 是可选声明访问面诊断的结局。
type AccessOutcome string

const (
	// AccessVerified:启用声明的 share 可树连接且临时文件写入/读回成立,
	// 停用声明的 share 拒绝树连接——声明访问能力在数据面成立。
	AccessVerified AccessOutcome = "Verified"
	// AccessNotVerified:确证负——某启用 share 访问被拒、某声明可见
	// (browsable)的启用 share 不在实例清单,或某停用 share 仍然放行;
	// 它描述访问面的差异,不改变 L1-L3 服务结论。隐藏 share(Visible=
	// false)缺席清单是 browsable=no 的应有行为,不构成此负(naslo-gyv2)。
	AccessNotVerified AccessOutcome = "NotVerified"
	// AccessUnknown:已请求诊断但证据没赚到(认证失败/工具缺席/通道失败)。
	// 不可观察 ≠ 访问已验证。
	AccessUnknown AccessOutcome = "Unknown"
	// AccessNotRequested:未请求可选访问诊断,例如未提供一次性凭据。
	AccessNotRequested AccessOutcome = "NotRequested"
)

// probeShares 的三段 smbclient 通道注入缝(与 Control 的 seam 字段同姿势:
// 生产默认真实现,测试脚本化——分支矩阵单测不需要真 smbd 即可钉清单在册
// 性/树连接/读写往返的分支组合)。
var (
	probeEnumShares = enumShares
	probeClientList = clientList
	probeClientRW   = clientRW
)

// ShareAccess 是一个声明 share 的逐项验证证据。
type ShareAccess struct {
	Share   string        `json:"share"`
	Enabled bool          `json:"enabled"`
	Outcome AccessOutcome `json:"outcome"`
	Detail  string        `json:"detail,omitempty"`
}

// AccessResult 是可选 L4 诊断的汇总。
type AccessResult struct {
	Outcome AccessOutcome `json:"outcome"`
	Detail  string        `json:"detail,omitempty"`
	Shares  []ShareAccess `json:"shares,omitempty"`
}

// probeShares 对本次 RenderInput 声明的共享面做运行时验证:
//   - 实例面共享列举(smbclient -L,机器可读 -g 形态):声明可见
//     (browsable)的启用 share 必须在册;隐藏 share(Visible=false →
//     browseable = no)不进 -L 清单,在册性轴不适用——树连接与读写往返
//     成立即 Verified(naslo-gyv2;Samba 4.25 实机行为,竖切隐藏腿钉死);
//   - 逐 share 树连接(smbclient //host/share -c ls):启用必须放行,
//     停用(available=no)必须拒绝;
//   - 启用 share 需完成唯一临时文件的写入、读回比对和删除。
//
// 凭据缺失 → NotRequested;认证失败(LOGON_FAILURE)→ Unknown
// (验证材料没有解锁声明面,不冒充访问结果);工具缺席/通道失败 →
// Unknown;其余确证负 → NotVerified。零声明 share 时返回 NotRequested
// (没有适用的访问诊断目标;服务轴照常独立验证)。
func probeShares(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
	if len(in.Shares) == 0 {
		return AccessResult{Outcome: AccessNotRequested,
			Detail: "the declared share face is empty: no optional access diagnostic applies"}
	}
	if creds == nil {
		return AccessResult{Outcome: AccessNotRequested,
			Detail: "no verification credentials were supplied; optional access diagnostics were not requested"}
	}
	// 实例面共享列举(在册性证据;通道失败不阻断逐 share 实连——两轴
	// 互不冒充,失败如实进 Detail)。
	listed, enumDetail, enumOK := probeEnumShares(ctx, spec, creds)
	res := AccessResult{Outcome: AccessVerified}
	for _, sh := range in.Shares {
		item := ShareAccess{Share: sh.Name, Enabled: !sh.Disabled}
		out, lerr := probeClientList(ctx, spec, creds, sh.Name)
		switch {
		case !sh.Disabled:
			switch {
			case lerr != nil && isLogonFailure(out):
				item.Outcome = AccessUnknown
				item.Detail = "the verification credential did not authenticate (NT_STATUS_LOGON_FAILURE): the declared face could not be exercised"
			case lerr != nil:
				item.Outcome = accessOutcomeForProbeFailure(out)
				item.Detail = "an enabled declared share listing did not complete (" + probeFailureDetail(out, lerr) + ")"
			case enumOK && sh.Visible && !listed[strings.ToLower(sh.Name)]:
				// 在册性轴只约束声明可见(browsable)的启用 share:隐藏
				// share(Visible=false → browseable = no)不进 smbclient -L
				// 实例清单(Samba 4.25 实机钉死,probevertical_test.go 隐藏腿)
				// ——树连接放行后继续读写往返,成立即 Verified;清单缺席
				// 对它不构成访问面差异(naslo-gyv2:默认装配形态 binding 不
				// 写 browseable 即隐藏,原判定把全部隐藏 share 钉成确证负)。
				item.Outcome = AccessNotVerified
				item.Detail = "the share accepts a listing but is absent from the instance's share inventory"
			default:
				item.Outcome, item.Detail = verifyShareReadWrite(ctx, spec, creds, sh.Name)
				item.Detail = "share listed via tree connect; " + item.Detail
			}
		default:
			if lerr == nil {
				item.Outcome = AccessNotVerified
				item.Detail = "a disabled declared share (available=no) still admits a listing: the config is not in effect"
			} else if isLogonFailure(out) {
				item.Outcome = AccessUnknown
				item.Detail = "the verification credential did not authenticate (NT_STATUS_LOGON_FAILURE): the declared face could not be exercised"
			} else if strings.Contains(out, "NT_STATUS_ACCESS_DENIED") || strings.Contains(out, "NT_STATUS_BAD_NETWORK_NAME") {
				item.Outcome = AccessVerified
				item.Detail = "disabled share refuses the tree connect as pinned (available=no on the wire)"
			} else {
				item.Outcome = AccessUnknown
				item.Detail = "the disabled share denial could not be determined (" + probeFailureDetail(out, lerr) + ")"
			}
		}
		res.Shares = append(res.Shares, item)
		if item.Outcome == AccessUnknown {
			res.Outcome = AccessUnknown
		} else if item.Outcome == AccessNotVerified && res.Outcome == AccessVerified {
			res.Outcome = AccessNotVerified
		}
	}
	parts := make([]string, 0, len(res.Shares))
	for _, sh := range res.Shares {
		parts = append(parts, fmt.Sprintf("%s: %s (%s)", sh.Share, sh.Outcome, sh.Detail))
	}
	res.Detail = strings.Join(parts, "; ")
	if enumOK {
		res.Detail = fmt.Sprintf("share inventory enumerated (%d entries); %s", len(listed), res.Detail)
	} else {
		res.Detail = "share inventory enumeration unavailable (" + enumDetail + "); " + res.Detail
	}
	return res
}

func verifyShareReadWrite(ctx context.Context, spec Spec, creds *AccessCredentials, share string) (AccessOutcome, string) {
	var tokenBytes [16]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return AccessUnknown, "could not generate a unique diagnostic file name: " + err.Error()
	}
	token := hex.EncodeToString(tokenBytes[:])
	remoteName := "naslo-verify-" + token
	payload := []byte("naslo SMB access verification " + token)

	source, err := os.CreateTemp("", "naslo-smb-probe-")
	if err != nil {
		return AccessUnknown, "could not create the local diagnostic payload: " + err.Error()
	}
	localPut := source.Name()
	defer os.Remove(localPut)
	if n, err := source.Write(payload); err != nil || n != len(payload) {
		_ = source.Close()
		if err != nil {
			return AccessUnknown, "could not write the local diagnostic payload: " + err.Error()
		}
		return AccessUnknown, "could not write the complete local diagnostic payload"
	}
	if err := source.Close(); err != nil {
		return AccessUnknown, "could not close the local diagnostic payload: " + err.Error()
	}
	if !clientProbeLocalPathPattern.MatchString(localPut) || strings.Contains(localPut, "/../") || strings.HasSuffix(localPut, "/..") {
		return AccessUnknown, "the temporary directory path is outside the constrained smbclient command shape"
	}
	localGet := localPut + ".readback"
	defer os.Remove(localGet)

	putOut, putErr := probeClientRW(ctx, spec, creds, share, "put", localPut, remoteName)
	if putErr != nil {
		cleanupDetail := ""
		if unobservableLeg(putErr) {
			cleanupDetail = "; remote cleanup was not attempted because the write outcome is unobservable"
		} else if !errs.Is(putErr, executil.CodeClassUnregistered) {
			cleanupDetail = cleanupProbeFile(spec, creds, share, remoteName)
			if cleanupDetail != "" {
				cleanupDetail = "; " + cleanupDetail
			}
		}
		return accessOutcomeForProbeFailure(putOut), "write probe failed (" + probeFailureDetail(putOut, putErr) + ")" + cleanupDetail
	}

	getOut, getErr := probeClientRW(ctx, spec, creds, share, "get", localGet, remoteName)
	if getErr != nil {
		cleanupDetail := cleanupProbeFile(spec, creds, share, remoteName)
		return accessOutcomeForProbeFailure(getOut), "read-back probe failed (" + probeFailureDetail(getOut, getErr) + "); " + cleanupDetail
	}
	got, readErr := os.ReadFile(localGet)
	if readErr != nil || !bytes.Equal(got, payload) {
		cleanupDetail := cleanupProbeFile(spec, creds, share, remoteName)
		if readErr != nil {
			return AccessNotVerified, "read-back did not produce a readable local file: " + readErr.Error() + cleanupDetail
		}
		return AccessNotVerified, "read-back bytes did not match the uploaded diagnostic payload" + cleanupDetail
	}
	cleanupDetail := cleanupProbeFile(spec, creds, share, remoteName)
	if cleanupDetail != "" {
		return AccessUnknown, "read/write round-trip passed, but " + cleanupDetail
	}
	return AccessVerified, "temporary file write/read round-trip matched and the remote file was removed"
}

func cleanupProbeFile(spec Spec, creds *AccessCredentials, share, remoteName string) string {
	checkPath := filepath.Join(os.TempDir(), "naslo-smb-cleanup-"+strings.TrimPrefix(remoteName, "naslo-verify-"))
	defer os.Remove(checkPath)
	if !clientProbeLocalPathPattern.MatchString(checkPath) {
		return "remote diagnostic file cleanup could not be verified because the temporary path is outside the constrained smbclient command shape"
	}
	deleteCtx, cancelDelete := context.WithTimeout(context.Background(), clientTimeout)
	out, err := probeClientRW(deleteCtx, spec, creds, share, "del", "", remoteName)
	cancelDelete()
	if err != nil {
		if !isRemoteObjectMissing(out) {
			return "remote diagnostic file cleanup was not confirmed (" + probeFailureDetail(out, err) + ")"
		}
	}
	observeCtx, cancelObserve := context.WithTimeout(context.Background(), clientTimeout)
	defer cancelObserve()
	checkOut, checkErr := probeClientRW(observeCtx, spec, creds, share, "get", checkPath, remoteName)
	if checkErr == nil {
		return "remote diagnostic file still exists after delete"
	}
	if isRemoteObjectMissing(checkOut) {
		return ""
	}
	return "remote diagnostic file absence was not verified (" + probeFailureDetail(checkOut, checkErr) + ")"
}

func isRemoteObjectMissing(out string) bool {
	return strings.Contains(out, "NT_STATUS_OBJECT_NAME_NOT_FOUND") || strings.Contains(out, "NT_STATUS_NO_SUCH_FILE")
}

func probeFailureDetail(out string, err error) string {
	if status := firstNTStatus(out); status != "" {
		return status
	}
	if err != nil {
		return err.Error()
	}
	return "the smbclient command failed without a diagnostic status"
}

func accessOutcomeForProbeFailure(out string) AccessOutcome {
	if isLogonFailure(out) {
		return AccessUnknown
	}
	for _, status := range []string{
		"NT_STATUS_ACCESS_DENIED",
		"NT_STATUS_BAD_NETWORK_NAME",
		"NT_STATUS_OBJECT_NAME_NOT_FOUND",
		"NT_STATUS_NO_SUCH_FILE",
	} {
		if strings.Contains(out, status) {
			return AccessNotVerified
		}
	}
	return AccessUnknown
}

func clientRW(ctx context.Context, spec Spec, creds *AccessCredentials, share, operation, localPath, remoteName string) (string, error) {
	res, err := executil.RunWithStdin(ctx, ClassClientRW,
		ClientRWArgs(spec.Address, spec.Port, spec.ConfigPath, share, creds.Username, operation, localPath, remoteName),
		nil, secretLine(creds.Password))
	if err != nil {
		return "", err
	}
	out := string(res.Stdout) + string(res.Stderr)
	if res.ExitCode != 0 {
		return out, fmt.Errorf("smbclient exited %d", res.ExitCode)
	}
	return out, nil
}

// enumShares 经 smbclient -L 列举实例面共享(-g 机器形态,行
// "Disk|name|comment";凭据经 stdin 一次交付,绝不经 argv)。返回
// (share 名小写集合, 证据句, 列举是否成立)。
func enumShares(ctx context.Context, spec Spec, creds *AccessCredentials) (map[string]bool, string, bool) {
	res, err := executil.RunWithStdin(ctx, ClassClientEnum,
		ClientEnumArgs(spec.Address, spec.Port, spec.ConfigPath, creds.Username),
		nil, secretLine(creds.Password))
	if err != nil {
		return nil, causeCode(err), false
	}
	if res.ExitCode != 0 {
		return nil, fmt.Sprintf("smbclient -L exited %d: %s", res.ExitCode, firstLine(res.Stderr)), false
	}
	listed := map[string]bool{}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		// -g 行形态:TYPE|NAME|COMMENT(空 comment 打成 "Disk|name|")。
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			listed[strings.ToLower(parts[1])] = true
		}
	}
	if len(listed) == 0 {
		return nil, "the share inventory listing carried no entries", false
	}
	return listed, fmt.Sprintf("share inventory enumerated (%d entries)", len(listed)), true
}

// clientList 对一个 share 做树连接列举(smbclient //host/share -c ls;
// 凭据经 stdin 一次交付)。返回合并输出(携带 NT_STATUS_* 证据)与错误。
func clientList(ctx context.Context, spec Spec, creds *AccessCredentials, share string) (string, error) {
	res, err := executil.RunWithStdin(ctx, ClassClientList,
		ClientListArgs(spec.Address, spec.Port, spec.ConfigPath, share, creds.Username),
		nil, secretLine(creds.Password))
	if err != nil {
		return "", err
	}
	out := string(res.Stdout) + string(res.Stderr)
	if res.ExitCode != 0 {
		return out, fmt.Errorf("smbclient exited %d", res.ExitCode)
	}
	return out, nil
}

// secretLine 是一次调用的凭据载荷拷贝(密码 + '\n'):RunWithStdin 出口
// 会清零它收到的切片,这里每次给新拷贝,调用方的凭据不被探测清掉。
func secretLine(password []byte) []byte {
	secret := make([]byte, 0, len(password)+1)
	secret = append(secret, password...)
	return append(secret, '\n')
}

// isLogonFailure 认出认证失败(验证材料没有解锁声明面——待验证,不是
// 访问结果的确证负)。
func isLogonFailure(out string) bool {
	return strings.Contains(out, "NT_STATUS_LOGON_FAILURE")
}

// firstNTStatus 是 smbclient 合并输出里的 NT_STATUS_* 证据摘录(stderr 首
// 行是 stdin 凭据提示,不是证据);没有显式状态词时回退到首行。
func firstNTStatus(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "NT_STATUS_"); i >= 0 {
			return strings.TrimSpace(line[i:])
		}
	}
	return firstLine([]byte(out))
}
