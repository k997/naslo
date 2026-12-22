# Jellyfin 集成（影音）

本文是集成应用专题的 Jellyfin 部分，章节编号沿用原专题的 §5。设计目标、总体架构、凭据分层、固定状态模型、通用生命周期、流式网关公共规则、错误规范、兼容升级与验收标准见 [专题总览 README.md](README.md)。

## 5.1 API 契约基线

当前已核对基线：Jellyfin 12.1（server v12.1、jellyfin-web v12.1（package 12.1.0）、OpenAPI 12.1.0）。

naslo 仅依赖 Jellyfin 正式公开的 HTTP API 契约。播放 URL 由 PlaybackInfo 返回值决定，不把未公开 HLS 内部路径写成长期产品契约。

请求统一携带稳定的客户端身份：

~~~http
Authorization: MediaBrowser Client="Naslo", Device="<device>", DeviceId="<stable-device-id>", Version="<naslo-version>", Token="<token>"
~~~

实现可兼容 Jellyfin 当前接受的 legacy token header，但 integration 内部只暴露一种调用方式，不让该差异泄漏到产品层。

普通用户的 DeviceID 按安装身份、应用实例与内部 Naslo session 哈希键派生为不透明稳定值；不发送原始 Naslo 会话凭据。同一 session 重绑和 NAS 重启保持身份，各 session 独立。该身份贯穿 Quick Connect 发起与授权、普通 API、播放资源、播放状态和 Logout；其他管理控制面仍使用安装级身份。

新授权密封引用的 `jfs1-` 前缀标识独立设备契约。旧绑定在普通 API 和资源网关返回 `mapping_missing`；普通 API 的现有供给流程先建立并验证独立设备新授权，再退出旧共享授权，通过 `/Users/Me` 的 401 观察确认失效后发布绑定。观察失败为 `operation_uncertain`，保留旧绑定和新授权引用。旧共享设备退出可能结束其他旧设备播放；新设备会话保持独立。上游设备限制按实际错误报告，不复用其他 session 的身份。

同 session 重绑使用相同稳定 DeviceID，固定 12.1.0 的自动淘汰结果必须由旧 token `/Users/Me` 401、新 token `/Users/Me` 200 且用户 ID 与映射一致证实；不追加该设备的 Logout。登录前持久记录旧、新密封引用与操作阶段，无法确认授权或发布时保留记录并返回 `operation_uncertain`。重建服务后恢复已有新凭据并复验，禁止重复登录；新引用尚无可开封凭据时保留不确定态供对账。绑定发布和退出删除均检查当前引用，阶段推进也检查当前阶段，重叠凭据操作拒绝执行。

## 5.2 新实例初始化

先读：

~~~http
GET /System/Info/Public
~~~

确认实例和版本。对确认未初始化的新实例执行：

~~~http
GET  /Startup/User
POST /Startup/User
POST /Startup/Configuration
POST /Startup/RemoteAccess
POST /Startup/Complete
~~~

管理用户使用内部名称和高熵随机密码。远程访问和自动端口映射默认关闭，外部访问由 naslo 自己的网络路径负责。

完成后使用：

~~~http
POST /Users/AuthenticateByName
~~~

获取临时管理员 session，再创建长期管理 key：

~~~http
POST /Auth/Keys?app=naslo
GET  /Auth/Keys
~~~

找到 AppName == "naslo" 的 key，保存其 AccessToken，随后日常控制面不再依赖管理员密码。

## 5.3 普通用户与策略

创建用户：

~~~http
POST /Users/New
~~~

请求至少包含：

~~~json
{
  "Name": "<naslo display name>",
  "Password": "<random internal password>"
}
~~~

记录返回的 Jellyfin User.Id，随后读回用户并写入策略：

~~~http
GET  /Users/{userId}
POST /Users/{userId}/Policy
~~~

naslo 管理的关键策略：

~~~text
IsAdministrator = false
IsDisabled = false

EnableAllFolders = false
EnabledFolders = [允许访问的 Jellyfin library IDs]

EnableMediaPlayback = true
EnableVideoPlaybackTranscoding = true
EnableAudioPlaybackTranscoding = true
EnablePlaybackRemuxing = true

EnableContentDeletion = false
EnableContentDownloading = <由 Naslo 产品权限决定>
EnablePublicSharing = false
~~~

用户媒体权限必须真正写入 Jellyfin UserPolicy；仅在 Naslo UI 隐藏内容不构成授权控制。

半途失败恢复（上游用户已建而 Naslo 映射未落或策略未同步：映射/策略写入失败、进程中断；上游 12.1.0 实机钉死，重名 `POST /Users/New` 确定性回 HTTP 400，重试再建同名必楔死）：

~~~http
GET  /Users
POST /Users/{userId}/Password
~~~

