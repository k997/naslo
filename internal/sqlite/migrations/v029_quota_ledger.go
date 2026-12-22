package migrations

// v29:quota_limits / quota_usage——三层配额台账(naslo-d3z.5;
// architecture.md §5.1「Space、Shared Folder、User 配额分别按后端语义
// 处理,不增加统一 Quota 对象」,问答 02 B9 用户裁决「分别存在,按底层
// 真实语义,不强行统一」)。
//
// 两表分开,不建统一 Quota 对象:
//
// quota_limits——限额登记行(产品配置面):
//   - id:ids.NewUID("qta-") 铸的稳定 NAS 限额 ID(4 字符前缀 + 22
//     base64 = 26);对外寻址与审计引用用它;
//   - layer:三层词表 SPACE|SHARED_FOLDER|USER(冻结 CHECK)。层决定
//     执行语义:SPACE 层只有后端原生强制一种真实语义(ZFS 数据集配额,
//     naslo-0t4.3 面),SHARED_FOLDER/USER 层由 NAS 写面入口执行
//     (architecture.md §5.1 naslo-d3z.5 裁决);
//   - subject_uid:限额主体(spc-/shf-/usr-,按层 CHECK 钉死前缀);
//   - scope_uid:限额作用域空间。SPACE 层 scope=subject 自身(CHECK);
//     SHARED_FOLDER 层从目录行 space_id 派生(消除两处真相);USER 层
//     由调用方显式给出(用量归因物理上按文件系统,跨空间不聚合——
//     无已确认需求,不引入跨文件系统聚合抽象);
//   - limit_bytes:限额上界(含值),>0;
//   - entity_version/created_at/updated_at:同 storage 域行风格
//     (CAS 乐观并发、定宽 30 字符 jsonx UTC)。
//
// quota_usage——用量观察行(观察面,最新获胜):
//   - PRIMARY KEY (layer, subject_uid, scope_uid) 与限额行同键;用量
//     跟着限额走:登记不存在不收观察,限额删除时观察同事务移除——
//     本台账只服务配额闸,不服务通用审计;
//   - usage_bytes:最近一次文件系统观察的用量(du 语义;观察源=文件
//     系统本身,本机 ext4/XFS 无原生用户/目录配额,不发明内核依赖;
//     无单调钳制——删除缩量是真实事实);
//   - observed_at:观察时刻,定宽 30 字符。用量数字无实时性承诺:
//     新鲜度由消费方(写面闸)按预算裁决,证据缺席/过期按观察失效
//     拒绝(fail-closed),不按"未超限"放行。
//
// 两表不建跨表外键(骨架 v2 纪律:单表、生命周期由领域自管);唯一键
// UNIQUE(layer, subject_uid, scope_uid) 是「一层一主体一空间至多一条
// 限额」的机制点。

const quotaLedgerV29 = `CREATE TABLE quota_limits (
	id TEXT PRIMARY KEY CHECK (id GLOB 'qta-*' AND length(id) = 26),
	layer TEXT NOT NULL CHECK (layer IN ('SPACE','SHARED_FOLDER','USER')),
	subject_uid TEXT NOT NULL CHECK (length(subject_uid) = 26),
	scope_uid TEXT NOT NULL CHECK (length(scope_uid) = 26 AND scope_uid GLOB 'spc-*'),
	limit_bytes INTEGER NOT NULL CHECK (limit_bytes > 0),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (layer <> 'SPACE' OR subject_uid GLOB 'spc-*'),
	CHECK (layer <> 'SHARED_FOLDER' OR subject_uid GLOB 'shf-*'),
	CHECK (layer <> 'USER' OR subject_uid GLOB 'usr-*'),
	CHECK (layer <> 'SPACE' OR scope_uid = subject_uid)
);
CREATE UNIQUE INDEX idx_quota_limits_subject
	ON quota_limits (layer, subject_uid, scope_uid);
CREATE TABLE quota_usage (
	layer TEXT NOT NULL CHECK (layer IN ('SPACE','SHARED_FOLDER','USER')),
	subject_uid TEXT NOT NULL CHECK (length(subject_uid) = 26),
	scope_uid TEXT NOT NULL CHECK (length(scope_uid) = 26 AND scope_uid GLOB 'spc-*'),
	usage_bytes INTEGER NOT NULL CHECK (usage_bytes >= 0),
	observed_at TEXT NOT NULL CHECK (length(observed_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (layer <> 'SPACE' OR subject_uid GLOB 'spc-*'),
	CHECK (layer <> 'SHARED_FOLDER' OR subject_uid GLOB 'shf-*'),
	CHECK (layer <> 'USER' OR subject_uid GLOB 'usr-*'),
	PRIMARY KEY (layer, subject_uid, scope_uid)
)`

func init() {
	register(Migration{Version: 29, SQL: quotaLedgerV29})
}
