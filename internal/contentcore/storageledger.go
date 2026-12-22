package contentcore

// storageledger.go — storage 空间台账的进程协调面 + 创建/初始化链动词
// (naslo-8rsl 台账面,naslo-ca0d 编排缝;/api/v1/service/storage 子树,门
// 在 serviceface.go):Manager 的 storage 管理面按 §1.1 不持 space 台账
// (storage_spaces/space_bindings 归 Core 库),经本面以服务令牌身份读写。
// 台账写经 Core 自己的域函数落 Core 库——Manager 不直写 Core 库、无双写;
// 本面零业务复制(基线确认/停止管理/行读全部是 internal/domain/storage
// 既有函数,投影纪律与 internal/assembly/storage.go 的 api 面一致)。
//
// 端点(Manager 侧消费者:managercore 的 coreLedgerSpaces):
//
//	GET  /api/v1/service/storage/spaces
//	    全部空间行(逐行携带绑定行,External 空间 binding 如实 null;
//	    drift 是域纯函数 SpaceDrift 的结果)。列表是完整事实——Manager
//	    侧 GET /api/v1/storage/spaces 直接投影。
//	GET  /api/v1/service/storage/spaces/{uid}
//	    单空间详情(typed NOT_FOUND 逐字透传)。
//	POST /api/v1/service/storage/spaces/{uid}/baseline
//	    基线确认(域 ConfirmBaseline + WithBaselineAudit):体携
//	    expectedVersion(CAS)与 actorUid(审计行主体,Manager 侧门核验
//	    后的会话主体)。stale 提交域回 typed RESOURCE_VERSION_CONFLICT
//	    携带当前版本——信封逐字透传给调用方。
//	POST /api/v1/service/storage/spaces/{uid}/release
//	    停止管理(域 ReleaseSpace,Managed → External + 绑定行删除,
//	    不删数据不删目录)。无审计行:与既有 api 面的 Release 同词
//	    (assembly/storage.go 裁决——不带擦除的停止管理不是
//	    storage.destroy)。
//
// naslo-ca0d 编排缝链动词(Manager 侧消费者:managercore 的
// coreChainSpaces;编排协议裁决见 storageorchestrate.go 文件头):
//
//	POST /api/v1/service/storage/chains/create-disk
//	    单盘创建链:域 SingleDiskCreator.Create 整体在 Core 执行——
//	    串行闸、四拒腿闸、引用装载(Core 库)、登记台账事务与结算 CAS
//	    单点在 Core;宿主观察与 helper 效应经 Manager 的 storage-host
//	    腿回取。体携 actor(Manager 门核验后的会话主体,登记审计行
//	    主体)与产品请求逐字段透传;应答是台账重读行的 api 视图。
//	POST /api/v1/service/storage/chains/disk-init
//	    磁盘初始化链:域 DiskInitializer.Init,同上。
//	POST /api/v1/service/storage/chains/create-redundant
//	    冗余/聚合创建链(naslo-0o2m):域 RedundantSpaceCreator.Create
//	    整体在 Core 执行——串行闸(与 create-disk/disk-init 同一实例,
//	    跨链重叠设备集互斥)、逐成员四拒腿闸、引用装载、登记台账事务与
//	    结算 CAS 单点在 Core;聚合效应经布局分派面走 Provider 效应面
//	    (五后端的效应与收据读回腿经 agg 腿的 nas-helper 受控动作族,
//	    块设备后端的上层格式化腿经聚合产物格式化腿——证据现取在
//	    Manager 半);zfs 布局落 storage_zfs_pool_records(v070 行,
//	    boot 对账器的输入)。体携 actor 与产品请求逐字段透传;应答是
//	    台账重读行 + 效应收据的 api 视图(zfs 腿的挂载状态来自 zfs
//	    意图记录,fstabBackupPath 如实空串)。
//	POST /api/v1/service/storage/chains/destroy-precheck|destroy-plan|destroy
//	    销毁族三链动词(naslo-zq3u):DestroyPrechecker.Precheck /
//	    SpaceDestroyer.Preview / SpaceDestroyer.Destroy 与 zfs 半边
//	    (ZFSSpaceDestroyer,按绑定 Provider 分派)整体在 Core 执行——
//	    预检四拒腿闸、串行闸(与创建族同一实例)、destroy-plan 决策锚、
//	    效应前落行(destroy_attempt 意图保留)、UNCERTAIN 行恢复判定
//	    (resumeDestroy)、卸载/撤条腿(经 mount/call 腿白名单动词)、
//	    擦除效应(effects/wipe 腿)/zfs 池销毁(agg 腿销毁两类)与结算
//	    CAS 单点在 Core。预检/预览零写入;执行链拒绝即零效应零台账,
//	    效应 UNCERTAIN 时域链零结算。体携 actor(执行链的审计行主体)
//	    与请求逐字段透传(预检/预览只携空间身份;执行携决策锚+确认);
//	    应答是预检事实/决策锚/重读台账行+收据的 api 视图。
//	GET  /api/v1/service/storage/topology
//	    空间拓扑投影的协调读(naslo-ca0d):行事实(ListSpaces/ListBindings)
//	    直读本库,设备判定集经宿主腿扫描回取——域纯函数
//	    BuildSpaceTopology 在 Core 侧闭合(行单点在 Core,扫描单点在
//	    Manager,组合单点在 Core)。应答是 api.StorageSpaceTopologyView
//	    逐字透传;呈现事实不是授权(破坏性动作的执行闸独立重核)。
//
//	链的授权语义:本面的凭据是服务令牌(对端进程),链的产品授权
//	(admin 门)已在 Manager 面逐请求核验完成,actor 只是审计行的落账
//	主体——与基线确认的 actorUid 同词。链动词拒绝零台账:四拒腿闸在
//	一切效应之前,效应 UNCERTAIN 时域链零结算(三态纪律)。
//
// 仍不在本面的动词:迁移/zfs export-import 族与配额/授权行(链动词归属
// 与台账归属都是独立批复)。缺席钉在 Manager 侧 face_storage_test.go
// (501/NOT_IMPLEMENTED 词形);冗余创建族已随 naslo-0o2m、销毁族已随
// naslo-zq3u 挂载(缺席清单相应收缩)。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"naslo/internal/api"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// coordinationBodyLimit 是写动词请求体的读上限(loopback 协调通道,上限
// 只挡畸形调用方;与既有 decodeJSON 的 1MiB 同量级)。
const coordinationBodyLimit = 1 << 20

