package contentcore

// externaldiscoverywiring.go — 外部备份发现/导入传输面的消费者侧适配器
// (naslo-qipo;internal/api/externaldiscovery.go 的
// ExternalBackupDiscoverySurface 在本组合根闭合,archtest 规则 (e):api
// 不 import 业务领域,域事实经小接口进入,投影逐字段搬运,typed 拒绝逐
// 字透传)。通道集的注入在 wiring.go 备份块(EnableExternalDiscovery 与
// EnableExternalRepos/EnableSnapshots 同款域接线纪律——必须先于
// RegisterKinds,一次注入四通道;缺席 = 不调用本接线,域面对一切动词答
// typed EXTERNAL_DISCOVERY_NOT_WIRED,不以 nil 通道集表达)。
//
// 裁决边界(dpt.9,本适配器零添加):发现行不是登记行——本面只投影域
// 扫描的纯读输出,零账本接触,发现永不混入 externalrepo 登记簿(未验
// 证的发现混进去就是伪造验证);导入经域 ImportDiscoveredBackup(现场
// 重推导 + 判定表),导入=手动任务零执行——绝不运行发现的脚本、绝不创
// 建 operation,本组合根不添加任何执行路径。

import (
	"context"
	"encoding/json"

	"naslo/internal/api"
	"naslo/internal/domain/protection"
	"naslo/internal/jsonx"
)

// 编译期钉:适配器满足发现面小接口;接口改形编译即红,不静默漂移
// (externalwiring.go 同款)。
var _ api.ExternalBackupDiscoverySurface = externalDiscoverySurface{}

// externalDiscoverySurface 实现 api.ExternalBackupDiscoverySurface:扫描
// 与导入直接投影 protection.Service 的发现动词(dpt.9 判定语义全部住在
// 域,本面零复制)。
type externalDiscoverySurface struct {
	svc *protection.Service
}

func (s externalDiscoverySurface) ScanExternalBackups(ctx context.Context) (api.ExternalDiscoveriesView, error) {
	rows, statuses, err := s.svc.ScanExternalBackups(ctx)
	if err != nil {
		return api.ExternalDiscoveriesView{}, err
	}
	return projectExternalDiscoveries(rows, statuses), nil
}

func (s externalDiscoverySurface) ImportDiscoveredBackup(ctx context.Context, uid, name string) (api.BackupTaskView, error) {
	task, err := s.svc.ImportDiscoveredBackup(ctx, uid, name)
	if err != nil {
		return api.BackupTaskView{}, err
	}
	return projectImportedBackupTask(task), nil
}

// projectExternalDiscoveries 是域发现行/通道盘点行 → api 视图的逐字段
// 搬运(wire 标签域侧已镜像;时间为 jsonx 定宽 UTC)。行内判定词与通道
// 降级词逐字保留——降级如实上屏是本票契约,零改写。
func projectExternalDiscoveries(rows []protection.ExternalBackupDiscovery, statuses []protection.DiscoveryChannelStatus) api.ExternalDiscoveriesView {
	discoveries := make([]api.ExternalBackupDiscoveryView, len(rows))
	for i, r := range rows {
		discoveries[i] = api.ExternalBackupDiscoveryView{
			UID: r.UID, Channel: r.Channel, Origin: r.Origin, Line: r.Line,
			Engine: r.Engine, SubCommand: r.SubCommand, State: r.State,
			Sources: r.Sources, Target: r.Target, ScheduleWord: r.ScheduleWord,
			Importable: r.Importable, ImportVerdict: r.ImportVerdict,
			ObservedAt: jsonx.FormatTime(r.ObservedAt),
		}
	}
	channels := make([]api.ExternalDiscoveryChannelView, len(statuses))
	for i, st := range statuses {
		channels[i] = api.ExternalDiscoveryChannelView{
			Channel: st.Channel, Available: st.Available, Reason: st.Reason,
			Detail: st.Detail, LinesSeen: st.LinesSeen, RowsEmitted: st.RowsEmitted,
			Unrecognized: st.Unrecognized,
		}
	}
	return api.ExternalDiscoveriesView{Discoveries: discoveries, Channels: channels}
}

// projectImportedBackupTask 是域 BackupTask → api.BackupTaskView 的逐字
// 段投影(surfaces.go backupSurface.ListTasks 同款搬运;Schedule/
// Retention 是任务行里存储的词汇文档逐字——导入恒为手动日程 {}+保留
// 关闭 {},判定单点在域)。
func projectImportedBackupTask(t protection.BackupTask) api.BackupTaskView {
	return api.BackupTaskView{
		UID: t.UID, Name: t.Name, Source: t.Source, Target: t.Target,
		Schedule:  json.RawMessage(t.ScheduleJSON),
		Retention: json.RawMessage(t.RetentionJSON),
		Enabled:   t.Enabled, LastScheduledSlot: t.LastScheduledSlot,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}
