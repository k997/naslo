// Package sync — Sync 引擎 v1(naslo-rd6.1):单向镜像;内容基线判变;
// 冲突保留双方不自动覆盖。语义与冲突矩阵以 docs/architecture.md §8.2 为
// 唯一权威,下面逐字摘录(裁决原文,非转述):
//
//	「NAS↔NAS、本地目录和云端统一使用 Sync Task 的端点引用、方向及规则;
//	  传输适配按实际端点能力提供。NAS 侧本地路径必须属于已导入空间,远端
//	  凭据属于该任务。没有可靠枚举/条件写等必要能力的端点明确限制相应模式。
//
//	同步记录上次成功对应的双侧内容基线。内容摘要或后端可靠内容版本用于
//	判变,mtime/size/inode 只能作扫描提示,不能单独证明内容未变。端点身份
//	重建、完整扫描失败或基线丢失时停止删除传播,要求重新确认基线。
//
//	| 相对最后成功基线的变化       | 双向同步结果                       |
//	|------------------------------|------------------------------------|
//	| 双方未变                     | 保持                               |
//	| 仅一侧变化,另一侧仍为基线   | 传播变更,写前重验对侧             |
//	| 双方变化但内容一致           | 更新基线,无需重复传输             |
//	| 双方变化且内容不同           | 保留双方,记录冲突,不自动覆盖      |
//	| 一侧删除,另一侧未变         | 按已明确启用的删除传播规则执行     |
//	| 一侧删除,另一侧已修改       | 删除/修改冲突,保留修改内容        |
//	| 枚举不完整、端点失联或身份不可信 | 暂停该轮,不把缺失当删除        |
//
//	单向任务区分「仅更新」与「镜像含删除」。第一次运行先预览差异,含删除
//	需要明确授权;已授权自动任务每轮仍冻结本轮范围并重验,不要求用户逐文件
//	审批。重命名无法可靠识别时按新增/删除处理,不猜身份。
//
//	写入先在临时目标完成并校验,再发布并更新基线;中断按已确认项目恢复。
//	源或目标在传输期间变化则保留双方并报告冲突。双向同步最简实现允许按周期
//	扫描,无需构建实时分布式同步控制器,也不承诺锁住任意外部写。」
//
// 单向镜像两模式(naslo-dpt.6,实现在 mirror.go):MIRROR_UPDATE 仅更新
// (永不删)与 MIRROR_MIRROR 镜像含删除。与 rd6.1 引擎(KEEP/UPDATE/
// CONFLICT 冲突面)互补:镜像模式不走冲突面——单向无冲突语义,源是唯一
// 权威;「保留双方并记录冲突」的保护由差异预览替代(授权决策面向将发生的
// CREATE/UPDATE/DELETE 全集)。删除传播被两道门把守:作业级显式授权
// (AuthorizeMirrorDeletion 落 sync_jobs.delete_authorized_at,v035 列;
// 授权是显式动作,不是模式词的隐含默认;未授权轮次候选一律保留)与逐轮
// 冻结基线重验(每个删除候选执行前重验目的端钉扎版本与源端缺失,漂移=
// 跳过+如实入账,绝不盲删——三态纪律,Nexora 教训 6)。传输删除能力是
// 单独的可选端口 SyncDeleter(ports.go):适配器不实现则授权拒绝、删除
// 轮次 BLOCKED,绝不静默降级继续跑(工程纪律 7)。
//
// v1 执行面(引擎 rewrite,旧仓 Nexora/internal/domains/sync 的正确性内核
// 移植;考古裁决见 docs/audit/nexora/reports/sync.md):
//   - ports.go 形状复用:SyncTransport 端口结构性无 delete(删除传播 V1
//     不开放),版本 token 是对象身份、绝不是 mtime/size/文件名;
//   - 逐 item 三段式提交:ITEM_PREPARED 意图行 → transport durable 写 →
//     基线提交;崩溃窗口下「写成功但基线没记上」无害化——已提交项下轮判
//     KEEP(不双写),未决 ITEM_PREPARED 是不可信账本,判 fail-closed
//     CONFLICT 交显式决议,绝不自动重写;
//   - 身份探测先行(NX-0380):失联是输入,在状态机推进之前判定,run 从
//     IDLE 干净 BLOCKED,不把缺失映射成空目录;
//   - lease 恢复(NX-0501):非终态 run 行超 30min 崩溃租约即孤儿,CAS
//     归档 BLOCKED,归档与接纳新 run 同事务;
//   - 批间 yield(NX-0537):apply 循环批界让写面空闲一个完整写窗口,
//     长任务与控制面共享单写面,吞吐让位于公平性;
//   - 窗口 abandon 协议(NX-0471):消费者放弃的读窗口由引擎确定性释放,
//     finalizer 只是兜底;
//   - verify 只查 apply 接纳项(w205):每 item 恰计一次失败,报告不夸大;
//   - 幂等账本复用 internal/operation:同 key 重放接回原操作、同 key 异
//     请求 typed IDEMPOTENCY_KEY_REUSED、interrupted 行保留占用等待观察
//     ——sync 引擎不自建第二套幂等账本;引擎侧的崩溃恢复是 run 行租约
//     (recovery.go),与 operation 的 boot 清点互补。
//
// 已知限制(诚实登记,非已关闭缺陷,NX-0425 形状):判变的检测域是对象
// 身份/version token 面;version token 不变的双端原地改写对 KEEP 判定
// 不可见(known_limits 钉测登记;账本不为无人读过的内容伪造内容证明)。
//
// 与 operation 框架的接合(装配在 cmd,本包不注册):sync.run 类 handler
// 包一层 Engine.Run,Recovery 声明 RecoveryResume(handler 从自己的持久
// 证据恢复)。本包只是域内引擎;HTTP 面尚未立项。日程驱动已落域内
// (naslo-beq「S2 slot 制」:schedule.go 词汇与 slot 数学 + selfschedule.go
// 自调度循环——有界轮询、单调 CAS 消费 last_scheduled_slot、绝不
// success-ack);冲突决议面见 resolve.go(naslo-d2j)。
//
// 参见 docs/architecture.md §8.2/§9/§11。
package sync
