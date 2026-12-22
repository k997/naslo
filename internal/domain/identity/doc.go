// Package identity — 身份与认证：多来源 User/Group/App Identity、产品权限、
// 后端映射、登录会话；不建 IAM 平台（architecture.md §6.1）。
//
// 本包的 DB 面（naslo-7e8）：
//   - principal.go：principals 行 CRUD（source/type/state；唯一键
//     (source,name)，同名不同源两行合法）与产品角色 Admin|User
//     （principal_roles，只授予 USER 型主体）；持久化面是消费侧小接口
//     ControlDB（方法集 = naslo/internal/sqlite.DB 的 Mutate/Read），装配
//     层注入实现；
//   - group.go：组成员关系（组按稳定 UID 引用）；
//   - delete_guard.go：删除守卫——按「表.列」清单逐面检查引用，typed
//     DEPENDENCY_BLOCKED 列出依赖，不做通用依赖图引擎；
//   - secret_material.go：secrets 信封加密（naslo-ak4）——AES-256-GCM 双层
//     信封（dataKey 密封、master key 包装）、AD 绑定 ref/version/purpose、
//     master key 0600 O_EXCL fsync 受限文件（坏钥拒启）、dataKey 用后清零、
//     ephemeral key 分类型分 API 不落盘；
//   - secret_store.go：密封 blob 经注入的 ControlDB 落控制库（表契约见文件
//     头，v004 迁移落地；master key 文件与密封数据分离保存）。
//
// 子包 rights 保留产品 RW/RO/DENY 与 UI 四态词汇，以及管理权常量；具体
// 授权由 Storage 与各 Provider 按产品需求执行。
//
// 子包 auth：认证三件套与会话（自 Nexora 搬运，见其包文档）。
//
// 参见 docs/architecture.md。
package identity