重试时先按内部登录名在 `GET /Users`（裸数组应答）全量观测中精确匹配：发现既有非管理员用户即收敛接管——轮换后端口令到新的随机材料（`{"Id","NewPw","ResetPassword":false}`，204 即旧口令死亡、新口令生效，口令写面无读回端点）、重写映射、同步 §5.3 策略；未发现走正常创建。映射已落的读取路径同样执行策略同步（策略腿半途失败后的重试收敛点）。该恢复不删除、不重建后端用户；占用内部登录名的管理员用户不是供给产物，拒绝接管。同一主体在飞供给重叠执行被拒绝（确定的零副作用 OPERATION_IN_PROGRESS）；上游用户已建立而本地收敛未完报 OPERATION_UNCERTAIN，重试收敛。

## 5.4 用户 session：Quick Connect

Jellyfin 使用 Quick Connect 建立普通用户 session，不需要 naslo 在日常路径读取该用户随机密码。

流程：

~~~text
Naslo 用户已登录
→ contentd POST /QuickConnect/Initiate
→ 得到 code + secret
→ 使用管理凭据 POST /QuickConnect/Authorize?code=...&userId=<mapped user>
→ POST /Users/AuthenticateWithQuickConnect
→ 得到该普通用户 AccessToken
→ token 绑定当前 naslo session
~~~

接口：

~~~http
GET  /QuickConnect/Enabled
POST /QuickConnect/Initiate
POST /QuickConnect/Authorize?code={code}&userId={jellyfinUserId}
POST /Users/AuthenticateWithQuickConnect
~~~

Official 托管实例以 Quick Connect 可用为集成前提；能力被外部配置关闭时，naslo 显示配置 drift 并拒绝静默回退到管理员会话。

最后一步 body：

~~~json
{
  "Secret": "<quick-connect-secret>"
}
~~~

Quick Connect 的 code/secret、目标用户 ID 全部由 Content Core 内部生成和选择，不接受浏览器指定其他用户。

## 5.5 Shared Folder 与媒体库

Jellyfin 只看到稳定、受控的挂载路径。例如：

~~~text
Naslo Shared Folder
  id: sf_movies
  host path: /storage/movies

Jellyfin
  /naslo/media/sf_movies
~~~

默认只读挂载。媒体文件的删除、移动和 ACL 管理由 Files/Shared Folder 负责，除非产品明确授权 Jellyfin 写入该目录。

创建媒体库：

~~~http
POST /Library/VirtualFolders
     ?name={name}
     &collectionType={movies|tvshows|music|...}
     &paths={mountedPath}
     &refreshLibrary=false
~~~

读回：

~~~http
GET /Library/VirtualFolders
GET /Library/MediaFolders
~~~

路径维护：

~~~http
POST   /Library/VirtualFolders/Paths
POST   /Library/VirtualFolders/Paths/Update
DELETE /Library/VirtualFolders/Paths
~~~

库选项：

~~~http
POST /Library/VirtualFolders/LibraryOptions
~~~

删除媒体库：

~~~http
DELETE /Library/VirtualFolders?name={name}&refreshLibrary=false
~~~

扫描：

~~~http
POST /Library/Refresh
GET  /ScheduledTasks
~~~

`/Library/Refresh` 仅启动扫描；管理界面通过 ScheduledTasks 观察实际任务状态，不能把 204 当成扫描完成。
在固定 v12.1.0 契约中，扫描接口是实例全局的；`POST /Items/{itemId}/Refresh` 的语义是刷新单个条目的元数据，不是按库扫描。

### 5.5.1 ACL 映射规则

一个 Jellyfin VirtualFolder 中包含的所有 Naslo Shared Folder，必须具有一致的有效媒体访问主体集合。若 ACL 不一致，应拆成多个 Jellyfin library，再通过每个用户的 EnabledFolders 显式授权。

不得把“naslo UI 不显示”当成“Jellyfin 用户无权限”的替代。

## 5.6 影音浏览 API

Naslo Media 产品层使用以下 Jellyfin 能力：

| 产品能力 | Jellyfin API |
|---|---|
| 用户媒体库 | GET /UserViews |
| 列表/筛选/搜索 | GET /Items |
| 单项详情 | GET /Items/{itemId} |
| 最近添加 | GET /Items/Latest |
| 继续观看 | GET /UserItems/Resume |
| 用户数据 | GET/POST /UserItems/{itemId}/UserData |
| 收藏 | POST/DELETE /UserFavoriteItems/{itemId} |
| 已观看 | POST/DELETE /UserPlayedItems/{itemId} |
| 下载原文件 | GET /Items/{itemId}/Download，仅在产品权限允许时 |
| 海报/背景图 | GET /Items/{itemId}/Images/{imageType} |
| 相似内容 | GET /Items/{itemId}/Similar |
| 活动 session | GET /Sessions |