// coordinationLedgerBody 是基线/停止管理写动词的请求体。expectedVersion
// 是调用方读到的 entityVersion(与既有 api 面的 If-Match 同一 CAS 词)。
type coordinationLedgerBody struct {
	ExpectedVersion int64  `json:"expectedVersion"`
	ActorUID        string `json:"actorUid,omitempty"`
}

// newStorageLedgerFace 构造台账协调子树 + 编排链面。db 是 Core 控制库
// (唯一写入口经域函数);managerWiring 是宿主腿通道的装配输入(编排链
// 的观察/效应事实源;台账子树不消费它);dataDir 派生 zfs 受控 cachefile
// 落点(冗余创建面的 zfs 池腿)。路由用 method+path 精确分派,未注册方法
// 一律 405。
func newStorageLedgerFace(db *sqlite.DB, managerWiring *ManagerProxyWiring, dataDir string) (http.Handler, error) {
	chains, err := newStorageOrchestrators(db, managerWiring, dataDir)
	if err != nil {
		return nil, err
	}
	scans := newRemoteScanPort(newStorageHostLegs(managerWiring))
	h := &storageLedgerFace{
		db: db, creator: chains.creator, initializer: chains.initializer,
		redundant: chains.redundant, prechecker: chains.prechecker,
		destroyer: chains.destroyer, zfsDestroyer: chains.zfsDestroyer,
		scans: scans,
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/storage/spaces", http.HandlerFunc(h.listSpaces))
	mux.Handle("GET /api/v1/service/storage/spaces/{uid}", http.HandlerFunc(h.getSpace))
	mux.Handle("POST /api/v1/service/storage/spaces/{uid}/baseline", http.HandlerFunc(h.confirmBaseline))
	mux.Handle("POST /api/v1/service/storage/spaces/{uid}/release", http.HandlerFunc(h.releaseSpace))
	mux.Handle("POST /api/v1/service/storage/chains/create-disk", http.HandlerFunc(h.createDiskChain))
	mux.Handle("POST /api/v1/service/storage/chains/disk-init", http.HandlerFunc(h.initDiskChain))
	mux.Handle("POST /api/v1/service/storage/chains/create-redundant", http.HandlerFunc(h.createRedundantChain))
	mux.Handle("POST /api/v1/service/storage/chains/destroy-precheck", http.HandlerFunc(h.destroyPrecheckChain))
	mux.Handle("POST /api/v1/service/storage/chains/destroy-plan", http.HandlerFunc(h.destroyPlanChain))
	mux.Handle("POST /api/v1/service/storage/chains/destroy", http.HandlerFunc(h.destroyChain))
	mux.Handle("GET /api/v1/service/storage/topology", http.HandlerFunc(h.topology))
	return mux, nil
}

// storageLedgerFace 实现 storage 台账协调子树与编排链面(消费侧形状与
// api 面一致,wire 复用 api 视图——两侧二进制同构建,词形同源)。
type storageLedgerFace struct {
	db *sqlite.DB
	// creator/initializer/redundant 是 Core 侧域链(naslo-ca0d 编排缝,
	// 冗余面 naslo-0o2m;串行闸与台账单点在 Core,宿主腿在 Manager)。
	// prechecker/destroyer/zfsDestroyer 是销毁族三件(naslo-zq3u,按绑定
	// Provider 分派;zfs 半边身份面换轨池 GUID)。scans 是拓扑协调读的
	// 设备判定集来源(同一宿主腿通道;Manager 的 EnsureFresh 预算在腿内
	// 执行)。
	creator      *storage.SingleDiskCreator
	initializer  *storage.DiskInitializer
	redundant    *storage.RedundantSpaceCreator
	prechecker   *storage.DestroyPrechecker
	destroyer    *storage.SpaceDestroyer
	zfsDestroyer *storage.ZFSSpaceDestroyer
	scans        *remoteScanPort
}

// topology 是空间拓扑投影的协调读(域纯函数在 Core 侧闭合;扫描缺席/
// FAILED = 设备判定集为空 → 全部组如实 Unobserved,不冒充 0)。
func (h *storageLedgerFace) topology(w http.ResponseWriter, r *http.Request) {
	spaces, err := storage.ListSpaces(r.Context(), h.db)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	bindings, err := storage.ListBindings(r.Context(), h.db)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	var devices []storage.ObservedDevice
	if scan, ok, err := h.scans.FreshScan(r.Context()); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	} else if ok && scan != nil {
		for _, j := range scan.Judged {
			devices = append(devices, j.Device)
		}
	}
	topo := storage.BuildSpaceTopology(spaces, bindings, devices)
	out := api.StorageSpaceTopologyView{
		Spaces: make([]api.StorageSpaceTopologyEntryView, 0, len(topo.Spaces)),
		Aggregate: api.StorageCapacityAggregateView{
			Groups: make([]api.StorageBackendFSCapacityView, 0, len(topo.Aggregate.Groups)),
		},
	}
	for _, e := range topo.Spaces {
		row := api.StorageSpaceTopologyEntryView{
			SpaceUID:  e.SpaceUID,
			Relations: make([]api.StorageSpaceRelationView, 0, len(e.Relations)),
		}
		for _, rel := range e.Relations {
			row.Relations = append(row.Relations,
				api.StorageSpaceRelationView{OtherSpaceUID: rel.OtherSpaceUID, Kind: rel.Kind})
		}
		out.Spaces = append(out.Spaces, row)
	}
	for _, g := range topo.Aggregate.Groups {
		out.Aggregate.Groups = append(out.Aggregate.Groups, api.StorageBackendFSCapacityView{
			FsUUID:     g.FsUUID,
			SpaceUIDs:  append([]string(nil), g.SpaceUIDs...),
			BytesTotal: g.BytesTotal,
			Observed:   g.Observed,
		})
	}
	out.Aggregate.BackendFSCount = topo.Aggregate.BackendFSCount
	out.Aggregate.TotalBytes = topo.Aggregate.TotalBytes
	out.Aggregate.UnobservedFS = topo.Aggregate.UnobservedFS
	out.Aggregate.UnboundSpaces = topo.Aggregate.UnboundSpaces
	writeLedgerJSON(w, http.StatusOK, out)
}

