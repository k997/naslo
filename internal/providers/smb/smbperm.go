package smb

// SMB 权限面:产品授权行 → smb.conf 参数的纯映射(naslo-f7k.4;
// architecture.md §6.1"简单 UI 展示 RW、RO、未授权、显式 Deny,并说明有效
// 权限……不使用统一 deny 算法改写所有协议语义";§5.2"Provider 必须在真实
// 数据面落实共享边界、权限")。
//
// 映射语义(每条都由本机 Samba 4.25 实机钉死,探测记录见票面简报与
// vertical_test.go 的真连腿):
//
//	valid users   = RW ∪ RO 的账号名    —— share 准入门;未授权(无授权行)
//	                                      = 不在表内,Samba 拒绝树连接
//	                                      (NT_STATUS_ACCESS_DENIED)。
//	write list    = RW 的账号名          —— Samba:write list 在 read only=yes
//	                                      之下仍获得写(逐用户写能力)。
//	invalid users = DENY 的账号名        —— 显式 deny 的 SMB 形状;invalid
//	                                      users 优先于 valid users,且映射
//	                                      上 DENY 从不进 valid users(双保险)。
//	read only     = yes(常量基线)      —— 写能力只经 write list 逐用户授予。
//	                                      不是 share 级开关的两个形状,而是
//	                                      一个形状:基线拒绝写、白名单放行写
//	                                      ——宿主篡改往 valid users 塞进的新
//	                                      用户默认不可写(fail-safe)。
//	                                      ShareSpec.ReadOnly 是入口级收窄位:
//	                                      置位时 write list 整体抑制(与
//	                                      rights 求值器 ReasonEntryReadOnly
//	                                      同一语义,产品词由产品层裁)。
//
// "未授权"与"显式 deny"的诚实关系:两者在协议线上同样是树连接拒绝——
// SMB 无法在 wire 上区分它们;区分活在两处:产品层 rights.Display 的
// NONE/DENY 四态投影,以及 smb.conf 源字节(absent-from-valid-users vs
// invalid-users 行)。本包钉住后者,不虚构 wire 级区分。
//
// rendering 纪律:零授权行(或全 DENY)的 share 一律 typed 拒绝——valid
// users 缺省 = 全员放行,渲染一个无准入门的 share 就是 fail-open
// (§6.2"无法落实所承诺边界时不能开放共享");"不导出"是调用方的动词,
// Provider 不代答。组 principal(+组/@组)同样 typed 拒绝:NAS 组到
// SMB 面的映射需要成员解析,那是装配层的活(cmd,1hp 流)——Provider 不
// 猜测组语义。

