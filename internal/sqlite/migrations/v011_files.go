package migrations

// v11:Files 批操作逐 item 证据列(naslo-d9x.5,docs/architecture.md §9)。
//
// 为什么是 v011 新表:§9 把逐 item 证据钉在"必要恢复证据"上,而
// operations 表(v4)是框架自身的台账——params/result 是 handler 搬运的
// 不透明 JSON,框架不解释(§9:每类任务的执行及证据留在自己的领域)。
// 逐 item 状态是 Files 域自己的恢复证据:恢复时"补记已证事实、只认已证
// 部分、可证未执行才续做、不可判保持未决"(docs/lessons/operations.md §4),
// 它必须可按 (batch_uid, seq) 逐行 CAS 迁移,绝不能寄生在 operations 的
// JSON 列里(lessons §4:进度凭据不要寄生在审计表——无索引 JSON 反查 +
// 生命周期耦合)。
//
// file_op_items 是逐 item 证据台账(写方只有 Files 执行器与恢复判定,
// 写事务只含 SQL,persistence.md §2):
//   - batch_uid + seq:一个批操作一行一 item,seq 为冻结执行顺序(提交时
//     落定,恢复不得重排——"重计划不扩大范围"的Files 落法);PK 即唯一
//     证据行,(batch_uid,seq) 也是逐 item CAS 的寻址键;
//   - op_kind:files.copy|files.move|files.delete(CHECK 钉死词汇,与
//     operation kind 字符串一致);单批同 kind(域层校验,DDL 逐行钉词汇);
//   - src_rel / dst_rel:view-root 相对路径(纯数据,解析由 Files 域执行;
//     delete 无 dest,非 delete 必有 dest,两向 CHECK 钉死——D-13 的 schema
//     侧呼应:每条被接纳的证据行必须真实命名它执行的动作);
//   - state:逐 item 证据状态机 PENDING(已接纳未开始)|STAGED(临时副本
//     落定+digest 收据)|DEST_DURABLE(目的端可见+durable+身份回执)|
//     DELETE_PENDING(跨 FS 删源窗口已开,删前重证进行中)|DONE|FAILED|
//     UNRESOLVED(§9 恢复表第四行:结果不明,永不自动猜)。CHECK 钉死
//     词汇;终态行由执行器的 CAS(UPDATE ... WHERE state=from)保持不可变;
//   - src_dev/src_ino/src_mtime_ns/src_size:源对象身份锚(inode anchor)。
//     dev+ino 是对象同一性,dev+ino+mtime+size 是"内容自接纳以来未变"的
//     可证依据——跨 FS move 删源前的写前重证比的就是这四个数;0 表示
//     未记录(PENDING 之外必须有锚,由执行器纪律保证,DDL 不虚构默认);
//   - digest:staged 内容的 sha256 hex(64 字符;'' = 尚未 staged)。补记
//     分支"目标存在且 digest 匹配→只记证据"的内容判据;CHECK 钉死长度
//     0|64,禁止半截摘要冒充证据;
//   - staging_dir/staging_file:staged 证据的位置(相对 staging 根;
//     '' = 无),恢复按行定位半成品;
//   - dest_dev/dest_ino:发布后的目的端身份回执(补记归属判据:目标名字
//     下的对象必须与回执同 inode 才谈得上"本次操作的效果");
//   - error_code/error_reason:FAILED 的失败码与 UNRESOLVED 的未决判定
//     记录(如 COMMIT_UNCERTAIN/SOURCE_CHANGED),'' = 无;
//   - principal:提交批次的产品主体,恢复续做按当前授权重验(OP-015 的
//     naslo 落法:授权判定在域,经注入的 Authorizer);
//   - updated_at:定宽 30 字符 jsonx UTC(persistence.md §4)。
//
// 单表、不建跨表外键(骨架纪律,同 v4/v10):batch_uid 引用 operation 的
// params_json.batchUid,生命周期由 Files 域自管;孤儿行(证据先于 operation
// 落库后进程死亡)由 Files 启动清点删除——证据不绑身份即垃圾。

const fileOpItemsV11 = `CREATE TABLE file_op_items (
	batch_uid TEXT NOT NULL,
	seq INTEGER NOT NULL CHECK (seq >= 0),
	op_kind TEXT NOT NULL CHECK (op_kind IN ('files.copy','files.move','files.delete')),
	principal TEXT NOT NULL DEFAULT '',
	src_rel TEXT NOT NULL CHECK (src_rel <> ''),
	dst_rel TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL CHECK (state IN ('PENDING','STAGED','DEST_DURABLE','DELETE_PENDING','DONE','FAILED','UNRESOLVED')),
	src_dev INTEGER NOT NULL DEFAULT 0,
	src_ino INTEGER NOT NULL DEFAULT 0,
	src_mtime_ns INTEGER NOT NULL DEFAULT 0,
	src_size INTEGER NOT NULL DEFAULT 0,
	digest TEXT NOT NULL DEFAULT '' CHECK (length(digest) IN (0, 64)),
	staging_dir TEXT NOT NULL DEFAULT '',
	staging_file TEXT NOT NULL DEFAULT '',
	dest_dev INTEGER NOT NULL DEFAULT 0,
	dest_ino INTEGER NOT NULL DEFAULT 0,
	error_code TEXT NOT NULL DEFAULT '',
	error_reason TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (batch_uid, seq),
	CHECK ((op_kind = 'files.delete' AND dst_rel = '') OR (op_kind <> 'files.delete' AND dst_rel <> ''))
);
CREATE INDEX idx_file_op_items_state ON file_op_items (state, updated_at)`

func init() {
	register(Migration{Version: 11, SQL: fileOpItemsV11})
}
