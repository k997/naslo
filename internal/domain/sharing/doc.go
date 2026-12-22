// Package sharing — Shared Folder 与协议 binding：SMB/NFS/WebDAV 绑定、权限配置、回收站/索引/隐藏选项；一个共享不跨多个空间。
//
// 本包的 DB 面（naslo-f7k.1，表由 migrations v008 落地）：
//   - paths.go：路径判定纯函数（旧仓 NormalizePath/overlaps/保留前缀
//     移植，docs/reusable-code.md #19；保留前缀换新命名 .naslo-）；
//   - shared_folders.go：Shared Folder 薄模型（真实目录引用 + NAS 元
//     数据，docs/02-requirements-summary.md §6）。写路径全部 CAS（
//     RowsAffected 两段式）；路径重叠在准入处拦截，冲突域经 alias.go
//     的别名端口扩展到同一真实 backing（旧仓 NX-0144）；删除落墓碑
//     （status='Deleted'，名字防复用，路径释放）；
//   - alias.go：同一 backing 别名域端口（consumer-declared，装配注入；
//     零值是读 v005 space_bindings 强字段的 fail-closed SQL 兜底）；
//   - share_bindings.go：多协议 binding 独立落行（各协议独立公开名
//     与配置；一个 binding 失败不回滚兄弟——逐腿单事务；权限语义
//     冲突产 ConflictWarning 派生数据，不强行统一、不阻塞写入，
//     architecture.md §5.2）；
//     的授权基础，§6.1 分层的产品授权层事实源；
//   - delete_guard.go：folder 删除守卫（逐引用列证据，binding 是
//     显式解除面——naslo-d9x.10）；
//   - revocation.go：协议撤权终止缝与两条撤权动词（binding 撤销 =
//     DrainBindingShare 先断后删；用户禁用传播 = 主体可达 share 逐条
//     撤权终止；三态回执如实，腿缺席/不配/被拒不谎报 drained——
//     naslo-6en，architecture.md §6.1）。
//
// 后续任务（naslo-f7k.2+）：SMB renderer/观察、服务控制与账号同步、
// 权限 binding/有效权限、纵向切片验收。
//
// 参见 docs/architecture.md。
package sharing
