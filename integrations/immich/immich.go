// Package immich 是第二个 Official Integrated App(相册 Immich)的
// 专用集成(naslo-6xx.5,docs/integrated-apps/immich.md §6.1–§6.15)。
//
// # 层位裁决(沿用 naslo-6xx.4 钉死的形状,architecture.md §7 逐字:
// "Official Integrated App 使用局部专用集成代码")
//
// 本包 = 策展数据 + 应用专有知识,普通 Go 常量与纯函数,零持久化、
// 零生命周期编排、零 Service 依赖:
//   - 集成描述与 API 契约基线:本文件(§6.1;固定版本 OpenAPI 逐字,
//     实机钉死见 vertical 测试);
//   - 多服务 compose 声明:compose.go(§6.2 存储模型 + §6.3 栈;
//     server/machine-learning/redis/database 四服务,策展原文);
//   - 数据面健康门:health.go(零凭据——/api/server/ping 在固定版本
//     OpenAPI 里不设 security,凭据隔离天然成立);
//   - 实例契约探针:contract.go(§6.1/§6.3:version、config.
//     isInitialized——初始化唯一门);
//   - 初始化客户端:init.go(§6.3:admin-sign-up→login→scoped
//     api-key,权限集合逐字对固定版本 Permission 枚举钉死)。
//
// 专用动词(安装/启停/升级/卸载)在 internal/domain/apps 的 immich.go,
// 与 jellyfin.go 同纪律:控制面就是 apps 域既有机械(三段纪律、补偿、
// RowsAffected 两段式、Runtime 接缝),包内私有。一个官方集成 =
// integrations/ 下一个目录 + apps 包里一个动词文件,两者之间没有任何
// 共享接口或注册表——不镜像 jellyfin 的实现细节,只复制目录形状。
//
// # 多服务栈(§6.3;上游事实依据 immich.md §6.16,compose 形状对
// v3.2.4 上游 docker-compose.yml 逐字核对 + 本机真栈观测,lessons
// 原则 9)
//
//   - server 数据面端口 2283;ML 3003 由 server 内建默认 URL 发现;
//   - 服务名 database / redis / immich-machine-learning 是 server 内建
//     发现默认值的一部分(实机:零额外 DB_/REDIS_/ML_ env 连通,见
//     apps 的 immich_vertical_test),策展声明不改名;
//   - 上游 compose 对 redis/database 以 tag@digest 钉死——上游 digest
//     已核对留证(见下方常量注),策展解析面钉 tag:引擎对 name@digest
//     的本地解析要求 RepoDigest 同名在册,镜像代理分发拿不到 ghcr.io
//     名下的 digest 记录(实机验证),升级 = 本包常量整体前进。
//
// # 存储模型(§6.2:Managed 与 External 是不同产品语义,不抽象成
// 同一种 Shared Folder)
//
//   - Managed Library:server 在 /data 下自管 upload/library/thumbs/
//     encoded-video/backups 布局(§6.2.1;实机首启创建,vertical 钉)。
//     该区域不是普通 Shared Folder,Naslo 不把子目录暴露给 Files/SMB;
//   - External Library:已有 Shared Folder 原文件树只读进容器,容器
//     路径 /naslo/photos/external/<shared-folder-id>:ro(§6.2.2);
//     owner 是 Immich 用户,与文件 ACL 无关——创建图库是 §6.12 的
//     library 控制面,不在 compose 声明里。
//
// # 权限姿态(§7"普通应用默认只获得必要的数据访问")
//
// 策展 compose 不含 privileged、host 网络、设备透传、docker socket;
// External Library 一律 :ro。数据库口令是唯一注入凭据:${IMMICH_DB_
// PASSWORD:?} 必需插值,字符集钉上游 .env 明示文法(A-Za-z0-9,即双
// 引号 YAML 标量与容器 env 的注入面),值由安装动词生成并写成 0600
// .env——不进 compose 字节。宿主发布端口 ${IMMICH_PORT} 插值,声明不
// 兜底默认值。
//
// 容器身份(与 jellyfin 的实机结论相反,lessons 原则 9):Immich 镜像
// 不支持声明式 --user——user: "1000:1000" 下 server/microservices 实机
// 崩溃退出(kysely 连接错 + worker exited 1);策展声明不以 user: 承载
// 身份,数据面属主即镜像事实(server 系目录 uid 0,database 系 uid 999
// postgres)。"删除数据单独确认"(DeleteData)对 Immich 数据面的落地
// 需要特权清理路径,属装配/传输面的职责(见 vertical 测试的 purge 清
// 理腿),本包如实记录该事实、不发明伪装。
package immich