// createDiskChain 执行单盘创建链(同步;拒绝即零台账零效应,效应 UNCERTAIN
// 时域链零结算)。应答是重读台账行的 api 视图(与 nasd 面投影同形)。
// 请求体是 {actor, request}(与 Manager 侧 storageforward.go 的
// chainCallDoc 同词形,任一侧漂移即契约破坏;actor 是审计行主体)。
func (h *storageLedgerFace) createDiskChain(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, coordinationBodyLimit))
	if err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeMalformedBody,
			"service: the chain request body could not be read", "detail", err.Error()))
		return
	}
	var body struct {
		Actor   string                       `json:"actor"`
		Request api.StorageCreateDiskRequest `json:"request"`
	}
	if err := jsonx.DecodeStrict(raw, &body); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the chain request body is malformed", "detail", err.Error()))
		return
	}
	req := body.Request
	outcome, err := h.creator.Create(r.Context(), storage.CreateSingleDiskRequest{
		Name:                     req.Name,
		DeviceMajorMinor:         req.DeviceMajorMinor,
		DeviceRef:                req.DeviceRef,
		ExpectedWWN:              req.ExpectedWWN,
		ExpectedSerial:           req.ExpectedSerial,
		ExpectedSizeBytes:        req.ExpectedSizeBytes,
		MountPoint:               req.MountPoint,
		FSType:                   req.FSType,
		MountOptions:             req.MountOptions,
		Actor:                    body.Actor,
		AdvancedStorage:          req.AdvancedStorage,
		SharedOwnershipConfirmed: req.SharedOwnershipConfirmed,
	})
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	// outcome 携带重读后的台账行(写后必观察的投影半边)。
	writeLedgerJSON(w, http.StatusOK, api.StorageSpaceOutcomeView{
		SpaceUID:        outcome.Space.UID,
		Name:            outcome.Space.Name,
		Management:      outcome.Space.Management,
		BindingUID:      outcome.Binding.UID,
		FsUUID:          outcome.Binding.FsUUID,
		MountUID:        outcome.Mount.UID,
		MountState:      outcome.Mount.State,
		MountPoint:      outcome.Mount.MountPoint,
		FstabBackupPath: outcome.FstabBackupPath,
	})
}

