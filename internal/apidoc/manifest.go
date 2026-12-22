// Package apidoc 是产品 API 面的机器可读对照清单(ticket naslo-v8v)。
//
// 立场(architecture.md §12「单一 API 面即契约」):本包不是第二份真相——
// 唯一出处是 internal/api 各 surface 的 Handler() 路由注册;装配路由表在
// contentcore(wiring.go,内容面 + manager 代理)与 managercore
// (wiring.go,管理面)。本包把「开工时刻(2026-10-06)的实际路由面」显式
// 钉成清单,配三向漂移钉测:
//
//  1. manifest ↔ docs/api/openapi.yaml(逐条相等,缺一条/多一条即红);
//  2. manifest ↔ 真实装配路由面(contentd 形态探针 contentcore/
//     routeprobe_test:内容面前缀未认证答 4xx 非 404、管理面前缀缺席
//     答 typed 404;Unwired 条目钉「装配未注入 → 必 404」;管理面的
//     产品宿主是经 /api/v1/manager 代理到达的 nas-manager);
//  3. ErrorCodes ↔ internal/errs Declare/Define 全词表(逐字 + 状态映射
//     逐条经 errs.Code.HTTPStatus() 活体核对)。
//
// 维护纪律:改 internal/api 路由或 errs 词表而不改本清单与
// docs/api/openapi.yaml,钉测必红——红就是这条纪律的工作方式。
package apidoc

// Route 是 manifest 的一条:方法 + 完整路径 + spec tag 分组。
type Route struct {
	Method string
	Path   string
	Tag    string
	// Unwired 标记「handler 已注册、当前装配未注入对应可选 surface」的
	// 路由(诚实缺席:探针钉它的缺席——404 才是对的)。在册条目:passkey
	// 六条(naslo-bnw 阶段拆分,装配注入前缺席钉)。机制保留:新可选面
	// 装配注入前先在册 Unwired 缺席钉,接线时与 spec 同批翻正,否则探针
	// 把未同步的接线顶出水面。
	Unwired bool
	// NeedsBackupWiring 标记只在配置了备份仓库(cfg.Backup != nil)时才
	// 挂载的路由(Backup/Protection/external 全族,路由表条件追加);
	// 探针必须打备份装配(wiring_test.go 同款 BackupWiring),普通装配对
	// 它们 404 是诚实缺席,不是漂移。
	NeedsBackupWiring bool
}

