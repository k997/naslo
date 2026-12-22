# Immich 集成（相册）

本文是集成应用专题的 Immich 部分，章节编号沿用原专题的 §6。设计目标、总体架构、凭据分层、固定状态模型、通用生命周期、流式网关公共规则、错误规范、兼容升级与验收标准见 [专题总览 README.md](README.md)。

## 6.1 API 契约基线

当前已核对基线：Immich 3.2.4。版本制定依据：官方文档安装变量 `IMMICH_VERSION=v3` 只钉大版本，具体版本以 GitHub latest stable 发布为准（v3.2.4，2026-09-28 发布）。

Immich 全局 API 前缀为 /api。用户 session 正常通过：

~~~http
Authorization: Bearer <accessToken>
~~~

调用。Naslo integration 只使用公开 controller/OpenAPI 契约，不直接修改 Immich 数据库。

## 6.2 两种存储模型

Immich 必须区分 **Managed Library** 和 **External Library**，不能把两者抽象成同一种 Shared Folder。

### 6.2.1 Managed Library

手机上传、Naslo Photos 上传由 Immich 管理文件布局：

~~~text
Naslo Storage Space
└ app-private/immich/
   ├ upload
   ├ library
   ├ thumbs
   ├ encoded-video
   └ backups
~~~

该区域不是普通 Shared Folder。用户不得通过 SMB/Files 任意重命名、移动或删除 Immich 管理的文件，否则会破坏数据库与文件一致性。

### 6.2.2 External Library

已有 NAS 照片保留原文件树：

~~~text
Shared Folder
  /storage/family-photos

Immich container
  /naslo/photos/external/<shared-folder-id>:ro
~~~

默认只读。Naslo Files 和 Immich 可以同时读取同一批原文件，但照片归属、相册、人物、描述等应用语义仍由 Immich 管理。

External Library 的 owner 是 Immich 用户，不等价于 Shared Folder ACL。因此创建 External Library 时必须显式选择图库所有者；共享关系在 Immich 层单独处理。

## 6.3 新实例初始化

先读：

~~~http
GET /api/server/ping
GET /api/server/version
GET /api/server/config
~~~

只有 server/config.isInitialized == false 且确认实例由 naslo 新建时才执行：

~~~http
POST /api/auth/admin-sign-up
~~~

body：

~~~json
{
  "email": "naslo-system@users.invalid",
  "password": "<random>",
  "name": "Naslo System"
}
~~~

登录：

~~~http
POST /api/auth/login
~~~

获取临时管理员 session，再创建长期 scoped API key：

~~~http
POST /api/api-keys
~~~

管理 key 只授予实际需要的权限。当前设计所需权限集合包括：

~~~text
adminUser.create
adminUser.read
adminUser.update

library.create
library.read
library.update
library.delete
library.statistics

job.create
job.read

queue.read

backup.list
backup.download
backup.upload
backup.delete

maintenance

server.about
server.storage
server.statistics
server.versionCheck
~~~

只有新增管理能力确实需要时才扩权。不得默认创建 all 权限 key。

Official 托管实例初始化完成后将 `IMMICH_ALLOW_SETUP=false` 作为配置基线，关闭日常 setup 入口；只有受控恢复流程可临时重新启用，完成后必须再次关闭并读回验证。普通用户 session 依赖服务端随机密码登录，因此 Immich password login 必须保持可用，但后端业务端口仍只能位于受控应用网络内。

## 6.4 普通用户映射

创建：

~~~http
POST /api/admin/users
~~~

推荐请求：

~~~json
{
  "email": "naslo-<principal-uuid>@users.invalid",
  "password": "<high-entropy-random-secret>",
  "name": "<display name>",
  "shouldChangePassword": false,
  "notify": false,
  "isAdmin": false,
  "storageLabel": "<stable-short-id>"
}
~~~

记录：

~~~text
principal_uid
→ Immich user UUID
→ encrypted backend password reference
~~~

该内部 email 仅用于满足 Immich 唯一登录标识，不作为 Naslo 人类身份主键。

