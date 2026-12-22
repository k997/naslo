# 集成应用专题：Jellyfin / Immich 深度集成

本文定义 naslo 官方影音与相册的最终产品设计和后端集成契约。Jellyfin、Immich 作为功能引擎，naslo 负责统一身份、产品界面、权限协调、存储映射、生命周期、数据保护和兼容性验证。

本文描述完整目标系统，不按实施阶段拆分或缩减功能。上游软件版本号仅表示已核对 API 契约的参考基线，不表示 naslo 产品版本。

总体应用分类、权限和数据保护边界以 [architecture.md](../architecture.md) 为准；需求来源以 [qna/README.md](../qna/README.md) 为准。

## 应用文档

集成契约按应用拆分，章节编号沿用原专题编号（5 = Jellyfin，6 = Immich），外部文档引用 §N 时以本文与对应应用文档的编号为准：

| 文档 | 应用 | 章节 |
|---|---|---|
| [jellyfin.md](jellyfin.md) | Jellyfin 影音集成 | §5.1–§5.12（含 §7.1 Media 产品 API 路由） |
| [immich.md](immich.md) | Immich 相册集成 | §6.1–§6.15（含 §7.2 Photos 产品 API 路由） |

本文保留两应用共有的设计目标、总体架构、状态模型、通用生命周期、产品 API 原则、流式网关、错误规范、兼容升级与验收标准。

## 1. 设计目标

官方影音、相册必须达到以下产品行为：

- 用户只登录 naslo，不再维护 Jellyfin/Immich 的第二套可见账号和密码。
- Web、Mobile 只访问 naslo 产品 API；后端地址、管理凭据和用户 token 不进入客户端。
- 每个 naslo 用户映射为独立后端普通用户，保留各应用自身的内容归属、收藏、观看进度、相册和分享语义。
- 管理凭据只执行初始化、用户、媒体库、备份等控制面操作，不用于读取普通用户私有内容。
- naslo 自写影音、相册界面；Jellyfin/Immich 负责媒体扫描、转码、缩略图、EXIF、人脸、OCR、搜索索引等重型能力。
- 后端数据请求经过必装 Content Core（`contentd`）的应用专用入口；该入口不是任意 URL 反向代理，也不发展为通用 Integration Framework。可选 Manager 仅负责已授权的实例部署与系统管理。
- 官方托管实例默认不向 LAN/公网暴露后端业务端口；是否可被绕过必须以真实部署测试证明。
- 所有配置、用户、库和凭据写入遵守“写后读回”；结果不明使用 UNCERTAIN，禁止盲重试。
- 停止管理、撤销用户访问、卸载应用和销毁数据是四种独立操作，不互相隐含。

## 2. 总体架构

~~~text
naslo Web / Mobile
        |
        | naslo session
        v
+------------------------+
| contentd Content Core  |
|                        |
| Media product API      |----+
| Photos product API     |    |
|                        |    |
| integrations/jellyfin  |    | management credential
| integrations/immich    |    | per-user session
|                        |    |
| secret store           |    |
| identity mapping       |    |
| Media ticket store     |    |
+------------------------+    |
        |                     |
        +----------+----------+
                   |
          private app network
                   |
          +--------+--------+
          |                 |
      Jellyfin           Immich
~~~

### 2.1 请求边界

客户端只持有 naslo 登录态。每个请求按以下顺序处理：

~~~text
解析 naslo session
→ 校验主体状态与应用使用权
→ 解析稳定后端用户映射
→ 获取或建立该 NAS session 对应的后端用户 session
→ 调用受支持的后端 API
→ 将结果转换为 naslo 产品 DTO 或受控资源流
~~~

不得接受客户端提交的后端用户 ID、后端 token 或任意 upstream URL 来决定访问主体。

### 2.2 凭据分层

| 凭据 | Jellyfin | Immich | 保存位置 | 用途 |
|---|---|---|---|---|
| 管理凭据 | Jellyfin API Key | scoped API Key | naslo secret store | 初始化后的控制面 |
| bootstrap 管理密码 | 随机管理员密码 | 随机管理员密码 | recovery secret | 仅初始化/恢复所需 |
| 普通用户后台密码 | 可设置随机密码，但正常登录不依赖 | 必须保存随机密码 | secret store | 创建用户 session |
| 普通用户 session | Quick Connect 换取的 token | /api/auth/login 返回 token | 与 naslo session 关联的密封记录 | 用户数据面 |

