// Package btrfs — Btrfs 多盘文件系统 Storage Space Provider(naslo-d3z.3;
// architecture.md §5.1「Btrfs/ZFS:使用原生结构及身份;快照、scrub、替盘、
// 配额等按真实能力提供」)。
//
// 已交付(naslo-d3z.3 两阶段):
//  1. 观察面(btrfs filesystem show/usage/df、subvolume list——只读
//     命令类)、文本解析、冗余规划面(Planner,实现
//     storage.RedundancyPlanner)(2026-10-06);
//  2. 效应命令类与效应动词面(2026-10-07):commands_effect.go 的
//     btrfs.mkfs.fs(mkfs.btrfs,-d/-m profile 词表 {single, raid1},
//     零 -f 渲染路径)/ btrfs.device.scan(导入/纳管)/
//     btrfs.device.add / btrfs.device.delete(扩缩修改);effects.go
//     的 CreateRedundant(实现域 RedundantCreateEffect:布局→profile
//     →mkfs→stdout UUID 提取→filesystem show 读回认账 FS UUID+成员
//     覆盖+无 MISSING)与 ScanDevices / AddDevice / DeleteDevice,全链
//     typed 三态(同 mdadm/lvm 折叠规则)。
//     - 特权通道装配(naslo-tr4p,2026-10-09):创建链在生产身份下经
//     nas-helper 的 storage.agg.<class> 受控通道执行(NewEffectsVia;
//     mkfs 效应与 filesystem show 读回同通道——非 root 直跑效应必拒,
//     EACCES 被伪因归盘面(naslo-n1fi 实机钉死),非 root 读回则退化
//     MISSING 形态;类规格(工具/argv 白名单/预算)与 executil 注册表
//     单源)。进程内直跑的 NewEffects 保留为测试替身与非生产探针形态。
//  3. 快照命令类与快照引擎命令缝(2026-10-08,naslo-d3z.9):
//     commands_snapshot.go 的 btrfs.subvolume.snapshot(只读快照
//     创建,-r 词形在 argv 层钉死可写快照不可表达;CancelSafe=false
//     ——创建中被杀的结局不可自证)/ btrfs.subvolume.list.snaps
//     (otime 创建时刻列)/ btrfs.subvolume.show(subvolume 探测);
//     snapshot.go 的解析面与 SnapshotBackend(实现 storage 域
//     SpaceSnapshotBackend 窄缝:Show 探测量子/原生快照子卷全集/
//     CreateSnapshotSubvolume 三态),由装配层接进 storage 快照引擎
//     (protection.SnapshotEngine 端口的适配在 cmd/nasd)。实机词形
//     testdata/btrfs-snapshot-*.txt(2026-10-08 特权容器 root 腿)。
//
// 解析钉死记录(2026-10-06;容器 root 腿 = Arch btrfs-progs v7.1 实建
// 2×512MiB raid1 挂载样本;宿主非 root 腿 = 同版二进制对宿主真实 btrfs;
// 样本逐字存本包 testdata/):
//   - filesystem show --raw:「Label: 'b1'  uuid: 28e86d4c-…」「Total
//     devices 2 FS bytes used 163840」「devid 1 size 536870912 used
//     129171456 path /dev/loop6」;多文件系统连续列出;单设备查询
//     (show --raw /dev/loop7)只返回所属 FS。
//   - 非 root 形态(宿主实测,关键降级证据):show 能列出 FS,但设备行
//     退化为「devid 1 size 0 used 0 path /dev/sda2 MISSING」——"能看见
//     但看不全";解析器把该形态钉为 Device.Missing=true、size=0,观察面
//     如实标记 FS 不完整,绝不冒充完整观察。设备行路径按行尾原文恢复
//     (naslo-frvt):"path" 关键字之后到行尾、MISSING 尾注之前是路径
//     原文——含空格的设备路径(by-id 引用携带厂商/产品词)逐字保留不
//     截断;MISSING 尾注以空白与路径分界,路径自身以 MISSING 结尾
//     (/dev/MISSING 词形)不误剥;「path MISSING」裸尾注形态答
//     Missing=true + Path=""。含空格路径的实建样本未钉(需 root 回环
//     实建),词形恢复以 2026-10-19 宿主非 root show 复核的尾注独立
//     token 形态为据。
//   - filesystem usage --raw:Overall 块(Device size/allocated/
//     unallocated/missing/slack、Used、Free (estimated) 与 (min:)、Free
//     (statfs, df)、Data/Metadata ratio、Global reserve、Multiple
//     profiles)+ 分 profile 段(Data,RAID1: Size:…, Used:…)+ 段内逐设备
//     行 + Unallocated 段。
//   - filesystem df --raw:「Data, RAID1: total=67108864, used=0」(与
//     usage 的逗号形态差一个空格——两形都吃)。
//   - subvolume list:「ID 256 gen 9 top level 5 path sv0」。
//   - lsblk 冻结向量(udev 宿主实测):多设备 btrfs 的每个成员都携带
//     fstype=btrfs + 同一 FS uuid——执行面写后必观察按此裁决成员。
//
// Planner 布局语义(Btrfs 例外如实呈现,用户指示 2026-10-06):单盘故障
// 保护 = BTRFS_RAID1(2+ 盘,容量 = min*n/2 的近似,CAPACITY_APPROXIMATE;
// 快照是原生语义,无 SNAPSHOT_ON_FS_LAYER 风险)。容量优先 = BTRFS_SINGLE
// (2+ 盘,单 profile 跨盘,NO_REDUNDANCY + CAPACITY_APPROXIMATE)。双盘
// 故障保护不出布局:RAID10 不保证任意双盘、RAID56 长期不稳定——Btrfs 在
// 册而只有它时,双盘故障保护以空 Options 如实呈现(ZFS 是后续票)。
//
// 效应词形钉死记录(2026-10-07,特权容器 root 腿,btrfs-progs v7.1 +
// 回环盘实建;逐字输出存本包 testdata/btrfs-effect-*.txt):
//   - mkfs.btrfs -d raid1 -m raid1 / -d single -m single exit 0,stdout
//     「UUID:               <uuid>」行(大写键+冒号后多空白对齐)——
//     收据身份提取的解析契约;
//   - 零强制证据:已带 btrfs 签名的成员再 mkfs(无 -f)exit 1
//     「appears to contain an existing filesystem (type=btrfs)」——
//     确定性拒绝逐字在案,typed DEPENDENCY_BLOCKED 不重试;
//   - 修改词形 device add/delete <member> <mountpoint> exit 0,show
//     读回 devid 行出现/消失;device scan <member> exit 0(「Scanning
//     for btrfs filesystems on …」)——导入词形;
//   - delete 的诚实拒绝(2026-10-07 nas-b 真机实跑,VM 腿逐字):
//     raid1 × 2 设备的 FS 上 device remove rc=1「unable to go below two
//     devices on raid1」——下限/约束拒绝是内核的诚实回答,产品效应面
//     折叠 DEPENDENCY_BLOCKED,argv 层无强制旗标渲染路径;
//   - 容器无 udev:/dev/disk/by-uuid 缺席,mount 按成员节点词形成功
//     (与解析面 lsblk 身份列缺席形态同源;by-uuid 词形归 udev 宿主/VM)。
//
// 参见 docs/architecture.md §5.1;internal/domain/storage/create_redundancy.go。
package btrfs
