// Package appnet — rootless Podman 应用网络跨网隔离的节点侧实施
// (naslo-6xx.7,架构 §7 用户 2026-10-06 裁决)。本包由独立测试和 VM
// 场景使用：不同应用的容器网络默认互不可达、不设应用间白名单;节点
// 受控执行的 nftables 在实际承载转发的 network namespace 内默认拒绝
// 跨应用流量,保留应用栈内通信、nasd 到托管后端的受控通路及应用出网;
// 规则随应用网络生命周期变更并读回确认,不能确认隔离时拒绝启动。
// 产品支持的 rootful Docker 由引擎 bridge 规则承担隔离,生产生命周期
// 不调用本包;Podman shim 在产品运行时 typed 拒绝。
//
// # 转发面在哪(实机钉死,tests/vm nas-a nas-app 档,2026-10-07)
//
// 本包的实机测试运行时是 rootless Podman(lib.sh D6 档判据)。rootless 引擎的
// 全部应用网 bridge(veth、转发、NAT)都在一个共享的 rootless netns 内:
// $XDG_RUNTIME_DIR/containers/networks/rootless-netns/rootless-netns
// (podman 5.4.2 netavark 后端实测:pasta 以 --netns 挂该路径;aardvark-dns
// 与全部容器 veth 的 netns inode 与该文件一致;bridge podman1 10.89.0.1/24
// 与 podman2 10.89.1.1/24 同在此 netns,跨网流量经其 FORWARD 链默认放行
// ——修前红:跨应用 ICMP/HTTP/TCP 全可达,tests/vm/build/
// network-isolation-20261006-162800.log 腿3 逐字)。该 netns 归引擎用户的
// user namespace 所有,因此受控执行面 = 以引擎用户身份
// `podman unshare nsenter --net=<rootless-netns> nft …`(实测引擎用户
// 无需任何宿主特权即可读写该 netns 的 nftables;宿主 netns 不需要也不
// 可达——nasd 无能力,规则不许假设宿主默认 namespace 可见,票注实现约束)。
// rootful Docker 的跨 bridge 隔离是引擎自身链(DOCKER-ISOLATION),契约
// 测试已在 rootful 形态钉死(两集成 network_isolation_test.go),不在本包
// 执行面内。
//
// # 规则形状(最小、精确、不碰外部规则)
//
// 独立自有表 inet naslo_app_iso(不触碰 netavark/docker 的表),其
// FORWARD 挂点(priority filter+10)只放跨应用的成对 drop:对每对有序
// 的不同应用网子网各一条
//
//	ip saddr <A> ip daddr <B> drop
//
// 于是:栈内通信(同网源目)不匹配任何规则、nasd 私有通路(宿主侧进
// 入应用网,源地址不是另一应用网的子网)不匹配、应用出网(目的不是
// 另一应用网)不匹配——三条保留面零触碰,且缺省新应用网加入即被成对
// 规则覆盖(规则集由 Plan 从全部应用网子网整体重铸,无白名单)。子网
// 形状只收 IPv4(策展网络为 v4-only IPAM;v6 应用网 typed 拒绝 =
// fail-closed,不虚设覆盖)。重叠子网拒绝(成对模型前提)。
//
// # 写后必观察与 fail-closed
//
// Ensure 的次序:读(表在场?)→ 删(旧表)→ 写(一批 nft 脚本)→
// 再读(nft list table)→ 与 Plan 重铸的期望形态逐字对账;执行失败、
// 读回不可得、对账不符一律 typed 错误上抛——调用方(应用生命周期缝)
// 必须以"不能确认隔离即拒绝启动"消费该错误,绝不把未确认的隔离当成功。
//
// # 执行边界
//
// 本包提供 rootless Podman nftables 的纯合成/对账函数(Plan/Ruleset/
// VerifyReadback)与注入执行缝(RunFunc)的 Ensure,供独立契约测试和 VM
// 场景执行。产品容器引擎裁决只支持 Docker(tp9),生产 apps.Runtime 不
// 接入本包;Podman shim 经 container provider engineGate typed 拒绝。
//
// managercore 装配仍在 podman + 引擎用户 runtime 目录 + nft 三事实齐备
// 时注册 appnet.ClassNft(naslo-f57y4):该注册是受控死重——生产不消费
// (上面的 Runtime 裁决),它保留给 integrations/ 的 network_isolation
// 竖切与未来 Podman 裁决;撤掉它会让竖切失去受控执行类。「生产不接入」
// 与「类注册在案」因此不矛盾:注册是执行能力事实,激活点不在生产
// Runtime。
//
// Docker 契约在 integrations/*/network_isolation_test.go 的 RealDocker
// 腿验证跨网 HTTP/TCP 不可达。rootless Podman 契约仍在 tests/vm 真机
// 以测试二进制运行,VM 场景由 tests/vm/scenarios/network-isolation.sh
// 直接重铸与对账。RunFunc 使用 executil 编译期类;库内不内置 exec
// 姿态(nil Run = typed 拒绝)。
package appnet
