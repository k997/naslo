package migrations

// v79: 集成实例行的可达基址列(naslo-27se,GAP-01)——
// jellyfin_instances / immich_instances 两表加 base_url(TEXT NOT NULL
// DEFAULT '')。
//
// 为什么需要这一列(裁决原文见 naslo-27se NOTES):实例行的唯一写者
// InitializeInstance 的 Service 在 Core 进程装配,读者也全在 Core
// (capabilities 探针、media/photos 运行时、appsource 备份投影);但官方
// 应用的安装编排在 Manager(§7 部署职责),Manager 装的官方应用其 compose
// env 在 Manager 数据目录(生产 /var/lib/naslo-manager),Core 的 BaseURL
// 解析器读 Core DataDir/apps-compose 看不见——现行装配即便有人调
// Install* 也端到端不通。实例行登记发布基址后,解析优先级为:实例行
// base_url 非空 → 实例行;为空 → 既有 compose env 解析器(harness 路径
// 的兜底不变)。
//
// 默认空串 = 存量行与 harness 路径零影响:升级不改写任何现存实例的寻
// 址事实(空 = 回落既有解析器,行为逐字节不变)。

const integrationInstanceBaseURLV79 = `
ALTER TABLE jellyfin_instances ADD COLUMN base_url TEXT NOT NULL DEFAULT '';
ALTER TABLE immich_instances ADD COLUMN base_url TEXT NOT NULL DEFAULT '';`

func init() {
	register(Migration{Version: 79, SQL: integrationInstanceBaseURLV79,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('jellyfin_instances') WHERE name = 'base_url')
AND EXISTS(SELECT 1 FROM pragma_table_info('immich_instances') WHERE name = 'base_url')`})
}
