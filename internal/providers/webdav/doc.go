// Package webdav — WebDAV Provider:WebDAV binding 的实现与验证
// (naslo-0t4.4;docs/architecture.md §5.2)。形状照 smb/nfs Provider 逐件
// 裁剪;服务端形态以 §5.2 逐字裁决为准:
//
//	「WebDAV 使用专用协议后端,遵守同样的目录边界和授权;
//	  不因此引入 Core reverse proxy。」
//
// 加票面「自研或反代」——裁决 = 自研专用协议后端:golang.org/x/net/webdav
// 标准 WebDAV 实现(Class 1+2,仓内既有第三方依赖 x/crypto/x/sys 的同族,
// go.mod:x/net)以进程内监听器承载,协议服务直接打开宿主文件(§5.2:
// 协议服务直接打开文件,不经过 nasd 的路径检查)。没有外部服务进程、
// 没有配置文件中介:渲染产物(serving plan 的字节+digest)就是装载物
// 本身,digest 是确认基线(§3.2)锚。QNA 无 WebDAV 专项条款;SMB 的
// 「宿主/容器双形态」(QNA A8)没有 WebDAV 对应条款,本包不发明形态
// 选择——进程内即形态。
//
// 最低协议契约逐条对照(§5.2):
//   - 发现/导入:属域层(sharing binding 行)+ 装配扫描,不在本包;本包
//     提供其消费的渲染/观察词汇。
//   - 观察:observer.go 三级证据链——L1 运行代际自证(LoadedDigest=
//     期望代际;必要非充分)、L2 真实 HTTP 协议面探测(逐 mount
//     PROPFIND 207 + MKCOL 写轴,归属纪律:无本进程存活代际时不做
//     外部探测,第三方监听者永不冒充本 binding)、L3 装载 plan 重发射
//     digest;任一轴 Unknown → Unknown(不可观察≠健康)。
//   - 绑定启停:Apply(装载一代 plan:换代先退旧代→bind→serve→观察)
//     / Stop(退场;完成证明=端口重观察,HOST-010 同族;进程内 Serve
//     循环退出是直接内部证据,与端口佐证相悖时以直接证据裁决并如实
//     记录)。
//   - 安全配置变更:Apply 的渲染入口——mount 名/路径/端点/授权行全部
//     结构化、typed 拒绝注入形状(值不被"转义");写轴(ro/rw)在协议
//     面被 readOnlyFace 强制执行,逐主体授权被 authorizedFace 强制执行
//     (Basic 认证先于一切),OPTIONS 只如实宣告 Class 1。
//   - 实际效果验证:L2 的逐 mount 探测 = binding 的实际效果证据;
//     mount 缺席(404)或写轴与 plan 相悖 = NotServed 确证负。
//
// 数据面边界(boundary.go,§5.2「无法落实所承诺边界时不能开放」):
// x/net 的默认 Dir 实现自认不防 symlink 逃逸(文档逐字),直接开放即
// fail-open。boundedFS 以 no-follow 包装落实边界:父链逐段 Lstat 复验、
// 末段 O_NOFOLLOW、symlink 对协议面不可见(404 不泄露边界形状)、根自
// 身不可删/不可建。残余 TOCTOU(并发替换中间组件)诚实声明在 boundary.go,
// openat2 加固记为后续硬化项。
//
// 授权面(naslo-klu;§5.2「遵守同样的目录边界和授权」的落地):
//   - 逐主体授权行:MountSpec.Access(主体 → RW/RO/NONE/DENY 四态产品
//     词汇,照 smb ShareSpec.Access 形态)→ 渲染为 plan 的 authz 行;
//     空集/全 NONE+DENY/重复/矛盾行 typed 拒绝(PermFaceFrom 对称,
//     fail-open 纪律:渲染一个无准入门的 mount 不成立)。映射语义、
//     「未授权 vs deny」的 wire 同形与源字节区分,见 authz.go。
//   - 协议面强制:authorizedFace(server.go)——Basic 解析 → 凭据核验
//     (CredentialFace)→ 授权行匹配;401 挑战与 403 的语义分配、反枚
//     举的统一挑战形状见其类型注释。凭据核验缝由装配层接线(plan 字节
//     零口令物,照 smb passdb 外置纪律;生产实现 = 身份域
//     auth.Store.AuthenticatePassword 的布尔包装),未接线时编译期
//     typed 拒绝(fail-closed)。观察面探测凭据(ProbeCredential)同样
//     装配层接线,不接线时 L2 如实 Unknown(不可观察 ≠ 健康)。
//   - 失败节流(naslo-s5y20):CredentialFace 合同包含按 (principal, peer)
//     的失败节流;核验面未携带 PeerCredentialFace 时 compileGeneration
//     强制补 ThrottledCredentialFace(键=principal+peer、滚动窗 5 次、
//     指数退避 1s→60s、退避窗口内不跑口令工作、成功即清账、键集有界)。
//     socket 对端取 RemoteAddr,永不读可转发 header;节流拒绝与坏口令/
//     未知主体同形 401。语义与理由见 auththrottle.go。
//   - 端点可信声明:非 loopback 字面端点携带 mount 时,Render 要求
//     Endpoint.Trusted(装配层显式声明,渲染器不发明暴露面;选型依据
//     在 Endpoint.Trusted 注释)。
//
// 授权面的诚实边界(per-uid,钉死):WebDAV 服务是本进程内的单服务
// 形态,做不到逐请求换宿主 uid 去打内核 DAC(faccessat 不伪造)——
// 授权行是 NAS 面的承诺(协议面逐请求强制,本包真实落实),内核 DAC
// 则由服务进程的宿主凭据统一裁决;因此协议面放行的写落到宿主文件上
// 时,其 POSIX 属主/权限位是服务进程视角,不是协议主体的视角。这与
// smb 的形态事实同构(smbd 以单一服务身份打开文件,valid users 是协议
// 面准入,不是 POSIX uid 强制);真正的逐宿主 uid 隔离属共享目录的
// 属主/权限管理(域层职责),不在本 Provider 的诚实承诺内。
//
// 已落组件:
//   - renderer.go:serving plan 纯渲染器(结构化输入→确定性字节+SHA-256
//     digest;mount 名是 URL 段、路径是宿主绝对路径、授权行是四态产品
//     词汇,结构字符 typed 拒绝,不转义绕过;可信界面门);
//   - authz.go:授权行 → 渲染面映射(AuthzFaceFrom)+ 凭据核验缝
//     (CredentialFace/ProbeCredential);
//   - auththrottle.go:CredentialFace 的失败节流包装
//     (ThrottledCredentialFace / PeerCredentialFace;naslo-s5y20);
//   - boundary.go:boundedFS no-follow 文件系统边界(数据面逃逸限制);
//   - server.go:authorizedFace(逐主体授权门)+ readOnlyFace(写族 403
//     先于一切 fs 触达;OPTIONS 只宣告 Class 1)+ 一代 plan 的编译与
//     监听生命周期(Server 同时是观察面的 LoadedFace 自证源);
//   - observer.go:三级证据链 + plan 语法解析(golden 钉测,含 authz
//     行读回)+ availability 折叠(storage 既有词汇);
//   - control.go:Apply(换代管线,bind 失败=确证失败)/ Stop(端口重
//     观察完成证明)/ Observe(独立重观察),三态回执,观察不重放。
//
// 命令面诚实缺省:本 Provider 零外部二进制、零子进程,没有 executil
// 注册面——与 smb.*/nfs.* 命名空间天然不相交(多协议并存的隔离下限);
// cancel-safety 词汇不适用(没有可杀的子进程;在途请求由 ctx/Shutdown
// 有界收场)。与 SMB 并存 e2e 属装配层(cmd/nasd)验收,不在本包绿域。
//
// 装配事实(naslo-bv87 落地):生产装配在 cmd/nasd(已退役,naslo-mht4)/webdavwiring.go——
// §5.2「同一实例写入串行」由装配层 instance.Coordinator 承载(本包
// Control.mu 只保护 live/lastInput 指针,Apply 的换代/装载/观察在锁外,
// 并发 Apply 可互相停掉对方刚 bind 的代,串行承诺不在本包);凭据核验缝
// (Control.Credentials)接线身份域口令面;观察面探测凭据(Control.Probe)
// 生产未接线——L2 对携带 mount 的面如实 Unknown(不可观察 ≠ 健康),
// 探测凭据的供给是产品决定,不在装配。自研进程内承载与 SFTPGo 的
// WebDAV/HTTP 承载路线的关系仍无裁决记录(architecture.md §5.2 的共用
// 实例例是 SFTPGo 形态的描述);当前装配只把本包作为 WEBDAV 协议腿;
// 当前生产装配见 internal/managercore/sharingwiring_webdav.go(Manager
// 进程内,凭据经 Core 服务通道核验)。
//
// ── 装配义务清单(naslo-s5y20;WebDAV 腿重接线到非 loopback 之前必须
// 逐条成立,任一条缺席即重接线票验收不通过)────────────────────────
//
//  1. 凭据核验缝必须接线(Control.Credentials ≠ nil):plan 携带 mount
//     而核验缝缺席是编译期 typed 拒绝(fail-closed)。
//  2. 失败节流必须成立:核验面实现 PeerCredentialFace,或用
//     ThrottledCredentialFace 包装裸核验面。compileGeneration 对未携带
//     PeerCredentialFace 的核验面强制补包装——这是兜底,不是免票:
//     装配若在包装外再用自己的语义覆盖节流(如自行实现 PeerCredentialFace
//     却无退避),必须等价满足 auththrottle.go 的合同(键=principal+peer、
//     指数退避、窗口内不跑口令工作、成功即清账、拒绝同形)。
//  3. 非 loopback 字面端点必须同时显式声明 Endpoint.Trusted(渲染器门,
//     naslo-klu ①);授权行必须至少授予一个 RW/RO 主体(AuthzFaceFrom)。
//  4. 观察面探测凭据(Control.Probe)在非 loopback 暴露时建议接线;不接线
//     时 L2 如实 Unknown(不可观察 ≠ 健康,不是"在服务"的代名词)。
//  5. 端点/来源事实只取 socket 对端:不得把 X-Forwarded-For 一类可转发
//     header 传给核验面(PeerCredentialFace 的 peer 语义)。
//  6. 重接线后的验收必须覆盖:同 (principal, peer) N 次错口令后正确口令
//     被同一 401 拒绝(auththrottle_test.go 的 TestBasicAuthFailureThrottle
//     RefusesCorrectPassword 即该腿的 Provider 侧证词);401 形状对未知
//     主体/坏口令/节流拒绝三者不可区分。
//
// 参见 docs/architecture.md §5.2;docs/lessons/config-mutation.md;
// docs/lessons/sharing-apps.md。
package webdav
