package managercore

// surfaces.go — Manager 管理面的投影适配器(naslo-cztn Phase 2;从
// cmd/nasd(已退役,naslo-mht4)/surfaces.go 的管理面部分过渡复制,改包名,裁掉内容面/协议面
// 适配器,纪律说明随码保留)。本包只组装、只翻译类型,不承载业务流程。

import (
	"context"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/audit"
	"naslo/internal/domain/certs"
	"naslo/internal/domain/logs"
	"naslo/internal/domain/system"
	"naslo/internal/jsonx"
	"naslo/internal/observe"
	"naslo/internal/sqlite"
)

// statusReader 实现 api.StatusReader(nasd surfaces.go 同形:健康缓存 +
// 磁盘观察缓存之上的三态投影;Peek 的 Known=false 是 Unknown,不是错误,
// 也绝不化妆成健康)。
type statusReader struct {
	health *observe.Cache[system.HealthSnapshot]
	disks  *observe.Cache[system.DiskSnapshot]
}

func (r statusReader) ReadStatus(_ context.Context) (api.StatusView, bool, error) {
	snap := r.health.Peek()
	if !snap.Known {
		return api.StatusView{}, false, nil
	}
	view := projectHealthSnapshot(snap.Value, snap.CollectedAt)
	if dsnap := r.disks.Peek(); dsnap.Known {
		view.Disks = projectDiskSnapshot(dsnap.Value)
	} else {
		view.Disks = []api.DiskView{}
		view.Notes = append(view.Notes,
			"disks: no disk observation is available yet (smartctl absent, or the observation has not completed)")
	}
	return view, true, nil
}

// projectDiskSnapshot 是 system.DiskSnapshot → api.DiskView 的逐字段投
// 影:两指针轴(nil)与 Detail 原样透传——读数(含 0)是读数,缺席是
// 缺席,互不化妆。
func projectDiskSnapshot(s system.DiskSnapshot) []api.DiskView {
	out := make([]api.DiskView, 0, len(s.Disks))
	for _, d := range s.Disks {
		view := api.DiskView{Device: d.Device, Detail: d.Detail}
		if d.Temperature != nil {
			v := *d.Temperature
			view.TemperatureCelsius = &v
		}
		if d.HealthPassed != nil {
			v := *d.HealthPassed
			view.HealthPassed = &v
		}
		out = append(out, view)
	}
	return out
}

// statusHistoryLimit 是 /status/history 的读视界(nasd 同值:已交付客户
// 端契约)。
const statusHistoryLimit = 240

// historyReader 实现 api.StatusHistoryReader(nasd 同形:域 ListHistory 读
// metric_samples 落库历史;空表返回空集——「还没有历史」是诚实形态)。
type historyReader struct {
	db system.ControlDB
}

func (h historyReader) ReadHistory(ctx context.Context) (api.StatusHistoryView, error) {
	samples, err := system.ListHistory(ctx, h.db, system.HistoryQuery{Limit: statusHistoryLimit})
	if err != nil {
		return api.StatusHistoryView{}, err
	}
	out := make([]api.StatusSampleView, 0, len(samples))
	for _, s := range samples {
		view := api.StatusSampleView{CollectedAt: jsonx.FormatTime(s.CollectedAt)}
		if s.CPUPercent != nil {
			v := *s.CPUPercent
			view.CPUPercent = &v
		}
		if s.Mem != nil {
			view.Mem = &api.MemView{
				TotalBytes:     s.Mem.TotalBytes,
				AvailableBytes: s.Mem.AvailableBytes,
				UsedBytes:      s.Mem.UsedBytes(),
			}
		}
		if len(s.Temps) > 0 {
			max := s.Temps[0].Celsius
			for _, t := range s.Temps[1:] {
				if t.Celsius > max {
					max = t.Celsius
				}
			}
			view.TempMax = &max
		}
		out = append(out, view)
	}
	return api.StatusHistoryView{Samples: out}, nil
}

