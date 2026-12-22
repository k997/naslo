package migrations

// v20:App catalog 源(naslo-6xx.3,architecture.md §7:"App Store 使用
// Compose 与薄元数据,官方与第三方源在同一界面展示来源")。
//
// app_catalog_sources 只落**源**(用户信任的目录订阅):一个源是一个
// URL,目录条目(thin metadata:图标/描述/默认参数 + compose 原文)存在
// 源头上,拉取时解析、不落库——条目不是产品事实,源才是(用户选择信任
// 谁),卸载重装也不缓存条目,每次向导现拉(诚实:源头改了就是改了)。
//   - id:稳定产品身份(ids.NewUID("appsrc-"));
//   - name:展示名;
//   - kind:Official|ThirdParty——**来源标注(provenance),不是认证
//     等级**(§7 逐字"不发明 Verified/Community 认证等级")。Official
//     只能由系统侧装配(官方目录地址属装配/6xx.4 的事实);经用户 API
//     添加的源一律 ThirdParty(用户添加的 URL 天然是用户自策源);
//   - url:目录索引文档地址(域层准入:https-only + 尺寸上限的最小
//     裁决——§7 没有 URL 白名单裁决;见 internal/domain/apps/catalog.go
//     头注)。UNIQUE:同一 URL 至多订阅一次,重复订阅是确定性冲突;
//   - created_at:定宽 30 字符 jsonx UTC。
//
// 源没有生命周期状态列:移除订阅即删行(RowsAffected 两段式,零行是
// typed NOT_FOUND);已从该源安装的应用行在 apps 表,不受移除订阅影响
// (安装完成后应用是独立产品记录,compose 文件已托管落盘)。
//
// 号段:v015 backup / v016 sync / v017 apps / v018 trash(并行流 d9x.6
// 在写)/ v019 restore(并行流在写)已占,本步取 v020——合并前 18/19
// 未落位时 migrations 链连续性测试(TestChainContinuous)会红,属并行
// 流在途状态,不是本步缺陷。
//
// 单表、无跨表外键(骨架纪律:生命周期由领域自管)。
const catalogSourcesV20 = `CREATE TABLE app_catalog_sources (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('Official','ThirdParty')),
	url TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
)`

func init() {
	register(Migration{Version: 20, SQL: catalogSourcesV20})
}
