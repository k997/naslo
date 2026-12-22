// Package observe 是通用观察缓存设施:进程内、不持久化——boot 天然清空
// 缓存,不加迁移表。观察源的形状由调用方以泛型注入(Observe(ctx)
// (T, error),Provider 窄接口或 ProviderFunc 适配),包内不绑定任何具体
// 领域类型。
//
// 读时投影与三态语义(architecture.md §3.2/§4.2:观察结果是后端资源的
// 事实依据;Unknown 是观察缺失或过期,不是第三种管理关系):
//
//   - 命中未过期 → 直接返回缓存(Snapshot.Known=true,携带实际采集时刻
//     作新鲜度锚点);
//   - 过期或缺失 → 合并进(或启动)一次 provider.Observe,以结果更新
//     缓存;
//   - Known=false 是观察缺失、尚未完成或已过期(Unknown,不是错误);
//   - 观察失败是错误,如实上抛(后台腿交维护运行方记录)。失败不毒化
//     旧条目,但对外投影仍按「未过期才有效」——旧值仅内部保留(诊断/
//     下次重试),只经 Peek 的只读面可见,绝不从 Get 外泄(不
//     stale-allow:拿不到新观察就返回 Known=false,绝不回吐过期值)。
//
// TTL 与自调度刷新:条目按实际采集时刻 + TTL 裁决新鲜度;后台刷新周期
// 在构造时钳制到严格小于 TTL(保证读时大多命中——旧仓 D-19/D-22 的根
// 因正是观察节奏远低于新鲜度窗口)。读取不续期:读不重置 TTL、不推迟
// 刷新;新鲜度永远从实际采集时刻裁决,负年龄(时钟回拨)fail closed。
//
// 本包是公共设施(architecture.md §2):不依赖任何业务领域;不产生
// wire 错误码——provider 的错误原样上抛(fmt 包装保留 errors.Is/As 对
// typed code 的解析),Unknown 走 Snapshot.Known 而非错误通道。观察版
// 本与领域语义由 T 自带;本设施只锚定实际采集时刻。
package observe
