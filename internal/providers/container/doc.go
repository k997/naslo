// Package container — Container Provider:docker compose 应用生命周期
// (naslo-6xx.1,docs/architecture.md §7)。
//
// 应用管理以产品应用为单位:本包把一个应用登记为「内部 ID → compose
// 文件 + 派生项目名」的 Spec,生命周期动词 Up/Down/Ps/Logs/Health 全部
// 经 executil 编译期命令类执行(argv 白名单钉死参数形态,越形在子进程
// 存在之前 typed 拒绝;最小显式环境;逐类超时与 kill 分类)。
//
// 回执三值合同(本包唯一裁决通道,见 receipt.go 的 settle):每条腿回答
//
//	Known=true + Err=nil   已观察成功(成功以引擎读回复核,不以静默 stdout)
//	Known=true + Err!=nil  已观察的确定结局(非零退出、argv/env 拒绝)
//	Known=false             结局不可观察(超时/杀/崩溃)——按命令语义在
//	                        同一腿幂等重驱(up/down/ps/logs/inspect 全部声明
//	                        为收敛性幂等),再经 Observe 裁决(ps/inspect 重读
//	                        权威),仍不可证 → RuntimeUnavailable 降级(不谎报)
//	                        并 park 进 parked 集,由后续观察/人工收口,绝不
//	                        静默丢弃。
//
// 外部命名是纯寻址命名空间:nas-<hash>,由内部 ID 经钉死的哈希输入确定性
// 派生(naming.go);内部 ID 的字母表永不泄漏进引擎命名空间。
//
// 健康语义如实呈现(§7):健康状态取自 docker inspect 的 Health.Status;
// 无 HEALTHCHECK 声明的服务如实回答 "none",不折算 healthy,也不发明
// "unknown-healthy";不可证明的读回保持 Known=false 并 park,不折叠成
// 任何一种状态。
//
// 引擎身份(naslo-tp9,engine.go):docker 钉为唯一受支持的容器引擎。
// Provider 对 Config.Bin 做一次性身份确认(既有 version/network-ls 只读
// 类,经注入缝);podman docker 兼容 shim 判别为 typed
// CONTAINER_ENGINE_UNSUPPORTED 拒绝(latch,确定性事实),探测失败
// (docker 在场拨不通)答既有 CONTAINER_RUNTIME_UNAVAILABLE(不 latch,
// 下一动词重探)——两个事实两个 typed 词,互不合并。
//
// compose 文件发现/注册是装配注入的最小面(Registry,provider.go):本包
// 不解析 compose 文件内容,不做产品级 compose 解析器。
package container
