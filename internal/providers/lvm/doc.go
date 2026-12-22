// Package lvm — LVM 卷组/逻辑卷 Storage Space Provider(naslo-d3z.3;
// architecture.md §5.1「mdadm/LVM:保持其真实设备/卷关系;由局部存储后端
// 代码提供创建、扩容和维护」)。
//
// 已交付(naslo-d3z.3 两阶段):
//  1. 观察面(pvs/vgs/lvs --reportformat json,只读命令类)、JSON 报告
//     解析、冗余规划面(Planner,实现 storage.RedundancyPlanner)
//     (2026-10-06);
//  2. 效应命令类与效应动词面(2026-10-07):commands_effect.go 的
//     lvm.pvcreate.device / lvm.vgcreate.group / lvm.lvcreate.linear /
//     lvm.vgchange.activate(导入/激活)/ lvm.vgextend.member +
//     lvm.lvextend.free(扩容修改)/ lvm.lvremove.volume +
//     lvm.vgremove.group(拆卸;PV 签名刻意保留供 devicecandidate
//     复核,不渲染 pvremove);effects.go 的
//     CreateRedundant(实现域 RedundantCreateEffect:效应前世界核→
//     pvcreate→vgcreate(产品确定性名 naslo-<hex8>,成员集 sha256
//     派生)→lvcreate(linear,-l 100%FREE)→三报告读回认账
//     vg_uuid:lv_uuid+PV 覆盖)与 Activate / Grow / Remove,全链
//     typed 三态(同 mdadm 折叠规则)。
//     - 特权通道装配(naslo-tr4p,2026-10-09):创建链在生产身份下经
//     nas-helper 的 storage.agg.<class> 受控通道执行(NewEffectsVia;
//     三步创建效应与三报告世界核/读回同通道——pvs/vgs/lvs 非 root 可
//     运行但 WARNING/形态降级,创建链的观察不依赖运行身份宽容度;类
//     规格与 executil 注册表单源)。进程内直跑的 NewEffects 保留为
//     测试替身与非生产探针形态。
//
// 解析钉死记录(2026-10-06,privileged Arch 容器 root 腿,LVM 2.03.43(2)
// /libdevmapper 1.02.217,回环盘实建 PV×2 + VG + 线性 LV;样本逐字存本包
// testdata/):
//   - JSON 报告形态:{"report":[{"pv":[{...}],"vg":[...],"lv":[...]}],
//     "log":[...]}。字段值是字符串,--units b 下的尺寸带 B 后缀
//     ("532676608B")。
//   - 无效 -o 字段向量的形态(实测 pv_status 不存在):report 为空数组 +
//     log 里转储全部合法字段名,exit 0——空 report 绝不能读成"没有 PV";
//     观察面以「report 空 + log 非空」判 UNVERIFIABLE(fail closed)。
//   - 非 root:pvs/vgs/lvs 可运行但打 WARNING(stderr,非 JSON);本机
//     无 PV 时 report 空且 log 空=诚实空集。生产观察类在装配期注册,
//     nasd 以其运行身份执行。
//   - lv 形态(线性 LV):lv_attr "-wi-a-----",lv_layout/segtype "linear",
//     lv_path "/dev/vg0/data",lv_dm_path "/dev/mapper/vg0-data"。
//   - lsblk 冻结向量同场景(容器无 udev):PV/LV 节点不携带 fstype/uuid,
//     LV 子节点缺席——聚合设备的 fs 身份裁决依赖 udev 宿主,归 VM 腿。
//   - 容器腿备忘:lvcreate 在无 udev 容器里失败于 "wipe start of new LV"
//     (dm 节点缺席,exit 5),-Zn 绕开;镜像/RAID LV 未在本环境建成
//     (dm_mirror 模块)——镜像/RAID 语义的解析样本与执行竖切归 VM 腿。
//
// Planner 布局语义:容量优先 = LVM_LINEAR 线性聚合(2+ 盘,容量以最小盘
// 口径承诺,NO_REDUNDANCY)。保护目标本轮不出布局:LVM mirror/RAID 的
// 镜像语义未在实机钉死,不凭 man 页出方案(纪律 9;mdadm/Btrfs 覆盖保护
// 目标,LVM 保护腿列 VM 清单)。
//
// 效应词形钉死记录(2026-10-07,特权容器 root 腿,LVM 2.03 + 回环盘实建;
// 逐字输出存本包 testdata/lvm-effect-*.txt):
//   - 创建链 pvcreate/vgcreate exit 0,成功行逐字(「Physical volume …
//     successfully created.」/「Volume group … successfully created」);
//   - lvcreate 生产词形(--type linear -l 100%FREE -n data)在无 udev
//     容器 exit 5「Failed to wipe start of new LV」,-Zn 容器形态 exit 0
//     (quirk 两形都在案;-Zn 不入产品词表,白名单拒绝)。真机同形
//     abort 另有一因(2026-10-07 nas-b 实证,od 逐字节取证):上一轮
//     mkfs.ext4 写在 LV 起始(D1 1MiB+1080,魔数 53 ef)的签名,pvremove
//     与 wipefs -a 均不清理(libblkid 整盘探测不报 1MiB 对齐偏移的
//     ext4——wipefs 空输出 rc=0 的空洞成功),下一轮同名重建时
//     lvcreate 的零化前签名探测命中真残留 → 非交互落 [n] → abort rc=5
//     (tests/vm/build/lvm-vertical-20261007-171412/174235.log;-W y 在该
//     版本绕不开问询,实跑复证)。abort 发生在建出 LV 之前,恢复条件
//     可证明(lvs 观察缺席后重发;真机场景腿以 -Zn 重发——跳过零化/
//     签名探测路径,与容器腿钉死的工作姿势同形;后续腿立即 mkfs 覆盖
//     起始内容,无残留依赖);
//     产品效应面把 rc=5 折叠 DEPENDENCY_BLOCKED(确定性拒绝,不自动
//     重试),重发是调用方的显式再派发,领域创建链效应前世界核全额
//     重跑;
//   - 激活词形 vgchange -ay exit 0(「N logical volume(s) … now active」);
//   - 修改词形 vgextend exit 0 + lvextend -l +100%FREE exit 0(「changed
//     from 1016.00 MiB (254 extents) to <1.49 GiB (381 extents)」——
//     尺寸读回 1598029824B 增长认账);
//   - 拆卸词形 lvremove --yes / vgremove --yes / pvremove --yes 全 exit 0;
//   - lvs 报告的同一 LV 行重复出现形态实测在案(解析按行独立消化,
//     lvByName 取首条;重复行不冒充多 LV);
//   - 跨发行版 attr 词形漂移(2026-10-07 nas-b Debian 13 golden 实跑,
//     逐字对照 testdata/lvm-vm-attr-drift.txt):pv_attr 入组前 "---"/
//     入组后 "a--";vg_attr Debian 6 位 "wz--n-" vs Arch 7 位 "wz--n--";
//     lv_attr 刚激活瞬间 "-wi-ao----"(open 位)/卸载后 "-wi-a-----"。
//     attr 是状态/版本相关位串——本包解析面 Attr 逐字透传,下游不得
//     对 attr 词形做等值裁决(纪律 9 的实机对照结论)。udev 宿主上
//     聚合 LV 节点带 fstype/uuid(leg3 闭环:mkfs.ext4 → lsblk 身份
//     在册 → 写读逐字),容器缺席形态的宿主对照在案。
//
// 参见 docs/architecture.md §5.1;internal/domain/storage/create_redundancy.go。
package lvm
