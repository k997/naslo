package migrations

// v14:可恢复传输会话(naslo-d9x.4,docs/architecture.md §6.2)。
//
// 为什么是 v014 新表:§6.2 把"上传使用可恢复传输会话,客户端按服务端已
// 确认进度继续;写入临时文件、校验后发布"钉成传输域自己的恢复证据链。
// 传输会话不是批操作(operations/file_op_items 是批语义:一个动作一组
// item),而是一条按字节推进的持久进度线:frontier(已 fsync+ACK 的连续
// 前缀 offset)必须逐 chunk CAS 单调推进,发布效果(COMMITTED /
// COMMIT_UNCERTAIN)必须可按会话逐行裁决——它逐行 CAS 的形状与
// file_op_items 同族,寄居批台账会破坏两者的 CAS 纪律
// (docs/lessons/persistence.md §3)。
//
// 三张表,全部单表无外键(骨架纪律,同 v4/v10/v11):
//   - upload_sessions:一行一个传输会话。
//     uid 主键(ids.NewUID("upl-") = "upl-"+22 base64 = 26);
//     principal:会话属主,续传/发布/裁决全程核对归属;
//     dest_rel:view-root 相对目标路径(NormalizeRelPath 词汇,拒绝
//       绝对/越 root/staging 命名空间);
//     total_size:声明总长;分块只允许落在 [0,total_size),CHECK
//       next_offset <= total_size 把"不虚报进度"钉进 schema;
//     declared_digest:全文 sha256 hex(64),发布前校验与裁决重推导的
//       内容判据(CHECK 钉死长度,禁止半截摘要冒充证据,同 v11);
//     state:PENDING(已建会话未收字节)|ACTIVE(分块接收中)|COMMITTED
//       (发布 durable,终)|COMMIT_UNCERTAIN(发布窗口崩溃:效果可见而
//       ack 丢失,一等呈现态,待裁决,非 bug 态)|ABORTED(终,预留已
//       释放)。CHECK 钉死词汇;终态行由服务层 CAS(UPDATE ... WHERE
//       state IN (...))保持不可变;
//     next_offset:服务端 frontier——已 fsync+ACK 的连续前缀 offset,
//       续传唯一权威(客户端自报只作对照,不作依据);
//     staging_rel:staging 目录相对名(= uid;'' = 尚未开 staging)。恢复
//       按行定位半成品,绝不重新推导布局(d9x.5 教训:空位置解析到根目录);
//     reserved_bytes:字节配额预留量。创建与预留同事务;COMMITTED 转
//       消耗(used)、ABORTED/ABANDONED 释放;终态必为 0(CHECK);
//     publish_intent:发布意图回执。commit 在 rename 前 CAS 置 1——
//       重启清点按它识别发布窗口(高风险回执先持久化再执行);
//     target_dev/target_ino:发布后目的端身份回执(补记/裁决的归属判据:
//       目标名下的对象必须与回执同 inode);
//     last_code/last_reason:最近一次 typed 判定记录(COMMIT_UNCERTAIN /
//       TARGET_OCCUPIED / VERIFY_FAILED ...),'' = 无。证据列 append-only:
//       迁移不擦除已证事实;
//     revision:乐观并发计数,单调 +1;commit 的 If-Match 绑它;
//     created_at/updated_at:定宽 30 字符 jsonx UTC(persistence.md §4)。
//   - upload_chunks:一行一个已确认 chunk (session_uid, offset) 主键;
//     length>0、digest sha256 hex(64)。同一 offset 重复提交:同 digest
//     幂等重放,异 digest 冲突(内容被"确认"以行存在为凭——写成功未
//     ACK 的字节没有行,重试重写合法);
//   - upload_quota_accounts:字节配额账。capacity_bytes=0 表示不设限
//       (容量是装配注入的产品参数,迁移不虚构默认);used+reserved
//       与预留/消耗/释放在同一 Mutate 内 CAS(容量检查写进 UPDATE 的
//       WHERE,单写连接上原子)。
//
// 索引:启动清点 (state, publish_intent);属主列表 (principal, state)。

const uploadsV14 = `CREATE TABLE upload_sessions (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'upl-*' AND length(uid) = 26),
	principal TEXT NOT NULL CHECK (principal <> ''),
	dest_rel TEXT NOT NULL CHECK (dest_rel <> ''),
	total_size INTEGER NOT NULL CHECK (total_size >= 0),
	declared_digest TEXT NOT NULL CHECK (length(declared_digest) = 64),
	state TEXT NOT NULL CHECK (state IN ('PENDING','ACTIVE','COMMITTED','COMMIT_UNCERTAIN','ABORTED')),
	next_offset INTEGER NOT NULL DEFAULT 0 CHECK (next_offset >= 0 AND next_offset <= total_size),
	staging_rel TEXT NOT NULL DEFAULT '',
	staging_dev INTEGER NOT NULL DEFAULT 0,
	staging_ino INTEGER NOT NULL DEFAULT 0,
	reserved_bytes INTEGER NOT NULL DEFAULT 0 CHECK (reserved_bytes >= 0),
	publish_intent INTEGER NOT NULL DEFAULT 0 CHECK (publish_intent IN (0,1)),
	target_dev INTEGER NOT NULL DEFAULT 0,
	target_ino INTEGER NOT NULL DEFAULT 0,
	last_code TEXT NOT NULL DEFAULT '',
	last_reason TEXT NOT NULL DEFAULT '',
	revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (state IN ('PENDING','ACTIVE','COMMIT_UNCERTAIN') OR reserved_bytes = 0)
);
CREATE INDEX idx_upload_sessions_state ON upload_sessions (state, publish_intent);
CREATE INDEX idx_upload_sessions_principal ON upload_sessions (principal, state);
CREATE TABLE upload_chunks (
	session_uid TEXT NOT NULL,
	offset INTEGER NOT NULL CHECK (offset >= 0),
	length INTEGER NOT NULL CHECK (length > 0),
	digest TEXT NOT NULL CHECK (length(digest) = 64),
	recorded_at TEXT NOT NULL CHECK (length(recorded_at) = 30),
	PRIMARY KEY (session_uid, offset)
);
CREATE TABLE upload_quota_accounts (
	principal TEXT PRIMARY KEY,
	capacity_bytes INTEGER NOT NULL DEFAULT 0 CHECK (capacity_bytes >= 0),
	used_bytes INTEGER NOT NULL DEFAULT 0 CHECK (used_bytes >= 0),
	reserved_bytes INTEGER NOT NULL DEFAULT 0 CHECK (reserved_bytes >= 0),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 14, SQL: uploadsV14})
}