// initDiskChain 执行磁盘初始化链(同步;确认门/串行闸/四拒腿在分区表效
// 应之前,拒绝即零效应)。应答是效应收据 + 可选登记腿的重读台账行。
func (h *storageLedgerFace) initDiskChain(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, coordinationBodyLimit))
	if err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeMalformedBody,
			"service: the chain request body could not be read", "detail", err.Error()))
		return
	}
	var body struct {
		Actor   string                     `json:"actor"`
		Request api.StorageDiskInitRequest `json:"request"`
	}
	if err := jsonx.DecodeStrict(raw, &body); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the chain request body is malformed", "detail", err.Error()))
		return
	}
	req := body.Request
	outcome, err := h.initializer.Init(r.Context(), storage.InitDiskRequest{
		Name:                     req.Name,
		DeviceMajorMinor:         req.DeviceMajorMinor,
		DeviceRef:                req.DeviceRef,
		ExpectedWWN:              req.ExpectedWWN,
		ExpectedSerial:           req.ExpectedSerial,
		ExpectedSizeBytes:        req.ExpectedSizeBytes,
		Table:                    storage.InitTable(req.Table),
		FSType:                   req.FSType,
		RegisterSpace:            req.RegisterSpace,
		MountPoint:               req.MountPoint,
		Actor:                    body.Actor,
		AdvancedStorage:          req.AdvancedStorage,
		SharedOwnershipConfirmed: req.SharedOwnershipConfirmed,
		Confirm:                  req.Confirm,
	})
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	view := api.StorageDiskInitOutcomeView{
		DeviceMajorMinor: outcome.DeviceMajorMinor,
		Table:            string(outcome.Table),
		Partition: api.StoragePartitionReceiptView{
			NodePath:   outcome.Partition.NodePath,
			Number:     outcome.Partition.Number,
			Label:      outcome.Partition.Label,
			MajorMinor: outcome.Partition.MajorMinor,
			SizeBytes:  outcome.Partition.SizeBytes,
		},
		FSType:          outcome.FSType,
		FSUUID:          outcome.FSUUID,
		StableDeviceRef: outcome.StableDeviceRef,
	}
	if outcome.Space != nil && outcome.Mount != nil {
		view.Space = &api.StorageInitSpaceView{
			SpaceUID:   outcome.Space.UID,
			Name:       outcome.Space.Name,
			MountPoint: outcome.Mount.MountPoint,
			MountState: outcome.Mount.State,
		}
	}
	writeLedgerJSON(w, http.StatusOK, view)
}

