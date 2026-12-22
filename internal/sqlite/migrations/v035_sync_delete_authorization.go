package migrations

// v35:sync_jobs 的镜像删除传播授权列(naslo-dpt.6,docs/architecture.md
// §8.2「单向任务区分『仅更新』与『镜像含删除』。第一次运行先预览差异,
// 含删除需要明确授权;已授权自动任务每轮仍冻结本轮范围并重验」)。
//
// 裁决一(模式词为什么不需要迁移):两个镜像模式词(MIRROR_UPDATE/
// MIRROR_MIRROR)与删除策略词 MIRROR 随 Spec 进 spec_json——它们是任务
// 规格词汇,由域内准入(mvpSpecRefusal)按模式分组合把守。v016 的
// sync_jobs.spec_json 只有 json_valid CHECK、从未 CHECK 过策略词表
// (「CHECK 只钉方向词汇本身,组合的关闭是准入逻辑,不是 schema 收窄
// ——v15 先例」),所以模式词入 spec_json 不需要 schema 扩词表;append-
// only 纪律下也不回改 v016 的文件。
//
// 裁决二(为什么授权是一列而不是 spec_json 的键):授权不是任务规格——
// 它是创建之后的显式动作(AuthorizeMirrorDeletion),事实必须单调可考
// (谁在何时授权),而 spec 是准入冻结的创建时词汇。把授权塞进 spec 等于
// 开一条「改规格」通道。列语义:
//
//   - '' = 未授权(默认;存量行零迁移即未授权,删除传播绝不执行);
//   - jsonx 定宽 UTC 时间戳(30 字符,与 created_at 同布局)= 显式授权
//     时刻。单调事实,v1 无撤销(撤销后的下一轮比较自会重新呈现差异);
//     不可解析值被域内读作未授权(fail closed:损坏的授权证据绝不是
//     授权,parseTimeOrZero)。
//
// CHECK 钉住词形('' 或 30 字符),半截/畸形授权戳进不了库——与 v016
// digest 列、v021 slot 列同一纪律:畸形证据绝不冒充事实。

const syncDeleteAuthorizationColumnV35 = `
ALTER TABLE sync_jobs ADD COLUMN delete_authorized_at TEXT NOT NULL DEFAULT ''
	CHECK (delete_authorized_at = '' OR length(delete_authorized_at) = 30)`

func init() {
	register(Migration{Version: 35, SQL: syncDeleteAuthorizationColumnV35})
}
