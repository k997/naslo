package migrations

// v27:maintenance_tasks 表——维护/自检/升级日程宿主(naslo-uty.9,
// architecture.md §10「内部日程用于备份、同步、维护、自检和更新,只触发
// 明确领域任务;到期判断与去重遵循同一规则,执行、观察和恢复继续归各
// 领域」)。
//
// 为什么是这张表:backup(lrj.2,v015)/sync(beq,v016+v021)的日程宿主已
// 各自落在自己的任务表 + last_scheduled_slot 消费列上;§10 点名维护、
// 自检、更新三类任务缺宿主(只有展示面,无登记处)。本表是那三类任务
// 的登记处,列形状逐条对应 v015 先例:
//   - id:ids.NewUID("mt-") 铸的产品标识(前缀+22 base64 = 25),对外
//     寻址用它;
//   - kind:三类任务的封闭词汇,DDL 与 Go 双侧钉死(S2 教训:词汇的存储
//     形状第一道界);
//   - name:人类可读任务名(≤128;非唯一——注册表允许同族多任务);
//   - schedule_json:可执行日程词汇({} 或 {"dailyAtUtc":"HH:MM"}),
//     词汇解析与执行在域内(schedule.go),DDL 只钉 JSON 形状与预算;
//   - resource_key:资源错峰分组键('' = 不参与错峰)。同一资源上的任务
//     每轮至多派发一个,互不并发(v1 只登记,消费方是 uty.8 自检与
//     后续维护任务);
//   - last_scheduled_slot:调度窗口消费事实,单调 CAS 落点,与
//     backup_tasks/sync_jobs.last_scheduled_slot 同族(v015/v021 CHECK
//     逐字):'' = 从未消费;8 位 UTC 日期,字典序即时间序;错过最多补
//     1 次,不回放积压。
//
// 执行事实不进本表:§10「执行、观察和恢复继续归各领域」——宿主只记
// 「这个窗口消费了吗」,运行历史归各任务领域(与 sync 的 run 表分家
// 同裁决;v1 无运行历史表,有真实消费需求再立)。
//
// 读形:全量装载后域内过滤(任务量面小,v015 EnabledTasks 同形);
// 无索引需求。

const maintenanceTasksV27 = `CREATE TABLE maintenance_tasks (
	id TEXT PRIMARY KEY CHECK (id GLOB 'mt-*' AND length(id) = 25),
	kind TEXT NOT NULL CHECK (kind IN ('MAINTENANCE','SELFTEST','UPDATE')),
	name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
	schedule_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(schedule_json) AND length(schedule_json) BETWEEN 2 AND 256),
	resource_key TEXT NOT NULL DEFAULT '' CHECK (length(resource_key) <= 128),
	last_scheduled_slot TEXT NOT NULL DEFAULT ''
		CHECK (last_scheduled_slot = ''
			OR (length(last_scheduled_slot) = 8
				AND last_scheduled_slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 27, SQL: maintenanceTasksV27})
}