管理凭据和用户 session 必须使用不同用途标识、不同生命周期和不同日志脱敏规则。

## 3. 固定状态模型

naslo 只保存协调集成所需状态，不复制 Jellyfin/Immich 的业务数据库。

至少保存：

| 状态 | 说明 |
|---|---|
| app_instance_id | naslo 中的应用实例稳定 ID |
| backend_instance_id | Jellyfin ServerId 或 Immich 实例身份指纹 |
| backend_version | 已观察的上游版本 |
| management_secret_ref | 管理 API key 的密封引用 |
| bootstrap_secret_ref | 必要时保留的恢复凭据 |
| principal_uid -> backend_user_id | 稳定用户映射 |
| principal_uid -> backend_password_ref | Immich 普通用户隐藏密码；Jellyfin 仅在需要备用密码登录时使用 |
| naslo_session -> backend_session_ref | 当前设备/会话对应的后端 session |
| resource_binding | Shared Folder / Storage Space 与后端媒体库的稳定绑定 |
| mount_path | 后端实际可见的受控路径 |
| observed_config_fingerprint | 最后确认配置基线，用于 drift |
| supported_contract | 已验收的上游 API 契约标识 |

用户名、显示名、email 都不是稳定关联键。实例身份不连续时暂停旧映射，禁止按同名自动认领新实例。

## 4. 通用生命周期

### 4.1 实例连接与可选托管部署

Core 可直接连接用户已安装的 Jellyfin/Immich，并验证实例身份、版本、普通用户映射及 API 契约；连接不要求 Docker、Manager 或重建现有数据。只有用户选择由可选 Manager 新建并管理实例时，才执行以下托管部署流程：

1. 分配 app-private 配置、数据库和缓存位置。
2. 按设计挂载允许访问的 Shared Folder 或 Storage Space。
3. 建立经 Core 授权入口访问的受控应用网络路径；托管实例的网络权限由 Manager 维护。
4. 启动真实后端。
5. 调健康/版本接口确认实例身份和上游版本。
6. 只有确认是 naslo 新建且未初始化的实例，才执行首次初始化。
7. 创建长期管理 API key。
8. 读回初始化、管理凭据、配置和网络可达性。
9. 通过契约探测后才标记集成为可用。

已初始化或外部导入实例不得执行初始化写入。

### 4.2 用户开通

用户第一次使用官方影音/相册时：

~~~text
检查应用授权
→ 查稳定 principal mapping
→ 不存在则创建普通后端用户
→ 读回用户 ID 与策略
→ 建立该 naslo session 的后端 session
→ 返回产品首页
~~~

失败时拒绝访问，不得退化为共享管理员账号。

### 4.3 退出、禁用与删除

- **单会话退出**：先撤销 naslo session，再关闭该会话活动流，最后撤销对应后端 session。
- **用户禁用**：立即在 naslo 入口拒绝该主体的全部新请求并关闭活动流，再撤销已知后端会话；不得删除用户数据代替撤权。
- **取消应用使用权**：关闭该主体对该应用的入口，并同步后端策略；不等于删除后端用户。
- **删除 naslo 用户**：按身份域规则先解决所有权和数据归属，再决定是否删除应用内用户；删除动作必须单独确认。

后端撤销结果无法确认时维持 naslo 侧隔离并记录 UNCERTAIN。

### 4.4 外部修改与 drift

用户可以通过上游管理界面或 CLI 修改真实配置。naslo 不自动覆盖：

~~~text
观察后端实际状态
→ 与最后确认基线比较
→ 显示 Changed / Custom
→ 用户明确覆盖时再次检查版本
→ 写入
→ 读回验证
~~~

若 drift 破坏认证、目录隔离或备份前提，对应能力直接拒绝，不能 fail-open。

---

## 7. Naslo 产品 API

前端只依赖 Naslo API。以下路由定义产品边界；后端具体 Jellyfin/Immich DTO 和路径不泄漏到客户端。具体路由清单见各应用文档：

