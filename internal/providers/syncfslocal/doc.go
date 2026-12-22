// Package syncfslocal 是 sync 领域的本机文件树端点 transport(naslo-bfvli
// A 半):把「已登记 Storage Space 的宿主目录」实现成
// domainsync.SyncTransport(+SyncDeleter+CapabilityProber)的端点类
// (§8.2「NAS↔NAS、本地目录和云端统一使用 Sync Task 的端点引用、方向及
// 规则;传输适配按实际端点能力提供」)。
//
// 端点解析:StorageUID → storage.GetBinding 的宿主路径(ResolveRoot)。
// 绑定行缺席 = 该 uid 不是本机端点(装配层据此走远端 SFTP 分支);绑定
// 存在但路径为空 = 不可寻址,typed NOT_FOUND(与 restoreRootResolver 的
// 「… is not addressable」同词形,不泄露存在性);读失败逐字上抛。
//
// 与 syncsftp 的词汇逐字对齐:ErrDestinationOccupied(no-replace 创建撞
// 上已存在目标)、ErrDestinationChanged(条件替换/条件删除的围栏漂移)、
// ErrDestinationMissing(verify/删除发现对象缺席)、ErrSourceUnstable
// (源窗口无法证明稳定)、ErrSourceAbsent(读探针证实源文件缺席)。错误码
// 的声明与状态映射归 internal/domain/sync(resolve.go),本包只 wrap
// sentinel,不发明新码。
//
// 版本 token:本端点类没有服务端内容版本,Version = "sha256:<hex>"
// (内容摘要,§8.2 判变依据的第一形态)。mtime/size/inode 只在读窗的
// 稳定性证明里作辅助指纹,绝不单独充当版本(§8.2 硬裁决)。
//
// 读窗与 scratch(票面要求明确登记):本适配器不需要 scratch 根,理由
// 是窗口不是「复制到别处的字节」而是源 inode 的已打开描述符:
//
//  1. Read 打开源文件后完整读一遍算出内容摘要(Version/Digest 的内容级
//     证据),并用打开 fd 的前后指纹确认读取期间未被改写;随后把 fd 交给
//     调用方作为窗口;
//  2. 窗口在消费期逐块重算摘要,EOF 时与 Read 钉扎的摘要比对——不一致
//     即 wrap ErrSourceUnstable。写面先在同目录暂存文件里完成全部字节与
//     摘要校验,窗口报错时暂存物被回收、绝不发布,所以不稳定源的字节
//     永远不会落到目的端;
//  3. 全程没有把源字节复制到本进程的 scratch 区:窗口就是一个 fd,进程
//     退出(SIGKILL/OOM/升级)时内核直接释放,不存在需要 boot 清点的
//     崩溃遗留。这是与 syncsftp 的结构差异(远端字节必须落地才能被引擎
//     消费),不是省略了必做的持久化;
//  4. 窗口实现 io.Closer,EOF 自关闭与引擎 abandon 协议(NX-0471)可
//     组合;没有 finalizer 依赖。
//
// 安全纪律(与 fslocal 盘点/ files 数据面同族):一切对象解析从钉扎的
// root fd 出发逐段 openat(O_NOFOLLOW|O_CLOEXEC),路径字符串从不参与
// 解析;符号链接不跟随、不作为内容映射(枚举面跳过,寻址面 typed 拒绝);
// 子项 dev 必须等于根锚 dev(嵌套挂载在已导入树之外,typed 拒绝);scope
// 与 rel 逐段校验(".."、NUL、空段、超长、暂存前缀一律拒绝)。
//
// 装配缝:contentcore 的 syncTransportLeg 增加 local 分支(uid 命中
// storage binding → 本适配器;命中 sync_endpoints → SFTP),leg 继续承载
// SyncDeleter/CapabilityProber/scratch,不新增第二套 transport 类型。
package syncfslocal

// DefaultMaxScanEntries 是单次扫描的条目预算(与 syncsftp/fslocal 盘点
// 预算同形)。超限答 Complete=false——不完整扫描永远不是 keep/删除判断
// 的依据(§8.2 矩阵末行),绝不以部分树作删除依据。
const DefaultMaxScanEntries = 65536

// tempPrefix 是目的端同目录暂存物前缀。Scan 跳过它(transport 内部暂存
// 不是端点内容);寻址面(Read/Write/Verify/Delete 的 rel 与 scope 段)对
// 该前缀一律 typed 拒绝——两个面互不放松,与 syncsftp 的 tempPrefix 同一
// 名空间纪律。
const tempPrefix = ".naslo-sync-tmp-"

const (
	// filePerm 是发布对象与暂存文件的位形(与 files 写面 writeFilePerm
	// 同值;执行位不在同步内容语义里)。
	filePerm = 0o644
	// dirPerm 是写面补齐父目录的位形。
	dirPerm = 0o755
)
