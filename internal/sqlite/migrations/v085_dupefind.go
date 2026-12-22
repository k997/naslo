package migrations

// v85:重复文件查找结果台账(naslo-z5cpk,设计裁决 naslo-zplfk)。
//
// files.dupefind.scan Operation 的分组结果落这里:一次分级扫描(同尺寸
// 预聚类 → 部分哈希 → 全量 sha256)产出的每个重复组一行、组的每个成员
// 一行。两张表都是 Files 域自管的读面台账(骨架纪律:单表、不建跨表
// 外键;scan_uid 引用 operations.id,生命周期由 sweep 纪律自管):
//
// dupefind_groups —— 一个重复内容组:
//   - uid:组行身份(dpg-);scan_uid+seq 唯一占用(一扫描的组序是
//     稳定序键,分页 keyset 走它);
//   - seq:组在本扫描内的序(1 起,按 wasted_bytes 降序、digest 升序
//     确定性赋序——最有用的组在第一页);
//   - digest:组键 = 内容全量 sha256 hex(64 字符;成员绝不进组行);
//   - size/count:成员文件大小与成员数(count>1 才成组——单文件不是
//     重复);
//   - wasted_bytes = size×(count−1)(设计裁决 ④;合计在 result_json
//     与结果页头);
//   - keep_seq:保留建议成员的成员 seq(组内最旧 mtime 优先,并列取
//     (root_id,rel_path) 字典序最小)——纯展示标记,零清理语义;
//   - created_at:定宽 30 字符 jsonx UTC。
//
// dupefind_members —— 组的一个成员文件(rootId+relPath 可寻址,跨空间
// 成组是设计事实):
//   - (scan_uid, group_seq, seq) 唯一占用;seq 按成员稳定序
//     (root_id, rel_path 字典序)赋 1..n;
//   - root_id/rel_path:成员寻址(rootId 是 spc-* 空间 UID;rel_path 是
//     根内相对路径);
//   - size/mtime_ns/ino:扫描时刻观察的文件事实(keepSeq 建议的输入;
//     不承诺扫描后仍然成立——报告是扫描时刻的观察,不承诺世界冻结)。
//
// 保留期(naslo-zplfk 裁决):同 subject 新 submit 在其受理事务内清扫
// 该主体的全部旧结果 + 老龄兜底(超龄行同事务清扫);不引入后台 GC 作业。
// 清扫腿在域 dupefind_ledger.go(sweep 在 submit 事务内)。
//
// 号段:v084 已占,本票取 v085。单行事务插入(组行+成员行同事务——
// 大扫描随组完成增量落库,不留全内存组集)。
const dupefindV85 = `
CREATE TABLE dupefind_groups (
	uid TEXT PRIMARY KEY,
	scan_uid TEXT NOT NULL CHECK (scan_uid <> ''),
	seq INTEGER NOT NULL CHECK (seq > 0),
	digest TEXT NOT NULL CHECK (length(digest) = 64),
	size INTEGER NOT NULL CHECK (size >= 0),
	count INTEGER NOT NULL CHECK (count > 1),
	wasted_bytes INTEGER NOT NULL CHECK (wasted_bytes > 0),
	keep_seq INTEGER NOT NULL CHECK (keep_seq > 0),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	UNIQUE (scan_uid, seq)
);
CREATE INDEX idx_dupefind_groups_scan ON dupefind_groups (scan_uid, seq);

CREATE TABLE dupefind_members (
	scan_uid TEXT NOT NULL CHECK (scan_uid <> ''),
	group_seq INTEGER NOT NULL CHECK (group_seq > 0),
	seq INTEGER NOT NULL CHECK (seq > 0),
	root_id TEXT NOT NULL CHECK (root_id <> ''),
	rel_path TEXT NOT NULL CHECK (rel_path <> ''),
	size INTEGER NOT NULL CHECK (size >= 0),
	mtime_ns INTEGER NOT NULL DEFAULT 0,
	ino INTEGER NOT NULL CHECK (ino > 0),
	UNIQUE (scan_uid, group_seq, seq)
);
CREATE INDEX idx_dupefind_members_scan ON dupefind_members (scan_uid, group_seq, seq)`

func init() {
	register(Migration{Version: 85, SQL: dupefindV85})
}
