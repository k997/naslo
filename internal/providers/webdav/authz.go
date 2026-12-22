package webdav

// WebDAV 授权面:逐主体授权行 → 协议面强制(naslo-klu;照 f7k.4 smbperm
// 先例:产品授权行 → 协议参数映射 + 「未授权 vs deny」区分活在源字节与
// 产品层 + 不可映射如实呈现;architecture.md §6.1"简单 UI 展示 RW、RO、
// 未授权、显式 Deny"与 §5.2"Provider 必须在真实数据面落实共享边界、
// 权限")。
//
// 映射语义(plan 词汇 `authz <mount> <principal> <access>` 一行一主体):
//
//	RW    读放行 + 写放行(受 mount 只读轴收窄:ro 轴上 RW 行有效权限
//	        折叠为 RO——行是产品事实,轴是入口收窄,强制时合取,源字节
//	        不改写产品行;smb 侧对应 entryReadOnly 抑制 write list,
//	        webdav 侧在中间件合取,因为 plan 行就是产品语句本身)。
//	RO    读放行,写族方法 403。
//	DENY  显式 deny:该主体一切方法 403。
//	NONE  未授权(产品层明确"无授权"):协议线与 DENY 同为 403——HTTP
//	        无法在 wire 上区分「显式 deny」「未授权」「无行」;区分活在
//	        源字节(DENY 行 vs NONE 行 vs 无行)与产品层四态投影,本包
//	        钉住前者,不虚构 wire 级区分。
//
// fail-open 纪律(照 PermFaceFrom 零授权 typed 拒绝):零授权行的 mount
// 一律 typed 拒绝——Basic 中间件缺省 = 拒答,但渲染一个没有准入门的
// mount 仍是不成立的产品语句("不导出"是调用方的动词,Provider 不代答);
// 全 NONE/DENY(无人可用)同样拒绝。中间件对未列名主体缺省拒绝
// (fail-closed),因此面永远没有匿名缝隙。
//
// 凭据核验与 plan 字节分离(smb passdb 外置同一纪律):授权行只携带主体
// 名,CredentialFace 是 Basic 口令核验缝,由装配层接线——plan 字节零口令
// 物,digest 永不钉秘密。生产实现即身份域 auth.Store 的
// AuthenticatePassword 包装(装配层职责,cmd 装配流);本包不猜测身份域
// 的口令语义。

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

// PrincipalAccess 是一条 WebDAV 面授权行:主体名 → 产品四态
// (rights.DisplayPermission 的 RW/RO/NONE/DENY——四态产品词汇复用,不
// 发明第二套;smb 行用 ProductAccess 三值是因 smb 的"未授权"可由
// valid-users 行缺席表达,webdav 面携带显式行,四态都要能落在源字节)。
type PrincipalAccess struct {
	// Principal 是 NAS 主体名(与装配层接线的 CredentialFace 所核验的
	// Basic 用户名逐字节相等;中间件按精确字节匹配,无大小写折叠)。
	Principal string
	// Access 是产品四态。词汇外值在 AuthzFaceFrom typed 拒绝。
	Access rights.DisplayPermission
}

// accessVocabulary 是授权行的封闭四态(渲染端逐值核验;解析端同一张表)。
var accessVocabulary = map[rights.DisplayPermission]bool{
	rights.DisplayReadWrite: true,
	rights.DisplayReadOnly:  true,
	rights.DisplayNone:      true,
	rights.DisplayDeny:      true,
}

// AuthzFaceFrom 把授权行集映射为渲染面(确定性序:主体名字节序)。行集
// 违反准入(空/全 NONE+DENY/重复行/坏主体名/词汇外值)是 typed 422,不
// 产生半个面。
func AuthzFaceFrom(rows []PrincipalAccess) ([]PrincipalAccess, error) {
	if len(rows) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"mount carries no authorization rows: rendering it would open an unauthenticated mount; export nothing instead")
	}
	seen := make(map[string]rights.DisplayPermission, len(rows))
	grants := 0
	for _, row := range rows {
		if !accessVocabulary[row.Access] {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("mount access for %q is not in the product vocabulary (RW/RO/NONE/DENY)", row.Principal),
				"principal", row.Principal, "access", string(row.Access))
		}
		if err := ValidatePrincipal(row.Principal); err != nil {
			return nil, err
		}
		if prev, dup := seen[row.Principal]; dup {
			if prev == row.Access {
				return nil, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("mount carries a duplicate authorization row for %q", row.Principal),
					"principal", row.Principal)
			}
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("mount carries contradictory authorization rows for %q (%s and %s)", row.Principal, prev, row.Access),
				"principal", row.Principal)
		}
		seen[row.Principal] = row.Access
		if row.Access == rights.DisplayReadWrite || row.Access == rights.DisplayReadOnly {
			grants++
		}
	}
	if grants == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"every authorization row withholds access (NONE/DENY): the mount would serve nobody; export nothing instead",
			"rows", fmt.Sprint(len(rows)))
	}
	face := make([]PrincipalAccess, len(rows))
	copy(face, rows)
	sort.Slice(face, func(i, j int) bool { return face[i].Principal < face[j].Principal })
	return face, nil
}

