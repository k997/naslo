// Package nfs — NFS Provider:export binding 的发现、配置与验证
// (naslo-0t4.4;docs/architecture.md §5.2)。形状照 smb Provider(f7k.2/3)
// 逐件裁剪;服务端形态以 §5.2 逐字裁决为准:
//
//	「NFS 使用宿主 NFS 实现,保留 host restriction、身份映射等原生语义。」
//
// 即宿主内核 nfsd——管理面 = NAS 独占的 exports 片段文件(装配默认
// /etc/exports.d/naslo.exports,nfs-utils 逐文件包含)+ exportfs 装载 +
// showmount 观察。QNA 无另行裁决(qna/02 B4 只确认 NFS 语义词汇:
// root_squash、host restrictions,已钉进渲染基线);SMB 的「宿主/容器
// 双形态用户选择」(QNA A8)没有 NFS 对应条款,本包不发明容器形态。
//
// 最低协议契约逐条对照(§5.2):
//   - 发现/导入:属域层(sharing binding 行)+ 装配扫描,不在本包;本包
//     提供其消费的渲染/观察词汇。
//   - 观察:observer.go 三级证据链——L1 exportfs -v 只读内核表询问
//     (2026-10-05 审查裁决:观察链只走只读证据,-ra 装载动词只属于
//     Apply 管线)、L2 showmount 协议面枚举(含本片段导出路径 =
//     binding 实际效果)、L3 渲染重发射 digest;任一轴 Unknown →
//     Unknown(不可观察≠健康;唯一涵盖例外见 FoldAvailability)。
//   - 绑定启停:binding 的启停 = 该导出在片段中的进出,由 Apply 管线
//     承载(RenderInput 成员增减);内核 nfsd / rpcbind / rpc.mountd 的
//     服务生命周期是宿主服务管理域,本包不接管(无法安全管理的部分
//     不发明管理面),服务在否由 L2 轴如实呈现。
//   - 安全配置变更:control.go Apply——渲染→备份→原子写→读回复核→
//     exportfs -ra→重新观察,三态回执;选项集封闭
//     (rw|ro,sync,root_squash,no_subtree_check,secure),无自由文本选项。
//   - 实际效果验证:L2 showmount 枚举必须携带本片段的全部导出路径
//     (coversExpected);枚举缺路径 = NotServed 确证负。
//
// 已落组件:
//   - renderer.go:exports 片段纯渲染器(结构化输入→确定性字节+SHA-256
//     digest;结构字符 typed 拒绝,不转义绕过;整个片段文件即管理切片,
//     宿主任何手改都是漂移);
//   - observer.go:三级证据链 + exports 语法/showmount 输出解析
//     (golden 钉测);汇总落 storage availability 词汇;
//   - commands.go:nfs.exportfs.list(exportfs -v,只读表询问,观察 L1,
//     CancelSafe=true)/ nfs.exportfs.reload(exportfs -ra,效果发出型,
//     CancelSafe=false,仅 Control.Apply 管线)/ nfs.showmount.query
//     (showmount -e,只读探测,CancelSafe=true),LookPath 缺工具 →
//     类不注册 → typed EXEC_CLASS_UNREGISTERED;
//   - control.go:Apply 三态回执管线(观察不重放,SH-19;ACK 不是
//     证据,HOST-006 同族;读回复核不过关拒绝装载)。
//
// root 域的诚实边界:内核 nfsd 的装载腿是 root 专属(本机 nfs-utils
// 3.1.1 实测:非 root exportfs -ra exit 1,etab 锁 Permission denied;
// -v 非 root 打印锁错误却 exit 0——exit code 永不单独作数,L1 分诊为
// 通道损坏 Unknown;可用性折叠的涵盖例外让非 root 观察仍能凭 L2+L3
// 判定)。非 root 宿主上渲染/解析/观察(文件级)照常,装载腿如实确证
// 失败;真服务 e2e(root + rpcbind/nfsd/mountd 全栈)在 vertical_test.go
// 按 f7k.3 euid=0 skip 先例显式登记。与 SMB 并存:命令类命名空间 nfs.*
// 与 smb.* 不相交;协议级并存 e2e 属装配层(cmd/nasd)验收,不在本包绿域。
//
// 参见 docs/architecture.md §5.2;docs/lessons/config-mutation.md;
// docs/lessons/sharing-apps.md §1。
package nfs
