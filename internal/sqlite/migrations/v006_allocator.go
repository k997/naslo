package migrations

// v6:数字身份分配器状态(naslo-cvq,docs/architecture.md §6.1)。
// NAS-managed UID/GID 的分配事实落两张表——分配器是高水位单调计数器加
// 分配台账,不建通用回收池(docs/reusable-code.md #6:「新建 2 张表」;
// nas_meta 是固定列 singleton 表,settings 是核心骨架的产品设置表,
// 两者都不承载分配器状态,键值借用会破坏域边界与 CAS 纪律,故建表):
//
//   - id_allocator_state:单行(singleton=1)分配器状态。
//     high_water 是分配前沿:每次成功分配在同一写事务内推进到发出的
//     号(高水位独立于 MAX(col),台账行不随主体删除而消失,单调性
//     不依赖任何行集——docs/lessons/persistence.md §4);
//     floor 是持久化地板:已发出最大号的镜像,只升不降,单调计数器
//     的第二事实源(D-21,§4「单调量要有第二事实源对账」)。restore
//     自检拿它与 high_water 对账:high_water < floor 即高水位被回退,
//     冻结分配,绝不静默重发;
//     frozen/freeze_reason 是冻结状态与原因,粘滞——连续性无法证明
//     时分配拒绝(旧仓 REC-012 冻结姿态在本仓由 v6 表落地)。
//   - id_allocations:分配台账,一行一个永久消费的号。分配过的号
//     行永远留在表里(删除主体不删台账行),分配跳过全部已存在号,
//     这就是「墓碑永不复用」的单表形态;MAX(numeric_id) 同时充当
//     地板对账的第二事实源。reason 词汇:ALLOCATED(分配器发出)、
//     TOMBSTONED(回收退役)、IMPORTED(外部号认领,防导入撞号)、
//     HISTORY_GAP(历史缺口,连续性不可证明)。
//
// 种子行:新库 bootstrap 时本迁移插 singleton 行(nas_meta 的 singleton
// 由迁移引擎在最后一个迁移里插,与本表无关;本表种子必须在建表同一步
// 落,分配器构造只 SELECT 不 INSERT)。升级路径(既有 v5 库)同样执行
// 这条 INSERT,得到零状态起点。
//
// 纪律:单表无外键(骨架 v2 沿用,跨表关系由引入它的迁移负责;台账行
// 不与 principals 建外键——墓碑必须活得比主体行久);时间列定宽 30 字
// 符 jsonx UTC;INTEGER CHECK 钉死下界。

const allocatorV6 = `
CREATE TABLE id_allocator_state (
	singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
	high_water INTEGER NOT NULL DEFAULT 0 CHECK (high_water >= 0),
	"floor" INTEGER NOT NULL DEFAULT 0 CHECK ("floor" >= 0),
	frozen INTEGER NOT NULL CHECK (frozen IN (0,1)),
	freeze_reason TEXT NOT NULL DEFAULT ''
);
INSERT INTO id_allocator_state (singleton, high_water, "floor", frozen, freeze_reason)
	VALUES (1, 0, 0, 0, '');
CREATE TABLE id_allocations (
	numeric_id INTEGER PRIMARY KEY,
	reason TEXT NOT NULL CHECK (reason IN ('ALLOCATED','TOMBSTONED','IMPORTED','HISTORY_GAP')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
)`

func init() {
	register(Migration{Version: 6, SQL: allocatorV6})
}