// createRedundantChain 执行冗余/聚合创建链(naslo-0o2m;同步;拒绝即零
// 台账零效应,效应 UNCERTAIN 时域链零结算)。应答是重读台账行 + 效应收据
// 的 api 视图(与 nasd 面投影同形):zfs 池腿的挂载状态来自 zfs 意图记录
// (MOUNTED 结算词;fstabBackupPath 如实空串),其余布局照旧从
// mount_records 投影。请求体是 {actor, request}(与 Manager 侧
// storageforward.go 的 chainCallDoc 同词形,任一侧漂移即契约破坏;actor
// 是审计行主体)。
func (h *storageLedgerFace) createRedundantChain(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, coordinationBodyLimit))
	if err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeMalformedBody,
			"service: the chain request body could not be read", "detail", err.Error()))
		return
	}
	var body struct {
		Actor   string                                 `json:"actor"`
		Request api.StorageCreateRedundantSpaceRequest `json:"request"`
	}
	if err := jsonx.DecodeStrict(raw, &body); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the chain request body is malformed", "detail", err.Error()))
		return
	}
	req := body.Request
	members := make([]storage.RedundantMemberSpec, 0, len(req.Members))
	for _, m := range req.Members {
		members = append(members, storage.RedundantMemberSpec{
			MajorMinor:        m.DeviceMajorMinor,
			DeviceRef:         m.DeviceRef,
			ExpectedWWN:       m.ExpectedWWN,
			ExpectedSerial:    m.ExpectedSerial,
			ExpectedSizeBytes: m.ExpectedSizeBytes,
		})
	}
	outcome, err := h.redundant.Create(r.Context(), storage.CreateRedundantSpaceRequest{
		Name:                     req.Name,
		Layout:                   req.Layout,
		Members:                  members,
		Branches:                 append([]string(nil), req.Branches...),
		MountPoint:               req.MountPoint,
		FSType:                   req.FSType,
		MountOptions:             req.MountOptions,
		Actor:                    body.Actor,
		AdvancedStorage:          req.AdvancedStorage,
		SharedOwnershipConfirmed: req.SharedOwnershipConfirmed,
	})
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	// zfs 池腿的挂载状态来自 zfs 意图记录(MOUNTED 结算行;zfs 不走
	// mount_records/fstab,BackupPath 语义空缺如实空串);其余布局照旧
	// 从 mount_records 投影(nasd 面同款投影裁决)。
	if outcome.ZFS != nil {
		writeLedgerJSON(w, http.StatusOK, api.StorageRedundantSpaceOutcomeView{
			SpaceUID:        outcome.Space.UID,
			Name:            outcome.Space.Name,
			Management:      outcome.Space.Management,
			BindingUID:      outcome.Binding.UID,
			FsUUID:          outcome.Binding.FsUUID,
			MountUID:        outcome.ZFS.UID,
			MountState:      outcome.ZFS.State,
			MountPoint:      outcome.ZFS.MountPoint,
			FstabBackupPath: "",
			Backend:         outcome.Receipt.Backend,
			Layout:          outcome.Receipt.Layout,
			BackendIdentity: outcome.Receipt.BackendIdentity,
			DeviceRef:       outcome.Receipt.DeviceRef,
			Members:         append([]string(nil), outcome.Receipt.Members...),
		})
		return
	}
	writeLedgerJSON(w, http.StatusOK, api.StorageRedundantSpaceOutcomeView{
		SpaceUID:        outcome.Space.UID,
		Name:            outcome.Space.Name,
		Management:      outcome.Space.Management,
		BindingUID:      outcome.Binding.UID,
		FsUUID:          outcome.Binding.FsUUID,
		MountUID:        outcome.Mount.UID,
		MountState:      outcome.Mount.State,
		MountPoint:      outcome.Mount.MountPoint,
		FstabBackupPath: outcome.FstabBackupPath,
		Backend:         outcome.Receipt.Backend,
		Layout:          outcome.Receipt.Layout,
		BackendIdentity: outcome.Receipt.BackendIdentity,
		DeviceRef:       outcome.Receipt.DeviceRef,
		Members:         append([]string(nil), outcome.Receipt.Members...),
	})
}

// destroyChainBody 是销毁族链动词的请求体外层({actor, request};与
// Manager 侧 storageforward.go 的 chainCallDoc 同词形,任一侧漂移即契约
// 破坏)。actor 只是执行链审计行的落账主体(预检/预览零写入,照常携带
// 但域面不消费)。
type destroyChainBody struct {
	Actor   string          `json:"actor"`
	Request json.RawMessage `json:"request"`
}

// destroyRefRequest 是预检/预览链的请求体(体携空间身份;与 Manager 侧
// destroyRefDoc 同词形)。
type destroyRefRequest struct {
	SpaceUID string `json:"spaceUid"`
}

// destroyExecRequest 是执行链的请求体(spaceUid + 决策锚 + 确认门;与
// Manager 侧 destroyExecDoc 同词形)。
type destroyExecRequest struct {
	SpaceUID string `json:"spaceUid"`
	Anchor   string `json:"anchor"`
	Confirm  bool   `json:"confirm"`
}

// decodeDestroyChainBody 读并严格解码销毁族链请求体外层(失败已写应答,
// 返回 false)。
func decodeDestroyChainBody(w http.ResponseWriter, r *http.Request) (destroyChainBody, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, coordinationBodyLimit))
	if err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeMalformedBody,
			"service: the chain request body could not be read", "detail", err.Error()))
		return destroyChainBody{}, false
	}
	var body destroyChainBody
	if err := jsonx.DecodeStrict(raw, &body); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the chain request body is malformed", "detail", err.Error()))
		return destroyChainBody{}, false
	}
	return body, true
}

// isZFSSpace 按绑定 Provider 判定销毁链路由(naslo-yoj9;cmd/nasd 同名函
// 数的过渡落位):zfs 池空间走 ZFSSpaceDestroyer(池 GUID 身份/成员表作用
// 域/zpool destroy),其余走块设备链。绑定读取失败原样上抛;无绑定空间交
// 块设备链给出其自己的 typed 拒绝(路由不吞词形)。
func (h *storageLedgerFace) isZFSSpace(ctx context.Context, spaceUID string) (bool, error) {
	binding, err := storage.GetBinding(ctx, h.db, spaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return false, nil
		}
		return false, err
	}
	return binding.Provider == storage.BackendZFS, nil
}

