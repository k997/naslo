// Package mergerfs — mergerfs 聚合挂载 Storage Space Provider(naslo-d3z.3;
// architecture.md §5.1「mergerfs:后端先聚合文件树,再作为空间使用;不承诺
// 冗余保护」)。
//
// 已交付(naslo-d3z.3 两阶段):
//  1. 观察面(挂载表 fuse.mergerfs 条目 + .mergerfs 伪文件的
//     user.mergerfs.* 配置 xattr,全部只读)与冗余规划面(Planner,
//     实现 storage.RedundancyPlanner:只答容量优先,如实无冗余)
//     (2026-10-06);
//  2. 效应命令类与效应动词面(2026-10-07):commands.go 的
//     mergerfs.mount.fuse(-o allow_other,default_permissions <branches>
//     <mp>,实机词形)与 mergerfs.unmount.fuse(fusermount3 -u);
//     effects.go 的 MountOp.Mount/Unmount(写后挂载表读回认账/观察到的
//     缺席)与 SetConfig(运行时配置 setxattr,封闭键表 {branches,
//     minfreespace},写后逐字读回复核)。域执行面对该布局仍 typed
//     UNSUPPORTED(create_redundant.go,不冒充支持)——挂载+fstab 词形
//     的 VM 实机腿与装配接线归后续批次;类型/词形在此钉死。
//
// 解析钉死记录(2026-10-06,Debian stable 容器 root 腿,mergerfs
// 2.40.2-5,FUSE 真实挂载;样本逐字存本包 testdata/):
//   - 挂载表形态:「… - fuse.mergerfs 0:1 rw,user_id=0,group_id=0,
//     default_permissions,allow_other」——默认 source 是 "0:1"(内部序号,
//     不是分支列表!);设 fsname= 时 source 换成 fsname 值。检测主键=
//     fstype fuse.mergerfs + 挂载点,绝不解析 source 求分支。
//   - 配置观察面:.mergerfs 是伪文件(不是目录),user.mergerfs.* xattr
//     承载全部配置:user.mergerfs.branches="/b0=RW:/b1=RW"(带 RW 模式)、
//     srcmounts="/b0:/b1"、minfreespace="17179869184"(字节)、fsname、
//     mount、pid、version。getfattr -d -m - <mp>/.mergerfs 的文本渲染存
//     golden;生产实现原生 listxattr/getxattr(不经子进程)。
//   - 版本自报不可信:mergerfs --version 输出 "vunknown"、xattr version
//     同样 "unknown"——版本判定以包管理器记录为准(装配层事实),本包
//     观察面把 version 逐字带上、不做真假裁决。
//   - 分支目录在挂载表里不可见:分支列表只能从 xattr 读——这是"聚合的
//     文件树"与"挂载点"分离观察的原因(§5.1 后端先聚合文件树)。
//
// Planner 布局语义:容量优先 = MERGERFS_AGGREGATE(聚合既有目录,容量取
// 决于执行时选定的分支——方案面不承诺容量字节,NO_REDUNDANCY;不碰盘、
// 零擦除)。保护目标如实不出布局(mergerfs 没有冗余语义,§5.1)。
//
// 效应词形钉死记录(2026-10-07,Debian stable 容器 root 腿,mergerfs
// 2.40.2-5 + fuse3 3.17.2,FUSE 真实挂载;逐字输出存本包 testdata/
// mergerfs-effect-*.txt):
//   - 挂载词形 mergerfs -o allow_other,default_permissions /b0:/b1
//     <mp> exit 0,挂载表形态与观察 golden 同文(fstype=fuse.mergerfs,
//     source 默认 0:1);写穿透读回逐字(evidence.txt 落 epmfs 分支);
//   - 配置修改面:setfattr user.mergerfs.minfreespace=1073741824 与
//     branches="/b0=RW:/b1=RW" 后 getfattr 逐字回读——SetConfig 的
//     写读回环契约;全量 user.mergerfs.* 键族比 2026-10-06 金样本更宽
//     (cache.*/func.*/category.* 等,观察面 Extra 逐字透传不解释);
//   - 卸载词形 fusermount3 -u exit 0,卸载后挂载表无条目;重复卸载
//     umount 观察「not mounted.」RC=32(观察到的缺席/拒绝形态在案)。
//
// 参见 docs/architecture.md §5.1;internal/domain/storage/create_redundancy.go。
package mergerfs
