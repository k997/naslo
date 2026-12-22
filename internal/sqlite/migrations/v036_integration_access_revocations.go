package migrations

// v36:官方应用「撤销使用权」的持久事实(naslo-6xx.9;README §4.3 逐字:
// "取消应用使用权:关闭该主体对该应用的入口,并同步后端策略;不等于删除
// 后端用户";§1:"停止管理、撤销用户访问、卸载应用和销毁数据是四种独立
// 操作,不互相隐含")。
//
// 为什么是两张集成自有表、不进既有表(v25/v31 同一论证形态):
//   - 不进 v017 apps:应用行只有实例级生命周期(Active/Uninstalled),
//     没有主体维度的状态列;使用权撤销是 (app_instance, principal) 事实,
//     写进应用行要么加列要么另开 JSON,都把主体事实塞进实例行;
//   - 不进 v003 principals:这是"主体 × 应用"的授权事实,不是主体自身
//     属性(与 group_members 的"外部引用"同性质,不是随主体存亡的行);
//   - 不共享一张表:两个官方集成不共享协调面(v25 jellyfin_* 与 v31
//     immich_* 分族的既有裁决;README §12:一个官方集成 = 一个目录)。
//     各集成包只读写自己的族,入口门(sessionContextOf/EstablishSession)
//     各自查各自的表,依赖方向不变。
//
// 表契约(两表同构):
//   - (app_instance_uid, principal_uid) 主键:撤销一次是一条事实,重复
//     撤销幂等覆盖 revoked_at(撤销不是可重复授予,但重复执行不报错——
//     会话清理腿每次都要能重跑);
//   - revoked_at 定宽 30 字符 jsonx UTC(全库规范形态);
//   - 后端用户映射行不动、上游用户不删:撤销只关门,不删人(§4.3 逐字
//     "不等于删除后端用户";用户禁用同理,immich.md §6.5"禁止用删除
//     Immich 用户实现停用")。
//
// 号段:两次撞号实况(与 v031 头注同一教训的再次兑现):首次核实链尾
// v034 后取 v035,与并行票相撞(出现两份 v035,引擎 register 拒重复号);
// 改取 v036。这是号段分配的实况记录,不回改历史结论。
const integrationAccessRevocationsV36 = `
CREATE TABLE jellyfin_access_revocations (
	app_instance_uid TEXT NOT NULL,
	principal_uid    TEXT NOT NULL,
	revoked_at       TEXT NOT NULL CHECK (length(revoked_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
)
` + `;CREATE TABLE immich_access_revocations (
	app_instance_uid TEXT NOT NULL,
	principal_uid    TEXT NOT NULL,
	revoked_at       TEXT NOT NULL CHECK (length(revoked_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
)`

func init() {
	register(Migration{Version: 36, SQL: integrationAccessRevocationsV36})
}