// destroyPrecheckChain 执行销毁预检链(naslo-zq3u;零写入)。应答是预检
// 事实的 api 视图(与 nasd 面投影同形);typed 拒绝(四拒腿)逐字透传。
func (h *storageLedgerFace) destroyPrecheckChain(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeDestroyChainBody(w, r)
	if !ok {
		return
	}
	var req destroyRefRequest
	if err := jsonx.DecodeStrict(body.Request, &req); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the chain request body is malformed", "detail", err.Error()))
		return
	}
	zfsSpace, err := h.isZFSSpace(r.Context(), req.SpaceUID)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	if zfsSpace {
		pre, err := h.zfsDestroyer.Preview(r.Context(), req.SpaceUID)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, api.StorageDestroyPrecheckView{
			SpaceUID:         pre.Space.UID,
			BindingUID:       pre.Binding.UID,
			DeviceName:       pre.Record.PoolName,
			DeviceMajorMinor: pre.Members[0].MajorMinor,
			FsUUID:           pre.Binding.FsUUID,
			// zfs 半边:身份是池 GUID 重验(GUIDReadback 与台账一致即
			// CONFIRMED 同义;块设备链投影 IdentityVerdict 词)。
			Identity: string(storage.IdentityVerified),
			// 设备分类呈现词与共享访问事实取成员行(池成员扫描行;
			// 2026-10-21 设备分类裁决第2/8条)。
			DeviceClass:  pre.Members[0].DeviceClass,
			SharedAccess: pre.Members[0].SharedAccess,
		})
		return
	}
	pre, err := h.prechecker.Precheck(r.Context(), req.SpaceUID)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, api.StorageDestroyPrecheckView{
		SpaceUID:         pre.Space.UID,
		BindingUID:       pre.Binding.UID,
		DeviceName:       pre.Device.Name,
		DeviceMajorMinor: pre.Device.MajorMinor,
		FsUUID:           pre.Binding.FsUUID,
		Identity:         string(pre.Identity.Decision),
		DeviceClass:      pre.Device.DeviceClass,
		SharedAccess:     pre.Device.SharedAccess,
	})
}

// destroyPlanChain 执行销毁预览链(naslo-zq3u;零写入,产出预检事实与
// 决策锚——确认对话的事实基座)。typed 拒绝逐字透传。
func (h *storageLedgerFace) destroyPlanChain(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeDestroyChainBody(w, r)
	if !ok {
		return
	}
	var req destroyRefRequest
	if err := jsonx.DecodeStrict(body.Request, &req); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the chain request body is malformed", "detail", err.Error()))
		return
	}
	zfsSpace, err := h.isZFSSpace(r.Context(), req.SpaceUID)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	if zfsSpace {
		plan, err := h.zfsDestroyer.Preview(r.Context(), req.SpaceUID)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, api.StorageDestroyPlanView{
			SpaceUID:         plan.Space.UID,
			BindingUID:       plan.Binding.UID,
			DeviceName:       plan.Record.PoolName,
			DeviceMajorMinor: plan.Members[0].MajorMinor,
			FsUUID:           plan.Binding.FsUUID,
			Identity:         string(storage.IdentityVerified),
			Anchor:           plan.Anchor,
			DeviceClass:      plan.Members[0].DeviceClass,
			SharedAccess:     plan.Members[0].SharedAccess,
			Members:          projectDestroyScopeMembers(plan.Members),
		})
		return
	}
	plan, err := h.destroyer.Preview(r.Context(), req.SpaceUID)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, api.StorageDestroyPlanView{
		SpaceUID:         plan.Space.UID,
		BindingUID:       plan.Binding.UID,
		DeviceName:       plan.Device.Name,
		DeviceMajorMinor: plan.Device.MajorMinor,
		FsUUID:           plan.Binding.FsUUID,
		Identity:         string(plan.Identity.Decision),
		Anchor:           plan.Anchor,
		DeviceClass:      plan.Device.DeviceClass,
		SharedAccess:     plan.Device.SharedAccess,
		Members:          projectDestroyScopeMembers(plan.Members),
	})
}

