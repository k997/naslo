package migrations

// v28:provider_instances 表——Provider instance 登记(naslo-lim.1;
// architecture.md §3.2,naslo-az6 裁决 2026-10-05 落 §2/§3.2/§5.2)。
//
// §3.2:Provider instance 是后端实际配置与生命周期的管理单位,保存稳定
// NAS 实例 ID,关联该 Provider 定义的真实后端身份及创建归属;同一真实
// 实例经不同协议入口发现时复用一份登记。真实实例身份由具体 Provider
// 定义并验证连续性;端口、PID、配置文件路径、服务名字符串只用于定位,
// 不能单独证明身份;身份失效或疑似重建时暂停原授权的使用,重新确认。
//
// 列形状:
//   - id:ids.NewUID("pin-") 铸的稳定 NAS 实例 ID(4 字符前缀 + 22
//     base64 = 26);对外寻址只用它;
//   - provider:Provider 类别词(小写字母数字,'smb' 等,词汇归各
//     Provider 包自持),与后端身份合成去重键——不同 Provider 的身份
//     事实不互相认领;
//   - backend_identity:Provider 定义并验证连续性的持久后端身份指纹
//     (不透明字符串,判据归 Provider,登记面不解释);UNIQUE(provider,
//     backend_identity) 是「同一真实实例只登记一份」的机制点;
//   - creation:创建归属 NASCreated|External(§3.2:与 Managed 分开);
//   - creation_marker:NAS-created 实例的持久创建标识;External 实例
//     一律空——导入不自动写入标识或改配置(§3.2,CHECK 钉死);
//   - identity_state:Confirmed|Disputed。Disputed = 新鲜证据与登记身份
//     不符,等待显式再确认(§3.2:身份失效或疑似重建时暂停原授权的
//     使用);
//   - observed_identity / dispute_reason:争执现场——最近一次与登记身份
//     不符的观察指纹与 typed 原因(UPPER_SNAKE,§4.2 词汇纪律);
//     再确认之前登记身份永不改写(静默重绑禁止),Disputed 行必须携带
//     争执观察(CHECK 钉死);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(persistence.md §4)。
//
// 读形:登记去重点查走 UNIQUE(provider, backend_identity) 索引;
// Resolve 走主键;List 全量(实例量面小,无第二索引需求)。

const providerInstancesV28 = `CREATE TABLE provider_instances (
	id TEXT PRIMARY KEY CHECK (id GLOB 'pin-*' AND length(id) = 26),
	provider TEXT NOT NULL CHECK (length(provider) BETWEEN 1 AND 64),
	backend_identity TEXT NOT NULL CHECK (length(backend_identity) BETWEEN 1 AND 256),
	creation TEXT NOT NULL CHECK (creation IN ('NASCreated','External')),
	creation_marker TEXT NOT NULL DEFAULT '' CHECK (length(creation_marker) <= 256),
	identity_state TEXT NOT NULL CHECK (identity_state IN ('Confirmed','Disputed')),
	observed_identity TEXT NOT NULL DEFAULT '' CHECK (length(observed_identity) <= 256),
	dispute_reason TEXT NOT NULL DEFAULT '' CHECK (length(dispute_reason) <= 64),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (creation = 'NASCreated' OR creation_marker = ''),
	CHECK (identity_state = 'Confirmed' OR observed_identity <> '')
);
CREATE UNIQUE INDEX idx_provider_instances_backend_identity ON provider_instances (provider, backend_identity)`

func init() {
	register(Migration{Version: 28, SQL: providerInstancesV28})
}
