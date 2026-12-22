package assembly

// storage.go — 存储观察面(空间行/磁盘扫描)的域 → api 投影(naslo-qko
// 收敛,cmd/nasd(已退役,naslo-mht4)/surfaces.go 与 cmd/nasd-e2e/storage_sharing_adapters.go
// 的成片复制在此同源)。扫描协调器本身的装配(台账 + 观察者 + udev 传播
// 屏障)两侧各留组合根自建:生产腿携带 udevadm settle 屏障与白盒缝
// (cmd/nasd(已退役,naslo-mht4)/storage_scan.go 钉测),harness 腿刻意保持测试环境零 exec
// ——磁盘投影面同源,世代/观察装配是组合根事实。

import (
	"context"

	"naslo/internal/api"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// StorageSpaceSurface 实现 api.StorageSpaceSurface:空间行面直连域查询与
// ConfirmBaseline;详情的绑定腿按域 typed NOT_FOUND → Binding:nil 的诚实
// 态投影(External 空间无绑定行是事实,不是错误),其余错误上抛。drift
// 是域纯函数 SpaceDrift 的结果(§3.2 变化轴不落库)。
type StorageSpaceSurface struct {
	DB *sqlite.DB
}

func (s StorageSpaceSurface) ListSpaces(ctx context.Context) ([]api.StorageSpaceView, error) {
	rows, err := storage.ListSpaces(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	out := make([]api.StorageSpaceView, len(rows))
	for i, r := range rows {
		out[i] = projectStorageSpace(r)
	}
	return out, nil
}

func (s StorageSpaceSurface) GetSpace(ctx context.Context, uid string) (api.StorageSpaceDetailView, error) {
	sp, err := storage.GetSpace(ctx, s.DB, uid)
	if err != nil {
		return api.StorageSpaceDetailView{}, err
	}
	view := api.StorageSpaceDetailView{StorageSpaceView: projectStorageSpace(sp)}
	binding, err := storage.GetBinding(ctx, s.DB, uid)
	switch {
	case err == nil:
		view.Binding = &api.StorageSpaceBindingView{
			UID: binding.UID, SpaceUID: binding.SpaceUID, Provider: binding.Provider,
			FsUUID: binding.FsUUID, WWN: binding.WWN, Serial: binding.Serial,
			Path:      binding.Path,
			CreatedAt: jsonx.FormatTime(binding.CreatedAt),
		}
	case errs.Is(err, errs.CodeNotFound):
		// 无绑定行(External 空间的常态):诚实 null,不折叠成错误。
	default:
		return api.StorageSpaceDetailView{}, err
	}
	return view, nil
}

func (s StorageSpaceSurface) ConfirmBaseline(ctx context.Context, uid string, expectedVersion int64, actorUID string) error {
	return storage.ConfirmBaseline(ctx, s.DB, uid, expectedVersion, storage.WithBaselineAudit(actorUID))
}

// Release 停止管理(naslo-gf3e 验收 ③:ReleaseSpace 在产品内的出口):
// Managed → External(CAS)+ 绑定行删除,空间行与底层资源保留。独立的
// 解绑动词零审计发射(audit_tx.go 词汇裁决:不带擦除的停止管理不是
// storage.destroy)。
func (s StorageSpaceSurface) Release(ctx context.Context, uid string, expectedVersion int64) error {
	return storage.ReleaseSpace(ctx, s.DB, uid, expectedVersion)
}

// projectStorageSpace 是域 Space → api.StorageSpaceView 的逐字段投影
// (Drift 是域纯函数裁决,投影面零复算)。
func projectStorageSpace(r storage.Space) api.StorageSpaceView {
	return api.StorageSpaceView{
		UID: r.UID, Name: r.Name, Management: r.Management, Availability: r.Availability,
		ConfirmedRevision: r.ConfirmedRevision, ObservedRevision: r.ObservedRevision,
		EntityVersion: r.EntityVersion, Drift: storage.SpaceDrift(r),
		CreatedAt: jsonx.FormatTime(r.CreatedAt), UpdatedAt: jsonx.FormatTime(r.UpdatedAt),
	}
}

// StorageDiskSurface 实现 api.StorageDiskSurface:设备扫描协调器的消费侧
// 投影。LatestScan 是按需新鲜化腿(EnsureFresh 的域预算);该世代还没有
// 任何扫描 → (nil, nil, nil),api 面如实 scan:null(新 boot 不继承旧事
// 实)。GetDisk 在最新已结算行的判定集里按 boot 期内核身份过滤,缺席
// typed NOT_FOUND(缺席已证,无"可能还在")。
type StorageDiskSurface struct {
	Coord *storage.DeviceScanCoordinator
}

func (s StorageDiskSurface) LatestScan(ctx context.Context) (*api.StorageScanView, []api.StorageDiskView, error) {
	row, fresh, err := s.Coord.EnsureFresh(ctx)
	if err != nil || row == nil {
		return nil, nil, err
	}
	view := &api.StorageScanView{
		ScanID:      row.ScanID,
		BootID:      row.BootID,
		Coverage:    string(row.Coverage),
		Fresh:       fresh,
		StartedAt:   jsonx.FormatTime(row.StartedAt),
		CollectedAt: jsonx.FormatTime(row.CollectedAt),
		CommittedAt: jsonx.FormatTime(row.CommittedAt),
		SourceErrs:  row.SourceErrs,
	}
	disks := make([]api.StorageDiskView, 0, len(row.Judged))
	for _, j := range row.Judged {
		disks = append(disks, projectJudgedDevice(j))
	}
	return view, disks, nil
}

func (s StorageDiskSurface) GetDisk(ctx context.Context, majorMinor string) (api.StorageDiskView, error) {
	row, _, err := s.Coord.EnsureFresh(ctx)
	if err != nil {
		return api.StorageDiskView{}, err
	}
	if row != nil {
		for _, j := range row.Judged {
			if j.Device.MajorMinor == majorMinor {
				return projectJudgedDevice(j), nil
			}
		}
	}
	return api.StorageDiskView{}, errs.E(errs.CodeNotFound,
		"storage: device is absent from the latest settled scan", "majorMinor", majorMinor)
}

// projectJudgedDevice 是域 JudgedDevice → api.StorageDiskView 的逐字段投影
// (五级判定与 reason 证据按 string 透传,IOErrCount 的 nil=缺席语义原样
// 保留;model/温度/SMART 无域字段位,如实缺席——api/storage.go 文件头登记)。
func projectJudgedDevice(j storage.JudgedDevice) api.StorageDiskView {
	return api.StorageDiskView{
		MajorMinor: j.Device.MajorMinor,
		Name:       j.Device.Name,
		DeviceType: j.Device.DeviceType,
		SizeBytes:  j.Device.SizeBytes,
		ReadOnly:   j.Device.ReadOnly,
		Fstype:     j.Device.Fstype,
		UUID:       j.Device.UUID,
		Label:      j.Device.Label,
		WWN:        j.Device.WWN,
		Serial:     j.Device.Serial,
		// 设备分类呈现词、传输层证据词与共享访问事实(2026-10-21 设备
		// 分类裁决:分类与判定分开报告,分类不构成拒绝条件)。
		Transport:    j.Device.Transport,
		DeviceClass:  j.Device.DeviceClass,
		SharedAccess: j.Device.SharedAccess,
		IOErrCount:   j.Device.IOErrCount,
		Judgement:    string(j.Judgement),
		Reasons:      j.Reasons,
	}
}
