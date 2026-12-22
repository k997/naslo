// Package storage — Disk 与 Storage Space：发现、导入、纳管、空间与挂载目标、容量与身份判定；不建统一 Pool/Volume 层。
//
// 本包的 DB 面（naslo-i7z 空间面表由 migrations v005 落地；naslo-v3u
// 导入面表由 migrations v007 落地）：
//   - storage_spaces.go：Storage Space 行（产品身份+名称、管理类别
//     External|Managed、可用性 Available|Unavailable|Unknown、
//     confirmed/observed 双 revision、entity_version 乐观并发计数器）的
//     CRUD；写路径全部 CAS（RowsAffected 两段式，stale 版本 typed
//     RESOURCE_VERSION_CONFLICT 并回传当前版本，architecture.md §4.3）；
//     SpaceDrift 纯函数表达变化轴（Managed 且两 revision 不等）；
//     EvidenceFromObservedDevice / LocationFromDeviceMount /
//     AvailabilityFromCapacity 把 devicesweep 与 capacity 的观察输出
//     投影为身份/位置证据与可用性（消费既有观察文件，不反向依赖）；
//   - space_availability.go：空间可用性折叠（naslo-6jw）——MountOfSpace
//     做空间→承载挂载解析（绑定路径最深前缀），FoldSpaceAvailability 把
//     双轴+确证 I/O 错误经滞回门折成可用性词表。本链当前无生产消费
//     者：折叠链尚无装配面驱动（裁决票 naslo-ssodu），ObserveSpace 的
//     生产调用只有 export_pool.go（导出→Unavailable）——空间的可用性
//     不随挂载丢失/IO 错误自动落账；
//   - space_bindings.go：空间的后端绑定行（Provider 实例、fs_uuid/wwn/
//     serial 强字段、path 位置；§3.2 后端绑定层）。External→Managed 只
//     经采纳腿 adoptSpaceTx 发生（类别迁移+绑定同一事务）——分步面
//     AdoptSpace 与原子登记面 CreateSpaceWithBinding 同走此腿；
//     ReleaseSpace 停止管理=删绑定行+类别回 External——空间行与底层
//     资源原样保留，资源销毁不在本路径；
//   - identity.go：身份决策表纯函数（VERIFIED/MISSING/CHANGED/
//     AMBIGUOUS/CLONE_CONFLICT；旧仓 Evaluate 决策表按 naslo 词汇移植，
//     docs/lessons/storage.md §1）。输入是身份证据（fs-uuid/wwn/serial/
//     路径+覆盖三态+开放冲突），零 IO；歧义与克隆冲突从不自动选择，
//     全部匹配证据交上层问用户（§4.1 确认真实身份和范围）；
//   - import_intents.go：导入意图台账（naslo-v3u，architecture.md §4.1
//     「选择候选 → 确认真实身份和范围 → 登记产品引用」；docs/lessons/
//     storage.md §3「导入意图先行」：高危动作先落 OPEN 意图行，效应
//     后置）。OpenImportIntent 登记是纯 SQL（登记键=Provider+绝对
//     Clean 路径）；同路径至多一条 OPEN 意图（v007 部分唯一索引）——
//     OPEN 悬挂行就是 orphan（无主）记录，占用路径直至
//     AbandonImportIntent 履行清理义务（终态不可逆，CAS）；同路径
//     重复导入 typed IMPORT_BLOCKED（发现≠导入≠管理≠销毁）；
//   - import_records.go：导入记录与 Judge 落账（两段 Prepare/Judge 的
//     判定腿；NX-0439 相分离，docs/lessons/persistence.md §2：扫描在
//     只读连接/事务外产快照，写事务只判快照落行）。JudgeImport 在
//     单一写事务内消费 Provider Prepare 阶段产出的 ImportSnapshot
//     （路径、st_dev:st_ino 目录 inode 身份对、规模、POSIX 属主数字
//     ID 清单），落 storage_spaces（External/Unknown——导入建立产品
//     引用，不授予修改权；纳管仍是 AdoptSpace）与 import_records，
//     并把意图 CAS 到 SETTLED；事务体零宿主 I/O；不完整快照 fail
//     closed（OBSERVATION_STALE）；重复导入挡在路径唯一键与
//     （device, inode) 身份唯一键上。
//
// 挂载持久化面（naslo-te0）：
//   - mountprobe.go：设备→挂载目标探针——设备引用经 lstat 取内核
//     major:minor，匹配挂载表（MountTableReader 消费方自声明端口，
//     生产实现 DeviceMountTargetReader 直读 /proc/self/mountinfo），
//     产出唯一 MountTarget；四拒码 MOUNT_TARGET_NO_EVIDENCE /
//     AMBIGUOUS / UNOBSERVABLE / PERMISSION（typed reason，
//     CodeMountTargetUnresolved），探针零写——拒绝即不落 fstab、
//     不落记录（docs/lessons/storage.md §8 旧仓 mounttarget 教训的
//     naslo 词汇移植）；
//   - mountpersist.go：挂载意图台账生命周期（RecordMount 落 PENDING
//     意图先行 → SettleMount 观察结算：探针 + 设备/挂载点一致性 +
//     fstab 可观察 + 封闭词表先验，全过后经 helper fstab.add 命令面
//     落盘（expectedHash 乐观并发前置）并 CAS→APPLIED、回填
//     backup_path 创建归属——任一拒绝零写、台账保持 PENDING；
//     AbandonMount 无效应关闭 PENDING→REMOVED；RemoveMount 经
//     fstab.remove 撤条 APPLIED→REMOVED；终态不可逆全部 CAS）。
//     fstab 落盘只经
//     internal/helper 命令面（fstab.add/fstab.remove 动作族：受限根
//     白名单 + 备份先行 + 原子写 + 读回复核）；盲挂占位词表
//     （helper.BlindMountFSTypes）与 helper 侧同源单一定义，两侧
//     import；v009 落 mount_records 表（意图先行 + 创建归属 +
//     活跃 (device, mount_point) 部分唯一索引）。
//
// 既有文件：capacity.go（双轴水位判定）、devicecandidate.go（设备候选
// 五级判定）、devicegraph.go（设备观察投影）、devicesweep.go（扫描协调）、
// space_availability.go（空间可用性折叠，见上）。
// 消费本域导入面的 Provider 实现：internal/providers/fslocal（发现
// 只读投影 + 事务外盘点 + 产品层导入路径；导入=与新建平等的产品层
// 路径，不移动、不重挂载、不重格式化数据）。
//
// 目标导向创建与破坏性动词闸（naslo-d3z.1）：
//   - create_goals.go：目标方案展示面——目标词表 × 装配能力声明 × 最新
//     已结算扫描折叠成"本机支持的实际方案、容量与风险"；纯呈现不授权，
//     观察不完整不出空白盘候选，本机不支持的目标签字原因；
//   - destructive_gate.go：格式化/销毁的四拒腿安全核对闸（设备身份不符/
//     系统盘/存在引用/观察不完整，任一命中 typed 拒绝零效应）——系统盘
//     判定复用 devicecandidate 的五级判定，身份重核复用 identity 决策表，
//     引用检查覆盖绑定/活跃挂载记录/导入记录（不可读引用 fail closed），
//     外域引用由装配端口显式供给；
//   - create_disk.go：单盘创建执行面（闸→格式化效应端口→写后必观察→
//     空间+绑定→挂载意图→fstab 结算，全部复用既有面）与销毁预检
//     （绑定强字段定位设备 + 外域引用问询 + 闸）；真实 mkfs/擦除效应
//     归 helper 动作族，端口收据必须自带新文件系统身份的观察。
//
// 冗余后端 Provider 面(naslo-d3z.3,architecture.md §5.1;实现分布在
// internal/providers/{mdadm,lvm,btrfs,mergerfs},观察解析于 2026-10-06
// 实机/容器钉死,样本逐字存各包 testdata/):
//   - create_redundancy.go:冗余规划面——RedundancyPlanner 消费侧端口
//     (每后端各自实现布局语义,不做统一抽象),单盘故障保护/双盘故障保护
//     目标由 d3z.1 的签字不支持死端换成真实方案折叠;布局词表与风险
//     token(SNAPSHOT_ON_FS_LAYER 的 SPACE 快照语义差异、
//     CAPACITY_APPROXIMATE 的 Btrfs 例外、PARITY_REBUILD_EXPOSURE)域侧
//     冻结;容量优先目标追加聚合布局(mergerfs 零擦除、不钉成员盘);
//   - create_redundant.go:冗余空间创建执行面(端口形状+编排)——逐成员
//     四拒腿闸全部放行才有效应,聚合效应收据必须自证后端身份并逐成员
//     读回(成员盘身份钉扎的效应侧半);mdadm/LVM 聚合出块设备后经既有
//     FormatEffect 做上层格式化,Btrfs 的 mkfs 即格式化(每成员按 btrfs
//     签名+FS UUID 裁决,宿主实测形态);效应后重观察缝 ScanInvalidator
//     构造期必填(naslo-0vl,与单盘链同款:效应后 ForceRefresh+水位线
//     兜底);mergerfs 效应腿未实机钉死,
//     typed UNSUPPORTED 不冒充;真实 mdadm/LVM/mkfs.btrfs 动作与命令类
//     归 tests/vm 腿。
//
// 三层配额语义（naslo-d3z.5，quota.go；architecture.md §5.1「分别按
// 后端语义处理，不增加统一 Quota 对象」，问答 02 B9）：
//   - 限额登记 quota_limits / 用量观察 quota_usage 两表（v029），三层
//     SPACE|SHARED_FOLDER|USER 各按真实语义：Space 层只有后端原生强制
//     一种真实语义（ZFS，naslo-0t4.3 面），经 SpaceQuotaCapabilities
//     端口签字，默认零装配 fail-closed 全拒 UNSUPPORTED，不以 NAS 台账
//     虚构；Shared Folder/User 层由 NAS 写面入口执行，读回携带
//     NAS_WRITE_FACE 诚实边界（协议直访不受限）；
//   - 用量观察源=文件系统本身（du 语义；本机 ext4/XFS 无原生目录/用户
//     配额，不发明内核依赖），observedAt 随行携带、无实时性承诺，证据
//     缺席/过期按 OBSERVATION_STALE fail-closed；
//   - EvaluateWrite 是写面入口的纯判定闸（与破坏性闸同一精神）：层集合
//     由写面装配（Space 上界由后端承担不进闸），一次写入须同时通过所有
//     已登记适用层，未登记层不限；超限 STORAGE_QUOTA_EXCEEDED 带层归因
//     （与 files 上传预留账的 QUOTA_EXCEEDED 同映射不同闸，码不合并）。
//
// 显式 Storage Space 迁移(naslo-d3z.2,migration.go;architecture.md
// §5.1「目标准备 → 数据复制/校验 → 处理写入窗口 → 切换后端绑定 → 验证
// 引用;不能证明外部写已停止时保留源并拒绝破坏性切换」):
//   - 状态机一行 space_migrations(v032)= 一次尝试,阶段游标逐段 CAS
//     落账;三态结果 RUNNING/SUCCEEDED/FAILED + UNCERTAIN(效应可能已
//     发生而观察证明不了)与 COMMIT_UNCERTAIN(越过不可回退标记而台账
//     结算未确认)交恢复判定 Adjudicate——按观察结算,绝不盲结算盲重试;
//   - 目标准备复用 FORMAT 闸(空白盘四拒腿),复制校验对齐 sync 的
//     digest 纪律(复制收据读窗口摘要 vs 目标独立重读,不一致
//     MIGRATION_VERIFY_FAILED 拒绝切换、两串摘要落台账),写入窗口经
//     WriteWindowProbe 证据端口(默认装配 fail-closed:协议直访的
//     「将要写」不可测,证明不了就保留源拒绝切换
//     MIGRATION_WRITE_WINDOW_OPEN),切换复用挂载记录面(源条 fstab.
//     remove、目标条 fstab.add,每条 fstab 行恰好被记录面触碰一次)与
//     RebindSpace(稳定产品 ID 保留,后端身份更新),验证引用按
//     DEVICE_REFERENCED 精神核对残留源引用并显式问询外域端口;
//   - 源永不先毁:全链没有源删除动词,失败路径钉测源绑定与源文件原样。
//
// 参见 docs/architecture.md。
package storage