GET /Items 由 integration 映射 Naslo 查询参数到 Jellyfin 的 parentId、recursive、includeItemTypes、sortBy、sortOrder、startIndex、limit、searchTerm、genres、years、filters 等正式字段。

产品层不直接暴露 BaseItemDto；只转换界面实际需要的字段。

## 5.7 播放准备

播放器先上报客户端实际能力，Naslo 在 server 侧构造 Jellyfin DeviceProfile：

- 浏览器/设备支持的 container；
- 视频 codec；
- 音频 codec；
- HLS；
- 字幕格式和交付方式；
- 最大分辨率；
- 最大码率；
- 音频声道能力。

调用：

~~~http
POST /Items/{itemId}/PlaybackInfo
~~~

body 至少包含：

~~~json
{
  "DeviceProfile": {},
  "StartTimeTicks": 0,
  "EnableDirectPlay": true,
  "EnableDirectStream": true,
  "EnableTranscoding": true
}
~~~

返回值中的 PlaySessionId、MediaSources、媒体流信息和 Jellyfin 给出的播放 URL 是当前播放会话的真实依据。

Naslo 不自己重新实现转码决策，也不长期硬编码 Jellyfin 内部 HLS 路由。

## 5.8 播放资源网关

浏览器不拿 Jellyfin token，也不直接访问 Jellyfin URL。

~~~text
PlaybackInfo
→ contentd 验证 upstream URL 属于当前 Jellyfin 实例
→ 创建短期 opaque resource ticket
→ 将 URL/playlist 中子资源改写为 Naslo ticket URL
→ Browser 请求 /api/media/resources/{ticket}
→ contentd 再次校验 Naslo session
→ 带普通用户 Jellyfin token 流式访问 upstream
~~~

ticket 至少绑定：

~~~text
naslo_session_id
principal_uid
app_instance_id
backend_session_ref
upstream_resource
play_session_id
expiry
method / range constraints
~~~

expiry 是 10 分钟空闲窗口：每次资源请求仍须先重新校验当前 Naslo session 和应用权限，校验成功后才滑动续期。活动播放的 Range、playlist 和分片请求因此不会在首次签发后的固定时刻失效；长时间没有资源请求时 ticket 仍会过期。playlist 中新铸造的每张子资源 ticket 从自身签发时起算独立窗口，不继承父 ticket 较早的截止时间。续期不延长 Naslo session，也不改变撤销、过期或禁用后的拒绝行为。

禁止开放任意 URL 代理，例如 /api/proxy?url=<arbitrary-url>。

资源网关必须：

- 支持流式传输，不把媒体整文件读入内存；
- 支持 Range、If-Range；
- 保留合法的 Content-Range、Content-Length、Content-Type、ETag、Last-Modified；
- 正确传递 200/206/304/416；
- 对 HLS/DASH playlist 中的分片、字幕和子清单 URL 再次 ticket 化；
- 丢弃或改写后端 Set-Cookie、认证信息和可绕过 naslo 的重定向；
- Naslo session 过期、撤销或权限变化时关闭活动流。

## 5.9 播放状态

开始：

~~~http
POST /Sessions/Playing
~~~

周期进度：

~~~http
POST /Sessions/Playing/Progress
~~~

停止：

~~~http
POST /Sessions/Playing/Stopped
~~~

上报至少保持：

~~~text
ItemId
PlaySessionId
PositionTicks
IsPaused
VolumeLevel
AudioStreamIndex
SubtitleStreamIndex
PlayMethod
~~~

继续观看、观看历史和多客户端一致性以 Jellyfin 状态为事实来源。

## 5.10 Media 前端模块

Naslo Web/Mobile 的影音产品完整包含：

### 用户界面

Media Home 的继续观看/最近添加和浏览网格显示 Jellyfin 海报;详情页使用按 `imageIndex` 编址的 Backdrop 图片。图片 URL 只在存在 `ImageTags` 时生成,`tag` 保留为浏览器缓存键;上游尺寸按 CSS 尺寸 × DPR 向上取整并经 Naslo resource ticket 获取。

- Media Home：继续观看、最近添加、媒体库和内容入口；
- Movies；
- Series / Season / Episode；
- Music（当对应媒体库存在时）；
- Search；
- Item Detail；
- Collections / Playlists 的浏览与基础管理；
- Favorite / Watched；
- Player；
- 音轨、字幕轨、画质/码率选择；
- 恢复播放与播放错误处理；
- 下载入口（仅权限允许时）。

### 管理界面

- 媒体库列表；
- 从 Naslo Shared Folder 选择媒体源；
- library type；
- 目录挂载与读写状态；
- 用户 library 权限；
- 扫描操作和最近扫描状态；
- 转码/硬件能力状态；
- 存储占用；
- Jellyfin 版本、健康和兼容状态；
- 备份/恢复入口；
- drift/自定义配置提示。

