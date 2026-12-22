package managercore

// face_storage.go — Manager storage 管理面的装配(naslo-8rsl 观察面/台账
// 面,naslo-ca0d 编排缝挂载):设备扫描腿(storagescan.go,Manager 本机观
// 察)+ 磁盘读面(共享投影适配 assembly.StorageDiskSurface,零复制)+
// space 台账面(coreLedgerSpaces,台账事实经 Core 协调通道读写——§1.1:
// storage_spaces/space_bindings/storage_grants 归 Core 库,Manager 在自己
// 的库不写这些行,验收钉测在 face_storage_test.go 延续 wiring_test.go 的
// 无双写模式)。
//
// 本竖切挂载的动词(api.StorageService 的既有路由,零改写):
//   GET  /api/v1/storage/spaces         台账读(Core 协调)
//   GET  /api/v1/storage/spaces/{uid}   台账详情读(Core 协调)
//   POST /api/v1/storage/spaces/{uid}/baseline  基线确认(Core CAS)
//   POST /api/v1/storage/spaces/{uid}/release   停止管理(Core CAS)
//   GET  /api/v1/storage/disks          本机设备观察(扫描台账)
//   GET  /api/v1/storage/disks/{device} 单盘观察(扫描台账)
//
// naslo-ca0d 编排缝挂载(api.StorageSpacesService,storageforward.go):
//   POST /api/v1/storage/spaces/plan        方案展示(本机纯呈现)
//   POST /api/v1/storage/spaces/create-disk 单盘创建(Core 链动词)
//   POST /api/v1/storage/disks/init         磁盘初始化(Core 链动词)
//   POST /api/v1/storage/spaces/create-redundant 冗余/聚合创建(Core 链动
//     词,naslo-0o2m 摘 501 缺席改转发;聚合效应经 agg 腿封闭类白名单)
//   POST /api/v1/storage/spaces/{uid}/destroy-precheck|destroy-plan|destroy
//     销毁族(Core 链动词,naslo-zq3u 摘 501 缺席改转发;擦除经 effects/
//     wipe 腿,zfs 池动词经 agg 腿销毁两类)
//
//   域链(SingleDiskCreator/DiskInitializer/RedundantSpaceCreator/
//   DestroyPrechecker/SpaceDestroyer/ZFSSpaceDestroyer)整体在
//   Core:串行闸、四拒腿闸、引用装载、登记台账事务与结算 CAS 单点在 Core
//   进程(真实事务);宿主观察与 helper 特权效应经 /api/v1/service/
//   storage-host/* 腿回取(storagehost.go——Core 是编排者、Manager 是宿主
//   事实与效应的携带者,方向与 8rsl 的台账协调相反、门同族)。管理授权
//   (admin 门)在 Manager 逐请求核验后才转发,授权裁决权不因编排外移。
//
// 拓扑投影(读族收口):GET /api/v1/storage/topology 经协调读转发(Core
// 行直读 + 宿主腿扫描 + 域纯函数在 Core 闭合)——读族(spaces/disks/
// topology)随本竖切齐。
//
// 诚实缺席(配额/授权行/迁移 + zfs export-import 族):配额与授权行的台账
// 归属及执行面归属(§5.1/§6.1 三层语义)是独立的跨库裁决;迁移与 zfs
// export-import 族在编排缝下的链动词归属是独立批复——诚实缺席并钉测
// (face_storage_test.go:缺席路由 404 / 缺席族动词 NOT_IMPLEMENTED 词形)。
// 冗余创建族已随 naslo-0o2m、销毁族已随 naslo-zq3u 摘除缺席(缺席清单收
// 缩;export-import 族钉测保留)。

import (
	"context"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/storage"
	"naslo/internal/platform/hw"
)

// defaultScanObserver 归一化观察源注入缝(nasd AssemblyConfig.Observer 同
// 形):nil = 生产 hw.Real。
func defaultScanObserver(o *hw.Real) *hw.Real {
	if o == nil {
		return &hw.Real{}
	}
	return o
}