// validatePrincipal 是授权行的主体形状门:单 token(printable runes 减
// 空白/控制字符——authz 行是空格分隔词汇,主体是行内 token;非 ASCII
// 主体名是合法数据,与 mount 名同一字母表哲学)。组前缀形状这里不需要
// 单独拒绝:WebDAV 面的行就是装配层解析后的主体名,不携带 SMB 的 +/@
// 组语法。
// ValidatePrincipal 是协议面授权行的主体名字形状门(装配层派生面消费,
// 与 smb.ValidateAccountName / ftpsftp.ValidateUsername 同族):plan 字节
// 里的 authz 行按空白分词,注入形状在渲染入口 typed 拒绝。
func ValidatePrincipal(name string) error {
	const maxPrincipalBytes = 128
	switch {
	case name == "":
		return errs.E(errs.CodeSchemaInvalid, "authorization principal must not be empty", "principal", name)
	case len(name) > maxPrincipalBytes:
		return errs.E(errs.CodeSchemaInvalid,
			"authorization principal exceeds 128 bytes", "principal", name)
	case strings.ContainsAny(name, " \t\r\n\x00"):
		return errs.E(errs.CodeSchemaInvalid,
			"authorization principal carries whitespace or a control character (the authz line is space-tokenized; injection refused)", "principal", name)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errs.E(errs.CodeSchemaInvalid,
				"authorization principal carries a control character (injection refused)", "principal", name)
		}
	}
	return nil
}

// CredentialFace 是 Basic 认证的口令核验缝(装配层接线;plan 字节零口令
// 物)。生产实现 = 身份域 auth.Store.AuthenticatePassword 的布尔包装;
// 实现侧义务:
//
//   - 对未知主体与坏口令给出不可区分的拒绝形状与恒定时间比较(反枚举
//     纪律;中间件对所有认证失败应答同一 401 挑战);
//   - **失败节流**:同一 (principal, peer) 的认证失败必须节流——N 次
//     失败后进入指数退避窗口,窗口内的尝试(含正确口令)一律拒绝且不得
//     调用内层口令核验(naslo-s5y20:本 Provider 的监听器独立于 API mux,
//     不经 Web 登录面的 LoginLimiter;无节流即无限在线爆破面)。节流中的
//     拒绝必须与坏口令/未知主体同形(仍是同一个 401 + 常量挑战)。
//
// 节流语义与可复用实现见 auththrottle.go(ThrottledCredentialFace:
// key=principal+peer、滚动窗 5 次、指数退避 1s→60s 封顶、成功即清账、
// 键集有界且淘汰不碰调用者自己的键)。实现方要拿到 socket peer 时同时
// 实现可选的 PeerCredentialFace;只实现本接口的核验面拿不到 peer,授权
// 门退回本入口,节流键退化为按主体的全局桶(仍是节流,但不是按来源)。
type CredentialFace interface {
	VerifyBasic(principal, password string) bool
}

// ProbeCredential 是观察面 L2 协议探测的凭据对(装配层接线)。合同:该
// 主体在每个 mount 上持有读授权行、在读写 mount 上持有写授权行(RW 行
// 即可)——L2 的写轴判定依赖探测主体能穿过授权门触及 readOnlyFace/标准
// handler。零值 = 探测无凭据:面如实 401,L2 折叠为 Unknown(不可观察
// ≠ 健康),绝不虚标 served。
type ProbeCredential struct {
	Principal string
	Password  string
}

// nonZero reports whether the probe carries a usable credential pair.
func (p ProbeCredential) nonZero() bool { return p.Principal != "" && p.Password != "" }
