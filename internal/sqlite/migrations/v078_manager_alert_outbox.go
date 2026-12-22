package migrations

// v78: alert_outbox(naslo-m4m6 Phase 2,manager 侧告警生产者的持久待投递
// 队列)——管理面告警事实在 POST Core /api/v1/service/alerts 之前的唯一
// 落点:「先持久后投递」——事实先入本表,再经服务令牌通道投递;2xx 删行,
// 4xx 删行留痕(模式错误重试不自愈),网络/5xx 保留行待下一轮节律重投。
// 投递语义是 at-least-once 且安全重放:Core 摄入面按 eventId 幂等(重复
// 上报接回原行,不重生成),恢复事实同 incident 作废,乱序不覆盖。
//
// 表进共享迁移链(两库同链是既有裁决):manager 库是本表的唯一写者
// (alertoutbox.go);Core 库携带同构空表——与 Manager 库携带内容面空表
// (wiring.go 库契约注释)是同一已认可形态,零独立分支迁移。
//
// 词形钉死在 DDL:id 是 ao- 前缀 UID(ids.NewUID,3 字符前缀+22 随机字
// 符);event_id 是发布键(8..128,[A-Za-z0-9._:-],与 notify 域
// ValidateManagementFact 的域校验同界,持久化边界再钉一道);payload 是
// 完整事实 JSON(投递即原样回放,不重编码);created_at 定宽 30
// (jsonx.FormatTime,字典序=时间序,ListAlertOutbox 按它升序投递)。

const managerAlertOutboxV78 = `
CREATE TABLE alert_outbox (
	id TEXT PRIMARY KEY CHECK (id GLOB 'ao-*' AND length(id) = 25),
	event_id TEXT NOT NULL UNIQUE CHECK (length(event_id) >= 8 AND length(event_id) <= 128),
	payload TEXT NOT NULL CHECK (length(payload) > 0 AND json_valid(payload)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE INDEX idx_alert_outbox_created ON alert_outbox (created_at)`

func init() {
	register(Migration{Version: 78, SQL: managerAlertOutboxV78,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'alert_outbox'
	AND sql LIKE '%event_id%' AND sql LIKE '%json_valid%')
AND EXISTS(SELECT 1 FROM pragma_index_list('alert_outbox') WHERE "unique" = 1 AND origin = 'u')`})
}
