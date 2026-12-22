package migrations

// v26:push_devices 表——设备通知关联登记(naslo-uty.10,architecture.md
// §11.3「移动端在已登录 NAS 登记通知关联……设备注销时撤销对应通知
// 关联」)。
//
// 为什么是 SQLite 表:§11.3 的 Push 是薄渠道,站内持久记录是事实源;
// 设备关联与订阅规则同族(04v 裁决:通知域的配置事实入 SQLite,单控制面)。
// 设备注销撤销关联 = 删行;行在 = 推送可达,行删 = 推送不可达,状态
// 由存储事实直接表达,不设第二套注册表。
//
// 列形状:
//   - id:ids.NewUID("pd-") 铸的产品标识(前缀+22 base64 = 25,与
//     nr-*/nt-* 同构);对外寻址用它;
//   - principal:关联归属的登录主体(设备属于"谁"——同一物理设备可被
//     多主体登记,token 唯一性钉死"一设备一条关联",重复登记同 token
//     是所有权转移(重装登录),Go 侧 upsert);principal 是身份引用
//     (usr-*),域层不建外键:§12 审计先例——历史/配置事实不随主体
//     删除而阻塞(设备行是"往哪推"的路由事实,delete_guard 不引用它);
//   - token:平台推送设备令牌(FCM/APNs 设备标识),不透明字符串;
//     UNIQUE 是"设备注销撤销/重复登记"的机制点;非敏感(设备标识不
//     是凭据,§11.3:渠道不持 NAS 会话)。长度上界 512(FCM token 200+,
//     APNs token 36,全 36 字节 hex 形态远小于此);
//   - label:用户可读设备名('' = 未命名,呈现层裁决);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(persistence.md §4)。
//
// 读形:按 principal 列设备(列表/推送解析)→ idx_push_devices_principal;
// token 点查走 UNIQUE 索引(重复登记 upsert 的冲突路径)。

const pushDevicesV26 = `CREATE TABLE push_devices (
	id TEXT PRIMARY KEY CHECK (id GLOB 'pd-*' AND length(id) = 25),
	principal TEXT NOT NULL CHECK (principal <> ''),
	token TEXT NOT NULL UNIQUE CHECK (length(token) BETWEEN 1 AND 512),
	label TEXT NOT NULL DEFAULT '' CHECK (length(label) <= 128),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_push_devices_principal ON push_devices (principal)`

func init() {
	register(Migration{Version: 26, SQL: pushDevicesV26})
}