Jellyfin 的插件管理、DLNA 管理和 Live TV 不纳入 Naslo Media 的产品契约；Naslo 不复制这些高级上游管理界面，也不因为上游存在这些能力就扩大核心产品范围。

## 5.11 Jellyfin 备份与恢复

优先使用 Jellyfin 自身应用级备份：

~~~http
POST /Backup/Create
GET  /Backup
GET  /Backup/Manifest
POST /Backup/Restore
~~~

Naslo 恢复点将以下内容视为不同组成：

~~~text
Jellyfin application backup
+ Naslo integration metadata / credential references
+ Shared Folder 原始媒体数据的独立保护状态
~~~

Jellyfin backup 不等于电影/音乐原始文件备份。恢复后必须重新验证实例身份、后端版本、管理 key、用户映射、library/path、UserPolicy、PlaybackInfo、实际播放和 Range、用户历史/收藏。

## 5.12 Media 产品 API（Naslo API 路由）

对应专题总览 §7.1。前端只依赖以下 Naslo 路由，Jellyfin DTO 与路径不泄漏到客户端：

~~~text
GET    /api/media/home
GET    /api/media/libraries
POST   /api/media/libraries
PATCH  /api/media/libraries/{id}
DELETE /api/media/libraries/{id}
POST   /api/media/libraries/{id}/scan
GET    /api/media/scan

GET    /api/media/items
GET    /api/media/items/{id}
GET    /api/media/search

POST   /api/media/items/{id}/favorite
DELETE /api/media/items/{id}/favorite
POST   /api/media/items/{id}/played
DELETE /api/media/items/{id}/played

POST   /api/media/playback/{id}/prepare
POST   /api/media/playback/{id}/start
POST   /api/media/playback/{id}/progress
POST   /api/media/playback/{id}/stop

GET    /api/media/resources/{ticket}
~~~

`MediaItemView.posterUrl` 是可选海报 ticket URL,`backdropUrls` 仅在详情响应中可选携带。图片 ticket 只允许读取固定 12.1 `GET /Items/{itemId}/Images/{imageType}` 路由;`imageIndex` 固定在 ticket,客户端只可补充有界 `fillWidth`/`fillHeight` 和固定质量 `96`。缺少 `ImageTags` 缓存键时不签票,上游 404 由前端保留占位与原有布局。

Jellyfin 12.1.0 的 `POST /Library/Refresh` 启动实例全局扫描，没有按库扫描接口。
Naslo 的 `POST /api/media/libraries/{id}/scan` 保留所选库上下文，但实际触发该实例全部媒体库的扫描；
`GET /api/media/scan` 只读 `ScheduledTasks` 中 `Scan Media Library` 的状态，不会再次触发扫描。

## 5.13 上游事实依据

Jellyfin 参考基线：

- [Jellyfin v12.1 release](https://github.com/jellyfin/jellyfin/releases/tag/v12.1)
- [jellyfin-web v12.1](https://github.com/jellyfin/jellyfin-web/tree/v12.1)：官方客户端行为参考，本地钉版检出 `reference/jellyfin-web`（tag `v12.1`，package.json 12.1.0，不入 git）
- [Jellyfin OpenAPI stable spec](https://api.jellyfin.org/openapi/jellyfin-openapi-stable.json)：`info.version=12.1.0`（取回于 2026-10-05）；本地钉版副本 `reference/openapi/jellyfin-openapi-12.1.0.json`（不入 git）
- [LibraryController v12.1](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/LibraryController.cs)：`POST /Library/Refresh` starts a library scan；本地 OpenAPI 钉版中 `/Items/{itemId}/Refresh` 的 `RefreshItem` summary 是 “Refreshes metadata for an item.”
- [StartupController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/StartupController.cs)
- [UserController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/UserController.cs)
- [QuickConnectController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/QuickConnectController.cs)
- [QuickConnectManager](https://github.com/jellyfin/jellyfin/blob/v12.1/Emby.Server.Implementations/QuickConnect/QuickConnectManager.cs)
- [LibraryStructureController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/LibraryStructureController.cs)
- [ItemsController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/ItemsController.cs)
- [MediaInfoController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/MediaInfoController.cs)
- [PlaystateController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/PlaystateController.cs)
- [BackupController](https://github.com/jellyfin/jellyfin/blob/v12.1/Jellyfin.Api/Controllers/BackupController.cs)
- [UserPolicy](https://github.com/jellyfin/jellyfin/blob/v12.1/MediaBrowser.Model/Users/UserPolicy.cs)

上游链接用于说明当前接口事实。Naslo 的产品边界、身份和安全规则由本仓库需求与架构决定，不由上游功能集合反向扩张。
