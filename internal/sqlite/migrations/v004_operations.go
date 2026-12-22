package migrations

// v4:Operation 长任务单表(naslo-d9x.1)+ 密封 secrets 表(naslo-ak4)。
// framework 词汇见
// docs/architecture.md §9:六态 queued|running|succeeded|failed|cancelled|
// interrupted 是方案表达,不是通用状态机平台——业务执行与证据留在各领域。
//
// secret_blobs 落同一版本是 ak4 的显式交接契约(secret_store.go 文件头):
// 测试曾以同形替身 DDL 顶位,本表落地后消费方直接走迁移链。
//
// 列集(任务书钉死的最小充分集):
//   - kind/target/conflict_domains_json:类型、目标、冲突域(分层祖先
//     匹配由 internal/operation 的纯函数判定,DDL 只存 JSON 数组);
//   - params_json:handler 参数(框架不知道具体任务,只搬运不解释);
//   - progress_done/progress_total/result_json/error_message:进度、结果
//     与终态注记。result_json 是 handler/结算写入的业务事实,取消与中断
//     永不清零(§9:已发生的部分不清零);error_message 承载 failed 原因、
//     cancelled 理由与 interrupted 注记;
//   - idempotency_key/request_hash:持久幂等(同键重试接回原任务/结果,
//     重放先于占用检查;结果未知不释放记录——行永不删除,键绑定随行)。
//     UNIQUE 部分索引钉住"一键一行";CHECK 拒绝空字符串键——无键必须
//     存 NULL,"没填"与"填了空"不得共用一个键位;
//   - danger/confirm_state:危险分级与确认状态。CHECK 钉死一致性:
//     NORMAL 必 NOT_REQUIRED,DANGEROUS 必 PENDING/CONFIRMED——确认状态
//     不可能悬空;
//   - revision:每任务 CAS 计数器(每次可观察变更 +1,取消/结算的
//     compare-and-set 以它为闸,行被并发移动时输家零行退出);
//   - 时间戳定宽 30 字符(jsonx.TimeLayout),TEXT 字典序即时间序。
//
// interrupted 是非终态:保留占用(同目标围栏与冲突域都把它算作持有者),
// 提供重新观察/人工结算入口,直到 Settle/cancel 才离开——这是 §9 四行表
// 的第四行,不是第六个终态词。
//
// 单表、不建跨表外键(骨架纪律):operations 是框架自身的台账,目标行
// 属于各领域,以裸 target 字符串引用,生命周期由领域自管。

const operationsV4 = `CREATE TABLE operations (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	target TEXT NOT NULL,
	conflict_domains_json TEXT NOT NULL CHECK (json_valid(conflict_domains_json) AND json_type(conflict_domains_json) = 'array'),
	params_json TEXT NOT NULL CHECK (json_valid(params_json)),
	state TEXT NOT NULL CHECK (state IN ('queued','running','succeeded','failed','cancelled','interrupted')),
	danger TEXT NOT NULL CHECK (danger IN ('NORMAL','DANGEROUS')),
	confirm_state TEXT NOT NULL CHECK (confirm_state IN ('NOT_REQUIRED','PENDING','CONFIRMED')),
	progress_done INTEGER NOT NULL CHECK (progress_done >= 0),
	progress_total INTEGER NOT NULL CHECK (progress_total >= 0),
	result_json TEXT NOT NULL CHECK (json_valid(result_json)),
	error_message TEXT,
	idempotency_key TEXT CHECK (idempotency_key IS NULL OR idempotency_key <> ''),
	request_hash TEXT NOT NULL,
	revision INTEGER NOT NULL CHECK (revision > 0),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	started_at TEXT CHECK (started_at IS NULL OR length(started_at) = 30),
	finished_at TEXT CHECK (finished_at IS NULL OR length(finished_at) = 30),
	CHECK ((danger = 'NORMAL' AND confirm_state = 'NOT_REQUIRED')
	    OR (danger = 'DANGEROUS' AND confirm_state IN ('PENDING','CONFIRMED')))
);
CREATE UNIQUE INDEX operations_idempotency_key ON operations (idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX operations_state_created ON operations (state, created_at, id);
CREATE INDEX operations_target_state ON operations (target, state)`

// secret_blobs 是 ak4 密封信封的持久面(secret_store.go 文件头契约的逐字
// 兑现)。列注释同步自契约:secret_uid 密封 ref;purpose 用途且绑进信封 AD
// (不可变);version 每次重封 +1(绑进 AD 防跨版重放);key_generation 是
// 包装密文的 master key 轮换代次(不匹配即 fail-closed 拒绝);envelope 是
// 唯一携带材料字节的列——其余全是元数据,元数据投影永不泄明文;updated_at
// 定宽 jsonx UTC。单表、不建跨表外键(骨架纪律)。
const secretBlobsV4 = `CREATE TABLE secret_blobs (
  secret_uid     TEXT PRIMARY KEY,
  purpose        TEXT NOT NULL,
  version        INTEGER NOT NULL,
  key_generation INTEGER NOT NULL,
  envelope       BLOB NOT NULL,
  updated_at     TEXT NOT NULL
)`

func init() {
	register(Migration{Version: 4, SQL: operationsV4 + ";\n" + secretBlobsV4})
}
