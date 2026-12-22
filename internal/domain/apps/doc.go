// Package apps — 应用:Generic/Custom Compose、官方集成、生命周期与存储
// 映射;不解释 Generic App 内部业务。
//
// 本包的域面(naslo-6xx.2,表由 migrations v017 落地,architecture.md §7):
//   - app.go:App 产品记录(一行 = 身份 + 类别 + 生命周期 + 外部事实
//     基线)。类别 Generic|Official|ExternalCompose(票面三类;导入
//     不转换);状态 Active|Uninstalled(卸载默认保留数据,§7)。
//     Install 三段纪律:纯校验 → 事务外盘面步骤 → 单写事务;名字唯一
//     只约束 Active 行(partial UNIQUE),卸载释放名字、重装同名成立;
//   - lifecycle.go:Start/Stop/ObserveRuntime(启停与基本状态:Runtime
//     三值回执如实上抛,运行状态不落库)、Uninstall(先证拆除、再 CAS
//     记录;盘面零触碰)、DeleteData(单独确认 + 范围守卫;删除资源
//     ≠删除数据,lessons 原则 8;naslo-mcod 残余登记腿:结算读回项目
//     命名卷,残余如实进应答/审计,读不可证 typed 拒绝结算);
//   - drift.go:compose 外部变化检测(Clean|Changed|Missing 呈现,基线
//     重置是显式确认;无 desired-state 自动回写);
//   - volumes.go:volume → Storage Space/Active SharedFolder 映射声明
//     (裸列引用、存在性只读 SQL 校验;本文件不做 compose 内容解释);
//   - composecheck.go:Compose 文件层预检与薄投影(naslo-bvc)——
//     Generic 安装与 ExternalCompose 导入在任何盘面步骤之前经窄适配层
//     (internal/integrations/composeparse,compose-go)解析,解析失败
//     typed 拒绝即无副作用;AppCompose 是装后展示面的只读投影(不落库);
//     引擎读回仍是运行授权的唯一裁决者,drift/生命周期零改动;
//   - runtime.go:消费者侧 Runtime 接缝(接口声明在 domain,container
//     provider 由装配适配注入;nil fail-closed);
//   - fsops.go:盘面步骤(写 compose、哈希、建/删数据目录)——全部在
//     写事务之外,每步写后必观察。
//
// 事务纪律与 sharing/storage 域对齐:RowsAffected 两段式(err 先上抛,
// n!=1 是 typed 冲突,0 行从不当成功);CAS 冲突回传当前版本(§4.3);
// 时间戳 jsonx 定宽 UTC;UID 前缀 app-/appvol-;错误经 internal/errs
// 类型化,不新增 wire 码。
//
// 后续任务:naslo-6xx.3(App catalog 骨架——来源/条目接本域 Install)、
// naslo-6xx.4(首个 Official Integrated App——kind=Official 的安装与
// 生命周期由其专用集成代码承担)、装配(把 container provider 适配成
// Runtime 注入 cmd/nasd;票 naslo-6xx.2 note 的装配债)。
//
// 参见 docs/architecture.md。
package apps
