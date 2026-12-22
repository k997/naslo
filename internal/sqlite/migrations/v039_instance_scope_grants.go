package migrations

// v39:instance_scope_grants 表——实例级范围授权的持久化(naslo-a6m;
// naslo-lim.2 收尾;architecture.md §4.1,用户 2026-10-07 裁决)。
//
// 裁决:范围授权(SharedConfig/SharedUsers/Process)是**绑定稳定实例身份
// 的实例级管理委托,持久化保存**——此前授权面是进程内事实(重启清零),
// 本表把它换成表背书;授权行绑定登记面铸造的稳定实例 ID(pin-*,指纹
// v2 判据下铸造先于指纹计算,同一路径重建得到新 UID,不与旧授权同键)。
//
// 列形状:
//   - instance_uid:provider_instances.id 同形的稳定实例 ID(CHECK 钉
//     pin-* + 26 字符;与登记行同判据,走样 = 授权静默分裂);
//   - scope:三种实例动作面的封闭词汇 CHECK(SharedConfig/SharedUsers/
//     Process;词汇单点在 internal/providers/instance,DDL 只钉词形);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(persistence.md §4)。
//
// 主键 (instance_uid, scope):一个实例对一个范围至多一行——Grant 是
// upsert(重复授予幂等,更新 updated_at),Revoke 是行删除(收回不存在
// 的范围是幂等缺席)。
//
// 无跨表外键(骨架纪律,v016 同款):登记行删除(Retire)不靠 DB 级
// cascade 清授权——退场清理是登记面的显式动作(instance.Retire 同一写
// 事务删授权行,§4.1「实例退场时拒绝动作并清理旧授权」),不是存储
// 引擎的隐式副产物;身份争执落 Disputed 的清理同理(instance 包内同一
// 写事务)。孤儿授权行(登记行缺席)不可被任何动作到达——动作面前置
// 登记存在性(Resolve NOT_FOUND),fail-closed。
//
// 旧内存授权不迁入本表(裁决④):升级路径零数据写入,迁移后从零授权
// 开始——重启即有的授权是「默记」,正是被裁撤的语义。
//
// 无 down:迁移链是 append-only 的(v001 起),回退 = 整库恢复,不是
// 反向 DDL。
//
// 号段:本步开工前重查链尾为 v038(sync_endpoints),取 v039。
const instanceScopeGrantsV39 = `
CREATE TABLE instance_scope_grants (
	instance_uid TEXT NOT NULL CHECK (instance_uid GLOB 'pin-*' AND length(instance_uid) = 26),
	scope        TEXT NOT NULL CHECK (scope IN ('SharedConfig','SharedUsers','Process')),
	created_at   TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at   TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (instance_uid, scope)
)`

func init() {
	register(Migration{Version: 39, SQL: instanceScopeGrantsV39})
}