// assembleStorageFace 接线 storage 读/生命周期面与创建/初始化族面。
// resolver 与授权缝沿用身份契约(identity.go):读腿 session 门(与 nasd
// 同权威),基线确认/停止管理/创建族 admin 门(角色事实 = Core 注入并核
// 验的身份头)。方案面的扫描源与观察面共享同一协调器实例(同一个台账,
// 同一个新鲜度裁决);能力源按请求现取 helper 内省面。
func assembleStorageFace(resolver *actorSessionResolver, core *CoreClient, scanCoord *storage.DeviceScanCoordinator) (*api.StorageService, *api.StorageSpacesService, error) {
	svc, err := api.NewStorageService(api.StorageDeps{
		Spaces: coreLedgerSpaces{ledger: spaceLedgerClient{core: core}},
		// 磁盘读面:共享投影适配(naslo-qko 收敛的单一实现)直连本进程扫
		// 描协调器——Manager 本机观察事实,零台账、零复制。
		Disks: assembly.StorageDiskSurface{Coord: scanCoord},
		// api.StorageDeps.Authorize 是 StorageBaselineAuthorizer(principal
		// 形);managerPrincipalAdmin 的返回形状直接满足。
		Authorize: managerPrincipalAdmin("storage"),
		Sessions:  resolver,
	})
	if err != nil {
		return nil, nil, err
	}
	// 创建/初始化族面(naslo-ca0d 编排缝):链动词转发 Core,缺席族在本
	// 面 typed 诚实缺席(storageforward.go 文件头裁决)。Quota/Migration/
	// Grants 缺席(nil)= 对应路由不挂载——面缺席诚实呈现。拓扑投影经
	// 协调读转发(行事实在 Core、扫描经宿主腿回取,域纯函数在 Core 侧
	// 闭合)——读族(spaces/disks/topology)随本竖切齐。
	spacesSvc, err := api.NewStorageSpacesService(api.StorageSpacesDeps{
		Surface: coreChainSpaces{
			ledger: spaceLedgerClient{core: core},
			coord:  scanCoord,
			caps:   managerStorageCapabilitySource(),
		},
		Topology:  coreTopologySurface{ledger: spaceLedgerClient{core: core}},
		Authorize: managerPrincipalAdmin("storage spaces"),
		Sessions:  resolver,
	})
	if err != nil {
		return nil, nil, err
	}
	return svc, spacesSvc, nil
}

// coreLedgerSpaces 实现 api.StorageSpaceSurface:台账事实的唯一来源是
// Core 协调通道(本进程零台账行、零直写)。typed 拒绝(404/409/428 族)
// 由通道逐字透传——API 面的应答词形与 nasd 同源。
type coreLedgerSpaces struct {
	ledger spaceLedgerClient
}

func (s coreLedgerSpaces) ListSpaces(ctx context.Context) ([]api.StorageSpaceView, error) {
	details, err := s.ledger.listSpaces(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.StorageSpaceView, len(details))
	for i, d := range details {
		out[i] = d.StorageSpaceView
	}
	return out, nil
}

func (s coreLedgerSpaces) GetSpace(ctx context.Context, uid string) (api.StorageSpaceDetailView, error) {
	return s.ledger.getSpace(ctx, uid)
}

func (s coreLedgerSpaces) ConfirmBaseline(ctx context.Context, uid string, expectedVersion int64, actorUID string) error {
	return s.ledger.confirmBaseline(ctx, uid, expectedVersion, actorUID)
}

// Release 停止管理(naslo-gf3e 验收 ③):停止管理保留实际资源——只动
// Core 台账行(Managed → External + 绑定行删除),零宿主效应。
func (s coreLedgerSpaces) Release(ctx context.Context, uid string, expectedVersion int64) error {
	return s.ledger.releaseSpace(ctx, uid, expectedVersion)
}
