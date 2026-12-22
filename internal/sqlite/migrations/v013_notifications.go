package migrations

// v13:通知(naslo-uty.2,architecture.md §11.3)。
//
// 两段变更:
//
// 一、notifications 表——站内持久记录是事实源,Push 是尽力送达提示
// (§11.3)。一行 = 一条发给一个渠道接收方的通知投递记录:
//   - seq INTEGER PRIMARY KEY AUTOINCREMENT:到达序号,单调不复用
//     (AUTOINCREMENT 保证删除后不回烧——测试注入行的 id 与生产行共用
//     同一序列,由域层注入分配器管理);
//   - uid TEXT UNIQUE:ids.NewUID("nt-") 铸的产品标识(前缀+22 base64 字符
//     = 25,GLOB 钉死形状),对外寻址用它,seq 不外泄;
//   - idempotency_key TEXT UNIQUE:幂等键。发布方对同一事实重试时携带
//     同一键,INSERT ... ON CONFLICT DO NOTHING 把重发放成 no-op;渠道
//     端(at-least-once 消费方)用它去重:崩溃重发的同一键被识别为
//     同一逻辑通知。长度钉 1..256——键是短标识符,不是载荷;
//   - kind:ALERT(故障告警)/ RECOVERY(恢复事实)。恢复通知优先于
//     未决告警(§11.3 合并语义),kind 进 DDL 词汇 CHECK;
//   - incident_key:合并窗身份(同一故障的稳定键)。5 分钟窗口内的
//     后续 occurrence 折进同一条记录(occurrences 计数递增,不重发);
//     '' = 不参与合并。合并判定是纯函数(ShouldAlert),这里只存事实;
//   - title/body/severity/subject_ref:通知内容与对象引用(§11.3
//     "Core 保存通知内容、严重级别、对象引用、时间");severity 词汇
//     INFO/WARNING/ERROR/CRITICAL 进 CHECK,title 单行 1..200、body
//     ≤4096(长度由 Go 校验单行性,DDL 钉长度上界);
//   - recipient/channel:发送目标——由订阅规则在 fan-out 时写入。渠道
//     实现是注入的 Notifier,键为 channel 名;
//   - state:PENDING(待发送)/ SENDING(已领取,租约中)/ SENT(已发送
//     落账)/ FAILED(发送失败,退避中,到期自动回 PENDING;显式重投的
//     准入态)/ EXPIRED(终态:生命周期耗尽,或被恢复通知作废——
//     last_error 记录哪种)。状态机词汇由 CHECK 钉死;
//   - attempts:已尝试次数(领取时 CAS 递增),退避曲线
//     backoff(attempts) 的指数底数;
//   - occurrences:合并计数——本条记录吸收的告警次数(≥1);
//   - last_alert_at:最近一次 occurrence 时刻,合并窗的锚;
//   - next_attempt_at:到期时刻。PENDING 行到此刻才可领取——FAILED
//     重武装与指数退避(封顶 1h)都表达为"未来到期",领取 CAS 的
//     `state='PENDING' AND next_attempt_at<=now` 因此天然尊重退避;
//   - lease_expires_at:SENDING 租约到期时刻,过期由回收步重置回
//     PENDING(outcome unknown,同幂等键重发);'' = 无租约;
//   - read_at:站内已读时刻;'' = 未读(§11.3 已读状态是 NAS 持久状态);
//   - created_at/updated_at/last_alert_at/next_attempt_at 定宽 30 字符
//     jsonx UTC——TEXT 字典序即时间序(§4 纪律)。
//
// 索引:领取扫描 (state, next_attempt_at);incident 查询 (incident_key,
// kind, seq)。无跨表外键(骨架纪律同 v11):subject_ref/recipient 是
// 非规范引用,通知记录的生命周期归 notify 域自管。
//
// 二、audit_events 的 action CHECK 扩一个词元 'notify.requeue'。重投是
// 管理动作,验收钉死"显式重投带审计词汇 action notify.requeue"——
// DDL CHECK 是写进 audit_events 的硬前提。走 v012 注释预留的路径
// ("扩展词汇走未来 schema 重建"):建新表→拷数据→删旧→RENAME,与
// v012 对 v2 骨架的做法逐字同形,零行丢失。audit 域 Go 侧白名单
// (auditableActions)不含此词元——notify 按同事务形状直接 INSERT 共享
// 表(archtest 规则 (a) 禁止 domain 互 import),词汇一致性由 notify
// 包的 TestV014VocabularyMatchesGo 钉死;audit 的
// TestVocabularyMatchesDDL 是单向包含检查,加词元不影响其绿。表无被
// 外键引用,无需 RequiresFKOff(同 v12)。

const notificationsV14 = `CREATE TABLE notifications (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	uid TEXT NOT NULL UNIQUE CHECK (uid GLOB 'nt-*' AND length(uid) = 25),
	idempotency_key TEXT NOT NULL UNIQUE CHECK (length(idempotency_key) BETWEEN 1 AND 256),
	kind TEXT NOT NULL CHECK (kind IN ('ALERT','RECOVERY')),
	incident_key TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
	body TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 4096),
	severity TEXT NOT NULL CHECK (severity IN ('INFO','WARNING','ERROR','CRITICAL')),
	subject_ref TEXT NOT NULL DEFAULT '',
	recipient TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','SENDING','SENT','FAILED','EXPIRED')),
	attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
	occurrences INTEGER NOT NULL DEFAULT 1 CHECK (occurrences >= 1),
	last_alert_at TEXT NOT NULL CHECK (length(last_alert_at) = 30),
	next_attempt_at TEXT NOT NULL CHECK (length(next_attempt_at) = 30),
	lease_expires_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	read_at TEXT NOT NULL DEFAULT '',
	sent_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_notifications_due ON notifications (state, next_attempt_at);
CREATE INDEX idx_notifications_incident ON notifications (incident_key, kind, seq);
CREATE TABLE audit_events_v14 (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	source TEXT NOT NULL CHECK (source IN ('WEB','API','CLI','SERVICE','SYSTEM','SCHEDULER','EXTERNAL','UNKNOWN')),
	actor_id TEXT,
	action TEXT NOT NULL CHECK (action IN (
		'auth.login_failure',
		'credential.set','credential.reset','session.revoke',
		'principal.create','principal.delete','principal.disable','principal.enable',
		'role.grant','role.revoke','group.member_add','group.member_remove',
		'storage.destroy','space.destroy','snapshot.destroy','share.delete',
		'network.apply','system.power','system.update','config.restore',
		'notify.requeue',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v14 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v14 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 13, SQL: notificationsV14})
}