- Media（§7.1）：[jellyfin.md §5.12](jellyfin.md#512-media-产品-apinaslo-api-路由)
- Photos（§7.2）：[immich.md §6.15](immich.md#615-photos-产品-apinaslo-api-路由)

这些是产品路由，不要求一对一映射某个 upstream endpoint。聚合首页、权限转换和状态规范化由 Content Core 完成，与 Manager 是否安装无关。

### 7.3 产品 DTO 原则

不得把以下上游类型直接扩散到产品层：

~~~text
Jellyfin BaseItemDto
Jellyfin UserPolicy
Jellyfin PlaybackInfoResponse
Immich AssetResponseDto
Immich AlbumResponseDto
Immich LibraryResponseDto
~~~

integration 内可使用从固定 OpenAPI 生成的 client；越过 integration 边界后转换为最小 Naslo DTO。

只有出现真实第二个可替换后端并形成稳定共同需求时，才允许提炼跨后端抽象；目前不建设通用 MediaEngine/PhotosEngine 插件框架。

---

## 8. 流式网关与数据面安全

Media 和 Photos 共用基础流式传输设施，但授权和 URL 解析规则分别由应用 integration 提供。

Media 使用绑定当前 Naslo session 的短期 opaque ticket，封装后端返回的播放 URL 与嵌套资源。Photos 使用 asset ID 与固定资源类型的专用 Naslo 路由，每次请求按当前 Naslo session 和映射普通用户的后端权限取流，不另建 ticket 存储、TTL 或续期。资源 URL 本身不授予访问权。依据用户 2026-10-09 对 naslo-x547 的裁决，具体 Photos 路由见 [immich.md §6.6/§6.15](immich.md#66-时间线与资源)。

必须满足：

1. Media ticket 不包含明文 token 或 upstream URL。
2. Media ticket 短期有效并绑定当前 Naslo session。
3. 每次资源请求重新验证 Naslo session 与应用权限。
4. 不接受客户端构造任意 upstream target。
5. 只允许当前应用实例登记的 scheme/host/path。
6. 不转发后端认证 cookie。
7. 不向客户端返回管理 key、用户 token、内部容器地址。
8. 缓存按应用实例、主体和授权范围隔离。
9. 长流受 session 到期和撤销信号控制。
10. Range/206 必须通过真实后端测试。
11. HLS/DASH/字幕/缩略图等嵌套资源必须保持同一授权边界。
12. 上传和下载使用有界缓冲及 backpressure。

资源请求出现后端 401/403 时，不自动改用管理凭据重试。

---

## 9. 错误和状态规范

Naslo 对上游错误做有限、可解释的归一化：

| 状态 | 含义 |
|---|---|
| backend_unavailable | 后端不可达或健康失败 |
| backend_auth_invalid | 管理或普通用户凭据失效 |
| mapping_missing | Naslo 主体没有有效后端用户映射 |
| permission_denied | Naslo 或后端明确拒绝访问 |
| library_unavailable | 绑定库/挂载不可用 |
| backend_contract_mismatch | 当前上游版本/API 不在已验收契约内 |
| operation_uncertain | 写操作是否生效无法确认 |
| resource_expired | Media stream/resource ticket 过期；Photos 保留客户端兼容识别，当前无生产触发点 |
| configuration_drift | 实际后端设置偏离最后确认基线 |

不得把所有上游 4xx/5xx 统一成“操作失败”。UI 应保留可行动的原因和恢复入口。

通用九态词汇与客户端映射保持兼容（[问答 07 I.2](../qna/07-webui-ux-supplement-2026-10-08.md#i2-ui-错误呈现政策修订对ui-逐字呈现政策的修正)）；某应用没有对应生产触发点时，契约测试明确登记缺席依据，不为错误词汇预建空路由。

---

## 10. 兼容性与升级

### 10.1 版本策略

Jellyfin 12.1、Immich 3.2.4 是当前 API 契约核对基线。实际“支持”必须由固定镜像/二进制通过契约与真实数据面测试后登记。

升级流程：

~~~text
发现候选版本
→ 比较 OpenAPI / 必需端点
→ 在隔离真实实例执行 contract tests
→ 执行升级与恢复测试
→ 验证用户隔离、播放/上传、备份
→ 登记为 supported
→ 才允许普通升级路径使用
~~~

未知版本不能仅因健康端点返回成功就标记兼容。

"登记为 supported"的代码落点(2026-10-05,naslo-6xx.8):每个集成的契约标识与 fail-closed 版本判定器驻留在其集成代码内——Jellyfin 为 `internal/integrations/jellyfin`(`SupportedContract="jellyfin-12.1"`,`ProbeInstance` 判定),Immich 为 `integrations/immich`(`SupportedContract="immich-3.2"`,`JudgeContract` 判定)。登记的事实写入集成状态行(README §3 的 supported_contract/backend_version;Jellyfin 见 `jellyfin_instances`,由 InitializeInstance 首登记、VerifyInstance 在同线补丁演进或策展契约前进时重登记;跨线/prerelease 版本 typed UNSUPPORTED 拒绝且记录不动)。契约测试矩阵逐项落点见各集成 matrix 测试头注;tests/vm 真机腿清单见 `tests/vm/scenarios/integrated-apps-contract.sh` 骨架。

### 10.2 版本支持矩阵(跨版本升级)

"从上一受支持版本升级"不是任意两点之间都能走:矩阵显式声明受支持的**源版本 → 目标版本**与**部署布局世代**,矩阵外一律 typed 拒绝(UNSUPPORTED,零效果)。矩阵是集成层数据(`integrations/jellyfin/upgrade.go`、`integrations/immich/upgrade.go`),与升级的事务机制(`internal/domain/apps/upgradejournal.go`)分离——机制不感知版本语义,矩阵不感知相位机械,两侧独立验证。

当前矩阵(2026-10-24,上游发布记录逐字取回 + 镜像 digest 双证):

| 集成 | 布局世代 | 源版本 | 目标版本 | 源/目标镜像 digest | 契约线 |
|---|---|---|---|---|---|
| Jellyfin | `jellyfin-12-single`(单容器,/config+/cache+媒体只读+一条发布端口) | 12.0(v12.0,2026-09-08) | 12.1.0(v12.1,2026-09-15) | `sha256:baba6304…` / `sha256:df27d8d5…` | 源在线外(`jellyfin-12.1` 之前),升级即进入受支持状态 |
| Immich | `immich-3.2-stack`(server/ML/redis/database 四服务,/data+database+model-cache) | v3.2.2(2026-09-15) | v3.2.4(2026-09-28) | `sha256:79cc1623…` / `sha256:d317916b…`(server;ML/数据库/缓存同表核对) | 两端同在线内(`immich-3.2`) |

矩阵外版本(不猜、不放行):Jellyfin 12.2/12.3(2026-10-05/10-23 已发布,但契约线未前进到它们)、11.x 及更早、prerelease;Immich v3.3.0–v3.3.5(2026-10-07 起发布,契约线未前进)、v3.1.x 及更早。上游已发布 ≠ 本 NAS 已验收——后者只由固定镜像通过契约与真实数据面测试后登记(§10.1)。

升级的事务相位与恢复资格(cqi3 13 故障窗口的落地):放置新声明(备份先证明并逐字节读回)→ 拉取目标镜像(注册表拒绝时按矩阵钉值证明本地在场)→ 数据快照资格(不可证明一致性时拒绝自动回退保证,需调用方独立确认)→ 停旧 → 起新 → 验证(契约体词+自报版本+引擎读回全齐)→ 结算。恢复资格四态显式落库:`none`/`pre-start-rollback`/`restore-required`/`manual-recovery-required`;不默认回退旧镜像,数据迁移可能已发生时绝不自动 downgrade 数据。结果三态: succeeded/failed/uncertain(uncertain 保留同目标围栏,由下一次显式观察解决,永不静默重放)。升级中断后的操作员逐态处置步骤(journal 相位与证据解读、数据兼容性确认清单、回退入口)见 [upgrade-recovery.md](upgrade-recovery.md)。

真机腿:`tests/vm/scenarios/` 的官方应用升级竖切(真实 docker + 真实镜像),与 `internal/domain/apps/officialupgrade_vertical_test.go`(Jellyfin)、`officialupgrade_immich_vertical_test.go`(Immich)同一批证据。

### 10.3 API contract tests

每个受支持版本必须覆盖：

| 能力 | Jellyfin | Immich |
|---|---:|---:|
| 版本/实例识别 | ✓ | ✓ |
| 全新初始化 | ✓ | ✓ |
| 管理 key | ✓ | ✓ |
| 创建普通用户 | ✓ | ✓ |
| 创建普通用户 session | ✓ | ✓ |
| 双用户隔离 | ✓ | ✓ |
| 目录/存储绑定 | ✓ | ✓ |
| 列表与详情 | ✓ | ✓ |
| thumbnail/resource | ✓ | ✓ |
| 搜索 | ✓ | ✓ |
| 上传 | — | ✓ |
| 播放 | ✓ | 视频 ✓ |
| Range/206 | ✓ | ✓ |
| session 撤销 | ✓ | ✓ |
| 用户禁用后的入口隔离 | ✓ | ✓ |
| backup | ✓ | ✓ |
| restore | ✓ | ✓ |
| 从上一受支持版本升级 | ✓ | ✓ |
| drift 检测 | ✓ | ✓ |

涉及挂载、网络隔离、GPU/硬件转码、Range、真实播放、后台上传和特权动作的测试放入 tests/vm/，不能用 mock 或容器里的宿主替身代替。

---

## 11. 完整验收标准

### 11.1 身份

- 两个 Naslo 用户获得不同后端普通用户。
- 同一用户不同 Naslo session 有独立、可撤销的后端 session。
- Naslo Admin 不因管理角色自动获得普通用户私有照片或媒体内容。
- 浏览器和 Mobile 看不到任何上游 token 或管理 key。

### 11.2 权限

- Jellyfin library access 与 Naslo Shared Folder 授权映射一致。
- Immich External Library owner 与分享关系显式，不从文件 ACL 猜测。
- 用户权限被撤销后，新请求立即失败，已有流按设计关闭。
- upstream 401/403 不会通过 admin credential 自动绕过。

### 11.3 网络

- 官方托管 Jellyfin/Immich 无独立 LAN/公网数据入口。
- 后端 URL、cookie、redirect 不能泄漏绕过路径。
- contentd 停止时统一 Media/Photos 数据入口不可用，而不是回退直连后端；独立外部服务可以继续按自己的认证规则运行。

### 11.4 数据面

- Jellyfin Direct Play、Direct Stream/Remux、Transcode 均用真实媒体验证。
- seek、字幕、音轨、观看进度和 resume 正常。
- Immich thumbnail、original、video、upload、timeline、album、search、people 正常。
- Range/206、取消请求、慢客户端和并发流不会导致整文件内存缓冲。

### 11.5 生命周期

- 新实例只初始化一次。
- 已初始化实例不被重置。
- 写配置/用户/库后读回验证。
- 外部 drift 不被自动覆盖。
- 删除应用默认保留数据。
- 停止管理不删除实际应用或数据。

### 11.6 数据保护

- Jellyfin 恢复后用户、library、历史和实际播放可用。
- Immich 恢复点同时包含数据库和原始数据。
- Immich 恢复后 timeline、asset、album、people、search、External Library 和 upload 可用。
- 恢复不会复活已经撤销的 Naslo session。

---

## 12. 实现边界

本设计明确不引入：

- 通用 Integration SDK；
- 通用 Photos Backend Adapter；
- 通用 Media Backend Adapter；
- 任意 URL reverse proxy；
- 共享管理员内容账号；
- 将上游数据库直接作为 Naslo 数据库读取；
- Naslo 自己实现转码、人脸识别、OCR、CLIP、照片索引；
- 依赖可变用户名/email 的后端身份关联；
- 把应用 managed storage 当普通 Shared Folder 暴露。

允许复用的公共基础能力仅限已有真实共同需求，例如 secret store、Naslo session、Operation 三态、受控流式 transport、Storage/Shared Folder 稳定引用和 VM 测试设施。

---

## 13. 上游事实依据

各应用文档在末尾列出对应上游参考基线链接：

- Jellyfin：[jellyfin.md §5.13](jellyfin.md#513-上游事实依据)
- Immich：[immich.md §6.16](immich.md#616-上游事实依据)

上游链接用于说明当前接口事实。Naslo 的产品边界、身份和安全规则由本仓库需求与架构决定，不由上游功能集合反向扩张。