// destroyChain 执行销毁链(naslo-zq3u;同步;锚+确认门语义单点在域函数
// ——confirm 缺席 428、锚失配 409、串行闸 OPERATION_IN_PROGRESS;拒绝
// 即零效应零台账,效应 UNCERTAIN 时域链零结算)。链序「卸载腿→擦除→写后
// 必观察→台账结算」整体在 Core;应答是重读台账行 + 效应收据的 api 视图。
func (h *storageLedgerFace) destroyChain(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeDestroyChainBody(w, r)
	if !ok {
		return
	}
	var req destroyExecRequest
	if err := jsonx.DecodeStrict(body.Request, &req); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the chain request body is malformed", "detail", err.Error()))
		return
	}
	zfsSpace, err := h.isZFSSpace(r.Context(), req.SpaceUID)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	if zfsSpace {
		out, err := h.zfsDestroyer.Destroy(r.Context(), storage.ZFSDestroySpaceRequest{
			SpaceUID: req.SpaceUID,
			Anchor:   req.Anchor,
			Confirm:  req.Confirm,
			Actor:    body.Actor,
		})
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, api.StorageDestroyOutcomeView{
			SpaceUID:         out.Space.UID,
			Name:             out.Space.Name,
			Management:       out.Space.Management,
			DeviceRef:        out.Receipt.DeviceRef,
			Cleared:          out.Receipt.Cleared,
			ClearedFsUUID:    out.ClearedFSUUID,
			DeviceMajorMinor: out.Device.MajorMinor,
			MemberReceipts:   projectDestroyMemberReceipts(out.MemberReceipts),
		})
		return
	}
	out, err := h.destroyer.Destroy(r.Context(), storage.DestroySpaceRequest{
		SpaceUID: req.SpaceUID,
		Anchor:   req.Anchor,
		Confirm:  req.Confirm,
		Actor:    body.Actor,
	})
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, api.StorageDestroyOutcomeView{
		SpaceUID:         out.Space.UID,
		Name:             out.Space.Name,
		Management:       out.Space.Management,
		DeviceRef:        out.Receipt.DeviceRef,
		Cleared:          out.Receipt.Cleared,
		ClearedFsUUID:    out.ClearedFSUUID,
		DeviceMajorMinor: out.Device.MajorMinor,
		MemberReceipts:   projectDestroyMemberReceipts(out.MemberReceipts),
	})
}

// projectDestroyScopeMembers / projectDestroyMemberReceipts 是销毁作用域
// 与逐成员收据的投影(naslo-2bot;cmd/nasd 同名函数的过渡落位,DTO 镜像,
// 零判定)。
func projectDestroyScopeMembers(members []storage.ObservedDevice) []api.StorageDestroyScopeMemberView {
	if len(members) == 0 {
		return []api.StorageDestroyScopeMemberView{}
	}
	out := make([]api.StorageDestroyScopeMemberView, 0, len(members))
	for _, m := range members {
		out = append(out, api.StorageDestroyScopeMemberView{
			DeviceName:       m.Name,
			DeviceMajorMinor: m.MajorMinor,
		})
	}
	return out
}

func projectDestroyMemberReceipts(receipts []storage.DestroyReceipt) []api.StorageDestroyMemberReceiptView {
	if len(receipts) == 0 {
		return []api.StorageDestroyMemberReceiptView{}
	}
	out := make([]api.StorageDestroyMemberReceiptView, 0, len(receipts))
	for _, r := range receipts {
		out = append(out, api.StorageDestroyMemberReceiptView{
			DeviceRef:        r.DeviceRef,
			Cleared:          r.Cleared,
			DeviceMajorMinor: majorMinorOfDeviceRef(r.DeviceRef),
		})
	}
	return out
}

// majorMinorOfDeviceRef 从销毁收据的设备引用词形(/dev/block/<major:minor>,
// Manager 腿 wipeDeviceRef 渲染)回读 boot 期身份;异形引用如实回空串
// (词形只是载体,不是身份源)。
func majorMinorOfDeviceRef(ref string) string {
	const prefix = "/dev/block/"
	if !strings.HasPrefix(ref, prefix) {
		return ""
	}
	mm := strings.TrimPrefix(ref, prefix)
	if !destroyRefPattern.MatchString(mm) {
		return ""
	}
	return mm
}

// destroyRefPattern 是销毁收据引用回读的封闭形状(major:minor 十进制)。
var destroyRefPattern = regexp.MustCompile(`^[0-9]+:[0-9]+$`)