// Routes 是产品全部 HTTP 面的显式清单(nasd 退役,naslo-mht4:产品面 =
// contentd 内容面 + nas-manager 管理面的并集,同一 internal/api 注册
// 面;与 internal/api 各 Handler() 的 HandleFunc 注册逐条对应 +
// GET /healthz;出处注释见各条上方分组)。顺序按 tag 分组、组内按注册
// 文件行序。
var Routes = []Route{
	// ---- cmd/nasd(已退役,naslo-mht4)/wiring.go buildMux:存活探针(CSRF/会话门外) ----
	{"GET", "/healthz", "Health", false, false},

	// ---- internal/api/setup.go Handler()(首装向导,naslo-2j9) ----
	{"POST", "/api/v1/setup/bootstrap", "Setup", false, false},
	{"GET", "/api/v1/setup", "Setup", false, false},
	{"GET", "/api/v1/setup/public-state", "Setup", false, false},
	{"POST", "/api/v1/setup/nas", "Setup", false, false},
	{"POST", "/api/v1/setup/timezone", "Setup", false, false},
	{"POST", "/api/v1/setup/network", "Setup", false, false},
	{"GET", "/api/v1/setup/storage", "Setup", false, false},
	{"POST", "/api/v1/setup/storage", "Setup", false, false},
	{"POST", "/api/v1/setup/storage-space", "Setup", false, false},
	{"POST", "/api/v1/setup/complete", "Setup", false, false},

	// ---- internal/api/auth.go(naslo-aja)/ logout.go(0t4.5.1) ----
	{"POST", "/api/v1/login", "Auth", false, false},
	{"POST", "/api/v1/logout", "Auth", false, false},

	// ---- internal/api/account_sessions.go(naslo-0t4.5.5) ----
	{"GET", "/api/v1/account/sessions", "Auth", false, false},
	{"DELETE", "/api/v1/account/sessions/{id}", "Auth", false, false},

	// ---- internal/api/reauth.go(naslo-j5ko):一次性敏感操作重新认证 ----
	{"POST", "/api/v1/account/reauth", "Auth", false, false},
	{"POST", "/api/v1/account/reauth/passkey/options", "Auth", false, false},
	{"POST", "/api/v1/account/reauth/passkey/verify", "Auth", false, false},

	// ---- internal/api/account_prefs.go(naslo-6sw6):当前主体的外观
	// 偏好(语言/主题/快捷键开关)读/部分更新 upsert;自助面,会话门,
	// 无记录 GET 答产品默认值 ----
	{"GET", "/api/v1/account/preferences", "Auth", false, false},
	{"PUT", "/api/v1/account/preferences", "Auth", false, false},

	// ---- internal/api/account_password.go(naslo-vurw,§6.1):当前主体的
	// 口令自助修改;会话门+当前口令验证(登录面同一验证面/等成本姿势)
	// +登录限流同一账本;成功即该主体全部会话灭(响应引导重新登录);
	// 审计 credential.set(actor=target=本人,域内同事务发射) ----
	{"POST", "/api/v1/account/password", "Auth", false, false},

	// ---- internal/api/totp.go(naslo-hm4.2) ----
	{"POST", "/api/v1/account/totp/setup", "Auth", false, false},
	{"POST", "/api/v1/account/totp/enable", "Auth", false, false},
	{"POST", "/api/v1/account/totp/disable", "Auth", false, false},
	{"GET", "/api/v1/account/totp/status", "Auth", false, false},

	// ---- internal/api/passkey.go(naslo-bnw)——可选面:WebAuthn RP 事实
	// (-webauthn-rpid/-webauthn-origins)是部署配置,缺省装配诚实缺席,
	// 在册 Unwired 缺席钉(探针期望 404);操作员配置后路由上线,条目随
	// spec 同批转正(头注 Unwired 机制)。
	{"POST", "/api/v1/account/passkey/setup", "Auth", true, false},
	{"POST", "/api/v1/account/passkey/enable", "Auth", true, false},
	{"POST", "/api/v1/account/passkey/remove", "Auth", true, false},
	{"GET", "/api/v1/account/passkeys", "Auth", true, false},
	{"POST", "/api/v1/login/passkey/options", "Auth", true, false},
	{"POST", "/api/v1/login/passkey/verify", "Auth", true, false},

	// ---- internal/api/identity_users.go(naslo-hm4.4,§4.1/§6.1/§20):
	// 本地用户发现与外部身份导入三动词(观察/建议/导入)。观察/建议只读,
	// 导入是显式动词——发现 ≠ 导入,服务端没有自动导入路径;全部挂会话
	// 门 + 管理员门(宿主账户枚举是管理事实)。
	{"GET", "/api/v1/identity/host-users", "Identity", false, false},
	{"GET", "/api/v1/identity/host-users/import-suggestions", "Identity", false, false},
	{"POST", "/api/v1/identity/host-users/import", "Identity", false, false},

	// ---- internal/api/identity_admin.go(naslo-hm4.6,§6.1):用户/组管理
	// 十动词(列表/创建/角色/停用启用/凭据建立 + 组列表/创建/成员读写);
	// 删除面三动词(naslo-zgx.1,§C13/§C14:删除预检/携决议删除/外部身份
	// 失效)。全部挂会话门 + 管理员门(§C16 Admin 是产品角色);App Identity
	// 默认不在普通用户列表,includeApp=true 是高级视图的显式选择(§B14)。
	{"GET", "/api/v1/identity/accounts", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts/{uid}/role", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts/{uid}/state", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts/{uid}/credential", "Identity", false, false},
	{"GET", "/api/v1/identity/accounts/{uid}/deletion", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts/{uid}/deletion", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts/{uid}/invalidation", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts/{uid}/smb/credential", "Identity", false, false},
	{"POST", "/api/v1/identity/accounts/{uid}/smb/withdrawal", "Identity", false, false},
	{"GET", "/api/v1/identity/groups", "Identity", false, false},
	{"POST", "/api/v1/identity/groups", "Identity", false, false},
	{"GET", "/api/v1/identity/groups/{uid}/members", "Identity", false, false},
	{"POST", "/api/v1/identity/groups/{uid}/members", "Identity", false, false},
	{"DELETE", "/api/v1/identity/groups/{uid}/members/{memberUid}", "Identity", false, false},
	// 登录限流纯 IP 键管理清账(naslo-uig20:反代共享键的恢复路径,
	// admin 角色门)。
	{"POST", "/api/v1/identity/login-limit/clear", "Identity", false, false},

	// ---- internal/api/files.go(naslo-d9x.3)+ files_roots.go(naslo-oivm.2
	// roots 枚举面:当前主体有效授权覆盖的 Storage 集合,父子嵌套标注 +
	// 虚拟聚合根标记;只过会话门,不指名对象)+ files_preview.go(naslo-d9x.8
	// 预览/缩略图竖切;每条都挂逐请求 files.read 授权门,能力应答除外——
	// 它只过会话门,不指名对象) ----
	{"GET", "/api/v1/files/roots", "Files", false, false},
	{"POST", "/api/v1/files/list", "Files", false, false},
	{"POST", "/api/v1/files/stat", "Files", false, false},
	{"POST", "/api/v1/files/read", "Files", false, false},
	{"POST", "/api/v1/files/update", "Files", false, false},
	{"POST", "/api/v1/files/preview/capabilities", "Files", false, false},
	{"POST", "/api/v1/files/preview", "Files", false, false},
	{"POST", "/api/v1/files/thumbnail", "Files", false, false},
	{"POST", "/api/v1/files/archive-create", "Files", false, false},
	{"GET", "/api/v1/files/archives/{uid}", "Files", false, false},
	{"POST", "/api/v1/files/archives/{uid}/recover", "Files", false, false},

	// ---- internal/api/trash.go(naslo-4hs/6xg;挂 files 子树) ----
	{"GET", "/api/v1/files/trash/entries", "Trash", false, false},
	{"GET", "/api/v1/files/trash/folders", "Trash", false, false},
	{"GET", "/api/v1/files/trash/candidates", "Trash", false, false},
	{"POST", "/api/v1/files/trash/submit", "Trash", false, false},
	{"POST", "/api/v1/files/trash/batch", "Trash", false, false},
	{"PUT", "/api/v1/files/trash/policies/{folderUid}", "Trash", false, false},
	{"DELETE", "/api/v1/files/trash/policies/{folderUid}", "Trash", false, false},
	{"POST", "/api/v1/files/trash/purge", "Trash", false, false},
	{"POST", "/api/v1/files/trash/purge/{uid}/confirm", "Trash", false, false},
	{"POST", "/api/v1/files/trash/{uid}/restore", "Trash", false, false},

	// ---- internal/api/dupefind.go(naslo-z5cpk;挂 files 子树;可选工具
	// 形态——分级扫描触发 + 分组/成员读取 + 入口解析,全部会话门)----
	{"POST", "/api/v1/files/dupefind/scans", "Dupefind", false, false},
	{"GET", "/api/v1/files/dupefind/scans/{uid}/groups", "Dupefind", false, false},
	{"GET", "/api/v1/files/dupefind/scans/{uid}/groups/{seq}/members", "Dupefind", false, false},
	{"GET", "/api/v1/files/dupefind/roots", "Dupefind", false, false},

	// ---- internal/api/files_extract.go(naslo-d9x.9,§6.2 归档解压)----
	{"POST", "/api/v1/files/extract", "Files", false, false},

	// ---- internal/api/files_write.go(naslo-tijz,§6.2 完整写面)----
	// 同步单对象动词(mkdir/create/rename/delete:200 + 生效后重读观察;
	// UNCERTAIN 逐字透传不冒充完成)与 move/copy/batch(已接纳的异步
	// Operation:202)。全部会话门 + 域内逐请求 Storage 有效授权;批
	// files.delete 是 DANGEROUS(queued/PENDING 直到 confirm)。
	{"POST", "/api/v1/files/mkdir", "Files", false, false},
	{"POST", "/api/v1/files/create", "Files", false, false},
	{"POST", "/api/v1/files/rename", "Files", false, false},
	{"POST", "/api/v1/files/delete", "Files", false, false},
	{"POST", "/api/v1/files/move", "Files", false, false},
	{"POST", "/api/v1/files/copy", "Files", false, false},
	{"POST", "/api/v1/files/batch", "Files", false, false},

	// ---- internal/api/office.go(naslo-wsgw7,ONLYOFFICE DS 编辑会话面):
	// session 走会话门(创建编辑会话,签发 DS 配置 JWT 与 ofc1 版本绑定
	// 令牌);doc/callback 是 DS 面(DS 拿不到浏览器会话,凭据是 ot 令牌
	// + DS 侧共享密钥 JWT;保存回调 = 条件覆盖写,冲突 typed 拒绝不静默
	// 覆盖)。装配未接 Office 集成时整族路由缺席(诚实缺席,typed 404)。
	{"POST", "/api/v1/office/session", "Office", false, false},
	{"GET", "/api/v1/office/doc", "Office", false, false},
	{"POST", "/api/v1/office/callback", "Office", false, false},

	// ---- internal/api/upload.go + upload_tus.go(naslo-y9rm;旧私有协议面
	// 已随 naslo-gwd3 整体退役,tus + adjudicate 单面终态) ----
	{"POST", "/api/v1/uploads/{uid}/adjudicate", "Uploads", false, false},
	{"OPTIONS", "/api/v1/uploads/", "Uploads", false, false},
	{"POST", "/api/v1/uploads/", "Uploads", false, false},
	{"OPTIONS", "/api/v1/uploads/{uid}", "Uploads", false, false},
	{"HEAD", "/api/v1/uploads/{uid}", "Uploads", false, false},
	{"PATCH", "/api/v1/uploads/{uid}", "Uploads", false, false},
	{"DELETE", "/api/v1/uploads/{uid}", "Uploads", false, false},

	// ---- internal/api/status.go(0t4.2)/ events.go(53j.3) ----
	{"GET", "/api/v1/status", "System", false, false},
	// 轻量短期资源历史(naslo-jaq,02-req §12):健康采样环的快照读面。
	{"GET", "/api/v1/status/history", "System", false, false},
	// 构建信息/宿主主机名读面(naslo-jaq,§12 hostname;version 子命令的
	// 同一事实接到 API,诚实边界「版本=构建信息」)。
	{"GET", "/api/v1/build", "System", false, false},
	{"GET", "/api/v1/host", "System", false, false},
	{"GET", "/api/v1/events", "System", false, false},
	// 模块能力清单面(naslo-ujzr 构造器/naslo-rpjx nasd 过渡接线):四轴
	// {id,installed,enabled,available,permitted};permitted 按主体角色
	// 求值,呈现面不是安全边界(admin 门在各 owning 面)。
	{"GET", "/api/v1/capabilities", "System", false, false},

	// ---- internal/api/selftest.go(naslo-uty.8 自检面;wiring.go 挂载
	// /api/v1/system/selftest 子树;写动词=admin 门) ----
	{"GET", "/api/v1/system/selftest/devices", "System", false, false},
	{"POST", "/api/v1/system/selftest/trigger", "System", false, false},
	{"GET", "/api/v1/system/selftest/log", "System", false, false},
	{"GET", "/api/v1/system/selftest/schedules", "System", false, false},
	{"POST", "/api/v1/system/selftest/schedules", "System", false, false},
	{"DELETE", "/api/v1/system/selftest/schedules/{id}", "System", false, false},

	// ---- internal/api/notify.go(naslo-9ip;requeue 管理动词 naslo-n6fcc:
	// EXPIRED 记录唯一显式恢复路径,admin 角色门) ----
	{"GET", "/api/v1/notifications", "Notifications", false, false},
	{"GET", "/api/v1/notifications/unread-count", "Notifications", false, false},
	{"POST", "/api/v1/notifications/{uid}/read", "Notifications", false, false},
	{"POST", "/api/v1/notifications/{uid}/requeue", "Notifications", false, false},

	// ---- internal/api/rules.go(naslo-04v) ----
	// 渠道注册表只读枚举(naslo-jaq):注册名读回(名字即当前装配的传输
	// 类型词,凭据永不过面)。
	{"GET", "/api/v1/notification-channels", "Notifications", false, false},
	{"GET", "/api/v1/notification-rules", "Notifications", false, false},
	{"POST", "/api/v1/notification-rules", "Notifications", false, false},
	{"DELETE", "/api/v1/notification-rules/{uid}", "Notifications", false, false},

	// ---- internal/api/push_devices.go(naslo-uty.10) ----
	{"GET", "/api/v1/push-devices", "Notifications", false, false},
	{"POST", "/api/v1/push-devices", "Notifications", false, false},
	{"DELETE", "/api/v1/push-devices/{id}", "Notifications", false, false},

	// ---- internal/api/operations.go(naslo-can;naslo-gzhd 起属主鉴别:
	// 普通会话仅自身提交行,Admin 全量;非属主读/取消与未知 uid 同答
	// NOT_FOUND(反枚举);路由面形状不变) ----
	{"GET", "/api/v1/operations", "Operations", false, false},
	{"GET", "/api/v1/operations/{uid}", "Operations", false, false},
	{"POST", "/api/v1/operations/{uid}/cancel", "Operations", false, false},
	// naslo-tijz:DANGEROUS 操作(files.delete 批)的确认门——确认 CAS 与
	// 派发同一变更落地;幂等(已 CONFIRMED 重放同答),NORMAL → 422,终态
	// → 409,仅属主或 Admin。
	{"POST", "/api/v1/operations/{uid}/confirm", "Operations", false, false},

	// ---- internal/api/backup.go(naslo-3tc/5lf) ----
	{"GET", "/api/v1/backup/tasks", "Backup", false, true},
	{"GET", "/api/v1/backup/tasks/{taskUid}/points", "Backup", false, true},
	// naslo-y7nqz:孤儿快照读面(任务详情投影段——OPEN 数量/发现时间/处置
	// 状态;孤儿不是恢复点,独立段不混入 points)。读门与 points 同门同授
	// 权器;拒绝按「不可见」答诚实空段(未授权与未知任务同一答词)。
	{"GET", "/api/v1/backup/tasks/{taskUid}/orphans", "Backup", false, true},
	{"POST", "/api/v1/backup/points/{pointUid}/restore/preview", "Backup", false, true},
	{"POST", "/api/v1/backup/points/{pointUid}/restore", "Backup", false, true},
	{"POST", "/api/v1/backup/points/{pointUid}/verify", "Backup", false, true},
	{"GET", "/api/v1/backup/points/{pointUid}/verify/latest", "Backup", false, true},
	// naslo-y6b1:任务手动运行(admin 角色门——部署级任务;与定时任务同一条
	// Protection/Restic 运行链;幂等键必填,202 + Operation 行)。
	{"POST", "/api/v1/backup/tasks/{taskUid}/run", "Backup", false, true},
	// naslo-sfqdy:孤儿回收与 GC 显式重提交的产品面(vmbh1/scbx.1 域动词
	// 接线)。提交腿 admin 门 + 幂等键(handleSubmitRun 同款,202 + Operation
	// 行);确认腿 admin 门、op uid 寻址、提交人绑定判定在域(他人 403)。
	{"POST", "/api/v1/backup/tasks/{taskUid}/orphans/reclaim", "Backup", false, true},
	{"POST", "/api/v1/backup/orphans/reclaim/{opUid}/confirm", "Backup", false, true},
	{"POST", "/api/v1/backup/tasks/{taskUid}/gc/resubmit/{failedOpUid}", "Backup", false, true},
	{"POST", "/api/v1/backup/gc/resubmit/{opUid}/confirm", "Backup", false, true},

	// ---- internal/api/snapshot.go(naslo-dpt.1) ----
	{"GET", "/api/v1/protection/snapshots/capabilities", "Protection", false, true},
	{"GET", "/api/v1/protection/spaces/{spaceUid}/snapshots", "Protection", false, true},
	{"POST", "/api/v1/protection/spaces/{spaceUid}/snapshots", "Protection", false, true},
	{"GET", "/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/entries", "Protection", false, true},
	{"GET", "/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/file", "Protection", false, true},
	{"POST", "/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore/preview", "Protection", false, true},
	{"POST", "/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore", "Protection", false, true},
	{"POST", "/api/v1/protection/snapshots/restores/{opUid}/confirm", "Protection", false, true},

	// ---- internal/api/versions.go(naslo-dpt.2 文件历史统一面) ----
	{"GET", "/api/v1/protection/versions/sources", "Protection", false, true},
	{"GET", "/api/v1/protection/versions/object", "Protection", false, true},
	{"POST", "/api/v1/protection/versions/restore/preview", "Protection", false, true},
	{"POST", "/api/v1/protection/versions/restore", "Protection", false, true},

	// ---- internal/api/protection_overview.go(naslo-dpt.3 四分区聚合) ----
	{"GET", "/api/v1/protection/overview", "Protection", false, true},

	// ---- internal/api/externalrepo.go(naslo-dpt.4) ----
	{"GET", "/api/v1/protection/external/repos", "Protection", false, true},
	{"POST", "/api/v1/protection/external/repos", "Protection", false, true},
	{"GET", "/api/v1/protection/external/repos/{repoUid}", "Protection", false, true},
	{"DELETE", "/api/v1/protection/external/repos/{repoUid}", "Protection", false, true},
	{"POST", "/api/v1/protection/external/repos/{repoUid}/verify", "Protection", false, true},
	{"GET", "/api/v1/protection/external/repos/{repoUid}/snapshots", "Protection", false, true},
	{"GET", "/api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/entries", "Protection", false, true},
	{"POST", "/api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore/preview", "Protection", false, true},
	{"POST", "/api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore", "Protection", false, true},

	// ---- internal/api/externaldiscovery.go(naslo-qipo 外部备份发现/导入
	// 面:扫描纯读零持久化,发现行不进 externalrepo 账本;导入=手动任务
	// 零执行;会话门+admin 角色门(宿主备份设施盘点与任务账本写入是备份
	// 基础设施管理,naslo-t80 家族);未接线装配 typed 409
	// EXTERNAL_DISCOVERY_NOT_WIRED,fail-closed) ----
	{"GET", "/api/v1/protection/external/discoveries", "Protection", false, true},
	{"POST", "/api/v1/protection/external/discoveries/{discoveryUid}/import", "Protection", false, true},

	// ---- internal/api/sync.go(naslo-4lo/0t4.5.2) + sync_rebaseline.go(jbx)
	// + 镜像面 preview/authorize-deletion(naslo-dpt.6) ----
	{"GET", "/api/v1/sync/jobs", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs", "Sync", false, false},
	{"GET", "/api/v1/sync/jobs/{jobUid}/conflicts", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/conflicts/resolve", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/rebaseline", "Sync", false, false},
	{"GET", "/api/v1/sync/jobs/{jobUid}/preview", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/authorize-deletion", "Sync", false, false},
	// naslo-y6b1:任务手动控制——Run Now(与调度共用引擎,单 run 卫兵防
	// 重复并发,幂等键必填,202 + Operation 行)/ 调度暂停/恢复(admin)/
	// run 历史读面(会话门)。
	{"POST", "/api/v1/sync/jobs/{jobUid}/run", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/pause", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/resume", "Sync", false, false},
	{"GET", "/api/v1/sync/jobs/{jobUid}/runs", "Sync", false, false},
	{"GET", "/api/v1/sync/jobs/{jobUid}/runs/{runUid}", "Sync", false, false},

	// ---- internal/api/sync_endpoints.go(naslo-v6y;端点管理面,生产装配
	// 恒注入) ----
	{"GET", "/api/v1/sync/endpoints", "Sync", false, false},
	{"POST", "/api/v1/sync/endpoints", "Sync", false, false},
	{"DELETE", "/api/v1/sync/endpoints/{uid}", "Sync", false, false},
	{"GET", "/api/v1/sync/endpoints/{uid}/capabilities", "Sync", false, false},

	// ---- internal/api/catalog.go(naslo-6xx.3/6p6) ----
	{"GET", "/api/v1/apps", "Apps", false, false},
	{"GET", "/api/v1/apps/catalog/sources", "Apps", false, false},
	{"POST", "/api/v1/apps/catalog/sources", "Apps", false, false},
	{"DELETE", "/api/v1/apps/catalog/sources/{id}", "Apps", false, false},
	{"GET", "/api/v1/apps/catalog/sources/{id}/entries", "Apps", false, false},
	{"POST", "/api/v1/apps/catalog/install", "Apps", false, false},

	// ---- internal/api/officialapps.go(naslo-27se/GAP-01:官方集成专用
	// admin 安装路由——catalog 产物恒 Generic,Official 不经该路径;Manager
	// 编排 Install*→Start*→Core 窄面登记,应答带 apps 行 + 实例行投影;
	// naslo-l52m ① 起安装体带可选 mediaMounts/external 声明。
	// naslo-z7qd 同面补生命周期路由(启停/升级/卸载/销毁数据):域动词
	// Start*/Stop*/Upgrade*/Uninstall*/DeleteData 早已实现,通用
	// /api/v1/apps/{uid}/* 族对 Official 恒 typed NOT_IMPLEMENTED(§7
	// 官方集成归其专用集成代码),专用路由是唯一入口;路径里没有 {kind}——
	// 集成鉴别由 Manager 按 compose env 端口键裁决,不在 wire 上) ----
	{"POST", "/api/v1/apps/official/jellyfin/install", "Apps", false, false},
	{"POST", "/api/v1/apps/official/immich/install", "Apps", false, false},
	{"POST", "/api/v1/apps/official/{uid}/start", "Apps", false, false},
	{"POST", "/api/v1/apps/official/{uid}/stop", "Apps", false, false},
	{"POST", "/api/v1/apps/official/{uid}/upgrade", "Apps", false, false},
	{"DELETE", "/api/v1/apps/official/{uid}", "Apps", false, false},
	{"POST", "/api/v1/apps/official/{uid}/data/delete", "Apps", false, false},

	// ---- internal/api/officialapps.go(naslo-1m6iy:操作员回退入口——
	// parked 升级 journal 的显式结算动词;域侧只服务
	// recovery_eligibility=pre-start-rollback(纯声明还原、数据未动),
	// 资格不符 typed 409 逐字带当前资格词,manual-recovery-required 永不
	// 开放自动回退;同步 admin 动词 + 显式确认布尔,无 If-Match——回退
	// 零 apps 行 CAS 移动,journal 并发由域的结算两段式守卫) ----
	{"POST", "/api/v1/apps/official/{uid}/recovery/rollback", "Apps", false, false},

	// ---- internal/api/officialapps.go(naslo-sqfed:官方集成运行时观察
	// 读面——域动词 ObserveImmich/ObserveJellyfin(verbPs)的引擎读回,
	// Manager 侧被托管容器/服务的实际运行状态,与 Core 侧上游健康观察
	// 两轴不合并;GET 会话读门——§7『应用详情、基本状态』登录会话可读,
	// 不套 admin 写门(apps.go GET runtime 同门先例);三值如实:确定
	// 失败与不可证降级 typed 逐字,零翻译零重驱) ----
	{"GET", "/api/v1/apps/official/{uid}/runtime", "Apps", false, false},

	// ---- internal/api/officialconnect.go(naslo-l52m,README §4.1 路径 a:
	// 连接用户已运行的外部既有实例——不要求 Docker/Manager/重建数据,验证
	// 实例身份/版本/契约后用调用方管理员凭据换长期管理 key,零初始化写入;
	// 与上方托管安装路由是两条产品路径,互不隐含) ----
	{"POST", "/api/v1/integrations/jellyfin/connect", "Integrations", false, false},
	{"POST", "/api/v1/integrations/immich/connect", "Integrations", false, false},

	// ---- internal/api/officialconnect.go(naslo-wsgw7,ONLYOFFICE DS
	// 外部实例连接三动词:connect=探测三证(可达/密钥一致/契约内)+密封
	// 登记;disconnect=摘除登记行;status=设置面连接态;全部 admin 门)----
	{"POST", "/api/v1/integrations/onlyoffice/connect", "Integrations", false, false},
	{"POST", "/api/v1/integrations/onlyoffice/disconnect", "Integrations", false, false},
	{"GET", "/api/v1/integrations/onlyoffice/status", "Integrations", false, false},

	// ---- internal/api/apps.go(naslo-ufl 生命周期面;naslo-4kl 扩口:
	// 启停/观察/日志/升级/卸载/删除数据经 apps.Runtime 端口(Up/Down/Ps/
	// Logs/Upgrade)落地;健康面(inspect Health)端口未裁决,路由缺席;
	// naslo-bvc 增 compose 只读投影:装后展示面(端口/数据映射),现读
	// 现解析不落库;naslo-qwbcp 增 compose 漂移观察(GET,登录会话读面)
	// 与基线确认(POST,admin 写门)——外部修改→观察→人工接受新基线的
	// 产品闭环;naslo-0g55d 增数据映射面:清单(GET,会话读)/添加删除
	// (POST/DELETE,admin 写门)/运行时确认(GET /mounts,引擎 inspect
	// 读回真实挂载与映射表对照) ----
	{"GET", "/api/v1/apps/{uid}", "Apps", false, false},
	{"GET", "/api/v1/apps/{uid}/compose", "Apps", false, false},
	{"GET", "/api/v1/apps/{uid}/compose/drift", "Apps", false, false},
	{"POST", "/api/v1/apps/{uid}/compose/acknowledge", "Apps", false, false},
	{"GET", "/api/v1/apps/{uid}/volumes", "Apps", false, false},
	{"POST", "/api/v1/apps/{uid}/volumes", "Apps", false, false},
	{"DELETE", "/api/v1/apps/{uid}/volumes/{volumeUid}", "Apps", false, false},
	{"GET", "/api/v1/apps/{uid}/mounts", "Apps", false, false},
	{"POST", "/api/v1/apps/{uid}/start", "Apps", false, false},
	{"POST", "/api/v1/apps/{uid}/stop", "Apps", false, false},
	{"GET", "/api/v1/apps/{uid}/runtime", "Apps", false, false},
	{"GET", "/api/v1/apps/{uid}/logs", "Apps", false, false},
	{"POST", "/api/v1/apps/{uid}/takeover", "Apps", false, false},
	{"POST", "/api/v1/apps/{uid}/upgrade", "Apps", false, false},
	{"DELETE", "/api/v1/apps/{uid}", "Apps", false, false},
	{"POST", "/api/v1/apps/{uid}/data/delete", "Apps", false, false},

	// ---- internal/api/apps_discovery.go(naslo-6xx.15 已运行容器发现/
	// 导入面:发现=管理册差集只读呈现,不自动接管;导入=用户显式动词,
	// 身份锚现场重验(§3.2)后按 6xx.2 语义登记 ExternalCompose,零引擎
	// 写路径;字面量 /external 压过 {uid} 通配) ----
	{"GET", "/api/v1/apps/external", "Apps", false, false},
	{"POST", "/api/v1/apps/external/import", "Apps", false, false},

	// ---- internal/api/sharing.go(naslo-axg;UpdateFolder+授权行面为
	// naslo-o8h;binding 启停动词为 naslo-lzw;binding 删除动词为
	// naslo-allv) ----
	{"GET", "/api/v1/sharing/folders", "Sharing", false, false},
	{"POST", "/api/v1/sharing/folders", "Sharing", false, false},
	{"GET", "/api/v1/sharing/folders/{uid}", "Sharing", false, false},
	{"PUT", "/api/v1/sharing/folders/{uid}", "Sharing", false, false},
	{"DELETE", "/api/v1/sharing/folders/{uid}", "Sharing", false, false},
	{"GET", "/api/v1/sharing/folders/{uid}/bindings", "Sharing", false, false},
	{"POST", "/api/v1/sharing/folders/{uid}/bindings", "Sharing", false, false},
	{"POST", "/api/v1/sharing/folders/{uid}/bindings/{bindingUid}/enable", "Sharing", false, false},
	{"POST", "/api/v1/sharing/folders/{uid}/bindings/{bindingUid}/disable", "Sharing", false, false},
	{"DELETE", "/api/v1/sharing/folders/{uid}/bindings/{bindingUid}", "Sharing", false, false},
	{"GET", "/api/v1/sharing/folders/{uid}/conflicts", "Sharing", false, false},

	// ---- internal/api/sharing_instances.go(naslo-lim.2 UI 腿;实例级
	// 影响面/授权组)。naslo-lzw 起生产接线(SMB Provider 装配提供
	// Register 生产调用方与 Instances surface 生产适配,cmd/nasd(已退役,naslo-mht4)/
	// smbwiring.go),三条与 spec 同批转正;持久化委托语义(naslo-a6m:
	// 默认无授权,重启保留,身份失效或退场即清理)见该文件头。naslo-6gtip
	// 增登记实例清单读面(admin 门:实例登记行是本机基础设施拓扑事实,
	// externalrepo 读面提门 naslo-5exs 同判法;原「产品面不列实例」的裁决
	// 随「实例由本 NAS 装配自动铸造」的现实推翻)----
	{"GET", "/api/v1/sharing/instances", "Sharing", false, false},
	{"GET", "/api/v1/sharing/instances/{instanceUid}/impact", "Sharing", false, false},

	// ---- internal/managercore/sharingsmbaccounts.go(SMB 账号供给/停用/
	// 撤回/对账/证据面,naslo-7i4z 家族;admin 会话经 Core 同源代理可达,
	// naslo-z6obl 补入册——此前该面在 managercore 注册,反钉只扫
	// internal/api,三向钉测全绿但契约在册缺席)----
	{"POST", "/api/v1/sharing/smb/accounts/establish", "Sharing", false, false},
	{"POST", "/api/v1/sharing/smb/accounts/state", "Sharing", false, false},
	{"POST", "/api/v1/sharing/smb/accounts/withdrawal", "Sharing", false, false},
	{"GET", "/api/v1/sharing/smb/accounts/gates", "Sharing", false, false},
	{"POST", "/api/v1/sharing/smb/reconcile", "Sharing", false, false},
	{"POST", "/api/v1/sharing/smb/protocol-id-proof", "Sharing", false, false},

	{"GET", "/api/v1/services", "Services", false, false},
	{"POST", "/api/v1/services", "Services", false, false},
	{"GET", "/api/v1/services/{uid}", "Services", false, false},
	{"DELETE", "/api/v1/services/{uid}", "Services", false, false},
	{"POST", "/api/v1/services/{uid}/start", "Services", false, false},
	{"POST", "/api/v1/services/{uid}/stop", "Services", false, false},
	{"GET", "/api/v1/services/{uid}/impact", "Services", false, false},

	// ---- internal/api/sharing_ftpsftp.go(naslo-gdd;FTP/SFTP SFTPGo
	// Provider 的观察与运行时账号供给组)。生产装配无条件注入
	// (cmd/nasd(已退役,naslo-mht4)/sftpwiring.go);实例存在性单点在登记面、授权闸在
	// Provider Apply 缝,面零复制。 ----
	{"GET", "/api/v1/sharing/ftpsftp/{instanceUid}/observation", "Sharing", false, false},
	{"GET", "/api/v1/sharing/ftpsftp/{instanceUid}/users", "Sharing", false, false},
	{"PUT", "/api/v1/sharing/ftpsftp/{instanceUid}/users/{username}", "Sharing", false, false},
	{"DELETE", "/api/v1/sharing/ftpsftp/{instanceUid}/users/{username}", "Sharing", false, false},

	{"GET", "/api/v1/sharing/s3gateway/instances/{instanceUid}/observation", "Sharing", false, false},
	{"PUT", "/api/v1/sharing/s3gateway/instances/{instanceUid}/plan", "Sharing", false, false},

	{"GET", "/api/v1/sharing/gerbera/instances/{instanceUid}/observation", "Sharing", false, false},
	{"PUT", "/api/v1/sharing/gerbera/instances/{instanceUid}/plan", "Sharing", false, false},
	{"POST", "/api/v1/sharing/gerbera/instances/{instanceUid}/deploy", "Sharing", false, false},
	{"POST", "/api/v1/sharing/gerbera/instances/{instanceUid}/stop", "Sharing", false, false},

	// ---- internal/api/roots.go + folders.go(naslo-ujzr 目录资源登记面:
	// 宿主目录登记成 Files 可寻址的目录资源 + 授权行 + 目录登记;全族
	// admin 门,nasd 退役(naslo-mht4)起自 NasdNotMountedRoutes 表归并入
	// 册——contentd 是这些路由的唯一产品宿主) ----
	{"GET", "/api/v1/roots", "Storage", false, false},
	{"POST", "/api/v1/roots", "Storage", false, false},
	{"DELETE", "/api/v1/roots/{uid}", "Storage", false, false},
	{"GET", "/api/v1/roots/{uid}/grants", "Storage", false, false},
	{"POST", "/api/v1/roots/{uid}/grants", "Storage", false, false},
	{"DELETE", "/api/v1/roots/{uid}/grants/{subject}", "Storage", false, false},
	{"GET", "/api/v1/roots/{uid}/folders", "Storage", false, false},
	{"POST", "/api/v1/roots/{uid}/folders", "Storage", false, false},
	{"PUT", "/api/v1/roots/{uid}/folders/{folderUID}", "Storage", false, false},
	{"DELETE", "/api/v1/roots/{uid}/folders/{folderUID}", "Storage", false, false},
	// 文件夹级 RW/RO 授权覆盖族(naslo-0fohz;admin 门,域裁定的 typed
	// 拒绝逐字透传)。
	{"GET", "/api/v1/roots/{uid}/folders/{folderUID}/grants", "Storage", false, false},
	{"POST", "/api/v1/roots/{uid}/folders/{folderUID}/grants", "Storage", false, false},
	{"DELETE", "/api/v1/roots/{uid}/folders/{folderUID}/grants/{subject}", "Storage", false, false},

	// ---- internal/api/storage.go(观察面,d3z.1 基线确认) ----
	{"GET", "/api/v1/storage/spaces", "Storage", false, false},
	{"GET", "/api/v1/storage/spaces/{uid}", "Storage", false, false},
	{"POST", "/api/v1/storage/spaces/{uid}/baseline", "Storage", false, false},
	{"POST", "/api/v1/storage/spaces/{uid}/release", "Storage", false, false},
	{"GET", "/api/v1/storage/disks", "Storage", false, false},
	{"GET", "/api/v1/storage/disks/{device}", "Storage", false, false},

	// ---- internal/api/storage_spaces.go(naslo-d3z.1/3z.5/ljv) ----
	{"POST", "/api/v1/storage/spaces/plan", "Storage", false, false},
	{"POST", "/api/v1/storage/spaces/create-disk", "Storage", false, false},
	{"POST", "/api/v1/storage/disks/init", "Storage", false, false},
	{"POST", "/api/v1/storage/spaces/{uid}/destroy-precheck", "Storage", false, false},
	{"POST", "/api/v1/storage/spaces/{uid}/destroy-plan", "Storage", false, false},
	{"POST", "/api/v1/storage/spaces/{uid}/destroy", "Storage", false, false},
	// ---- internal/api/storage_spaces.go(naslo-rir3 ZFS export 腿:export=
	// 暂时下线/ImportExportedPool=显式再导入;admin 门先于形状门,域
	// ExportSpace/ImportExportedPool 投影,typed 拒绝逐字透传) ----
	{"POST", "/api/v1/storage/spaces/{uid}/export", "Storage", false, false},
	{"POST", "/api/v1/storage/spaces/{uid}/import-exported", "Storage", false, false},
	{"PUT", "/api/v1/storage/quotas", "Storage", false, false},
	{"GET", "/api/v1/storage/quotas/{layer}/{scopeUid}", "Storage", false, false},
	{"DELETE", "/api/v1/storage/quotas/{layer}/{scopeUid}/{subjectUid}", "Storage", false, false},

	// ---- internal/api/storage_spaces.go(naslo-hsw 冗余空间创建)——
	// RedundantSpaceCreator 装配在 cmd/nasd(已退役,naslo-mht4)/storage_wiring.go(mdadm/LVM/
	// Btrfs/mergerfs/ZFS 效应面布局分派 + 同协调器 ScanInvalidator 缝,
	// naslo-w10/26k 同规);mergerfs 聚合腿携带 branches 走既有目录分支
	// (naslo-bene),ZFS 池腿携带 members 走原生动词编排(建池+数据集,
	// 身份=池 GUID,挂载意图走 storage_zfs_pool_records 非 fstab 面,
	// naslo-bene 放行),路由照常在册。 ----
	{"POST", "/api/v1/storage/spaces/create-redundant", "Storage", false, false},

	// ---- internal/api/storage_spaces.go(naslo-d3z.6 空间拓扑投影)——
	// 可选面:嵌套/一盘多空间关系与去重容量聚合(域 space_topology.go
	// 纯函数)。已接线(wiring.go 注入 StorageSpacesDeps.Topology + 路由
	// 表 pattern;947c3b2 同批翻正条目;路径避开 spaces/{uid} 通配段的
	// 裁决见 storage_spaces.go 文件头)。 ----
	{"GET", "/api/v1/storage/topology", "Storage", false, false},

	// ---- internal/api/storage_migrations.go(naslo-d3z.2 接线:Migration
	// surface 已注入,路由在册) ----
	{"POST", "/api/v1/storage/spaces/{uid}/migrate", "Storage", false, false},
	{"GET", "/api/v1/storage/spaces/{uid}/migrations", "Storage", false, false},
	{"GET", "/api/v1/storage/migrations/{migrationUid}", "Storage", false, false},
	{"POST", "/api/v1/storage/migrations/{migrationUid}/adjudicate", "Storage", false, false},

	// ---- internal/api/storage_grants.go(naslo-oivm.1;§6.1 授权管理只归
	// NAS Admin,全族 admin-only。直接授权行 + 继承来源标注,域
	// ListInheritedGrants 与 EffectiveStorageRW 同一事实源;路由挂
	// /api/v1/storage/spaces/{uid}/grants 显式 pattern——对票面字面的
	// 偏差裁决见 api/storage_grants.go 文件头,装配已接线) ----
	{"GET", "/api/v1/storage/spaces/{uid}/grants", "Storage", false, false},
	{"PUT", "/api/v1/storage/spaces/{uid}/grants/{subject}", "Storage", false, false},
	{"DELETE", "/api/v1/storage/spaces/{uid}/grants/{subject}", "Storage", false, false},

	// ---- internal/api/bundle.go(naslo support 面) ----
	{"POST", "/api/v1/support/bundles", "Support", false, false},
	{"GET", "/api/v1/support/bundles/{id}", "Support", false, false},
	{"GET", "/api/v1/support/bundles/{id}/download", "Support", false, false},

	// ---- internal/api/certs.go(TLS 证书管理面) ----
	{"GET", "/api/v1/certs", "Certs", false, false},
	{"POST", "/api/v1/certs/self-signed", "Certs", false, false},
	{"POST", "/api/v1/certs/import", "Certs", false, false},
	{"POST", "/api/v1/certs/rollback", "Certs", false, false},

	// ---- internal/api/network.go(网络观察/变更面) ----
	{"GET", "/api/v1/network", "Network", false, false},
	{"POST", "/api/v1/network/changes/preview", "Network", false, false},
	{"POST", "/api/v1/network/changes/apply", "Network", false, false},
	// 远程修改安全流程(naslo-dz8.2,§10):confirm=确认动词(撤销定时
	// 回退;变更族 admin 门),pending=未决回退状态读面(会话门)。
	{"POST", "/api/v1/network/changes/confirm", "Network", false, false},
	{"GET", "/api/v1/network/changes/pending", "Network", false, false},

	// ---- internal/api/audit.go(审计读面,admin 门) ----
	{"GET", "/api/v1/audit-events", "Audit", false, false},

	// ---- internal/api/logs.go(naslo-uty.11,NAS 运行日志 journal 读面,
	// admin 门;面已建成,装配接线归后续批次——Unwired 缺席钉,接线同批
	// 翻正) ----
	{"GET", "/api/v1/system-logs", "System", false, false},

	// ---- internal/api/search.go(naslo-d9x.7) ----
	{"PUT", "/api/v1/search/policies/{folderUid}", "Search", false, false},
	{"DELETE", "/api/v1/search/policies/{folderUid}", "Search", false, false},
	{"POST", "/api/v1/search/query", "Search", false, false},
	{"POST", "/api/v1/search/reindex", "Search", false, false},

	// ---- internal/api/media.go(官方影音产品面,naslo-6xx.3/6xx.6.2/6xx.11;
	// openRoutes:CSRF 门逐面包裹,不在 /api/v1 统一门内) ----
	{"GET", "/api/media/home", "Media", false, false},
	{"GET", "/api/media/libraries", "Media", false, false},
	{"POST", "/api/media/libraries", "Media", false, false},
	{"PATCH", "/api/media/libraries/{id}", "Media", false, false},
	{"DELETE", "/api/media/libraries/{id}", "Media", false, false},
	{"POST", "/api/media/libraries/{id}/scan", "Media", false, false},
	{"GET", "/api/media/scan", "Media", false, false},
	{"GET", "/api/media/items", "Media", false, false},
	{"GET", "/api/media/items/{id}", "Media", false, false},
	{"GET", "/api/media/search", "Media", false, false},
	{"POST", "/api/media/items/{id}/favorite", "Media", false, false},
	{"DELETE", "/api/media/items/{id}/favorite", "Media", false, false},
	{"POST", "/api/media/items/{id}/played", "Media", false, false},
	{"DELETE", "/api/media/items/{id}/played", "Media", false, false},
	{"POST", "/api/media/playback/{id}/prepare", "Media", false, false},
	{"POST", "/api/media/playback/{id}/start", "Media", false, false},
	{"POST", "/api/media/playback/{id}/progress", "Media", false, false},
	{"POST", "/api/media/playback/{id}/stop", "Media", false, false},
	{"GET", "/api/media/resources/{ticket}", "Media", false, false},
	{"POST", "/api/media/playlists", "Media", false, false},
	{"PATCH", "/api/media/playlists/{id}", "Media", false, false},
	{"DELETE", "/api/media/playlists/{id}", "Media", false, false},
	{"GET", "/api/media/playlists/{id}/items", "Media", false, false},
	{"POST", "/api/media/playlists/{id}/items", "Media", false, false},
	{"DELETE", "/api/media/playlists/{id}/items", "Media", false, false},
	{"POST", "/api/media/collections", "Media", false, false},
	{"DELETE", "/api/media/collections/{id}", "Media", false, false},
	{"POST", "/api/media/collections/{id}/items", "Media", false, false},
	{"DELETE", "/api/media/collections/{id}/items", "Media", false, false},
	{"POST", "/api/media/items/{id}/download", "Media", false, false},
	// Shows 族读面(naslo-6xx.35;可选能力面 MediaShowsBackend,缺席 501)
	{"GET", "/api/media/nextup", "Media", false, false},
	{"GET", "/api/media/items/{id}/similar", "Media", false, false},
	{"GET", "/api/media/items/{id}/seasons", "Media", false, false},
	{"GET", "/api/media/items/{id}/episodes", "Media", false, false},

	// ---- internal/api/photos.go(官方相册产品面;openRoutes 同姿势) ----
	{"GET", "/api/photos/timeline/buckets", "Photos", false, false},
	{"GET", "/api/photos/timeline/bucket", "Photos", false, false},
	{"GET", "/api/photos/assets/{id}", "Photos", false, false},
	{"GET", "/api/photos/assets/{id}/thumbnail", "Photos", false, false},
	{"GET", "/api/photos/assets/{id}/original", "Photos", false, false},
	{"GET", "/api/photos/assets/{id}/video", "Photos", false, false},
	// 资产 mutation(naslo-6xx.18):批量收藏/归档折算、单资产描述、
	// force=false 入回收站——用户内容面,同姿势。
	{"PUT", "/api/photos/assets", "Photos", false, false},
	{"PUT", "/api/photos/assets/{id}", "Photos", false, false},
	{"DELETE", "/api/photos/assets", "Photos", false, false},
	{"POST", "/api/photos/uploads/check", "Photos", false, false},
	{"POST", "/api/photos/uploads", "Photos", false, false},
	{"GET", "/api/photos/albums", "Photos", false, false},
	{"POST", "/api/photos/albums", "Photos", false, false},
	{"GET", "/api/photos/albums/{id}", "Photos", false, false},
	{"PATCH", "/api/photos/albums/{id}", "Photos", false, false},
	{"DELETE", "/api/photos/albums/{id}", "Photos", false, false},
	// 相册内容/共享 mutation(72f5d15 naslo-6xx 批欠账,naslo-zw8w 补登):
	// 批量加/删相册照片、可共享 Naslo 用户枚举(仅相册 owner)、分享/
	// 取消共享(角色仅 editor 或 viewer)。
	{"PUT", "/api/photos/albums/{id}/assets", "Photos", false, false},
	{"DELETE", "/api/photos/albums/{id}/assets", "Photos", false, false},
	{"GET", "/api/photos/albums/{id}/share-users", "Photos", false, false},
	{"PUT", "/api/photos/albums/{id}/users", "Photos", false, false},
	{"DELETE", "/api/photos/albums/{id}/users/{userId}", "Photos", false, false},
	{"POST", "/api/photos/search", "Photos", false, false},
	{"GET", "/api/photos/people", "Photos", false, false},
	{"GET", "/api/photos/people/{id}", "Photos", false, false},
	{"GET", "/api/photos/memories", "Photos", false, false},
	{"GET", "/api/photos/map", "Photos", false, false},
	{"GET", "/api/photos/libraries", "Photos", false, false},
	{"POST", "/api/photos/libraries", "Photos", false, false},
	{"PATCH", "/api/photos/libraries/{id}", "Photos", false, false},
	{"DELETE", "/api/photos/libraries/{id}", "Photos", false, false},
	{"POST", "/api/photos/libraries/{id}/scan", "Photos", false, false},
	{"POST", "/api/photos/trash/restore", "Photos", false, false},
	{"POST", "/api/photos/trash/empty", "Photos", false, false},
}

// ErrorCode 是 wire 错误词表的一行:稳定 code + errs.Define 钉死的固定
// HTTP 状态。
type ErrorCode struct {
	Code   string
	Status int
}

// ErrorCodes 是 internal/errs 全部 Declare/Define 词表的逐字镜像
// (2026-10-06 对照;来源 = errs.go init 表 + 各 domain/api 包 init 的
// Declare/Define 调用,grep errs.Declare 全仓清点)。apidoc_test.go 逐条
// 以 errs.Code(code).HTTPStatus() 活体核对状态映射;注意:errs 注册表无
// 公开枚举出口(private map,本票写集不扩 errs 包),新增词表行须手工
// 同步本表 + spec 枚举——三处不一致时钉测红。
var ErrorCodes = []ErrorCode{
	// internal/errs/errs.go init 基础表(22)。
	{"RESOURCE_VERSION_CONFLICT", 409},
	{"DEPENDENCY_BLOCKED", 409},
	{"ALREADY_EXISTS", 409},
	{"OPERATION_IN_PROGRESS", 409},
	{"NOT_FOUND", 404},
	{"PERMISSION_DENIED", 403},
	{"SCHEMA_INVALID", 422},
	{"UNSUPPORTED", 422},
	{"NOT_IMPLEMENTED", 501},
	{"OBSERVATION_STALE", 409},
	{"OPERATION_UNCERTAIN", 503},
	{"PRECONDITION_REQUIRED", 428},
	{"IDEMPOTENCY_KEY_REQUIRED", 400},
	{"IDEMPOTENCY_KEY_REUSED", 409},
	{"PAYLOAD_TOO_LARGE", 413},
	{"MALFORMED_BODY", 400},
	{"UNAUTHORIZED", 401},
	{"UNSUPPORTED_MEDIA_TYPE", 415},
	{"METHOD_NOT_ALLOWED", 405},
	{"TIMEOUT", 504},
	{"SERVER_BUSY", 503},
	{"INTERNAL", 500},
	// internal/api/files.go(Files 读面,naslo-d9x.3)。
	{"RESCAN_REQUIRED", 410},
	{"OBJECT_TOKEN_EXPIRED", 410},
	{"OBJECT_GONE", 410},
	{"OBJECT_DRIFTED", 410},
	{"RANGE_NOT_SATISFIABLE", 416},
	// internal/domain/files/upload.go(传输面,naslo-d9x.4)。
	{"CHUNK_OFFSET_CONFLICT", 409},
	{"QUOTA_EXCEEDED", 507},
	{"TARGET_OCCUPIED", 409},
	{"COMMIT_UNCERTAIN", 503},
	{"STAGING_DRIFTED", 409},
	// internal/domain/files/trash.go(回收站域码)。
	{"TRASH_DISABLED", 409},
	{"TRASH_UNSETTLED", 409},
	{"TRASH_NOT_ACTIVE", 409},
	{"TRASH_DRIFT", 409},
	{"SOURCE_MISSING", 404},
	// internal/domain/files/datapath.go。
	{"OBJECT_UNREACHABLE", 409},
	{"MOUNT_BOUNDARY", 403},
	// internal/domain/files/extract.go(归档解压路径逃逸)。
	{"ARCHIVE_ESCAPE", 403},
	// internal/domain/protection(snapshot/restore/external/configexport)。
	{"SNAPSHOT_UNSUPPORTED", 409},
	{"RESTORE_CONFLICT", 409},
	{"EXTERNAL_UNSUPPORTED", 409},
	{"CONFIG_ARCHIVE_INVALID", 422},
	// internal/domain/sync/ports.go + resolve.go。
	{"DESTINATION_CHANGED", 409},
	{"DESTINATION_MISSING", 409},
	{"SOURCE_UNSTABLE", 503},
	// internal/domain/sync/recovery.go + resolve.go(naslo-ou06n:resolve 面
	// 预算/取消到点的 Operation failed 终态码;RunSync 侧 run 行的
	// RecoveryCauseCanceled 同词)。
	{"PASS_CANCELED", 503},
	// internal/domain/sync/capability.go + internal/providers/syncsftp
	// (naslo-dpt.7 词表,naslo-v6y 面上 wire)。
	{"CAPABILITY_UNSUPPORTED", 501},
	{"SFTP_HOST_KEY_MISMATCH", 502},
	// internal/domain/storage(identity/bindings/mountprobe/migration/
	// import/destructive_gate/quota)。
	{"IDENTITY_AMBIGUOUS", 409},
	{"SPACE_NOT_MANAGED", 409},
	{"MOUNT_TARGET_UNRESOLVED", 409},
	{"MIGRATION_WRITE_WINDOW_OPEN", 409},
	{"MIGRATION_VERIFY_FAILED", 409},
	{"MIGRATION_NOT_ADJUDICABLE", 409},
	{"IMPORT_BLOCKED", 409},
	{"DEVICE_IDENTITY_MISMATCH", 409},
	{"SYSTEM_DEVICE_PROTECTED", 409},
	{"DEVICE_REFERENCED", 409},
	{"STORAGE_QUOTA_EXCEEDED", 507},
	{"NESTED_MOUNTS", 409},
	// internal/domain/identity。
	{"CREDENTIAL_INVALID", 500},
	{"BOOTSTRAP_CLAIM_ESTABLISHED", 409},
	{"SECRET_KEY_INVALID", 500},
	{"ALLOCATOR_FROZEN", 503},
	// internal/domain/certs、system、network、recovery、notify。
	{"CERT_MATERIAL_INVALID", 422},
	{"CERT_ANCHOR_DAMAGED", 500},
	{"SETTING_INVALID", 422},
	{"HOST_COMMAND_FAILED", 502},
	{"NETWORK_SOURCE_FAILED", 502},
	{"NETWORK_OBSERVATION_MALFORMED", 502},
	{"NETWORK_INTENT_INVALID", 422},
	{"NETWORK_APPLY_BLOCKED", 409},
	{"RECOVERY_ARCHIVE_INVALID", 422},
	{"LIFECYCLE_CONFLICT", 409},
	{"UPGRADE_FAILED", 500},
	{"UPGRADE_PACKAGE_INVALID", 422},
	// internal/platform 与 providers。
	{"PROBE_UNAVAILABLE", 503},
	{"REMOTE_MOUNT_UNRESOLVED", 409},
	{"SUPPORT_GRANT_CONSUMED", 410},
	{"SUPPORT_GRANT_EXPIRED", 410},
	{"PKG_CONFIRMATION_REQUIRED", 409},
	{"CONTAINER_RUNTIME_UNAVAILABLE", 503},
	{"CONTAINER_ENGINE_UNSUPPORTED", 422},
	{"RESTIC_HISTORY_UNKNOWN", 409},
	{"RESTIC_SOURCE_ERRORS", 422},
	{"CONFIG_VAULT_AUTH_FAILED", 422},
	{"CONFIG_VAULT_ENCRYPT_FAILED", 422},
	{"RESOURCE_CONFLICT", 409},
	{"IDENTITY_CHANGED", 409},
	{"IDENTITY_DISPUTED", 409},
	{"IDENTITY_UNVERIFIED", 409},
	// internal/providers/zfs/ops.go(池级效应词,naslo-vk1e)。
	{"POOL_BUSY", 409},
	{"POOL_IDENTITY_MISMATCH", 409},
	// internal/providers/instance/scope.go(binding 级授权面,naslo-lim.2;
	// 实例级动作未取得对应范围的授权——拒绝携带完整影响面 details)。
	// internal/helper/errors.go。
	{"HELPER_CONFIG_INVALID", 500},
	{"HELPER_IDENTITY_REFUSED", 403},
	{"ACTION_UNKNOWN", 404},
	{"HELPER_GATE_REFUSED", 422},
	{"INVOCATION_FAILED", 500},
	{"INVOCATION_UNCERTAIN", 503},
	{"HELPER_IN_USE", 409},
	{"HELPER_GUARD_UNAVAILABLE", 500},
	// internal/executil/codes.go。
	{"EXEC_CLASS_UNREGISTERED", 500},
	{"EXEC_ARGV_REJECTED", 422},
	{"EXEC_ENV_REJECTED", 422},
	{"EXEC_START_FAILED", 500},
	{"EXEC_CANCELLED", 503},
	{"EXEC_TIMEOUT", 504},
	{"EXEC_KILLED", 503},
	{"EXEC_UNCERTAIN", 503},
	// internal/sqlite/open.go + instancelock.go。
	{"RECOVERY_REQUIRED", 503},
	{"INSTANCE_HELD", 409},
}

// MobileEndpoints 是 docs/mobile-scope.md §2.1 A1–A8(含 §6 逐条 grep 复验
// 行)引用的端点子集:mobile T3(naslo-0t4.5.3)客户端以这些为 v1 面锚。
// 本清单硬编码自该文档(出处逐行注记),apidoc_test.go 钉它们全部出现在
// Routes——spec 缺任何一条即红。
var MobileEndpoints = []Route{
	// A1 登录会话(mobile-scope.md §2.1 A1、§6 auth.go:238)。
	{"POST", "/api/v1/login", "Auth", false, false},
	// A1 第二因子管理面(§6 totp.go:121-123)。
	{"POST", "/api/v1/account/totp/setup", "Auth", false, false},
	{"POST", "/api/v1/account/totp/enable", "Auth", false, false},
	{"POST", "/api/v1/account/totp/disable", "Auth", false, false},
	// A2 Files(§2.1 A2、§6 files.go:241-243;naslo-tijz 写面:浏览之外
	// 的新建/重命名/删除/移动/复制/批操作,域内逐请求授权)。
	{"POST", "/api/v1/files/list", "Files", false, false},
	{"POST", "/api/v1/files/stat", "Files", false, false},
	{"POST", "/api/v1/files/read", "Files", false, false},
	{"POST", "/api/v1/files/mkdir", "Files", false, false},
	{"POST", "/api/v1/files/create", "Files", false, false},
	{"POST", "/api/v1/files/rename", "Files", false, false},
	{"POST", "/api/v1/files/delete", "Files", false, false},
	{"POST", "/api/v1/files/move", "Files", false, false},
	{"POST", "/api/v1/files/copy", "Files", false, false},
	{"POST", "/api/v1/files/batch", "Files", false, false},
	// A3 tus 上传:创建、offset 权威读、追加/末块发布、termination。
	{"POST", "/api/v1/uploads/", "Uploads", false, false},
	{"PATCH", "/api/v1/uploads/{uid}", "Uploads", false, false},
	{"HEAD", "/api/v1/uploads/{uid}", "Uploads", false, false},
	{"DELETE", "/api/v1/uploads/{uid}", "Uploads", false, false},
	{"POST", "/api/v1/uploads/{uid}/adjudicate", "Uploads", false, false},
	// A4 官方相册直传入口(§2.1 A4、§6 photos.go:314-315)。
	{"POST", "/api/photos/uploads", "Photos", false, false},
	{"POST", "/api/photos/uploads/check", "Photos", false, false},
	// A5 状态首页/前台 SSE/Backup 只读 + 任务手动控制(naslo-y6b1;§2.1
	// A5、§6 status.go:142、events.go:126、backup.go:313-314;写动词
	// admin 角色门,无权限时移动端只呈现允许读取的信息)。
	{"GET", "/api/v1/status", "System", false, false},
	{"GET", "/api/v1/events", "System", false, false},
	{"GET", "/api/v1/backup/tasks", "Backup", false, false},
	{"GET", "/api/v1/backup/tasks/{taskUid}/points", "Backup", false, false},
	{"POST", "/api/v1/backup/tasks/{taskUid}/run", "Backup", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/run", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/pause", "Sync", false, false},
	{"POST", "/api/v1/sync/jobs/{jobUid}/resume", "Sync", false, false},
	{"GET", "/api/v1/sync/jobs/{jobUid}/runs", "Sync", false, false},
	// A6 站内通知读面(§2.1 A6、§6 notify.go:145-147)。
	{"GET", "/api/v1/notifications", "Notifications", false, false},
	{"GET", "/api/v1/notifications/unread-count", "Notifications", false, false},
	{"POST", "/api/v1/notifications/{uid}/read", "Notifications", false, false},
	// A7 Task Center/操作台(§2.1 A7、§6 operations.go:193-195)。
	{"GET", "/api/v1/operations", "Operations", false, false},
	{"GET", "/api/v1/operations/{uid}", "Operations", false, false},
	{"POST", "/api/v1/operations/{uid}/cancel", "Operations", false, false},
	{"POST", "/api/v1/operations/{uid}/confirm", "Operations", false, false},
	// A8 Push 设备登记/注销(§2.1 A8、§6 push_devices.go:106-108)。
	{"GET", "/api/v1/push-devices", "Notifications", false, false},
	{"POST", "/api/v1/push-devices", "Notifications", false, false},
	{"DELETE", "/api/v1/push-devices/{id}", "Notifications", false, false},
}
