package api

// mobile.go — Mobile API 面的审计与边界表达(naslo-0t4.2)。
//
// 立场(architecture.md §12 逐字:"Web、Mobile 和用户脚本使用同一按产品
// 对象组织的 API"):没有第二套 mobile API。本文件不为移动端建新路径、
// 新认证或新信封;它交付覆盖审计表(mobileCoverage):票面高频面
// (Files/上传/照片备份/状态告警/简单控制/多 NAS 切换/LAN discovery)
// 的每个用例钉到既有单一 API 的端点(方法+路径),或如实标注缺口与
// 处置;mobile_test.go 表驱动地让每个被引端点真实存在(经
// CSRFMiddleware 对 stub 服务打真请求)。
//
// Web-only 边界的裁决记录(0t4.2 定,2026-10-08 审查收口):
// §11.2 "格式化、销毁存储、高级 RAID/ACL/网络管理主要在 Web。移动端
// 不提供这些流程;API 始终按权限和确认条件校验,不把客户端自报'来自
// Web'当安全依据"——webOnly 从来是呈现层词汇,不是安全控制;API 校验
// 不因客户端类型而异(不读 User-Agent/自定义头等可伪造信号)。0t4.2
// 曾建 RefuseWebOnly/webOnlyOperations 机器可读词汇,计划"挂到哪些端点
// 待 naslo-t80 角色门收口裁决";t80 已落(2026-10-07)按权限与确认条件
// 收口,危险操作端点全部走管理角色门,词汇全仓零消费(含 mobile/web
// 客户端)——缝删除(纪律 10:抽象须对应已确认需求)。"移动端不提供
// 危险操作流程"由移动客户端不建入口落实,不在 API 层表达。
//
// ---
// Push 方案调研结论(naslo-0t4.2 票面"push 方案调研落地";调研非裁决,
// 不改 docs/architecture.md §11.3,结论按纪律写进代码注释+最终报告):
//
//   - 事实源:站内持久通知记录(§11.3 "站内持久记录是事实源,Push 是
//     尽力送达提示")。域侧 internal/domain/notify 已有持久化/合并窗/
//     有界退避(v013);票面当时"API 读面缺域查询"的缺口已由 naslo-9ip
//     补齐(域 List/CountUnread 查询面 + 通知列表面,见覆盖审计表对应行)。
//   - 前台:既有 GET /api/v1/events(SSE)即 §11.3 前台通道;当前投递
//     词汇为 files.changed,通知通道是 topic 扩展点(events 包 topic
//     由常量声明,无注册表),不需要新端点。
//   - 后台:系统 Push 走薄渠道/官方通知应用集成(§11.3);"登记/撤销
//     通知关联"(设备 token 登记面)属于该集成的局部面,不是 Core
//     移动面——官方云推送凭据保管若需要,用最小中继且不持有 NAS 管理
//     会话(§11.3 逐字),不建统一通知网关平台(§14 复杂度边界)。
//   - 本票结论:不新增 push API。SSE 已覆盖前台;后台薄渠道与通知关联
//     登记面归官方移动应用集成票(拆票候选,不在本票硬造)。
//
// 多 NAS 切换与 LAN discovery 的现状证据(见覆盖审计表对应行):两者在
// §11.2 都是【客户端能力】(会话/缓存/任务隔离;本地候选地址发现,不
// 建立信任);服务端 API 零新增是架构答案而非缺口。本仓服务端基础:
// grep "discovery" 仅命中首装存储发现(setup)与包管理(pkgmgr),均非
// LAN 发现;mDNS/服务端公告零基础,若未来做属新票(拆票候选)。

// MobileAuditRow 是覆盖审计的一行:一个移动高频用例钉到既有单一 API 的
// 端点,或如实标注缺口。表是文档式测试的数据:TestMobileCoverageAudit
// 让每个被引端点经真实 HTTP 存在,缺口行的 Disposition 必须给出处置。
type MobileAuditRow struct {
	// ID 是探测键(mobile_test.go 的 probe 注册表按它取探测函数);
	// 缺口行为空。
	ID string
	// Face 是票面高频面词汇;UseCase 是用例一句话。
	Face    string
	UseCase string
	// Method/Path 是既有端点;缺口行两者皆空。
	Method string
	Path   string
	// Coverage 是覆盖方式:直接复用 / 组合(引用其他行)/ 缺口处置。
	Coverage string
}

