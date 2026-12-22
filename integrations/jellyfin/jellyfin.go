// Package jellyfin 是首个 Official Integrated App(媒体服务器 Jellyfin)的
// 专用集成(naslo-6xx.4,architecture.md §7)。
//
// # 层位裁决(§7 逐字:"Official Integrated App 使用局部专用集成代码")
//
// 本包 = 策展数据 + 应用专有知识,普通 Go 常量与纯函数,零持久化、
// 零生命周期编排、零 Service 依赖:
//   - 集成描述:本文件的身份与入口常量(§7"统一界面……Core 返回连接
//     信息";传输面用请求 host + Entry* 组装入口 URL,域不猜主机名,
//     与 catalog 的 CatalogEntryPoint 同一纪律);
//   - 默认 compose 声明:compose.go(策展原文,由 Mappings 驱动生成,
//     不发明编排语言);
//   - 健康探针契约:health.go(数据面直连,§7 QNA G:"Web/Mobile 可
//     直接调用 Official Integrated App 的 data-plane / app-specific API"
//     的 NAS 侧同款——专有 API 代码局部封装在本包,不散落 UI);
//   - 存储映射声明:Mappings()(§7 存储映射; realization 在 compose.go)。
//
// 专用动词(安装/启停/升级/卸载驱动 NAS 控制面)在 internal/domain/apps
// 的 jellyfin.go:控制面就是 apps 域既有 Install/Runtime 机械(三段纪律、
// 补偿、RowsAffected 两段式、Runtime 接缝),全部是包内私有;在包外复刻
// 这套纪律等于分叉最易错的部分。一个官方集成 = 本包一个目录 + apps 包
// 里一个动词文件;两者之间没有任何共享接口或注册表——§7"不建设统一
// Integration SDK"逐字执行,第二个官方集成出现时复制这个目录形状改数据,
// 不为本样例预建框架(QNA F10:不在只有 Immich 一个真实后端时提前建设
// 通用 framework)。
//
// # 应用选型理由(票面:数据面可达性是首要标准)
//
//   - Jellyfin 数据面有无需认证的 HTTP 健康端点(GET /health),凭据
//     隔离天然成立(§7"NAS 登录凭据不能直接转交应用"——探针零凭据);
//     单容器 compose 部署,Immich 依赖 postgres/ml 多服务栈,不做首样例。
//   - 契约已实机钉死(lessons 原则 9,本机 jellyfin/jellyfin:latest 真
//     容器观测):启动期 /health 回 200 + "Degraded" 或 "Jellyfin Server
//     is loading. Please try again shortly.",就绪后 200 + "Healthy"——
//     "200 即健康"是错的,health.go 按体词逐字判定,不折算。
//
// # 与 catalog 的关系(OriginSystem 接缝处置)
//
// 本集成不注册 catalog 源:官方集成的分发面是集成代码 + NAS 升级通道,
// 不是 compose 目录订阅;CatalogInstallSpec 走向导安装、产物恒为 Generic
// (catalog.go InstallFromCatalog),Official 不经该路径。apps.Catalog 的
// OriginSystem 接缝留给"官方 Generic compose 源"的装配事实;App Store
// 呈现面按 QNA F1(同一界面标注来源)由传输面合并 catalog 源与集成描述
// 两个事实,域层不为此发明统一注册表。
//
// # 权限姿态(§7"普通应用默认只获得必要的数据访问")
//
// 策展 compose 不含 privileged、host 网络、设备透传、docker socket 或
// 范围外宿主路径;媒体库只读挂载(§5.5:每个被选择的 Shared Folder 一
// 张 MediaMount,恒 :ro,容器内路径 MediaTarget 纯派生)。
//
// 容器身份是实测钉出来的权限事实(lessons 原则 9/1):镜像缺省以容器内
// root 运行,把 root 属主文件写进挂载的应用自有数据目录——NAS 进程从此
// 无法删除(DeleteData 的"删除数据单独确认"落空)也无法备份(App-aware
// backup 落空)。因此策展声明以 ${JELLYFIN_USER:?}(必需插值)承载容器
// 身份,值由安装动词写成 .env;身份的来源是调用方的显式声明(NAS 身份/
// 权限面出现之前由装配决定,§7 QNA F8:能力多一分都要显式授权),本包
// 只钉形状(ValidateUser:数字 uid[:gid])不发明来源。Jellyfin 镜像对
// --user 完全支持(实机:1000:1000 启动健康,文件属主即声明身份)。
package jellyfin

