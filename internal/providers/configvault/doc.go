// Package configvault — config export/import 的 age 加密封装
// (naslo-lrj.4,architecture.md §13「配置导出……使用加密包保护」)。
//
// 裁决(票面 + 仓库先例):age 公钥加密走 age 二进制子进程,不引纯 Go
// 实现——filippo.io/age 是仓库没有的第三方依赖(go.mod 只有
// golang.org/x/crypto 与 modernc 系;x/crypto v0.57.0 已不含 age 包),
// age 规格的整体自研不属于本票。注册姿势照 providers/restic、
// providers/container 的先例:exec.LookPath 在包 init 解析绝对路径,
// RegisterClasses 显式可重入(测试用真二进制竖切注册);工具缺席 →
// 类不注册 → 调用得到 typed EXEC_CLASS_UNREGISTERED(诚实降级,不是
// 运行时 PATH 劫持面)。
//
// 领域分层:protection 域声明自己的消费端口(ArchiveVault 形状),
// 本包提供 Vault 适配实现;领域永不 import Provider 包(与
// protection.Engine 端口同族)。
//
// 预算纪律(NX-0469:大输出永不整体物化):解密走 executil.Stream
// 面,明文以 LIMIT+1 限额流入调用方的临时文件,超限 typed
// PAYLOAD_TOO_LARGE 拒绝并关断管道(EPIPE 杀子进程)——解密预算化
// 是本包的契约,不是调用方的自觉。
//
// 秘密卫生:私钥身份文件只以绝对路径进 argv(age CLI 形态),文件本身
// 0600 由调用方管理;argv/env/错误消息不携带密钥材料,age 的 stderr
// 只以有界摘要在 typed 错误中出现。密文层的认证失败(错 key/篡改/
// 截断)在 age 面不可区分,同答一个 typed CONFIG_VAULT_AUTH_FAILED
// (解密面);加密面的非零退出是「请求被拒」,答 CONFIG_VAULT_
// ENCRYPT_FAILED——错因归因不跨面混同(naslo-l4nj)。
//
// 参见 docs/architecture.md §13、docs/lessons/identity-security.md §3。
package configvault
