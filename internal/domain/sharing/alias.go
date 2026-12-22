// 别名域事实(naslo-f7k.1):重叠判断的"同一真实 backing"事实源。自旧仓
// Nexora internal/domains/sharing/sharing.go 的 StorageAliasFacts 端口
// (NX-0144,overlap_alias_test.go)按 naslo 词汇移植:重叠检测扩展到同一
// 真实 backing 的别名域——同一块盘两个挂载点/符号链接指向同一 backing 时,
// 不同路径字符串或不同 Storage UID 不能绕过共同冲突域(docs/lessons/
// sharing-apps.md §1;architecture.md §5.2)。
//
// 事实源是控制库直读(v005 space_bindings 的强字段做 anchor 匹配)。旧仓
// 的端口注入缝在 naslo 零生产消费者,SQL 直读是唯一活实现,已收口为包内
// 直调(naslo-ccg.a);强字段之外的别名证据(旧仓 storage_aliases 导入链接
// 腿)在 naslo v1 没有落库面,出现真实需求时随需求重新立缝(纪律 10)。
// 一切错误 fail closed——事实不可得时准入拒绝,绝不按收窄的单行域判重叠。
package sharing

import (
	"context"

	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// sameBackingTx returns every Storage Space uid that names the same real
// backing as spaceUID, inside the caller's transaction (one consistent
// snapshot for the overlap read). 与旧仓 StorageAliasFacts 同契约:结果
// 始终包含 spaceUID 本身,即使实现有疏漏;调用方对错误 fail closed
// (shared_folders.go 的准入:判不了就拒,绝不收窄成单 uid 比较)。
//
// 实现直读控制库的 space_bindings(v005),存储域记录的强身份字段:两个
// 空间行的 binding 携带同一非空强字段(fs_uuid、wwn 或 serial)即被记录
// 为同一真实 backing——"同一块盘两个挂载点"的落库形态:两条 space_bindings
// 行共享同一 fs_uuid。一跳闭包,不递归:与旧仓同理,强字段相同的行已经由
// 存储域判为同一对象;再加一跳只会重导出 anchor 已匹配的旧行(旧仓 import
// gate 的 NATIVE_IDENTITY_CLASH 单绑定纪律在本仓由 space_bindings 的
// space_id UNIQUE 承担:一个空间同一时刻至多一条绑定)。
// 强字段为空的 binding 不与任何行匹配(空串是"未记录",不是通配)。
func sameBackingTx(ctx context.Context, q sqlite.Querier, spaceUID string) ([]string, error) {
	return opdb.New(sqlite.ReadOnly{Querier: q}).ListSharingSameBackingSpaceIDs(ctx, spaceUID)
}

// containsUID reports membership in a uid slice.
func containsUID(uids []string, uid string) bool {
	for _, u := range uids {
		if u == uid {
			return true
		}
	}
	return false
}
