// Package zfs — OpenZFS Storage Space Provider(naslo-0t4.3;
// architecture.md §5.1「Btrfs/ZFS:使用原生结构及身份;快照、scrub、替盘、
// 配额等按真实能力提供」)。zfs 是内核模块 + 用户态 CLI(zpool/zfs,经
// libzfs 与 /dev/zfs 对话),节点内进程,零 cgo。
//
// # 词形与身份
//
//   - 池身份 = 池 GUID(zpool get -H -p -o value guid;64 位十进制串)。
//     名字同≠身份同:同名重建的池携带新 GUID——一切身份判定读 GUID,
//     不读名字(旧仓 MS-005 的同名换 GUID 实机证据,NX0191R-4 A4 form-3)。
//   - 拓扑白名单(域侧冻结,create_redundancy.go):ZFS_SINGLE(单盘,
//     NO_REDUNDANCY)/ZFS_MIRROR(2+ 盘,单盘故障保护)/ZFS_RAIDZ2(4+ 盘,
//     双盘故障保护)。词表外拓扑(raidz1/raidz3/dRAID/spare/log/cache/
//     裸条带 N≥2)在 Planner 与命令 argv 策略两层 typed 拒绝——两层一
//     同表冻结,单 gate 不可绕。
//   - 空间挂载:zfs 类型在盲挂词表(helper.BlindMountFSTypes)内——zfs
//     数据集的挂载只能走本 Provider 的显式原生动词(zfs mount),永不进
//     fstab/mount(8) 面;数据集以 canmount=noauto 创建,池根以
//     -O canmount=off -O mountpoint=none 创建,导入恒 -N(不挂任何数据
//     集)。三道 fence 同一语义:导入后零自动挂载,挂载是显式产品动词。
//
// # 受控 cachefile
//
// 每个 zpool create/import 都以 -o cachefile=<受控路径> 落注册:池永不进
// 系统全局 /etc/zfs/zpool.cache,Debian 的 zfs-import-cache preset 因此在
// boot 扫不到受管池(旧仓实机证据 NX0190R2-8:进默认 cachefile 的池
// crash 注入后由 preset 自动导回);Host 全局导入配置不被安装改动,产品
// 自行按已批准对象恢复导入。路径是产品常量(装配注入),不是逐池选择;
// 缺席即拒绝建池/导入(zpoolCachefileRequired)。
//
// # 动词与三态
//
//   - 建池:四 automation 旋钮钉死(autoexpand/autoreplace/autotrim=off),
//     无 -f(设备核验拒绝是内核的诚实回答,永不覆盖);效应后 GUID 读回
//     认账才算创建(核验后提交——exit 0 本身不是证据,纪律 1)。
//   - 导入:恒 -N + 受控 cachefile + -d 成员白名单(整盘 by-id 解析到
//     其承载 zfs 标签的 -part1 分区节点——zpool import -d 对整盘节点
//     发现不了标签,旧仓 §34.3-3 实机证据);-a 与回卷旗标(-F/-X/-T/
//     -m/-D)在 argv 白名单层面不可表达。导入后 fence 复核:全部受管
//     数据集 mounted=no 才回执;期望 GUID 不符 = 身份不符 typed 拒绝。
//   - 快照:zfs snapshot <ds@snap>,@ 由两个字段拼装、永不接受调用方
//     自带 @ 的串;列表 zfs list -H -p -t snapshot。无递归旗标。
//   - scrub:三态可观察——受理(确认轴读回 SCRUB ACTIVE,「开始过不冒
//     充完成过」)、进行(scan_stats 进度,nil 缺席不补零)、完成(FINISHED/
//     CANCELED 同 kind 确认轴)。exit code 永不冒充完成。
//   - 配额:zfs set quota=<bytes|none> 专用动词(不同 mount 属性面共用
//     set 通道),写后逐属性读回核验;值词形正数或显式移除词 none。
//   - 销毁:显式确认门——请求必须携带从新鲜观察读回的池 GUID
//     (CONFIRM_GUID),与当场重读不符 typed 拒绝(预览→确认,与仓库
//     格式化/销毁闸同一精神);argv 恒 ["destroy", <pool>](无 -f,挂载/
//     占用拒绝是内核的诚实回答);gone 复核 = 销毁后 GUID 读失败;销毁
//     不承诺擦除,成员盘再利用前必须重新观察(实机残留形态:磁盘级
//     wipefs 只见 GPT/PMBR,zfs 标签在 -part1 内层——testdata/
//     zpool-destroy-wipefs-disk-level.txt,签名判定须观察到分区层)。
//   - 同池串行(意图+原生态双检):意图腿 = 进程内按池 GUID 的在途
//     操作登记,占用中 typed POOL_BUSY(重试前必须先让在途操作收口);
//     原生态腿 = 效应前重读池状态,原生 scan/trim 进行中(含 paused)或
//     GUID 与请求不符 typed 拒绝——内核不串行 scrub↔replace(旧仓 §34.3-2:
//     replace 会静默顶掉进行中的 scrub),产品串行必须双检。意图腿是
//     进程内事实,崩溃恢复靠原生态腿(效应的真实状态在池上,不在台账里)。
//
// # nativefacts 解析(face 归属)
//
// 本包解析面消费 `zpool status -j --json-int` 与 `-H -p -o value` 的
// 原始渲染,产逐轴确认事实:每轴独立 Confirmed,缺键≠「无」、未知词只
// unknown 自己的轴、数字缺席留 nil 不补零、raw 证据随行——消费 naslo
// 既有的确认事实词形(capacity.go FactState 三态的同一纪律)。--json-int
// 是解析契约的一半:人读默认(「73.2M」)不可解析,旧仓 R3b 实机补钉
// (NX-0299 R3b 四处机制补全)。真实键名/枚举逐字样本存 testdata/,由
// VM 轮实机捕获(本包 doc 底部钉测台账);解析器钉真实输出,不凭文档。
//
// # 纪律出处
//
// 线格式与旗标纪律的行为证据出处(只作证据,不逐行翻译——新模型按 naslo
// 端口/词表/错误形状):旧仓 Nexora internal/executor/actions_zfs.go
// (argv 模板:import -N 无 -a 无回卷、destroy 单对象无 -f、status -j
// --json-int)、internal/domains/storage/{nativefacts,importpolicy,
// scrub_exec,destroy_exec,quota_exec}.go(受理/完成分离、义务链、逐
// 属性核验)、tests/vm-acceptance/evidence/NX0190R2-*/NX0191R-*(实机
// 键名/quirk)。GPL 边界:公开 CLI 行为证据,无源码搬运。
//
// # VM 钉测台账(实机逐字捕获 → testdata/,已回填)
//
// 捕获轮:naslo-0t4.3 VM 全链验收 2026-10-07(nas-b,golden nas-zfs,
// zfs-2.3.9-0+deb13u1 / zfs-kmod-2.3.9,kernel 6.12.107+deb13-amd64),
// 九腿 9/9 PASS,逐字日志 tests/vm/build/zfs-vertical-20261007-234924.log。
// 与旧仓台账的两处不符以本机捕获为准红测先行更正(标 ⚠):
//
//   - 信封:zpool status -j --json-int = 顶层 "pools" 按池名索引
//     (testdata/zpool-status-j-create-time.txt 逐字;旧台账臆造的
//     "pool" 单对象信封在实机渲染下会被解析成全轴 Unknown——红测
//     TestParsePoolStatusRealMachineEnvelope 先红后修)。池对象携带
//     "state" 键(health 是文档词,容忍回落),另有 name/pool_guid/txg/
//     spa_version/zpl_version/vdevs 树/error_count(声明子集外忽略)。
//     scan_stats 建池即刻缺席(缺席≠无扫描,纪律在 facts.go)。
//   - ⚠ 配额词面:quota 未设与 quota=none 经 `zfs get -H -p -o value`
//     均读 "0",不是旧台账的 "-"(testdata/zfs-get-p-quota-word-
//     forms.txt;QuotaSet 移除读回核验与 parseCount 注释同批更正)。
//   - S8 盲挂:占位内容上原生 zfs mount 盲挂成功、遮蔽无回退(实捕
//     testdata/zfs-mount-s8-blind-shadow.txt;probeMountTarget 的 typed
//     拒绝对应此原生行为;mountinfo 挂载点字段为八进制转义,经
//     unescapeMountField 反转义后比对)。
//   - 诚实空集:zpool list 无池 = rc 0 + "no pools available";zpool
//     import 无池 = rc 0 + "no pools available to import"
//     (testdata/zpool-list-empty.txt;空集判定不得只看空串)。
//   - 重复导入 stderr:"cannot import '<name>': a pool with that name
//     already exists";池缺席形态 "no such pool available";销毁/导出后
//     身份读 stderr "Cannot get properties of <name>: no such pool
//     available."(testdata/zpool-import-stderr-forms.txt)。
//   - 销毁残留:成员盘磁盘级 wipefs 只见 GPT/PMBR,无 zfs_member
//     (标签在 -part1 内层;testdata/zpool-destroy-wipefs-disk-level.txt;
//     签名判定须观察到分区层)。
//   - 行形态:zfs list -H -p 数据集行/快照行 TAB 分列,池根行
//     canmount=off mountpoint=none 为真实词面(testdata/zfs-list-rows.txt);
//     池 GUID 读回为 ≤20 位十进制串;EDQUOT 负向 stderr "Disk quota
//     exceeded"(载荷必须不可压缩——compression=on 吞全零);无进行中
//     scrub 的 `zpool scrub -s` rc=1 "cannot cancel scrubbing <name>:
//     there is no active scrub"。
//
// 捕获前本包解析钉测以旧仓实机样本为暂替钉(two-of-three:旧仓 2.3.9
// 实测 + 本仓 VM 复核);上列 ⚠ 两处即 VM 轮红测更正的落地。
//
// 参见 docs/architecture.md §5.1;internal/domain/storage/create_redundancy.go;
// internal/helper/mountvocab.go。
package zfs