// hostReader 实现 api.HostReader(nasd 同形:域 ObserveHostname 的两态适
// 配)。
type hostReader struct{}

func (hostReader) ReadHost(_ context.Context) (api.HostView, error) {
	name, err := system.ObserveHostname(system.HostSources{})
	if err != nil {
		return api.HostView{}, err
	}
	return api.HostView{Hostname: name}, nil
}

// projectHealthSnapshot 是 system.HealthSnapshot → api.StatusView 的逐字段
// 投影(nasd 同形:缺席词汇(nil/空集)原样保留)。
func projectHealthSnapshot(h system.HealthSnapshot, at time.Time) api.StatusView {
	view := api.StatusView{CollectedAt: jsonx.FormatTime(at), Temps: []api.TempView{}}
	if h.Sample.CPUPercent != nil {
		v := *h.Sample.CPUPercent
		view.CPUPercent = &v
	}
	if h.Sample.Mem != nil {
		view.Mem = &api.MemView{
			TotalBytes:     h.Sample.Mem.TotalBytes,
			AvailableBytes: h.Sample.Mem.AvailableBytes,
			UsedBytes:      h.Sample.Mem.UsedBytes(),
		}
	}
	for _, t := range h.Sample.Temps {
		view.Temps = append(view.Temps, api.TempView{Name: t.Name, Type: t.Type, Celsius: t.Celsius})
	}
	if h.UPS != nil {
		view.UPS = &api.UpsView{
			Condition: string(h.UPS.Condition), OnBattery: h.UPS.OnBattery,
			UpsName: h.UPS.UpsName, Reason: h.UPS.Reason,
		}
	}
	view.Notes = h.Sample.Notes
	return view
}

// logsStoreAdapter 实现 api.SystemLogsStore(nasd 同形:journal 读通道的
// 逐字透传;At 已是域的 canonical 串,不再二次格式化)。
type logsStoreAdapter struct {
	reader *logs.Reader
}

func (a logsStoreAdapter) ListSystemLogs(ctx context.Context, q api.SystemLogsQuery) (api.SystemLogPage, error) {
	page, err := a.reader.Read(ctx, logs.Query{
		Scope: q.Scope, Unit: q.Unit, Level: q.Level,
		From: q.From, Until: q.Until, Limit: q.Limit,
	})
	if err != nil {
		return api.SystemLogPage{}, err
	}
	out := api.SystemLogPage{
		Scope: page.Scope, Unit: page.Unit, HasMore: page.HasMore,
		NextUntil: page.NextUntil, Partial: page.Partial,
		Entries: make([]api.SystemLogEntry, 0, len(page.Entries)),
	}
	for _, e := range page.Entries {
		out.Entries = append(out.Entries, api.SystemLogEntry{At: e.At, Message: e.Message})
	}
	return out, nil
}

// auditStoreAdapter 实现 api.AuditStore(naslo-lbion,uty.7 的拆分回归
// 修复):manager 自持库 audit_events 的读面投影,逐字段透传,typed 拒绝
// 逐字上抛(词汇单点在 audit 域;与拆分前 cmd/nasd surfaces.go 的同名
// 适配器同形)。
type auditStoreAdapter struct {
	db *sqlite.DB
}

func (a auditStoreAdapter) ListAuditEvents(ctx context.Context, q api.AuditListQuery) ([]api.AuditEvent, bool, error) {
	recs, hasMore, err := audit.List(ctx, a.db, audit.Query{
		From: q.From, To: q.To, Action: q.Action, Source: q.Source,
		Result: q.Result, AfterAt: q.AfterAt, AfterID: q.AfterID, Limit: q.Limit,
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]api.AuditEvent, len(recs))
	for i, r := range recs {
		out[i] = api.AuditEvent{
			ID: r.ID, At: r.At, Source: r.Source, ActorID: r.ActorID,
			Action: r.Action, Target: r.Target, Result: r.Result,
			Details: r.Details, CreatedAt: r.CreatedAt,
		}
	}
	return out, hasMore, nil
}