import (
	"fmt"
	"sort"
	"strings"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

// PrincipalAccess 是一条 SMB 面授权行:OS/Samba 账号名 → 产品三值
// (rights.ProductAccess,RW/RO/DENY——不发明第二套授权词汇)。
type PrincipalAccess struct {
	// Username 是 OS+Samba 账号名(f7k.3 sync.go 的 accountNamePattern
	// 同一词表:两工具接受面的交集;组前缀 +/@ 形状拒绝,见 validatePermRow)。
	Username string
	// Access 是产品三值。词汇外值在构造渲染输入时 typed 拒绝。
	Access rights.ProductAccess
}

// PermFace 是映射产物:SMB 权限面的三个参数表(均为确定性序,渲染器
// 空格连接——testparm 实机把列表规范为空格分隔,逗号会让 L2 重发射
// digest 假漂移)。切片为空 = 该参数不发射(Samba 缺省;valid users 的
// Samba 缺省是"全员放行",因此调用方必须保证 ValidUsers 非空——本映射
// 的 typed 拒绝保证它)。
type PermFace struct {
	ValidUsers   []string
	WriteList    []string
	InvalidUsers []string
}

// PermFaceFrom 把授权行集映射为权限面。entryReadOnly 是共享目录的入口级
// 只读收窄位(sharing.SharedFolder.ReadOnly):置位时写能力整体抑制。
// 行集违反准入(空/全 DENY/重复行/组前缀/坏账号名)是 typed 422,不产生
// 半个面。
func PermFaceFrom(rows []PrincipalAccess, entryReadOnly bool) (PermFace, error) {
	if len(rows) == 0 {
		return PermFace{}, errs.E(errs.CodeSchemaInvalid,
			"share carries no authorization rows: rendering it would open an unbounded share (valid users defaults to everyone); export nothing instead")
	}
	var face PermFace
	seen := make(map[string]rights.ProductAccess, len(rows))
	for _, row := range rows {
		if row.Access != rights.AccessReadWrite && row.Access != rights.AccessReadOnly && row.Access != rights.AccessDeny {
			return PermFace{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("share access for %q is not in the product vocabulary (RW/RO/DENY)", row.Username),
				"username", row.Username, "access", string(row.Access))
		}
		if err := validatePermRow(row.Username); err != nil {
			return PermFace{}, err
		}
		if prev, dup := seen[row.Username]; dup {
			if prev == row.Access {
				return PermFace{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("share carries a duplicate authorization row for %q", row.Username),
					"username", row.Username)
			}
			return PermFace{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("share carries contradictory authorization rows for %q (%s and %s)", row.Username, prev, row.Access),
				"username", row.Username)
		}
		seen[row.Username] = row.Access
		switch row.Access {
		case rights.AccessReadWrite, rights.AccessReadOnly:
			face.ValidUsers = append(face.ValidUsers, row.Username)
			if row.Access == rights.AccessReadWrite && !entryReadOnly {
				face.WriteList = append(face.WriteList, row.Username)
			}
		case rights.AccessDeny:
			face.InvalidUsers = append(face.InvalidUsers, row.Username)
		}
	}
	if len(face.ValidUsers) == 0 {
		return PermFace{}, errs.E(errs.CodeSchemaInvalid,
			"every authorization row is DENY: the share would have no valid users; export nothing instead",
			"rows", fmt.Sprint(len(rows)))
	}
	sort.Strings(face.ValidUsers)
	sort.Strings(face.WriteList)
	sort.Strings(face.InvalidUsers)
	return face, nil
}

// validatePermRow 是授权行的账号形状门。+/@ 前缀(POSIX 组形状)单独
// typed 拒绝并写明缺什么:组到 SMB 面的映射需要装配层先解析成员,
// Provider 不在渲染入口猜组语义(lessons 原则 10:无已确认需求不发明
// 抽象;组授权行的 SMB 投影属 cmd 装配的交接点)。
func validatePermRow(name string) error {
	if strings.HasPrefix(name, "+") || strings.HasPrefix(name, "@") {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("share access names %q with a group prefix: group principals need member resolution before they reach the SMB face (assembly-side duty, not a renderer guess)", name),
			"username", name)
	}
	if err := validateAccountName(name); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("share access names %q: %v", name, err), "username", name)
	}
	return nil
}

// joinPermList 以空格连接列表(渲染与观察同一形状;testparm 实机把列表
// 输出规范为空格分隔——逗号连接会让观察 digest 假漂移)。空列表 = 空串
// (参数不发射)。
func joinPermList(users []string) string {
	return strings.Join(users, " ")
}

// FaceView 是一个账号在 SMB 面上的呈现投影(§6.1 四态 + 自定义 ACL 标注)。
// Access 是 rights.DisplayPermission 词汇(RW/RO/NONE/DENY——不发明第二套);
// CustomACL 置位时产品词不完整:NT ACL 存于 xattr 且是权威,逐文件自定义
// 语义由 Provider 解释(§6.1"不能无损映射的 ACL 展示'高级/自定义'"),呈现
// 层必须把标注上屏而不是只报 RW/RO。
type FaceView struct {
	Access    rights.DisplayPermission `json:"access"`
	CustomACL bool                     `json:"customAcl"`
}

// ViewAccess 投影一个账号在给定权限面 + ACL 语义上的呈现。判定全部来自
// 面(渲染产物/观察读回的同源参数),不回读产品授权行——投影不重演求值:
//   - write list 命中            → RW(基线 read only=yes 之下写能力在
//     write list,这是面的事实);
//   - invalid users 命中         → DENY(显式 deny);
//   - valid users 命中(其余)   → RO;
//   - 三表皆不命中               → NONE(未授权——不在准入门内)。
//
// aclMode 为 WINDOWS_ACL 时 CustomACL 置位(NT ACL 是文件级权威,产品
// 三值只是 share 级事实)。ACLMode 词汇外的值是渲染端 422 的形状,到不了
// 这里;观察端认不出的三元组走 deriveACLMode 的 "CUSTOM",同样按不可映射
// 标注(调用方以 mode=="CUSTOM" 置位)。
func ViewAccess(username string, face PermFace, aclMode string) FaceView {
	v := FaceView{Access: rights.DisplayNone}
	if containsToken(face.InvalidUsers, username) {
		v.Access = rights.DisplayDeny
	} else if containsToken(face.ValidUsers, username) {
		v.Access = rights.DisplayReadOnly
		if containsToken(face.WriteList, username) {
			v.Access = rights.DisplayReadWrite
		}
	}
	v.CustomACL = aclMode == string(ACLWindowsACL) || aclMode == "CUSTOM"
	return v
}

// containsToken 是账号在拆分后列表中的成员判定(观察面拆回的集合)。
func containsToken(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
