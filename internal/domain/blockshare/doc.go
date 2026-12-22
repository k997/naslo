// Package blockshare — 块共享产品域（naslo-kl4r，naslo-55i 拆票 1/4）：
// 块设备/卷经 iSCSI（LIO/targetcli）或 NVMe-oF（Linux nvmet）暴露给外部
// initiator 的产品模型、状态机与生命周期动词（architecture.md §5.4，
// 用户 2026-10-07 裁决采纳为独立产品域；feature-provider-matrix §12/§15
// 的 shortlist：LIO 与 nvmet）。
//
// 与 Storage Space/Shared Folder 分开建模：块共享不套用协议 binding 模型，
// 不进共享目录树（§5.4）。产品对象是 target/LUN 映射/ACL/initiator 名：
//
//   - names.go：target 与 initiator 名的词形校验（iqn./nqn. 前缀、
//     yyyy-mm 日期段、反写域名字符集、223 字节上限、nvme 侧标识段必填），
//     协议词从名字前缀派生——iqn 即 iSCSI，nqn 即 NVMe-oF，名字与协议
//     之间不存在可漂移的双字段；
//   - target.go：Target 聚合（LUN 映射升序、ACL 按名序维护）与显式
//     状态机转移表（created→mapped→published；撤销沿反向链：先撤 ACL
//     再撤映射——先断后撤，与 sharing 撤权的「先断后删」同款裁决）；
//     非法转移 typed 拒绝；
//   - model.go：生命周期动词 CreateTarget→MapVolume→GrantInitiator→
//     TearDown（撤销全链），每个动词 = 域校验 → Provider 缝 enact →
//     回执读回证实 → 落产品状态；写后必观察（原则 1）：回执没证实意图
//     事实的动词 typed 拒绝，产品状态不动；
//   - volume.go：LUN 映射引用的卷（存储对象）引用词——域内只做引用
//     词形校验，存在性断言与具体卷身份词汇经 VolumeSource 缝注入
//     （装配侧适配 storage 域读面，域间零 import——archtest 规则 (a)）；
//   - port.go：块共享 Provider 缝（Backend 接口）——LIO 与 nvmet 两个
//     Provider 后续实现（naslo-55i 拆票 2/4、3/4），域永不 import
//     providers；消费者合同钉测在 blocksharetest 包，Provider 侧
//     竖切复用同一套合同；
//   - codes.go：typed 拒绝词——真实资源冲突（监听端口 3260/4420 占用、
//     backing 设备占用、后端同名 target）与「结局不可证」的缝级哨兵词，
//     以及产品面拒绝 token（Details["reason"]，network 域同型）。冲突
//     的探测与判定发生在 Provider（探测归 Provider），词汇钉在本层；
//   - persist.go（naslo-5rqx）：Target 记录持久层——记录落控制库
//     （blockshare_targets，v71 迁移）与装配装载（LoadModel 重建 uid/
//     名字映射，含 destroyed 墓碑——「后端名永不复用」由控制库承诺，
//     跨重启成立）。Model 仍是进程内聚合；服务/装配票（epic naslo-55i
//     拆票）在动词成功返回后调 PersistTarget 落同一快照（当前未装配，
//     不接线进 cmd/nasd）；
//   - reconcile.go（naslo-5rqx）：记录与后端读回（saveconfig.json 快照
//     经 Provider 解析）的对账纯函数——两个事实源之间没有事务，漂移
//     逐腿 typed 呈现，不静默收敛（收敛动作归装配/服务票的显式动词）。
//
// 本票边界：API/web 呈现面与 helper 受控动作实现不在本票（后两者归
// 两张 Provider 票）；装配（cmd/nasd 接线与动作编排）不在本票——
// 持久层已落地但保持未装配。
//
// 参见 docs/architecture.md §5.4、docs/feature-provider-matrix.md §12/§15。
package blockshare