// mobileCoverage 是移动高频面 ↔ 既有单一 API 端点的覆盖审计表(naslo-0t4.2)。
// 缺口行(Endpoint 为空)如实记录,不硬造端点;处置引用票号/里程碑。
var mobileCoverage = []MobileAuditRow{
	{
		ID: "files.list", Face: "Files", UseCase: "浏览目录(分页)",
		Method: "POST", Path: "/api/v1/files/list",
		Coverage: "直接复用:分页 cursor 绑定目录代际(NX-0388),complete 钉边界",
	},
	{
		ID: "files.stat", Face: "Files", UseCase: "查看条目详情",
		Method: "POST", Path: "/api/v1/files/stat",
		Coverage: "直接复用:objectToken 是观察证据(TTL 10 分钟),非授权",
	},
	{
		ID: "files.read", Face: "Files", UseCase: "下载文件(断点续传)",
		Method: "POST", Path: "/api/v1/files/read",
		Coverage: "直接复用:单段 Range→206/416,多段回落整读;Accept-Ranges: bytes(QNA A11/A12)",
	},
	{
		ID: "upload.create", Face: "上传", UseCase: "新建传输会话(断点续传)",
		Method: "POST", Path: "/api/v1/uploads/",
		Coverage: "tus creation:Upload-Length 声明总量,Upload-Metadata 声明 rootId/path/sha256;配额在服务端预留",
	},
	{
		ID: "upload.chunk", Face: "上传", UseCase: "分块上传",
		Method: "PATCH", Path: "/api/v1/uploads/{uid}",
		Coverage: "tus core:Upload-Offset 必须匹配服务端 frontier,写后 offset 仍以服务端为准",
	},
	{
		ID: "upload.commit", Face: "上传", UseCase: "发布上传",
		Method: "PATCH", Path: "/api/v1/uploads/{uid}",
		Coverage: "末块 PATCH 同请求内校验并发布;发布结果不确定时保留 UNCERTAIN 并显式裁决(IO-001)",
	},
	{
		ID: "upload.get", Face: "上传", UseCase: "查询续传进度",
		Method: "HEAD", Path: "/api/v1/uploads/{uid}",
		Coverage: "tus HEAD 的 Upload-Offset/Upload-Length 是唯一续传权威;offset==length 不证明发布终态",
	},
	{
		ID: "upload.terminate", Face: "上传", UseCase: "取消上传会话",
		Method: "DELETE", Path: "/api/v1/uploads/{uid}",
		Coverage: "tus termination:释放配额预留并清理 staging;发布窗口由服务端拒绝",
	},
	{
		ID: "upload.adjudicate", Face: "上传", UseCase: "裁决不确定的发布结果",
		Method: "POST", Path: "/api/v1/uploads/{uid}/adjudicate",
		Coverage: "显式 CONFIRM/ABANDON 动词保留为结果裁决面;客户端不得盲目重发",
	},
	{
		ID: "", Face: "照片备份", UseCase: "Camera→Shared Folder / 相册自动备份",
		Coverage: "组合:§11.2 照片备份=持久本地队列+按服务端进度续传,即 upload.create/chunk/get/commit 四行的客户端编排;" +
			"官方相册(Immich 类)集成直连其 app-specific 数据面(QNA A15/A16),不经 NAS Core 中转;" +
			"系统 Share-to-NAS 同走本上传面(QNA C4)",
	},
	{
		ID: "status.read", Face: "状态告警", UseCase: "状态首页(健康快照)",
		Method: "GET", Path: "/api/v1/status",
		Coverage: "本票补齐(status.go):单一 API 新增产品对象读面,Web/Mobile 同一契约;" +
			"观察缺失=409 OBSERVATION_STALE(未知观察单独表达)",
	},
	{
		ID: "events.sse", Face: "状态告警", UseCase: "状态变化感知(前台)",
		Method: "GET", Path: "/api/v1/events",
		Coverage: "直接复用:前台 SSE(§11.3);当前投递 files.changed,通知通道是 topic 扩展点," +
			"轮询兜底(QNA A8)",
	},
	{
		ID: "", Face: "状态告警", UseCase: "站内通知/告警列表(事实源读面)",
		Coverage: "已兑现(naslo-9ip):域查询面 internal/domain/notify List/CountUnread +" +
			"单一 API GET /api/v1/notifications(state/severity 过滤,seq keyset 分页 limit+cursor)、" +
			"GET /api/v1/notifications/unread-count、POST /api/v1/notifications/{uid}/read(幂等 204);" +
			"信封与 CSRF 钉测在 notify_test.go。本行保持缺口行结构(无探针):探测注册表与本表" +
			"审计服务器属 0t4.2 收口文件(mobile_test.go),跨票不增改",
	},
	{
		ID: "", Face: "简单控制", UseCase: "App 启停(start/stop)",
		Coverage: "缺口:域已有 internal/domain/apps Start/Stop/ObserveRuntime,API 面未落地;" +
			"归 M9 App 管理面(naslo-6xx epic),本票不抢——验收(上传/下载/状态查看)不依赖它",
	},
	{
		ID: "", Face: "多 NAS 切换", UseCase: "多台 NAS 间切换",
		Coverage: "服务端零新增(架构答案):每个 NAS 是独立实例,同一 API+同一会话模型;" +
			"切换=客户端能力(§11.2:多 NAS 的会话/缓存/任务互相隔离,凭据放系统安全存储)。" +
			"真缺口在会话建立:日常密码登录端点未落地(域原语已有:auth VerifyPassword/" +
			"LoginLimiter;当前唯一会话建立点是首装 bootstrap)——登录 API 面拆票,不属本票",
	},
	{
		ID: "", Face: "LAN discovery", UseCase: "局域网发现候选 NAS 地址",
		Coverage: "服务端零新增(架构答案):§11.2 LAN discovery 是客户端本地能力,只提供候选地址、" +
			"不建立信任、手动添加始终可用、不含公网穿透。本仓无服务端公告基础(grep discovery 仅命中" +
			"首装存储发现与 pkgmgr);若未来做 mDNS/服务端公告属新票(拆票候选)",
	},
	{
		ID: "auth.logout", Face: "会话", UseCase: "自助登出(移除 NAS 流程的第一步)",
		Method: "POST", Path: "/api/v1/logout",
		Coverage: "直接复用(naslo-0t4.5.1):幂等撤销+双 cookie 过期;撤销触发 OnRevoke" +
			"→SSE 活动流终止 resync 收口;存储失败 typed INTERNAL 绝不答 204",
	},
	{
		ID: "", Face: "危险操作", UseCase: "格式化/销毁存储/高级 RAID/ACL/网络管理",
		Coverage: "边界:控制面端点已在册(storage create-disk/create-redundant/destroy 系、" +
			"network/changes preview|apply),全部过 naslo-t80 管理角色门;" +
			"移动端不提供这些流程(§11.2)=客户端不建入口,API 不按客户端类型分支" +
			"(0t4.2 的 RefuseWebOnly 词汇零消费已删,裁决记录见本文件头)",
	},
}