// writeLedgerJSON 渲染协调面应答(contentcore 不能用 api 包私有 writeJSON;
// canonical JSON 与 writeManagerProxyError 同形)。
func writeLedgerJSON(w http.ResponseWriter, status int, v any) {
	data, err := jsonx.CanonicalJSON(v)
	if err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeInternal, "service: response encoding failed"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// asTypedErr 把域/装配错误收拢为 typed *errs.Error:typed 原样透传(信封
// 逐字保真),未分类错误按 INTERNAL 收口——不向 wire 泄露原始错误链。
func asTypedErr(err error) *errs.Error {
	var e *errs.Error
	if errors.As(err, &e) {
		return e
	}
	return errs.E(errs.CodeInternal, err.Error())
}

// decodeLedgerBody 严格解码写动词请求体(unknown field/重复键 = typed
// SCHEMA_INVALID);expectedVersion 必须为正,基线动词的 actorUid 必须在
// 场(审计行没有无主体形态)。失败已写应答,返回 false。
func decodeLedgerBody(w http.ResponseWriter, r *http.Request, needActor bool) (coordinationLedgerBody, bool) {
	var body coordinationLedgerBody
	raw, err := io.ReadAll(io.LimitReader(r.Body, coordinationBodyLimit))
	if err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeMalformedBody,
			"service: the coordination request body could not be read", "detail", err.Error()))
		return body, false
	}
	if err := jsonx.DecodeStrict(raw, &body); err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the coordination request body is malformed", "detail", err.Error()))
		return body, false
	}
	if body.ExpectedVersion <= 0 {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the coordination write requires a positive expectedVersion (read the space first)",
			"field", "expectedVersion"))
		return body, false
	}
	if needActor && body.ActorUID == "" {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the baseline confirmation requires the verified actor uid for the audit row",
			"field", "actorUid"))
		return body, false
	}
	return body, true
}

// projectLedgerSpace 是域 Space → api.StorageSpaceView 的逐字段投影
// (Drift 是域纯函数裁决,投影面零复算;与 assembly 同形,不跨包引私有)。
func projectLedgerSpace(r storage.Space) api.StorageSpaceView {
	return api.StorageSpaceView{
		UID: r.UID, Name: r.Name, Management: r.Management, Availability: r.Availability,
		ConfirmedRevision: r.ConfirmedRevision, ObservedRevision: r.ObservedRevision,
		EntityVersion: r.EntityVersion, Drift: storage.SpaceDrift(r),
		CreatedAt: jsonx.FormatTime(r.CreatedAt), UpdatedAt: jsonx.FormatTime(r.UpdatedAt),
	}
}

// projectLedgerDetail 是域 Space + Binding → api.StorageSpaceDetailView:
// 无绑定行(External 空间常态)= binding 如实 null,不是错误。
func projectLedgerDetail(sp storage.Space, b *storage.Binding) api.StorageSpaceDetailView {
	view := api.StorageSpaceDetailView{StorageSpaceView: projectLedgerSpace(sp)}
	if b != nil {
		view.Binding = &api.StorageSpaceBindingView{
			UID: b.UID, SpaceUID: b.SpaceUID, Provider: b.Provider,
			FsUUID: b.FsUUID, WWN: b.WWN, Serial: b.Serial,
			Path:      b.Path,
			CreatedAt: jsonx.FormatTime(b.CreatedAt),
		}
	}
	return view
}

// spaceWithBinding 读单空间行与绑定行(binding 缺席 = External 常态的
// 诚实 null;其余错误上抛)。
func (h *storageLedgerFace) spaceWithBinding(ctx context.Context, uid string) (api.StorageSpaceDetailView, error) {
	sp, err := storage.GetSpace(ctx, h.db, uid)
	if err != nil {
		return api.StorageSpaceDetailView{}, err
	}
	b, err := storage.GetBinding(ctx, h.db, uid)
	switch {
	case err == nil:
		return projectLedgerDetail(sp, &b), nil
	case errs.Is(err, errs.CodeNotFound):
		return projectLedgerDetail(sp, nil), nil
	default:
		return api.StorageSpaceDetailView{}, err
	}
}

func (h *storageLedgerFace) listSpaces(w http.ResponseWriter, r *http.Request) {
	spaces, err := storage.ListSpaces(r.Context(), h.db)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	out := make([]api.StorageSpaceDetailView, 0, len(spaces))
	for _, sp := range spaces {
		detail, err := h.spaceWithBinding(r.Context(), sp.UID)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		out = append(out, detail)
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{"spaces": out})
}

func (h *storageLedgerFace) getSpace(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	if uid == "" {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid, "service: uid is required", "field", "uid"))
		return
	}
	detail, err := h.spaceWithBinding(r.Context(), uid)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, detail)
}

func (h *storageLedgerFace) confirmBaseline(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	body, ok := decodeLedgerBody(w, r, true)
	if !ok {
		return
	}
	if err := storage.ConfirmBaseline(r.Context(), h.db, uid, body.ExpectedVersion,
		storage.WithBaselineAudit(body.ActorUID)); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]string{"uid": uid})
}

func (h *storageLedgerFace) releaseSpace(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	body, ok := decodeLedgerBody(w, r, false)
	if !ok {
		return
	}
	if err := storage.ReleaseSpace(r.Context(), h.db, uid, body.ExpectedVersion); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]string{"uid": uid})
}
