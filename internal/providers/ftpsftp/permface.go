package ftpsftp

// 权限面:产品授权行 → SFTPGo 用户记录的纯映射 + 读回投影(naslo-lim.4;
// architecture.md §6.1「简单 UI 展示 RW、RO、未授权、显式 Deny」+ §5.2
// 「Provider 必须在真实数据面落实共享边界、权限」;形状照 smb smbperm.go
// 裁剪)。每条映射由 SFTPGo 2.7.6 实机钉死(clients:curl/libssh2 SFTP、
// curl FTP,2026-10-06,逐腿证据见 doc.go 与 vertical_test.go):
//
//	RW   → permissions {"/": ["*"]},status=1   读+写实腿 exit 0。
//	RO   → permissions {"/": ["list","download"]}
//	                                               读实腿 exit 0;写实腿
//	                                               FTP 553 "no upload
//	                                               permission"(curl 25)。
//	                                               ["download"] 单 token 实测
//	                                               断腿:FTP 取文件 78、
//	                                               SFTP 79——list 是读面的
//	                                               必要成分,最小诚实对。
//	DENY → status=0 + permissions {"/": ["list"]}
//	                                               登录 530/Login denied;
//	                                               服务端日志逐字
//	                                               user "X" is disabled
//	                                               (connection_failed)。空
//	                                               permissions 记录实测整份
//	                                               dump 被拒,不能用。
//	缺席 → 无记录                                  wire 与 deny 同形
//	                                               (530,反枚举)。
//
// 「未授权 vs 显式 deny」的诚实关系(smb 同款):两者在协议线上同为认证
// 拒绝——SFTP/FTP 无法在 wire 上区分;区分活在两处:产品层 rights.
// DisplayPermission 四态投影,以及 dump 源字节(status=0 记录 vs 记录缺
// 席)。本包钉住后者,不虚构 wire 级区分。
//
// fail-open 纪律的空代际修正(naslo-inkb):零行集是合法空面——末位退出
// (最后一条 binding 停用/最后一个供给撤回)必须能把「零监听 + 零账号」
// 的代际落到盘面,拒绝渲染空面会让旧代际(含已撤凭据)继续占据协议面。
// 全 DENY 的非空行集仍 typed 拒绝:无人可进的显式记录面不是折算能代答的
// 产品形状,与空代际的「不导出」是两回事。

import (
	"encoding/json"
	"fmt"
	"sort"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

// UserFace 是映射产物:已验证、确定性序(用户名字节序)的行集副本。
type UserFace []UserSpec

// UserFaceFrom 把授权行集映射为权限面。零行集 = 合法空面(末位退出的空
// 代际,naslo-inkb)。行集违反准入(全 DENY/重复行/词汇外值)是 typed
// 422,不产生半个面。凭据形状不在这里校验(渲染端 userRecordFrom 的责
// 任);这里只裁产品授权语义。
func UserFaceFrom(rows []UserSpec) (UserFace, error) {
	if len(rows) == 0 {
		return UserFace{}, nil // 合法空面:末位退出的空代际(naslo-inkb)
	}
	seen := make(map[string]rights.ProductAccess, len(rows))
	grants := 0
	for _, row := range rows {
		switch row.Access {
		case rights.AccessReadWrite, rights.AccessReadOnly, rights.AccessDeny:
		default:
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("users access for %q is not in the product vocabulary (RW/RO/DENY)", row.Username),
				"username", row.Username, "access", string(row.Access))
		}
		if err := validateUsername(row.Username); err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("users render: %v", err), "username", row.Username)
		}
		if prev, dup := seen[row.Username]; dup {
			if prev == row.Access {
				return nil, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("users render carries a duplicate authorization row for %q", row.Username),
					"username", row.Username)
			}
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("users render carries contradictory authorization rows for %q (%s and %s)", row.Username, prev, row.Access),
				"username", row.Username)
		}
		seen[row.Username] = row.Access
		if row.Access == rights.AccessReadWrite || row.Access == rights.AccessReadOnly {
			grants++
		}
	}
	if grants == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"every authorization row is DENY: the instance would provision nobody with access; export nothing instead",
			"rows", fmt.Sprint(len(rows)))
	}
	face := make(UserFace, len(rows))
	copy(face, rows)
	sort.Slice(face, func(i, j int) bool { return face[i].Username < face[j].Username })
	return face, nil
}

