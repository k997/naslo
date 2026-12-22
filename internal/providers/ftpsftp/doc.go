// Package ftpsftp — FTP/FTPS/SFTP Provider:协议 binding 的配置渲染、
// 观察与文件面管线(naslo-lim.4;docs/architecture.md §5.2 问答 02 H1;
// docs/feature-provider-matrix.md P0)。形状照 smb/nfs Provider 逐件裁剪,
// 不抄代码。
//
// 选型裁决(matrix P0 → 本票落地):SFTPGo 单二进制承载三个协议——矩阵里
// 唯一同时覆盖 SFTP/SCP + FTP(S)(+ WebDAV/HTTP)的 A 级候选;OpenSSH
// internal-sftp 同为 A 级但只覆盖 SFTP,且是独立实例形态(不同实现并存,
// §5.2「不建立额外代理」),不在本票范围,如实记为可选替代。SFTPGo 实测
// 版本 2.7.6(docker drakkan/sftpgo@sha256:1edd28d8 抽出 /usr/local/bin/
// sftpgo,同二进制本机直跑),全部后端语义钉自该版本真实行为。
//
// 实例形态裁决(§5.2 + nfs 先例):sftpgo serve 是前台进程,无自守护形态,
// 且其配置文件无热加载(2026-10-06 实测钉死:运行中改配置文件,监听零
// 变化,日志零 reload 记录;executil 子进程 Pdeathsig=SIGKILL 也从类型
// 系统上排除「包内拉守护进程」)。因此本 Provider 拥有文件面(配置文件 +
// 用户 dump 的渲染/写盘/读回观察),进程生命周期归宿主服务管理域
// (systemd/容器,装配与 VM 职责)——nfs 包同一先例逐字:「无法安全管理的
// 部分不发明管理面,服务在否由观察轴如实呈现」。Apply 的诚实回执携带
// RestartPending:文件代际已落盘核验,运行中实例是否已服务该代际,本包
// 不可证(HOST-006 同族:交付≠生效)。
//
// 数据提供者裁决:memory driver + 启动 dump(serve --loaddata-from 或
// data_provider.name 指向的 dump 文件,实测 memory driver 从 name 路径装
// 载)。用户记录是 NAS 渲染的确定性 JSON:凭据只进哈希/公钥形态(明文
// 口令在渲染入口 typed 拒绝,digest 永不钉秘密),每次重启从 NAS 文件收
// 敛——NAS 声明态即提供者态,宿主经运行时改动无持久性(诚实属性,不是
// 缺陷)。实测钉死:一条非法用户记录使整份 dump 装载失败(all-or-nothing,
// WARN "provider initialized but data loading failed")——渲染端必须镜像
// 后端校验,typed 拒绝在触盘之前。
//
// 权限面映射(rw/ro/deny,实机逐腿钉死,clients = curl/libssh2、curl/FTP):
//
//	RW   → permissions {"/": ["*"]}              读写实腿:读+写 exit 0
//	RO   → permissions {"/": ["list","download"]} 实腿:读 exit 0;写 FTP 553
//	       "no upload permission"(curl exit 25)。["download"] 单 token 实测
//	       断腿(FTP 取文件 78 / SFTP 79:list 是读面的必要成分,最小诚实对)。
//	DENY → status=0 记录 + 合法 permissions       实腿:登录 530/Login denied,
//	       服务端日志逐字 user "X" is disabled(connection_failed)。空
//	       permissions 记录实测整份 dump 被拒(后端校验),故 DENY 用
//	       disabled 记录表达,不是空权限记录。
//	缺席 → 无记录                                 wire 与 deny 同形(530/反
//	       枚举,与 smb「invalid users vs 缺席」同一诚实关系:区分活在
//	       源字节与产品层投影,不虚构 wire 级区分)。
//
// 能力差异如实呈现(§5.2「按真实后端语义呈现能力差异」):
//   - FTP(Plain)是明文协议:凭据与数据线上可读;FTPS(explicit,实测
//     "421 TLS is required" 拒明文)是同一 binding 的 TLS 收窄,不是两种
//     产品;implicit 同支持。明文风险由渲染输入的 TLSMode 词汇如实落盘。
//   - SFTP 的 host key 与会话密钥能力来自后端;host_keys 显式路径存在才
//     可用(实测:显式路径缺失 = "will not be created" + SFTP 服务启动
//     失败),缺省由后端在配置目录自动生成(实测日志钉死);装配可经
//     ConfigInput.HostKeys 钉路径,生成归装配。
//   - 逃逸边界实测钉死:share 内 symlink 指外 = SFTP Permission denied /
//     FTP 不存在;../ 归一化不出 home;后端 home_dir 圈定为数据面边界。
//
// 最低协议契约逐条对照(§5.2):
//   - 发现/导入:属域层(binding 行)+ instance 登记面(lim.1),本包出
//     示身份证据(instance.go),不消费登记状态。
//   - 观察:observer.go 三级证据链——L1 逐 binding 协议门面探测(TCP +
//     协议问候:SSH-2.0 / 220;refused=确证负);L2 配置与 dump 的 typed
//     解析(NAS 锚 + 未知键拒绝);L3 双产物读回 digest(字节全等);任一
//     轴 Unknown → Unknown(不可观察≠健康)。
//   - 绑定启停:binding 的启停 = 该协议 binding 在渲染输入中的进出,由
//     Apply 管线承载(nfs 先例);进程重启归宿主管理域。
//   - 安全配置变更:Apply——渲染→备份→原子写→读回复核(digest 不符拒绝
//     结算)→文件面观察,三态回执。
//   - 实际效果验证:L1 门面 + vertical_test.go 真连读写(协议级证明),
//     实测证据逐字存于测试与票面简报。
//
// 零子进程诚实缺省:本 Provider 零命令类(没有 reload CLI;观察走 TCP 门
// 面,不走 executil)——与 smb.*/nfs.* 命名空间天然不相交。vertical 测试
// 用普通 os/exec 充当「宿主监督进程替身」拉起 sftpgo serve(注释钉明:
// 监督是宿主形态职责,不是包内命令类)。
//
// 参见 docs/architecture.md §5.2;docs/feature-provider-matrix.md §5/§6/§15;
// docs/lessons/config-mutation.md。
package ftpsftp
