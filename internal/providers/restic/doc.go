// Package restic — restic Provider:备份后端实现(naslo-lrj.1)。
//
// 本包是 architecture.md §8.1 备份最低契约里 restic 后端的执行面:
// 执行备份、列出恢复点、恢复、验证。Provider 只拥有引擎事实
// (仓库/chunk/传输内部),恢复点台账、保留策略与验收判定属产品层
// (naslo-lrj.2),本包只交 typed 回执,不派生业务决定。
//
// 纪律(继承旧仓 Nexora backuprepo 适配器,N-0568 族):
//
//   - typed argv:每个命令都是 argv 数组,经 executil 命令类注册表的
//     argv 白名单在 spawn 之前钉死参数形态;永不经过 shell。
//   - 密码只走 env 白名单:RESTIC_PASSWORD 是类声明的 env key,经
//     executil 的最小显式环境注入子进程;argv 面永不携带密码
//     (canary 测试逐元素钉死)。旧仓的认证 token/凭据机制整体剥离,
//     不进 naslo。
//   - exit/killed 分类复用 executil 分类器(docs/lessons/concurrency.md
//     §3):观察到的退出(任何码,含 restic exit 1/3)是带码 Result;
//     被杀(caller cancel/timeout/外部信号)按类声明的 cancel-safety
//     折叠——只读/幂等类答 typed 取消,破坏类(forget/prune)答
//     EXEC_UNCERTAIN,禁止盲重试,必须重观察。
//   - 读回验收(§8.1):backup 的成功以"tag 重读唯一 + 清单重推导 +
//     digest 锚定"为准,引擎安静回执本身不算成功(no-false-completion);
//     清单重推导跳过真实 restic ls 的祖先链(绝对源重根于 "/" 产生的
//     树结构),真逃逸 fail-closed 整拒。
//   - SFTP 会话的 ssh config 由 MaterializeConfig 以 0600 O_EXCL 落盘,
//     用毕清理;密钥材料永不过 argv(NX-0355/PS-011 姿态)。
//   - S3 对象存储会话(naslo-dpt.5)的访问/秘密密钥对只走类 env 白名单
//     (AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY),与仓库密码同纪律;
//     位置串永不携带凭据(userinfo/query 形态在语法门外),无凭据缝的
//     s3: 位置在 New 处 typed 拒绝,绝不匿名硬跑。restic 的 s3: 位置
//     语法(明文端点必须显式 http:// scheme)以真二进制钉死(s3.go 文
//     件头)。
//
// 命令类在 init() 注册进 executil 注册表(编译期注册表;装配 Seal 调用
// 点属 cmd/nasd 后续票)。restic 二进制解析不到时注册为空,装配方在
// Seal 前检查类在场(fail closed:无二进制 = Provider 不可用,typed 拒绝)。
//
// 参见 docs/architecture.md §8.1。
package restic
