// Package mdadm — mdadm 软件阵列 Storage Space Provider(naslo-d3z.3;
// architecture.md §5.1「mdadm/LVM:保持其真实设备/卷关系;由局部存储后端
// 代码提供创建、扩容和维护」)。
//
// 已交付(naslo-d3z.3 两阶段):
//  1. 观察面(/proc/mdstat,零特权)、解析面(mdadm --detail,纯函数)、
//     冗余规划面(Planner,实现 storage.RedundancyPlanner)与布局词表
//     (2026-10-06);
//  2. 效应命令类与效应动词面(2026-10-07):commands.go 的
//     mdadm.create.array / mdadm.assemble.array(导入)/
//     mdadm.stop.array / mdadm.member.{fail,remove,add}(维护)+
//     收据读回检视类(mdadm.detail.read / -E);effects.go 的
//     CreateRedundant(实现域 RedundantCreateEffect:布局→级/chunk 渲染
//     →/dev/md<N> 选点→效应→--detail 读回认账 UUID+成员覆盖)与
//     Assemble / AddMember / FailMember / RemoveMember / Stop /
//     SuperblockGone,全链 typed 三态(观察到的非零退出=
//     DEPENDENCY_BLOCKED;读回证明不了=OPERATION_UNCERTAIN;kill=
//     EXEC_UNCERTAIN 原样上抛);AddSpare 另外要求写前 --detail 完整、
//     clean、无并发重建,写后 UUID 与成员表证明其成为 idle spare。
//     Grow/reshape 无命令类:当前没有容量/拓扑规划和独立 backup-file
//     分配/生命周期契约,不得开放 mdadm --grow 写路径。
//     - 特权通道装配(naslo-tr4p,2026-10-09):创建链在生产身份下经
//     nas-helper 的 storage.agg.<class> 受控通道执行(NewEffectsVia;
//     创建效应与 --detail 收据读回同通道——mdadm 对非 root 连只读检视
//     都确定性拒绝,读回腿直跑 = 收据必 OBSERVATION_STALE;类规格与
//     executil 注册表单源)。进程内直跑的 NewEffects 保留为测试替身与
//     非生产探针形态。
//
// 解析钉死记录(2026-10-06,privileged 容器 root 腿,宿主内核
// 7.2.7-zen1-1-zen,mdadm v4.6(容器 repo 同日版),回环盘 4×512MiB
// 实建 raid1(healthy+degraded)与 raid0;样本逐字存本包 testdata/):
//   - /proc/mdstat:阵列行「md1 : active raid1 loop1[1](F) loop0[0]」;
//     第二行「523264 blocks super 1.2 [2/1] [U_]」(raid0 无 [d/t] 健康
//     段,有「512k chunks」);降级 (F) 旗标、[U_] 逐位健康、resync 进度行
//     均实测;raid4/5/6 Personalities 形态同表。
//   - mdadm --detail:「State : clean, degraded」逗号清单、「UUID :
//     4da886f9:7b153b10:161612e9:d8c0f6eb」冒号十六进制、成员表五列
//     (Number 可为「-」=removed,RaidDevice 可为「-」,State 列可含
//     「faulty/active sync/removed」),尾部设备路径可缺席。
//   - mdadm -E(成员超块):「Array UUID」「Device UUID」「Array State :
//     AA ('A' == active, ...)」等键值形态。
//   - mdadm --detail --scan:「ARRAY /dev/md1 metadata=1.2 UUID=...」
//     (部分版本还会携带 name=;按通用 key=value 解析)。
//   - 非 root:mdadm --detail/--scan 一律拒绝("must be super-user"),
//     实机观察面只能落在 /proc/mdstat(零特权)——生产观察面不依赖
//     特权命令,正是这一实测的结论。
//   - lsblk 冻结向量(容器同场景):md 阵列以成员的子节点出现
//     (type=raid1/raid0,maj:min 9:N),fstype/uuid 列为 null(容器无
//     udev;udev 宿主上身份列由 hw 观察面捕获)——写后必观察对聚合设备
//     的 fs 身份裁决在 udev 宿主/VM 上闭环。
//
// Planner 布局语义(容量算术以最小盘为口径;风险 token 见
// storage.create_redundancy.go):单盘故障保护 = RAID1(2+ 盘)/RAID5
// (3+ 盘,PARITY_REBUILD_EXPOSURE)/RAID10(4+ 偶数盘);双盘故障保护 =
// 仅 RAID6(4+ 盘,任意双盘故障可生存的诚实承诺;RAID10 不保证任意双盘,
// 不出)。容量优先 = RAID0(2+ 盘,NO_REDUNDANCY)。
//
// 效应词形钉死记录(2026-10-07,特权容器 root 腿,host 内核
// 7.2.8-zen1-2-zen,mdadm v4.6,回环盘实建;逐字输出存本包 testdata/
// mdadm-effect-*.txt):
//   - create raid1/raid0(--chunk 512)exit 0;--detail 读回
//     「State : clean, resyncing」+「Resync Status : 76% complete」
//     (resync 未收敛即读回的形态在案;收据认账只取 UUID+成员表);
//   - 修改词形 --fail(RC=0)/ --remove(resync 进行中 RC=1
//     「hot remove failed … Device or resource busy」)/ --add(成员
//     仍 faulty 在阵时 RC=1「Cannot open … Device or resource busy」)
//     ——占用中的确定性拒绝形态逐字在案,typed DEPENDENCY_BLOCKED 不
//     重试(纪律 6);
//   - --fail→--remove 时序双形态(2026-10-07 nas-b 真机对照,逐字
//     testdata/mdadm-vm-degraded-removed-form.txt):真机无 resync 占用
//     时 remove 立即成功,成员整行消失(mdstat 无 (F) 行,detail 报
//     active, degraded + Active 1/Failed 0);容器腿 remove-busy 时
//     成员以 (F)/faulty 在阵。(F) 不是降级的必要证据——降级裁决在
//     健康位 [d/t] [U_] 与 State;--add 回补瞬间有 rebuilding spare
//     形态「sdc[2](S)」((S)=spare 位)。
//   - Grow 选项风险证据(testdata/mdadm-grow-help.txt,2026-10-08 本机
//     mdadm v4.6):RAID4/5/6 增加 raid-devices 需要在其他设备上的
//     backup-file;其他 reshape 参数变更也要求 reshape 全程持有它。本
//     provider 尚无安全文件分配和动作/回读接口,故未注册 grow 类。
//   - 导入词形 --assemble --run(RC=0,超块在场成员原样聚合);
//   - 拆卸 --stop(RC=0)/ --zero-superblock(RC=0;对无超块设备 RC=0
//     空 `Unrecognised md component device`——zero-superblock 的 exit 0
//     不是超块清除的证据,-E 读回「No md superblock detected」才认账);
//   - 实验加载的 md_mod/raid1/raid0/raid456/raid10 已按依赖序卸载
//     (lsmod 复核清零,/proc/mdstat 缺席),宿主未改任何配置。
//
// 参见 docs/architecture.md §5.1;internal/domain/storage/create_redundancy.go。
package mdadm