// ViewAccess 投影一个账号在已装载用户面上的呈现(§6.1 四态;照 smb
// ViewAccess 同姿:判定全部来自面——渲染产物/观察读回的记录集——不回读
// 产品授权行,投影不重演求值):
//
//	username 命中 status=0 记录   → DENY(显式 deny;源字节:disabled 记录)
//	username 命中 status=1 记录:
//	  permissions 恰为 ["*"]       → RW
//	  permissions 恰为 {list,download} → RO
//	  其余(宿主调优的超集/子集)  → 不可映射,如实返回 unmappable=false
//	                                  (§6.1「不能无损映射的 ACL 展示高级/
//	                                  自定义」,呈现层必须上屏标注,永不
//	                                  静默折叠进产品三值)
//	username 无记录               → NONE(未授权——不在准入门内)
//
// 恰好集合匹配是刻意的:只有渲染器会发出的两个集合才能无损投影;宿主经
// 运行时改动过的权限集(多一个 token、少一个 token)按「自定义」呈现,
// 不冒充产品词。
func ViewAccess(username string, records []userRecord) (rights.DisplayPermission, bool) {
	for _, rec := range records {
		if rec.Username != username {
			continue
		}
		if rec.Status == 0 {
			return rights.DisplayDeny, true
		}
		perms := rec.Permissions["/"]
		if len(perms) == 1 && containsToken(perms, "*") {
			return rights.DisplayReadWrite, true
		}
		if len(perms) == 2 && containsToken(perms, "list") && containsToken(perms, "download") {
			return rights.DisplayReadOnly, true
		}
		return "", false // 不可映射:非渲染器词表的权限集
	}
	return rights.DisplayNone, true
}

// containsToken 是权限 token 在记录权限列表中的成员判定。
func containsToken(list []any, want string) bool {
	for _, v := range list {
		if s, ok := v.(string); ok && s == want {
			return true
		}
	}
	return false
}

// UserView 是一条用户记录的产品投影(ViewAccess 的批量形态,naslo-gdd:
// REST 观察面消费的规范投影——判定全部来自面,不回读产品授权行)。Status
// 是 wire 词(enabled/disabled,与 dump 源字节 status 同源);Access 是四态
// 词汇;Mappable=false 时 Access 为空串(宿主调优的超集/子集按「自定义」
// 呈现,不折叠进产品词,§6.1)。
type UserView struct {
	Username string
	Enabled  bool
	Access   rights.DisplayPermission
	Mappable bool
}

// ViewUsers 投影整份记录集(确定性:用户名字节序)。
func ViewUsers(records []userRecord) []UserView {
	out := make([]UserView, 0, len(records))
	for _, rec := range records {
		display, mappable := ViewAccess(rec.Username, records)
		out = append(out, UserView{
			Username: rec.Username,
			Enabled:  rec.Status == 1,
			Access:   display,
			Mappable: mappable,
		})
	}
	return out
}

// ViewUsersDump 解析读回的 dump 字节并投影用户面(naslo-gdd REST 观察面
// 的读回侧:投的是协议面在册记录,不是渲染输入)。结构不合 NAS 管理形状
// (锚缺席/未知键/损坏)= typed 422,不猜。
func ViewUsersDump(body string) ([]UserView, error) {
	var sink renderedUsers
	if _, perr := parseManaged(body, usersKeys, func(raw map[string]json.RawMessage) error {
		return decodeUsers(raw, &sink)
	}); perr != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("users dump view: the managed dump does not parse as the NAS-managed shape: %v", perr))
	}
	return ViewUsers(sink.Users), nil
}
