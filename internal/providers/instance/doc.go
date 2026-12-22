// Package instance — Provider instance 登记(naslo-lim.1;architecture.md
// §3.2;naslo-az6 裁决 2026-10-05 落 §2/§3.2/§5.2)。
//
// §3.2:Provider instance 是后端实际配置与生命周期的管理单位,保存稳定
// NAS 实例 ID,关联该 Provider 定义的真实后端身份及创建归属;同一真实
// 实例经不同协议入口发现时复用一份登记,不能各自登记一份互不知情的
// 生命周期和配置版本。真实实例身份由具体 Provider 定义并验证连续性;
// 端口、PID、配置文件路径、服务名字符串只用于定位,不能单独证明身份;
// 身份失效或疑似重建时暂停管理写入,重新确认;不建立所有软件共用
// 的 identity framework。
//
// 职责边界:
//   - registry.go:登记(去重复用)、按 ID 寻址、列表。登记面对后端
//     身份指纹不做任何解释——判据归具体 Provider(smb 见
//     internal/providers/smb/instance.go);
//   - continuity.go:身份连续性闸。新鲜证据与登记身份不符 → 登记身份
//     永不改写,行落 Disputed 并携带争执观察,实例级管理写入 typed
//     拒绝(静默重绑禁止);唯一改写身份的路径是显式 Reconfirm;
//   - coordinator.go / configversion.go(naslo-lim.3,§4.3):实例协调
//     面——per-instance 互斥(同一实例的写入/启停/cleanup 临界区全程
//     串行)与共同配置版本(Provider 出示指纹 → 单调纪元,多协议入口
//     读回一致);
//   - conflicts.go(naslo-lim.3,§5.2):真实资源冲突判定词汇与矩阵——
//     listen(地址族/通配/网络命名空间,矩阵真机钉死)、Unix socket、
//     设备、path;现有占用 × 拟增占用。生产判定由各 Provider 的实际
//     观察承担(gerbera occupancy.go ss 实测、s3gateway 端口 bind 失败
//     即证),本面供词汇复用;不设占用记账——登记的占用不是观察;
//   - impact.go:实例动作目标、动作词和全部受影响资源的声明验证。
//     管理权限由 NAS Admin 角色门授予，普通用户只使用已授权服务。
//
// 协议资源身份(listener/share/export/目录映射)仍由各 binding 保存;
// 实例 ID 不代替它们(§3.2)。实例身份指纹自 naslo-lim.2 起由
// Provider 把铸造的实例 UID 并进判据(同路径重建不再与旧登记同键),
// 渲染标记(managed header/Naslo map)恒携带该 UID。
package instance
