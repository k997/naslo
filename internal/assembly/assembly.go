// Package assembly 是生产装配(contentcore/managercore)与 nasd-e2e
// 测试装配的共享适配层(naslo-qko 收敛):此前在 cmd/nasd(已退役,
// naslo-mht4)的 wiring.go/surfaces.go 与 cmd/nasd-e2e/harness.go、
// cmd/nasd-e2e/storage_sharing_adapters.go 成片复制的投影适配器与 HTTP
// 装配面,在这里只有一份实现。生产行为修复不再可能静默漏掉 e2e 副本
// (反之亦然)——两侧消费同一适配器集。
//
// 本包承载三类装配事实:
//
//   - 域 → api 消费者小接口的类型投影适配器(bootstrap/session/login/
//     passkey/files/uploads/sharing/storage 各面):typed 拒绝逐字透传,
//     DTO 逐字段搬运;api 不认识 domain(archtest (e)),投影在装配层闭合。
//   - 控制面落点词汇常量(数据目录下的文件名)与 objectToken 签名密钥
//     文件的铸造——安装脚本/nas-recovery 与生产装配消费方、e2e harness
//     必须落在同一路径,词汇只有这一份。
//   - HTTP 装配面:内嵌 SPA 服务与路由 mux 组装(/api/v1 子树先汇入
//     apiMux,整体过 CSRF double-submit 统一门;GET /healthz 在门外)。
//
// 依赖方向:本包可 import internal/api、internal/domain/*、
// internal/providers/*;组合装配包 internal/contentcore 与
// internal/managercore(组合根分别是 cmd/contentd 与 cmd/nas-manager)
// 及 cmd/nasd-e2e import 本包;本包绝不 import cmd/* 或组合装配包——
// 组合根在 cmd,共享面不反向依赖任何组合根(cmd 专属的生产缝,如
// smbWiring,经本包的消费者小接口注入)。
//
// 测试专属形态(罐头存储 prober、/e2e/faults 故障注入状态、自签 TLS、
// 进程编排)不进本包,留在 cmd/nasd-e2e。真注入缝只有两处,都对应两侧
// 的既成差异:FileGateway.PreCheck(files 故障注入门,生产恒 nil)与
// SharingSurface.Appliers(binding 启停后的按协议渲染腿,naslo-c0x3;
// harness 不注入任何腿时 nil=只落域事实)。
//
// 错误文本:本包自身的不变量拒绝用 "naslo: " 前缀(收敛前两侧各自写
// "nasd:"/"nasd-e2e:",无钉测依赖,naslo-qko 统一为产品词);域 typed
// 拒绝逐字透传,零改写。
package assembly