// certStoreAdapter 实现 api.CertStore(nasd 同形:域 Store 与审计包裹
// Store 之上的投影;actor=会话主体 UID,审计行经 AuditedStore 骑真实持
// 久化边界;写后必观察——变更经 Inspect 读回,不以回执投影)。
type certStoreAdapter struct {
	store *certs.Store
	// audited 是 §12 审计发射器(naslo-i7ou.5)。与 store 必须指向同一目
	// 录的同一份域存储。
	audited *certs.AuditedStore
}

func (a certStoreAdapter) Inspect(ctx context.Context) (api.CertState, error) {
	st, err := a.store.Inspect()
	if err != nil {
		return api.CertState{}, err
	}
	return projectCertState(st, time.Now())
}

func (a certStoreAdapter) RotateSelfSigned(ctx context.Context, actor string) (api.CertState, error) {
	if a.audited != nil {
		if _, err := a.audited.RotateSelfSigned(ctx, actor); err != nil {
			return api.CertState{}, err
		}
	} else if _, err := a.store.RotateSelfSigned(); err != nil {
		return api.CertState{}, err
	}
	st, err := a.store.Inspect()
	if err != nil {
		return api.CertState{}, err
	}
	return projectCertState(st, time.Now())
}

func (a certStoreAdapter) Import(ctx context.Context, actor string, certificatePEM, privateKeyPEM []byte) (api.CertState, error) {
	if a.audited != nil {
		if _, err := a.audited.Import(ctx, actor, certificatePEM, privateKeyPEM); err != nil {
			return api.CertState{}, err
		}
	} else if _, err := a.store.Import(certificatePEM, privateKeyPEM); err != nil {
		return api.CertState{}, err
	}
	st, err := a.store.Inspect()
	if err != nil {
		return api.CertState{}, err
	}
	return projectCertState(st, time.Now())
}

func (a certStoreAdapter) Rollback(ctx context.Context, actor, target string) (api.CertState, error) {
	if a.audited != nil {
		if _, err := a.audited.Rollback(ctx, actor, target); err != nil {
			return api.CertState{}, err
		}
	} else if _, err := a.store.Rollback(target); err != nil {
		return api.CertState{}, err
	}
	st, err := a.store.Inspect()
	if err != nil {
		return api.CertState{}, err
	}
	return projectCertState(st, time.Now())
}

// projectCertState 是域 State → api.CertState 的逐字段投影(Problem 非空
// 的代际如实携带;时间 jsonx 定宽 UTC)。
func projectCertState(st certs.State, now time.Time) (api.CertState, error) {
	out := api.CertState{Present: st.Present, HasPointer: st.ViaPointer}
	if st.Active != nil {
		id, err := projectCertIdentity(*st.Active, now)
		if err != nil {
			return api.CertState{}, err
		}
		out.Active = &id
	}
	out.Retained = make([]api.CertGeneration, 0, len(st.Retained))
	for _, g := range st.Retained {
		row := api.CertGeneration{ID: g.ID, Fingerprint: g.Fingerprint, Problem: g.Problem}
		if !g.NotAfter.IsZero() {
			row.NotAfter = jsonx.FormatTime(g.NotAfter)
		}
		out.Retained = append(out.Retained, row)
	}
	return out, nil
}

// projectCertIdentity 是域 Identity → api.CertIdentity 的逐字段投影
// (私钥永不入投影——域结构本就不携带)。
func projectCertIdentity(id certs.Identity, now time.Time) (api.CertIdentity, error) {
	return api.CertIdentity{
		Fingerprint: id.Fingerprint,
		Subject:     id.Subject,
		DNSNames:    id.DNSNames,
		IPAddresses: id.IPAddresses,
		NotBefore:   jsonx.FormatTime(id.NotBefore),
		NotAfter:    jsonx.FormatTime(id.NotAfter),
		SelfSigned:  id.SelfSigned,
		Source:      string(id.Source),
		Generation:  id.Generation,
		Expired:     id.Expired(now),
	}, nil
}
