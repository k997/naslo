package migrations

// v22:notify_rules 表——通知订阅规则的持久面(naslo-04v,architecture.md
// §11.3「Core 保存通知内容……」+ §1「SQLite 是唯一控制面数据库」)。
//
// 持久化裁决(票面问「sqlite 新表还是文件 store?」):SQLite 新表。规则
// 是产品配置事实(与 principals 同族):channel 绑定与过滤条件必须跨重启
// 存活,否则重启后 Enqueue 全部 typed NOT_FOUND(没人监听)——发布链静默
// 断裂;而文件 store 会造出第二个控制面存储,直接违反 §1。v013 已把通知
// 记录落 SQLite,规则的归宿与它的投递产物同库。
//
// 列形状:
//   - seq INTEGER PRIMARY KEY AUTOINCREMENT:注册顺序号,单调不复用;
//     ListRules 的 ORDER BY seq 走 rowid,零排序成本(无需二级索引——
//     uid 已 UNIQUE,列表只按 seq);
//   - uid TEXT NOT NULL UNIQUE:ids.NewUID("nr-") 铸的产品标识(前缀+
//     22 base64 字符 = 25,GLOB 钉死形状,与 notifications 的 nt-* 同
//     构);对外寻址用它,seq 不外泄;
//   - name/recipient:1..128(与 ValidateRule 的 Go 侧上界一致,DDL 钉
//     长度做兜底——v013 title 的同款分工:DDL 钉形状,Go 钉语义);
//   - channel:1..256 的本地连接引用(词汇 [A-Za-z0-9._:/-]、无 scheme、
//     无 "//" 权威形式——语义校验单点在 Go ValidateRule,DDL 只钉长度
//     上界;GLOB 表达不了「无 //」,不复制半套语义进 DDL);
//   - severities/kinds:选择器的词汇轴,CSV 存储(",")——词元来自固定
//     词汇表(INFO/WARNING/ERROR/CRITICAL;ALERT/RECOVERY),单行大写、
//     不含逗号,CSV 可逆且可 diff;词汇白名单/去重在 Go 侧 AddRule 把
//     关(校验单点),DDL 钉长度上界兜底(全词汇 CSV 27/14 字符,预算
//     64/32 足够);
//   - subject_prefix:对象引用前缀,≤128('' = 不启用该轴);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(§4 时间纪律)。
//
// 无 DELETE 之外的写路径:规则不是账本,RemoveRule 是产品配置的撤销,
// 不留 tombstone——已投递记录是事实(notifications 表),不随规则删除
// 回滚(v013 注释:记录生命周期归 notify 域自管,规则只管此后的事实
// 分发)。表无被外键引用,无 RequiresFKOff(同 v13)。

const notifyRulesV22 = `CREATE TABLE notify_rules (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	uid TEXT NOT NULL UNIQUE CHECK (uid GLOB 'nr-*' AND length(uid) = 25),
	name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
	recipient TEXT NOT NULL CHECK (length(recipient) BETWEEN 1 AND 128),
	channel TEXT NOT NULL CHECK (length(channel) BETWEEN 1 AND 256),
	severities TEXT NOT NULL DEFAULT '' CHECK (length(severities) <= 64),
	kinds TEXT NOT NULL DEFAULT '' CHECK (length(kinds) <= 32),
	subject_prefix TEXT NOT NULL DEFAULT '' CHECK (length(subject_prefix) <= 128),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 22, SQL: notifyRulesV22})
}
