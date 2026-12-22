// Package jellyfin 是 Jellyfin 官方集成 App 的深度集成实现
// (naslo-6xx.6;契约基线 docs/integrated-apps/jellyfin.md §5.1–§5.13,
// 共有设计 docs/integrated-apps/README.md §1–§4/§7–§13)。
//
// # 层位裁决(README §12 与 architecture.md §7 逐字约束)
//
//   - 策展数据(镜像/端口/存储映射/健康契约)与 compose 声明仍在
//     naslo/integrations/jellyfin(6xx.4 样例包,本包经 curated 别名
//     复用,不在样例骨架上薄皮扩展);
//   - 本包 = 深度集成:API 客户端(§5.1)、实例初始化(§5.2)、用户与
//     策略(§5.3)、Quick Connect session(§5.4)、媒体库(§5.5 含
//     §5.5.1 ACL 映射)、影音浏览(§5.6)、播放准备(§5.7)、播放资源
//     网关(§5.8)、播放状态(§5.9)、备份恢复(§5.11)与协调状态持久面
//     (README §3 固定状态模型,v025 迁移);
//   - 不建设通用 MediaEngine/Integration SDK(README §12;QNA F10):
//     全部专有知识局部于本包,第二个官方集成出现时复制目录形状。
//
// # 凭据分层(README §2.2,验收红线)
//
//   - 管理 key(Jellyfin API key)仅控制面:实例初始化、用户/策略、
//     媒体库、备份、会话撤销;
//   - 内容请求一律走映射普通用户的 Quick Connect session token
//     (§5.4),token 经注入的 CredentialSealer 密封落库;
//   - 结构性隔离:controlPlane() 与 userSession() 是两个不同的调用
//     面,内容方法只存在于用户 session 面;401/403 不用管理凭据自动
//     重试(README §8:客户端永不自动改用管理凭据,原则 5 拒绝
//     fail-open)——网关与浏览面对上游 401/403 只做 typed 上抛。
//
// # 错误纪律(README §9,lessons 原则 4/5/6)
//
// 上游错误有限归一化:传输失败/5xx → DEPENDENCY_BLOCKED(诚实携带观
// 测状态码);401 → UNAUTHORIZED(backend_auth_invalid);403 →
// PERMISSION_DENIED;404 → NOT_FOUND;契约外版本 → UNSUPPORTED
// (backend_contract_mismatch);写入读回不一致 → 如实报错不折叠。
// 无自动重试:调用方决定重试语义;瞬态(Jellyfin 备份与扫描互斥等)
// 在消息里携带可行动的上游原因。
//
// # 实测钉死(lessons 原则 9,本机 docker jellyfin/jellyfin == 12.1.0
// 真容器逐条观测,证据 /tmp 逐字存证,竖切测试持续守护)
//
//   - 所有请求必须携带 MediaBrowser Authorization 头且含 DeviceId
//     (缺失即上游 ArgumentNullException);token 用同一头 Token 字段;
//   - POST /Users/{id}/Policy 必须回写完整 UserPolicy(Authentication
//     ProviderId/PasswordResetProviderId 缺失被 400 拒),写后读回验证;
//   - GET /Items/{id} 必须携带 userId 查询参数(缺失上游 400);
//   - Direct play 时 PlaybackInfo 响应不含任何 URL(只有能力旗标),
//     播放 URL 走公开的 /Videos/{id}/stream 路由(官方客户端同款行
//     为,实机 206/Range 钉死);转码 URL 只信响应里的 TranscodingUrl,
//     不自行拼 HLS 路由(§5.7 禁令);
//   - TranscodingUrl/HLS 各级子资源把用户 token 以 ApiKey= 明文内嵌
//     ——网关剥除并再 ticket 化(§5.8);
//   - 会话撤销 = POST /Sessions/Logout(用户自己的 token;12.1 无
//     DELETE /Sessions/{id} 路由,实机 404);
//   - POST /Backup/Create 与库扫描互斥(扫描中 500,消息逐字可辨);
//     GET /Backup/Manifest?path= 返回清单;POST /Backup/Restore 要求
//     {ArchiveFileName},恢复会使服务端重启(§5.11 恢复后重验)。
package jellyfin
