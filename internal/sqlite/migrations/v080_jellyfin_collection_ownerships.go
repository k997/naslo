package migrations

// v80:Jellyfin collection(BoxSet)属主登记(naslo-au18;internal/
// integrations/jellyfin/store.go 是唯一消费方)。
//
// 为什么独立表、不进既有表(v025/v036 同一论证形态):
//   - collection 写动词因上游普通用户 403 全走管理 key(playlist.go 实测
//     钉死),上游对管理 key 请求不做属主校验;Jellyfin 12.1 BoxSet 无
//     创建者面可读(对照:Immich album members 暴露 owner 角色)——属主
//     事实只能由 naslo 在 CreateCollection 时自己登记;
//   - 不进 jellyfin_user_mappings:那是 principal→backend_user 的稳定
//     映射,一行一主体;合集属主是 (app_instance, collection) 维度的
//     事实,塞进映射行要么加列要么错接主体;
//   - 不进 jellyfin_library_bindings:那是资源绑定(Shared Folder ↔ 库)。
//
// 表契约:
//   - (app_instance_uid, collection_id) 主键:一个合集一个属主
//     (backend_user_id,经映射表关联主体;名字不是关联键,§3);
//   - 行由 MediaCreateCollection 写入、MediaDeleteCollection 收口后随删
//     (幂等);行缺席 = 未经 naslo 创建(上游原生 BoxSet/外部创建),
//     collection 写动词 fail-closed typed 拒绝(naslo-au18 属主门);
//   - updated_at 定宽 30 字符 jsonx UTC(全库规范形态,v024 同形)。
//
// 号段:核实链尾(migrations/ 目录 v079 为最后一份)后取 v080;若与并行
// 票撞号,引擎 register 拒重复号(v036 头注两次撞号的既有教训),改取
// 下一空号。
const jellyfinCollectionOwnershipsV80 = `
CREATE TABLE jellyfin_collection_ownerships (
	app_instance_uid TEXT NOT NULL,
	collection_id    TEXT NOT NULL,
	backend_user_id  TEXT NOT NULL,
	updated_at       TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, collection_id)
)
`

func init() {
	register(Migration{Version: 80, SQL: jellyfinCollectionOwnershipsV80})
}