// 集成描述(策展数据;传输面据此给统一界面供给"连接信息")。
const (
	// ID 是集成 slug(条目文法兼容:[a-z0-9][a-z0-9-]*)。
	ID = "immich"
	// DisplayName 是统一界面的展示名。
	DisplayName = "Immich"
	// ContractVersion 是已核对并实机验收的 API 契约基线(§6.1;
	// backend_contract_mismatch 的判定基准,README §9)。未知版本不能
	// 仅因健康端点成功就标记兼容(README §10.1)。
	ContractVersion = "3.2.4"
	// Image 是策展 server 镜像(固定版本,不是浮动 tag;升级 = 策展
	// 更新 + 升级动词收敛,§7 QNA F13)。
	Image = "ghcr.io/immich-app/immich-server:v3.2.4"
	// MLImage / DatabaseImage / RedisImage 是栈内其余三服务的策展镜像。
	// 上游 v3.2.4 compose 对 redis/database 以 tag@digest 钉死,上游
	// digest 已核对并留证(valkey:9@sha256:70739f85ad2ee01a726a965584a
	// 0f94895f01b0c60b3cc8b0aeef11eaa6888cf;postgres:14-vectorchord0.4.
	// 3-pgvectors0.2.0@sha256:bcf63357191b76a916ae5eb93464d65c07511da41
	// e3bf7a8416db519b40b1c23)——但引擎对 name@digest 的本地解析要求
	// RepoDigest 同名在册,经镜像代理分发的部署拿不到 ghcr.io 名下的
	// digest 记录,compose up 会退化为对 ghcr.io 的强拉(实机验证:本
	// 机 RepoDigest 只记镜像代理名,digest 引用 inspect 不中)。策展声
	// 明钉 tag(固定、不浮动:升级 = 常量前进),digest 是上游核对事实,
	// 不进解析面。
	MLImage       = "ghcr.io/immich-app/immich-machine-learning:v3.2.4"
	DatabaseImage = "ghcr.io/immich-app/postgres:14-vectorchord0.4.3-pgvectors0.2.0"
	RedisImage    = "docker.io/valkey/valkey:9"
	// ContainerHTTPPort 是 server 容器内监听的 HTTP 端口(上游固定
	// 2283;策展事实,不是参数)。
	ContainerHTTPPort = 2283
	// EnvHostPort / EnvDBPassword 是插值变量名(compose 原生 ${VAR};
	// 值由安装/升级动词写成 compose 同目录 .env,声明不兜底默认值:
	// 端口与数据库口令必有 .env,没有它 up 必不成)。
	EnvHostPort   = "IMMICH_PORT"
	EnvDBPassword = "IMMICH_DB_PASSWORD"
	// 访问入口形状(scheme+path 固定,port = 宿主发布端口,由调用方
	// 持有)。
	EntryScheme = "http"
	EntryPath   = "/"
)

// 认证层词汇(实机钉死,apps 的 immich_vertical_test 在案):
//   - 用户 session(§6.1/§6.5)走 Authorization: Bearer <accessToken>;
//   - 管理 API key 的线上形态不是 Bearer——key secret 走 x-api-key 头
//     (同 secret 用 Bearer 实机 401,x-api-key 200;OpenAPI 的 api_key
//     security scheme 的线上名字即此),权限不足是 403 "Missing required
//     permission: <perm>"。
const (
	SessionAuthScheme = "Bearer"
	APIKeyHeaderName  = "x-api-key"
)

