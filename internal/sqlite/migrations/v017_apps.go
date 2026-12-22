package migrations

// v17:apps 域(naslo-6xx.2,architecture.md §7)。两张表逐列对应 §7 的
// 分离:"应用管理以产品应用为单位,不把每个容器当成应用"。
//
// apps 是产品应用薄记录——身份 + 类别 + 生命周期 + 外部事实基线:
//   - id:NAS 稳定产品身份(ids.NewUID("app-"),服务端生成、从不复用)。
//     容器 compose 项目名由 provider 从该 UID 确定性派生(internal/
//     providers/container/naming.go:sha256("naslo:container:v1\n"+appID)),
//     与显示名分离——名字复用不残留引擎侧身份(与共享墓碑保名的裁决
//     相反:app 名没有协议会话残留,见下);
//   - name:产品显示名。唯一性只约束 Active 行(partial UNIQUE INDEX)——
//     卸载后名字释放,重装同名成立;Uninstalled 行保留全部数据引用
//     (data_dir、compose_path),供"删除数据单独确认"与重装重挂引用;
//   - kind:Generic|Official|ExternalCompose(票面三类)。Generic=用户
//     安装的 compose 应用(compose 文件由 NAS 托管布局落盘);
//     Official=官方集成 App(局部专用集成代码,通用安装路径拒绝之,
//     首个样例属 naslo-6xx.4);ExternalCompose=已有 compose 导入
//     (不转换:compose_path 指向用户原文件,NAS 从不复制/改写);
//   - status:Active|Uninstalled。Uninstalled 是"停止管理、数据保留"
//     的记录态(卸载默认保留数据,§7);没有第三态——运行/停止是
//     provider 读回观察,不落库为状态词;数据是否已销毁由
//     data_destroyed_at 事实列表达,不坍缩进 status;
//   - compose_path:compose 文件绝对路径(Generic=托管布局内路径;
//     ExternalCompose=用户原路径;Official=”——集成代码自有面);
//   - compose_fingerprint:compose 内容 sha256 基线(安装/导入/确认时
//     记录)。外部变化检测 = 现算指纹与基线比对(变化 Clean/Changed/
//     Missing 呈现,不落库成第三状态,§3.2 storage 同款);§7"保留
//     原文件和外部修改;无 desired-state 自动回写"——重置基线是显式
//     的用户确认动作(AcknowledgeCompose);
//   - data_dir / custom_data_dir / data_destroyed_at:应用自有数据目录
//     绝对路径、是否用户自定义路径(默认布局可换为已有路径,§7)、
//     数据销毁时刻(”=保留)。DeleteData 只销毁记录的 data_dir 本体;
//     volume 映射指向的 Storage Space/SharedFolder 数据不是应用自有
//     数据,不随 DeleteData 销毁(删除资源≠删除数据,lessons 原则 8);
//   - entity_version:乐观并发计数器(§4.3),初值 1,CAS 前进;
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(lessons §4)。
//
// app_volumes 是 volume 映射声明层(§7"用户选择空间/Shared Folder 作为
// 数据映射"):target=容器内挂载点(绝对路径),ref_kind=Space|Folder,
// ref_uid=被引用产品行的裸列引用(无跨表外键,存在性由领域写路径校验:
// Space 查 storage_spaces 行存在,Folder 还要求 status='Active'——映射
// 到墓碑共享是悬空引用),ref_path=空间内规范化相对路径(Space 时可空
// =整空间;Folder 时恒空,共享行本身就是路径)。UNIQUE(app_id,target):
// 同一应用同一容器挂载点至多一条映射,重复挂接是确定性冲突。NAS 不解析
// compose 文件(§7 最小面,providers/container 裁决)——映射表是产品层
// 声明,与 compose 文件内容的一致性由用户/装配保证,不由本层自动核验。
//
// 两表都不建跨表外键(骨架纪律:单表、生命周期由领域自管);卸载/删除
// 数据不移除 volume 行与 compose 文件——记录与盘面是两类事实。
const appsV17 = `CREATE TABLE apps (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('Generic','Official','ExternalCompose')),
	status TEXT NOT NULL CHECK (status IN ('Active','Uninstalled')),
	compose_path TEXT NOT NULL DEFAULT '',
	compose_fingerprint TEXT NOT NULL DEFAULT '',
	data_dir TEXT NOT NULL DEFAULT '',
	custom_data_dir INTEGER NOT NULL CHECK (custom_data_dir IN (0,1)),
	data_destroyed_at TEXT NOT NULL DEFAULT '' CHECK (data_destroyed_at = '' OR length(data_destroyed_at) = 30),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX apps_active_name ON apps (name) WHERE status = 'Active';
CREATE TABLE app_volumes (
	id TEXT PRIMARY KEY,
	app_id TEXT NOT NULL,
	target TEXT NOT NULL,
	ref_kind TEXT NOT NULL CHECK (ref_kind IN ('Space','Folder')),
	ref_uid TEXT NOT NULL,
	ref_path TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	UNIQUE (app_id, target)
)`

func init() {
	register(Migration{Version: 17, SQL: appsV17})
}