半途失败恢复（上游用户已建而 Naslo 映射未落：密封或映射写入失败、进程中断）：

~~~http
GET /api/admin/users
PUT  /api/admin/users/{id}
~~~

重试时先按内部 email 在全量观测中精确匹配：发现既有用户即重置口令到新的随机材料（PUT 部分更新，只提交 password/name/storageLabel/shouldChangePassword=false，缺席字段不动），再重新密封并重写映射；未发现走正常创建。该恢复不删除、不重建后端用户；占用内部 email 的 admin 用户不是供给产物，拒绝接管。管理 key 的既有权限集已覆盖 `adminUser.read`/`adminUser.update`，不为此扩权。

## 6.5 用户 session

每个 Naslo session 独立登录：

~~~http
POST /api/auth/login
~~~

body：

~~~json
{
  "email": "<internal user email>",
  "password": "<stored random password>"
}
~~~

返回 accessToken 后，将其绑定当前 Naslo session。后续照片、相册、搜索、上传等全部使用普通用户 session，而不是管理 API key。

同 session 重绑先登录并密封新 token，用 `/api/users/me` 的 200 与用户 ID 确认新凭据归属，再 Logout 旧 token；旧 token 的同端点 401 与新 token 再次 200 均观察完成后才发布绑定。旧 token 已 401 时按幂等失效处理，不重复 Logout。新登录确定失败时保留旧绑定，不先注销旧授权。

后端登录前持久记录旧、新密封引用和操作阶段；Logout ACK、绑定写入都不能单独证明成功。注销、验证或发布结果不明时保留过渡记录并返回 `operation_uncertain`，服务重建后按引用观察恢复已有新 token，禁止再次登录。登录响应丢失或密封失败使新引用尚无凭据时保持不确定态供对账，不报告恢复或撤销成功。重叠的同 session 凭据操作拒绝执行；发布、阶段推进和退出删除均检查当前版本，退出同时处理过渡中的已知旧、新授权。

登出：

~~~http
POST /api/auth/logout
~~~

用户自己的 session 管理：

~~~http
GET    /api/sessions
DELETE /api/sessions
DELETE /api/sessions/{id}
~~~

Naslo“退出所有设备”需先撤销其他 Immich sessions，再注销当前 session，并读回确认。

Immich 当前契约没有适合代替 Naslo 用户禁用的非删除用户状态。Naslo 用户禁用时先从 Naslo 入口完全隔离，并撤销 Immich sessions；禁止用删除 Immich 用户实现停用。

## 6.6 时间线与资源

时间线：

~~~http
GET /api/timeline/buckets
GET /api/timeline/bucket
~~~

前端按 bucket 构建虚拟化时间线，不在 Naslo 再建立照片索引。

资源：

~~~http
GET /api/assets/{id}
GET /api/assets/{id}/thumbnail?size=thumbnail
GET /api/assets/{id}/thumbnail?size=preview
GET /api/assets/{id}/original
GET /api/assets/{id}/video/playback
~~~

所有资源通过 Naslo Photos 的专用资源路由返回：客户端提供 asset ID 与固定资源类型（thumbnail、original、video），server 在每次请求中复验当前 Naslo session、应用使用权和后端用户绑定，再使用映射普通用户的 session 访问 Immich。客户端不持有 Immich token 或内部地址；资源 URL 本身不授予访问权，上游用户身份与内容 ACL 继续裁决可见范围。原图、视频支持 Range/206；每次新资源请求重新校验 Naslo session。Naslo session 到期或撤销后中止已开启的长流仍是集成要求，但当前代码尚未接入或验证在途流取消，跟踪 naslo-hy2a。

Photos 不另设资源 ticket 的铸造、存储、TTL 或续期。依据用户 2026-10-09 对 naslo-x547 的裁决：现有按 asset ID 取资源的产品调用已满足专用入口要求，原 ticket 铸造面无生产消费者，删除恒失败的 ticket 路由及其服务面。活动流到期和撤销控制仍是独立的生命周期要求，不以资源 URL 或 ticket 到期代替。

