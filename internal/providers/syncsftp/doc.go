// Package syncsftp 是 sync 领域的远端 NAS 端点 transport:经 SSH/SFTP
// 与另一台 NAS 上的目录树做「枚举/读/条件写/验证/条件删除」(§8.2「NAS
// ↔NAS、本地目录和云端统一使用 Sync Task 的端点引用、方向及规则;传输
// 适配按实际端点能力提供」;票 naslo-dpt.7)。
//
// 选型出处:引擎 transport 缝(SyncTransport)是文件树语义缝——枚举、
// 稳定读窗、no-replace 创建、写前重验的条件替换——SFTP 的
// opendir/readdir、顺序读、SSH_FXF_EXCL、stat 围栏 + posix-rename 与
// 该缝一一对应;x/crypto/ssh 已是 go.mod 直接依赖(禁改),不需要第二套
// SDK。S3 兼容端点属另一类 transport(对象语义、ETag 版本、无条件删除
// ——删除能力缺失会禁用 MIRROR_MIRROR),本票不覆盖。
//
// 职责边界:
//
//   - 实现域端口,不发明平行词汇:SyncTransport(+SyncDeleter
//     +CapabilityProber)的 typed 结果词全部来自 internal/domain/sync;
//   - 能力是真实协议观察,不是静态假设:探针经握手 + 扩展协商
//     (fsync@openssh.com、posix-rename@openssh.com)+ scope 枚举首页
//     得出 EndpointCapabilities;对端不提供围栏扩展时 FencedWrite=false,
//     对应模式由域矩阵禁用——不降级硬跑;
//   - 版本 token 是内容摘要(sha256),不是 mtime/size(§8.2:「mtime/
//     size/inode 只能作扫描提示」):SFTP 无服务端内容版本,枚举期逐
//     文件读取算摘要是本端点类对「内容摘要用于判变」的诚实代价;代价
//     边界见 transport.go 的扫描预算;
//   - 身份 = (钉扎的宿主钥指纹, scope 规范 realpath) 的摘要。宿主钥
//     不匹配是 typed 确定性拒绝(绝无 InsecureIgnoreHostKey 形状);
//     SFTP v3 观察不到远端 inode,同路径远端重铺不被识别为身份重建——
//     这是本端点类的已登记边界,基线安全性由逐 item 版本重验承担;
//   - 凭据只在内存(注册表由装配层注入):永不落盘、永不进 argv、
//     永不进日志与错误串;
//   - 写的持久纪律:临时文件 + fsync + 发布 + 发布后 re-stat 观察(写后
//     必观察);durable 无法证明时 typed 拒绝。发布原语按语义分工:
//     no-replace 创建走经典 SSH_FXP_RENAME(服务端对已存在目标确定性
//     失败,绝不替换;naslo-1hh),条件替换走 posix-rename@openssh.com
//     (有意覆盖);RENAME 语义属 OpenSSH 钉扎类的实机观察,其他实现
//     自选语义的服务端类是已登记边界;
//   - 读面的每文件字节预算(naslo-08ceh①):读窗(readStagedWindow)与
//     逐文件摘要(hashFileByPath——Scan/Verify/写删围栏共用)按
//     DefaultMaxFileReadBytes(1 GiB,与域 rebaseline 的
//     maxRebaselineReadBytes 同量级)封顶。声明的尺寸超预算在开流前
//     typed 拒绝(零数据面请求、零 scratch);实际字节超预算在读中
//     typed 拒绝——两处都是 SOURCE_UNSTABLE:摘要/窗口证明不了完整,
//     绝不冒充。「报小尺寸、流式输出无限数据」的失控/恶意服务器类在
//     预算处确定性截停,本地 scratch 与带宽不再无界;
//   - 存在性探针 Probe(naslo-08ceh②):LSTAT + READLINK 围栏回答「该
//     相对路径是否仍是可映射的常规文件」,零数据流、零字节传输。三态:
//     nil = 在场;ErrSourceAbsent = 可证缺席;其余 = 无法证明。删除传播
//     与冲突决议的源端缺失重验消费它——存在性提问绝不为此开全量读窗;
//
// 连接策略:每个 transport 调用独立拨号(无连接池)——正确性优先,
// 复用属装配层优化空间(wiring 时按端点缓存)。会话级 IO 看门狗
// (naslo-tu32):SSH 握手之后的一切通道 IO 由看门狗兜底——ctx 取消
// 立即关闭底层连接解除阻塞的管道读,远端静默超过 idle 预算
// (DefaultSessionIdleTimeout,以「无完成的应答」为证据,健康但慢的
// 长会话逐请求续命)同样关闭;击杀按依赖类瞬态呈现,绝不冒充能力
// 裁决。装配面(cmd/nasd(已退役,naslo-mht4)/
// wiring.go)本票不接线,需求记录在票报告。
package syncsftp
