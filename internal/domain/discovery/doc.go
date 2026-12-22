// Package discovery — LAN discovery 服务端公告（naslo-dz8.3，docs/architecture.md
// §11.2）：把「本 NAS 存在于这些地址」如实宣告给局域网，供移动端自动发现。
//
// 协议契约 = 客户端已钉死的探测形（不臆测第二协议）：移动端不做
// SSDP/mDNS/UDP 广播——mobile/lib/src/lan/lan_discovery.dart 的发现就是
// 对私有 IPv4 /24 × 端口 8090 逐地址发无鉴权 GET /healthz（healthzProbe：
// `baseUrl.replace(path: '/healthz')`，"200 = alive, 405 = wrong method"），
// 候选集合由 subnetCandidatesFromAddresses 用 `(a == 10) || (a == 192 && b ==
// 168) || (a == 172 && b >= 16 && b <= 31)` 与 `ports = const [8090]` 钉死。
// 因此服务端的「公告」就是：在每个 RFC1918 IPv4 地址的 8090 端口上应答
// GET /healthz。响应体客户端逐字不读（`res.drain<void>()`）——它只消费
// 「这个地址活着」这一事实；公告体是给人与调试面的最小服务标识。
//
// 信任边界（§11.2 逐字）：「LAN discovery 只提供候选地址，不建立信任；
// 手动添加始终可用。……发现不包括公网穿透。」公告面是无鉴权面：它不
// 携带任何会话语义、不挂 /api/v1、不过 CSRF 门、与 nasd 管理面（明文
// loopback-only，§12 裁决）是两个监听。公告内容只有常量服务标识
// `{"service":"naslo"}`——NAS 名称、hostname、版本、序列号、用户事实、
// 凭据/密钥零进入（acceptance criteria：公告不泄露凭据/敏感信息；钉测
// 逐字节断言）。
//
// 诚实边界：接口枚举失败是观察失败——启动首轮枚举失败拒绝上线（公告
// 面既不能声明开也不能声明关）；运行期枚举失败保留既有公告集合并如实
// 留痕、下一拍重试（瞬态），绝不把「读不到」化妆成「没有地址」。逐地
// 址 bind 失败（别名地址被他人占用等）typed 留痕、其余地址照常公告——
// 部分覆盖是如实的观察事实，不是一个别名拔掉整台 NAS 上电路由的理由。
// 宿主没有任何 RFC1918 IPv4 地址是合法缺席：公告面诚实不开，日志留痕。
package discovery