// 集成描述(策展数据;传输面据此给统一界面供给"连接信息")。
const (
	// ID 是集成slug(条目文法兼容:[a-z0-9][a-z0-9-]*)。
	ID = "jellyfin"
	// DisplayName 是统一界面的展示名。
	DisplayName = "Jellyfin"
	// Image 是策展镜像引用。升级 = 策展更新(换本常量 + 升级动词收敛),
	// 不是用户可传的开放参数(§7 QNA F13:升级规则官方维护)。
	//
	// 版本钉(naslo-6xx.6,README §10.1"实际支持必须由固定镜像通过契约
	// 与真实数据面测试后登记"):固定 tag 12.1.0 = 本机真容器实测的
	// ServerVersion(镜像 ID 6370ab0005b4 逐字报告 12.1.0,证据
	// GET /System/Info/Public);集成运行时 ProbeInstance 再断言版本
	// 前缀 12.1(internal/integrations/jellyfin 的 fail-closed 兜底:
	// 内容不符的 tag 一律 typed UNSUPPORTED)。注:本机到 hub.docker.com
	// 直连被重置,tag 的上游可拉取性无法在本机在线验源;安装/升级动词
	// 在真实部署环境的拉取结果即为该项验证,拉取失败是可见错误而非静
	// 默错版本。
	Image = "jellyfin/jellyfin:12.1.0"
	// ContainerHTTPPort 是应用容器内监听的 HTTP 端口(Jellyfin 固定
	// 8096;策展事实,不是参数)。
	ContainerHTTPPort = 8096
	// EnvHostPort / EnvUser 是宿主发布端口与容器身份的插值变量名
	// (compose 原生 ${VAR},值由安装/升级动词写成 compose 同目录 .env
	// ——6xx.3 的注入裁决,默认值不在此兜底:端口与身份必有 .env,声明
	// 不猜;身份用 :? 必需语法,缺 .env 这条 up 必不成)。
	EnvHostPort = "JELLYFIN_PORT"
	EnvUser     = "JELLYFIN_USER"
	// 访问入口形状(§7"Core 返回连接信息";scheme+path 固定,port =
	// 宿主发布端口,由调用方持有)。
	EntryScheme = "http"
	EntryPath   = "/"
)

// HealthPath / HealthOK 是健康探针契约(实机钉死,见包注释):
// GET <base>/health 就绪时答 HTTP 200 且体词恰为 "Healthy";其余任何
// 200 体词(Degraded/loading)都是"未就绪"的诚实事实,不折算。
const (
	HealthPath = "/health"
	HealthOK   = "Healthy"
)

// Mapping 是本集成声明的一张固定存储映射(策展数据;realization 在
// compose.go)。媒体面不在其中:§5.5 的挂载面按 Shared Folder 逐个声明
// (MediaMount),不是单一固定映射。
type Mapping struct {
	// Name 是映射的策展名。
	Name string
	// Target 是容器内挂载点。
	Target string
	// ReadOnly 声明挂载面(config/cache 是应用自有数据面,应用要写)。
	ReadOnly bool
}

// Mappings 返回本集成的固定存储映射声明(§7 存储映射)。config/cache
// 挂到应用自有数据目录(Install 时创建、apps 行记录 data_dir,删除数据
// 单独确认的语义覆盖整个目录)。媒体面(§5.5)是按 Shared Folder 逐个
// 的只读挂载,由 MediaMount 声明、MediaTarget 派生容器内路径。
func Mappings() []Mapping {
	return []Mapping{
		{Name: "config", Target: "/config"},
		{Name: "cache", Target: "/cache"},
	}
}

// MediaRoot 是 §5.5 容器内媒体挂载根(Jellyfin 只看到稳定、受控的挂载
// 路径;契约示例逐字:/naslo/media/sf_movies)。
const MediaRoot = "/naslo/media"

// MediaTarget 返回一个 Naslo Shared Folder 在容器内的受控挂载路径(§5.5
// 示例逐字:sf_movies → /naslo/media/sf_movies)。路径是 ID 的纯派生:
// 策展 compose 的挂载点与库创建的 paths 参数由同一函数产出,两侧永不漂
// 移(immich ExternalTarget 同款先例)。
func MediaTarget(sharedFolderID string) string {
	return MediaRoot + "/" + sharedFolderID
}

// MediaMount 是一张 §5.5 媒体挂载声明:一个 Naslo Shared Folder 的宿主
// 原目录按其稳定 ID 挂进容器(默认只读——媒体文件的删除、移动和 ACL
// 管理由 Files/Shared Folder 负责,§5.5 逐字;写授权面未由产品裁决,
// 策展面不开放)。文法与去重在 Compose 渲染处执行(同 immich 先例)。
type MediaMount struct {
	// SharedFolderID 是 Naslo Shared Folder 的稳定 ID(进容器路径段)。
	SharedFolderID string
	// HostPath 是该 Shared Folder 的宿主绝对路径(原文件树;恒 :ro)。
	HostPath string
}
