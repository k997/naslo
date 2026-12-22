package migrations

// v81:ONLYOFFICE Document Server 外部实例连接的登记行(naslo-wsgw7;
// internal/integrations/onlyoffice/store.go 是唯一消费方)。
//
// 为什么独立表、不进既有表(v025 同一论证形态):
//   - 不进 jellyfin_instances / immich_instances:一个官方集成 = 一个
//     目录、一张协调表(README §12);ONLYOFFICE 的协调事实(基址、
//     回环基址、JWT 共享密钥的密封引用)与媒体集成的实例身份/凭据
//     词汇不同构;
//   - 不进 v004 secret_blobs:这里只存密封引用(ref 字符串),不是
//     密封材料本身;
//   - DS 独立部署(不经 Manager 编排,操作员自建)→ 没有 apps 行,
//     本表是唯一事实源,与 jellyfin/immich 的 connect-existing 路径
//     (a) 同形:app_instance_uid 取集成定值,「恰好一个实例」由主键
//     结构性保证。
//
// 表契约:
//   - app_instance_uid:定值行键('app-onlyoffice-external'),重复/
//     并发连接收敛到同一行(PutInstance 主键 upsert);
//   - base_url 是 DS 基址(浏览器与 Naslo 出站都打它);callback_base_url
//     是 DS→Naslo 方向的 Naslo 基址(空 = 会话期按请求 Host 推导);
//   - jwt_secret_ref 是 JWT 共享密钥的密封引用(v004 secret_blobs 的
//     裸列引用,与 jellyfin_instances 的 *_secret_ref 同形);
//   - backend_version / supported_contract 是连接时实测钉住的版本与
//     已验收契约标识;
//   - 时间列定宽 30 字符 jsonx UTC(全库规范形态)。
//
// 号段:核实链尾(migrations/ 目录 v080 为最后一份)后取 v081;若与
// 并行票撞号,引擎 register 拒重复号(v036 教训),改取下一空号。
const onlyofficeInstancesV81 = `
CREATE TABLE onlyoffice_instances (
	app_instance_uid   TEXT PRIMARY KEY,
	base_url           TEXT NOT NULL,
	callback_base_url  TEXT NOT NULL,
	jwt_secret_ref     TEXT NOT NULL,
	backend_version    TEXT NOT NULL,
	supported_contract TEXT NOT NULL,
	created_at         TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at         TEXT NOT NULL CHECK (length(updated_at) = 30)
)
`

func init() {
	register(Migration{
		Version: 81,
		SQL:     onlyofficeInstancesV81,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master
			WHERE type = 'table' AND name = 'onlyoffice_instances')`,
	})
}
