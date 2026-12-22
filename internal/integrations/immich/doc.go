// Package immich 是 Immich 官方集成 App 的深度集成实现(naslo-6xx.5.1;
// 契约基线 docs/integrated-apps/immich.md §6.1–§6.15,共有设计
// docs/integrated-apps/README.md §1–§4/§7–§13)。
//
// # 层位裁决(与 internal/integrations/jellyfin 同款布局,逐字沿用其
// 纪律、不共享其代码)
//
//   - 策展数据(镜像/端口/存储映射/健康契约/多服务 compose)仍在
//     naslo/integrations/immich(6xx.5 样例包,零持久化);§6.6–§6.14
//     的上游 API 客户端面(timeline/albums/people/memories/map/trash/
//     libraries/backup/search/流式上传取回)也在样例包,按固定版本
//     OpenAPI(v3.2.4)钉定形状,服务面按 § 消费;
//   - 本包 = 深度集成:协调状态持久面(README §3 固定状态模型,v031
//     迁移)、凭据密封消费面(README §2.2)、§6.3 IMMICH_ALLOW_SETUP
//     配置基线域面、编排服务面(service.go 实例/会话/开通 +
//     service_photos.go §6.6–§6.12 产品方法与按资产 ID 取回的流式资源面);
//   - §6.15 PhotosBackend 消费者小接口的适配在 cmd 装配闭合
//     (photos_wiring.go 逐字段投影;目录形状复制 jellyfin,不为两个
//     集成建共享 SDK,README §12;QNA F10);
//   - 不建设通用 PhotoEngine/Integration SDK:全部专有知识局部于本包。
//
// # 凭据分层(README §2.2 / immich.md §6.3–§6.5,验收红线)
//
//   - 管理 key(§6.3 scoped API key)仅控制面;密钥权限集合由策展面
//     钉死(不得默认 all);
//   - 映射普通用户持有服务器随机密码(§6.4),密封落库:用户 session
//     靠密码登录(§6.5),这与 Jellyfin 的 Quick Connect 是两条不同
//     的开通路径,不共享机制;
//   - 用户 session accessToken(§6.5)按 naslo session 逐会话密封落库;
//   - 401/403 不用管理凭据自动重试(README §8,原则 5 拒绝 fail-open)。
//
// # 错误纪律(README §9 表 227-237,lessons 原则 4/5/6)
//
// 两层折算,码不新增:
//
//   - 策展客户端面(naslo/integrations/immich)按观测折 typed 码:传输
//     失败/5xx → DEPENDENCY_BLOCKED(诚实携带观测状态码);上游 401 →
//     UNAUTHORIZED;403 → PERMISSION_DENIED;404 → NOT_FOUND;契约外
//     版本 → UNSUPPORTED;写入读回不一致如实报错不折叠;无自动重试
//     (调用方决定重试语义)。
//   - 本包消费侧按 photos_error.go 的统一咽喉折算 §9 九态词,钉在
//     Details["photosError"](信封 details 原样透传):上游 401/403 →
//     DEPENDENCY_BLOCKED + backend_auth_invalid(失效的是本方密封落库
//     的后端凭据,不透传成客户端 401/403);契约判定/形状漂移 →
//     backend_contract_mismatch;拨号失败 → backend_unavailable;
//     albums/libraries 面缺席 → library_unavailable;撤销后端腿任何不
//     可确认按 §4.3:153 → OPERATION_UNCERTAIN + operation_uncertain。
//
// # 实测钉死(lessons 原则 9)
//
// x-api-key 头 / 镜像不支持声明式 --user / 服务名内建发现三项已由
// 6xx.5 轮 1 实机钉死(票面在案,证据 /tmp/naslo-6xx5-vertical-
// evidence.log);本包后续客户端面按固定版本 OpenAPI(v3.2.4)竖切
// 逐 § 钉死,不凭文档转述。
package immich