// compose 服务名(server 对数据库/缓存/ML 的内建发现默认值指向这些
// 名字——策展声明与上游一致,不发明别名;实机钉死见 apps 的
// immich_vertical_test)。
const (
	ServiceServer   = "immich-server"
	ServiceML       = "immich-machine-learning"
	ServiceDatabase = "database"
	ServiceRedis    = "redis"
)

// 数据库策展事实(上游 v3.2.4 compose 逐字;POSTGRES_USER/DB 与 server
// 内建默认一致,故不进插值面——可证的常量不做参数)。
const (
	DatabaseUser = "postgres"
	DatabaseName = "immich"
	DatabasePort = 5432
	RedisPort    = 6379
	MLHTTPPort   = 3003
	// ExternalRoot 是 §6.2.2 容器内 External Library 挂载根。
	ExternalRoot = "/naslo/photos/external"
)

// §6.1 API 契约基线:全局前缀 /api;实例身份与健康探针走无需认证的
// 三个 server 端点(固定版本 OpenAPI 不设 security;实机钉死见
// vertical)。PingOK 是 ServerPingResponse.res 的唯一健康体词。
const (
	APIPrefix   = "/api"
	PingPath    = "/api/server/ping"
	VersionPath = "/api/server/version"
	ConfigPath  = "/api/server/config"
	PingOK      = "pong"
)

// ManagedLayout 是 §6.2.1 app-private 布局的目录词汇(server 首启在
// /data 下自建;实机钉死,apps 的 immich_vertical_test 观测在案:五目录
// 之外 server 还自建 profile/,且每目录落 .immich 标记文件——server 以
// 标记声明所有权,同为 server 代管,同一纪律)。Naslo 不预创建、不暴
// 露、不代管——该区域由 Immich 管理文件布局,与 database/model-cache
// 两个宿主面一起住在应用自有数据目录里。
var ManagedLayout = []string{"upload", "library", "thumbs", "encoded-video", "backups"}

// Mapping 是本集成声明的一张存储映射(策展数据;realization 在
// compose.go)。与 jellyfin 的差异只有一列:多服务栈里每张映射属于
// 一个 compose 服务。
type Mapping struct {
	// Service 是映射落点的 compose 服务名。
	Service string
	// Name 是映射的策展名。
	Name string
	// Target 是容器内挂载点。
	Target string
	// ReadOnly 声明挂载面(本集成的应用自有数据面恒可写;External
	// Library 不走 Mapping,见 ExternalLibrary)。
	ReadOnly bool
}

// Mappings 返回本集成的存储映射声明(§6.2)。data 是 §6.2.1 的
// app-private 区域整体(Managed Library 布局由 server 自管);database
// 是数据库数据面(上游明示:网络文件系统不支持作数据库存储——挂应用
// 自有数据目录下的宿主本地路径);model-cache 是 ML 模型缓存(上游为
// named volume,Naslo 改宿主绑定,使 DeleteData 的"删除数据单独确认"
// 覆盖全部应用自有数据面,不留匿名卷)。
func Mappings() []Mapping {
	return []Mapping{
		{Service: ServiceServer, Name: "data", Target: "/data"},
		{Service: ServiceDatabase, Name: "database", Target: "/var/lib/postgresql/data"},
		{Service: ServiceML, Name: "model-cache", Target: "/cache"},
	}
}

// ExternalLibrary 是一张 §6.2.2 的 External Library 只读挂载声明:
// 已有 Shared Folder 的宿主原目录按其稳定 ID 挂进容器,原文件树不动。
// owner/相册/人物等应用语义由 Immich 管(§6.12 library 控制面),与
// 文件 ACL 无关。
type ExternalLibrary struct {
	// FolderID 是 Naslo Shared Folder 的稳定 ID(进容器路径段,只收
	// 文法安全的 ID;准入见 compose.go)。
	FolderID string
	// HostDir 是该 Shared Folder 的宿主绝对路径(原文件树;恒 :ro)。
	HostDir string
}

// ExternalTarget 返回一张 External Library 在容器内的挂载点(§6.2.2:
// /naslo/photos/external/<shared-folder-id>)。
func ExternalTarget(folderID string) string {
	return ExternalRoot + "/" + folderID
}