## 6.7 上传与移动端备份

上传前客户端计算 SHA-1，由 Naslo server 转发批量去重检查：

~~~http
POST /api/assets/bulk-upload-check
~~~

body：

~~~json
{
  "assets": [
    {
      "id": "<client-asset-id>",
      "checksum": "<sha1>"
    }
  ]
}
~~~

需要上传时：

~~~http
POST /api/assets
Content-Type: multipart/form-data
~~~

核心字段：

~~~text
assetData
fileCreatedAt
fileModifiedAt
filename
duration
isFavorite
visibility
sidecarData
metadata
~~~

可同时发送：

~~~http
x-immich-checksum: <sha1>
~~~

移动端使用持久本地队列，单个 asset 是重试原子单元：

~~~text
pending
→ hashing
→ checking
→ uploading
→ processing
→ done | failed
~~~

队列必须跨 App 重启保留，并支持 Wi-Fi only、charging only、系统允许的后台调度、网络失败有界重试、重新登录后继续未完成队列，并明确显示系统后台限制。

不承诺 HTTP 请求可以在任意 byte offset 继续；不能把“重试单个 asset”描述成未经验证的任意断点续传。

## 6.8 搜索

Naslo Photos 使用 Immich 已有索引：

~~~http
POST /api/search/metadata
POST /api/search/smart
GET  /api/search/explore
GET  /api/search/person
GET  /api/search/places
GET  /api/search/cities
GET  /api/search/suggestions
~~~

职责：

- 自然语言/语义搜索 → /search/smart；
- 日期、类型、收藏、人物、位置、相册等结构化筛选 → /search/metadata；
- 类型提示 → /search/suggestions；
- Explore → /search/explore。

Naslo 不复制 CLIP/vector index。

## 6.9 相册

~~~http
GET    /api/albums
POST   /api/albums
GET    /api/albums/{id}
PATCH  /api/albums/{id}
DELETE /api/albums/{id}

PUT    /api/albums/{id}/assets
DELETE /api/albums/{id}/assets

PUT    /api/albums/{id}/users
PUT    /api/albums/{id}/user/{userId}
DELETE /api/albums/{id}/user/{userId}
~~~

Naslo UI 中分享对象始终显示 Naslo 用户；server 通过稳定 mapping 转成 Immich user UUID。

相册资产写入逐项保留 Immich 的 `BulkIdResponseDto` 结果（包括 `duplicate`），并用 `/api/search/metadata` 的 `albumIds.any` + asset ID filter 读回每项成员关系，再读回相册计数。分享目标只从活动的 Naslo 用户主体选择；server 通过当前实例的用户 mapping 解析 Immich UUID。成功分享、角色更新、取消分享均再读相册验证成员和角色；映射缺失或读回不符时按不确定失败拒绝成功响应。

上游角色来自固定 v3.2.4 OpenAPI `AlbumUserRole` 枚举 `editor | owner | viewer`。Naslo 可授予 `editor` 或 `viewer`；`owner` 只显示为既有相册所有者，不能从共享控件授予、改派或移除。固定 v3.2.4 Web `AlbumOptionsModal.svelte` 的成员角色选择也只开放 editor/viewer，并禁用 owner 选项。

## 6.10 人物、回忆、地图与垃圾箱

人物：

~~~http
GET  /api/people
GET  /api/people/{id}
GET  /api/people/{id}/thumbnail
PUT  /api/people/{id}
POST /api/people/merge
~~~

回忆：

~~~http
GET /api/memories
GET /api/memories/{id}
GET /api/memories/statistics
~~~

地图：

~~~http
GET /api/map/markers
GET /api/map/reverse-geocode
~~~

垃圾箱：

~~~http
POST /api/trash/restore
POST /api/trash/restore/assets
POST /api/trash/empty
~~~

Photos Trash 与 Files recycle bin 是不同业务对象，不合并状态和恢复语义。

