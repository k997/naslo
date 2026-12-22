// Package certs — NAS 自身 TLS 证书服务：证书代际面（自签铸造/导入/轮换/回滚）
// 与自签信任处理的事实面。
//
// 契约（docs/architecture.md §12）：
//
//	TLS 只服务 NAS 自身；自签证书需客户端信任处理，不能反向要求 Core 建
//	证书中心。
//
// docs/02-requirements-summary.md §19：WebAuthn/Passkey 依赖 secure origin，
// 但"WebAuthn 不反向要求 Core 建统一证书/反代平台"。docs/qna/
// 04-api-mobile-security.md D.1 同裁决。票 naslo-hm4.1 验收：自签安装后
// HTTPS 可用；浏览器信任路径有明确引导；HTTP 不再强制。
//
// 代际模型（docs/reusable-code.md #50 旧仓 tls_bootstrap.go/tls_product.go
// 的纪律调查参考——调查参考非搬运许可，本包是新实现）：
//
//	<dir>/cert.pem + key.pem     初始自签对（无指针时的锚）
//	<dir>/active                 指针文件：命名 ACTIVE 代际（gens/<id>）
//	<dir>/gens/<id>/cert.pem     代际证书（0644）
//	<dir>/gens/<id>/key.pem      代际私钥（0600）
//	<dir>/gens/<id>/origin       来源记录（"self-signed"/"imported"，0644）
//
// 锚纪律（本包的类型化拒绝全部围绕它）：
//
//   - 指针存在 → 命明代际是唯一身份：缺失/损坏/来源记录缺失一律
//     CERT_ANCHOR_DAMAGED，绝不回退到初始对（会复活被替换的身份），
//     绝不重新铸造（会伪造操作者已核对过的指纹锚），绝不自动愈合。
//   - 指针缺席 → 初始对是锚：半 present（cert 有 key 无或反之）同样是
//     CERT_ANCHOR_DAMAGED——静默重铸会让打印过的指纹失去可核验性。
//   - 晋升只有一步：指针文件经 rename 原子替换。任何时点崩溃，指针要么
//     仍指旧身份（轮换未生效），要么已指完整新代际；不存在半新半旧
//     中间态，因此不需要也不允许任何自动愈合。
//   - 轮换 fail-closed：新代际未完整落盘并验证之前，指针不动；候选校验
//     失败旧材料原样保持（失败保留旧安全证书）。
//
// 诚实边界（本包不宣称）：
//
//   - 候选准入是叶子级：pair 匹配、有效期、ServerAuth EKU、至少一个 SAN、
//     KeyUsage 钉扎时含 digitalSignature。证书链构建与主机名匹配不在此
//     判定——SAN 清单经读面完整暴露，与部署名的适用性是操作者带外判断。
//   - 无 ACME、无证书签发中心、无证书下载面。导入的证书文件由操作者带外
//     取得（requirements §19：不建统一证书平台）。
//   - 客户端信任分发不在 NAS 能力范围内：NAS 无法把信任装进浏览器/操作
//     系统信任库（trust.go 的边界注释）。本包提供的是可核验事实（指纹、
//     有效期、SAN、来源）与自签事实判定，引导文案在传输层组合。
//   - 本包只落盘指针与代际；正在运行的服务何时加载新材料是装配面的观察
//     事实。本 build 无进程内 reload，重启后生效——写应答返回的是晋升后
//     重新从盘上读回的实际状态（写后必观察），不是"服务已加载"的断言。
//   - 私钥是凭据：0600、O_EXCL、fsync（文件+目录），永不进日志、错误
//     消息或审计（错误只带路径与代次元数据）。
//
// 依赖方向（archtest 规则 (a)）：本包不 import 其他域包；传输面经
// internal/api 的消费者小接口进入，装配（cmd/nasd）投影。
//
// 参见 docs/architecture.md。
package certs
