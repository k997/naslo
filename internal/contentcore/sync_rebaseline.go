package contentcore

// sync_rebaseline.go — sync Rebaseline 的生产装配(naslo-jbx 项13)。
// 域动词已存在(domainsync.Engine.Rebaseline,§8.2 的显式基线重新确认
// ——HISTORY_UNKNOWN 之后唯一回路),本文件只是它的消费者侧投影:
// api.SyncRebaselineSurface 的实现,逐字段搬运,typed 拒绝逐字透传
// (端点失联 SOURCE_UNSTABLE/DESTINATION_CHANGED 族、部分扫描、未知
// 任务全部 fail closed 在域,本面零复制)。
//
// 装配形状(naslo-jbx 项13 裁决;naslo-zyi 完成接线):wiring.go 的既有
// NewSyncService 调用里 SyncDeps 携带一行 Rebaseline 字段即挂载(此前
// 缺席=重接纳路由 404 的诚实语义,接线后路由生效):
//
//	Rebaseline: syncRebaselineSurface{engine: syncEngine},
//
// 其余零改动。principal 是会话门词汇,域命令是部署级事实,不进入域词汇
// (api/sync_rebaseline.go 同裁)。

import (
	"context"

	"naslo/internal/api"
	domainsync "naslo/internal/domain/sync"
)

// syncRebaselineSurface 把重接纳动词投影到域引擎。
type syncRebaselineSurface struct {
	engine *domainsync.Engine
}

// 编译期钉:端口由生产类型结构性满足(api.SyncRebaselineSurface 改形时
// 编译即红,而不是装配静默漂移)。
var _ api.SyncRebaselineSurface = syncRebaselineSurface{}

// Rebaseline 执行显式重接纳并投影报告。引擎经全局 worker slot 与
// run/resolve 串行(域内约束),装配面无第二把锁。
func (s syncRebaselineSurface) Rebaseline(ctx context.Context, principal string, jobUID string) (api.SyncRebaselineResult, error) {
	out, err := s.engine.Rebaseline(ctx, jobUID,
		domainsync.AuditContext{Source: domainsync.AuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.SyncRebaselineResult{}, err
	}
	return api.SyncRebaselineResult{
		JobUID:         out.JobUID,
		Head:           out.Head,
		SupersededHead: out.SupersededHead,
		Accepted:       out.Accepted,
		Coverage: api.SyncRebaselineCoverage{
			ScanIDs:     out.Coverage.ScanIDs,
			Complete:    out.Coverage.Complete,
			SourceItems: out.Coverage.SourceItems,
			DestItems:   out.Coverage.DestItems,
		},
	}, nil
}