## 6.11 OCR 与元数据

资产详情：

~~~http
GET /api/assets/{id}
GET /api/assets/{id}/metadata
GET /api/assets/{id}/ocr
~~~

Naslo 可展示 EXIF、拍摄时间、位置、OCR、人物、收藏和应用描述，但事实来源仍是 Immich。

## 6.12 External Library

创建：

~~~http
POST /api/libraries
~~~

body：

~~~json
{
  "ownerId": "<immich-user-id>",
  "name": "<library-name>",
  "importPaths": [
    "/naslo/photos/external/<shared-folder-id>"
  ],
  "exclusionPatterns": [
    "**/@eaDir/**"
  ]
}
~~~

校验：

~~~http
POST /api/libraries/{id}/validate
~~~

扫描：

~~~http
POST /api/libraries/{id}/scan
~~~

观察：

~~~http
GET /api/libraries
GET /api/libraries/{id}
GET /api/libraries/{id}/statistics
~~~

修改路径或排除规则：

~~~http
PUT /api/libraries/{id}
~~~

当前 3.2.4 的公开 controller 契约仍以 PUT 路径为准；Naslo 自身产品 API 可继续使用 PATCH 语义，不将该上游兼容细节泄漏到前端。

删除：

~~~http
DELETE /api/libraries/{id}
~~~

Naslo 删除 External Library 只解除 Immich 对该图库的索引关系，不删除 Shared Folder 原文件。

外部文件被移动、改名或删除时，Immich 可能将新路径识别为新 asset；只存在于数据库中的相册、描述等关系不能假设自动跟随。Naslo UI 应在 External Library 设置页明确说明这一限制。

## 6.13 Photos 前端模块

完整 Photos 产品包含：

### 用户界面

- Timeline；
- 虚拟化照片网格；
- Asset Viewer；
- 图片缩放；
- 视频播放；
- 上传；
- 上传队列与失败恢复；
- Albums；
- Search；
- People；
- Memories；
- Map；
- Favorites；
- Trash；
- asset detail / EXIF / OCR；
- 相册共享；
- External Library 内容浏览。

### Mobile

- 相机/系统照片库授权；
- Camera Backup；
- 持久上传队列；
- Wi-Fi/充电约束；
- 系统后台状态说明；
- 多 NAS 隔离；
- 本机缓存和移除 NAS 时清理；
- Share-to-NAS。

### 管理界面

- Managed Library 存储位置；
- app-private 数据占用；
- Existing Shared Folder → External Library；
- External Library owner；
- 只读挂载状态；
- 扫描和处理状态；
- 队列状态；
- 人脸/搜索等处理能力健康状态；
- Immich 版本、健康和兼容状态；
- 数据库备份；
- 原图数据保护状态；
- drift/自定义配置提示。

Immich 插件、Workflow 编辑器等上游高级管理功能不纳入 Naslo Photos 产品契约；Naslo 只集成家庭 NAS 相册所需能力。

## 6.14 Immich 备份与恢复

数据库备份：

~~~http
POST /api/jobs
~~~

body：

~~~json
{
  "name": "backup-database"
}
~~~

列出和下载：

~~~http
GET /api/admin/database-backups
GET /api/admin/database-backups/{filename}
~~~

必要时还可使用：

~~~http
POST   /api/admin/database-backups/upload
DELETE /api/admin/database-backups
~~~

一个可恢复的 Naslo Photos 恢复点必须包含：

~~~text
Immich database backup
+ Managed Library 原始数据
+ Immich configuration/version
+ Naslo integration metadata / credential references
+ External Library 引用关系及其独立数据保护状态
~~~

数据库备份不包含照片/视频原始文件。

备份顺序优先：

~~~text
创建数据库备份
→ 取得/固定原始数据一致读取视图
→ 备份 Managed Library
→ 记录版本、映射和 external dependency
~~~

若底层能力允许，应用协调可在短暂停写或稳定快照窗口内获得更强一致性。不能把仍在写入的数据库文件直接复制当作经过验证的应用备份。

