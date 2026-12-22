// Package remotemount — 远程挂载 Storage Space Provider(NFS/CIFS 客户端
// 侧,naslo-d3z.4;architecture.md §5.1「NFS/CIFS 等远程挂载:使用宿主
// 挂载机制与凭据;远端身份、断连和重连单独观察」)。
//
// 与 internal/providers/nfs(NFS 服务端 export binding,§5.2)分工:那
// 个包把本机目录导出给别人;本包把别人的导出挂进来当 Storage Space 后端。
// 两个包同在 nfs.* 命名空间但命令类不相交(nfs.exportfs.*/nfs.showmount.*
// vs nfs.mount.*),跨 Provider 不互 import(smb/nfs 同款纪律)。
//
// 已落组件:
//   - intent.go:意图面——协议(nfs|cifs 封闭词表)、远端地址、导出/共享、
//     挂载点、凭据引用(SecretRef,不落明文)与每协议封闭选项词表;
//   - commands.go:mount.nfs/umount.nfs/mount.cifs/umount 经 executil 编译期
//     命令类(argv 白名单,装配期解析绝对路径,缺工具 → 类不注册 →
//     EXEC_CLASS_UNREGISTERED);全部效果发出型(CancelSafe=false):
//     挂载/卸载被杀时效果范围不可证明,按三态纪律重新观察,永不盲重试;
//   - observe.go:写后必观察——/proc/self/mountinfo(经 storage 的
//     MountTableReader 端口,与本地盘同一事实源)里的远程条目扫描,以及
//     有界可达性探针(stat 子进程类:硬挂载的 stat 会在内核里挂死,
//     进程级超时是唯一能体面收场的观察形态——2026-10-05 实测钉死);
//   - mount.go:Mount/Unmount 产品面——意图校验 → 写前观察(挂载点存在、
//     目标未被占用)→ 效果(恰好一次)→ 写后观察(ACK 不是证据:
//     mount exit 0 而 mountinfo 无条目 = 结果不明,绝不结算);
//   - credentials.go:CIFS 凭据裁决——秘密只走 stdin(PASSWD_FD=0 +
//     executil.RunWithStdin 一次性管道),绝不进 argv/env/磁盘;
//     NFS 用 AUTH_SYS 主机身份,不携带秘密(krb5 不在本轮范围)。
//
// 实机钉死记录(2026-10-05 首钉,2026-10-06 全量复验并逐字扩充;宿主
// nfs-utils 3.1.1 / cifs-utils 7.8,容器内 root 腿用同版二进制;分类分诊
// fixture 逐字对齐本记录):
//   - mount 退出码族:mount(2) 失败恒 exit 32(NFS/CIFS 同);唯一例外
//     实测:CIFS 缺挂载点 exit 1("Couldn't chdir to ...: No such file or
//     directory")。umount 忙分工具族:nfs-utils umount.nfs = exit 16
//     "device is busy";util-linux umount(cifs 腿)= exit 32
//     "target is busy."。退出码只用于"成败"分诊,拒绝原因按 stderr 文本
//     分诊:CIFS "mount error(13)"=凭据被拒(错密码与密码带换行同文本)、
//     "mount error(2)"=共享不存在、"mount error(111)"=连接拒绝、
//     "mount error(22)"=选项无效;NFS "reason given by server: No such
//     file or directory"=导出登记在案而服务端目录缺失、"access denied by
//     server"=host 限制——注意导出表里完全没有的路径也是 "access denied
//     by server"(本版本 mountd 对未导出路径返回 ACCES,EXPORT_ABSENT 只
//     认 reason-given 文本)、"rpc.statd is not running"、服务端 rpcbind
//     重启后内核 nfsd 注册即丢 = "Program not registered"/"requested NFS
//     version or transport protocol is not supported"、未知选项 =
//     "an incorrect mount option was specified"。stderr 不携带密码(实测)。
//   - mountinfo 真实形态:testdata/mountinfo-*.golden(容器真实挂载逐字
//     捕获,2026-10-06 重挂复核逐字节一致);注意 NFS 源字段保留挂载时的
//     书写形态(主机名原样出现),观察匹配以挂载点 + fstype 为主键,不做
//     源字符串全等判定。
//   - CIFS 凭据:PASSWD_FD 是环境变量通道(不是 -o 挂载选项!经 -o 传递
//     会原样漏进内核 → "cifs: Unknown parameter 'PASSWD_FD'" error(22),
//     2026-10-06 实测钉死)——credentials.go 恒以 PASSWD_FD=0 环境变量 +
//     executil.RunWithStdin 一次性管道投递;该通道读密码逐字、无提示、
//     不剥换行:实测带尾部 "\n" 的投递就是 error(13)——本包因此从不追加
//     换行,密钥字节按调用方给定的原样投递。
//   - 断连/重连(§5.1 单独观察的证据分离):服务死而条目仍在——
//     "已挂载"≠"可达";CIFS 默认 soft,读立即 EHOSTDOWN("Host is down");
//     NFS 软挂载 EIO("Input/output error"),硬挂载读挂死(进程级探针
//     的存在理由;stat 预算外被杀 exit 124 实测);服务恢复后同一条目上
//     读取恢复——重连可观察。双协议导入→读写→断连→重连全链实弹复验。
//   - 容器化 NFSv4(4.1/4.2)成功链未在本环境达成(nfsdcld/pseudofs
//     环境限制,非产品代码问题;2026-10-06 复测 vers=4.2 仍报
//     "reason given by server: No such file or directory"):v4 成功形态、
//     nfs4 fstype token、以及 v4 侧全链 → tests/vm 腿(README 登记),
//     不在本包绿域冒充。
//
// 产品面边界(本轮,migrations 不动):台账(space/bindings/挂载记录)
// 接线在下一轮——远程挂载的 fstab 持久化需要 helper fstab 词表扩 nfs/cifs
// 与迁移取号(v028 已被 lim.1 占用,取号前先核实链尾),本包只提供意图
// 面、执行面与观察面;装配层(cmd/nasd,本票禁碰)以
// BackendCapabilities.RemoteMount=true 声明能力并把 ProviderName 登记进
// 方案面的接线(naslo-d3z.1 的 PlanCreation 已有对应分支)。
//
// 参见 docs/architecture.md §5.1;docs/lessons/storage.md §8(盲挂/占位
// 教训——本包的挂载点预检与已占用拒绝是同一防线的远程侧)。
package remotemount