恢复完成后必须验证 server config、管理 key、普通用户 mapping、timeline、thumbnails/original、albums、people、External Library、upload、video Range、搜索和后台处理队列。

## 6.15 Photos 产品 API（Naslo API 路由）

对应专题总览 §7.2。前端只依赖以下 Naslo 路由，Immich DTO 与路径不泄漏到客户端：

~~~text
GET    /api/photos/timeline/buckets
GET    /api/photos/timeline/bucket

GET    /api/photos/assets/{id}
GET    /api/photos/assets/{id}/thumbnail
GET    /api/photos/assets/{id}/original
GET    /api/photos/assets/{id}/video

POST   /api/photos/uploads/check
POST   /api/photos/uploads

GET    /api/photos/albums
POST   /api/photos/albums
GET    /api/photos/albums/{id}
PATCH  /api/photos/albums/{id}
DELETE /api/photos/albums/{id}
PUT    /api/photos/albums/{id}/assets
DELETE /api/photos/albums/{id}/assets
GET    /api/photos/albums/{id}/share-users
PUT    /api/photos/albums/{id}/users
DELETE /api/photos/albums/{id}/users/{userId}

POST   /api/photos/search

GET    /api/photos/people
GET    /api/photos/people/{id}
GET    /api/photos/memories
GET    /api/photos/map

GET    /api/photos/libraries
POST   /api/photos/libraries
PATCH  /api/photos/libraries/{id}
DELETE /api/photos/libraries/{id}
POST   /api/photos/libraries/{id}/scan

POST   /api/photos/trash/restore
POST   /api/photos/trash/empty

~~~

缩略图、原图、视频统一使用上表的 `/api/photos/assets/{id}/...` 流式路由；没有 `/api/photos/resources/{ticket}` 路由。每次请求按 §6.6 复验当前授权，不向客户端提供额外的资源授权票。

固定 Immich v3.2.4 的图库 scan 返回 `204` 只表示已受理入队，没有每图库 running/idle 查询接口；
Naslo 返回 `status: accepted`，不把受理回执显示成运行中或完成。

## 6.16 上游事实依据

Immich 参考基线：

- [Immich v3.2.4 release](https://github.com/immich-app/immich/releases/tag/v3.2.4)
- [open-api/immich-openapi-specs.json @ v3.2.4](https://github.com/immich-app/immich/blob/v3.2.4/open-api/immich-openapi-specs.json)：`info.version=3.2.4`；本地钉版检出 `reference/immich`（tag `v3.2.4`，稀疏检出 web/mobile/open-api，不入 git）
- [AuthController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/auth.controller.ts)
- [AuthService](https://github.com/immich-app/immich/blob/v3.2.4/server/src/services/auth.service.ts)
- [UserAdminController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/user-admin.controller.ts)
- [AssetMediaController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/asset-media.controller.ts)
- [AssetController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/asset.controller.ts)
- [TimelineController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/timeline.controller.ts)
- [SearchController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/search.controller.ts)
- [AlbumController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/album.controller.ts)
- [AlbumOptionsModal.svelte](https://github.com/immich-app/immich/blob/v3.2.4/web/src/lib/modals/AlbumOptionsModal.svelte)：固定 Web 版本只提供 editor/viewer，owner 不可选。
- [PersonController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/person.controller.ts)
- [MemoryController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/memory.controller.ts)
- [LibraryController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/library.controller.ts)
- [DatabaseBackupController](https://github.com/immich-app/immich/blob/v3.2.4/server/src/controllers/database-backup.controller.ts)
- [API key permissions](https://github.com/immich-app/immich/blob/v3.2.4/server/src/enum.ts)
- [Immich External Libraries](https://docs.immich.app/features/libraries/)
- [Immich Backup and Restore](https://docs.immich.app/administration/backup-and-restore/)

上游链接用于说明当前接口事实。Naslo 的产品边界、身份和安全规则由本仓库需求与架构决定，不由上游功能集合反向扩张。
